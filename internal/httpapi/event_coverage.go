package httpapi

import (
	"context"
	"os"
	"time"

	"kanjia/internal/store"
)

// eventCoveragePendingMS is how recent an event must be for an open recorder
// segment to explain missing index coverage. Older events are judged strictly
// by the closed index.
const eventCoveragePendingMS = 10 * 60 * 1000

// annotateEventMedia fills the non-persistent media fields of events from the
// real recording index and the files on disk. A clip pointer is not evidence
// that raw recording exists, and an event window overlapping a segment is not
// evidence that the clip file does (KJ-R35-007).
func (s *Server) annotateEventMedia(ctx context.Context, events []store.Event) {
	if len(events) == 0 {
		return
	}
	var from, to int64
	for i, e := range events {
		if i == 0 || e.StartMS < from {
			from = e.StartMS
		}
		if i == 0 || e.EndMS > to {
			to = e.EndMS
		}
	}
	segs, err := s.d.Store.SegmentsBetween(ctx, from, to)
	byLens := map[string][]store.Segment{}
	if err == nil {
		for _, sg := range segs {
			byLens[sg.LensID] = append(byLens[sg.LensID], sg)
		}
	}
	open := map[string]int64{} // lens -> start of a segment still being written
	if s.d.Live != nil {
		for _, rs := range s.d.Live.RecorderStats() {
			if rs.Open && rs.StartMS > 0 {
				open[rs.Lens] = rs.StartMS
			}
		}
	}
	nowMS := time.Now().UnixMilli()
	statOK := map[string]bool{}
	for i := range events {
		e := &events[i]
		span := e.EndMS - e.StartMS
		if span <= 0 {
			span = 1
		}
		if err != nil {
			e.RawStatus = "unknown"
		} else {
			var covered int64
			for _, sg := range byLens[e.LensID] {
				a, b := max(e.StartMS, sg.StartMS), min(e.EndMS, sg.EndMS)
				if b <= a {
					continue
				}
				ok, seen := statOK[sg.Path]
				if !seen {
					st, serr := os.Stat(sg.Path)
					ok = serr == nil && st.Size() > 0
					statOK[sg.Path] = ok
				}
				if ok {
					covered += b - a
				}
			}
			e.RawCoverageMS = covered
			switch {
			case covered <= 0:
				if start, ok := open[e.LensID]; ok && start <= e.EndMS && nowMS-e.EndMS <= eventCoveragePendingMS {
					e.RawStatus = "pending"
				} else {
					e.RawStatus = "none"
				}
			case covered*10 >= span*9:
				e.RawStatus = "full"
			default:
				if start, ok := open[e.LensID]; ok && start <= e.EndMS && nowMS-e.EndMS <= eventCoveragePendingMS {
					e.RawStatus = "pending"
				} else {
					e.RawStatus = "partial"
				}
			}
		}
		switch {
		case e.ClipPath == "":
			e.ClipState = "none"
		default:
			if st, serr := os.Stat(e.ClipPath); serr == nil && st.Size() > 0 {
				e.ClipState = "ready"
			} else {
				e.ClipState = "missing"
			}
		}
	}
}
