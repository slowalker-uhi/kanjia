package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Round 64 (KJ-R64-001) / Round 65 (KJ-R65-001, KJ-R65-002): a raw segment
// delete is a multi-step operation across two stores that cannot share a
// transaction: SQLite rows and the filesystem. The journal records a durable
// intent BEFORE any irreversible step, the file moves to a non-overwritable
// quarantine path via an atomic same-directory rename, the index row is
// deleted in a transaction that re-checks protection, and only then is the
// quarantined file unlinked. Every step is idempotent and recoverable.
//
// Round 65 hardening: the journal is only trusted when the paths are inside a
// configured recording root (verifySegmentPath), the file identity (device +
// inode) is complete, and the index row's full metadata was captured so a
// late event can restore the exact row, not a stripped one. Delete, recovery
// and every writer that can extend a protection window share segGate.
const (
	SegmentDeleteIntent      = "intent"
	SegmentDeleteQuarantined = "quarantined"
	SegmentDeleteIndexed     = "indexed"
)

// SegmentDelete is one durable pending-delete journal entry. Meta carries the
// full index row (JSON) so a restore after a late event keeps keyframes, byte
// count, codec, dimensions, error text and created_at.
type SegmentDelete struct {
	Path       string
	Quarantine string
	LensID     string
	State      string
	Reason     string
	Meta       string
	SegmentID  int64
	StartMS    int64
	EndMS      int64
	Dev        uint64
	Ino        uint64
	CreatedMS  int64
	UpdatedMS  int64
}

// SegmentDeleteRecovery summarizes one recovery pass.

// segmentDeleteTestHook is set only by tests (crash injection). Production code
// leaves it nil; it is called after each durable step so a test subprocess can
// exit without any cleanup, exactly like a process crash.
var segmentDeleteTestHook func(stage string)

func segmentDeleteStage(stage string) {
	if segmentDeleteTestHook != nil {
		segmentDeleteTestHook(stage)
	}
}

type SegmentDeleteRecovery struct {
	Restored  int
	Finalized int
	Kept      int
	Notes     []string
}

func (s *Store) segmentDeleteColumns() string {
	return "path, COALESCE(quarantine,''), COALESCE(lens_id,''), COALESCE(state,''), COALESCE(reason,''), COALESCE(meta,''), " +
		"COALESCE(segment_id,0), COALESCE(start_ms,0), COALESCE(end_ms,0), COALESCE(dev,0), COALESCE(ino,0), " +
		"COALESCE(created_ms,0), COALESCE(updated_ms,0)"
}

func scanSegmentDelete(sc interface{ Scan(...any) error }) (SegmentDelete, error) {
	var p SegmentDelete
	err := sc.Scan(&p.Path, &p.Quarantine, &p.LensID, &p.State, &p.Reason, &p.Meta,
		&p.SegmentID, &p.StartMS, &p.EndMS, &p.Dev, &p.Ino, &p.CreatedMS, &p.UpdatedMS)
	return p, err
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
			(path, created_ms, updated_ms, segment_id, lens_id, start_ms, end_ms, dev, ino, state, quarantine, reason, meta)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			e.Path, e.CreatedMS, e.UpdatedMS, e.SegmentID, e.LensID, e.StartMS, e.EndMS, e.Dev, e.Ino, e.State, e.Quarantine, e.Reason, e.Meta)
		return err
	})
}

func (s *Store) setSegmentDeleteState(ctx context.Context, path, state string) error {
	_, err := s.exec(ctx, "UPDATE segment_deletes SET state = ?, updated_ms = ? WHERE path = ?", state, time.Now().UnixMilli(), path)
	return err
}

// DeleteSegmentSafe removes one closed segment only when no live event still
// depends on its raw recording (KJ-R61-004, KJ-R62-005, KJ-R63-004, KJ-R64-001,
// KJ-R65-001, KJ-R65-002).
//
// The whole sequence holds segGate, so no writer can extend an event window
// between the protection check and the unlink. The journal records the full
// index row and file identity; a refusal anywhere restores the file and keeps
// the journal until the restore is proven.
func (s *Store) DeleteSegmentSafe(ctx context.Context, id int64) (string, error) {
	s.segGate.Lock()
	defer s.segGate.Unlock()

	roots := s.segmentRoots()
	seg, err := s.GetSegment(ctx, id)
	if err != nil {
		return "", err
	}
	if !seg.Closed {
		return "", ErrSegmentOpen
	}
	if err := s.checkArchiveMove(ctx, id, seg.Path); err != nil {
		return "", err
	}
	protected, err := s.segmentWindowProtected(ctx, seg.LensID, seg.StartMS, seg.EndMS)
	if err != nil {
		return "", err
	}
	if protected {
		return "", ErrSegmentProtected
	}
	// A row whose file is already gone can be dropped without touching the
	// filesystem, so it needs no trusted root (legacy rows point outside).
	// Anything that still exists must be under a trusted root before we
	// inspect its identity or rename it.
	var dev, ino uint64
	fileExists := false
	if _, lerr := os.Lstat(seg.Path); lerr == nil {
		fileExists = true
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return "", fmt.Errorf("store: segment stat: %w", lerr)
	}
	if fileExists {
		if len(roots) == 0 {
			return "", ErrSegmentRootsUnknown
		}
		if err := verifySegmentPath(seg.Path, roots); err != nil {
			return "", err
		}
		dev, ino, _, err = inspectSegmentFile(seg.Path)
		if err != nil {
			return "", err
		}
	}
	if !fileExists {
		// Nothing to quarantine: the file is already gone. Delete the index row
		// under the same gate; no journal is needed because no file can be lost.
		var refused error
		err = s.writeTx(ctx, "segment delete missing file", func(tx *sql.Tx) error {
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
			if !curClosed || curPath != seg.Path || lensID != seg.LensID || curStart != seg.StartMS || curEnd != seg.EndMS {
				refused = ErrSegmentIdentityChanged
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
			return nil
		})
		if err != nil {
			if refused != nil {
				return "", refused
			}
			return "", fmt.Errorf("store: delete segment (file absent): %w", err)
		}
		return seg.Path, nil
	}

	now := time.Now().UnixMilli()
	qpath := segmentQuarantinePath(seg.Path, id)
	if _, qerr := os.Lstat(qpath); qerr == nil {
		return "", fmt.Errorf("%w: %s", ErrSegmentQuarantineExists, filepath.Base(qpath))
	} else if !errors.Is(qerr, os.ErrNotExist) {
		return "", fmt.Errorf("store: inspect quarantine path: %w", qerr)
	}
	intent := SegmentDelete{
		Path: seg.Path, Quarantine: qpath, LensID: seg.LensID, State: SegmentDeleteIntent,
		Reason: "retention", Meta: encodeSegmentDeleteMeta(seg), SegmentID: id,
		StartMS: seg.StartMS, EndMS: seg.EndMS, Dev: dev, Ino: ino,
		CreatedMS: now, UpdatedMS: now,
	}
	// 1) durable intent, committed before anything irreversible happens.
	if err := s.insertSegmentDeleteIntent(ctx, intent); err != nil {
		return "", fmt.Errorf("store: journal segment delete: %w", err)
	}
	segmentDeleteStage("intent")
	// 2) quarantine: atomic rename that never overwrites an existing target.
	if rerr := renameNoReplace(seg.Path, qpath); rerr != nil {
		// Nothing irreversible happened: the journal stays for recovery.
		return "", fmt.Errorf("store: quarantine segment: %w", rerr)
	}
	syncDir(filepath.Dir(seg.Path))
	if err := s.setSegmentDeleteState(ctx, seg.Path, SegmentDeleteQuarantined); err != nil {
		// Put the file back; only clear the journal when the restore worked.
		if rerr := renameNoReplace(qpath, seg.Path); rerr != nil {
			return "", fmt.Errorf("store: mark segment quarantined: %w; restore failed: %v (journal kept)", err, rerr)
		}
		syncDir(filepath.Dir(seg.Path))
		if cerr := s.CompleteSegmentDelete(ctx, seg.Path); cerr != nil {
			return "", fmt.Errorf("store: mark segment quarantined: %w; clear journal: %v", err, cerr)
		}
		return "", fmt.Errorf("store: mark segment quarantined: %w", err)
	}
	segmentDeleteStage("quarantined")

	// restore puts the file back and clears the journal only after the restore
	// succeeded. If the rename back fails the journal and quarantine stay put.
	restore := func(reason error) error {
		if rerr := renameNoReplace(qpath, seg.Path); rerr != nil {
			return fmt.Errorf("%w; restore from quarantine failed: %v (journal kept, file quarantined)", reason, rerr)
		}
		syncDir(filepath.Dir(seg.Path))
		if cerr := s.CompleteSegmentDelete(ctx, seg.Path); cerr != nil {
			return fmt.Errorf("%w; clear journal: %v", reason, cerr)
		}
		return reason
	}

	// 3) index transaction: re-check the row identity and protection under the
	//    gate, delete the row and mark the journal indexed in the same commit.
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
		if curPath != seg.Path || lensID != seg.LensID || curStart != seg.StartMS || curEnd != seg.EndMS {
			refused = ErrSegmentIdentityChanged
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
			return "", restore(refused)
		}
		return "", fmt.Errorf("store: delete segment: %w", err)
	}
	segmentDeleteStage("indexed")

	// 4) finalize: re-check protection one last time under the gate. A policy or
	//    evidence window that appeared after the commit restores row + file.
	protected, perr := s.segmentWindowProtected(ctx, seg.LensID, seg.StartMS, seg.EndMS)
	if perr != nil {
		return seg.Path, fmt.Errorf("store: final protection re-check: %w (journal kept)", perr)
	}
	if protected {
		if rerr := s.restoreSegmentRow(ctx, intent); rerr != nil {
			return seg.Path, fmt.Errorf("%w; restore index row: %v", ErrSegmentProtected, rerr)
		}
		return "", restore(ErrSegmentProtected)
	}
	// Verify the quarantine file is still the same inode before unlinking.
	st, serr := os.Lstat(qpath)
	if serr != nil {
		return seg.Path, fmt.Errorf("store: quarantine file missing before unlink: %w (journal kept)", serr)
	}
	qdev, dok := fileDev(st)
	qino, iok := fileIno(st)
	if !dok || !iok || qdev != dev || qino != ino {
		return seg.Path, fmt.Errorf("%w: quarantine file changed before unlink (journal kept)", ErrSegmentIdentityChanged)
	}
	if rerr := os.Remove(qpath); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return seg.Path, fmt.Errorf("store: unlink quarantined segment: %w (journal kept)", rerr)
	}
	syncDir(filepath.Dir(seg.Path))
	if err := s.CompleteSegmentDelete(ctx, seg.Path); err != nil {
		return seg.Path, fmt.Errorf("store: clear segment delete journal: %w", err)
	}
	return seg.Path, nil
}

// PendingSegmentDeletes lists journal entries left by an interrupted delete.
func (s *Store) PendingSegmentDeletes(ctx context.Context) ([]SegmentDelete, error) {
	return s.pendingSegmentDeletesAfter(ctx, -1, "", 200)
}

// pendingSegmentDeletesAfter pages through the journal by (created_ms, path),
// so a pass that leaves entries untouched still makes progress.
func (s *Store) pendingSegmentDeletesAfter(ctx context.Context, afterMS int64, afterPath string, limit int) ([]SegmentDelete, error) {
	rows, err := s.query(ctx, "SELECT "+s.segmentDeleteColumns()+" FROM segment_deletes "+
		"WHERE (created_ms > ? OR (created_ms = ? AND path > ?)) ORDER BY created_ms, path LIMIT ?",
		afterMS, afterMS, afterPath, limit)
	if err != nil {
		return nil, fmt.Errorf("store: pending segment deletes: %w", err)
	}
	defer rows.Close()
	var out []SegmentDelete
	for rows.Next() {
		p, err := scanSegmentDelete(rows)
		if err != nil {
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
// device/inode, no lens/window) are left for a human: listed, never unlinked.
// Round 65 requires the inode as well: device alone cannot prove the file.
func segmentDeleteIdentityKnown(e SegmentDelete) bool {
	if e.State == "" || e.Dev == 0 || e.Ino == 0 || e.LensID == "" || e.EndMS <= e.StartMS {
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

// RecoverSegmentDeletes replays the delete state machine for every journal entry
// left by an interrupted delete (KJ-R64-001, KJ-R64-004, KJ-R65-001/002).
//
// It holds segGate for the whole pass and pages through the journal, capped at
// 2000 entries per pass. Entries without a complete identity, outside the
// trusted roots, or whose paths fail the symlink check are kept for a human.
func (s *Store) RecoverSegmentDeletes(ctx context.Context, roots []string) (SegmentDeleteRecovery, error) {
	var rep SegmentDeleteRecovery
	s.segGate.Lock()
	defer s.segGate.Unlock()
	if len(roots) == 0 {
		roots = s.segmentRoots()
	}
	const pageSize = 200
	const maxEntries = 2000
	cursorMS, cursorPath := int64(-1), ""
	processed := 0
	for processed < maxEntries {
		entries, err := s.pendingSegmentDeletesAfter(ctx, cursorMS, cursorPath, pageSize)
		if err != nil {
			return rep, err
		}
		if len(entries) == 0 {
			break
		}
		for _, e := range entries {
			cursorMS, cursorPath = e.CreatedMS, e.Path
			processed++
			if !segmentDeleteIdentityKnown(e) {
				rep.Kept++
				rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete journal %s: unknown/legacy identity, left untouched", e.Path))
				continue
			}
			if e.Quarantine != segmentQuarantinePath(e.Path, e.SegmentID) {
				rep.Kept++
				rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete journal %s: quarantine path mismatch, left untouched", e.Path))
				continue
			}
			if verr := verifySegmentPath(e.Path, roots); verr != nil {
				rep.Kept++
				rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete journal %s: %v", e.Path, verr))
				continue
			}
			if verr := verifySegmentPath(e.Quarantine, roots); verr != nil {
				rep.Kept++
				rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete journal %s: quarantine path rejected: %v", e.Path, verr))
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
		if len(entries) < pageSize {
			break
		}
	}
	if processed >= maxEntries {
		rep.Notes = append(rep.Notes, fmt.Sprintf("segment delete recovery capped at %d entries", maxEntries))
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
// made the segment protected again. It never overwrites an existing row and
// restores the full metadata captured in Meta when it is present.
func (s *Store) restoreSegmentRow(ctx context.Context, e SegmentDelete) error {
	meta, hasMeta := decodeSegmentDeleteMeta(e.Meta)
	return s.writeTx(ctx, "segment delete restore row", func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM segments WHERE id = ? OR path = ?", e.SegmentID, e.Path).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		if !hasMeta {
			_, err := tx.ExecContext(ctx, "INSERT INTO segments (id, lens_id, path, start_ms, end_ms, closed, created_at) VALUES (?,?,?,?,?,1,?)",
				e.SegmentID, e.LensID, e.Path, e.StartMS, e.EndMS, e.CreatedMS)
			return err
		}
		keyframes := meta.Keyframes
		if keyframes == "" {
			keyframes = "[]"
		}
		createdAt := meta.CreatedAt
		if createdAt == 0 {
			createdAt = e.CreatedMS
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO segments
			(id, lens_id, path, start_ms, end_ms, keyframes, bytes, codec, width, height, closed, created_at, error)
			VALUES (?,?,?,?,?,?,?,?,?,?,1,?,?)`,
			e.SegmentID, e.LensID, e.Path, e.StartMS, e.EndMS, keyframes, meta.Bytes, meta.Codec,
			meta.Width, meta.Height, createdAt, meta.Error)
		return err
	})
}

// recoverOneSegmentDelete handles one journal entry. done=true means the journal
// was cleared; restored=true means the file was put back at its original path.
func (s *Store) recoverOneSegmentDelete(ctx context.Context, e SegmentDelete) (done, restored bool, note string, err error) {
	if err := s.checkArchiveMove(ctx, e.SegmentID, e.Path); err != nil {
		return false, false, "", err
	}
	rowExists, err := s.segmentDeleteRowExists(ctx, e.SegmentID, e.Path)
	if err != nil {
		return false, false, "", fmt.Errorf("segment row lookup: %w", err)
	}
	pathExists := false
	if st, serr := os.Lstat(e.Path); serr == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return false, false, "", fmt.Errorf("original path is not a regular file")
		}
		if ino, ok := fileIno(st); !ok || ino == 0 {
			return false, false, "", fmt.Errorf("original path has no inode identity")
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
		if ino, ok := fileIno(st); !ok || ino != e.Ino {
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
				if rerr := renameNoReplace(e.Quarantine, e.Path); rerr != nil {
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
			return s.finishQuarantined(ctx, e)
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
			if rerr := renameNoReplace(e.Quarantine, e.Path); rerr != nil {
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
			if rerr := renameNoReplace(e.Quarantine, e.Path); rerr != nil {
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
func (s *Store) finishQuarantined(ctx context.Context, e SegmentDelete) (done, restored bool, note string, err error) {
	protected, perr := s.segmentWindowProtected(ctx, e.LensID, e.StartMS, e.EndMS)
	if perr != nil {
		return false, false, "", perr
	}
	if protected {
		if rerr := renameNoReplace(e.Quarantine, e.Path); rerr != nil {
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
