package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// KJ-R61-004: manual deletion must not remove raw segments that live events
// still depend on, nor segments that are still being written.
func TestDeleteSegmentSafeRejectsProtectedAndOpen(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	segID, err := st.InsertSegment(ctx, Segment{
		LensID: "cam1#1", Path: "/rec/protected.mp4", StartMS: base, EndMS: base + 10000,
		Codec: "h265", Width: 1280, Height: 720, Closed: true,
	})
	if err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	// A policy event protects first_seen-pre .. last_confirm+post.
	if _, err := st.InsertEvent(ctx, Event{
		LensID: "cam1#1", Type: "person", StartMS: base + 1000, EndMS: base + 4000,
		FirstSeenMS: base + 2000, LastConfirmMS: base + 5000,
		PolicyPreMS: 5000, PolicyPostMS: 10000, PolicyMode: "ai_targets", Detections: "[]",
	}); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	if _, err := st.DeleteSegmentSafe(ctx, segID); !errors.Is(err, ErrSegmentProtected) {
		t.Fatalf("protected delete err = %v, want ErrSegmentProtected", err)
	}
	if _, err := st.GetSegment(ctx, segID); err != nil {
		t.Fatalf("protected segment must remain: %v", err)
	}

	openID, err := st.InsertSegment(ctx, Segment{
		LensID: "cam1#1", Path: "/rec/open.mp4", StartMS: base + 100_000, EndMS: base + 110_000,
		Codec: "h265", Closed: false,
	})
	if err != nil {
		t.Fatalf("insert open segment: %v", err)
	}
	if _, err := st.DeleteSegmentSafe(ctx, openID); !errors.Is(err, ErrSegmentOpen) {
		t.Fatalf("open delete err = %v, want ErrSegmentOpen", err)
	}

	// An unprotected closed segment can be deleted and returns its real path.
	freeID, err := st.InsertSegment(ctx, Segment{
		LensID: "cam1#1", Path: "/rec/free.mp4", StartMS: base + 200_000, EndMS: base + 210_000,
		Codec: "h265", Closed: true,
	})
	if err != nil {
		t.Fatalf("insert free segment: %v", err)
	}
	path, err := st.DeleteSegmentSafe(ctx, freeID)
	if err != nil || path != "/rec/free.mp4" {
		t.Fatalf("free delete = %q, %v", path, err)
	}
	if _, err := st.GetSegment(ctx, freeID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("free segment row should be gone, err=%v", err)
	}
}

// KJ-R62-005: an event protects the union of body, policy and evidence windows.
// A segment covered only by the body window (outside the applied policy window)
// must still be protected; the old CASE expression would have deleted it.
func TestDeleteSegmentSafeProtectsBodyOutsidePolicyWindow(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	// Body spans 0..200s; the applied policy window only covers 95s..130s.
	if _, err := st.InsertEvent(ctx, Event{
		LensID: "cam1#1", Type: "person", StartMS: base, EndMS: base + 200_000,
		FirstSeenMS: base + 100_000, LastConfirmMS: base + 120_000,
		PolicyPreMS: 5000, PolicyPostMS: 10_000, PolicyMode: "ai_targets", Detections: "[]",
	}); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	bodyOnlyID, err := st.InsertSegment(ctx, Segment{
		LensID: "cam1#1", Path: "/rec/body-only.mp4", StartMS: base + 150_000, EndMS: base + 160_000,
		Closed: true,
	})
	if err != nil {
		t.Fatalf("insert body-only segment: %v", err)
	}
	if _, err := st.DeleteSegmentSafe(ctx, bodyOnlyID); !errors.Is(err, ErrSegmentProtected) {
		t.Fatalf("body-only protected delete err = %v, want ErrSegmentProtected", err)
	}
	if _, err := st.GetSegment(ctx, bodyOnlyID); err != nil {
		t.Fatalf("body-only protected segment must remain: %v", err)
	}
	// A segment outside all three windows is still deletable.
	freeID, err := st.InsertSegment(ctx, Segment{
		LensID: "cam1#1", Path: "/rec/outside.mp4", StartMS: base + 300_000, EndMS: base + 310_000,
		Closed: true,
	})
	if err != nil {
		t.Fatalf("insert outside segment: %v", err)
	}
	if _, err := st.DeleteSegmentSafe(ctx, freeID); err != nil {
		t.Fatalf("outside delete: %v", err)
	}
}

// KJ-R62-005: the delete writes a durable journal entry in the same
// transaction; completing it clears the entry.
func TestDeleteSegmentSafeJournalsPendingDelete(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	id, err := st.InsertSegment(ctx, Segment{
		LensID: "cam1#1", Path: "/rec/journal.mp4", StartMS: base, EndMS: base + 1000, Closed: true,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	path, err := st.DeleteSegmentSafe(ctx, id)
	if err != nil || path != "/rec/journal.mp4" {
		t.Fatalf("delete = %q, %v", path, err)
	}
	pending, err := st.PendingSegmentDeletes(ctx)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || pending[0] != "/rec/journal.mp4" {
		t.Fatalf("pending = %v, want [/rec/journal.mp4]", pending)
	}
	if err := st.CompleteSegmentDelete(ctx, "/rec/journal.mp4"); err != nil {
		t.Fatalf("complete: %v", err)
	}
	pending, err = st.PendingSegmentDeletes(ctx)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after complete = %v, %v", pending, err)
	}
}
