package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/media"
)

func clipTestRecorder(t *testing.T, pre time.Duration) *Recorder {
	t.Helper()
	opt := Options{Root: t.TempDir(), ClipPre: pre, ClipMax: 12 << 20}
	opt.apply()
	r := NewRecorder(opt, "cam#1", "cam", "1")
	r.mode = ModeAITargets
	return r
}

func TestClipRingSnapshotKeepsPreRollWithoutMutatingRing(t *testing.T) {
	r := clipTestRecorder(t, 5*time.Second)
	base := int64(1_700_000_000_000_000)
	for i := 0; i < 12; i++ {
		pts := base + int64(i)*1_000_000
		if err := r.Write(keyframeWithParams(pts)); err != nil {
			t.Fatalf("write keyframe: %v", err)
		}
		if err := r.Write(interFrame(pts + 500_000)); err != nil {
			t.Fatalf("write inter: %v", err)
		}
	}
	anchor := base + 11_000_000
	video, _ := r.SnapshotClipRing(anchor)
	if len(video) == 0 {
		t.Fatal("snapshot returned no frames")
	}
	if !video[0].Keyframe {
		t.Fatal("snapshot must start on a keyframe")
	}
	if video[0].PTS > anchor-5_000_000 {
		t.Fatalf("pre-roll starts too late: first PTS %d, anchor %d", video[0].PTS, anchor)
	}
	if last := video[len(video)-1].PTS; last < anchor-1_000_000 {
		t.Fatalf("snapshot ends too early: %d", last)
	}
	again, _ := r.SnapshotClipRing(anchor)
	if len(again) != len(video) {
		t.Fatalf("snapshot mutated the ring: %d vs %d frames", len(again), len(video))
	}
}

func TestClipRingKeepsTargetRingIntact(t *testing.T) {
	r := clipTestRecorder(t, 5*time.Second)
	base := int64(1_700_000_000_000_000)
	for i := 0; i < 8; i++ {
		if err := r.Write(keyframeWithParams(base + int64(i)*1_000_000)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	// The AI target path snapshots the same frames through takeForTarget; the
	// clip ring must still hold its own copy afterwards.
	r.NoteTarget(time.UnixMicro(base+7_000_000), time.UnixMicro(base+2_000_000), "person")
	if err := r.Write(keyframeWithParams(base + 8_000_000)); err != nil {
		t.Fatalf("write after target: %v", err)
	}
	video, _ := r.SnapshotClipRing(base + 8_000_000)
	if len(video) == 0 {
		t.Fatal("clip ring was emptied by target recording")
	}
}

func TestWriteClipProducesPlayableMP4(t *testing.T) {
	base := int64(1_700_000_000_000_000)
	frames := []media.Frame{keyframeWithParams(base), interFrame(base + 500_000), interFrame(base + 1_000_000)}
	out := filepath.Join(t.TempDir(), "1.mp4")
	res, err := WriteClip(out, frames, nil, false)
	if err != nil {
		t.Fatalf("WriteClip: %v", err)
	}
	if res.Frames != 3 || res.Bytes <= 0 || res.DurationMS <= 0 {
		t.Fatalf("result = %+v", res)
	}
	if res.Codec != "h264" || res.Width == 0 || res.Height == 0 {
		t.Fatalf("codec/params not reported: %+v", res)
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() != res.Bytes {
		t.Fatalf("file = %v size %d, want %d", err, fi.Size(), res.Bytes)
	}
}

func TestWriteClipRejectsNonKeyframeStart(t *testing.T) {
	base := int64(1_700_000_000_000_000)
	frames := []media.Frame{interFrame(base), keyframeWithParams(base + 500_000)}
	out := filepath.Join(t.TempDir(), "bad.mp4")
	if _, err := WriteClip(out, frames, nil, false); err == nil {
		t.Fatal("a clip not starting on a keyframe must be rejected")
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("rejected clip left a file behind")
	}
}
