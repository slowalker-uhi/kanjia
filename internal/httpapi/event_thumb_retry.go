package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// thumbRepairSource tells the page whether a snapshot repair has a real
// recording frame to read (KJ-R52).
type thumbRepairSource struct {
	RawStatus     string `json:"raw_status,omitempty"`
	RawCoverageMS int64  `json:"raw_coverage_ms,omitempty"`
	SpanMS        int64  `json:"span_ms,omitempty"`
	Available     bool   `json:"available"`
}

// thumbRepairResponse is the contract of POST /api/events/{id}/thumb/retry.
// It never carries a local path: only stable machine codes and readable text.
type thumbRepairResponse struct {
	EventID        int64             `json:"event_id"`
	ThumbState     string            `json:"thumb_state"`
	ThumbError     string            `json:"thumb_error,omitempty"`
	ThumbAttempt   int               `json:"thumb_attempt,omitempty"`
	RequestedAtMS  int64             `json:"requested_at_ms"`
	Accepted       bool              `json:"accepted"`
	Reason         string            `json:"reason,omitempty"`
	Code           string            `json:"code,omitempty"`
	Error          string            `json:"error,omitempty"`
	RetryAfterMS   int64             `json:"retry_after_ms,omitempty"`
	SourceCoverage thumbRepairSource `json:"source_coverage"`
}

func sourceCoverageOf(e store.Event) thumbRepairSource {
	span := e.EndMS - e.StartMS
	if span < 0 {
		span = 0
	}
	return thumbRepairSource{
		RawStatus:     e.RawStatus,
		RawCoverageMS: e.RawCoverageMS,
		SpanMS:        span,
		Available:     e.ThumbRepair,
	}
}

// batchThumbParams lists query keys that would turn the endpoint into a batch
// or historical-range operation. Only a single event id in the path is
// accepted (KJ-R52).
var batchThumbParams = []string{
	"ids", "id", "all", "batch", "from", "to", "from_ms", "to_ms", "since",
	"until", "limit", "offset", "lens", "lens_id", "type", "types", "state",
	"thumb_state", "dry_run", "force", "background",
}

// handleEventThumbRetry serves POST /api/events/{id}/thumb/retry: one
// explicit, protected on-demand regeneration of one event's snapshot.
//
// The server re-reads the event and checks its real recording coverage before
// touching the queue: a ready or pending snapshot is answered idempotently, a
// terminal snapshot with a readable anchor frame is moved to pending under a
// CAS attempt and queued once, and an event without usable raw coverage is
// refused with a stable code and never enqueued (KJ-R52).
func (s *Server) handleEventThumbRetry(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, errBadRequest("bad event id"))
		return
	}
	q := r.URL.Query()
	for _, k := range batchThumbParams {
		if q.Has(k) {
			writeErr(w, errBadRequest("快照重新生成只支持单个事件"))
			return
		}
	}
	if r.Body != nil {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		trimmed := strings.TrimSpace(string(body))
		if trimmed != "" && trimmed != "{}" {
			writeErr(w, errBadRequest("快照重新生成只支持单个事件"))
			return
		}
	}
	if s.d.Live == nil {
		writeErr(w, errors.New("runtime is not available"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	ev, err := s.d.Store.GetEvent(ctx, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	events := []store.Event{ev}
	s.annotateEventMedia(ctx, events)
	ev = events[0]
	resp := thumbRepairResponse{
		EventID:        id,
		ThumbState:     ev.ThumbState,
		ThumbError:     ev.ThumbError,
		ThumbAttempt:   ev.ThumbAttempt,
		RequestedAtMS:  ev.ThumbRequestedMS,
		SourceCoverage: sourceCoverageOf(ev),
		RetryAfterMS:   ev.ThumbRetryAfterMS,
	}
	switch ev.ThumbState {
	case thumbStateReady:
		resp.Reason = "already_ready"
		writeJSON(w, http.StatusOK, resp)
		return
	case thumbStatePending:
		resp.Reason = "already_pending"
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if !ev.ThumbRepair {
		resp.Accepted = false
		status := http.StatusConflict
		switch ev.ThumbRepairReason {
		case "source_pending":
			resp.Reason = "source_pending"
			resp.Code = "thumb_source_pending"
			resp.Error = "原始录像还在写入，暂时不能重新生成快照"
		case "coverage_unknown":
			status = http.StatusServiceUnavailable
			resp.Reason = "coverage_unknown"
			resp.Code = "thumb_coverage_unknown"
			resp.Error = "录像索引暂时无法查询，请稍后再试"
		default:
			resp.Reason = "no_source"
			resp.Code = "thumb_no_source"
			resp.Error = "没有可回补的原始画面"
		}
		writeJSON(w, status, resp)
		return
	}
	res, err := s.d.Live.RequestThumbRepair(ctx, id)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			resp.Accepted = false
			resp.Reason = "not_found"
			resp.Code = "not_found"
			resp.Error = "事件不存在"
			writeJSON(w, http.StatusNotFound, resp)
		case errors.Is(err, runtime.ErrThumbRateLimited):
			resp.ThumbState = res.ThumbState
			resp.ThumbError = ev.ThumbError
			resp.ThumbAttempt = res.ThumbAttempt
			resp.RequestedAtMS = res.RequestedAtMS
			resp.Accepted = false
			resp.Reason = "rate_limited"
			resp.Code = "thumb_rate_limited"
			resp.Error = "请求过于频繁，请稍后再试"
			resp.RetryAfterMS = res.RetryAfterMS
			writeJSON(w, http.StatusTooManyRequests, resp)
		case errors.Is(err, runtime.ErrThumbQueueFull):
			resp.ThumbState = res.ThumbState
			resp.ThumbAttempt = res.ThumbAttempt
			resp.RequestedAtMS = res.RequestedAtMS
			resp.Accepted = false
			resp.Reason = "queue_full"
			resp.Code = "thumb_queue_full"
			resp.Error = "快照生成队列已满，请稍后再试"
			resp.RetryAfterMS = res.RetryAfterMS
			writeJSON(w, http.StatusServiceUnavailable, resp)
		default:
			writeErr(w, err)
		}
		return
	}
	resp.ThumbState = res.ThumbState
	resp.ThumbAttempt = res.ThumbAttempt
	resp.RequestedAtMS = res.RequestedAtMS
	resp.Accepted = res.Accepted
	resp.Reason = res.Reason
	resp.RetryAfterMS = res.RetryAfterMS
	if res.Accepted {
		who := "unknown"
		if p, ok := principalFrom(ctx); ok && p.Username != "" {
			who = p.Username
		}
		_ = s.d.Store.Audit(r.Context(), who, "events.thumb_retry",
			fmt.Sprintf("event=%d attempt=%d", id, res.ThumbAttempt),
			clientIP(r, s.d.Cfg.HTTP.TrustProxy))
		writeJSON(w, http.StatusAccepted, resp)
		return
	}
	switch res.Reason {
	case "already_ready", "already_pending":
		writeJSON(w, http.StatusOK, resp)
	default:
		resp.Code = "thumb_repair_not_accepted"
		resp.Error = "快照任务当前无法接受请求"
		writeJSON(w, http.StatusConflict, resp)
	}
}
