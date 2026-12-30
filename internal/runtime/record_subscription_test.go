package runtime

import (
	"context"
	"sync"
	"testing"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/media"
	"kanjia/internal/recorder"
)

func TestRecordEntrancesRejectUnregisteredLensBeforeQueue(t *testing.T) {
	for _, mode := range []string{"start", "activate-idle"} {
		t.Run(mode, func(t *testing.T) {
			r, st := policyIdleTestRuntime(t)
			ctx := context.Background()
			lens := putIdleCamera(t, st, "cam")
			lens.Record = mode == "start"
			lens.RecordMode = recorder.ModeContinuous
			if err := st.PutLens(ctx, lens); err != nil {
				t.Fatal(err)
			}
			cam, err := st.GetCamera(ctx, "cam")
			if err != nil {
				t.Fatal(err)
			}
			// Keep the synthetic upstream open across startCamera's Register.
			// A viewer on an independent channel acknowledges the entire burst.
			input := make(codecTestUpstream, 64)
			open := func() (hub.Upstream, error) { return input, nil }
			r.hub.Register(cam.ID, open)
			view, err := r.hub.SubscribeViewer(cam.ID, "cam#3")
			if err != nil {
				t.Fatal(err)
			}
			defer view.Close()
			read := func() hub.Event {
				t.Helper()
				select {
				case ev := <-view.Events():
					return ev
				case <-time.After(2 * time.Second):
					t.Fatal("synthetic source did not dispatch")
					return hub.Event{}
				}
			}
			if !read().Reset {
				t.Fatal("expected initial session reset")
			}
			if err := r.startCamera(ctx, cam); err != nil {
				t.Fatal(err)
			}
			r.hub.Register(cam.ID, open)
			run := r.cams[cam.ID]
			if mode == "activate-idle" {
				if !run.idle || run.sub != nil {
					t.Fatal("expected a policy-idle run")
				}
				r.rec.SetLens(lens.ID, true)
				r.activateIdleRun(run)
			}
			if run.sub == nil || run.sub.Kind() != hub.KindRecord {
				t.Fatal("recording subscriber missing")
			}
			// consume parks at pipeFrame immediately after writing A. Unknown
			// frames cannot be hidden by an eager reader dropping them later.
			r.pipeMu.Lock()
			unlock := sync.OnceFunc(r.pipeMu.Unlock)
			defer unlock()
			base := time.Now().UnixMicro()
			input <- clipKey(base)
			var before recorder.RecorderStats
			waitUntil(t, "first A write", func() bool {
				stats := r.rec.Stats()
				if len(stats) != 1 || !stats[0].Open || stats[0].Frames != 1 {
					return false
				}
				before = stats[0]
				return true
			})
			gen := r.rec.LensGeneration(lens.ID)
			unknown := media.Frame{Lens: "cam#2", Codec: media.CodecH264, Keyframe: true}
			for i := 0; i < cap(run.sub.Events())+2; i++ {
				input <- unknown
			}
			unknown.Codec = media.CodecH265
			input <- unknown
			input <- media.Frame{Lens: "cam#3", Codec: media.CodecH264, Keyframe: true}
			if ev := read(); ev.Reset || ev.Frame.Lens != "cam#3" {
				t.Fatal("missing dispatch barrier")
			}
			if len(run.sub.Events()) != 0 || run.sub.Drops() != 0 {
				t.Fatalf("unknown channel occupied %d slots and caused %d drops", len(run.sub.Events()), run.sub.Drops())
			}
			input <- clipInter(base + 100_000)
			unlock()
			waitUntil(t, "continued A recording", func() bool {
				stats := r.rec.Stats()
				return len(stats) == 1 && stats[0].Open && stats[0].Path == before.Path && stats[0].Frames == 2
			})
			if r.rec.LensGeneration(lens.ID) != gen || hubStat(t, r, cam.ID).Reconnects != 0 {
				t.Fatal("unknown channel interrupted A")
			}
		})
	}
}
