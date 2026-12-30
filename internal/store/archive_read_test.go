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
	changed.Path += ".other"
	if f, err := st.OpenSegmentRead(ctx, changed); !errors.Is(err, ErrSegmentIdentityChanged) || f != nil {
		t.Fatalf("open mismatched identity = %v, file=%v", err, f)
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
