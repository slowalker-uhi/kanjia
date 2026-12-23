package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// coverTestLive embeds Live so only the cover endpoints are exercised here;
// the bounded job itself is covered by runtime tests.
type coverTestLive struct {
	Live
	job runtime.CoverJob
}

func (f *coverTestLive) RequestCoverCandidates(ctx context.Context, eventID int64) (runtime.CoverJob, error) {
	return f.job, nil
}
func (f *coverTestLive) GetCoverJob(eventID int64, jobID string) (runtime.CoverJob, bool) {
	if jobID == f.job.JobID {
		return f.job, true
	}
	return runtime.CoverJob{}, false
}
func (f *coverTestLive) CoverCandidateFile(eventID int64, jobID string, idx int) (string, bool) {
	return "", false
}
func (f *coverTestLive) ApplyCoverCandidate(ctx context.Context, eventID int64, jobID string, idx int) (runtime.CoverJob, error) {
	return runtime.CoverJob{}, runtime.ErrCoverStale
}
func (f *coverTestLive) UndoCoverCandidate(ctx context.Context, eventID int64, jobID string) (runtime.CoverJob, error) {
	return runtime.CoverJob{}, runtime.ErrCoverUndoUnavailable
}

// Round 60 (KJ-R60-001/002/003): the cover candidate workbench is bounded,
// single-event, authenticated and never accepts paths or commands from the
// client. The current cover stays untouched until an explicit apply.
func TestCoverCandidateEndpoints(t *testing.T) {
	dir := t.TempDir()
	live := &coverTestLive{job: runtime.CoverJob{
		JobID: "1-1000", EventID: 1, State: "failed", ReasonCode: "no_media",
		Recommended: -1, AppliedIndex: -1,
	}}
	h := newHarnessCfg(t, live, func(c *config.Config) { c.Storage.RecordingsDir = dir })
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	base := time.Now().UnixMilli() - 60_000
	id, err := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "motion", StartMS: base, EndMS: base + 5_000,
		Detections: "[]",
	})
	if err != nil {
		t.Fatal(err)
	}
	evID := strconv.FormatInt(id, 10)

	res, job := h.do(t, http.MethodPost, "/api/events/"+evID+"/cover-candidates", token, nil)
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("create status = %d body=%v", res.StatusCode, job)
	}
	jobID, _ := job["job_id"].(string)
	if jobID == "" {
		t.Fatalf("missing job_id: %v", job)
	}
	res, got := h.do(t, http.MethodGet, "/api/events/"+evID+"/cover-candidates/"+jobID, token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("get job status = %d", res.StatusCode)
	}
	if st, _ := got["state"].(string); st != "failed" {
		t.Fatalf("job state = %v", got["state"])
	}

	// Unknown job / frame / apply are 404, never a panic or a fake success.
	res, _ = h.do(t, http.MethodGet, "/api/events/"+evID+"/cover-candidates/nope", token, nil)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown job status = %d", res.StatusCode)
	}
	res, _ = h.do(t, http.MethodGet, "/api/events/"+evID+"/cover-candidates/nope/frames/0", token, nil)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown frame status = %d", res.StatusCode)
	}
	res, _ = h.do(t, http.MethodPost, "/api/events/"+evID+"/cover-candidates/"+jobID+"/apply", token, map[string]any{"index": 0})
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("stale apply status = %d", res.StatusCode)
	}
	res, _ = h.do(t, http.MethodPost, "/api/events/"+evID+"/cover-candidates/"+jobID+"/undo", token, nil)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("undo unavailable status = %d", res.StatusCode)
	}

	// No token → 401.
	res, _ = h.do(t, http.MethodPost, "/api/events/"+evID+"/cover-candidates", "", nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d", res.StatusCode)
	}
}
