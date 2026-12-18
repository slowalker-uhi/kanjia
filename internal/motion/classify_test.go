package motion

import (
	"testing"
	"time"
)

// gridFrom fills the 16x16 cell grid with a base value and paints rectangles
// with a brighter value (cell coordinates, half-open).
func gridFrom(base uint8, rects ...[4]int) Grid {
	var g Grid
	for i := range g {
		g[i] = base
	}
	for _, r := range rects {
		for y := r[1]; y < r[3]; y++ {
			for x := r[0]; x < r[2]; x++ {
				g[y*GridN+x] = base + 80
			}
		}
	}
	return g
}

func TestClassifyConfirmedMotionConnectedBlob(t *testing.T) {
	cfg := Default()
	cfg.Threshold = 0.002
	cfg.ConfirmFrames = 1
	cfg.Cooldown = 0
	d := New(cfg)
	t0 := time.Unix(1797600000, 0)
	d.Update(gridFrom(100), 100, t0)
	// A 3x3 connected blob: 9 cells changed, one blob of 9.
	fired, _ := d.Update(gridFrom(100, [4]int{4, 4, 7, 7}), 100, t0.Add(time.Second))
	if !fired {
		t.Fatal("a 3x3 blob plus threshold should fire")
	}
	m := d.Metrics()
	if m.Connected != 9 || m.Changed != 9 {
		t.Fatalf("metrics = %+v, want connected=9 changed=9", m)
	}
	q, r := Classify(m, d.Config())
	if q != "confirmed_motion" || r != "connected_region" {
		t.Fatalf("Classify = %s/%s, want confirmed_motion/connected_region", q, r)
	}
}

func TestClassifyLowAreaNoiseIsolatedCells(t *testing.T) {
	cfg := Default()
	cfg.Threshold = 0.002
	cfg.ConfirmFrames = 1
	cfg.Cooldown = 0
	d := New(cfg)
	t0 := time.Unix(1797600000, 0)
	d.Update(gridFrom(100), 100, t0)
	// Three isolated single cells (leaf noise): changed=3, largest blob=1.
	fired, _ := d.Update(gridFrom(100, [4]int{1, 1, 2, 2}, [4]int{7, 3, 8, 4}, [4]int{12, 9, 13, 10}), 100, t0.Add(time.Second))
	if !fired {
		t.Fatal("three isolated cells should still fire (the event is kept, not silenced)")
	}
	m := d.Metrics()
	if m.Connected != 1 {
		t.Fatalf("connected = %d, want 1", m.Connected)
	}
	q, r := Classify(m, d.Config())
	if q != "low_area_noise" || r != "isolated_cells" {
		t.Fatalf("Classify = %s/%s, want low_area_noise/isolated_cells", q, r)
	}
}

func TestClassifyNeedsReviewAndMinAreaOverride(t *testing.T) {
	m := Metrics{Changed: 6, Connected: 3}
	cfg := Default() // MinArea 4
	if q, _ := Classify(m, cfg); q != "needs_review" {
		t.Fatalf("3-cell blob with MinArea 4 = %s, want needs_review", q)
	}
	cfg.MinArea = 2
	if q, _ := Classify(m, cfg); q != "confirmed_motion" {
		t.Fatalf("3-cell blob with MinArea 2 = %s, want confirmed_motion", q)
	}
	cfg.MinArea = 0 // falls back to 1
	if q, _ := Classify(m, cfg); q != "confirmed_motion" {
		t.Fatalf("MinArea 0 fallback = %s, want confirmed_motion", q)
	}
}

func TestClassifyEnvironmentChangeOnLumaJump(t *testing.T) {
	cfg := Default()
	cfg.Threshold = 0.002
	cfg.ConfirmFrames = 1
	cfg.Cooldown = 0
	d := New(cfg)
	t0 := time.Unix(1797600000, 0)
	d.Update(gridFrom(40), 40, t0)
	// Second baseline sample records the previous mean luma (hasPrevLuma).
	d.Update(gridFrom(40), 40, t0.Add(500*time.Millisecond))
	// IR / exposure switch: the whole frame jumps 100 luma levels and many cells move.
	fired, _ := d.Update(gridFrom(140), 140, t0.Add(time.Second))
	if !fired {
		t.Fatal("the exposure switch frame should fire")
	}
	m := d.Metrics()
	if !m.EnvChange {
		t.Fatalf("EnvChange = false, want true in metrics %+v", m)
	}
	q, r := Classify(m, d.Config())
	if q != "environment_change" || r != "luma_jump" {
		t.Fatalf("Classify = %s/%s, want environment_change/luma_jump", q, r)
	}
	// The flag is held for a couple of updates so confirmation frames that land
	// after the jump are still labelled env change, then it clears.
	d.Update(gridFrom(140), 140, t0.Add(2*time.Second))
	d.Update(gridFrom(140), 140, t0.Add(3*time.Second))
	d.Update(gridFrom(140), 140, t0.Add(4*time.Second))
	d.Update(gridFrom(140), 140, t0.Add(5*time.Second))
	if d.Metrics().EnvChange {
		t.Fatal("EnvChange should expire after the hold window")
	}
}

func TestClassifyShortTinyChangeStillReviewable(t *testing.T) {
	// A single changed cell beyond the threshold fires an event and is labeled
	// low_area_noise — kept, never silently dropped.
	cfg := Default()
	cfg.Threshold = 0.002
	cfg.MinArea = 1
	cfg.ConfirmFrames = 1
	cfg.Cooldown = 0
	d := New(cfg)
	t0 := time.Unix(1797600000, 0)
	d.Update(gridFrom(100), 100, t0)
	fired, _ := d.Update(gridFrom(100, [4]int{5, 5, 6, 6}), 100, t0.Add(time.Second))
	if !fired {
		t.Fatal("one changed cell with a low threshold should fire")
	}
	m := d.Metrics()
	if m.Changed != 1 || m.Connected != 1 {
		t.Fatalf("metrics = %+v, want changed=1 connected=1", m)
	}
	q, _ := Classify(m, d.Config())
	if q != "low_area_noise" {
		t.Fatalf("single isolated cell = %s, want low_area_noise (kept, not silenced)", q)
	}
}
