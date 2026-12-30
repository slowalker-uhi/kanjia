package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestArchiveReadChecksExactSegment(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	st, err := Open(filepath.Join(root, "read.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rec := filepath.Join(root, "recordings")
	if err := os.MkdirAll(rec, 0o755); err != nil {
		t.Fatal(err)
	}
	insert := func(lens, name, body string, start, end int64) Segment {
		t.Helper()
		path := filepath.Join(rec, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		id, err := st.InsertSegment(ctx, Segment{
			LensID: lens, Path: path, StartMS: start, EndMS: end,
			Bytes: int64(len(body)), Codec: "h265", Closed: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		seg, err := st.GetSegment(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return seg
	}
	first := insert("cam#1", "first.mp4", "first-body", 1000, 2000)
	second := insert("cam#1", "second.mp4", "second-body", 3000, 4000)
	otherLens := insert("cam#2", "other.mp4", "other-body", 1000, 2000)

	// An unreadable payload still reserves exactly its own segment ID; it must
	// not force parsing every journal row or block unrelated media.
	if err := st.SetSetting(ctx, archiveMovePrefix+strconv.FormatInt(second.ID, 10), "{broken"); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckSegmentRead(ctx, second.ID); !errors.Is(err, ErrArchiveRecoveryPending) {
		t.Fatalf("pending segment check = %v, want ErrArchiveRecoveryPending", err)
	}
	for _, id := range []int64{first.ID, otherLens.ID} {
		if err := st.CheckSegmentRead(ctx, id); err != nil {
			t.Fatalf("unrelated segment %d blocked: %v", id, err)
		}
	}
	if err := st.CheckExportWindow(ctx, "cam#1", 3000, 4000); !errors.Is(err, ErrArchiveRecoveryPending) {
		t.Fatalf("window containing pending segment = %v", err)
	}
	if err := st.CheckExportWindow(ctx, "cam#1", 1000, 4000); !errors.Is(err, ErrArchiveRecoveryPending) {
		t.Fatalf("wide window containing pending segment = %v", err)
	}
	if err := st.CheckExportWindow(ctx, "", 3000, 4000); !errors.Is(err, ErrArchiveRecoveryPending) {
		t.Fatalf("all-lens window containing pending segment = %v", err)
	}
	for _, tc := range []struct {
		lens     string
		from, to int64
	}{
		{"cam#1", 1000, 2000},
		{"cam#1", 1000, 3000},
		{"cam#2", 0, 0},
		{"", 1000, 2000},
	} {
		if err := st.CheckExportWindow(ctx, tc.lens, tc.from, tc.to); err != nil {
			t.Fatalf("window %+v blocked by unrelated pending segment: %v", tc, err)
		}
	}

	for _, seg := range []Segment{first, otherLens} {
		f, err := st.OpenSegmentRead(ctx, seg)
		if err != nil {
			t.Fatalf("open healthy segment %d: %v", seg.ID, err)
		}
		body, err := io.ReadAll(f)
		f.Close()
		if err != nil || string(body) == "" {
			t.Fatalf("read healthy segment %d: %q, %v", seg.ID, body, err)
		}
	}
	if f, err := st.OpenSegmentRead(ctx, second); !errors.Is(err, ErrArchiveRecoveryPending) || f != nil {
		t.Fatalf("open pending segment = %v, file=%v", err, f)
	}
	changed := first
	changed.LensID += ".other"
	if f, err := st.OpenSegmentRead(ctx, changed); !errors.Is(err, ErrSegmentIdentityChanged) || f != nil {
		t.Fatalf("open mismatched identity = %v, file=%v", err, f)
	}
	stalePath := first
	stalePath.Path += ".other"
	if f, err := st.OpenSegmentRead(ctx, stalePath); err != nil {
		t.Fatalf("stale path with same identity must use canonical row: %v", err)
	} else {
		f.Close()
	}
	missing := Segment{LensID: "cam#3", Path: filepath.Join(rec, "missing.mp4"), StartMS: 1, EndMS: 2, Bytes: 1, Closed: true}
	id, err := st.InsertSegment(ctx, missing)
	if err != nil {
		t.Fatal(err)
	}
	missing, err = st.GetSegment(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if f, err := st.OpenSegmentRead(ctx, missing); !errors.Is(err, os.ErrNotExist) || f != nil {
		t.Fatalf("open missing segment = %v, file=%v", err, f)
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckSegmentRead(ctx, first.ID); err == nil || errors.Is(err, ErrArchiveRecoveryPending) {
		t.Fatalf("closed store read check = %v, want non-pending error", err)
	}
	if f, err := st.OpenSegmentRead(ctx, first); err == nil || f != nil {
		t.Fatalf("closed store open = %v, file=%v", err, f)
	}
}

// A read/export that captured the pre-archive row must follow the completed
// move to the canonical archived path instead of failing as an identity change.
func TestOpenSegmentReadAllowsCompletedArchiveMove(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	st, err := Open(filepath.Join(root, "read.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rec := filepath.Join(root, "recordings")
	arch := filepath.Join(root, "archive")
	for _, dir := range []string{rec, arch} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(rec, "move.mp4")
	const body = "archived-original"
	if err := os.WriteFile(src, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := st.InsertSegment(ctx, Segment{
		LensID: "cam#1", Path: src, StartMS: 1000, EndMS: 2000,
		Bytes: int64(len(body)), Codec: "h265", Closed: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	old, err := st.GetSegment(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(arch, "move.mp4")
	if err := os.WriteFile(dest, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.CommitSegmentArchive(ctx, old, dest, 1234, true, func(bool) error { return nil }); err != nil {
		t.Fatalf("commit archive move: %v", err)
	}
	current, err := st.GetSegment(ctx, id)
	if err != nil || current.Path != dest {
		t.Fatalf("row after archive = %+v, %v; want %s", current, err, dest)
	}
	if _, pending, err := st.Setting(ctx, archiveMovePrefix+strconv.FormatInt(id, 10)); err != nil || pending {
		t.Fatalf("journal after archive: pending=%v err=%v", pending, err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("source still present after move: %v", err)
	}
	readAll := func(label string, expected Segment) {
		t.Helper()
		f, err := st.OpenSegmentRead(ctx, expected)
		if err != nil {
			t.Fatalf("%s: open = %v", label, err)
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil || string(data) != body {
			t.Fatalf("%s: read = %q, %v; want %q", label, data, err, body)
		}
	}
	// The exact pre-archive snapshot succeeds and reads the verified target.
	readAll("stale snapshot", old)
	// A stale path is not authoritative: even if it names another readable
	// file, the canonical archived row decides what is served.
	stranger := filepath.Join(root, "stranger.mp4")
	if err := os.WriteFile(stranger, []byte("stranger"), 0o600); err != nil {
		t.Fatal(err)
	}
	stalePath := old
	stalePath.Path = stranger
	readAll("stale path", stalePath)
	// A real immutable-identity mismatch is still refused.
	for _, mutate := range []func(*Segment){
		func(s *Segment) { s.LensID = "cam#2" },
		func(s *Segment) { s.StartMS++ },
		func(s *Segment) { s.CreatedAt++ },
	} {
		bad := old
		mutate(&bad)
		if f, err := st.OpenSegmentRead(ctx, bad); !errors.Is(err, ErrSegmentIdentityChanged) || f != nil {
			t.Fatalf("mismatched identity %+v: err=%v file=%v", bad, err, f)
		}
	}
	// An unresolved journal still wins over a stale snapshot.
	key := archiveMovePrefix + strconv.FormatInt(id, 10)
	if err := st.SetSetting(ctx, key, "{broken"); err != nil {
		t.Fatal(err)
	}
	if f, err := st.OpenSegmentRead(ctx, old); !errors.Is(err, ErrArchiveRecoveryPending) || f != nil {
		t.Fatalf("pending archived segment: err=%v file=%v", err, f)
	}
	if _, err := st.ExecWrite(ctx, "DELETE FROM settings WHERE key = ?", key); err != nil {
		t.Fatal(err)
	}
	// A concurrent delete that wins the gate leaves no row to open.
	if _, err := st.DeleteSegment(ctx, id); err != nil {
		t.Fatal(err)
	}
	if f, err := st.OpenSegmentRead(ctx, old); !errors.Is(err, ErrNotFound) || f != nil {
		t.Fatalf("deleted segment: err=%v file=%v", err, f)
	}
}
