package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/store"
)

// seedEvent inserts an event that finished a while ago.
func seedEvent(t *testing.T, st *store.Store, lens string, startMS, endMS int64) int64 {
	t.Helper()
	id, err := st.InsertEvent(context.Background(), store.Event{
		LensID: lens, Type: "motion", StartMS: startMS, EndMS: endMS,
		Score: 0.5, ThumbPath: "/tmp/thumb.jpg",
	})
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}
	return id
}

func TestBackfillClipsDryRunCountsCandidates(t *testing.T) {
	root := t.TempDir()
	rt, st := reconcileRuntime(t, root)
	now := time.Now().UnixMilli()
	start := now - int64(10*time.Minute/time.Millisecond)
	lens := "cam1#1"
	seedEvent(t, st, lens, start, start+6000)
	segPath := filepath.Join(root, "cam1", "1", "20261201", "120000.mp4")
	if err := os.MkdirAll(filepath.Dir(segPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(segPath, []byte("synthetic-segment"), 0o644); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	if _, err := st.InsertSegment(context.Background(), store.Segment{
		LensID: lens, Path: segPath,
		StartMS: start, EndMS: start + 30000, Closed: true,
	}); err != nil {
		t.Fatalf("insert segment: %v", err)
	}

	rep, err := rt.BackfillClips(context.Background(), 10, true)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	// A dry run must classify without claiming anything was made (KJ-R41).
	if rep.Candidates != 1 || rep.Recoverable != 1 || rep.Made != 0 || rep.Failed != 0 {
		t.Fatalf("report = %+v", rep)
	}
	// Dry run must not touch the event row.
	ev, err := st.ListEvents(context.Background(), store.EventFilter{LensID: lens, Limit: 5})
	if err != nil || len(ev) != 1 {
		t.Fatalf("list: %v %d", err, len(ev))
	}
	if ev[0].ClipPath != "" {
		t.Fatalf("dry run wrote clip path %q", ev[0].ClipPath)
	}
	if ev[0].ClipStatus != "" {
		t.Fatalf("dry run wrote clip status %q", ev[0].ClipStatus)
	}
}

func TestBackfillClipsSkipsEventsWithoutSegment(t *testing.T) {
	rt, st := reconcileRuntime(t, t.TempDir())
	start := time.Now().Add(-time.Hour).UnixMilli()
	seedEvent(t, st, "cam9#1", start, start+5000)

	rep, err := rt.BackfillClips(context.Background(), 10, true)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if rep.Candidates != 1 || rep.Unavailable != 1 || rep.Made != 0 {
		t.Fatalf("report = %+v", rep)
	}
	// Dry run never records the unavailable verdict.
	ev, err := st.ListEvents(context.Background(), store.EventFilter{LensID: "cam9#1", Limit: 5})
	if err != nil || len(ev) != 1 {
		t.Fatalf("list: %v %d", err, len(ev))
	}
	if ev[0].ClipStatus != "" {
		t.Fatalf("dry run wrote clip status %q", ev[0].ClipStatus)
	}
}

func TestBackfillClipsDryRunPartialAndPending(t *testing.T) {
	root := t.TempDir()
	rt, st := reconcileRuntime(t, root)
	now := time.Now().UnixMilli()
	lens := "cam2#1"
	// Event spans 20 s, the only segment covers its last 10 s → partial.
	start := now - int64(30*time.Minute/time.Millisecond)
	// The trigger anchor (first seen) is inside the covered part, so the clip
	// would contain the trigger and is partial; an anchor outside the source
	// is not publishable anymore (KJ-R42-002).
	if _, err := st.InsertEvent(context.Background(), store.Event{
		LensID: lens, Type: "motion", StartMS: start, EndMS: start + 20000,
		FirstSeenMS: start + 12000, Score: 0.5, ThumbPath: "/tmp/thumb.jpg",
	}); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	segPath := filepath.Join(root, "cam2", "1", "20261201", "120100.mp4")
	if err := os.MkdirAll(filepath.Dir(segPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(segPath, []byte("synthetic-segment"), 0o644); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	if _, err := st.InsertSegment(context.Background(), store.Segment{
		LensID: lens, Path: segPath, StartMS: start + 10000, EndMS: start + 25000, Closed: true,
	}); err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	// A young event with no segment yet is pending, not unavailable.
	young := now - int64(2*time.Minute/time.Millisecond)
	seedEvent(t, st, "cam2#2", young, young+3000)

	rep, err := rt.BackfillClips(context.Background(), 10, true)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if rep.Candidates != 2 || rep.Partial != 1 || rep.Pending != 1 || rep.Recoverable != 0 || rep.Unavailable != 0 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestBackfillClipsIgnoresFreshEvents(t *testing.T) {
	rt, st := reconcileRuntime(t, t.TempDir())
	start := time.Now().Add(-10 * time.Second).UnixMilli()
	seedEvent(t, st, "cam1#1", start, start+3000)

	rep, err := rt.BackfillClips(context.Background(), 10, true)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if rep.Candidates != 0 {
		t.Fatalf("expected fresh events to be ignored, got %+v", rep)
	}
}

func TestRetryEventClipRejections(t *testing.T) {
	root := t.TempDir()
	rt, st := reconcileRuntime(t, root)
	ctx := context.Background()
	old := time.Now().Add(-time.Hour).UnixMilli()

	// Unknown event.
	if _, err := rt.RetryEventClip(ctx, 99999); err == nil || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown event err = %v, want ErrNotFound", err)
	}
	// Blocked and unavailable events are terminal for the retry action.
	blocked := seedEvent(t, st, "cam1#1", old, old+3000)
	if err := st.SetEventClipStatus(ctx, blocked, "blocked", "record_disabled"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RetryEventClip(ctx, blocked); !errors.Is(err, ErrClipBlocked) {
		t.Fatalf("blocked err = %v, want ErrClipBlocked", err)
	}
	unavail := seedEvent(t, st, "cam1#1", old, old+3000)
	if err := st.SetEventClipStatus(ctx, unavail, "unavailable", "no_source"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RetryEventClip(ctx, unavail); !errors.Is(err, ErrClipNoSource) {
		t.Fatalf("unavailable err = %v, want ErrClipNoSource", err)
	}
	// Pending is reported as pending without starting a second job.
	pend := seedEvent(t, st, "cam1#1", old, old+3000)
	if err := st.SetEventClipStatus(ctx, pend, "pending", ""); err != nil {
		t.Fatal(err)
	}
	if status, err := rt.RetryEventClip(ctx, pend); err != nil || status != "pending" {
		t.Fatalf("pending = %q, %v", status, err)
	}
	// Ready with a real file on disk is returned as-is.
	dir := t.TempDir()
	ready := seedEvent(t, st, "cam1#1", old, old+3000)
	clip := filepath.Join(dir, "ready.mp4")
	if err := os.WriteFile(clip, []byte("bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateEventClipMeta(ctx, ready, clip, store.EventClipMeta{Status: "ready", Bytes: 5}); err != nil {
		t.Fatal(err)
	}
	if status, err := rt.RetryEventClip(ctx, ready); err != nil || status != "ready" {
		t.Fatalf("ready = %q, %v", status, err)
	}
}

func TestRetryEventClipNoSourceAndInFlight(t *testing.T) {
	rt, st := reconcileRuntime(t, t.TempDir())
	ctx := context.Background()
	old := time.Now().Add(-time.Hour).UnixMilli()

	// Old event with no readable segment: honest terminal verdict, no fake success.
	id := seedEvent(t, st, "cam5#1", old, old+3000)
	if _, err := rt.RetryEventClip(ctx, id); !errors.Is(err, ErrClipNoSource) {
		t.Fatalf("no source err = %v, want ErrClipNoSource", err)
	}
	ev, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if ev.ClipStatus != "unavailable" || ev.ClipError != "no_source" {
		t.Fatalf("event after no-source retry = %s/%s", ev.ClipStatus, ev.ClipError)
	}

	// A second retry while one is in flight is rejected, not duplicated.
	busy := seedEvent(t, st, "cam5#2", old, old+3000)
	if !rt.beginClipRetry(busy) {
		t.Fatal("beginClipRetry refused a fresh event")
	}
	if _, err := rt.RetryEventClip(ctx, busy); !errors.Is(err, ErrClipRetryInProgress) {
		rt.endClipRetry(busy)
		t.Fatalf("in-flight err = %v, want ErrClipRetryInProgress", err)
	}
	rt.endClipRetry(busy)
}

func TestRetryEventClipCutFailureIsTerminalFailed(t *testing.T) {
	root := t.TempDir()
	rt, st := reconcileRuntime(t, root)
	ctx := context.Background()
	old := time.Now().Add(-time.Hour).UnixMilli()
	id := seedEvent(t, st, "cam6#1", old, old+4000)
	segPath := filepath.Join(root, "cam6", "1", "20261201", "120000.mp4")
	if err := os.MkdirAll(filepath.Dir(segPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(segPath, []byte("not-a-real-mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertSegment(ctx, store.Segment{
		LensID: "cam6#1", Path: segPath, StartMS: old - 2000, EndMS: old + 20000, Closed: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RetryEventClip(ctx, id); !errors.Is(err, ErrClipCutFailed) {
		t.Fatalf("cut err = %v, want ErrClipCutFailed", err)
	}
	ev, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if ev.ClipStatus != "failed" || ev.ClipError != "cut_failed" {
		t.Fatalf("event after cut failure = %s/%s", ev.ClipStatus, ev.ClipError)
	}
}
