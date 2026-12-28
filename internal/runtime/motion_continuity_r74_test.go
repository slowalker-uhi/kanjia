package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/config"
	"kanjia/internal/decode"
	"kanjia/internal/hub"
	"kanjia/internal/media"
	"kanjia/internal/motion"
	"kanjia/internal/recorder"
	"kanjia/internal/rules"
	"kanjia/internal/store"
	"kanjia/internal/track"
)

// Round 74 motion continuity regression.
//
// The detector's event cooldown (default 30 s) used to gate the only call to
// recorder.NoteMotion, while the recorder closes a motion segment after 20 s
// without a fresh NoteMotion. With the defaults (30 s > 20 s) continuous
// motion was split into segments with holes between them and the tail of the
// motion was never recorded. These tests drive the real path:
// synthetic RGB frames -> motion.Detector -> Runtime.handleMotionFrame ->
// recorder.Manager -> fMP4 files on disk.

const motionRegFrameStep = 500 * time.Millisecond

func motionRegRGB(i int, moving bool) []byte {
	const w, h = 160, 90
	rgb := make([]byte, w*h*3)
	for j := 0; j < len(rgb); j += 3 {
		rgb[j], rgb[j+1], rgb[j+2] = 60, 60, 60
	}
	if moving {
		x0, y0 := 20, 20
		if i%2 == 1 {
			x0, y0 = 90, 35
		}
		for y := y0; y < y0+30 && y < h; y++ {
			for x := x0; x < x0+36 && x < w; x++ {
				off := (y*w + x) * 3
				rgb[off], rgb[off+1], rgb[off+2] = 200, 200, 200
			}
		}
	}
	return rgb
}

type motionRegHarness struct {
	t             *testing.T
	r             *Runtime
	st            *store.Store
	rec           *recorder.Manager
	m             *lensMotion
	lens          string
	base          time.Time
	now           time.Time
	closed        []recorder.SegmentInfo
	hits          *atomic.Int64
	webhookIDs    func() []int64
	whAttemptsFor func(id int64) int
	whSuccessFor  func(id int64) int
	cancel        context.CancelFunc
	writeFirst    bool
	detectSkew    time.Duration
	eventSkew     time.Duration
	beforeFrame   func(h *motionRegHarness, i int)
	afterFrame    func(h *motionRegHarness, i int)
}

type motionRegOptions struct {
	mode             string // recorder mode; empty means motion
	settings         string
	webhookFailFirst int // the first N delivery attempts per event fail with 500
	cfgTweak         func(*config.Config)
	recTweak         func(*recorder.Options)
	writeFirst       bool
	detectSkew       time.Duration
	eventSkew        time.Duration
	beforeFrame      func(h *motionRegHarness, i int)
	afterFrame       func(h *motionRegHarness, i int)
}

func newMotionRegHarness(t *testing.T, opt motionRegOptions) *motionRegHarness {
	t.Helper()
	mode := opt.mode
	if mode == "" {
		mode = recorder.ModeMotion
	}
	hits := &atomic.Int64{}
	var whMu sync.Mutex
	var whAttempts, whSuccess []int64
	attemptsByID := map[int64]int{}
	successByID := map[int64]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var p struct {
			ID int64 `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		whMu.Lock()
		whAttempts = append(whAttempts, p.ID)
		n := attemptsByID[p.ID]
		attemptsByID[p.ID] = n + 1
		fail := opt.webhookFailFirst > 0 && n < opt.webhookFailFirst
		if !fail {
			whSuccess = append(whSuccess, p.ID)
			successByID[p.ID]++
		}
		whMu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Storage.RecordingsDir = t.TempDir()
	cfg.Storage.RecordMode = mode
	cfg.AI.Enabled = false
	cfg.Notify.Enabled = true
	cfg.Notify.WebhookURL = srv.URL
	cfg.Notify.CooldownSec = 0
	if opt.cfgTweak != nil {
		opt.cfgTweak(&cfg)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "motion.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	lens := "cam1#1"
	h := &motionRegHarness{
		t: t, st: st, lens: lens, base: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), hits: hits,
		webhookIDs: func() []int64 {
			whMu.Lock()
			defer whMu.Unlock()
			return append([]int64(nil), whSuccess...)
		},
		whAttemptsFor: func(id int64) int {
			whMu.Lock()
			defer whMu.Unlock()
			return attemptsByID[id]
		},
		whSuccessFor: func(id int64) int {
			whMu.Lock()
			defer whMu.Unlock()
			return successByID[id]
		},
		writeFirst: opt.writeFirst, detectSkew: opt.detectSkew, eventSkew: opt.eventSkew,
		beforeFrame: opt.beforeFrame, afterFrame: opt.afterFrame,
	}
	ropt := recorder.Options{
		Root: cfg.Storage.RecordingsDir,
		OnSegment: func(info recorder.SegmentInfo) {
			h.closed = append(h.closed, info)
		},
	}
	if opt.recTweak != nil {
		opt.recTweak(&ropt)
	}
	h.rec = recorder.NewManager(ropt)
	h.rec.SetLens(lens, true)
	h.rec.SetLensMode(lens, mode)

	h.r = New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	// Keep the real cover queue but park its permanent media worker. This
	// leaves only finite notification tasks in wg and never launches FFmpeg.
	h.r.autoCoverOnce.Do(func() { h.r.autoCoverCh = make(chan int64, autoCoverQueueSize) })
	h.r.rec = h.rec
	ctx, cancel := context.WithCancel(context.Background())
	h.r.ctx, h.cancel = ctx, cancel
	t.Cleanup(func() {
		cancel()
		h.r.wg.Wait()
		h.rec.Close()
	})

	m := &lensMotion{lens: lens, det: motion.New(h.r.motionConfigFor(ParseLensOverrides(opt.settings)))}
	m.motionOn.Store(true)
	m.planMotion.Store(-1)
	m.planAI.Store(-1)
	if opt.settings != "" {
		m.det.SetMask(maskOf(ParseLensOverrides(opt.settings).Exclude))
	}
	h.m = m
	h.r.cams = map[string]*cameraRun{
		"cam1": {id: "cam1", motions: map[string]*lensMotion{lens: m}, ais: map[string]*lensAI{}},
	}
	h.r.lensModes = map[string]string{lens: mode}

	old := motionEventNow
	motionEventNow = func() time.Time { return h.now }
	t.Cleanup(func() { motionEventNow = old })
	return h
}

// stat returns the recorder stats of the harness lens.
func (h *motionRegHarness) stat() recorder.RecorderStats {
	h.t.Helper()
	for _, s := range h.rec.Stats() {
		if s.Lens == h.lens {
			return s
		}
	}
	h.t.Fatal("no recorder stats for the harness lens")
	return recorder.RecorderStats{}
}

// notifiedIDs returns the event IDs the harness webhook received, in order.
func (h *motionRegHarness) notifiedIDs() []int64 {
	if h.webhookIDs == nil {
		return nil
	}
	return h.webhookIDs()
}

// run feeds `frames+1` synthetic frames at 2 fps with a 1 s GOP (a keyframe
// every second frame), calling the real per-frame handler and the recorder in
// the order the runtime uses.
func (h *motionRegHarness) run(frames int, moving func(i int) bool) {
	h.t.Helper()
	h.runFiltered(frames, nil, moving)
}

// runFiltered is run with a way to omit frames (a stream gap: neither the
// decoder nor the recorder sees them).
func (h *motionRegHarness) runFiltered(frames int, skip func(i int) bool, moving func(i int) bool) {
	h.t.Helper()
	for i := 0; i <= frames; i++ {
		if skip != nil && skip(i) {
			continue
		}
		at := h.base.Add(time.Duration(i) * motionRegFrameStep)
		h.now = at.Add(h.eventSkew)
		if h.beforeFrame != nil {
			h.beforeFrame(h, i)
		}
		// The decoder stamps each frame with the generation active when it
		// samples it; tests that deliver a stale frame keep the old Gen.
		f := decode.Frame{RGB: motionRegRGB(i, moving(i)), W: 160, H: 90, At: at.Add(h.detectSkew), Gen: h.rec.LensGeneration(h.lens)}
		var vf media.Frame
		if i%2 == 0 {
			vf = h264IDRWithParams(h.lens, at.UnixMicro())
		} else {
			vf = h264InterFrame(h.lens, at.UnixMicro())
		}
		if h.writeFirst {
			h.rec.Write(vf)
			h.r.handleMotionFrame(h.m, f)
		} else {
			h.r.handleMotionFrame(h.m, f)
			h.rec.Write(vf)
		}
		if h.afterFrame != nil {
			h.afterFrame(h, i)
		}
	}
}

func (h *motionRegHarness) ms(i int) int64 {
	return h.base.Add(time.Duration(i) * motionRegFrameStep).UnixMilli()
}

// nextKeyframeMS returns the first keyframe timestamp strictly after ms for
// the 1 s GOP used by these tests.
func (h *motionRegHarness) nextKeyframeMS(ms int64) int64 {
	rel := ms - h.base.UnixMilli()
	return h.base.UnixMilli() + (rel/1000+1)*1000
}

func (h *motionRegHarness) files() map[string]int64 {
	h.t.Helper()
	out := map[string]int64{}
	err := filepath.Walk(h.r.cfg.Storage.RecordingsDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(h.r.cfg.Storage.RecordingsDir, p)
		out[filepath.ToSlash(rel)] = info.Size()
		return nil
	})
	if err != nil {
		h.t.Fatalf("walk recordings: %v", err)
	}
	return out
}

func (h *motionRegHarness) eventRows() []store.Event {
	h.t.Helper()
	rows, err := h.st.ListEvents(context.Background(), store.EventFilter{LensID: h.lens})
	if err != nil {
		h.t.Fatalf("list events: %v", err)
	}
	return rows
}

// This harness never starts Runtime's permanent workers. Producers are
// synchronous or parked at an explicit inference barrier. Join ALL delivery
// workers, including retries, even when expecting zero requests.
func (h *motionRegHarness) waitHits(want int) int64 {
	h.t.Helper()
	done := make(chan struct{})
	go func() { h.r.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		h.t.Fatalf("delivery workers still running, expected %d", want)
	}
	if want == 0 && h.hits.Load() != 0 {
		h.t.Errorf("unexpected webhook attempts: %d", h.hits.Load())
	}
	return int64(len(h.notifiedIDs()))
}

// waitSuccesses returns all successful event IDs after workers exit.
func (h *motionRegHarness) waitSuccesses(want int) []int64 {
	h.t.Helper()
	h.waitHits(want)
	return h.notifiedIDs()
}

// attemptsFor reports how many webhook delivery attempts an event ID got.
func (h *motionRegHarness) attemptsFor(id int64) int {
	if h.whAttemptsFor == nil {
		return 0
	}
	return h.whAttemptsFor(id)
}

// successesFor reports how many webhook attempts for an event ID succeeded.
func (h *motionRegHarness) successesFor(id int64) int {
	if h.whSuccessFor == nil {
		return 0
	}
	return h.whSuccessFor(id)
}

// assertCovered fails when any frame timestamp in [fromIdx, toIdx] is not
// inside one of the closed segment intervals.
func (h *motionRegHarness) assertCovered(segs []recorder.SegmentInfo, fromIdx, toIdx int) {
	h.t.Helper()
	for i := fromIdx; i <= toIdx; i++ {
		pts := h.ms(i)
		covered := false
		for _, s := range segs {
			if s.StartMS <= pts && pts <= s.EndMS {
				covered = true
				break
			}
		}
		if !covered {
			h.t.Fatalf("frame %d at %d ms is outside every segment %s", i, pts-h.base.UnixMilli(), motionRegIntervals(segs))
		}
	}
}

func motionRegIntervals(segs []recorder.SegmentInfo) string {
	out := ""
	for i, s := range segs {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%d..%d(%s)", s.StartMS, s.EndMS, s.Reason)
	}
	return "[" + out + "]"
}

func motionRegSeconds(t float64) func(i int) bool {
	return func(i int) bool {
		v := float64(i) * motionRegFrameStep.Seconds()
		return t > 0 && v <= t
	}
}

// 90 s of continuous motion with the shipped defaults (cooldown 30 s, motion
// idle 20 s, pre-roll 6 s, 1 s GOP) must be one segment with no hole, ending
// 20 s after the picture goes quiet, and later keyframes must not open a
// spurious segment.
func TestMotionRegressionContinuous90sNoGap(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	h.run(280, motionRegSeconds(90)) // 140 s of frames; motion through 90.5 s

	segs := h.closed
	if len(segs) != 1 {
		t.Fatalf("segments = %s, want exactly one continuous segment", motionRegIntervals(segs))
	}
	s := segs[0]
	if s.Reason != "idle" {
		t.Fatalf("close reason = %q, want idle", s.Reason)
	}
	if s.StartMS != h.ms(0) || s.EndMS != h.ms(222) {
		t.Fatalf("segment = %d..%d, want %d..%d", s.StartMS-h.base.UnixMilli(), s.EndMS-h.base.UnixMilli(), 0, h.ms(222)-h.base.UnixMilli())
	}
	if s.Frames != 223 {
		t.Fatalf("frames = %d, want 223 (every frame 0..111.0 s)", s.Frames)
	}
	if s.Bytes <= 0 || s.Error != "" {
		t.Fatalf("segment bytes=%d err=%q", s.Bytes, s.Error)
	}
	h.assertCovered(segs, 0, 181) // every frame through the last moving frame (90.5 s)

	files := h.files()
	if len(files) != 1 {
		t.Fatalf("files = %v, want 1", files)
	}
	for _, size := range files {
		if size != s.Bytes {
			t.Fatalf("file size %d != segment bytes %d", size, s.Bytes)
		}
	}

	// Event notifications stay on the 30 s cooldown: 1, 31 and 61 s.
	if got := h.m.events.Load(); got != 3 {
		t.Fatalf("fired events = %d, want 3", got)
	}
	if rows := h.eventRows(); len(rows) != 3 {
		t.Fatalf("event rows = %d, want 3", len(rows))
	}
	if got := h.waitHits(3); got != 3 {
		t.Fatalf("notifications = %d, want 3", got)
	}
}

// Twenty seconds of quiet ends the segment; the following keyframes (more
// than twenty of them) must not open another one.
func TestMotionRegressionIdleStopAndNoSpuriousSegment(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	h.run(60, motionRegSeconds(3)) // 30 s of frames; motion through 3.5 s

	segs := h.closed
	if len(segs) != 1 {
		t.Fatalf("segments = %s, want 1", motionRegIntervals(segs))
	}
	s := segs[0]
	if s.Reason != "idle" {
		t.Fatalf("reason = %q, want idle", s.Reason)
	}
	// Last confirmed-motion frame is the transition at 3.5 s; the recorder
	// closes at the first frame more than 20 s later (24.0 s).
	if s.EndMS != h.ms(48) {
		t.Fatalf("end = %d ms, want %d ms", s.EndMS-h.base.UnixMilli(), h.ms(48)-h.base.UnixMilli())
	}
	if len(h.files()) != 1 {
		t.Fatalf("files = %v, want 1", h.files())
	}
	if got := h.m.events.Load(); got != 1 {
		t.Fatalf("fired events = %d, want 1", got)
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
}

// Motion resuming inside the 30 s notification cooldown must keep the segment
// alive and must not add an event notification.
func TestMotionRegressionRemotionInsideCooldownKeepsRecording(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	h.run(100, func(i int) bool {
		v := float64(i) * motionRegFrameStep.Seconds()
		return (v > 0 && v <= 8) || (v > 18 && v <= 23)
	})

	segs := h.closed
	if len(segs) != 1 {
		t.Fatalf("segments = %s, want one continuous segment", motionRegIntervals(segs))
	}
	if segs[0].Reason != "idle" || segs[0].EndMS != h.ms(88) {
		t.Fatalf("segment = %s end=%d, want idle close at %d ms", motionRegIntervals(segs), segs[0].EndMS-h.base.UnixMilli(), h.ms(88)-h.base.UnixMilli())
	}
	h.assertCovered(segs, 0, 47)
	if got := h.m.events.Load(); got != 1 {
		t.Fatalf("fired events = %d, want 1 (second motion inside cooldown)", got)
	}
	if rows := h.eventRows(); len(rows) != 1 {
		t.Fatalf("event rows = %d, want 1", len(rows))
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
}

// After the cooldown has passed, a second motion episode opens a new segment
// with pre-roll and fires exactly one new event/notification.
func TestMotionRegressionRetriggerAfterCooldown(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	h.run(180, func(i int) bool {
		v := float64(i) * motionRegFrameStep.Seconds()
		return (v > 0 && v <= 5) || (v > 45 && v <= 50)
	})

	segs := h.closed
	if len(segs) != 2 {
		t.Fatalf("segments = %s, want 2", motionRegIntervals(segs))
	}
	if segs[0].Reason != "idle" || segs[0].EndMS != h.ms(52) {
		t.Fatalf("first segment = %s end=%d, want idle close at %d ms", motionRegIntervals(segs[:1]), segs[0].EndMS-h.base.UnixMilli(), h.ms(52)-h.base.UnixMilli())
	}
	if segs[1].Reason != "idle" || segs[1].StartMS != h.ms(80) || segs[1].EndMS != h.ms(142) {
		t.Fatalf("second segment = %s, want %d..%d idle", motionRegIntervals(segs[1:]), h.ms(80)-h.base.UnixMilli(), h.ms(142)-h.base.UnixMilli())
	}
	h.assertCovered(segs[:1], 0, 11)
	h.assertCovered(segs[1:], 90, 101)
	if len(h.files()) != 2 {
		t.Fatalf("files = %v, want 2", h.files())
	}
	if got := h.m.events.Load(); got != 2 {
		t.Fatalf("fired events = %d, want 2", got)
	}
	if rows := h.eventRows(); len(rows) != 2 {
		t.Fatalf("event rows = %d, want 2", len(rows))
	}
	if got := h.waitHits(2); got != 2 {
		t.Fatalf("notifications = %d, want 2", got)
	}
}

// Rotation at the segment target must keep every frame, keep the trigger
// through each rotate close, and still stop cleanly after the motion ends.
func TestMotionRegressionRotationKeepsRecordingAndNotifications(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{recTweak: func(o *recorder.Options) {
		o.Target = 10 * time.Second
	}})
	h.run(130, motionRegSeconds(40)) // 65 s of frames; motion through 40.5 s

	segs := h.closed
	// Rotation continues through the 20 s post-roll until the idle close:
	// 0..9.5, 10..19.5, ..., 50..59.5 (rotate) and 60..61.0 (idle).
	if len(segs) != 7 {
		t.Fatalf("segments = %s, want 7", motionRegIntervals(segs))
	}
	wantStarts := []int{0, 20, 40, 60, 80, 100, 120}
	wantEnds := []int{19, 39, 59, 79, 99, 119, 122}
	wantReasons := []string{"rotate", "rotate", "rotate", "rotate", "rotate", "rotate", "idle"}
	total := 0
	for i, s := range segs {
		if s.StartMS != h.ms(wantStarts[i]) || s.EndMS != h.ms(wantEnds[i]) || s.Reason != wantReasons[i] {
			t.Fatalf("segment %d = %s, want %d..%d (%s)", i, motionRegIntervals([]recorder.SegmentInfo{s}),
				h.ms(wantStarts[i])-h.base.UnixMilli(), h.ms(wantEnds[i])-h.base.UnixMilli(), wantReasons[i])
		}
		total += s.Frames
	}
	if total != 123 {
		t.Fatalf("frames across rotated segments = %d, want 123", total)
	}
	h.assertCovered(segs, 0, 81)
	// Each rotation must reopen on the first keyframe after the close, and that
	// keyframe must be recorded as the first frame of the next segment.
	for i, s := range segs[:len(segs)-1] {
		if s.Reason != "rotate" {
			continue
		}
		next := segs[i+1]
		if want := h.nextKeyframeMS(s.EndMS); next.StartMS != want {
			t.Fatalf("rotate close %d: next segment starts at %d ms, want keyframe %d ms",
				i, next.StartMS-h.base.UnixMilli(), want-h.base.UnixMilli())
		}
		if len(next.KeyTimes) == 0 || next.KeyTimes[0] != 0 || next.Frames == 0 {
			t.Fatalf("rotate close %d: next segment does not begin with a recorded keyframe: frames=%d keytimes=%v", i, next.Frames, next.KeyTimes)
		}
	}
	if got := h.m.events.Load(); got != 2 {
		t.Fatalf("fired events = %d, want 2", got)
	}
	if got := h.waitHits(2); got != 2 {
		t.Fatalf("notifications = %d, want 2", got)
	}
}

// The byte ceiling closes a segment mid-motion; the trigger must survive so
// the next keyframe opens the next segment, and the still-live motion window
// must keep the post-roll going until 20 s after the last motion (about
// 32.5 s here) instead of stopping at the first cap close.
func TestMotionRegressionSegmentCapKeepsRecording(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{recTweak: func(o *recorder.Options) {
		o.MaxSegmentBytes = 2000
	}})
	h.run(90, motionRegSeconds(12)) // 45 s of frames; motion through 12.5 s

	segs := h.closed
	if len(segs) < 3 {
		t.Fatalf("segments = %s, want several cap splits", motionRegIntervals(segs))
	}
	caps := 0
	for _, s := range segs {
		if s.Reason == "cap" {
			caps++
		}
	}
	if caps < 2 {
		t.Fatalf("cap closes = %d, want >= 2 in %s", caps, motionRegIntervals(segs))
	}
	// The last motion frame is the 12.5 s transition; the quiet window runs
	// out at 32.5 s, so recording must continue to about 32.5 s (32.0 s is the
	// last frame before the cap close at the last keyframe, 33.0 s would be
	// after expiry) even though takeHold cleared armed each time a cap segment
	// opened.
	last := segs[len(segs)-1]
	if last.EndMS < h.ms(64) || last.EndMS > h.ms(66) {
		t.Fatalf("last segment = %s, want it to reach ~32.5 s (%d..%d ms)", motionRegIntervals(segs[len(segs)-1:]), h.ms(64)-h.base.UnixMilli(), h.ms(66)-h.base.UnixMilli())
	}
	if last.Reason != "idle" && last.Reason != "cap" {
		t.Fatalf("last close reason = %q, want idle or cap", last.Reason)
	}
	// Every close while the motion window is still live must be followed by a
	// segment starting exactly at the first decodable keyframe after it.
	motionUS := h.ms(25) // 12.5 s
	for i, s := range segs[:len(segs)-1] {
		if s.Reason != "cap" && s.Reason != "rotate" {
			continue
		}
		nextKF := h.nextKeyframeMS(s.EndMS)
		if nextKF-motionUS > 20_000 {
			continue // the window expires before the next keyframe
		}
		next := segs[i+1]
		if next.StartMS != nextKF {
			t.Fatalf("after %s close at %d ms: next segment starts at %d ms, want the first keyframe %d ms",
				s.Reason, s.EndMS-h.base.UnixMilli(), next.StartMS-h.base.UnixMilli(), nextKF-h.base.UnixMilli())
		}
		if len(next.KeyTimes) == 0 || next.KeyTimes[0] != 0 || next.Frames == 0 {
			t.Fatalf("segment after %s close does not begin with a recorded keyframe: frames=%d keytimes=%v", s.Reason, next.Frames, next.KeyTimes)
		}
	}
	// No segment may open after the quiet window expired.
	for _, s := range segs {
		if s.StartMS > h.ms(66) {
			t.Fatalf("segment starts after the quiet window: %s", motionRegIntervals(segs))
		}
	}
	// The 12.5 s motion-end frame is inside a recorded segment.
	covered := false
	for _, s := range segs {
		if s.StartMS <= h.ms(25) && h.ms(25) <= s.EndMS {
			covered = true
		}
	}
	if !covered {
		t.Fatalf("no segment covers the 12.5 s motion frame: %s", motionRegIntervals(segs))
	}
	if len(h.files()) != len(segs) {
		t.Fatalf("files = %d, segments = %d", len(h.files()), len(segs))
	}
	if got := h.m.events.Load(); got != 1 {
		t.Fatalf("fired events = %d, want 1", got)
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
}

// After the segment stopped (idle close), motion that resumes inside the 30 s
// event cooldown must reopen a segment with pre-roll, while still producing
// only the one event/notification of the first trigger.
func TestMotionRegressionReopenInsideCooldownAfterIdleStop(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	h.run(140, func(i int) bool {
		v := float64(i) * motionRegFrameStep.Seconds()
		return (v > 0 && v <= 3) || (v > 25 && v <= 28)
	})
	segs := h.closed
	if len(segs) != 2 {
		t.Fatalf("segments = %s, want 2", motionRegIntervals(segs))
	}
	if segs[0].Reason != "idle" || segs[0].StartMS != h.ms(0) || segs[0].EndMS != h.ms(48) {
		t.Fatalf("first segment = %s, want 0..24.0 s idle", motionRegIntervals(segs[:1]))
	}
	if segs[1].Reason != "idle" || segs[1].StartMS != h.ms(50) || segs[1].EndMS != h.ms(98) {
		t.Fatalf("second segment = %s, want 25.0..49.0 s idle", motionRegIntervals(segs[1:]))
	}
	if segs[1].StartMS >= h.ms(51) {
		t.Fatalf("second segment starts at %d ms, want pre-roll before the 25.5 s trigger frame", segs[1].StartMS-h.base.UnixMilli())
	}
	if len(h.files()) != 2 {
		t.Fatalf("files = %v, want 2", h.files())
	}
	if got := h.m.events.Load(); got != 1 {
		t.Fatalf("fired events = %d, want 1 (re-motion inside cooldown)", got)
	}
	if rows := h.eventRows(); len(rows) != 1 {
		t.Fatalf("event rows = %d, want 1", len(rows))
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
}

// A single trigger followed by a stream gap longer than GapLimit (15 s) but
// shorter than MotionIdle (20 s since the last motion) must resume recording
// at the first keyframe after the gap, even though takeHold cleared armed and
// no further NoteMotion arrives (the picture is already static).
func TestMotionRegressionGapFreshWindowResumes(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	h.runFiltered(120, func(i int) bool { return i >= 3 && i <= 35 }, motionRegSeconds(1))
	segs := h.closed
	if len(segs) != 2 {
		t.Fatalf("segments = %s, want 2", motionRegIntervals(segs))
	}
	if segs[0].Reason != "gap" || segs[0].StartMS != h.ms(0) || segs[0].EndMS != h.ms(2) {
		t.Fatalf("first segment = %s, want 0..1.0 s gap", motionRegIntervals(segs[:1]))
	}
	// Last motion was at 1.0 s; the gap resumes at the 18.0 s keyframe (17 s
	// later, still inside the 20 s window) and the post-roll closes at 21.5 s.
	if segs[1].Reason != "idle" || segs[1].StartMS != h.ms(36) || segs[1].EndMS != h.ms(43) {
		t.Fatalf("second segment = %s, want 18.0..21.5 s idle", motionRegIntervals(segs[1:]))
	}
	if len(segs[1].KeyTimes) == 0 || segs[1].KeyTimes[0] != 0 {
		t.Fatalf("resumed segment does not begin with a keyframe: keytimes=%v", segs[1].KeyTimes)
	}
	if segs[1].Frames != 8 {
		t.Fatalf("resumed segment frames = %d, want 8 (18.0..21.5 s)", segs[1].Frames)
	}
	if len(h.files()) != 2 {
		t.Fatalf("files = %v, want 2", h.files())
	}
	if got := h.m.events.Load(); got != 1 {
		t.Fatalf("fired events = %d, want 1", got)
	}
	if rows := h.eventRows(); len(rows) != 1 {
		t.Fatalf("event rows = %d, want 1", len(rows))
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
}

// Pausing the motion schedule in the middle of motion stops detection and
// events; resuming requires the confirmation frames again before Present /
// a new event fire, and the single segment stays continuous (4 s < 20 s).
func TestMotionRegressionPlanPauseAndReconfirm(t *testing.T) {
	var at31, at70, at71 int64
	var present69, present70, present71 bool
	h := newMotionRegHarness(t, motionRegOptions{
		beforeFrame: func(h *motionRegHarness, i int) {
			if i >= 60 && i <= 68 {
				h.m.planMotion.Store(0)
			} else {
				h.m.planMotion.Store(-1)
			}
		},
		afterFrame: func(h *motionRegHarness, i int) {
			switch i {
			case 62:
				at31 = h.m.events.Load()
			case 69:
				present69 = h.m.det.Present()
			case 70:
				present70 = h.m.det.Present()
				at70 = h.m.events.Load()
			case 71:
				present71 = h.m.det.Present()
				at71 = h.m.events.Load()
			}
		},
	})
	h.run(280, motionRegSeconds(90))

	if at31 != 1 {
		t.Fatalf("events at 31.0 s during the paused schedule = %d, want 1 (no fire while paused)", at31)
	}
	if present69 || present70 || !present71 {
		t.Fatalf("after resume: present at 34.5/35.0/35.5 s = %v/%v/%v, want false/false/true (re-confirmation)",
			present69, present70, present71)
	}
	if at70 != 1 || at71 != 2 {
		t.Fatalf("events at 35.0/35.5 s = %d/%d, want 1/2 (fire only after re-confirmation)", at70, at71)
	}
	segs := h.closed
	if len(segs) != 1 || segs[0].StartMS != h.ms(0) || segs[0].EndMS != h.ms(222) || segs[0].Frames != 223 {
		t.Fatalf("segments = %s, want one 0..111.0 s segment with 223 frames", motionRegIntervals(segs))
	}
	if got := h.m.events.Load(); got != 3 {
		t.Fatalf("fired events = %d, want 3 (1.0, 35.5, 65.5 s)", got)
	}
	if rows := h.eventRows(); len(rows) != 3 {
		t.Fatalf("event rows = %d, want 3", len(rows))
	}
	if got := h.waitHits(3); got != 3 {
		t.Fatalf("notifications = %d, want 3", got)
	}
}

// With a lens cooldown below 15 s the detector fires more often than the
// 15 s event coalescing window, so the event row and webhook count stay at one
// while the detector count and the continuous recording reflect every fire.
func TestMotionRegressionCooldownBelow15sCounts(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{settings: `{"motion":{"cooldown_sec":10}}`})
	h.run(280, motionRegSeconds(90))
	segs := h.closed
	if len(segs) != 1 || segs[0].StartMS != h.ms(0) || segs[0].EndMS != h.ms(222) || segs[0].Frames != 223 {
		t.Fatalf("segments = %s, want one 0..111.0 s segment with 223 frames", motionRegIntervals(segs))
	}
	if got := h.m.events.Load(); got != 9 {
		t.Fatalf("fired detections = %d, want 9 (1,11,...,81 s)", got)
	}
	if rows := h.eventRows(); len(rows) != 1 {
		t.Fatalf("event rows = %d, want 1 (fires within 15 s coalesce)", len(rows))
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
	if len(h.files()) != 1 {
		t.Fatalf("files = %v, want 1", h.files())
	}
}

// The event clock, the detector frame time and the recorder PTS are three
// separate clocks in production; the recorder may also write the raw frame
// before the decoder emits the motion frame. The continuity and the event
// counts must not depend on their alignment.
func TestMotionRegressionClockSkewAndWriteFirst(t *testing.T) {
	t.Run("recorder writes first", func(t *testing.T) {
		h := newMotionRegHarness(t, motionRegOptions{writeFirst: true})
		h.run(280, motionRegSeconds(90))
		segs := h.closed
		if len(segs) != 1 || segs[0].StartMS != h.ms(0) || segs[0].EndMS != h.ms(222) || segs[0].Frames != 223 {
			t.Fatalf("segments = %s, want one 0..111.0 s segment with 223 frames", motionRegIntervals(segs))
		}
		if got := h.m.events.Load(); got != 3 {
			t.Fatalf("fired events = %d, want 3", got)
		}
		if rows := h.eventRows(); len(rows) != 3 {
			t.Fatalf("event rows = %d, want 3", len(rows))
		}
		if got := h.waitHits(3); got != 3 {
			t.Fatalf("notifications = %d, want 3", got)
		}
	})
	t.Run("detector lags recorder, event clock ahead", func(t *testing.T) {
		h := newMotionRegHarness(t, motionRegOptions{detectSkew: -200 * time.Millisecond, eventSkew: 300 * time.Millisecond})
		h.run(280, motionRegSeconds(90))
		segs := h.closed
		// Last motion is seen at 90.3 s -> close at the first PTS > 110.3 s = 110.5 s.
		if len(segs) != 1 || segs[0].StartMS != h.ms(0) || segs[0].EndMS != h.ms(221) || segs[0].Frames != 222 {
			t.Fatalf("segments = %s, want one 0..110.5 s segment with 222 frames", motionRegIntervals(segs))
		}
		if got := h.m.events.Load(); got != 3 {
			t.Fatalf("fired events = %d, want 3", got)
		}
		rows := h.eventRows()
		if len(rows) != 3 {
			t.Fatalf("event rows = %d, want 3", len(rows))
		}
		wantOldest := h.ms(2) + 300 - 2000
		if rows[len(rows)-1].StartMS != wantOldest {
			t.Fatalf("oldest event StartMS = %d, want %d (event clock = recorder PTS + 300 ms)", rows[len(rows)-1].StartMS, wantOldest)
		}
		if got := h.waitHits(3); got != 3 {
			t.Fatalf("notifications = %d, want 3", got)
		}
	})
	t.Run("detector leads recorder, event clock behind", func(t *testing.T) {
		h := newMotionRegHarness(t, motionRegOptions{detectSkew: 200 * time.Millisecond, eventSkew: -150 * time.Millisecond})
		h.run(280, motionRegSeconds(90))
		segs := h.closed
		// Last motion is seen at 90.7 s -> close at the first PTS > 110.7 s = 111.0 s.
		if len(segs) != 1 || segs[0].StartMS != h.ms(0) || segs[0].EndMS != h.ms(222) || segs[0].Frames != 223 {
			t.Fatalf("segments = %s, want one 0..111.0 s segment with 223 frames", motionRegIntervals(segs))
		}
		if got := h.m.events.Load(); got != 3 {
			t.Fatalf("fired events = %d, want 3", got)
		}
		rows := h.eventRows()
		if len(rows) != 3 {
			t.Fatalf("event rows = %d, want 3", len(rows))
		}
		wantOldest := h.ms(2) - 150 - 2000
		if rows[len(rows)-1].StartMS != wantOldest {
			t.Fatalf("oldest event StartMS = %d, want %d (event clock = recorder PTS - 150 ms)", rows[len(rows)-1].StartMS, wantOldest)
		}
		if got := h.waitHits(3); got != 3 {
			t.Fatalf("notifications = %d, want 3", got)
		}
	})
}

// Masking, a paused motion schedule and an unreachable threshold must still
// prevent both recording and events.
func TestMotionRegressionMaskScheduleAndThresholdStillBlock(t *testing.T) {
	cases := []struct {
		name string
		opt  motionRegOptions
		set  func(*motionRegHarness)
	}{
		{
			name: "masked",
			opt:  motionRegOptions{settings: `{"exclude":[[0,0,1,1]]}`},
		},
		{
			name: "schedule paused",
			opt:  motionRegOptions{},
			set:  func(h *motionRegHarness) { h.m.planMotion.Store(0) },
		},
		{
			name: "threshold too high",
			opt: motionRegOptions{cfgTweak: func(c *config.Config) {
				c.Motion.Threshold = 0.5
			}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newMotionRegHarness(t, tc.opt)
			if tc.set != nil {
				tc.set(h)
			}
			h.run(20, motionRegSeconds(10))
			if len(h.closed) != 0 {
				t.Fatalf("segments = %s, want none", motionRegIntervals(h.closed))
			}
			if files := h.files(); len(files) != 0 {
				t.Fatalf("files = %v, want none", files)
			}
			if got := h.m.events.Load(); got != 0 {
				t.Fatalf("fired events = %d, want 0", got)
			}
			if rows := h.eventRows(); len(rows) != 0 {
				t.Fatalf("event rows = %d, want 0", len(rows))
			}
			if got := h.waitHits(0); got != 0 {
				t.Fatalf("notifications = %d, want 0", got)
			}
		})
	}
}

// ---- Round 74 review (KJ-R74-010): paused schedule, expired-window high-water,
// waiting-key state/alert, AI target semantics and notification boundaries. ----

// A paused motion schedule must drop the previous frame and the confirmation
// streak. Pausing longer than MotionIdle and resuming with a frame that differs
// from the last sampled one (the old test's same-parity frame hid this) must not
// open a segment, an event or a notification.
func TestMotionRegressionPlanPauseClearsStaleConfirmation(t *testing.T) {
	t.Run("static resume after long pause opens nothing", func(t *testing.T) {
		h := newMotionRegHarness(t, motionRegOptions{
			beforeFrame: func(h *motionRegHarness, i int) {
				if i >= 43 && i <= 110 { // 21.5 s .. 55.0 s, > MotionIdle 20 s
					h.m.planMotion.Store(0)
				} else {
					h.m.planMotion.Store(-1)
				}
			},
		})
		// Motion through 21.0 s; the resumed frame at 55.5 s is static and
		// differs from the last sampled moving frame at 21.0 s.
		h.run(180, motionRegSeconds(21))
		segs := h.closed
		if len(segs) != 1 || segs[0].Reason != "idle" || segs[0].EndMS != h.ms(83) {
			t.Fatalf("segments = %s, want one idle segment closing at 41.5 s", motionRegIntervals(segs))
		}
		if files := h.files(); len(files) != 1 {
			t.Fatalf("files = %v, want 1 (a stale confirmation on resume must not open a segment)", files)
		}
		if got := h.m.events.Load(); got != 1 {
			t.Fatalf("fired events = %d, want 1", got)
		}
		if rows := h.eventRows(); len(rows) != 1 {
			t.Fatalf("event rows = %d, want 1", len(rows))
		}
		if got := h.waitHits(1); got != 1 {
			t.Fatalf("notifications = %d, want 1", got)
		}
	})

	t.Run("moving resume with a different frame needs reconfirmation", func(t *testing.T) {
		var present111, present112, present113 bool
		var events111, events112, events113 int64
		h := newMotionRegHarness(t, motionRegOptions{
			beforeFrame: func(h *motionRegHarness, i int) {
				if i >= 43 && i <= 110 {
					h.m.planMotion.Store(0)
				} else {
					h.m.planMotion.Store(-1)
				}
			},
			afterFrame: func(h *motionRegHarness, i int) {
				switch i {
				case 111:
					present111, events111 = h.m.det.Present(), h.m.events.Load()
				case 112:
					present112, events112 = h.m.det.Present(), h.m.events.Load()
				case 113:
					present113, events113 = h.m.det.Present(), h.m.events.Load()
				}
			},
		})
		// Motion through 90 s; the resumed frame at 55.5 s is the opposite
		// parity of the last sampled frame at 21.0 s, so a stale streak would
		// confirm it immediately.
		h.run(140, motionRegSeconds(90))
		if present111 || present112 || !present113 {
			t.Fatalf("present at 55.5/56.0/56.5 s = %v/%v/%v, want false/false/true (re-confirmation)", present111, present112, present113)
		}
		if events111 != 1 || events112 != 1 || events113 != 2 {
			t.Fatalf("events at 55.5/56.0/56.5 s = %d/%d/%d, want 1/1/2", events111, events112, events113)
		}
	})
}

// Runtime form of the expired-window high-water check: T triggers, T+20.5 s
// closes idle, a backward keyframe at T+19.9 s and a keyframe at T+21.0 s must
// not reopen the segment; new motion still opens one.
func TestMotionRegressionExpiredWindowBackwardPTS(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	h.run(43, motionRegSeconds(1)) // 21.5 s; last motion at T=1.0 s, idle close at T+20.5 s
	if len(h.closed) != 1 || h.closed[0].Reason != "idle" || h.closed[0].EndMS != h.ms(43) {
		t.Fatalf("segments = %s, want one idle close at 21.5 s (T+20.5 s)", motionRegIntervals(h.closed))
	}
	if st := h.stat(); st.Open {
		t.Fatalf("segment unexpectedly open after the idle close: %+v", st)
	}
	// Backward keyframe at T+19.9 s.
	h.rec.Write(h264IDRWithParams(h.lens, h.base.Add(20900*time.Millisecond).UnixMicro()))
	if st := h.stat(); st.Open {
		t.Fatalf("a backward keyframe at T+19.9 s revived the expired motion window: %+v", st)
	}
	// Keyframe at T+21.0 s.
	h.rec.Write(h264IDRWithParams(h.lens, h.base.Add(22000*time.Millisecond).UnixMicro()))
	if st := h.stat(); st.Open {
		t.Fatalf("a keyframe at T+21 s reopened the expired motion window: %+v", st)
	}
	if len(h.closed) != 1 {
		t.Fatalf("segments = %s, want still one", motionRegIntervals(h.closed))
	}
	// New motion starts a new window.
	h.r.NoteMotion(h.lens, h.base.Add(30*time.Second))
	h.rec.Write(h264IDRWithParams(h.lens, h.base.Add(30*time.Second).UnixMicro()))
	if st := h.stat(); !st.Open {
		t.Fatalf("new motion after the consumed window must open a segment: %+v", st)
	}
}

// A waiting-keyframe state of a motion recorder (cap/gap close with a live
// motion window) is keyframe_wait, not idle_by_mode, and the record-gap alert
// must expect it to write; the same stale recorder without the wait is idle by
// design and does not page.
func TestMotionRegressionWaitingKeyStateAndAlert(t *testing.T) {
	const now = int64(1_700_000_000_000)
	lens := store.Lens{ID: "cam1#1", Enabled: true, Record: true}
	obs := lensStateObs{hasFrame: true, lastFrameMS: now - 1000}
	waitStat := recorder.RecorderStats{Lens: "cam1#1", Mode: recorder.ModeMotion, WaitingKey: true}
	snap := computeLensState(lens, obs, waitStat, true, lensStateEnv{nowMS: now})
	if snap.State != store.LensStateKeyframeWait || snap.Reason != "waiting_keyframe" {
		t.Fatalf("waiting-key motion state = %q/%q, want keyframe_wait/waiting_keyframe (not idle_by_mode)", snap.State, snap.Reason)
	}
	idleStat := recorder.RecorderStats{Lens: "cam1#1", Mode: recorder.ModeMotion}
	snap = computeLensState(lens, obs, idleStat, true, lensStateEnv{nowMS: now})
	if snap.State != store.LensStateStreamAvailable || snap.Reason != "idle_by_mode" {
		t.Fatalf("idle motion state = %q/%q, want stream_available/idle_by_mode", snap.State, snap.Reason)
	}

	rt, st := alertTestRuntime(t)
	l, tnow := liveLensFixture(t, rt, st, 20*time.Minute)
	rt.recStatsOverride = func() []recorder.RecorderStats {
		return []recorder.RecorderStats{{
			Lens: l.ID, Mode: "motion", Open: false, Armed: false, WaitingKey: true,
			LastWriteMS: tnow.Add(-20 * time.Minute).UnixMilli(),
			LastVideoMS: tnow.Add(-20 * time.Minute).UnixMilli(),
		}}
	}
	if err := rt.checkAlerts(context.Background(), tnow); err != nil {
		t.Fatalf("check alerts: %v", err)
	}
	if open := openAlerts(t, st); len(open) != 1 || open[0].Kind != AlertRecordGap || open[0].Subject != l.ID {
		t.Fatalf("waiting-key motion lens alerts = %+v, want one record_gap", open)
	}

	rt2, st2 := alertTestRuntime(t)
	l2, tnow2 := liveLensFixture(t, rt2, st2, 20*time.Minute)
	rt2.recStatsOverride = func() []recorder.RecorderStats {
		return []recorder.RecorderStats{{
			Lens: l2.ID, Mode: "motion", Open: false, Armed: false, WaitingKey: false,
			LastWriteMS: tnow2.Add(-20 * time.Minute).UnixMilli(),
			LastVideoMS: tnow2.Add(-20 * time.Minute).UnixMilli(),
		}}
	}
	if err := rt2.checkAlerts(context.Background(), tnow2); err != nil {
		t.Fatalf("check alerts: %v", err)
	}
	if open := openAlerts(t, st2); len(open) != 0 {
		t.Fatalf("idle-by-mode motion lens paged: %+v", open)
	}
}

// In AI target mode, Present stays true through the 30 s event cooldown while
// fired is false: those keep-alives must not extend the bounded evidence
// window anchored by fired (NoteEvidence). A second fired event still opens its
// own bounded window.
func TestMotionRegressionAITargetsPresentDoesNotExtendEvidence(t *testing.T) {
	var present40 bool
	var targetMS40 int64
	var open40 bool
	h := newMotionRegHarness(t, motionRegOptions{
		mode: recorder.ModeAITargets,
		cfgTweak: func(c *config.Config) {
			c.Storage.RecordMode = recorder.ModeAITargets
			c.Storage.AITargetFallback = false
		},
		recTweak: func(o *recorder.Options) {
			o.AITargetPre = 5 * time.Second
			o.AITargetPost = 10 * time.Second
		},
		afterFrame: func(h *motionRegHarness, i int) {
			if i == 40 { // 20.0 s, inside the 30 s cooldown
				st := h.stat()
				present40, targetMS40, open40 = h.m.det.Present(), st.TargetMS, st.Open
			}
		},
	})
	h.run(120, motionRegSeconds(60)) // fires at 1 s and 31 s
	segs := h.closed
	if len(segs) != 2 {
		t.Fatalf("segments = %s, want 2 bounded evidence segments", motionRegIntervals(segs))
	}
	if segs[0].Reason != "idle" || segs[0].StartMS != h.ms(0) || segs[0].EndMS != h.ms(23) {
		t.Fatalf("first segment = %s, want 0.0..11.5 s idle (10 s post-roll after the 1 s fire)", motionRegIntervals(segs[:1]))
	}
	if segs[1].Reason != "idle" || segs[1].StartMS != h.ms(52) || segs[1].EndMS != h.ms(83) {
		t.Fatalf("second segment = %s, want 26.0..41.5 s idle (new bounded window from the 31 s fire)", motionRegIntervals(segs[1:]))
	}
	if !present40 || open40 || targetMS40 != h.ms(2) {
		t.Fatalf("at 20 s (inside cooldown): present=%v open=%v target_ms=%d, want present=true open=false target_ms=%d (Present must not extend evidence)",
			present40, open40, targetMS40, h.ms(2))
	}
	if got := h.m.events.Load(); got != 2 {
		t.Fatalf("fired events = %d, want 2", got)
	}
	rows := h.eventRows()
	if len(rows) != 2 {
		t.Fatalf("event rows = %d, want 2", len(rows))
	}
	// ListEvents returns newest first: rows[1] is the 1 s fire, rows[0] the 31 s fire.
	for _, tc := range []struct {
		name string
		row  store.Event
		at   time.Time
	}{
		{"first", rows[1], h.base.Add(time.Second)},
		{"second", rows[0], h.base.Add(31 * time.Second)},
	} {
		wantFrom := tc.at.UnixMilli() - 5000
		wantTo := tc.at.UnixMilli() + 10000
		if tc.row.EvidenceFromMS != wantFrom || tc.row.EvidenceToMS != wantTo {
			t.Fatalf("%s event evidence = %d..%d, want %d..%d (bounded 5 s pre / 10 s post)",
				tc.name, tc.row.EvidenceFromMS, tc.row.EvidenceToMS, wantFrom, wantTo)
		}
	}
	if got := h.waitHits(2); got != 2 {
		t.Fatalf("notifications = %d, want 2", got)
	}
	if st := h.stat(); st.TargetMS != h.ms(62) {
		t.Fatalf("target_ms after run = %d, want %d", st.TargetMS, h.ms(62))
	}
}

// In motion recording mode an AI target that does not move enough for the grid
// still starts and renews the motion window through NoteMotion (recordAIEvent),
// and the segment closes MotionIdle after the last AI sighting.
func TestMotionRegressionAIStaticTargetStartsAndRenewsMotionRecording(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{
		beforeFrame: func(h *motionRegHarness, i int) {
			// The AI sees a static person every 1 s from 1.0 s to 10.0 s.
			if i >= 2 && i <= 20 && i%2 == 0 {
				at := h.base.Add(time.Duration(i) * motionRegFrameStep)
				dets := []ai.Detection{{Class: 0, Score: 0.9, TrackID: 1, TrackFirstMS: at.UnixMilli() - 500}}
				h.r.recordAIEvent(&lensAI{lens: h.lens}, decode.Frame{RGB: motionRegRGB(i, false), W: 160, H: 90, At: at}, dets)
			}
		},
	})
	h.run(120, func(int) bool { return false }) // static frames only: pixel motion never fires
	if got := h.m.events.Load(); got != 0 {
		t.Fatalf("fired motion events = %d, want 0 (the scene is static)", got)
	}
	segs := h.closed
	if len(segs) != 1 {
		t.Fatalf("segments = %s, want one segment started and renewed by the AI target's NoteMotion", motionRegIntervals(segs))
	}
	s := segs[0]
	if s.Reason != "idle" || s.StartMS != h.ms(0) || s.EndMS != h.ms(61) {
		t.Fatalf("segment = %s, want 0.0..30.5 s idle (renewed through the 10 s sighting, closed 20 s later)", motionRegIntervals(segs))
	}
	if len(h.files()) != 1 {
		t.Fatalf("files = %v, want 1", h.files())
	}
}

// A non-zero per-lens notification cooldown suppresses the burst after the
// first notification while every event row is still recorded.
func TestMotionRegressionNotifyCooldownNonZero(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{cfgTweak: func(c *config.Config) {
		c.Notify.CooldownSec = 60
	}})
	h.run(190, motionRegSeconds(90)) // fires at 1, 31, 61 s
	if rows := h.eventRows(); len(rows) != 3 {
		t.Fatalf("event rows = %d, want 3 (notification cooldown must not drop events)", len(rows))
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1 (60 s notify cooldown suppresses the burst)", got)
	}
}

// The 15 s motion-event coalescing boundary: fires exactly 15 s apart start a
// new row (and notify once per event ID); fires 14 s apart keep extending one
// row and notify its single event ID once.
func TestMotionRegressionCoalesceBoundaryAndEventIDs(t *testing.T) {
	t.Run("15 s boundary starts a new row and a new event ID", func(t *testing.T) {
		h := newMotionRegHarness(t, motionRegOptions{settings: `{"motion":{"cooldown_sec":15}}`})
		h.run(160, motionRegSeconds(80)) // fires at 1, 16, 31, 46, 61, 76 s
		rows := h.eventRows()
		if len(rows) != 6 {
			t.Fatalf("event rows = %d, want 6 (every fire at the exact 15 s boundary starts a new row)", len(rows))
		}
		if got := h.waitHits(6); got != 6 {
			t.Fatalf("notifications = %d, want 6", got)
		}
		ids := h.notifiedIDs()
		if len(ids) != 6 {
			t.Fatalf("webhook ids = %v, want 6", ids)
		}
		seen := map[int64]bool{}
		for _, id := range ids {
			if id == 0 || seen[id] {
				t.Fatalf("webhook ids = %v, want six distinct event IDs", ids)
			}
			seen[id] = true
		}
		for _, r := range rows {
			if !seen[r.ID] {
				t.Fatalf("event row %d was not notified (ids %v)", r.ID, ids)
			}
		}
	})
	t.Run("14 s fires merge into one row and one event ID", func(t *testing.T) {
		h := newMotionRegHarness(t, motionRegOptions{settings: `{"motion":{"cooldown_sec":14}}`})
		h.run(160, motionRegSeconds(80)) // fires at 1, 15, 29, ..., 71 s
		rows := h.eventRows()
		if len(rows) != 1 {
			t.Fatalf("event rows = %d, want 1 (fires inside the 15 s coalescing window)", len(rows))
		}
		if got := h.waitHits(1); got != 1 {
			t.Fatalf("notifications = %d, want 1", got)
		}
		ids := h.notifiedIDs()
		if len(ids) != 1 || ids[0] != rows[0].ID {
			t.Fatalf("webhook ids = %v, row id = %d, want exactly that row notified once", ids, rows[0].ID)
		}
	})
}

// The weekly schedule's notify flag gates notifications only: events and
// recordings continue while the notify window is closed.
func TestMotionRegressionNotifyScheduleGate(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{
		beforeFrame: func(h *motionRegHarness, i int) {
			notify := i >= 100 // notify window opens at 50.0 s
			h.r.planMu.Lock()
			if h.r.plans == nil {
				h.r.plans = map[string]planState{}
			}
			h.r.plans[h.lens] = planState{Motion: true, AI: true, Notify: notify}
			h.r.planMu.Unlock()
		},
	})
	h.run(190, motionRegSeconds(90)) // fires at 1, 31, 61 s
	rows := h.eventRows()
	if len(rows) != 3 {
		t.Fatalf("event rows = %d, want 3 (the notify schedule must not drop events)", len(rows))
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1 (only the 61 s event is inside the notify window)", got)
	}
	ids := h.notifiedIDs()
	if len(ids) != 1 || ids[0] != rows[0].ID {
		t.Fatalf("delivered event ids = %v, want [%d] (the 61 s event inside the notify window)", ids, rows[0].ID)
	}
}

// ---- Round 74 review 2 (KJ-R74-010): stale decode notifications, plan pause
// without decoded frames, and notification boundaries/retries. ----

// A decode notification whose frame was sampled before ResetLens (its decode
// clock is T+200 ms, later than the old video PTS) is delivered after the
// reset. Even when a static keyframe follows, it must not reopen a segment.
// The same holds for a queued static-AI callback.
func TestMotionRegressionStaleDecodeNotificationAfterReset(t *testing.T) {
	setup := func(t *testing.T) *motionRegHarness {
		h := newMotionRegHarness(t, motionRegOptions{})
		h.run(40, motionRegSeconds(20)) // frames 0..20.0 s, all moving; last motion T=20.0 s
		if st := h.stat(); !st.Open {
			t.Fatalf("segment should be open before the reset: %+v", st)
		}
		h.rec.ResetLens(h.lens)
		if len(h.closed) != 1 || h.closed[0].Reason != "reset" {
			t.Fatalf("closed = %+v, want one reset close", motionRegIntervals(h.closed))
		}
		return h
	}
	t.Run("motion callback", func(t *testing.T) {
		h := setup(t)
		// The old decoded frame is delivered after ResetLens; its decode clock
		// is 200 ms after the old video PTS (T+200 ms).
		late := decode.Frame{RGB: motionRegRGB(1, true), W: 160, H: 90, At: h.base.Add(20200 * time.Millisecond)}
		h.r.handleMotionFrame(h.m, late)
		h.rec.Write(h264IDRWithParams(h.lens, h.base.Add(20600*time.Millisecond).UnixMicro()))
		if st := h.stat(); st.Open {
			t.Fatalf("an old-generation decode notification reopened a segment: %+v", st)
		}
	})
	t.Run("static AI callback", func(t *testing.T) {
		h := setup(t)
		at := h.base.Add(20200 * time.Millisecond)
		dets := []ai.Detection{{Class: 0, Score: 0.9, TrackID: 1, TrackFirstMS: at.UnixMilli() - 500}}
		h.r.recordAIEvent(&lensAI{lens: h.lens}, decode.Frame{RGB: motionRegRGB(1, false), W: 160, H: 90, At: at}, dets)
		h.rec.Write(h264IDRWithParams(h.lens, h.base.Add(20600*time.Millisecond).UnixMicro()))
		if st := h.stat(); st.Open {
			t.Fatalf("an old-generation static AI notification reopened a segment: %+v", st)
		}
	})
	t.Run("new generation with rolled-back clock reconfirms", func(t *testing.T) {
		h := setup(t)
		gen := h.rec.LensGeneration(h.lens)
		rolled := h.base.Add(-5 * time.Second)
		oldID := h.m.eventID.Load()
		need := h.m.det.Config().ConfirmFrames
		for i := 0; i <= 3+need; i++ {
			h.now = rolled.Add(time.Duration(i) * motionRegFrameStep)
			// A new view, static for four frames, then exactly need changes.
			x := 1 + max(i-3, 0)
			h.r.handleMotionFrame(h.m, decode.Frame{RGB: motionRegRGB(x, true), W: 160, H: 90, At: h.now, Gen: gen})
			h.rec.Write(h264IDRWithParams(h.lens, h.now.UnixMicro()))
			if i < 3+need && (h.stat().Open || h.m.det.Present() || len(h.eventRows()) != 1) {
				t.Fatalf("opened before reconfirmation at frame %d (need %d changes)", i, need)
			}
		}
		if !h.stat().Open || h.m.eventID.Load() == oldID || len(h.eventRows()) != 2 {
			t.Fatalf("fresh confirmation failed to open an independent event; old=%d now=%d open=%v", oldID, h.m.eventID.Load(), h.stat().Open)
		}
	})
	t.Run("new generation static AI callback opens", func(t *testing.T) {
		h := setup(t)
		gen := h.rec.LensGeneration(h.lens)
		at := h.base.Add(-5 * time.Second)
		dets := []ai.Detection{{Class: 0, Score: 0.9, TrackID: 1, TrackFirstMS: at.UnixMilli() - 500}}
		h.r.recordAIEvent(&lensAI{lens: h.lens}, decode.Frame{RGB: motionRegRGB(1, false), W: 160, H: 90, At: at, Gen: gen}, dets)
		h.rec.Write(h264IDRWithParams(h.lens, at.Add(400*time.Millisecond).UnixMicro()))
		if st := h.stat(); !st.Open {
			t.Fatalf("a new-generation static AI callback must open a segment: %+v", st)
		}
	})
}

// Re-exec the test binary as a tiny portable rawvideo subprocess. No shell,
// real media or platform-specific executable permissions are needed.
func TestMain(m *testing.M) {
	dir := os.Getenv("KJ_TEST_FIFO_DIR")
	if dir == "" || len(os.Args) < 2 || os.Args[1] != "-hide_banner" {
		os.Exit(m.Run())
	}
	s := bufio.NewScanner(os.Stdin)
	for s.Scan() {
		switch s.Text() {
		case "old":
			if os.WriteFile(filepath.Join(dir, "ready"), nil, 0600) != nil {
				os.Exit(2)
			}
			until := time.Now().Add(8 * time.Second)
			for {
				if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
					break
				}
				if time.Now().After(until) {
					os.Exit(3)
				}
				time.Sleep(time.Millisecond)
			}
			fmt.Print("OLDOLD")
		case "block":
			fmt.Print("ACK")
			time.Sleep(10 * time.Second)
		case "delta":
			fmt.Print("BAD")
		case "new":
			fmt.Print("NEW")
		}
	}
	os.Exit(0)
}

func generationDecoder(t *testing.T, dir string) *decode.Extractor {
	t.Helper()
	t.Setenv("KJ_TEST_FIFO_DIR", dir)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return decode.New(decode.Options{Width: 1, Height: 1, FFmpeg: bin})
}

// A real Extractor with a controllable stand-in for FFmpeg. One packet
// produces nothing, another produces two delayed RGB images. No association
// by packet count is possible. No real codec, network or camera is needed.
func TestGenerationExtractorDelayedOutput(t *testing.T) {
	for _, change := range []string{"reset", "mode-round-trip", "queued-before-start"} {
		t.Run(change, func(t *testing.T) {
			h := newMotionRegHarness(t, motionRegOptions{})
			h.rec.Write(h264IDRWithParams(h.lens, h.base.UnixMicro()))
			gen := func() uint64 { return h.rec.LensGeneration(h.lens) }
			old := gen()
			dir := t.TempDir()
			e := generationDecoder(t, dir)
			e.SetGenFunc(gen)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			e.Write([]byte("skip\n"), true)
			e.Write([]byte("old\n"), true)
			if change == "queued-before-start" {
				h.rec.ResetLens(h.lens)
			}
			e.Start(ctx)
			defer e.Close()
			for {
				if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("decoder did not receive old input")
				case <-time.After(5 * time.Millisecond):
				}
			}
			switch change {
			case "reset":
				h.rec.ResetLens(h.lens)
			case "mode-round-trip":
				h.rec.SetLensMode(h.lens, recorder.ModeAITargets)
				h.rec.SetLensMode(h.lens, recorder.ModeMotion)
			}
			if old == gen() {
				t.Fatal("missing generation cut")
			}
			if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				select {
				case f := <-e.Frames():
					if string(f.RGB) != "OLD" || f.Gen != old {
						t.Fatalf("delayed output %q stamped %d, want old %d", f.RGB, f.Gen, old)
					}
					h.r.handleMotionFrame(h.m, f)
				case <-ctx.Done():
					t.Fatal("delayed output never arrived")
				}
			}
			e.Write([]byte("delta\n"), false)
			e.Write([]byte("new\n"), true)
			select {
			case f := <-e.Frames():
				if string(f.RGB) != "NEW" || f.Gen != gen() || h.m.frames.Load() != 0 {
					t.Fatalf("invalid handoff: %q gen=%d stale frames accepted=%d", f.RGB, f.Gen, h.m.frames.Load())
				}
			case <-ctx.Done():
				t.Fatal("new key was lost")
			}
		})
	}
}

func TestGenerationBlockedDecoderRotation(t *testing.T) {
	e := generationDecoder(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e.Start(ctx)
	defer e.Close()
	check := func(rgb string, gen uint64) {
		t.Helper()
		select {
		case f := <-e.Frames():
			if string(f.RGB) != rgb || f.Gen != gen {
				t.Fatalf("got %q/%d want %q/%d", f.RGB, f.Gen, rgb, gen)
			}
		case <-ctx.Done():
			t.Fatal("blocked decoder failed to hand off to new key")
		}
	}
	e.WriteGen([]byte("block\n"), true, 2)
	check("ACK", 2)
	e.WriteGen(make([]byte, 2<<20), false, 2) // bigger than a pipe; child stopped reading
	e.WriteGen([]byte("delta\n"), false, 3)
	e.WriteGen([]byte("new\n"), true, 3)
	e.WriteGen([]byte("delta\n"), true, 2)
	check("NEW", 3)
}

type generationSource chan media.Frame

func (s generationSource) Run(ctx context.Context, emit func(media.Frame)) error {
	for {
		select {
		case f := <-s:
			emit(f)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
func (generationSource) Close() error { return nil }

func TestGenerationPumpCapturesBeforeIO(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	e := generationDecoder(t, t.TempDir())
	h.m.ext = e
	e.SetGenFunc(func() uint64 { return h.rec.LensGeneration(h.lens) })
	e.Start(h.r.ctx)
	defer e.Close()
	src := make(generationSource, 2)
	bus := hub.New(hub.Options{Logger: h.r.log, QueueSize: 8})
	defer bus.Close()
	bus.Register("cam1", func() (hub.Upstream, error) { return src, nil })
	sub, err := bus.Subscribe("cam1", h.lens)
	if err != nil {
		t.Fatal(err)
	}
	c := h.r.cams["cam1"]
	c.sub, c.lenses, c.done = sub, []string{h.lens}, make(chan struct{})
	go h.r.consume(c)
	defer func() {
		sub.Close()
		select {
		case <-c.done:
		case <-time.After(3 * time.Second):
			t.Error("pump stuck")
		}
	}()
	// pipeFrame runs between recorder.Write and the decoder. Keep it parked
	// there until we observe the first writer, then cut the generation.
	h.r.pipeMu.Lock()
	unlock := sync.OnceFunc(h.r.pipeMu.Unlock)
	defer unlock()
	f := media.Frame{Lens: h.lens, Keyframe: true, Codec: media.CodecH264, PTS: h.base.UnixMicro(), Data: []byte("new\n")}
	src <- f
	// The same map is replaced under Runtime.mu by detection toggles.
	h.r.mu.Lock()
	c.motions = map[string]*lensMotion{h.lens: h.m}
	h.r.mu.Unlock()
	deadline := time.Now().Add(3 * time.Second)
	for len(h.rec.Stats()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("pump did not write")
		}
		time.Sleep(time.Millisecond)
	}
	old := h.rec.LensGeneration(h.lens)
	h.rec.ResetLens(h.lens)
	unlock()
	for i, want := range []uint64{old, h.rec.LensGeneration(h.lens)} {
		if i == 1 {
			f.PTS += 500000
			src <- f
			// This time the initial hub reset has definitely finished.
			h.r.mu.Lock()
			c.motions = map[string]*lensMotion{h.lens: h.m}
			h.r.mu.Unlock()
		}
		select {
		case got := <-e.Frames():
			if got.Gen != want || string(got.RGB) != "NEW" {
				t.Fatalf("pump step %d: got %q gen=%d want=%d", i, got.RGB, got.Gen, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("pump stalled at %d", i)
		}
	}
}

func TestGenerationPreviewAndLateOffer(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	a := &lensAI{r: h.r, lens: h.lens, wake: make(chan struct{}, 1)}
	h.m.ai = a
	old := decode.Frame{RGB: motionRegRGB(0, true), W: 160, H: 90, At: h.base, Gen: h.rec.LensGeneration(h.lens)}
	h.r.handleMotionFrame(h.m, old)
	if _, err := h.r.PreviewJPEG(h.lens); err != nil {
		t.Fatal(err)
	}
	h.rec.ResetLens(h.lens)
	if b, err := h.r.PreviewJPEG(h.lens); err != ErrPreviewNotReady || len(b) != 0 {
		t.Errorf("retired preview: bytes=%d err=%v", len(b), err)
	}
	next := old
	next.Gen = h.rec.LensGeneration(h.lens)
	next.At = h.base.Add(-time.Second)
	next.RGB = motionRegRGB(1, true)
	h.r.handleMotionFrame(h.m, next)
	fresh := a.latest.Load()
	var moved motion.Bits
	moved.Set(0)
	a.offer(old, moved, true)
	h.r.handleMotionFrame(h.m, old)
	if fresh == nil || a.latest.Load() != fresh || fresh.f.Gen != next.Gen || h.m.lastFrame.Load().At != next.At || a.lastMoveMS.Load() != 0 || h.m.frames.Load() != 2 {
		t.Fatal("retired picture replaced fresh input, snapshot or movement")
	}
	if b, err := h.r.PreviewJPEG(h.lens); err != nil || len(b) == 0 {
		t.Fatal("fresh preview missing")
	}
}

func TestGenerationResetWhilePreparingMotionEvent(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	motionEventNow = func() time.Time { h.rec.ResetLens(h.lens); return h.now }
	h.run(2, motionRegSeconds(1))
	if h.rec.LensGeneration(h.lens) == 0 {
		t.Fatal("event path never reached")
	}
	if len(h.eventRows()) != 0 || h.waitHits(0) != 0 || h.m.eventID.Load() != 0 || len(h.r.autoCoverCh) != 0 {
		t.Fatal("retired event persisted across reset")
	}
}

func TestGenerationInferenceAcrossReset(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	h.rec.Write(h264IDRWithParams(h.lens, h.base.UnixMicro()))
	a := &lensAI{lens: h.lens, r: h.r, tracker: track.New(), static: &staticFilter{}, wake: make(chan struct{}, 1)}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithTimeout(h.r.ctx, 5*time.Second)
	go func() {
		defer close(done)
		h.r.sampleAI(a, time.Hour, func(*ai.Detector, []byte, int, int) ([]ai.Detection, error) {
			select {
			case started <- struct{}{}:
			case <-ctx.Done():
				return nil, nil
			}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, nil
			}
			return []ai.Detection{{Class: 0, Score: .95, Box: ai.Box{X: .2, Y: .2, W: .3, H: .4}}}, nil
		})
	}()
	defer func() { cancel(); a.stop(); <-done }()
	for i := 0; i < 5; i++ {
		at := h.base.Add(time.Duration(i) * motionRegFrameStep)
		a.offer(decode.Frame{RGB: motionRegRGB(0, false), W: 160, H: 90, At: at, Gen: h.rec.LensGeneration(h.lens)}, motion.Bits{}, false)
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("no inference")
		}
		if i == 1 {
			// Reset must finish while the second old inference is still
			// blocked. A timeout inside the stub cannot release a false pass.
			h.rec.ResetLens(h.lens)
			if ctx.Err() != nil {
				t.Fatal("reset waited for inference")
			}
		}
		if i == 2 || i == 3 {
			if rows := h.eventRows(); len(rows) != 0 || a.eventID.Load() != 0 || a.events.Load() != 0 || a.lastTargetMS.Load() != 0 || h.waitHits(0) != 0 {
				t.Fatalf("before fresh second hit (step %d): rows=%d id=%d", i, len(rows), a.eventID.Load())
			}
			h.rec.Write(h264IDRWithParams(h.lens, at.UnixMicro()))
			if h.stat().Open {
				t.Fatalf("opened before fresh confirmation (step %d)", i)
			}
		}
		if i == 4 {
			h.rec.Write(h264IDRWithParams(h.lens, at.UnixMicro()))
			rows := h.eventRows()
			if len(rows) != 1 || h.waitHits(1) != 1 || h.notifiedIDs()[0] != rows[0].ID || !h.stat().Open || a.events.Load() != 1 {
				t.Fatal("fresh static target lost")
			}
			if rows[0].FirstSeenMS != h.base.Add(2*motionRegFrameStep).UnixMilli() {
				t.Fatalf("tracker did not start at fresh hit: first_seen=%d", rows[0].FirstSeenMS)
			}
			break
		}
		select {
		case release <- struct{}{}:
		case <-ctx.Done():
			t.Fatal("inference stalled")
		}
	}
}

func TestGenerationQueuedAIAndSupplement(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{})
	a := &lensAI{lens: h.lens, r: h.r, tracker: track.New(), still: newStillTracker(), static: &staticFilter{}, wake: make(chan struct{}, 1), supp: time.Hour}
	makeFrame := func() decode.Frame {
		return decode.Frame{RGB: motionRegRGB(0, false), W: 160, H: 90, At: h.base, Gen: h.rec.LensGeneration(h.lens)}
	}
	// A queued moving picture must not start inference. The fresh, still
	// picture must get its own supplement slot and its own two-pass state.
	old := makeFrame()
	a.offer(old, motion.Bits{}, false)
	a.floorAt = time.Now()
	box := ai.Detection{Class: 0, Score: .95, Box: ai.Box{X: .2, Y: .2, W: .3, H: .4}}
	if hits, _ := a.floorConfirm([]ai.Detection{box}, time.Now(), h.base.UnixMilli()); len(hits) > 0 {
		t.Fatal("first hit confirmed")
	}
	h.rec.ResetLens(h.lens)
	done := make(chan struct{})
	var inspected atomic.Int64
	go func() {
		defer close(done)
		h.r.sampleAI(a, time.Hour, func(*ai.Detector, []byte, int, int) ([]ai.Detection, error) {
			inspected.Add(1)
			return []ai.Detection{box}, nil
		})
	}()
	defer func() { a.stop(); <-done }()
	until := time.Now().Add(4 * time.Second)
	for a.counts.replaced.Load() == 0 {
		if inspected.Load() > 0 || time.Now().After(until) {
			t.Fatal("old pending frame not retired")
		}
		time.Sleep(time.Millisecond)
	}
	a.offer(makeFrame(), motion.Bits{}, true)
	for a.counts.floorNew.Load() == 0 {
		if a.events.Load() != 0 || time.Now().After(until) {
			t.Fatal("supplement inherited old confirmation or deadline")
		}
		time.Sleep(time.Millisecond)
	}
	if inspected.Load() != 1 || a.counts.offers.Load() != 2 || a.frames.Load() != 1 || a.counts.inferOK.Load() != 1 || a.counts.replaced.Load() != 1 || a.events.Load() != 0 {
		t.Fatal("retired frame broke accounting")
	}
}

func TestGenerationRuntimeSideEffects(t *testing.T) {
	for _, path := range []string{"motion", "ai", "rule"} {
		t.Run(path, func(t *testing.T) {
			h := newMotionRegHarness(t, motionRegOptions{mode: recorder.ModeAITargets})
			h.rec.Write(h264IDRWithParams(h.lens, h.base.UnixMicro()))
			old := h.rec.LensGeneration(h.lens)
			a := &lensAI{lens: h.lens, wake: make(chan struct{}, 1)}
			h.m.ai = a
			h.now = h.base.Add(time.Second)
			f := decode.Frame{RGB: motionRegRGB(0, false), W: 160, H: 90, At: h.now, Gen: old}
			dets := []ai.Detection{{Class: 0, Score: 0.95, TrackID: 7}}
			release, done := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(done)
				<-release
				switch path {
				case "motion":
					for i := 0; i < 6; i++ {
						f.RGB = motionRegRGB(i, true)
						h.r.handleMotionFrame(h.m, f)
					}
				case "ai":
					h.r.recordAIEvent(a, f, dets)
				case "rule":
					h.r.recordRuleEvents(a, f, dets, []rules.Trigger{{Rule: rules.Rule{Kind: "dwell"}, TrackID: 7}})
				}
			}()
			h.rec.ResetLens(h.lens)
			close(release)
			<-done
			h.rec.Write(h264IDRWithParams(h.lens, h.now.UnixMicro()))
			rows, hits := h.eventRows(), h.waitHits(0)
			if len(rows) != 0 || hits != 0 || h.stat().Open || h.m.frames.Load() != 0 || h.m.eventID.Load() != 0 || a.eventID.Load() != 0 || a.latest.Load() != nil || a.lastTargetMS.Load() != 0 || len(h.r.autoCoverCh) != 0 || h.m.lastFrame.Load() != nil {
				t.Fatalf("stale callback: rows=%d notices=%v open=%v motionID=%d aiID=%d accepted=%d", len(rows), h.notifiedIDs(), h.stat().Open, h.m.eventID.Load(), a.eventID.Load(), h.m.frames.Load())
			}
		})
	}
	t.Run("independent static AI sighting", func(t *testing.T) {
		h := newMotionRegHarness(t, motionRegOptions{})
		a := &lensAI{lens: h.lens}
		at := h.base
		fire := func() {
			h.r.recordAIEvent(a, decode.Frame{RGB: motionRegRGB(0, false), W: 160, H: 90, At: at, Gen: h.rec.LensGeneration(h.lens)}, []ai.Detection{{Class: 0, Score: 0.95, TrackID: 7}})
		}
		fire()
		id := a.eventID.Load()
		h.rec.ResetLens(h.lens)
		at = at.Add(-time.Second)
		fire()
		h.rec.Write(h264IDRWithParams(h.lens, at.UnixMicro()))
		if a.eventID.Load() == id || len(h.eventRows()) != 2 || !h.stat().Open {
			t.Fatalf("AI merged across reset: first=%d second=%d open=%v", id, a.eventID.Load(), h.stat().Open)
		}
	})
	t.Run("recording off still detects", func(t *testing.T) {
		h := newMotionRegHarness(t, motionRegOptions{})
		h.rec.SetLens(h.lens, false)
		h.run(8, motionRegSeconds(4))
		if len(h.eventRows()) != 1 || h.waitHits(1) != 1 || len(h.rec.Stats()) != 0 {
			t.Fatal("recording switch suppressed legitimate detection or created a recorder")
		}
	})
}

// The motion schedule closes and reopens while no decoded frame reaches the
// loop at all. The first resumed frame differs from the last sampled one and
// the rest is static: the whole pause window must be recognised (the stale
// confirmation dropped) so nothing opens, fires or notifies.
func TestMotionRegressionPlanPauseWithoutFrames(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{
		afterFrame: func(h *motionRegHarness, i int) {
			if i == 40 { // last moving frame at 20.0 s: close the motion schedule
				h.r.planMu.Lock()
				h.r.plans = map[string]planState{h.lens: {Motion: false, AI: true, Notify: true}}
				h.r.planMu.Unlock()
				h.r.applyPlans()
			}
		},
		beforeFrame: func(h *motionRegHarness, i int) {
			if i == 151 { // 75.5 s: the schedule opens again
				h.r.planMu.Lock()
				h.r.plans[h.lens] = planState{Motion: true, AI: true, Notify: true}
				h.r.planMu.Unlock()
				h.r.applyPlans()
			}
		},
	})
	// Frames 20.5..75.0 s are not decoded at all: the loop never processes a
	// paused frame. The first resumed frame (75.5 s) is a different picture
	// than the last sample (20.0 s), then the scene is static.
	h.runFiltered(200, func(i int) bool { return i >= 41 && i <= 150 }, motionRegSeconds(20))
	segs := h.closed
	if len(segs) != 1 || segs[0].Reason != "gap" || segs[0].EndMS != h.ms(40) {
		t.Fatalf("segments = %s, want one gap close at 20.0 s", motionRegIntervals(segs))
	}
	if files := h.files(); len(files) != 1 {
		t.Fatalf("files = %v, want 1 (the paused resume must not open a segment)", files)
	}
	if got := h.m.events.Load(); got != 1 {
		t.Fatalf("fired events = %d, want 1", got)
	}
	if rows := h.eventRows(); len(rows) != 1 {
		t.Fatalf("event rows = %d, want 1", len(rows))
	}
	if got := h.waitHits(1); got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
}

// The per-lens notification cooldown re-allows delivery exactly at the
// boundary (the comparison is strict <), and refuses just before it.
func TestReserveNotifySlotCooldownBoundary(t *testing.T) {
	rt, _ := alertTestRuntime(t)
	t0 := time.Now()
	const cd = 60 * time.Second
	const lens = "cam1#1"
	if !rt.reserveNotifySlot(lens, cd, t0) {
		t.Fatal("first notification slot must be allowed")
	}
	if rt.reserveNotifySlot(lens, cd, t0.Add(cd-time.Millisecond)) {
		t.Fatal("a slot inside the cooldown must be refused")
	}
	if !rt.reserveNotifySlot(lens, cd, t0.Add(cd)) {
		t.Fatal("a slot at the exact cooldown boundary must be allowed again")
	}
	if rt.reserveNotifySlot(lens, cd, t0.Add(2*cd-time.Millisecond)) {
		t.Fatal("the second cooldown must be refused before its boundary")
	}
	if !rt.reserveNotifySlot(lens, cd, t0.Add(2*cd)) {
		t.Fatal("the second cooldown boundary must be allowed again")
	}
}

// A webhook that fails once is retried; the retry counts as an attempt and the
// single successful delivery carries the event ID once.
func TestMotionRegressionWebhookRetryVsSuccess(t *testing.T) {
	h := newMotionRegHarness(t, motionRegOptions{webhookFailFirst: 1})
	h.run(10, motionRegSeconds(2)) // fire at 1.0 s; one event row
	rows := h.eventRows()
	if len(rows) != 1 {
		t.Fatalf("event rows = %d, want 1", len(rows))
	}
	ids := h.waitSuccesses(1)
	if len(ids) != 1 || ids[0] != rows[0].ID {
		t.Fatalf("successful deliveries = %v, want [%d]", ids, rows[0].ID)
	}
	if got := h.attemptsFor(rows[0].ID); got != 2 {
		t.Fatalf("attempts for event %d = %d, want 2 (one failed attempt + one retry success)", rows[0].ID, got)
	}
	if got := h.successesFor(rows[0].ID); got != 1 {
		t.Fatalf("successes for event %d = %d, want 1", rows[0].ID, got)
	}
}
