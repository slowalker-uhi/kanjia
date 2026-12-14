package runtime

import (
	"errors"
	"math"

	"kanjia/internal/ai"
	"kanjia/internal/motion"
)

// tileSpec is one crop of a decoded frame, in pixels.
type tileSpec struct{ X, Y, W, H int }

// Tiled detection exists for one case: a person far away.
//
// The decoder hands the detector a letterboxed 640×640 square, so a person 26 px
// tall in a 640×360 frame stays 26 px tall in the model input — below the size
// the network can resolve, and the person is simply not reported. The same
// person inside a half-frame crop is 52 px, which it does resolve.
//
// The cost is bounded on purpose: at most `maxTiles` extra forward passes per
// sampled frame, and only for crops that actually contain motion. A still scene
// costs exactly what it did before, and the full-frame pass always runs, so a
// tile can only add detections, never lose one.
const (
	tileGrid = 2 // 2×2 candidate crops
	// tileOverlap is how much of a half-extent is added on each side, in
	// percent. 40 % means neighbouring crops share a fifth of the frame, which
	// is enough for an object crossing the seam to be whole in one of them.
	tileOverlap = 40
	// tileMinSide drops degenerate crops (a 1-pixel sliver at the frame edge).
	tileMinSide = 32
)

// tileCandidates returns the fixed 2×2 overlapping grid of a w×h frame.
func tileCandidates(w, h int) []tileSpec {
	if w <= 0 || h <= 0 {
		return nil
	}
	out := make([]tileSpec, 0, tileGrid*tileGrid)
	cw, ch := w/tileGrid, h/tileGrid
	mx, my := cw*tileOverlap/100, ch*tileOverlap/100
	for gy := 0; gy < tileGrid; gy++ {
		for gx := 0; gx < tileGrid; gx++ {
			x, y := gx*cw-mx, gy*ch-my
			tw, th := cw+2*mx, ch+2*my
			if x < 0 {
				tw += x
				x = 0
			}
			if y < 0 {
				th += y
				y = 0
			}
			if x+tw > w {
				tw = w - x
			}
			if y+th > h {
				th = h - y
			}
			if tw < tileMinSide || th < tileMinSide {
				continue
			}
			out = append(out, tileSpec{X: x, Y: y, W: tw, H: th})
		}
	}
	return out
}

// tileMoved reports whether any motion cell overlapping the crop is set.
func tileMoved(t tileSpec, w, h int, moved motion.Bits) bool {
	const cells = 16
	if w <= 0 || h <= 0 {
		return false
	}
	x0 := t.X * cells / w
	x1 := (t.X + t.W) * cells / w
	y0 := t.Y * cells / h
	y1 := (t.Y + t.H) * cells / h
	if x1 >= cells {
		x1 = cells - 1
	}
	if y1 >= cells {
		y1 = cells - 1
	}
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if moved.Test(y*cells + x) {
				return true
			}
		}
	}
	return false
}

// tilesWithMotion picks the crops worth a second look, in a stable order so the
// same frame always costs the same number of passes.
func tilesWithMotion(w, h int, moved motion.Bits, max int) []tileSpec {
	if max <= 0 || !moved.Any() {
		return nil
	}
	out := make([]tileSpec, 0, max)
	for _, t := range tileCandidates(w, h) {
		if !tileMoved(t, w, h, moved) {
			continue
		}
		out = append(out, t)
		if len(out) >= max {
			break
		}
	}
	return out
}

// cropRGB copies one crop out of an RGB24 frame.
func cropRGB(rgb []byte, w, h int, t tileSpec) []byte {
	out := make([]byte, t.W*t.H*3)
	for y := 0; y < t.H; y++ {
		src := ((t.Y+y)*w + t.X) * 3
		dst := y * t.W * 3
		copy(out[dst:dst+t.W*3], rgb[src:src+t.W*3])
	}
	return out
}

// mapTileBox moves a box from crop coordinates into frame coordinates.
func mapTileBox(b ai.Box, t tileSpec, w, h int) ai.Box {
	fw, fh := float64(w), float64(h)
	return ai.Box{
		X: (float64(t.X) + b.X*float64(t.W)) / fw,
		Y: (float64(t.Y) + b.Y*float64(t.H)) / fh,
		W: b.W * float64(t.W) / fw,
		H: b.H * float64(t.H) / fh,
	}
}

// detectTiled runs the full frame, then the motion crops, and merges the two
// sets. A crop that fails is skipped: the full-frame result is still valid, and
// losing it because a second pass errored would be a regression.
func detectTiled(det *ai.Detector, rgb []byte, w, h int, moved motion.Bits, maxTiles int) ([]ai.Detection, int, error) {
	if det == nil {
		return nil, 0, errors.New("ai: no detector")
	}
	if w <= 0 || h <= 0 || len(rgb) < w*h*3 {
		return nil, 0, errors.New("ai: short frame")
	}
	base, err := detectFrame(det, rgb, w, h)
	if err != nil {
		return nil, 0, err
	}
	return tilesFrom(det, rgb, w, h, moved, maxTiles, base)
}

// tilesFrom adds the crops to an existing full-frame result.
func tilesFrom(det *ai.Detector, rgb []byte, w, h int, moved motion.Bits, maxTiles int, base []ai.Detection) ([]ai.Detection, int, error) {
	tiles := tilesWithMotion(w, h, moved, maxTiles)
	if len(tiles) == 0 {
		return base, 0, nil
	}
	out := base
	used := 0
	for _, t := range tiles {
		dets, err := detectFrame(det, cropRGB(rgb, w, h, t), t.W, t.H)
		if err != nil {
			continue
		}
		used++
		for i := range dets {
			dets[i].Box = mapTileBox(dets[i].Box, t, w, h)
		}
		out = append(out, dets...)
	}
	if used == 0 {
		return base, 0, nil
	}
	// Two crops see the same person from different angles, so their boxes agree
	// on the centre but not always on the extent: plain NMS at 0.45 leaves both.
	// A stricter IoU plus containment suppression collapses those duplicates
	// while keeping two genuinely different people.
	out = ai.NMS(out, 0.35)
	out = suppressContained(out, 0.85)
	if len(out) > 64 {
		out = out[:64]
	}
	return out, used, nil
}

// hasPerson reports whether a result already contains a person.
func hasPerson(dets []ai.Detection) bool {
	for _, d := range dets {
		if d.Class == 0 {
			return true
		}
	}
	return false
}

// detectTiledSecondLook only spends the extra passes when the full frame found
// nobody. A busy scene therefore costs exactly what it did before, and the crops
// are reserved for the frame that looks empty but moved — the small or distant
// person the full-frame pass missed.
func detectTiledSecondLook(det *ai.Detector, rgb []byte, w, h int, moved motion.Bits, maxTiles int) ([]ai.Detection, int, error) {
	if det == nil {
		return nil, 0, errors.New("ai: no detector")
	}
	if w <= 0 || h <= 0 || len(rgb) < w*h*3 {
		return nil, 0, errors.New("ai: short frame")
	}
	base, err := detectFrame(det, rgb, w, h)
	if err != nil {
		return nil, 0, err
	}
	if hasPerson(base) {
		return base, 0, nil
	}
	return tilesFrom(det, rgb, w, h, moved, maxTiles, base)
}

// suppressContained drops a box whose area sits almost entirely inside a
// higher-scoring box of the same class. NMS cannot see this case when the
// smaller box is the tight one and the larger box is the crop-wide guess.
func suppressContained(dets []ai.Detection, cover float64) []ai.Detection {
	if len(dets) < 2 {
		return dets
	}
	kept := make([]ai.Detection, 0, len(dets))
	for _, d := range dets {
		drop := false
		for _, k := range kept {
			if k.Class != d.Class || k.Score < d.Score {
				continue
			}
			if insideFraction(d.Box, k.Box) >= cover {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, d)
		}
	}
	return kept
}

// insideFraction reports how much of a sits inside b.
func insideFraction(a, b ai.Box) float64 {
	if a.W <= 0 || a.H <= 0 {
		return 0
	}
	x1, y1 := math.Max(a.X, b.X), math.Max(a.Y, b.Y)
	x2, y2 := math.Min(a.X+a.W, b.X+b.W), math.Min(a.Y+a.H, b.Y+b.H)
	if x2 <= x1 || y2 <= y1 {
		return 0
	}
	return (x2 - x1) * (y2 - y1) / (a.W * a.H)
}
