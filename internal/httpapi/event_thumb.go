package httpapi

import (
	"kanjia/internal/store"
	"kanjia/internal/thumbverify"
)

// Snapshot state words the events page renders (KJ-R51). They are a view of
// the persisted lifecycle (pending/ready/unavailable/failed) plus the real
// file check on disk, which can turn a ready row into missing or failed.
const (
	thumbStateReady       = "ready"
	thumbStatePending     = "pending"
	thumbStateUnavailable = "unavailable"
	thumbStateFailed      = "failed"
	thumbStateMissing     = "missing"
)

// Source capability words derived by the server (KJ-R53).
const (
	sourceCapabilityRawAnchor      = "raw_anchor"
	sourceCapabilityClipAnchor     = "clip_anchor"
	sourceCapabilityRepresentative = "clip_representative"
	sourceCapabilityNone           = "none"

	sourceReasonAvailable              = "available"
	sourceReasonRepresentativeRequired = "representative_required"
	sourceReasonClipPending            = "clip_pending"
	sourceReasonSourcePending          = "source_pending"
	sourceReasonCoverageUnknown        = "coverage_unknown"
	sourceReasonNoSource               = "no_source"

	frameTimeCaptured       = "captured_trigger_frame"
	frameTimeAnchorVerified = "anchor_verified"
	frameTimeRepresentative = "representative_not_trigger_time"
	frameTimeUnknown        = "unknown"
)

// checkThumbFile is the cheap list/SSE check: a regular file in the allowed
// size range with the JPEG marker bytes. It never claims the whole image
// decodes; full validation happens when a snapshot is published or repaired.
func checkThumbFile(path string) (bool, string) {
	ok, why := thumbverify.CheckFileCheap(path)
	if ok {
		return true, ""
	}
	if why == thumbverify.ReasonFileMissing {
		return false, "file_missing"
	}
	return false, "file_unreadable"
}

// thumbStateOf maps the persisted snapshot lifecycle plus the file on disk to
// the state the page shows. An empty persisted state is a legacy row: fall
// back to the old file check so old events keep showing their covers.
func thumbStateOf(e store.Event) (state, reason string) {
	switch e.ThumbState {
	case thumbStatePending, thumbStateUnavailable, thumbStateFailed:
		return e.ThumbState, e.ThumbError
	case thumbStateReady:
		if e.ThumbPath == "" {
			return thumbStateMissing, "file_missing"
		}
	case "":
		if e.ThumbPath == "" {
			return thumbStateUnavailable, "source_frame_expired"
		}
	default:
		if e.ThumbPath == "" {
			return thumbStateUnavailable, e.ThumbError
		}
	}
	ok, why := checkThumbFile(e.ThumbPath)
	if ok {
		return thumbStateReady, ""
	}
	if why == "file_unreadable" {
		return thumbStateFailed, why
	}
	return thumbStateMissing, why
}

// annotateThumb fills the derived snapshot fields on the event copy handed
// to the API. The persisted columns are never rewritten here.
func annotateThumb(e *store.Event) {
	st, reason := thumbStateOf(*e)
	e.ThumbState = st
	if reason != "" {
		e.ThumbError = reason
	} else if st == thumbStateReady {
		e.ThumbError = ""
	}
}

// annotateThumbProvenance describes the snapshot that is currently published:
// its source type and the quality of its frame time. It does not look at any
// file or recording index.
func annotateThumbProvenance(e *store.Event) {
	e.ThumbSourceType = e.ThumbSource
	e.ThumbRepresentative = e.ThumbSource == "event_clip_representative"
	switch {
	case e.ThumbState != thumbStateReady:
		e.FrameTimeQuality = frameTimeUnknown
	case e.ThumbSource == "trigger_frame":
		if e.ThumbFrameMS > 0 {
			e.FrameTimeQuality = frameTimeCaptured
		} else {
			e.FrameTimeQuality = frameTimeUnknown
		}
	case e.ThumbSource == "raw_segment" || e.ThumbSource == "clip_anchor":
		if e.ThumbFrameMS > 0 {
			e.FrameTimeQuality = frameTimeAnchorVerified
		} else {
			e.FrameTimeQuality = frameTimeUnknown
		}
	case e.ThumbSource == "event_clip_representative":
		e.FrameTimeQuality = frameTimeRepresentative
	default:
		// Legacy rows without a recorded source cannot claim trigger time.
		e.FrameTimeQuality = frameTimeUnknown
	}
}

// canonicalAnchorMS is the event anchor used by the server-side source
// decision: persisted clip anchor, else tracker first-seen, else start.
func canonicalAnchorMS(e store.Event) int64 {
	if e.ClipAnchorMS > 0 {
		return e.ClipAnchorMS
	}
	if e.FirstSeenMS > 0 {
		return e.FirstSeenMS
	}
	return e.StartMS
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// annotateThumbSource derives the dual-source capability and the frame-time
// quality of the published snapshot (KJ-R53). raw_anchor requires a readable
// segment that strictly covers the canonical anchor; clip_anchor requires a
// completed clip with complete, consistent time metadata whose actual interval
// contains the anchor; clip_representative is a playable clip without
// trustworthy trigger-time metadata and is never used by the default repair.
func annotateThumbSource(e *store.Event, anchorReadable, clipPlayable, clipTimeVerified bool) {
	e.SourceCapability = sourceCapabilityNone
	e.SourceReason = sourceReasonNoSource
	switch {
	case anchorReadable:
		e.SourceCapability = sourceCapabilityRawAnchor
		e.SourceReason = sourceReasonAvailable
	case clipPlayable && clipTimeVerified:
		e.SourceCapability = sourceCapabilityClipAnchor
		e.SourceReason = sourceReasonAvailable
	case clipPlayable:
		e.SourceCapability = sourceCapabilityRepresentative
		e.SourceReason = sourceReasonRepresentativeRequired
	case e.ClipState == thumbStatePending:
		e.SourceReason = sourceReasonClipPending
	case e.RawStatus == "pending":
		e.SourceReason = sourceReasonSourcePending
	case e.RawStatus == "unknown" || e.RawStatus == "":
		e.SourceReason = sourceReasonCoverageUnknown
	}
	annotateThumbProvenance(e)
	e.ThumbRepresentativeOffered = false
	if e.ClipState == "ready" || e.ClipState == "partial" {
		if e.SourceCapability == sourceCapabilityRepresentative {
			e.ThumbRepresentativeOffered = true
		}
	}
}

// annotateThumbRepair derives whether the on-demand single-event snapshot
// repair is offered for this event (KJ-R52/KJ-R53). It never changes the
// persisted row: only a terminal snapshot (unavailable/missing/failed) with a
// real raw anchor or trustworthy clip anchor can be regenerated. Legacy rows
// without trustworthy metadata get an explicit reason (or the separate
// representative action) instead of the default button.
func annotateThumbRepair(e *store.Event, anchorReadable bool, nowMS int64) {
	e.ThumbRepair = false
	e.ThumbRepairReason = ""
	e.ThumbRetryAfterMS = 0
	switch e.ThumbState {
	case thumbStateUnavailable, thumbStateMissing, thumbStateFailed:
	default:
		return
	}
	if e.ThumbRequestedMS > 0 {
		if remain := e.ThumbRequestedMS + store.ThumbRetryCooldownMS - nowMS; remain > 0 {
			e.ThumbRetryAfterMS = remain
		}
	}
	if e.SourceCapability == "" {
		// Light annotation path without source derivation: keep the R52 rule.
		if anchorReadable {
			e.ThumbRepair = true
			return
		}
		switch {
		case e.RawStatus == "pending":
			e.ThumbRepairReason = sourceReasonSourcePending
		case e.RawStatus == "unknown" || e.RawStatus == "":
			e.ThumbRepairReason = sourceReasonCoverageUnknown
		default:
			e.ThumbRepairReason = sourceReasonNoSource
		}
		return
	}
	switch e.SourceCapability {
	case sourceCapabilityRawAnchor, sourceCapabilityClipAnchor:
		e.ThumbRepair = true
		return
	case sourceCapabilityRepresentative:
		e.ThumbRepairReason = sourceReasonRepresentativeRequired
		e.ThumbRepresentativeOffered = true
		return
	}
	e.ThumbRepairReason = e.SourceReason
	if e.ThumbRepairReason == "" || e.ThumbRepairReason == sourceReasonAvailable {
		e.ThumbRepairReason = sourceReasonNoSource
	}
}
