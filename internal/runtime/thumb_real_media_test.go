package runtime

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kanjia/internal/store"
)

// TestRealMediaThumbRepairBackfillFromRawSegment exercises the on-demand
// single-event snapshot repair with a real ffmpeg and a real recorded segment
// (KJ-R52): the event's own start frame is read from the raw recording, the
// published JPEG decodes with the source dimensions, the pixel colour proves
// the frame at the event start (not the segment head) was read, and a second
// request on the now-ready event is answered idempotently without a new task.
// Skipped when ffmpeg is not installed.
func TestRealMediaThumbRepairBackfillFromRawSegment(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	r := newTestRuntime(t)
	ctx := context.Background()
	r.thumbs = newThumbManager(r)
	defer r.thumbs.close()

	segDir := filepath.Join(r.cfg.Storage.RecordingsDir, "cam_1")
	if err := os.MkdirAll(segDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	segPath := filepath.Join(segDir, "raw.mp4")
	// Blue for 0..5s, red for 5..6s, blue afterwards. One keyframe per second
	// so the frame at the event start can be decoded precisely.
	gen := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=blue:s=320x240:r=15:d=12",
		"-vf", "drawbox=x=0:y=0:w=iw:h=ih:color=red:t=fill:enable='between(t,5,6)'",
		"-c:v", "libx264", "-g", "15", "-keyint_min", "15", "-pix_fmt", "yuv420p", segPath)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate segment: %v: %s", err, strings.TrimSpace(string(out)))
	}
	startMS := time.Now().Add(-2 * time.Minute).UnixMilli()
	if _, err := r.st.InsertSegment(ctx, store.Segment{
		LensID: "cam#1", Path: segPath, StartMS: startMS, EndMS: startMS + 12000,
		Closed: true, Codec: "h264", Width: 320, Height: 240, Bytes: 1,
	}); err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	eventStart := startMS + 5500
	id, err := r.st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", Level: 1,
		StartMS: eventStart, EndMS: eventStart + 500, Detections: "[]",
		ThumbState: ThumbUnavailable, ThumbError: ThumbErrFileMissing, ThumbAttempt: 1,
	})
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}

	res, err := r.RequestThumbRepair(ctx, id)
	if err != nil || !res.Accepted || res.ThumbState != ThumbPending {
		t.Fatalf("request repair = %+v, %v; want accepted pending", res, err)
	}

	deadline := time.Now().Add(20 * time.Second)
	var ev store.Event
	for {
		ev, err = r.st.GetEvent(ctx, id)
		if err != nil {
			t.Fatalf("get event: %v", err)
		}
		if ev.ThumbState != ThumbPending || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if ev.ThumbState != ThumbReady {
		t.Fatalf("thumb state = %q (%s), want ready", ev.ThumbState, ev.ThumbError)
	}
	// Frame time is the decoded PTS of the selected frame near the anchor:
	// at 15 fps the frame inside the red window may sit up to one interval
	// before/after the requested anchor (KJ-R53).
	if ev.ThumbError != "" || ev.ThumbSource != "raw_segment" || ev.ThumbFrameMS < eventStart-120 || ev.ThumbFrameMS > eventStart+120 {
		t.Fatalf("thumb meta = state:%q err:%q source:%q frame:%d want within ±120ms of %d",
			ev.ThumbState, ev.ThumbError, ev.ThumbSource, ev.ThumbFrameMS, eventStart)
	}
	if !strings.HasPrefix(ev.ThumbPath, r.cfg.ThumbsDir()) {
		t.Fatalf("thumb path %q not under %q", ev.ThumbPath, r.cfg.ThumbsDir())
	}
	data, err := os.ReadFile(ev.ThumbPath)
	if err != nil {
		t.Fatalf("read thumb: %v", err)
	}
	if len(data) < 3 || data[0] != 0xFF || data[1] != 0xD8 || data[2] != 0xFF {
		t.Fatalf("published file is not a JPEG: % x", data[:min(3, len(data))])
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode published jpeg: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 320 || b.Dy() != 240 {
		t.Fatalf("jpeg dims = %dx%d, want 320x240", b.Dx(), b.Dy())
	}
	// Sample the centre: the frame at +5.5s is inside the red window. This
	// proves the repair read the event's own start frame, not the segment head.
	rr, gg, bb, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	if rr>>8 < 120 || rr <= gg*2 || rr <= bb*2 {
		t.Fatalf("centre pixel = rgb(%d,%d,%d), want red at event start", rr>>8, gg>>8, bb>>8)
	}
	attemptAfterReady := ev.ThumbAttempt
	res2, err := r.RequestThumbRepair(ctx, id)
	if err != nil || res2.Accepted || res2.Reason != "already_ready" {
		t.Fatalf("repeat request = %+v, %v; want already_ready", res2, err)
	}
	ev2, _ := r.st.GetEvent(ctx, id)
	if ev2.ThumbState != ThumbReady || ev2.ThumbPath != ev.ThumbPath || ev2.ThumbAttempt != attemptAfterReady {
		t.Fatalf("ready row rewritten by repeat request: %+v", ev2)
	}
}
