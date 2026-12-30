package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrSegmentJournaled means an unresolved lifecycle journal still owns this
// segment path. Reconcile, archive and any other lifecycle writer must leave
// it to recovery (KJ-R65-001, KJ-R65-002).
var ErrSegmentJournaled = errors.New("segment has an unresolved lifecycle journal")

// segmentJournalFor reports whether any delete journal entry still references
// the path, as the original recording or as its quarantine name.
func (s *Store) segmentJournalFor(ctx context.Context, path string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM segment_deletes WHERE path = ? OR quarantine = ?", path, path).Scan(&n); err != nil {
		return false, fmt.Errorf("store: segment journal lookup: %w", err)
	}
	return n > 0, nil
}

// DropMissingSegment removes the index row of a segment whose file is gone.
// It holds segGate so it cannot interleave with a delete, a recovery or an
// event protection write, refuses while a delete journal owns the path (the
// file is then at its quarantine name, not missing), and re-checks protection.
// A false result with a nil error means the row is already gone or changed.
func (s *Store) DropMissingSegment(ctx context.Context, id int64, path string, dryRun bool) (bool, error) {
	s.segGate.Lock()
	defer s.segGate.Unlock()

	seg, err := s.GetSegment(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if seg.Path != path {
		return false, fmt.Errorf("store: segment %d path changed (%s)", id, seg.Path)
	}
	if !seg.Closed {
		return false, ErrSegmentOpen
	}
	if err := s.checkArchiveMove(ctx, id, path); err != nil {
		return false, err
	}
	journaled, err := s.segmentJournalFor(ctx, path)
	if err != nil {
		return false, err
	}
	if journaled {
		return false, ErrSegmentJournaled
	}
	protected, err := s.segmentWindowProtected(ctx, seg.LensID, seg.StartMS, seg.EndMS)
	if err != nil {
		return false, err
	}
	if protected {
		return false, ErrSegmentProtected
	}
	if dryRun {
		return true, nil
	}
	res, err := s.exec(ctx, "DELETE FROM segments WHERE id = ? AND path = ? AND closed = 1", id, path)
	if err != nil {
		return false, fmt.Errorf("store: drop missing segment: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// archiveTx pins the single writer through PRAGMA, transaction and restore.
// WAL NORMAL can lose the last transaction on power loss. A successful FULL
// commit must precede even the first rename of a local source. Never replay
// filesystem operations as part of a SQLite busy retry.
func (s *Store) archiveTx(ctx context.Context, move bool, fn func(*sql.Tx) error) error {
	if !move {
		return s.writeTx(ctx, "archive copy", fn)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.closing.Load() {
		return ErrClosing
	}
	conn, err := s.wdb.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer func() {
		reset, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(reset, "PRAGMA synchronous=NORMAL"); err != nil {
			// Do not return a connection with changed settings to the pool.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	if _, err := conn.ExecContext(ctx, "PRAGMA synchronous=FULL"); err != nil {
		return err
	}
	var mode int
	if err := conn.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&mode); err != nil {
		return err
	}
	if mode != 2 {
		return errors.New("store: archive requires FULL synchronous commits")
	}
	return s.retry(ctx, "archive update", func() error {
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := fn(tx); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// CheckArchiveDestination also runs before publication, so even an absent
// destination that belongs to an unresolved delete is left for recovery.
func (s *Store) CheckArchiveDestination(ctx context.Context, path string) error {
	owned, err := s.segmentJournalFor(ctx, path)
	if err != nil {
		return err
	}
	if owned {
		return ErrSegmentJournaled
	}
	return s.checkArchiveMove(ctx, 0, path)
}

func archiveEntryMatches(want, got os.FileInfo) bool {
	return got != nil && got.Mode().IsRegular() && os.SameFile(want, got) && want.Size() == got.Size() && want.ModTime().Equal(got.ModTime())
}

// CommitSegmentArchive records a verified copy and optionally retires the
// source. verify rechecks the target at every step, and the original source
// until it is staged. Content comparison and target sync happen outside segGate.
func (s *Store) CommitSegmentArchive(ctx context.Context, expected Segment, dest string, atMS int64, move bool, verify func(staged bool) error) error {
	return s.commitSegmentArchive(ctx, expected, dest, atMS, move, verify, syncArchiveParent)
}

func (s *Store) commitSegmentArchive(ctx context.Context, expected Segment, dest string, atMS int64, move bool, verify func(bool) error, syncParent func(*os.Root) error) error {
	s.segGate.Lock()
	defer s.segGate.Unlock()

	fromPath := expected.Path
	seg, err := s.GetSegment(ctx, expected.ID)
	if err != nil {
		return err
	}
	if seg.Path != fromPath || seg.Bytes != expected.Bytes || seg.EndMS != expected.EndMS || expected.CreatedAt != 0 && seg.CreatedAt != expected.CreatedAt {
		return ErrSegmentIdentityChanged
	}
	if !seg.Closed {
		return ErrSegmentOpen
	}
	journaled, err := s.segmentJournalFor(ctx, fromPath)
	if err != nil {
		return err
	}
	if journaled {
		return ErrSegmentJournaled
	}
	if err := s.checkArchiveMove(ctx, seg.ID, fromPath); err != nil {
		return err
	}
	if err := s.CheckArchiveDestination(ctx, dest); err != nil {
		return err
	}
	if roots := s.segmentRoots(); len(roots) > 0 {
		for _, path := range []string{fromPath, dest} {
			if err := verifySegmentPath(path, roots); err != nil {
				return err
			}
		}
	}
	if verify == nil || dest == fromPath {
		return ErrSegmentIdentityChanged
	}
	parent, err := os.OpenRoot(filepath.Dir(fromPath))
	if err != nil {
		return err
	}
	defer parent.Close()
	name := filepath.Base(fromPath)
	source, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	target, err := os.Lstat(dest)
	if err != nil {
		return err
	}
	if !source.Mode().IsRegular() || !target.Mode().IsRegular() || os.SameFile(source, target) {
		return ErrSegmentIdentityChanged
	}
	if err := verify(false); err != nil {
		return err
	}
	if current, err := os.Lstat(fromPath); err != nil || !archiveEntryMatches(source, current) {
		return ErrSegmentIdentityChanged
	}
	path := fromPath
	var journal archiveMove
	if move {
		path = dest
		stage := fmt.Sprintf(".kanjia-archive-%d-%s.retiring", expected.ID, rand.Text())
		journal, err = newArchiveMove(seg, dest, stage, atMS, source, target, parent)
		if err != nil {
			return err
		}
	}
	// The new index and its recovery record become durable together. A crash
	// can never expose a moved index with an unrecorded original name.
	err = s.archiveTx(ctx, move, func(tx *sql.Tx) error {
		if move {
			if err := journal.insert(ctx, tx); err != nil {
				return err
			}
		}
		return archiveUpdateOne(ctx, tx, `UPDATE segments SET path = ?, archived_at = ?
			WHERE id = ? AND path = ? AND closed = 1 AND bytes = ? AND end_ms = ? AND archived_at = 0
			AND lens_id = ? AND start_ms = ? AND created_at = ?`,
			path, atMS, expected.ID, fromPath, expected.Bytes, expected.EndMS, expected.LensID, expected.StartMS, seg.CreatedAt)
	})
	if err != nil {
		return fmt.Errorf("store: commit segment archive: %w", err)
	}

	// A change during commit must also prevent unlinking. Restore the original
	// index if the destination or source no longer has its verified identity.
	err = verify(false)
	if err == nil && move {
		// Never unlink the public name. Claim exactly one directory entry,
		// then check the claimed inode before touching it. An unexpected entry
		// goes back without replacing anything that appeared in the interim.
		stage := filepath.Base(journal.Stage)
		err = renameArchiveEntry(parent, name, stage)
		if err == nil {
			claimed, statErr := parent.Lstat(stage)
			if statErr != nil || !archiveEntryMatches(source, claimed) {
				err = ErrSegmentIdentityChanged
			} else if err = verify(true); err == nil {
				current, statErr := os.Lstat(dest)
				if statErr != nil {
					err = errors.Join(ErrSegmentIdentityChanged, statErr)
				} else if !archiveEntryMatches(target, current) {
					err = ErrSegmentIdentityChanged
				} else if err = ctx.Err(); err == nil {
					err = parent.Remove(stage)
				}
			}
			if err != nil {
				if undo := renameArchiveEntry(parent, stage, name); undo != nil {
					return errors.Join(err, fmt.Errorf("store: archive recovery pending for segment %d: undo: %w", seg.ID, undo))
				}
				// The original name must be durable again before the index can
				// safely refer back to it.
				if syncErr := syncParent(parent); syncErr != nil {
					return errors.Join(err, fmt.Errorf("store: archive recovery pending for segment %d: restore sync: %w", seg.ID, syncErr))
				}
			}
		}
	}
	if err != nil {
		if current, statErr := os.Lstat(fromPath); statErr != nil || !archiveEntryMatches(source, current) {
			return errors.Join(err, fmt.Errorf("store: archive: source changed, retaining verified destination index: %w", ErrSegmentIdentityChanged))
		}
		restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		restoreErr := s.archiveTx(restoreCtx, move, func(tx *sql.Tx) error {
			if move {
				return journal.restore(restoreCtx, tx, path, fromPath)
			}
			return archiveUpdateOne(restoreCtx, tx, `UPDATE segments SET archived_at = 0
				WHERE id = ? AND path = ? AND archived_at = ?`, expected.ID, path, atMS)
		})
		if restoreErr != nil {
			return errors.Join(err, fmt.Errorf("store: archive: restore index failed; manual review required: %w", restoreErr))
		}
		return err
	}
	if move {
		if err := syncParent(parent); err != nil {
			return fmt.Errorf("store: archive committed, source cleanup durability pending for segment %d: %w", seg.ID, err)
		}
		if current, err := os.Lstat(dest); err != nil || !archiveEntryMatches(target, current) {
			return fmt.Errorf("store: archive committed, target unavailable for segment %d: %w", seg.ID, errors.Join(ErrSegmentIdentityChanged, err))
		}
		if err := s.archiveTx(ctx, true, func(tx *sql.Tx) error { return journal.clear(ctx, tx) }); err != nil {
			return fmt.Errorf("store: archive committed, journal cleanup pending for segment %d: %w", seg.ID, err)
		}
	}
	return nil
}

func syncArchiveParent(parent *os.Root) error {
	dir, err := parent.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
