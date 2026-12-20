package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

func jpegBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 18))
	for y := 0; y < 18; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: uint8(20 + x*5), G: uint8(40 + y*8), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// KJ-R51: the snapshot endpoint reports the lifecycle state instead of an
// undifferentiated 404, and list/detail rows carry the same derived state.
func TestEventThumbLifecycleStatesAndAPI(t *testing.T) {
	h := newHarnessWith(t, nil)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()

	dir := t.TempDir()
	good := filepath.Join(dir, "good.jpg")
	if err := os.WriteFile(good, jpegBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.jpg")
	if err := os.WriteFile(bad, []byte("not-a-jpeg-image"), 0o644); err != nil {
		t.Fatal(err)
	}
	corrupt := filepath.Join(dir, "corrupt.jpg")
	if err := os.WriteFile(corrupt, append([]byte{0xFF, 0xD8, 0xFF}, []byte("garbage")...), 0o644); err != nil {
		t.Fatal(err)
	}

	ins := func(e store.Event) int64 {
		t.Helper()
		e.LensID = "cam1#1"
		e.Type = "motion"
		e.Level = 1
		e.Detections = "[]"
		if e.StartMS == 0 {
			e.StartMS, e.EndMS = 1000, 2000
		}
		id, err := h.st.InsertEvent(ctx, e)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	readyID := ins(store.Event{ThumbPath: good, ThumbState: runtime.ThumbReady, ThumbSource: "trigger_frame"})
	pendingID := ins(store.Event{ThumbState: runtime.ThumbPending, ThumbError: runtime.ThumbErrNoRGBFrame, ThumbUpdatedMS: 100})
	availID := ins(store.Event{ThumbState: runtime.ThumbUnavailable, ThumbError: runtime.ThumbErrSourceExpired})
	failedID := ins(store.Event{ThumbState: runtime.ThumbFailed, ThumbError: runtime.ThumbErrJPEGEncode})
	missingID := ins(store.Event{ThumbPath: filepath.Join(dir, "gone.jpg"), ThumbState: runtime.ThumbReady})
	unreadableID := ins(store.Event{ThumbPath: bad, ThumbState: runtime.ThumbReady})
	corruptID := ins(store.Event{ThumbPath: corrupt, ThumbState: runtime.ThumbReady})
	legacyID := ins(store.Event{ThumbPath: good}) // pre-KJ-R51 row without thumb_state

	get := func(path string) (*http.Response, []byte) {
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
		return res, b
	}
	errCode := func(b []byte) string {
		var e errorBody
		_ = json.Unmarshal(b, &e)
		return e.Code
	}

	res, body := get("/api/events/" + itoa(readyID) + "/thumb")
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "image/jpeg") ||
		len(body) < 3 || body[0] != 0xFF || body[1] != 0xD8 || body[2] != 0xFF {
		t.Fatalf("ready thumb: status=%d ct=%q len=%d", res.StatusCode, res.Header.Get("Content-Type"), len(body))
	}
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "max-age=86400") {
		t.Fatalf("ready cache-control = %q", cc)
	}
	res, body = get("/api/events/" + itoa(readyID) + "/thumb?w=64")
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "image/jpeg") {
		t.Fatalf("downscaled thumb: status=%d body=%q", res.StatusCode, body)
	}

	cases := []struct {
		id     int64
		status int
		code   string
	}{
		{pendingID, 425, "thumbnail_pending"},
		{availID, 404, "thumbnail_unavailable"},
		{failedID, 500, "thumbnail_failed"},
		{missingID, 404, "thumbnail_missing"},
		{unreadableID, 500, "thumbnail_failed"},
		{corruptID, 500, "thumbnail_unreadable"},
	}
	for _, c := range cases {
		res, body = get("/api/events/" + itoa(c.id) + "/thumb?w=64")
		if res.StatusCode != c.status || errCode(body) != c.code {
			t.Fatalf("id %d: status=%d code=%q body=%s, want %d %q", c.id, res.StatusCode, errCode(body), body, c.status, c.code)
		}
		if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("id %d non-ready cache-control = %q", c.id, cc)
		}
	}
	// Legacy rows (no persisted state) derive from the file on disk.
	res, body = get("/api/events/" + itoa(legacyID) + "/thumb")
	if res.StatusCode != 200 || len(body) < 3 {
		t.Fatalf("legacy thumb: status=%d", res.StatusCode)
	}

	// Detail: same state as the endpoint.
	res, body = get("/api/events/" + itoa(pendingID))
	if res.StatusCode != 200 {
		t.Fatalf("detail status=%d", res.StatusCode)
	}
	var det map[string]any
	if err := json.Unmarshal(body, &det); err != nil {
		t.Fatalf("detail json: %v", err)
	}
	if det["thumb_state"] != runtime.ThumbPending || det["thumb_error"] != runtime.ThumbErrNoRGBFrame {
		t.Fatalf("detail thumb = %v / %v", det["thumb_state"], det["thumb_error"])
	}
	if det["clip_state"] != "none" {
		t.Fatalf("detail clip_state = %v, want none (independent of snapshot)", det["clip_state"])
	}

	// List: every row carries the same derived snapshot state.
	res, body = get("/api/events?lens=cam1%231&limit=20")
	if res.StatusCode != 200 {
		t.Fatalf("list status=%d body=%s", res.StatusCode, body)
	}
	var list struct {
		Events []struct {
			ID         int64  `json:"id"`
			ThumbState string `json:"thumb_state"`
			ThumbError string `json:"thumb_error"`
		} `json:"events"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("list json: %v", err)
	}
	got := map[int64][2]string{}
	for _, e := range list.Events {
		got[e.ID] = [2]string{e.ThumbState, e.ThumbError}
	}
	want := map[int64][2]string{
		readyID:      {runtime.ThumbReady, ""},
		pendingID:    {runtime.ThumbPending, runtime.ThumbErrNoRGBFrame},
		availID:      {runtime.ThumbUnavailable, runtime.ThumbErrSourceExpired},
		failedID:     {runtime.ThumbFailed, runtime.ThumbErrJPEGEncode},
		missingID:    {thumbStateMissing, "file_missing"},
		unreadableID: {thumbStateFailed, "file_unreadable"},
		corruptID:    {runtime.ThumbReady, ""},
		legacyID:     {runtime.ThumbReady, ""},
	}
	for id, w := range want {
		if got[id] != w {
			t.Fatalf("list id %d thumb = %v, want %v", id, got[id], w)
		}
	}
}

// KJ-R51: live SSE pushes derive clip_state/thumb_state so a card rendered
// from the stream matches the same event fetched after a refresh.
func TestEventStreamAnnotatesSnapshotAndClipState(t *testing.T) {
	fake := &fakeStreamLive{}
	h := newHarnessWith(t, fake)
	token := h.login(t)
	res := openStream(t, h, token)
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("stream status=%d", res.StatusCode)
	}
	br := bufio.NewReader(res.Body)
	// Drain the retry preamble, then push one pending event.
	if line := readLine(t, br); line != "retry: 3000" {
		t.Fatalf("first line = %q", line)
	}
	if line := readLine(t, br); line != "" {
		t.Fatalf("preamble blank line = %q", line)
	}
	fake.last() <- runtime.EventNote{Kind: runtime.NoteEvent, Event: store.Event{
		ID: 4242, Type: "motion", ThumbState: runtime.ThumbPending, ThumbError: runtime.ThumbErrConcealment,
	}}
	if line := readLine(t, br); line != "event: event" {
		t.Fatalf("event line = %q", line)
	}
	line := strings.TrimPrefix(readLine(t, br), "data: ")
	var note runtime.EventNote
	if err := json.Unmarshal([]byte(line), &note); err != nil {
		t.Fatalf("stream json: %v (%q)", err, line)
	}
	if note.Event.ThumbState != runtime.ThumbPending || note.Event.ThumbError != runtime.ThumbErrConcealment {
		t.Fatalf("stream event thumb = %q/%q", note.Event.ThumbState, note.Event.ThumbError)
	}
	if note.Event.ClipState != "none" {
		t.Fatalf("stream event clip_state = %q, want none", note.Event.ClipState)
	}
}
