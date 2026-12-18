package runtime

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kanjia/internal/store"
)

// TestRealMediaClipBackfillCutFromSegment exercises the real historical
// backfill path with a real ffmpeg: it cuts a clip out of a real H.264 segment
// through the generation-suffixed `.part.mp4` naming (KJ-R42-003), checks the
// output decodes, and checks the anchor/requested window metadata. Skipped
// when ffmpeg is not installed.
func TestRealMediaClipBackfillCutFromSegment(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	r := newTestRuntime(t)
	ctx := context.Background()
	r.cfg.Storage.EventClipEnabled = true
	r.cfg.Storage.EventClipPreSec = 5
	r.cfg.Storage.EventClipPostSec = 10

	segDir := filepath.Join(r.cfg.Storage.RecordingsDir, "cam_1")
	if err := os.MkdirAll(segDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	segPath := filepath.Join(segDir, "real.mp4")
	gen := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=30:duration=12",
		"-c:v", "libx264", "-g", "30", "-keyint_min", "30", "-pix_fmt", "yuv420p", segPath)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate segment: %v: %s", err, strings.TrimSpace(string(out)))
	}
	startMS := int64(1_760_000_000_000)
	if _, err := r.st.InsertSegment(ctx, store.Segment{
		LensID: "cam#1", Path: segPath, StartMS: startMS, EndMS: startMS + 12000,
		Closed: true, Codec: "h264", Width: 320, Height: 240, Bytes: 1,
	}); err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	ev := store.Event{
		LensID: "cam#1", Type: "motion", Level: 1,
		StartMS: startMS + 4000, EndMS: startMS + 6000,
		FirstSeenMS:         startMS + 5000,
		ClipRequestedFromMS: startMS + 2000,
		ClipRequestedToMS:   startMS + 11000,
	}
	id, err := r.st.InsertEvent(ctx, ev)
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}
	ev.ID = id
	segs, err := r.st.SegmentsBetween(ctx, ev.ClipRequestedFromMS, ev.ClipRequestedToMS)
	if err != nil || len(segs) == 0 {
		t.Fatalf("segments: %v len=%d", err, len(segs))
	}
	size, status, err := r.cutClipFromSegments(ctx, ev, segs)
	if err != nil {
		t.Fatalf("cutClipFromSegments: %v", err)
	}
	if size <= 0 || status != "ready" {
		t.Fatalf("size=%d status=%q", size, status)
	}
	got, err := r.st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if got.ClipPath == "" || got.ClipBytes != size {
		t.Fatalf("clip meta path=%q bytes=%d want=%d", got.ClipPath, got.ClipBytes, size)
	}
	if got.ClipStatus != "ready" || got.ClipSource != "segment" || got.ClipAnchorMS != ev.FirstSeenMS {
		t.Fatalf("clip meta = %+v", got)
	}
	if _, err := mp4LooksValid(got.ClipPath); err != nil {
		t.Fatalf("mp4 check: %v", err)
	}
	// Real decode: every packet/frame must be readable (not just a non-empty file).
	dec := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-i", got.ClipPath, "-f", "null", "-")
	if out, err := dec.CombinedOutput(); err != nil {
		t.Fatalf("decode clip: %v: %s", err, strings.TrimSpace(string(out)))
	}
	// No temp parts may be left behind next to the published clip.
	entries, _ := os.ReadDir(filepath.Dir(got.ClipPath))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".part") || strings.Contains(e.Name(), ".g") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}
}
