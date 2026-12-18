package runtime

import (
	"testing"

	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

func TestEvaluateRecordQualityStates(t *testing.T) {
	info := lensQualityInfo{lensID: "lens1", record: true, enabled: true, quality: 3}
	const now = int64(5000)

	// Off: recording switch off.
	off := evaluateRecordQuality(lensQualityInfo{lensID: "lens1", record: false, enabled: true}, sourceQualityPlan{Source: "miss", Requested: "3", CapabilityKnown: true, MaxWidth: 2560, MaxHeight: 1440}, recorder.RecorderStats{SrcCodec: "h265", SrcWidth: 2560, SrcHeight: 1440}, true, now)
	if off.Status != "off" {
		t.Fatalf("off status = %q", off.Status)
	}

	// Starting: no source frames observed yet.
	st := evaluateRecordQuality(info, sourceQualityPlan{Source: "miss", Requested: "3", CapabilityKnown: true, MaxWidth: 2560, MaxHeight: 1440}, recorder.RecorderStats{}, false, now)
	if st.Status != "starting" {
		t.Fatalf("starting status = %q", st.Status)
	}

	// Verified max: current source observation matches the verified native
	// dimensions, even though no segment has been saved yet (idle AI target).
	max := evaluateRecordQuality(info, sourceQualityPlan{Source: "miss", Requested: "3", CapabilityKnown: true, MaxWidth: 2560, MaxHeight: 1440}, recorder.RecorderStats{SrcCodec: "h265", SrcWidth: 2560, SrcHeight: 1440, SrcFPS: 15, SrcVideoKbps: 1100, SrcLastMS: 4000}, true, now)
	if max.Status != "verified_max" {
		t.Fatalf("max status = %q reason=%q", max.Status, max.Reason)
	}
	if max.ObservedWidth != 2560 || max.ObservedHeight != 1440 || max.ObservedCodec != "h265" {
		t.Fatalf("observed = %+v", max)
	}
	if max.SavedCodec != "" || max.SavedWidth != 0 {
		t.Fatalf("idle lens must not report saved media: %+v", max)
	}

	// Source stale: the observation is older than the freshness window.
	stale := evaluateRecordQuality(info, sourceQualityPlan{Source: "miss", Requested: "3", CapabilityKnown: true, MaxWidth: 2560, MaxHeight: 1440}, recorder.RecorderStats{SrcCodec: "h265", SrcWidth: 2560, SrcHeight: 1440, SrcLastMS: 1000}, true, now+20000)
	if stale.Status != "source_stale" || stale.Reason == "" {
		t.Fatalf("stale = %+v", stale)
	}
	if stale.ObservedWidth != 2560 {
		t.Fatalf("stale must keep the last observation visible: %+v", stale)
	}

	// Saved media is reported separately from the current source.
	saved := evaluateRecordQuality(info, sourceQualityPlan{Source: "miss", Requested: "3", CapabilityKnown: true, MaxWidth: 2560, MaxHeight: 1440}, recorder.RecorderStats{
		SrcCodec: "h265", SrcWidth: 2560, SrcHeight: 1440, SrcLastMS: 4000,
		Codec: "h265", Width: 2560, Height: 1440, FPS: 20, VideoKbps: 690, MediaMS: 20000, LastVideoMS: 3500,
	}, true, now)
	if saved.SavedCodec != "h265" || saved.SavedWidth != 2560 || saved.SavedMediaMS != 20000 {
		t.Fatalf("saved = %+v", saved)
	}

	// Not max: current source is below the verified native tier.
	low := evaluateRecordQuality(info, sourceQualityPlan{Source: "miss", Requested: "3", CapabilityKnown: true, MaxWidth: 2560, MaxHeight: 1440}, recorder.RecorderStats{SrcCodec: "h265", SrcWidth: 640, SrcHeight: 360, SrcLastMS: 4000}, true, now)
	if low.Status != "not_max" || low.Reason == "" {
		t.Fatalf("low = %+v", low)
	}

	// Native unverified: plain RTSP URL.
	rtsp := evaluateRecordQuality(info, sourceQualityPlan{Source: "rtsp"}, recorder.RecorderStats{SrcCodec: "h264", SrcWidth: 1920, SrcHeight: 1080, SrcLastMS: 4000}, true, now)
	if rtsp.Status != "native_unverified" || rtsp.Reason == "" {
		t.Fatalf("rtsp = %+v", rtsp)
	}

	// Native unverified: requested highest tier but no dimension baseline.
	unk := evaluateRecordQuality(info, sourceQualityPlan{Source: "miot", Requested: "3", CapabilityKnown: true}, recorder.RecorderStats{SrcCodec: "h265", SrcWidth: 1920, SrcHeight: 1080, SrcLastMS: 4000}, true, now)
	if unk.Status != "native_unverified" {
		t.Fatalf("unknown baseline = %+v", unk)
	}
}

func TestMiotChannelQualitiesRecordingPriority(t *testing.T) {
	lenses := []store.Lens{
		{ID: "cam#1", Record: true, Enabled: true, Quality: 1},
		{ID: "cam#2", Record: false, Enabled: true, Quality: 1},
		{ID: "cam#3", Record: true, Enabled: false, Quality: 2},
	}
	q := miotChannelQualities(lenses, 3)
	if len(q) != 4 || q[3] != 0 {
		t.Fatalf("terminator layout = %v", q)
	}
	if q[0] != 3 {
		t.Fatalf("recording lens quality = %d, want 3", q[0])
	}
	if q[1] != 1 {
		t.Fatalf("preview lens quality = %d, want its own 1", q[1])
	}
	if q[2] != 2 {
		t.Fatalf("disabled lens quality = %d, want its own 2", q[2])
	}
}

func TestCameraQualityPlan(t *testing.T) {
	cam := store.Camera{Source: store.CameraSourceMiss, Model: "chuangmi.camera.039a01"}
	plan := cameraQualityPlan(cam, cam.Model, true, 1, false, true)
	if plan.Source != "miss" || plan.Requested != "3" || !plan.CapabilityKnown || plan.MaxWidth != 2560 || plan.MaxHeight != 1440 {
		t.Fatalf("miss recording plan = %+v", plan)
	}
	// Preview-only MISS keeps the old hd/sd behaviour.
	prev := cameraQualityPlan(cam, cam.Model, false, 1, false, true)
	if prev.Source != "miss" || prev.Requested != "sd" {
		t.Fatalf("preview plan = %+v", prev)
	}
	// Addressless recording camera still asks for the highest tier.
	addrless := cameraQualityPlan(cam, cam.Model, true, 3, true, true)
	if addrless.Requested != "3" {
		t.Fatalf("addressless recording plan = %+v", addrless)
	}
	// RTSP stays raw with unverified capability.
	rtsp := cameraQualityPlan(store.Camera{Source: store.CameraSourceRTSP, Host: "rtsp://x/y"}, "", true, 3, false, true)
	if rtsp.Source != "rtsp" || rtsp.CapabilityKnown {
		t.Fatalf("rtsp plan = %+v", rtsp)
	}
	// Unknown model on the library path: requested 3, capability unknown.
	miot := cameraQualityPlan(store.Camera{Source: store.CameraSourceAuto}, "unknown.model", true, 3, false, false)
	if miot.Source != "miot" || miot.Requested != "3" || miot.CapabilityKnown {
		t.Fatalf("miot unknown plan = %+v", miot)
	}
}
