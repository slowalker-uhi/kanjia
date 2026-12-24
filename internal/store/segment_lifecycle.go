package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrSegmentJournaled means an unresolved delete journal entry still owns this
// segment path. Reconcile, archive and any other lifecycle writer must leave
// it to recovery (KJ-R65-001, KJ-R65-002).
var ErrSegmentJournaled = errors.New("segment has an unresolved delete journal")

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

// MarkSegmentArchivedSafe records that a copy exists in the archive dir under
// segGate, with the expected path as a CAS precondition (KJ-R65-002).
func (s *Store) MarkSegmentArchivedSafe(ctx context.Context, id int64, path string, atMS int64) error {
	s.segGate.Lock()
	defer s.segGate.Unlock()

	seg, err := s.GetSegment(ctx, id)
	if err != nil {
		return err
	}
	if seg.Path != path {
		return ErrSegmentIdentityChanged
	}
	journaled, err := s.segmentJournalFor(ctx, path)
	if err != nil {
		return err
	}
	if journaled {
		return ErrSegmentJournaled
	}
	res, err := s.exec(ctx, "UPDATE segments SET archived_at = ? WHERE id = ? AND path = ?", atMS, id, path)
	if err != nil {
		return fmt.Errorf("store: mark archived: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MoveSegmentPathSafe repoints a segment at its archive copy and removes the
// local file, all under segGate. The path is a CAS precondition: a row that
// changed (delete, recovery, another archive pass) is refused instead of
// being repointed by id alone (KJ-R65-002).
func (s *Store) MoveSegmentPathSafe(ctx context.Context, id int64, fromPath, dest string, atMS int64) error {
	s.segGate.Lock()
	defer s.segGate.Unlock()

	seg, err := s.GetSegment(ctx, id)
	if err != nil {
		return err
	}
	if seg.Path != fromPath {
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
	if roots := s.segmentRoots(); len(roots) > 0 {
		if err := verifySegmentPath(dest, roots); err != nil {
			return err
		}
	}
	res, err := s.exec(ctx, "UPDATE segments SET path = ?, archived_at = ? WHERE id = ? AND path = ?", dest, atMS, id, fromPath)
	if err != nil {
		return fmt.Errorf("store: move segment: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := os.Remove(fromPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("store: archive: local removal failed: %w", err)
	}
	syncDir(filepath.Dir(fromPath))
	return nil
}
