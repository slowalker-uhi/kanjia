// streams.js — live streams that outlive the view that opened them.
//
// The live wall used to own its players: leaving #/live disposed the view, and
// dispose stopped every <video>. Coming back re-negotiated four streams from
// scratch, which is why the picture went black for a few seconds every time the
// operator looked at another page.
//
// A MediaSource belongs to a <video> element, not to a route. So the element and
// its player live here, at module scope, and a tile merely borrows the element
// with attach(). Leaving the page moves the element into an off-screen keeper
// (still playing, still buffering); coming back moves it into the new tile. Same
// element, same MediaSource, same connection.

import { LivePlayer } from "./player.js";
import { MuxPlayer, muxSupported } from "./livews.js";
import { api } from "./api.js";

// The lease is the tab's stated intent to keep watching (KJ-UI-R23-001). The
// server cancels a lease's streams when it has not been renewed for 45 s, so a
// frozen tab, a killed renderer or a laptop that slept cannot hold four encoders
// open behind a socket that still accepts bytes. Renewal is one small request
// every ten seconds for the whole tab, not one per stream: the page only has six
// connections and the media already uses up to four of them.
const LEASE_RENEW_MS = 10000;

const keeper = document.createElement("div");
keeper.id = "streamKeeper";
keeper.setAttribute("aria-hidden", "true");
keeper.style.cssText = "position:fixed;left:-9999px;top:0;width:1px;height:1px;overflow:hidden;pointer-events:none";
document.body.appendChild(keeper);

function keyOf(opts) {
  // adaptive and fixed at the same height are different streams: the pooled
  // player owns the rung, so they must not share an entry.
  return `${opts.lens}|${opts.codec || "h264"}|${opts.height || 720}|${opts.adaptive ? "auto" : "fixed"}`;
}

class Pool {
  constructor() {
    this.entries = new Map();
    this.listeners = new Set();
    this.pill = null;
    // One lease per tab. It is created lazily on the first stream and released
    // when the last one stops.
    this.leaseId = "L" + Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
    this.leaseTimer = 0;
    // A tab that is closed (or navigated away) must not leave four ffmpeg
    // encoders running on the box until the socket times out.
    window.addEventListener("pagehide", () => this.stopAll());
    // The router announces every completed navigation. Without this, leaving the
    // live page would hide the pill: the release happens before body.dataset.view
    // flips, so the only sync that saw the old value kept it hidden.
    document.addEventListener("kanjia:route", () => this.syncPill());
  }

  onChange(fn) {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  emit() {
    for (const fn of this.listeners) {
      try { fn(this); } catch (e) { console.error(e); }
    }
    this.syncPill();
  }

  get size() { return this.entries.size; }

  // startLease begins renewing the tab's viewing lease; renewLease is the tick.
  // A failed renewal is not fatal: the next one is ten seconds away and the
  // server's TTL is 45 s, so one lost request cannot kill a healthy wall.
  startLease() {
    if (this.leaseTimer) return;
    const tick = () => {
      api("/api/live/lease", { method: "POST", body: { id: this.leaseId }, timeout: 8000 })
        .catch(() => {});
    };
    tick();
    this.leaseTimer = setInterval(tick, LEASE_RENEW_MS);
  }

  // endLease tells the server to end every stream of this tab now. It is used
  // when the operator really leaves the wall (route change, stop, logout), not
  // when the tab merely goes to the background.
  endLease() {
    if (this.leaseTimer) { clearInterval(this.leaseTimer); this.leaseTimer = 0; }
    api("/api/live/lease", { method: "DELETE", body: { id: this.leaseId }, timeout: 8000 })
      .catch(() => {});
    // A fresh id for the next visit: an old release must never cancel a new wall.
    this.leaseId = "L" + Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
  }

  list() { return [...this.entries.values()]; }

  // acquire returns the entry for this lens/quality, starting a stream the first
  // time. holders counts attached tiles; it is not a lifetime count.
  acquire(opts) {
    const key = keyOf(opts);
    let e = this.entries.get(key);
    if (e) {
      // Coming back inside the grace window cancels the deadline: the picture
      // does not reconnect and no second session is opened.
      if (e.parkTimer) { clearTimeout(e.parkTimer); e.parkTimer = null; }
      e.parkUntil = 0;
      e.holders++;
      this.emit();
      return e;
    }
    const video = document.createElement("video");
    video.muted = true;
    video.defaultMuted = true;
    video.playsInline = true;
    video.setAttribute("playsinline", "");
    video.autoplay = true;
    video.preload = "none";
    video.dataset.streamId = key;

    const host = document.createElement("div");
    host.appendChild(video);
    keeper.appendChild(host);

    const entry = {
      key, video, host, opts, holders: 0, state: "connecting",
      handlers: new Set(),
      player: null,
      startedAt: Date.now(),
    };
    // Round 44: the H.264 live stream travels over the tab's single multiplexed
    // WebSocket (livews.js MuxHub), so the live wall can show up to 16 lenses
    // without spending one HTTP/1.1 connection each (KJ-UI-R19-002). HEVC and
    // browsers without MSE stay on the per-stream HTTP LivePlayer.
    const useMux = (opts.codec || "h264") === "h264" && muxSupported();
    const Player = useMux ? MuxPlayer : LivePlayer;
    entry.transport = useMux ? "ws" : "http";
    entry.player = new Player(video, {
      lens: opts.lens,
      codec: opts.codec || "h264",
      height: opts.height || 720,
      adaptive: !!opts.adaptive,
      lease: this.leaseId,
      onAdapt: (h) => {
        entry.adapted = h;
        // tiles repaint their badge from entry.player.height, so a rung change
        // has to reach them the same way a state change does
        for (const fn of entry.handlers) {
          try { fn(entry.state, entry); } catch (err) { console.error(err); }
        }
        this.emit();
      },
      onState: (state) => {
        entry.state = state;
        for (const fn of entry.handlers) {
          try { fn(state, entry); } catch (err) { console.error(err); }
        }
        this.emit();
      },
    });
    this.entries.set(key, entry);
    this.startLease();
    entry.player.start();
    entry.holders++;
    this.emit();
    return entry;
  }

  // attach moves the live element into a tile. The MediaSource travels with it,
  // so playback continues without a reconnect.
  attach(entry, node, onState) {
    if (!entry || !node) return false;
    // Insert as the first child: the overlays are absolutely positioned and rely
    // on paint order, so a video appended last would cover the buttons.
    if (entry.video.parentElement !== node) node.insertBefore(entry.video, node.firstChild);
    if (onState) {
      entry.handlers.add(onState);
      onState(entry.state, entry);
    }
    return true;
  }

  detach(entry, onState) {
    if (!entry) return;
    if (onState) entry.handlers.delete(onState);
    if (entry.video.parentElement && entry.video.parentElement !== keeper) {
      entry.host.appendChild(entry.video);
    }
  }

  // park is what a view calls when it goes away and the operator may come back.
  // The stream stays alive for at most graceMs and is then stopped: a tab that is
  // closed, frozen or simply on another page must not leave encoders running for
  // ever (KJ-UI-R22-001). A second park does not extend the first deadline, so
  // hopping between pages cannot keep four streams alive indefinitely; acquire()
  // cancels the deadline when the operator really comes back.
  park(graceMs = 30000) {
    const now = Date.now();
    for (const [key, e] of this.entries) {
      if (e.parkUntil && e.parkUntil > now) continue;
      if (e.parkTimer) { clearTimeout(e.parkTimer); e.parkTimer = null; }
      e.parkUntil = now + graceMs;
      e.parkTimer = setTimeout(() => this.stopOne(key), graceMs);
    }
    this.emit();
  }

  // parkLeft is the longest deadline left across the parked entries, so the pill
  // can say "releases in N s" without owning a timer of its own.
  parkLeft() {
    const now = Date.now();
    let left = 0;
    for (const e of this.entries.values()) {
      if (e.parkUntil && e.parkUntil > now) left = Math.max(left, e.parkUntil - now);
    }
    return left;
  }

  // release is what a view calls when it goes away: the tile is gone, the stream
  // is not.
  release(entry, onState) {
    if (!entry) return;
    this.detach(entry, onState);
    entry.holders = Math.max(0, entry.holders - 1);
    this.emit();
  }

  stopOne(key) {
    const e = this.entries.get(key);
    if (!e) return;
    if (e.parkTimer) { clearTimeout(e.parkTimer); e.parkTimer = null; }
    this.entries.delete(key);
    try { e.player.stop(); } catch (_) {}
    try { e.video.removeAttribute("src"); e.video.load(); } catch (_) {}
    e.host.remove();
    if (this.entries.size === 0) this.endLease();
    this.emit();
  }

  stopAll() {
    // stopOne ends the lease with the last stream, so an empty wall needs no
    // extra release.
    for (const key of [...this.entries.keys()]) this.stopOne(key);
  }

  // syncPill shows a small "still playing in the background" control whenever a
  // stream is alive but the live page is not on screen. Without it, four streams
  // could keep encoding with no visible way to stop them.
  //
  // It lives in the top status area, not in a fixed bar over the page: a fixed
  // bar covered the player controls, the event list and the camera cards, and
  // padding the page cannot fix an element that is positioned against the
  // viewport (KJ-UI-R14-003). The header is on every route and is never under
  // the page content, so nothing can be covered.
  syncPill() {
    const onLive = document.body.dataset.view === "/live";
    const show = this.entries.size > 0 && !onLive;
    if (!show) {
      if (this.pill) this.pill.classList.add("hide");
      if (this.pillTimer) { clearInterval(this.pillTimer); this.pillTimer = null; }
      return;
    }
    if (!this.pill) {
      const el = document.createElement("div");
      el.id = "streamPill";
      el.className = "stream-pill";
      el.innerHTML = `<span class="dot"></span><span data-role="text"></span>
        <button class="btn sm ghost" type="button" data-role="stop">停止</button>`;
      el.querySelector('[data-role="stop"]').onclick = () => this.stopAll();
      const host = document.getElementById("pillHost");
      (host || document.querySelector(".top-right") || document.body).appendChild(el);
      this.pill = el;
    }
    this.pill.classList.remove("hide");
    const paint = () => {
      const left = this.parkLeft();
      const secs = Math.ceil(left / 1000);
      // The pill is a status line now, not a chore: nothing here has to be
      // clicked. It says how long the background picture has left so the
      // operator is never surprised when it stops (KJ-UI-R22-001).
      this.pill.querySelector('[data-role="text"]').textContent =
        left > 0 ? `后台 ${this.entries.size} 路 · ${secs} 秒后释放` : `后台 ${this.entries.size} 路播放中`;
    };
    paint();
    if (!this.pillTimer) this.pillTimer = setInterval(paint, 1000);
  }
}

export const pool = new Pool();
