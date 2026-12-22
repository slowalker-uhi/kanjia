package mediaverify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/covinput"
	"kanjia/internal/store"
)

// Real-media LAB test for KJ-R57-001: generates a small synthetic H.264+AAC
// recording, runs the actual ffprobe/ffmpeg verification path against it and
// checks that every planned sample point inside the policy window decodes and
// is reported honestly as estimated media time. Skipped when ffmpeg/ffprobe are
// not installed (CI installs ffmpeg in the test job).
func TestMediaCheckRealMediaPassed(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	root := t.TempDir()
	segPath := filepath.Join(root, "lab.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x180:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "6", "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-g", "25", "-keyint_min", "25", "-c:a", "aac", "-shortest", segPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate: %v: %s", err, out)
	}
	base := time.Now().Add(-2 * time.Minute).UnixMilli()
	seg := store.Segment{ID: 1, LensID: "lab#1", Path: segPath,
		StartMS: base, EndMS: base + 6000, Closed: true, Bytes: 1}
	ev := store.Event{ID: 7, LensID: "lab#1", Type: "person",
		StartMS: base + 1000, EndMS: base + 5000,
		FirstSeenMS: base + 2000, ConfirmMS: base + 2500, LastConfirmMS: base + 4000,
		PolicyPreMS: 1000, PolicyPostMS: 1000, PolicyMode: "ai_targets", PolicyRev: 1,
		AnchorQuality: "estimated", AnchorSource: "decode_output_clock"}
	v := New(Options{
		FFmpeg: "ffmpeg", FFprobe: "ffprobe", Roots: []string{root},
		Segments: func(ctx context.Context, fromMS, toMS int64) ([]store.Segment, error) {
			return []store.Segment{seg}, nil
		},
		Open: func() map[string]covinput.OpenStat { return map[string]covinput.OpenStat{} },
	})
	check, err := v.Verify(context.Background(), "lab-user", ev, "fp-lab")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if check.Scope != "policy" {
		t.Fatalf("scope = %q, want policy", check.Scope)
	}
	if check.State != StatePassed {
		t.Fatalf("state = %q reason=%q samples=%+v", check.State, check.ReasonCode, check.Samples)
	}
	if check.PlanCount == 0 || check.Decoded != check.PlanCount || check.Failed != 0 {
		t.Fatalf("plan=%d decoded=%d failed=%d", check.PlanCount, check.Decoded, check.Failed)
	}
	for _, s := range check.Samples {
		if s.Result != "decoded" {
			t.Fatalf("sample %s not decoded: %+v", s.Role, s)
		}
		if s.Mapping != "estimated" {
			t.Fatalf("sample %s mapping = %q, want estimated", s.Role, s.Mapping)
		}
		if s.MediaTimeMS < base || s.MediaTimeMS > base+6000 {
			t.Fatalf("sample %s media time %d outside segment", s.Role, s.MediaTimeMS)
		}
	}
	// Cached result is returned without re-running ffmpeg for the same fingerprint.
	again, err := v.Verify(context.Background(), "other-user", ev, "fp-lab")
	if err != nil {
		t.Fatalf("cached Verify: %v", err)
	}
	if again.State != StatePassed || again.CheckedAtMS != check.CheckedAtMS {
		t.Fatalf("cache mismatch: %+v vs %+v", again, check)
	}
	// A different fingerprint on the same event must be treated as stale until re-verified.
	if c := v.Get(ev.ID, "fp-changed"); c != nil && c.State != StateStale {
		t.Fatalf("changed fingerprint should be stale, got %+v", c)
	}
	// Missing file → not passed, honest unavailable/unknown.
	if err := os.Remove(segPath); err != nil {
		t.Fatal(err)
	}
	v2 := New(Options{
		FFmpeg: "ffmpeg", FFprobe: "ffprobe", Roots: []string{root},
		Segments: func(ctx context.Context, fromMS, toMS int64) ([]store.Segment, error) {
			return []store.Segment{seg}, nil
		},
		Open: func() map[string]covinput.OpenStat { return map[string]covinput.OpenStat{} },
	})
	miss, err := v2.Verify(context.Background(), "lab-user-2", ev, "fp-lab2")
	if err != nil {
		t.Fatalf("missing-file Verify: %v", err)
	}
	if miss.State == StatePassed {
		t.Fatalf("missing file must not pass: %+v", miss)
	}
}
