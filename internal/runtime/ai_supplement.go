package runtime

import (
	"sync/atomic"
	"time"

	"kanjia/internal/ai"
)

// The motion gate is cheap and correct for anything that moves, but it is a
// gate: when the 160x90 grid sees no change, the frame never reaches the
// detector. A person who walks in slowly, a distant figure, or a scene whose
// lighting shifts under IR can sit in front of the lens while the grid reports
// nothing, and the lens then records "no events" with full confidence.
//
// The supplement is the bounded answer: every N seconds the loop still looks at
// a fresh frame even when motion says nothing changed. It is off by default
// (ai.supplement_sec = 0) because it costs inference on an idle lens, and the
// only honest way to decide is to measure it against the gate on real video.
//
// A single still frame proves nothing: the tracker would call it a transient
// glitch, and rightly so. So the supplement carries its own two-pass rule. The
// first pass that finds an object only remembers it; the next pass, N seconds
// later, has to find the same class in the same place before anything becomes
// an event. That is the same "seen twice" bar the tracker applies at 2 fps,
// stretched to the supplement's cadence. The ids live in this file, are never
// written to the database, and never leave the lens.
const (
	stillMemMax    = 8
	stillMatchIoU  = 0.5
	stillMemFactor = 2 // an entry survives two missed passes before it is forgotten
	// supplementIDBase keeps supplement ids out of the tracker's range, so an
	// event can be told apart by its id alone.
	supplementIDBase = 1 << 40
)

// stillEntry is one object the supplement saw but has not confirmed yet.
type stillEntry struct {
	Class int
	Box   ai.Box
	ID    int64
	At    int64
}

// stillTracker remembers the objects of the previous supplement pass and hands
// out an id only once the same class shows up in the same place twice.
type stillTracker struct {
	entries []stillEntry
	nextID  int64
}

func newStillTracker() *stillTracker {
	return &stillTracker{nextID: supplementIDBase}
}

// confirm matches this pass against the remembered objects. A detection that
// matches an entry from the previous pass is confirmed and keeps that entry's
// id; anything else is remembered and returns unconfirmed. Matching needs the
// same class and an IoU of at least stillMatchIoU, which is what keeps two
// people standing side by side from being merged into one.
func (s *stillTracker) confirm(dets []ai.Detection, now, spanMS int64) (confirmed []ai.Detection, remembered int) {
	if spanMS <= 0 {
		return nil, 0
	}
	maxAge := spanMS * stillMemFactor
	used := make([]bool, len(s.entries))
	kept := make([]stillEntry, 0, len(s.entries)+len(dets))
	for _, d := range dets {
		best := -1
		bestIoU := 0.0
		for i, e := range s.entries {
			if used[i] || e.Class != d.Class {
				continue
			}
			if now-e.At > maxAge {
				continue
			}
			if v := ai.IoU(d.Box, e.Box); v >= stillMatchIoU && v > bestIoU {
				best, bestIoU = i, v
			}
		}
		if best >= 0 {
			used[best] = true
			id := d.TrackID
			if id == 0 {
				id = s.entries[best].ID
			}
			d.TrackID = id
			confirmed = append(confirmed, d)
			kept = append(kept, stillEntry{Class: d.Class, Box: d.Box, ID: id, At: now})
			continue
		}
		// The caller may have handed in the ordinary tracker's id: keep it, so
		// the sighting and the open event speak about the same object.
		id := d.TrackID
		if id == 0 {
			id = s.nextID
			s.nextID++
		}
		d.TrackID = id
		kept = append(kept, stillEntry{Class: d.Class, Box: d.Box, ID: id, At: now})
		remembered++
	}
	// Entries this pass did not see are dropped. A sighting counts only when the
	// object is there on two passes in a row; a memory that outlived one miss
	// would confirm someone who has already left the frame.
	if len(kept) > stillMemMax {
		kept = kept[len(kept)-stillMemMax:]
	}
	s.entries = kept
	return confirmed, remembered
}

// supplementCounters are the numbers the report needs to prove the gate and the
// supplement did what they claim. They are monotonic for the life of the
// process and are read without locking.
type supplementCounters struct {
	offers       atomic.Int64
	replaced     atomic.Int64
	inferStart   atomic.Int64
	inferOK      atomic.Int64
	inferFail    atomic.Int64
	floorRuns    atomic.Int64
	floorBusy    atomic.Int64
	floorNew     atomic.Int64
	floorLost    atomic.Int64
	floorEvents  atomic.Int64
	presenceRuns atomic.Int64
}

// floorDue reports whether the supplement should look at this frame. It never
// fires twice for the same frame, and it stays quiet while the motion gate is
// working normally: the supplement exists for the frames the gate throws away.
func (a *lensAI) floorDue(now time.Time, f *aiFrame) bool {
	if a.supp <= 0 || f == nil {
		return false
	}
	if f == a.lastFloor {
		return false
	}
	if a.floorAt.IsZero() || now.Sub(a.floorAt) >= a.supp {
		a.floorAt = now
		a.lastFloor = f
		return true
	}
	return false
}
