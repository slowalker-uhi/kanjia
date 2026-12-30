package runtime

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/store"
)

// archiveTestRuntime builds a runtime whose recordings and archive live in two
// separate temp dirs, so a copy is really a cross-directory copy.
func archiveTestRuntime(t *testing.T, move bool, afterDays int) (*Runtime, *store.Store, string, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	rec := t.TempDir()
	arch := t.TempDir()
	st.SetSegmentRoots([]string{rec, arch})
	cfg := config.Default()
	cfg.Storage.RecordingsDir = rec
	cfg.Storage.ArchiveDir = arch
	cfg.Storage.ArchiveAfterDays = afterDays
	cfg.Storage.ArchiveMove = move
	rt := &Runtime{
		cfg: cfg,
		st:  st,
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return rt, st, rec, arch
}

// seedSegment writes a file under the recordings dir and indexes it as closed.
func seedSegment(t *testing.T, st *store.Store, rec string, name string, body string, endMS int64) store.Segment {
	t.Helper()
	path := filepath.Join(rec, "cam", "1", "20261204", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	seg := store.Segment{
		LensID: "cam#1", StartMS: endMS - 60000, EndMS: endMS,
		Path: path, Bytes: int64(len(body)), Closed: true,
	}
	id, err := st.InsertSegment(context.Background(), seg)
	if err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	seg.ID = id
	return seg
}

func TestArchiveCopiesOldSegments(t *testing.T) {
	rt, st, rec, arch := archiveTestRuntime(t, false, 7)
	old := time.Now().Add(-30 * 24 * time.Hour).UnixMilli()
	fresh := time.Now().UnixMilli()
	oldSeg := seedSegment(t, st, rec, "old.mp4", "old-body", old)
	seedSegment(t, st, rec, "fresh.mp4", "fresh-body", fresh)

	rep, err := rt.ArchiveNow(context.Background())
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if rep.Candidates != 1 || rep.Copied != 1 || rep.Moved != 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	rel, _ := filepath.Rel(rec, oldSeg.Path)
	dest := filepath.Join(arch, rel)
	if body, err := os.ReadFile(dest); err != nil || string(body) != "old-body" {
		t.Fatalf("archive copy missing or wrong: %v %q", err, body)
	}
	// Copy mode keeps the local file and the row pointing at it.
	if _, err := os.Stat(oldSeg.Path); err != nil {
		t.Fatalf("local file should stay in copy mode: %v", err)
	}
	if segs, _ := st.SegmentsToArchive(context.Background(), fresh, 10); len(segs) != 0 {
		t.Fatalf("archived segment offered again: %+v", segs)
	}
}

func TestArchiveRecoveryAfterInterruptedMove(t *testing.T) {
	for _, failure := range []string{"occupied", "compensation", "after-commit", "after-stage"} {
		t.Run(failure, func(t *testing.T) {
			ctx := t.Context()
			r, st, rec, arch := archiveTestRuntime(t, true, 7)
			r.cfg.DataDir = t.TempDir()
			old := time.Now().Add(-30 * 24 * time.Hour)
			seg := seedSegment(t, st, rec, "120000.mp4", "original", old.UnixMilli())
			if err := os.Chtimes(seg.Path, old, old); err != nil {
				t.Fatal(err)
			}
			seg, err := st.GetSegment(ctx, seg.ID)
			if err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(arch, "copy.mp4")
			if err := os.WriteFile(dest, []byte("original"), 0o600); err != nil {
				t.Fatal(err)
			}
			db := st.Path()
			if failure == "after-commit" || failure == "after-stage" {
				if err := st.Close(); err != nil {
					t.Fatal(err)
				}
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestArchiveMoveCrashHelper$")
				cmd.Env = append(os.Environ(), "KJ_MOVE_STAGE="+failure, "KJ_MOVE_DB="+db, "KJ_MOVE_SRC_ROOT="+rec, "KJ_MOVE_DEST="+dest, "KJ_MOVE_ID="+strconv.FormatInt(seg.ID, 10))
				out, err := cmd.CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 9 {
					t.Fatalf("child did not stop at %s: %v %s", failure, err, out)
				}
			} else {
				if failure == "compensation" {
					_, err := st.ExecWrite(ctx, `CREATE TRIGGER refuse_compensation BEFORE UPDATE OF path ON segments
						WHEN NEW.archived_at=0 AND NOT EXISTS(SELECT 1 FROM settings WHERE key='test.allow_restore')
						BEGIN SELECT RAISE(ABORT,'injected restore failure'); END`)
					if err != nil {
						t.Fatal(err)
					}
				}
				checks := 0
				err := st.CommitSegmentArchive(ctx, seg, dest, 456, true, func(staged bool) error {
					checks++
					if !staged {
						return nil
					}
					if err := os.Rename(dest, dest+".offline"); err != nil {
						t.Fatal(err)
					}
					if failure == "occupied" {
						if err := os.WriteFile(seg.Path, []byte("stranger"), 0o600); err != nil {
							t.Fatal(err)
						}
						if err := os.Chtimes(seg.Path, old, old); err != nil {
							t.Fatal(err)
						}
					}
					_, err := os.Lstat(dest)
					return err
				})
				if checks != 3 || !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("expected staged ENOENT: checks=%d err=%v", checks, err)
				}
				if err := st.Close(); err != nil {
					t.Fatal(err)
				}
			}
			st, err = store.Open(db)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			st.SetSegmentRoots([]string{rec, arch})
			r.st = st
			if before, err := st.GetSegment(ctx, seg.ID); err != nil || before.Path != dest {
				t.Fatalf("expected committed destination before recovery: %+v %v", before, err)
			}
			for _, dry := range []bool{true, false} {
				rep, err := r.ReconcileRecordings(ctx, dry)
				got, readErr := st.GetSegment(ctx, seg.ID)
				if err != nil || rep.Indexed != 0 || rep.DeletedRows != 0 || readErr != nil || got.CreatedAt != seg.CreatedAt || dry && got.Path != dest {
					t.Errorf("dry=%t lost original identity or adopted another file: indexed=%d dropped=%d get=%v err=%v", dry, rep.Indexed, rep.DeletedRows, readErr, err)
				}
			}
			if failure == "compensation" {
				if _, err := st.DeleteSegmentSafe(ctx, seg.ID); !errors.Is(err, store.ErrSegmentJournaled) {
					t.Fatalf("retention bypassed pending move: %v", err)
				}
				if err := st.SetSetting(ctx, "test.allow_restore", "1"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.ReconcileRecordings(ctx, false); err != nil {
				t.Fatal(err)
			}
			got, err := st.GetSegment(ctx, seg.ID)
			if err != nil {
				t.Fatal(err)
			}
			if body, err := os.ReadFile(got.Path); err != nil || string(body) != "original" {
				t.Fatalf("original ID has no readable recording: %q %v", body, err)
			}
			if failure == "occupied" {
				if body, err := os.ReadFile(seg.Path); err != nil || string(body) != "stranger" {
					t.Fatal("unrelated placeholder overwritten")
				}
				if _, err := st.DeleteSegmentSafe(ctx, seg.ID); !errors.Is(err, store.ErrSegmentJournaled) {
					t.Fatalf("retention removed the isolated original: %v", err)
				}
			} else if got.Path != seg.Path {
				t.Fatal("original path was not restored")
			}
		})
	}
}

func TestArchiveMoveCrashHelper(t *testing.T) {
	stage := os.Getenv("KJ_MOVE_STAGE")
	if stage == "" {
		t.Skip("subprocess only")
	}
	st, err := store.Open(os.Getenv("KJ_MOVE_DB"))
	if err != nil {
		t.Fatal(err)
	}
	dest := os.Getenv("KJ_MOVE_DEST")
	st.SetSegmentRoots([]string{os.Getenv("KJ_MOVE_SRC_ROOT"), filepath.Dir(dest)})
	id, err := strconv.ParseInt(os.Getenv("KJ_MOVE_ID"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	seg, err := st.GetSegment(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	checks := 0
	err = st.CommitSegmentArchive(t.Context(), seg, dest, 456, true, func(staged bool) error {
		checks++
		if stage == "after-commit" && checks == 2 || stage == "after-stage" && staged {
			os.Exit(9)
		}
		return nil
	})
	t.Fatalf("missed interruption point %s: %v", stage, err)
}

func TestArchiveMoveRepointsAndDeletes(t *testing.T) {
	rt, st, rec, arch := archiveTestRuntime(t, true, 7)
	old := time.Now().Add(-30 * 24 * time.Hour).UnixMilli()
	seg := seedSegment(t, st, rec, "old.mp4", "old-body", old)

	rep, err := rt.ArchiveNow(context.Background())
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if rep.Copied != 1 || rep.Moved != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if _, err := os.Stat(seg.Path); !os.IsNotExist(err) {
		t.Fatalf("local file should be gone in move mode: %v", err)
	}
	rel, _ := filepath.Rel(rec, seg.Path)
	if _, err := os.Stat(filepath.Join(arch, rel)); err != nil {
		t.Fatalf("archive copy missing: %v", err)
	}
	var path string
	if err := st.DB().QueryRow(`SELECT path FROM segments WHERE id = ?`, seg.ID).Scan(&path); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if path != filepath.Join(arch, rel) {
		t.Fatalf("row still points at the old path: %s", path)
	}
}

func TestArchiveSkipsCopiesAlreadyThere(t *testing.T) {
	rt, st, rec, arch := archiveTestRuntime(t, false, 7)
	old := time.Now().Add(-30 * 24 * time.Hour).UnixMilli()
	seg := seedSegment(t, st, rec, "old.mp4", "old-body", old)

	rel, _ := filepath.Rel(rec, seg.Path)
	dest := filepath.Join(arch, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(dest, []byte("old-body"), 0o644); err != nil {
		t.Fatalf("seed copy: %v", err)
	}

	rep, err := rt.ArchiveNow(context.Background())
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if rep.Present != 1 || rep.Copied != 0 {
		t.Fatalf("expected the existing copy to be recognised: %+v", rep)
	}
}

func TestArchiveRejectsConflictingDestination(t *testing.T) {
	for _, tc := range []struct {
		name string
		move bool
		body string
	}{
		{"equal-length-move", true, "bad-body"},
		{"equal-length-copy", false, "bad-body"},
		{"different-length-move", true, "other-length"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, st, rec, arch := archiveTestRuntime(t, tc.move, 7)
			seg := seedSegment(t, st, rec, "old.mp4", "old-body", time.Now().AddDate(0, 0, -30).UnixMilli())
			rel, err := filepath.Rel(rec, seg.Path)
			if err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(arch, rel)
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dest, []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			rep, err := rt.ArchiveNow(t.Context())
			if err != nil || rep.Candidates != 1 || rep.Failed != 1 || rep.Copied != 0 || rep.Present != 0 || rep.Moved != 0 {
				t.Errorf("want one failed candidate: candidates=%d failed=%d copied=%d present=%d moved=%d err=%v",
					rep.Candidates, rep.Failed, rep.Copied, rep.Present, rep.Moved, err)
			}
			assertArchiveSourceUnchanged(t, st, seg)
			if body, err := os.ReadFile(dest); err != nil || string(body) != tc.body {
				t.Errorf("destination was overwritten: read %q, err=%v", body, err)
			}
		})
	}
}

func TestArchiveRefusesChangedVolume(t *testing.T) {
	rt, st, rec, arch := archiveTestRuntime(t, true, 7)
	seg := seedSegment(t, st, rec, "old.mp4", "old-body", time.Now().AddDate(0, 0, -30).UnixMilli())
	if err := st.SaveStorageIdentity(t.Context(), store.StorageIdentity{Root: arch, Source: "missing-fixture-volume"}); err != nil {
		t.Fatal(err)
	}
	rep, err := rt.ArchiveNow(t.Context())
	if !errors.Is(err, errArchiveVolumeChanged) {
		t.Errorf("want volume mismatch error, got copied=%d moved=%d", rep.Copied, rep.Moved)
	}
	if saved, ok, err := st.GetStorageIdentity(t.Context(), arch); err != nil || !ok || saved.Source != "missing-fixture-volume" {
		t.Fatalf("overwrote the saved volume: %+v, %v", saved, err)
	}
	assertArchiveSourceUnchanged(t, st, seg)
	if entries, err := os.ReadDir(arch); err != nil || len(entries) != 0 {
		t.Fatalf("mismatched volume was touched: entries=%d err=%v", len(entries), err)
	}
}

func TestArchiveReusesVerifiedMove(t *testing.T) {
	rt, st, rec, arch := archiveTestRuntime(t, true, 7)
	seg := seedSegment(t, st, rec, "old.mp4", "old-body", time.Now().AddDate(0, 0, -30).UnixMilli())
	rel, err := filepath.Rel(rec, seg.Path)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(arch, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("old-body"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := rt.ArchiveNow(t.Context())
	if err != nil || rep.Present != 1 || rep.Copied != 0 || rep.Bytes != 0 || rep.Moved != 1 || rep.Failed != 0 {
		t.Fatalf("reused copy move: %+v, %v", rep, err)
	}
	if _, err := os.Stat(seg.Path); !os.IsNotExist(err) {
		t.Fatalf("expected original to be retired: %v", err)
	}
	if got, err := st.GetSegment(t.Context(), seg.ID); err != nil || got.Path != dest {
		t.Fatalf("move did not repoint: %v", err)
	}
	if _, known, err := st.GetStorageIdentity(t.Context(), arch); err != nil || !known {
		t.Fatalf("archive volume identity not persisted: %v", err)
	}
	if rep, err := rt.ArchiveNow(t.Context()); err != nil || rep.Candidates != 0 {
		t.Fatalf("repeat pass: %+v, %v", rep, err)
	}
}

func TestArchiveRefusesMissingOrReplacedRoot(t *testing.T) {
	rt, st, rec, arch := archiveTestRuntime(t, true, 7)
	seg := seedSegment(t, st, rec, "old.mp4", "old-body", time.Now().AddDate(0, 0, -30).UnixMilli())
	v, err := rt.archiveVolume(t.Context(), arch, true)
	if err != nil {
		t.Fatal(err)
	}
	defer v.root.Close()
	if err := os.Rename(arch, arch+"-old"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ArchiveNow(t.Context()); err == nil {
		t.Fatal("recreated missing mount point")
	}
	if err := os.Mkdir(arch, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.archiveSegment(t.Context(), seg, rec, v, true); err == nil {
		t.Fatal("accepted a replaced root during a pass")
	}
	assertArchiveSourceUnchanged(t, st, seg)
}

func TestArchiveRejectsAliasAndShortSource(t *testing.T) {
	for _, kind := range []string{"hardlink", "symlink", "short-source"} {
		t.Run(kind, func(t *testing.T) {
			rt, st, rec, arch := archiveTestRuntime(t, true, 7)
			seg := seedSegment(t, st, rec, "old.mp4", "old-body", time.Now().AddDate(0, 0, -30).UnixMilli())
			rel, err := filepath.Rel(rec, seg.Path)
			if err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(arch, rel)
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "hardlink":
				err = os.Link(seg.Path, dest)
			case "symlink":
				err = os.Symlink(seg.Path, dest)
			case "short-source":
				_, err = st.DB().Exec(`UPDATE segments SET bytes=bytes+1 WHERE id=?`, seg.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if rep, err := rt.ArchiveNow(t.Context()); err != nil || rep.Failed != 1 || rep.Moved != 0 {
				t.Fatalf("expected refusal: %+v err=%v", rep, err)
			}
			assertArchiveSourceUnchanged(t, st, seg)
		})
	}
}

func TestArchiveContentVerification(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 128*1024+1)
	verify := func(ctx context.Context, dest []byte) error {
		return compareArchiveContent(ctx, bytes.NewReader(body), bytes.NewReader(dest), int64(len(body)))
	}
	if err := verify(t.Context(), body); err != nil {
		t.Fatal(err)
	}
	if err := verify(t.Context(), body[:len(body)-2]); err == nil {
		t.Fatal("accepted a short read")
	}
	if err := verify(t.Context(), append(body, 'a')); err == nil {
		t.Fatal("accepted a growing file")
	}
	other := bytes.Clone(body)
	other[len(other)-1] = 'b'
	if err := verify(t.Context(), other); err == nil {
		t.Fatal("missed a difference in the last chunk")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := verify(ctx, body); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestArchivePublishDoesNotClobberLateDestination(t *testing.T) {
	root := t.TempDir()
	dir, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := dir.WriteFile("copy.tmp", []byte("incoming"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := dir.WriteFile("video.mp4", []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := publishArchiveTemp(dir, "copy.tmp", "video.mp4"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected no-replace conflict: %v", err)
	}
	if body, err := dir.ReadFile("video.mp4"); err != nil || string(body) != "existing" {
		t.Fatalf("late destination changed: %q, %v", body, err)
	}
}

func assertArchiveSourceUnchanged(t *testing.T, st *store.Store, seg store.Segment) {
	t.Helper()
	if body, err := os.ReadFile(seg.Path); err != nil || string(body) != "old-body" {
		if os.IsNotExist(err) {
			t.Error("original source was removed")
		} else {
			t.Errorf("original source changed: read %q, err=%v", body, err)
		}
	}
	var path string
	var archivedAt int64
	if err := st.DB().QueryRow(`SELECT path, archived_at FROM segments WHERE id = ?`, seg.ID).Scan(&path, &archivedAt); err != nil {
		t.Fatalf("read index: %v", err)
	}
	if path != seg.Path || archivedAt != 0 {
		t.Errorf("original index changed: path changed=%t archived=%t", path != seg.Path, archivedAt != 0)
	}
}

func TestArchiveRefusesWhenOff(t *testing.T) {
	rt, _, _, _ := archiveTestRuntime(t, false, 0)
	if _, err := rt.ArchiveNow(context.Background()); err == nil {
		t.Fatal("expected an error when archive_after_days is 0")
	}
	rt.cfg.Storage.ArchiveAfterDays = 7
	rt.cfg.Storage.ArchiveDir = ""
	if _, err := rt.ArchiveNow(context.Background()); err == nil {
		t.Fatal("expected an error when archive_dir is empty")
	}
}

func TestArchiveReviewExcludesReconcile(t *testing.T) {
	rt, st, rec, _ := archiveTestRuntime(t, true, 7)
	seg := seedSegment(t, st, rec, "old.mp4", "old-body", time.Now().AddDate(0, 0, -30).UnixMilli())
	unlock, err := rt.lockDisk()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := rt.ArchiveNow(t.Context()); !errors.Is(err, ErrStorageBusy) {
		t.Errorf("archive did not respect reconcile lock: %v", err)
	}
	assertArchiveSourceUnchanged(t, st, seg)
}

func TestArchiveReviewDurabilityOrder(t *testing.T) {
	for _, reuse := range []bool{false, true} {
		rt, st, rec, arch := archiveTestRuntime(t, true, 7)
		seg := seedSegment(t, st, rec, "old.mp4", "old-body", time.Now().AddDate(0, 0, -30).UnixMilli())
		seg, err := st.GetSegment(t.Context(), seg.ID)
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(rec, seg.Path)
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(arch, rel)
		if reuse {
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dest, []byte("old-body"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		v, err := rt.archiveVolume(t.Context(), arch, true)
		if err != nil {
			t.Fatal(err)
		}
		defer v.root.Close()
		paths := []string{dest, filepath.Dir(dest), filepath.Join(arch, "cam", "1"), filepath.Join(arch, "cam"), arch}
		// Fail each barrier in turn. Even the last parent must sync before CAS.
		for failAt := range len(paths) + 1 {
			calls := 0
			v.syncFile = func(f *os.File) error {
				t.Helper()
				info, err := f.Stat()
				if err != nil {
					t.Fatal(err)
				}
				want, err := os.Stat(paths[calls])
				if err != nil || !os.SameFile(info, want) {
					t.Fatalf("wrong sync order at %d: %v", calls, err)
				}
				assertArchiveSourceUnchanged(t, st, seg)
				calls++
				if calls-1 == failAt {
					return os.ErrPermission
				}
				return f.Sync()
			}
			_, err := rt.archiveSegment(t.Context(), seg, rec, v, true)
			if failAt < len(paths) {
				if !errors.Is(err, os.ErrPermission) || calls != failAt+1 {
					t.Fatalf("failed sync at %d calls=%d err=%v", failAt, calls, err)
				}
				assertArchiveSourceUnchanged(t, st, seg)
			} else if err != nil || calls != len(paths) {
				t.Fatalf("durable move calls=%d err=%v", calls, err)
			}
		}
	}
}
