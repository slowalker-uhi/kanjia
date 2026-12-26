package httpapi

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"kanjia/internal/runtime"
)

// Round 44: the multiplexed WebSocket transport is the live wall's primary
// path (one connection for every lens instead of one HTTP connection per
// lens). It is served unconditionally now; the gates it has to pass are the
// same auth, lease and back-pressure rules the HTTP path has.

type wsTestLive struct {
	Live
	mu       sync.Mutex
	lenses   []string
	started  chan struct{}
	canceled chan struct{}
	audio    bool
	low      bool
}

func (f *wsTestLive) LiveMP4(ctx context.Context, lens string, w io.Writer, opt runtime.LiveOptions) error {
	f.mu.Lock()
	f.lenses = append(f.lenses, lens)
	f.mu.Unlock()
	if opt.OnAudio != nil {
		opt.OnAudio(f.audio)
	}
	if opt.OnLane != nil {
		opt.OnLane(f.low)
	}
	if _, err := w.Write([]byte("moofpayload")); err != nil {
		return err
	}
	if f.started != nil {
		close(f.started)
	}
	<-ctx.Done()
	if f.canceled != nil {
		close(f.canceled)
	}
	return ctx.Err()
}

func TestLiveWSIsServedWithoutAFlag(t *testing.T) {
	h := newHarnessWith(t, &wsTestLive{})
	for _, p := range []string{"/muxlab.html", "/assets/js/livews.js"} {
		res, _ := h.do(t, "GET", p, "", nil)
		if res.StatusCode != 200 {
			t.Errorf("GET %s = %d, want 200", p, res.StatusCode)
		}
	}
	// A plain GET is not an upgrade: the endpoint answers 400 (bad handshake),
	// never the old 404 "live ws is disabled".
	res, _ := h.do(t, "GET", "/api/live/ws", "", nil)
	if res.StatusCode == 404 {
		t.Fatalf("GET /api/live/ws = 404, the transport must not be gated off")
	}
}

func wsDial(t *testing.T, h *harness) *websocket.Conn {
	t.Helper()
	u := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/api/live/ws"
	c, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	return c
}

func wsReadJSON(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	mt, data, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if mt != websocket.TextMessage {
		t.Fatalf("want text frame, got %d", mt)
	}
	out := map[string]any{}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("json: %v (%q)", err, data)
	}
	return out
}

func wsWaitType(t *testing.T, c *websocket.Conn, typ string) map[string]any {
	t.Helper()
	for i := 0; i < 20; i++ {
		m := wsReadJSON(t, c)
		if m["type"] == typ {
			return m
		}
	}
	t.Fatalf("no %q message", typ)
	return nil
}

func TestLiveWSAuthRejectsBadToken(t *testing.T) {
	h := newHarnessWith(t, &wsTestLive{})
	c := wsDial(t, h)
	if err := c.WriteJSON(map[string]any{"type": "auth", "token": "bogus"}); err != nil {
		t.Fatal(err)
	}
	m := wsReadJSON(t, c)
	if m["type"] != "error" || m["error"] != "unauthorized" {
		t.Fatalf("got %v, want unauthorized error", m)
	}
}

func TestLiveWSSubscribeStreamsOneLensAndUnsub(t *testing.T) {
	fake := &wsTestLive{audio: true, low: false}
	h := newHarnessWith(t, fake)
	token := h.login(t)
	c := wsDial(t, h)
	if err := c.WriteJSON(map[string]any{"type": "auth", "token": token}); err != nil {
		t.Fatal(err)
	}
	if m := wsReadJSON(t, c); m["type"] != "ready" {
		t.Fatalf("want ready, got %v", m)
	}
	if err := c.WriteJSON(map[string]any{"type": "sub", "index": 3, "lens": "cam#2", "codec": "h264", "height": 720, "lease": "Ltest"}); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		mt, data, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if mt == websocket.BinaryMessage {
			if len(data) < 4 || data[0] != wsLiveVersion {
				t.Fatalf("bad binary frame: %v", data)
			}
			if got := binary.BigEndian.Uint16(data[2:4]); got != 3 {
				t.Fatalf("index = %d, want 3", got)
			}
			if string(data[4:]) != "moofpayload" {
				t.Fatalf("payload = %q", data[4:])
			}
			seen["binary"] = true
			break
		}
		m := map[string]any{}
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("json: %v", err)
		}
		if m["type"] == "subscribed" {
			if m["lens"] != "cam#2" || m["index"] != float64(3) {
				t.Fatalf("subscribed = %v", m)
			}
			seen["subscribed"] = true
		}
		if m["type"] == "audio" && m["has_audio"] == true {
			seen["audio"] = true
		}
		if m["type"] == "lane" && m["low"] == false {
			seen["lane"] = true
		}
	}
	for _, k := range []string{"subscribed", "audio", "lane", "binary"} {
		if !seen[k] {
			t.Fatalf("missing %s message (seen %v)", k, seen)
		}
	}
	// ping/pong
	if err := c.WriteJSON(map[string]any{"type": "ping"}); err != nil {
		t.Fatal(err)
	}
	wsWaitType(t, c, "pong")
	// unsubscribe answers state closed
	if err := c.WriteJSON(map[string]any{"type": "unsub", "index": 3}); err != nil {
		t.Fatal(err)
	}
	m := wsWaitType(t, c, "state")
	if m["state"] != "closed" {
		t.Fatalf("state = %v", m)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.lenses) != 1 || fake.lenses[0] != "cam#2" {
		t.Fatalf("LiveMP4 lenses = %v", fake.lenses)
	}
}

func TestLiveWSLeaseReleaseCancelsStream(t *testing.T) {
	fake := &wsTestLive{started: make(chan struct{}), canceled: make(chan struct{})}
	h := newHarnessWith(t, fake)
	token := h.login(t)
	c := wsDial(t, h)
	if err := c.WriteJSON(map[string]any{"type": "auth", "token": token}); err != nil {
		t.Fatal(err)
	}
	wsReadJSON(t, c) // ready
	if err := c.WriteJSON(map[string]any{"type": "sub", "index": 0, "lens": "cam#1", "lease": "Lrel"}); err != nil {
		t.Fatal(err)
	}
	wsWaitType(t, c, "subscribed")
	select {
	case <-fake.started:
	case <-time.After(2 * time.Second):
		t.Fatal("LiveMP4 never started")
	}
	res, body := h.do(t, http.MethodDelete, "/api/live/lease", token, map[string]string{"id": "Lrel"})
	if res.StatusCode != http.StatusOK || body["ok"] != true {
		t.Fatalf("release: %d %v", res.StatusCode, body)
	}
	select {
	case <-fake.canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("lease release did not cancel the subscription")
	}
}

// wsTestLiveMulti writes one chunk per LiveMP4 call and records how many
// streams were started, so a resubscribe can be told apart from a stale one.
type wsTestLiveMulti struct {
	Live
	mu     sync.Mutex
	starts int
}

func (f *wsTestLiveMulti) LiveMP4(ctx context.Context, lens string, w io.Writer, opt runtime.LiveOptions) error {
	f.mu.Lock()
	f.starts++
	f.mu.Unlock()
	_, _ = w.Write([]byte("moofpayload"))
	<-ctx.Done()
	return ctx.Err()
}

// A resubscribe (unsub then sub with the same index, which is what the live
// page does after a stall or reconnect) must not be torn down by the old
// subscription's goroutine calling dropSub after the new one is installed.
func TestLiveWSResubscribeSameIndexKeepsNewSub(t *testing.T) {
	fake := &wsTestLiveMulti{}
	h := newHarnessWith(t, fake)
	token := h.login(t)
	c := wsDial(t, h)
	if err := c.WriteJSON(map[string]any{"type": "auth", "token": token}); err != nil {
		t.Fatal(err)
	}
	if m := wsReadJSON(t, c); m["type"] != "ready" {
		t.Fatalf("want ready, got %v", m)
	}
	sub := map[string]any{"type": "sub", "index": 0, "lens": "cam#1", "codec": "h264", "height": 720}
	if err := c.WriteJSON(sub); err != nil {
		t.Fatal(err)
	}
	wsWaitType(t, c, "subscribed")
	wsWaitBinary(t, c)
	if err := c.WriteJSON(map[string]any{"type": "unsub", "index": 0}); err != nil {
		t.Fatal(err)
	}
	wsWaitType(t, c, "state")
	if err := c.WriteJSON(sub); err != nil {
		t.Fatal(err)
	}
	wsWaitType(t, c, "subscribed")
	wsWaitBinary(t, c)
	// Let the first LiveMP4 goroutine unwind and call dropSub.
	time.Sleep(150 * time.Millisecond)
	fake.mu.Lock()
	starts := fake.starts
	fake.mu.Unlock()
	if starts != 2 {
		t.Fatalf("LiveMP4 starts = %d, want 2", starts)
	}
	// The second subscription must still be the live one: unsub answers closed.
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := c.WriteJSON(map[string]any{"type": "unsub", "index": 0}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		m := wsReadJSON(t, c)
		if m["type"] == "state" && m["state"] == "closed" {
			return
		}
	}
	t.Fatal("new subscription did not answer the second unsub")
}

func wsWaitBinary(t *testing.T, c *websocket.Conn) []byte {
	t.Helper()
	for i := 0; i < 20; i++ {
		mt, data, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if mt == websocket.BinaryMessage {
			return data
		}
	}
	t.Fatal("no binary frame")
	return nil
}

// Round 73 (KJ-R73-004): a full binary queue (slow consumer) used to make
// sendText drop control messages, pong included; the client then closed the
// whole WebSocket after 25 s without a pong. Text messages now have their own
// queue, so a pong is still accepted while out is full.
func TestLiveWSSendTextUsesControlQueueWhenBinaryQueueIsFull(t *testing.T) {
	l := &wsLive{
		out:  make(chan wsMsg, 1),
		ctl:  make(chan wsMsg, wsCtlQueue),
		done: make(chan struct{}),
	}
	l.out <- wsMsg{binary: true, index: 0, data: []byte("chunk")}
	if !l.sendText(map[string]any{"type": "pong"}) {
		t.Fatal("sendText dropped a pong while the binary queue was full")
	}
	select {
	case m := <-l.ctl:
		if m.binary {
			t.Fatal("control message queued as binary")
		}
	default:
		t.Fatal("pong was not queued in the control queue")
	}
	// The control queue itself is still bounded: a client that reads nothing at
	// all must not grow memory without limit.
	for i := 0; i < wsCtlQueue; i++ {
		l.ctl <- wsMsg{binary: false}
	}
	if l.sendText(map[string]any{"type": "pong"}) {
		t.Fatal("sendText accepted a message with a full control queue")
	}
}

// Round 73 (KJ-R73-004): the slow-consumer path has to leave a mark the
// handler can see. wsChunkWriter cancels the sub and returns errWSSlow, but
// LiveMP4's copy loop swallows the write error and returns nil, so without the
// flag the handler could never send state "slow" and the client waited for its
// 12 s watchdog instead of resubscribing immediately.
func TestWSChunkWriterMarksSlowConsumer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := &wsSub{index: 0, lens: "cam#1", ctx: ctx, cancel: cancel, chunks: make(chan []byte, 1)}
	w := &wsChunkWriter{sub: sub}
	if _, err := w.Write([]byte("a")); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if _, err := w.Write([]byte("b")); !errors.Is(err, errWSSlow) {
		t.Fatalf("second write = %v, want errWSSlow", err)
	}
	if !sub.slow.Load() {
		t.Fatal("slow consumer flag was not set")
	}
	if ctx.Err() == nil {
		t.Fatal("slow consumer did not cancel the subscription")
	}
}

// wsTestLiveEnds ends on its own (nil error) right after one chunk, which is
// what LiveMP4 does on "skipped", "starved", "reset" or "ffmpeg" ends.
type wsTestLiveEnds struct {
	Live
	mu     sync.Mutex
	starts int
}

func (f *wsTestLiveEnds) LiveMP4(ctx context.Context, lens string, w io.Writer, opt runtime.LiveOptions) error {
	f.mu.Lock()
	f.starts++
	f.mu.Unlock()
	_, _ = w.Write([]byte("moofpayload"))
	return nil
}

// Round 73 (KJ-R73-002): when a stream ends on its own the server tells the
// client with an "ended" message, so it resubscribes immediately instead of
// sitting on a black tile until its 12 s watchdog fires.
func TestLiveWSNotifiesClientWhenStreamEndsOnItsOwn(t *testing.T) {
	fake := &wsTestLiveEnds{}
	h := newHarnessWith(t, fake)
	token := h.login(t)
	c := wsDial(t, h)
	if err := c.WriteJSON(map[string]any{"type": "auth", "token": token}); err != nil {
		t.Fatal(err)
	}
	if m := wsReadJSON(t, c); m["type"] != "ready" {
		t.Fatalf("want ready, got %v", m)
	}
	if err := c.WriteJSON(map[string]any{"type": "sub", "index": 0, "lens": "cam#1", "codec": "h264", "height": 720}); err != nil {
		t.Fatal(err)
	}
	gotEnded := false
	for i := 0; i < 20; i++ {
		mt, data, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if mt == websocket.BinaryMessage {
			continue
		}
		m := map[string]any{}
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("json: %v", err)
		}
		if m["type"] == "ended" && m["index"] == float64(0) {
			gotEnded = true
			break
		}
	}
	if !gotEnded {
		t.Fatal("no ended message after the stream ended on its own")
	}
	fake.mu.Lock()
	starts := fake.starts
	fake.mu.Unlock()
	if starts != 1 {
		t.Fatalf("LiveMP4 starts = %d, want 1", starts)
	}
}
