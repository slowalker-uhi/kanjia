package thumbverify

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "thumbverify", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func TestDecodeGoSharedFixtures(t *testing.T) {
	cases := []struct {
		name   string
		ok     bool
		reason string
		w, h   int
	}{
		{"valid_640x360.jpg", true, "", 640, 360},
		{"valid_large_1600x1200.jpg", true, "", 1600, 1200},
		{"header_only.jpg", false, ReasonJPEGDecodeFailed, 0, 0},
		{"truncated.jpg", false, ReasonJPEGDecodeFailed, 0, 0},
		{"garbage.bin", false, ReasonJPEGDecodeFailed, 0, 0},
		{"oversize_dims_5000x64.jpg", false, ReasonInvalidDimensions, 0, 0},
		{"pixel_bomb_4096x4096.jpg", false, ReasonTooLarge, 0, 0},
	}
	for _, tc := range cases {
		res := DecodeGo(fixture(t, tc.name))
		if res.OK != tc.ok || res.Reason != tc.reason || res.Width != tc.w || res.Height != tc.h {
			t.Errorf("%s: got %+v, want ok=%v reason=%q %dx%d", tc.name, res, tc.ok, tc.reason, tc.w, tc.h)
		}
	}
}

func TestDecodeGoEmptyAndOversize(t *testing.T) {
	if res := DecodeGo(nil); res.OK || res.Reason != ReasonEmptyInput {
		t.Fatalf("empty: %+v", res)
	}
	huge := make([]byte, MaxJPEGBytes+1)
	if res := DecodeGo(huge); res.OK || res.Reason != ReasonTooLarge {
		t.Fatalf("huge: %+v", res)
	}
}

func TestCheckFileCheapAndFull(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.jpg")
	if err := os.WriteFile(valid, fixture(t, "valid_640x360.jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	truncated := filepath.Join(dir, "truncated.jpg")
	if err := os.WriteFile(truncated, fixture(t, "truncated.jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, why := CheckFileCheap(valid); !ok || why != "" {
		t.Fatalf("cheap valid: %v %q", ok, why)
	}
	// The cheap check only reads the marker bytes; a truncated file passes it.
	if ok, why := CheckFileCheap(truncated); !ok || why != "" {
		t.Fatalf("cheap truncated: %v %q", ok, why)
	}
	if ok, why := CheckFileFull(truncated); ok || why != ReasonJPEGDecodeFailed {
		t.Fatalf("full truncated: %v %q", ok, why)
	}
	if ok, why := CheckFileFull(valid); !ok || why != "" {
		t.Fatalf("full valid: %v %q", ok, why)
	}
	if ok, why := CheckFileFull(filepath.Join(dir, "missing.jpg")); ok || why != ReasonFileMissing {
		t.Fatalf("missing: %v %q", ok, why)
	}
	header := filepath.Join(dir, "header.jpg")
	if err := os.WriteFile(header, []byte{0xFF, 0xD8, 0xFF}, 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, why := CheckFileCheap(header); !ok {
		t.Fatalf("cheap header: %v %q", ok, why)
	}
	if ok, why := CheckFileFull(header); ok || why != ReasonJPEGDecodeFailed {
		t.Fatalf("full header: %v %q", ok, why)
	}
}

func TestVerifierGoEngine(t *testing.T) {
	v := NewVerifier("go", "")
	res := v.Verify(context.Background(), fixture(t, "valid_640x360.jpg"))
	if !res.OK || res.Engine != "go" || res.Width != 640 {
		t.Fatalf("go verify: %+v", res)
	}
	stats := v.Stats()
	if stats["calls"].(int64) != 1 || stats["go_calls"].(int64) != 1 {
		t.Fatalf("stats: %#v", stats)
	}
	bad := v.Verify(context.Background(), fixture(t, "truncated.jpg"))
	if bad.OK || bad.Reason != ReasonJPEGDecodeFailed {
		t.Fatalf("bad: %+v", bad)
	}
}

func TestVerifierRustFallbackOnMissingHelper(t *testing.T) {
	v := NewVerifier("rust", filepath.Join(t.TempDir(), "missing-helper"))
	res := v.Verify(context.Background(), fixture(t, "valid_640x360.jpg"))
	if !res.OK || res.Engine != "go" || res.Fallback != ReasonVerifierMissing {
		t.Fatalf("fallback: %+v", res)
	}
	stats := v.Stats()
	if stats["fallbacks"].(int64) != 1 {
		t.Fatalf("stats: %#v", stats)
	}
	// An invalid image still gets rejected by the Go fallback.
	bad := v.Verify(context.Background(), fixture(t, "truncated.jpg"))
	if bad.OK || bad.Reason != ReasonJPEGDecodeFailed {
		t.Fatalf("fallback bad: %+v", bad)
	}
}
