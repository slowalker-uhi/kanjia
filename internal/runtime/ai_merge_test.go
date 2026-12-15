package runtime

import (
	"testing"
	"time"

	"kanjia/internal/ai"
)

// TestShouldMergeAI pins the two rules that made "person/pet events" look far
// rarer than they were: a burst used to extend whatever row was open, so a cat
// walking past a person became part of the person event, and a room that stayed
// occupied all evening produced a single row spanning hours.
func TestShouldMergeAI(t *testing.T) {
	const gap = 20_000
	now := int64(1_800_000_000_000)

	cases := []struct {
		name       string
		lastFire   int64
		eventStart int64
		open, kind string
		want       bool
	}{
		{"same kind, recent, fresh row", now - 5_000, now - 10_000, "person", "person", true},
		{"different kind", now - 5_000, now - 10_000, "person", "pet", false},
		{"no open row", now - 5_000, 0, "", "person", false},
		{"gap expired", now - 30_000, now - 40_000, "person", "person", false},
		{"open row too old", now - 5_000, now - aiEventMaxSpan.Milliseconds() - 1, "person", "person", false},
		{"open row at the limit", now - 5_000, now - aiEventMaxSpan.Milliseconds() + 1, "person", "person", true},
	}
	for _, c := range cases {
		got := shouldMergeAI(now, c.lastFire, c.eventStart, c.open, c.kind, gap)
		if got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if aiEventMaxSpan < 30*time.Second {
		t.Fatalf("merge window %v is too short to be useful", aiEventMaxSpan)
	}
}

// TestSameSightingNeedsAnObjectInCommon pins the identity half of the merge
// rule. Time and kind alone cannot tell "the same person is still here" from
// "someone else walked in 8 s later"; without this, the second person was folded
// into the first person's event (KJ-R22-002).
func TestSameSightingNeedsAnObjectInCommon(t *testing.T) {
	cases := []struct {
		name string
		open idSet
		cur  idSet
		want bool
	}{
		{"the same object", idSet{7: true}, idSet{7: true}, true},
		{"one of several objects", idSet{7: true, 8: true}, idSet{9: true, 8: true}, true},
		{"a different object", idSet{7: true}, idSet{9: true}, false},
		{"nothing known about the open row", nil, idSet{9: true}, true},
		{"no identity in this frame", idSet{7: true}, nil, true},
		{"neither side has identity", nil, nil, true},
	}
	for _, c := range cases {
		if got := sameSighting(c.open, c.cur); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if got := trackIDs(nil); got != nil {
		t.Errorf("no detections must produce no ids, got %v", got)
	}
	ids := trackIDs([]ai.Detection{{TrackID: 3}, {TrackID: 0}, {TrackID: 3}, {TrackID: 4}})
	if len(ids) != 2 || !ids[3] || !ids[4] {
		t.Errorf("trackIDs = %v, want {3,4}", ids)
	}
}

// TestOpenRowIsExtendedOnlyByItsOwnObjects drives the real state machine the AI
// loop uses: an open row keeps its identity set, a stranger starts a new row,
// and a newcomer joining a known object is part of the same sighting.
func TestOpenRowIsExtendedOnlyByItsOwnObjects(t *testing.T) {
	const gap = 20_000
	now := int64(1_800_000_000_000)
	a := &lensAI{}

	if a.extendOpen(now, "person", idSet{1: true}, gap) {
		t.Fatal("no open row must never be extended")
	}
	a.eventID.Store(42)
	a.lastFire.Store(now - 1_000)
	a.eventStart.Store(now - 5_000)
	a.eventKind.Store("person")
	a.eventTracks.Store(idSet{1: true})

	if !a.extendOpen(now, "person", idSet{1: true}, gap) {
		t.Error("the same person must keep the row open")
	}
	if a.extendOpen(now, "person", idSet{2: true}, gap) {
		t.Error("a different person must start its own row")
	}
	if !a.extendOpen(now, "person", idSet{1: true, 2: true}, gap) {
		t.Error("a newcomer beside the known object is the same sighting")
	}
	if a.extendOpen(now, "pet", idSet{1: true}, gap) {
		t.Error("a different kind must start its own row")
	}
	a.eventTracks.Store(idSet{1: true, 2: true})
	if !a.extendOpen(now, "person", idSet{2: true}, gap) {
		t.Error("an object that joined the row must keep it open")
	}
	if !a.extendOpen(now+gap, "person", idSet{1: true}, gap) {
		t.Error("the same anonymous track is still being seen: the gap alone must not split the row")
	}
	if a.extendOpen(now+aiEventMaxSpan.Milliseconds(), "person", idSet{1: true}, gap) {
		t.Error("the row must still stop at the maximum span")
	}
}

// TestTwoVisitorsWithinTheGapAreNotOneVisit is the case this fix exists for, and
// it states the before/after in one place: the old rule (time and kind only)
// merges a stranger who arrives 15 s after the first person, the new rule does
// not, because the open row only knows tracker 7.
func TestTwoVisitorsWithinTheGapAreNotOneVisit(t *testing.T) {
	const gap = 20_000
	now := int64(1_800_000_000_000)
	a := &lensAI{}
	a.eventID.Store(7)
	a.lastFire.Store(now - 15_000)
	a.eventStart.Store(now - 30_000)
	a.eventKind.Store("person")
	a.eventTracks.Store(idSet{7: true})

	if !shouldMergeAI(now, a.lastFire.Load(), a.eventStart.Load(), "person", "person", gap) {
		t.Fatal("the old rule is expected to merge here; this test documents the defect")
	}
	if a.extendOpen(now, "person", idSet{9: true}, gap) {
		t.Error("a second visitor must not be merged into the first one's event")
	}
	if !a.extendOpen(now, "person", idSet{7: true}, gap) {
		t.Error("the same visitor must still extend the row")
	}
}
