package runtime

// Round 61/62 (KJ-R60-001, KJ-R62-001): automatic cover selection for new events.
//
// The trigger frame saved by writeThumbResult is always kept as the initial
// cover. When the event has raw media and no same-frame detection evidence,
// a bounded low-frequency background job reuses the same candidate builder
// and scoring contract as the manual workbench (Go reference + Rust
// cover-score helper), and replaces the initial cover at most once when a
// clearly better localized-motion candidate is found. Manual selections are
// never overwritten: the store refuses automatic publishes once thumb_manual
// is set, and this worker also skips such events before doing any decode.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kanjia/internal/store"
)

const (
	autoCoverQueueSize = 16
	autoCoverDelayMS   = 1500
	autoCoverTimeout   = 25 * time.Second
	// autoCoverMaxAttempts bounds how often one event is examined: the first
	// attempt may run before the trigger segment is closed or the clip is
	// ready, so one delayed retry is allowed inside the source-ready window.
	autoCoverMaxAttempts = 2
	autoCoverRetryDelay  = 20 * time.Second
)

func (r *Runtime) autoCoverEnsureInit() {
	r.coverEnsureInit()
	r.autoCoverOnce.Do(func() {
		r.autoCoverCh = make(chan int64, autoCoverQueueSize)
		r.wg.Add(1)
		go r.autoCoverWorker()
	})
}

// scheduleAutoCover queues one new event (or a clip-ready signal) for the
// bounded auto-cover worker. It never blocks the recording/AI path: when the
// small queue is full the event keeps its initial trigger cover.
func (r *Runtime) scheduleAutoCover(eventID int64) {
	if eventID <= 0 {
		return
	}
	r.autoCoverEnsureInit()
	select {
	case r.autoCoverCh <- eventID:
	default:
		r.log.Debug("auto cover queue full; keeping trigger cover", "event", eventID)
	}
}

func (r *Runtime) autoCoverAttempts(eventID int64) int {
	r.autoCoverMu.Lock()
	defer r.autoCoverMu.Unlock()
	if r.autoCoverTried == nil {
		r.autoCoverTried = map[int64]int{}
	}
	return r.autoCoverTried[eventID]
}

func (r *Runtime) bumpAutoCoverAttempts(eventID int64) int {
	r.autoCoverMu.Lock()
	defer r.autoCoverMu.Unlock()
	if r.autoCoverTried == nil {
		r.autoCoverTried = map[int64]int{}
	}
	r.autoCoverTried[eventID]++
	return r.autoCoverTried[eventID]
}

func (r *Runtime) forgetAutoCover(eventID int64) {
	r.autoCoverMu.Lock()
	delete(r.autoCoverTried, eventID)
	r.autoCoverMu.Unlock()
}

// resetAutoCoverAttempts gives a new source-ready signal (clip ready) a fresh
// bounded look without allowing unbounded retries per event.
func (r *Runtime) resetAutoCoverAttempts(eventID int64) {
	r.autoCoverMu.Lock()
	delete(r.autoCoverTried, eventID)
	r.autoCoverMu.Unlock()
}

func (r *Runtime) autoCoverWorker() {
	defer r.wg.Done()
	base := r.ctx
	if base == nil {
		// Partially constructed runtimes in tests have no lifecycle context.
		return
	}
	for {
		select {
		case <-base.Done():
			return
		case id := <-r.autoCoverCh:
			// Short settle delay only; readiness is decided by the store state
			// (closed segment / clip status), not by a fixed sleep.
			t := time.NewTimer(autoCoverDelayMS * time.Millisecond)
			select {
			case <-base.Done():
				t.Stop()
				return
			case <-t.C:
			}
			ctx, cancel := context.WithTimeout(base, autoCoverTimeout)
			retry := r.autoSelectCover(ctx, id)
			cancel()
			if retry {
				r.scheduleAutoCoverRetry(base, id)
			}
		}
	}
}

// scheduleAutoCoverRetry queues one delayed second look for an event whose
// source was not ready yet (segment still open, clip pending). Bounded by
// autoCoverMaxAttempts and cancelled with the runtime context.
func (r *Runtime) scheduleAutoCoverRetry(base context.Context, eventID int64) {
	if r.autoCoverAttempts(eventID) >= autoCoverMaxAttempts {
		return
	}
	t := time.AfterFunc(autoCoverRetryDelay, func() {
		select {
		case <-base.Done():
			return
		default:
		}
		r.scheduleAutoCover(eventID)
	})
	_ = t
}

// autoSelectCover runs one bounded candidate job for a new event and, only on
// clear localized-motion evidence, publishes the better frame as the cover.
// It returns true when the event is worth one bounded retry (source not ready).
func (r *Runtime) autoSelectCover(ctx context.Context, eventID int64) bool {
	attempt := r.bumpAutoCoverAttempts(eventID)
	if attempt > autoCoverMaxAttempts {
		r.forgetAutoCover(eventID)
		return false
	}
	ev, err := r.st.GetEvent(ctx, eventID)
	if err != nil {
		r.log.Debug("auto cover: event unavailable", "event", eventID, "err", err)
		return false
	}
	if ev.ThumbManual {
		r.log.Debug("auto cover: manual cover kept", "event", eventID)
		r.forgetAutoCover(eventID)
		return false
	}
	if ev.ThumbState != "ready" || ev.ThumbSource != ThumbSourceTrigger {
		r.log.Debug("auto cover: skipped", "event", eventID, "source", ev.ThumbSource, "state", ev.ThumbState)
		return false
	}
	if ev.ThumbQuality == "target_present" || ev.ThumbQuality == "trigger_visible" {
		r.log.Debug("auto cover: detection frame kept", "event", eventID, "quality", ev.ThumbQuality)
		r.forgetAutoCover(eventID)
		return false
	}
	if ev.ThumbQuality == "motion_confirmed" {
		r.forgetAutoCover(eventID)
		return false
	}
	// KJ-R63-004: same-frame motion evidence. The trigger frame is the exact
	// frame the motion detector fired on; when the detector confirmed a
	// connected motion region and the JPEG was verified, that frame is a
	// trusted cover and needs no decode/sampling work at all.
	if ev.MotionQuality == "confirmed_motion" && ev.ThumbPath != "" {
		if st, err := os.Lstat(ev.ThumbPath); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
			meta := store.EventThumbMeta{
				State: "ready", FrameMS: ev.ThumbFrameMS, Source: ThumbSourceTrigger,
				Quality: "motion_confirmed", Manual: false, Hash: ev.ThumbHash,
			}
			ok, perr := r.st.PublishEventThumbCandidate(ctx, eventID, ev.ThumbUpdatedMS, ev.ThumbPath, meta)
			if perr != nil || !ok {
				r.log.Debug("auto cover: trigger confirmation refused", "event", eventID, "err", perr)
				r.forgetAutoCover(eventID)
				return false
			}
			r.log.Info("auto cover confirmed trigger frame", "event", eventID, "motion_quality", ev.MotionQuality)
			r.forgetAutoCover(eventID)
			if fresh, ferr := r.st.GetEvent(ctx, eventID); ferr == nil {
				r.publishEvent(fresh)
				r.notifyEvent(fresh)
			}
			return false
		}
	}
	dir := filepath.Join(r.cfg.ThumbsDir(), "candidates", fmt.Sprintf("auto-%d-%d", eventID, attempt))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	jobID := fmt.Sprintf("auto%d", eventID)
	cands, files, state, reason, engine, shadow := r.buildCoverCandidates(ctx, ev, dir, jobID)
	if state == "no_source" {
		// The trigger segment may still be open or the clip still generating;
		// one bounded retry later in the source-ready window.
		r.log.Debug("auto cover: source not ready", "event", eventID, "reason", reason, "attempt", attempt)
		return attempt < autoCoverMaxAttempts
	}
	if state != "ready" || len(cands) == 0 {
		r.log.Debug("auto cover: no candidate", "event", eventID, "state", state, "reason", reason)
		return false
	}
	best := -1
	bestScore := 0
	for i := range cands {
		c := cands[i]
		// The unified cover-score decision (Rust and Go compute the same
		// discrete fields): eligible already requires current/score above
		// the threshold. Auto and manual share this single rule.
		if c.Eligible && c.ScoreHundredths > bestScore {
			best = i
			bestScore = c.ScoreHundredths
		}
	}
	if best < 0 || best >= len(files) {
		r.log.Debug("auto cover: no improvement", "event", eventID, "candidates", len(cands),
			"engine", engine, "shadow", shadow)
		r.forgetAutoCover(eventID)
		return false
	}
	data, err := os.ReadFile(files[best])
	if err != nil {
		return false
	}
	vr := r.verifier().Verify(ctx, data)
	if !vr.OK {
		return false
	}
	sub := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(ev.LensID), time.Now().Format("20060102"))
	if err := os.MkdirAll(sub, 0o755); err != nil {
		return false
	}
	dst := filepath.Join(sub, fmt.Sprintf("%d-auto-%d.jpg", eventID, time.Now().UnixMilli()))
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false
	}
	if _, werr := f.Write(data); werr != nil {
		f.Close()
		os.Remove(dst)
		return false
	}
	if cerr := f.Close(); cerr != nil {
		os.Remove(dst)
		return false
	}
	cand := cands[best]
	frameMS := int64(0)
	if cand.TimeQuality == "estimated" {
		frameMS = cand.EventTimeMS
	}
	meta := store.EventThumbMeta{
		State: "ready", FrameMS: frameMS, Source: "auto_cover", SourceOffsetMS: cand.RelativeOffsetMS,
		VerifyEngine: vr.Engine, VerifyMS: vr.ElapsedMS, Quality: "motion_nearby",
		Hash: thumbHashOf(data), TimeQuality: cand.TimeQuality,
	}
	ok, perr := r.st.PublishEventThumbCandidate(ctx, eventID, ev.ThumbUpdatedMS, dst, meta)
	if perr != nil || !ok {
		os.Remove(dst)
		r.log.Debug("auto cover: publish refused", "event", eventID, "err", perr)
		r.forgetAutoCover(eventID)
		return false
	}
	r.log.Info("auto cover updated", "event", eventID, "engine", engine, "shadow", shadow,
		"score", cand.Score, "offset_ms", cand.RelativeOffsetMS, "attempt", attempt)
	r.forgetAutoCover(eventID)
	if fresh, ferr := r.st.GetEvent(ctx, eventID); ferr == nil {
		r.publishEvent(fresh)
		r.notifyEvent(fresh)
	}
	return false
}
