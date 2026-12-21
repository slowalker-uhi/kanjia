package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/store"
)

func pollThumbTerminal(t *testing.T, r *Runtime, id int64, timeout time.Duration) store.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var ev store.Event
	for {
		var err error
		ev, err = r.st.GetEvent(context.Background(), id)
		if err != nil {
			t.Fatalf("get event %d: %v", id, err)
		}
		if ev.ThumbState != ThumbPending {
			return ev
		}
		if time.Now().After(deadline) {
			t.Fatalf("event %d still pending after %s (error=%q attempt=%d)", id, timeout, ev.ThumbError, ev.ThumbAttempt)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func thumbDecode(t *testing.T, path string) (int, int, uint32, uint32, uint32) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read thumb: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode thumb: %v", err)
	}
	b := img.Bounds()
	rr, gg, bb, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	return b.Dx(), b.Dy(), rr >> 8, gg >> 8, bb >> 8
}

// TestRealMediaThumbRepairClipSources covers KJ-R53 with a real ffmpeg clip:
// a trustworthy completed clip anchor is recovered at the real decoded PTS
// (red window at 5-6s), a legacy clip without time metadata refuses the
// default anchor mode and only succeeds via explicit representative mode
// (frame_ms 0, non-trigger-time), a persisted-ready row with a missing file
// is repaired through CAS, and a healthy ready row is never rewritten.
func TestRealMediaThumbRepairClipSources(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	r := newTestRuntime(t)
	ctx := context.Background()
	r.thumbs = newThumbManager(r)
	defer r.thumbs.close()

	clipDir := filepath.Join(r.cfg.ClipsDir(), "cam")
	if err := os.MkdirAll(clipDir, 0o755); err != nil {
		t.Fatalf("mkdir clips: %v", err)
	}
	clipPath := filepath.Join(clipDir, "clip.mp4")
	gen := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=blue:s=320x240:r=15:d=12",
		"-vf", "drawbox=x=0:y=0:w=iw:h=ih:color=red:t=fill:enable='between(t,5,6)'",
		"-c:v", "libx264", "-g", "15", "-keyint_min", "15", "-pix_fmt", "yuv420p", clipPath)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate clip: %v: %s", err, string(out))
	}
	clipHash := func() [32]byte {
		b, err := os.ReadFile(clipPath)
		if err != nil {
			t.Fatalf("read clip: %v", err)
		}
		return sha256.Sum256(b)
	}
	beforeHash := clipHash()

	base := time.Now().Add(-10 * time.Minute).UnixMilli()
	anchor := base + 5500

	// A: trustworthy completed clip (metadata complete & consistent) -> clip_anchor.
	idA, err := r.st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "person", Level: 1,
		StartMS: anchor, EndMS: anchor + 500, FirstSeenMS: anchor, Detections: "[]",
		ThumbState: ThumbUnavailable, ThumbError: ThumbErrSourceExpired, ThumbAttempt: 1,
	})
	if err != nil {
		t.Fatalf("insert A: %v", err)
	}
	if err := r.st.UpdateEventClipMeta(ctx, idA, clipPath, store.EventClipMeta{
		Status: "ready", ActualFromMS: base, ActualToMS: base + 12000,
		AnchorMS: anchor, DurationMS: 12000, Codec: "h264", Width: 320, Height: 240,
		Bytes: 1, Source: "live_ring",
	}); err != nil {
		t.Fatalf("clip meta A: %v", err)
	}
	res, err := r.RequestThumbRepairMode(ctx, idA, "anchor")
	if err != nil || !res.Accepted || res.ThumbState != ThumbPending {
		t.Fatalf("A request = %+v, %v; want accepted pending", res, err)
	}
	evA := pollThumbTerminal(t, r, idA, 20*time.Second)
	if evA.ThumbState != ThumbReady || evA.ThumbSource != "clip_anchor" {
		t.Fatalf("A thumb = state:%q err:%q source:%q; want ready clip_anchor", evA.ThumbState, evA.ThumbError, evA.ThumbSource)
	}
	if evA.ThumbFrameMS < anchor-120 || evA.ThumbFrameMS > anchor+120 {
		t.Fatalf("A frame_ms = %d, want within ±120ms of anchor %d (decoded PTS)", evA.ThumbFrameMS, anchor)
	}
	if evA.ThumbSourceOffsetMS < 5300 || evA.ThumbSourceOffsetMS > 5700 {
		t.Fatalf("A source offset = %d, want ~5500ms", evA.ThumbSourceOffsetMS)
	}
	if evA.ThumbVerifyEngine != "go" {
		t.Fatalf("A verify engine = %q, want go", evA.ThumbVerifyEngine)
	}
	w, h, rr, gg, bb := thumbDecode(t, evA.ThumbPath)
	if w != 320 || h != 240 {
		t.Fatalf("A jpeg dims = %dx%d, want 320x240", w, h)
	}
	if rr < 120 || rr <= gg*2 || rr <= bb*2 {
		t.Fatalf("A centre pixel = rgb(%d,%d,%d), want red at clip anchor", rr, gg, bb)
	}

	// B: legacy clip (no trustworthy time metadata) -> default anchor mode refuses,
	// explicit representative mode produces a representative cover.
	idB, err := r.st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", Level: 1,
		StartMS: base + 2000, EndMS: base + 2500, Detections: "[]",
		ThumbState: ThumbUnavailable, ThumbError: ThumbErrSourceExpired, ThumbAttempt: 1,
	})
	if err != nil {
		t.Fatalf("insert B: %v", err)
	}
	// Legacy clip row: playable path, but no trustworthy time metadata.
	if err := r.st.UpdateEventClip(ctx, idB, clipPath); err != nil {
		t.Fatalf("clip path B: %v", err)
	}
	if err := r.st.SetEventClipStatus(ctx, idB, "ready", ""); err != nil {
		t.Fatalf("clip status B: %v", err)
	}
	resB, err := r.RequestThumbRepairMode(ctx, idB, "anchor")
	if err != nil {
		t.Fatalf("B anchor request err: %v", err)
	}
	if resB.Accepted || resB.Reason != ThumbErrRepresentativeRequired {
		t.Fatalf("B anchor request = %+v; want refused representative_required", resB)
	}
	evB0, _ := r.st.GetEvent(ctx, idB)
	if evB0.ThumbState != ThumbUnavailable {
		t.Fatalf("B state changed by refused request: %q", evB0.ThumbState)
	}
	resBR, err := r.RequestThumbRepairMode(ctx, idB, "representative")
	if err != nil || !resBR.Accepted {
		t.Fatalf("B representative request = %+v, %v; want accepted", resBR, err)
	}
	evB := pollThumbTerminal(t, r, idB, 20*time.Second)
	if evB.ThumbState != ThumbReady || evB.ThumbSource != "event_clip_representative" {
		t.Fatalf("B thumb = state:%q err:%q source:%q; want ready event_clip_representative", evB.ThumbState, evB.ThumbError, evB.ThumbSource)
	}
	if evB.ThumbFrameMS != 0 {
		t.Fatalf("B frame_ms = %d, want 0 (no absolute trigger-time claim)", evB.ThumbFrameMS)
	}
	if evB.ThumbSourceOffsetMS <= 0 {
		t.Fatalf("B source offset = %d, want recorded media offset", evB.ThumbSourceOffsetMS)
	}
	wb, hb, _, _, _ := thumbDecode(t, evB.ThumbPath)
	if wb != 320 || hb != 240 {
		t.Fatalf("B jpeg dims = %dx%d, want 320x240", wb, hb)
	}

	// C: persisted ready but file missing + raw segment covering anchor -> CAS backfill.
	rawDir := filepath.Join(r.cfg.Storage.RecordingsDir, "cam")
	if err := os.MkdirAll(rawDir, 0o755); err != nil {
		t.Fatalf("mkdir raw: %v", err)
	}
	rawPath := filepath.Join(rawDir, "raw.mp4")
	if rawBytes, err := os.ReadFile(clipPath); err != nil {
		t.Fatalf("read clip for raw: %v", err)
	} else if err := os.WriteFile(rawPath, rawBytes, 0o644); err != nil {
		t.Fatalf("write raw: %v", err)
	}
	rawStart := base
	if _, err := r.st.InsertSegment(ctx, store.Segment{
		LensID: "cam#1", Path: rawPath, StartMS: rawStart, EndMS: rawStart + 12000,
		Closed: true, Codec: "h264", Width: 320, Height: 240, Bytes: 4,
	}); err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	missingPath := filepath.Join(r.cfg.ThumbsDir(), "cam", "gone.jpg")
	idC, err := r.st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", Level: 1,
		StartMS: anchor, EndMS: anchor + 500, Detections: "[]",
		ThumbState: ThumbReady, ThumbPath: missingPath, ThumbAttempt: 5,
	})
	if err != nil {
		t.Fatalf("insert C: %v", err)
	}
	resC, err := r.RequestThumbRepairMode(ctx, idC, "anchor")
	if err != nil || !resC.Accepted {
		t.Fatalf("C request = %+v, %v; want accepted (persisted ready but invalid file)", resC, err)
	}
	evC := pollThumbTerminal(t, r, idC, 20*time.Second)
	if evC.ThumbState != ThumbReady || evC.ThumbPath == missingPath || evC.ThumbAttempt != 6 {
		t.Fatalf("C thumb = state:%q path:%q attempt:%d; want repaired ready attempt 6", evC.ThumbState, evC.ThumbPath, evC.ThumbAttempt)
	}

	// D: healthy ready row with a decodable file -> already_ready, never rewritten.
	idD, err := r.st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", Level: 1,
		StartMS: anchor, EndMS: anchor + 500, Detections: "[]",
		ThumbState: ThumbReady, ThumbPath: evA.ThumbPath, ThumbAttempt: 4,
	})
	if err != nil {
		t.Fatalf("insert D: %v", err)
	}
	resD, err := r.RequestThumbRepairMode(ctx, idD, "anchor")
	if err != nil || resD.Accepted || resD.Reason != "already_ready" {
		t.Fatalf("D request = %+v, %v; want already_ready", resD, err)
	}
	evD, _ := r.st.GetEvent(ctx, idD)
	if evD.ThumbState != ThumbReady || evD.ThumbPath != evA.ThumbPath || evD.ThumbAttempt != 4 {
		t.Fatalf("D healthy ready row was modified: %+v", evD)
	}

	if after := clipHash(); after != beforeHash {
		t.Fatalf("clip file was modified by snapshot repair")
	}
}
