package httpapi

import (
	"net/http"
	"testing"
	"time"

	"kanjia/internal/store"
)

func TestUnionIntervals(t *testing.T) {
	iv := []interval{{0, 10}, {5, 15}, {20, 30}, {30, 40}, {50, 55}}
	merged := unionIntervals(iv)
	if len(merged) != 3 {
		t.Fatalf("merged = %v", merged)
	}
	if got := unionMS(iv); got != 40 {
		t.Fatalf("unionMS = %d, want 40", got)
	}
	if unionMS(nil) != 0 {
		t.Fatal("empty union should be 0")
	}
}

// The 24h summary clips coverage to the window, merges overlaps, apportions
// boundary-crossing bytes as an estimate, and reports the real media mix
// (KJ-R37-004).
func TestStorageSummaryCoverageAndEstimate(t *testing.T) {
	h := newHarnessCfg(t, nil, nil)
	token := h.login(t)

	res, body := h.do(t, http.MethodPost, "/api/cameras", token, map[string]any{
		"name": "yard", "model": "isa.camera.hlmax", "did": "1066217603", "host": "192.168.50.14", "channels": 1,
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create camera: %d %v", res.StatusCode, body)
	}
	camID, _ := body["id"].(string)
	lensID := camID + "#1"

	now := time.Now().UnixMilli()
	hour := int64(time.Hour / time.Millisecond)
	segs := []store.Segment{
		// Crosses the window start: only the last hour is inside the 24h window.
		{LensID: lensID, Path: "/tmp/seg1.mp4", StartMS: now - 25*hour, EndMS: now - 23*hour, Bytes: 3_600_000, Codec: "h265", Width: 2560, Height: 1440, Closed: true},
		// Inside the window.
		{LensID: lensID, Path: "/tmp/seg2.mp4", StartMS: now - 2*hour, EndMS: now - 1*hour, Bytes: 7_200_000, Codec: "h265", Width: 640, Height: 360, Closed: true},
		// Overlaps seg2 by 30 minutes: coverage must count the overlap once.
		{LensID: lensID, Path: "/tmp/seg3.mp4", StartMS: now - 90*60*1000, EndMS: now - 30*60*1000, Bytes: 3_600_000, Codec: "h265", Width: 640, Height: 360, Closed: true},
	}
	for _, s := range segs {
		if _, err := h.st.InsertSegment(t.Context(), s); err != nil {
			t.Fatalf("insert segment: %v", err)
		}
	}

	res, body = h.do(t, http.MethodGet, "/api/storage", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("storage: %d %v", res.StatusCode, body)
	}
	if body["bytes_24h"].(float64) != 14_400_000 || body["count_24h"].(float64) != 3 {
		t.Fatalf("bytes_24h/count_24h = %v/%v", body["bytes_24h"], body["count_24h"])
	}
	// 3.6MB over 2h → 1.8MB for the 1h inside the window.
	// The handler's window is a few milliseconds later than `now`, so allow a
	// small tolerance for boundary-apportioned values.
	if got := body["bytes_24h_estimate"].(float64); got < 12_590_000 || got > 12_610_000 {
		t.Fatalf("bytes_24h_estimate = %v, want ~12600000", got)
	}
	lenses, _ := body["lenses"].([]any)
	if len(lenses) != 1 {
		t.Fatalf("lenses = %v", body["lenses"])
	}
	row := lenses[0].(map[string]any)
	cov := row["coverage_ms_24h"].(float64)
	if cov < 8_999_000 || cov > 9_000_000 {
		t.Fatalf("coverage_ms_24h = %v, want ~9000000", cov)
	}
	if gap := row["gap_ms_24h"].(float64); gap < 77_400_000 || gap > 77_401_000 {
		t.Fatalf("gap_ms_24h = %v, want ~77400000", gap)
	}
	if br := row["bitrate_kbps"].(float64); br != 12 && br != 13 {
		t.Fatalf("bitrate_kbps = %v, want 12 or 13", br)
	}
	dist, _ := row["distribution"].([]any)
	if len(dist) != 2 {
		t.Fatalf("distribution = %v", row["distribution"])
	}
	// First bucket sorted by width desc: 2560x1440, 1h coverage.
	first := dist[0].(map[string]any)
	if first["width"].(float64) != 2560 || first["coverage_ms"].(float64) < 3_599_000 || first["coverage_ms"].(float64) > 3_600_000 {
		t.Fatalf("first bucket = %v", first)
	}
	// 640x360 bucket: seg2 (1h) + seg3 (1h) minus 30m overlap = 1.5h.
	second := dist[1].(map[string]any)
	if second["width"].(float64) != 640 || second["coverage_ms"].(float64) < 5_399_000 || second["coverage_ms"].(float64) > 5_400_000 {
		t.Fatalf("second bucket = %v", second)
	}
	if second["count"].(float64) != 2 {
		t.Fatalf("second bucket count = %v", second["count"])
	}
}
