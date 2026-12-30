package hub

import (
	"testing"
	"time"

	"kanjia/internal/media"
)

// A parked reader must see the original marker and key, even when the
// replacement GOP starts with another key of the same codec.
func TestReseedPreservesPublicPrefix(t *testing.T) {
	for _, mode := range []string{"codec", "reopen", "oversize"} {
		t.Run(mode, func(t *testing.T) {
			s, view := replayViewer(t, 2)
			defer view.Close()
			f := media.Frame{Lens: "B", Codec: media.CodecH264, Keyframe: true, Seq: 1}
			s.dispatch(f)
			if len(view.Events()) != 1 || (<-view.Events()).Frame.Seq != 1 {
				t.Fatal("missing H264 key")
			}
			if mode == "reopen" {
				s.mu.Lock()
				s.gen++
				s.gops = make(map[string]*gopState)
				s.mu.Unlock()
				s.broadcastReset(2)
			}
			f.Codec, f.Seq = media.CodecH265, 2
			s.dispatch(f) // public queue: [Reset, key 2]
			f.Seq = 3
			s.dispatch(f)
			f.Keyframe, f.Seq = false, 4
			s.dispatch(f) // replay cache: [key 3, delta 4]
			if mode == "oversize" {
				f.Seq++
				s.dispatch(f)
			}
			if view.behindSince.Load() == 0 || len(view.Events()) != 2 {
				t.Fatal("failed to create real queue congestion")
			}
			at := time.Now().Add(-time.Second).UnixNano()
			view.behindSince.Store(at)
			replay := func(wantOK, wantClosed int) {
				t.Helper()
				ok, closed, expired := s.reseedStalledViewers(time.Millisecond)
				if ok != wantOK || closed != wantClosed || expired != 0 {
					t.Fatalf("reseed=%d closed=%d expired=%d", ok, closed, expired)
				}
			}
			if mode == "oversize" {
				replay(0, 1)
				select {
				case <-view.Done():
				default:
					t.Fatal("oversize GOP did not close viewer")
				}
				if len(view.Events()) != 2 || !(<-view.Events()).Reset || (<-view.Events()).Frame.Seq != 2 {
					t.Fatal("partial oversized GOP replaced the prefix")
				}
				return
			}
			replay(0, 0) // no reader: v10 deterministically steals key 2 here
			if len(view.Events()) != 2 || view.behindSince.Load() != at {
				t.Fatal("reseed consumed the public prefix or changed the wait")
			}
			// Race a single receive with the next attempt. Regardless of
			// scheduling, at most one slot can be free until the reader resumes.
			got := make(chan Event, 1)
			go func() {
				select {
				case ev := <-view.Events():
					got <- ev
				case <-view.Done():
				}
			}()
			replay(0, 0)
			select {
			case ev := <-got:
				if !ev.Reset || mode == "codec" && (ev.Frame.Lens != "B" || ev.Frame.Codec != f.Codec) ||
					mode == "reopen" && (ev.Gen != 2 || ev.Frame.Lens != "") {
					t.Fatalf("wrong first event: %+v", ev)
				}
			case <-time.After(time.Second):
				t.Fatal("reader missed the marker")
			}
			replay(0, 0) // one slot is insufficient for the two-frame GOP
			if len(view.Events()) != 1 || (<-view.Events()).Frame.Seq != 2 || view.behindSince.Load() != at {
				t.Fatal("original key missing or partial GOP appended")
			}
			replay(1, 0)
			if len(view.Events()) != 2 || view.behindSince.Load() != 0 {
				t.Fatal("complete replay did not end the wait")
			}
			key, delta := <-view.Events(), <-view.Events()
			if key.Frame.Seq != 3 || !key.Frame.Keyframe || delta.Frame.Seq != 4 || delta.Frame.Keyframe || key.Gen != delta.Gen {
				t.Fatalf("wrong cached GOP: %+v %+v", key, delta)
			}
		})
	}
}

// A viewer that dropped a frame cannot follow the rest of the GOP and, on a
// camera that only sends an IDR when a session opens, would wait forever. It
// may not restart the camera (that would cost a recording gap), so the hub
// replays the cached GOP into its queue instead.
func TestAStalledViewerIsReseededFromTheCachedGOP(t *testing.T) {
	h := New(Options{Logger: quiet, QueueSize: 8})
	t.Cleanup(h.Close)

	s := &source{id: "cam", hub: h, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{}}
	sub := &Subscriber{
		src: s, ch: make(chan Event, 8), done: make(chan struct{}),
		kind: KindViewer, allow: map[string]bool{"cam#1": true},
	}
	s.subs[sub] = struct{}{}
	s.gops["cam#1"] = &gopState{frames: []media.Frame{
		{Codec: media.CodecH265, Keyframe: true, Seq: 1, Lens: "cam#1"},
		{Codec: media.CodecH265, Seq: 2, Lens: "cam#1"},
	}}
	sub.behind.Store(true)
	sub.behindSince.Store(time.Now().Add(-5 * time.Second).UnixNano())

	reseeded, dropped, _ := s.reseedStalledViewers(time.Second)
	if reseeded != 1 || dropped != 0 {
		t.Fatalf("reseeded=%d dropped=%d, want 1 and 0", reseeded, dropped)
	}
	if sub.behind.Load() {
		t.Fatal("the viewer is still marked behind after a successful reseed")
	}
	ev, ok := <-sub.Events()
	if !ok {
		t.Fatal("the subscriber was closed instead of reseeded")
	}
	if !ev.Frame.Keyframe || ev.Frame.Seq != 1 {
		t.Fatalf("first replayed frame seq=%d keyframe=%v, want the cached keyframe",
			ev.Frame.Seq, ev.Frame.Keyframe)
	}
}

func replayViewer(t *testing.T, capacity int) (*source, *Subscriber) {
	t.Helper()
	h := New(Options{Logger: quiet, QueueSize: capacity, ViewerReseedAfter: time.Hour, ViewerKeyframeWait: time.Hour})
	t.Cleanup(h.Close)
	h.Register("cam", func() (Upstream, error) { return &fakeUpstream{block: true}, nil })
	view, err := h.SubscribeViewer("cam", "B")
	if err != nil {
		t.Fatal(err)
	}
	drainUntil(t, view, time.Second, func(ev Event) bool { return ev.Reset && ev.Gen == 1 })
	return h.sources["cam"], view
}

func TestReseedOversizedGOPClosesWithoutPartialReplay(t *testing.T) {
	s, view := replayViewer(t, 2)
	for i := 1; i <= 3; i++ {
		s.dispatch(media.Frame{Lens: "B", Codec: media.CodecH264, Keyframe: i == 1, Seq: uint32(i)})
	}
	if drain(view) != 2 || view.behindSince.Load() == 0 {
		t.Fatal("expected a dropped third frame")
	}
	view.behindSince.Store(time.Now().Add(-time.Second).UnixNano())
	if n, dropped, expired := s.reseedStalledViewers(time.Millisecond); n != 0 || dropped != 1 || expired != 0 || len(view.Events()) != 0 {
		t.Fatalf("oversized GOP leaked a partial replay: %d/%d/%d queue=%d", n, dropped, expired, len(view.Events()))
	}
	select {
	case <-view.Done():
	default:
		t.Fatal("oversized GOP left the viewer waiting")
	}
}

func TestReseedAppendsOnlyLostLensAfterHealthyPrefix(t *testing.T) {
	h := New(Options{Logger: quiet, QueueSize: 4, ViewerReseedAfter: time.Hour, ViewerKeyframeWait: time.Hour})
	t.Cleanup(h.Close)
	h.Register("cam", func() (Upstream, error) { return &fakeUpstream{block: true}, nil })
	view, err := h.SubscribeViewer("cam", "A", "B")
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	drainUntil(t, view, time.Second, func(ev Event) bool { return ev.Reset })
	s := h.sources["cam"]
	s.dispatch(media.Frame{Lens: "B", Codec: media.CodecH264, Keyframe: true})
	for i := 1; i <= 3; i++ {
		s.dispatch(media.Frame{Lens: "A", Codec: media.CodecH264, Keyframe: i == 1, Seq: uint32(i)})
	}
	s.dispatch(media.Frame{Lens: "B", Codec: media.CodecH265, Keyframe: true, Seq: 4})
	s.dispatch(media.Frame{Lens: "B", Codec: media.CodecH265, Seq: 5})
	if len(view.Events()) != 4 || view.behindSince.Load() == 0 {
		t.Fatal("expected a pending B marker and key")
	}
	view.behindSince.Store(time.Now().Add(-time.Second).UnixNano())
	for i := 0; i < 2; i++ {
		if ev := <-view.Events(); ev.Frame.Seq != uint32(i) {
			t.Fatalf("unexpected prefix: %+v", ev)
		}
	}
	// Two slots would hold the video alone, but not its missing marker.
	if n, dropped, _ := s.reseedStalledViewers(time.Millisecond); n != 0 || dropped != 0 || len(view.Events()) != 2 {
		t.Fatal("partial replay despite missing marker space")
	}
	if ev := <-view.Events(); ev.Frame.Seq != 2 {
		t.Fatalf("lost A prefix: %+v", ev)
	}
	if n, dropped, _ := s.reseedStalledViewers(time.Millisecond); n != 1 || dropped != 0 || len(view.Events()) != 4 {
		t.Fatal("B should fit behind A without replaying A")
	}
	a, marker, key, delta := <-view.Events(), <-view.Events(), <-view.Events(), <-view.Events()
	if a.Frame.Lens != "A" || a.Frame.Seq != 3 || !marker.Reset || marker.Frame.Lens != "B" ||
		marker.Frame.Codec != media.CodecH265 || !key.Frame.Keyframe || key.Frame.Seq != 4 || delta.Frame.Seq != 5 {
		t.Fatalf("wrong ordered replay: %+v %+v %+v %+v", a, marker, key, delta)
	}
}

// The reseed must not fire early: a viewer that dropped one frame and is
// already keeping up again should not be rewound for no reason.
func TestTheReseedWaitsForItsDelay(t *testing.T) {
	h := New(Options{Logger: quiet, QueueSize: 8})
	t.Cleanup(h.Close)

	s := &source{id: "cam", hub: h, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{}}
	sub := &Subscriber{
		src: s, ch: make(chan Event, 8), done: make(chan struct{}),
		kind: KindViewer, allow: map[string]bool{"cam#1": true},
	}
	s.subs[sub] = struct{}{}
	s.gops["cam#1"] = &gopState{frames: []media.Frame{
		{Codec: media.CodecH265, Keyframe: true, Seq: 1, Lens: "cam#1"},
	}}
	sub.behind.Store(true)
	sub.behindSince.Store(time.Now().UnixNano())

	if reseeded, dropped, _ := s.reseedStalledViewers(2 * time.Second); reseeded != 0 || dropped != 0 {
		t.Fatalf("reseeded=%d dropped=%d before the delay elapsed", reseeded, dropped)
	}
	if !sub.behind.Load() {
		t.Fatal("the viewer was released before the delay elapsed")
	}
}

// A recording consumer that falls behind still gets the reconnect path: the
// reseed is for viewers only, because a recorder needs an unbroken GOP.
func TestTheReseedIgnoresRecordingConsumers(t *testing.T) {
	h := New(Options{Logger: quiet, QueueSize: 8})
	t.Cleanup(h.Close)

	s := &source{id: "cam", hub: h, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{}}
	sub := &Subscriber{
		src: s, ch: make(chan Event, 8), done: make(chan struct{}),
		kind: KindRecord, allow: map[string]bool{"cam#1": true},
	}
	s.subs[sub] = struct{}{}
	s.gops["cam#1"] = &gopState{frames: []media.Frame{
		{Codec: media.CodecH265, Keyframe: true, Seq: 1, Lens: "cam#1"},
	}}
	sub.behind.Store(true)
	sub.behindSince.Store(time.Now().Add(-time.Minute).UnixNano())

	if reseeded, dropped, _ := s.reseedStalledViewers(time.Second); reseeded != 0 || dropped != 0 {
		t.Fatalf("reseeded=%d dropped=%d for a recording consumer", reseeded, dropped)
	}
	if !sub.behind.Load() {
		t.Fatal("a recording consumer was released by the viewer path")
	}
}
