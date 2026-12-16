package decode

import "testing"

// A fresh extractor has no ffmpeg and no keyframe yet, so it must refuse
// everything until a keyframe arrives. The skip state used to be armed inside
// run(), after Start() returned: a Write() that won that race queued the
// keyframe and cleared skipping, then run() armed it again and dropped every
// frame up to the next keyframe (KJ-AI-R29-002).
func TestFreshExtractorWaitsForKeyframe(t *testing.T) {
	e := New(Options{})
	if !e.skipping {
		t.Fatal("a fresh extractor must wait for a keyframe")
	}
	e.Write([]byte{0, 0, 0, 1, 0x41}, false)
	if len(e.in) != 0 {
		t.Fatalf("a non-keyframe reached the queue before any keyframe: %d", len(e.in))
	}
	// The keyframe opens the gate, and the frames after it must not be
	// dropped by a re-armed skip.
	e.Write([]byte{0, 0, 0, 1, 0x65}, true)
	e.Write([]byte{0, 0, 0, 1, 0x41}, false)
	if e.skipping {
		t.Fatal("the keyframe did not open the gate")
	}
	if len(e.in) != 2 {
		t.Fatalf("queue holds %d, want 2 (keyframe + the P frame after it)", len(e.in))
	}
}

// The decoder references earlier pictures, so a dropped packet mid-GOP poisons
// everything after it until the next keyframe. Write must therefore skip the
// rest of that GOP instead of feeding it garbage.
func TestWriteSkipsToTheNextKeyframe(t *testing.T) {
	e := New(Options{})
	// The first keyframe opens the gate.
	e.Write([]byte{0, 0, 0, 1, 0x65}, true)
	for i := 1; i < cap(e.in); i++ {
		e.Write([]byte{0, 0, 0, 1, 0x41}, false)
	}
	if len(e.in) != cap(e.in) {
		t.Fatalf("queue holds %d, want %d", len(e.in), cap(e.in))
	}

	// This one overflows: the GOP is now marked as damaged.
	e.Write([]byte{0, 0, 0, 1, 0x41}, false)
	if !e.skipping {
		t.Fatal("overflow did not mark the GOP as damaged")
	}
	if e.GapDrops() != 1 {
		t.Fatalf("gap drops = %d, want 1", e.GapDrops())
	}

	// Non-keyframes are refused until the queue has room again.
	<-e.in
	e.Write([]byte{0, 0, 0, 1, 0x41}, false)
	if e.skipping != true {
		t.Fatal("a non-keyframe ended the skip")
	}
	if len(e.in) != cap(e.in)-1 {
		t.Fatalf("queue holds %d, want %d", len(e.in), cap(e.in)-1)
	}

	// A keyframe resumes decoding.
	e.Write([]byte{0, 0, 0, 1, 0x65}, true)
	if e.skipping {
		t.Fatal("keyframe did not end the skip")
	}
	if len(e.in) != cap(e.in) {
		t.Fatalf("keyframe not queued: %d", len(e.in))
	}
}

func TestGapDropsStartsAtZero(t *testing.T) {
	e := New(Options{})
	if e.GapDrops() != 0 {
		t.Fatalf("fresh extractor reports %d gap drops", e.GapDrops())
	}
}

// rearm is what loop() calls after ffmpeg exits: a fresh process needs a
// keyframe, and frames queued for the dead process must not leak into it.
func TestRearmDropsQueuedFramesAndWaitsForKeyframe(t *testing.T) {
	e := New(Options{})
	e.Write([]byte{0, 0, 0, 1, 0x65}, true)
	e.Write([]byte{0, 0, 0, 1, 0x41}, false)
	if len(e.in) != 2 {
		t.Fatalf("queue holds %d, want 2", len(e.in))
	}
	e.rearm()
	if !e.skipping {
		t.Fatal("rearm did not require a keyframe")
	}
	if len(e.in) != 0 {
		t.Fatalf("rearm left %d stale frames in the queue", len(e.in))
	}
}
