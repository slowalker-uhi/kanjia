package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/store"
)

// The coverage-input diagnostic must return the same canonical input and
// contract result the online event detail uses, without any local paths
// (KJ-R57-003).
func TestEventCoverageInputMatchesDetail(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.Storage.RecordingsDir = dir })
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()

	seg := filepath.Join(dir, "seg.mp4")
	if err := os.WriteFile(seg, make([]byte, 128), 0o644); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UnixMilli() - 60_000
	if _, err := h.st.InsertSegment(ctx, store.Segment{
		LensID: "cam1#1", Path: seg, StartMS: base, EndMS: base + 15_000,
		Bytes: 1024, Codec: "h264", Width: 1280, Height: 720, Closed: true,
	}); err != nil {
		t.Fatal(err)
	}
	id, err := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "person",
		StartMS: base, EndMS: base + 12_000,
		FirstSeenMS: base + 5_000, ConfirmMS: base + 6_000, LastConfirmMS: base + 8_000,
		PolicyPreMS: 5_000, PolicyPostMS: 10_000, PolicyMode: "ai_targets", PolicyRev: 1,
		AnchorQuality: "estimated", AnchorSource: "decode_output_clock", AnchorReason: "test",
		Detections: "[]",
	})
	if err != nil {
		t.Fatal(err)
	}
	evID := fmt.Sprintf("%d", id)

	res, detail := h.do(t, http.MethodGet, "/api/events/"+evID, token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("detail: %d %v", res.StatusCode, detail)
	}
	res, diag := h.do(t, http.MethodGet, "/api/events/"+evID+"/coverage-input", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("coverage-input: %d %v", res.StatusCode, diag)
	}
	if diag["has_policy"] != true {
		t.Fatalf("has_policy = %v", diag["has_policy"])
	}
	if _, ok := diag["input"].(map[string]any); !ok {
		t.Fatalf("missing canonical input: %v", diag)
	}
	if _, ok := diag["eligibility"].(map[string]any); !ok {
		t.Fatalf("missing eligibility: %v", diag)
	}
	if _, leaked := diag["segments"]; leaked {
		t.Fatalf("diagnostic leaks raw segments/paths: %v", diag)
	}
	result := diag["result"].(map[string]any)
	cov := detail["coverage"].(map[string]any)
	for _, k := range []string{"required_from_ms", "required_to_ms", "required_ms",
		"covered_ms", "first_available_ms", "pending_tail_ms", "unrecoverable_ms",
		"pre_missing_ms", "pre_pending_ms", "pre_ok", "pending_until_ms"} {
		want := cov[k]
		if want == nil {
			want = float64(0)
		}
		if result[k] != want {
			t.Fatalf("result.%s=%v detail.coverage.%s=%v", k, result[k], k, cov[k])
		}
	}
	for _, k := range []string{"status", "pre_state"} {
		want := cov[k]
		if want == nil {
			want = ""
		}
		if result[k] != want {
			t.Fatalf("result.%s=%v detail.coverage.%s=%v", k, result[k], k, cov[k])
		}
	}
	// No token → 401 (read-only diagnostic still requires auth).
	res, _ = h.do(t, http.MethodGet, "/api/events/"+evID+"/coverage-input", "", nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d, want 401", res.StatusCode)
	}
}
