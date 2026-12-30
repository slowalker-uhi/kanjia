package hub

import (
	"testing"

	"kanjia/internal/media"
)

func TestCodecResetRespectsLensSubscription(t *testing.T) {
	h := New(Options{Logger: quiet})
	t.Cleanup(h.Close)
	view := &Subscriber{ch: make(chan Event, 8), allow: map[string]bool{"a": true}}
	s := &source{id: "cam", hub: h, gen: 1, gops: map[string]*gopState{}, subs: map[*Subscriber]struct{}{view: {}}}
	for _, lens := range []string{"b", "a"} {
		s.dispatch(media.Frame{Lens: lens, Codec: media.CodecH264, Keyframe: true})
		s.dispatch(media.Frame{Lens: lens, Codec: media.CodecH265, Keyframe: true})
		if lens == "b" && len(view.ch) != 0 {
			t.Fatal("other lens interrupted a")
		}
	}
	s.broadcastReset(2)
	if len(view.ch) != 4 || (<-view.ch).Reset || !(<-view.ch).Reset || (<-view.ch).Reset {
		t.Fatal("expected key, codec reset, key and session reset")
	}
	if ev := <-view.ch; !ev.Reset || ev.Gen != 2 {
		t.Fatalf("missing camera reset: %+v", ev)
	}
}
