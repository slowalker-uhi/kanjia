package httpapi

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

type clipTestLive struct {
	Live
	compatCalls int
	compatPath  string
	compatOpt   runtime.PlayOptions
	retryID     int64
	retryStatus string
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
	return c.retryStatus, nil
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
