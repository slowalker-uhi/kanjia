//go:build linux

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestOpenSegmentReadRejectsNonRegular(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	st, err := Open(filepath.Join(root, "read.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	regular := filepath.Join(root, "regular.mp4")
	if err := os.WriteFile(regular, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "dir.mp4")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.mp4")
	if err := os.Symlink(regular, link); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(root, "fifo.mp4")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		path string
	}{
		{"directory", dir},
		{"symlink", link},
		{"fifo", fifo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, err := st.InsertSegment(ctx, Segment{
				LensID: "cam#1", Path: tc.path, StartMS: 1, EndMS: 2, Bytes: 1, Closed: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			seg, err := st.GetSegment(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			f, err := st.OpenSegmentRead(ctx, seg)
			if err == nil || f != nil {
				if f != nil {
					f.Close()
				}
				t.Fatalf("open %s accepted: err=%v file=%v", tc.name, err, f)
			}
			if errors.Is(err, ErrArchiveRecoveryPending) {
				t.Fatalf("non-regular %s reported as pending: %v", tc.name, err)
			}
		})
	}
}
