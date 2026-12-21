package httpapi

import (
	"context"
	"os"
	"sort"
	"time"

	"kanjia/internal/store"
)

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
	// global min..max across all lenses. The policy-required window (first
	// seen minus pre-roll .. last confirm plus post-roll) can extend beyond
	// the event row's own start/end, so the query range includes it.
	type lensRange struct{ from, to int64 }
	ranges := map[string]lensRange{}
	for _, e := range events {
		from, to := e.StartMS, e.EndMS
		if e.FirstSeenMS > 0 && e.PolicyMode != "" {
			reqFrom, reqTo := policyWindow(e)
			if reqFrom > 0 && reqFrom < from {
				from = reqFrom
			}
			if reqTo > to {
				to = reqTo
			}
		}
		r, ok := ranges[e.LensID]
		if !ok {
			ranges[e.LensID] = lensRange{from, to}
			continue
		}
		if from < r.from {
			r.from = from
		}
		if to > r.to {
			r.to = to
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
		// The policy-required window: first-seen minus the applied pre-roll
		// through the last confirmed detection plus the applied post-roll.
		// Only events recorded with these anchors carry it; historical rows
		// keep their raw status and say the policy window is unknown.
		reqFrom, reqTo := policyWindow(*e)
		hasPolicy := e.PolicyMode != "" && e.FirstSeenMS > 0 && e.LastConfirmMS > 0 && reqTo > reqFrom
		// Canonical event anchor (KJ-R53): the persisted clip trigger anchor
		// when known, else the tracker's first-seen time, else the start.
		anchor := canonicalAnchorMS(*e)
		// anchorReadable says whether the event's own start moment is inside
		// a readable segment. The single-event snapshot repair reads exactly
		// that frame, so an uncovered anchor is not offered as a repair even
		// when other parts of the event window exist (KJ-R52).
		anchorReadable := false
		if queryErr != nil {
			e.RawStatus = "unknown"
		} else {
			iv := make([][2]int64, 0, 4)
			reqIV := make([][2]int64, 0, 4)
			segCount := 0
			for _, sg := range byLens[e.LensID] {
				if segReadable(sg.Path) {
					iv = append(iv, [2]int64{sg.StartMS, sg.EndMS})
					if sg.StartMS <= anchor && anchor < sg.EndMS {
						anchorReadable = true
					}
					if hasPolicy && sg.EndMS > reqFrom && sg.StartMS < reqTo {
						reqIV = append(reqIV, [2]int64{sg.StartMS, sg.EndMS})
						segCount++
					}
				}
			}
			osg, hasOpen := open[e.LensID]
			openFresh := hasOpen && osg.lastVideoMS > 0 && nowMS-osg.lastVideoMS <= eventCoverageFreshMS

			// Raw coverage: how much of the event row's own window is readable.
			// This is a different question from the policy window below and
			// keeps its historical meaning (KJ-R40-002).
			merged := mergeIntervals(iv, e.StartMS, e.EndMS)
			covered := intervalCoverage(merged)
			e.RawCoverageMS = covered
			rawGaps, _ := missingIntervalsFull(merged, e.StartMS, e.EndMS)
			rawPending := gapPending(rawGaps, osg, openFresh)
			switch {
			case covered >= span:
				e.RawStatus = "full"
			case rawPending:
				e.RawStatus = "pending"
			case covered <= 0:
				e.RawStatus = "none"
			default:
				e.RawStatus = "partial"
			}
			if hasPolicy {
				mergedReq := mergeIntervals(reqIV, reqFrom, reqTo)
				reqCovered := intervalCoverage(mergedReq)
				reqSpan := reqTo - reqFrom
				gaps, truncated := missingIntervalsFull(mergedReq, reqFrom, reqTo)
				pending := gapPending(gaps, osg, openFresh)
				st := "partial"
				var pendingUntil int64
				switch {
				case reqCovered >= reqSpan:
					st = "full"
				case pending:
					st = "pending"
					if reqTo > nowMS {
						pendingUntil = reqTo
					}
				case reqCovered <= 0:
					st = "none"
				}
				spans := mergedReq
				if len(spans) > 12 {
					spans = spans[:12]
				}
				cov := &store.EventCoverage{
					Status:           st,
					RequiredFromMS:   reqFrom,
					RequiredToMS:     reqTo,
					CoveredMS:        reqCovered,
					RequiredMS:       reqSpan,
					Segments:         segCount,
					PreMS:            e.PolicyPreMS,
					PostMS:           e.PolicyPostMS,
					Missing:          gaps,
					MissingTruncated: truncated,
					AvailableSpans:   spans,
					PendingUntilMS:   pendingUntil,
				}
				if len(mergedReq) > 0 {
					cov.FirstAvailableMS = mergedReq[0][0]
				}
				e.Coverage = cov
			}
		}
		if hasPolicy && queryErr != nil {
			e.Coverage = &store.EventCoverage{
				Status:         "unknown",
				RequiredFromMS: reqFrom,
				RequiredToMS:   reqTo,
				RequiredMS:     reqTo - reqFrom,
				PreMS:          e.PolicyPreMS,
				PostMS:         e.PolicyPostMS,
				Reason:         "查询录像索引失败",
			}
		}
		if e.Coverage == nil && e.PolicyMode == "" && (e.Type == "person" || e.Type == "vehicle" || e.Type == "pet") {
			e.Coverage = &store.EventCoverage{Status: "unknown", Historical: true, Reason: "历史策略窗口未知"}
		}
		e.ClipState = clipStateOf(*e)
		annotateThumb(e)
		clipPlayable := e.ClipState == "ready" || e.ClipState == "partial"
		clipTimeVerified := e.ClipStatus == "ready" &&
			e.ClipActualFromMS > 0 && e.ClipActualToMS > e.ClipActualFromMS &&
			e.ClipAnchorMS >= e.ClipActualFromMS && e.ClipAnchorMS < e.ClipActualToMS &&
			e.ClipDurationMS > 0 &&
			abs64((e.ClipActualToMS-e.ClipActualFromMS)-e.ClipDurationMS) <= 1500 &&
			e.ClipSource != "" && e.ClipAnchorMS == anchor
		annotateThumbSource(e, anchorReadable, clipPlayable, clipTimeVerified)
		annotateThumbRepair(e, anchorReadable, nowMS)
	}
}

// annotateEventLight fills the lifecycle fields that need no recording-index
// lookup: clip and snapshot state derived from the row and the files on disk.
// Used for SSE pushes so a live card matches the list API without a DB query.
func annotateEventLight(e *store.Event) {
	if e == nil {
		return
	}
	e.ClipState = clipStateOf(*e)
	annotateThumb(e)
	annotateThumbProvenance(e)
}

// clipStateOf maps the persisted clip lifecycle to the state the events page
// renders. An empty status is a legacy row: fall back to the old file check.
// A ready/partial clip whose file vanished is "missing", never "ready".
func clipStateOf(e store.Event) string {
	switch e.ClipStatus {
	case "ready", "partial":
		if e.ClipPath != "" && readableFile(e.ClipPath) {
			return e.ClipStatus
		}
		return "missing"
	case "pending", "collecting", "processing", "queued":
		return "pending"
	case "failed", "recoverable":
		return "failed"
	case "unavailable", "blocked", "missing":
		return e.ClipStatus
	}
	if e.ClipPath == "" {
		return "none"
	}
	if readableFile(e.ClipPath) {
		return "ready"
	}
	return "missing"
}

// policyWindow returns the media window the applied rule required for an AI
// target event: first-seen minus pre-roll through last-confirm plus post-roll.
func policyWindow(e store.Event) (from, to int64) {
	from = e.FirstSeenMS - e.PolicyPreMS
	if from < 0 {
		from = 0
	}
	to = e.LastConfirmMS + e.PolicyPostMS
	return from, to
}

// missingIntervalsFull returns the gaps inside [from,to] not covered by merged
// (sorted, non-overlapping) intervals, plus whether the list was truncated to
// the first 8 gaps (KJ-R40-002).
func missingIntervalsFull(merged [][2]int64, from, to int64) ([][2]int64, bool) {
	out := make([][2]int64, 0, 4)
	cur := from
	for _, x := range merged {
		if x[0] > cur {
			out = append(out, [2]int64{cur, x[0]})
		}
		if x[1] > cur {
			cur = x[1]
		}
	}
	if cur < to {
		out = append(out, [2]int64{cur, to})
	}
	if len(out) > 8 {
		return out[:8], true
	}
	return out, false
}

// gapPending reports whether a fresh open segment could still fill one of the
// gaps: a gap is pending when it ends after the open segment started. A gap
// that lies entirely before the open segment cannot be filled by it
// (KJ-R40-002).
func gapPending(gaps [][2]int64, osg openSegment, openFresh bool) bool {
	if !openFresh {
		return false
	}
	for _, g := range gaps {
		if g[1] <= g[0] {
			continue
		}
		if g[1] > osg.startMS {
			return true
		}
	}
	return false
}
