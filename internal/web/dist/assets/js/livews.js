// livews.js — one WebSocket carries every lens of a live wall (Round 29 prototype).
//
// The HTTP live path keeps one connection per lens; six lenses fill the
// browser's six-connection budget for the origin and the page's own API/SSE
// requests starve (KJ-UI-R19-002). This module opens ONE WebSocket to
// /api/live/ws, authenticates with the session token as the first message, and
// subscribes each lens by index. Every lens gets its own <video> + MediaSource
// and its own fMP4 byte buffer; the frames arrive tagged with the index:
//   [1 byte version=1][1 byte flags][2 bytes BE index] + fMP4 bytes.
//
// It is a lab/experimental transport: the default HTTP path is untouched.

const AVC_MIME = 'video/mp4; codecs="avc1.640028"';
const AVC_AAC_MIME = 'video/mp4; codecs="avc1.640028,mp4a.40.2"';

function wsURL() {
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  return `${proto}//${location.host}/api/live/ws`;
}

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
