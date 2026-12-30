package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"kanjia/internal/media"
	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

// Event clip capture (KJ-R41, reliability fixes KJ-R42-001/002/005/006).
//
// Every normal video event gets its own short clip: the runtime snapshots the
// recorder's clip ring at the trigger (pre-roll), then collects the frames
// that follow until the post-roll deadline and muxes them into a standalone
// MP4 with the recorder's own fragment writer. It never touches the raw
// recording rules, the target pre-roll ring or the hub/camera locks.
//
// Units are explicit everywhere: media PTS / anchor / from / to are
// microseconds (int64, *US); SQLite columns are milliseconds (*MS); wall-clock
// deadlines and tickers use time.Duration (nanoseconds). The post-roll unit
// bug of KJ-R42-001 was a microseconds value cast straight to a Duration.
const (
	clipWorkers        = 1
	clipQueueSize      = 8
	clipSessionMaxWall = 4 * time.Second
	clipMaxFrames      = 6000
	clipMaxAudioFrames = 4000
	clipTickInterval   = 500 * time.Millisecond
	clipWriteTimeout   = 60 * time.Second
	// clipSessionMaxBytes bounds one capture session's queued video+audio
	// payload. When it is exceeded the session is finalised as a shorter
	// (partial) clip instead of growing without limit (KJ-R42-005).
	clipSessionMaxBytes = 48 << 20
	// clipMaxSessionsPerLens bounds overlapping capture sessions of one lens.
	// When a new event arrives on top of this many sessions the oldest one is
	// finalised so its memory can be released.
	clipMaxSessionsPerLens = 16
	// clipPTSGapUS is the largest media-time gap between two consecutive
	// frames that is still treated as continuous coverage. A longer gap means
	// the stream broke or stalled: the clip can still be published as partial
	// when the anchor is covered, but never as ready.
	clipPTSGapUS = int64(1500_000)
	// stalePendingClipAge is how long a clip task may stay in a non-terminal
	// state before the sweep treats it as orphaned and makes it recoverable
	// (KJ-R73-002). Normal capture settles in ~15 s (post-roll + 4 s).
	stalePendingClipAge = 5 * time.Minute
)

type clipSession struct {
	eventID  int64
	lens     string
	kind     string
	anchorUS int64
	fromUS   int64
	toUS     int64
	postUS   int64
	preUS    int64
	gen      int64
	source   uint64 // recording generation at compressed ingress, independent of clip task gen
	frames   []media.Frame
	audio    []media.Frame
	lastPTS  int64
	audLast  int64
	bytes    int64
	done     bool
	created  time.Time
}

type clipJob struct {
	eventID   int64
	gen       int64
	lens      string
	anchorUS  int64
	reqFromMS int64
	reqToMS   int64
	frames    []media.Frame
	audio     []media.Frame
}

type clipStatusMsg struct {
	eventID int64
	gen     int64
	status  string
	errText string
}

type clipManager struct {
	rt       *Runtime
	mu       sync.Mutex
	sessions map[string][]*clipSession
	plans    map[string]*clipPlan
	jobs     chan clipJob
	statusCh chan clipStatusMsg
	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
	stopped  bool
	// backfillCursor is the last event ID the automatic background backfill
	// processed; only real (non-dry-run) automatic passes advance it
	// (KJ-R42-004). Interactive preview/confirm runs keep their own cursor in
	// the plan and never touch it.
	backfillCursor int64
}

func newClipManager(rt *Runtime) *clipManager {
	cm := &clipManager{
		rt:       rt,
		sessions: make(map[string][]*clipSession),
		plans:    make(map[string]*clipPlan),
		jobs:     make(chan clipJob, clipQueueSize),
		statusCh: make(chan clipStatusMsg, 64),
		stop:     make(chan struct{}),
	}
	for i := 0; i < clipWorkers; i++ {
		cm.wg.Add(1)
		go cm.worker()
	}
	cm.wg.Add(1)
	go cm.statusWriter()
	cm.wg.Add(1)
	go cm.ticker()
	return cm
}

func (cm *clipManager) ticker() {
	defer cm.wg.Done()
	t := time.NewTicker(clipTickInterval)
	defer t.Stop()
	for {
		select {
		case <-cm.stop:
			return
		case <-t.C:
			cm.expire()
		}
	}
}

// postDeadlineMS converts the media-time post window (microseconds) into a
// wall-clock Duration. The explicit multiplication is the fix for KJ-R42-001:
// time.Duration(postUS) alone treats microseconds as nanoseconds.
func clipPostWait(postUS int64) time.Duration {
	return time.Duration(postUS)*time.Microsecond + clipSessionMaxWall
}

func (cm *clipManager) expire() {
	now := time.Now()
	var done []*clipSession
	cm.mu.Lock()
	for lens, list := range cm.sessions {
		kept := list[:0]
		for _, s := range list {
			if !s.done && now.Sub(s.created) > clipPostWait(s.postUS) {
				s.done = true
			}
			if s.done {
				done = append(done, s)
			} else {
				kept = append(kept, s)
			}
		}
		if len(kept) == 0 {
			delete(cm.sessions, lens)
		} else {
			cm.sessions[lens] = kept
		}
	}
	cm.mu.Unlock()
	for _, s := range done {
		cm.submit(s)
	}
}

// cutGroup waits for the end of the first RTSP video timestamp at or
// beyond the requested end. Audio has its own clock and cannot end it.
func (s *clipSession) cutGroup() bool {
	return len(s.frames) > 0 && s.lastPTS >= s.toUS && s.frames[len(s.frames)-1].RTSPReadPTS
}

func (s *clipSession) full() bool {
	return len(s.frames) >= clipMaxFrames || s.bytes >= clipSessionMaxBytes
}

// Called only after rejecting duplicates. A later video frame proves the
// cutoff group is complete, but must not itself enter the clip.
func (s *clipSession) stopBefore(f media.Frame) bool {
	return s.cutGroup() && (f.PTS > s.lastPTS || s.full() || s.bytes+int64(len(f.Data)) > clipSessionMaxBytes)
}

// feed hands a frame to every active capture session of its lens. It is a
// no-op (one lock, one map lookup) when no event is being captured.
func (cm *clipManager) feed(f media.Frame) {
	cm.mu.Lock()
	list := cm.sessions[f.Lens]
	if len(list) == 0 {
		cm.mu.Unlock()
		return
	}
	var done []*clipSession
	start := cm.streamStart(f.Lens)
	for _, s := range list {
		if s.done {
			continue
		}
		if s.source < start {
			// ResetLens has retired the recorder ring, but the matching
			// session cleanup may not have acquired cm.mu yet.
			s.done = true
			done = append(done, s)
			continue
		}
		if f.Audio {
			if f.PTS <= s.audLast {
				continue // already in the ring snapshot
			}
			if f.PTS >= s.fromUS-500_000 && f.PTS <= s.toUS+1_000_000 && len(s.audio) < clipMaxAudioFrames {
				if s.cutGroup() && s.bytes+int64(len(f.Data)) > clipSessionMaxBytes {
					continue
				}
				s.audio = append(s.audio, f)
				s.audLast = f.PTS
				s.bytes += int64(len(f.Data))
			}
		} else {
			if len(s.frames) == 0 {
				// A clip must start on a keyframe to be decodable. When the ring
				// was empty at the trigger the next keyframe starts the capture.
				if !f.Keyframe {
					continue
				}
				s.frames = append(s.frames, f)
				s.lastPTS = f.PTS
				s.bytes += int64(len(f.Data))
			} else {
				if !videoAfter(s.frames[len(s.frames)-1], f) {
					continue // already in the ring snapshot or out of order
				}
				if s.full() || s.stopBefore(f) {
					s.done = true
					done = append(done, s)
					continue
				}
				s.frames = append(s.frames, f)
				s.lastPTS = f.PTS
				s.bytes += int64(len(f.Data))
			}
		}
		if s.lastPTS >= s.toUS && (!s.cutGroup() || s.full()) {
			s.done = true
			done = append(done, s)
		}
	}
	kept := list[:0]
	for _, s := range list {
		if !s.done {
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		delete(cm.sessions, f.Lens)
	} else {
		cm.sessions[f.Lens] = kept
	}
	cm.mu.Unlock()
	for _, s := range done {
		cm.submit(s)
	}
}

func (cm *clipManager) streamStart(lens string) uint64 {
	if cm.rt == nil || cm.rt.rec == nil {
		return 0
	}
	return cm.rt.rec.LensStreamStart(lens)
}

// resetLens finalises capture sessions of a lens whose stream reconnected:
// frames before and after a reconnect must not be spliced into one clip.
func (cm *clipManager) resetLens(lens string) {
	cm.mu.Lock()
	start := cm.streamStart(lens)
	kept := cm.sessions[lens][:0]
	var list []*clipSession
	for _, s := range cm.sessions[lens] {
		// Registration may have already seen the fresh ring. A standalone
		// clip reset without a recorder boundary still flushes everything.
		if start != 0 && s.source >= start {
			kept = append(kept, s)
			continue
		}
		s.done = true
		list = append(list, s)
	}
	if len(kept) == 0 {
		delete(cm.sessions, lens)
	} else {
		cm.sessions[lens] = kept
	}
	cm.mu.Unlock()
	for _, s := range list {
		cm.submit(s)
	}
}

// dropLens discards capture sessions of a lens whose clip feature was turned
// off or whose lens stopped recording: nothing that was captured before the
// change is written (KJ-R42-006).
func (cm *clipManager) dropLens(lens, reason string) {
	cm.mu.Lock()
	list := cm.sessions[lens]
	delete(cm.sessions, lens)
	cm.mu.Unlock()
	for _, s := range list {
		cm.enqueueStatus(clipStatusMsg{eventID: s.eventID, gen: s.gen, status: "blocked", errText: reason})
	}
}

// dropAll discards every active capture session (the clip feature was turned
// off globally, KJ-R42-006).
func (cm *clipManager) dropAll(reason string) {
	cm.mu.Lock()
	all := cm.sessions
	cm.sessions = make(map[string][]*clipSession)
	cm.mu.Unlock()
	for _, list := range all {
		for _, s := range list {
			cm.enqueueStatus(clipStatusMsg{eventID: s.eventID, gen: s.gen, status: "blocked", errText: reason})
		}
	}
}

// register starts a capture session for a new event: it snapshots the clip
// ring (pre-roll) and collects frames until anchor+post.
//
// The hand-off order is deliberate (KJ-R42-002): the task generation is
// bumped and persisted first, then the session map lock is held while the
// ring snapshot is taken and the session is put into the map. Every frame the
// pump already wrote into the ring is in the snapshot; every frame written
// after that finds the session in the map. Duplicates on the boundary are
// dropped by videoAfter in feed(). No DB or file IO happens under the session lock.
func (cm *clipManager) register(ev store.Event, anchor time.Time, kind string, gen int64, source uint64) bool {
	rt := cm.rt
	preUS := int64(rt.cfg.Storage.EventClipPreSec) * 1_000_000
	postUS := int64(rt.cfg.Storage.EventClipPostSec) * 1_000_000
	anchorUS := anchor.UnixMicro()
	if anchorUS <= 0 {
		anchorUS = time.Now().UnixMicro()
	}
	fromUS := anchorUS - preUS
	toUS := anchorUS + postUS
	s := &clipSession{
		eventID: ev.ID, lens: ev.LensID, kind: kind, anchorUS: anchorUS,
		fromUS: fromUS, toUS: toUS, preUS: preUS, postUS: postUS,
		gen: gen, source: source, created: time.Now(),
	}
	cm.mu.Lock()
	if cm.stopped || !rt.frameCurrent(ev.LensID, source) {
		cm.mu.Unlock()
		return false
	}
	video, audio := rt.rec.SnapshotClipRing(ev.LensID, anchorUS)
	for _, f := range video {
		if f.Audio {
			continue
		}
		if len(s.frames) == 0 && !f.Keyframe {
			continue
		}
		if len(s.frames) > 0 && !videoAfter(s.frames[len(s.frames)-1], f) {
			continue
		}
		if s.stopBefore(f) {
			s.done = true
			break
		}
		s.frames = append(s.frames, f)
		s.lastPTS = f.PTS
		s.bytes += int64(len(f.Data))
	}
	for _, a := range audio {
		if a.PTS >= fromUS-500_000 && a.PTS <= toUS+1_000_000 && len(s.audio) < clipMaxAudioFrames {
			if s.cutGroup() && s.bytes+int64(len(a.Data)) > clipSessionMaxBytes {
				break
			}
			s.audio = append(s.audio, a)
			if a.PTS > s.audLast {
				s.audLast = a.PTS
			}
		}
	}
	// A reset can acquire the recorder lock during the snapshot. Check
	// again at admission under cm.mu, before submitting even a complete
	// pre-buffered job. A later reset must pass this same session lock.
	if !rt.frameCurrent(ev.LensID, source) {
		cm.mu.Unlock()
		return false
	}
	if len(s.frames) > 0 && s.lastPTS >= toUS && (s.done || !s.cutGroup() || s.full()) {
		s.done = true
		cm.mu.Unlock()
		cm.submit(s)
		return true
	}
	list := cm.sessions[ev.LensID]
	// Overlapping events beyond the per-lens bound: finalise the oldest ones
	// first so their memory is released instead of growing (KJ-R42-005).
	var old []*clipSession
	if len(list) >= clipMaxSessionsPerLens {
		n := len(list) - clipMaxSessionsPerLens + 1
		for i := 0; i < n; i++ {
			list[i].done = true
			old = append(old, list[i])
		}
		list = list[n:]
	}
	cm.sessions[ev.LensID] = append(list, s)
	cm.mu.Unlock()
	for _, o := range old {
		cm.submit(o)
	}
	return true
}

func (cm *clipManager) submit(s *clipSession) {
	if s == nil || s.eventID <= 0 {
		return
	}
	job := clipJob{
		eventID: s.eventID, gen: s.gen, lens: s.lens, anchorUS: s.anchorUS,
		reqFromMS: s.fromUS / 1000, reqToMS: s.toUS / 1000,
		frames: s.frames, audio: s.audio,
	}
	select {
	case cm.jobs <- job:
	case <-cm.stop:
	default:
		// The queue is bounded on purpose: never block the camera pump on a
		// clip job. Mark it recoverable so a later task can retry it. The DB
		// update goes through the single bounded status writer instead of one
		// goroutine per dropped job (KJ-R42-005).
		cm.enqueueStatus(clipStatusMsg{eventID: job.eventID, gen: job.gen, status: "recoverable", errText: "queue_full"})
	}
}

// enqueueStatus hands a status update to the bounded writer. When the channel
// is full the update is dropped: the existing DB state (pending) is recovered
// on the next restart / backfill pass.
func (cm *clipManager) enqueueStatus(m clipStatusMsg) {
	select {
	case cm.statusCh <- m:
	default:
		if cm.rt != nil && cm.rt.log != nil {
			cm.rt.log.Warn("event clip status queue full, status update dropped", "event", m.eventID, "status", m.status)
		}
	}
}

func (cm *clipManager) statusWriter() {
	defer cm.wg.Done()
	for {
		select {
		case <-cm.stop:
			return
		case m := <-cm.statusCh:
			if m.gen <= 0 {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, _ = cm.rt.st.SetEventClipStatusGen(ctx, m.eventID, m.gen, m.status, m.errText)
			cancel()
			// A finished clip is a source-ready signal for the auto cover
			// worker (KJ-R62-001): it can now sample clip frames even when no
			// closed raw segment covers the event yet.
			if m.status == "ready" && cm.rt != nil {
				cm.rt.resetAutoCoverAttempts(m.eventID)
				cm.rt.scheduleAutoCover(m.eventID)
			}
		}
	}
}

func (cm *clipManager) worker() {
	defer cm.wg.Done()
	for {
		select {
		case <-cm.stop:
			return
		case job := <-cm.jobs:
			cm.process(job)
		}
	}
}

// videoAfter distinguishes pictures in a single RTSP read without inventing
// time between them. Other sources retain strict timestamp ordering.
func videoAfter(prev, next media.Frame) bool {
	return next.PTS > prev.PTS || next.PTS == prev.PTS && prev.RTSPReadPTS && next.RTSPReadPTS && next.Seq > prev.Seq
}

// clipContinuity inspects the media-time sequence of captured video frames.
// It returns the largest gap found and the gap intervals, and whether the
// anchor is covered by real continuous frames.
func clipContinuity(frames []media.Frame, anchorUS int64) (gaps [][2]int64, maxGap int64, coverAnchor bool) {
	if len(frames) == 0 {
		return nil, 0, false
	}
	coverAnchor = anchorUS >= frames[0].PTS && anchorUS <= frames[len(frames)-1].PTS
	for i, f := range frames[1:] {
		prev := frames[i].PTS
		if !videoAfter(frames[i], f) {
			// Backwards time or repeated pictures break the timeline. Treat the
			// whole remainder as unusable coverage.
			return append(gaps, [2]int64{prev, f.PTS}), clipPTSGapUS + 1, false
		}
		if d := f.PTS - prev; d > clipPTSGapUS {
			gaps = append(gaps, [2]int64{prev, f.PTS})
			if d > maxGap {
				maxGap = d
			}
			if anchorUS > prev && anchorUS < f.PTS {
				coverAnchor = false
			}
		}
	}
	return gaps, maxGap, coverAnchor
}

func (cm *clipManager) process(job clipJob) {
	rt := cm.rt
	ctx, cancel := context.WithTimeout(context.Background(), clipWriteTimeout)
	defer cancel()
	if rt.Stopping() {
		// Shutdown started while this job was still queued: record the
		// interruption instead of returning silently (KJ-R73-002). A silent
		// return left the row pending until the next restart, where it became
		// recoverable/restart hours later. Gen-guarded: a newer task wins.
		_, _ = rt.st.SetEventClipStatusGen(ctx, job.eventID, job.gen, "recoverable", "shutdown")
		return
	}
	fail := func(reason string) {
		// SetEventClipStatusGen keeps the existing path/bytes of an older clip
		// and only applies while this task generation is still current.
		_, _ = rt.st.SetEventClipStatusGen(ctx, job.eventID, job.gen, "failed", reason)
	}
	if len(job.frames) == 0 {
		fail("no_frames")
		return
	}
	// Permission re-check at write time (KJ-R42-006): a capture that started
	// before the feature switch or the lens recording was turned off must not
	// produce a clip afterwards.
	if !rt.cfg.Storage.EventClipEnabled {
		_, _ = rt.st.SetEventClipStatusGen(ctx, job.eventID, job.gen, "blocked", "clip_disabled")
		return
	}
	if rt.rec != nil && !rt.rec.LensEnabled(job.lens) {
		_, _ = rt.st.SetEventClipStatusGen(ctx, job.eventID, job.gen, "blocked", "record_disabled")
		return
	}
	// Anchor coverage and timeline continuity (KJ-R42-002): a clip that does
	// not contain the trigger frame is never published as ready/partial.
	if job.anchorUS < job.frames[0].PTS || job.anchorUS > job.frames[len(job.frames)-1].PTS {
		fail("no_anchor")
		return
	}
	gaps, maxGap, coverAnchor := clipContinuity(job.frames, job.anchorUS)
	if !coverAnchor {
		fail("no_anchor")
		return
	}
	dir := filepath.Join(rt.cfg.ClipsDir(), sanitizeLens(job.lens))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail("mkdir")
		return
	}
	final := filepath.Join(dir, fmt.Sprintf("%d.mp4", job.eventID))
	// Unique per-generation temp file: two workers (old generation finishing
	// while a retry runs) never write the same file (KJ-R42-005).
	part := fmt.Sprintf("%s.g%d.part", final, job.gen)
	audioOn := rt.audioForLens(job.lens)
	res, err := recorder.WriteClip(part, job.frames, job.audio, audioOn)
	if err != nil {
		os.Remove(part)
		rt.log.Warn("event clip mux failed", "event", job.eventID, "lens", job.lens, "err", err)
		fail("mux")
		return
	}
	if res.Frames <= 0 || res.Bytes <= 0 {
		os.Remove(part)
		fail("empty")
		return
	}
	actualFromMS := res.StartUS / 1000
	actualToMS := res.EndUS / 1000
	anchorMS := job.anchorUS / 1000
	status := "ready"
	if actualFromMS > job.reqFromMS+1000 || actualToMS < job.reqToMS-1000 || maxGap > clipPTSGapUS {
		status = "partial"
	}
	base := store.EventClipMeta{
		RequestedFromMS: job.reqFromMS, RequestedToMS: job.reqToMS,
		AnchorMS: anchorMS, Source: "live_ring",
		Status: status, ActualFromMS: actualFromMS, ActualToMS: actualToMS,
		DurationMS: res.DurationMS, Codec: res.Codec, Width: res.Width, Height: res.Height,
		Bytes: res.Bytes, UpdatedMS: time.Now().UnixMilli(),
	}
	// Verify generation before publishing the file: if another task took over
	// while we were muxing, our result is stale and must not replace anything.
	cur, gerr := rt.st.GetEvent(ctx, job.eventID)
	if gerr != nil {
		// The publish lookup failed (KJ-R73-002): a silent return here left
		// the row pending until the next restart. Record the interruption
		// honestly so the backfill or a manual retry can pick it up again.
		rt.log.Warn("event clip publish lookup failed", "event", job.eventID, "lens", job.lens, "err", gerr)
		_, _ = rt.st.SetEventClipStatusGen(ctx, job.eventID, job.gen, "recoverable", "publish_lookup_failed")
		os.Remove(part)
		return
	}
	if cur.ClipTaskGen != job.gen {
		// A newer task took over while we were muxing: quiet, the new
		// generation owns the row now.
		os.Remove(part)
		return
	}
	if err := os.Rename(part, final); err != nil {
		os.Remove(part)
		fail("rename")
		return
	}
	ok, uerr := rt.st.UpdateEventClipMetaGen(ctx, job.eventID, job.gen, final, base)
	if uerr != nil || !ok {
		rt.log.Warn("event clip record failed", "event", job.eventID, "err", uerr)
		// Only remove the file when the DB does not reference it (a newer task
		// may have published its own result to the same final name).
		if cur2, e2 := rt.st.GetEvent(ctx, job.eventID); e2 != nil || cur2.ClipPath != final {
			os.Remove(final)
		}
		return
	}
	rt.log.Info("event clip", "event", job.eventID, "lens", job.lens, "status", status,
		"ms", res.DurationMS, "bytes", res.Bytes, "frames", res.Frames, "gaps", len(gaps), "anchor_ms", anchorMS)
}

func (cm *clipManager) close() {
	cm.stopOnce.Do(func() {
		close(cm.stop)
	})
	cm.mu.Lock()
	cm.stopped = true
	var pending []*clipSession
	for lens, list := range cm.sessions {
		pending = append(pending, list...)
		delete(cm.sessions, lens)
	}
	cm.mu.Unlock()
	if len(pending) > 0 && cm.rt != nil && cm.rt.st != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		for _, s := range pending {
			_, _ = cm.rt.st.SetEventClipStatusGen(ctx, s.eventID, s.gen, "recoverable", "shutdown")
		}
		cancel()
	}
	cm.wg.Wait()
}

// registerEventClip starts the event clip capture for a newly inserted event.
// It is called from every event creation path (motion, AI, rule, object).
func (r *Runtime) registerEventClip(ev store.Event, anchor time.Time, kind string, source uint64) {
	if r.clips == nil || !r.cfg.Storage.EventClipEnabled {
		return
	}
	if ev.ID <= 0 || ev.LensID == "" {
		return
	}
	enabled := r.rec != nil && r.rec.LensEnabled(ev.LensID)
	if !r.frameCurrent(ev.LensID, source) {
		return
	}
	if !enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = r.st.UpdateEventClipMeta(ctx, ev.ID, "", store.EventClipMeta{
			Status: "blocked", Error: "record_disabled", AnchorMS: anchor.UnixMilli(),
			Source: "live_ring", UpdatedMS: time.Now().UnixMilli(),
		})
		cancel()
		return
	}
	// Bump the task generation first so a stale worker from an earlier task
	// cannot publish over this capture (KJ-R42-005).
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	gen, err := r.st.BumpEventClipGen(ctx, ev.ID)
	if err != nil {
		cancel()
		r.log.Warn("event clip task start failed", "event", ev.ID, "err", err)
		return
	}
	preUS := int64(r.cfg.Storage.EventClipPreSec) * 1_000_000
	postUS := int64(r.cfg.Storage.EventClipPostSec) * 1_000_000
	anchorUS := anchor.UnixMicro()
	if anchorUS <= 0 {
		anchorUS = time.Now().UnixMicro()
	}
	path := ev.ClipPath
	if !r.frameCurrent(ev.LensID, source) {
		cancel()
		return
	}
	ok, err := r.st.UpdateEventClipMetaGen(ctx, ev.ID, gen, path, store.EventClipMeta{
		Status: "pending", RequestedFromMS: (anchorUS - preUS) / 1000, RequestedToMS: (anchorUS + postUS) / 1000,
		AnchorMS: anchorUS / 1000, Source: "live_ring", UpdatedMS: time.Now().UnixMilli(),
	})
	cancel()
	if err != nil {
		r.log.Warn("event clip request failed", "event", ev.ID, "err", err)
		return
	}
	if !ok {
		return
	}
	if !r.clips.register(ev, anchor, kind, gen, source) {
		// This task already owns a persisted pending request. Settle only
		// that task, outside the ring/session locks, never a newer retry.
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := r.st.SetEventClipStatusGen(ctx, ev.ID, gen, "blocked", "stream_changed"); err != nil {
			r.log.Warn("retired clip request update failed", "event", ev.ID, "err", err)
		}
		return
	}
	r.pipeClip(ev.LensID)
}
