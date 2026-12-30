package hub

import (
	"testing"
	"time"

	"kanjia/internal/media"
)

func TestEachLensNeedsItsOwnKeyAfterBoundary(t *testing.T) {
	for _, mode := range []string{"codec", "reopen", "missed-reset"} {
		t.Run(mode, func(t *testing.T) {
			h := New(Options{Logger: quiet})
			t.Cleanup(h.Close)
			sub := &Subscriber{ch: make(chan Event, 8), kind: KindRecord}
			s := &source{id: "cam", gen: 1, hub: h, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{sub: {}}}
			sub.src = s
			want := func(lens string, reset, key, audio bool) {
				t.Helper()
				select {
				case ev := <-sub.ch:
					if ev.Frame.Lens != lens || ev.Reset != reset || ev.Gen != s.gen || ev.Frame.Keyframe != key || ev.Frame.Audio != audio {
						t.Fatalf("unexpected event: %+v", ev)
					}
				default:
					t.Fatalf("missing event for %q reset=%v key=%v", lens, reset, key)
				}
			}
			a := media.Frame{Lens: "a", Codec: media.CodecH264, Keyframe: true}
			b := media.Frame{Lens: "b", Codec: media.CodecH264, Keyframe: true}
			s.dispatch(a)
			s.dispatch(b)
			want("a", false, true, false)
			want("b", false, true, false)
			b.Keyframe = false
			if mode == "codec" {
				b.Codec = media.CodecH265
				s.dispatch(b) // queue has room for both the marker and a delta
				want("b", true, false, false)
			} else {
				s.gen++
				s.gops = map[string]*gopState{}
				if mode == "reopen" {
					s.broadcastReset(s.gen)
					want("", true, false, false)
				}
				s.dispatch(a)
				want("a", false, true, false)
				s.dispatch(b)
			}
			if len(sub.ch) != 0 {
				t.Fatal("B delta delivered without a B key")
			}
			a.Keyframe = false
			s.dispatch(a)
			want("a", false, false, false)
			s.dispatch(media.Frame{Lens: "b", Audio: true})
			want("b", false, false, true)
			s.dispatch(b)
			if len(sub.ch) != 0 || sub.behind.Load() || sub.behindSince.Load() != 0 || sub.Drops() != 0 || s.drops.Load() != 0 {
				t.Fatal("a normal wait for B's key was reported as congestion or bypassed")
			}
			b.Keyframe = true
			s.dispatch(b)
			want("b", false, true, false)
			b.Keyframe = false
			s.dispatch(b)
			want("b", false, false, false)
		})
	}
}

func TestRecordingFilterPrecedesQueueAndWatchdog(t *testing.T) {
	h := New(Options{Logger: quiet, QueueSize: 1})
	t.Cleanup(h.Close)
	h.Register("cam", func() (Upstream, error) { return &fakeUpstream{block: true}, nil })
	sub, err := h.Subscribe("cam", "a")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	drainUntil(t, sub, time.Second, func(ev Event) bool { return ev.Reset && ev.Frame.Lens == "" })
	s := h.sources["cam"]
	a := media.Frame{Lens: "a", Codec: media.CodecH264, Keyframe: true}
	s.dispatch(a) // hold the only slot
	s.dispatch(media.Frame{Lens: "b", Codec: media.CodecH264, Keyframe: true})
	s.dispatch(media.Frame{Lens: "b", Codec: media.CodecH265, Keyframe: true})
	if d, _ := s.starvedKeyframe(); d != 0 || sub.behindSince.Load() != 0 || sub.Drops() != 0 || s.lensWanted("b") {
		t.Fatal("unregistered channel entered the recording watchdog")
	}
	if len(sub.ch) != 1 || (<-sub.ch).Frame.Lens != "a" {
		t.Fatal("unregistered channel displaced A")
	}
	a.Keyframe = false
	s.dispatch(a)
	s.dispatch(a) // positive control: a real A overflow must still arm the watchdog
	if sub.Drops() != 1 || sub.behindSince.Load() == 0 {
		t.Fatal("registered overflow did not start the watchdog")
	}
	sub.behindSince.Store(time.Now().Add(-time.Minute).UnixNano())
	if d, _ := s.starvedKeyframe(); d <= h.opt.KeyframeAfter {
		t.Fatal("watchdog ignored an overdue A drop")
	}
}

func TestInitialWaitAndLostKeyHaveSeparateClocks(t *testing.T) {
	sub := &Subscriber{ch: make(chan Event, 1)}
	delta := Event{Gen: 1, Frame: media.Frame{Lens: "a", Codec: media.CodecH264}}
	key := delta
	key.Frame.Keyframe = true
	sub.offer(Event{Gen: 1, Reset: true})
	sub.offer(delta) // even a full queue cannot lose an ineligible delta
	if sub.behindSince.Load() != 0 || sub.Drops() != 0 || len(sub.ch) != 1 || !(<-sub.ch).Reset {
		t.Fatal("waiting for the opening key counted as a loss")
	}
	sub.offer(delta)
	if len(sub.ch) != 0 || !sub.offer(key) {
		t.Fatal("opening delta escaped or opening key was not queued")
	}
	boundary := Event{Gen: 1, Reset: true, Frame: media.Frame{Lens: "a", Codec: media.CodecH265}}
	key.Frame.Codec, delta.Frame.Codec = media.CodecH265, media.CodecH265
	sub.offer(boundary)
	<-sub.ch
	sub.offer(delta) // retry the lost marker, still no video loss
	if sub.behindSince.Load() != 0 || len(sub.ch) != 1 {
		t.Fatal("missing marker retry or spurious congestion")
	}
	if sub.offer(key) || sub.behindSince.Load() == 0 || !(<-sub.ch).Reset {
		t.Fatal("real key loss did not start the clock behind the marker")
	}
	at := sub.behindSince.Load()
	sub.offer(delta)
	if len(sub.ch) != 0 || sub.behindSince.Load() != at {
		t.Fatal("delta bypassed the lost key or moved the clock")
	}
	if !sub.offer(key) || sub.behindSince.Load() != 0 || !(<-sub.ch).Frame.Keyframe {
		t.Fatal("replacement key did not end the wait")
	}
	sub.offer(delta)
	if len(sub.ch) != 1 || (<-sub.ch).Frame.Keyframe {
		t.Fatal("no dependent frame after successful key delivery")
	}
}
