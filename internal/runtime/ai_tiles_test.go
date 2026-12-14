package runtime

import (
	"testing"

	"kanjia/internal/ai"
	"kanjia/internal/motion"
)

func TestTileCandidatesCoverTheFrameWithOverlap(t *testing.T) {
	tiles := tileCandidates(640, 360)
	if len(tiles) != 4 {
		t.Fatalf("got %d crops, want 4: %+v", len(tiles), tiles)
	}
	for _, c := range tiles {
		if c.X < 0 || c.Y < 0 || c.X+c.W > 640 || c.Y+c.H > 360 {
			t.Errorf("crop %+v leaves the frame", c)
		}
		if c.W < tileMinSide || c.H < tileMinSide {
			t.Errorf("crop %+v is degenerate", c)
		}
	}
	// Left column and right column must share pixels, otherwise an object on the
	// seam is cut in half in both crops.
	left, right := tiles[0], tiles[1]
	if right.X >= left.X+left.W {
		t.Errorf("no horizontal overlap: %+v vs %+v", left, right)
	}
	top, bottom := tiles[0], tiles[2]
	if bottom.Y >= top.Y+top.H {
		t.Errorf("no vertical overlap: %+v vs %+v", top, bottom)
	}
	// Every corner of the frame is inside at least one crop.
	for _, p := range [][2]int{{0, 0}, {639, 0}, {0, 359}, {639, 359}, {320, 180}} {
		inside := false
		for _, c := range tiles {
			if p[0] >= c.X && p[0] < c.X+c.W && p[1] >= c.Y && p[1] < c.Y+c.H {
				inside = true
				break
			}
		}
		if !inside {
			t.Errorf("point %v is not covered", p)
		}
	}
}

func TestTileCandidatesRefuseTinyFrames(t *testing.T) {
	if got := tileCandidates(40, 40); len(got) != 0 {
		t.Fatalf("40x40 frame produced %d crops: %+v", len(got), got)
	}
	if got := tileCandidates(0, 0); got != nil {
		t.Fatalf("empty frame produced %+v", got)
	}
}

func TestTilesWithMotionPicksOnlyMovedCrops(t *testing.T) {
	var none motion.Bits
	if got := tilesWithMotion(640, 360, none, 2); got != nil {
		t.Fatalf("a still frame asked for crops: %+v", got)
	}
	var topLeft motion.Bits
	topLeft.Set(0) // cell (0,0)
	got := tilesWithMotion(640, 360, topLeft, 2)
	if len(got) != 1 {
		t.Fatalf("got %d crops for one moved cell, want 1: %+v", len(got), got)
	}
	if got[0].X != 0 || got[0].Y != 0 {
		t.Fatalf("moved cell (0,0) should select the top-left crop, got %+v", got[0])
	}

	var everywhere motion.Bits
	for i := 0; i < 256; i++ {
		everywhere.Set(i)
	}
	if got := tilesWithMotion(640, 360, everywhere, 2); len(got) != 2 {
		t.Fatalf("budget not honoured: got %d crops", len(got))
	}
	if got := tilesWithMotion(640, 360, everywhere, 0); got != nil {
		t.Fatalf("a zero budget produced %d crops", len(got))
	}
}

func TestMapTileBoxMovesIntoFrameCoordinates(t *testing.T) {
	// Right half of a 640x360 frame: the crop starts at x=320 and is 320 wide.
	crop := tileSpec{X: 320, Y: 0, W: 320, H: 360}
	got := mapTileBox(ai.Box{X: 0.25, Y: 0.5, W: 0.5, H: 0.25}, crop, 640, 360)
	want := ai.Box{X: 0.625, Y: 0.5, W: 0.25, H: 0.25}
	if diff := absF(got.X-want.X) + absF(got.Y-want.Y) + absF(got.W-want.W) + absF(got.H-want.H); diff > 1e-9 {
		t.Fatalf("mapped box %+v, want %+v", got, want)
	}
	// A box covering the whole crop becomes the crop rectangle in frame space.
	full := mapTileBox(ai.Box{X: 0, Y: 0, W: 1, H: 1}, crop, 640, 360)
	if absF(full.X-0.5) > 1e-9 || absF(full.W-0.5) > 1e-9 || absF(full.Y) > 1e-9 || absF(full.H-1) > 1e-9 {
		t.Fatalf("full-crop box mapped to %+v", full)
	}
}

func TestCropRGBPicksTheRequestedPixels(t *testing.T) {
	const w, h = 4, 3
	rgb := make([]byte, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			rgb[i], rgb[i+1], rgb[i+2] = byte(x), byte(y), 7
		}
	}
	crop := cropRGB(rgb, w, h, tileSpec{X: 2, Y: 1, W: 2, H: 2})
	if len(crop) != 2*2*3 {
		t.Fatalf("crop is %d bytes", len(crop))
	}
	if crop[0] != 2 || crop[1] != 1 || crop[2] != 7 {
		t.Fatalf("first pixel is %v, want (2,1,7)", crop[:3])
	}
	last := len(crop) - 3
	if crop[last] != 3 || crop[last+1] != 2 {
		t.Fatalf("last pixel is %v, want (3,2,7)", crop[last:])
	}
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
