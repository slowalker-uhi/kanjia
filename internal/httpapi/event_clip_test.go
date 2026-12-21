package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"kanjia/internal/recorder"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

type clipTestLive struct {
	Live
	compatCalls       int
	compatPath        string
	compatOpt         runtime.PlayOptions
	retryID           int64
	retryStatus       string
	retryErr          error
	thumbRepairID     int64
	thumbRepairMode   string
	thumbRepairResult runtime.ThumbRepairResult
	thumbRepairErr    error
	recStats          []recorder.RecorderStats
}

func (c *clipTestLive) RecorderStats() []recorder.RecorderStats { return c.recStats }

func (c *clipTestLive) ThumbVerifyStats() map[string]any {
	return map[string]any{"engine": "go", "calls": 0}
}

func (c *clipTestLive) StreamClipPlayback(ctx context.Context, clipPath string, w io.Writer, opt runtime.PlayOptions) error {
	c.compatCalls++
	c.compatPath = clipPath
	c.compatOpt = opt
	_, err := w.Write([]byte("fake-h264-mp4"))
	return err
}

func (c *clipTestLive) RetryEventClip(ctx context.Context, id int64) (string, error) {
	c.retryID = id
	return c.retryStatus, c.retryErr
}

func (c *clipTestLive) RequestThumbRepair(ctx context.Context, id int64) (runtime.ThumbRepairResult, error) {
	c.thumbRepairID = id
	return c.thumbRepairResult, c.thumbRepairErr
}

func (c *clipTestLive) RequestThumbRepairMode(ctx context.Context, id int64, mode string) (runtime.ThumbRepairResult, error) {
	c.thumbRepairID = id
	c.thumbRepairMode = mode
	return c.thumbRepairResult, c.thumbRepairErr
}

func TestEventClipEndpointStatesAndCompat(t *testing.T) {
	live := &clipTestLive{retryStatus: "ready"}
	h := newHarnessWith(t, live)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()

	dir := t.TempDir()
	clip := filepath.Join(dir, "101.mp4")
	if err := os.WriteFile(clip, []byte("native-hevc-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 1000, EndMS: 2000, Detections: "[]"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.st.UpdateEventClipMeta(ctx, id, clip, store.EventClipMeta{
		Status: "ready", Codec: "hevc", Width: 2560, Height: 1440, Bytes: 16, Source: "live_ring",
	}); err != nil {
		t.Fatal(err)
	}

	get := func(path string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, h.srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := h.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}

	res, body := get("/api/events/1/clip")
	if res.StatusCode != 200 || body != "native-hevc-bytes" || res.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("native clip: status=%d body=%q ct=%q", res.StatusCode, body, res.Header.Get("Content-Type"))
	}

	res, body = get("/api/events/1/clip?codec=h264&h=720")
	if res.StatusCode != 200 || body != "fake-h264-mp4" {
		t.Fatalf("compat clip: status=%d body=%q", res.StatusCode, body)
	}
	if live.compatCalls != 1 || live.compatPath != clip || live.compatOpt.Height != 720 {
		t.Fatalf("compat live call = calls:%d path:%q height:%d", live.compatCalls, live.compatPath, live.compatOpt.Height)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("compat cache-control = %q", res.Header.Get("Cache-Control"))
	}

	// pending/unavailable events have no playable clip yet.
	pid, err := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 3000, EndMS: 4000, Detections: "[]"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.st.SetEventClipStatus(ctx, pid, "pending", ""); err != nil {
		t.Fatal(err)
	}
	res, _ = get("/api/events/2/clip")
	if res.StatusCode != 404 {
		t.Fatalf("pending clip status=%d, want 404", res.StatusCode)
	}
	uid, _ := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 5000, EndMS: 6000, Detections: "[]"})
	if err := h.st.SetEventClipStatus(ctx, uid, "unavailable", "no_source"); err != nil {
		t.Fatal(err)
	}
	res, _ = get("/api/events/3/clip")
	if res.StatusCode != 404 {
		t.Fatalf("unavailable clip status=%d, want 404", res.StatusCode)
	}

	// Retry endpoint asks the runtime to re-cut the clip from real segments.
	res2, body2 := h.do(t, http.MethodPost, "/api/events/1/clip", token, nil)
	if res2.StatusCode != 200 || body2["ok"] != true || body2["status"] != "ready" || live.retryID != id {
		t.Fatalf("retry: status=%d body=%v retryID=%d", res2.StatusCode, body2, live.retryID)
	}
}

func TestEventClipSummaryAndStateFilterEndpoint(t *testing.T) {
	live := &clipTestLive{retryStatus: "ready"}
	h := newHarnessWith(t, live)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()

	dir := t.TempDir()
	clip := filepath.Join(dir, "1.mp4")
	if err := os.WriteFile(clip, []byte("bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	readyID, _ := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 1000, EndMS: 2000, Detections: "[]"})
	if err := h.st.UpdateEventClipMeta(ctx, readyID, clip, store.EventClipMeta{Status: "ready", Bytes: 5, Source: "live_ring"}); err != nil {
		t.Fatal(err)
	}
	pendID, _ := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 3000, EndMS: 4000, Detections: "[]"})
	if err := h.st.SetEventClipStatus(ctx, pendID, "pending", ""); err != nil {
		t.Fatal(err)
	}
	recID, _ := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 5000, EndMS: 6000, Detections: "[]"})
	if err := h.st.SetEventClipStatus(ctx, recID, "recoverable", "restart"); err != nil {
		t.Fatal(err)
	}
	unavailID, _ := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 7000, EndMS: 8000, Detections: "[]"})
	if err := h.st.SetEventClipStatus(ctx, unavailID, "unavailable", "no_source"); err != nil {
		t.Fatal(err)
	}
	_, _ = h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 9000, EndMS: 10000, Detections: "[]"})

	get := func(path string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, h.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := h.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	code, body := get("/api/events?limit=2")
	if code != 200 {
		t.Fatalf("list status=%d", code)
	}
	sum, ok := body["clip_summary"].(map[string]any)
	if !ok {
		t.Fatalf("missing clip_summary: %v", body)
	}
	if sum["total"] != float64(5) || sum["playable"] != float64(1) || sum["generating"] != float64(1) ||
		sum["recoverable"] != float64(1) || sum["unavailable"] != float64(1) || sum["none"] != float64(1) {
		t.Fatalf("clip_summary = %v", sum)
	}
	// The summary is a distribution over the whole filtered set, not the page.
	if body["total"] != float64(5) || body["count"] != float64(2) {
		t.Fatalf("total/count = %v/%v", body["total"], body["count"])
	}
	for state, want := range map[string]float64{"playable": 1, "generating": 1, "recoverable": 1, "unavailable": 1, "none": 1} {
		code, body = get("/api/events?clip_state=" + state)
		if code != 200 || body["total"] != want {
			t.Fatalf("clip_state=%s: code=%d total=%v want %v", state, code, body["total"], want)
		}
		// narrowing the list keeps the band counts stable
		s := body["clip_summary"].(map[string]any)
		if s["total"] != float64(5) || s["playable"] != float64(1) {
			t.Fatalf("narrowed summary changed: %v", s)
		}
	}
	code, _ = get("/api/events?clip_state=bogus")
	if code != 400 {
		t.Fatalf("invalid clip_state status=%d, want 400", code)
	}
}

func TestEventClipRetryErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"in progress", runtime.ErrClipRetryInProgress, 409, "clip_retry_in_progress"},
		{"blocked", runtime.ErrClipBlocked, 409, "clip_blocked"},
		{"no source", runtime.ErrClipNoSource, 409, "clip_no_source"},
		{"cut failed", runtime.ErrClipCutFailed, 502, "clip_cut_failed"},
		{"not found", store.ErrNotFound, 404, "not_found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			live := &clipTestLive{retryErr: tc.err}
			h := newHarnessWith(t, live)
			seedLens(t, h)
			token := h.login(t)
			ctx := context.Background()
			id, err := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 1000, EndMS: 2000, Detections: "[]"})
			if err != nil {
				t.Fatal(err)
			}
			res, body := h.do(t, http.MethodPost, "/api/events/"+strconv.FormatInt(id, 10)+"/clip", token, nil)
			if res.StatusCode != tc.status || body["code"] != tc.code {
				t.Fatalf("status=%d code=%v, want %d %s", res.StatusCode, body["code"], tc.status, tc.code)
			}
			if msg, _ := body["error"].(string); msg == "" {
				t.Fatalf("missing human message: %v", body)
			}
		})
	}
}
