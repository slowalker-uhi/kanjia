package httpapi

// Multiplexed live transport over one WebSocket (Round 29, KJ-UI-R19-002).
//
// The HTTP/1.1 live endpoint keeps one connection per lens. Six lenses exhaust
// the browser's six-connection budget for the origin, so the page's own API and
// SSE requests starve (the round-19 finding). This endpoint carries every lens
// of one wall over ONE connection: the client authenticates with its session
// token as the first message, then subscribes to lenses by index. Each lens is
// a normal runtime.LiveMP4 stream (the same generator, the same ffmpeg lane, the
// same lease), only the byte sink is a WebSocket instead of a ResponseWriter.
//
// Wire format
//   - text frames are JSON control messages:
//       {"type":"ready"}                                  auth accepted
//       {"type":"subscribed","index":0,"lens":"..."}      stream accepted
//       {"type":"audio","index":0,"has_audio":true}       first fragment carries audio
//       {"type":"lane","index":0,"low":false}             small-link lane
//       {"type":"state","index":0,"state":"slow"}         that lens was dropped
//       {"type":"state","index":0,"state":"closed"}       client unsubscribed
//       {"type":"ended","index":0,"error":"..."}          that lens ended
//       {"type":"error","error":"..."}                    request-level failure
//       {"type":"pong"}                                   answer to {"type":"ping"}
//   - binary frames are [1 byte version=1][1 byte flags=0][2 bytes BE index] + fMP4 bytes.
//
// Bounded memory: every lens has a small chunk channel, every connection has a
// small outbound channel. When a client stops reading, its outbound channel
// fills, then that lens's chunk channel fills, and the writer cancels only that
// lens ("slow") - the other lenses, the recorder and the detector are untouched.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"kanjia/internal/runtime"
)

const (
	wsLiveVersion = 1
	wsMaxSubs     = 16
	wsSubQueue    = 32
	wsConnQueue   = 128
	// wsCtlQueue is the separate queue for text control messages. Binary video
	// chunks can fill wsConnQueue; a pong or a state message must never be
	// dropped behind them (Round 73, KJ-R73-004).
	wsCtlQueue    = 32
	wsAuthTimeout = 5 * time.Second
	wsMaxMsgLen   = 4096
)

var errWSSlow = errors.New("live ws: consumer too slow")

type wsSub struct {
	index  int
	lens   string
	ctx    context.Context
	cancel context.CancelFunc
	chunks chan []byte
	once   sync.Once
	// slow is set by wsChunkWriter when the client stopped draining this lens
	// (Round 73, KJ-R73-004). The write error itself is swallowed by the
	// LiveMP4 copy loop, so the flag is what lets the handler send state "slow".
	slow atomic.Bool
}

func (s *wsSub) stop() {
	s.once.Do(func() { s.cancel() })
}

type wsMsg struct {
	binary bool
	index  int
	data   []byte
}

type wsLive struct {
	srv  *Server
	conn *websocket.Conn
	out  chan wsMsg
	ctl  chan wsMsg
	done chan struct{}
	mu   sync.Mutex
	subs map[int]*wsSub
}

// sameOrigin admits browser connections from this origin only. A missing Origin
// header is a non-browser client (tests, curl); those still need a valid token.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	// Normalise default ports (Origin keeps them, r.Host may not).
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		return false
	}
	rh, rp, err := net.SplitHostPort(r.Host)
	if err != nil {
		return false
	}
	if (port == "80" || port == "443") && (rp == "80" || rp == "443") {
		return strings.EqualFold(host, rh)
	}
	return false
}

func (s *Server) handleLiveWS(w http.ResponseWriter, r *http.Request) {
	// The multiplexed transport is the live wall's primary path since Round 44:
	// the page opens ONE socket for every lens instead of one HTTP connection per
	// lens, which is what capped the wall at four streams on HTTP/1.1
	// (KJ-UI-R19-002). Same auth, lease and back-pressure gates as before.
	if s.d.Live == nil {
		writeErr(w, errNotFound("no live runtime"))
		return
	}
	up := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 16384,
		CheckOrigin:     func(r *http.Request) bool { return sameOrigin(r) },
	}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(wsMaxMsgLen)

	// Authenticate with the first message instead of a query token: a token in
	// the URL ends up in access logs and browser history.
	_ = conn.SetReadDeadline(time.Now().Add(wsAuthTimeout))
	var authReq struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}
	if err := conn.ReadJSON(&authReq); err != nil || authReq.Type != "auth" || authReq.Token == "" {
		_ = conn.WriteJSON(map[string]any{"type": "error", "error": "auth_required"})
		return
	}
	p, err := s.d.Auth.Validate(r.Context(), authReq.Token)
	if err != nil {
		_ = conn.WriteJSON(map[string]any{"type": "error", "error": "unauthorized"})
		return
	}
	if p.MustChangePassword {
		_ = conn.WriteJSON(map[string]any{"type": "error", "error": "password_change_required"})
		return
	}
	// Viewers may read live video; this endpoint needs no write scope.
	_ = conn.SetReadDeadline(time.Time{})

	l := &wsLive{srv: s, conn: conn, out: make(chan wsMsg, wsConnQueue),
		ctl: make(chan wsMsg, wsCtlQueue), done: make(chan struct{}), subs: make(map[int]*wsSub)}
	go l.writer()
	l.sendText(map[string]any{"type": "ready"})
	l.readLoop(r.Context())
	l.closeAll()
}

func (l *wsLive) sendText(v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return false
	}
	select {
	case <-l.done:
		return false
	default:
	}
	// Text control messages have their own queue (Round 73, KJ-R73-004): a full
	// binary queue (slow consumer) must never drop a pong or a state message.
	select {
	case l.ctl <- wsMsg{binary: false, data: b}:
		return true
	case <-l.done:
		return false
	default:
		return false
	}
}

func (l *wsLive) writer() {
	write := func(m wsMsg) bool {
		var err error
		if m.binary {
			hdr := make([]byte, 4)
			hdr[0] = wsLiveVersion
			binary.BigEndian.PutUint16(hdr[2:4], uint16(m.index))
			frame := make([]byte, 0, 4+len(m.data))
			frame = append(frame, hdr...)
			frame = append(frame, m.data...)
			err = l.conn.WriteMessage(websocket.BinaryMessage, frame)
		} else {
			err = l.conn.WriteMessage(websocket.TextMessage, m.data)
		}
		if err != nil {
			_ = l.conn.Close()
			return false
		}
		return true
	}
	for {
		// Control messages go first: they are tiny and rare, and draining them
		// before the binary queue keeps pong latency independent of video
		// back-pressure (single writer goroutine: only this one writes the conn).
		select {
		case <-l.done:
			return
		case m := <-l.ctl:
			if !write(m) {
				return
			}
			continue
		default:
		}
		select {
		case <-l.done:
			return
		case m := <-l.ctl:
			if !write(m) {
				return
			}
		case m := <-l.out:
			if !write(m) {
				return
			}
		}
	}
}

func (l *wsLive) readLoop(parent context.Context) {
	for {
		mt, data, err := l.conn.ReadMessage()
		if err != nil {
			return
		}
		if mt != websocket.TextMessage {
			continue
		}
		var msg map[string]json.RawMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		var typ string
		_ = json.Unmarshal(msg["type"], &typ)
		switch typ {
		case "ping":
			l.sendText(map[string]any{"type": "pong"})
		case "sub":
			l.handleSub(parent, msg)
		case "unsub":
			var idx int
			_ = json.Unmarshal(msg["index"], &idx)
			l.mu.Lock()
			sub := l.subs[idx]
			l.mu.Unlock()
			if sub != nil {
				l.dropSub(sub, "closed")
			}
		}
	}
}

func (l *wsLive) handleSub(parent context.Context, msg map[string]json.RawMessage) {
	var req struct {
		Index  int    `json:"index"`
		Lens   string `json:"lens"`
		Codec  string `json:"codec"`
		Height int    `json:"height"`
		Lease  string `json:"lease"`
	}
	if err := json.Unmarshal(msg["index"], &req.Index); err != nil {
		l.sendText(map[string]any{"type": "error", "error": "bad_index"})
		return
	}
	_ = json.Unmarshal(msg["lens"], &req.Lens)
	_ = json.Unmarshal(msg["codec"], &req.Codec)
	_ = json.Unmarshal(msg["height"], &req.Height)
	_ = json.Unmarshal(msg["lease"], &req.Lease)
	if req.Index < 0 || req.Index >= wsMaxSubs || req.Lens == "" {
		l.sendText(map[string]any{"type": "error", "index": req.Index, "error": "bad_subscribe"})
		return
	}
	if req.Codec != "" && req.Codec != "h264" && req.Codec != "hevc" {
		l.sendText(map[string]any{"type": "error", "index": req.Index, "error": "bad_codec"})
		return
	}
	if len(req.Lease) > leaseIDMaxLen {
		req.Lease = ""
	}

	l.mu.Lock()
	if _, exists := l.subs[req.Index]; exists {
		l.mu.Unlock()
		l.sendText(map[string]any{"type": "error", "index": req.Index, "error": "index_in_use"})
		return
	}
	ctx, cancel := context.WithCancel(parent)
	sub := &wsSub{index: req.Index, lens: req.Lens, ctx: ctx, cancel: cancel,
		chunks: make(chan []byte, wsSubQueue)}
	l.subs[req.Index] = sub
	l.mu.Unlock()

	var unregister func()
	if req.Lease != "" {
		unregister = l.srv.lease.register(req.Lease, cancel)
	}
	opt := l.srv.liveOptionsFor(req.Codec, req.Height)
	opt.OnAudio = func(has bool) {
		l.sendText(map[string]any{"type": "audio", "index": sub.index, "has_audio": has})
	}
	opt.OnLane = func(low bool) {
		l.sendText(map[string]any{"type": "lane", "index": sub.index, "low": low})
	}
	l.sendText(map[string]any{"type": "subscribed", "index": sub.index, "lens": sub.lens})

	go func() {
		// pump: chunk channel -> outbound queue (one goroutine per lens so a
		// slow socket blocks this lens's pump, not the other lenses' generators).
		go func() {
			for {
				select {
				case <-sub.ctx.Done():
					return
				case b := <-sub.chunks:
					select {
					case l.out <- wsMsg{binary: true, index: sub.index, data: b}:
					case <-sub.ctx.Done():
						return
					}
				}
			}
		}()
		w := &wsChunkWriter{sub: sub}
		err := l.srv.d.Live.LiveMP4(sub.ctx, sub.lens, w, opt)
		if unregister != nil {
			unregister()
		}
		state := ""
		if errors.Is(err, errWSSlow) || sub.slow.Load() {
			state = "slow"
		} else if err != nil && !errors.Is(err, context.Canceled) && sub.ctx.Err() == nil {
			l.sendText(map[string]any{"type": "ended", "index": sub.index, "error": err.Error()})
		} else if err == nil && sub.ctx.Err() == nil {
			// Round 73 (KJ-R73-002): the stream ended on its own (skipped to a
			// keyframe, starved, upstream reset, ffmpeg finished). Tell the
			// client so it resubscribes now instead of waiting for its 12 s
			// watchdog on a black tile. A client-initiated unsub cancels
			// sub.ctx, so that path stays silent.
			l.sendText(map[string]any{"type": "ended", "index": sub.index, "error": "stream ended"})
		}
		l.dropSub(sub, state)
	}()
}

// dropSub removes a subscription, cancelling its stream. state != "" is sent to
// the client ("slow" when the client stopped reading, "closed" for unsub).
// It only removes the map entry when it still points at this subscription: a
// resubscribe of the same index (unsub then sub) may already have installed a
// new one while the old LiveMP4 goroutine is still unwinding.
func (l *wsLive) dropSub(sub *wsSub, state string) {
	if sub == nil {
		return
	}
	l.mu.Lock()
	cur := l.subs[sub.index]
	if cur == sub {
		delete(l.subs, sub.index)
	}
	l.mu.Unlock()
	sub.stop()
	if state != "" && cur == sub {
		l.sendText(map[string]any{"type": "state", "index": sub.index, "state": state})
	}
}

func (l *wsLive) closeAll() {
	l.mu.Lock()
	subs := make([]*wsSub, 0, len(l.subs))
	for _, s := range l.subs {
		subs = append(subs, s)
	}
	l.subs = make(map[int]*wsSub)
	l.mu.Unlock()
	for _, s := range subs {
		s.stop()
	}
	close(l.done)
}

type wsChunkWriter struct{ sub *wsSub }

func (w *wsChunkWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	select {
	case <-w.sub.ctx.Done():
		return 0, w.sub.ctx.Err()
	default:
	}
	cp := append([]byte(nil), p...)
	select {
	case w.sub.chunks <- cp:
		return len(p), nil
	case <-w.sub.ctx.Done():
		return 0, w.sub.ctx.Err()
	default:
		// The client is not draining this lens. Cancel only this lens: the
		// recorder, the detector and every other lens keep running.
		w.sub.slow.Store(true)
		w.sub.cancel()
		return 0, errWSSlow
	}
}

// liveOptionsFor mirrors the HTTP handler's codec/height defaults.
func (s *Server) liveOptionsFor(codec string, height int) runtime.LiveOptions {
	opt := runtime.LiveOptions{Codec: strings.ToLower(codec)}
	if opt.Codec == "" {
		opt.Codec = s.d.Cfg.Stream.LiveCodec
	}
	if opt.Codec != "" && opt.Codec != "h264" && opt.Codec != "hevc" {
		opt.Codec = ""
	}
	if opt.Codec == "hevc" {
		opt.Codec = ""
	}
	if height >= 240 && height <= 2160 {
		opt.Height = height
	} else if opt.Codec == "h264" {
		opt.Height = s.d.Cfg.Stream.LiveHeight
	}
	return opt
}
