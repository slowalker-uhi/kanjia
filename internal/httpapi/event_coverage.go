package httpapi

import (
	"context"
	"os"
	"sort"
	"time"

	"kanjia/internal/store"
)

// eventCoveragePendingMS is how recent an event must be for an open recorder
// segment to explain missing index coverage. Older events are judged strictly
// by the closed index.
const eventCoveragePendingMS = 10 * 60 * 1000

// eventCoverageFreshMS is how recently an open segment must have received
// video for "pending" to mean "still being written". An open file whose writer
// stopped long ago is not evidence that coverage is on its way.
const eventCoverageFreshMS = 60 * 1000

type openSegment struct {
	startMS     int64
	lastVideoMS int64
}

// mergeIntervals unions [a,b] intervals, clamped to [from,to]. Overlapping
// segments must not be counted twice (KJ-R36-005).
func mergeIntervals(iv [][2]int64, from, to int64) [][2]int64 {
	out := make([][2]int64, 0, len(iv))
	for _, x := range iv {
		a, b := max(from, x[0]), min(to, x[1])
		if b <= a {
			continue
		}
		out = append(out, [2]int64{a, b})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i][0] != out[j][0] {
			return out[i][0] < out[j][0]
		}
		return out[i][1] < out[j][1]
	})
	merged := out[:0]
	for _, x := range out {
		if n := len(merged); n > 0 && x[0] <= merged[n-1][1] {
			if x[1] > merged[n-1][1] {
				merged[n-1][1] = x[1]
			}
			continue
		}
		merged = append(merged, x)
	}
	return merged
}

func intervalCoverage(iv [][2]int64) int64 {
	var total int64
	for _, x := range iv {
		total += x[1] - x[0]
	}
	return total
}

// readableFile reports whether path is a regular, non-empty, openable file.
// Size alone does not prove the player can read it (KJ-R36-005).
func readableFile(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// annotateEventMedia fills the non-persistent media fields of events from the
// real recording index and the files on disk. A clip pointer is not evidence
// that raw recording exists, and an event window overlapping a segment is not
// evidence that the clip file does (KJ-R35-007).
//
// Coverage is the union of readable segments clamped to the event window: an
// event whose window is covered in full is "full", anything else is "partial".
// There is no 90% tolerance hiding a missing head or tail (KJ-R36-005).
func (s *Server) annotateEventMedia(ctx context.Context, events []store.Event) {
	if len(events) == 0 {
		return
	}
	// One bounded query per lens over that lens' own event range, never the
	// global min..max across all lenses.
	type lensRange struct{ from, to int64 }
	ranges := map[string]lensRange{}
	for _, e := range events {
		r, ok := ranges[e.LensID]
		if !ok {
			ranges[e.LensID] = lensRange{e.StartMS, e.EndMS}
			continue
		}
		if e.StartMS < r.from {
			r.from = e.StartMS
		}
		if e.EndMS > r.to {
			r.to = e.EndMS
		}
		ranges[e.LensID] = r
	}
	byLens := map[string][]store.Segment{}
	var queryErr error
	for lensID, r := range ranges {
		segs, err := s.d.Store.SegmentsBetween(ctx, r.from, r.to)
		if err != nil {
			queryErr = err
			continue
		}
		for _, sg := range segs {
			if sg.LensID == lensID {
				byLens[lensID] = append(byLens[lensID], sg)
			}
		}
	}
	open := map[string]openSegment{}
	if s.d.Live != nil {
		for _, rs := range s.d.Live.RecorderStats() {
			if rs.Open && rs.StartMS > 0 {
				open[rs.Lens] = openSegment{startMS: rs.StartMS, lastVideoMS: rs.LastVideoMS}
			}
		}
	}
	nowMS := time.Now().UnixMilli()
	readable := map[string]bool{}
	segReadable := func(path string) bool {
		ok, seen := readable[path]
		if !seen {
			ok = readableFile(path)
			readable[path] = ok
		}
		return ok
	}
	for i := range events {
		e := &events[i]
		span := e.EndMS - e.StartMS
		if span <= 0 {
			span = 1
		}
		if queryErr != nil {
			e.RawStatus = "unknown"
		} else {
			iv := make([][2]int64, 0, 4)
			for _, sg := range byLens[e.LensID] {
				if segReadable(sg.Path) {
					iv = append(iv, [2]int64{sg.StartMS, sg.EndMS})
				}
			}
			merged := mergeIntervals(iv, e.StartMS, e.EndMS)
			covered := intervalCoverage(merged)
			e.RawCoverageMS = covered
			pending := false
			if osg, ok := open[e.LensID]; ok {
				recent := nowMS-e.EndMS <= eventCoveragePendingMS && nowMS-e.EndMS >= 0
				fresh := osg.lastVideoMS > 0 && nowMS-osg.lastVideoMS <= eventCoverageFreshMS
				overlaps := osg.startMS <= e.EndMS && e.EndMS > e.StartMS
				pending = recent && fresh && overlaps
			}
			switch {
			case covered >= span:
				e.RawStatus = "full"
			case pending:
				e.RawStatus = "pending"
			case covered <= 0:
				e.RawStatus = "none"
			default:
				e.RawStatus = "partial"
			}
		}
		switch {
		case e.ClipPath == "":
			e.ClipState = "none"
		case readableFile(e.ClipPath):
			e.ClipState = "ready"
		default:
			e.ClipState = "missing"
		}
	}
}
