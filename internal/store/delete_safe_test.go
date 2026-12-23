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
