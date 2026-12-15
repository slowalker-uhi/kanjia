package runtime

import (
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/track"
)

// A person walks in (motion frames give the ordinary tracker an id), then
// stands still long enough for the motion gate to skip every frame, then moves
// again. The supplement confirmation in the middle must carry the same
// anonymous id, so the open event is extended instead of a second stay being
// written (KJ-AI-R29-001).
func TestFloorConfirmationKeepsTheMotionTrackID(t *testing.T) {
	const gap = 20_000
	start := time.Unix(1_800_000_000, 0)
	a := &lensAI{tracker: track.New(), still: newStillTracker(), supp: 10 * time.Second}
	det := ai.Detection{Class: 0, Label: "person", Score: 0.7, Box: ai.Box{X: 0.4, Y: 0.4, W: 0.1, H: 0.2}}

	if got := a.attachTracks([]ai.Detection{det}, start); len(got) != 0 {
		t.Fatalf("first motion frame must stay transient, got %d detections", len(got))
	}
	moved := a.attachTracks([]ai.Detection{det}, start.Add(500*time.Millisecond))
	if len(moved) != 1 || moved[0].TrackID == 0 {
		t.Fatalf("second motion frame must confirm a track, got %+v", moved)
	}
	id := moved[0].TrackID
	a.eventID.Store(1)
	a.lastFire.Store(start.UnixMilli()) // 20 s before the confirmation: the time rule alone would split
	a.eventStart.Store(start.UnixMilli())
	a.eventKind.Store("person")
	a.eventTracks.Store(idSet{id: true})

	// 20 s of skipped frames are not fed to the tracker at all; the supplement
	// passes are the only sighting in between.
	got, remembered := a.floorConfirm([]ai.Detection{det}, start.Add(10*time.Second))
	if len(got) != 0 || remembered != 1 {
		t.Fatalf("first supplement pass: got %d confirmed, %d remembered; want 0 and 1", len(got), remembered)
	}
	got, remembered = a.floorConfirm([]ai.Detection{det}, start.Add(20*time.Second))
	if len(got) != 1 || remembered != 0 {
		t.Fatalf("second supplement pass: got %d confirmed, %d remembered; want 1 and 0", len(got), remembered)
	}
	if got[0].TrackID != id {
		t.Fatalf("supplement confirmation id = %d, want the motion track id %d", got[0].TrackID, id)
	}
	if !a.extendOpen(start.Add(20*time.Second).UnixMilli(), "person", trackIDs(got), gap) {
		t.Fatal("the supplement confirmation must extend the open event across the 20 s gap")
	}

	// Motion resumes: the ordinary tracker must hand back the same id.
	back := a.attachTracks([]ai.Detection{det}, start.Add(21*time.Second))
	if len(back) != 1 || back[0].TrackID != id {
		t.Fatalf("resumed motion track = %+v, want id %d", back, id)
	}
}

// The still tracker still allocates its own id when no tracker id was handed in
// (direct callers and existing tests), and a provided id is never replaced.
func TestStillConfirmKeepsAProvidedTrackID(t *testing.T) {
	s := newStillTracker()
	det := []ai.Detection{{Class: 0, Label: "person", Score: 0.6, Box: ai.Box{X: 0.4, Y: 0.4, W: 0.1, H: 0.2}, TrackID: 7}}
	if got, remembered := s.confirm(det, 1_000, 10_000); len(got) != 0 || remembered != 1 {
		t.Fatalf("first pass: got %d confirmed, %d remembered", len(got), remembered)
	}
	got, remembered := s.confirm(det, 11_000, 10_000)
	if len(got) != 1 || remembered != 0 {
		t.Fatalf("second pass: got %d confirmed, %d remembered", len(got), remembered)
	}
	if got[0].TrackID != 7 {
		t.Fatalf("confirmed id = %d, want the provided 7", got[0].TrackID)
	}
}
