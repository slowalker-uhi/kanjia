package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kanjia/internal/store"
)

type patchLensLive struct {
	Live
	reloads    int
	detections []string
}

func (f *patchLensLive) Reload(context.Context) error { f.reloads++; return nil }

func (f *patchLensLive) SetLensDetection(_ context.Context, lensID string, motion, ai bool, settings string) {
	f.detections = append(f.detections, lensID)
}

// KJ-R69-006: toggling detection on a lens has to re-evaluate the camera's
// idle/active state: enabling connects it (SetLensDetection), disabling the
// last detector stops the dial loop again (Reload).
func TestPatchLensDetectionTriggersReload(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if err := h.st.PutCamera(ctx, store.Camera{ID: "cam1", Name: "yard", Enabled: true, Host: "192.168.50.9", Channels: 1}); err != nil {
		t.Fatalf("put camera: %v", err)
	}
	if err := h.st.PutLens(ctx, store.Lens{ID: "cam1#1", CameraID: "cam1", Channel: 1, Name: "lens1", Enabled: true}); err != nil {
		t.Fatalf("put lens: %v", err)
	}
	live := &patchLensLive{}
	s := &Server{d: Deps{Cfg: h.cfg, Store: h.st, Live: live}}

	req := httptest.NewRequest(http.MethodPatch, "/api/lenses/cam1%231", strings.NewReader(`{"detect":true}`))
	req.SetPathValue("id", "cam1#1")
	rec := httptest.NewRecorder()
	s.handlePatchLens(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch lens status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(live.detections) != 1 || live.detections[0] != "cam1#1" {
		t.Fatalf("SetLensDetection calls = %v, want [cam1#1]", live.detections)
	}
	if live.reloads != 1 {
		t.Fatalf("reloads = %d, want 1 after a detect toggle", live.reloads)
	}
}
