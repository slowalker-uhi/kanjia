package runtime

import (
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/media"
	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

func TestClipRTSPCutGroup(t *testing.T) {
	for _, mode := range []string{"live", "handoff", "snapshot", "timeout", "reset", "bytes", "frames", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			r, mgr := clipTestRuntime(t)
			defer mgr.Close()
			// Use the real ring but inspect submitted jobs without worker races.
			cm := &clipManager{rt: r, sessions: make(map[string][]*clipSession), jobs: make(chan clipJob, 2)}
			r.cfg.Storage.EventClipPreSec = 0
			r.cfg.Storage.EventClipPostSec = 1
			anchor := time.Now()
			cut := anchor.UnixMicro() + 1_000_000
			key, a, b, after := clipKey(anchor.UnixMicro()), clipInter(cut), clipInter(cut), clipInter(cut+1)
			key.Seq, a.Seq, b.Seq, after.Seq = 19, 20, 21, 22
			for _, f := range []*media.Frame{&key, &a, &b, &after} {
				f.RTSPReadPTS = mode != "legacy"
			}
			lens := key.Lens
			mgr.Write(key)
			if mode == "handoff" || mode == "snapshot" {
				mgr.Write(a)
			}
			if mode == "snapshot" {
				mgr.Write(b)
				mgr.Write(after)
			}
			if !cm.register(store.Event{ID: 1, LensID: lens}, anchor, "motion", 1, mgr.LensGeneration(lens)) {
				t.Fatal("registration failed")
			}
			if mode != "snapshot" {
				cm.feed(a)
			}
			want := 3
			switch mode {
			case "snapshot":
			case "legacy":
				want = 2
			default:
				cm.feed(media.Frame{Lens: lens, Audio: true, PTS: cut + 1})
				if len(cm.sessions[lens]) != 1 || len(cm.jobs) != 0 {
					t.Fatal("submitted before the last picture sharing the cutoff")
				}
				s := cm.sessions[lens][0]
				switch mode {
				case "timeout":
					s.created = time.Now().Add(-clipPostWait(s.postUS) - time.Second)
					cm.expire()
					want = 2
				case "reset":
					mgr.ResetLens(lens)
					cm.resetLens(lens)
					want = 2
				case "bytes":
					s.bytes = clipSessionMaxBytes - 1
					cm.feed(b)
					want = 2
				case "frames":
					s.frames = append(s.frames, make([]media.Frame, clipMaxFrames-2)...)
					s.frames[clipMaxFrames-1] = a
					cm.feed(b)
					want = clipMaxFrames
				default:
					cm.feed(b)
					cm.feed(b)
					cm.feed(after)
				}
			}
			if len(cm.jobs) != 1 || len(cm.sessions[lens]) != 0 {
				t.Fatal("cut group did not close exactly once")
			}
			job := <-cm.jobs
			if len(job.frames) != want || job.frames[want-1].PTS != cut {
				t.Fatalf("got %d frames, want %d ending at cutoff", len(job.frames), want)
			}
			if want == 3 {
				// Check continuity and direct muxing; this does not run the DB worker.
				if gaps, _, covered := clipContinuity(job.frames, job.anchorUS); !covered || len(gaps) != 0 {
					t.Fatalf("anchor covered=%v gaps=%v", covered, gaps)
				}
				res, err := recorder.WriteClip(filepath.Join(t.TempDir(), "clip.mp4"), job.frames, nil, false)
				if err != nil || res.Frames != 3 || res.EndUS != cut {
					t.Fatalf("muxed clip: %+v err=%v", res, err)
				}
			}
		})
	}
}

func TestRTSPForwardGeneration(t *testing.T) {
	const lens = "cam#1"
	var stream rtspVideo
	check := func(ev hub.Event, want bool) {
		t.Helper()
		if got := stream.accept(lens, ev); got != want {
			t.Fatalf("event %+v: accepted=%v want %v", ev, got, want)
		}
	}
	f := media.Frame{Lens: lens, Seq: 99, PTS: 1000, RTSPReadPTS: true, Keyframe: true}
	check(hub.Event{Gen: 1, Frame: f}, true)
	f.Keyframe, f.Seq = false, 100
	check(hub.Event{Gen: 1, Frame: f}, true)
	check(hub.Event{Gen: 1, Frame: f}, false)
	f.Seq--
	check(hub.Event{Gen: 1, Frame: f}, false)
	check(hub.Event{Gen: 2, Frame: media.Frame{Lens: "cam#0", Keyframe: true}}, false)
	check(hub.Event{Gen: 2, Frame: media.Frame{Lens: lens, Audio: true}}, false)
	f.Seq = 101
	check(hub.Event{Gen: 1, Frame: f}, true)
	check(hub.Event{Gen: 2, Reset: true}, false)
	check(hub.Event{Gen: 2, Frame: f}, false)
	f.Seq, f.Keyframe = 1, true
	check(hub.Event{Gen: 2, Frame: f}, true)
	check(hub.Event{Gen: 1, Frame: f}, false)
	check(hub.Event{Gen: 2, Reset: true}, false)
	f.Keyframe = false
	check(hub.Event{Gen: 2, Frame: f}, false)
	f.Keyframe = true
	check(hub.Event{Gen: 2, Frame: f}, true)
	f.Keyframe, f.Seq = false, 2
	check(hub.Event{Gen: 3, Frame: f}, false) // dropped Reset
	f.Keyframe, f.Seq, f.RTSPReadPTS = true, 0, false
	check(hub.Event{Gen: 3, Frame: f}, true)
	f.Seq++
	check(hub.Event{Gen: 3, Frame: f}, false)
	f.PTS--
	check(hub.Event{Gen: 3, Frame: f}, true)
}
