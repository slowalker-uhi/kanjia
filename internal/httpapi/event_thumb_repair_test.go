package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/recorder"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// KJ-R52: the on-demand snapshot repair endpoint only accepts a single event
// id, only offers repair when the event's own start frame sits inside a
// readable raw segment, answers ready/pending idempotently, and maps a rate
// limit or full queue to a retryable status without claiming the source
// expired.
func TestEventThumbRepairEndpointStates(t *testing.T) {
	live := &clipTestLive{thumbRepairResult: runtime.ThumbRepairResult{
		ThumbState: "pending", ThumbAttempt: 6, Accepted: true, RequestedAtMS: 777_000,
	}}
	dir := t.TempDir()
	h := newHarnessCfg(t, live, func(c *config.Config) { c.Storage.RecordingsDir = dir })
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	raw := filepath.Join(dir, "raw.mp4")
	if err := os.WriteFile(raw, make([]byte, 256), 0o644); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UnixMilli() - 120_000
	if _, err := h.st.InsertSegment(ctx, store.Segment{
		LensID: "cam1#1", Path: raw, StartMS: base, EndMS: base + 20_000,
		Bytes: 1 << 20, Codec: "h264", Width: 1280, Height: 720, Closed: true,
	}); err != nil {
		t.Fatal(err)
	}

	id1, err := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "motion", StartMS: base + 5_000, EndMS: base + 8_000,
		Detections: "[]", ThumbState: "unavailable", ThumbError: "source_frame_expired", ThumbAttempt: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	retryPath := fmt.Sprintf("/api/events/%d/thumb/retry", id1)

	// Detail and list agree: the repair is offered (unavailable terminal +
	// readable anchor frame inside the event's own window).
	res, detail := h.do(t, http.MethodGet, fmt.Sprintf("/api/events/%d", id1), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("detail: %d %v", res.StatusCode, detail)
	}
	if detail["thumb_state"] != "unavailable" || detail["thumb_repair"] != true ||
		detail["raw_status"] != "full" {
		t.Fatalf("detail repair fields: %v", detail)
	}
	if _, has := detail["thumb_retry_after_ms"]; has {
		t.Fatalf("unrequested event has cooldown: %v", detail["thumb_retry_after_ms"])
	}
	res, list := h.do(t, http.MethodGet, "/api/events?limit=10", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("list: %d %v", res.StatusCode, list)
	}
	rows := list["events"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["thumb_repair"] != true {
		t.Fatalf("list repair fields: %v", rows)
	}

	// Unauthorized is rejected before any task is considered.
	if res, _ := h.do(t, http.MethodPost, retryPath, "", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status=%d, want 401", res.StatusCode)
	}
	// Batch/range parameters and non-empty bodies are refused: one event id
	// in the path is the whole contract.
	for _, p := range []string{retryPath + "?ids=1,2", retryPath + "?from=0&to=9", retryPath + "?limit=5", retryPath + "?all=1"} {
		res, body := h.do(t, http.MethodPost, p, token, nil)
		if res.StatusCode != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "单个事件") {
			t.Fatalf("batch query %s: %d %v", p, res.StatusCode, body)
		}
	}
	res, body := h.do(t, http.MethodPost, retryPath, token, map[string]any{"ids": []int{1, 2}})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("batch body: %d %v", res.StatusCode, body)
	}
	if live.thumbRepairID != 0 {
		t.Fatalf("rejected request reached the runtime: id=%d", live.thumbRepairID)
	}

	// Accepted: 202 with the task identity, no local path, source coverage.
	res, body = h.do(t, http.MethodPost, retryPath, token, nil)
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("accepted: %d %v", res.StatusCode, body)
	}
	if body["accepted"] != true || body["thumb_state"] != "pending" || body["thumb_attempt"].(float64) != 6 ||
		body["requested_at_ms"].(float64) != 777_000 || body["event_id"].(float64) != float64(id1) {
		t.Fatalf("accepted body: %v", body)
	}
	if live.thumbRepairID != id1 {
		t.Fatalf("runtime repair id = %d, want %d", live.thumbRepairID, id1)
	}
	sc, ok := body["source_coverage"].(map[string]any)
	if !ok || sc["available"] != true || sc["raw_status"] != "full" {
		t.Fatalf("source_coverage: %v", body["source_coverage"])
	}
	if strings.Contains(fmt.Sprint(body), dir) || strings.Contains(fmt.Sprint(body), "/") {
		// No filesystem path may leak in any field.
		for k, v := range body {
			if k == "source_coverage" {
				continue
			}
			if strings.Contains(fmt.Sprint(v), "/") && k != "error" {
				t.Fatalf("field %s leaked a path-like value: %v", k, v)
			}
		}
	}

	// Idempotent ready/pending answers come back as 200 without enqueueing.
	live.thumbRepairResult = runtime.ThumbRepairResult{ThumbState: "ready", ThumbAttempt: 6, Reason: "already_ready"}
	res, body = h.do(t, http.MethodPost, retryPath, token, nil)
	if res.StatusCode != http.StatusOK || body["accepted"] != false || body["reason"] != "already_ready" ||
		body["thumb_state"] != "ready" {
		t.Fatalf("already_ready: %d %v", res.StatusCode, body)
	}
	live.thumbRepairResult = runtime.ThumbRepairResult{ThumbState: "pending", ThumbAttempt: 6, Reason: "already_pending"}
	res, body = h.do(t, http.MethodPost, retryPath, token, nil)
	if res.StatusCode != http.StatusOK || body["reason"] != "already_pending" {
		t.Fatalf("already_pending: %d %v", res.StatusCode, body)
	}

	// Rate limited: 429 with retry_after_ms, still unavailable/pending state.
	live.thumbRepairErr = runtime.ErrThumbRateLimited
	live.thumbRepairResult = runtime.ThumbRepairResult{ThumbState: "unavailable", ThumbAttempt: 5, RetryAfterMS: 2_500}
	res, body = h.do(t, http.MethodPost, retryPath, token, nil)
	if res.StatusCode != http.StatusTooManyRequests || body["code"] != "thumb_rate_limited" ||
		body["retry_after_ms"].(float64) != 2_500 || body["accepted"] != false {
		t.Fatalf("rate limited: %d %v", res.StatusCode, body)
	}
	// Queue full: 503 retryable, never a fake source expiration.
	live.thumbRepairErr = runtime.ErrThumbQueueFull
	live.thumbRepairResult = runtime.ThumbRepairResult{ThumbState: "unavailable", ThumbAttempt: 5, RetryAfterMS: 3_000}
	res, body = h.do(t, http.MethodPost, retryPath, token, nil)
	if res.StatusCode != http.StatusServiceUnavailable || body["code"] != "thumb_queue_full" ||
		body["retry_after_ms"].(float64) != 3_000 || body["thumb_state"] != "unavailable" {
		t.Fatalf("queue full: %d %v", res.StatusCode, body)
	}
	// A race lost between annotation and claim is a conflict, not a success.
	live.thumbRepairErr = nil
	live.thumbRepairResult = runtime.ThumbRepairResult{ThumbState: "pending", ThumbAttempt: 5, Reason: "state_changed"}
	res, body = h.do(t, http.MethodPost, retryPath, token, nil)
	if res.StatusCode != http.StatusConflict || body["code"] != "thumb_repair_not_accepted" {
		t.Fatalf("state_changed: %d %v", res.StatusCode, body)
	}

	// No readable source: the button is not offered and the endpoint never
	// reaches the runtime.
	live.thumbRepairID = 0
	live.recStats = nil
	id2, _ := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "pet", StartMS: base + 100_000, EndMS: base + 102_000,
		Detections: "[]", ThumbState: "unavailable", ThumbError: "file_missing", ThumbAttempt: 1,
	})
	_, detail2 := h.do(t, http.MethodGet, fmt.Sprintf("/api/events/%d", id2), token, nil)
	if v, ok := detail2["thumb_repair"]; ok && v != false {
		t.Fatalf("no-source detail offered repair: %v", detail2)
	}
	if detail2["thumb_repair_reason"] != "no_source" || detail2["raw_status"] != "none" {
		t.Fatalf("no-source detail: %v", detail2)
	}
	res, body = h.do(t, http.MethodPost, fmt.Sprintf("/api/events/%d/thumb/retry", id2), token, nil)
	if res.StatusCode != http.StatusConflict || body["code"] != "thumb_no_source" ||
		body["reason"] != "no_source" || body["accepted"] != false {
		t.Fatalf("no-source retry: %d %v", res.StatusCode, body)
	}
	if live.thumbRepairID != 0 {
		t.Fatalf("no-source request reached the runtime: id=%d", live.thumbRepairID)
	}

	// The open recording tail covers the event but its frame is not committed
	// yet: the reason is "still writing", not "no source".
	live.recStats = []recorder.RecorderStats{{
		Lens: "cam1#1", Open: true, StartMS: base + 95_000, LastVideoMS: time.Now().UnixMilli(),
	}}
	id3, _ := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "vehicle", StartMS: base + 100_000, EndMS: base + 102_000,
		Detections: "[]", ThumbState: "unavailable", ThumbError: "file_missing", ThumbAttempt: 1,
	})
	_, detail3 := h.do(t, http.MethodGet, fmt.Sprintf("/api/events/%d", id3), token, nil)
	if v, ok := detail3["thumb_repair"]; ok && v != false {
		t.Fatalf("pending-source detail offered repair: %v", detail3)
	}
	if detail3["raw_status"] != "pending" || detail3["thumb_repair_reason"] != "source_pending" {
		t.Fatalf("pending-source detail: %v", detail3)
	}
	res, body = h.do(t, http.MethodPost, fmt.Sprintf("/api/events/%d/thumb/retry", id3), token, nil)
	if res.StatusCode != http.StatusConflict || body["code"] != "thumb_source_pending" {
		t.Fatalf("source_pending retry: %d %v", res.StatusCode, body)
	}
	if live.thumbRepairID != 0 {
		t.Fatalf("source_pending request reached the runtime: id=%d", live.thumbRepairID)
	}

	// Ready and pending rows are answered from the row itself, without calling
	// the runtime.
	readyFile := filepath.Join(dir, "ready.jpg")
	if err := os.WriteFile(readyFile, []byte{0xFF, 0xD8, 0xFF, 0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	id4, _ := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "person", StartMS: base + 1_000, EndMS: base + 2_000,
		Detections: "[]", ThumbState: "ready", ThumbPath: readyFile, ThumbAttempt: 4,
	})
	res, body = h.do(t, http.MethodPost, fmt.Sprintf("/api/events/%d/thumb/retry", id4), token, nil)
	if res.StatusCode != http.StatusOK || body["reason"] != "already_ready" || body["thumb_state"] != "ready" {
		t.Fatalf("ready row: %d %v", res.StatusCode, body)
	}
	id5, _ := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "person", StartMS: base + 3_000, EndMS: base + 4_000,
		Detections: "[]", ThumbState: "pending", ThumbError: "no_rgb_frame", ThumbAttempt: 2,
	})
	res, body = h.do(t, http.MethodPost, fmt.Sprintf("/api/events/%d/thumb/retry", id5), token, nil)
	if res.StatusCode != http.StatusOK || body["reason"] != "already_pending" || body["thumb_attempt"].(float64) != 2 {
		t.Fatalf("pending row: %d %v", res.StatusCode, body)
	}
	if live.thumbRepairID != 0 {
		t.Fatalf("ready/pending rows reached the runtime: id=%d", live.thumbRepairID)
	}

	// Missing event and bad id.
	if res, _ := h.do(t, http.MethodPost, "/api/events/999999/thumb/retry", token, nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("missing event status=%d, want 404", res.StatusCode)
	}
	if res, _ := h.do(t, http.MethodPost, "/api/events/abc/thumb/retry", token, nil); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad id status=%d, want 400", res.StatusCode)
	}
}
