package hub

import (
	"errors"
	"testing"

	"kanjia/internal/media"
)

// Round 73 (KJ-R73-002): viewer subscriber drops were only visible per
// Subscriber. Stats now sums them over the viewer subscribers, so a viewer
// queue filling up shows in /api/system/info next to the source-level drops;
// the recording consumer's drops are not viewer drops.
func TestStatsSumsViewerSubscriberDrops(t *testing.T) {
	h := New(Options{Logger: quiet, QueueSize: 4})
	defer h.Close()
	h.Register("cam", func() (Upstream, error) { return nil, errors.New("not used") })

	src := &source{id: "cam", hub: h, subs: make(map[*Subscriber]struct{}), gops: make(map[string]*gopState)}
	h.sources["cam"] = src

	viewer := &Subscriber{src: src, ch: make(chan Event, 2), done: make(chan struct{}), kind: KindViewer}
	record := &Subscriber{src: src, ch: make(chan Event, 16), done: make(chan struct{}), kind: KindRecord}
	src.subs[viewer] = struct{}{}
	src.subs[record] = struct{}{}
	for i := 0; i < 5; i++ {
		src.dispatch(media.Frame{Lens: "cam#0", Keyframe: i == 0, Data: []byte{byte(i)}})
	}
	if viewer.Drops() == 0 || record.Drops() != 0 {
		t.Fatalf("setup: viewer drops = %d, record drops = %d, want >0 / 0", viewer.Drops(), record.Drops())
	}

	var st Stats
	for _, s := range h.Stats() {
		if s.ID == "cam" {
			st = s
		}
	}
	if st.ViewerSubDrops != viewer.Drops() {
		t.Fatalf("viewer_sub_drops = %d, want %d (the viewer subscriber's drops)",
			st.ViewerSubDrops, viewer.Drops())
	}
}
