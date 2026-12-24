package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func testJournalRow(t *testing.T, st *Store, seg Segment, state string) {
	t.Helper()
	if _, err := st.exec(context.Background(), `INSERT INTO segment_deletes
		(path, created_ms, updated_ms, segment_id, lens_id, start_ms, end_ms, dev, ino, state, quarantine, reason, meta)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		seg.Path, 1, 1, seg.ID, seg.LensID, seg.StartMS, seg.EndMS, 1, 1, state, seg.Path+".kjdel-1", "test", ""); err != nil {
		t.Fatalf("insert journal: %v", err)
	}
}

// KJ-R65-002: reconcile must not drop the index row of a segment that a delete
// journal still owns (the file is at its quarantine name, not missing).
func TestDropMissingSegmentRefusesJournaled(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	path := filepath.Join(t.TempDir(), "missing.mp4")
	id, err := st.InsertSegment(ctx, Segment{LensID: "cam1#1", Path: path, StartMS: base, EndMS: base + 10000, Codec: "h265", Closed: true})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	seg, _ := st.GetSegment(ctx, id)
	testJournalRow(t, st, seg, SegmentDeleteQuarantined)

	ok, err := st.DropMissingSegment(ctx, id, path, false)
	if !errors.Is(err, ErrSegmentJournaled) || ok {
		t.Fatalf("journaled drop = %v, %v; want ErrSegmentJournaled", ok, err)
	}
	if _, err := st.GetSegment(ctx, id); err != nil {
		t.Fatalf("row must survive: %v", err)
	}
}

// A live event still protects the window: the row stays so playback and the
// coverage report can say "file missing" instead of silently forgetting it.
func TestDropMissingSegmentRefusesProtected(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	path := filepath.Join(t.TempDir(), "protected-missing.mp4")
	id, err := st.InsertSegment(ctx, Segment{LensID: "cam1#1", Path: path, StartMS: base, EndMS: base + 10000, Codec: "h265", Closed: true})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := st.InsertEvent(ctx, Event{LensID: "cam1#1", Type: "person", StartMS: base + 1000, EndMS: base + 4000, FirstSeenMS: base + 2000, LastConfirmMS: base + 5000, PolicyPreMS: 5000, PolicyPostMS: 10000, PolicyMode: "ai_targets", Detections: "[]"}); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	if ok, err := st.DropMissingSegment(ctx, id, path, false); !errors.Is(err, ErrSegmentProtected) || ok {
		t.Fatalf("protected drop = %v, %v; want ErrSegmentProtected", ok, err)
	}
	if _, err := st.GetSegment(ctx, id); err != nil {
		t.Fatalf("row must survive: %v", err)
	}
}

func TestDropMissingSegmentDryRunAndPathCAS(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	path := filepath.Join(t.TempDir(), "gone.mp4")
	id, err := st.InsertSegment(ctx, Segment{LensID: "cam1#1", Path: path, StartMS: base, EndMS: base + 10000, Codec: "h265", Closed: true})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	// Wrong path: the row moved since the sweep listed it.
	if ok, err := st.DropMissingSegment(ctx, id, path+".other", false); err == nil || ok {
		t.Fatalf("path CAS = %v, %v; want refusal", ok, err)
	}
	ok, err := st.DropMissingSegment(ctx, id, path, true)
	if err != nil || !ok {
		t.Fatalf("dry run = %v, %v", ok, err)
	}
	if _, err := st.GetSegment(ctx, id); err != nil {
		t.Fatalf("dry run must keep the row: %v", err)
	}
	ok, err = st.DropMissingSegment(ctx, id, path, false)
	if err != nil || !ok {
		t.Fatalf("drop = %v, %v", ok, err)
	}
	if _, err := st.GetSegment(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("row should be gone, err=%v", err)
	}
}

func TestArchiveSafeMethodsRefuseJournalAndMove(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	base := int64(1_700_000_000_000)
	root := t.TempDir()
	st.SetSegmentRoots([]string{root})
	src := filepath.Join(root, "a.mp4")
	if err := os.WriteFile(src, []byte("segment"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := st.InsertSegment(ctx, Segment{LensID: "cam1#1", Path: src, StartMS: base, EndMS: base + 10000, Codec: "h265", Closed: true})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	seg, _ := st.GetSegment(ctx, id)
	testJournalRow(t, st, seg, SegmentDeleteIntent)
	if err := st.MarkSegmentArchivedSafe(ctx, id, src, 123); !errors.Is(err, ErrSegmentJournaled) {
		t.Fatalf("mark journaled err = %v", err)
	}
	dest := filepath.Join(root, "archive", "a.mp4")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.MoveSegmentPathSafe(ctx, id, src, dest, 123); !errors.Is(err, ErrSegmentJournaled) {
		t.Fatalf("move journaled err = %v", err)
	}
	if err := os.WriteFile(dest, []byte("segment"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Wrong source path: the row changed, refuse rather than repoint by id.
	if err := st.MoveSegmentPathSafe(ctx, id, filepath.Join(root, "other.mp4"), dest, 123); !errors.Is(err, ErrSegmentIdentityChanged) {
		t.Fatalf("move wrong path err = %v", err)
	}
	// Clear the journal (as recovery would) and do a real move.
	if _, err := st.exec(ctx, "DELETE FROM segment_deletes WHERE path = ?", src); err != nil {
		t.Fatal(err)
	}
	if err := st.MoveSegmentPathSafe(ctx, id, src, dest, 456); err != nil {
		t.Fatalf("move: %v", err)
	}
	got, err := st.GetSegment(ctx, id)
	if err != nil || got.Path != dest {
		t.Fatalf("after move = %+v, %v", got, err)
	}
	var archivedAt int64
	if err := st.db.QueryRowContext(ctx, "SELECT COALESCE(archived_at,0) FROM segments WHERE id = ?", id).Scan(&archivedAt); err != nil || archivedAt != 456 {
		t.Fatalf("archived_at = %d, %v; want 456", archivedAt, err)
	}
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source should be removed, err=%v", err)
	}
}
