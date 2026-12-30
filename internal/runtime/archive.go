package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kanjia/internal/store"
)

// ArchiveReport is what one archiving pass did. It is returned to the UI when
// the sweep is triggered by hand and logged when the hourly timer runs it.
type ArchiveReport struct {
	Dir        string `json:"dir"`
	AtMS       int64  `json:"at_ms"`
	Candidates int    `json:"candidates"`
	Copied     int    `json:"copied"`
	Moved      int    `json:"moved"`
	Present    int    `json:"present"`
	Failed     int    `json:"failed"`
	Bytes      int64  `json:"bytes"`
	Skipped    string `json:"skipped,omitempty"`
}

// archiveBatch bounds how many segments one pass touches, so a first run on a
// full disk does not turn into a half-hour of copying.
const archiveBatch = 200

// ErrArchiveOff means the pass was asked for while archiving is not configured.
// It is a caller mistake, not a server fault, so the HTTP layer answers 400.
var ErrArchiveOff = errors.New("archiving is not enabled")

// ArchiveNow copies (or moves) every segment that is old enough to leave the
// recording disk. Concurrent calls are refused so only one sweep owns a batch.
func (r *Runtime) ArchiveNow(ctx context.Context) (ArchiveReport, error) {
	r.mu.Lock()
	storage := r.cfg.Storage
	r.mu.Unlock()
	rep := ArchiveReport{Dir: storage.ArchiveDir, AtMS: time.Now().UnixMilli()}
	if rep.Dir == "" {
		rep.Skipped = "archive_dir 未配置"
		return rep, fmt.Errorf("%w: archive_dir 未配置", ErrArchiveOff)
	}
	days := storage.ArchiveAfterDays
	if days <= 0 {
		rep.Skipped = "archive_after_days 为 0"
		return rep, fmt.Errorf("%w: archive_after_days 为 0", ErrArchiveOff)
	}
	unlock, err := r.lockDisk()
	if err != nil {
		return rep, err
	}
	defer unlock()
	volume, err := r.archiveVolume(ctx, rep.Dir, storage.ArchiveMove)
	if err != nil {
		return rep, err
	}
	defer volume.root.Close()

	cut := time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	segs, err := r.st.SegmentsToArchiveAfter(ctx, cut, archiveBatch, r.archiveStart, r.archiveID)
	if err == nil && len(segs) == 0 && r.archiveID != 0 {
		r.archiveStart, r.archiveID = 0, 0
		segs, err = r.st.SegmentsToArchive(ctx, cut, archiveBatch)
	}
	if err != nil {
		return rep, err
	}
	rep.Candidates = len(segs)
	for _, seg := range segs {
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		n, err := r.archiveSegment(ctx, seg, storage.RecordingsDir, volume, storage.ArchiveMove)
		r.archiveStart, r.archiveID = seg.StartMS, seg.ID
		if err != nil {
			rep.Failed++
			r.log.Warn("archive failed", "segment", seg.ID, "err", err)
			if ctx.Err() != nil {
				return rep, errors.Join(ctx.Err(), err)
			}
			continue
		}
		rep.Bytes += n
		if n > 0 {
			rep.Copied++
		} else {
			rep.Present++
		}
		if storage.ArchiveMove {
			rep.Moved++
		}
	}
	if len(segs) < archiveBatch {
		r.archiveStart, r.archiveID = 0, 0
	}
	if rep.Candidates > 0 {
		r.log.Info("archive pass", "candidates", rep.Candidates, "copied", rep.Copied,
			"present", rep.Present, "moved", rep.Moved, "failed", rep.Failed, "mb", rep.Bytes>>20)
	}
	return rep, nil
}

// archiveSegment returns the bytes copied, or zero for a verified existing copy.
func (r *Runtime) archiveSegment(ctx context.Context, seg store.Segment, recordings string, volume archiveVolume, move bool) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	rel, err := filepath.Rel(recordings, seg.Path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return 0, fmt.Errorf("segment lives outside recordings_dir: %s", seg.Path)
	}
	dest := filepath.Join(volume.path, rel)
	if err := r.st.CheckArchiveDestination(ctx, dest); err != nil {
		return 0, err
	}
	if err := volume.check(volume.path); err != nil {
		return 0, err
	}
	if err := volume.root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return 0, err
	}
	if err := volume.check(filepath.Dir(dest)); err != nil {
		return 0, err
	}
	src, srcInfo, err := openArchiveFile(seg.Path)
	if err != nil {
		return 0, err
	}
	defer src.Close()
	if srcInfo.Size() <= 0 || (seg.Bytes > 0 && srcInfo.Size() != seg.Bytes) {
		return 0, errors.New("archive: source size does not match closed segment")
	}

	var copied int64
	target, dstInfo, err := openArchiveFile(dest)
	if errors.Is(err, os.ErrNotExist) && !errors.Is(err, store.ErrSegmentIdentityChanged) {
		published, err := copyArchiveFile(ctx, src, srcInfo, dest, volume)
		if err != nil {
			return 0, err
		}
		target, dstInfo, err = openArchiveFile(dest)
		if err != nil {
			return 0, err
		}
		if !sameArchiveFile(published, dstInfo) {
			target.Close()
			return 0, store.ErrSegmentIdentityChanged
		}
		copied = srcInfo.Size()
	} else if err != nil {
		return 0, err
	}
	defer target.Close()
	if err := volume.checkHandle(target); err != nil {
		return 0, err
	}
	if os.SameFile(srcInfo, dstInfo) || srcInfo.Size() != dstInfo.Size() {
		return 0, errors.New("archive: destination conflicts with source")
	}
	if err := volume.check(dest); err != nil {
		return 0, err
	}
	// Verify reused files in both modes, and read back newly published moves
	// before retiring the only local copy.
	if copied == 0 || move {
		if err := compareArchiveContent(ctx, src, target, srcInfo.Size()); err != nil {
			return 0, err
		}
	}
	if move {
		if err := volume.syncMove(ctx, target, rel); err != nil {
			return 0, err
		}
	}

	// The content check stays outside segGate. The store rechecks these
	// identities under the lifecycle lock before changing the index.
	verify := func(staged bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := volume.check(dest); err != nil {
			return err
		}
		if err := checkArchiveFile(dest, dstInfo); err != nil {
			return err
		}
		if !staged {
			if err := checkArchiveFile(seg.Path, srcInfo); err != nil {
				return err
			}
		}
		return ctx.Err()
	}
	if err := r.st.CommitSegmentArchive(ctx, seg, dest, time.Now().UnixMilli(), move, verify); err != nil {
		return 0, err
	}
	return copied, nil
}

// archiveLoopTick runs the hourly sweep, skipping entirely when archiving is off.
func (r *Runtime) archiveLoopTick(ctx context.Context) {
	r.mu.Lock()
	storage := r.cfg.Storage
	r.mu.Unlock()
	if storage.ArchiveDir == "" || storage.ArchiveAfterDays <= 0 {
		return
	}
	actx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if _, err := r.ArchiveNow(actx); err != nil {
		r.log.Warn("archive pass failed", "err", err)
	}
}
