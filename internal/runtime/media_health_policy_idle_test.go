package runtime

import (
	"context"
	"testing"

	"kanjia/internal/store"
)

func mediaHealthCam(t *testing.T, rt *Runtime, id string) MediaHealth {
	t.Helper()
	rep := rt.MediaHealth(context.Background())
	for _, c := range rep.Cameras {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("MediaHealth has no camera %s", id)
	return MediaHealth{}
}

// KJ-R69-006: the health report has to say a camera is policy idle so the
// overview can show it as standby instead of offline: the runtime does not
// dial it, so "no status yet" is by policy, not a fault.
func TestMediaHealthReportsPolicyIdle(t *testing.T) {
	rt, st := alertTestRuntime(t)
	ctx := context.Background()

	// Pure policy-idle camera: record off, detect off.
	putIdleCamera(t, st, "cam-idle")

	// Camera with a recording lens.
	if err := st.PutCamera(ctx, store.Camera{ID: "cam-rec", Name: "rec", Enabled: true, Host: "192.168.50.10"}); err != nil {
		t.Fatalf("put camera: %v", err)
	}
	if err := st.PutLens(ctx, store.Lens{ID: "cam-rec#1", CameraID: "cam-rec", Channel: 1, Name: "lens", Record: true, Enabled: true}); err != nil {
		t.Fatalf("put lens: %v", err)
	}

	// Mixed camera: one recording lens plus one policy-idle lens. The recording
	// lens needs the session, so the camera is not idle.
	if err := st.PutCamera(ctx, store.Camera{ID: "cam-mixed", Name: "mixed", Enabled: true, Host: "192.168.50.11"}); err != nil {
		t.Fatalf("put camera: %v", err)
	}
	if err := st.PutLens(ctx, store.Lens{ID: "cam-mixed#1", CameraID: "cam-mixed", Channel: 1, Name: "lens1", Record: true, Enabled: true}); err != nil {
		t.Fatalf("put lens: %v", err)
	}
	if err := st.PutLens(ctx, store.Lens{ID: "cam-mixed#2", CameraID: "cam-mixed", Channel: 2, Name: "lens2", Record: false, Detect: false, Enabled: true}); err != nil {
		t.Fatalf("put lens: %v", err)
	}

	// Detection-only camera: record off, detect on (motion is enabled by
	// default in config.Default). It is active, not policy idle.
	putIdleCamera(t, st, "cam-detect")
	on := true
	if err := st.SetLensFlags(ctx, "cam-detect#1", nil, &on); err != nil {
		t.Fatalf("set detect flag: %v", err)
	}

	if c := mediaHealthCam(t, rt, "cam-idle"); !c.PolicyIdle {
		t.Fatalf("policy-idle camera reported policy_idle=false: %+v", c)
	}
	if c := mediaHealthCam(t, rt, "cam-rec"); c.PolicyIdle {
		t.Fatalf("recording camera reported policy_idle=true: %+v", c)
	}
	if c := mediaHealthCam(t, rt, "cam-mixed"); c.PolicyIdle {
		t.Fatalf("mixed camera reported policy_idle=true: %+v", c)
	}
	if c := mediaHealthCam(t, rt, "cam-detect"); c.PolicyIdle {
		t.Fatalf("detection camera reported policy_idle=true: %+v", c)
	}

	// Turning recording on clears the flag.
	if err := st.SetLensFlags(ctx, "cam-idle#1", &on, nil); err != nil {
		t.Fatalf("set record flag: %v", err)
	}
	if c := mediaHealthCam(t, rt, "cam-idle"); c.PolicyIdle {
		t.Fatalf("camera with recording enabled still reported policy_idle: %+v", c)
	}
}
