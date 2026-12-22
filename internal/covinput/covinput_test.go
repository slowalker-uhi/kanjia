package covinput

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kanjia/internal/store"
)

func TestPolicyWindowClampsNegativeFrom(t *testing.T) {
	e := store.Event{FirstSeenMS: 1000, PolicyPreMS: 5000, LastConfirmMS: 8000, PolicyPostMS: 2000}
	from, to := PolicyWindow(e)
	if from != 0 || to != 10000 {
		t.Fatalf("PolicyWindow = %d..%d, want 0..10000", from, to)
	}
}

func TestBuildEligibilityAndPolicyCoverage(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	good := filepath.Join(root, "a.mp4")
	if err := os.WriteFile(good, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(root, "empty.mp4")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(other, "b.mp4")
	if err := os.WriteFile(outside, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(root, "missing.mp4")

	base := int64(100_000)
	e := store.Event{
		ID: 1, LensID: "L1", Type: "person", StartMS: base, EndMS: base + 20_000,
		FirstSeenMS: base + 5_000, ConfirmMS: base + 6_000, LastConfirmMS: base + 10_000,
		PolicyPreMS: 5_000, PolicyPostMS: 10_000, PolicyMode: "ai_targets", PolicyRev: 1,
	}
	segs := []store.Segment{
		{ID: 1, LensID: "L1", Path: good, StartMS: base, EndMS: base + 15_000, Closed: true},
		{ID: 2, LensID: "L1", Path: empty, StartMS: base + 15_000, EndMS: base + 16_000, Closed: true},
		{ID: 3, LensID: "L1", Path: outside, StartMS: base + 16_000, EndMS: base + 17_000, Closed: true},
		{ID: 4, LensID: "L1", Path: missing, StartMS: base + 17_000, EndMS: base + 18_000, Closed: true},
		{ID: 5, LensID: "L1", Path: good, StartMS: base + 18_000, EndMS: base + 19_000, Closed: false},
		{ID: 6, LensID: "L1", Path: good, StartMS: base + 19_000, EndMS: base + 20_000, Closed: true, Error: "write failed"},
		{ID: 7, LensID: "L2", Path: good, StartMS: base, EndMS: base + 20_000, Closed: true},
	}
	opt := Options{
		Segments: func(ctx context.Context, fromMS, toMS int64) ([]store.Segment, error) { return segs, nil },
		Open:     map[string]OpenStat{},
		Roots:    []string{root},
		NowMS:    base + 30_000,
	}
	em := Build(context.Background(), []store.Event{e}, opt)[0]
	if em.LensErr || !em.HasPolicy {
		t.Fatalf("unexpected lensErr=%v hasPolicy=%v", em.LensErr, em.HasPolicy)
	}
	want := Eligibility{Total: 6, NotClosed: 1, HasError: 1, OutOfRoot: 2, Unreadable: 1, Readable: 1}
	if em.Eligibility != want {
		t.Fatalf("eligibility = %+v, want %+v", em.Eligibility, want)
	}
	if em.PolicyResult == nil || em.PolicyResult.Status != "partial" {
		t.Fatalf("policy result = %+v", em.PolicyResult)
	}
	if em.PolicyResult.CoveredMS != 15_000 || em.PolicyResult.UnrecoverableMS != 5_000 {
		t.Fatalf("covered=%d unrecoverable=%d, want 15000/5000", em.PolicyResult.CoveredMS, em.PolicyResult.UnrecoverableMS)
	}
	if em.PolicyResult.RequiredFromMS != base || em.PolicyResult.RequiredToMS != base+20_000 {
		t.Fatalf("window = %d..%d", em.PolicyResult.RequiredFromMS, em.PolicyResult.RequiredToMS)
	}
	if em.Fingerprint == "" {
		t.Fatal("fingerprint is empty")
	}
}

func TestBuildNoPolicyAndLensQueryError(t *testing.T) {
	e := store.Event{ID: 2, LensID: "L1", Type: "motion", StartMS: 1000, EndMS: 5000}
	em := Build(context.Background(), []store.Event{e}, Options{
		Segments: func(ctx context.Context, fromMS, toMS int64) ([]store.Segment, error) {
			return nil, context.DeadlineExceeded
		},
		NowMS: 10_000,
	})[0]
	if !em.LensErr || em.HasPolicy {
		t.Fatalf("lensErr=%v hasPolicy=%v", em.LensErr, em.HasPolicy)
	}
	if em.RawResult.Status != "unknown" {
		t.Fatalf("raw status = %q, want unknown", em.RawResult.Status)
	}
}
