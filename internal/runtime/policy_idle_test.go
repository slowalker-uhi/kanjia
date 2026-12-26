package runtime

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

// policyIdleTestRuntime wires the hub and recorder the way Start does, without
// opening the MIoT library: an RTSP camera needs none of it.
func policyIdleTestRuntime(t *testing.T) (*Runtime, *store.Store) {
	t.Helper()
	rt, st := alertTestRuntime(t)
	rt.cams = make(map[string]*cameraRun)
	rt.ctx, rt.cancel = context.WithCancel(context.Background())
	rt.hub = hub.New(hub.Options{
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		QueueSize:     8,
		GOPMaxBytes:   1 << 20,
		StallAfter:    5 * time.Second,
		KeyframeAfter: 5 * time.Second,
	})
	rt.rec = recorder.NewManager(recorder.Options{Root: t.TempDir()})
	t.Cleanup(func() {
		rt.mu.Lock()
		runs := make([]*cameraRun, 0, len(rt.cams))
		for _, c := range rt.cams {
			runs = append(runs, c)
		}
		rt.cams = make(map[string]*cameraRun)
		rt.mu.Unlock()
		for _, run := range runs {
			rt.stopCamera(run)
		}
		rt.cancel()
		rt.hub.Close()
		rt.rec.Close()
	})
	return rt, st
}

func hubStat(t *testing.T, rt *Runtime, id string) hub.Stats {
	t.Helper()
	for _, s := range rt.hub.Stats() {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("hub has no stats for %s", id)
	return hub.Stats{}
}

func putIdleCamera(t *testing.T, st *store.Store, camID string) store.Lens {
	t.Helper()
	ctx := context.Background()
	if err := st.PutCamera(ctx, store.Camera{
		ID: camID, Name: "yard", Enabled: true,
		Source: store.CameraSourceRTSP, Host: "rtsp://127.0.0.1:1/live",
	}); err != nil {
		t.Fatalf("put camera: %v", err)
	}
	lens := store.Lens{
		ID: camID + "#1", CameraID: camID, Channel: 1, Name: "lens1",
		Record: false, Detect: false, Enabled: true,
	}
	if err := st.PutLens(ctx, lens); err != nil {
		t.Fatalf("put lens: %v", err)
	}
	return lens
}

// KJ-R69-006: a camera whose enabled lenses are all policy idle (record off,
// detection off) must not dial. The hub keeps the opener so a viewer starts
// the stream on demand, and enabling recording brings the record-grade
// subscriber back on the next Reload.
func TestPolicyIdleCameraDoesNotDial(t *testing.T) {
	rt, st := policyIdleTestRuntime(t)
	ctx := context.Background()
	lens := putIdleCamera(t, st, "cam1")
	rt.lensStates = newLensStateTracker()

	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("reload: %v", err)
	}
	hs := hubStat(t, rt, "cam1")
	if hs.Running || hs.RecordSubs != 0 || hs.Subs != 0 || hs.Reconnects != 0 {
		t.Fatalf("policy-idle camera dialed: %+v", hs)
	}

	// The lens diagnostics still call it policy_idle.
	rt.lensStateTick()
	if snap := rt.lensStates.snapshot()[lens.ID]; snap.State != store.LensStatePolicyIdle {
		t.Fatalf("lens state = %+v, want policy_idle", snap)
	}

	// A viewer starts the upstream on demand, and the last viewer leaving
	// stops it again.
	view, err := rt.hub.SubscribeViewer("cam1", lens.ID)
	if err != nil {
		t.Fatalf("viewer subscribe: %v", err)
	}
	waitUntil(t, "a viewer to start the upstream", func() bool { return hubStat(t, rt, "cam1").Running })
	view.Close()
	waitUntil(t, "the upstream to stop after the last viewer", func() bool { return !hubStat(t, rt, "cam1").Running })

	// Turning recording on and reloading starts the record-grade subscriber.
	on := true
	if err := st.SetLensFlags(ctx, lens.ID, &on, nil); err != nil {
		t.Fatalf("set lens flags: %v", err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("reload after enabling: %v", err)
	}
	hs = hubStat(t, rt, "cam1")
	if !hs.Running || hs.RecordSubs != 1 {
		t.Fatalf("recording camera is not record-grade after reload: %+v", hs)
	}

	// Turning it off again stops the dial loop: back to policy idle.
	off := false
	if err := st.SetLensFlags(ctx, lens.ID, &off, nil); err != nil {
		t.Fatalf("set lens flags off: %v", err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("reload after disabling: %v", err)
	}
	hs = hubStat(t, rt, "cam1")
	if hs.Running || hs.RecordSubs != 0 {
		t.Fatalf("camera kept dialing after every lens went idle: %+v", hs)
	}
}

// A mixed camera (one recording lens + one policy-idle lens) still dials: the
// session carries every lens of the camera, so the recording lens needs it.
func TestMixedCameraStillDials(t *testing.T) {
	rt, st := policyIdleTestRuntime(t)
	ctx := context.Background()
	putIdleCamera(t, st, "cam1")
	if err := st.PutLens(ctx, store.Lens{
		ID: "cam1#2", CameraID: "cam1", Channel: 2, Name: "lens2",
		Record: true, Enabled: true,
	}); err != nil {
		t.Fatalf("put recording lens: %v", err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("reload: %v", err)
	}
	hs := hubStat(t, rt, "cam1")
	if !hs.Running || hs.RecordSubs != 1 {
		t.Fatalf("mixed camera did not dial record-grade: %+v", hs)
	}

	// Switching the recording lens off leaves only the policy-idle lens, so
	// the dial loop stops on the next Reload.
	off := false
	if err := st.SetLensFlags(ctx, "cam1#2", &off, nil); err != nil {
		t.Fatalf("set lens flags: %v", err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("reload after disabling: %v", err)
	}
	hs = hubStat(t, rt, "cam1")
	if hs.Running || hs.RecordSubs != 0 {
		t.Fatalf("camera kept dialing with only a policy-idle lens left: %+v", hs)
	}
}

// Enabling detection on a policy-idle camera (the lens PATCH path calls
// SetLensDetection without a Reload) has to start the upstream: the user asked
// for detection, so the camera connects then.
func TestPolicyIdleCameraStartsWhenDetectionTurnsOn(t *testing.T) {
	rt, st := policyIdleTestRuntime(t)
	ctx := context.Background()
	lens := putIdleCamera(t, st, "cam1")
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if hs := hubStat(t, rt, "cam1"); hs.Running {
		t.Fatalf("policy-idle camera dialed before detection was on: %+v", hs)
	}

	on := true
	if err := st.SetLensFlags(ctx, lens.ID, nil, &on); err != nil {
		t.Fatalf("set detect flag: %v", err)
	}
	rt.SetLensDetection(ctx, lens.ID, true, false, lens.Settings)

	hs := hubStat(t, rt, "cam1")
	if !hs.Running || hs.RecordSubs != 1 {
		t.Fatalf("enabling detection did not start the camera: %+v", hs)
	}
}

// A policy-idle camera is deliberately not connected: the alert loop must not
// page "offline" for it, and an open camera_offline alert left from before the
// policy change has to be closed. An active camera keeps the old behaviour.
func TestCheckAlertsSkipsPolicyIdleCamera(t *testing.T) {
	rt, st := alertTestRuntime(t)
	ctx := context.Background()
	lens := putIdleCamera(t, st, "cam1")
	if _, _, err := st.RaiseAlert(ctx, store.Alert{
		Kind: AlertCameraOffline, Subject: "cam1", Detail: "相机 cam1 已离线 1m",
	}); err != nil {
		t.Fatalf("raise alert: %v", err)
	}

	start := time.Now()
	if err := rt.checkAlerts(ctx, start); err != nil {
		t.Fatalf("first check: %v", err)
	}
	if err := rt.checkAlerts(ctx, start.Add(alertOfflineGrace+time.Second)); err != nil {
		t.Fatalf("second check: %v", err)
	}
	if open := openAlerts(t, st); len(open) != 0 {
		t.Fatalf("policy-idle camera still has open alerts: %+v", open)
	}
	all, err := st.ListAlerts(ctx, store.AlertFilter{})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != 1 || all[0].ResolvedMS == 0 {
		t.Fatalf("history of the resolved alert was lost: %+v", all)
	}

	// Enabling recording makes it an active camera again: a camera that never
	// connects is reported offline after the grace period as before.
	on := true
	if err := st.SetLensFlags(ctx, lens.ID, &on, nil); err != nil {
		t.Fatalf("set record flag: %v", err)
	}
	now := start.Add(2 * alertOfflineGrace)
	if err := rt.checkAlerts(ctx, now); err != nil {
		t.Fatalf("third check: %v", err)
	}
	if err := rt.checkAlerts(ctx, now.Add(alertOfflineGrace+time.Second)); err != nil {
		t.Fatalf("fourth check: %v", err)
	}
	open := openAlerts(t, st)
	if len(open) != 1 || open[0].Kind != AlertCameraOffline || open[0].Subject != "cam1" {
		t.Fatalf("active camera offline alert = %+v, want one camera_offline for cam1", open)
	}
}
