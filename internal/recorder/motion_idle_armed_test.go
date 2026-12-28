package recorder

import (
	"bytes"
	"runtime"
	"sync"
	"testing"
	"time"

	"kanjia/internal/media"
)

// A reset may already have picked a writer while another operation still
// owns its mutex. Detaching it at that point must also carry the boundary.
func TestGenerationResetQueuedBehindWriter(t *testing.T) {
	for _, all := range []bool{false, true} {
		name := "lens"
		if all {
			name = "all"
		}
		t.Run(name, func(t *testing.T) {
			const lens = "cam#1"
			m := NewManager(Options{Root: t.TempDir()})
			defer m.Close()
			m.SetLensMode(lens, ModeMotion)
			at := time.Now()
			key := keyframeWithParams(at.UnixMicro())
			key.Lens = lens
			m.Write(key)
			old := m.LensGeneration(lens)
			writer := m.recs[lens]
			writer.mu.Lock()
			unlock := sync.OnceFunc(writer.mu.Unlock)
			defer unlock()
			reset, disabled := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(reset)
				if all {
					m.Reset()
				} else {
					m.ResetLens(lens)
				}
			}()
			buf := make([]byte, 512<<10)
			until := time.Now().Add(3 * time.Second)
			for !bytes.Contains(buf[:runtime.Stack(buf, true)], []byte("(*Recorder).reset(")) {
				if time.Now().After(until) {
					t.Fatal("reset did not reach writer")
				}
				time.Sleep(time.Millisecond)
			}
			beforeOff := m.LensGeneration(lens)
			if beforeOff != old || m.LensStreamStart(lens) > old {
				t.Fatal("published new stream while old writer still owned its buffers")
			}
			go func() { defer close(disabled); m.SetLens(lens, false) }()
			for beforeOff == m.LensGeneration(lens) {
				if time.Now().After(until) {
					t.Fatal("disable blocked by writer")
				}
				time.Sleep(time.Millisecond)
			}
			m.SetLens(lens, true)
			m.Write(key)
			fresh, cut := m.LensGeneration(lens), m.LensStreamStart(lens)
			unlock()
			for _, ch := range []chan struct{}{reset, disabled} {
				select {
				case <-ch:
				case <-time.After(3 * time.Second):
					t.Fatal("deadlock")
				}
			}
			if cut <= old || cut >= fresh || m.LensGeneration(lens) != fresh || m.LensStreamStart(lens) != cut {
				t.Fatalf("lost or repeated reset: old=%d fresh=%d cut=%d final=%d/%d", old, fresh, cut, m.LensGeneration(lens), m.LensStreamStart(lens))
			}
			m.NoteMotionGen(lens, at, old)
			key.PTS += 500000
			m.Write(key)
			if managerStat(t, m, lens).Open {
				t.Fatal("old callback revived replacement")
			}
			m.NoteMotionGen(lens, at.Add(time.Second), fresh)
			key.PTS += 500000
			m.Write(key)
			if !managerStat(t, m, lens).Open {
				t.Fatal("replacement lost its own generation")
			}
			m.SetLens(lens, false)
			if m.LensStreamStart(lens) != cut {
				t.Fatal("old reset leaked into another disable")
			}
		})
	}
}

// Two reconnects select the same writer. A policy change can win the writer
// lock first; only completed reconnects may consume the pending boundaries.
func TestGenerationPendingResetsAcrossPolicy(t *testing.T) {
	for _, finish := range []bool{false, true} {
		const lens = "cam#1"
		m := NewManager(Options{Root: t.TempDir()})
		m.SetLensMode(lens, ModeAITargets)
		key := keyframeWithParams(time.Now().UnixMicro())
		key.Lens = lens
		m.Write(key)
		writer := m.recs[lens]
		clock := m.lensClock(lens)
		clock.queueReset()
		clock.queueReset()
		m.SetLensTargetWindow(lens, time.Second, 2*time.Second)
		if m.LensStreamStart(lens) != 0 {
			t.Fatal("policy edit published a queued reset")
		}
		writer.Reset("reset")
		if finish {
			writer.Reset("reset")
		}
		cut := m.LensGeneration(lens)
		if m.LensStreamStart(lens) != cut {
			t.Fatal("completed reset did not advance stream")
		}
		m.SetLens(lens, false)
		if !finish {
			cut++
		}
		if m.LensStreamStart(lens) != cut {
			t.Fatalf("finish=%v: stream start=%d want %d", finish, m.LensStreamStart(lens), cut)
		}
		m.Close()
	}
}

// Round 74: motion-mode armed/expiry regression.
//
// The runtime now calls NoteMotion on every confirmed motion frame (not only
// on the cooldown-gated event), so NoteMotion happens while a segment is open.
// NoteMotion sets armed=true. When the segment later closes because the picture
// went quiet, the spent trigger must be consumed: otherwise the next keyframe
// opens a one-frame segment and immediately closes it. At the same time a
// trigger that is still fresh (gap shorter than MotionIdle, rotation, cap) must
// keep opening the next segment.

func motionArmedRecorder(t *testing.T, tweak func(*Options)) (*Recorder, *[]SegmentInfo) {
	t.Helper()
	closed := &[]SegmentInfo{}
	opt := Options{Root: t.TempDir()}
	if tweak != nil {
		tweak(&opt)
	}
	opt.apply()
	opt.OnSegment = func(info SegmentInfo) { *closed = append(*closed, info) }
	r := NewRecorder(opt, "cam#1", "cam", "1")
	r.mode = ModeMotion
	return r, closed
}

// Quiet for MotionIdle: the close consumes the trigger and later keyframes do
// not open a spurious segment.
func TestMotionIdleCloseConsumesExpiredArm(t *testing.T) {
	r, closed := motionArmedRecorder(t, nil)
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)

	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	if err := r.Write(interFrame(base + sec)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if r.seg == nil || r.armed {
		t.Fatalf("segment open=%v armed=%v, want open and disarmed after takeHold", r.seg != nil, r.armed)
	}
	// Keep-alive while the segment is open (what the runtime now does on every
	// confirmed motion frame).
	r.NoteMotion(time.UnixMicro(base + 2*sec))
	if !r.armed {
		t.Fatal("NoteMotion during an open segment must arm the recorder")
	}
	for i := int64(3); i <= 23; i++ {
		f := interFrame(base + i*sec)
		if i%2 == 1 {
			f = keyframeWithParams(base + i*sec)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "idle" {
		t.Fatalf("closed = %+v, want one idle close at 23 s", *closed)
	}
	if r.armed {
		t.Fatal("the idle close must consume the expired motion trigger")
	}
	// Multiple later keyframes: nothing may open.
	for i := int64(24); i <= 27; i++ {
		if err := r.Write(keyframeWithParams(base + i*sec)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		if r.seg != nil {
			t.Fatalf("keyframe at %d s opened a spurious segment", i)
		}
	}
	if len(*closed) != 1 {
		t.Fatalf("closed = %+v, want still one segment", *closed)
	}
}

// A fresh trigger after the idle close still opens a segment.
func TestMotionIdleCloseThenFreshTriggerOpens(t *testing.T) {
	r, closed := motionArmedRecorder(t, nil)
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)

	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	if err := r.Write(interFrame(base + sec)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base + 2*sec))
	for i := int64(3); i <= 23; i++ {
		f := interFrame(base + i*sec)
		if i%2 == 1 {
			f = keyframeWithParams(base + i*sec)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "idle" {
		t.Fatalf("closed = %+v, want one idle close", *closed)
	}
	// New motion after the idle close: fresh arming, next keyframe opens.
	r.NoteMotion(time.UnixMicro(base + 24*sec))
	if err := r.Write(keyframeWithParams(base + 25*sec)); err != nil {
		t.Fatalf("write fresh keyframe: %v", err)
	}
	if r.seg == nil {
		t.Fatal("a fresh trigger after the idle close must open a segment")
	}
	if r.seg.startMS > (base+25*sec)/1000 {
		t.Fatalf("segment starts at %d ms, want it to cover the 25 s trigger frame", r.seg.startMS)
	}
}

// A frame gap past GapLimit with the trigger already older than MotionIdle:
// the gap close plus the expired trigger must not open a segment.
func TestMotionGapExpiredTriggerDoesNotOpenSegment(t *testing.T) {
	r, closed := motionArmedRecorder(t, nil)
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)

	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	if err := r.Write(interFrame(base + sec)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base + 2*sec)) // armed while the segment is open
	// 22 s later: gap > GapLimit (15 s) and the trigger is expired (22 s > 20 s).
	if err := r.Write(keyframeWithParams(base + 23*sec)); err != nil {
		t.Fatalf("write gap keyframe: %v", err)
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "gap" {
		t.Fatalf("closed = %+v, want one gap close", *closed)
	}
	if r.seg != nil {
		t.Fatal("an expired trigger after a gap must not open a segment")
	}
	if r.armed {
		t.Fatal("the expired trigger must be consumed on the gap frame")
	}
	for i := int64(24); i <= 26; i++ {
		if err := r.Write(keyframeWithParams(base + i*sec)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		if r.seg != nil {
			t.Fatalf("keyframe at %d s opened a spurious segment", i)
		}
	}
}

// A gap with a still-fresh trigger (gap > GapLimit but < MotionIdle since the
// last NoteMotion) must keep the trigger so the new keyframe resumes recording.
func TestMotionGapFreshTriggerStillOpens(t *testing.T) {
	r, closed := motionArmedRecorder(t, nil)
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)

	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	if err := r.Write(interFrame(base + sec)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base + 2*sec)) // armed while open, still fresh at 17 s
	if err := r.Write(keyframeWithParams(base + 17*sec)); err != nil {
		t.Fatalf("write gap keyframe: %v", err)
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "gap" {
		t.Fatalf("closed = %+v, want one gap close", *closed)
	}
	if r.seg == nil {
		t.Fatal("a fresh trigger across a gap must open the next segment")
	}
	if r.seg.startMS != (base+17*sec)/1000 {
		t.Fatalf("segment starts at %d ms, want %d ms", r.seg.startMS, (base+17*sec)/1000)
	}
	if err := r.Write(interFrame(base + 18*sec)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if r.seg == nil {
		t.Fatal("the resumed segment must stay open while motion continues")
	}
}

// Rotation closes and reopens on the same keyframe; the trigger must not be
// lost and the later idle close must still consume it.
func TestMotionRotateKeepsTriggerAndIdleConsumes(t *testing.T) {
	r, closed := motionArmedRecorder(t, func(o *Options) { o.Target = 5 * time.Second })
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)

	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	for i := int64(1); i <= 12; i++ {
		r.NoteMotion(time.UnixMicro(base + i*sec)) // continuous motion, armed while open
		f := interFrame(base + i*sec)
		if i%2 == 1 {
			f = keyframeWithParams(base + i*sec)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	reasons := map[string]int{}
	for _, s := range *closed {
		reasons[s.Reason]++
	}
	if reasons["rotate"] < 1 {
		t.Fatalf("closed = %+v, want at least one rotate close", *closed)
	}
	if r.seg == nil {
		t.Fatal("rotation must leave a segment open while motion continues")
	}
	// Stop motion: 20 s after the last NoteMotion (12 s) the segment closes idle
	// at 33 s and consumes the trigger; later keyframes must not open.
	for i := int64(13); i <= 33; i++ {
		f := interFrame(base + i*sec)
		if i%2 == 1 {
			f = keyframeWithParams(base + i*sec)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	last := (*closed)[len(*closed)-1]
	if last.Reason != "idle" || last.EndMS != (base+33*sec)/1000 {
		t.Fatalf("last close = %+v, want idle at 33 s", last)
	}
	if r.armed {
		t.Fatal("idle close must consume the trigger after rotation")
	}
	for i := int64(34); i <= 36; i++ {
		if err := r.Write(keyframeWithParams(base + i*sec)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		if r.seg != nil {
			t.Fatalf("keyframe at %d s opened a spurious segment", i)
		}
	}
}

// A trigger waiting for its first decodable keyframe must open at 19.9 s and
// exactly 20.0 s after the motion, and must give up at 20.1 s (MotionIdle is
// a strict > comparison on pts - motionUS).
func TestMotionKeyframeWaitBoundary(t *testing.T) {
	cases := []struct {
		name     string
		after    time.Duration
		wantOpen bool
	}{
		{"19.9s", 19900 * time.Millisecond, true},
		{"20.0s", 20 * time.Second, true},
		{"20.1s", 20100 * time.Millisecond, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, closed := motionArmedRecorder(t, nil)
			base := time.Now().UnixMicro()
			r.NoteMotion(time.UnixMicro(base))
			at := base + tc.after.Microseconds()
			if err := r.Write(keyframeWithParams(at)); err != nil {
				t.Fatalf("write: %v", err)
			}
			if tc.wantOpen {
				if r.seg == nil {
					t.Fatalf("keyframe %v after motion must open a segment", tc.after)
				}
				if r.seg.startMS != at/1000 {
					t.Fatalf("segment starts at %d, want the keyframe %d", r.seg.startMS, at/1000)
				}
			} else {
				if r.seg != nil {
					t.Fatalf("keyframe %v after motion must not open a segment", tc.after)
				}
				if r.armed {
					t.Fatal("expired trigger must be consumed")
				}
			}
			_ = closed
		})
	}
}

// Same 19.9 / 20.0 / 20.1 s boundary after a cap close cleared armed: the live
// motion window itself (not just armed) must keep the next keyframe able to
// open a segment until MotionIdle expires.
func TestMotionFreshWindowAfterCapBoundary(t *testing.T) {
	cases := []struct {
		name     string
		after    time.Duration
		wantOpen bool
	}{
		{"19.9s", 19900 * time.Millisecond, true},
		{"20.0s", 20 * time.Second, true},
		{"20.1s", 20100 * time.Millisecond, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, closed := motionArmedRecorder(t, func(o *Options) { o.MaxSegmentBytes = 1200 })
			base := time.Now().UnixMicro()
			if err := r.Write(keyframeWithParams(base)); err != nil {
				t.Fatalf("write keyframe: %v", err)
			}
			r.NoteMotion(time.UnixMicro(base))
			for k := int64(1); k <= 10 && len(*closed) == 0; k++ {
				if err := r.Write(interFrame(base + k*100_000)); err != nil {
					t.Fatalf("write cap fill: %v", err)
				}
			}
			if len(*closed) != 1 || (*closed)[0].Reason != "cap" {
				t.Fatalf("closed = %+v, want one cap close", *closed)
			}
			if r.seg != nil {
				t.Fatal("the tiny byte ceiling did not close the segment")
			}
			if r.armed {
				t.Fatal("armed should be false after takeHold and the cap close")
			}
			at := base + tc.after.Microseconds()
			if err := r.Write(keyframeWithParams(at)); err != nil {
				t.Fatalf("write boundary keyframe: %v", err)
			}
			if tc.wantOpen {
				if r.seg == nil {
					t.Fatalf("keyframe %v after the last motion must reopen a segment", tc.after)
				}
				if r.seg.startMS != at/1000 {
					t.Fatalf("segment starts at %d, want the keyframe %d", r.seg.startMS, at/1000)
				}
			} else {
				if r.seg != nil {
					t.Fatalf("keyframe %v after the last motion must not reopen a segment", tc.after)
				}
			}
		})
	}
}

// One trigger followed by repeated cap closes must keep recording until the
// quiet window expires (20 s), instead of stopping at the first cap close.
func TestMotionCapRepeatedKeepsRecordingUntilExpiry(t *testing.T) {
	r, closed := motionArmedRecorder(t, func(o *Options) { o.MaxSegmentBytes = 1200 })
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)
	r.NoteMotion(time.UnixMicro(base))
	for i := int64(0); i <= 30; i++ {
		if err := r.Write(keyframeWithParams(base + i*sec)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	segs := *closed
	if len(segs) < 3 {
		t.Fatalf("closed = %+v, want several cap segments across the 20 s window", segs)
	}
	caps := 0
	for _, s := range segs {
		if s.Reason == "cap" {
			caps++
		}
	}
	if caps < 2 {
		t.Fatalf("cap closes = %d, want >= 2", caps)
	}
	last := segs[len(segs)-1]
	if last.EndMS < (base+20*sec)/1000 || last.EndMS > (base+21*sec)/1000 {
		t.Fatalf("last segment ends at %d ms, want %d..%d ms (20-21 s after the single motion)",
			last.EndMS, (base+20*sec)/1000, (base+21*sec)/1000)
	}
	// Each reopen must start exactly at one of the 1 s keyframes, i.e. the
	// first decodable keyframe after the previous close was recorded.
	for i, s := range segs[:len(segs)-1] {
		next := segs[i+1]
		relEnd := s.EndMS - base/1000
		wantKF := (relEnd/1000 + 1) * 1000
		if next.StartMS-base/1000 < wantKF {
			t.Fatalf("segment %d after %s close at %d ms starts at %d ms, want >= %d ms",
				i+1, s.Reason, relEnd, next.StartMS-base/1000, wantKF)
		}
	}
	// No segment may open after the 20 s quiet window.
	for _, s := range segs {
		if s.StartMS > (base+21*sec)/1000 {
			t.Fatalf("segment starts after the quiet window: %+v", s)
		}
	}
}

// A mode switch ends the motion window: switching motion -> continuous ->
// motion must not let a fresh motionUS from the previous motion mode reopen a
// segment on a later keyframe without new motion.
func TestMotionModeSwitchClearsFreshWindow(t *testing.T) {
	r, closed := motionArmedRecorder(t, nil)
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)

	r.NoteMotion(time.UnixMicro(base))
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if r.seg == nil || r.armed {
		t.Fatalf("segment open=%v armed=%v, want open and disarmed after takeHold", r.seg != nil, r.armed)
	}
	r.SetMode(ModeContinuous)
	r.SetMode(ModeMotion)
	if len(*closed) != 1 || (*closed)[0].Reason != "mode" {
		t.Fatalf("closed = %+v, want one mode close", *closed)
	}
	if r.motionUS != 0 {
		t.Fatalf("motionUS = %d after mode switch, want 0", r.motionUS)
	}
	if err := r.Write(keyframeWithParams(base + sec)); err != nil {
		t.Fatalf("write after mode switch: %v", err)
	}
	if r.seg != nil {
		t.Fatal("a keyframe after a mode switch must not reopen a segment without new motion")
	}
}

// The byte ceiling closes a segment while motion continues; the trigger must
// survive so the next keyframe opens the next segment.
func TestMotionCapKeepsTrigger(t *testing.T) {
	r, closed := motionArmedRecorder(t, func(o *Options) { o.MaxSegmentBytes = 1200 })
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)

	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	caps := 0
	for i := int64(1); i <= 11; i++ {
		r.NoteMotion(time.UnixMicro(base + i*sec)) // motion still present
		f := interFrame(base + i*sec)
		if i%2 == 1 {
			f = keyframeWithParams(base + i*sec)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		for _, s := range *closed {
			if s.Reason == "cap" {
				caps++
			}
		}
		*closed = (*closed)[:0]
	}
	if caps < 1 {
		t.Fatal("the tiny byte ceiling must have closed at least one segment by cap")
	}
	if r.seg == nil {
		t.Fatal("a cap close during live motion must let the next keyframe reopen a segment")
	}
}

// ---- Round 74 review (KJ-R74-010): expiry high-water, pause/gap, rotate at
// idle, idle pre-roll gaps, waiting-key state and mode switches. ----

const r74Sec = int64(1_000_000)

// managerStat returns the manager's recorder stats for one lens.
func managerStat(t *testing.T, m *Manager, lens string) RecorderStats {
	t.Helper()
	for _, s := range m.Stats() {
		if s.Lens == lens {
			return s
		}
	}
	t.Fatalf("no recorder stats for %s", lens)
	return RecorderStats{}
}

// writeMotionRun opens a segment at base with one trigger and writes 20 s of
// frames plus the closing frame at T+20.5 s. The motion window is expired by
// then: the idle close must consume it.
func writeMotionRun(t *testing.T, r *Recorder, closed *[]SegmentInfo, base int64) {
	t.Helper()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	if err := r.Write(interFrame(base + r74Sec/2)); err != nil {
		t.Fatalf("write open inter: %v", err)
	}
	for i := int64(1); i <= 20; i++ {
		f := interFrame(base + i*r74Sec)
		if i%2 == 0 {
			f = keyframeWithParams(base + i*r74Sec)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	// 20.0 s is still inside the window; 20.5 s closes it idle.
	if err := r.Write(interFrame(base + 20*r74Sec + r74Sec/2)); err != nil {
		t.Fatalf("write closing frame: %v", err)
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "idle" || (*closed)[0].EndMS != (base+20*r74Sec+r74Sec/2)/1000 {
		t.Fatalf("closed = %+v, want one idle close at T+20.5 s", *closed)
	}
}

// The expired motion window is spent: a backward keyframe after the idle close
// must not reopen it, and neither may a late notification from the old window.
func TestMotionExpiredWindowNotRevivedByBackwardPTS(t *testing.T) {
	base := time.Now().UnixMicro()

	t.Run("backward keyframe", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, nil)
		writeMotionRun(t, r, closed, base)
		if err := r.Write(keyframeWithParams(base + 19*r74Sec + 900_000)); err != nil {
			t.Fatalf("write backward keyframe: %v", err)
		}
		if r.seg != nil {
			t.Fatal("a backward keyframe at T+19.9 s revived the expired motion window")
		}
		if err := r.Write(keyframeWithParams(base + 21*r74Sec)); err != nil {
			t.Fatalf("write T+21 s keyframe: %v", err)
		}
		if r.seg != nil {
			t.Fatal("a keyframe at T+21 s reopened the expired motion window")
		}
		if len(*closed) != 1 {
			t.Fatalf("closed = %+v, want still one segment", *closed)
		}
		r.NoteMotion(time.UnixMicro(base + 30*r74Sec))
		if err := r.Write(keyframeWithParams(base + 30*r74Sec)); err != nil {
			t.Fatalf("write new motion: %v", err)
		}
		if r.seg == nil {
			t.Fatal("new motion after the consumed window must open a segment")
		}
	})

	t.Run("expired while waiting for keyframe", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, func(o *Options) { o.MaxSegmentBytes = 1200 })
		if err := r.Write(keyframeWithParams(base)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		r.NoteMotion(time.UnixMicro(base))
		for k := int64(1); k <= 10 && len(*closed) == 0; k++ {
			if err := r.Write(interFrame(base + k*100_000)); err != nil {
				t.Fatalf("write cap fill %d: %v", k, err)
			}
		}
		if len(*closed) != 1 || (*closed)[0].Reason != "cap" {
			t.Fatalf("closed = %+v, want one cap close", *closed)
		}
		// Only inter frames arrive until the 20 s window expires: the waiting
		// state itself must consume the window at the high-water PTS.
		for i := int64(1); i <= 21; i++ {
			if err := r.Write(interFrame(base + i*r74Sec)); err != nil {
				t.Fatalf("write wait inter %d: %v", i, err)
			}
		}
		if err := r.Write(keyframeWithParams(base + 19*r74Sec + 900_000)); err != nil {
			t.Fatalf("write backward keyframe: %v", err)
		}
		if r.seg != nil {
			t.Fatal("a backward keyframe at T+19.9 s revived the window after the wait consumed it")
		}
		if err := r.Write(keyframeWithParams(base + 21*r74Sec)); err != nil {
			t.Fatalf("write T+21 s keyframe: %v", err)
		}
		if r.seg != nil {
			t.Fatal("a keyframe at T+21 s reopened the consumed motion window")
		}
	})

	t.Run("late notification", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, nil)
		writeMotionRun(t, r, closed, base)
		// A late NoteMotion from inside the old window must not revive it.
		r.NoteMotion(time.UnixMicro(base + 19*r74Sec + 900_000))
		if err := r.Write(keyframeWithParams(base + 19*r74Sec + 900_000)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		if r.seg != nil {
			t.Fatal("a late notification revived the expired motion window")
		}
		if err := r.Write(keyframeWithParams(base + 21*r74Sec)); err != nil {
			t.Fatalf("write T+21 s keyframe: %v", err)
		}
		if r.seg != nil {
			t.Fatal("a keyframe at T+21 s reopened the expired motion window")
		}
	})

	t.Run("reset and late notification", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, nil)
		if err := r.Write(keyframeWithParams(base)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		r.NoteMotion(time.UnixMicro(base))
		if err := r.Write(interFrame(base + r74Sec/2)); err != nil {
			t.Fatalf("write open inter: %v", err)
		}
		if err := r.Write(keyframeWithParams(base + r74Sec)); err != nil {
			t.Fatalf("write second keyframe: %v", err)
		}
		oldGen := r.Generation()
		r.Reset("reset")
		if r.Generation() == oldGen {
			t.Fatal("Reset must advance the recording generation")
		}
		if len(*closed) != 1 || (*closed)[0].Reason != "reset" {
			t.Fatalf("closed = %+v, want one reset close", *closed)
		}
		if r.motionUS != 0 || r.armed {
			t.Fatalf("reset left the motion window: motionUS=%d armed=%v", r.motionUS, r.armed)
		}
		// A late notification sampled before the reset must not arm the new
		// generation, even when its timestamp is newer than the old video PTS.
		r.NoteMotionGen(time.UnixMicro(base+20*r74Sec+200_000), oldGen)
		if err := r.Write(keyframeWithParams(base + 20*r74Sec)); err != nil {
			t.Fatalf("write new generation keyframe: %v", err)
		}
		if r.seg != nil {
			t.Fatal("a late old-generation notification after Reset revived a segment")
		}
		// New-generation motion still works.
		r.NoteMotionGen(time.UnixMicro(base+21*r74Sec), r.Generation())
		if err := r.Write(keyframeWithParams(base + 21*r74Sec)); err != nil {
			t.Fatalf("write new motion: %v", err)
		}
		if r.seg == nil {
			t.Fatal("new motion after Reset must open a segment")
		}
	})

	t.Run("new generation with rolled-back clock", func(t *testing.T) {
		r, _ := motionArmedRecorder(t, nil)
		if err := r.Write(keyframeWithParams(base)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		r.NoteMotion(time.UnixMicro(base))
		if err := r.Write(interFrame(base + r74Sec/2)); err != nil {
			t.Fatalf("write open inter: %v", err)
		}
		if err := r.Write(keyframeWithParams(base + r74Sec)); err != nil {
			t.Fatalf("write second keyframe: %v", err)
		}
		oldGen := r.Generation()
		r.Reset("reset")
		gen := r.Generation()
		if gen == oldGen {
			t.Fatal("Reset must advance the recording generation")
		}
		// The new stream's clock is behind the old generation: a valid
		// new-generation notification must still open a segment.
		rolled := base - 5*r74Sec
		r.NoteMotionGen(time.UnixMicro(rolled), gen)
		if err := r.Write(keyframeWithParams(rolled)); err != nil {
			t.Fatalf("write rolled-back keyframe: %v", err)
		}
		if r.seg == nil {
			t.Fatal("a valid new-generation notification with a rolled-back clock must open a segment")
		}
		if r.seg.startMS != rolled/1000 {
			t.Fatalf("segment starts at %d, want the rolled-back keyframe %d", r.seg.startMS, rolled/1000)
		}
	})
}

// Target == 21 s with MotionIdle == 20 s: the frame at T+21 s is both due for
// rotation and past the idle window. It must close the open segment as idle
// instead of rotating into a one-frame zero-length segment.
func TestMotionTargetAtIdleExpiryNoZeroLengthSegment(t *testing.T) {
	r, closed := motionArmedRecorder(t, func(o *Options) { o.Target = 21 * time.Second })
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	if err := r.Write(interFrame(base + r74Sec/2)); err != nil {
		t.Fatalf("write open inter: %v", err)
	}
	for i := int64(1); i <= 21; i++ {
		if err := r.Write(keyframeWithParams(base + i*r74Sec)); err != nil {
			t.Fatalf("write keyframe %d: %v", i, err)
		}
	}
	if len(*closed) != 1 {
		t.Fatalf("closed = %+v, want one idle segment (no rotate + one-frame idle pair)", *closed)
	}
	s := (*closed)[0]
	if s.Reason != "idle" || s.StartMS != base/1000 || s.EndMS != (base+21*r74Sec)/1000 {
		t.Fatalf("segment = %+v, want idle %d..%d ms", s, base/1000, (base+21*r74Sec)/1000)
	}
	if s.Frames != 23 || s.EndMS <= s.StartMS {
		t.Fatalf("segment frames=%d span=%d ms, want 23 frames and a positive span", s.Frames, s.EndMS-s.StartMS)
	}
	if r.seg != nil {
		t.Fatal("no segment may stay open after the idle close")
	}
}

// Idle pre-roll GOPs at T and T+1 s must not be spliced across a T+30 s stream
// gap into the next segment: the new segment must start at the post-gap
// keyframe, with the index and the media span matching only the post-gap frames.
func TestMotionIdlePreRollNotSplicedAcrossGap(t *testing.T) {
	base := time.Now().UnixMicro()

	t.Run("keyframe after gap", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, nil)
		kfT := keyframeWithParams(base)
		if05 := interFrame(base + r74Sec/2)
		kf1 := keyframeWithParams(base + r74Sec)
		if15 := interFrame(base + r74Sec + r74Sec/2)
		for _, f := range []media.Frame{kfT, if05, kf1, if15} {
			if err := r.Write(f); err != nil {
				t.Fatalf("write idle frame: %v", err)
			}
		}
		if r.seg != nil || len(*closed) != 0 {
			t.Fatal("idle frames must not open a segment")
		}
		// A 30 s gap, then new GOPs at T+30 s and T+31 s.
		kf30 := keyframeWithParams(base + 30*r74Sec)
		if305 := interFrame(base + 30*r74Sec + r74Sec/2)
		kf31 := keyframeWithParams(base + 31*r74Sec)
		for _, f := range []media.Frame{kf30, if305, kf31} {
			if err := r.Write(f); err != nil {
				t.Fatalf("write post-gap frame: %v", err)
			}
		}
		// Trigger at T+31.5 s: only the post-gap GOPs may form the pre-roll.
		r.NoteMotion(time.UnixMicro(base + 31*r74Sec + r74Sec/2))
		if315 := interFrame(base + 31*r74Sec + r74Sec/2)
		if err := r.Write(if315); err != nil {
			t.Fatalf("write trigger frame: %v", err)
		}
		total := int64(len(kf30.Data) + len(if305.Data) + len(kf31.Data) + len(if315.Data))
		for i := int64(32); i <= 52; i++ {
			f := keyframeWithParams(base + i*r74Sec)
			total += int64(len(f.Data))
			if err := r.Write(f); err != nil {
				t.Fatalf("write post-trigger frame %d: %v", i, err)
			}
		}
		if len(*closed) != 1 {
			t.Fatalf("closed = %+v, want one idle segment", *closed)
		}
		s := (*closed)[0]
		if s.Reason != "idle" || s.StartMS != (base+30*r74Sec)/1000 || s.EndMS != (base+52*r74Sec)/1000 {
			t.Fatalf("segment = %+v, want idle starting at the T+30 s keyframe and ending at T+52 s", s)
		}
		if s.EndMS-s.StartMS != 22_000 {
			t.Fatalf("media span = %d ms, want 22000 ms (no 29 s pre-gap splice)", s.EndMS-s.StartMS)
		}
		if s.Frames != 25 {
			t.Fatalf("segment frames = %d, want 25 (T+30..T+52)", s.Frames)
		}
		if s.DataBytes != total {
			t.Fatalf("segment data_bytes = %d, want %d (only the post-gap frames)", s.DataBytes, total)
		}
		if len(s.KeyTimes) != 23 || s.KeyTimes[0] != 0 {
			t.Fatalf("key times = %v, want 23 keyframes beginning at 0 ms", s.KeyTimes)
		}
		for _, kt := range s.KeyTimes {
			if kt < 0 || kt > 22_000 {
				t.Fatalf("key times = %v, want none beyond the segment span (no pre-gap keyframe)", s.KeyTimes)
			}
		}
	})

	t.Run("inter frame after gap", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, nil)
		for _, f := range []media.Frame{keyframeWithParams(base), interFrame(base + r74Sec/2), keyframeWithParams(base + r74Sec), interFrame(base + r74Sec + r74Sec/2)} {
			if err := r.Write(f); err != nil {
				t.Fatalf("write idle frame: %v", err)
			}
		}
		// The first frame after the gap is an inter frame: it must not be
		// appended to the pre-gap GOP.
		if err := r.Write(interFrame(base + 30*r74Sec)); err != nil {
			t.Fatalf("write post-gap inter: %v", err)
		}
		if err := r.Write(keyframeWithParams(base + 31*r74Sec)); err != nil {
			t.Fatalf("write post-gap keyframe: %v", err)
		}
		r.NoteMotion(time.UnixMicro(base + 31*r74Sec + r74Sec/2))
		if err := r.Write(interFrame(base + 31*r74Sec + r74Sec/2)); err != nil {
			t.Fatalf("write trigger inter: %v", err)
		}
		for i := int64(32); i <= 52; i++ {
			if err := r.Write(keyframeWithParams(base + i*r74Sec)); err != nil {
				t.Fatalf("write post-trigger frame %d: %v", i, err)
			}
		}
		if len(*closed) != 1 {
			t.Fatalf("closed = %+v, want one idle segment", *closed)
		}
		s := (*closed)[0]
		if s.StartMS != (base+31*r74Sec)/1000 || s.EndMS != (base+52*r74Sec)/1000 {
			t.Fatalf("segment = %+v, want start at the T+31 s keyframe and end at T+52 s", s)
		}
		if s.Frames != 23 {
			t.Fatalf("segment frames = %d, want 23 (T+31..T+52)", s.Frames)
		}
		if len(s.KeyTimes) == 0 || s.KeyTimes[0] != 0 {
			t.Fatalf("key times = %v, want the segment to begin on a keyframe", s.KeyTimes)
		}
	})
}

// ResetLens is per lens: it clears the idle pre-roll ring and the motion window
// of the reconnected camera only. A late notification from before the reset
// must not revive it; the other camera's ring is untouched.
func TestMotionIdlePreRollResetLensIsPerLens(t *testing.T) {
	base := time.Now().UnixMicro()
	var mu sync.Mutex
	closed := map[string][]SegmentInfo{}
	opt := Options{Root: t.TempDir()}
	opt.apply()
	opt.OnSegment = func(info SegmentInfo) {
		mu.Lock()
		closed[info.Lens] = append(closed[info.Lens], info)
		mu.Unlock()
	}
	m := NewManager(opt)
	lensA, lensB := "camA#1", "camB#1"
	m.SetLens(lensA, true)
	m.SetLens(lensB, true)
	m.SetLensMode(lensA, ModeMotion)
	m.SetLensMode(lensB, ModeMotion)
	write := func(lens string, f media.Frame) {
		f.Lens = lens
		m.Write(f)
	}
	// Both lenses buffer idle GOPs at T and T+1 s (no trigger).
	for _, f := range []media.Frame{keyframeWithParams(base), keyframeWithParams(base + r74Sec)} {
		write(lensA, f)
		write(lensB, f)
	}
	m.ResetLens(lensA) // reconnect on camera A only

	// A late motion notification from before the reset must not revive A.
	m.NoteMotion(lensA, time.UnixMicro(base+r74Sec/2))
	write(lensA, keyframeWithParams(base+2*r74Sec))
	if st := managerStat(t, m, lensA); st.Open {
		t.Fatal("ResetLens left A's old motion window alive: a late notification opened a segment")
	}
	// Camera B still has its own pre-roll ring and opens from T.
	m.NoteMotion(lensB, time.UnixMicro(base+2*r74Sec))
	write(lensB, interFrame(base+2*r74Sec+r74Sec/2))
	for i := int64(3); i <= 23; i++ {
		write(lensB, keyframeWithParams(base+i*r74Sec))
	}
	mu.Lock()
	segsB := append([]SegmentInfo(nil), closed[lensB]...)
	mu.Unlock()
	if len(segsB) != 1 || segsB[0].StartMS != base/1000 {
		t.Fatalf("B segments = %+v, want one segment with the untouched pre-roll starting at T", segsB)
	}
	// A new motion after the reset opens with only new-generation frames.
	m.NoteMotion(lensA, time.UnixMicro(base+3*r74Sec))
	write(lensA, keyframeWithParams(base+3*r74Sec))
	if st := managerStat(t, m, lensA); !st.Open || st.StartMS < (base+2*r74Sec)/1000 {
		t.Fatalf("A after new motion = %+v, want a segment opened from new-generation frames only", st)
	}
}

// A cap or gap close while the motion window is still live leaves the recorder
// waiting for a decodable keyframe. That state must be reported as
// waiting_keyframe, not as the idle_by_mode stream_available state; an idle
// close (window spent) is not waiting.
func TestMotionWaitingKeyAfterCapAndGap(t *testing.T) {
	base := time.Now().UnixMicro()

	t.Run("cap close waits for keyframe", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, func(o *Options) { o.MaxSegmentBytes = 1200 })
		if err := r.Write(keyframeWithParams(base)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		r.NoteMotion(time.UnixMicro(base))
		for k := int64(1); k <= 10 && len(*closed) == 0; k++ {
			if err := r.Write(interFrame(base + k*100_000)); err != nil {
				t.Fatalf("write cap fill %d: %v", k, err)
			}
		}
		if len(*closed) != 1 || (*closed)[0].Reason != "cap" {
			t.Fatalf("closed = %+v, want one cap close", *closed)
		}
		st := r.Stats()
		if !st.WaitingKey || st.Open || st.Armed {
			t.Fatalf("stats after cap close = %+v, want waiting_keyframe=true open=false armed=false", st)
		}
		if err := r.Write(keyframeWithParams(base + r74Sec)); err != nil {
			t.Fatalf("write resume keyframe: %v", err)
		}
		st = r.Stats()
		if !st.Open || st.WaitingKey {
			t.Fatalf("stats after keyframe = %+v, want open and not waiting", st)
		}
	})

	t.Run("gap close waits for keyframe", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, nil)
		if err := r.Write(keyframeWithParams(base)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		r.NoteMotion(time.UnixMicro(base))
		if err := r.Write(interFrame(base + r74Sec/2)); err != nil {
			t.Fatalf("write open inter: %v", err)
		}
		// 16.5 s gap (> GapLimit 15 s) while the 20 s motion window is live.
		if err := r.Write(interFrame(base + 17*r74Sec)); err != nil {
			t.Fatalf("write gap frame: %v", err)
		}
		if len(*closed) != 1 || (*closed)[0].Reason != "gap" {
			t.Fatalf("closed = %+v, want one gap close", *closed)
		}
		st := r.Stats()
		if !st.WaitingKey || st.Open || st.Armed {
			t.Fatalf("stats after gap close = %+v, want waiting_keyframe=true open=false armed=false", st)
		}
		if err := r.Write(keyframeWithParams(base + 18*r74Sec)); err != nil {
			t.Fatalf("write resume keyframe: %v", err)
		}
		st = r.Stats()
		if !st.Open || st.WaitingKey {
			t.Fatalf("stats after keyframe = %+v, want open and not waiting", st)
		}
	})

	t.Run("idle close is not waiting", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, nil)
		writeMotionRun(t, r, closed, base)
		st := r.Stats()
		if st.WaitingKey || st.Open || st.Armed {
			t.Fatalf("stats after idle close = %+v, want idle (waiting_keyframe=false)", st)
		}
	})
}

// motion -> ai_targets -> motion: the motion window of the first mode must not
// leak through the mode switch, pixel motion must not arm AI targets, and a
// late notification from before the switch must not reopen a motion segment.
func TestMotionModeSwitchToAITargetsAndBack(t *testing.T) {
	base := time.Now().UnixMicro()
	var mu sync.Mutex
	var closed []SegmentInfo
	opt := Options{Root: t.TempDir()}
	opt.apply()
	opt.OnSegment = func(info SegmentInfo) {
		mu.Lock()
		closed = append(closed, info)
		mu.Unlock()
	}
	m := NewManager(opt)
	lens := "cam#1"
	m.SetLens(lens, true)
	m.SetLensMode(lens, ModeMotion)
	write := func(f media.Frame) {
		f.Lens = lens
		m.Write(f)
	}
	write(keyframeWithParams(base))
	m.NoteMotion(lens, time.UnixMicro(base))
	write(interFrame(base + r74Sec/2))
	if st := managerStat(t, m, lens); !st.Open {
		t.Fatal("motion trigger did not open a segment")
	}
	genMotion := m.LensGeneration(lens)

	m.SetLensMode(lens, ModeAITargets)
	if st := managerStat(t, m, lens); st.Open || st.Mode != ModeAITargets {
		t.Fatalf("after switching to AI targets: %+v, want closed in ai_targets mode", st)
	}
	// Pixel motion must not open a segment in AI target mode.
	m.NoteMotion(lens, time.UnixMicro(base+r74Sec))
	write(keyframeWithParams(base + r74Sec))
	if st := managerStat(t, m, lens); st.Open {
		t.Fatal("pixel motion opened a segment in AI target mode")
	}
	// A confirmed target does open one.
	m.NoteTarget(lens, time.UnixMicro(base+2*r74Sec), time.UnixMicro(base+2*r74Sec), "person")
	write(interFrame(base + 2*r74Sec + r74Sec/2))
	if st := managerStat(t, m, lens); !st.Open {
		t.Fatal("a confirmed target did not open a segment in AI target mode")
	}

	// Back to motion mode: the old motion window must stay closed, and a
	// notification sampled under the old generation must not reopen it even
	// when its timestamp is newer than the old video PTS.
	m.SetLensMode(lens, ModeMotion)
	if got := m.LensGeneration(lens); got == genMotion {
		t.Fatalf("mode switch must advance the generation: %d == %d", got, genMotion)
	}
	m.NoteMotionGen(lens, time.UnixMicro(base+r74Sec+200_000), genMotion)
	write(keyframeWithParams(base + 3*r74Sec))
	if st := managerStat(t, m, lens); st.Open {
		t.Fatal("a late old-generation notification from before the mode switch reopened a motion segment")
	}
	// A new-generation motion trigger still works.
	genNow := m.LensGeneration(lens)
	m.NoteMotionGen(lens, time.UnixMicro(base+4*r74Sec), genNow)
	write(keyframeWithParams(base + 4*r74Sec))
	if st := managerStat(t, m, lens); !st.Open {
		t.Fatal("new motion after motion->AI->motion did not open a segment")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(closed) < 2 || closed[0].Reason != "mode" || closed[1].Reason != "mode" {
		t.Fatalf("close reasons = %+v, want two mode closes before the new motion segment", closed)
	}
}

// In AI target mode the event cooldown keeps Present true on every moving
// frame. Those keep-alives must not extend the bounded evidence window; a
// fired event (NoteEvidence) still establishes one.
func TestAITargetsPixelMotionDoesNotExtendEvidence(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	if err := r.Write(interFrame(base + r74Sec)); err != nil {
		t.Fatalf("write pre-roll inter: %v", err)
	}
	r.NoteEvidence(time.UnixMicro(base+r74Sec), "motion")
	if err := r.Write(interFrame(base + 2*r74Sec)); err != nil {
		t.Fatalf("write trigger frame: %v", err)
	}
	if r.seg == nil {
		t.Fatal("evidence did not open a segment")
	}
	// Present-driven keep-alives during the event cooldown must not extend the
	// bounded evidence window.
	for i := int64(3); i <= 12; i++ {
		r.NoteMotion(time.UnixMicro(base + i*r74Sec))
		if err := r.Write(interFrame(base + i*r74Sec)); err != nil {
			t.Fatalf("write post-roll frame %d: %v", i, err)
		}
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "idle" {
		t.Fatalf("closed = %+v, want one bounded idle close", *closed)
	}
	if got, want := (*closed)[0].EndMS, (base+12*r74Sec)/1000; got != want {
		t.Fatalf("evidence window end = %d ms, want %d ms (10 s post-roll after the 1 s trigger)", got, want)
	}
	if st := r.Stats(); st.TargetMS != (base+r74Sec)/1000 {
		t.Fatalf("target_ms = %d, want %d (pixel motion must not move the evidence anchor)", st.TargetMS, (base+r74Sec)/1000)
	}
}

// ---- Round 74 review 2 (KJ-R74-010): AI targets short-gap retention and the
// cap+idle same-frame window consumption. ----

// In AI target mode a gap below GapLimit (15 s) must keep the pre-roll GOPs,
// held audio and the first-seen anchor: the AI target retention window is
// aiPre + aiConfirmGrace, not the 6 s motion pre-roll. The motion-mode pre-roll
// clear must stay isolated to motion mode.
func TestGenerationRebuildRejectsQueuedCallbacks(t *testing.T) {
	for _, kind := range []string{"motion", "target", "evidence"} {
		for _, phase := range []string{"enabled", "disabled", "before-first-write"} {
			t.Run(kind+"/"+phase, func(t *testing.T) {
				m := NewManager(Options{Root: t.TempDir()})
				defer m.Close()
				lens := "cam#1"
				mode := ModeAITargets
				if kind == "motion" {
					mode = ModeMotion
				}
				m.SetLensMode(lens, mode)
				at := time.Now()
				write := func(at time.Time) {
					f := keyframeWithParams(at.UnixMicro())
					f.Lens = lens
					m.Write(f)
				}
				note := func(gen uint64) {
					switch kind {
					case "motion":
						m.NoteMotionGen(lens, at, gen)
					case "target":
						m.NoteTargetGen(lens, at, at, "person", gen)
					case "evidence":
						m.NoteEvidenceGen(lens, at, "motion", gen)
					}
				}
				if phase != "before-first-write" {
					write(at.Add(-time.Second))
				}
				old := m.LensGeneration(lens)
				if phase == "before-first-write" {
					m.ResetLens(lens)
				} else {
					m.SetLens(lens, false)
					if phase == "disabled" {
						old = m.LensGeneration(lens)
					}
					m.SetLens(lens, true)
				}
				note(old)
				write(at)
				if managerStat(t, m, lens).Open {
					t.Fatalf("stale %s opened segment after %s (generation %d)", kind, phase, old)
				}
				note(m.LensGeneration(lens))
				write(at.Add(time.Second))
				if !managerStat(t, m, lens).Open {
					t.Fatal("fresh callback failed to open")
				}
			})
		}
	}
}

func TestAITargetsShortGapKeepsPreRollAudioAndAnchor(t *testing.T) {
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)
	newRec := func(t *testing.T) (*Recorder, *[]SegmentInfo) {
		closed := &[]SegmentInfo{}
		opt := Options{Root: t.TempDir(), Target: 10 * time.Minute, AITargetPre: 5 * time.Second, AITargetPost: 10 * time.Second, Audio: true}
		opt.apply()
		opt.OnSegment = func(info SegmentInfo) { *closed = append(*closed, info) }
		r := NewRecorder(opt, "cam#1", "cam", "1")
		r.mode = ModeAITargets
		return r, closed
	}
	writeIdle := func(t *testing.T, r *Recorder, kf, audio int64) {
		t.Helper()
		if err := r.Write(keyframeWithParams(kf)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		if err := r.Write(audioFrame(audio, 64)); err != nil {
			t.Fatalf("write audio: %v", err)
		}
	}

	t.Run("confirmed target keeps pre-roll, audio and first-seen anchor", func(t *testing.T) {
		r, closed := newRec(t)
		writeIdle(t, r, base, base+100_000)
		writeIdle(t, r, base+sec, base+sec+100_000)
		// Confirmation arrives while waiting for video. The next video frame
		// is exactly eight seconds after the last; all audio precedes the gap.
		r.NoteTarget(time.UnixMicro(base+sec), time.UnixMicro(base+sec/2), "person")
		if r.targetFirstUS != base+sec/2 {
			t.Fatal("missing anchor before gap")
		}
		if err := r.Write(keyframeWithParams(base + 9*sec)); err != nil {
			t.Fatalf("write first post-gap key: %v", err)
		}
		if r.seg == nil {
			t.Fatal("confirmed target did not open a segment")
		}
		if r.seg.startMS != base/1000 {
			t.Fatalf("segment starts at %d, want the T keyframe %d (pre-gap GOP kept)", r.seg.startMS, base/1000)
		}
		if st := r.Stats(); st.PreMS != 500 {
			t.Fatalf("pre-roll = %d ms, want 500 (first-seen anchor at T+0.5 s preserved)", st.PreMS)
		}
		for i := int64(10); i <= 12; i++ {
			if err := r.Write(keyframeWithParams(base + i*sec)); err != nil {
				t.Fatalf("write post-roll %d: %v", i, err)
			}
		}
		if len(*closed) != 1 {
			t.Fatalf("closed = %+v, want one segment", *closed)
		}
		if (*closed)[0].StartMS != base/1000 || (*closed)[0].AudioFrames == 0 || (*closed)[0].AudioBytes == 0 {
			t.Fatalf("segment = %+v, want start at T with the pre-gap audio kept", (*closed)[0])
		}
	})

	t.Run("motion evidence keeps pre-roll GOP and audio across the gap", func(t *testing.T) {
		r, closed := newRec(t)
		writeIdle(t, r, base, base+100_000)
		writeIdle(t, r, base+sec, base+sec+100_000)
		if err := r.Write(keyframeWithParams(base + 9*sec)); err != nil {
			t.Fatal(err)
		}
		r.NoteEvidence(time.UnixMicro(base+9*sec), "motion")
		if err := r.Write(interFrame(base + 9*sec + 500_000)); err != nil {
			t.Fatalf("write trigger frame: %v", err)
		}
		if r.seg == nil {
			t.Fatal("motion evidence did not open a segment")
		}
		// T+1 is the last decodable key before the T+4 pre-roll boundary.
		if r.seg.startMS != (base+sec)/1000 {
			t.Fatalf("segment starts at %d, want the T+1 s keyframe %d", r.seg.startMS, (base+sec)/1000)
		}
		for i := int64(10); i <= 20; i++ {
			if err := r.Write(keyframeWithParams(base + i*sec)); err != nil {
				t.Fatalf("write post-roll %d: %v", i, err)
			}
		}
		if len(*closed) != 1 || (*closed)[0].AudioFrames == 0 {
			t.Fatalf("closed = %+v, want one segment with the pre-gap audio kept", *closed)
		}
	})

	t.Run("motion mode still clears the idle ring across a long gap", func(t *testing.T) {
		r, closed := motionArmedRecorder(t, func(o *Options) { o.Audio = true })
		if err := r.Write(keyframeWithParams(base)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		if err := r.Write(audioFrame(base+100_000, 64)); err != nil {
			t.Fatalf("write audio: %v", err)
		}
		if err := r.Write(keyframeWithParams(base + sec)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		if err := r.Write(audioFrame(base+sec+100_000, 64)); err != nil {
			t.Fatalf("write audio: %v", err)
		}
		if err := r.Write(keyframeWithParams(base + 30*sec)); err != nil {
			t.Fatalf("write post-gap keyframe: %v", err)
		}
		r.NoteMotion(time.UnixMicro(base + 30*sec))
		if err := r.Write(interFrame(base + 30*sec + 500_000)); err != nil {
			t.Fatalf("write trigger frame: %v", err)
		}
		if r.seg == nil {
			t.Fatal("motion trigger after the long gap did not open a segment")
		}
		if err := r.Write(audioFrame(base+30*sec+600_000, 64)); err != nil {
			t.Fatalf("write post-gap audio: %v", err)
		}
		if r.seg.startMS != (base+30*sec)/1000 {
			t.Fatalf("motion segment starts at %d, want the T+30 s keyframe (pre-gap ring cleared)", r.seg.startMS)
		}
		for i := int64(31); i <= 51; i++ {
			if err := r.Write(keyframeWithParams(base + i*sec)); err != nil {
				t.Fatalf("write post-roll %d: %v", i, err)
			}
		}
		if len(*closed) != 1 {
			t.Fatalf("closed = %+v, want one segment", *closed)
		}
		if got := (*closed)[0].AudioFrames; got != 1 {
			t.Fatalf("audio frames = %d, want 1 (only the post-gap audio, not the pre-gap packet)", got)
		}
	})
}

// A cap close and the idle expiry on the same frame: writeFrame closes the
// segment by cap, afterWrite must still retire the motion window so the state
// is idle (not waiting for a keyframe) and neither a late notification at the
// expiry instant nor a later/backward keyframe reopens it.
func TestMotionCapAndIdleSameFrameConsumesWindow(t *testing.T) {
	r, closed := motionArmedRecorder(t, nil)
	base := time.Now().UnixMicro()
	sec := r74Sec
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base))
	if err := r.Write(interFrame(base + sec/2)); err != nil {
		t.Fatalf("write open inter: %v", err)
	}
	for i := int64(1); i <= 20; i++ {
		f := interFrame(base + i*sec)
		if i%2 == 0 {
			f = keyframeWithParams(base + i*sec)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if r.seg == nil {
		t.Fatal("segment not open before the cap frame")
	}
	// T+20.5 s is both past the byte ceiling and past MotionIdle (20 s).
	r.opt.MaxSegmentBytes = r.seg.offset + 1
	if err := r.Write(interFrame(base + 20*sec + sec/2)); err != nil {
		t.Fatalf("write cap frame: %v", err)
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "cap" {
		t.Fatalf("closed = %+v, want one cap close", *closed)
	}
	if r.seg != nil {
		t.Fatal("the cap frame did not close the segment")
	}
	if r.motionUS != 0 || r.armed {
		t.Fatalf("cap close on the idle-expiry frame left the motion window live: motionUS=%d armed=%v", r.motionUS, r.armed)
	}
	if st := r.Stats(); st.WaitingKey || st.Open || st.Armed {
		t.Fatalf("stats after cap+idle frame = %+v, want idle (waiting_keyframe=false)", st)
	}
	// A notification at the expiry instant must be treated as spent.
	r.NoteMotion(time.UnixMicro(base + 20*sec + sec/2))
	if err := r.Write(keyframeWithParams(base + 21*sec)); err != nil {
		t.Fatalf("write T+21 s keyframe: %v", err)
	}
	if r.seg != nil {
		t.Fatal("a notification at the cap+idle frame reopened the motion window")
	}
	if err := r.Write(keyframeWithParams(base + 19*sec + 900_000)); err != nil {
		t.Fatalf("write backward keyframe: %v", err)
	}
	if r.seg != nil {
		t.Fatal("a backward keyframe after the cap+idle frame reopened the motion window")
	}
}
