package hub

import (
	"sync"
	"testing"
	"time"

	"kanjia/internal/media"
)

func TestDroppedKeyRequiresSameLensKey(t *testing.T) {
	s := &Subscriber{ch: make(chan Event, 1)}
	frame := func(lens string, key, audio bool) Event {
		return Event{Gen: 1, Frame: media.Frame{Lens: lens, Keyframe: key, Audio: audio}}
	}
	s.offer(frame("a", true, false))
	if s.offer(frame("b", true, false)) {
		t.Fatal("key fit in full queue")
	}
	at := s.behindSince.Load()
	<-s.ch
	if at == 0 || s.offer(frame("b", false, false)) || len(s.ch) != 0 {
		t.Fatal("dependent picture bypassed dropped key")
	}
	if !s.offer(frame("a", true, false)) || (<-s.ch).Frame.Lens != "a" {
		t.Fatal("other lens lost progress")
	}
	if s.offer(frame("b", false, true)) || s.behindSince.Load() != at {
		t.Fatal("audio advanced recovery or changed the watchdog clock")
	}
	if !s.offer(frame("b", true, false)) || !(<-s.ch).Frame.Keyframe || s.behindSince.Load() != 0 {
		t.Fatal("replacement key did not recover")
	}
}

func TestCodecBoundarySurvivesFullQueueAndRetry(t *testing.T) {
	h := New(Options{Logger: quiet})
	t.Cleanup(h.Close)
	sub := &Subscriber{ch: make(chan Event, 1)}
	s := &source{id: "cam", hub: h, gen: 1, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{sub: {}}}
	sub.src = s
	pop := func() Event {
		t.Helper()
		select {
		case ev := <-sub.ch:
			return ev
		default:
			t.Fatal("missing queued event")
			return Event{}
		}
	}
	push := func(lens string, codec media.Codec, key bool) {
		s.dispatch(media.Frame{Lens: lens, Codec: codec, Keyframe: key})
	}
	push("b", media.CodecH264, true)
	push("b", media.CodecH265, true) // full: marker and key cannot be queued
	pop()
	push("b", media.CodecH265, true)
	if ev := pop(); !ev.Reset || ev.Frame.Lens != "b" || ev.Frame.Codec != media.CodecH265 || ev.Gen != 1 {
		t.Fatalf("new codec overtook marker: %+v", ev)
	}
	push("a", media.CodecH264, true)
	if ev := pop(); ev.Reset || ev.Frame.Lens != "a" {
		t.Fatalf("other lens blocked: %+v", ev)
	}
	push("b", media.CodecH265, false)
	if len(sub.ch) != 0 {
		t.Fatal("new codec delta bypassed key")
	}
	push("b", media.CodecH265, true)
	if ev := pop(); ev.Reset || ev.Frame.Codec != media.CodecH265 || !ev.Frame.Keyframe {
		t.Fatalf("new key not delivered: %+v", ev)
	}
	push("b", media.CodecH264, true)
	if len(sub.ch) != 1 {
		t.Fatal("replacement marker missing")
	}
	push("b", media.CodecH264, true)
	if ev := pop(); !ev.Reset || ev.Frame.Lens != "b" || ev.Frame.Codec != media.CodecH264 {
		t.Fatalf("retry displaced queued marker: %+v", ev)
	}
	push("b", media.CodecH264, true)
	if ev := pop(); ev.Reset || ev.Frame.Codec != media.CodecH264 {
		t.Fatalf("replacement key missing: %+v", ev)
	}
}

func TestCodecReseedPreservesMarkerForEachViewer(t *testing.T) {
	h := New(Options{Logger: quiet, ViewerKeyframeWait: -1})
	t.Cleanup(h.Close)
	s := &source{id: "cam", hub: h, gen: 1, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{}}
	viewer := func(size int) *Subscriber {
		sub := &Subscriber{src: s, kind: KindViewer, ch: make(chan Event, size), done: make(chan struct{})}
		s.subs[sub] = struct{}{}
		return sub
	}
	fast, slow, one := viewer(8), viewer(2), viewer(1)
	key := media.Frame{Lens: "a", Codec: media.CodecH264, Keyframe: true}
	s.dispatch(key)
	key.Codec = media.CodecH265
	s.dispatch(key) // slow has the old key and marker, one missed the switch
	if len(fast.ch) != 3 || (<-fast.ch).Reset || !(<-fast.ch).Reset || (<-fast.ch).Frame.Codec != key.Codec {
		t.Fatal("fast viewer lost the transition")
	}
	for _, sub := range []*Subscriber{slow, one} {
		if sub.behindSince.Load() == 0 {
			t.Fatal("dropped key did not start the watchdog")
		}
		sub.behindSince.Store(time.Now().Add(-time.Second).UnixNano())
	}
	n, dropped, expired := s.reseedStalledViewers(time.Millisecond)
	if n != 0 || dropped != 0 || expired != 0 || len(slow.ch) != 2 || len(one.ch) != 1 {
		t.Fatalf("reseed replaced a full queue: %d/%d/%d", n, dropped, expired)
	}
	for _, sub := range []*Subscriber{slow, one} {
		if ev := <-sub.Events(); ev.Reset || ev.Frame.Codec != media.CodecH264 {
			t.Fatalf("old prefix lost: %+v", ev)
		}
	}
	n, dropped, expired = s.reseedStalledViewers(time.Millisecond)
	if n != 1 || dropped != 0 || expired != 0 || len(slow.ch) != 2 || len(one.ch) != 1 {
		t.Fatalf("reseed=%d dropped=%d expired=%d queues=%d/%d", n, dropped, expired, len(slow.ch), len(one.ch))
	}
	for _, sub := range []*Subscriber{slow, one} {
		if ev := <-sub.ch; !ev.Reset || ev.Frame.Lens != key.Lens {
			t.Fatalf("reseed skipped boundary: %+v", ev)
		}
	}
	if ev := <-slow.ch; !ev.Frame.Keyframe || ev.Frame.Codec != key.Codec || slow.behindSince.Load() != 0 || one.behindSince.Load() == 0 {
		t.Fatal("wrong recovery status")
	}
	n, dropped, expired = s.reseedStalledViewers(time.Millisecond)
	if n != 1 || dropped != 0 || expired != 0 || len(one.ch) != 1 || !(<-one.ch).Frame.Keyframe || one.behindSince.Load() != 0 {
		t.Fatal("one-slot queue did not resume")
	}
}

func TestIndependentPendingCodecResets(t *testing.T) {
	h := New(Options{Logger: quiet})
	t.Cleanup(h.Close)
	sub := &Subscriber{ch: make(chan Event, 2)}
	s := &source{id: "cam", hub: h, gen: 1, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{sub: {}}}
	for _, codec := range []media.Codec{media.CodecH264, media.CodecH265} {
		for _, lens := range []string{"a", "b"} {
			s.dispatch(media.Frame{Lens: lens, Codec: codec, Keyframe: true})
		}
	}
	if len(sub.ch) != 2 || (<-sub.ch).Frame.Codec != media.CodecH264 || (<-sub.ch).Frame.Codec != media.CodecH264 {
		t.Fatal("original queue disturbed")
	}
	for _, lens := range []string{"b", "a"} {
		s.dispatch(media.Frame{Lens: lens, Codec: media.CodecH265, Keyframe: true})
		if len(sub.ch) != 2 {
			t.Fatal("expected marker plus key for", lens)
		}
		marker, key := <-sub.ch, <-sub.ch
		if !marker.Reset || marker.Frame.Lens != lens || key.Frame.Lens != lens || !key.Frame.Keyframe || key.Frame.Codec != media.CodecH265 {
			t.Fatalf("wrong delivery order: %+v %+v", marker, key)
		}
	}
}

func TestPendingResetOrderingAcrossReopen(t *testing.T) {
	sub := &Subscriber{ch: make(chan Event, 1)}
	f := media.Frame{Lens: "a", Codec: media.CodecH264, Keyframe: true}
	sub.offer(Event{Gen: 1, Frame: f})
	sub.offer(Event{Gen: 1, Reset: true, Frame: media.Frame{Lens: "a", Codec: media.CodecH265}})
	sub.offer(Event{Gen: 2, Reset: true})
	<-sub.ch
	if sub.offer(Event{Gen: 2, Frame: f}) || len(sub.ch) != 1 {
		t.Fatal("missing camera boundary")
	}
	if ev := <-sub.ch; !ev.Reset || ev.Gen != 2 || ev.Frame.Lens != "" {
		t.Fatalf("wrong boundary: %+v", ev)
	}
	if !sub.offer(Event{Gen: 2, Frame: f}) || !(<-sub.ch).Frame.Keyframe || sub.behindSince.Load() != 0 {
		t.Fatal("stale marker followed the camera reopen")
	}
}

func TestConcurrentCodecDeliveryAndReseed(t *testing.T) {
	h := New(Options{Logger: quiet, ViewerKeyframeWait: -1})
	t.Cleanup(h.Close)
	s := &source{id: "cam", hub: h, gen: 1, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{}}
	sub := &Subscriber{src: s, kind: KindViewer, ch: make(chan Event, 4), done: make(chan struct{})}
	s.subs[sub] = struct{}{}
	defer sub.Close()
	var wg sync.WaitGroup
	for _, lens := range []string{"a", "b"} {
		wg.Go(func() {
			for i := 0; i < 64; i++ {
				s.dispatch(media.Frame{Lens: lens, Codec: media.CodecH264 + media.Codec(i%2), Keyframe: true})
			}
		})
	}
	wg.Go(func() {
		for i := 0; i < 32; i++ {
			s.reseedStalledViewers(time.Nanosecond)
		}
	})
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	current := map[string]media.Codec{"a": media.CodecH264, "b": media.CodecH264}
	check := func(ev Event) {
		if ev.Reset {
			current[ev.Frame.Lens] = ev.Frame.Codec
		} else if current[ev.Frame.Lens] != ev.Frame.Codec {
			t.Fatalf("picture preceded its boundary: %+v", ev)
		}
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-sub.Events():
			check(ev)
		case <-finished:
			for len(sub.ch) > 0 {
				check(<-sub.ch)
			}
			return
		case <-deadline:
			t.Fatal("blocked while offering or replaying")
		}
	}
}
