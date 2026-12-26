// livews.js — one WebSocket carries every lens of a live wall (Round 29, wired
// into the live page in Round 44).
//
// The HTTP live path keeps one connection per lens; six lenses fill the
// browser's six-connection budget for the origin and the page's own API/SSE
// requests starve (KJ-UI-R19-002). This module opens ONE WebSocket to
// /api/live/ws, authenticates with the session token as the first message, and
// subscribes each lens by index. Every lens gets its own <video> + MediaSource
// and its own fMP4 byte buffer; the frames arrive tagged with the index:
//   [1 byte version=1][1 byte flags][2 bytes BE index] + fMP4 bytes.
//
// Two clients live here:
//   - MuxLive is the simple LAB page client in muxlab.html.
//   - MuxPlayer is the pooled player used by streams.js on the real live page:
//     it speaks the same start/stop/stats/state contract as LivePlayer and
//     shares one connection for every lens, with reconnect, resubscribe and a
//     stall watchdog. The HTTP LivePlayer stays the fallback for HEVC and for
//     browsers without MSE.

const AVC_MIME = 'video/mp4; codecs="avc1.640028"';
const AVC_AAC_MIME = 'video/mp4; codecs="avc1.640028,mp4a.40.2"';

function wsURL() {
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  return `${proto}//${location.host}/api/live/ws`;
}

// muxSupported reports whether this browser can take the WebSocket path:
// WebSocket + MediaSource with the H.264/AAC fMP4 the server sends.
export function muxSupported() {
  try {
    return typeof WebSocket !== "undefined" &&
      typeof window !== "undefined" &&
      typeof window.MediaSource !== "undefined" &&
      typeof MediaSource.isTypeSupported === "function" &&
      MediaSource.isTypeSupported(AVC_MIME);
  } catch (_) {
    return false;
  }
}

export const MUX_MAX_SUBS = 16;

class LensPipe {
  constructor(lens, index, codec, height, lease, onEvent) {
    this.lens = lens;
    this.index = index;
    this.codec = codec;
    this.height = height;
    this.lease = lease;
    this.onEvent = onEvent;
    this.state = "connecting";
    this.frames = 0;        // rVFC presented frames
    this.bytes = 0;         // fMP4 bytes received
    this.chunks = 0;        // WS binary frames received
    this.audio = false;
    this.lane = "";
    this.lastError = "";
    this.lastFrameAt = 0;
    this.sb = null;
    this.ms = null;
    this.queue = [];
    this.appending = false;
    this.buf = new Uint8Array(0);
    this.stopped = false;
    this.mime = AVC_MIME;

    this.video = document.createElement("video");
    this.video.muted = true;
    this.video.defaultMuted = true;
    this.video.playsInline = true;
    this.video.setAttribute("playsinline", "");
    this.video.autoplay = true;
    this.video.preload = "none";
    this.video.dataset.lensIndex = String(index);
    this.video.style.cssText = "width:100%;height:100%;object-fit:contain;background:#000";
  }

  attach(container) {
    if (container) container.appendChild(this.video);
    const ms = new MediaSource();
    this.ms = ms;
    this.url = URL.createObjectURL(ms);
    this.video.src = this.url;
    ms.addEventListener("sourceopen", () => { this.openSB(); }, { once: true });
    this.video.play().catch(() => {});
    if (this.video.requestVideoFrameCallback) {
      const cb = () => {
        if (this.stopped) return;
        this.frames++;
        this.lastFrameAt = Date.now();
        this.video.requestVideoFrameCallback(cb);
      };
      this.video.requestVideoFrameCallback(cb);
    }
  }

  openSB() {
    if (this.stopped || this.sb) return;
    if (!this.ms || this.ms.readyState !== "open") return;
    const mime = this.audio && MediaSource.isTypeSupported(AVC_AAC_MIME) ? AVC_AAC_MIME : AVC_MIME;
    this.mime = mime;
    try {
      this.sb = this.ms.addSourceBuffer(mime);
    } catch (e) {
      this.state = "error";
      this.lastError = "sourcebuffer: " + (e && e.message);
      return;
    }
    this.sb.mode = "segments";
    this.sb.addEventListener("updateend", () => { this.appending = false; this.drain(); this.trim(); });
    this.sb.addEventListener("error", () => { this.state = "error"; this.lastError = "sb-error"; });
    this.drain();
  }

  setAudio(has) {
    this.audio = !!has;
    if (this.sb) {
      // Recreate only if the mime actually changes; the first audio message is
      // sent before any binary frame, so in practice the SB is not open yet.
      const want = this.audio && MediaSource.isTypeSupported(AVC_AAC_MIME) ? AVC_AAC_MIME : AVC_MIME;
      if (want !== this.mime) {
        this.mime = want;
        try { this.sb.changeType(want); } catch (_) {}
      }
    }
  }

  push(chunk) {
    this.bytes += chunk.byteLength;
    this.chunks++;
    const merged = new Uint8Array(this.buf.length + chunk.length);
    merged.set(this.buf, 0);
    merged.set(chunk, this.buf.length);
    const marks = [];
    for (let i = 4; i + 4 <= merged.length; i++) {
      if (merged[i] === 0x6d && merged[i + 1] === 0x6f && merged[i + 2] === 0x6f && merged[i + 3] === 0x66) {
        marks.push(i - 4);
      }
    }
    if (marks.length < 2) {
      this.buf = merged;
      return;
    }
    let from = 0;
    for (let k = 1; k < marks.length; k++) {
      const to = marks[k];
      if (to > from) this.queue.push(merged.slice(from, to));
      from = to;
    }
    this.buf = merged.slice(from);
    if (!this.sb) this.openSB();
    this.drain();
  }

  drain() {
    if (this.appending || !this.sb || this.stopped) return;
    if (!this.ms || this.ms.readyState !== "open") return;
    const next = this.queue.shift();
    if (!next) return;
    try {
      this.appending = true;
      this.sb.appendBuffer(next);
    } catch (e) {
      this.appending = false;
      if (e && e.name === "QuotaExceededError") {
        this.queue.unshift(next);
        this.trim(true);
      } else {
        this.state = "error";
        this.lastError = "append: " + (e && e.message);
      }
    }
  }

  trim(force = false) {
    const sb = this.sb;
    if (!sb || sb.updating) return;
    const b = this.video.buffered;
    if (!b.length) return;
    const start = b.start(0);
    const end = b.end(b.length - 1);
    if (end - this.video.currentTime > 20) this.video.currentTime = end - 1.2;
    if (force || end - start > 45) {
      const cut = Math.max(start, this.video.currentTime - 15);
      if (cut > start + 1) { try { sb.remove(start, cut); } catch (_) {} }
    }
  }

  stat() {
    const v = this.video;
    return {
      index: this.index, lens: this.lens, state: this.state,
      frames: this.frames, bytes: this.bytes, chunks: this.chunks,
      audio: this.audio, lane: this.lane,
      currentTime: +v.currentTime.toFixed(2),
      readyState: v.readyState,
      width: v.videoWidth, height: v.videoHeight,
      buffered: v.buffered.length ? +v.buffered.end(v.buffered.length - 1).toFixed(2) : 0,
      lastError: this.lastError,
    };
  }

  stop() {
    this.stopped = true;
    try { this.ms && this.ms.readyState === "open" && this.ms.endOfStream(); } catch (_) {}
    try { this.video.pause(); } catch (_) {}
    try { this.video.removeAttribute("src"); this.video.load(); } catch (_) {}
    if (this.url) { try { URL.revokeObjectURL(this.url); } catch (_) {} }
  }
}

export class MuxLive {
  constructor({ lenses, codec = "h264", height = 720, lease = "", onEvent = () => {} }) {
    this.lenses = lenses.slice();
    this.codec = codec;
    this.height = height;
    this.lease = lease;
    this.onEvent = onEvent;
    this.ws = null;
    this.pipes = [];
    this.startedAt = 0;
    this.wsState = "idle";
    this.pings = 0;
    this.pongs = 0;
    this.slow = 0;
    this.ready = false;
  }

  start() {
    const token = localStorage.getItem("kanjia_token") || "";
    this.ws = new WebSocket(wsURL());
    this.ws.binaryType = "arraybuffer";
    this.wsState = "connecting";
    this.startedAt = Date.now();
    this.ws.onopen = () => {
      this.wsState = "open";
      this.ws.send(JSON.stringify({ type: "auth", token }));
    };
    this.ws.onclose = () => { this.wsState = "closed"; };
    this.ws.onerror = () => { this.wsState = "error"; };
    this.ws.onmessage = (ev) => {
      if (typeof ev.data === "string") {
        let msg;
        try { msg = JSON.parse(ev.data); } catch (_) { return; }
        this.onControl(msg);
        return;
      }
      const buf = new Uint8Array(ev.data);
      if (buf.length < 4 || buf[0] !== 1) return;
      const index = (buf[2] << 8) | buf[3];
      const pipe = this.pipes[index];
      if (!pipe) return;
      pipe.push(buf.subarray(4));
    };
  }

  onControl(msg) {
    switch (msg.type) {
      case "ready": {
        this.ready = true;
        this.lenses.forEach((lens, i) => {
          const pipe = new LensPipe(lens, i, this.codec, this.height, this.lease, this.onEvent);
          this.pipes[i] = pipe;
          pipe.attach(this.containers && this.containers[i]);
          this.ws.send(JSON.stringify({
            type: "sub", index: i, lens, codec: this.codec, height: this.height, lease: this.lease,
          }));
        });
        break;
      }
      case "subscribed": {
        const p = this.pipes[msg.index];
        if (p) p.state = "live";
        break;
      }
      case "audio": {
        const p = this.pipes[msg.index];
        if (p) p.setAudio(msg.has_audio);
        break;
      }
      case "lane": {
        const p = this.pipes[msg.index];
        if (p) p.lane = msg.low ? "low" : "normal";
        break;
      }
      case "state": {
        const p = this.pipes[msg.index];
        if (p) { p.state = msg.state; if (msg.state === "slow") this.slow++; }
        break;
      }
      case "ended": {
        const p = this.pipes[msg.index];
        if (p) { p.state = "ended"; p.lastError = msg.error || ""; }
        break;
      }
      case "error": {
        this.lastError = msg.error || "error";
        break;
      }
      case "pong": {
        this.pongs++;
        break;
      }
    }
    this.onEvent(msg);
  }

  attach(containers) {
    this.containers = containers;
    if (!this.pipes.length) return;
    this.pipes.forEach((p, i) => {
      if (p && containers && containers[i] && p.video.parentElement !== containers[i]) {
        containers[i].appendChild(p.video);
      }
    });
  }

  ping() {
    if (this.ws && this.ws.readyState === 1) {
      this.pings++;
      this.ws.send(JSON.stringify({ type: "ping" }));
    }
  }

  stats() {
    return {
      wsState: this.wsState, ready: this.ready, lenses: this.lenses.length,
      pings: this.pings, pongs: this.pongs, slow: this.slow,
      elapsedMs: this.startedAt ? Date.now() - this.startedAt : 0,
      pipes: this.pipes.map((p) => p ? p.stat() : null),
    };
  }

  stop() {
    try { if (this.ws) this.ws.close(); } catch (_) {}
    this.wsState = "closed";
    for (const p of this.pipes) { try { p && p.stop(); } catch (_) {} }
  }
}

// ── Shared connection for the live wall (Round 44) ───────────────────────────
//
// One MuxHub owns the single /api/live/ws socket. Each MuxPlayer subscribes a
// lens by index on that socket and keeps the same contract as LivePlayer
// (state / bytes / height / stats() / start() / stop()), so streams.js Pool can
// pick either one per stream. Reconnect, resubscribe and the stall watchdog
// live here; the server side cancels only the affected subscription on error.

const MUX_HUB = {
  ws: null,
  wsState: "idle",
  ready: false,
  players: new Map(),
  backoff: 500,
  timer: null,
  pingTimer: null,
  closeTimer: null,
  lastPong: 0,
  authFailed: false,
  reconnects: 0,
};

function hubSend(obj) {
  if (!MUX_HUB.ws || MUX_HUB.ws.readyState !== 1) return false;
  try { MUX_HUB.ws.send(JSON.stringify(obj)); return true; } catch (_) { return false; }
}

function hubStopTimers() {
  if (MUX_HUB.timer) { clearTimeout(MUX_HUB.timer); MUX_HUB.timer = null; }
  if (MUX_HUB.pingTimer) { clearInterval(MUX_HUB.pingTimer); MUX_HUB.pingTimer = null; }
  if (MUX_HUB.closeTimer) { clearTimeout(MUX_HUB.closeTimer); MUX_HUB.closeTimer = null; }
}

function hubScheduleReconnect() {
  if (MUX_HUB.timer || MUX_HUB.authFailed) return;
  const wait = MUX_HUB.backoff;
  MUX_HUB.backoff = Math.min(8000, MUX_HUB.backoff * 2);
  MUX_HUB.timer = setTimeout(() => { MUX_HUB.timer = null; hubConnect(); }, wait);
}

function hubConnect() {
  if (MUX_HUB.ws && (MUX_HUB.ws.readyState === 0 || MUX_HUB.ws.readyState === 1)) return;
  if (MUX_HUB.authFailed) return;
  let ws;
  try { ws = new WebSocket(wsURL()); } catch (_) { hubScheduleReconnect(); return; }
  MUX_HUB.ws = ws;
  MUX_HUB.wsState = "connecting";
  MUX_HUB.ready = false;
  ws.binaryType = "arraybuffer";
  ws.onopen = () => {
    if (MUX_HUB.ws !== ws) return;
    MUX_HUB.wsState = "open";
    hubSend({ type: "auth", token: localStorage.getItem("kanjia_token") || "" });
  };
  ws.onmessage = (ev) => {
    if (MUX_HUB.ws !== ws) return;
    if (typeof ev.data === "string") {
      let msg;
      try { msg = JSON.parse(ev.data); } catch (_) { return; }
      hubControl(msg);
      return;
    }
    const buf = new Uint8Array(ev.data);
    if (buf.length < 4 || buf[0] !== 1) return;
    const index = (buf[2] << 8) | buf[3];
    const p = MUX_HUB.players.get(index);
    if (p) p.push(buf.subarray(4));
  };
  ws.onclose = () => { if (MUX_HUB.ws === ws) hubDown(); };
  ws.onerror = () => { /* onclose follows */ };
}

function hubDown() {
  MUX_HUB.ws = null;
  MUX_HUB.ready = false;
  MUX_HUB.wsState = "closed";
  if (MUX_HUB.pingTimer) { clearInterval(MUX_HUB.pingTimer); MUX_HUB.pingTimer = null; }
  for (const p of MUX_HUB.players.values()) p.onHubDown();
  if (MUX_HUB.players.size > 0) hubScheduleReconnect();
}

function hubSendSub(idx, p) {
  return hubSend({ type: "sub", index: idx, lens: p.lens, codec: "h264", height: p._height || 720, lease: p.lease || "" });
}

function hubControl(msg) {
  switch (msg.type) {
    case "ready": {
      MUX_HUB.ready = true;
      MUX_HUB.wsState = "ready";
      MUX_HUB.backoff = 500;
      for (const [idx, p] of MUX_HUB.players) {
        p.onHubReady();
        hubSendSub(idx, p);
      }
      MUX_HUB.lastPong = Date.now();
      if (MUX_HUB.pingTimer) clearInterval(MUX_HUB.pingTimer);
      MUX_HUB.pingTimer = setInterval(() => {
        if (!MUX_HUB.ws || MUX_HUB.ws.readyState !== 1) return;
        // Round 73 (KJ-R73-004): the server now queues pong on its own control
        // queue, so a full video queue no longer drops it. 45 s (4 missed 10 s
        // pings) leaves headroom when the single WS writer is briefly blocked
        // on a large binary frame, while a dead socket still closes promptly.
        if (Date.now() - MUX_HUB.lastPong > 45000) {
          try { MUX_HUB.ws.close(); } catch (_) {}
          return;
        }
        hubSend({ type: "ping" });
      }, 10000);
      break;
    }
    case "pong":
      MUX_HUB.lastPong = Date.now();
      break;
    case "subscribed": {
      const p = MUX_HUB.players.get(msg.index);
      if (p) p.onSubscribed();
      break;
    }
    case "audio": {
      const p = MUX_HUB.players.get(msg.index);
      if (p) p.setAudio(!!msg.has_audio);
      break;
    }
    case "lane": {
      const p = MUX_HUB.players.get(msg.index);
      if (p) p.lane = msg.low ? "low" : "normal";
      break;
    }
    case "state": {
      const p = MUX_HUB.players.get(msg.index);
      if (p) p.onServerState(msg.state || "");
      break;
    }
    case "ended": {
      const p = MUX_HUB.players.get(msg.index);
      if (p) p.onEnded(msg.error || "");
      break;
    }
    case "error": {
      const e = msg.error || "";
      if (e === "auth_required" || e === "unauthorized" || e === "password_change_required") {
        MUX_HUB.authFailed = true;
        for (const p of MUX_HUB.players.values()) p.onHubDown();
        try { MUX_HUB.ws && MUX_HUB.ws.close(); } catch (_) {}
      }
      break;
    }
  }
}

function hubAdd(player) {
  if (MUX_HUB.closeTimer) { clearTimeout(MUX_HUB.closeTimer); MUX_HUB.closeTimer = null; }
  MUX_HUB.authFailed = false;
  let idx = -1;
  for (let i = 0; i < MUX_MAX_SUBS; i++) {
    if (!MUX_HUB.players.has(i)) { idx = i; break; }
  }
  if (idx < 0) return -1;
  MUX_HUB.players.set(idx, player);
  player.index = idx;
  if (MUX_HUB.ready) hubSendSub(idx, player);
  else hubConnect();
  return idx;
}

function hubRemove(player) {
  if (player.index >= 0 && MUX_HUB.players.get(player.index) === player) {
    MUX_HUB.players.delete(player.index);
    if (MUX_HUB.ready) hubSend({ type: "unsub", index: player.index });
  }
  player.index = -1;
  if (MUX_HUB.players.size === 0) {
    if (MUX_HUB.closeTimer) clearTimeout(MUX_HUB.closeTimer);
    MUX_HUB.closeTimer = setTimeout(() => {
      MUX_HUB.closeTimer = null;
      if (MUX_HUB.players.size > 0) return;
      hubStopTimers();
      MUX_HUB.ready = false;
      MUX_HUB.wsState = "idle";
      const ws = MUX_HUB.ws;
      MUX_HUB.ws = null;
      try { ws && ws.close(); } catch (_) {}
    }, 3000);
  }
}

function hubResubscribe(player) {
  if (player.index < 0) return;
  if (MUX_HUB.ready) {
    hubSend({ type: "unsub", index: player.index });
    hubSendSub(player.index, player);
  } else {
    hubConnect();
  }
}

export function muxHubStats() {
  return {
    state: MUX_HUB.wsState, ready: MUX_HUB.ready, players: MUX_HUB.players.size,
    reconnects: MUX_HUB.reconnects, backoff: MUX_HUB.backoff,
  };
}

// MuxPlayer — pooled player over the shared WebSocket. Mirrors the LivePlayer
// surface the live page reads (state, bytes, height, stats(), start(), stop()).
export class MuxPlayer {
  constructor(video, { lens, codec = "h264", height = 720, lease = "", onState = () => {}, onAdapt = () => {} }) {
    this.video = video;
    this.lens = lens;
    this.codec = "h264";
    this.adaptive = false;
    this.lease = lease;
    this.onState = onState;
    this.onAdapt = onAdapt;
    this.state = "connecting";
    this.bytes = 0;
    this.frames = 0;
    this.chunks = 0;
    this.audio = false;
    this.lane = "";
    this.index = -1;
    this.started = false;
    this.stopped = false;
    this.ms = null;
    this.sb = null;
    this.url = "";
    this.queue = [];
    this.appending = false;
    this.buf = new Uint8Array(0);
    this.mime = AVC_MIME;
    this.lastProgress = 0;
    this._height = height || 720;
    this.watchdogTimer = null;
    this.reopenTimer = null;
    this.recoverAttempt = 0;
    this.vfcDone = false;
  }

  get height() {
    return (this.video && this.video.videoHeight) || this._height;
  }

  start() {
    if (this.started) return;
    this.started = true;
    this.stopped = false;
    this.lastProgress = Date.now();
    this._openMedia();
    const v = this.video;
    if (v.requestVideoFrameCallback && !this.vfcDone) {
      this.vfcDone = true;
      const cb = () => {
        if (this.stopped) return;
        this.frames++;
        this.lastProgress = Date.now();
        v.requestVideoFrameCallback(cb);
      };
      v.requestVideoFrameCallback(cb);
    }
    this.setState("connecting");
    hubAdd(this);
    this.watchdogTimer = setInterval(() => this.watchdog(), 4000);
  }

  _openMedia() {
    const v = this.video;
    v.muted = true;
    v.defaultMuted = true;
    v.playsInline = true;
    v.setAttribute("playsinline", "");
    v.autoplay = true;
    v.preload = "none";
    const ms = new MediaSource();
    this.ms = ms;
    this.sb = null;
    this.queue = [];
    this.buf = new Uint8Array(0);
    this.appending = false;
    this.url = URL.createObjectURL(ms);
    v.src = this.url;
    ms.addEventListener("sourceopen", () => { this.openSB(); }, { once: true });
    v.play().catch(() => {});
  }

  _closeMedia() {
    try { this.ms && this.ms.readyState === "open" && this.ms.endOfStream(); } catch (_) {}
    try { this.video.pause(); } catch (_) {}
    try { this.video.removeAttribute("src"); this.video.load(); } catch (_) {}
    if (this.url) { try { URL.revokeObjectURL(this.url); } catch (_) {} }
    this.url = "";
    this.ms = null;
    this.sb = null;
    this.queue = [];
    this.buf = new Uint8Array(0);
    this.appending = false;
  }

  openSB() {
    if (this.stopped || this.sb || !this.ms || this.ms.readyState !== "open") return;
    const mime = this.audio && MediaSource.isTypeSupported(AVC_AAC_MIME) ? AVC_AAC_MIME : AVC_MIME;
    this.mime = mime;
    try {
      this.sb = this.ms.addSourceBuffer(mime);
    } catch (_) {
      this._recover("sourcebuffer");
      return;
    }
    this.sb.mode = "segments";
    this.sb.addEventListener("updateend", () => { this.appending = false; this.drain(); this.trim(); });
    this.sb.addEventListener("error", () => this._recover("sb-error"));
    this.drain();
  }

  setAudio(has) {
    this.audio = !!has;
    if (this.sb) {
      const want = this.audio && MediaSource.isTypeSupported(AVC_AAC_MIME) ? AVC_AAC_MIME : AVC_MIME;
      if (want !== this.mime) {
        this.mime = want;
        try { this.sb.changeType(want); } catch (_) {}
      }
    }
  }

  push(chunk) {
    if (this.stopped) return;
    // Bytes really arrived: this attempt succeeded, so the next stall starts
    // its backoff from 500 ms again (Round 73, KJ-R73-004).
    this.recoverAttempt = 0;
    this.bytes += chunk.byteLength;
    this.chunks++;
    this.lastProgress = Date.now();
    const merged = new Uint8Array(this.buf.length + chunk.length);
    merged.set(this.buf, 0);
    merged.set(chunk, this.buf.length);
    const marks = [];
    for (let i = 4; i + 4 <= merged.length; i++) {
      if (merged[i] === 0x6d && merged[i + 1] === 0x6f && merged[i + 2] === 0x6f && merged[i + 3] === 0x66) {
        marks.push(i - 4);
      }
    }
    if (marks.length < 2) {
      this.buf = merged;
      return;
    }
    let from = 0;
    for (let k = 1; k < marks.length; k++) {
      const to = marks[k];
      if (to > from) this.queue.push(merged.slice(from, to));
      from = to;
    }
    this.buf = merged.slice(from);
    if (!this.sb) this.openSB();
    this.drain();
  }

  drain() {
    if (this.appending || !this.sb || this.stopped) return;
    if (!this.ms || this.ms.readyState !== "open") return;
    const next = this.queue.shift();
    if (!next) return;
    try {
      this.appending = true;
      this.sb.appendBuffer(next);
    } catch (e) {
      this.appending = false;
      if (e && e.name === "QuotaExceededError") {
        this.queue.unshift(next);
        this.trim(true);
      } else {
        this._recover("append");
      }
    }
  }

  trim(force = false) {
    const sb = this.sb;
    if (!sb || sb.updating) return;
    const b = this.video.buffered;
    if (!b.length) return;
    const start = b.start(0);
    const end = b.end(b.length - 1);
    if (end - this.video.currentTime > 20) this.video.currentTime = end - 1.2;
    if (force || end - start > 45) {
      const cut = Math.max(start, this.video.currentTime - 15);
      if (cut > start + 1) { try { sb.remove(start, cut); } catch (_) {} }
    }
  }

  setState(state) {
    if (state === this.state) return;
    this.state = state;
    try { this.onState(state, this); } catch (_) {}
  }

  onHubReady() { /* hub sends sub for every registered player */ }
  onSubscribed() {
    this.lastProgress = Date.now();
    this.setState("live");
  }
  onServerState(s) {
    // Round 73 (KJ-R73-004): the server dropped this subscription ("slow" =
    // this lens's queue overflowed). Resubscribe right away instead of waiting
    // for the 12 s stall watchdog. "closed" is only ever the ack of an unsub we
    // sent ourselves (handlers_live_ws.go dropSub), so it must NOT recover:
    // hubResubscribe sends unsub+sub, and reacting to its own ack would loop.
    if (s === "slow") this._recover("slow");
  }
  onHubDown() {
    this.setState("reconnecting");
  }
  onEnded() {
    this.setState("reconnecting");
    this._recover("ended");
  }

  _recover(reason) {
    if (this.stopped) return;
    this.setState("reconnecting");
    this._closeMedia();
    if (this.reopenTimer) return;
    // Exponential backoff 500 → 8000 ms with a small jitter, so a burst of
    // stalls does not turn into a 500 ms resubscribe storm and lenses dropped
    // by the same event do not retry in lockstep. Reset when bytes arrive.
    const attempt = this.recoverAttempt || 0;
    this.recoverAttempt = attempt + 1;
    MUX_HUB.reconnects++;
    const base = Math.min(8000, 500 * Math.pow(2, attempt));
    const jitter = Math.floor(Math.random() * Math.min(250, Math.max(1, Math.floor(base / 4))));
    this.reopenTimer = setTimeout(() => {
      this.reopenTimer = null;
      if (this.stopped) return;
      this._openMedia();
      hubResubscribe(this);
    }, base + jitter);
  }

  watchdog() {
    if (this.stopped) return;
    const limit = this.bytes > 0 ? 12000 : 45000;
    if (Date.now() - this.lastProgress > limit) {
      this._recover("stall");
    }
  }

  stats() {
    const v = this.video;
    return {
      bytes: this.bytes, fps: 0, width: v.videoWidth, height: this.height,
      ladder: 0, state: this.state, frames: this.frames, chunks: this.chunks,
    };
  }

  stop() {
    if (this.stopped) return;
    this.stopped = true;
    if (this.watchdogTimer) { clearInterval(this.watchdogTimer); this.watchdogTimer = null; }
    if (this.reopenTimer) { clearTimeout(this.reopenTimer); this.reopenTimer = null; }
    hubRemove(this);
    this._closeMedia();
  }
}
