package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// thumbRepairSource tells the page which real source can provide a snapshot
// frame and what is known about its time mapping (KJ-R52/KJ-R53). It never
// carries a local path.
type thumbRepairSource struct {
	RawStatus        string `json:"raw_status,omitempty"`
	RawCoverageMS    int64  `json:"raw_coverage_ms,omitempty"`
	SpanMS           int64  `json:"span_ms,omitempty"`
	Available        bool   `json:"available"`
	AnchorMS         int64  `json:"anchor_ms,omitempty"`
	ClipState        string `json:"clip_state,omitempty"`
	ClipPlayable     bool   `json:"clip_playable,omitempty"`
	ClipTimeVerified bool   `json:"clip_time_verified,omitempty"`
	ClipAnchorMS     int64  `json:"clip_anchor_ms,omitempty"`
	ClipActualFromMS int64  `json:"clip_actual_from_ms,omitempty"`
	ClipActualToMS   int64  `json:"clip_actual_to_ms,omitempty"`
	RepresentativeOK bool   `json:"representative_available,omitempty"`
}

// thumbRepairResponse is the contract of POST /api/events/{id}/thumb/retry.
// It never carries a local path: only stable machine codes and readable text.
type thumbRepairResponse struct {
	EventID             int64             `json:"event_id"`
	ThumbState          string            `json:"thumb_state"`
	ThumbError          string            `json:"thumb_error,omitempty"`
	ThumbAttempt        int               `json:"thumb_attempt,omitempty"`
	RequestedAtMS       int64             `json:"requested_at_ms"`
	Accepted            bool              `json:"accepted"`
	Reason              string            `json:"reason,omitempty"`
	Code                string            `json:"code,omitempty"`
	Error               string            `json:"error,omitempty"`
	RetryAfterMS        int64             `json:"retry_after_ms,omitempty"`
	Mode                string            `json:"mode,omitempty"`
	SourceCapability    string            `json:"source_capability,omitempty"`
	SourceReason        string            `json:"source_reason,omitempty"`
	ThumbSourceType     string            `json:"thumb_source_type,omitempty"`
	FrameTimeQuality    string            `json:"frame_time_quality,omitempty"`
	ThumbRepresentative bool              `json:"thumb_representative,omitempty"`
	SourceCoverage      thumbRepairSource `json:"source_coverage"`
}

func sourceCoverageOf(e store.Event, mode string) thumbRepairSource {
	span := e.EndMS - e.StartMS
	if span < 0 {
		span = 0
	}
	clipPlayable := e.ClipState == "ready" || e.ClipState == "partial"
	clipTimeVerified := e.SourceCapability == sourceCapabilityClipAnchor
	avail := e.ThumbRepair
	if mode == "representative" {
		avail = e.ThumbRepresentativeOffered
	}
	return thumbRepairSource{
		RawStatus:        e.RawStatus,
		RawCoverageMS:    e.RawCoverageMS,
		SpanMS:           span,
		Available:        avail,
		AnchorMS:         canonicalAnchorMS(e),
		ClipState:        e.ClipState,
		ClipPlayable:     clipPlayable,
		ClipTimeVerified: clipTimeVerified,
		ClipAnchorMS:     e.ClipAnchorMS,
		ClipActualFromMS: e.ClipActualFromMS,
		ClipActualToMS:   e.ClipActualToMS,
		RepresentativeOK: e.ThumbRepresentativeOffered,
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

type thumbRepairRequest struct {
	Mode string `json:"mode"`
}

// parseThumbRepairBody accepts an empty body, {} or {"mode":"anchor"} as the
// default anchor repair, and only {"mode":"representative"} as the explicit
// legacy cover action. Unknown fields, oversized bodies and batch shapes are
// rejected (KJ-R53).
func parseThumbRepairBody(r *http.Request) (string, error) {
	if r.Body == nil {
		return "anchor", nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096+1))
	if err != nil {
		return "", errBadRequest("读取请求失败")
	}
	if len(body) > 4096 {
		return "", errBadRequest("请求体过大")
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "{}" {
		return "anchor", nil
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()
	var req thumbRepairRequest
	if err := dec.Decode(&req); err != nil {
		return "", errBadRequest("快照重新生成只支持单个事件，且只接受 mode 字段")
	}
	if dec.More() {
		return "", errBadRequest("快照重新生成只支持单个事件，且只接受 mode 字段")
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "", "anchor":
		return "anchor", nil
	case "representative":
		return "representative", nil
	default:
		return "", errBadRequest("mode 必须是 anchor 或 representative")
	}
}

// handleEventThumbRetry serves POST /api/events/{id}/thumb/retry: one
// explicit, protected on-demand regeneration of one event's snapshot.
//
// The server re-reads the event and checks its real source coverage before
// touching the queue: a ready or pending snapshot is answered idempotently, a
// terminal snapshot with a real raw anchor or trustworthy clip anchor is moved
// to pending under a CAS attempt and queued once. The default anchor request
// never downgrades to a representative cover; that is a separate explicit mode
// for legacy clips without trustworthy time metadata (KJ-R52/KJ-R53).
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
	mode, berr := parseThumbRepairBody(r)
	if berr != nil {
		writeErr(w, berr)
		return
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
		EventID:             id,
		ThumbState:          ev.ThumbState,
		ThumbError:          ev.ThumbError,
		ThumbAttempt:        ev.ThumbAttempt,
		RequestedAtMS:       ev.ThumbRequestedMS,
		Mode:                mode,
		SourceCapability:    ev.SourceCapability,
		SourceReason:        ev.SourceReason,
		ThumbSourceType:     ev.ThumbSourceType,
		FrameTimeQuality:    ev.FrameTimeQuality,
		ThumbRepresentative: ev.ThumbRepresentative,
		SourceCoverage:      sourceCoverageOf(ev, mode),
		RetryAfterMS:        ev.ThumbRetryAfterMS,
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
	if mode == "anchor" && !ev.ThumbRepair {
		resp.Accepted = false
		status := http.StatusConflict
		switch ev.ThumbRepairReason {
		case sourceReasonSourcePending:
			resp.Reason = "source_pending"
			resp.Code = "thumb_source_pending"
			resp.Error = "原始录像还在写入，暂时不能重新生成快照"
		case sourceReasonCoverageUnknown:
			status = http.StatusServiceUnavailable
			resp.Reason = "coverage_unknown"
			resp.Code = "thumb_coverage_unknown"
			resp.Error = "录像索引暂时无法查询，请稍后再试"
		case sourceReasonClipPending:
			resp.Reason = "clip_pending"
			resp.Code = "thumb_clip_pending"
			resp.Error = "事件短片还在生成，稍后再试"
		case sourceReasonRepresentativeRequired:
			resp.Reason = "representative_required"
			resp.Code = "thumb_representative_required"
			resp.Error = "原始录像没有可回补的帧；可从事件短片生成代表封面（非触发时刻）"
		default:
			resp.Reason = "no_source"
			resp.Code = "thumb_no_source"
			resp.Error = "没有可回补的原始画面"
		}
		writeJSON(w, status, resp)
		return
	}
	if mode == "representative" && !ev.ThumbRepresentativeOffered {
		resp.Accepted = false
		status := http.StatusConflict
		switch {
		case ev.ClipState == thumbStatePending:
			resp.Reason = "clip_pending"
			resp.Code = "thumb_clip_pending"
			resp.Error = "事件短片还在生成，稍后再试"
		default:
			resp.Reason = "no_clip_source"
			resp.Code = "thumb_no_clip_source"
			resp.Error = "该事件没有可生成代表封面的短片"
		}
		writeJSON(w, status, resp)
		return
	}
	res, err := s.d.Live.RequestThumbRepairMode(ctx, id, mode)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			resp.Accepted = false
			resp.Reason = "not_found"
			resp.Code = "not_found"
			resp.Error = "事件不存在"
			writeJSON(w, http.StatusNotFound, resp)
		case errors.Is(err, runtime.ErrThumbBadMode):
			writeErr(w, errBadRequest("mode 必须是 anchor 或 representative"))
		case errors.Is(err, runtime.ErrThumbRateLimited):
			resp.ThumbState = res.ThumbState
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
			fmt.Sprintf("event=%d attempt=%d mode=%s", id, res.ThumbAttempt, mode),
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

// handleEventThumbReselect requests a new cover for an event whose cover is
// already ready (for example an empty scene). The old cover stays until the
// new candidate is validated and published (KJ-R58-004).
func (s *Server) handleEventThumbReselect(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, errBadRequest("bad event id"))
		return
	}
	if s.d.Live == nil {
		writeErr(w, errors.New("runtime is not available"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, err := s.d.Live.RequestThumbReselect(ctx, id)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeErr(w, errNotFound("event not found"))
		case errors.Is(err, runtime.ErrThumbRateLimited):
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"ok": false, "accepted": false, "reason": "rate_limited",
				"retry_after_ms": res.RetryAfterMS, "thumb_state": res.ThumbState,
			})
		case errors.Is(err, runtime.ErrThumbQueueFull):
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"ok": false, "accepted": false, "reason": "queue_full",
				"retry_after_ms": res.RetryAfterMS, "thumb_state": res.ThumbState,
			})
		default:
			writeErr(w, err)
		}
		return
	}
	if res.Accepted {
		who := "unknown"
		if p, ok := principalFrom(ctx); ok && p.Username != "" {
			who = p.Username
		}
		_ = s.d.Store.Audit(r.Context(), who, "events.thumb_reselect",
			fmt.Sprintf("event=%d attempt=%d", id, res.ThumbAttempt),
			clientIP(r, s.d.Cfg.HTTP.TrustProxy))
		writeJSON(w, http.StatusAccepted, map[string]any{
			"ok": true, "accepted": true, "event_id": id, "thumb_state": res.ThumbState,
			"thumb_attempt": res.ThumbAttempt, "requested_at_ms": res.RequestedAtMS,
		})
		return
	}
	status := http.StatusConflict
	if res.Reason == "not_ready" || res.Reason == "already_pending" {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{
		"ok": false, "accepted": false, "event_id": id, "reason": res.Reason,
		"thumb_state": res.ThumbState,
	})
}
