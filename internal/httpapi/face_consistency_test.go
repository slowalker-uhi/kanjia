package httpapi

import (
	"context"
	"net/http"
	"testing"

	"kanjia/internal/runtime"
)

// consistencyLive answers the read-only face consistency survey and records
// how often the handler asked for it.
type consistencyLive struct {
	Live
	calls int
	rep   runtime.FaceConsistencyReport
}

func (c *consistencyLive) FaceConsistency(context.Context) runtime.FaceConsistencyReport {
	c.calls++
	return c.rep
}

func TestFaceConsistencyEndpointReportsAnonymousCounts(t *testing.T) {
	live := &consistencyLive{rep: runtime.FaceConsistencyReport{
		Checked: 16, Consistent: 10, Suspect: 6, NeedsReview: 6,
		UnknownModel: 14, Threshold: 0.5,
	}}
	h := newHarnessWith(t, live)
	token := h.login(t)

	res, body := h.do(t, http.MethodGet, "/api/faces/consistency", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("consistency: %d %v", res.StatusCode, body)
	}
	if live.calls != 1 {
		t.Errorf("handler called FaceConsistency %d times, want 1", live.calls)
	}
	for _, key := range []string{
		"checked", "consistent", "suspect", "missing", "unsupported",
		"unknown_model", "other_model", "needs_review", "threshold",
	} {
		if _, ok := body[key]; !ok {
			t.Errorf("report has no %q — the settings page prints it", key)
		}
	}
	if got, _ := body["needs_review"].(float64); got != 6 {
		t.Errorf("needs_review = %v, want 6", got)
	}
	if got, _ := body["unknown_model"].(float64); got != 14 {
		t.Errorf("unknown_model = %v, want 14", got)
	}
	// The report is anonymous: it must not carry names, person ids or vectors.
	for _, key := range []string{"persons", "faces", "items", "rows", "names", "vec"} {
		if _, ok := body[key]; ok {
			t.Errorf("consistency report must stay anonymous, found %q", key)
		}
	}
}
