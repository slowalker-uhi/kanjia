package httpapi

import (
	"context"
	"strings"
	"time"

	"kanjia/internal/covcontract"
	"kanjia/internal/covinput"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// readableFile reports whether path is a regular, non-empty, openable file.
// The implementation lives in covinput so the online API and the read-only
// coverage diagnostics use the exact same eligibility rule (KJ-R57-003).
func readableFile(path string) bool { return covinput.ReadableFile(path) }

// recordingRoots returns the configured recording/archive roots. Segment
// paths outside these roots are never counted as coverage evidence.
func (s *Server) recordingRoots() []string {
	var roots []string
	if s.d.Cfg.Storage.RecordingsDir != "" {
		roots = append(roots, s.d.Cfg.Storage.RecordingsDir)
	}
	if s.d.Cfg.Storage.ArchiveDir != "" {
		roots = append(roots, s.d.Cfg.Storage.ArchiveDir)
	}
	return roots
}

// openLensStats returns the recorder writer state snapshot in the canonical
// form shared with the diagnostics.
func (s *Server) openLensStats() map[string]covinput.OpenStat {
	open := map[string]covinput.OpenStat{}
	if s.d.Live == nil {
		return open
	}
	for _, rs := range s.d.Live.RecorderStats() {
		if rs.Open && rs.StartMS > 0 {
			open[rs.Lens] = covinput.OpenStat{StartMS: rs.StartMS, LastVideoMS: rs.LastVideoMS}
		}
	}
	return open
}

// annotateEventMedia fills the non-persistent media fields of events from the
// real recording index and the files on disk. The policy window verdict comes
// from the shared interval contract (internal/covcontract): readable closed
// segments cover half-open intervals, a fresh open writer may extend only the
// trailing gap from its own start, and every other gap is unrecoverable even
// while the writer is healthy. The canonical input (eligibility, roots,
// readability, open writer state, window construction) is assembled by
// internal/covinput, the same code the read-only diagnostics call.
func (s *Server) annotateEventMedia(ctx context.Context, events []store.Event) []covinput.EventMedia {
	if len(events) == 0 {
		return nil
	}
	nowMS := time.Now().UnixMilli()
	ems := covinput.Build(ctx, events, covinput.Options{
		Segments: s.d.Store.SegmentsBetween,
		Open:     s.openLensStats(),
		Roots:    s.recordingRoots(),
		NowMS:    nowMS,
	})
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
	for i := range events {
		e := &events[i]
		em := ems[i]
		e.MediaFingerprint = em.Fingerprint
		if em.LensErr {
			e.RawStatus = "unknown"
			if em.HasPolicy || em.HasEvidence {
				e.Coverage = &store.EventCoverage{
					Status:         "unknown",
					RequiredFromMS: em.ReqFrom,
					RequiredToMS:   em.ReqTo,
					RequiredMS:     em.ReqTo - em.ReqFrom,
					PreMS:          e.PolicyPreMS,
					PostMS:         e.PolicyPostMS,
					FirstSeenMS:    e.FirstSeenMS,
					LastConfirmMS:  e.LastConfirmMS,
					Reason:         "查询录像索引失败",
					AnchorQuality:  em.AnchorQuality,
					AnchorSource:   em.AnchorSource,
					AnchorReason:   em.AnchorReason,
					PreState:       "unknown",
					Evidence:       "unknown",
				}
			}
		} else {
			e.RawCoverageMS = em.RawResult.CoveredMS
			switch em.RawResult.Status {
			case "full", "pending", "partial", "none":
				e.RawStatus = em.RawResult.Status
			default:
				e.RawStatus = "unknown"
			}
			if em.HasPolicy && em.PolicyResult != nil {
				res := em.PolicyResult
				spans := res.Spans
				if len(spans) > 12 {
					spans = spans[:12]
				}
				preFrom, preTo, preTotal := preSavedCoverage(em.Segments, em.ReqFrom, e.FirstSeenMS)
				e.Coverage = &store.EventCoverage{
					Status:           res.Status,
					RequiredFromMS:   em.ReqFrom,
					RequiredToMS:     em.ReqTo,
					CoveredMS:        res.CoveredMS,
					RequiredMS:       res.RequiredMS,
					Segments:         em.PolicySegCount,
					PreMS:            e.PolicyPreMS,
					PostMS:           e.PolicyPostMS,
					Missing:          res.Missing,
					MissingTruncated: res.MissingTruncated,
					AvailableSpans:   spans,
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
					AnchorQuality:    em.AnchorQuality,
					AnchorSource:     em.AnchorSource,
					AnchorReason:     em.AnchorReason,
					Evidence:         "index_only",
					PreSavedFromMS:   preFrom,
					PreSavedToMS:     preTo,
					PreSavedMS:       preTotal,
				}
			}
			if e.Coverage == nil && em.HasEvidence && em.EvidenceResult != nil {
				res := em.EvidenceResult
				spans := res.Spans
				if len(spans) > 12 {
					spans = spans[:12]
				}
				e.Coverage = &store.EventCoverage{
					Status:           res.Status,
					RequiredFromMS:   res.RequiredFromMS,
					RequiredToMS:     res.RequiredToMS,
					CoveredMS:        res.CoveredMS,
					RequiredMS:       res.RequiredMS,
					Missing:          res.Missing,
					MissingTruncated: res.MissingTruncated,
					AvailableSpans:   spans,
					FirstAvailableMS: res.FirstAvailableMS,
					PendingUntilMS:   res.PendingUntilMS,
					Gaps:             convertGaps(res.Gaps),
					PendingTailMS:    res.PendingTailMS,
					UnrecoverableMS:  res.UnrecoverableMS,
					PreMissingMS:     res.PreMissingMS,
					PrePendingMS:     res.PrePendingMS,
					PreState:         res.PreState,
					PreOK:            res.PreOK,
					WritingTail:      res.PendingTailMS > 0,
					AnchorQuality:    em.AnchorQuality,
					AnchorSource:     em.AnchorSource,
					AnchorReason:     em.AnchorReason,
					Evidence:         "index_only",
				}
			}
		}
		if e.Coverage == nil && e.PolicyMode == "" && (e.Type == "person" || e.Type == "vehicle" || e.Type == "pet") {
			e.Coverage = &store.EventCoverage{Status: "unknown", Historical: true, Reason: "历史策略窗口未知"}
		}
		rawMediaContract(e, em, nowMS, s.d.Cfg.Storage.RetainDays)
		e.ClipState = clipStateOf(*e)
		annotateThumb(e)
		clipPlayable := e.ClipState == "ready" || e.ClipState == "partial"
		clipTimeVerified := e.ClipStatus == "ready" &&
			e.ClipActualFromMS > 0 && e.ClipActualToMS > e.ClipActualFromMS &&
			e.ClipAnchorMS >= e.ClipActualFromMS && e.ClipAnchorMS < e.ClipActualToMS &&
			e.ClipDurationMS > 0 &&
			abs64((e.ClipActualToMS-e.ClipActualFromMS)-e.ClipDurationMS) <= 1500 &&
			e.ClipSource != "" && e.ClipAnchorMS == em.AnchorMS
		annotateThumbSource(e, em.AnchorReadable, clipPlayable, clipTimeVerified)
		annotateThumbRepair(e, em.AnchorReadable, nowMS)
	}
	s.annotateOutageGaps(ctx, events)
	return ems
}

// annotateOutageGaps rewrites the reason of coverage gaps that fall inside a
// recorded camera_offline alert window (KJ-R64-007). The gap itself is real —
// no frames were produced while the camera was offline — but the operator must
// be able to tell a camera outage from a recorder that lost an existing file.
// One batched alert query per annotate call; never a query per event card.
func (s *Server) annotateOutageGaps(ctx context.Context, events []store.Event) {
	var minFrom, maxTo int64
	for i := range events {
		cov := events[i].Coverage
		if cov == nil {
			continue
		}
		for _, g := range cov.Gaps {
			if g.Kind != "unrecoverable" || g.To <= g.From {
				continue
			}
			if minFrom == 0 || g.From < minFrom {
				minFrom = g.From
			}
			if g.To > maxTo {
				maxTo = g.To
			}
		}
	}
	if minFrom == 0 || maxTo <= minFrom {
		return
	}
	windows, err := s.d.Store.AlertWindowsBetween(ctx, runtime.AlertCameraOffline, minFrom, maxTo)
	if err != nil || len(windows) == 0 {
		return
	}
	for i := range events {
		e := &events[i]
		if e.Coverage == nil || len(e.Coverage.Gaps) == 0 || e.LensID == "" {
			continue
		}
		cam, _, _ := strings.Cut(e.LensID, "#")
		if cam == "" {
			continue
		}
		for gi := range e.Coverage.Gaps {
			g := &e.Coverage.Gaps[gi]
			if g.Kind != "unrecoverable" {
				continue
			}
			for _, w := range windows {
				if w.Subject != cam {
					continue
				}
				end := w.ResolvedMS
				if end == 0 {
					end = w.LastMS
				}
				if g.From < end && g.To > w.FirstMS {
					g.Reason = "camera_offline"
					break
				}
			}
		}
	}
}

// rawMediaContract fills the explainable raw-media fields (KJ-R58-003).
// raw_status is a coverage classification ("none" only means the required
// window has no qualified readable coverage); raw_media_state and
// raw_reason_code say what actually happened, based on the recorded intent,
// the eligibility counts of the lens and the policy result.
func rawMediaContract(e *store.Event, em covinput.EventMedia, nowMS int64, retainDays int) {
	if e.Coverage == nil {
		e.Coverage = &store.EventCoverage{}
	}
	cov := e.Coverage
	cov.RecordingIntent = e.RecordIntent
	cov.EventAnchorMS = em.AnchorMS
	// apply is the single place that writes the typed raw decision: the
	// coverage block and the event's top-level raw_media_state/raw_reason_code
	// can never disagree (KJ-R64-007).
	apply := func(level, state, reason string) {
		cov.RawEvidenceLevel = level
		cov.RawMediaState = state
		cov.RawReasonCode = reason
		e.RawMediaState = state
		e.RawReasonCode = reason
	}
	if em.LensErr || e.RawStatus == "unknown" {
		apply("unknown", "unknown", "query_failed")
		return
	}
	switch e.RawStatus {
	case "full":
		apply("index_only", "available", "ok")
		return
	case "partial":
		apply("index_only", "partial", "partial")
		return
	case "pending":
		apply("index_only", "writing", "writing")
		return
	}
	expired := func() bool {
		if retainDays <= 0 || e.EndMS <= 0 {
			return false
		}
		return nowMS-e.EndMS > int64(retainDays)*24*3600*1000
	}
	// The event's direct window is uncovered. Explain why from the recorded
	// obligation, eligibility of the lens and the applied window result
	// (KJ-R59-005): never turn a legacy row into "record disabled".
	uncovered := func(hasWindow bool) {
		switch e.RecordIntent {
		case "none":
			apply("none", "blocked", "record_disabled")
			return
		case "":
			apply("none", "unknown", "unknown")
			return
		}
		if hasWindow {
			if em.HasPolicy && em.PolicyResult != nil && em.PolicyResult.PendingTailMS > 0 {
				apply("none", "writing", "writing")
				return
			}
			if em.HasEvidence && em.EvidenceResult != nil && em.EvidenceResult.PendingTailMS > 0 {
				apply("none", "writing", "writing")
				return
			}
		}
		if expired() {
			apply("none", "expired", "expired")
			return
		}
		if em.Eligibility.Total > 0 && em.Eligibility.Readable == 0 {
			apply("none", "missing", "file_missing")
			return
		}
		if em.Eligibility.Readable > 0 {
			apply("none", "missing", "no_overlap")
			return
		}
		apply("none", "missing", "not_recorded")
	}
	if em.HasPolicy || em.HasEvidence {
		uncovered(true)
		return
	}
	uncovered(false)
}

// annotateEventLight fills the lifecycle fields that need no recording-index
// lookup: clip and snapshot state derived from the row and the files on disk.
// Used for SSE pushes so a live card matches the list API without a DB query.
func annotateEventLight(e *store.Event) {
	if e == nil {
		return
	}
	// A light event has no recording-index lookup, so it must still carry a
	// typed raw state instead of an empty one: a missing answer is unknown,
	// never "not recorded" (KJ-R64-007).
	if e.RawMediaState == "" {
		switch e.RawStatus {
		case "full":
			e.RawMediaState, e.RawReasonCode = "available", "ok"
		case "partial":
			e.RawMediaState, e.RawReasonCode = "partial", "partial"
		case "pending":
			e.RawMediaState, e.RawReasonCode = "writing", "writing"
		default:
			e.RawMediaState, e.RawReasonCode = "unknown", "unknown"
		}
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
	return covinput.PolicyWindow(e)
}

// preSavedCoverage returns the first merged readable interval and total saved
// coverage inside the pre-roll window [reqFrom, firstSeen). It uses the full
// eligible segment list, never the truncated AvailableSpans, so the UI can
// tell whether there is real saved pre-roll to jump to (KJ-R57-002).
func preSavedCoverage(segs []store.Segment, reqFrom, firstSeen int64) (from, to, total int64) {
	if firstSeen <= reqFrom {
		return 0, 0, 0
	}
	ivs := make([]covcontract.Interval, 0, len(segs))
	for _, sg := range segs {
		if sg.EndMS > reqFrom && sg.StartMS < firstSeen {
			ivs = append(ivs, covcontract.Interval{From: sg.StartMS, To: sg.EndMS})
		}
	}
	spans := covcontract.Normalize(ivs, reqFrom, firstSeen)
	if len(spans) == 0 {
		return 0, 0, 0
	}
	for _, sp := range spans {
		total += sp.To - sp.From
	}
	return spans[0].From, spans[0].To, total
}
