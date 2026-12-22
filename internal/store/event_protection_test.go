package store

import (
	"context"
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
	if _, err := st.InsertEvent(ctx, Event{
		LensID: "cam1#1", Type: "motion", StartMS: base, EndMS: base + 8000,
		RecordIntent: "evidence", Detections: "[]",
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
	prot, err := st.EventProtection(ctx, base-10000, base+200000)
	if err != nil {
		t.Fatalf("EventProtection: %v", err)
	}
	if len(prot) != 2 {
		t.Fatalf("protection windows = %d, want 2 (%+v)", len(prot), prot)
	}
	want := map[[2]int64]bool{
		{base - 5000, base + 18000}:   true,
		{base + 95000, base + 130000}: true,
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
