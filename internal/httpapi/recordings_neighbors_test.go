package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"kanjia/internal/store"
)

// The playback page's empty-day state needs real navigation answers from the
// index: the last saved segment before a day, the first one after it, and the
// newest/oldest segment of the lens (KJ-R40-001). It must never guess from a
// different lens.
func TestRecordingNeighborsEndpoint(t *testing.T) {
	h := newHarness(t)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	base := time.Now().UnixMilli() - 10*24*60*60*1000
	// Align to a local midnight so the "empty day" query lands in a gap.
	day := int64(24 * 60 * 60 * 1000)
	insert := func(lens string, from, to int64) {
		t.Helper()
		if _, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: lens, Path: fmt.Sprintf("/tmp/n-%s-%d.mp4", lens, from), StartMS: from, EndMS: to,
			Bytes: 1000, Codec: "h265", Width: 2560, Height: 1440, Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Two saved days: base-3d and base-1d, and a different lens in between.
	insert("cam1#1", base-3*day, base-3*day+60_000)
	insert("cam1#1", base-day, base-day+60_000)
	insert("cam9#1", base-2*day, base-2*day+60_000)

	tEmpty := base - 2*day // no recording on this day for cam1#1
	res, body := h.do(t, http.MethodGet,
		"/api/recordings/neighbors?lens=cam1%231&t="+itoa(tEmpty), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("neighbors: %d %v", res.StatusCode, body)
	}
	if body["count"].(float64) != 2 {
		t.Fatalf("count = %v, want 2 (other lens must not leak in)", body["count"])
	}
	prev, _ := body["prev"].(map[string]any)
	next, _ := body["next"].(map[string]any)
	latest, _ := body["latest"].(map[string]any)
	oldest, _ := body["oldest"].(map[string]any)
	if prev == nil || int64(prev["start_ms"].(float64)) != base-3*day {
		t.Fatalf("prev = %v, want base-3d", body["prev"])
	}
	if next == nil || int64(next["start_ms"].(float64)) != base-day {
		t.Fatalf("next = %v, want base-1d", body["next"])
	}
	if latest == nil || int64(latest["start_ms"].(float64)) != base-day {
		t.Fatalf("latest = %v, want base-1d", body["latest"])
	}
	if oldest == nil || int64(oldest["start_ms"].(float64)) != base-3*day {
		t.Fatalf("oldest = %v, want base-3d", body["oldest"])
	}
	if body["open"] != nil || body["mode"] != nil {
		t.Fatalf("without a live runtime open/mode must be null: %v %v", body["open"], body["mode"])
	}

	// A lens with no saved recordings: every neighbor is null, count 0.
	res, body = h.do(t, http.MethodGet, "/api/recordings/neighbors?lens=cam2%231&t="+itoa(tEmpty), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("neighbors empty lens: %d %v", res.StatusCode, body)
	}
	if body["count"].(float64) != 0 || body["prev"] != nil || body["next"] != nil || body["latest"] != nil || body["oldest"] != nil {
		t.Fatalf("empty lens neighbors = %v", body)
	}

	res, _ = h.do(t, http.MethodGet, "/api/recordings/neighbors", token, nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing lens: status=%d, want 400", res.StatusCode)
	}
}

// The storage panel's per-lens card shows the newest saved segment, the count
// of recording-enabled lenses and (when the runtime reports it) live health and
// mode state. Recording-enabled must count real enabled+record lenses, not all
// configured lenses (KJ-R40-003).
func TestStorageSummaryLensHealthAndLatest(t *testing.T) {
	h := newHarness(t)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	if err := h.st.PutLens(ctx, store.Lens{ID: "cam1#2", CameraID: "cam1", Channel: 2, Name: "lens 2", Enabled: true, Record: false}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	if _, err := h.st.InsertSegment(ctx, store.Segment{
		LensID: "cam1#1", Path: "/tmp/latest.mp4", StartMS: now - 600_000, EndMS: now - 300_000,
		Bytes: 2_000_000, Codec: "h265", Width: 2560, Height: 1440, Closed: true,
	}); err != nil {
		t.Fatal(err)
	}
	res, body := h.do(t, http.MethodGet, "/api/storage", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("storage: %d %v", res.StatusCode, body)
	}
	if body["recording_enabled"].(float64) != 1 {
		t.Fatalf("recording_enabled = %v, want 1", body["recording_enabled"])
	}
	lenses, _ := body["lenses"].([]any)
	if len(lenses) != 2 {
		t.Fatalf("lenses = %d, want 2", len(lenses))
	}
	var row map[string]any
	for _, raw := range lenses {
		m := raw.(map[string]any)
		if m["lens"] == "cam1#1" {
			row = m
		}
	}
	if row == nil {
		t.Fatal("cam1#1 missing from storage rows")
	}
	lat, _ := row["latest"].(map[string]any)
	if lat == nil {
		t.Fatalf("latest segment missing: %v", row)
	}
	if lat["width"].(float64) != 2560 || lat["height"].(float64) != 1440 || lat["codec"] != "h265" {
		t.Fatalf("latest = %v", lat)
	}
	if row["open"] != nil {
		t.Fatalf("idle row must not carry an open segment object: %v", row["open"])
	}
	if row["health"] != nil || row["mode_state"] != nil {
		t.Fatalf("without a live runtime health/mode_state must be null: %v %v", row["health"], row["mode_state"])
	}
}
