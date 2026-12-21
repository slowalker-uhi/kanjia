package httpapi

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"kanjia/internal/recorder"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// r45Live is a minimal Live stub for the Round 45 read paths (timeline day
// summary and motion diagnostics). Only the methods those handlers call are
// implemented; the embedded nil interface keeps the rest of the contract.
type r45Live struct {
	Live
	rec   []recorder.RecorderStats
	pipe  []runtime.LensPipelineStats
	modes map[string]runtime.RecordModeState
	stats []runtime.MotionStat
}

func (l *r45Live) RecorderStats() []recorder.RecorderStats    { return l.rec }
func (l *r45Live) PipelineStats() []runtime.LensPipelineStats { return l.pipe }

func (l *r45Live) ThumbVerifyStats() map[string]any {
	return map[string]any{"engine": "go"}
}
func (l *r45Live) RecordModeStates() map[string]runtime.RecordModeState { return l.modes }
func (l *r45Live) MotionStats() []runtime.MotionStat                    { return l.stats }

func TestLensMotionClassificationKnobsRoundTrip(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)

	res, body := h.do(t, http.MethodPost, "/api/cameras", token, map[string]any{
		"name": "yard", "model": "isa.camera.hlmax", "did": "1066217603", "channels": 2,
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create camera: %d %v", res.StatusCode, body)
	}
	camID, _ := body["id"].(string)
	lensID := camID + "#1"
	path := "/api/lenses/" + url.PathEscape(lensID) + "/settings"

	// Defaults flow through effective when nothing is overridden.
	res, body = h.do(t, http.MethodGet, path, token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("get lens settings: %d %v", res.StatusCode, body)
	}
	eff, _ := body["effective"].(map[string]any)
	if eff["min_area"] != float64(4) || eff["env_luma"] != float64(20) {
		t.Fatalf("effective defaults = %v/%v, want 4/20", eff["min_area"], eff["env_luma"])
	}

	// Overrides are stored and reported back.
	res, body = h.do(t, http.MethodPut, path, token, map[string]any{
		"exclude": []any{},
		"motion":  map[string]any{"min_area": 6, "env_luma": 30},
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("put lens settings: %d %v", res.StatusCode, body)
	}
	res, body = h.do(t, http.MethodGet, path, token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("get lens settings after put: %d %v", res.StatusCode, body)
	}
	st, _ := body["settings"].(map[string]any)
	mo, _ := st["motion"].(map[string]any)
	if mo["min_area"] != float64(6) || mo["env_luma"] != float64(30) {
		t.Fatalf("stored motion overrides = %v", mo)
	}
	eff, _ = body["effective"].(map[string]any)
	if eff["min_area"] != float64(6) || eff["env_luma"] != float64(30) {
		t.Fatalf("effective after put = %v/%v, want 6/30", eff["min_area"], eff["env_luma"])
	}
	// It must land in the stored blob as the motion block the runtime parses.
	lens, err := h.st.GetLens(t.Context(), lensID)
	if err != nil {
		t.Fatal(err)
	}
	ov := runtime.ParseLensOverrides(lens.Settings)
	if ov.Motion.MinArea == nil || *ov.Motion.MinArea != 6 || ov.Motion.EnvLuma == nil || *ov.Motion.EnvLuma != 30 {
		t.Fatalf("override blob not parseable: %+v", ov.Motion)
	}

	// Out-of-range values are rejected and do not overwrite the stored blob.
	for _, bad := range []map[string]any{
		{"min_area": 0},
		{"min_area": 65},
		{"env_luma": 0},
		{"env_luma": 121},
	} {
		res, body = h.do(t, http.MethodPut, path, token, map[string]any{"exclude": []any{}, "motion": bad})
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("motion %v accepted: %d %v", bad, res.StatusCode, body)
		}
	}
	lens, _ = h.st.GetLens(t.Context(), lensID)
	if ov := runtime.ParseLensOverrides(lens.Settings); ov.Motion.MinArea == nil || *ov.Motion.MinArea != 6 {
		t.Fatalf("rejected PUT changed stored overrides: %+v", ov.Motion)
	}
}

func TestRecordingRangeValidation(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)

	base := int64(1_700_000_000_000)
	day := int64(24 * time.Hour / time.Millisecond)

	// Ordered pair within 26h is accepted.
	res, body := h.do(t, http.MethodGet, "/api/timeline?from="+itoa64(base)+"&to="+itoa64(base+day), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("one-day timeline: %d %v", res.StatusCode, body)
	}
	// to <= from is rejected.
	res, body = h.do(t, http.MethodGet, "/api/timeline?from="+itoa64(base)+"&to="+itoa64(base), token, nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty range accepted: %d %v", res.StatusCode, body)
	}
	// More than 26h is rejected.
	res, body = h.do(t, http.MethodGet, "/api/recordings?from="+itoa64(base)+"&to="+itoa64(base+27*int64(time.Hour/time.Millisecond)), token, nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("27h range accepted: %d %v", res.StatusCode, body)
	}
	// Negative timestamps are rejected.
	res, body = h.do(t, http.MethodGet, "/api/recordings?from=-5&to="+itoa64(base), token, nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("negative range accepted: %d %v", res.StatusCode, body)
	}
	// Open bounds stay allowed for the large queries other pages use.
	res, body = h.do(t, http.MethodGet, "/api/recordings?lens=cam1%231&limit=2000", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("open range: %d %v", res.StatusCode, body)
	}
}

func TestTimelineDaySummaryTimesAndOpenSegment(t *testing.T) {
	now := time.Now().UnixMilli()
	live := &r45Live{
		rec: []recorder.RecorderStats{{
			Lens: "cam1#1", Open: true, StartMS: now - 120_000, LastVideoMS: now - 500, LastWriteMS: now - 400,
			Frames: 1234, Bytes: 5_000_000, Mode: "ai_targets", Armed: true, BufMS: 10_500,
		}},
		pipe: []runtime.LensPipelineStats{{LensID: "cam1#1", Frames: 4321, LastFrameMS: now - 300}},
		modes: map[string]runtime.RecordModeState{"cam1#1": {
			Configured: "ai_targets", Effective: "ai_targets", Applied: "ai_targets", AIHealthy: true, MotionReady: true,
		}},
	}
	h := newHarnessWith(t, live)
	token := h.login(t)

	closedStart := now - 10*60_000
	closedEnd := now - 9*60_000
	if _, err := h.st.InsertSegment(t.Context(), store.Segment{
		LensID: "cam1#1", Path: "/tmp/seg.mp4", StartMS: closedStart, EndMS: closedEnd,
		Bytes: 1024, Codec: "hevc", Width: 2560, Height: 1440, Closed: true,
	}); err != nil {
		t.Fatal(err)
	}

	from := now - 12*time.Hour.Milliseconds()
	to := now + time.Hour.Milliseconds()
	res, body := h.do(t, http.MethodGet, "/api/timeline?lens=cam1%231&from="+itoa64(from)+"&to="+itoa64(to), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("timeline: %d %v", res.StatusCode, body)
	}
	if body["index_newest_ms"] != float64(closedEnd) {
		t.Fatalf("index_newest_ms = %v, want %d", body["index_newest_ms"], closedEnd)
	}
	if body["last_frame_ms"] != float64(now-300) {
		t.Fatalf("last_frame_ms = %v, want %d", body["last_frame_ms"], now-300)
	}
	open, _ := body["open"].(map[string]any)
	if open["open"] != true || open["start_ms"] != float64(now-120_000) || open["last_video_ms"] != float64(now-500) {
		t.Fatalf("open segment facts wrong: %v", open)
	}
	mode, _ := body["mode"].(map[string]any)
	if mode["effective"] != "ai_targets" || mode["ai_healthy"] != true {
		t.Fatalf("mode facts wrong: %v", mode)
	}
	// The open segment is not in the indexed spans.
	spans, _ := body["spans"].([]any)
	if len(spans) != 1 {
		t.Fatalf("spans = %v, want only the closed segment", spans)
	}
	first, _ := spans[0].(map[string]any)
	if first["start_ms"] != float64(closedStart) || first["end_ms"] != float64(closedEnd) {
		t.Fatalf("span = %v", first)
	}

	// Without a lens the summary stays the plain spans shape.
	res, body = h.do(t, http.MethodGet, "/api/timeline", token, nil)
	if res.StatusCode != http.StatusOK || body["open"] != nil || body["mode"] != nil {
		t.Fatalf("no-lens timeline leaked live fields: %d %v", res.StatusCode, body)
	}
}

func TestEventsMotionQualityAndClipFilters(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	now := time.Now().UnixMilli()

	mk := func(quality, reason string, clipPath, clipStatus string) int64 {
		id, err := h.st.InsertEvent(t.Context(), store.Event{
			LensID: "cam1#1", Type: "motion", Level: 1, StartMS: now - 60_000, EndMS: now - 40_000,
			MotionQuality: quality, MotionReason: reason, ClipPath: clipPath, ClipStatus: clipStatus,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	confirmed := mk("confirmed_motion", "connected_region", "/tmp/a.mp4", "ready")
	mk("environment_change", "luma_jump", "", "")
	mk("low_area_noise", "isolated_cells", "", "")
	mk("", "", "", "")

	list := func(query string) []any {
		res, body := h.do(t, http.MethodGet, "/api/events?lens=cam1%231&"+query, token, nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("list events %s: %d %v", query, res.StatusCode, body)
		}
		evs, _ := body["events"].([]any)
		return evs
	}

	if evs := list("motion_quality=confirmed_motion"); len(evs) != 1 {
		t.Fatalf("confirmed filter = %d events, want 1", len(evs))
	}
	if evs := list("motion_quality=confirmed"); len(evs) != 1 {
		t.Fatalf("confirmed alias = %d events, want 1", len(evs))
	}
	if evs := list("motion_quality=env"); len(evs) != 1 {
		t.Fatalf("env alias = %d events, want 1", len(evs))
	}
	if evs := list("motion_quality=low_area_noise,environment_change"); len(evs) != 2 {
		t.Fatalf("two qualities = %d events, want 2", len(evs))
	}
	if evs := list("motion_quality=unclassified"); len(evs) != 1 {
		t.Fatalf("unclassified filter = %d events, want 1", len(evs))
	}
	got := list("motion_quality=confirmed_motion")
	ev, _ := got[0].(map[string]any)
	if ev["id"] != float64(confirmed) || ev["motion_quality"] != "confirmed_motion" || ev["motion_reason"] != "connected_region" {
		t.Fatalf("event fields wrong: %v", ev)
	}
	if evs := list("clip=1"); len(evs) != 1 {
		t.Fatalf("clip=1 filter = %d events, want 1", len(evs))
	}
	if evs := list("clip=0"); len(evs) != 3 {
		t.Fatalf("clip=0 filter = %d events, want 3", len(evs))
	}
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestMotionDiagnosticsEndpoint(t *testing.T) {
	live := &r45Live{stats: []runtime.MotionStat{{
		Lens: "cam1#1", Frames: 900, Events: 3, LastScore: 0.02, LastFireMS: 123, LastChanged: 5,
		Confirmed: 1, EnvChanges: 1, LowArea: 1, Static: 0, NeedsReview: 0,
		Threshold: 0.008, MinArea: 4, EnvLuma: 20,
	}}}
	h := newHarnessWith(t, live)
	token := h.login(t)

	res, body := h.do(t, http.MethodGet, "/api/motion/diagnostics?minutes=60", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("motion diagnostics: %d %v", res.StatusCode, body)
	}
	lenses, _ := body["lenses"].([]any)
	if len(lenses) != 1 {
		t.Fatalf("lenses = %v", lenses)
	}
	row, _ := lenses[0].(map[string]any)
	if row["lens"] != "cam1#1" || row["min_area"] != float64(4) || row["env_luma"] != float64(20) {
		t.Fatalf("diagnostics row = %v", row)
	}
	if res, body = h.do(t, http.MethodGet, "/api/motion/diagnostics?minutes=9999", token, nil); res.StatusCode != http.StatusOK || body["minutes"] != float64(1440) {
		t.Fatalf("minutes should clamp to 1440: %d %v", res.StatusCode, body)
	}
}
