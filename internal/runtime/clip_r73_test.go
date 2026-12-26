package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"kanjia/internal/media"
	"kanjia/internal/store"
)

// clipTestFrames builds a short continuous H.264 sequence (1 s GOP) so
// recorder.WriteClip can mux a real clip without ffmpeg.
func clipTestFrames(base int64) []media.Frame {
	frames := make([]media.Frame, 0, 6)
	for i := 0; i < 3; i++ {
		pts := base + int64(i)*1_000_000
		frames = append(frames, clipKey(pts), clipInter(pts+500_000))
	}
	return frames
}

func clipTestJob(id, gen int64) clipJob {
	base := int64(10_000_000)
	return clipJob{
		eventID: id, gen: gen, lens: "cam#1",
		anchorUS:  base + 1_000_000,
		reqFromMS: base / 1000, reqToMS: (base + 2_000_000) / 1000,
		frames: clipTestFrames(base),
	}
}

func clipTestPartPath(r *Runtime, id, gen int64) string {
	return filepath.Join(r.cfg.ClipsDir(), sanitizeLens("cam#1"), fmt.Sprintf("%d.g%d.part", id, gen))
}

// Round 73 (KJ-R73-002): a queued job that sees shutdown marks its row
// recoverable/shutdown instead of returning silently and leaving it pending.
func TestClipProcessStoppingMarksShutdown(t *testing.T) {
	r, _ := clipTestRuntime(t)
	ctx := context.Background()
	id, err := r.st.InsertEvent(ctx, store.Event{LensID: "cam#1", Type: "motion", StartMS: 1, EndMS: 2})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	gen, err := r.st.BumpEventClipGen(ctx, id)
	if err != nil {
		t.Fatalf("gen: %v", err)
	}
	if err := r.st.SetEventClipStatus(ctx, id, "pending", ""); err != nil {
		t.Fatalf("pending: %v", err)
	}

	r.stopping.Store(true)
	r.clips.process(clipJob{eventID: id, gen: gen, lens: "cam#1"})
	r.stopping.Store(false)

	ev, err := r.st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if ev.ClipStatus != "recoverable" || ev.ClipError != "shutdown" {
		t.Fatalf("status=%q err=%q, want recoverable/shutdown", ev.ClipStatus, ev.ClipError)
	}
}

// Round 73 (KJ-R73-002): a failing publish lookup logs a WARN, marks the row
// recoverable/publish_lookup_failed and removes the temp file.
func TestClipProcessPublishLookupFailureMarksRecoverable(t *testing.T) {
	r, _ := clipTestRuntime(t)
	ctx := context.Background()
	id, err := r.st.InsertEvent(ctx, store.Event{LensID: "cam#1", Type: "motion", StartMS: 1, EndMS: 2})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	gen, err := r.st.BumpEventClipGen(ctx, id)
	if err != nil {
		t.Fatalf("gen: %v", err)
	}
	if err := r.st.SetEventClipStatus(ctx, id, "pending", ""); err != nil {
		t.Fatalf("pending: %v", err)
	}

	// Make the publish lookup fail: closing the pooled read handle makes
	// GetEvent return an error while the single write handle stays usable.
	if err := r.st.DB().Close(); err != nil {
		t.Fatalf("close read handle: %v", err)
	}
	r.clips.process(clipTestJob(id, gen))

	if _, err := os.Stat(clipTestPartPath(r, id, gen)); !os.IsNotExist(err) {
		t.Fatalf("part file left behind: %v", err)
	}
	// Verify through a fresh handle on the same database file.
	verify, err := store.Open(r.st.Path())
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer verify.Close()
	ev, err := verify.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if ev.ClipStatus != "recoverable" || ev.ClipError != "publish_lookup_failed" {
		t.Fatalf("status=%q err=%q, want recoverable/publish_lookup_failed", ev.ClipStatus, ev.ClipError)
	}
	if ev.ClipPath != "" {
		t.Fatalf("clip path = %q, want empty", ev.ClipPath)
	}
}

// Round 73 (KJ-R73-002): a job whose generation was superseded stays quiet and
// does not touch the row or leave its temp file behind.
func TestClipProcessStaleGenerationStaysQuiet(t *testing.T) {
	r, _ := clipTestRuntime(t)
	ctx := context.Background()
	id, err := r.st.InsertEvent(ctx, store.Event{LensID: "cam#1", Type: "motion", StartMS: 1, EndMS: 2})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	gen1, err := r.st.BumpEventClipGen(ctx, id)
	if err != nil {
		t.Fatalf("gen1: %v", err)
	}
	if _, err := r.st.BumpEventClipGen(ctx, id); err != nil {
		t.Fatalf("gen2: %v", err)
	}
	if err := r.st.SetEventClipStatus(ctx, id, "pending", ""); err != nil {
		t.Fatalf("pending: %v", err)
	}

	r.clips.process(clipTestJob(id, gen1))

	ev, err := r.st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if ev.ClipStatus != "pending" || ev.ClipError != "" || ev.ClipPath != "" {
		t.Fatalf("stale generation changed the row: %q/%q path=%q", ev.ClipStatus, ev.ClipError, ev.ClipPath)
	}
	if _, err := os.Stat(clipTestPartPath(r, id, gen1)); !os.IsNotExist(err) {
		t.Fatalf("part file left behind: %v", err)
	}
}
