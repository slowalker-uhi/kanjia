package runtime

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/media"
)

// lockedBuffer is a buffer that is safe to read while a slog handler writes to
// it: the wait goroutine logs while the test polls.
type lockedBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// records parses the JSON log lines written so far.
func (b *lockedBuffer) records() []map[string]any {
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func findRecord(recs []map[string]any, msg string) map[string]any {
	for _, r := range recs {
		if r["msg"] == msg {
			return r
		}
	}
	return nil
}

func countRecords(recs []map[string]any, msg string) int {
	n := 0
	for _, r := range recs {
		if r["msg"] == msg {
			n++
		}
	}
	return n
}

// fakeViewer is the hub.Subscriber surface livePutWait reads.
type fakeViewer struct {
	ch  chan hub.Event
	err error
}

func (f *fakeViewer) Events() <-chan hub.Event { return f.ch }
func (f *fakeViewer) Err() error               { return f.err }

// fakeFeeder records the audio frames pushed while the sink was full.
type fakeFeeder struct {
	mu     sync.Mutex
	frames []media.Frame
}

func (f *fakeFeeder) push(fr media.Frame) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.frames = append(f.frames, fr)
}

func (f *fakeFeeder) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.frames)
}

func (f *fakeFeeder) data() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.frames))
	for _, fr := range f.frames {
		out = append(out, string(fr.Data))
	}
	return out
}

// fullSink returns a sink whose writer is stuck on its first frame and whose
// queue is full, so a put cannot succeed until the writer is released.
func fullSink(t *testing.T) (*videoSink, *blockingWriter) {
	t.Helper()
	w := newBlockingWriter()
	sink := newVideoSink(w, false)
	if _, err := sink.write([]byte{0}); err != nil {
		t.Fatalf("first write: %v", err)
	}
	<-w.started
	for i := 0; i < 1000; i++ {
		if !sink.try([]byte{byte(i)}) {
			break
		}
	}
	if sink.try([]byte{0xFF}) {
		t.Fatal("the sink queue never filled")
	}
	return sink, w
}

// Round 73 (KJ-R73-002) second root cause: while a keyframe waits for room in
// the sink the loop must keep reading the subscription. Audio has to keep
// flowing to the feed (ffmpeg's audio input blocks when it runs dry, and then
// ffmpeg stops reading video stdin) and the video that arrives meanwhile has
// to be replayed in order once the keyframe is queued.
func TestLivePutWaitKeepsAudioFlowingAndBuffersVideo(t *testing.T) {
	sink, w := fullSink(t)
	events := make(chan hub.Event, 16)
	view := &fakeViewer{ch: events}
	feed := &fakeFeeder{}
	pending := newLivePutBuffer(0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan livePutWaitResult, 1)
	go func() {
		done <- livePutWait(ctx, sink, view, feed, nil, "cam#1", []byte("IDR"),
			2*time.Second, 0, pending)
	}()

	events <- hub.Event{Frame: media.Frame{Audio: true, Data: []byte("a1")}}
	events <- hub.Event{Frame: media.Frame{Data: []byte("v1")}}
	events <- hub.Event{Frame: media.Frame{Audio: true, Data: []byte("a2")}}
	events <- hub.Event{Frame: media.Frame{Data: []byte("v2")}}
	events <- hub.Event{Frame: media.Frame{Keyframe: true, Data: []byte("k1")}}

	if !waitFor(2*time.Second, func() bool { return feed.count() == 2 && pending.len() == 3 }) {
		t.Fatalf("while the sink was full: audio pushed = %d (want 2), buffered video = %d (want 3)",
			feed.count(), pending.len())
	}
	select {
	case res := <-done:
		t.Fatalf("livePutWait returned %v before the sink had room", res)
	default:
	}
	if got := strings.Join(feed.data(), ","); got != "a1,a2" {
		t.Fatalf("audio pushed to the feed = %q, want a1,a2", got)
	}

	close(w.release)
	select {
	case res := <-done:
		if res != livePutDone {
			t.Fatalf("livePutWait = %v, want livePutDone once the sink drained", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("livePutWait did not return after the sink drained")
	}
	for i, want := range []string{"v1", "v2", "k1"} {
		if got := string(pending.pop().Frame.Data); got != want {
			t.Fatalf("buffered frame %d = %q, want %q (order must be kept)", i, got, want)
		}
	}
	if pending.len() != 0 {
		t.Fatalf("pending has %d frames left, want 0", pending.len())
	}
	if got := pending.takeDropped(); got != 0 {
		t.Fatalf("dropped = %d although the queue never filled", got)
	}
	sink.close()
}

// A sink that never drains ends the wait at the bound: endReason "starved".
func TestLivePutWaitTimesOutAtTheBound(t *testing.T) {
	sink, w := fullSink(t)
	defer func() { close(w.release); sink.close() }()
	done := make(chan livePutWaitResult, 1)
	go func() {
		done <- livePutWait(context.Background(), sink, &fakeViewer{ch: make(chan hub.Event)},
			nil, nil, "cam#1", []byte("IDR"), 40*time.Millisecond, 0, newLivePutBuffer(0))
	}()
	select {
	case res := <-done:
		if res != livePutTimeout {
			t.Fatalf("livePutWait = %v, want livePutTimeout", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("livePutWait did not time out at the bound")
	}
}

// The viewer leaving (ctx canceled) is endReason "client", not "starved".
func TestLivePutWaitClientCancel(t *testing.T) {
	sink, w := fullSink(t)
	defer func() { close(w.release); sink.close() }()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan livePutWaitResult, 1)
	go func() {
		done <- livePutWait(ctx, sink, &fakeViewer{ch: make(chan hub.Event)},
			nil, nil, "cam#1", []byte("IDR"), 2*time.Second, 0, newLivePutBuffer(0))
	}()
	cancel()
	select {
	case res := <-done:
		if res != livePutClient {
			t.Fatalf("livePutWait = %v, want livePutClient", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("livePutWait did not return after the context was canceled")
	}
}

// Reset, hub close and hub starvation during the wait keep the endReason the
// main loop would have given them.
func TestLivePutWaitEndReasonsFromTheHub(t *testing.T) {
	reset := hub.Event{Reset: true}
	cases := []struct {
		name string
		ev   *hub.Event
		err  error
		want livePutWaitResult
	}{
		{"hub closed the subscription", nil, nil, livePutHub},
		{"hub starved the viewer", nil, hub.ErrViewerStarved, livePutHubStarved},
		{"upstream reset", &reset, nil, livePutReset},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink, w := fullSink(t)
			defer func() { close(w.release); sink.close() }()
			ch := make(chan hub.Event, 1)
			if tc.ev != nil {
				ch <- *tc.ev
			} else {
				close(ch)
			}
			res := livePutWait(context.Background(), sink, &fakeViewer{ch: ch, err: tc.err},
				nil, nil, "cam#1", []byte("IDR"), 2*time.Second, 0, newLivePutBuffer(0))
			if res != tc.want {
				t.Fatalf("livePutWait = %v, want %v", res, tc.want)
			}
		})
	}
}

// The queue policy is the skip rule of liveFrameStepFor applied to the pending
// buffer: keep in order while there is room, drop after the gap, restart at
// the next keyframe.
func TestLivePutQueueStepFor(t *testing.T) {
	cases := []struct {
		name     string
		queued   int
		max      int
		skipping bool
		keyframe bool
		want     livePutQueueStep
	}{
		{"room: a non-keyframe is kept", 0, 120, false, false, liveQueueKeep},
		{"room: a keyframe is kept", 0, 120, false, true, liveQueueKeep},
		{"last slot: a non-keyframe is kept", 119, 120, false, false, liveQueueKeep},
		{"full: a non-keyframe is dropped", 120, 120, false, false, liveQueueDrop},
		{"full: a keyframe restarts the queue", 120, 120, false, true, liveQueueRestart},
		{"skipping: a non-keyframe is dropped", 0, 120, true, false, liveQueueDrop},
		{"skipping: a keyframe restarts the queue", 0, 120, true, true, liveQueueRestart},
		{"skipping with buffered frames: a non-keyframe is dropped", 5, 120, true, false, liveQueueDrop},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := livePutQueueStepFor(c.queued, c.max, c.skipping, c.keyframe)
			if got != c.want {
				t.Fatalf("livePutQueueStepFor(%d, %d, %v, %v) = %v, want %v",
					c.queued, c.max, c.skipping, c.keyframe, got, c.want)
			}
		})
	}
}

// Overflow drops the buffered prefix and everything up to the next keyframe;
// that keyframe restarts the queue and clears the skip state.
func TestLivePutBufferOverflowDropsUntilKeyframe(t *testing.T) {
	b := newLivePutBuffer(3)
	frame := func(name string, key bool) hub.Event {
		return hub.Event{Frame: media.Frame{Keyframe: key, Data: []byte(name)}}
	}
	for _, n := range []string{"v1", "v2", "v3"} {
		if overflow, restart := b.push(frame(n, false)); overflow || restart {
			t.Fatalf("push(%s) overflow=%v restart=%v on a queue with room", n, overflow, restart)
		}
	}
	overflow, restart := b.push(frame("v4", false))
	if !overflow || restart {
		t.Fatalf("push(v4) overflow=%v restart=%v, want true/false", overflow, restart)
	}
	if b.len() != 0 || !b.skippingNow() {
		t.Fatalf("after overflow: len=%d skipping=%v, want 0/true", b.len(), b.skippingNow())
	}
	if got := b.takeDropped(); got != 4 {
		t.Fatalf("dropped after overflow = %d, want 4 (3 buffered + the frame that overflowed)", got)
	}
	if overflow, _ := b.push(frame("v5", false)); overflow {
		t.Fatal("a second drop inside the same skip episode must not report a new overflow")
	}
	overflow, restart = b.push(frame("k1", true))
	if overflow || !restart {
		t.Fatalf("push(k1) overflow=%v restart=%v, want false/true", overflow, restart)
	}
	if b.skippingNow() || b.len() != 1 {
		t.Fatalf("after keyframe: len=%d skipping=%v, want 1/false", b.len(), b.skippingNow())
	}
	if got := string(b.pop().Frame.Data); got != "k1" {
		t.Fatalf("queue restarted at %q, want k1", got)
	}
	if got := b.takeDropped(); got != 1 {
		t.Fatalf("dropped in the skip episode = %d, want 1", got)
	}
}

// The wait bound is short enough to end before the client's 12 s watchdog, and
// the wait line is emitted before the bound can expire.
func TestLivePutBoundIsShort(t *testing.T) {
	if livePutBound <= 0 || livePutBound > 2*time.Second {
		t.Fatalf("livePutBound = %v, want (0, 2s]", livePutBound)
	}
	if livePutBound >= 12*time.Second {
		t.Fatalf("livePutBound %v must stay below the client's 12 s watchdog", livePutBound)
	}
	if livePutWarnAfter <= 0 || livePutWarnAfter >= livePutBound {
		t.Fatalf("livePutWarnAfter %v must sit inside (0, livePutBound %v)", livePutWarnAfter, livePutBound)
	}
	if liveSkipBound >= liveStallBound {
		t.Fatalf("liveSkipBound %v must stay below liveStallBound %v", liveSkipBound, liveStallBound)
	}
}

// Waiting for room for a second must leave one Info line (not a WARN, not one
// per tick): lens and wait_ms are what an operator needs to tell a full sink
// from a dead camera.
func TestLivePutWaitLogsOnceWhenWaitingForRoom(t *testing.T) {
	sink, w := fullSink(t)
	var buf lockedBuffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	done := make(chan livePutWaitResult, 1)
	go func() {
		done <- livePutWait(context.Background(), sink, &fakeViewer{ch: make(chan hub.Event)},
			nil, log, "cam#1", []byte("IDR"), 500*time.Millisecond, 20*time.Millisecond,
			newLivePutBuffer(0))
	}()
	if !waitFor(2*time.Second, func() bool {
		return findRecord(buf.records(), "live: sink full, waiting for room") != nil
	}) {
		close(w.release)
		sink.close()
		t.Fatal("no 'live: sink full, waiting for room' line while the sink was full")
	}
	rec := findRecord(buf.records(), "live: sink full, waiting for room")
	if rec["lens"] != "cam#1" {
		t.Fatalf("lens = %v, want cam#1", rec["lens"])
	}
	if _, ok := rec["wait_ms"]; !ok {
		t.Fatalf("record has no wait_ms: %v", rec)
	}
	if rec["level"] != "INFO" {
		t.Fatalf("level = %v, want INFO (a full sink that drains is back-pressure, not a fault)", rec["level"])
	}
	close(w.release)
	select {
	case res := <-done:
		if res != livePutDone {
			t.Fatalf("livePutWait = %v, want livePutDone", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("livePutWait did not return after the sink drained")
	}
	sink.close()
	if n := countRecords(buf.records(), "live: sink full, waiting for room"); n != 1 {
		t.Fatalf("waiting-for-room lines = %d, want 1 per wait", n)
	}
}

// Round 73 (KJ-R73-002): a dry audio feed used to be invisible in the log.
func TestAudioFeedLogsWhenIdle(t *testing.T) {
	var buf lockedBuffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	a, err := newAudioFeed(7, log, "cam#1")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, a.r) }()
	defer a.close()
	if !waitFor(4*time.Second, func() bool {
		return findRecord(buf.records(), "audiofeed: idle") != nil
	}) {
		t.Fatal("no 'audiofeed: idle' warning after the feed sat dry for liveAudioIdleAfter")
	}
	rec := findRecord(buf.records(), "audiofeed: idle")
	if rec["lens"] != "cam#1" {
		t.Fatalf("lens = %v, want cam#1", rec["lens"])
	}
	if ms, ok := rec["since_ms"].(float64); !ok || ms < 1900 {
		t.Fatalf("since_ms = %v, want >= 1900 (about liveAudioIdleAfter)", rec["since_ms"])
	}
	if rec["level"] != "WARN" {
		t.Fatalf("level = %v, want WARN", rec["level"])
	}
}

// Packets keep arriving -> no idle warning; the timer restarts on every packet.
func TestAudioFeedWithPacketsDoesNotLogIdle(t *testing.T) {
	var buf lockedBuffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	a, err := newAudioFeed(8, log, "cam#2")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, a.r) }()
	defer a.close()
	packet := []byte{0xF8, 0xFF, 0xFE} // an Opus TOC (config 31, one frame) + payload
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-tick.C:
				a.push(media.Frame{Audio: true, PTS: int64(i+1) * 20_000, Data: packet})
			}
		}
	}()
	time.Sleep(1300 * time.Millisecond)
	close(stop)
	<-finished
	if n := countRecords(buf.records(), "audiofeed: idle"); n != 0 {
		t.Fatalf("audiofeed: idle lines = %d while packets arrived every 250 ms, want 0", n)
	}
}

// The RTSP source's Ogg muxer flushes one page per second, so a healthy RTSP
// camera delivers its packets in ~1 s bursts with ~1 s of silence between
// them. That is not a dry feed: the idle warning must not fire on it (the
// Round 73 LAB logged it every second for every RTSP lens at a 1 s threshold).
func TestAudioFeedBurstsDoNotLogIdle(t *testing.T) {
	var buf lockedBuffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	a, err := newAudioFeed(9, log, "cam#3")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, a.r) }()
	defer a.close()
	packet := []byte{0xF8, 0xFF, 0xFE}
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-tick.C:
				for j := 0; j < 50; j++ {
					a.push(media.Frame{Audio: true, PTS: int64(i*50+j+1) * 20_000, Data: packet})
				}
			}
		}
	}()
	time.Sleep(2500 * time.Millisecond)
	close(stop)
	<-finished
	if n := countRecords(buf.records(), "audiofeed: idle"); n != 0 {
		t.Fatalf("audiofeed: idle lines = %d for 1 s page bursts, want 0 (liveAudioIdleAfter %v must exceed the Ogg page cadence)", n, liveAudioIdleAfter)
	}
}
