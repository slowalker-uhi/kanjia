package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Round 64 (KJ-R64-001): a raw segment delete is a multi-step operation across
// two stores that cannot share a transaction: SQLite rows and the filesystem.
// The old code wrote the journal, unlinked the file and deleted the row inside
// one uncommitted transaction. A crash after the unlink rolled the transaction
// back, so the row and the journal came back while the file stayed gone: a
// silently lost recording with no trace to recover from.
//
// The protocol below commits a durable intent BEFORE any irreversible step and
// moves the file with an atomic same-directory rename instead of unlinking it:
//
//  1. intent      (committed)  journal row: path, quarantine path, dev, inode
//  2. quarantined  (rename)    file -> <path>.kjdel-<segment id>, fsync dir
//  3. indexed      (committed) re-check protection, DELETE the segment row
//  4. finalize                 unlink the quarantined file, clear the journal
//
// Every intermediate state is recoverable: the file is still there (at its
// original path or in quarantine) until the index says the row is gone, and the
// journal row survives until the last step. RecoverSegmentDeletes() replays the
// state machine idempotently; entries written by an older version (no state, no
// device or no inode identity) are never auto-unlinked.
const (
	SegmentDeleteIntent      = "intent"
	SegmentDeleteQuarantined = "quarantined"
	SegmentDeleteIndexed     = "indexed"
)

// SegmentDelete is one durable pending-delete journal entry. It records the
// segment identity, time window and filesystem identity so recovery can prove
// the file still belongs to the same recordings volume before touching it
// (KJ-R63-004, KJ-R64-001).
type SegmentDelete struct {
	Path       string
	Quarantine string
	LensID     string
	State      string
	Reason     string
	SegmentID  int64
	StartMS    int64
	EndMS      int64
	Dev        uint64
	Ino        uint64
	CreatedMS  int64
	UpdatedMS  int64
}

// SegmentDeleteRecovery summarizes one recovery pass.
type SegmentDeleteRecovery struct {
	// Restored counts files put back at their original path (with the index row
	// restored when the row had already been deleted).
	Restored int
	// Finalized counts journal entries whose delete was completed.
	Finalized int
	// Kept counts entries left alone (unknown/legacy identity, unsafe path,
	// verification failure, or a live event that now protects the segment).
	Kept int
	// Notes carries one line per kept or restored entry, for the caller's log.
	Notes []string
}

func (s *Store) segmentDeleteColumns() string {
	return "path, COALESCE(quarantine,''), COALESCE(lens_id,''), COALESCE(state,''), COALESCE(reason,''), " +
		"COALESCE(segment_id,0), COALESCE(start_ms,0), COALESCE(end_ms,0), COALESCE(dev,0), COALESCE(ino,0), " +
		"COALESCE(created_ms,0), COALESCE(updated_ms,0)"
}

// segmentQuarantinePath is deterministic so a crash between the rename and the
// journal update still finds the file: same directory, same filesystem, an
// atomic rename.
func segmentQuarantinePath(path string, id int64) string {
	return path + ".kjdel-" + strconv.FormatInt(id, 10)
}

// inspectSegmentFile proves the path is a regular non-symlink file on the same
// filesystem as its directory and returns its device and inode identity.
func inspectSegmentFile(path string) (dev, ino uint64, exists bool, err error) {
	dir := filepath.Dir(path)
	dst, derr := os.Lstat(dir)
	if derr != nil || dst.Mode()&os.ModeSymlink != 0 || !dst.IsDir() {
		return 0, 0, false, fmt.Errorf("store: segment directory unavailable")
	}
	ddev, dok := fileDev(dst)
	if !dok {
		return 0, 0, false, fmt.Errorf("store: segment directory has no device identity")
	}
	st, serr := os.Lstat(path)
	if serr != nil {
		if errors.Is(serr, os.ErrNotExist) {
			return ddev, 0, false, nil
		}
		return 0, 0, false, fmt.Errorf("store: segment stat: %w", serr)
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return 0, 0, false, fmt.Errorf("store: segment path is not a regular file")
	}
	fdev, fok := fileDev(st)
	if !fok || fdev != ddev {
		return 0, 0, false, fmt.Errorf("store: segment file is on a different filesystem")
	}
	fino, iok := fileIno(st)
	if !iok || fino == 0 {
		return 0, 0, false, fmt.Errorf("store: segment file has no inode identity")
	}
	return fdev, fino, true, nil
}

// syncDir makes a rename/unlink durable. Some filesystems reject fsync on a
// directory; that is not an error we can act on, so it is best effort.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// segmentWindowProtected reports whether any live event still depends on the
// raw recording of this lens window.
func (s *Store) segmentWindowProtected(ctx context.Context, lensID string, startMS, endMS int64) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+protectionUnionSQL+") p WHERE p.lens_id = ? AND p.pto > ? AND p.pfrom < ?",
		lensID, startMS, endMS).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("store: segment delete protection: %w", err)
	}
	return n > 0, nil
}

// insertSegmentDeleteIntent commits the durable intent. It refuses to overwrite
// an unresolved journal row: recovery owns that entry.
func (s *Store) insertSegmentDeleteIntent(ctx context.Context, e SegmentDelete) error {
	return s.writeTx(ctx, "segment delete intent", func(tx *sql.Tx) error {
		var existing string
		err := tx.QueryRowContext(ctx, "SELECT COALESCE(state,'') FROM segment_deletes WHERE path = ?", e.Path).Scan(&existing)
		if err == nil {
			return fmt.Errorf("store: unresolved segment delete journal for %s (state %q)", e.Path, existing)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO segment_deletes
			(path, created_ms, updated_ms, segment_id, lens_id, start_ms, end_ms, dev, ino, state, quarantine, reason)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			e.Path, e.CreatedMS, e.UpdatedMS, e.SegmentID, e.LensID, e.StartMS, e.EndMS, e.Dev, e.Ino, e.State, e.Quarantine, e.Reason)
		return err
	})
}

func (s *Store) setSegmentDeleteState(ctx context.Context, path, state string) error {
	_, err := s.exec(ctx, "UPDATE segment_deletes SET state = ?, updated_ms = ? WHERE path = ?", state, time.Now().UnixMilli(), path)
	return err
}

// DeleteSegmentSafe removes one closed segment only when no live event still
// depends on its raw recording (KJ-R61-004, KJ-R62-005, KJ-R63-004, KJ-R64-001).
//
// The protection check and the durable intent are committed first; the file is
// then atomically renamed into quarantine, the index row is deleted in a
// transaction that re-checks protection, and only then is the quarantined file
// unlinked. A crash at any point leaves enough state for recovery to either
// finish the delete or put the file and its index row back.
func (s *Store) DeleteSegmentSafe(ctx context.Context, id int64) (string, error) {
	seg, err := s.GetSegment(ctx, id)
	if err != nil {
		return "", err
	}
	if !seg.Closed {
		return "", ErrSegmentOpen
	}
	protected, err := s.segmentWindowProtected(ctx, seg.LensID, seg.StartMS, seg.EndMS)
	if err != nil {
		return "", err
	}
	if protected {
		return "", ErrSegmentProtected
	}
	dev, ino, fileExists, err := inspectSegmentFile(seg.Path)
	if err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	qpath := segmentQuarantinePath(seg.Path, id)
	intent := SegmentDelete{
		Path: seg.Path, Quarantine: qpath, LensID: seg.LensID, State: SegmentDeleteIntent,
		Reason: "retention", SegmentID: id, StartMS: seg.StartMS, EndMS: seg.EndMS,
		Dev: dev, Ino: ino, CreatedMS: now, UpdatedMS: now,
	}
	// 1) durable intent, committed before anything irreversible happens.
	if err := s.insertSegmentDeleteIntent(ctx, intent); err != nil {
		return "", fmt.Errorf("store: journal segment delete: %w", err)
	}
	// 2) quarantine: an atomic rename in the same directory.
	moved := false
	if fileExists {
		if rerr := os.Rename(seg.Path, qpath); rerr != nil {
			if !errors.Is(rerr, os.ErrNotExist) {
				// Nothing irreversible happened: the journal stays for recovery.
				return "", fmt.Errorf("store: quarantine segment: %w", rerr)
			}
		} else {
			moved = true
			syncDir(filepath.Dir(seg.Path))
		}
	}
	if err := s.setSegmentDeleteState(ctx, seg.Path, SegmentDeleteQuarantined); err != nil {
		if moved {
			// Put the file back: without the journal state we cannot tell a
			// finished quarantine from a crash mid-rename.
			if rerr := os.Rename(qpath, seg.Path); rerr == nil {
				syncDir(filepath.Dir(seg.Path))
				_ = s.CompleteSegmentDelete(ctx, seg.Path)
			}
		}
		return "", fmt.Errorf("store: mark segment quarantined: %w", err)
	}
	// 3) index transaction: re-check protection under the write gate, delete the
	//    row and mark the journal indexed in the same commit.
	restore := func() {
		if moved {
			if rerr := os.Rename(qpath, seg.Path); rerr == nil {
				syncDir(filepath.Dir(seg.Path))
			}
		}
		_ = s.CompleteSegmentDelete(ctx, seg.Path)
	}
	var refused error
	err = s.writeTx(ctx, "segment delete index", func(tx *sql.Tx) error {
		var curPath, lensID string
		var curClosed bool
		var curStart, curEnd int64
		qerr := tx.QueryRowContext(ctx, "SELECT path, lens_id, closed, start_ms, end_ms FROM segments WHERE id = ?", id).
			Scan(&curPath, &lensID, &curClosed, &curStart, &curEnd)
		if errors.Is(qerr, sql.ErrNoRows) {
			refused = ErrNotFound
			return refused
		}
		if qerr != nil {
			return qerr
		}
		if !curClosed {
			refused = ErrSegmentOpen
			return refused
		}
		var overlap int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+protectionUnionSQL+") p WHERE p.lens_id = ? AND p.pto > ? AND p.pfrom < ?",
			lensID, curStart, curEnd).Scan(&overlap); err != nil {
			return err
		}
		if overlap > 0 {
			refused = ErrSegmentProtected
			return refused
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM segments WHERE id = ? AND closed = 1 AND path = ?", id, curPath)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			refused = ErrNotFound
			return refused
		}
		_, err = tx.ExecContext(ctx, "UPDATE segment_deletes SET state = ?, updated_ms = ? WHERE path = ?",
			SegmentDeleteIndexed, time.Now().UnixMilli(), seg.Path)
		return err
	})
	if err != nil {
		if refused != nil {
			// A late event (or a concurrent change) protects the segment again:
			// restore the file and drop the journal.
			restore()
			return "", refused
		}
		return "", fmt.Errorf("store: delete segment: %w", err)
	}
	// 4) finalize: unlink the quarantined file, then clear the journal.
	if moved || fileExists {
		if rerr := os.Remove(qpath); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			// The index row is already gone; recovery will retry the unlink.
			return seg.Path, fmt.Errorf("store: unlink quarantined segment: %w", rerr)
		}
		syncDir(filepath.Dir(seg.Path))
	}
	if err := s.CompleteSegmentDelete(ctx, seg.Path); err != nil {
		return seg.Path, fmt.Errorf("store: clear segment delete journal: %w", err)
	}
	return seg.Path, nil
}

// PendingSegmentDeletes lists journal entries left by an interrupted delete.
func (s *Store) PendingSegmentDeletes(ctx context.Context) ([]SegmentDelete, error) {
	rows, err := s.query(ctx, "SELECT "+s.segmentDeleteColumns()+" FROM segment_deletes ORDER BY created_ms LIMIT 200")
	if err != nil {
		return nil, fmt.Errorf("store: pending segment deletes: %w", err)
	}
	defer rows.Close()
	var out []SegmentDelete
	for rows.Next() {
		var p SegmentDelete
		if err := rows.Scan(&p.Path, &p.Quarantine, &p.LensID, &p.State, &p.Reason,
			&p.SegmentID, &p.StartMS, &p.EndMS, &p.Dev, &p.Ino, &p.CreatedMS, &p.UpdatedMS); err != nil {
			return nil, fmt.Errorf("store: scan pending segment delete: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CompleteSegmentDelete clears a pending-delete journal entry after the file
// has been unlinked (or proven absent).
func (s *Store) CompleteSegmentDelete(ctx context.Context, path string) error {
	if _, err := s.exec(ctx, "DELETE FROM segment_deletes WHERE path = ?", path); err != nil {
		return fmt.Errorf("store: complete segment delete: %w", err)
	}
	return nil
}

// segmentDeleteIdentityKnown reports whether the journal entry carries enough
// identity to touch the file. Entries written before Round 64 (empty state, no
// device, no lens/window) are left for a human: they are listed, never unlinked.
func segmentDeleteIdentityKnown(e SegmentDelete) bool {
	if e.State == "" || e.Dev == 0 || e.LensID == "" || e.EndMS <= e.StartMS {
		return false
	}
	if e.State != SegmentDeleteIntent && e.State != SegmentDeleteQuarantined && e.State != SegmentDeleteIndexed {
		return false
	}
	if e.Quarantine == "" {
		return false
	}
	return true
}

func segmentDeletePathInRoots(p string, roots []string) bool {
	clean := filepath.Clean(p)
	for _, root := range roots {
		if root == "" {
			continue
		}
		r := filepath.Clean(root)
		if clean == r || strings.HasPrefix(clean, r+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// RecoverSegmentDeletes replays the delete state machine for every journal entry
// left by an interrupted delete (KJ-R64-001, KJ-R64-004).
//
//   - intent: nothing irreversible may have happened. A file that reached the
//     quarantine path is renamed back; the journal is cleared.
//   - quarantined/indexed with the segment row still present: the index delete
//     did not commit. The quarantined file is renamed back and the journal is
//     cleared.
//   - quarantined/indexed without the segment row: the delete committed. A live
//     event that now protects the window restores the file and its index row;
//     otherwise the quarantined file is unlinked and the journal cleared.
//
// Entries without a complete identity are never auto-unlinked.
func (s *Store) RecoverSegmentDeletes(ctx context.Context, roots []string) (SegmentDeleteRecovery, error) {
	var rep SegmentDeleteRecovery
	entries, err := s.PendingSegmentDeletes(ctx)
	if err != nil {
		return rep, err
	}
	for _, e := range entries {
		if !segmentDeleteIdentityKnown(e) {
			rep.Kept++
			rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete journal %s: unknown/legacy identity, left untouched", e.Path))
			continue
		}
		if !segmentDeletePathInRoots(e.Path, roots) || !segmentDeletePathInRoots(e.Quarantine, roots) {
			rep.Kept++
			rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete journal %s: outside configured roots, left untouched", e.Path))
			continue
		}
		if e.Quarantine != segmentQuarantinePath(e.Path, e.SegmentID) {
			rep.Kept++
			rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete journal %s: quarantine path mismatch, left untouched", e.Path))
			continue
		}
		done, restored, note, rerr := s.recoverOneSegmentDelete(ctx, e)
		if rerr != nil {
			rep.Kept++
			rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete journal %s: %v", e.Path, rerr))
			continue
		}
		if restored {
			rep.Restored++
		}
		if done {
			rep.Finalized++
		} else {
			rep.Kept++
		}
		if note != "" {
			rep.Notes = append(rep.Notes, note)
		}
	}
	return rep, nil
}

// segmentDeleteRowExists reports whether a segment row with this id or path
// still exists, and whether a lookup failed (a DB error must never be read as
// "no row references this path").
func (s *Store) segmentDeleteRowExists(ctx context.Context, id int64, path string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM segments WHERE id = ? OR path = ?", id, path).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// restoreSegmentRow puts the index row back from the journal after a late event
// made the segment protected again. It never overwrites an existing row.
func (s *Store) restoreSegmentRow(ctx context.Context, e SegmentDelete) error {
	return s.writeTx(ctx, "segment delete restore row", func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM segments WHERE id = ? OR path = ?", e.SegmentID, e.Path).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO segments (id, lens_id, path, start_ms, end_ms, closed, created_at) VALUES (?,?,?,?,?,1,?)",
			e.SegmentID, e.LensID, e.Path, e.StartMS, e.EndMS, e.CreatedMS)
		return err
	})
}

// recoverOneSegmentDelete handles one journal entry. done=true means the journal
// was cleared; restored=true means the file was put back at its original path.
func (s *Store) recoverOneSegmentDelete(ctx context.Context, e SegmentDelete) (done, restored bool, note string, err error) {
	rowExists, err := s.segmentDeleteRowExists(ctx, e.SegmentID, e.Path)
	if err != nil {
		return false, false, "", fmt.Errorf("segment row lookup: %w", err)
	}
	pathExists := false
	if st, serr := os.Lstat(e.Path); serr == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return false, false, "", fmt.Errorf("original path is not a regular file")
		}
		pathExists = true
	} else if !errors.Is(serr, os.ErrNotExist) {
		return false, false, "", fmt.Errorf("stat original path: %w", serr)
	}
	qExists := false
	if st, serr := os.Lstat(e.Quarantine); serr == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return false, false, "", fmt.Errorf("quarantine path is not a regular file")
		}
		if ino, ok := fileIno(st); e.Ino != 0 && (!ok || ino != e.Ino) {
			return false, false, "", fmt.Errorf("quarantine inode mismatch")
		}
		if dev, ok := fileDev(st); !ok || dev != e.Dev {
			return false, false, "", fmt.Errorf("quarantine device mismatch")
		}
		qExists = true
	} else if !errors.Is(serr, os.ErrNotExist) {
		return false, false, "", fmt.Errorf("stat quarantine path: %w", serr)
	}

	if e.State == SegmentDeleteIntent {
		// Nothing irreversible is allowed to have happened in intent state.
		if rowExists {
			if qExists && !pathExists {
				if rerr := os.Rename(e.Quarantine, e.Path); rerr != nil {
					return false, false, "", fmt.Errorf("restore from quarantine: %w", rerr)
				}
				syncDir(filepath.Dir(e.Path))
				_ = s.CompleteSegmentDelete(ctx, e.Path)
				return true, true, fmt.Sprintf("segment delete %s: restored from quarantine (intent)", e.Path), nil
			}
			if pathExists && !qExists {
				_ = s.CompleteSegmentDelete(ctx, e.Path)
				return true, false, fmt.Sprintf("segment delete %s: intent abandoned, file intact", e.Path), nil
			}
			return false, false, fmt.Sprintf("segment delete %s: ambiguous intent state (path=%v quarantine=%v)", e.Path, pathExists, qExists), nil
		}
		// The index row is gone although the journal says intent: not a state this
		// protocol produces. Leave it for a human unless the file is safely in
		// quarantine and nothing protects it.
		if qExists && !pathExists {
			return s.finishQuarantined(ctx, e, true)
		}
		if !qExists && !pathExists {
			_ = s.CompleteSegmentDelete(ctx, e.Path)
			return true, false, fmt.Sprintf("segment delete %s: intent with no file or row left, journal cleared", e.Path), nil
		}
		return false, false, fmt.Sprintf("segment delete %s: intent state with row missing but file at original path", e.Path), nil
	}

	// quarantined or indexed
	if rowExists {
		// The index delete did not commit: put the file back.
		if qExists && !pathExists {
			if rerr := os.Rename(e.Quarantine, e.Path); rerr != nil {
				return false, false, "", fmt.Errorf("restore from quarantine: %w", rerr)
			}
			syncDir(filepath.Dir(e.Path))
			_ = s.CompleteSegmentDelete(ctx, e.Path)
			return true, true, fmt.Sprintf("segment delete %s: restored from quarantine (index row still present)", e.Path), nil
		}
		if pathExists && !qExists {
			_ = s.CompleteSegmentDelete(ctx, e.Path)
			return true, false, fmt.Sprintf("segment delete %s: file at original path, journal cleared", e.Path), nil
		}
		return false, false, fmt.Sprintf("segment delete %s: index row present but file state ambiguous (path=%v quarantine=%v)", e.Path, pathExists, qExists), nil
	}
	// The index row is gone: the delete committed. A late event may have made
	// the window protected again.
	protected, perr := s.segmentWindowProtected(ctx, e.LensID, e.StartMS, e.EndMS)
	if perr != nil {
		return false, false, "", fmt.Errorf("protection check: %w", perr)
	}
	if protected {
		if qExists && !pathExists {
			if rerr := os.Rename(e.Quarantine, e.Path); rerr != nil {
				return false, false, "", fmt.Errorf("restore protected segment: %w", rerr)
			}
			syncDir(filepath.Dir(e.Path))
			if rerr := s.restoreSegmentRow(ctx, e); rerr != nil {
				return false, true, fmt.Sprintf("segment delete %s: file restored but index row restore failed: %v", e.Path, rerr), nil
			}
			_ = s.CompleteSegmentDelete(ctx, e.Path)
			return true, true, fmt.Sprintf("segment delete %s: restored for a live event (file + index row)", e.Path), nil
		}
		if pathExists && !qExists {
			if rerr := s.restoreSegmentRow(ctx, e); rerr == nil {
				_ = s.CompleteSegmentDelete(ctx, e.Path)
				return true, true, fmt.Sprintf("segment delete %s: index row restored for a live event", e.Path), nil
			}
		}
		return false, false, fmt.Sprintf("segment delete %s: protected now but file state ambiguous (path=%v quarantine=%v)", e.Path, pathExists, qExists), nil
	}
	if qExists {
		if rerr := os.Remove(e.Quarantine); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			return false, false, "", fmt.Errorf("unlink quarantine: %w", rerr)
		}
		syncDir(filepath.Dir(e.Path))
	}
	_ = s.CompleteSegmentDelete(ctx, e.Path)
	return true, false, fmt.Sprintf("segment delete %s: finalized", e.Path), nil
}

// finishQuarantined handles an intent entry whose row is gone: finalize when no
// live event protects it, otherwise restore the file and the index row.
func (s *Store) finishQuarantined(ctx context.Context, e SegmentDelete, rowMissing bool) (done, restored bool, note string, err error) {
	protected, perr := s.segmentWindowProtected(ctx, e.LensID, e.StartMS, e.EndMS)
	if perr != nil {
		return false, false, "", perr
	}
	if protected {
		if rerr := os.Rename(e.Quarantine, e.Path); rerr != nil {
			return false, false, "", rerr
		}
		syncDir(filepath.Dir(e.Path))
		if rerr := s.restoreSegmentRow(ctx, e); rerr != nil {
			return false, true, "", rerr
		}
		_ = s.CompleteSegmentDelete(ctx, e.Path)
		return true, true, fmt.Sprintf("segment delete %s: restored for a live event", e.Path), nil
	}
	if rerr := os.Remove(e.Quarantine); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return false, false, "", rerr
	}
	syncDir(filepath.Dir(e.Path))
	_ = s.CompleteSegmentDelete(ctx, e.Path)
	return true, false, fmt.Sprintf("segment delete %s: finalized", e.Path), nil
}
