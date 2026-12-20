package store

import (
	"context"
	"testing"
)

// KJ-R51: the snapshot lifecycle is stored on the event row and published
// under an attempt CAS so an older worker cannot overwrite a newer result.
func TestEventThumbLifecycleCAS(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	id, err := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbState: "pending", ThumbError: "no_rgb_frame", ThumbUpdatedMS: 1500,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	ev, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if ev.ThumbState != "pending" || ev.ThumbError != "no_rgb_frame" || ev.ThumbUpdatedMS != 1500 {
		t.Fatalf("thumb fields not persisted: %+v", ev)
	}

	// A stale attempt (99) must not publish over the pending row.
	ok, err := st.UpdateEventThumb(ctx, id, 99, "/thumbs/x.jpg", EventThumbMeta{
		State: "ready", FrameMS: 1100, Source: "raw_segment",
	})
	if err != nil || ok {
		t.Fatalf("stale update = %v, %v; want false, nil", ok, err)
	}

	attempt, ok, err := st.ClaimEventThumb(ctx, id)
	if err != nil || !ok || attempt != 1 {
		t.Fatalf("claim = %d, %v, %v; want 1, true, nil", attempt, ok, err)
	}
	// Claiming again while still pending bumps the attempt; the first worker's
	// attempt 1 is now stale.
	attempt2, ok, err := st.ClaimEventThumb(ctx, id)
	if err != nil || !ok || attempt2 != 2 {
		t.Fatalf("second claim = %d, %v, %v; want 2, true, nil", attempt2, ok, err)
	}
	ok, err = st.UpdateEventThumb(ctx, id, 1, "/thumbs/stale.jpg", EventThumbMeta{State: "ready"})
	if err != nil || ok {
		t.Fatalf("superseded worker published: ok=%v err=%v", ok, err)
	}
	ok, err = st.UpdateEventThumb(ctx, id, 2, "/thumbs/final.jpg", EventThumbMeta{
		State: "ready", FrameMS: 1100, Source: "raw_segment",
	})
	if err != nil || !ok {
		t.Fatalf("current worker update = %v, %v; want true, nil", ok, err)
	}
	ev, _ = st.GetEvent(ctx, id)
	if ev.ThumbPath != "/thumbs/final.jpg" || ev.ThumbState != "ready" || ev.ThumbSource != "raw_segment" ||
		ev.ThumbFrameMS != 1100 || ev.ThumbAttempt != 2 || ev.ThumbError != "" {
		t.Fatalf("ready meta not persisted: %+v", ev)
	}
	// A terminal row can no longer be claimed.
	if _, ok, _ := st.ClaimEventThumb(ctx, id); ok {
		t.Fatalf("claimed a non-pending row")
	}

	// Pending rows left by a previous process are closed at startup.
	oldID, _ := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 3000, EndMS: 4000,
		ThumbState: "pending", ThumbError: "concealment_frame", ThumbUpdatedMS: 100,
	})
	freshID, _ := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 5000, EndMS: 6000,
		ThumbState: "pending", ThumbError: "no_rgb_frame", ThumbUpdatedMS: 50000,
	})
	n, err := st.ExpirePendingThumbs(ctx, 1000)
	if err != nil || n != 1 {
		t.Fatalf("expire = %d, %v; want 1, nil", n, err)
	}
	old, _ := st.GetEvent(ctx, oldID)
	if old.ThumbState != "unavailable" || old.ThumbError != "source_frame_expired" {
		t.Fatalf("old pending not expired: %+v", old)
	}
	fresh, _ := st.GetEvent(ctx, freshID)
	if fresh.ThumbState != "pending" {
		t.Fatalf("fresh pending was expired: %+v", fresh)
	}
}

// KJ-R51: an existing database created before the snapshot columns must open
// and keep its events readable (additive migration only).
func TestEventThumbMigrationKeepsOldRows(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	id, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "person", StartMS: 10, EndMS: 20, ThumbPath: "/thumbs/old.jpg"})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	ev, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if ev.ThumbPath != "/thumbs/old.jpg" || ev.ThumbState != "" || ev.ThumbAttempt != 0 {
		t.Fatalf("legacy row not readable with empty thumb state: %+v", ev)
	}
}
