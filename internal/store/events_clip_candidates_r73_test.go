package store

import (
	"context"
	"testing"
	"time"
)

// Round 73 (KJ-R73-003): the backfill can restrict candidates to the
// interrupted reason codes so the startup drain targets restart/shutdown rows
// instead of the older legacy no-clip rows.
func TestEventsClipCandidatesFilterByClipError(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	insert := func(start int64) int64 {
		t.Helper()
		id, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: start, EndMS: start + 10})
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		return id
	}
	restart := insert(100)
	if err := st.SetEventClipStatus(ctx, restart, "recoverable", "restart"); err != nil {
		t.Fatal(err)
	}
	shutdown := insert(200)
	if err := st.SetEventClipStatus(ctx, shutdown, "recoverable", "shutdown"); err != nil {
		t.Fatal(err)
	}
	cut := insert(300)
	if err := st.SetEventClipStatus(ctx, cut, "failed", "cut_failed"); err != nil {
		t.Fatal(err)
	}
	insert(400) // legacy, no clip attempted

	before := time.Now().Add(time.Minute).UnixMilli()
	all, err := st.EventsClipCandidates(ctx, ClipQuery{BeforeMS: before, Limit: 10})
	if err != nil {
		t.Fatalf("all candidates: %v", err)
	}
	if len(all) != 4 {
		t.Fatalf("all candidates = %d, want 4", len(all))
	}
	prio, err := st.EventsClipCandidates(ctx, ClipQuery{BeforeMS: before, Limit: 10, ClipErrors: ClipInterruptedErrors})
	if err != nil {
		t.Fatalf("interrupted candidates: %v", err)
	}
	if len(prio) != 2 || prio[0].ID != restart || prio[1].ID != shutdown {
		t.Fatalf("interrupted candidates = %+v, want ids %d,%d", prio, restart, shutdown)
	}
}

// Round 73 (KJ-R73-003): a confirmed no-source row (unavailable, no path) must
// leave the automatic candidate set; otherwise every sweep re-scans it.
func TestEventsClipCandidatesExcludeUnavailable(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	unavail, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 100, EndMS: 110})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := st.SetEventClipStatus(ctx, unavail, "unavailable", "no_source"); err != nil {
		t.Fatal(err)
	}
	legacy, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 200, EndMS: 210})
	if err != nil {
		t.Fatalf("insert legacy: %v", err)
	}
	got, err := st.EventsClipCandidates(ctx, ClipQuery{BeforeMS: time.Now().Add(time.Minute).UnixMilli(), Limit: 10})
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	if len(got) != 1 || got[0].ID != legacy {
		t.Fatalf("candidates = %+v, want only legacy row %d", got, legacy)
	}
}
