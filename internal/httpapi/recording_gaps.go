package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kanjia/internal/store"
)

// Recording gap classification (KJ-R65-003). A gap is a stretch inside the
// requested window where no indexed segment exists. The API never guesses a
// cause: it reports only what the runtime itself recorded for this lens
// (lens_state_events), an overlapping camera_offline alert (related, never
// confirmed), the lens policy, or the storage gates. Anything else is unknown.
const (
	gapDefaultWindowMS = int64(24 * time.Hour / time.Millisecond)
	gapMergeMS         = int64(5 * 60 * 1000) // same mergeGap as handleTimeline
	gapMinReportMS     = int64(30 * 1000)     // shorter gaps are noise
	// gapEvidenceLookbackMS lets a gap that starts at the window edge inherit
	// the state the lens was already in (a no_source_frames row written a few
	// seconds before `from`).
	gapEvidenceLookbackMS = int64(10 * 60 * 1000)
	gapSegmentLimit       = 2000
	// gapAlertCameraOffline is the alert kind raised by the runtime for a
	// camera that stopped delivering (runtime.AlertCameraOffline).
	gapAlertCameraOffline = "camera_offline"
)

type gapSpan struct {
	StartMS        int64  `json:"start_ms"`
	EndMS          int64  `json:"end_ms"`
	GapMS          int64  `json:"gap_ms"`
	Kind           string `json:"kind"`
	Label          string `json:"label"`
	Evidence       string `json:"evidence"`
	Confidence     string `json:"confidence"`
	Detail         string `json:"detail"`
	PrevPlayableMS *int64 `json:"prev_playable_ms"`
	NextPlayableMS *int64 `json:"next_playable_ms"`
}

type lensStateView struct {
	Lens        string `json:"lens"`
	State       string `json:"state"`
	Reason      string `json:"reason"`
	AtMS        int64  `json:"at_ms"`
	LastFrameMS int64  `json:"last_frame_ms"`
	Gen         int64  `json:"gen"`
	Evidence    string `json:"evidence"`
	Mode        string `json:"mode"`
	Detail      string `json:"detail"`
}

// handleRecordingGaps answers GET /api/recordings/gaps.
func (s *Server) handleRecordingGaps(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lensID := strings.TrimSpace(q.Get("lens"))
	if lensID == "" {
		writeErr(w, errBadRequest("缺少 lens 参数"))
		return
	}
	from, to, rerr := parseRecordingRange(q.Get("from"), q.Get("to"))
	if rerr != nil {
		writeErr(w, rerr)
		return
	}
	if to == 0 {
		to = time.Now().UnixMilli()
	}
	if from == 0 {
		from = to - gapDefaultWindowMS
	}
	if to <= from {
		writeErr(w, errBadRequest("时间范围无效：结束时间必须晚于开始时间"))
		return
	}
	if to-from > maxRecordingQuerySpanMS {
		writeErr(w, errBadRequest("时间范围过大：一次最多查询 26 小时"))
		return
	}
	ctx := r.Context()
	segs, err := s.d.Store.ListSegments(ctx, store.SegmentRange{
		LensID: lensID, FromMS: from, ToMS: to, Limit: gapSegmentLimit,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	playable := mergePlayableSpans(segs, from, to)
	gaps := gapsBetween(playable, from, to)

	// Camera-level evidence: camera_offline alerts of the camera this lens
	// belongs to. Subject is the camera id, i.e. the lens id before '#'.
	cameraID, _, _ := strings.Cut(lensID, "#")
	alerts, aerr := s.d.Store.AlertWindowsBetween(ctx, gapAlertCameraOffline, from, to)
	if aerr != nil {
		writeErr(w, aerr)
		return
	}
	// Lens policy: only a lens that exists and is explicitly record=false is
	// policy evidence. A missing row is not evidence of anything.
	policyIdle := false
	if lens, lerr := s.d.Store.GetLens(ctx, lensID); lerr == nil {
		policyIdle = !lens.Record
	} else if !errors.Is(lerr, store.ErrNotFound) {
		writeErr(w, lerr)
		return
	}

	spans := make([]gapSpan, 0, len(gaps))
	for _, g := range gaps {
		events, eerr := s.d.Store.ListLensStateEvents(ctx, lensID, g.start-gapEvidenceLookbackMS, g.end, 200)
		if eerr != nil {
			writeErr(w, eerr)
			return
		}
		spans = append(spans, classifyGap(g, events, alerts, cameraID, policyIdle))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "lens": lensID, "from_ms": from, "to_ms": to,
		"playable": playable, "spans": spans,
	})
}

// mergePlayableSpans merges indexed segments the same way the playback
// timeline does (gaps <= 5min collapse) and clips the result to [from,to].
// ListSegments returns newest first, so it is walked backwards.
func mergePlayableSpans(segs []store.Segment, from, to int64) []span {
	merged := make([]span, 0, len(segs))
	for i := len(segs) - 1; i >= 0; i-- {
		seg := segs[i]
		if n := len(merged); n > 0 && seg.StartMS-merged[n-1].EndMS <= gapMergeMS {
			if seg.EndMS > merged[n-1].EndMS {
				merged[n-1].EndMS = seg.EndMS
			}
			continue
		}
		merged = append(merged, span{StartMS: seg.StartMS, EndMS: seg.EndMS})
	}
	out := make([]span, 0, len(merged))
	for _, sp := range merged {
		st, en := sp.StartMS, sp.EndMS
		if st < from {
			st = from
		}
		if en > to {
			en = to
		}
		if en <= st {
			continue
		}
		out = append(out, span{StartMS: st, EndMS: en})
	}
	return out
}

type gapWindow struct {
	start, end int64
	prev, next *int64 // start_ms of the playable span before / after the gap
}

// gapsBetween returns the uncovered stretches of [from,to] that are at least
// gapMinReportMS long, ascending and non-overlapping.
func gapsBetween(playable []span, from, to int64) []gapWindow {
	var out []gapWindow
	cursor := from
	for i, sp := range playable {
		if sp.StartMS-cursor >= gapMinReportMS {
			g := gapWindow{start: cursor, end: sp.StartMS, next: &playable[i].StartMS}
			if i > 0 {
				g.prev = &playable[i-1].StartMS
			}
			out = append(out, g)
		}
		if sp.EndMS > cursor {
			cursor = sp.EndMS
		}
	}
	if to-cursor >= gapMinReportMS {
		g := gapWindow{start: cursor, end: to}
		if n := len(playable); n > 0 {
			g.prev = &playable[n-1].StartMS
		}
		out = append(out, g)
	}
	return out
}

// classifyGap applies the contract's evidence order: lens no-frame evidence,
// camera offline alert (related only), policy, storage gate, unknown.
func classifyGap(g gapWindow, events []store.LensStateEvent, alerts []store.Alert, cameraID string, policyIdle bool) gapSpan {
	sp := gapSpan{
		StartMS: g.start, EndMS: g.end, GapMS: g.end - g.start,
		Kind: "unknown", Label: "未知", Evidence: store.LensEvidenceUnknown,
		Confidence: "unknown", PrevPlayableMS: g.prev, NextPlayableMS: g.next,
	}

	// The lens's state right before the gap: the latest row inside the
	// lookback window that is not after the gap start. It lets a gap at the
	// window edge inherit the state the lens was already in.
	var before *store.LensStateEvent
	for i := range events {
		ev := &events[i]
		if ev.AtMS < g.start-gapEvidenceLookbackMS || ev.AtMS > g.start {
			continue
		}
		if before == nil || ev.AtMS >= before.AtMS {
			before = ev
		}
	}

	// 1) Lens-level no-frame evidence: a row inside the gap, or the state the
	// lens was already in at the gap start. Only the runtime's own rows count;
	// an alert is never promoted to confirmed.
	var noFrame *store.LensStateEvent
	for i := range events {
		ev := &events[i]
		if ev.AtMS < g.start || ev.AtMS > g.end {
			continue
		}
		if isNoFrameEvidence(*ev) && (noFrame == nil || ev.AtMS >= noFrame.AtMS) {
			noFrame = ev
		}
	}
	if noFrame == nil && before != nil && isNoFrameEvidence(*before) {
		noFrame = before
	}
	if noFrame != nil {
		if noFrame.State == store.LensStateSourceReconnect {
			sp.Kind = "source_reconnecting"
			sp.Label = "源重连中"
			sp.Detail = "运行时观察到该镜头上游重连后尚未收到视频帧。"
		} else {
			sp.Kind = "no_source_frames"
			sp.Label = "无源帧"
			sp.Detail = "运行时观察到该镜头在此期间没有收到视频帧" + lastFrameSuffix(noFrame.LastFrameMS) + "。"
		}
		sp.Evidence = store.LensEvidenceLensNoFrames
		sp.Confidence = "confirmed"
		return sp
	}

	// 2) camera_offline alert of the same camera overlapping the gap. This is
	// camera-level evidence projected onto a lens: related, never confirmed.
	for _, a := range alerts {
		if a.Subject != cameraID {
			continue
		}
		end := a.LastMS
		if a.ResolvedMS > end {
			end = a.ResolvedMS
		}
		if a.FirstMS <= g.end && end >= g.start {
			sp.Kind = "camera_offline_overlap"
			sp.Label = "与离线告警重叠（相关）"
			sp.Evidence = "camera_offline_overlap"
			sp.Confidence = "related"
			sp.Detail = "同一摄像机的离线告警与此缺口时间重叠；仅表示相关，不代表已确认根因。"
			return sp
		}
	}

	// 3) The lens is configured not to record.
	if policyIdle {
		sp.Kind = "policy_idle"
		sp.Label = "按策略未录"
		sp.Evidence = store.LensEvidencePolicy
		sp.Confidence = "confirmed"
		sp.Detail = "该镜头的录制策略为关闭（record=false），此期间没有录像。"
		return sp
	}

	// 4) Storage gate: the recorder was paused for volume safety / capacity.
	var gate *store.LensStateEvent
	for i := range events {
		ev := &events[i]
		if ev.AtMS < g.start || ev.AtMS > g.end {
			continue
		}
		if ev.State == store.LensStateStorageGuard || ev.State == store.LensStateCapacityPaused {
			if gate == nil || ev.AtMS >= gate.AtMS {
				gate = ev
			}
		}
	}
	if gate == nil && before != nil && (before.State == store.LensStateStorageGuard || before.State == store.LensStateCapacityPaused) {
		gate = before
	}
	if gate != nil {
		if gate.State == store.LensStateCapacityPaused {
			sp.Kind = "capacity_paused"
			sp.Label = "容量保护暂停"
			sp.Detail = "录像卷容量低于安全余量，录制处于暂停。"
		} else {
			sp.Kind = "storage_guard"
			sp.Label = "录像安全暂停"
			sp.Detail = "录像卷身份变化，录制处于安全暂停。"
		}
		sp.Evidence = store.LensEvidenceStorageGuard
		sp.Confidence = "confirmed"
		return sp
	}

	sp.Detail = "缺少该镜头在此期间的直接证据，无法归因。"
	return sp
}

func isNoFrameEvidence(e store.LensStateEvent) bool {
	return e.Evidence == store.LensEvidenceLensNoFrames || e.State == store.LensStateSourceReconnect
}

func lastFrameSuffix(lastFrameMS int64) string {
	if lastFrameMS <= 0 {
		return ""
	}
	return "（最后一次视频帧 " + time.UnixMilli(lastFrameMS).UTC().Format("2006-01-02T15:04:05Z") + "）"
}

// handleLensStates answers GET /api/diagnostics/lens-states: the bounded,
// ascending transition trail of one lens (or all lenses when lens is empty).
func (s *Server) handleLensStates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lensID := strings.TrimSpace(q.Get("lens"))
	from, to, rerr := parseRecordingRange(q.Get("from"), q.Get("to"))
	if rerr != nil {
		writeErr(w, rerr)
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	events, err := s.d.Store.ListLensStateEvents(r.Context(), lensID, from, to, limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	states := make([]lensStateView, 0, len(events))
	for _, e := range events {
		states = append(states, lensStateView{
			Lens: e.LensID, State: e.State, Reason: e.Reason, AtMS: e.AtMS,
			LastFrameMS: e.LastFrameMS, Gen: e.Gen, Evidence: e.Evidence,
			Mode: e.Mode, Detail: e.Detail,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lens": lensID, "states": states})
}
