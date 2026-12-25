package store

import (
	"context"
	"testing"
	"time"
)

func insertDiagEvent(t *testing.T, st *Store) int64 {
	t.Helper()
	id, err := st.InsertEvent(context.Background(), Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 1000, EndMS: 2000, Detections: "[]"})
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}
	return id
}

// Round 69 (KJ-R69-003): the sample is one read transaction, so both probes
// come from the same snapshot and the transaction is released before return.
func TestDiagnoseEventLookupReadsOneSnapshotAndReleasesIt(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	id := insertDiagEvent(t, st)

	d := st.DiagnoseEventLookup(ctx, id)
	if !d.ReadTxOK || !d.VisibleRead || !d.WriteChecked || !d.VisibleWrite {
		t.Fatalf("diag = %+v, want a visible row on a successful read tx and the write handle", d)
	}
	if d.MaxID != id {
		t.Fatalf("max id = %d, want %d", d.MaxID, id)
	}
	if d.ReadErr != "" || d.WriteErr != "" {
		t.Fatalf("diag errors: read=%q write=%q", d.ReadErr, d.WriteErr)
	}
	if inUse := st.db.Stats().InUse; inUse != 0 {
		t.Fatalf("read connections still in use after the sample: %d", inUse)
	}

	// A row committed after the sample is visible to the next sample: no
	// snapshot from the previous call is still open.
	id2 := insertDiagEvent(t, st)
	d2 := st.DiagnoseEventLookup(ctx, id2)
	if !d2.VisibleRead || d2.MaxID != id2 {
		t.Fatalf("second sample did not see the new row: %+v", d2)
	}
}

func TestDiagnoseEventLookupMissingIDIsNotVisible(t *testing.T) {
	st := openTemp(t)
	id := insertDiagEvent(t, st)
	d := st.DiagnoseEventLookup(context.Background(), id+1000)
	if d.VisibleRead || d.VisibleWrite {
		t.Fatalf("missing id reported visible: %+v", d)
	}
	if !d.ReadTxOK || d.ReadErr != "" || d.MaxID != id {
		t.Fatalf("diag = %+v, want a clean read of max id %d", d, id)
	}
}

// The write-handle probe uses TryLock: a diagnostic must never queue behind a
// writer (it is only evidence, not a request the user waits for).
func TestDiagnoseEventLookupDoesNotWaitForTheWriteGate(t *testing.T) {
	st := openTemp(t)
	id := insertDiagEvent(t, st)

	st.writeMu.Lock()
	defer st.writeMu.Unlock()
	start := time.Now()
	d := st.DiagnoseEventLookup(context.Background(), id)
	elapsed := time.Since(start)

	if d.WriteChecked {
		t.Fatalf("write handle sampled while the write gate was held: %+v", d)
	}
	if d.VisibleWrite {
		t.Fatalf("visible_write set without a check: %+v", d)
	}
	if !d.VisibleRead || d.ReadErr != "" {
		t.Fatalf("read side should still work: %+v", d)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("diagnostic waited %v for the write gate", elapsed)
	}
}

func TestDiagnoseEventLookupCanceledContextReportsReadError(t *testing.T) {
	st := openTemp(t)
	insertDiagEvent(t, st)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d := st.DiagnoseEventLookup(ctx, 1)
	if d.VisibleRead || d.ReadTxOK {
		t.Fatalf("canceled sample reported a read: %+v", d)
	}
	if d.ReadErr == "" {
		t.Fatalf("canceled sample has no error: %+v", d)
	}
}
