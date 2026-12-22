package httpapi

import (
	"context"
	"os"
	"time"

	"kanjia/internal/covcontract"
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
// real recording index and the files on disk. The policy window verdict comes
// from the shared interval contract (internal/coverage, KJ-R54-002): readable
// closed segments cover half-open intervals, a fresh open writer may extend
// only the trailing gap from its own start, and every other gap is
// unrecoverable even while the writer is healthy.
func (s *Server) annotateEventMedia(ctx context.Context, events []store.Event) {
	if len(events) == 0 {
		return
	}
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
	lensErr := map[string]bool{}
	for lensID, r := range ranges {
		segs, err := s.d.Store.SegmentsBetween(ctx, r.from, r.to)
		if err != nil {
			lensErr[lensID] = true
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
	convertGaps := func(gs []covcontract.Gap) []store.CoverageGap {
		if len(gs) == 0 {
			return nil
		}
		out := make([]store.CoverageGap, len(gs))
		for i, g := range gs {
			out[i] = store.CoverageGap{From: g.From, To: g.To, Kind: g.Kind, Reason: g.Reason}
		}
		return out
	}
	anchorFields := func(e store.Event) (quality, source, reason string) {
		if e.AnchorQuality != "" {
			return e.AnchorQuality, e.AnchorSource, e.AnchorReason
		}
		if e.FirstSeenMS > 0 && e.PolicyMode != "" {
			return "legacy", "legacy_unspecified", "历史事件未记录锚点来源，沿用旧版解码读取时间"
		}
		return "unavailable", "", "缺少可追溯的目标锚点"
	}
	for i := range events {
		e := &events[i]
		reqFrom, reqTo := policyWindow(*e)
		hasPolicy := e.PolicyMode != "" && e.FirstSeenMS > 0 && e.LastConfirmMS > 0 && reqTo > reqFrom
		anchor := canonicalAnchorMS(*e)
		anchorReadable := false
		if lensErr[e.LensID] {
			e.RawStatus = "unknown"
			if hasPolicy {
				aq, asrc, areason := anchorFields(*e)
				e.Coverage = &store.EventCoverage{
					Status:         "unknown",
					RequiredFromMS: reqFrom,
					RequiredToMS:   reqTo,
					RequiredMS:     reqTo - reqFrom,
					PreMS:          e.PolicyPreMS,
					PostMS:         e.PolicyPostMS,
					FirstSeenMS:    e.FirstSeenMS,
					LastConfirmMS:  e.LastConfirmMS,
					Reason:         "查询录像索引失败",
					AnchorQuality:  aq,
					AnchorSource:   asrc,
					AnchorReason:   areason,
					PreState:       "unknown",
					Evidence:       "unknown",
				}
			}
		} else {
			intervals := make([]covcontract.Interval, 0, len(byLens[e.LensID]))
			segCount := 0
			for _, sg := range byLens[e.LensID] {
				// KJ-R56-002: only a closed, error-free, readable file is
				// recording evidence. An open row that happens to have an
				// end timestamp, or a segment whose close failed, must not
				// count as covered.
				if !sg.Closed || sg.Error != "" {
					continue
				}
				if !segReadable(sg.Path) {
					continue
				}
				if sg.EndMS <= sg.StartMS {
					continue
				}
				intervals = append(intervals, covcontract.Interval{From: sg.StartMS, To: sg.EndMS})
				if sg.StartMS <= anchor && anchor < sg.EndMS {
					anchorReadable = true
				}
				if hasPolicy && sg.EndMS > reqFrom && sg.StartMS < reqTo {
					segCount++
				}
			}
			osg, hasOpen := open[e.LensID]
			openFresh := hasOpen && osg.lastVideoMS > 0 && nowMS-osg.lastVideoMS <= eventCoverageFreshMS

			raw := covcontract.Compute(covcontract.Input{
				RequiredFromMS: e.StartMS, RequiredToMS: e.EndMS, NowMS: nowMS,
				Segments: intervals, OpenStartMS: osg.startMS, OpenLastVideoMS: osg.lastVideoMS,
				OpenFresh: openFresh,
			})
			e.RawCoverageMS = raw.CoveredMS
			switch raw.Status {
			case "full", "pending", "partial", "none":
				e.RawStatus = raw.Status
			default:
				e.RawStatus = "unknown"
			}
			if hasPolicy {
				aq, asrc, areason := anchorFields(*e)
				res := covcontract.Compute(covcontract.Input{
					RequiredFromMS: reqFrom, RequiredToMS: reqTo, NowMS: nowMS,
					PreMS: e.PolicyPreMS, Segments: intervals,
					OpenStartMS: osg.startMS, OpenLastVideoMS: osg.lastVideoMS, OpenFresh: openFresh,
				})
				spans := res.Spans
				if len(spans) > 12 {
					spans = spans[:12]
				}
				available := make([][2]int64, len(spans))
				for j, sp := range spans {
					available[j] = [2]int64{sp.From, sp.To}
				}
				e.Coverage = &store.EventCoverage{
					Status:           res.Status,
					RequiredFromMS:   reqFrom,
					RequiredToMS:     reqTo,
					CoveredMS:        res.CoveredMS,
					RequiredMS:       res.RequiredMS,
					Segments:         segCount,
					PreMS:            e.PolicyPreMS,
					PostMS:           e.PolicyPostMS,
					Missing:          res.Missing,
					MissingTruncated: res.MissingTruncated,
					AvailableSpans:   available,
					FirstAvailableMS: res.FirstAvailableMS,
					PendingUntilMS:   res.PendingUntilMS,
					Gaps:             convertGaps(res.Gaps),
					PendingTailMS:    res.PendingTailMS,
					UnrecoverableMS:  res.UnrecoverableMS,
					PreMissingMS:     res.PreMissingMS,
					PrePendingMS:     res.PrePendingMS,
					PreState:         res.PreState,
					PreOK:            res.PreOK,
					FirstSeenMS:      e.FirstSeenMS,
					LastConfirmMS:    e.LastConfirmMS,
					WritingTail:      res.PendingTailMS > 0,
					AnchorQuality:    aq,
					AnchorSource:     asrc,
					AnchorReason:     areason,
					Evidence:         "index_only",
				}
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
