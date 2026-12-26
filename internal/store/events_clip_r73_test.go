package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// Round 73 (KJ-R73-002): a clip task stuck in a non-terminal state past the
// threshold becomes recoverable/stale_pending; a fresh pending row, an
// already recoverable row and a ready row are left alone.
func TestRecoverStalePendingClips(t *testing.T) {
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
	old := time.Now().Add(-10 * time.Minute).UnixMilli()
	backdate := func(id int64) {
		t.Helper()
		if _, err := st.exec(ctx, `UPDATE events SET clip_updated_ms = ? WHERE id = ?`, old, id); err != nil {
			t.Fatalf("backdate %d: %v", id, err)
		}
	}

	stalePending := insert(100)
	if err := st.SetEventClipStatus(ctx, stalePending, "pending", ""); err != nil {
		t.Fatal(err)
	}
	backdate(stalePending)

	staleQueued := insert(200)
	if err := st.SetEventClipStatus(ctx, staleQueued, "queued", ""); err != nil {
		t.Fatal(err)
	}
	backdate(staleQueued)

	freshPending := insert(300)
	if err := st.SetEventClipStatus(ctx, freshPending, "pending", ""); err != nil {
		t.Fatal(err)
	}

	recoverable := insert(400)
	if err := st.SetEventClipStatus(ctx, recoverable, "recoverable", "restart"); err != nil {
		t.Fatal(err)
	}

	ready := insert(500)
	if err := st.UpdateEventClipMeta(ctx, ready, "/clips/cam/r.mp4", EventClipMeta{Status: "ready"}); err != nil {
		t.Fatal(err)
	}

	cutoff := time.Now().Add(-5 * time.Minute).UnixMilli()
	n, err := st.RecoverStalePendingClips(ctx, cutoff)
	if err != nil {
		t.Fatalf("recover stale: %v", err)
	}
	if n != 2 {
		t.Fatalf("recovered %d, want 2", n)
	}
	for _, id := range []int64{stalePending, staleQueued} {
		ev, err := st.GetEvent(ctx, id)
		if err != nil {
			t.Fatalf("get %d: %v", id, err)
		}
		if ev.ClipStatus != "recoverable" || ev.ClipError != "stale_pending" {
			t.Fatalf("event %d = %q/%q, want recoverable/stale_pending", id, ev.ClipStatus, ev.ClipError)
		}
		if ev.ClipUpdatedMS < cutoff {
			t.Fatalf("event %d clip_updated_ms = %d, want touched", id, ev.ClipUpdatedMS)
		}
	}
	ev, _ := st.GetEvent(ctx, freshPending)
	if ev.ClipStatus != "pending" {
		t.Fatalf("fresh pending changed: %q/%q", ev.ClipStatus, ev.ClipError)
	}
	ev, _ = st.GetEvent(ctx, recoverable)
	if ev.ClipStatus != "recoverable" || ev.ClipError != "restart" {
		t.Fatalf("recoverable changed: %q/%q", ev.ClipStatus, ev.ClipError)
	}
	ev, _ = st.GetEvent(ctx, ready)
	if ev.ClipStatus != "ready" {
		t.Fatalf("ready changed: %q", ev.ClipStatus)
	}
	// A second sweep with the same cutoff changes nothing.
	if n, err := st.RecoverStalePendingClips(ctx, cutoff); err != nil || n != 0 {
		t.Fatalf("second sweep = %d, %v; want 0, nil", n, err)
	}
}

// Round 73 (KJ-R72-002 / KJ-R73-002): the pooled read handle can lag behind
// the write handle (WAL snapshot). GetEvent must re-check the write handle on
// a miss before it reports ErrNotFound.
func TestGetEventFallsBackToWriteHandleOnReadMiss(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	// A second database opened before the event exists stands in for a read
	// connection whose snapshot is behind: it has the schema but not the row.
	lag, err := Open(filepath.Join(t.TempDir(), "lag.db"))
	if err != nil {
		t.Fatalf("open lag store: %v", err)
	}
	defer lag.Close()

	id, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	orig := st.db
	st.db = lag.db
	defer func() { st.db = orig }()

	// Prove the lagging handle really misses the row (the bug condition).
	if _, err := scanEvent(st.db.QueryRowContext(ctx, eventColumns+` WHERE id = ?`, id)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("lagging handle: err = %v, want ErrNotFound", err)
	}
	ev, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("GetEvent with lagging read handle: %v", err)
	}
	if ev.ID != id || ev.LensID != "cam#1" {
		t.Fatalf("event = %+v", ev)
	}
	// A genuinely missing row still reports ErrNotFound.
	if _, err := st.GetEvent(ctx, id+1000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing event: err = %v, want ErrNotFound", err)
	}
}
