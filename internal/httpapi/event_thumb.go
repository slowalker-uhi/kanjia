package httpapi

import (
	"io"
	"os"

	"kanjia/internal/store"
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

// checkThumbFile verifies the thumbnail file is a readable JPEG. It returns
// ok, or a stable reason code (file_missing / file_unreadable).
func checkThumbFile(path string) (bool, string) {
	if path == "" {
		return false, "file_missing"
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() < 3 {
		return false, "file_missing"
	}
	f, err := os.Open(path)
	if err != nil {
		return false, "file_missing"
	}
	defer f.Close()
	var head [3]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return false, "file_unreadable"
	}
	if head[0] != 0xFF || head[1] != 0xD8 || head[2] != 0xFF {
		return false, "file_unreadable"
	}
	return true, ""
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

// annotateThumbRepair derives whether the on-demand single-event snapshot
// repair is offered for this event (KJ-R52). It never changes the persisted
// row: only a terminal snapshot (unavailable/missing/failed) whose event start
// frame is covered by a readable segment can be regenerated. Legacy rows with
// no usable source get an explicit reason instead of a button.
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
	switch {
	case anchorReadable:
		e.ThumbRepair = true
	case e.RawStatus == "pending":
		e.ThumbRepairReason = "source_pending"
	case e.RawStatus == "unknown" || e.RawStatus == "":
		e.ThumbRepairReason = "coverage_unknown"
	default:
		e.ThumbRepairReason = "no_source"
	}
}
