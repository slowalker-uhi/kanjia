package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// A private, versioned namespace in the existing settings table. These rows
// are never delete intents: delete recovery must not unlink a surviving copy.
const archiveMovePrefix = "archive.move.v1."

type archiveFileID struct {
	Dev, Ino    uint64
	Size, MTime int64
}

func archiveIdentity(info os.FileInfo) (archiveFileID, error) {
	dev, dok := fileDev(info)
	ino, iok := fileIno(info)
	if !dok || !iok || ino == 0 {
		return archiveFileID{}, ErrSegmentIdentityChanged
	}
	return archiveFileID{dev, ino, info.Size(), info.ModTime().UnixNano()}, nil
}

func (id archiveFileID) matches(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() {
		return false
	}
	got, err := archiveIdentity(info)
	return err == nil && id == got
}

type archiveMove struct {
	ID, Created, At, Start, End, Bytes int64
	Lens, Source, Destination, Stage   string
	Original, Target                   archiveFileID
	ParentDev, ParentIno               uint64
	raw                                string // compare the exact payload when resolving the journal
}

func newArchiveMove(seg Segment, dest, stage string, at int64, src, dst os.FileInfo, parent *os.Root) (archiveMove, error) {
	j := archiveMove{ID: seg.ID, Created: seg.CreatedAt, At: at, Start: seg.StartMS, End: seg.EndMS, Bytes: seg.Bytes,
		Lens: seg.LensID, Source: seg.Path, Destination: dest, Stage: filepath.Join(filepath.Dir(seg.Path), stage)}
	// JSON must round-trip the exact names, including on Linux.
	if !utf8.ValidString(seg.Path) || !utf8.ValidString(dest) || !utf8.ValidString(seg.LensID) || at <= 0 {
		return j, ErrSegmentIdentityChanged
	}
	var err error
	if j.Original, err = archiveIdentity(src); err != nil {
		return j, err
	}
	if j.Target, err = archiveIdentity(dst); err != nil {
		return j, err
	}
	info, err := parent.Stat(".")
	if err != nil {
		return j, err
	}
	dir, err := archiveIdentity(info)
	if err != nil {
		return j, err
	}
	j.ParentDev, j.ParentIno = dir.Dev, dir.Ino
	b, err := json.Marshal(j)
	j.raw = string(b)
	return j, err
}

func (j archiveMove) key() string { return archiveMovePrefix + strconv.FormatInt(j.ID, 10) }

var ErrArchiveRecoveryPending = errors.New("store: archive recovery pending")

// CheckSegmentRead checks only this ID, even when a journal payload is
// unreadable. Recovery itself still needs unrestricted GetSegment access.
func (s *Store) CheckSegmentRead(ctx context.Context, id int64) error {
	_, pending, err := s.Setting(ctx, archiveMove{ID: id}.key())
	if err != nil {
		return err
	}
	if pending {
		return ErrArchiveRecoveryPending
	}
	return nil
}

// CheckExportWindow includes segments beyond ListSegments' limit. Start from
// the small journal namespace and require the canonical key for each ID.
func (s *Store) CheckExportWindow(ctx context.Context, lens string, from, to int64) error {
	var pending bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM settings m JOIN segments s ON s.id=CAST(substr(m.key, ?) AS INTEGER)
		WHERE m.key GLOB ? AND m.key = ? || s.id
		AND (?='' OR s.lens_id=?) AND (?<=0 OR s.end_ms>?) AND (?<=0 OR s.start_ms<?))`,
		len(archiveMovePrefix)+1, archiveMovePrefix+"*", archiveMovePrefix, lens, lens, from, from, to, to).Scan(&pending)
	if err != nil {
		return fmt.Errorf("store: check export window: %w", err)
	}
	if pending {
		return ErrArchiveRecoveryPending
	}
	return nil
}

// OpenSegmentRead pins the file while move, rollback and deletion are excluded.
// The current row by ID is authoritative: a caller may hold a pre-archive
// snapshot whose Path was changed by a completed move, so only immutable
// identity fields are compared and the canonical Path is opened. Never open a
// stale path from a plan. Release the gate before streaming.
func (s *Store) OpenSegmentRead(ctx context.Context, expected Segment) (*os.File, error) {
	s.segGate.Lock()
	defer s.segGate.Unlock()
	if err := s.CheckSegmentRead(ctx, expected.ID); err != nil {
		return nil, err
	}
	seg, err := s.GetSegment(ctx, expected.ID)
	if err != nil {
		return nil, err
	}
	if seg.ID != expected.ID || seg.CreatedAt != expected.CreatedAt || seg.LensID != expected.LensID || seg.StartMS != expected.StartMS {
		return nil, ErrSegmentIdentityChanged
	}
	f, err := os.OpenFile(seg.Path, os.O_RDONLY|segmentReadFlags, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, errors.Join(ErrSegmentIdentityChanged, err)
	}
	return f, nil
}

func archiveUpdateOne(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrSegmentIdentityChanged
	}
	return nil
}

func (j archiveMove) insert(ctx context.Context, tx *sql.Tx) error {
	return archiveUpdateOne(ctx, tx, `INSERT INTO settings(key,value,updated_at) VALUES (?,?,?)`, j.key(), j.raw, time.Now().UnixMilli())
}

func (j archiveMove) clear(ctx context.Context, tx *sql.Tx) error {
	return archiveUpdateOne(ctx, tx, `DELETE FROM settings WHERE key=? AND value=?`, j.key(), j.raw)
}

// If a different file occupies the public name, keep the verified original
// readable via its private name and retain the reservation for manual review.
func (j archiveMove) restore(ctx context.Context, tx *sql.Tx, from, to string) error {
	at := j.At
	if to == j.Source {
		at = 0
	}
	if err := archiveUpdateOne(ctx, tx, `UPDATE segments SET path=?, archived_at=?
		WHERE id=? AND path=? AND archived_at=? AND closed=1 AND created_at=? AND lens_id=? AND start_ms=? AND end_ms=? AND bytes=?
		AND EXISTS (SELECT 1 FROM settings WHERE key=? AND value=?)`,
		to, at, j.ID, from, j.At, j.Created, j.Lens, j.Start, j.End, j.Bytes, j.key(), j.raw); err != nil {
		return err
	}
	if to == j.Source {
		return j.clear(ctx, tx)
	}
	return nil
}

func (s *Store) pendingArchiveMoves(ctx context.Context) ([]archiveMove, error) {
	rows, err := s.query(ctx, `SELECT key,value FROM settings WHERE key GLOB ?`, archiveMovePrefix+"*")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var moves []archiveMove
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		var j archiveMove
		if err := json.Unmarshal([]byte(raw), &j); err != nil || j.ID <= 0 || key != j.key() || j.At <= 0 ||
			j.Source == "" || j.Destination == "" || j.Source == j.Destination || filepath.Dir(j.Stage) != filepath.Dir(j.Source) ||
			!strings.HasPrefix(filepath.Base(j.Stage), fmt.Sprintf(".kanjia-archive-%d-", j.ID)) || !strings.HasSuffix(j.Stage, ".retiring") ||
			j.Original.Ino == 0 || j.Target.Ino == 0 || j.ParentIno == 0 {
			return nil, fmt.Errorf("store: unreadable archive move: %w", ErrSegmentJournaled)
		}
		j.raw = raw
		moves = append(moves, j)
	}
	return moves, rows.Err()
}

func (s *Store) checkArchiveMove(ctx context.Context, id int64, path string) error {
	moves, err := s.pendingArchiveMoves(ctx)
	if err != nil {
		return err
	}
	for _, j := range moves {
		if j.ID == id || j.Source == path || j.Destination == path || j.Stage == path {
			return fmt.Errorf("archive move %d pending: %w", j.ID, ErrSegmentJournaled)
		}
	}
	return nil
}

// RecoverArchiveMoves runs before the recording sweep snapshots the index.
// Reserve both public names even on a dry run or failed recovery: neither is
// an orphan to be adopted under a second ID. Never expose paths in the report.
func (s *Store) RecoverArchiveMoves(ctx context.Context, dryRun bool) (map[string]bool, []string, error) {
	s.segGate.Lock()
	defer s.segGate.Unlock()
	moves, err := s.pendingArchiveMoves(ctx)
	if err != nil {
		return nil, nil, err
	}
	reserved := make(map[string]bool)
	var issues []string
	for _, j := range moves {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		reserved[j.Source], reserved[j.Destination], reserved[j.Stage] = true, true, true
		reason := "dry run"
		if !dryRun {
			err := s.recoverArchiveMove(ctx, j)
			switch {
			case err == nil:
				continue
			case errors.Is(err, ErrSegmentIdentityChanged):
				reason = "identity mismatch or copy unavailable"
			case errors.Is(err, ErrSegmentJournaled):
				reason = "name or journal conflict"
			case errors.Is(err, ErrSegmentUnsafePath), errors.Is(err, ErrSegmentRootsUnknown):
				reason = "unverified storage root"
			default:
				reason = "file or index recovery failed"
			}
		}
		issues = append(issues, fmt.Sprintf("archive move %d pending: %s; original and target reserved", j.ID, reason))
	}
	return reserved, issues, nil
}

// No deletion or copying on recovery. Prefer the original inode. Only a
// verified, durable destination can finish a move whose original is gone.
func (s *Store) recoverArchiveMove(ctx context.Context, j archiveMove) error {
	seg, err := s.GetSegment(ctx, j.ID)
	if err != nil || (seg.Path != j.Destination && seg.Path != j.Stage) || !seg.Closed || seg.CreatedAt != j.Created ||
		seg.LensID != j.Lens || seg.Bytes != j.Bytes || seg.StartMS != j.Start || seg.EndMS != j.End {
		return ErrSegmentIdentityChanged
	}
	for _, path := range []string{j.Source, j.Stage, j.Destination} {
		if busy, err := s.segmentJournalFor(ctx, path); err != nil || busy {
			return ErrSegmentJournaled
		}
	}
	roots := s.segmentRoots()
	if err := verifySegmentPath(j.Source, roots); err != nil {
		return err
	}
	parent, err := os.OpenRoot(filepath.Dir(j.Source))
	if err != nil {
		return err
	}
	defer parent.Close()
	dir, err := parent.Stat(".")
	if err != nil {
		return err
	}
	if id, err := archiveIdentity(dir); err != nil || id.Dev != j.ParentDev || id.Ino != j.ParentIno {
		return ErrSegmentIdentityChanged
	}
	name, stage := filepath.Base(j.Source), filepath.Base(j.Stage)
	src, srcErr := parent.Lstat(name)
	isolated, stageErr := parent.Lstat(stage)
	missing, unstaged := errors.Is(srcErr, os.ErrNotExist), errors.Is(stageErr, os.ErrNotExist)
	if srcErr != nil && !missing || stageErr != nil && !unstaged {
		return ErrSegmentIdentityChanged
	}
	to := j.Source
	switch {
	case unstaged && j.Original.matches(src):
		// Interrupted after CAS or after the source name was restored.
	case j.Original.matches(isolated):
		if missing {
			if err := renameArchiveEntry(parent, stage, name); err != nil {
				return err
			}
		} else {
			to = j.Stage
		}
	case missing && unstaged && seg.Path == j.Destination:
		if err := verifySegmentPath(j.Destination, roots); err != nil {
			return err
		}
		if err := syncArchiveParent(parent); err != nil {
			return err
		}
		if dst, err := os.Lstat(j.Destination); err != nil || !j.Target.matches(dst) {
			return ErrSegmentIdentityChanged
		}
		return s.archiveTx(ctx, true, func(tx *sql.Tx) error { return j.clear(ctx, tx) })
	default:
		return ErrSegmentIdentityChanged
	}
	if err := syncArchiveParent(parent); err != nil {
		return err
	}
	if current, err := os.Lstat(to); err != nil || !j.Original.matches(current) {
		return ErrSegmentIdentityChanged
	}
	if seg.Path != to {
		if err := s.archiveTx(ctx, true, func(tx *sql.Tx) error { return j.restore(ctx, tx, seg.Path, to) }); err != nil {
			return err
		}
	}
	if to == j.Stage {
		return ErrSegmentJournaled
	}
	return nil
}
