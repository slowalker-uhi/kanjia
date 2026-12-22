package runtime

import "testing"

// KJ-R59-003: a textured static background has high gradient energy but no
// localized temporal change, so it must not beat a frame where a real object
// moved; a global exposure change is down-weighted against localized motion.
func TestCoverEvidencePrefersLocalizedMotionOverTexture(t *testing.T) {
	w, h := 64, 48
	textured := func(shift int) []byte {
		rgb := make([]byte, w*h*3)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := (x*7 + y*13) % 80
				if shift > 0 && x >= 24 && x < 24+shift && y >= 16 && y < 32 {
					v = 220
				}
				i := (y*w + x) * 3
				rgb[i], rgb[i+1], rgb[i+2] = byte(40+v), byte(40+v), byte(40+v)
			}
		}
		return rgb
	}
	base := textured(0)
	moved := textured(8)
	ev := coverEvidenceOf(moved, base, w, h)
	if !ev.OK {
		t.Fatal("expected localized evidence")
	}
	if ev.ChangedRatio <= 0 || ev.RegionRatio <= 0 || ev.Score <= 0 {
		t.Fatalf("bad evidence: %+v", ev)
	}
	// A static frame compared with itself has no evidence.
	if self := coverEvidenceOf(base, base, w, h); self.OK {
		t.Fatalf("static frame must have no evidence: %+v", self)
	}
	// Global exposure change (all cells change) must be down-weighted.
	bright := make([]byte, len(base))
	for i := range base {
		v := int(base[i]) + 60
		if v > 255 {
			v = 255
		}
		bright[i] = byte(v)
	}
	glob := coverEvidenceOf(bright, base, w, h)
	if glob.OK && glob.Score >= ev.Score {
		t.Fatalf("global change score %.2f >= localized %.2f", glob.Score, ev.Score)
	}
}
