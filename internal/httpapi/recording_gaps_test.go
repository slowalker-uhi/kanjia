package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"kanjia/internal/store"
)

const (
	gapMin       = int64(60 * 1000)
	gapTenMin    = int64(10 * 60 * 1000)
	gapTwentyMin = int64(20 * 60 * 1000)
	gapThirtyMin = int64(30 * 60 * 1000)
)

// gapFixture seeds one camera with one lens (cam1#1) and two indexed
// segments: [base, base+10m] and [base+20m, base+30m]. The window
// [base, base+30m] therefore contains exactly one 10-minute gap.
type gapFixture struct {
	h     *harness
	token string
	base  int64
}

func newGapFixture(t *testing.T) *gapFixture {
	t.Helper()
	h := newHarness(t)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	base := (time.Now().UnixMilli() - 60*60*1000) / gapMin * gapMin
	insert := func(from, to int64) {
		t.Helper()
		if _, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: fmt.Sprintf("/tmp/gap-%d.mp4", from),
			StartMS: from, EndMS: to, Bytes: 1000, Codec: "h265", Width: 2560, Height: 1440, Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	insert(base, base+gapTenMin)
	insert(base+gapTwentyMin, base+gapThirtyMin)
	return &gapFixture{h: h, token: token, base: base}
}

func (f *gapFixture) getGaps(t *testing.T) map[string]any {
	t.Helper()
	path := "/api/recordings/gaps?lens=" + url.PathEscape("cam1#1") +
		"&from=" + itoa(f.base) + "&to=" + itoa(f.base+gapThirtyMin)
	res, body := f.h.do(t, http.MethodGet, path, f.token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("gaps: status=%d body=%v", res.StatusCode, body)
	}
	return body
}

func (f *gapFixture) onlySpan(t *testing.T) map[string]any {
	t.Helper()
	body := f.getGaps(t)
	spans, _ := body["spans"].([]any)
	if len(spans) != 1 {
		t.Fatalf("spans = %v, want exactly one gap", body["spans"])
	}
	sp, _ := spans[0].(map[string]any)
	return sp
}

func wantInt64(t *testing.T, field string, got any, want int64) {
	t.Helper()
	v, ok := got.(float64)
	if !ok || int64(v) != want {
		t.Fatalf("%s = %v, want %d", field, got, want)
	}
}

// With no lens-level evidence, no alert, recording enabled and no storage
// gate, the gap must stay unknown: the API never invents a cause.
func TestRecordingGapsUnknownAndPlayable(t *testing.T) {
	f := newGapFixture(t)
	body := f.getGaps(t)
	if body["ok"] != true {
		t.Fatalf("ok = %v", body["ok"])
	}
	if body["lens"] != "cam1#1" {
		t.Fatalf("lens = %v", body["lens"])
	}
	wantInt64(t, "from_ms", body["from_ms"], f.base)
	wantInt64(t, "to_ms", body["to_ms"], f.base+gapThirtyMin)
	playable, _ := body["playable"].([]any)
	if len(playable) != 2 {
		t.Fatalf("playable = %v, want two spans", body["playable"])
	}
	p0, _ := playable[0].(map[string]any)
	p1, _ := playable[1].(map[string]any)
	wantInt64(t, "playable[0].start_ms", p0["start_ms"], f.base)
	wantInt64(t, "playable[0].end_ms", p0["end_ms"], f.base+gapTenMin)
	wantInt64(t, "playable[1].start_ms", p1["start_ms"], f.base+gapTwentyMin)
	wantInt64(t, "playable[1].end_ms", p1["end_ms"], f.base+gapThirtyMin)
	sp := f.onlySpan(t)
	wantInt64(t, "start_ms", sp["start_ms"], f.base+gapTenMin)
	wantInt64(t, "end_ms", sp["end_ms"], f.base+gapTwentyMin)
	wantInt64(t, "gap_ms", sp["gap_ms"], gapTenMin)
	if sp["kind"] != "unknown" || sp["confidence"] != "unknown" || sp["evidence"] != "unknown" {
		t.Fatalf("unexpected classification: %v", sp)
	}
	if sp["label"] != "未知" {
		t.Fatalf("label = %v, want 未知", sp["label"])
	}
	wantInt64(t, "prev_playable_ms", sp["prev_playable_ms"], f.base)
	wantInt64(t, "next_playable_ms", sp["next_playable_ms"], f.base+gapTwentyMin)
}

// A runtime no-frame row inside the gap classifies it as no_source_frames
// with confirmed confidence and evidence lens_no_frames.
func TestRecordingGapsNoSourceFrames(t *testing.T) {
	f := newGapFixture(t)
	ctx := context.Background()
	if err := f.h.st.InsertLensStateEvent(ctx, store.LensStateEvent{
		LensID: "cam1#1", State: store.LensStateNoSourceFrames, Reason: "no_video_frame_3s",
		AtMS: f.base + gapTenMin + 2*gapMin, LastFrameMS: f.base + gapTenMin,
		Gen: 7, Evidence: store.LensEvidenceLensNoFrames, Mode: "continuous",
	}); err != nil {
		t.Fatal(err)
	}
	sp := f.onlySpan(t)
	if sp["kind"] != "no_source_frames" || sp["confidence"] != "confirmed" || sp["evidence"] != "lens_no_frames" {
		t.Fatalf("unexpected classification: %v", sp)
	}
	if sp["label"] != "无源帧" {
		t.Fatalf("label = %v, want 无源帧", sp["label"])
	}
}

// A source_reconnecting row carries the same lens-level evidence but keeps
// its own kind so the UI can distinguish a reconnect window from dead frames.
func TestRecordingGapsSourceReconnecting(t *testing.T) {
	f := newGapFixture(t)
	ctx := context.Background()
	if err := f.h.st.InsertLensStateEvent(ctx, store.LensStateEvent{
		LensID: "cam1#1", State: store.LensStateSourceReconnect, Reason: "reset_no_frames_yet",
		AtMS: f.base + gapTenMin + gapMin, Gen: 8,
	}); err != nil {
		t.Fatal(err)
	}
	sp := f.onlySpan(t)
	if sp["kind"] != "source_reconnecting" || sp["confidence"] != "confirmed" || sp["evidence"] != "lens_no_frames" {
		t.Fatalf("unexpected classification: %v", sp)
	}
}

// A camera_offline alert is camera-level evidence: related, never confirmed,
// and only when its subject is this lens's camera.
func TestRecordingGapsCameraOfflineAlert(t *testing.T) {
	f := newGapFixture(t)
	ctx := context.Background()
	if _, _, err := f.h.st.RaiseAlert(ctx, store.Alert{
		Kind: gapAlertCameraOffline, Subject: "cam9", Detail: "other camera",
		FirstMS: f.base + gapTenMin + gapMin, LastMS: f.base + gapTwentyMin - gapMin,
	}); err != nil {
		t.Fatal(err)
	}
	sp := f.onlySpan(t)
	if sp["kind"] != "unknown" {
		t.Fatalf("an alert for another camera must not classify this gap: %v", sp)
	}
	if _, _, err := f.h.st.RaiseAlert(ctx, store.Alert{
		Kind: gapAlertCameraOffline, Subject: "cam1", Detail: "camera offline",
		FirstMS: f.base + gapTenMin + gapMin, LastMS: f.base + gapTwentyMin - gapMin,
	}); err != nil {
		t.Fatal(err)
	}
	sp = f.onlySpan(t)
	if sp["kind"] != "camera_offline_overlap" || sp["confidence"] != "related" || sp["evidence"] != "camera_offline_overlap" {
		t.Fatalf("unexpected classification: %v", sp)
	}
	if sp["label"] != "与离线告警重叠（相关）" {
		t.Fatalf("label = %v", sp["label"])
	}
}

// Lens-level no-frame evidence outranks a camera_offline alert.
func TestRecordingGapsEvidenceOrder(t *testing.T) {
	f := newGapFixture(t)
	ctx := context.Background()
	if _, _, err := f.h.st.RaiseAlert(ctx, store.Alert{
		Kind: gapAlertCameraOffline, Subject: "cam1", Detail: "camera offline",
		FirstMS: f.base + gapTenMin, LastMS: f.base + gapTwentyMin,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.h.st.InsertLensStateEvent(ctx, store.LensStateEvent{
		LensID: "cam1#1", State: store.LensStateNoSourceFrames, Reason: "no_video_frame_3s",
		AtMS: f.base + gapTenMin + gapMin, Evidence: store.LensEvidenceLensNoFrames,
	}); err != nil {
		t.Fatal(err)
	}
	sp := f.onlySpan(t)
	if sp["kind"] != "no_source_frames" || sp["confidence"] != "confirmed" {
		t.Fatalf("lens evidence must outrank the alert: %v", sp)
	}
}

// A lens switched off by policy classifies the gap as policy_idle with
// evidence policy; an existing segment gap is still reported.
func TestRecordingGapsPolicyIdle(t *testing.T) {
	f := newGapFixture(t)
	ctx := context.Background()
	off := false
	if err := f.h.st.SetLensFlags(ctx, "cam1#1", &off, nil); err != nil {
		t.Fatal(err)
	}
	sp := f.onlySpan(t)
	if sp["kind"] != "policy_idle" || sp["confidence"] != "confirmed" || sp["evidence"] != "policy" {
		t.Fatalf("unexpected classification: %v", sp)
	}
	if sp["label"] != "按策略未录" {
		t.Fatalf("label = %v", sp["label"])
	}
}

// Storage gate rows classify the gap as storage_guard or capacity_paused.
func TestRecordingGapsStorageGate(t *testing.T) {
	for _, tc := range []struct{ state, kind, label string }{
		{store.LensStateStorageGuard, "storage_guard", "录像安全暂停"},
		{store.LensStateCapacityPaused, "capacity_paused", "容量保护暂停"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			f := newGapFixture(t)
			ctx := context.Background()
			if err := f.h.st.InsertLensStateEvent(ctx, store.LensStateEvent{
				LensID: "cam1#1", State: tc.state, AtMS: f.base + gapTenMin + gapMin,
				Evidence: store.LensEvidenceStorageGuard,
			}); err != nil {
				t.Fatal(err)
			}
			sp := f.onlySpan(t)
			if sp["kind"] != tc.kind || sp["confidence"] != "confirmed" || sp["evidence"] != "storage_guard" {
				t.Fatalf("unexpected classification: %v", sp)
			}
			if sp["label"] != tc.label {
				t.Fatalf("label = %v, want %s", sp["label"], tc.label)
			}
		})
	}
}

// Gaps shorter than 30s are not reported and gaps <= 5min collapse into one
// playable span (same merge rule as the timeline).
func TestRecordingGapsMergeAndThreshold(t *testing.T) {
	h := newHarness(t)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	base := (time.Now().UnixMilli() - 2*60*60*1000) / gapMin * gapMin
	insert := func(from, to int64) {
		t.Helper()
		if _, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: fmt.Sprintf("/tmp/merge-%d.mp4", from),
			StartMS: from, EndMS: to, Bytes: 1000, Codec: "h265", Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// A 4-minute hole collapses; a 20-second hole collapses as well.
	insert(base, base+gapTenMin)
	insert(base+gapTenMin+4*gapMin, base+gapTwentyMin)
	insert(base+gapTwentyMin+20*1000, base+gapThirtyMin)
	res, body := h.do(t, http.MethodGet,
		"/api/recordings/gaps?lens="+url.PathEscape("cam1#1")+"&from="+itoa(base)+"&to="+itoa(base+gapThirtyMin),
		token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("gaps: %d %v", res.StatusCode, body)
	}
	playable, _ := body["playable"].([]any)
	if len(playable) != 1 {
		t.Fatalf("playable = %v, want one merged span", body["playable"])
	}
	if spans, _ := body["spans"].([]any); len(spans) != 0 {
		t.Fatalf("spans = %v, want none", body["spans"])
	}
}

// Window-edge gaps carry a null prev/next playable and are clipped to the
// requested range.
func TestRecordingGapsEdgeNullsAndClipping(t *testing.T) {
	h := newHarness(t)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	base := (time.Now().UnixMilli() - 2*60*60*1000) / gapMin * gapMin
	if _, err := h.st.InsertSegment(ctx, store.Segment{
		LensID: "cam1#1", Path: "/tmp/edge.mp4", StartMS: base + gapTenMin, EndMS: base + gapTwentyMin,
		Bytes: 1000, Codec: "h265", Closed: true,
	}); err != nil {
		t.Fatal(err)
	}
	res, body := h.do(t, http.MethodGet,
		"/api/recordings/gaps?lens="+url.PathEscape("cam1#1")+"&from="+itoa(base)+"&to="+itoa(base+gapThirtyMin),
		token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("gaps: %d %v", res.StatusCode, body)
	}
	spans, _ := body["spans"].([]any)
	if len(spans) != 2 {
		t.Fatalf("spans = %v, want two edge gaps", body["spans"])
	}
	first, _ := spans[0].(map[string]any)
	second, _ := spans[1].(map[string]any)
	wantInt64(t, "first.start_ms", first["start_ms"], base)
	wantInt64(t, "first.end_ms", first["end_ms"], base+gapTenMin)
	if first["prev_playable_ms"] != nil {
		t.Fatalf("first prev = %v, want null", first["prev_playable_ms"])
	}
	wantInt64(t, "first.next_playable_ms", first["next_playable_ms"], base+gapTenMin)
	wantInt64(t, "second.start_ms", second["start_ms"], base+gapTwentyMin)
	wantInt64(t, "second.end_ms", second["end_ms"], base+gapThirtyMin)
	wantInt64(t, "second.prev_playable_ms", second["prev_playable_ms"], base+gapTenMin)
	if second["next_playable_ms"] != nil {
		t.Fatalf("second next = %v, want null", second["next_playable_ms"])
	}
}

func TestRecordingGapsBadRequests(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	res, _ := h.do(t, http.MethodGet, "/api/recordings/gaps", token, nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing lens: status=%d, want 400", res.StatusCode)
	}
	res, _ = h.do(t, http.MethodGet, "/api/recordings/gaps?lens=cam1%231&from=2000&to=1000", token, nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("inverted range: status=%d, want 400", res.StatusCode)
	}
	res, _ = h.do(t, http.MethodGet, "/api/recordings/gaps?lens=cam1%231&from=0&to=0", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("default window: status=%d, want 200", res.StatusCode)
	}
}

func TestLensStatesEndpoint(t *testing.T) {
	h := newHarness(t)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	base := (time.Now().UnixMilli() - 2*60*60*1000) / gapMin * gapMin
	for i, ev := range []store.LensStateEvent{
		{LensID: "cam1#1", State: store.LensStateRecording, Reason: "frames_flowing", AtMS: base, Gen: 3, Evidence: "unknown"},
		{LensID: "cam1#1", State: store.LensStateNoSourceFrames, Reason: "no_video_frame_3s", AtMS: base + gapMin, LastFrameMS: base + gapMin - 1000, Gen: 3, Evidence: store.LensEvidenceLensNoFrames, Mode: "continuous", Detail: "detail-2"},
		{LensID: "cam2#1", State: store.LensStateUnknown, AtMS: base + 2*gapMin},
	} {
		if err := h.st.InsertLensStateEvent(ctx, ev); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	res, body := h.do(t, http.MethodGet, "/api/diagnostics/lens-states?lens=cam1%231", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("lens-states: %d %v", res.StatusCode, body)
	}
	if body["ok"] != true || body["lens"] != "cam1#1" {
		t.Fatalf("body = %v", body)
	}
	states, _ := body["states"].([]any)
	if len(states) != 2 {
		t.Fatalf("states = %v, want 2 for cam1#1 only", body["states"])
	}
	first, _ := states[0].(map[string]any)
	second, _ := states[1].(map[string]any)
	if first["state"] != store.LensStateRecording {
		t.Fatalf("states[0] = %v, want recording first", first)
	}
	wantInt64(t, "states[0].at_ms", first["at_ms"], base)
	if second["state"] != store.LensStateNoSourceFrames || second["lens"] != "cam1#1" {
		t.Fatalf("states[1] = %v", second)
	}
	if second["reason"] != "no_video_frame_3s" || second["evidence"] != store.LensEvidenceLensNoFrames || second["mode"] != "continuous" || second["detail"] != "detail-2" {
		t.Fatalf("states[1] fields = %v", second)
	}
	wantInt64(t, "states[1].last_frame_ms", second["last_frame_ms"], base+gapMin-1000)
	wantInt64(t, "states[1].gen", second["gen"], 3)
	// limit=1 caps the answer and keeps ascending order.
	res, body = h.do(t, http.MethodGet, "/api/diagnostics/lens-states?lens=cam1%231&limit=1", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("lens-states limit: %d %v", res.StatusCode, body)
	}
	if got, _ := body["states"].([]any); len(got) != 1 {
		t.Fatalf("limit=1 returned %d states", len(got))
	}
	// An empty lens lists every lens.
	res, body = h.do(t, http.MethodGet, "/api/diagnostics/lens-states", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("lens-states all: %d %v", res.StatusCode, body)
	}
	if got, _ := body["states"].([]any); len(got) != 3 {
		t.Fatalf("all-lens states = %d, want 3", len(got))
	}
}
