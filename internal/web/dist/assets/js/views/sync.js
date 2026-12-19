// views/sync.js — multi-camera synchronous playback (Round 48 workbench).
//
// Part of the "回放工作台" with #/playback: the same page head (mode + density),
// the same date strip and the same control bar. The wall is driven by
// PlaybackCoordinator (coordinator.js): one master clock per wall, a generation
// per jump, explicit pane states, and "wait for loadedmetadata before setting
// currentTime". Pane elements are created once and moved between layouts, so a
// layout/density/focus change never reopens a media connection.

import { api, mediaURL } from "../api.js";
import { S, lensList } from "../store.js";
import { esc, fmtHM, fmtHMS, fmtT, fmtDate, fmtDur, dayStart, dayKey, pad } from "../util.js";
import { toast, icon, modal } from "../ui.js";
import { PlaybackCoordinator, PANE, isReadyState } from "../coordinator.js";
import { navigate } from "../router.js";
import { densitySegHTML, bindDensitySeg, loadDensity, saveDensity } from "../workbench.js";

const LAYOUTS = [1, 2, 4, 6];
const SPEEDS = [0.5, 1, 2, 4, 8];
const MEDIA_WAIT_MS = 12000;
const TRANSCODE_WAIT_MS = 40000;

const STATE_TEXT = {
  [PANE.IDLE]: "未加载",
  [PANE.LOADING]: "加载中…",
  [PANE.READY]: "已加载",
  [PANE.PLAYING]: "播放中",
  [PANE.PAUSED]: "已暂停",
  [PANE.GAP]: "该时刻没有此镜头录像",
  [PANE.NO_RECORDING]: "该镜头当天没有录像",
  [PANE.ERROR]: "读取失败",
};

export async function render(root, query = {}) {
  const lenses = lensList();
  if (!lenses.length) {
    root.innerHTML = `<div class="empty">还没有可以同步回放的镜头。</div>`;
    return;
  }
  const normDay = (s) => {
    const m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(String(s ?? "").trim());
    return m ? `${m[1]}-${pad(m[2])}-${pad(m[3])}` : "";
  };
  let day = normDay(query.day) || dayKey(Date.now());
  let sel = new Set();
  try {
    const raw = JSON.parse(localStorage.getItem("kanjia_sync_sel") || "[]");
    for (const id of raw) if (lenses.some((l) => l.id === id)) sel.add(id);
  } catch {}
  if (!sel.size) for (const l of lenses.slice(0, 4)) sel.add(l.id);
  let layout = Number(localStorage.getItem("kanjia_sync_layout")) || Math.min(LAYOUTS[LAYOUTS.length - 1], Math.max(2, sel.size));
  if (!LAYOUTS.includes(layout)) layout = 2;
  let density = loadDensity();
  let mode = density === "focus" ? "focus" : "grid";
  let speed = 1;
  let playing = false;
  let clock = 0;
  let raf = 0;
  let lastTick = 0;
  let disposed = false;
  let focusLens = "";

  let from = dayStart(day);
  let to = startNextDay(from);
  function startNextDay(ms) {
    const d = new Date(ms);
    return new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1, 0, 0, 0, 0).getTime();
  }

  const coord = new PlaybackCoordinator({ lenses: [...sel], from, to });
  const panes = new Map(); // lens -> {el, video, state, guard timer, gen, loadedGen}

  root.innerHTML = `
    <div class="page-head">
      <div><h2>回放工作台</h2><p class="sub pb-sub">同一时间点对照多路画面：点时间轴或某一行，所有镜头一起跳到那一秒。</p></div>
      <div class="page-actions">
        <div class="seg" id="syMode" role="group" aria-label="回放模式">
          <button data-mode="single" aria-pressed="false">单镜头</button>
          <button data-mode="multi" class="on" aria-pressed="true">多镜头</button>
        </div>
        <div class="seg" id="syDensity" role="group" aria-label="布局密度">
          ${densitySegHTML()}
        </div>
        <span class="badge" id="syHeadDay">${esc(day)}</span>
        <button class="btn sm subtle" id="syToday">${icon("refresh")}回到今天</button>
      </div>
    </div>
    <div class="card pb-bar">
      <div class="row tight wrap" id="syBar">
        <button class="btn sm" id="syPlay">${icon("play")}同步播放</button>
        <button class="btn sm icon" id="syBack" title="后退 10 秒" aria-label="后退 10 秒">${icon("stepback")}</button>
        <button class="btn sm icon" id="syFwd" title="前进 10 秒" aria-label="前进 10 秒">${icon("stepfwd")}</button>
        <span class="time mono" id="syClock">--:--:--</span>
        <select id="sySpeed" title="速度">${SPEEDS.map((s) => `<option value="${s}" ${s === speed ? "selected" : ""}>${s}×</option>`).join("")}</select>
        <span class="grow"></span>
        <select id="syLayout" title="布局">${LAYOUTS.map((n) => `<option value="${n}" ${n === layout ? "selected" : ""}>${n} 画面</option>`).join("")}</select>
        <button class="btn sm subtle" id="syLenses">选择镜头</button>
        <button class="btn sm subtle" id="syMoreBtn" aria-expanded="false" aria-controls="syMorePanel" title="更多操作">更多</button>
        <span class="pctl-more" id="syMorePanel">
          <button class="btn sm" id="syNext" title="下一个事件">下一个事件</button>
          <input type="time" id="syTime" step="1" title="跳到指定时间">
        </span>
      </div>
      <div class="row tight pb-days-row">
        <div class="daystrip" id="syDays"></div>
        <input type="date" id="syDate" value="${esc(day)}" title="日期">
        <button class="btn sm icon" id="syPrev" title="前一天" aria-label="前一天">${icon("prev")}</button>
        <button class="btn sm icon" id="syNextDay" title="后一天" aria-label="后一天">${icon("next")}</button>
      </div>
      <div class="chips" id="sySelRow" style="margin-top:8px"></div>
    </div>
    <div class="card" id="syGridCard">
      <div class="sw-all" id="syAll"></div>
      <div class="sw-focus hide" id="syFocus"></div>
      <div class="sw-strip" id="syStrip" aria-label="其它镜头"></div>
    </div>
    <div class="card sync-tl" id="syTlCard">
      <div class="row tight"><b>当天时间轴</b><span class="faint fs-12">每行一个镜头；点击任意位置把整面墙跳到那一秒</span></div>
      <canvas id="syCanvas" class="tl-canvas"></canvas>
    </div>`;

  root.dataset.density = density;
  const $ = (id) => root.querySelector("#" + id);
  let canvas = $("syCanvas");
  let ctx2d = canvas.getContext("2d");

  function paintDensitySeg() {
    const seg = $("syDensity");
    if (!seg) return;
    seg.querySelectorAll("button[data-density]").forEach((b) => {
      const on = b.dataset.density === density;
      b.classList.toggle("on", on);
      b.setAttribute("aria-pressed", on ? "true" : "false");
    });
  }
  bindDensitySeg($("syDensity"), (v) => {
    density = v;
    root.dataset.density = v;
    mode = v === "focus" ? "focus" : "grid";
    if (mode === "focus" && !focusLens) focusLens = (activeLenses()[0] || {}).id || "";
    renderPanes();
    paintTimeline();
  });

  function saveSel() { try { localStorage.setItem("kanjia_sync_sel", JSON.stringify([...sel])); } catch {} }
  function activeLenses() { return lenses.filter((l) => sel.has(l.id)); }

  function renderChips() {
    $("sySelRow").innerHTML = activeLenses().map((l) =>
      `<span class="chip"><b>${esc(l.name)}</b> ${mode === "focus" && focusLens === l.id ? "· 主画面" : ""}</span>`).join("") +
      `<span class="faint fs-12">已选 ${sel.size} 路；最多同时 6 路</span>`;
  }

  // ---------------- pane DOM ----------------
  function paneHTML(l) {
    return `<figure class="sync-pane" data-lens="${esc(l.id)}">
      <div class="sw-stage">
        <video muted playsinline preload="none"></video>
        <div class="sw-off hide"><span class="sw-off-text"></span>
          <div class="row tight" style="justify-content:center;margin-top:6px">
            <button class="btn sm sw-retry hide">重试此镜头</button>
            <button class="btn sm sw-nextseg hide">跳到下一段</button>
            <button class="btn sm subtle sw-diag">查看诊断</button>
          </div>
        </div>
        <span class="sw-state badge" data-role="state"></span>
      </div>
      <figcaption>
        <b>${esc(l.name)}</b>
        <span class="sw-clock mono faint fs-12" data-role="clock"></span>
        <span class="grow"></span>
        <span class="faint fs-12" data-role="cap"></span>
        <button class="btn sm ghost sw-mute" title="静音/有声">静音</button>
        <button class="btn sm ghost sw-zoom" title="放大此镜头">放大</button>
      </figcaption>
    </figure>`;
  }

  function bindPane(l, figure) {
    const video = figure.querySelector("video");
    const p = { el: figure, video, requestGen: 0, guard: 0, loadedGen: -1, srcKey: "", state: PANE.IDLE };
    panes.set(l.id, p);
    const stateEl = figure.querySelector('[data-role="state"]');
    const off = figure.querySelector(".sw-off");
    const offText = figure.querySelector(".sw-off-text");
    const retry = figure.querySelector(".sw-retry");
    const nextseg = figure.querySelector(".sw-nextseg");
    const cap = figure.querySelector('[data-role="cap"]');
    const clockEl = figure.querySelector('[data-role="clock"]');

    function setState(state, text) {
      p.state = state;
      const ps = coord.panes.get(l.id);
      if (ps) ps.state = state;
      stateEl.textContent = text || STATE_TEXT[state] || state;
      figure.dataset.state = state;
      const live = state === PANE.PLAYING || state === PANE.READY || state === PANE.PAUSED;
      const blocked = state === PANE.GAP || state === PANE.NO_RECORDING || state === PANE.ERROR;
      // A loading / idle / gap / error pane shows its state card instead of an
      // empty black video box.
      off.classList.toggle("hide", live);
      if (!live) {
        offText.textContent = text || STATE_TEXT[state] || state;
        retry.classList.toggle("hide", state !== PANE.ERROR);
        const g = coord.gapAround(l.id, clock);
        nextseg.classList.toggle("hide", !(state === PANE.GAP || state === PANE.ERROR) || !g.next);
        nextseg.onclick = g.next ? () => jumpTo(g.next.start_ms) : null;
        delete figure.dataset.frame;
      }
      retry.onclick = () => { if (p.current) p.current(); };
    }
    p.setState = setState;
    p.setCaption = (t) => { cap.textContent = t || ""; };
    p.setClock = (ms) => {
      if (!clockEl) return;
      clockEl.textContent = ms ? (dayKey(ms) === day ? fmtHMS(ms) : fmtT(ms)) : "";
    };
    p.diag = () => {
      const ps = coord.panes.get(l.id) || {};
      toast(`${l.name}：状态 ${p.state}，原因 ${ps.error || ps.reason || "-"}，分段 ${ps.segId || "-"}，媒体时钟 ${ps.baseMS ? fmtT(ps.baseMS) : "-"}`, "", 4000);
    };
    figure.querySelector(".sw-diag").onclick = p.diag;

    // Media events: every state change is tied to the request generation that
    // opened the current src, so stale events from a retired request are ignored.
    video.addEventListener("loadedmetadata", () => {
      const req = p.pending;
      if (!req) return;
      video.playbackRate = speed;
      if (req.seekSec > 0.05) {
        try { video.currentTime = req.seekSec; } catch {}
      }
      const ps = coord.panes.get(l.id);
      if (ps) ps.baseMS = req.baseMS;
    });
    video.addEventListener("loadeddata", () => {
      const req = p.pending;
      if (!req) return;
      clearTimeout(p.guard);
      p.loadedGen = req.gen;
      if (video.videoWidth) figure.dataset.frame = "1";
      coord.markLoaded(l.id, req.gen, !video.paused && playing);
      p.setState(playing ? PANE.PLAYING : PANE.READY, playing ? "播放中" : "已加载");
      p.setCaption(`${fmtHM(req.seg.start_ms)}–${fmtHM(req.seg.end_ms)}`);
    });
    video.addEventListener("playing", () => {
      const req = p.pending;
      if (!req) return;
      if (coord.markPlaying(l.id, req.gen)) p.setState(PANE.PLAYING, "播放中");
    });
    video.addEventListener("pause", () => {
      const ps = coord.panes.get(l.id);
      if (ps && ps.gen) coord.markPaused(l.id, ps.gen);
      if (p.state === PANE.PLAYING) p.setState(playing ? PANE.LOADING : PANE.PAUSED, playing ? "加载中…" : "已暂停");
    });
    video.addEventListener("error", () => {
      const req = p.pending;
      if (!req) return;
      clearTimeout(p.guard);
      p.pending = null;
      coord.markError(l.id, req.gen, "media_error");
      p.setState(PANE.ERROR, "读取失败");
    });
    video.addEventListener("stalled", () => {
      const req = p.pending;
      if (req && p.state === PANE.LOADING) p.setState(PANE.LOADING, "缓冲较慢，仍在等待…");
    });
    video.addEventListener("waiting", () => {
      if (p.state === PANE.PLAYING) p.setState(PANE.LOADING, "缓冲中…");
    });
    figure.querySelector(".sw-mute").onclick = (e) => {
      video.muted = !video.muted;
      e.currentTarget.textContent = video.muted ? "静音" : "有声";
    };
    figure.querySelector(".sw-zoom").onclick = () => setFocus(l.id);
    // Clicking a pane enters focus mode on that lens; the figures are moved, not
    // rebuilt, so the media element keeps playing without a new request.
    figure.addEventListener("click", (e) => {
      if (e.target.closest("button")) return;
      if (mode !== "focus" || focusLens !== l.id) setFocus(l.id);
    });
  }

  function setFocus(lensID) {
    if (!lensID) return;
    focusLens = lensID;
    density = "focus";
    saveDensity(density);
    root.dataset.density = density;
    paintDensitySeg();
    mode = "focus";
    renderPanes();
  }

  // Move the existing pane elements into the active layout. Nothing here sets
  // video.src, so switching layout/density/focus keeps every connection and
  // playback position.
  function renderPanes() {
    const list = activeLenses();
    if (focusLens && !sel.has(focusLens)) focusLens = "";
    if (mode === "focus" && !focusLens && list.length) focusLens = list[0].id;
    const all = $("syAll"), focus = $("syFocus"), strip = $("syStrip");
    // Drop panes for lenses no longer selected.
    for (const [id, p] of [...panes]) {
      if (sel.has(id)) continue;
      clearGuard(p);
      try { p.video.pause(); p.video.removeAttribute("src"); p.video.load(); } catch {}
      p.el.remove();
      panes.delete(id);
    }
    // Create figures for newly selected lenses once; existing figures are reused.
    for (const l of list) {
      if (panes.has(l.id)) continue;
      const holder = document.createElement("div");
      holder.innerHTML = paneHTML(l);
      const fig = holder.firstElementChild;
      bindPane(l, fig);
      // First paint before any media request lands: show the loading card.
      panes.get(l.id).setState(PANE.LOADING, "加载中…");
    }
    all.classList.toggle("hide", mode === "focus");
    focus.classList.toggle("hide", mode !== "focus");
    strip.classList.toggle("hide", mode !== "focus");
    if (mode === "grid") {
      all.className = `sw-all sw-n${layout}`;
      for (const l of list) all.appendChild(panes.get(l.id).el);
      focus.innerHTML = "";
      strip.innerHTML = "";
    } else {
      const main = list.find((l) => l.id === focusLens) || list[0];
      all.className = "sw-all hide";
      if (main) {
        focus.appendChild(panes.get(main.id).el);
        for (const l of list) if (l.id !== main.id) all.appendChild(panes.get(l.id).el);
      }
      strip.innerHTML = list.filter((l) => l.id !== (main && main.id)).map((l) =>
        `<button class="sw-strip-btn ${l.id === focusLens ? "on" : ""}" data-lens="${esc(l.id)}">${esc(l.name)}</button>`).join("");
      strip.querySelectorAll(".sw-strip-btn").forEach((b) => {
        b.onclick = () => { focusLens = b.dataset.lens; renderPanes(); };
      });
    }
    renderChips();
    paintClock();
  }

  function setMode(m) {
    mode = m === "focus" ? "focus" : "grid";
    if (mode === "focus") {
      density = "focus";
      if (!focusLens) {
        const list = activeLenses();
        focusLens = list[0] ? list[0].id : "";
      }
    } else if (density === "focus") {
      density = "screen";
    }
    saveDensity(density);
    root.dataset.density = density;
    paintDensitySeg();
    localStorage.setItem("kanjia_sync_mode", mode);
  }

  // ---------------- media plumbing ----------------
  function segURL(lens, seg, offsetSec, scoped) {
    const base = mediaURL("/media/" + seg.id);
    if (seg.codec === "h264") return base;
    const h = scoped || 720;
    return base + "&codec=h264&h=" + h + "&from=" + Math.max(0, offsetSec).toFixed(2);
  }

  function clearGuard(p) { if (p.guard) { clearTimeout(p.guard); p.guard = 0; } }

  function applyAction(a) {
    const l = lenses.find((x) => x.id === a.lens) || { id: a.lens, name: a.lens };
    const p = panes.get(a.lens);
    if (!p) return;
    const ps = coord.panes.get(a.lens);
    if (!coord.apply(a)) return;
    if (a.kind === "none") {
      clearGuard(p);
      p.pending = null;
      p.video.pause();
      try { p.video.removeAttribute("src"); p.video.load(); } catch {}
      p.srcKey = "";
      p.setCaption("");
      if (a.state === PANE.GAP) {
        const g = fmtDur(a.gapMS || 0);
        p.setState(PANE.GAP, `该时刻没有此镜头录像（空档约 ${g}）`);
      } else {
        p.setState(PANE.NO_RECORDING, filterReason(a.reason));
      }
      return;
    }
    const seg = a.segment;
    const offsetMS = a.mediaMS;
    const offsetSec = offsetMS / 1000;
    const transcoded = seg.codec !== "h264";
    const url = transcoded ? segURL(a.lens, seg, offsetSec) : segURL(a.lens, seg, 0);
    const seekSec = transcoded ? 0 : offsetSec;
    const baseMS = transcoded ? seg.start_ms + offsetMS : seg.start_ms;
    const key = `${url}|${Math.floor(offsetSec)}`;
    if (a.kind === "seek" && p.srcKey && p.video.getAttribute("src")) {
      // Same segment already loaded: only move the playhead, never reopen src.
      if (ps) ps.baseMS = baseMS;
      p.setState(playing ? PANE.PLAYING : PANE.PAUSED, playing ? "播放中" : "已暂停");
      if (transcoded) {
        // A rebased transcode stream cannot seek to the new offset; reload it
        // at the new from= instead of double-seeking.
        openMedia(p, l, a, url, seg, 0, baseMS, transcoded, key);
      } else {
        try { p.video.currentTime = offsetSec; } catch { openMedia(p, l, a, url, seg, offsetSec, baseMS, false, key); }
        if (playing) p.video.play().catch(() => {});
      }
      return;
    }
    openMedia(p, l, a, url, seg, seekSec, baseMS, transcoded, key);
  }

  function filterReason(reason) {
    if (reason === "policy_idle") return "该时刻没有保存录像：按智能录像规则未触发（策略结果）";
    if (reason === "schedule") return "该时刻处于录像计划之外，没有保存录像";
    return "该镜头当天没有录像";
  }

  function openMedia(p, l, a, url, seg, seekSec, baseMS, transcoded, key) {
    if (key === p.srcKey && p.pending && p.video.getAttribute("src") === url) {
      // Exact same request already in flight.
      return;
    }
    clearGuard(p);
    const req = { gen: a.gen, seg, baseMS, seekSec, lens: l.id };
    p.pending = req;
    p.srcKey = key;
    p.setState(PANE.LOADING, transcoded ? "转码加载中…" : "加载中…");
    p.setCaption(`${fmtHM(seg.start_ms)}–${fmtHM(seg.end_ms)}`);
    const v = p.video;
    try { v.pause(); } catch {}
    v.src = url;
    v.load();
    p.guard = setTimeout(() => {
      if (p.pending !== req) return;
      p.pending = null;
      coord.markError(l.id, req.gen, transcoded ? "transcode_timeout" : "load_timeout");
      p.setState(PANE.ERROR, transcoded ? "转码超时" : "加载超时");
    }, transcoded ? TRANSCODE_WAIT_MS : MEDIA_WAIT_MS);
    if (playing) v.play().catch(() => {});
  }

  function jumpTo(ms) {
    ms = Math.min(Math.max(ms, from), to - 1);
    clock = ms;
    coord.setClock(ms);
    const actions = coord.plan(ms);
    for (const a of actions) applyAction(a);
    paintClock();
    paintTimeline();
  }

  // ---------------- master clock ----------------
  function paintClock() {
    $("syClock").textContent = `${dayKey(clock) === day ? fmtHMS(clock) : fmtT(clock)}`;
    const t = $("syTime");
    if (t && document.activeElement !== t) {
      const d = new Date(clock);
      t.value = `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
    }
    for (const p of panes.values()) if (p.setClock) p.setClock(clock);
  }

  function setPlaying(on) {
    playing = !!on;
    $("syPlay").innerHTML = playing ? icon("pause") + "同步暂停" : icon("play") + "同步播放";
    const p0 = [...panes.values()];
    if (playing) {
      for (const p of p0) {
        if (isReadyState(p.state) || p.state === PANE.LOADING) p.video.play().catch(() => {});
      }
      lastTick = performance.now();
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(tick);
    } else {
      cancelAnimationFrame(raf);
      for (const p of p0) { try { p.video.pause(); } catch {} }
    }
  }

  function tick(now) {
    if (disposed) return;
    raf = requestAnimationFrame(tick);
    if (!playing) return;
    const dt = Math.max(0, now - lastTick);
    lastTick = now;
    clock = Math.min(to, clock + dt * speed);
    coord.setClock(clock);
    // Drift correction: only a pane whose wall clock is off gets relocated/seeked,
    // never the whole wall.
    const times = new Map();
    for (const [lens, p] of panes) times.set(lens, p.video.currentTime);
    for (const d of coord.drifting(clock, times)) {
      const p = panes.get(d.lens);
      if (!p) continue;
      const ps = coord.panes.get(d.lens);
      const seg = coord.segAt(d.lens, clock);
      if (seg) {
        if (ps) { ps.baseMS = seg.start_ms; }
        const transcoded = seg.codec !== "h264";
        if (transcoded) {
          const offsetSec = (clock - seg.start_ms) / 1000;
          const url = segURL(d.lens, seg, offsetSec);
          const req = { gen: ps ? ps.gen : 0, seg, baseMS: seg.start_ms + (clock - seg.start_ms), seekSec: 0 };
          p.pending = req;
          p.srcKey = `${url}|${Math.floor(offsetSec)}`;
          p.video.src = url;
          p.video.load();
          if (playing) p.video.play().catch(() => {});
        } else {
          try { p.video.currentTime = Math.max(0, (clock - seg.start_ms) / 1000); } catch {}
        }
      } else {
        const g = coord.gapAround(d.lens, clock);
        p.pending = null;
        clearGuard(p);
        p.video.pause();
        try { p.video.removeAttribute("src"); p.video.load(); } catch {}
        p.srcKey = "";
        if (g.next) p.setState(PANE.GAP, `该时刻没有此镜头录像（空档约 ${fmtDur(g.gapMS)}）`);
        else p.setState(PANE.NO_RECORDING, filterReason("no_recording"));
      }
    }
    for (const [lens, p] of panes) {
      if (p.state !== PANE.PLAYING && p.state !== PANE.READY && p.state !== PANE.PAUSED) continue;
      const ps = coord.panes.get(lens);
      if (!ps || !ps.segId) continue;
      if (p.video.currentTime >= (ps.seg.end_ms - ps.seg.start_ms) / 1000 - 0.05) {
        const next = coord.nextSegment(lens, clock);
        if (next && Math.abs(next.start_ms - clock) < 3000) {
          const a = coord.plan(clock);
          for (const x of a) applyAction(x);
        }
      }
    }
    paintClock();
    paintTimeline();
  }

  // ---------------- timeline ----------------
  const ROW_H = 32;
  function paintTimeline() {
    const dpr = window.devicePixelRatio || 1;
    const w = Math.max(280, canvas.clientWidth || 800);
    const rows = activeLenses();
    const h = 22 + rows.length * ROW_H + 8;
    if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
    }
    canvas.style.height = h + "px";
    ctx2d.setTransform(dpr, 0, 0, dpr, 0, 0);
    const cs = getComputedStyle(document.documentElement);
    const v = (n, f) => (cs.getPropertyValue(n) || f || "").trim();
    const span = Math.max(1, to - from);
    const xOf = (ms) => ((ms - from) / span) * w;
    ctx2d.clearRect(0, 0, w, h);
    ctx2d.fillStyle = v("--tl-track", "#141a23");
    ctx2d.fillRect(0, 18, w, h - 18);
    ctx2d.font = "11px system-ui, sans-serif";
    ctx2d.fillStyle = v("--tl-label", "#7b8899");
    for (let hr = 0; hr <= 24; hr += 3) {
      const x = xOf(from + hr * 3600e3);
      ctx2d.fillRect(x, 12, 1, h - 12);
      ctx2d.fillText(`${pad(hr)}:00`, Math.min(Math.max(2, x - 12), w - 36), 10);
    }
    const names = new Map(lenses.map((l) => [l.id, l.name]));
    rows.forEach((l, i) => {
      const y = 22 + i * ROW_H;
      ctx2d.fillStyle = v("--text-soft", "#cbd5e1");
      ctx2d.fillText((names.get(l.id) || l.id).slice(0, 14), 4, y + 10);
      const segs = coord.segmentsOf(l.id);
      const total = segs.reduce((s, x) => s + Math.max(0, x.end_ms - x.start_ms), 0);
      const pct = Math.min(100, Math.round((total / span) * 100));
      ctx2d.fillStyle = v("--dim", "#93a1b3");
      ctx2d.fillText(`${pct}%${segs.length ? " · 至 " + fmtHM(segs[segs.length - 1].end_ms) : ""}`, 4, y + 23);
      ctx2d.fillStyle = v("--tl-segment", "#2f81f7");
      for (const s of segs) {
        const x0 = xOf(Math.max(from, s.start_ms)), x1 = xOf(Math.min(to, s.end_ms));
        ctx2d.fillRect(x0, y + 14, Math.max(1, x1 - x0), 8);
      }
      const ps = coord.panes.get(l.id);
      if (ps && ps.segId != null) {
        ctx2d.strokeStyle = v("--tl-playhead", "#e7edf5");
        ctx2d.strokeRect(xOf(Math.max(from, ps.seg.start_ms)) + 0.5, y + 13.5, Math.max(1, xOf(Math.min(to, ps.seg.end_ms)) - xOf(ps.seg.start_ms)) - 1, 9);
      }
      ctx2d.strokeStyle = v("--line", "#232c39");
      ctx2d.beginPath(); ctx2d.moveTo(0, y + ROW_H - 0.5); ctx2d.lineTo(w, y + ROW_H - 0.5); ctx2d.stroke();
    });
    const px = xOf(clock);
    ctx2d.fillStyle = v("--tl-playhead", "#e7edf5");
    ctx2d.fillRect(px - 0.5, 12, 1.5, h - 12);
  }

  canvas.addEventListener("click", (e) => {
    const r = canvas.getBoundingClientRect();
    const frac = Math.min(1, Math.max(0, (e.clientX - r.left) / r.width));
    jumpTo(from + frac * (to - from));
  });
  let tlRaf = 0;
  const ro = new ResizeObserver(() => { if (tlRaf) return; tlRaf = requestAnimationFrame(() => { tlRaf = 0; paintTimeline(); }); });
  ro.observe(canvas);

  // ---------------- data load ----------------
  let loadGen = 0;
  async function loadDay() {
    const my = ++loadGen;
    from = dayStart(day);
    to = startNextDay(from);
    coord.setWindow(from, to);
    clock = Math.min(Math.max(clock || from, from), to - 1);
    $("syHeadDay").textContent = day;
    $("syDate").value = day;
    renderDays();
    const list = activeLenses();
    coord.setLenses(list.map((l) => l.id));
    const evs = new Map();
    await Promise.all(list.map(async (l) => {
      try {
        const q = `lens=${encodeURIComponent(l.id)}&from=${from}&to=${to}`;
        const [recs, ev] = await Promise.all([
          api(`/api/recordings?${q}&limit=2000`),
          api(`/api/events?${q}&limit=500`).catch(() => ({ events: [] })),
        ]);
        if (my !== loadGen) return;
        coord.setSegments(l.id, (recs && recs.segments) || []);
        for (const e of (ev && ev.events) || []) evs.set(e.id, e);
      } catch (e) {
        if (my !== loadGen) return;
        coord.setSegments(l.id, []);
        toast(`${l.name} 录像索引加载失败：${e.message}`, "err");
      }
    }));
    if (my !== loadGen) return;
    coord.setEvents([...evs.values()]);
    renderPanes();
    jumpTo(clock);
    paintTimeline();
  }

  function renderDays() {
    const base = dayStart(day);
    const days = [];
    for (let i = 6; i >= 0; i--) {
      const d = new Date(base);
      d.setDate(d.getDate() - i);
      days.push({ key: dayKey(d.getTime()), label: `${d.getMonth() + 1}/${d.getDate()}`, wd: "日一二三四五六"[d.getDay()] });
    }
    $("syDays").innerHTML = days.map((d) => `
      <button data-day="${d.key}" class="${d.key === day ? "on" : ""}">${d.wd}<b>${d.label}</b></button>`).join("");
    $("syDays").querySelectorAll("[data-day]").forEach((b) => b.onclick = () => setDay(b.dataset.day));
  }

  function nextEvent() {
    let best = null;
    for (const e of coord.events) {
      if (e.start_ms >= clock && (!best || e.start_ms < best.start_ms)) best = e;
    }
    if (!best) { toast("之后没有更多事件", "", 2000); return; }
    jumpTo(Math.max(from, best.start_ms - 2000));
    toast(`跳到事件 ${fmtHMS(best.start_ms)}`, "", 1800);
  }

  function shiftDay(delta) {
    const d = new Date(from);
    const nd = new Date(d.getFullYear(), d.getMonth(), d.getDate() + delta, 12, 0, 0, 0);
    setDay(dayKey(nd.getTime()));
  }
  function setDay(nd) {
    day = nd;
    clock = dayStart(day);
    loadDay();
  }

  function openPicker() {
    const chosen = new Set(sel);
    const html = `<div class="pick-list">${lenses.map((l) =>
      `<label class="pick-row"><input type="checkbox" data-lens="${esc(l.id)}" ${chosen.has(l.id) ? "checked" : ""}> <span>${esc(l.name)}</span></label>`).join("")}</div>`;
    const m = modal({ title: "选择同步镜头", html, footer: `<button class="btn" id="syPickOk">应用</button>` });
    m.foot.querySelector("#syPickOk").onclick = () => {
      const next = new Set();
      m.root.querySelectorAll("input[data-lens]").forEach((c) => { if (c.checked) next.add(c.dataset.lens); });
      if (!next.size) { toast("至少选一个镜头", "warn"); return; }
      if (next.size > 6) { toast("最多同时同步 6 路", "warn"); return; }
      sel = next; saveSel();
      if (!sel.has(focusLens)) focusLens = "";
      m.close();
      loadDay();
    };
  }

  // ---------------- wiring ----------------
  $("syMode").onclick = (e) => {
    const b = e.target.closest("button[data-mode]");
    if (b && b.dataset.mode === "single") navigate(`/playback?day=${day}`);
  };
  $("syToday").onclick = () => setDay(dayKey(Date.now()));
  $("syPlay").onclick = () => setPlaying(!playing);
  $("syBack").onclick = () => jumpTo(clock - 10000);
  $("syFwd").onclick = () => jumpTo(clock + 10000);
  $("syNext").onclick = nextEvent;
  $("syMoreBtn").onclick = () => {
    const open = $("syMorePanel").classList.toggle("open");
    $("syMoreBtn").setAttribute("aria-expanded", open ? "true" : "false");
  };
  $("sySpeed").onchange = (e) => {
    speed = Number(e.target.value) || 1;
    for (const p of panes.values()) p.video.playbackRate = speed;
  };
  $("syLayout").onchange = (e) => {
    layout = Number(e.target.value) || 2;
    localStorage.setItem("kanjia_sync_layout", String(layout));
    if (density !== "timeline") density = "screen";
    saveDensity(density);
    root.dataset.density = density;
    paintDensitySeg();
    setMode("grid");
    renderPanes();
  };
  $("syTime").onchange = (e) => {
    const m = /^(\d{1,2}):(\d{1,2})(?::(\d{1,2}))?$/.exec(e.target.value || "");
    if (!m) return;
    const d = new Date(from);
    d.setHours(Number(m[1]), Number(m[2]), Number(m[3] || 0), 0);
    jumpTo(Math.min(Math.max(d.getTime(), from), to - 1));
  };
  $("syLenses").onclick = openPicker;
  $("syDate").onchange = (e) => { const nd = normDay(e.target.value); if (nd) { day = nd; clock = dayStart(day); loadDay(); } };
  $("syPrev").onclick = () => shiftDay(-1);
  $("syNextDay").onclick = () => shiftDay(1);

  const onVis = () => { if (document.hidden && playing) setPlaying(false); };
  document.addEventListener("visibilitychange", onVis);
  const onKey = (e) => {
    if (e.target && /input|select|textarea/i.test(e.target.tagName)) return;
    if (e.code === "Space") { e.preventDefault(); setPlaying(!playing); }
    if (e.code === "ArrowLeft") jumpTo(clock - 10000);
    if (e.code === "ArrowRight") jumpTo(clock + 10000);
  };
  root.addEventListener("keydown", onKey);

  await loadDay();
  paintClock();

  return () => {
    disposed = true;
    cancelAnimationFrame(raf);
    if (tlRaf) cancelAnimationFrame(tlRaf);
    ro.disconnect();
    document.removeEventListener("visibilitychange", onVis);
    root.removeEventListener("keydown", onKey);
    for (const p of panes.values()) {
      clearGuard(p);
      try { p.video.pause(); p.video.removeAttribute("src"); p.video.load(); } catch {}
    }
    panes.clear();
  };
}
