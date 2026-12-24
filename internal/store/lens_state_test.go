package store

import (
	"context"
	"testing"
	"time"
)

func TestLensStateEventsInsertAndListOrder(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	// Insert out of order to prove the read order is (at_ms, id), not insertion order.
	rows := []LensStateEvent{
		{LensID: "cam-1#0", State: LensStateRecording, Reason: "frames_flowing", AtMS: 3000, LastFrameMS: 2990, Gen: 2, Evidence: LensEvidenceUnknown, Mode: "continuous"},
		{LensID: "cam-1#0", State: LensStateNoSourceFrames, Reason: "no_frames_3s", AtMS: 1000, LastFrameMS: 900, Gen: 1, Evidence: LensEvidenceLensNoFrames, Mode: "continuous"},
		{LensID: "cam-2#0", State: LensStatePolicyIdle, Reason: "record_off", AtMS: 2000, Evidence: LensEvidencePolicy, Mode: "continuous"},
	}
	for _, e := range rows {
		if err := st.InsertLensStateEvent(ctx, e); err != nil {
			t.Fatalf("insert %+v: %v", e, err)
		}
	}

	all, err := st.ListLensStateEvents(ctx, "", 0, 0, 0)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("got %d rows, want 3", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].AtMS > all[i].AtMS {
			t.Fatalf("rows not ascending by at_ms: %+v", all)
		}
	}
	if all[0].State != LensStateNoSourceFrames || all[0].Evidence != LensEvidenceLensNoFrames || all[0].LastFrameMS != 900 || all[0].Gen != 1 {
		t.Fatalf("first row lost fields: %+v", all[0])
	}
	if all[1].LensID != "cam-2#0" || all[2].LensID != "cam-1#0" {
		t.Fatalf("unexpected order: %+v", all)
	}

	// A lens filter returns only that lens, within the time window.
	only, err := st.ListLensStateEvents(ctx, "cam-1#0", 1500, 0, 0)
	if err != nil {
		t.Fatalf("list lens: %v", err)
	}
	if len(only) != 1 || only[0].AtMS != 3000 || only[0].State != LensStateRecording {
		t.Fatalf("filtered rows = %+v, want only the 3000 recording row", only)
	}
	// A bounded window excludes the later row.
	window, err := st.ListLensStateEvents(ctx, "cam-1#0", 0, 1500, 0)
	if err != nil {
		t.Fatalf("list window: %v", err)
	}
	if len(window) != 1 || window[0].AtMS != 1000 {
		t.Fatalf("window rows = %+v, want only the 1000 row", window)
	}
}

func TestLensStateEventsLimit(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	for i := 0; i < 30; i++ {
		if err := st.InsertLensStateEvent(ctx, LensStateEvent{
			LensID: "cam-1#0", State: LensStateRecording, AtMS: int64(1000 + i),
		}); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	got, err := st.ListLensStateEvents(ctx, "cam-1#0", 0, 0, 5)
	if err != nil {
		t.Fatalf("list limit 5: %v", err)
	}
	if len(got) != 5 || got[0].AtMS != 1000 || got[4].AtMS != 1004 {
		t.Fatalf("limit 5 = %d rows, first %d last %d", len(got), got[0].AtMS, got[len(got)-1].AtMS)
	}
	// Default limit is 200: 30 rows all come back.
	def, err := st.ListLensStateEvents(ctx, "", 0, 0, 0)
	if err != nil {
		t.Fatalf("list default: %v", err)
	}
	if len(def) != 30 {
		t.Fatalf("default limit returned %d rows, want 30", len(def))
	}
	// An absurd limit is capped at 1000, not passed through to SQLite.
	if _, err := st.ListLensStateEvents(ctx, "", 0, 0, 100000); err != nil {
		t.Fatalf("list capped: %v", err)
	}

	// A row without a lens or state is rejected instead of written blind.
	if err := st.InsertLensStateEvent(ctx, LensStateEvent{State: LensStateRecording}); err == nil {
		t.Fatal("insert without lens should fail")
	}
	if err := st.InsertLensStateEvent(ctx, LensStateEvent{LensID: "cam-1#0"}); err == nil {
		t.Fatal("insert without state should fail")
	}
}

func TestLensStateEventsPruneByAge(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	old := now - 40*24*int64(time.Hour/time.Millisecond)
	for _, at := range []int64{old, old + 1, now - 1000, now} {
		if err := st.InsertLensStateEvent(ctx, LensStateEvent{LensID: "cam-1#0", State: LensStateRecording, AtMS: at}); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	n, err := st.PruneLensStateEvents(ctx, int64(LensStateRetentionDays)*24*int64(time.Hour/time.Millisecond), LensStateMaxRows)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if n != 2 {
		t.Fatalf("pruned %d rows, want 2 (older than 30 days)", n)
	}
	left, err := st.ListLensStateEvents(ctx, "", 0, 0, 0)
	if err != nil {
		t.Fatalf("list after prune: %v", err)
	}
	if len(left) != 2 {
		t.Fatalf("left %d rows, want 2", len(left))
	}
	for _, e := range left {
		if e.AtMS < now-1000 {
			t.Fatalf("a row older than 30 days survived: %+v", e)
		}
	}
}

func TestLensStateEventsPruneByRowCap(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	for i := 0; i < 25; i++ {
		if err := st.InsertLensStateEvent(ctx, LensStateEvent{LensID: "cam-1#0", State: LensStateRecording, AtMS: now - int64(25-i)*1000}); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	n, err := st.PruneLensStateEvents(ctx, 0, 10)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if n != 15 {
		t.Fatalf("pruned %d rows, want 15", n)
	}
	left, err := st.ListLensStateEvents(ctx, "", 0, 0, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(left) != 10 {
		t.Fatalf("left %d rows, want the newest 10", len(left))
	}
	if left[0].AtMS != now-10000 || left[9].AtMS != now-1000 {
		t.Fatalf("kept window = %d..%d, want %d..%d", left[0].AtMS, left[9].AtMS, now-10000, now-1000)
	}
	// Pruning an empty dimension is a no-op, not a full table wipe.
	n, err = st.PruneLensStateEvents(ctx, 0, 0)
	if err != nil {
		t.Fatalf("no-op prune: %v", err)
	}
	if n != 0 {
		t.Fatalf("no-op prune deleted %d rows", n)
	}
}
