package store

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Round 65 (KJ-R65-001/002): crash, restore, quarantine and trust tests for the
// segment delete state machine.

func r65Store(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st, dir
}

func r65Segment(t *testing.T, st *Store, path string, base int64) int64 {
	t.Helper()
	id, err := st.InsertSegment(context.Background(), Segment{
		LensID: "cam1#1", Path: path, StartMS: base, EndMS: base + 10_000,
		Keyframes: []int64{0, 2000, 5000}, Bytes: 123456, Codec: "h265", Width: 2560, Height: 1440,
		Closed: true, Error: "flush warning",
	})
	if err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	if _, err := st.exec(context.Background(), "UPDATE segments SET created_at = ? WHERE id = ?", base-777, id); err != nil {
		t.Fatalf("set created_at: %v", err)
	}
	return id
}

func r65File(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("segment-bytes"), 0o644); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	return p
}

// KJ-R65-001: an existing quarantine target must never be overwritten: the
// delete freezes, the row and both files stay.
func TestSegmentDeleteRefusesQuarantineOverwrite(t *testing.T) {
	ctx := context.Background()
	st, dir := r65Store(t)
	st.SetSegmentRoots([]string{dir})
	path := r65File(t, dir, "seg.mp4")
	id := r65Segment(t, st, path, 1_700_000_000_000)
	q := segmentQuarantinePath(path, id)
	if err := os.WriteFile(q, []byte("someone-else"), 0o644); err != nil {
		t.Fatalf("write quarantine fixture: %v", err)
	}
	if _, err := st.DeleteSegmentSafe(ctx, id); !errors.Is(err, ErrSegmentQuarantineExists) {
		t.Fatalf("err = %v, want ErrSegmentQuarantineExists", err)
	}
	if b, err := os.ReadFile(q); err != nil || string(b) != "someone-else" {
		t.Fatalf("quarantine file changed: %q, %v", b, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("original file must remain: %v", err)
	}
	if _, err := st.GetSegment(ctx, id); err != nil {
		t.Fatalf("row must remain: %v", err)
	}
}

// KJ-R65-002: a path outside the configured roots or behind a symlinked
// directory is refused before any filesystem step.
func TestSegmentDeleteRefusesUntrustedPath(t *testing.T) {
	ctx := context.Background()
	st, dir := r65Store(t)
	outside := t.TempDir()
	op := r65File(t, outside, "outside.mp4")
	id := r65Segment(t, st, op, 1_700_000_000_000)
	st.SetSegmentRoots([]string{dir})
	if _, err := st.DeleteSegmentSafe(ctx, id); !errors.Is(err, ErrSegmentUnsafePath) {
		t.Fatalf("outside root err = %v, want ErrSegmentUnsafePath", err)
	}
	if _, err := os.Stat(op); err != nil {
		t.Fatalf("outside file must remain: %v", err)
	}
	// A symlinked parent under the root is refused as well.
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	sp := r65File(t, real, "inside.mp4")
	sid := r65Segment(t, st, filepath.Join(link, "inside.mp4"), 1_700_100_000_000)
	if _, err := st.DeleteSegmentSafe(ctx, sid); !errors.Is(err, ErrSegmentUnsafePath) {
		t.Fatalf("symlink parent err = %v, want ErrSegmentUnsafePath", err)
	}
	if _, err := os.Stat(sp); err != nil {
		t.Fatalf("file behind symlink must remain: %v", err)
	}
	// Without configured roots the delete freezes instead of guessing.
	st2, dir2 := r65Store(t)
	p2 := r65File(t, dir2, "noroot.mp4")
	id2 := r65Segment(t, st2, p2, 1_700_200_000_000)
	if _, err := st2.DeleteSegmentSafe(ctx, id2); !errors.Is(err, ErrSegmentRootsUnknown) {
		t.Fatalf("no roots err = %v, want ErrSegmentRootsUnknown", err)
	}
}

// KJ-R64-004/KJ-R65-002: legacy journal entries without a complete identity
// are never auto-unlinked.
func TestSegmentDeleteLegacyJournalKept(t *testing.T) {
	ctx := context.Background()
	st, dir := r65Store(t)
	st.SetSegmentRoots([]string{dir})
	path := r65File(t, dir, "legacy.mp4")
	if _, err := st.exec(ctx, `INSERT INTO segment_deletes (path, created_ms, segment_id, lens_id, start_ms, end_ms, dev, state, quarantine)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, path, 1, 7, "cam1#1", 1, 2, 9, SegmentDeleteQuarantined, path+".kjdel-7"); err != nil {
		t.Fatalf("insert legacy journal: %v", err)
	}
	rep, err := st.RecoverSegmentDeletes(ctx, []string{dir})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Kept != 1 || rep.Finalized != 0 || rep.Restored != 0 {
		t.Fatalf("recovery = %+v, want 1 kept", rep)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("legacy file must remain: %v", err)
	}
	pending, err := st.PendingSegmentDeletes(ctx)
	if err != nil || len(pending) != 1 {
		t.Fatalf("legacy journal must remain: %v, %v", pending, err)
	}
}

// KJ-R65-001: a late event that protects the window after the index commit
// restores the file AND the full index row (keyframes, bytes, codec, size,
// error text, created_at) from the journal.
func TestSegmentDeleteRestoresFullMetadataForLateEvent(t *testing.T) {
	ctx := context.Background()
	st, dir := r65Store(t)
	st.SetSegmentRoots([]string{dir})
	base := int64(1_700_000_000_000)
	path := r65File(t, dir, "restore.mp4")
	id := r65Segment(t, st, path, base)
	seg, err := st.GetSegment(ctx, id)
	if err != nil {
		t.Fatalf("get segment: %v", err)
	}
	now := base + 500_000
	intent := SegmentDelete{Path: path, Quarantine: segmentQuarantinePath(path, id), LensID: seg.LensID,
		State: SegmentDeleteIndexed, Reason: "retention", Meta: encodeSegmentDeleteMeta(seg),
		SegmentID: id, StartMS: seg.StartMS, EndMS: seg.EndMS, Dev: 1, Ino: 1, CreatedMS: now, UpdatedMS: now}
	if err := st.insertSegmentDeleteIntent(ctx, intent); err != nil {
		t.Fatalf("insert intent: %v", err)
	}
	if _, err := st.exec(ctx, "DELETE FROM segments WHERE id = ?", id); err != nil {
		t.Fatalf("delete row: %v", err)
	}
	if err := os.Rename(path, intent.Quarantine); err != nil {
		t.Fatalf("quarantine: %v", err)
	}
	// A late event now protects the window.
	if _, err := st.InsertEvent(ctx, Event{
		LensID: seg.LensID, Type: "person", StartMS: seg.StartMS, EndMS: seg.EndMS, Detections: "[]",
	}); err != nil {
		t.Fatalf("insert late event: %v", err)
	}
	// The journal's inode identity must match the real file for recovery to act.
	stt, err := os.Lstat(intent.Quarantine)
	if err != nil {
		t.Fatalf("lstat quarantine: %v", err)
	}
	dev, _ := fileDev(stt)
	ino, _ := fileIno(stt)
	intent.Dev, intent.Ino = dev, ino
	if _, err := st.exec(ctx, "UPDATE segment_deletes SET dev = ?, ino = ? WHERE path = ?", dev, ino, path); err != nil {
		t.Fatalf("fix identity: %v", err)
	}
	rep, err := st.RecoverSegmentDeletes(ctx, []string{dir})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rep.Restored != 1 {
		t.Fatalf("recovery = %+v, want 1 restored (%v)", rep, rep.Notes)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file must be back: %v", err)
	}
	got, err := st.GetSegment(ctx, id)
	if err != nil {
		t.Fatalf("row must be back: %v", err)
	}
	if got.Bytes != 123456 || got.Codec != "h265" || got.Width != 2560 || got.Height != 1440 || got.Error != "flush warning" {
		t.Fatalf("metadata not restored: %+v", got)
	}
	if len(got.Keyframes) != 3 || got.Keyframes[2] != 5000 {
		t.Fatalf("keyframes not restored: %v", got.Keyframes)
	}
	if got.CreatedAt != base-777 {
		t.Fatalf("created_at = %d, want %d", got.CreatedAt, base-777)
	}
	if pending, err := st.PendingSegmentDeletes(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("journal must be cleared: %v, %v", pending, err)
	}
}

// KJ-R65-001: a real subprocess exits without cleanup at each durable stage;
// recovery must restore (intent/quarantined) or finalize (indexed).
func TestSegmentDeleteSubprocessCrashRecovery(t *testing.T) {
	if os.Getenv("KJ_R65_CRASH_STAGE") != "" {
		return
	}
	stages := []string{"intent", "quarantined", "indexed"}
	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			dbPath := filepath.Join(dir, "test.db")
			st, err := Open(dbPath)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			st.SetSegmentRoots([]string{dir})
			path := r65File(t, dir, "crash.mp4")
			base := int64(1_700_000_000_000)
			id := r65Segment(t, st, path, base)
			st.Close()

			cmd := exec.Command(os.Args[0], "-test.run=^TestSegmentDeleteCrashHelper$")
			cmd.Env = append(os.Environ(),
				"KJ_R65_CRASH_STAGE="+stage,
				"KJ_R65_DB="+dbPath,
				"KJ_R65_DIR="+dir,
				"KJ_R65_ID="+strconv.FormatInt(id, 10),
				"KJ_R65_PATH="+path)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(err.Error(), "exit status 9") {
				t.Fatalf("helper did not crash at %s: %v\n%s", stage, err, out)
			}

			st, err = Open(dbPath)
			if err != nil {
				t.Fatalf("reopen: %v", err)
			}
			defer st.Close()
			st.SetSegmentRoots([]string{dir})
			pending, err := st.PendingSegmentDeletes(context.Background())
			if err != nil || len(pending) != 1 {
				t.Fatalf("journal after crash = %v, %v", pending, err)
			}
			rep, err := st.RecoverSegmentDeletes(context.Background(), []string{dir})
			if err != nil {
				t.Fatalf("recover: %v", err)
			}
			if stage == "quarantined" {
				if rep.Restored != 1 {
					t.Fatalf("recovery = %+v, want restored (%v)", rep, rep.Notes)
				}
				if _, err := os.Stat(path); err != nil {
					t.Fatalf("file must be back after %s crash: %v", stage, err)
				}
				got, err := st.GetSegment(context.Background(), id)
				if err != nil || got.Bytes != 123456 || got.Codec != "h265" {
					t.Fatalf("row after %s crash = %+v, %v", stage, got, err)
				}
			} else if stage == "intent" {
				if rep.Finalized != 1 || rep.Restored != 0 {
					t.Fatalf("recovery = %+v, want journal cleared with nothing moved", rep)
				}
				if _, err := os.Stat(path); err != nil {
					t.Fatalf("file must remain after intent crash: %v", err)
				}
				if _, err := st.GetSegment(context.Background(), id); err != nil {
					t.Fatalf("row must remain after intent crash: %v", err)
				}
			} else {
				if rep.Finalized != 1 {
					t.Fatalf("recovery = %+v, want finalized", rep)
				}
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("file should be gone after finalize: %v", err)
				}
				if _, err := st.GetSegment(context.Background(), id); !errors.Is(err, ErrNotFound) {
					t.Fatalf("row should be gone after finalize: %v", err)
				}
			}
			if pending, err := st.PendingSegmentDeletes(context.Background()); err != nil || len(pending) != 0 {
				t.Fatalf("journal after recovery = %v, %v", pending, err)
			}
		})
	}
}

func TestSegmentDeleteCrashHelper(t *testing.T) {
	stage := os.Getenv("KJ_R65_CRASH_STAGE")
	if stage == "" {
		t.Skip("helper process only")
	}
	dbPath := os.Getenv("KJ_R65_DB")
	dir := os.Getenv("KJ_R65_DIR")
	id, err := strconv.ParseInt(os.Getenv("KJ_R65_ID"), 10, 64)
	if err != nil {
		t.Fatalf("id: %v", err)
	}
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	st.SetSegmentRoots([]string{dir})
	segmentDeleteTestHook = func(s string) {
		if s == stage {
			os.Exit(9)
		}
	}
	if _, err := st.DeleteSegmentSafe(context.Background(), id); err != nil {
		t.Fatalf("delete before crash: %v", err)
	}
	t.Fatalf("delete finished without hitting stage %s", stage)
}
