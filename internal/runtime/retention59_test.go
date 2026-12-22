package runtime

import (
	"context"
	"fmt"
	"testing"
	"time"

	"kanjia/internal/store"
)

// KJ-R59-001: a protected head larger than one retention page must not stop
// the retention sweep from reaching reclaimable segments behind it.
func TestRetentionWalksPastProtectedPage(t *testing.T) {
	rt, st := alertTestRuntime(t)
	ctx := context.Background()
	rt.cfg.Storage.RetainDays = 10
	rt.cfg.Storage.WaterPercent = 100 // capacity loop stays out of the way
	rt.cfg.Storage.MinFreeGB = 0

	base := time.Now().Add(-20 * 24 * time.Hour).UnixMilli()
	// One live policy event protects the first 500 old segments.
	if _, err := st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "person", StartMS: base, EndMS: base + 520_000,
		FirstSeenMS: base + 5_000, LastConfirmMS: base + 520_000,
		PolicyPreMS: 5_000, PolicyPostMS: 0, PolicyMode: "ai_targets", Detections: "[]",
	}); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	for i := 0; i < 500; i++ {
		if _, err := st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: fmt.Sprintf("/tmp/p-%d.mp4", i),
			StartMS: base + int64(i)*1000, EndMS: base + int64(i+1)*1000, Closed: true,
		}); err != nil {
			t.Fatalf("insert protected segment %d: %v", i, err)
		}
	}
	// This one sits past the first page and is not protected: it must go.
	tailPath := fmt.Sprintf("/tmp/tail-%d.mp4", time.Now().UnixNano())
	tailID, err := st.InsertSegment(ctx, store.Segment{
		LensID: "cam1#1", Path: tailPath, StartMS: base + 900_000, EndMS: base + 901_000, Closed: true,
	})
	if err != nil {
		t.Fatalf("insert tail segment: %v", err)
	}
	rt.enforceRetention()

	if _, err := st.GetSegment(ctx, tailID); err == nil {
		t.Fatalf("tail segment %d survived retention: page walk stopped at the protected head", tailID)
	}
	segs, err := st.SegmentsBetween(ctx, base, base+600_000)
	if err != nil {
		t.Fatalf("segments between: %v", err)
	}
	if len(segs) != 500 {
		t.Fatalf("protected segments = %d, want 500", len(segs))
	}
}

// KJ-R59-001: when the capacity threshold cannot be met because every remaining
// segment is protected, retention must pause with an explicit alert instead of
// spinning silently.
func TestRetentionRaisesAlertWhenProtectedBlocksCapacity(t *testing.T) {
	rt, st := alertTestRuntime(t)
	ctx := context.Background()
	rt.cfg.Storage.RetainDays = 0
	rt.cfg.Storage.WaterPercent = 1
	rt.cfg.Storage.MinFreeGB = 1_000_000 // far above any test disk: capacity always "over"

	base := time.Now().Add(-20 * 24 * time.Hour).UnixMilli()
	if _, err := st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "motion", StartMS: base, EndMS: base + 60_000,
		EvidenceFromMS: base, EvidenceToMS: base + 60_000, Detections: "[]",
	}); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: fmt.Sprintf("/tmp/cap-%d.mp4", i),
			StartMS: base + int64(i)*1000, EndMS: base + int64(i+1)*1000, Closed: true,
		}); err != nil {
			t.Fatalf("insert segment %d: %v", i, err)
		}
	}
	rt.enforceRetention()

	open, err := st.ListAlerts(ctx, store.AlertFilter{Open: true})
	if err != nil {
		t.Fatalf("list alerts: %v", err)
	}
	found := false
	for _, a := range open {
		if a.Kind == AlertDiskLow && a.Subject == "retention" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected retention capacity alert, got %+v", open)
	}
	segs, err := st.SegmentsBetween(ctx, base, base+60_000)
	if err != nil {
		t.Fatalf("segments between: %v", err)
	}
	if len(segs) != 3 {
		t.Fatalf("protected segments = %d, want 3", len(segs))
	}
}
