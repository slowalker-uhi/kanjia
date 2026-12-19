package runtime

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/media"
	"kanjia/internal/store"
)

// healthTestUpstream emits a short keyframe-led stream so the hub records a
// per-lens last frame time, which is what the overview reads.
type healthTestUpstream struct{ lens string }

func (u healthTestUpstream) Run(ctx context.Context, emit func(media.Frame)) error {
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		emit(media.Frame{
			Codec: media.CodecH265, Keyframe: i%2 == 0,
			PTS: int64(i) * 1000, Seq: uint32(i), Lens: u.lens,
			Data: []byte{byte(i), 0x01, 0x02},
		})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func (healthTestUpstream) Close() error { return nil }

// The overview has to answer "when did this lens last deliver a picture?" and
// "when was this camera last online?" from ONE /api/cameras/health snapshot.
// Both are additive report fields; before this they only existed in the live
// stats or not at all (KJ-UI-R33-006).
func TestMediaHealthReportsLensFrameAndCameraLastOnline(t *testing.T) {
	rt, st := alertTestRuntime(t)
	ctx := context.Background()
	if err := st.PutCamera(ctx, store.Camera{ID: "cam1", Name: "yard", Enabled: true}); err != nil {
		t.Fatalf("put camera: %v", err)
	}
	if err := st.PutLens(ctx, store.Lens{ID: "cam1#1", CameraID: "cam1", Channel: 1, Name: "lens1", Record: false, Enabled: true}); err != nil {
		t.Fatalf("put lens: %v", err)
	}

	h := hub.New(hub.Options{
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		QueueSize:     8,
		GOPMaxBytes:   1 << 20,
		StallAfter:    5 * time.Second,
		KeyframeAfter: 5 * time.Second,
	})
	h.Register("cam1", func() (hub.Upstream, error) { return healthTestUpstream{lens: "cam1#1"}, nil })
	t.Cleanup(h.Close)
	sub, err := h.Subscribe("cam1", "cam1#1")
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	t.Cleanup(sub.Close)
	go func() {
		for range sub.Events() {
		}
	}()
	rt.hub = h

	rt.setCameraStatus("cam1")(4)
	deadline := time.Now().Add(3 * time.Second)
	var rep MediaHealthReport
	for {
		rep = rt.MediaHealth(ctx)
		if len(rep.Cameras) > 0 && len(rep.Cameras[0].Lenses) > 0 && rep.Cameras[0].Lenses[0].LastFrameMS > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("lens last_frame_ms never filled: %+v", rep)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cam := rep.Cameras[0]
	if !cam.Online {
		t.Fatalf("camera should be online: %+v", cam)
	}
	if cam.LastOnlineMS == 0 {
		t.Fatalf("camera last_online_ms was not recorded: %+v", cam)
	}
	if len(cam.Lenses) != 1 || cam.Lenses[0].LastFrameMS == 0 {
		t.Fatalf("lens last_frame_ms missing: %+v", cam.Lenses)
	}

	// Going offline keeps the last online moment: the offline row shows it.
	rt.setCameraStatus("cam1")(0)
	rep = rt.MediaHealth(ctx)
	cam = rep.Cameras[0]
	if cam.Online {
		t.Fatalf("camera should be offline: %+v", cam)
	}
	if cam.LastOnlineMS == 0 {
		t.Fatalf("last online time must survive an offline transition: %+v", cam)
	}
}
