package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestEventProtectionCoversPolicyAndEvidenceWindows(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	// Evidence event: protects the window the recorder actually armed
	// (KJ-R59-002), not a fixed +-padding.
	if _, err := st.InsertEvent(ctx, Event{
		LensID: "cam1#1", Type: "motion", StartMS: base, EndMS: base + 8000,
		RecordIntent: "evidence", EvidenceFromMS: base - 2000, EvidenceToMS: base + 12000,
		Detections: "[]",
	}); err != nil {
		t.Fatalf("insert evidence event: %v", err)
	}
	if _, err := st.InsertEvent(ctx, Event{
		LensID: "cam1#1", Type: "person", StartMS: base + 99000, EndMS: base + 125000,
		FirstSeenMS: base + 100000, LastConfirmMS: base + 120000,
		PolicyPreMS: 5000, PolicyPostMS: 10000, PolicyMode: "ai_targets", Detections: "[]",
	}); err != nil {
		t.Fatalf("insert policy event: %v", err)
	}
	// Legacy row without evidence window or policy: only its own display range,
	// no invented padding.
	if _, err := st.InsertEvent(ctx, Event{
		LensID: "cam1#1", Type: "motion", StartMS: base + 200000, EndMS: base + 208000,
		Detections: "[]",
	}); err != nil {
		t.Fatalf("insert legacy event: %v", err)
	}
	prot, err := st.EventProtection(ctx, base-10000, base+300000)
	if err != nil {
		t.Fatalf("EventProtection: %v", err)
	}
	// KJ-R62-005: protection is the union of every window an event depends on
	// (body, applied policy window and recorder-armed evidence window), not a
	// single CASE-selected window.
	if len(prot) != 5 {
		t.Fatalf("protection windows = %d, want 5 (%+v)", len(prot), prot)
	}
	want := map[[2]int64]bool{
		{base, base + 8000}:            true, // evidence event body
		{base - 2000, base + 12000}:    true, // evidence window
		{base + 99000, base + 125000}:  true, // policy event body
		{base + 95000, base + 130000}:  true, // policy window
		{base + 200000, base + 208000}: true, // legacy event body
	}
	for _, p := range prot {
		if p.LensID != "cam1#1" {
			t.Fatalf("unexpected lens %q", p.LensID)
		}
		if !want[[2]int64{p.FromMS, p.ToMS}] {
			t.Fatalf("unexpected protection window %d..%d", p.FromMS, p.ToMS)
		}
		delete(want, [2]int64{p.FromMS, p.ToMS})
	}
	if len(want) != 0 {
		t.Fatalf("missing windows: %v", want)
	}
}

func TestExtendEventEvidenceGrowsWindow(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	id, err := st.InsertEvent(ctx, Event{
		LensID: "cam1#1", Type: "motion", StartMS: base, EndMS: base + 8000,
		EvidenceFromMS: base - 2000, EvidenceToMS: base + 12000, Detections: "[]",
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	// A later trigger extends the end and only moves the start earlier.
	if err := st.ExtendEventEvidence(ctx, id, base-3000, base+26000); err != nil {
		t.Fatalf("extend: %v", err)
	}
	ev, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if ev.EvidenceFromMS != base-3000 || ev.EvidenceToMS != base+26000 {
		t.Fatalf("evidence window = %d..%d", ev.EvidenceFromMS, ev.EvidenceToMS)
	}
	// A shorter later trigger must not shrink the window.
	if err := st.ExtendEventEvidence(ctx, id, base-1000, base+14000); err != nil {
		t.Fatalf("extend2: %v", err)
	}
	ev, err = st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get2: %v", err)
	}
	if ev.EvidenceFromMS != base-3000 || ev.EvidenceToMS != base+26000 {
		t.Fatalf("evidence window shrank to %d..%d", ev.EvidenceFromMS, ev.EvidenceToMS)
	}
}

func insertTestSegment(t *testing.T, st *Store, n int, startMS int64) int64 {
	t.Helper()
	id, err := st.InsertSegment(context.Background(), Segment{
		LensID: "cam1#1", Path: fmt.Sprintf("/tmp/seg-%d.mp4", n),
		StartMS: startMS, EndMS: startMS + 1000, Closed: true,
	})
	if err != nil {
		t.Fatalf("insert segment %d: %v", n, err)
	}
	return id
}

func TestSegmentsKeysetWalkPastProtectedHead(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	ids := make([]int64, 0, 5)
	for i := 0; i < 5; i++ {
		ids = append(ids, insertTestSegment(t, st, i, base+int64(i)*1000))
	}
	// Walk in pages of 2 using the keyset cursor: must see all five once.
	var got []int64
	cursorStart, cursorID := int64(-1), int64(0)
	for {
		segs, err := st.OldestSegmentsAfter(ctx, 2, cursorStart, cursorID)
		if err != nil {
			t.Fatalf("OldestSegmentsAfter: %v", err)
		}
		if len(segs) == 0 {
			break
		}
		for _, s := range segs {
			got = append(got, s.ID)
			cursorStart, cursorID = s.StartMS, s.ID
		}
	}
	if len(got) != 5 {
		t.Fatalf("walked %d segments, want 5 (%v)", len(got), got)
	}
	for i, id := range ids {
		if got[i] != id {
			t.Fatalf("order mismatch at %d: got %d want %d", i, got[i], id)
		}
	}
	// Same walk via SegmentsBeforeAfter with a cutoff after the last segment.
	var before []int64
	cursorStart, cursorID = -1, 0
	for {
		segs, err := st.SegmentsBeforeAfter(ctx, base+100_000, 2, cursorStart, cursorID)
		if err != nil {
			t.Fatalf("SegmentsBeforeAfter: %v", err)
		}
		if len(segs) == 0 {
			break
		}
		for _, s := range segs {
			before = append(before, s.ID)
			cursorStart, cursorID = s.StartMS, s.ID
		}
	}
	if len(before) != 5 {
		t.Fatalf("before walk got %d segments, want 5", len(before))
	}
}
