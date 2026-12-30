//go:build linux

package runtime

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"

	"kanjia/internal/store"
)

// Replace the public name after exec. Both FFmpeg entry points must still
// read the original file, including a later entry in a concat manifest.
func TestArchivePinnedInputs(t *testing.T) {
	for _, mode := range []string{"playback", "export"} {
		t.Run(mode, func(t *testing.T) {
			r, st, rec, _ := archiveTestRuntime(t, true, 7)
			r.cfg.Storage.CacheDir = t.TempDir()
			seedSegment(t, st, rec, "first.mp4", "first", 61000)
			seg := seedSegment(t, st, rec, "second.mp4", "original", 121000)
			t.Setenv("REPLACE_INPUT", seg.Path)
			r.cfg.FFmpeg = filepath.Join(t.TempDir(), "fake-ffmpeg")
			const script = `#!/bin/sh
set -eu
mv "$REPLACE_INPUT" "$REPLACE_INPUT.saved"
printf stranger > "$REPLACE_INPUT"
while [ "$1" != -i ]; do shift; done
case "$2" in
  *.txt) grep -o "'[^']*'" "$2" | tr -d "'" | while IFS= read -r p; do cat "$p"; done ;;
  *) cat "$2" ;;
esac
`
			if err := os.WriteFile(r.cfg.FFmpeg, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			var err error
			want := "original"
			if mode == "playback" {
				err = r.StreamPlayback(t.Context(), seg.ID, &out, PlayOptions{})
			} else {
				want = "firstoriginal"
				_, err = r.ExportMP4(t.Context(), seg.LensID, 1, seg.EndMS, &out)
			}
			if err != nil || out.String() != want {
				t.Fatalf("got %q, err=%v; want pinned original %q", out.String(), err, want)
			}
		})
	}
}

func archiveOpenFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

// A malformed journal row still blocks exactly its own ID/window before any
// FFmpeg process or output, while healthy segments and windows stay readable.
func TestArchivePendingRejectsRuntimeReads(t *testing.T) {
	ctx := t.Context()
	r, st, rec, _ := archiveTestRuntime(t, true, 7)
	r.cfg.Storage.CacheDir = t.TempDir()
	first := seedSegment(t, st, rec, "first.mp4", "first", 61000)
	second := seedSegment(t, st, rec, "second.mp4", "original", 121000)
	marker := filepath.Join(t.TempDir(), "ffmpeg-invoked")
	t.Setenv("MARKER", marker)
	r.cfg.FFmpeg = filepath.Join(t.TempDir(), "fake-ffmpeg")
	const script = "#!/bin/sh\nset -eu\ntouch \"$MARKER\"\nprintf ok\n"
	if err := os.WriteFile(r.cfg.FFmpeg, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := r.StreamPlayback(ctx, first.ID, &out, PlayOptions{}); err != nil || out.String() != "ok" {
		t.Fatalf("healthy playback: %q, %v", out.String(), err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("healthy playback did not invoke fake ffmpeg: %v", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "archive.move.v1."+strconv.FormatInt(second.ID, 10), "{broken"); err != nil {
		t.Fatal(err)
	}

	before := archiveOpenFDs(t)
	out.Reset()
	if err := r.StreamPlayback(ctx, second.ID, &out, PlayOptions{}); !errors.Is(err, store.ErrArchiveRecoveryPending) || out.Len() != 0 {
		t.Fatalf("pending playback: %q, %v", out.String(), err)
	}
	out.Reset()
	if _, err := r.ExportMP4(ctx, second.LensID, 1, second.EndMS, &out); !errors.Is(err, store.ErrArchiveRecoveryPending) || out.Len() != 0 {
		t.Fatalf("pending export: %q, %v", out.String(), err)
	}
	out.Reset()
	if _, err := r.ExportMP4(ctx, first.LensID, 1, second.EndMS, &out); !errors.Is(err, store.ErrArchiveRecoveryPending) || out.Len() != 0 {
		t.Fatalf("window with pending segment: %q, %v", out.String(), err)
	}
	if after := archiveOpenFDs(t); after != before {
		t.Fatalf("pending reads leaked descriptors: before=%d after=%d", before, after)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("ffmpeg was invoked for a pending segment: %v", err)
	}

	// Another ID and a window that excludes the pending segment stay readable.
	out.Reset()
	if err := r.StreamPlayback(ctx, first.ID, &out, PlayOptions{}); err != nil || out.String() != "ok" {
		t.Fatalf("unrelated playback: %q, %v", out.String(), err)
	}
	out.Reset()
	if _, err := r.ExportMP4(ctx, first.LensID, 1, first.EndMS, &out); err != nil || out.String() != "ok" {
		t.Fatalf("unrelated export window: %q, %v", out.String(), err)
	}
}

func TestExportFdBudget(t *testing.T) {
	if err := exportFdBudget(10, 0, 74); err != nil {
		t.Fatalf("exact budget rejected: %v", err)
	}
	if err := exportFdBudget(10, 1, 74); !errors.Is(err, unix.EMFILE) {
		t.Fatalf("over budget = %v, want EMFILE", err)
	}
	if err := exportFdBudget(0, 1<<30, 1<<20); !errors.Is(err, unix.EMFILE) {
		t.Fatalf("large segment count wrapped budget: %v", err)
	}
	for _, tc := range [][2]int{{-1, 0}, {0, -1}} {
		if err := exportFdBudget(tc[0], tc[1], 1024); !errors.Is(err, unix.EINVAL) {
			t.Fatalf("negative count %v = %v, want EINVAL", tc, err)
		}
	}
	if err := exportFileBudget(1 << 30); !errors.Is(err, unix.EMFILE) {
		t.Fatalf("live descriptor budget = %v, want EMFILE", err)
	}
}

// A completed archive move must not break playback/export rows captured before
// the move: the store follows the canonical row, and FFmpeg gets the archived
// original rather than a stale path or an identity error.
func TestArchiveCompletedMoveStaleReads(t *testing.T) {
	ctx := t.Context()
	r, st, rec, arch := archiveTestRuntime(t, true, 7)
	r.cfg.Storage.CacheDir = t.TempDir()
	seg := seedSegment(t, st, rec, "move.mp4", "original", 121000)
	old, err := st.GetSegment(ctx, seg.ID)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(arch, "cam", "1", "20261204", "move.mp4")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.CommitSegmentArchive(ctx, old, dest, 1234, true, func(bool) error { return nil }); err != nil {
		t.Fatalf("commit archive move: %v", err)
	}
	if cur, err := st.GetSegment(ctx, seg.ID); err != nil || cur.Path != dest {
		t.Fatalf("row after move = %+v, %v; want %s", cur, err, dest)
	}
	if _, err := os.Stat(old.Path); !os.IsNotExist(err) {
		t.Fatalf("old source still present: %v", err)
	}
	r.cfg.FFmpeg = filepath.Join(t.TempDir(), "fake-ffmpeg")
	const script = `#!/bin/sh
set -eu
while [ "$1" != "-i" ]; do shift; done
case "$2" in
  *.txt) grep -o "'[^']*'" "$2" | tr -d "'" | while IFS= read -r p; do cat "$p"; done ;;
  *) cat "$2" ;;
esac
`
	if err := os.WriteFile(r.cfg.FFmpeg, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := r.StreamPlayback(ctx, seg.ID, &out, PlayOptions{}); err != nil || out.String() != "original" {
		t.Fatalf("playback after archive: %q, %v", out.String(), err)
	}
	out.Reset()
	if _, err := r.ExportMP4(ctx, seg.LensID, 1, seg.EndMS, &out); err != nil || out.String() != "original" {
		t.Fatalf("export after archive: %q, %v", out.String(), err)
	}
	// The export pin path can still hold the pre-move row when commit finishes.
	var inputs []*os.File
	stale := []store.Segment{old}
	if err := r.pinExport(ctx, stale, &inputs); err != nil {
		t.Fatalf("pin stale export row after archive: %v", err)
	}
	defer func() {
		for _, f := range inputs {
			f.Close()
		}
	}()
	if len(inputs) != 1 || stale[0].Path != "/proc/self/fd/3" || stale[0].Path == old.Path {
		t.Fatalf("pinned input = %+v, inputs=%d", stale[0].Path, len(inputs))
	}
	data, err := io.ReadAll(inputs[0])
	if err != nil || string(data) != "original" {
		t.Fatalf("pinned input read = %q, %v", data, err)
	}
}
