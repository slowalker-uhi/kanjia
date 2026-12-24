package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Round 64 (KJ-R64-001/KJ-R64-004): the segment delete journal is replayed
// from every crash stage. These tests build the exact on-disk + index state a
// crash leaves behind and assert recovery restores or finalizes it, and never
// unlinks a file whose identity it cannot prove.

func segRecoverFixture(t *testing.T) (*Store, context.Context, string, int64, string) {
	t.Helper()
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	root := t.TempDir()
	path := filepath.Join(root, "seg.mp4")
	if err := os.WriteFile(path, []byte("segment-bytes"), 0o644); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	base := int64(1_700_000_000_000)
	id, err := st.InsertSegment(ctx, Segment{
		LensID: "cam1#1", Path: path, StartMS: base, EndMS: base + 10_000,
		Codec: "h264", Width: 1280, Height: 720, Closed: true,
	})
	if err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	return st, ctx, root, id, path
}

// segRecoverJournal writes one journal row as a crash would have left it.
func segRecoverJournal(t *testing.T, st *Store, e SegmentDelete) {
	t.Helper()
	_, err := st.db.Exec(`INSERT INTO segment_deletes
		(path, created_ms, updated_ms, segment_id, lens_id, start_ms, end_ms, dev, ino, state, quarantine, reason)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.Path, e.CreatedMS, e.UpdatedMS, e.SegmentID, e.LensID, e.StartMS, e.EndMS, e.Dev, e.Ino, e.State, e.Quarantine, e.Reason)
	if err != nil {
		t.Fatalf("insert journal: %v", err)
	}
}

func segRecoverEntry(t *testing.T, st *Store, ctx context.Context, id int64, path string) SegmentDelete {
	t.Helper()
	seg, err := st.GetSegment(ctx, id)
	if err != nil {
		t.Fatalf("get segment: %v", err)
	}
	dev, ino, exists, err := inspectSegmentFile(path)
	if err != nil || !exists {
		t.Fatalf("inspect segment: exists=%v err=%v", exists, err)
	}
	return SegmentDelete{
		Path: path, Quarantine: segmentQuarantinePath(path, id), LensID: seg.LensID,
		SegmentID: id, StartMS: seg.StartMS, EndMS: seg.EndMS, Dev: dev, Ino: ino,
		CreatedMS: 1_700_000_000_000, UpdatedMS: 1_700_000_000_000, Reason: "retention",
	}
}

func segRecoverJournalCount(t *testing.T, st *Store, path string) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM segment_deletes WHERE path = ?", path).Scan(&n); err != nil {
		t.Fatalf("count journal: %v", err)
	}
	return n
}

func segRecoverFileExists(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode().IsRegular()
}

// Crash after the intent commit, before any rename: the file is intact at its
// original path, so recovery only clears the journal.
func TestRecoverSegmentDeleteIntentFileIntact(t *testing.T) {
	st, ctx, root, id, path := segRecoverFixture(t)
	e := segRecoverEntry(t, st, ctx, id, path)
	e.State = SegmentDeleteIntent
	segRecoverJournal(t, st, e)

	rep, err := st.RecoverSegmentDeletes(ctx, []string{root})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Finalized != 1 || rep.Restored != 0 || rep.Kept != 0 {
		t.Fatalf("recovery = %+v, want Finalized=1", rep)
	}
	if !segRecoverFileExists(path) {
		t.Fatal("original file must stay intact")
	}
	if n := segRecoverJournalCount(t, st, path); n != 0 {
		t.Fatalf("journal rows = %d, want 0", n)
	}
	if _, err := st.GetSegment(ctx, id); err != nil {
		t.Fatalf("segment row must remain: %v", err)
	}
}

// Crash after the rename but before the state update: journal says intent,
// file is in quarantine, index row still exists → put the file back.
func TestRecoverSegmentDeleteIntentRestoresFromQuarantine(t *testing.T) {
	st, ctx, root, id, path := segRecoverFixture(t)
	e := segRecoverEntry(t, st, ctx, id, path)
	e.State = SegmentDeleteIntent
	segRecoverJournal(t, st, e)
	if err := os.Rename(path, e.Quarantine); err != nil {
		t.Fatalf("rename: %v", err)
	}

	rep, err := st.RecoverSegmentDeletes(ctx, []string{root})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Restored != 1 || rep.Finalized != 1 || rep.Kept != 0 {
		t.Fatalf("recovery = %+v, want Restored=1 Finalized=1", rep)
	}
	if !segRecoverFileExists(path) || segRecoverFileExists(e.Quarantine) {
		t.Fatal("file must be back at its original path, quarantine empty")
	}
	if n := segRecoverJournalCount(t, st, path); n != 0 {
		t.Fatalf("journal rows = %d, want 0", n)
	}
}

// Crash after the quarantined state was committed but before the index
// transaction: row still exists → restore from quarantine.
func TestRecoverSegmentDeleteQuarantinedRowPresentRestores(t *testing.T) {
	st, ctx, root, id, path := segRecoverFixture(t)
	e := segRecoverEntry(t, st, ctx, id, path)
	e.State = SegmentDeleteQuarantined
	segRecoverJournal(t, st, e)
	if err := os.Rename(path, e.Quarantine); err != nil {
		t.Fatalf("rename: %v", err)
	}

	rep, err := st.RecoverSegmentDeletes(ctx, []string{root})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Restored != 1 || rep.Kept != 0 {
		t.Fatalf("recovery = %+v, want Restored=1", rep)
	}
	if !segRecoverFileExists(path) {
		t.Fatal("file must be restored")
	}
	if _, err := st.GetSegment(ctx, id); err != nil {
		t.Fatalf("index row must remain: %v", err)
	}
}

// Crash after the index row was deleted: the delete committed and nothing
// protects the window → unlink the quarantined file and clear the journal.
func TestRecoverSegmentDeleteFinalizesWhenRowGone(t *testing.T) {
	st, ctx, root, id, path := segRecoverFixture(t)
	e := segRecoverEntry(t, st, ctx, id, path)
	e.State = SegmentDeleteQuarantined
	segRecoverJournal(t, st, e)
	if err := os.Rename(path, e.Quarantine); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := st.DeleteSegment(ctx, id); err != nil {
		t.Fatalf("delete row: %v", err)
	}

	rep, err := st.RecoverSegmentDeletes(ctx, []string{root})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Finalized != 1 || rep.Restored != 0 || rep.Kept != 0 {
		t.Fatalf("recovery = %+v, want Finalized=1", rep)
	}
	if segRecoverFileExists(path) || segRecoverFileExists(e.Quarantine) {
		t.Fatal("quarantined file must be removed")
	}
	if n := segRecoverJournalCount(t, st, path); n != 0 {
		t.Fatalf("journal rows = %d, want 0", n)
	}
}

// A late event makes the window protected again after the index row was
// deleted: recovery restores the file AND the index row with its identity.
func TestRecoverSegmentDeleteLateEventRestoresIndexedSegment(t *testing.T) {
	st, ctx, root, id, path := segRecoverFixture(t)
	e := segRecoverEntry(t, st, ctx, id, path)
	e.State = SegmentDeleteIndexed
	segRecoverJournal(t, st, e)
	if err := os.Rename(path, e.Quarantine); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := st.DeleteSegment(ctx, id); err != nil {
		t.Fatalf("delete row: %v", err)
	}
	base := e.StartMS
	if _, err := st.InsertEvent(ctx, Event{
		LensID: e.LensID, Type: "person", StartMS: base + 1000, EndMS: base + 4000,
		FirstSeenMS: base + 2000, LastConfirmMS: base + 5000,
		PolicyPreMS: 5000, PolicyPostMS: 10000, PolicyMode: "ai_targets", Detections: "[]",
	}); err != nil {
		t.Fatalf("insert event: %v", err)
	}

	rep, err := st.RecoverSegmentDeletes(ctx, []string{root})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Restored != 1 || rep.Kept != 0 {
		t.Fatalf("recovery = %+v, want Restored=1", rep)
	}
	if !segRecoverFileExists(path) || segRecoverFileExists(e.Quarantine) {
		t.Fatal("file must be restored for the live event")
	}
	row, err := st.GetSegment(ctx, id)
	if err != nil {
		t.Fatalf("index row must be restored: %v", err)
	}
	if row.Path != path || row.LensID != e.LensID || row.StartMS != e.StartMS || row.EndMS != e.EndMS {
		t.Fatalf("restored row = %+v, want path/lens/window from journal", row)
	}
	if n := segRecoverJournalCount(t, st, path); n != 0 {
		t.Fatalf("journal rows = %d, want 0", n)
	}
}

// Journal entries written by older versions carry no state and no inode:
// recovery must leave them alone instead of guessing.
func TestRecoverSegmentDeleteLegacyKeptUntouched(t *testing.T) {
	st, ctx, root, id, path := segRecoverFixture(t)
	e := segRecoverEntry(t, st, ctx, id, path)
	e.State = ""
	e.Ino = 0
	segRecoverJournal(t, st, e)
	if err := os.Rename(path, e.Quarantine); err != nil {
		t.Fatalf("rename: %v", err)
	}

	rep, err := st.RecoverSegmentDeletes(ctx, []string{root})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Kept != 1 || rep.Finalized != 0 || rep.Restored != 0 {
		t.Fatalf("recovery = %+v, want Kept=1", rep)
	}
	if !segRecoverFileExists(e.Quarantine) {
		t.Fatal("legacy quarantined file must not be unlinked")
	}
	if n := segRecoverJournalCount(t, st, path); n != 1 {
		t.Fatalf("legacy journal rows = %d, want 1", n)
	}
}

// A journal row pointing outside the configured recording roots is never
// touched.
func TestRecoverSegmentDeleteOutsideRootsKept(t *testing.T) {
	st, ctx, _, id, path := segRecoverFixture(t)
	e := segRecoverEntry(t, st, ctx, id, path)
	e.State = SegmentDeleteQuarantined
	segRecoverJournal(t, st, e)
	if err := os.Rename(path, e.Quarantine); err != nil {
		t.Fatalf("rename: %v", err)
	}
	otherRoot := t.TempDir()

	rep, err := st.RecoverSegmentDeletes(ctx, []string{otherRoot})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Kept != 1 {
		t.Fatalf("recovery = %+v, want Kept=1", rep)
	}
	if !segRecoverFileExists(e.Quarantine) || segRecoverJournalCount(t, st, path) != 1 {
		t.Fatal("outside-roots entry must be untouched")
	}
}

// A different inode in quarantine is not the file the journal describes:
// recovery keeps the entry and never unlinks.
func TestRecoverSegmentDeleteInodeMismatchKept(t *testing.T) {
	st, ctx, root, id, path := segRecoverFixture(t)
	e := segRecoverEntry(t, st, ctx, id, path)
	e.State = SegmentDeleteQuarantined
	segRecoverJournal(t, st, e)
	if err := os.Rename(path, e.Quarantine); err != nil {
		t.Fatalf("rename: %v", err)
	}
	// Replace the quarantined file with a fresh file (new inode).
	if err := os.WriteFile(path, []byte("another-file"), 0o644); err != nil {
		t.Fatalf("write other file: %v", err)
	}
	if err := os.Rename(path, e.Quarantine); err != nil {
		t.Fatalf("rename other file: %v", err)
	}

	rep, err := st.RecoverSegmentDeletes(ctx, []string{root})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Kept != 1 || rep.Finalized != 0 {
		t.Fatalf("recovery = %+v, want Kept=1", rep)
	}
	if !segRecoverFileExists(e.Quarantine) {
		t.Fatal("mismatched quarantine file must not be unlinked")
	}
}
