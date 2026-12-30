package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveReviewPendingSync(t *testing.T) {
	for _, failure := range []string{"restore-sync", "unlink-sync", "cancel-after-unlink", "changed-target", "offline-after-unlink"} {
		t.Run(failure, func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			db := filepath.Join(root, "pending.db")
			open := func() *Store {
				st, err := Open(db)
				if err != nil {
					t.Fatal(err)
				}
				st.SetSegmentRoots([]string{root})
				return st
			}
			st := open()
			defer func() { st.Close() }()
			src, dst := filepath.Join(root, "segment.mp4"), filepath.Join(root, "archive.mp4")
			for _, p := range []string{src, dst} {
				if err := os.WriteFile(p, []byte("original"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			id, err := st.InsertSegment(ctx, Segment{LensID: "cam#1", Path: src, StartMS: 1, EndMS: 2, Bytes: 8, Closed: true})
			if err != nil {
				t.Fatal(err)
			}
			seg, err := st.GetSegment(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			moveCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			verify := func(staged bool) error {
				if staged && failure == "restore-sync" {
					if err := os.Rename(dst, dst+".offline"); err != nil {
						t.Fatal(err)
					}
					return os.ErrNotExist
				}
				return nil
			}
			syncFailure := errors.New("injected directory sync failure")
			wantErr := syncFailure
			err = st.commitSegmentArchive(moveCtx, seg, dst, 987, true, verify, func(parent *os.Root) error {
				if failure == "cancel-after-unlink" {
					wantErr = context.Canceled
					cancel()
					return syncArchiveParent(parent)
				}
				if failure == "offline-after-unlink" {
					if err := os.Rename(dst, dst+".offline"); err != nil {
						t.Fatal(err)
					}
					wantErr = os.ErrNotExist
					return syncArchiveParent(parent)
				}
				return syncFailure
			})
			if !errors.Is(err, wantErr) {
				t.Fatalf("missing cleanup failure: %v", err)
			}
			if failure == "restore-sync" && !errors.Is(err, os.ErrNotExist) {
				t.Fatal("lost original ENOENT")
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			st = open()
			if failure == "changed-target" {
				if err := os.Rename(dst, dst+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dst, []byte("stranger"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := st.DropMissingSegment(ctx, id, dst, false); !errors.Is(err, ErrSegmentJournaled) {
				t.Fatalf("drop bypassed recovery: %v", err)
			}
			if _, err := st.DeleteSegmentSafe(ctx, id); !errors.Is(err, ErrSegmentJournaled) {
				t.Fatalf("retention bypassed recovery: %v", err)
			}
			if _, err := st.DeleteSegment(ctx, id); !errors.Is(err, ErrSegmentJournaled) {
				t.Fatalf("index delete bypassed recovery: %v", err)
			}
			reserved, issues, err := st.RecoverArchiveMoves(ctx, false)
			if err != nil || !reserved[src] || !reserved[dst] {
				t.Fatalf("missing reservations: %v %v", reserved, err)
			}
			rows, err := st.pendingArchiveMoves(ctx)
			if failure == "offline-after-unlink" {
				if err != nil || len(rows) != 1 || len(issues) != 1 {
					t.Fatalf("lost offline target: pending=%d issues=%v err=%v", len(rows), issues, err)
				}
				if err := os.Rename(dst+".offline", dst); err != nil {
					t.Fatal(err)
				}
				if _, issues, err = st.RecoverArchiveMoves(ctx, false); err != nil {
					t.Fatal(err)
				}
				rows, err = st.pendingArchiveMoves(ctx)
			}
			if failure == "changed-target" {
				if err != nil || len(rows) != 1 || len(issues) != 1 {
					t.Fatalf("accepted replacement: pending=%d issues=%v err=%v", len(rows), issues, err)
				}
				return
			}
			if err != nil || len(rows) != 0 || len(issues) != 0 {
				t.Fatalf("unresolved journal: pending=%d issues=%v err=%v", len(rows), issues, err)
			}
			want := dst
			if failure == "restore-sync" {
				want = src
			}
			if got, err := st.GetSegment(ctx, id); err != nil || got.Path != want || got.CreatedAt != seg.CreatedAt {
				t.Fatalf("recovered wrong segment: %+v %v", got, err)
			}
		})
	}
}

func TestArchiveReviewCommit(t *testing.T) {
	for _, stage := range []string{"full-sync", "replace-source", "replace-target", "target-journal"} {
		t.Run(stage, func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			st, err := Open(filepath.Join(root, "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			st.SetSegmentRoots([]string{root})
			src, dest := filepath.Join(root, "original.mp4"), filepath.Join(root, "copy.mp4")
			for _, p := range []string{src, dest} {
				if err := os.WriteFile(p, []byte("segment"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			id, err := st.InsertSegment(ctx, Segment{Path: src, LensID: "cam#1", StartMS: 1, EndMS: 2, Bytes: 7, Closed: true})
			if err != nil {
				t.Fatal(err)
			}
			seg, err := st.GetSegment(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if stage == "full-sync" {
				_, err := st.exec(ctx, `CREATE TRIGGER require_archive_full BEFORE UPDATE OF path ON segments
					WHEN (SELECT synchronous FROM pragma_synchronous) < 2
					BEGIN SELECT RAISE(ABORT,'archive path update used NORMAL'); END`)
				if err != nil {
					t.Fatal(err)
				}
			}
			if stage == "target-journal" {
				journal := seg
				journal.Path = dest
				testJournalRow(t, st, journal, SegmentDeleteIntent)
			}
			checks := 0
			verify := func(bool) error {
				checks++
				if checks == 2 && (stage == "replace-source" || stage == "replace-target") {
					p := src
					if stage == "replace-target" {
						p = dest
					}
					if err := os.Rename(p, p+".original"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte("changed"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			}
			err = st.CommitSegmentArchive(ctx, seg, dest, 456, true, verify)
			if stage == "full-sync" {
				if err != nil {
					t.Fatalf("durable move: %v", err)
				}
				var mode int
				if err := st.wdb.QueryRow("PRAGMA synchronous").Scan(&mode); err != nil || mode != 1 {
					t.Fatalf("writer sync mode=%d, err=%v", mode, err)
				}
				return
			}
			if err == nil {
				t.Errorf("accepted %s after verification", stage)
			}
			if stage == "target-journal" && !errors.Is(err, ErrSegmentJournaled) {
				t.Errorf("expected a target journal rejection: %v", err)
			}
			want := "segment"
			if stage == "replace-source" {
				want = "changed"
			}
			if b, err := os.ReadFile(src); err != nil || string(b) != want {
				t.Errorf("source directory entry lost or overwritten after %s", stage)
			}
			row, err := st.GetSegment(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if stage == "replace-source" && row.Path != dest {
				t.Error("index points at unrelated replacement source")
			}
			if stage != "replace-source" && row.Path != src {
				t.Error("original index not preserved")
			}
		})
	}
}
