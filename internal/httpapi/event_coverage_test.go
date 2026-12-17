package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/store"
)

// Raw recording coverage and the event clip are separate resources: an event
// with no clip can still sit inside a saved raw segment, a stale clip pointer
// must read as missing, and a gap must read as "no recording" instead of
// pretending (KJ-R35-007).
func TestEventMediaCoverage(t *testing.T) {
	h := newHarness(t)
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	dir := t.TempDir()

	writeFile := func(name string, size int) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rawA := writeFile("raw-a.mp4", 100)
	clipA := writeFile("clip-a.mp4", 50)

	base := time.Now().UnixMilli() - 20_000
	mustSeg := func(path string, from, to int64) {
		t.Helper()
		if _, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: path, StartMS: from, EndMS: to,
			Bytes: 1 << 20, Codec: "h264", Width: 1280, Height: 720, Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// One segment covers base+0..base+20s; the partial event extends past it
	// into an empty gap.
	mustSeg(rawA, base, base+20_000)

	mk := func(typ string, from, to int64, clip string) string {
		t.Helper()
		id, err := h.st.InsertEvent(ctx, store.Event{
			LensID: "cam1#1", Type: typ, StartMS: from, EndMS: to,
			Detections: "[]", ClipPath: clip,
		})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%d", id)
	}
	fullID := mk("person", base+5_000, base+10_000, clipA)
	partialID := mk("vehicle", base+15_000, base+35_000, filepath.Join(dir, "missing.mp4"))
	noneID := mk("pet", base+100_000, base+105_000, "")

	res, body := h.do(t, http.MethodGet, fmt.Sprintf("/api/events?from=%d&to=%d&limit=50", base-1000, base+200_000), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("list events: %d %v", res.StatusCode, body)
	}
	got := map[string]map[string]any{}
	for _, raw := range body["events"].([]any) {
		ev := raw.(map[string]any)
		got[fmt.Sprintf("%.0f", ev["id"].(float64))] = ev
	}
	check := func(id, wantStatus string, wantCovered float64, wantClip string) {
		t.Helper()
		ev, ok := got[id]
		if !ok {
			t.Fatalf("event %s missing from response: %v", id, got)
		}
		if ev["raw_status"] != wantStatus {
			t.Fatalf("event %s raw_status = %v, want %s (%v)", id, ev["raw_status"], wantStatus, ev)
		}
		if covered, _ := ev["raw_coverage_ms"].(float64); covered != wantCovered {
			t.Fatalf("event %s raw_coverage_ms = %v, want %v", id, ev["raw_coverage_ms"], wantCovered)
		}
		if ev["clip_state"] != wantClip {
			t.Fatalf("event %s clip_state = %v, want %s", id, ev["clip_state"], wantClip)
		}
	}
	check(fullID, "full", 5000, "ready")
	check(partialID, "partial", 5000, "missing")
	check(noneID, "none", 0, "none")

	// Single-event detail annotates the same way (detail is not a second source
	// of truth that could disagree with the list).
	res, detail := h.do(t, http.MethodGet, "/api/events/"+fullID, token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("event detail: %d %v", res.StatusCode, detail)
	}
	if detail["raw_status"] != "full" || detail["clip_state"] != "ready" {
		t.Fatalf("detail media fields disagree: %v", detail)
	}
}
