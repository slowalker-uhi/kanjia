package runtime

import (
	"testing"
	"time"

	"kanjia/internal/ai"
)

func box(x, y, w, h float64) ai.Box {
	return ai.Box{X: x, Y: y, W: w, H: h}
}

// A person who never moved must be confirmed on the second pass, and the event
// that follows has to carry the same id both times: the id is what keeps the
// event row continuous while the ordinary tracker has already forgotten the
// object between two supplement passes.
func TestStillObjectIsConfirmedOnTheSecondPass(t *testing.T) {
	s := newStillTracker()
	det := []ai.Detection{{Class: 0, Label: "person", Score: 0.6, Box: box(0.4, 0.4, 0.1, 0.2)}}

	got, remembered := s.confirm(det, 1_000, 10_000)
	if len(got) != 0 || remembered != 1 {
		t.Fatalf("first pass: got %d confirmed, %d remembered; want 0 and 1", len(got), remembered)
	}
	id := s.entries[0].ID
	if id < supplementIDBase {
		t.Fatalf("supplement id %d is not in the supplement range", id)
	}

	got, remembered = s.confirm(det, 11_000, 10_000)
	if len(got) != 1 || remembered != 0 {
		t.Fatalf("second pass: got %d confirmed, %d remembered; want 1 and 0", len(got), remembered)
	}
	if got[0].TrackID != id {
		t.Fatalf("confirmed id %d, want the remembered %d", got[0].TrackID, id)
	}
}

// Two different objects at the same spot are not the same object. A cat sitting
// where a person stood a moment ago must not inherit the person's event.
func TestADifferentClassIsNotTheSameObject(t *testing.T) {
	s := newStillTracker()
	s.confirm([]ai.Detection{{Class: 0, Label: "person", Score: 0.6, Box: box(0.4, 0.4, 0.1, 0.2)}}, 1_000, 10_000)
	got, remembered := s.confirm([]ai.Detection{{Class: 15, Label: "cat", Score: 0.4, Box: box(0.4, 0.4, 0.1, 0.2)}}, 11_000, 10_000)
	if len(got) != 0 || remembered != 1 {
		t.Fatalf("got %d confirmed, %d remembered; want 0 and 1", len(got), remembered)
	}
}

// A person who walks away and a person who arrives elsewhere are two sightings,
// even when they share a class. The old sighting does not survive the pass that
// failed to see it, so the new one starts its own two-pass count.
func TestAMovedBoxIsANewSighting(t *testing.T) {
	s := newStillTracker()
	s.confirm([]ai.Detection{{Class: 0, Score: 0.6, Box: box(0.05, 0.4, 0.1, 0.2)}}, 1_000, 10_000)
	first := s.entries[0].ID
	got, remembered := s.confirm([]ai.Detection{{Class: 0, Score: 0.6, Box: box(0.7, 0.4, 0.1, 0.2)}}, 11_000, 10_000)
	if len(got) != 0 || remembered != 1 {
		t.Fatalf("got %d confirmed, %d remembered; want 0 and 1", len(got), remembered)
	}
	if len(s.entries) != 1 {
		t.Fatalf("remembered %d entries, want 1", len(s.entries))
	}
	if s.entries[0].ID == first {
		t.Fatal("the moved box inherited the previous sighting's id")
	}
}

// A memory only lives for one pass. A person who was seen once and is gone on
// the next pass must not be confirmed minutes later by whoever stands there.
func TestAMemoryDoesNotSurviveAMiss(t *testing.T) {
	s := newStillTracker()
	det := []ai.Detection{{Class: 0, Score: 0.6, Box: box(0.4, 0.4, 0.1, 0.2)}}
	s.confirm(det, 1_000, 10_000)

	s.confirm(nil, 11_000, 10_000)
	if len(s.entries) != 0 {
		t.Fatalf("after one empty pass: %d entries, want 0", len(s.entries))
	}

	got, remembered := s.confirm(det, 21_000, 10_000)
	if len(got) != 0 || remembered != 1 {
		t.Fatalf("after the miss: got %d confirmed, %d remembered; want 0 and 1", len(got), remembered)
	}
}

// The memory is bounded: a busy scene cannot grow it without limit, and the
// oldest sightings are the ones that go.
func TestTheMemoryIsBounded(t *testing.T) {
	s := newStillTracker()
	dets := make([]ai.Detection, 0, stillMemMax+3)
	for i := 0; i < stillMemMax+3; i++ {
		x := float64(i) * 0.05
		dets = append(dets, ai.Detection{Class: 0, Score: 0.6, Box: box(x, 0.1, 0.04, 0.1)})
	}
	if _, remembered := s.confirm(dets, 1_000, 10_000); remembered != len(dets) {
		t.Fatalf("remembered %d of %d on the first pass", remembered, len(dets))
	}
	if len(s.entries) != stillMemMax {
		t.Fatalf("remembered %d entries, want the cap %d", len(s.entries), stillMemMax)
	}
	// The three oldest are gone, so the first slot now holds the fourth box.
	if s.entries[0].Box.X < 0.05 {
		t.Fatalf("oldest entry was kept: x=%v", s.entries[0].Box.X)
	}
}

// The reported balance has to catch a counter that drifts. Both relations are
// checked, and the detail says which one broke.
func TestTheCountersBalance(t *testing.T) {
	// A consistent moment with one frame mid-inference: the frame is counted
	// in infer_start and in_flight, so all three identities still hold.
	ok := conservationOf(AIStat{Lens: "l", Offers: 100, Frames: 90, Replaced: 5, Pending: 5,
		SkippedStill: 80, InferStart: 10, InferOK: 9, InferFail: 0, InFlight: 1})
	if !ok.Balanced || ok.Detail != "" {
		t.Fatalf("balanced case reported %v %q", ok.Balanced, ok.Detail)
	}

	lost := conservationOf(AIStat{Lens: "l", Offers: 100, Frames: 90, Replaced: 5, Pending: 4,
		SkippedStill: 80, InferStart: 10, InferOK: 10})
	if lost.Balanced || lost.Detail != "offers != frames + replaced + pending" {
		t.Fatalf("offer drift reported %v %q", lost.Balanced, lost.Detail)
	}

	split := conservationOf(AIStat{Lens: "l", Offers: 100, Frames: 90, Replaced: 5, Pending: 5,
		SkippedStill: 80, InferStart: 9, InferOK: 9})
	if split.Balanced || split.Detail != "frames != skipped_still + infer_start + processing" {
		t.Fatalf("frame drift reported %v %q", split.Balanced, split.Detail)
	}

	// A frame between "taken" and "classified" is what round 27's A arm showed
	// as frames 161 with offers 160: with processing counted it balances.
	mid := conservationOf(AIStat{Lens: "l", Offers: 161, Frames: 161, Replaced: 0, Pending: 0,
		SkippedStill: 127, InferStart: 33, Processing: 1, InferOK: 33})
	if !mid.Balanced || mid.Detail != "" {
		t.Fatalf("mid-frame snapshot reported %v %q", mid.Balanced, mid.Detail)
	}

	inflight := conservationOf(AIStat{Lens: "l", Offers: 100, Frames: 90, Replaced: 5, Pending: 5,
		SkippedStill: 80, InferStart: 10, InferOK: 8, InferFail: 0, InFlight: 1})
	if inflight.Balanced || inflight.Detail != "infer_start != infer_ok + infer_fail + in_flight" {
		t.Fatalf("inference drift reported %v %q", inflight.Balanced, inflight.Detail)
	}
}

// The supplement has to be off unless it was asked for, and it must not run
// twice on the same frame: the loop wakes on every new frame, and a pass per
// wake-up would be the 2 fps detector the gate exists to avoid.
func TestTheFloorPassIsRateLimited(t *testing.T) {
	a := &lensAI{}
	if a.floorDue(time.Unix(0, 0), &aiFrame{}) {
		t.Fatal("supplement ran with supp=0")
	}

	a.supp = 10 * time.Second
	f := &aiFrame{}
	base := time.Unix(1_700_000_000, 0)
	if !a.floorDue(base, f) {
		t.Fatal("first pass did not run")
	}
	if a.floorDue(base.Add(5*time.Second), f) {
		t.Fatal("the same frame ran twice")
	}
	if a.floorDue(base.Add(5*time.Second), &aiFrame{}) {
		t.Fatal("ran again inside the period")
	}
	if !a.floorDue(base.Add(10*time.Second), &aiFrame{}) {
		t.Fatal("did not run after the period")
	}
}
