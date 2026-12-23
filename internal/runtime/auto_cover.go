package runtime

// Round 61 (KJ-R60-001): automatic cover selection for new events.
//
// The trigger frame saved by writeThumbResult is always kept as the initial
// cover. When the event has raw media and no same-frame detection evidence,
// a bounded low-frequency background job reuses the same candidate builder
// and scoring contract as the manual workbench (Go reference + Rust
// cover-score helper), and replaces the initial cover at most once when a
// clearly better localized-motion candidate is found. Manual selections are
// never overwritten: only events whose ThumbSource is still trigger_frame are
// eligible.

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
	autoCoverDelayMS   = 2500
	autoCoverTimeout   = 25 * time.Second
	autoCoverMinScore  = 10.0
)

func (r *Runtime) autoCoverEnsureInit() {
	r.coverEnsureInit()
	r.autoCoverOnce.Do(func() {
		r.autoCoverCh = make(chan int64, autoCoverQueueSize)
		r.wg.Add(1)
		go r.autoCoverWorker()
	})
}

// scheduleAutoCover queues one new event for the bounded auto-cover worker.
// It never blocks the recording/AI path: when the small queue is full the
// event keeps its initial trigger cover.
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
			// Give the writer a moment so the trigger segment is usually
			// closed before the bounded candidate extraction runs.
			t := time.NewTimer(autoCoverDelayMS * time.Millisecond)
			select {
			case <-base.Done():
				t.Stop()
				return
			case <-t.C:
			}
			ctx, cancel := context.WithTimeout(base, autoCoverTimeout)
			r.autoSelectCover(ctx, id)
			cancel()
		}
	}
}

// autoSelectCover runs one bounded candidate job for a new event and, only on
// clear localized-motion evidence, publishes the better frame as the cover.
func (r *Runtime) autoSelectCover(ctx context.Context, eventID int64) {
	ev, err := r.st.GetEvent(ctx, eventID)
	if err != nil {
		return
	}
	if ev.ThumbState != "ready" || ev.ThumbSource != ThumbSourceTrigger {
		return
	}
	if ev.ThumbQuality == "target_present" || ev.ThumbQuality == "trigger_visible" {
		return
	}
	dir := filepath.Join(r.cfg.ThumbsDir(), "candidates", fmt.Sprintf("auto-%d", eventID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	defer os.RemoveAll(dir)
	jobID := fmt.Sprintf("auto%d", eventID)
	cands, files, state, _, engine, _ := r.buildCoverCandidates(ctx, ev, dir, jobID)
	if state != "ready" || len(cands) == 0 {
		return
	}
	best := -1
	bestScore := autoCoverMinScore
	for i := range cands {
		c := cands[i]
		if c.ReasonCode == "localized_current" && c.Present == "current" &&
			c.Quality == "motion_nearby" && c.Score > bestScore {
			best = i
			bestScore = c.Score
		}
	}
	if best < 0 || best >= len(files) {
		return
	}
	data, err := os.ReadFile(files[best])
	if err != nil {
		return
	}
	vr := r.verifier().Verify(ctx, data)
	if !vr.OK {
		return
	}
	sub := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(ev.LensID), time.Now().Format("20060102"))
	if err := os.MkdirAll(sub, 0o755); err != nil {
		return
	}
	dst := filepath.Join(sub, fmt.Sprintf("%d-auto-%d.jpg", eventID, time.Now().UnixMilli()))
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return
	}
	if _, werr := f.Write(data); werr != nil {
		f.Close()
		os.Remove(dst)
		return
	}
	if cerr := f.Close(); cerr != nil {
		os.Remove(dst)
		return
	}
	cand := cands[best]
	frameMS := int64(0)
	if cand.TimeQuality == "estimated" {
		frameMS = cand.EventTimeMS
	}
	meta := store.EventThumbMeta{
		State: "ready", FrameMS: frameMS, Source: "auto_cover", SourceOffsetMS: cand.RelativeOffsetMS,
		VerifyEngine: vr.Engine, VerifyMS: vr.ElapsedMS, Quality: "motion_nearby",
	}
	ok, perr := r.st.PublishEventThumbCandidate(ctx, eventID, ev.ThumbUpdatedMS, dst, meta)
	if perr != nil || !ok {
		os.Remove(dst)
		return
	}
	r.log.Info("auto cover updated", "event", eventID, "engine", engine, "score", cand.Score,
		"offset_ms", cand.RelativeOffsetMS)
	if fresh, ferr := r.st.GetEvent(ctx, eventID); ferr == nil {
		r.publishEvent(fresh)
		r.notifyEvent(fresh)
	}
}
