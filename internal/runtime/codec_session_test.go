package runtime

import (
	"context"
	"testing"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/media"
	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

type codecTestUpstream chan media.Frame

func (u codecTestUpstream) Run(ctx context.Context, emit func(media.Frame)) error {
	for {
		select {
		case f, ok := <-u:
			if !ok {
				return nil
			}
			emit(f)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (codecTestUpstream) Close() error { return nil }

type retiringCodecUpstream struct {
	codecTestUpstream
	closing chan struct{}
	resume  chan struct{}
}

func (u retiringCodecUpstream) Close() error {
	close(u.closing)
	<-u.resume
	return nil
}

// On a viewer-only camera the old SDP's last subscriber cancels the source.
// Re-DESCRIBE while that source is still in Close must also get live frames.
func TestRTSPReconnectDuringCodecTeardown(t *testing.T) {
	r := &Runtime{hub: hub.New(hub.Options{})}
	defer r.hub.Close()
	old := retiringCodecUpstream{make(codecTestUpstream, 2), make(chan struct{}), make(chan struct{})}
	defer func() {
		select {
		case <-old.resume:
		default:
			close(old.resume)
		}
	}()
	next := make(codecTestUpstream, 1)
	first := true
	r.hub.Register("cam", func() (hub.Upstream, error) {
		if first {
			first = false
			return old, nil
		}
		return next, nil
	})
	f := clipKey(1000)
	old.codecTestUpstream <- f
	st, err := r.OpenLens(f.Lens)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	f.Codec = media.CodecH265
	f.Data = []byte{0, 0, 1, 0x40, 1, 0, 0, 1, 0x42, 1, 0, 0, 1, 0x44, 1, 0, 0, 1, 0x26, 1}
	old.codecTestUpstream <- f
	select {
	case <-old.closing:
	case <-time.After(2 * time.Second):
		t.Fatal("old subscription survived the codec change")
	}
	select {
	case <-st.Done:
	case <-time.After(time.Second):
		t.Fatal("old SDP not invalidated")
	}
	reopened, err := r.OpenLens(f.Lens)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.Codec != f.Codec || len(reopened.Params) != 3 || (<-reopened.Frames).Codec != f.Codec {
		t.Fatal("re-DESCRIBE missed the new HEVC key and parameters")
	}
	f.PTS++
	next <- f
	close(old.resume)
	select {
	case got := <-reopened.Frames:
		if got.PTS != f.PTS || got.Codec != f.Codec {
			t.Fatalf("wrong live picture: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("re-DESCRIBE was left on a retired source")
	}
}

func codecTestHub(t *testing.T, r *Runtime) (codecTestUpstream, codecTestUpstream) {
	t.Helper()
	a, b := make(codecTestUpstream, 8), make(codecTestUpstream, 8)
	r.hub = hub.New(hub.Options{QueueSize: 16, Backoff: []time.Duration{time.Millisecond}})
	r.hub.Register("cam", func() (hub.Upstream, error) {
		u := a
		a = b // the hub calls the opener on one goroutine
		return u, nil
	})
	t.Cleanup(r.hub.Close)
	return a, b
}

func TestOpenLensEndsOnCodecChange(t *testing.T) {
	for _, mode := range []string{"same-generation", "reopen", "same-codec", "reverse", "close", "shutdown"} {
		t.Run(mode, func(t *testing.T) {
			r := &Runtime{}
			a, b := codecTestHub(t, r)
			f := clipKey(1000)
			hevc := media.Frame{Lens: f.Lens, PTS: f.PTS, Keyframe: true, Codec: media.CodecH265, Data: []byte{0, 0, 1, 0x26, 1, 0x80}}
			if mode == "reverse" {
				f, hevc = hevc, f
			}
			a <- f
			st, err := r.OpenLens(f.Lens)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if first := <-st.Frames; !first.Keyframe || first.Codec != f.Codec || st.Codec != f.Codec {
				t.Fatal("wrong initial stream")
			}
			switch mode {
			case "same-generation", "reverse":
				a <- hevc
			case "close":
				st.Close()
			case "shutdown":
				r.hub.Close()
			default:
				close(a)
				if mode == "same-codec" {
					b <- f
				} else {
					b <- hevc
				}
			}
			select {
			case got, ok := <-st.Frames:
				if ok != (mode == "same-codec") || ok && got.Codec != st.Codec {
					t.Fatalf("stream codec=%v, got=%v open=%v", st.Codec, got.Codec, ok)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("stream neither resumed nor closed")
			}
		})
	}
}

func TestRTSPCodecChangeWithoutReset(t *testing.T) {
	v := rtspVideo{gen: 2, ready: true}
	f := media.Frame{Lens: "cam#1", Codec: media.CodecH265}
	changed := func(gen uint64) bool {
		return v.codecChanged("cam#1", media.CodecH264, hub.Event{Gen: gen, Frame: f})
	}
	if changed(1) || !changed(2) || !changed(3) {
		t.Fatal("missed changed codec on first delta or accepted stale generation")
	}
	f.Keyframe = true
	if !changed(3) {
		t.Fatal("missed changed codec on first key")
	}
	f.Audio = true
	if changed(3) {
		t.Fatal("audio invalidated the negotiation")
	}
	f.Audio, f.Lens = false, "cam#2"
	if changed(3) {
		t.Fatal("unrelated lens invalidated the negotiation")
	}
}

func TestRecordingCodecResetIsLensScoped(t *testing.T) {
	r := newTestRuntime(t)
	r.lensStates = newLensStateTracker()
	r.cfg.Storage.EventClipPostSec = 5
	a, b := codecTestHub(t, r)
	sub, err := r.hub.Subscribe("cam")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	// Start observing after the camera's initial open, so any reset recorded
	// below must come from the switch or the subsequent real reconnect.
	select {
	case ev := <-sub.Events():
		if !ev.Reset || ev.Frame.Lens != "" {
			t.Fatalf("initial open: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing initial open")
	}
	c := &cameraRun{id: "cam", sub: sub, lenses: []string{"cam#1", "cam#2"}, done: make(chan struct{})}
	segments := make(chan recorder.SegmentInfo, 16)
	mgr := recorder.NewManager(recorder.Options{Root: t.TempDir(), OnSegment: func(s recorder.SegmentInfo) { segments <- s }})
	r.rec = mgr
	t.Cleanup(mgr.Close)
	cm := &clipManager{rt: r, sessions: make(map[string][]*clipSession), jobs: make(chan clipJob, 8)}
	r.clips = cm
	base := time.Now().UnixMicro()
	fa, fb, unknown := clipKey(base), clipKey(base), clipKey(base)
	fb.Lens, unknown.Lens = "cam#2", "cam#3"
	a <- fa
	a <- fb
	a <- unknown
	go r.consume(c)
	t.Cleanup(func() { sub.Close(); <-c.done })
	wait := func(pred func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !pred() {
			if time.Now().After(deadline) {
				t.Fatal("recorder did not reach expected state")
			}
			time.Sleep(time.Millisecond)
		}
	}
	// pipeFrame follows rec.Write in the single consumer. Use a later A
	// picture as a barrier for the preceding B and unknown-lens events.
	waitFrames := func(n int) {
		t.Helper()
		wait(func() bool {
			r.pipeMu.Lock()
			defer r.pipeMu.Unlock()
			return r.pipe[fa.Lens] != nil && int(r.pipe[fa.Lens].Frames) >= n
		})
	}
	a <- clipInter(base + 100_000)
	waitFrames(2)
	stats := func(lens string) recorder.RecorderStats {
		for _, st := range mgr.Stats() {
			if st.Lens == lens {
				return st
			}
		}
		return recorder.RecorderStats{}
	}
	oldA := stats(fa.Lens)
	if !oldA.Open || !stats(fb.Lens).Open || len(mgr.Stats()) != 2 {
		t.Fatal("expected two open recordings")
	}
	genA, genB := mgr.LensGeneration(fa.Lens), mgr.LensGeneration(fb.Lens)
	for i, lens := range c.lenses {
		if !cm.register(store.Event{ID: int64(i + 1), LensID: lens}, time.UnixMicro(base), "motion", 1, mgr.LensGeneration(lens)) {
			t.Fatal("register", lens)
		}
	}
	switched := media.Frame{Lens: unknown.Lens, PTS: base + 200_000, Codec: media.CodecH265, Data: []byte{0, 0, 1, 2, 1, 0x80}}
	a <- switched
	a <- clipInter(base + 200_000)
	waitFrames(3)
	if len(segments) != 0 || len(cm.jobs) != 0 || mgr.LensGeneration(fa.Lens) != genA || mgr.LensGeneration(fb.Lens) != genB {
		t.Fatal("unknown lens disturbed recording")
	}
	switched.Lens = fb.Lens
	a <- switched
	a <- clipInter(base + 300_000)
	waitFrames(4)
	cm.mu.Lock()
	aStillOpen := len(cm.sessions[fa.Lens]) == 1
	cm.mu.Unlock()
	if !aStillOpen || mgr.LensGeneration(fa.Lens) != genA || mgr.LensGeneration(fb.Lens) != genB+1 || len(cm.jobs) != 1 {
		t.Fatal("codec boundary reset unrelated lens")
	}
	if job := <-cm.jobs; job.lens != fb.Lens || len(job.frames) != 1 || job.frames[0].Codec != media.CodecH264 {
		t.Fatalf("closed clip for %s", job.lens)
	}
	if st := stats(fa.Lens); !st.Open || st.Path != oldA.Path || st.Frames != oldA.Frames+2 || len(segments) != 1 || (<-segments).Lens != fb.Lens {
		t.Fatal("A must continue writing the same segment, only B should close")
	}
	r.lensStates.mu.Lock()
	resetA := r.lensStates.lenses[fa.Lens].obs.hasReset
	resetB := r.lensStates.lenses[fb.Lens].obs.hasReset
	_, trackedUnknown := r.lensStates.lenses[unknown.Lens]
	r.lensStates.mu.Unlock()
	if resetA || !resetB || trackedUnknown {
		t.Fatal("wrong lens state evidence")
	}
	close(a)
	fa.PTS += 1_000_000
	b <- fa
	waitFrames(5)
	if mgr.LensGeneration(fa.Lens) != genA+1 || mgr.LensGeneration(fb.Lens) != genB+2 || len(segments) != 1 || (<-segments).Lens != fa.Lens {
		t.Fatal("camera reconnect must reset both lenses")
	}
	if len(cm.jobs) != 1 || (<-cm.jobs).lens != fa.Lens {
		t.Fatal("reconnect did not finalise A")
	}
}
