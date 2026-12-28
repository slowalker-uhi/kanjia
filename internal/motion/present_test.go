package motion

import (
	"testing"
	"time"
)

// Round 74: Present() is the motion keep-alive signal. It must follow the same
// mask, luma, threshold and confirmation filters as a fire, but not the event
// cooldown.

func fullGrid(v uint8) Grid {
	var g Grid
	for i := range g {
		g[i] = v
	}
	return g
}

func TestPresentTracksMotionThroughCooldown(t *testing.T) {
	d := New(Config{Threshold: 0.1, ConfirmFrames: 2, Cooldown: 30 * time.Second, MinLuma: 1, MinDelta: 10})
	now := time.Unix(1000, 0)
	base, moved := Grid{}, fullGrid(200)

	if fired, _ := d.Update(base, 100, now); fired || d.Present() {
		t.Fatalf("first frame: fired=%v present=%v, want false/false", fired, d.Present())
	}
	if fired, _ := d.Update(moved, 100, now.Add(time.Second)); fired || d.Present() {
		t.Fatalf("unconfirmed frame: fired=%v present=%v, want false/false", fired, d.Present())
	}
	if fired, _ := d.Update(base, 100, now.Add(2*time.Second)); !fired || !d.Present() {
		t.Fatalf("confirmed frame: fired=%v present=%v, want true/true", fired, d.Present())
	}
	// The fire resets the streak, so the next single changed frame is not yet
	// confirmed; the one after it is present while the cooldown still blocks
	// the event.
	if fired, _ := d.Update(moved, 100, now.Add(3*time.Second)); fired || d.Present() {
		t.Fatalf("after fire: fired=%v present=%v, want false/false", fired, d.Present())
	}
	if fired, _ := d.Update(base, 100, now.Add(4*time.Second)); fired || !d.Present() {
		t.Fatalf("inside cooldown: fired=%v present=%v, want false/true", fired, d.Present())
	}
	// An unchanged frame clears Present.
	if fired, _ := d.Update(base, 100, now.Add(5*time.Second)); fired || d.Present() {
		t.Fatalf("unchanged frame: fired=%v present=%v, want false/false", fired, d.Present())
	}
	// Motion resumes inside the cooldown: confirmed again, still no event.
	d.Update(moved, 100, now.Add(6*time.Second))
	if fired, _ := d.Update(base, 100, now.Add(7*time.Second)); fired || !d.Present() {
		t.Fatalf("resumed motion inside cooldown: fired=%v present=%v, want false/true", fired, d.Present())
	}
}

func TestPresentFollowsCooldownBoundary(t *testing.T) {
	d := New(Config{Threshold: 0.1, ConfirmFrames: 1, Cooldown: 30 * time.Second, MinLuma: 1, MinDelta: 10})
	t0 := time.Unix(2000, 0)
	base, moved := Grid{}, fullGrid(200)
	d.Update(base, 100, t0)
	if fired, _ := d.Update(moved, 100, t0.Add(time.Second)); !fired || !d.Present() {
		t.Fatalf("first fire: fired=%v present=%v, want true/true", fired, d.Present())
	}
	cur, other := moved, base
	fireAt := t0.Add(time.Second)
	for _, off := range []time.Duration{2 * time.Second, 15 * time.Second, 30*time.Second - time.Millisecond} {
		cur, other = other, cur
		fired, _ := d.Update(cur, 100, fireAt.Add(off))
		if fired || !d.Present() {
			t.Fatalf("at +%v: fired=%v present=%v, want false/true", off, fired, d.Present())
		}
	}
	cur, other = other, cur
	if fired, _ := d.Update(cur, 100, fireAt.Add(30*time.Second)); !fired || !d.Present() {
		t.Fatalf("at the 30 s boundary: fired=%v present=%v, want true/true", fired, d.Present())
	}
}

func TestPresentRespectsFilters(t *testing.T) {
	t.Run("masked cells", func(t *testing.T) {
		d := New(Config{Threshold: 0.1, ConfirmFrames: 1, Cooldown: time.Second, MinLuma: 1, MinDelta: 10})
		d.SetMask(^uint64(0)) // nothing watched
		now := time.Unix(3000, 0)
		d.Update(Grid{}, 100, now)
		if fired, _ := d.Update(fullGrid(200), 100, now.Add(time.Second)); fired || d.Present() {
			t.Fatalf("fully masked change: fired=%v present=%v, want false/false", fired, d.Present())
		}
	})
	t.Run("low luma", func(t *testing.T) {
		d := New(Config{Threshold: 0.1, ConfirmFrames: 1, Cooldown: time.Second, MinLuma: 18, MinDelta: 10})
		now := time.Unix(3000, 0)
		d.Update(Grid{}, 100, now)
		if fired, _ := d.Update(fullGrid(200), 5, now.Add(time.Second)); fired || d.Present() {
			t.Fatalf("dark frame: fired=%v present=%v, want false/false", fired, d.Present())
		}
	})
	t.Run("below threshold", func(t *testing.T) {
		d := New(Config{Threshold: 0.5, ConfirmFrames: 1, Cooldown: time.Second, MinLuma: 1, MinDelta: 10})
		now := time.Unix(3000, 0)
		small := Grid{}
		small[0] = 200
		d.Update(Grid{}, 100, now)
		if fired, _ := d.Update(small, 100, now.Add(time.Second)); fired || d.Present() {
			t.Fatalf("one-cell change under a 0.5 threshold: fired=%v present=%v, want false/false", fired, d.Present())
		}
	})
	t.Run("confirmation frames", func(t *testing.T) {
		d := New(Config{Threshold: 0.1, ConfirmFrames: 3, Cooldown: time.Second, MinLuma: 1, MinDelta: 10})
		now := time.Unix(3000, 0)
		d.Update(Grid{}, 100, now)
		if fired, _ := d.Update(fullGrid(200), 100, now.Add(time.Second)); fired || d.Present() {
			t.Fatalf("streak 1: fired=%v present=%v, want false/false", fired, d.Present())
		}
		if fired, _ := d.Update(Grid{}, 100, now.Add(2*time.Second)); fired || d.Present() {
			t.Fatalf("streak 2: fired=%v present=%v, want false/false", fired, d.Present())
		}
		if fired, _ := d.Update(fullGrid(200), 100, now.Add(3*time.Second)); !fired || !d.Present() {
			t.Fatalf("streak 3: fired=%v present=%v, want true/true", fired, d.Present())
		}
	})
}

// Zero cooldown keeps firing on every confirmed frame; Present stays true too.
func TestPresentWithZeroCooldown(t *testing.T) {
	d := New(Config{Threshold: 0.1, ConfirmFrames: 1, Cooldown: time.Second, MinLuma: 1, MinDelta: 10})
	d.SetCooldown(0)
	now := time.Unix(4000, 0)
	d.Update(Grid{}, 100, now)
	for i := 1; i <= 3; i++ {
		g := fullGrid(200)
		if i%2 == 0 {
			g = Grid{}
		}
		if fired, _ := d.Update(g, 100, now.Add(time.Duration(i)*time.Second)); !fired || !d.Present() {
			t.Fatalf("frame %d: fired=%v present=%v, want true/true", i, fired, d.Present())
		}
	}
}

// A paused schedule (or any sampling gap) must drop the previous frame and the
// confirmation streak: the first frame after the pause must not confirm motion
// against a stale sample even when it differs from the last one seen.
func TestResetConfirmationClearsStaleStreak(t *testing.T) {
	d := New(Config{Threshold: 0.1, ConfirmFrames: 2, Cooldown: 30 * time.Second, MinLuma: 1, MinDelta: 10})
	t0 := time.Unix(5000, 0)
	base, moved := Grid{}, fullGrid(200)
	d.Update(base, 100, t0)
	d.Update(moved, 100, t0.Add(time.Second))
	if fired, _ := d.Update(base, 100, t0.Add(2*time.Second)); !fired || !d.Present() {
		t.Fatalf("confirmed frame: fired=%v present=%v, want true/true", fired, d.Present())
	}
	// Build up a stale confirmation streak inside the cooldown.
	d.Update(moved, 100, t0.Add(3*time.Second))
	if fired, _ := d.Update(base, 100, t0.Add(4*time.Second)); fired || !d.Present() {
		t.Fatalf("inside cooldown: fired=%v present=%v, want false/true", fired, d.Present())
	}
	d.ResetConfirmation()
	if d.Present() {
		t.Fatal("ResetConfirmation must clear Present")
	}
	// The first frame after the pause only becomes the new previous sample.
	if fired, _ := d.Update(moved, 100, t0.Add(5*time.Second)); fired || d.Present() {
		t.Fatalf("first frame after pause: fired=%v present=%v, want false/false", fired, d.Present())
	}
	// One changed frame is not enough (ConfirmFrames=2).
	if fired, _ := d.Update(base, 100, t0.Add(6*time.Second)); fired || d.Present() {
		t.Fatalf("second frame after pause: fired=%v present=%v, want false/false", fired, d.Present())
	}
	// Confirmation is counted from scratch; the cooldown still gates the event,
	// not Present.
	if fired, _ := d.Update(moved, 100, t0.Add(7*time.Second)); fired || !d.Present() {
		t.Fatalf("re-confirmed inside cooldown: fired=%v present=%v, want false/true", fired, d.Present())
	}
}
