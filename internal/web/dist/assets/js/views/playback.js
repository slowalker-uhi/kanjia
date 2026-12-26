// views/playback.js — unified playback workspace (Round 50).
//
// Single-lens and multi-lens playback are ONE workspace: one date, one main
// time, one lens selection, one play/pause control and one timeline. Switching
// between 单镜头 and 多镜头 keeps the date, time and lenses; the URL is updated
// in place (history.replaceState) so the router never re-renders the view and
// the media elements are never rebuilt just because a mode changed.
//
// Pure state lives in workspace.js (unit-tested), media scheduling in
// coordinator.js (unit-tested), and the DOM/network glue is here.

import { api, mediaURL, download, recordingDays } from "../api.js";
import { S, lensList } from "../store.js";
import { esc, fmtB, fmtHM, fmtHMS, fmtT, fmtDur, dayStart, dayKey, pad, labelOf, colorOf, themePalette, clamp, debounce } from "../util.js";
import { toast, icon, modal, drawer, popover, closeActivePopover, emptyState } from "../ui.js";
import { gapKindLabel, gapEvidenceLabel, gapConfidenceLabel } from "../lensstate.js";
import { snapshot, hevcSupport, codecFamily } from "../player.js";
import { PlaybackCoordinator, PANE, isReadyState } from "../coordinator.js";
import { navigate } from "../router.js";
import { readEventSource, clearEventSource } from "../evctx.js";
import { densitySegHTML, bindDensitySeg, loadDensity, saveDensity } from "../workbench.js";
import {
  WS_MODES, WS_LAYOUTS, WS_PLAY, WS_MAX_LENSES, AVAIL_LABEL,
  normDay, dayBoundsOf, fromQuery, toQuery,
  setDay as wsSetDay, setCursor as wsSetCursor, setLenses as wsSetLenses,
  setMode as wsSetMode, setLayout as wsSetLayout, setDensity as wsSetDensity,
  setPlayState as wsSetPlayState, setPrimary as wsSetPrimary, setFocused as wsSetFocused,
  activeLenses, effectiveLayout, pickerItems, filterPicker, locateCounts, driftInfo,
  recordedDayKeys, dayStatsOf, pickRecordedDay, stepRecordedDay, nearestRecordedDay, normalizeDayInput,
  loadSaved, saveState,
  TAIL_PHASE, tailPhase, segmentIndexDiff, classifyTailEvidence,
} from "../workspace.js";

const SPEEDS = [0.5, 1, 2, 4, 8];
const QUALITIES = [480, 720, 1080, 0];
const ZOOM_PRESETS = [
  { key: "24h", label: "24h", ms: 24 * 3600e3 },
  { key: "6h", label: "6h", ms: 6 * 3600e3 },
  { key: "1h", label: "1h", ms: 3600e3 },
  { key: "15m", label: "15m", ms: 900e3 },
];
const MEDIA_WAIT_MS = 12000;
const TRANSCODE_WAIT_MS = 40000;
const DRIFT_MS = 2000;

const STATE_TEXT = {
  [PANE.IDLE]: "未加载",
  [PANE.LOADING]: "加载中…",
  [PANE.READY]: "已就绪",
  [PANE.PLAYING]: "播放中",
  [PANE.PAUSED]: "已暂停",
  [PANE.GAP]: "该时刻没有此镜头录像",
  [PANE.NO_RECORDING]: "该镜头当天没有录像",
  [PANE.BEFORE_FIRST]: "首段录像之前",
  [PANE.AFTER_LAST]: "已到录像末尾",
  [PANE.UNSUPPORTED]: "编码不支持",
  [PANE.ERROR]: "读取失败",
  [PANE.STALE]: "状态过期",
};

// Round 65 A3 — recording interruptions returned by GET /api/recordings/gaps.
// Every kind carries its own colour token AND its own hatch pattern so the band
// is readable without relying on colour alone. "unknown" is deliberately a
// neutral grey and is never drawn in the "has recording" blue/green.
const GAP_KIND = {
  no_source_frames: { tok: "--tl-gap-noframes", pat: "hatch" },
  camera_offline_overlap: { tok: "--tl-gap-offline", pat: "cross" },
  source_reconnecting: { tok: "--tl-gap-reconnect", pat: "vstripe" },
  policy_idle: { tok: "--tl-gap-policy", pat: "dots" },
  scheduled_pause: { tok: "--tl-gap-policy", pat: "hstripe" },
  storage_guard: { tok: "--tl-gap-storage", pat: "diag" },
  capacity_paused: { tok: "--tl-gap-storage", pat: "diag2" },
  index_gap: { tok: "--tl-gap-index", pat: "grid" },
  unknown: { tok: "--tl-gap-unknown", pat: "dashed" },
};
function gapKindOf(kind) {
  const k = GAP_KIND[kind] || GAP_KIND.unknown;
  return { tok: k.tok, pat: k.pat, label: gapKindLabel(kind) };
}
function gapKeyOf(lens, span) {
  return lens + "|" + (Number(span.start_ms) || 0) + "|" + (span.kind || "unknown");
}
// drawGapPattern paints the per-kind hatch inside a band rect (CSS px).
function drawGapPattern(ctx, x, y, w, h, pat, color) {
  if (w < 5) return;
  ctx.save();
  ctx.beginPath();
  ctx.rect(x, y, w, h);
  ctx.clip();
  ctx.strokeStyle = color;
  ctx.globalAlpha = 0.55;
  ctx.lineWidth = 1;
  const step = 6;
  if (pat === "hatch" || pat === "cross" || pat === "diag" || pat === "diag2") {
    const up = pat === "diag2";
    for (let i = -h; i < w + h; i += step) {
      ctx.beginPath();
      if (up) { ctx.moveTo(x + i, y + h); ctx.lineTo(x + i + h, y); }
      else { ctx.moveTo(x + i, y); ctx.lineTo(x + i + h, y + h); }
      ctx.stroke();
      if (pat === "cross") {
        ctx.beginPath();
        ctx.moveTo(x + i, y + h); ctx.lineTo(x + i + h, y);
        ctx.stroke();
      }
    }
  } else if (pat === "vstripe" || pat === "grid") {
    for (let i = 1; i < w; i += 4) { ctx.beginPath(); ctx.moveTo(x + i + 0.5, y); ctx.lineTo(x + i + 0.5, y + h); ctx.stroke(); }
  }
  if (pat === "hstripe" || pat === "grid") {
    for (let j = 2; j < h; j += 4) { ctx.beginPath(); ctx.moveTo(x, y + j + 0.5); ctx.lineTo(x + w, y + j + 0.5); ctx.stroke(); }
  } else if (pat === "dots") {
    ctx.fillStyle = color;
    for (let i = 2; i < w; i += 5) for (let j = 3; j < h; j += 5) ctx.fillRect(x + i, y + j, 1.5, 1.5);
  } else if (pat === "dashed") {
    ctx.setLineDash([3, 3]);
    ctx.beginPath(); ctx.moveTo(x, y + h / 2 + 0.5); ctx.lineTo(x + w, y + h / 2 + 0.5); ctx.stroke();
    ctx.setLineDash([]);
  }
  ctx.restore();
}

function startNextDay(ms) {
  const d = new Date(ms);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1, 0, 0, 0, 0).getTime();
}

function qualLabel(h) {
  return h === 0 ? "原画" : `${h}p`;
}

export async function render(root, query = {}) {
  const lenses = lensList();
  if (!lenses.length) {
    root.innerHTML = emptyState({ icon: "play", title: "还没有可以回放的镜头", desc: "请先在设备页面添加摄像头并开启录制。" });
    return;
  }
  const allIds = lenses.map((l) => l.id);
  if (query.lens && !allIds.includes(query.lens)) {
    root.innerHTML = emptyState({ icon: "alert", title: "找不到指定的镜头", desc: "可能已删除，或当前账号没有权限。" });
    return;
  }
  const camNames = new Map((S.cams || []).map((c) => [c.id, c.name || c.id]));
  const pickerLenses = lenses.map((l) => ({ id: l.id, name: l.name, camName: camNames.get(l.cam) || "" }));

  let ws = fromQuery(query, allIds, { nowMS: Date.now(), saved: loadSaved(), density: loadDensity() });
  const density0 = ws.density;
  // Round 66: ?day= in the URL always wins (even when that day has no
  // recordings — it gets an explicit empty state). Without it the view opens
  // the most recent day that actually has recordings.
  const explicitDay = !!normDay(query.day);

  let speed = 1;
  let playing = false;
  let clock = ws.cursorMS;
  let raf = 0;
  let lastTick = 0;
  let disposed = false;
  let focusLens = ws.focused;

  let from = dayStart(ws.day);
  let to = startNextDay(from);
  // Timeline zoom viewport inside [from, to]. Defaults to full day (24h).
  let tlZoomKey = "24h";
  let viewFrom = from;
  let viewTo = to;
  let eventDots = [];       // painted event markers hit areas on timeline
  let eventPress = null;    // pointerdown on an event dot

  // Prev/next segment neighbor state (GET /api/recordings/neighbors).
  let neighborInfo = { lens: "", t: 0, prev: null, next: null, loading: false, error: "" };
  let neighborSeq = 0;
  let neighborAbort = null;
  let neighborTimer = 0;
  let stepSegBusy = false;

  let segmentsByLens = new Map();
  let dayErrors = new Set();
  let loadGen = 0;
  let loadAbort = null;

  // Round 65 A3: per-lens interruptions (advisory enrichment; absent when the
  // server does not provide /api/recordings/gaps).
  let gapsByLens = new Map();
  let gapsAbort = null;
  let gapsSeq = 0;
  let gapBands = [];        // painted hit areas, CSS px inside the canvas
  let gapIndex = new Map(); // key → {lens, span} for the keyboard buttons
  let gapPress = null;      // pointerdown on a gap: click opens, drag seeks
  let tlSize = { w: 0, h: 0 };

  let dragMs = null;
  let locVisible = false;
  let locTimer = 0;
  let statesOpen = false;
  let lastLocHalf = -1;
  let urlTimer = 0;

  // Round 66: recorded-day availability (GET /api/recordings/days). Only the
  // server's answer becomes a date button; a failed request is shown as a
  // failure and never as "no recordings".
  let dayList = [];            // [{day, segment_count, lens_count}] newest first
  let daysMore = false;
  let daysNextBefore = "";
  let daysLoaded = false;
  let daysError = "";
  let daysSeq = 0;
  let daysAbort = null;
  let daysFocusPending = false;
  let daysScope = (() => {
    try { return localStorage.getItem("kanjia_days_scope") === "all" ? "all" : "workspace"; } catch { return "workspace"; }
  })();
  let scopeDays = [];
  let scopeDaysKey = "";
  let scopeDaysLoaded = false;
  let scopeDaysError = false;
  let scopeDaysSeq = 0;
  let scopeDaysAbort = null;
  let landAtFirst = false;

  let muted = true;
  let playHeight = (() => {
    const raw = localStorage.getItem("kanjia_play_height");
    if (raw != null && raw !== "" && Number.isFinite(Number(raw))) return Number(raw);
    // Round 68: S.cfg is only filled after the settings view has loaded, so
    // opening #/playback directly used to read Number(null) === 0 and ask for
    // the original HEVC stream in a browser that cannot decode it.
    const c = S.cfg ? S.cfg.playback_height : undefined;
    const n = c == null || c === "" ? NaN : Number(c);
    return Number.isFinite(n) && n >= 0 ? n : 720;
  })();

  // Events → playback context (anonymous, same-tab, user-bound, TTL).
  let source = readEventSource(S.user);
  if (source && !(source.lens === ws.primary && source.start && ws.day === dayKey(source.start) && Math.abs(clock - source.start) <= 1000)) {
    clearEventSource();
    source = null;
  }

  const coord = new PlaybackCoordinator({ lenses: activeLenses(ws), from, to });
  const panes = new Map(); // lens id -> pane
  const activeLensObjs = () => activeLenses(ws).map((id) => lenses.find((l) => l.id === id) || { id, name: id });

  root.dataset.density = ws.density;

  root.innerHTML = `<div class="ws-shell">
    <div class="ws-topbar">
      <div class="ws-top-left">
        <div class="seg" id="wsMode" role="group" aria-label="回放模式">
          <button type="button" data-mode="single">单路</button>
          <button type="button" data-mode="multi">多路同屏</button>
        </div>
        <select id="wsLensSel" aria-label="选择单路镜头" title="切换主镜头">${lenses.map((l) => `<option value="${esc(l.id)}">${esc(l.name)}</option>`).join("")}</select>
        <button type="button" class="btn sm subtle" id="wsLenses" title="选择回放镜头">镜头 <b id="wsLensCount">0</b> 路</button>
        <select id="wsLayout" title="同屏布局" aria-label="同屏布局">${WS_LAYOUTS.map((n) => `<option value="${n}">${n} 画面</option>`).join("")}</select>
        <div class="seg" id="wsDensity" role="group" aria-label="布局密度">${densitySegHTML()}</div>
        <button type="button" class="btn sm subtle" id="wsFocus">聚焦</button>
      </div>
      <div class="ws-top-center">
        <div class="ws-date-nav">
          <button type="button" class="btn sm icon" id="wsPrevDay" title="上一个有录像的日期" aria-label="上一个有录像的日期">${icon("prev")}</button>
          <button type="button" class="btn sm subtle ws-date-trigger" id="wsDateBtn" aria-haspopup="dialog" aria-expanded="false" title="选择有录像的日期">
            ${icon("clock", "sm")}<span id="wsHeadDay">${esc(ws.day)}</span>
          </button>
          <button type="button" class="btn sm icon" id="wsNextDay" title="下一个有录像的日期" aria-label="下一个有录像的日期">${icon("next")}</button>
          <button type="button" class="btn sm subtle" id="wsToday" title="跳到最近一个有录像的日期">最近</button>
          <input type="date" class="ws-date-native" id="wsDate" value="${esc(ws.day)}" title="跳到指定日期（不能选未来）" aria-label="跳到指定日期">
        </div>
      </div>
      <div class="ws-top-right">
        <button type="button" class="btn sm primary" id="wsExport" title="打开导出抽屉">${icon("export", "sm")}<span class="ws-exp-btn-lbl">导出片段</span></button>
        <button type="button" class="btn sm subtle" id="wsMoreBtn" aria-haspopup="dialog" aria-expanded="false" title="更多操作与选项">更多</button>
      </div>
    </div>

    <div class="ws-days-bar" id="wsDaysCard">
      <div class="daystrip" id="wsDays" role="group" aria-label="有录像的日期"></div>
      <div class="ws-days-meta">
        <span class="faint fs-12" id="wsDaysStatus" role="status"></span>
        <span class="faint fs-12 hide" id="wsDaysScopeTag"></span>
        <button type="button" class="btn sm ghost" id="wsDaysAll" aria-haspopup="dialog" title="全部有录像的日期">全部日期</button>
      </div>
    </div>

    <div class="card pb-source hide" id="wsSource">
      <span class="fs-12" id="wsSourceText"></span>
      <span class="grow"></span>
      <span class="faint fs-12" id="wsJumpState"></span>
      <button type="button" class="btn sm ghost" id="wsBackEv">← 返回事件</button>
    </div>

    <div class="ws-locbar hide" id="wsLocBar" role="status">
      <span class="mono" id="wsLocTime">--:--:--</span>
      <span class="faint fs-12" id="wsLocCounts"></span>
      <span class="grow"></span>
      <button type="button" class="btn sm" id="wsLocPlay">播放已就绪镜头</button>
      <button type="button" class="btn sm subtle" id="wsLocStates">查看所有状态</button>
    </div>
    <div class="ws-states hide" id="wsStates"></div>
    <div class="card pb-day-empty hide" id="wsDayEmpty" role="status"></div>

    <div class="ws-stage-card" id="wsGridCard">
      <div class="ws-stage-wrap">
        <div class="sw-all" id="wsAll"></div>
        <div class="sw-focus hide" id="wsFocusBox"></div>
        <div class="sw-strip hide" id="wsStrip" aria-label="其他镜头"></div>
        <div class="ws-park hide" id="wsPark" aria-hidden="true"></div>
      </div>
      <div class="ws-ctlbar" id="wsBar">
        <div class="ws-ctl-group">
          <button type="button" class="btn sm primary" id="wsPlay">${icon("play")}播放</button>
          <button type="button" class="btn sm icon" id="wsBack" title="后退 10 秒" aria-label="后退 10 秒">${icon("stepback")}</button>
          <button type="button" class="btn sm icon" id="wsFwd" title="前进 10 秒" aria-label="前进 10 秒">${icon("stepfwd")}</button>
          <span class="ws-now"><b class="mono" id="wsNow">--:--:--</b></span>
          <span class="badge" id="wsLocState">已就绪</span>
        </div>
        <div class="ws-ctl-right">
          <select id="wsSpeed" class="ws-speed-pill" title="播放倍速" aria-label="播放倍速">${SPEEDS.map((s) => `<option value="${s}">${s}×</option>`).join("")}</select>
          <button type="button" class="btn sm subtle" id="wsMute" title="静音/有声">${icon("volume", "sm")}<span class="ws-ctl-btn-lbl" id="wsMuteLbl">有声</span></button>
          <button type="button" class="btn sm subtle" id="wsSnap" title="抓取当前画面">${icon("snap", "sm")}<span class="ws-ctl-btn-lbl">截图</span></button>
          <button type="button" class="btn sm subtle" id="wsFs" title="全屏切换">${icon("expand", "sm")}<span class="ws-ctl-btn-lbl">全屏</span></button>
          <div class="ws-seg-nav" role="group" aria-label="录像段导航">
            <button type="button" class="btn sm subtle" id="wsPrevSeg" title="上一录像段">${icon("prev", "sm")}<span class="ws-seg-lbl">上一录像段</span></button>
            <button type="button" class="btn sm subtle" id="wsNextSeg" title="下一录像段"><span class="ws-seg-lbl">下一录像段</span>${icon("next", "sm")}</button>
          </div>
        </div>
      </div>
    </div>

    <div class="card sync-tl" id="wsTlCard">
      <div class="ws-tl-head">
        <span class="ws-tl-title">时间轴</span>
        <span class="ws-tl-tail" id="wsTlTail" title=""></span>
        <div class="ws-tl-tools">
          <div class="seg ws-tl-zoom" id="wsZoom" role="group" aria-label="时间轴缩放">
            ${ZOOM_PRESETS.map((z) => `<button type="button" data-zoom="${z.key}" class="${z.key === "24h" ? "on" : ""}" aria-pressed="${z.key === "24h"}">${z.label}</button>`).join("")}
          </div>
          <button type="button" class="btn sm subtle hide" id="wsGapDrawerBtn" aria-haspopup="dialog">缺口 (<span id="wsGapCount">0</span>)</button>
          <button type="button" class="btn sm subtle" id="wsEventDrawerBtn" aria-haspopup="dialog">当日事件 (<span id="wsEventCount">0</span>)</button>
        </div>
      </div>
      <div class="ws-tl-canvas-wrap">
        <canvas id="wsCanvas" class="tl-canvas" tabindex="0" aria-label="当天时间轴：每行一个镜头，画有缺口与事件标记"></canvas>
      </div>
      <div class="tl-gap-legend hide" id="wsGapLegend" aria-hidden="true"></div>
    </div>
  </div>`;

  const $ = (id) => root.querySelector("#" + id);
  const canvas = $("wsCanvas");
  const ctx2d = canvas.getContext("2d");

  // ---------------- URL / saved state ----------------
  function syncURL() {
    const path = (location.hash || "#/playback").split("?")[0] || "#/playback";
    const q = toQuery(ws);
    const qs = new URLSearchParams();
    qs.set("day", q.day);
    qs.set("mode", q.mode);
    qs.set("lens", q.lens || "");
    qs.set("lenses", q.lenses || "");
    qs.set("t", String(q.t));
    qs.set("layout", String(q.layout));
    const next = `${path}?${qs.toString()}`;
    if (location.hash !== next) history.replaceState(null, "", next);
  }
  function syncURLSoon() {
    if (urlTimer) return;
    urlTimer = setTimeout(() => { urlTimer = 0; syncURL(); }, 400);
  }
  function commit() {
    saveState(ws);
    syncURLSoon();
  }

  // ---------------- density / mode controls ----------------
  function paintDensitySeg() {
    const seg = $("wsDensity");
    if (!seg) return;
    seg.querySelectorAll("button[data-density]").forEach((b) => {
      const on = b.dataset.density === ws.density;
      b.classList.toggle("on", on);
      b.setAttribute("aria-pressed", on ? "true" : "false");
    });
  }
  bindDensitySeg($("wsDensity"), (v) => {
    ws = wsSetDensity(ws, v);
    root.dataset.density = ws.density;
    renderPanes();
    paintTimeline();
    commit();
  });

  function paintModeSeg() {
    $("wsMode").querySelectorAll("button[data-mode]").forEach((b) => {
      const on = b.dataset.mode === ws.mode;
      b.classList.toggle("on", on);
      b.setAttribute("aria-pressed", on ? "true" : "false");
    });
  }

  // ---------------- pane DOM ----------------
  function paneHTML(l) {
    return `<figure class="sync-pane" data-lens="${esc(l.id)}">
      <div class="sw-stage">
        <video muted playsinline preload="none"></video>
        <div class="sw-off hide"><span class="sw-off-text"></span>
          <div class="sw-off-acts">
            <button type="button" class="btn sm sw-retry hide">重试此镜头</button>
            <button type="button" class="btn sm sw-nextseg hide">跳到下一段</button>
            <button type="button" class="btn sm sw-tail hide">回到最后一段</button>
            <button type="button" class="btn sm sw-nextday hide">下一录像日</button>
            <button type="button" class="btn sm sw-refresh hide">刷新新段</button>
            <button type="button" class="btn sm sw-hevc hide">本镜头改用 720p 转码</button>
            <button type="button" class="btn sm subtle sw-diag">查看诊断</button>
          </div>
        </div>
        <span class="sw-state badge" data-role="state"></span>
      </div>
      <figcaption>
        <b>${esc(l.name)}</b>
        <span class="sw-clock mono faint fs-12" data-role="clock"></span>
        <span class="sw-actual mono faint fs-12" data-role="actual"></span>
        <span class="sw-drift faint fs-12" data-role="drift"></span>
        <span class="grow"></span>
        <span class="faint fs-12" data-role="cap"></span>
        <button type="button" class="btn sm ghost sw-mute" title="静音/有声">静音</button>
        <button type="button" class="btn sm ghost sw-zoom" title="聚焦此镜头">聚焦</button>
      </figcaption>
    </figure>`;
  }

  function createPane(l) {
    const holder = document.createElement("div");
    holder.innerHTML = paneHTML(l);
    const figure = holder.firstElementChild;
    bindPane(l, figure);
    panes.get(l.id).setState(PANE.LOADING, "加载中…");
    return figure;
  }

  function bindPane(l, figure) {
    const video = figure.querySelector("video");
    video.muted = muted;
    const p = {
      el: figure, video, requestGen: 0, guard: 0, loadedGen: -1, srcKey: "", state: PANE.IDLE,
      actualEl: figure.querySelector('[data-role="actual"]'),
      driftEl: figure.querySelector('[data-role="drift"]'),
    };
    panes.set(l.id, p);
    const stateEl = figure.querySelector('[data-role="state"]');
    const off = figure.querySelector(".sw-off");
    const offText = figure.querySelector(".sw-off-text");
    const retry = figure.querySelector(".sw-retry");
    const nextseg = figure.querySelector(".sw-nextseg");
    const tailBtn = figure.querySelector(".sw-tail");
    const nextday = figure.querySelector(".sw-nextday");
    const refreshBtn = figure.querySelector(".sw-refresh");
    const hevcBtn = figure.querySelector(".sw-hevc");
    const cap = figure.querySelector('[data-role="cap"]');
    const clockEl = figure.querySelector('[data-role="clock"]');

    function setState(state, text) {
      p.state = state;
      const ps = coord.panes.get(l.id);
      if (ps) ps.state = state;
      stateEl.textContent = STATE_TEXT[state] || state;
      figure.dataset.state = state;
      const live = state === PANE.PLAYING || state === PANE.READY || state === PANE.PAUSED;
      off.classList.toggle("hide", live);
      if (!live) {
        offText.textContent = text || STATE_TEXT[state] || state;
        retry.classList.toggle("hide", state !== PANE.ERROR);
        const g = coord.gapAround(l.id, clock);
        const first = state === PANE.BEFORE_FIRST;
        nextseg.textContent = first ? "跳到首段" : "跳到下一段";
        nextseg.classList.toggle("hide", !(state === PANE.GAP || state === PANE.ERROR || first) || !g.next);
        nextseg.onclick = g.next ? () => jumpTo(g.next.start_ms, { locate: true }) : null;
        const tail = state === PANE.AFTER_LAST;
        const phase = tail ? tailPhase(ws.day, todayKey()) : "";
        tailBtn.classList.toggle("hide", !tail);
        refreshBtn.classList.toggle("hide", !(tail && phase === TAIL_PHASE.TODAY_TAIL));
        hevcBtn.classList.toggle("hide", state !== PANE.UNSUPPORTED);
        p.setTailButtons(tail && phase === TAIL_PHASE.HISTORICAL_END ? nextRecordedDay() : "");
        delete figure.dataset.frame;
        if (tail) p.refreshTailNote();
      }
      retry.onclick = () => jumpTo(clock, { locate: true });
      tailBtn.onclick = () => {
        const g = coord.gapAround(l.id, clock);
        if (g.prev) jumpTo(g.prev.start_ms, { locate: true });
      };
      refreshBtn.onclick = () => { refreshTailSegments(true); };
      hevcBtn.onclick = () => { useTranscodeForHEVC(l.id); };
      // Focus-mode strip shows the other lenses' states; keep it current.
      const sb = $("wsStrip") && $("wsStrip").querySelector(`[data-lens="${CSS.escape(l.id)}"] .sw-strip-state`);
      if (sb) sb.textContent = STATE_TEXT[state] || state;
      if (statesOpen) renderStates();
      updateStatus();
      if (state === PANE.AFTER_LAST) {
        scheduleTailPoll();
        if (ws.day === todayKey()) loadTailStates();
      }
    }
    p.setState = setState;
    p.setTailButtons = (nd) => {
      nextday.classList.toggle("hide", !nd);
      nextday.title = nd ? `跳到 ${nd} 的第一段录像` : "";
      nextday.onclick = nd ? () => goNextRecordedDay(nd) : null;
    };
    p.refreshTailNote = () => {
      if (p.state === PANE.AFTER_LAST) offText.textContent = tailTextFor(l.id);
      const busy = (tailMeta.get(l.id) || {}).status === "checking";
      refreshBtn.textContent = busy ? "刷新中…" : "刷新新段";
      refreshBtn.disabled = !!busy;
    };
    p.setCaption = (t) => { cap.textContent = t || ""; };
    p.setClock = (ms) => {
      if (!clockEl) return;
      clockEl.textContent = ms ? (dayKey(ms) === ws.day ? fmtHMS(ms) : fmtT(ms)) : "";
    };
    p.diag = () => {
      const ps = coord.panes.get(l.id) || {};
      toast(`${l.name}：状态 ${p.state}，原因 ${ps.error || ps.reason || "-"}，分段 ${ps.segId || "-"}，媒体时钟 ${ps.baseMS ? fmtT(ps.baseMS) : "-"}`, "", 4000);
    };
    figure.querySelector(".sw-diag").onclick = p.diag;

    video.addEventListener("loadedmetadata", () => {
      const req = p.pending;
      if (!req) return;
      if (video.videoWidth && video.videoHeight) {
        const ar = video.videoWidth / video.videoHeight;
        if (Number.isFinite(ar) && ar > 0.2 && ar < 6) figure.style.setProperty("--stage-ar", ar.toFixed(4));
      }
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
      const curGen = (coord.panes.get(l.id) || {}).gen;
      if (req.gen !== curGen) return;
      clearTimeout(p.guard);
      p.loadedGen = req.gen;
      if (video.videoWidth) figure.dataset.frame = "1";
      coord.markLoaded(l.id, req.gen, !video.paused && playing);
      p.setState(playing ? PANE.PLAYING : PANE.READY, playing ? "播放中" : "已就绪");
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
    figure.querySelector(".sw-zoom").onclick = (e) => {
      e.stopPropagation();
      focusPane(l.id);
    };
    // Clicking a pane only selects it (sets the primary lens). It never changes
    // the layout — entering focus is the explicit 聚焦 button's job.
    figure.addEventListener("click", (e) => {
      if (e.target.closest("button")) return;
      selectPane(l.id);
    });
  }

  function dropPane(id) {
    const p = panes.get(id);
    if (!p) return;
    clearGuard(p);
    try { p.video.pause(); p.video.removeAttribute("src"); p.video.load(); } catch {}
    p.el.remove();
    panes.delete(id);
  }

  function selectPane(id) {
    if (!ws.lenses.includes(id) || ws.primary === id) return;
    ws = wsSetPrimary(ws, id);
    focusLens = ws.focused;
    for (const [lid, p] of panes) p.el.classList.toggle("sel", lid === id);
    updateConsole();
    commit();
    // Single mode shows only the primary lens, so its gap bands must follow.
    if (ws.mode === "single") { resetTailState(); loadGaps(); refreshDaysScope(); }
  }

  function focusPane(id) {
    if (!ws.lenses.includes(id)) return;
    ws = wsSetPrimary(ws, id);
    focusLens = id;
    if (ws.mode === "multi") {
      ws = wsSetDensity(ws, "focus");
      saveDensity("focus");
      root.dataset.density = ws.density;
    }
    renderPanes();
    commit();
    if (ws.mode === "single") { resetTailState(); loadGaps(); refreshDaysScope(); }
  }

  function renderStrip(main) {
    const strip = $("wsStrip");
    const list = activeLensObjs().filter((l) => !main || l.id !== main.id);
    strip.innerHTML = list.map((l) => {
      const p = panes.get(l.id);
      const st = p ? p.state : PANE.IDLE;
      return `<button class="sw-strip-btn" data-lens="${esc(l.id)}">
        <b>${esc(l.name)}</b><span class="sw-strip-state faint fs-12">${esc(STATE_TEXT[st] || st)}</span></button>`;
    }).join("");
    strip.querySelectorAll(".sw-strip-btn").forEach((b) => {
      b.onclick = () => focusPane(b.dataset.lens);
    });
  }

  // Move existing pane elements into the active layout. Nothing here sets
  // video.src: layout/density/focus/mode changes keep every connection.
  function renderPanes() {
    root.dataset.mode = ws.mode;
    const active = activeLensObjs();
    const activeIds = new Set(active.map((l) => l.id));
    for (const [id] of [...panes]) {
      if (!ws.lenses.includes(id)) dropPane(id);
    }
    for (const l of active) if (!panes.has(l.id)) createPane(l);
    const all = $("wsAll"), focus = $("wsFocusBox"), strip = $("wsStrip"), park = $("wsPark");
    const focusMode = ws.mode === "multi" && ws.density === "focus";

    for (const [id, p] of panes) {
      if (activeIds.has(id)) continue;
      try { p.video.pause(); } catch {}
      if (p.el.parentNode !== park) park.appendChild(p.el);
    }

    if (ws.mode === "single") {
      const main = active[0];
      all.className = "sw-all hide";
      focus.classList.remove("hide");
      strip.classList.add("hide");
      strip.innerHTML = "";
      if (main) focus.appendChild(panes.get(main.id).el);
    } else if (focusMode) {
      const main = active.find((l) => l.id === ws.focused) || active[0];
      all.classList.add("hide");
      focus.classList.remove("hide");
      strip.classList.remove("hide");
      if (main) focus.appendChild(panes.get(main.id).el);
      for (const l of active) if (!main || l.id !== main.id) all.appendChild(panes.get(l.id).el);
      renderStrip(main);
    } else {
      all.classList.remove("hide");
      all.className = `sw-all sw-n${effectiveLayout(ws)}`;
      focus.classList.add("hide");
      strip.classList.add("hide");
      strip.innerHTML = "";
      for (const l of active) all.appendChild(panes.get(l.id).el);
    }

    for (const [id, p] of panes) {
      p.el.classList.toggle("sel", id === ws.primary);
      const zoom = p.el.querySelector(".sw-zoom");
      if (zoom) zoom.classList.toggle("hide", ws.mode === "single");
    }
    paintClock();
    updateConsole();
  }

  // ---------------- console / locate bar ----------------
  function activeStates() {
    return activeLenses(ws).map((id) => (panes.get(id) || {}).state || PANE.IDLE);
  }

  function updateStatus() {
    updateConsole();
    if (locVisible) {
      paintLocate();
      scheduleLocateHide();
    }
  }

  function updateConsole() {
    const c = locateCounts(activeStates());
    $("wsLensCount").textContent = String(ws.lenses.length);
    const lensSel = $("wsLensSel");
    if (lensSel) {
      lensSel.classList.toggle("hide", ws.mode !== "single");
      if (lensSel.value !== ws.primary) lensSel.value = ws.primary;
    }
    const lay = $("wsLayout");
    lay.value = String(effectiveLayout(ws));
    lay.disabled = ws.mode === "single";
    lay.classList.toggle("hide", ws.mode === "single");
    const focusBtn = $("wsFocus");
    focusBtn.classList.toggle("hide", ws.mode === "single");
    focusBtn.textContent = ws.density === "focus" ? "返回同屏" : "聚焦";
    $("wsDensity").classList.toggle("hide", ws.mode === "single");
    paintModeSeg();
    paintDensitySeg();
    const loc = $("wsLocState");
    let t, cls;
    if (c.loading) { t = `正在加载 ${c.loading} 路`; cls = "warn"; }
    else if (c.failed) { t = `失败 ${c.failed} 路`; cls = "err"; }
    else if (c.unsupported) { t = `编码不支持 ${c.unsupported} 路`; cls = "warn"; }
    else if (c.tail) { t = `已到录像末尾 ${c.tail} 路`; cls = ""; }
    else if (c.gap) { t = `空档/无录像 ${c.gap} 路`; cls = c.ready ? "ok" : ""; }
    else { t = `已就绪 ${c.ready} 路`; cls = "ok"; }
    loc.textContent = t;
    loc.className = "badge " + cls;
    $("wsHeadDay").textContent = ws.day;
    if ($("wsDate").value !== ws.day) $("wsDate").value = ws.day;
    $("wsPlay").innerHTML = playing ? icon("pause") + "暂停" : icon("play") + "播放";
    updateTimelineHeader();
    paintNeighborButtons();
    paintLocate();
  }

  function paintLocate() {
    if (!locVisible) return;
    const t = dragMs != null ? dragMs : clock;
    $("wsLocTime").textContent = fmtHMS(t);
    const c = locateCounts(activeStates());
    const parts = [];
    if (c.loading) parts.push(`正在加载 ${c.loading} 路`);
    parts.push(`已就绪 ${c.ready} 路`);
    if (c.gap) parts.push(`空档/无录像 ${c.gap} 路`);
    if (c.tail) parts.push(`已到录像末尾 ${c.tail} 路`);
    if (c.unsupported) parts.push(`编码不支持 ${c.unsupported} 路`);
    if (c.failed) parts.push(`失败 ${c.failed} 路`);
    $("wsLocCounts").textContent = parts.join(" · ");
    $("wsLocPlay").disabled = c.ready === 0;
  }

  function showLocate() {
    locVisible = true;
    $("wsLocBar").classList.remove("hide");
    paintLocate();
    scheduleLocateHide();
  }

  function scheduleLocateHide() {
    if (locTimer) clearTimeout(locTimer);
    locTimer = 0;
    const c = locateCounts(activeStates());
    if (c.loading > 0) return; // stay until every pane settles
    locTimer = setTimeout(() => {
      locTimer = 0;
      if (statesOpen) return;
      locVisible = false;
      $("wsLocBar").classList.add("hide");
    }, 5000);
  }

  function renderStates() {
    const box = $("wsStates");
    box.classList.toggle("hide", !statesOpen);
    if (!statesOpen) return;
    const rows = activeLensObjs().map((l) => {
      const p = panes.get(l.id);
      const st = p ? p.state : PANE.IDLE;
      const ps = coord.panes.get(l.id) || {};
      const why = ps.error || ps.reason || "";
      return `<span class="chip"><b>${esc(l.name)}</b> ${esc(STATE_TEXT[st] || st)}${why ? ` <span class="faint">${esc(why)}</span>` : ""}</span>`;
    });
    box.innerHTML = `<div class="card ws-states-card"><div class="chips">${rows.join("")}</div></div>`;
  }

  // ---------------- clock / pane captions ----------------
  function paintClock() {
    const t = dragMs != null ? dragMs : clock;
    $("wsNow").textContent = dayKey(t) === ws.day ? fmtHMS(t) : fmtT(t);
    const ti = $("wsTime");
    if (ti && document.activeElement !== ti) {
      const d = new Date(t);
      ti.value = `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
    }
    for (const p of panes.values()) if (p.setClock) p.setClock(t);
    paintPaneActual();
  }

  function paintPaneActual() {
    for (const l of activeLensObjs()) {
      const p = panes.get(l.id);
      if (!p) continue;
      const v = p.video;
      const ps = coord.panes.get(l.id);
      const ready = v.readyState >= 2 && v.videoWidth > 0;
      const ct = ready ? v.currentTime : NaN;
      const baseMS = ps ? ps.baseMS : 0;
      const wall = ready && baseMS ? baseMS + ct * 1000 : NaN;
      if (p.actualEl) p.actualEl.textContent = Number.isFinite(wall) ? (dayKey(wall) === ws.day ? fmtHMS(wall) : fmtT(wall)) : "";
      if (p.driftEl) {
        const info = driftInfo({ state: p.state, baseMS, currentTime: ct, clockMS: clock, ready });
        p.driftEl.textContent = info.label;
        p.driftEl.className = "sw-drift faint fs-12 " + (info.kind === "ok" ? "ok" : info.kind === "pending" ? "" : "warn");
      }
    }
  }

  // ---------------- media plumbing ----------------
  function segURL(lens, seg, offsetSec, height) {
    const h = height == null ? playHeight : height;
    const base = mediaURL("/media/" + seg.id);
    if (codecFamily(seg.codec) === "h264") return base;
    if (!h) return base;
    return base + "&codec=h264&h=" + h + "&from=" + Math.max(0, offsetSec).toFixed(2);
  }

  function clearGuard(p) {
    if (p.guard) { clearTimeout(p.guard); p.guard = 0; }
  }

  function filterReason(reason, lens) {
    if (reason === "policy_idle") return "该时刻没有保存录像：按智能录像规则未触发（策略结果）";
    if (reason === "schedule") return "该时刻处于录像计划之外，没有保存录像";
    // A day that has segments must never be reported as "this lens has no
    // recording today" just because the cursor sits outside a segment.
    if (lens && coord.segmentsOf(lens).length) return "该时刻没有此镜头录像";
    return "该镜头当天没有录像";
  }

  // ---------------- live tail (Round 69 A1/A2) ----------------
  const TAIL_POLL_MS = 10000;
  let tailBusy = false;
  let tailAbort = null;
  let tailSeq = 0;
  let tailTimer = 0;
  let tailMeta = new Map();   // lens -> {status, lastSuccessMS, lastAttemptMS, error, newCount}
  let tailStates = new Map(); // lens -> {states, at} from /api/diagnostics/lens-states
  let tailStatesAbort = null;
  let tailStatesSeq = 0;
  let tailStatesAt = 0;

  function tailMetaOf(lens) {
    let m = tailMeta.get(lens);
    if (!m) {
      m = { status: "idle", lastSuccessMS: 0, lastAttemptMS: 0, error: "", newCount: 0 };
      tailMeta.set(lens, m);
    }
    return m;
  }

  function tailEvidenceFor(lens) {
    const list = coord.segmentsOf(lens);
    const last = list.length ? list[list.length - 1] : null;
    const st = tailStates.get(lens);
    return classifyTailEvidence({
      gaps: gapsByLens.get(lens) || [],
      states: st ? st.states : [],
      lastEndMS: last ? last.end_ms : 0,
      nowMS: Date.now(),
    });
  }

  // tailTextFor is the single wording source for the two different tails: a
  // historical day is finished (never "waiting"), today waits for the index.
  function tailTextFor(lens) {
    const list = coord.segmentsOf(lens);
    const last = list.length ? list[list.length - 1] : null;
    const range = last ? "（" + fmtHMS(last.start_ms) + "–" + fmtHMS(last.end_ms) + "）" : "";
    if (tailPhase(ws.day, todayKey()) !== TAIL_PHASE.TODAY_TAIL) {
      return "已到该日最后一段录像" + range;
    }
    const meta = tailMetaOf(lens);
    const parts = ["今日录像已到已索引的最后一段" + range, "等待新录像索引", tailEvidenceFor(lens).text];
    if (last) parts.push("最近已索引 " + fmtHMS(last.end_ms));
    parts.push("最近成功刷新 " + (meta.lastSuccessMS ? fmtHMS(meta.lastSuccessMS) : "尚未刷新"));
    if (meta.status === "checking") parts.push("刷新中…");
    else if (meta.status === "new") parts.push("已有新段");
    else if (meta.status === "none") parts.push("暂无新段");
    else if (meta.status === "error") parts.push("刷新失败（" + (meta.error || "请求失败") + "），保留旧数据");
    return parts.join(" · ");
  }

  function uncoveredText(lens, state, a) {
    if (state === PANE.AFTER_LAST) return tailTextFor(lens);
    if (state === PANE.BEFORE_FIRST) {
      const next = a && a.next;
      return next ? "该日录像从 " + fmtHMS(next.start_ms) + " 开始" : "该日录像还没有开始";
    }
    if (state === PANE.GAP) return "该时刻没有此镜头录像（空档约 " + fmtDur((a && a.gapMS) || 0) + "）";
    return filterReason(a && a.reason, lens);
  }

  function tailNeedsPoll() {
    if (disposed) return false;
    if (ws.day !== todayKey()) return false;
    if (document.visibilityState !== "visible") return false;
    return activeLenses(ws).some((id) => {
      const p = panes.get(id);
      return p && p.state === PANE.AFTER_LAST;
    });
  }

  function scheduleTailPoll() {
    if (tailTimer || disposed) return;
    if (!tailNeedsPoll()) return;
    tailTimer = setTimeout(() => {
      tailTimer = 0;
      if (disposed || !tailNeedsPoll()) return;
      refreshTailSegments(false);
    }, TAIL_POLL_MS);
  }

  function stopTailPoll() {
    if (tailTimer) { clearTimeout(tailTimer); tailTimer = 0; }
  }

  function cancelTailRefresh() {
    tailSeq++;
    if (tailAbort) { try { tailAbort.abort(); } catch {} tailAbort = null; }
    tailBusy = false;
    stopTailPoll();
  }

  function resetTailState() {
    cancelTailRefresh();
    tailMeta = new Map();
    tailStates = new Map();
    tailStatesSeq++;
    if (tailStatesAbort) { try { tailStatesAbort.abort(); } catch {} tailStatesAbort = null; }
    tailStatesAt = 0;
  }

  function paintTailNotes() {
    for (const [id, p] of panes) {
      if (p.state !== PANE.AFTER_LAST) continue;
      p.refreshTailNote();
    }
    updateTimelineHeader();
  }

  function paintTailControls() {
    for (const [id, p] of panes) {
      if (p.state !== PANE.AFTER_LAST) continue;
      const phase = tailPhase(ws.day, todayKey());
      p.setTailButtons(phase === TAIL_PHASE.HISTORICAL_END ? nextRecordedDay() : "");
      p.refreshTailNote();
    }
    updateTimelineHeader();
  }

  function updateTimelineHeader() {
    const tailEl = $("wsTlTail");
    if (tailEl) {
      const p = panes.get(ws.primary);
      const segs = coord.segmentsOf(ws.primary);
      let txt = "";
      if (p && p.state === PANE.AFTER_LAST) {
        txt = tailTextFor(ws.primary);
      } else if (segs.length) {
        const last = segs[segs.length - 1];
        txt = `共 ${segs.length} 段 · 至 ${fmtHM(last.end_ms)}`;
      } else {
        txt = "当天暂无录像";
      }
      tailEl.textContent = txt;
      tailEl.title = txt;
    }
    const evCountEl = $("wsEventCount");
    if (evCountEl) evCountEl.textContent = String((coord.events || []).length);
  }

  // Round 69 (A1): the "下一录像日" action keeps the active lens scope and the
  // event source context, and only targets a day the server proved to have
  // recordings (never a future day).
  function goNextRecordedDay(nd) {
    const d = normDay(nd);
    if (!d || d <= ws.day || d >= todayKey()) return;
    setDay(d, { landAtFirst: true });
  }

  function nextRecordedDay() {
    if (!scopeDaysLoaded || scopeDaysError) return "";
    if (scopeDaysKey !== currentScopeKey()) return "";
    const keys = recordedDayKeys(scopeDays);
    if (!keys.length) return "";
    // The scoped list is bounded: if the current day is older than the oldest
    // loaded day, a closer recorded day may exist in the unloaded range — do
    // not guess.
    if (ws.day < keys[0]) return "";
    const today = todayKey();
    const later = keys.filter((k) => k > ws.day && k < today);
    return later.length ? later[0] : "";
  }

  async function loadTailStates(force) {
    if (disposed || ws.day !== todayKey()) return;
    const ids = activeLenses(ws).filter((id) => {
      const p = panes.get(id);
      return p && p.state === PANE.AFTER_LAST;
    });
    if (!ids.length) return;
    if (tailStatesAbort && !tailStatesAbort.signal.aborted) return; // one in flight
    const now = Date.now();
    if (!force && now - tailStatesAt < 15000 && ids.every((id) => tailStates.has(id))) return;
    if (tailStatesAbort) { try { tailStatesAbort.abort(); } catch {} }
    tailStatesAbort = new AbortController();
    const sig = tailStatesAbort.signal;
    const my = ++tailStatesSeq;
    const dayAtStart = ws.day;
    await Promise.all(ids.map(async (id) => {
      try {
        // ListLensStateEvents orders at_ms ASC LIMIT n: ask only for the tail
        // window so a busy day cannot push the current state out of the page.
        const list = coord.segmentsOf(id);
        const last = list.length ? list[list.length - 1] : null;
        const since = Math.max(from, (last ? last.end_ms : from) - 10 * 60 * 1000);
        const until = Math.min(to, Date.now() + 60 * 1000);
        const res = await api.lensStates(id, since, Math.max(since + 1, until), 100, { signal: sig, timeout: 15000 });
        if (disposed || my !== tailStatesSeq || ws.day !== dayAtStart) return;
        tailStates.set(id, { states: (res && res.states) || [], at: Date.now() });
      } catch (e) { /* keep the evidence we already had; never infer a cause */ }
    }));
    if (my !== tailStatesSeq) return;
    tailStatesAbort = null;
    if (disposed) return;
    tailStatesAt = Date.now();
    paintTailNotes();
  }

  // Round 68 (KJ-R67-010) / Round 69 (C3): the browser cannot decode HEVC and
  // the original stream was requested — switch THIS pane to the 720p
  // transcode. Other panes keep their own stream and are not reopened.
  function useTranscodeForHEVC(lens) {
    const id = lens || ws.primary;
    const p = panes.get(id);
    if (!p) return;
    p.forceHeight = 720;
    toast("已把本镜头设为 720p 转码播放（其它镜头画质不变）", "", 2800);
    const a = coord.planLens(id, clock);
    if (a) applyAction(a);
    paintClock();
    paintTimeline();
    updateConsole();
  }

  // Round 69 (A2): re-read the day's segment index while today's tail waits.
  // Single-flight, abortable, generation-checked; it only ever touches the
  // segments map and the panes that are waiting at the tail.
  async function refreshTailSegments(manual) {
    if (disposed) return;
    if (tailBusy) {
      if (manual) toast("正在刷新新段…", "", 1600);
      else scheduleTailPoll();
      return;
    }
    if (ws.day !== todayKey()) {
      if (manual) toast("历史日期不会自动刷新新段", "", 2200);
      return;
    }
    if (!manual && document.visibilityState !== "visible") return;
    const active = activeLenses(ws);
    if (!active.length) return;
    const my = ++tailSeq;
    tailAbort = new AbortController();
    const sig = tailAbort.signal;
    const dayAtStart = ws.day;
    const scopeAtStart = active.join("|");
    tailBusy = true;
    for (const id of active) tailMetaOf(id).status = "checking";
    paintTailNotes();
    const results = new Map();
    try {
      await Promise.all(active.map(async (id) => {
        for (let attempt = 0; attempt < 2; attempt++) {
          try {
            const res = await api("/api/recordings?lens=" + encodeURIComponent(id) + "&from=" + from + "&to=" + to + "&limit=2000", { signal: sig, timeout: 20000 });
            results.set(id, { ok: true, segs: (res && res.segments) || [] });
            return;
          } catch (e) {
            if (e && e.code === "aborted") return;
            if (attempt === 1) results.set(id, { ok: false, err: e });
          }
        }
      }));
    } finally {
      if (tailSeq === my) { tailBusy = false; tailAbort = null; }
    }
    if (disposed || my !== tailSeq) return;
    if (ws.day !== dayAtStart || ws.day !== todayKey() || activeLenses(ws).join("|") !== scopeAtStart) {
      for (const id of active) {
        const m = tailMetaOf(id);
        if (m.status === "checking") m.status = "idle";
      }
      paintTailNotes();
      return;
    }
    const now = Date.now();
    let changed = false;
    let failed = 0;
    const failedNames = [];
    for (const id of active) {
      const r = results.get(id);
      const m = tailMetaOf(id);
      if (m.status === "checking") m.status = "idle";
      if (!r) continue;
      m.lastAttemptMS = now;
      if (!r.ok) {
        failed++;
        const l = lenses.find((x) => x.id === id) || { id, name: id };
        failedNames.push(l.name || id);
        m.status = "error";
        m.error = (r.err && r.err.message) || "请求失败";
        continue;
      }
      const old = segmentsByLens.get(id) || [];
      const diff = segmentIndexDiff(old, r.segs);
      if (diff.changed) {
        changed = true;
        segmentsByLens.set(id, r.segs);
        coord.setSegments(id, r.segs);
        m.newCount = (diff.added || 0) + (diff.modified || 0);
      }
      m.status = diff.changed ? "new" : "none";
      m.error = "";
      m.lastSuccessMS = now;
    }
    if (changed) {
      updateTodayDayCount(failed === 0 && active.every((id) => !dayErrors.has(id)));
      loadGaps();
      loadScopeDays(true);
    }
    paintTailNotes();
    if (changed && (manual || playing)) advanceTailPanes();
    if (manual) {
      if (failed && changed) toast("已有新段；部分镜头刷新失败：" + failedNames.join("、") + "（保留旧数据）", "warn", 3600);
      else if (failed) toast("刷新失败：" + failedNames.join("、") + "（保留旧数据）", "err", 3600);
      else if (changed) toast("已有新段", "", 2400);
      else toast("暂无新段", "", 2400);
    }
    if (changed || failed) loadTailStates();
    scheduleTailPoll();
  }

  // advanceTailPanes continues only the panes that were waiting at the tail,
  // and only when the user is waiting (playing) or asked for the refresh. It
  // never calls jumpTo() for the whole wall, so playing panes are not reopened.
  function advanceTailPanes() {
    const active = activeLenses(ws);
    const tails = active.filter((id) => {
      const p = panes.get(id);
      return p && p.state === PANE.AFTER_LAST;
    });
    if (!tails.length) return;
    const othersBusy = active.some((id) => {
      if (tails.includes(id)) return false;
      const p = panes.get(id);
      return p && isReadyState(p.state);
    });
    const lead = tails.includes(ws.primary) ? ws.primary : tails[0];
    const list = coord.segmentsOf(lead);
    if (!list.length) return;
    let target = null;
    if (coord.segAt(lead, clock)) target = clock;
    else {
      const next = list.find((s) => s.start_ms > clock);
      const last = list[list.length - 1];
      if (next) target = next.start_ms;
      else if (clock >= last.start_ms) target = Math.max(last.start_ms, Math.min(to - 1, last.end_ms - 1500));
    }
    if (target == null) return;
    const moved = Math.abs(target - clock) > 1;
    if (moved && othersBusy) {
      // Another pane is actively playing: do not pull the master clock away
      // from it. The tail pane keeps the "已有新段" note.
      paintTailNotes();
      return;
    }
    if (moved) {
      clock = Math.min(Math.max(target, from), to - 1);
      ws = wsSetCursor(ws, clock);
      coord.setClock(clock);
    }
    for (const id of tails) {
      const a = coord.planLens(id, clock);
      if (a) applyAction(a);
    }
    paintClock();
    paintTimeline();
    updateConsole();
    if (moved) commit();
  }

  function applyAction(a) {
    const l = lenses.find((x) => x.id === a.lens) || { id: a.lens, name: a.lens };
    const p = panes.get(a.lens);
    if (!p) return;
    const ps = coord.panes.get(a.lens);
    if (!coord.apply(a)) return;
    if (a.kind === "none") {
      clearGuard(p);
      p.pending = null;
      try { p.video.pause(); p.video.removeAttribute("src"); p.video.load(); } catch {}
      p.srcKey = "";
      p.setCaption("");
      // Round 69 (A1): one wording source per uncovered state — historical
      // end, today's live tail, before-first, inter-segment gap, no recording.
      p.setState(a.state, uncoveredText(a.lens, a.state, a));
      return;
    }
    const seg = a.segment;
    const offsetMS = a.mediaMS;
    const offsetSec = offsetMS / 1000;
    const family = codecFamily(seg.codec);
    const transcoded = family !== "h264";
    const height = p.forceHeight != null ? p.forceHeight : playHeight;
    if (transcoded && !height && family === "hevc" && hevcSupport(p.video) === "unsupported") {
      // KJ-R67-010 + Round 69 (C3): only a HEVC-family stream on a browser
      // that answered "unsupported" is a capability state. "unknown" tries the
      // stream and reports an ordinary read failure if it does not play.
      clearGuard(p);
      p.pending = null;
      p.srcKey = "";
      try { p.video.pause(); p.video.removeAttribute("src"); p.video.load(); } catch {}
      p.setCaption("");
      p.setState(PANE.UNSUPPORTED, "当前浏览器不支持 HEVC 编码，请换用支持 HEVC 的浏览器，或在画质中选择 720p 转码");
      return;
    }
    const url = transcoded ? segURL(a.lens, seg, offsetSec, height) : segURL(a.lens, seg, 0, height);
    const seekSec = transcoded ? 0 : offsetSec;
    const baseMS = transcoded ? seg.start_ms + offsetMS : seg.start_ms;
    const key = `${url}|${Math.floor(offsetSec)}`;
    const curSrc = p.video.getAttribute("src");
    const hasMedia = !!(p.srcKey && curSrc === url && p.video.readyState >= 1);
    const wallNow = p.video.readyState >= 2 && ps && ps.baseMS ? ps.baseMS + p.video.currentTime * 1000 : NaN;

    // A transcoded stream cannot seek: if it is already playing close to the
    // new clock, keep the stream instead of reopening the same segment.
    if (a.kind === "seek" && transcoded && p.state === PANE.PLAYING && Number.isFinite(wallNow) && Math.abs(wallNow - clock) <= DRIFT_MS) {
      p.pending = { gen: a.gen, seg, baseMS: ps.baseMS || baseMS, seekSec: 0, lens: a.lens };
      coord.markLoaded(a.lens, a.gen, true);
      p.setState(PANE.PLAYING, "播放中");
      return;
    }

    if (hasMedia && (p.srcKey === key || !transcoded)) {
      // The element already holds the right media: only move the playhead.
      if (ps) ps.baseMS = baseMS;
      p.pending = { gen: a.gen, seg, baseMS, seekSec, lens: a.lens };
      p.setCaption(`${fmtHM(seg.start_ms)}–${fmtHM(seg.end_ms)}`);
      if (!transcoded && Math.abs(p.video.currentTime - offsetSec) > 0.05) {
        try { p.video.currentTime = offsetSec; } catch { openMedia(p, l, a, url, seg, seekSec, baseMS, transcoded, key); return; }
      }
      coord.markLoaded(a.lens, a.gen, playing);
      p.setState(playing ? PANE.PLAYING : PANE.READY, playing ? "播放中" : "已就绪");
      if (playing) p.video.play().catch(() => {});
      return;
    }

    if (a.kind === "seek" && !transcoded && p.srcKey && curSrc) {
      // Same h264 segment, different offset: seek in place.
      if (ps) ps.baseMS = baseMS;
      p.pending = { gen: a.gen, seg, baseMS, seekSec: offsetSec, lens: a.lens };
      p.setCaption(`${fmtHM(seg.start_ms)}–${fmtHM(seg.end_ms)}`);
      try { p.video.currentTime = offsetSec; } catch {}
      coord.markLoaded(a.lens, a.gen, playing);
      p.setState(playing ? PANE.PLAYING : PANE.PAUSED, playing ? "播放中" : "已暂停");
      if (playing) p.video.play().catch(() => {});
      return;
    }

    openMedia(p, l, a, url, seg, seekSec, baseMS, transcoded, key);
  }

  function openMedia(p, l, a, url, seg, seekSec, baseMS, transcoded, key) {
    if (key === p.srcKey && p.pending && p.video.getAttribute("src") === url) return; // same request in flight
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

  // ---------------- jumping / clock ----------------
  function jumpTo(ms, opts = {}) {
    const clamped = Math.min(Math.max(Number(ms) || 0, from), to - 1);
    clock = clamped;
    ws = wsSetCursor(ws, clamped);
    coord.setClock(clock);
    keepClockInView();
    const actions = coord.plan(clock);
    for (const a of actions) applyAction(a);
    paintClock();
    paintTimeline();
    updateConsole();
    scheduleNeighborsFetch();
    if (opts.locate) showLocate();
    if (opts.commit !== false) commit();
  }

  function setPlaying(on) {
    playing = !!on;
    ws = wsSetPlayState(ws, playing ? WS_PLAY.PLAYING : WS_PLAY.PAUSED);
    $("wsPlay").innerHTML = playing ? icon("pause") + "暂停" : icon("play") + "播放";
    const active = activeLensObjs();
    if (playing) {
      let needPlan = false;
      for (const l of active) {
        const p = panes.get(l.id);
        if (!p) continue;
        if (p.state === PANE.IDLE) { needPlan = true; continue; }
        if (isReadyState(p.state) || p.state === PANE.LOADING) p.video.play().catch(() => {});
      }
      if (needPlan) jumpTo(clock);
      lastTick = performance.now();
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(tick);
      if (locVisible) scheduleLocateHide();
    } else {
      cancelAnimationFrame(raf);
      raf = 0;
      for (const p of panes.values()) { try { p.video.pause(); } catch {} }
      ws = wsSetCursor(ws, clock);
      commit();
    }
    updateConsole();
  }

  function tick(now) {
    if (disposed) return;
    raf = requestAnimationFrame(tick);
    if (!playing) return;
    const dt = Math.max(0, now - lastTick);
    lastTick = now;
    // Round 69 (A1): let the wall clock reach the day's exclusive end so a
    // historical day whose last segment crosses midnight still lands on the
    // day-end tail (coordinator.segAt treats ms >= to as outside the day).
    clock = Math.min(to, clock + dt * speed);
    coord.setClock(clock);

    // Drift correction: only a pane whose wall clock is off gets moved.
    const times = new Map();
    for (const [lens, p] of panes) times.set(lens, p.video.currentTime);
    for (const d of coord.drifting(clock, times)) {
      const p = panes.get(d.lens);
      if (!p) continue;
      const ps = coord.panes.get(d.lens);
      const seg = coord.segAt(d.lens, clock);
      if (seg) {
        if (ps) ps.baseMS = seg.start_ms;
        if (codecFamily(seg.codec) !== "h264") {
          const offsetSec = Math.max(0, (clock - seg.start_ms) / 1000);
          const url = segURL(d.lens, seg, offsetSec, p.forceHeight != null ? p.forceHeight : playHeight);
          clearGuard(p);
          p.pending = { gen: ps ? ps.gen : 0, seg, baseMS: seg.start_ms, seekSec: 0, lens: d.lens };
          p.srcKey = `${url}|${Math.floor(offsetSec)}`;
          p.setCaption(`${fmtHM(seg.start_ms)}–${fmtHM(seg.end_ms)}`);
          p.setState(PANE.LOADING, "转码加载中…");
          p.video.src = url;
          p.video.load();
          if (playing) p.video.play().catch(() => {});
        } else {
          try { p.video.currentTime = Math.max(0, (clock - seg.start_ms) / 1000); } catch {}
        }
      } else {
        const a = coord.planLens(d.lens, clock);
        if (a) applyAction(a);
      }
    }

    // Segment end / gap crossing: re-plan the wall at the master clock. A pane
    // that simply becomes covered again (new segment, before-first) is
    // re-planned on its own so the other panes keep their media.
    let replanAll = false;
    for (const lens of activeLenses(ws)) {
      const p = panes.get(lens);
      if (!p) continue;
      const ps = coord.panes.get(lens);
      if (!ps) continue;
      const segNow = coord.segAt(lens, clock);
      if ((p.state === PANE.GAP || p.state === PANE.NO_RECORDING || p.state === PANE.AFTER_LAST || p.state === PANE.BEFORE_FIRST || p.state === PANE.IDLE) && segNow) {
        const a = coord.planLens(lens, clock);
        if (a) applyAction(a);
        continue;
      }
      if ((p.state === PANE.PLAYING || p.state === PANE.READY) && ps.seg) {
        const dur = (ps.seg.end_ms - ps.seg.start_ms) / 1000;
        if (p.video.ended || (dur > 0 && p.video.currentTime >= dur - 0.05)) {
          const next = coord.nextSegment(lens, clock);
          const after = Math.max(clock, ps.seg.end_ms + 1);
          if (next && next.start_ms - after <= 5000) clock = next.start_ms;
          else clock = after;
          clock = Math.min(to, clock);
          replanAll = true;
          break;
        }
      }
    }
    if (replanAll) {
      coord.setClock(clock);
      const actions = coord.plan(clock);
      for (const a of actions) applyAction(a);
    }

    paintClock();
    paintTimeline();
    if (locVisible) {
      const half = Math.floor(clock / 500);
      if (half !== lastLocHalf) { lastLocHalf = half; paintLocate(); }
    }
  }

  // ---------------- neighbors (prev/next segment via /api/recordings/neighbors) ----------------
  function localNeighborFor(lens, t) {
    const list = coord.segmentsOf(lens);
    if (!list.length) return { prev: null, next: null };
    const cur = coord.segAt(lens, t);
    if (cur) {
      const idx = list.indexOf(cur);
      return {
        prev: idx > 0 ? list[idx - 1] : null,
        next: idx >= 0 && idx + 1 < list.length ? list[idx + 1] : null,
      };
    }
    let prev = null, next = null;
    for (const s of list) {
      if (s.end_ms <= t) prev = s;
      else if (s.start_ms >= t && !next) next = s;
    }
    return { prev, next };
  }

  function effectiveNeighbors() {
    const local = localNeighborFor(ws.primary, clock);
    if (neighborInfo.lens === ws.primary && Math.abs(neighborInfo.t - clock) < 60000 && !neighborInfo.error) {
      return {
        prev: neighborInfo.prev || local.prev,
        next: neighborInfo.next || local.next,
      };
    }
    return local;
  }

  function paintNeighborButtons() {
    const pb = $("wsPrevSeg"), nb = $("wsNextSeg");
    if (!pb || !nb) return;
    const eff = effectiveNeighbors();
    const busy = stepSegBusy;
    pb.disabled = busy || (!eff.prev && !neighborInfo.loading);
    nb.disabled = busy || (!eff.next && !neighborInfo.loading);
    pb.title = eff.prev
      ? `上一录像段：${fmtT(eff.prev.start_ms)}`
      : "前面没有更早的录像段";
    nb.title = eff.next
      ? `下一录像段：${fmtT(eff.next.start_ms)}`
      : "后面没有更晚的录像段";
  }

  async function fetchNeighbors(lens, t) {
    if (!lens) return null;
    if (neighborAbort) { try { neighborAbort.abort(); } catch {} }
    neighborAbort = new AbortController();
    const my = ++neighborSeq;
    neighborInfo = { ...neighborInfo, lens, t, loading: true, error: "" };
    paintNeighborButtons();
    try {
      const res = await api(`/api/recordings/neighbors?lens=${encodeURIComponent(lens)}&t=${Math.round(t)}`, {
        signal: neighborAbort.signal,
        timeout: 12000,
      });
      if (disposed || my !== neighborSeq) return null;
      neighborInfo = {
        lens,
        t,
        prev: (res && res.prev) || null,
        next: (res && res.next) || null,
        loading: false,
        error: "",
      };
      paintNeighborButtons();
      return neighborInfo;
    } catch (e) {
      if (e && e.code === "aborted") return null;
      if (disposed || my !== neighborSeq) return null;
      neighborInfo = { lens, t, prev: null, next: null, loading: false, error: (e && e.message) || "查询失败" };
      paintNeighborButtons();
      return null;
    }
  }

  function scheduleNeighborsFetch() {
    if (neighborTimer) clearTimeout(neighborTimer);
    neighborTimer = setTimeout(() => {
      neighborTimer = 0;
      if (disposed) return;
      fetchNeighbors(ws.primary, clock);
    }, 280);
  }

  async function stepSegment(dir) {
    if (stepSegBusy) return;
    const lens = ws.primary;
    if (!lens) return;
    stepSegBusy = true;
    paintNeighborButtons();
    try {
      const res = await fetchNeighbors(lens, clock);
      const local = localNeighborFor(lens, clock);
      let target = dir < 0
        ? ((res && res.prev) || local.prev)
        : ((res && res.next) || local.next);
      // If `t` is right at the start/end boundary of the current segment,
      // /api/recordings/neighbors (end_ms <= t / start_ms >= t) can return the
      // same segment; advance to the strictly earlier/later segment.
      const cur = coord.segAt(lens, clock);
      if (target && cur && target.id === cur.id) {
        target = dir < 0 ? local.prev : local.next;
        if (!target && dir < 0 && cur.start_ms > 0) {
          const alt = await fetchNeighbors(lens, cur.start_ms - 1);
          target = (alt && alt.prev) || null;
        } else if (!target && dir > 0 && cur.end_ms > 0) {
          const alt = await fetchNeighbors(lens, cur.end_ms + 1);
          target = (alt && alt.next) || null;
        }
      }
      if (!target) {
        toast(dir > 0 ? "后面没有录像段了" : "前面没有录像段了", "", 2000);
        return;
      }
      const targetDay = dayKey(target.start_ms);
      if (targetDay !== ws.day) {
        ws = wsSetDay(ws, targetDay);
        clock = target.start_ms;
        ws = wsSetCursor(ws, clock);
        coord.setClock(clock);
        resetTailState();
        commit();
        await loadDay();
        return;
      }
      jumpTo(target.start_ms, { locate: true });
    } finally {
      stepSegBusy = false;
      paintNeighborButtons();
    }
  }

  // ---------------- timeline ----------------
  const ROW_H = 34;

  function applyZoomPreset(key, centerMs) {
    const preset = ZOOM_PRESETS.find((z) => z.key === key) || ZOOM_PRESETS[0];
    tlZoomKey = preset.key;
    const full = Math.max(60e3, to - from);
    if (preset.ms >= full) {
      viewFrom = from;
      viewTo = to;
    } else {
      const anchor = Number.isFinite(centerMs) ? centerMs : clock;
      let vf = anchor - preset.ms / 2;
      let vt = vf + preset.ms;
      if (vf < from) { vf = from; vt = from + preset.ms; }
      if (vt > to) { vt = to; vf = to - preset.ms; }
      viewFrom = vf;
      viewTo = vt;
    }
    const seg = $("wsZoom");
    if (seg) {
      seg.querySelectorAll("button[data-zoom]").forEach((b) => {
        const on = b.dataset.zoom === tlZoomKey;
        b.classList.toggle("on", on);
        b.setAttribute("aria-pressed", on ? "true" : "false");
      });
    }
    paintTimeline();
  }

  function keepClockInView() {
    if (tlZoomKey === "24h") {
      viewFrom = from;
      viewTo = to;
      return;
    }
    const span = viewTo - viewFrom;
    if (clock < viewFrom || clock > viewTo) {
      let vf = clock - span / 2;
      let vt = vf + span;
      if (vf < from) { vf = from; vt = from + span; }
      if (vt > to) { vt = to; vf = to - span; }
      viewFrom = vf;
      viewTo = vt;
    }
  }

  function timeAt(clientX) {
    const r = canvas.getBoundingClientRect();
    const frac = Math.min(1, Math.max(0, (clientX - r.left) / Math.max(1, r.width)));
    return Math.round(viewFrom + frac * (viewTo - viewFrom));
  }

  function paintTimeline() {
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const w = Math.max(260, canvas.clientWidth || 800);
    const rows = activeLensObjs();
    const h = 24 + rows.length * ROW_H + 8;
    if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
    }
    canvas.style.height = h + "px";
    ctx2d.setTransform(dpr, 0, 0, dpr, 0, 0);
    const P = themePalette();
    const cs = getComputedStyle(document.documentElement);
    const v = (n, f) => (cs.getPropertyValue(n) || f || "").trim();
    const span = Math.max(1, viewTo - viewFrom);
    const fullSpan = Math.max(1, to - from);
    const xOf = (ms) => ((ms - viewFrom) / span) * w;
    tlSize = { w, h };
    gapBands = [];
    eventDots = [];
    ctx2d.clearRect(0, 0, w, h);
    ctx2d.fillStyle = P.track;
    ctx2d.fillRect(0, 18, w, h - 18);

    // Adaptive ruler ticks for 24h / 6h / 1h / 15m zoom windows.
    const steps = [60e3, 300e3, 900e3, 1800e3, 3600e3, 2 * 3600e3, 3 * 3600e3, 6 * 3600e3];
    const pxPerMs = w / span;
    let step = steps[steps.length - 1];
    for (const st of steps) if (st * pxPerMs >= 64) { step = st; break; }
    const firstTick = Math.ceil(viewFrom / step) * step;
    ctx2d.font = "10px system-ui, sans-serif";
    for (let t = firstTick; t <= viewTo; t += step) {
      const x = Math.round(xOf(t)) + 0.5;
      ctx2d.fillStyle = P.chart ? P.chart.grid : P.tick;
      ctx2d.fillRect(x, 14, 1, h - 14);
      ctx2d.fillStyle = P.chart ? P.chart.axis : P.label;
      const lbl = step >= 3600e3 ? fmtHM(t) : fmtHMS(t);
      ctx2d.fillText(lbl, Math.min(Math.max(2, x - 14), Math.max(2, w - 42)), 11);
    }

    const names = new Map(lenses.map((l) => [l.id, l.name]));
    const evList = coord.events || [];
    rows.forEach((l, i) => {
      const y = 24 + i * ROW_H;
      ctx2d.font = "11px system-ui, sans-serif";
      ctx2d.fillStyle = v("--text-soft", P.playhead);
      ctx2d.fillText((names.get(l.id) || l.id).slice(0, 14), 4, y + 10);
      const segs = coord.segmentsOf(l.id);
      // Gaps are keyed by lens id: a gap on one lens is never read by another.
      const gaps = gapsByLens.get(l.id) || [];
      const total = segs.reduce((s, x) => s + Math.max(0, x.end_ms - x.start_ms), 0);
      const pct = Math.min(100, Math.round((total / fullSpan) * 100));
      ctx2d.fillStyle = v("--dim", P.label);
      ctx2d.fillText(`${pct}%${segs.length ? " · 至 " + fmtHM(segs[segs.length - 1].end_ms) : ""}${gaps.length ? " · 缺口 " + gaps.length + " 处" : ""}`, 4, y + 23);

      // Gap bands sit in the same track as segments; playable segments are
      // painted afterwards so playable spans can never be hidden by a gap.
      const light = dragMs != null;
      for (const g of gaps) {
        const gs = Number(g.start_ms) || 0, ge = Number(g.end_ms) || 0;
        if (!(ge > viewFrom && gs < viewTo)) continue;
        const x0 = xOf(Math.max(viewFrom, gs));
        const bw = Math.max(3, xOf(Math.min(viewTo, ge)) - x0);
        const k = gapKindOf(g.kind);
        const solid = v(k.tok, P.label);
        ctx2d.fillStyle = v(k.tok + "-bg", P.failed);
        ctx2d.fillRect(x0, y + 12, bw, 14);
        if (!light) drawGapPattern(ctx2d, x0, y + 12, bw, 14, k.pat, solid);
        ctx2d.strokeStyle = solid;
        ctx2d.lineWidth = 1;
        ctx2d.strokeRect(x0 + 0.5, y + 12.5, Math.max(1, bw - 1), 13);
        if (!light && bw >= 34) {
          ctx2d.font = "9px system-ui, sans-serif";
          const tw = ctx2d.measureText(k.label).width;
          if (bw >= tw + 10) {
            ctx2d.fillStyle = v(k.tok + "-ink", P.playhead);
            ctx2d.fillText(k.label, x0 + 4, y + 22.5);
          }
          ctx2d.font = "11px system-ui, sans-serif";
        }
        gapBands.push({ lens: l.id, span: g, x0, x1: x0 + bw, y0: y + 11, y1: y + 28 });
      }

      // Recorded segments
      ctx2d.fillStyle = P.segment;
      for (const s of segs) {
        if (!(s.end_ms > viewFrom && s.start_ms < viewTo)) continue;
        const x0 = xOf(Math.max(viewFrom, s.start_ms));
        const x1 = xOf(Math.min(viewTo, s.end_ms));
        ctx2d.fillRect(x0, y + 14, Math.max(1.5, x1 - x0), 8);
      }

      // Event markers along the top edge of this lens track
      for (const ev of evList) {
        if (ev.lens && ev.lens !== l.id) continue;
        const ts = Number(ev.start_ms) || 0;
        if (ts < viewFrom || ts > viewTo) continue;
        const ex = xOf(ts);
        ctx2d.fillStyle = colorOf(ev.type);
        ctx2d.beginPath();
        ctx2d.arc(ex, y + 7, 3.2, 0, Math.PI * 2);
        ctx2d.fill();
        eventDots.push({ ev, x: ex, y: y + 7, r: 7 });
      }

      const ps = coord.panes.get(l.id);
      if (ps && ps.seg && ps.seg.end_ms > viewFrom && ps.seg.start_ms < viewTo) {
        const sx0 = xOf(Math.max(viewFrom, ps.seg.start_ms));
        const sx1 = xOf(Math.min(viewTo, ps.seg.end_ms));
        ctx2d.strokeStyle = P.playhead;
        ctx2d.strokeRect(sx0 + 0.5, y + 13.5, Math.max(1, sx1 - sx0) - 1, 9);
      }
      ctx2d.strokeStyle = v("--line", P.tick);
      ctx2d.beginPath(); ctx2d.moveTo(0, y + ROW_H - 0.5); ctx2d.lineTo(w, y + ROW_H - 0.5); ctx2d.stroke();
    });

    const mark = dragMs != null ? dragMs : clock;
    if (mark >= viewFrom && mark <= viewTo) {
      const px = xOf(mark);
      ctx2d.fillStyle = P.playhead;
      ctx2d.fillRect(px - 0.5, 12, 1.5, h - 12);
      if (dragMs != null) {
        ctx2d.fillStyle = v("--accent", P.segment);
        ctx2d.fillRect(px - 0.5, 0, 1.5, 12);
      }
    }
  }

  let dragging = false;
  function gapAt(clientX, clientY) {
    if (!gapBands.length || !tlSize.w) return null;
    const r = canvas.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    const x = (clientX - r.left) * (tlSize.w / r.width);
    const y = (clientY - r.top) * (tlSize.h / r.height);
    for (let i = gapBands.length - 1; i >= 0; i--) {
      const b = gapBands[i];
      if (x >= b.x0 - 3 && x <= b.x1 + 3 && y >= b.y0 && y <= b.y1) return b;
    }
    return null;
  }
  function eventAt(clientX, clientY) {
    if (!eventDots.length || !tlSize.w) return null;
    const r = canvas.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    const x = (clientX - r.left) * (tlSize.w / r.width);
    const y = (clientY - r.top) * (tlSize.h / r.height);
    for (let i = eventDots.length - 1; i >= 0; i--) {
      const d = eventDots[i];
      if (Math.hypot(x - d.x, y - d.y) <= d.r) return d;
    }
    return null;
  }
  function startDrag(e) {
    dragging = true;
    try { canvas.setPointerCapture(e.pointerId); } catch {}
    dragMs = timeAt(e.clientX);
    locVisible = true;
    $("wsLocBar").classList.remove("hide");
    paintLocate();
    paintTimeline();
    paintClock();
  }
  canvas.addEventListener("pointerdown", (e) => {
    if (e.pointerType === "mouse" && e.button !== 0) return;
    const evHit = eventAt(e.clientX, e.clientY);
    if (evHit) {
      eventPress = { hit: evHit, x: e.clientX, y: e.clientY, moved: false };
      try { canvas.setPointerCapture(e.pointerId); } catch {}
      return;
    }
    const hit = gapAt(e.clientX, e.clientY);
    if (hit) {
      gapPress = { hit, x: e.clientX, y: e.clientY, moved: false };
      try { canvas.setPointerCapture(e.pointerId); } catch {}
      return;
    }
    startDrag(e);
  });
  canvas.addEventListener("pointermove", (e) => {
    if (eventPress) {
      if (!eventPress.moved && Math.abs(e.clientX - eventPress.x) + Math.abs(e.clientY - eventPress.y) > 4) {
        eventPress.moved = true;
        startDrag(e);
      }
      return;
    }
    if (gapPress) {
      if (!gapPress.moved && Math.abs(e.clientX - gapPress.x) + Math.abs(e.clientY - gapPress.y) > 4) {
        gapPress.moved = true;
        startDrag(e);
      }
      return;
    }
    if (!dragging) {
      canvas.style.cursor = (eventAt(e.clientX, e.clientY) || gapAt(e.clientX, e.clientY)) ? "pointer" : "";
      return;
    }
    dragMs = timeAt(e.clientX);
    paintLocate();
    paintTimeline();
    paintClock();
  });
  const endDrag = (e) => {
    if (!dragging) return;
    dragging = false;
    const t = e && e.clientX != null ? timeAt(e.clientX) : (dragMs != null ? dragMs : clock);
    dragMs = null;
    jumpTo(t, { locate: true });
  };
  canvas.addEventListener("pointerup", (e) => {
    const ep = eventPress;
    eventPress = null;
    if (ep && !ep.moved) {
      dragging = false;
      dragMs = null;
      openEventsDrawer(ep.hit.ev);
      return;
    }
    const gp = gapPress;
    gapPress = null;
    if (gp && !gp.moved) {
      dragging = false;
      dragMs = null;
      openGapDetail(gp.hit.lens, gp.hit.span);
      return;
    }
    endDrag(e);
  });
  canvas.addEventListener("pointercancel", () => {
    eventPress = null;
    gapPress = null;
    if (!dragging) return;
    dragging = false;
    dragMs = null;
    paintTimeline();
    paintClock();
    if (locVisible) paintLocate();
  });
  canvas.addEventListener("wheel", (e) => {
    e.preventDefault();
    const anchor = timeAt(e.clientX);
    const span = viewTo - viewFrom;
    const full = Math.max(60e3, to - from);
    const factor = e.deltaY > 0 ? 1.5 : 1 / 1.5;
    const nextSpan = clamp(span * factor, 300e3, full);
    const ratio = (anchor - viewFrom) / Math.max(1, span);
    let vf = anchor - nextSpan * ratio;
    let vt = vf + nextSpan;
    if (vf < from) { vf = from; vt = from + nextSpan; }
    if (vt > to) { vt = to; vf = to - nextSpan; }
    viewFrom = vf;
    viewTo = vt;
    const nearest = ZOOM_PRESETS.reduce((best, z) =>
      Math.abs(z.ms - nextSpan) < Math.abs(best.ms - nextSpan) ? z : best, ZOOM_PRESETS[0]);
    tlZoomKey = nextSpan >= full * 0.95 ? "24h" : nearest.key;
    const seg = $("wsZoom");
    if (seg) {
      seg.querySelectorAll("button[data-zoom]").forEach((b) => {
        const on = b.dataset.zoom === tlZoomKey;
        b.classList.toggle("on", on);
        b.setAttribute("aria-pressed", on ? "true" : "false");
      });
    }
    paintTimeline();
  }, { passive: false });
  canvas.addEventListener("dblclick", () => applyZoomPreset("24h"));

  let tlRaf = 0;
  const ro = new ResizeObserver(() => {
    if (tlRaf) return;
    tlRaf = requestAnimationFrame(() => { tlRaf = 0; paintTimeline(); });
  });
  ro.observe(canvas);
  const onThemeChange = () => paintTimeline();
  window.addEventListener("kanjia:themechange", onThemeChange);
  document.addEventListener("kanjia:theme", onThemeChange);

  // ---------------- recording gaps (Round 65 A3) ----------------
  // Advisory enrichment only: a 404 / failed request leaves the timeline
  // exactly as it was before (no toast, no console noise, no retry loop).
  async function loadGaps() {
    if (gapsAbort) { try { gapsAbort.abort(); } catch {} }
    gapsAbort = new AbortController();
    const sig = gapsAbort.signal;
    const my = ++gapsSeq;
    const ids = activeLenses(ws);
    const got = new Map();
    await Promise.all(ids.map(async (id) => {
      try {
        const res = await api.recordingGaps(id, from, to, { signal: sig, timeout: 20000 });
        const spans = res && Array.isArray(res.spans) ? res.spans.filter((s) => s && Number(s.end_ms) > Number(s.start_ms)) : [];
        got.set(id, spans);
      } catch (e) {
        if (e && e.code === "aborted") return;
        got.set(id, null);
      }
    }));
    if (disposed || my !== gapsSeq) return;
    const next = new Map();
    for (const [id, spans] of got) if (spans) next.set(id, spans);
    gapsByLens = next;
    renderGapUI();
    paintTimeline();
    paintTailNotes();
    loadTailStates();
  }

  function activeGapRows() {
    const rows = [];
    for (const l of activeLensObjs()) {
      for (const g of gapsByLens.get(l.id) || []) rows.push({ lens: l.id, name: l.name || l.id, span: g });
    }
    rows.sort((a, b) => (Number(a.span.start_ms) || 0) - (Number(b.span.start_ms) || 0));
    return rows;
  }

  // The legend and the drawer trigger only exist while a gap exists:
  // a healthy day keeps the timeline card quiet. Clicking a gap band or the
  // "缺口 (N)" trigger slides out a Drawer instead of stacking a chip wall.
  function renderGapUI() {
    const legend = $("wsGapLegend");
    const btn = $("wsGapDrawerBtn");
    const cnt = $("wsGapCount");
    const rows = activeGapRows();
    gapIndex = new Map();
    for (const r of rows) {
      gapIndex.set(gapKeyOf(r.lens, r.span), { lens: r.lens, span: r.span });
    }
    if (cnt) cnt.textContent = String(rows.length);
    if (btn) btn.classList.toggle("hide", rows.length === 0);
    if (!rows.length) {
      if (legend) { legend.classList.add("hide"); legend.innerHTML = ""; legend._gapHTML = ""; }
      canvas.setAttribute("aria-label", "当天时间轴：每行一个镜头");
      return;
    }
    const kinds = [];
    const seen = new Set();
    for (const r of rows) {
      const id = r.span.kind || "unknown";
      if (seen.has(id)) continue;
      seen.add(id);
      kinds.push({ id, k: gapKindOf(r.span.kind) });
    }
    if (legend) {
      const legendHTML = `<span class="tl-gap-legend-title">录像中断</span>` + kinds.map(({ id, k }) =>
        `<span class="tl-gap-key"><i class="tl-gap-sw" data-kind="${esc(id)}" style="--sw:var(${esc(k.tok)})"></i>${esc(k.label)}</span>`).join("");
      if (legend._gapHTML !== legendHTML) { legend.innerHTML = legendHTML; legend._gapHTML = legendHTML; }
      legend.classList.remove("hide");
    }
    canvas.setAttribute("aria-label", `当天时间轴：每行一个镜头，有 ${rows.length} 处录像中断，可点击时间轴缺口或“缺口”按钮查看详情`);
  }

  function openGapsDrawer() {
    const rows = activeGapRows();
    const body = rows.length
      ? `<div class="ws-drawer-list">${rows.map((r) => {
          const key = gapKeyOf(r.lens, r.span);
          const k = gapKindOf(r.span.kind);
          const prev = Number(r.span.prev_playable_ms) > 0 ? Number(r.span.prev_playable_ms) : 0;
          const next = Number(r.span.next_playable_ms) > 0 ? Number(r.span.next_playable_ms) : 0;
          return `<div class="ws-drawer-item" data-gap-row="${esc(key)}">
            <div class="ws-drawer-item-head">
              <i class="tl-gap-sw" data-kind="${esc(r.span.kind || "unknown")}" style="--sw:var(${esc(k.tok)})"></i>
              <b>${esc(r.name)}</b>
              <span class="badge">${esc(r.span.label || k.label)}</span>
              <span class="grow"></span>
              <span class="mono faint fs-12">${esc(fmtHM(r.span.start_ms))}–${esc(fmtHM(r.span.end_ms))} (${esc(fmtDur(r.span.end_ms - r.span.start_ms))})</span>
            </div>
            <div class="ws-drawer-item-meta">${esc(r.span.detail || "没有更多说明")} · 证据：${esc(gapEvidenceLabel(r.span.evidence))} · 置信度：${esc(gapConfidenceLabel(r.span.confidence))}</div>
            <div class="ws-drawer-item-acts">
              <button type="button" class="btn sm subtle" data-gap-open="${esc(key)}">详情</button>
              <button type="button" class="btn sm" data-gap-jump="${prev}"${prev ? "" : " disabled"}>上一段可播</button>
              <button type="button" class="btn sm" data-gap-jump="${next}"${next ? "" : " disabled"}>下一段可播</button>
            </div>
          </div>`;
        }).join("")}</div>`
      : emptyState({ icon: "check", title: "当天无录像缺口", desc: `${ws.day} 录像覆盖完整，未检测到中断。` });
    const d = drawer({
      title: `录像缺口 (${rows.length})`,
      subtitle: `${ws.day} · ${daysScopeLabel()}`,
      html: body,
      footer: `<button type="button" class="btn primary" data-close>关闭</button>`,
    });
    d.body.addEventListener("click", (e) => {
      const openBtn = e.target.closest("[data-gap-open]");
      if (openBtn) {
        const it = gapIndex.get(openBtn.dataset.gapOpen);
        if (it) { d.close(); openGapDetail(it.lens, it.span); }
        return;
      }
      const jumpBtn = e.target.closest("[data-gap-jump]");
      if (jumpBtn && !jumpBtn.disabled) {
        const at = Number(jumpBtn.dataset.gapJump) || 0;
        if (at) {
          d.close();
          jumpTo(at, { locate: true });
          if (!playing) setPlaying(true);
        }
      }
    });
  }

  function openGapDetail(lensId, span0) {
    const l = lenses.find((x) => x.id === lensId);
    const name = l ? (l.name || lensId) : lensId;
    // Re-read the current span: the list may have been refreshed since the
    // band was painted, and a stale target must never be offered.
    const cur = (gapsByLens.get(lensId) || []).find((s) => Number(s.start_ms) === Number(span0 && span0.start_ms) && (s.kind || "unknown") === ((span0 && span0.kind) || "unknown")) || span0;
    if (!cur) return;
    const k = gapKindOf(cur.kind);
    const start = Number(cur.start_ms) || 0;
    const end = Number(cur.end_ms) || 0;
    const prev = Number(cur.prev_playable_ms) > 0 ? Number(cur.prev_playable_ms) : 0;
    const next = Number(cur.next_playable_ms) > 0 ? Number(cur.next_playable_ms) : 0;
    const conf = gapConfidenceLabel(cur.confidence);
    const evid = gapEvidenceLabel(cur.evidence);
    const html = `<dl class="kv tl-gap-detail">
      <dt>开始</dt><dd>${esc(fmtT(start))}</dd>
      <dt>结束</dt><dd>${esc(fmtT(end))}</dd>
      <dt>持续</dt><dd>${esc(fmtDur(end - start))}</dd>
      <dt>类型</dt><dd><span class="tl-gap-tag"><i class="tl-gap-sw" data-kind="${esc(cur.kind || "unknown")}" style="--sw:var(${esc(k.tok)})"></i>${esc(cur.label || k.label)}</span></dd>
      <dt>证据</dt><dd>${esc(evid)}</dd>
      <dt>置信度</dt><dd>${esc(conf)}</dd>
      <dt>说明</dt><dd>${esc(cur.detail || "没有更多说明")}</dd>
      <dt>可播放位置</dt><dd>上一段：${prev ? esc(fmtT(prev)) : "无可播录像"}<br>下一段：${next ? esc(fmtT(next)) : "无可播录像"}</dd>
    </dl>`;
    const foot = [
      `<button type="button" class="btn" data-gap-act="prev"${prev ? "" : " disabled title=\"无可播录像\""}>上一段可播放</button>`,
      `<button type="button" class="btn" data-gap-act="next"${next ? "" : " disabled title=\"无可播录像\""}>下一段可播放</button>`,
      `<button type="button" class="btn subtle" data-close>关闭</button>`,
    ].join("");
    const d = drawer({ title: `录像中断 · ${name}`, subtitle: `${fmtHM(start)}–${fmtHM(end)}`, html, footer: foot });
    const go = (at) => {
      if (!at) return;
      d.close();
      jumpTo(at, { locate: true });
      if (!playing) setPlaying(true);
    };
    const bp = d.foot.querySelector('[data-gap-act="prev"]');
    if (bp) bp.onclick = () => go(prev);
    const bn = d.foot.querySelector('[data-gap-act="next"]');
    if (bn) bn.onclick = () => go(next);
  }

  function openEventsDrawer(focusEv) {
    const names = new Map(lenses.map((l) => [l.id, l.name]));
    const evs = (coord.events || []).slice().sort((a, b) => (Number(b.start_ms) || 0) - (Number(a.start_ms) || 0));
    const body = evs.length
      ? `<div class="ws-drawer-list">${evs.map((ev) => {
          const isFocus = focusEv && ev.id === focusEv.id;
          const start = Number(ev.start_ms) || 0;
          const end = Number(ev.end_ms) || (start + 15000);
          const ln = names.get(ev.lens) || ev.lens || "";
          const expFrom = Math.max(from, start - 15000);
          const expTo = Math.min(to, Math.max(end + 15000, start + 30000));
          return `<div class="ws-drawer-item${isFocus ? " sel" : ""}" data-ev-id="${esc(ev.id || "")}">
            <div class="ws-drawer-item-head">
              <span class="tl-ev-dot tl-ev-${esc(ev.type || "object")}">●</span>
              <b>${esc(labelOf(ev.type || "object"))}</b>
              ${ln ? `<span class="badge">${esc(ln)}</span>` : ""}
              <span class="grow"></span>
              <span class="mono faint fs-12">${esc(fmtHMS(start))}</span>
            </div>
            ${ev.label || ev.summary ? `<div class="ws-drawer-item-meta">${esc(ev.label || ev.summary)}</div>` : ""}
            <div class="ws-drawer-item-acts">
              <button type="button" class="btn sm primary" data-ev-jump="${start}">跳到事件</button>
              <button type="button" class="btn sm subtle" data-ev-export="${expFrom}:${expTo}" data-ev-lens="${esc(ev.lens || ws.primary)}">导出前后片段</button>
            </div>
          </div>`;
        }).join("")}</div>`
      : emptyState({ icon: "clock", title: "当天暂无事件", desc: `${ws.day} 未记录到移动、人形或告警事件。` });
    const d = drawer({
      title: `当日事件 (${evs.length})`,
      subtitle: ws.day,
      html: body,
      footer: `<button type="button" class="btn primary" data-close>关闭</button>`,
    });
    d.body.addEventListener("click", (e) => {
      const jb = e.target.closest("[data-ev-jump]");
      if (jb) {
        const at = Number(jb.dataset.evJump) || 0;
        d.close();
        jumpTo(Math.max(from, at - 2000), { locate: true });
        if (!playing) setPlaying(true);
        return;
      }
      const eb = e.target.closest("[data-ev-export]");
      if (eb) {
        const [a, b] = String(eb.dataset.evExport || "").split(":").map(Number);
        const targetLens = eb.dataset.evLens || ws.primary;
        d.close();
        openExportDrawer({ lens: targetLens, fromMs: a, toMs: b });
      }
    });
  }

  function gapSnapshot() {
    const out = [];
    for (const l of activeLensObjs()) {
      for (const g of gapsByLens.get(l.id) || []) {
        out.push({ lens: l.id, start_ms: g.start_ms, end_ms: g.end_ms, kind: g.kind, label: g.label, evidence: g.evidence, confidence: g.confidence, prev_playable_ms: g.prev_playable_ms, next_playable_ms: g.next_playable_ms });
      }
    }
    return out;
  }

  // ---------------- day / data loading ----------------
  // Round 66: the date controls only ever show days that GET
  // /api/recordings/days proved to have recording segments. A failed request
  // is shown as a failure, never as "no recordings".
  function todayKey() { return dayKey(Date.now()); }

  // Round 67: the date scope is one selection with three possible requests:
  // lens= (single), lenses= (multi) or no lens filter (all lenses). The label
  // must say what the request actually covers, never call several lenses the
  // "current lens".
  function daysScopeLabel() {
    if (daysScope === "all") return "全部可回放镜头";
    return ws.mode === "multi" ? "已选镜头" : "当前镜头";
  }

  function dayLabelOf(k) {
    const d = new Date(dayBoundsOf(k).from);
    return `${d.getMonth() + 1}/${d.getDate()}`;
  }

  function dayStripKeys() {
    const keys = recordedDayKeys(dayList);
    if (!keys.length) return [];
    let idx = keys.indexOf(ws.day);
    if (idx < 0) {
      idx = 0;
      while (idx < keys.length && keys[idx] < ws.day) idx++;
      idx = Math.max(0, idx - 1);
    }
    const start = Math.max(0, Math.min(idx - 3, keys.length - 7));
    return keys.slice(start, start + 7);
  }

  function renderDays() {
    const box = $("wsDays");
    if (!box) return;
    // Rebuilding the strip must not drop keyboard focus: remember the day
    // button that had it and put focus back on the same (or selected) day.
    const act = document.activeElement;
    const hadFocus = !!(act && box.contains(act));
    if (hadFocus) daysFocusPending = true;
    const focusDay = hadFocus && act.dataset ? (act.dataset.day || "") : "";
    const keys = dayStripKeys();
    const errHTML = daysError
      ? `<span class="faint fs-12 day-err" role="alert">日期列表加载失败：${esc(daysError)}</span><button type="button" class="btn sm" id="wsDaysRetry">重试</button>`
      : "";
    // A failed refresh keeps the list that was already proven: the error and
    // retry control sit next to it, and only a successful response replaces
    // it. A first load has no list to keep, so it shows the error state alone.
    const keepOld = !!daysError && daysLoaded && keys.length > 0;
    if (daysError && !keepOld) {
      box.innerHTML = errHTML;
    } else if (!daysLoaded) {
      box.innerHTML = `<span class="faint fs-12">正在读取有录像的日期…</span>`;
    } else if (!keys.length) {
      box.innerHTML = `<span class="faint fs-12">该范围内没有录像日期</span>`;
    } else {
      box.innerHTML = errHTML + keys.map((k) => {
        const d = new Date(dayBoundsOf(k).from);
        const st = dayStatsOf(dayList, k) || { segment_count: 0, lens_count: 0 };
        const wd = "日一二三四五六"[d.getDay()];
        const count = `${st.segment_count} 段${st.lens_count > 1 ? ` · ${st.lens_count} 路` : ""}`;
        return `<button type="button" data-day="${k}" class="${k === ws.day ? "on" : ""}" aria-pressed="${k === ws.day}" title="${esc(k)} · ${st.segment_count} 段录像${st.lens_count ? ` · ${st.lens_count} 路镜头` : ""}">
          <span class="sw-day-wd">周${wd}</span><b>${d.getMonth() + 1}/${d.getDate()}</b><span class="sw-day-count">${count}</span>
        </button>`;
      }).join("");
      box.querySelectorAll("[data-day]").forEach((b) => { b.onclick = () => setDay(b.dataset.day); });
    }
    if (errHTML) {
      const rb = $("wsDaysRetry");
      if (rb) rb.onclick = () => loadDays();
    }
    if (daysFocusPending) {
      const want = daysError
        ? (box.querySelector("#wsDaysRetry") || box.querySelector("button.on"))
        : (box.querySelector(`button[data-day="${focusDay || ws.day}"]`) || box.querySelector("button.on"));
      if (want) {
        want.focus({ preventScroll: true });
        if (want.id === "wsDaysRetry" || (daysLoaded && !daysError)) daysFocusPending = false;
      }
    }
    updateDayControls();
  }

  function updateDayControls() {
    const today = todayKey();
    const prev = stepRecordedDay(dayList, ws.day, -1, today);
    const next = stepRecordedDay(dayList, ws.day, 1, today);
    const pb = $("wsPrevDay"), nb = $("wsNextDay");
    if (pb) { pb.disabled = !prev; pb.title = prev ? `上一个有录像的日期 ${prev}` : "没有更早的有录像日期"; }
    if (nb) { nb.disabled = !next; nb.title = next ? `下一个有录像的日期 ${next}` : "没有更晚的有录像日期"; }
    // A button that just became disabled cannot keep focus; hand it to the
    // selected day instead of letting focus fall back to <body>.
    for (const b of [pb, nb]) {
      if (b && b.disabled && document.activeElement === b) {
        const on = $("wsDays") && $("wsDays").querySelector("button.on");
        if (on) on.focus({ preventScroll: true });
      }
    }
    const dateIn = $("wsDate");
    if (dateIn) {
      const keys = recordedDayKeys(dayList).filter((k) => k <= today);
      dateIn.max = today;
      dateIn.min = keys.length ? keys[0] : "";
      if (dateIn.value !== ws.day) dateIn.value = ws.day;
    }
    const hd = $("wsHeadDay");
    if (hd) hd.textContent = ws.day;
    const st = $("wsDaysStatus");
    if (st) {
      if (daysError) st.textContent = "";
      else if (!daysLoaded) st.textContent = "日期加载中…";
      else if (!dayList.length) st.textContent = daysScope === "all" ? "全部镜头都没有录像" : `${daysScopeLabel()}没有录像日期`;
      else st.textContent = `共 ${dayList.length} 个有录像日期${daysMore ? "（还有更早的）" : ""}`;
    }
    const tag = $("wsDaysScopeTag");
    if (tag) {
      tag.classList.remove("hide");
      tag.textContent = "统计范围：" + daysScopeLabel();
    }
    paintTailControls();
  }

  function updateDayEmpty() {
    const el = $("wsDayEmpty");
    if (!el) return;
    if (!daysLoaded || daysError) { el.classList.add("hide"); el.innerHTML = ""; return; }
    const today = todayKey();
    const future = ws.day > today;
    const known = dayList.some((d) => d.day === ws.day);
    if (known && !future) { el.classList.add("hide"); el.innerHTML = ""; return; }
    const nearest = nearestRecordedDay(dayList, ws.day, today);
    const scopeText = daysScopeLabel();
    const oldest = dayList.length ? dayList[dayList.length - 1].day : "";
    const olderThanLoaded = !future && daysMore && oldest && ws.day < oldest;
    const head = future ? `<b>${esc(ws.day)} 还没到</b>` : `<b>${esc(ws.day)} 没有录像</b>`;
    const why = future
      ? `<span class="faint fs-12">未来日期不会显示为有录像的日期。</span>`
      : olderThanLoaded
        ? `<span class="faint fs-12">该日期早于已加载的日期范围（${esc(scopeText)}），可能还有更早的录像。</span>`
        : `<span class="faint fs-12">该日期不在已索引的录像日期里（${esc(scopeText)}）。</span>`;
    el.innerHTML = `<div class="row tight wrap">${head}${why}<span class="grow"></span>${nearest ? `<button type="button" class="btn sm" id="wsDayEmptyJump">跳到最近录像日期 ${esc(dayLabelOf(nearest))}</button>` : ""}</div>`;
    el.classList.remove("hide");
    const jb = $("wsDayEmptyJump");
    if (jb) jb.onclick = () => setDay(nearest);
  }

  async function loadDays({ append = false, before = "" } = {}) {
    const my = ++daysSeq;
    if (daysAbort) { try { daysAbort.abort(); } catch {} }
    daysAbort = new AbortController();
    const sig = daysAbort.signal;
    const hadLoaded = daysLoaded;
    const params = { limit: 60 };
    if (daysScope === "workspace") {
      if (ws.mode === "single") { if (ws.primary) params.lens = ws.primary; }
      else if (ws.lenses.length) params.lenses = ws.lenses.slice();
    }
    if (before) params.before = before;
    if (!append) {
      daysError = "";
      // Keep an already-loaded list visible while the refresh is in flight;
      // it is replaced only after the server answers.
      if (!hadLoaded) daysLoaded = false;
      renderDays();
    }
    try {
      const res = await recordingDays(params, { signal: sig, timeout: 20000 });
      if (disposed || my !== daysSeq) return;
      const incoming = (res && Array.isArray(res.days)) ? res.days.filter((d) => d && normDay(d.day)) : [];
      if (append) {
        const have = new Set(dayList.map((d) => d.day));
        dayList = dayList.concat(incoming.filter((d) => !have.has(d.day)));
      } else {
        dayList = incoming;
      }
      daysMore = !!(res && res.has_more);
      daysNextBefore = (res && res.next_before) || "";
      daysLoaded = true;
      daysError = "";
      syncScopeDays();
    } catch (e) {
      if (e && e.code === "aborted") return;
      if (disposed || my !== daysSeq) return;
      if (append) { toast("加载更早日期失败：" + ((e && e.message) || e), "err"); return; }
      daysError = (e && e.message) || "请求失败";
      if (!hadLoaded) daysLoaded = false;
    }
    renderDays();
    updateDayEmpty();
  }

  function refreshDaysScope() {
    if (daysScope === "workspace") loadDays();
    else loadScopeDays(true);
  }

  function currentScopeKey() {
    return ws.mode === "single" ? "lens:" + ws.primary : "lenses:" + ws.lenses.join(",");
  }

  function syncScopeDays() {
    if (daysScope === "workspace" && daysLoaded && !daysError) {
      scopeDays = dayList.slice();
      scopeDaysKey = currentScopeKey();
      scopeDaysLoaded = true;
      scopeDaysError = false;
    }
  }

  // loadScopeDays keeps the scoped day list used by "下一录像日". When the date
  // strip already uses the workspace scope the list is reused; otherwise a
  // scoped request is made. A failure leaves the button hidden, never guessed.
  async function loadScopeDays(force) {
    if (daysScope === "workspace") { syncScopeDays(); paintTailControls(); return; }
    const key = currentScopeKey();
    if (!force && scopeDaysLoaded && scopeDaysKey === key) { paintTailControls(); return; }
    const my = ++scopeDaysSeq;
    if (scopeDaysAbort) { try { scopeDaysAbort.abort(); } catch {} }
    scopeDaysAbort = new AbortController();
    const sig = scopeDaysAbort.signal;
    const params = { limit: 60 };
    if (ws.mode === "single") params.lens = ws.primary; else params.lenses = ws.lenses.slice();
    try {
      const res = await recordingDays(params, { signal: sig, timeout: 20000 });
      if (disposed || my !== scopeDaysSeq) return;
      scopeDays = (res && Array.isArray(res.days)) ? res.days.filter((d) => d && normDay(d.day)) : [];
      scopeDaysKey = key;
      scopeDaysLoaded = true;
      scopeDaysError = false;
    } catch (e) {
      if (e && e.code === "aborted") return;
      if (disposed || my !== scopeDaysSeq) return;
      scopeDays = [];
      scopeDaysKey = "";
      scopeDaysLoaded = false;
      scopeDaysError = true;
    }
    paintTailControls();
  }

  function updateTodayDayCount(allOk) {
    if (ws.day !== todayKey()) return;
    if (daysScope === "workspace" && allOk) {
      const active = activeLenses(ws);
      let count = 0;
      let lensCount = 0;
      for (const id of active) {
        const n = (segmentsByLens.get(id) || []).length;
        count += n;
        if (n > 0) lensCount++;
      }
      const idx = dayList.findIndex((d) => d && d.day === ws.day);
      if (idx >= 0) {
        dayList = dayList.map((d, i) => (i === idx ? { ...d, segment_count: count, lens_count: lensCount } : d));
        syncScopeDays();
        renderDays();
        paintTailControls();
        return;
      }
    }
    // Unknown scope counts (or the day is not in the list yet): ask the server
    // instead of inventing a segment count.
    loadDays();
  }

  function openDaysModal() {
    const today = todayKey();
    const keys = recordedDayKeys(dayList).filter((k) => k <= today).reverse();
    const rows = keys.map((k) => {
      const st = dayStatsOf(dayList, k) || { segment_count: 0, lens_count: 0 };
      const d = new Date(dayBoundsOf(k).from);
      return `<button type="button" class="btn sm day-pick ${k === ws.day ? "on" : ""}" data-pick-day="${k}" aria-pressed="${k === ws.day}"><b>${k}</b> 周${ "日一二三四五六"[d.getDay()] } · ${st.segment_count} 段录像${st.lens_count > 1 ? ` · ${st.lens_count} 路` : ""}</button>`;
    }).join("");
    const body = rows || `<div class="faint fs-12">${daysError ? "日期列表加载失败" : (daysLoaded ? "没有有录像的日期" : "正在读取…")}</div>`;
    const m = modal({
      title: "有录像的日期",
      wide: true,
      html: `<div class="row tight wrap" id="wsDaysScope">
          <span class="faint fs-12">统计范围</span>
          <button type="button" class="btn sm ${daysScope === "workspace" ? "on" : ""}" data-days-scope="workspace" aria-pressed="${daysScope === "workspace"}">${ws.mode === "multi" ? "已选镜头" : "当前镜头"}</button>
          <button type="button" class="btn sm ${daysScope === "all" ? "on" : ""}" data-days-scope="all" aria-pressed="${daysScope === "all"}">全部可回放镜头</button>
          <span class="grow"></span>
          <span class="faint fs-12">${daysLoaded ? `${keys.length} 个有录像日期` : ""}</span>
        </div>
        ${daysError ? `<div class="callout" role="alert">日期列表加载失败：${esc(daysError)}</div>` : ""}
        <div class="day-pick-list" id="wsDayPickList">${body}</div>`,
      footer: `${daysMore ? `<button type="button" class="btn subtle" id="wsDaysMore">加载更早的日期</button>` : ""}<button type="button" class="btn primary" data-close>关闭</button>`,
    });
    m.root.querySelectorAll("[data-days-scope]").forEach((b) => {
      b.onclick = () => {
        const next = b.dataset.daysScope === "all" ? "all" : "workspace";
        if (next === daysScope) return;
        daysScope = next;
        try { localStorage.setItem("kanjia_days_scope", daysScope); } catch {}
        m.close();
        loadDays();
      };
    });
    m.root.querySelectorAll("[data-pick-day]").forEach((b) => {
      b.onclick = () => { m.close(); setDay(b.dataset.pickDay); };
    });
    const more = m.root.querySelector("#wsDaysMore");
    if (more) more.onclick = async () => {
      more.disabled = true;
      await loadDays({ append: true, before: daysNextBefore });
      m.close();
      openDaysModal();
    };
  }

  async function loadDay() {
    const my = ++loadGen;
    if (loadAbort) { try { loadAbort.abort(); } catch {} }
    resetTailState();
    loadAbort = new AbortController();
    const sig = loadAbort.signal;
    from = dayStart(ws.day);
    to = startNextDay(from);
    viewFrom = from;
    viewTo = to;
    tlZoomKey = "24h";
    const zseg = $("wsZoom");
    if (zseg) {
      zseg.querySelectorAll("button[data-zoom]").forEach((b) => {
        const on = b.dataset.zoom === "24h";
        b.classList.toggle("on", on);
        b.setAttribute("aria-pressed", on ? "true" : "false");
      });
    }
    coord.setWindow(from, to);
    // The previous day's gaps belong to the previous window: drop them before
    // the new window is painted, then refill from the server.
    if (gapsByLens.size) { gapsByLens = new Map(); renderGapUI(); }
    if (clock < from || clock >= to) clock = from;
    $("wsHeadDay").textContent = ws.day;
    $("wsDate").value = ws.day;
    renderDays();
    const activeIds = new Set(activeLenses(ws));
    const q = (l) => `lens=${encodeURIComponent(l.id)}&from=${from}&to=${to}`;
    const results = await Promise.all(lenses.map(async (l) => {
      try {
        const recs = await api(`/api/recordings?${q(l)}&limit=2000`, { signal: sig });
        let events = [];
        if (activeIds.has(l.id)) {
          const ev = await api(`/api/events?${q(l)}&limit=500`, { signal: sig }).catch(() => ({ events: [] }));
          events = (ev && ev.events) || [];
        }
        return { l, segs: (recs && recs.segments) || [], events };
      } catch (e) {
        return { l, err: e };
      }
    }));
    if (my !== loadGen || disposed) return;
    segmentsByLens = new Map();
    dayErrors = new Set();
    const evs = new Map();
    for (const r of results) {
      if (r.err) {
        if (r.err.code === "aborted") return;
        dayErrors.add(r.l.id);
        segmentsByLens.set(r.l.id, []);
        toast(`${r.l.name} 录像索引加载失败：${r.err.message}`, "err");
        continue;
      }
      segmentsByLens.set(r.l.id, r.segs);
      for (const e of r.events) evs.set(e.id, e);
    }
    const act = activeLensObjs();
    coord.setLenses(act.map((l) => l.id));
    for (const l of act) coord.setSegments(l.id, segmentsByLens.get(l.id) || []);
    coord.setEvents([...evs.values()]);
    // Opening a day without an explicit time starts at the primary lens's first
    // recording instead of 00:00 (where most days have no footage at all).
    if (landAtFirst) {
      // "下一录像日" lands on the first playable position of the day, across
      // the active lenses, without changing the lens selection.
      landAtFirst = false;
      let first = Infinity;
      for (const l of act) {
        const ss = segmentsByLens.get(l.id) || [];
        if (ss.length) first = Math.min(first, ss[0].start_ms);
      }
      if (Number.isFinite(first)) { clock = first; ws = wsSetCursor(ws, clock); }
    } else if (clock === from) {
      const segs = segmentsByLens.get(ws.primary) || [];
      if (segs.length) { clock = segs[0].start_ms; ws = wsSetCursor(ws, clock); }
    }
    renderPanes();
    jumpTo(clock, { commit: false });
    paintTimeline();
    updateConsole();
    // Keep the URL in step with the loaded state even when the user did not
    // change anything (initial open / reload) so a refresh restores the view.
    syncURLSoon();
    // Gap enrichment runs after the day is on screen: the timeline never
    // waits for it, and a server without the endpoint just shows no bands.
    loadGaps();
  }

  function setDay(nd, opts = {}) {
    const d = normDay(nd);
    if (!d || d === ws.day) return;
    if (opts.landAtFirst) landAtFirst = true;
    ws = wsSetDay(ws, d);
    clock = ws.cursorMS;
    coord.setClock(clock);
    resetTailState();
    commit();
    loadDay();
  }

  function shiftDay(delta) {
    const nd = stepRecordedDay(dayList, ws.day, delta, todayKey());
    if (!nd) {
      toast(delta < 0 ? "没有更早的有录像日期" : "没有更晚的有录像日期", "", 2200);
      return;
    }
    setDay(nd);
  }

  function nextEvent() {
    let best = null;
    for (const e of coord.events) {
      if (e.start_ms >= clock && (!best || e.start_ms < best.start_ms)) best = e;
    }
    if (!best) { toast("之后没有更多事件", "", 2000); return; }
    jumpTo(Math.max(from, best.start_ms - 2000), { locate: true });
    toast(`跳到事件 ${fmtHMS(best.start_ms)}`, "", 1800);
  }

  // ---------------- lens picker / mode / layout ----------------
  function applyLenses(ids) {
    ws = wsSetLenses(ws, ids, allIds);
    focusLens = ws.focused;
    resetTailState();
    const active = activeLensObjs();
    coord.setLenses(active.map((l) => l.id));
    for (const l of active) coord.setSegments(l.id, segmentsByLens.get(l.id) || []);
    renderPanes();
    jumpTo(clock, { commit: false });
    commit();
    loadGaps();
    refreshDaysScope();
  }

  function applyMode(mode) {
    if (!WS_MODES.includes(mode) || ws.mode === mode) return;
    ws = wsSetMode(ws, mode);
    focusLens = ws.focused;
    resetTailState();
    const active = activeLensObjs();
    coord.setLenses(active.map((l) => l.id));
    for (const l of active) coord.setSegments(l.id, segmentsByLens.get(l.id) || []);
    renderPanes();
    jumpTo(clock, { commit: false });
    commit();
    loadGaps();
    refreshDaysScope();
  }

  function openPicker() {
    const items = pickerItems(pickerLenses, segmentsByLens, dayErrors, clock);
    let filter = "all";
    const chosen = new Set(ws.lenses);
    const m = modal({
      title: "选择镜头",
      wide: true,
      html: `<div class="row tight wrap" id="wsPickFilter">
          <button class="btn sm" data-f="all">全部镜头</button>
          <button class="btn sm" data-f="playable">仅当前有录像</button>
          <span class="grow"></span>
          <span class="faint fs-12">主时间 ${esc(fmtHMS(clock))} · 手动勾选 · 最多同时 ${WS_MAX_LENSES} 路</span>
        </div>
        <div class="pick-list" id="wsPickList"></div>`,
      footer: `<button class="btn subtle" id="wsPickAll">全选当前列表</button><button class="btn primary" id="wsPickOk">应用</button>`,
    });
    function paint() {
      const list = filterPicker(items, filter);
      m.root.querySelector("#wsPickFilter").querySelectorAll("button[data-f]").forEach((b) => {
        b.classList.toggle("on", b.dataset.f === filter);
      });
      m.root.querySelector("#wsPickList").innerHTML = list.map((it) => `
        <label class="pick-row">
          <input type="checkbox" data-lens="${esc(it.id)}" ${chosen.has(it.id) ? "checked" : ""}>
          <span>${esc(it.name)}${it.camName ? ` <span class="faint fs-12">${esc(it.camName)}</span>` : ""}</span>
          <span class="grow"></span>
          <span class="badge ${it.state === "playable" ? "ok" : it.state === "error" ? "err" : ""}">${esc(AVAIL_LABEL[it.state] || it.state)}</span>
        </label>`).join("") || `<div class="faint fs-12">当前筛选下没有镜头</div>`;
      m.root.querySelectorAll("#wsPickList input[data-lens]").forEach((c) => {
        c.onchange = () => { if (c.checked) chosen.add(c.dataset.lens); else chosen.delete(c.dataset.lens); };
      });
    }
    m.root.querySelector("#wsPickFilter").onclick = (e) => {
      const b = e.target.closest("button[data-f]");
      if (!b) return;
      filter = b.dataset.f;
      paint();
    };
    m.foot.querySelector("#wsPickAll").onclick = () => {
      filterPicker(items, filter).forEach((it) => chosen.add(it.id));
      paint();
    };
    m.foot.querySelector("#wsPickOk").onclick = () => {
      const ids = [...chosen];
      if (!ids.length) { toast("至少选一个镜头", "warn"); return; }
      if (ids.length > WS_MAX_LENSES) { toast(`最多同时查看 ${WS_MAX_LENSES} 路`, "warn"); return; }
      applyLenses(ids);
      m.close();
    };
    paint();
  }

  // ---------------- source bar / export / snapshot / download ----------------
  function paintSource() {
    const bar = $("wsSource");
    if (!source) { bar.classList.add("hide"); return; }
    bar.classList.remove("hide");
    const ln = (lenses.find((l) => l.id === source.lens) || {}).name || source.lens;
    $("wsSourceText").textContent = `来自事件：${labelOf(source.type)} · ${ln} · ${fmtT(source.start)}${source.clip ? "" : "（切片未生成）"}`;
    $("wsJumpState").textContent = "已定位到事件时间";
  }

  function currentPrimarySeg() {
    const ps = coord.panes.get(ws.primary);
    return ps && ps.seg ? ps.seg : null;
  }

  function toTimeInputValue(ms) {
    const d = new Date(ms);
    return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
  }

  function parseDayTimeMs(dayStr, timeStr) {
    const m = /^(\d{1,2}):(\d{1,2})(?::(\d{1,2}))?$/.exec(String(timeStr || "").trim());
    if (!m) return NaN;
    const base = new Date(dayStart(dayStr));
    base.setHours(Number(m[1]), Number(m[2]), Number(m[3] || 0), 0);
    return base.getTime();
  }

  function startHiddenIframeDownload(url) {
    const ifr = document.createElement("iframe");
    ifr.style.display = "none";
    ifr.src = url;
    document.body.appendChild(ifr);
    setTimeout(() => { try { ifr.remove(); } catch {} }, 120000);
  }

  function openExportDrawer(opts = {}) {
    const active = activeLensObjs();
    const initLens = opts.lens || ws.primary;
    const defaultFrom = Number.isFinite(opts.fromMs) ? clamp(opts.fromMs, from, to - 1000) : Math.max(from, clock - 60000);
    const defaultTo = Number.isFinite(opts.toMs) ? clamp(opts.toMs, defaultFrom + 1000, to) : Math.min(to, defaultFrom + 300000);
    const lensOpts = (active.length > 1 ? active : lenses).map((l) =>
      `<option value="${esc(l.id)}"${l.id === initLens ? " selected" : ""}>${esc(l.name)}</option>`
    ).join("");
    let planAbort = null;
    let planSeq = 0;
    let lastPlan = null;

    const d = drawer({
      title: "导出录像片段",
      subtitle: ws.day,
      html: `<div class="ws-exp-form">
        <label class="field"><span>镜头</span><select id="wsExpLens">${lensOpts}</select></label>
        <div class="ws-exp-grid">
          <label class="field"><span>开始时间</span><input type="time" step="1" id="wsExpFrom" value="${esc(toTimeInputValue(defaultFrom))}"></label>
          <label class="field"><span>结束时间</span><input type="time" step="1" id="wsExpTo" value="${esc(toTimeInputValue(defaultTo))}"></label>
        </div>
        <div class="ws-exp-presets" role="group" aria-label="快捷时长">
          <button type="button" class="btn sm subtle" data-exp-preset="1m">当前 ±30 秒</button>
          <button type="button" class="btn sm subtle" data-exp-preset="5m">当前起 5 分钟</button>
          <button type="button" class="btn sm subtle" data-exp-preset="30m">当前起 30 分钟</button>
          <button type="button" class="btn sm subtle" data-exp-preset="day">整天录像</button>
        </div>
        <div class="ws-exp-plan" id="wsExpPlan" role="status">
          <span class="faint fs-12">正在计算导出计划…</span>
        </div>
      </div>`,
      footer: `<button type="button" class="btn subtle" data-close>取消</button>
               <button type="button" class="btn primary" id="wsExpGo" disabled>${icon("download", "sm")}开始导出</button>`,
      onClose: () => {
        if (planAbort) { try { planAbort.abort(); } catch {} }
      },
    });

    const lensEl = d.body.querySelector("#wsExpLens");
    const fromEl = d.body.querySelector("#wsExpFrom");
    const toEl = d.body.querySelector("#wsExpTo");
    const planBox = d.body.querySelector("#wsExpPlan");
    const goBtn = d.foot.querySelector("#wsExpGo");

    function readRange() {
      const fMs = parseDayTimeMs(ws.day, fromEl.value);
      const tMs = parseDayTimeMs(ws.day, toEl.value);
      return { lens: lensEl.value, fMs, tMs };
    }

    async function refreshPlan() {
      const { lens, fMs, tMs } = readRange();
      lastPlan = null;
      goBtn.disabled = true;
      if (!Number.isFinite(fMs) || !Number.isFinite(tMs) || tMs <= fMs) {
        planBox.className = "ws-exp-plan err";
        planBox.innerHTML = `<span class="fs-12">结束时间必须晚于开始时间。</span>`;
        return;
      }
      if (tMs - fMs > 24 * 3600e3) {
        planBox.className = "ws-exp-plan err";
        planBox.innerHTML = `<span class="fs-12">单次导出跨度不能超过 24 小时。</span>`;
        return;
      }
      if (planAbort) { try { planAbort.abort(); } catch {} }
      planAbort = new AbortController();
      const my = ++planSeq;
      planBox.className = "ws-exp-plan";
      planBox.innerHTML = `<span class="faint fs-12">正在查询可导出录像段…</span>`;
      try {
        const plan = await api(`/api/export/plan?lens=${encodeURIComponent(lens)}&from=${fMs}&to=${tMs}`, {
          signal: planAbort.signal,
          timeout: 15000,
        });
        if (my !== planSeq) return;
        lastPlan = { lens, fMs, tMs, plan };
        const segs = Number(plan.segments) || 0;
        const bytes = Number(plan.bytes) || 0;
        const durMs = Number(plan.duration_ms) || 0;
        const gaps = Array.isArray(plan.gaps) ? plan.gaps : [];
        if (segs === 0) {
          planBox.className = "ws-exp-plan warn";
          planBox.innerHTML = `<span class="fs-12">所选时间范围内没有已保存的录像段。</span>`;
          goBtn.disabled = true;
          return;
        }
        planBox.className = "ws-exp-plan" + (gaps.length || plan.truncated ? " warn" : "");
        // Round 72 (KJ-R70-008): the requested range is always shown; the
        // duration stat is the saved (gap-free) span aligned to whole segments
        // (plan.duration_ms). Gap / truncation notes are appended, never
        // substituted for the requested range.
        const notes = [];
        if (gaps.length) notes.push(`含 ${gaps.length} 处录像缺口，已自动跳过无录像区间`);
        if (plan.truncated) notes.push("超出单次导出上限，已按服务端规则截断");
        const rangeText = `请求范围 ${fmtHMS(fMs)}–${fmtHMS(tMs)} · 按整段对齐后实际导出 ${fmtDur(durMs)}`;
        planBox.innerHTML = `
          <div class="ws-exp-stats">
            <div class="ws-exp-stat"><span>录像段数</span><b>${segs} 段</b></div>
            <div class="ws-exp-stat"><span>预计大小</span><b>${esc(fmtB(bytes))}</b></div>
            <div class="ws-exp-stat"><span>实际导出时长</span><b>${esc(fmtDur(durMs))}</b></div>
          </div>
          <div class="faint fs-12">${esc(rangeText)}</div>
          ${notes.length ? `<div class="faint fs-12">${esc(notes.join("；"))}</div>` : ""}`;
        goBtn.disabled = false;
      } catch (e) {
        if (e && e.code === "aborted") return;
        if (my !== planSeq) return;
        planBox.className = "ws-exp-plan err";
        planBox.innerHTML = `<span class="fs-12">导出计划查询失败：${esc((e && e.message) || String(e))}</span>`;
        goBtn.disabled = true;
      }
    }

    const debouncedPlan = debounce(refreshPlan, 220);
    lensEl.onchange = refreshPlan;
    fromEl.oninput = debouncedPlan;
    toEl.oninput = debouncedPlan;
    d.body.querySelectorAll("[data-exp-preset]").forEach((b) => {
      b.onclick = () => {
        const p = b.dataset.expPreset;
        let a = from, c = to - 1000;
        if (p === "1m") { a = Math.max(from, clock - 30000); c = Math.min(to - 1000, clock + 30000); }
        else if (p === "5m") { a = Math.max(from, clock); c = Math.min(to - 1000, a + 300000); }
        else if (p === "30m") { a = Math.max(from, clock); c = Math.min(to - 1000, a + 1800000); }
        fromEl.value = toTimeInputValue(a);
        toEl.value = toTimeInputValue(c);
        refreshPlan();
      };
    });
    goBtn.onclick = () => {
      if (!lastPlan) return;
      const { lens, fMs, tMs } = lastPlan;
      // Preserve AGENTS.md §10 anti-interception download flow: trigger
      // native Content-Disposition download through a hidden iframe.
      startHiddenIframeDownload(mediaURL(`/api/export?lens=${encodeURIComponent(lens)}&from=${fMs}&to=${tMs}`));
      d.close();
      toast("已开始导出，完成后由浏览器自动下载", "ok", 3200);
    };
    refreshPlan();
  }

  function openDateCalendarPopover(anchorEl) {
    const today = todayKey();
    const recMap = new Map(dayList.map((d) => [d.day, d]));
    let cur = new Date(dayBoundsOf(ws.day).from);
    let viewY = cur.getFullYear();
    let viewM = cur.getMonth();

    const pop = popover(anchorEl, { align: "center", label: "选择有录像日期", html: "" });
    if (!pop) return;

    function renderCal() {
      const first = new Date(viewY, viewM, 1);
      const startWd = first.getDay();
      const daysInMonth = new Date(viewY, viewM + 1, 0).getDate();
      const cells = [];
      for (let i = 0; i < startWd; i++) cells.push(`<span class="ws-cal-cell"></span>`);
      for (let d = 1; d <= daysInMonth; d++) {
        const key = `${viewY}-${pad(viewM + 1)}-${pad(d)}`;
        const st = recMap.get(key);
        const hasRec = !!st && key <= today;
        const isSel = key === ws.day;
        const cls = ["ws-cal-cell", hasRec ? "has-rec" : "", isSel ? "on" : ""].filter(Boolean).join(" ");
        const tip = st ? `${key} · ${st.segment_count} 段录像` : `${key}（无已索引录像）`;
        cells.push(`<button type="button" class="${cls}" data-cal-day="${key}"${hasRec ? "" : " disabled"} title="${esc(tip)}">${d}${hasRec ? `<span class="ws-cal-dot"></span>` : ""}</button>`);
      }
      pop.panel.innerHTML = `
        <div class="ws-cal-head">
          <button type="button" class="btn sm ghost icon" data-cal-nav="-1" aria-label="上个月">${icon("prev", "sm")}</button>
          <span class="ws-cal-month">${viewY} 年 ${viewM + 1} 月</span>
          <button type="button" class="btn sm ghost icon" data-cal-nav="1" aria-label="下个月">${icon("next", "sm")}</button>
        </div>
        <div class="ws-cal-grid">
          ${["日", "一", "二", "三", "四", "五", "六"].map((w) => `<span class="ws-cal-wd">${w}</span>`).join("")}
          ${cells.join("")}
        </div>
        <div class="ws-cal-foot">
          <span class="faint fs-12">${daysLoaded ? `已加载 ${dayList.length} 天` : "加载中…"}</span>
          <button type="button" class="btn sm subtle" data-cal-all>全部有录像日期</button>
        </div>`;
      pop.panel.querySelectorAll("[data-cal-nav]").forEach((b) => {
        b.onclick = () => {
          const delta = Number(b.dataset.calNav);
          viewM += delta;
          if (viewM < 0) { viewM = 11; viewY--; }
          if (viewM > 11) { viewM = 0; viewY++; }
          renderCal();
          pop.position();
        };
      });
      pop.panel.querySelectorAll("[data-cal-day]:not([disabled])").forEach((b) => {
        b.onclick = () => {
          const nd = b.dataset.calDay;
          pop.close();
          setDay(nd);
        };
      });
      const allBtn = pop.panel.querySelector("[data-cal-all]");
      if (allBtn) allBtn.onclick = () => { pop.close(); openDaysModal(); };
    }
    renderCal();
    pop.position();
  }

  function openMorePopover(anchorEl) {
    const gapCount = activeGapRows().length;
    const evCount = (coord.events || []).length;
    const pop = popover(anchorEl, {
      align: "end",
      label: "更多回放选项",
      html: `
        <div class="ws-pop-sec">
          <span class="ws-pop-label">画质与时间定位</span>
          <div class="ws-pop-row">
            <select id="wsPopQual" aria-label="画质">${QUALITIES.map((h) => `<option value="${h}"${h === playHeight ? " selected" : ""}>画质：${qualLabel(h)}</option>`).join("")}</select>
            <input type="time" id="wsPopTime" step="1" value="${esc(toTimeInputValue(clock))}" aria-label="跳到指定时间">
          </div>
        </div>
        <div class="popover-sep"></div>
        <div class="ws-pop-sec">
          <span class="ws-pop-label">日期统计范围</span>
          <div class="ws-pop-row">
            <button type="button" class="btn sm ${daysScope === "workspace" ? "on" : "subtle"}" data-pop-scope="workspace">${ws.mode === "multi" ? "已选镜头" : "当前镜头"}</button>
            <button type="button" class="btn sm ${daysScope === "all" ? "on" : "subtle"}" data-pop-scope="all">全部可回放镜头</button>
          </div>
        </div>
        <div class="popover-sep"></div>
        <button type="button" class="popover-item" data-pop-act="save">${icon("download", "sm")}下载当前录像段</button>
        <button type="button" class="popover-item" data-pop-act="nextev">${icon("clock", "sm")}跳到下一个事件 (${evCount})</button>
        <button type="button" class="popover-item" data-pop-act="gaps">${icon("alert", "sm")}录像缺口与说明 (${gapCount})</button>
        <button type="button" class="popover-item" data-pop-act="states">${icon("filter", "sm")}${statesOpen ? "隐藏" : "查看"}各镜头状态诊断</button>
        <button type="button" class="popover-item" data-pop-act="alldays">${icon("clock", "sm")}全部有录像日期列表</button>`,
    });
    if (!pop) return;
    const qSel = pop.panel.querySelector("#wsPopQual");
    if (qSel) {
      qSel.onchange = (e) => {
        let h = Number(e.target.value);
        if (!QUALITIES.includes(h)) h = 720;
        if (h === 0) {
          const v = document.createElement("video");
          if (hevcSupport(v) === "unsupported") {
            toast("当前浏览器不支持 HEVC 原画直放，已保持 720p 转码", "warn", 3200);
            h = 720;
          }
        }
        playHeight = h;
        for (const p of panes.values()) p.forceHeight = null;
        try { localStorage.setItem("kanjia_play_height", String(h)); } catch {}
        e.target.value = String(h);
        jumpTo(clock, { locate: false });
      };
    }
    const tIn = pop.panel.querySelector("#wsPopTime");
    if (tIn) {
      tIn.onchange = (e) => {
        const ms = parseDayTimeMs(ws.day, e.target.value);
        if (!Number.isFinite(ms)) return;
        pop.close();
        jumpTo(clamp(ms, from, to - 1), { locate: true });
      };
    }
    pop.panel.querySelectorAll("[data-pop-scope]").forEach((b) => {
      b.onclick = () => {
        const next = b.dataset.popScope === "all" ? "all" : "workspace";
        if (next !== daysScope) {
          daysScope = next;
          try { localStorage.setItem("kanjia_days_scope", daysScope); } catch {}
          loadDays();
        }
        pop.close();
      };
    });
    pop.panel.querySelectorAll("[data-pop-act]").forEach((b) => {
      b.onclick = () => {
        const act = b.dataset.popAct;
        pop.close();
        if (act === "save") {
          const s = currentPrimarySeg();
          if (!s) { toast("当前没有可下载的录像段", "warn", 2000); return; }
          download(`/media/${s.id}`, `kanjia-${s.start_ms}.mp4`);
        } else if (act === "nextev") {
          nextEvent();
        } else if (act === "gaps") {
          openGapsDrawer();
        } else if (act === "states") {
          statesOpen = !statesOpen;
          renderStates();
        } else if (act === "alldays") {
          openDaysModal();
        }
      };
    });
  }

  function toggleFs() {
    const el = $("wsGridCard");
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    else if (el.requestFullscreen) el.requestFullscreen().catch(() => {});
  }

  // ---------------- wiring ----------------
  $("wsMode").onclick = (e) => {
    const b = e.target.closest("button[data-mode]");
    if (b) applyMode(b.dataset.mode);
  };
  $("wsLensSel").onchange = (e) => {
    const id = e.target.value;
    if (!id || id === ws.primary) return;
    if (ws.lenses.includes(id)) {
      ws = wsSetPrimary(ws, id);
      focusLens = ws.focused;
      resetTailState();
      const active = activeLensObjs();
      coord.setLenses(active.map((l) => l.id));
      for (const l of active) coord.setSegments(l.id, segmentsByLens.get(l.id) || []);
      renderPanes();
      jumpTo(clock, { commit: false });
      commit();
      loadGaps();
      refreshDaysScope();
    } else {
      applyLenses([id, ...ws.lenses.filter((x) => x !== id)].slice(0, WS_MAX_LENSES));
    }
  };
  $("wsDateBtn").onclick = (e) => openDateCalendarPopover(e.currentTarget);
  $("wsToday").onclick = () => {
    const latest = pickRecordedDay(dayList, todayKey());
    if (!latest) { toast("还没有任何有录像的日期", "", 2400); return; }
    setDay(latest);
  };
  $("wsDaysAll").onclick = () => openDaysModal();
  $("wsPlay").onclick = () => setPlaying(!playing);
  $("wsBack").onclick = () => jumpTo(clock - 10000, { locate: true });
  $("wsFwd").onclick = () => jumpTo(clock + 10000, { locate: true });
  $("wsPrevSeg").onclick = () => stepSegment(-1);
  $("wsNextSeg").onclick = () => stepSegment(1);
  $("wsMoreBtn").onclick = (e) => openMorePopover(e.currentTarget);
  $("wsZoom").onclick = (e) => {
    const b = e.target.closest("button[data-zoom]");
    if (b) applyZoomPreset(b.dataset.zoom, clock);
  };
  $("wsGapDrawerBtn").onclick = openGapsDrawer;
  $("wsEventDrawerBtn").onclick = () => openEventsDrawer(null);
  $("wsSpeed").onchange = (e) => {
    speed = Number(e.target.value) || 1;
    for (const p of panes.values()) p.video.playbackRate = speed;
  };
  $("wsLayout").onchange = (e) => {
    ws = wsSetLayout(ws, Number(e.target.value));
    renderPanes();
    paintTimeline();
    commit();
  };
  $("wsFocus").onclick = () => {
    if (ws.mode !== "multi") return;
    const next = ws.density === "focus" ? "screen" : "focus";
    ws = wsSetDensity(ws, next);
    saveDensity(next);
    root.dataset.density = next;
    renderPanes();
    paintTimeline();
    commit();
  };
  $("wsLenses").onclick = openPicker;
  $("wsDate").onchange = (e) => {
    const today = todayKey();
    const raw = String(e.target.value || "");
    const asked = normDay(raw);
    const nd = normalizeDayInput(raw, today);
    if (!nd) { e.target.value = ws.day; toast("日期格式无效", "", 2200); return; }
    if (asked && asked > today) toast(`未来日期 ${asked} 还没有录像，已改为今天`, "", 2600);
    if (nd !== ws.day) setDay(nd); else e.target.value = ws.day;
  };
  $("wsPrevDay").onclick = () => shiftDay(-1);
  $("wsNextDay").onclick = () => shiftDay(1);
  $("wsMute").onclick = () => {
    muted = !muted;
    for (const p of panes.values()) {
      p.video.muted = muted;
      const b = p.el.querySelector(".sw-mute");
      if (b) b.textContent = muted ? "静音" : "有声";
    }
    const lbl = $("wsMuteLbl");
    if (lbl) lbl.textContent = muted ? "有声" : "静音";
  };
  $("wsSnap").onclick = () => {
    const p = panes.get(ws.primary);
    if (!p || !p.video.videoWidth) { toast("当前还没有可抓拍的画面", "warn", 2000); return; }
    snapshot(p.video, `kanjia-${fmtHMS(clock).replace(/:/g, "")}.png`);
  };
  $("wsExport").onclick = () => openExportDrawer();
  $("wsFs").onclick = toggleFs;
  $("wsBackEv").onclick = () => { clearEventSource(); navigate("/events"); };
  $("wsLocPlay").onclick = () => setPlaying(true);
  $("wsLocStates").onclick = () => { statesOpen = !statesOpen; renderStates(); };

  const onVis = () => {
    if (document.hidden) {
      stopTailPoll();
      cancelTailRefresh();
      if (playing) setPlaying(false);
      return;
    }
    // Back in the foreground: at most one controlled catch-up check, only for
    // today's tail.
    if (tailNeedsPoll()) refreshTailSegments(false);
    scheduleTailPoll();
  };
  document.addEventListener("visibilitychange", onVis);
  // Shortcuts listen on document: clicking a video/background moves focus to
  // <body>, so a listener on the view root would silently stop working.
  const onKey = (e) => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const t = e.target;
    if (t && t.closest && t.closest("input, select, textarea, [contenteditable='true']")) return;
    if (document.querySelector("#modalHost .modal, #modalHost .drawer-backdrop, #modalHost > *")) return;
    if (e.code === "Space") {
      // Space always toggles playback (and must not also activate a focused
      // button, e.g. the locate-bar play button).
      e.preventDefault(); setPlaying(!playing); return;
    }
    if (e.code === "ArrowLeft") { e.preventDefault(); jumpTo(clock - 10000, { locate: true }); return; }
    if (e.code === "ArrowRight") { e.preventDefault(); jumpTo(clock + 10000, { locate: true }); return; }
    if (e.key === "f" || e.key === "F") { toggleFs(); return; }
    if (/^[1-9]$/.test(e.key)) {
      const id = ws.lenses[Number(e.key) - 1];
      if (id) selectPane(id);
      return;
    }
    if (e.code === "ArrowUp" || e.code === "ArrowDown") {
      const list = ws.lenses;
      if (list.length < 2) return;
      const i = Math.max(0, list.indexOf(ws.primary));
      const ni = (i + (e.code === "ArrowDown" ? 1 : list.length - 1)) % list.length;
      selectPane(list[ni]);
      e.preventDefault();
    }
  };
  document.addEventListener("keydown", onKey);

  // Test hooks (real values from the DOM/media elements, not simulations).
  function paneSnapshot() {
    return activeLensObjs().map((l) => {
      const p = panes.get(l.id);
      const ps = coord.panes.get(l.id) || {};
      const v = p ? p.video : null;
      const ready = !!(v && v.readyState >= 2 && v.videoWidth > 0);
      const ct = ready ? v.currentTime : null;
      const baseMS = ps.baseMS || 0;
      return {
        lens: l.id, name: l.name, state: p ? p.state : PANE.IDLE, ready,
        currentTime: ct, baseMS,
        wallMS: ready && baseMS ? baseMS + ct * 1000 : null,
        drift: p ? driftInfo({ state: p.state, baseMS, currentTime: ct, clockMS: clock, ready }).label : "待首帧",
      };
    });
  }
  window.__wsState = () => {
    const c = locateCounts(activeStates());
    return {
      day: ws.day, clock, clockText: fmtHMS(clock), mode: ws.mode, density: ws.density,
      layout: effectiveLayout(ws), lenses: ws.lenses.slice(), active: activeLenses(ws),
      primary: ws.primary, focused: ws.focused, playing, speed, locVisible,
      counts: c, panes: paneSnapshot(),
      gaps: gapSnapshot(), gapBands: gapBands.length,
      gapButtons: activeGapRows().length,
      zoom: tlZoomKey,
      neighbors: { prev: !!effectiveNeighbors().prev, next: !!effectiveNeighbors().next },
      dragMS: dragMs, url: location.hash,
    };
  };
  window.__pbState = () => {
    const p = panes.get(ws.primary);
    const ps = coord.panes.get(ws.primary) || {};
    const v = p ? p.video : null;
    return {
      lens: ws.primary, day: ws.day, cursor: clock, clockText: fmtHMS(clock),
      src: v ? (v.currentSrc || v.getAttribute("src") || "") : "",
      ready: !!(v && v.readyState >= 2 && v.videoWidth > 0),
      hasFrame: !!(v && v.videoWidth > 0 && v.readyState >= 2),
      segStart: ps.seg ? ps.seg.start_ms : 0,
      segEnd: ps.seg ? ps.seg.end_ms : 0,
      state: p ? p.state : PANE.IDLE,
      mode: ws.mode, density: ws.density, layout: effectiveLayout(ws),
      width: v ? v.videoWidth : 0, height: v ? v.videoHeight : 0,
    };
  };

  // ---------------- first paint ----------------
  coord.setLenses(activeLenses(ws));
  renderDays();
  renderPanes();
  paintSource();
  $("wsSpeed").value = String(speed);
  const initMuteLbl = $("wsMuteLbl");
  if (initMuteLbl) initMuteLbl.textContent = muted ? "有声" : "静音";
  paintClock();
  paintTimeline();
  await loadDays();
  await loadScopeDays();
  if (!disposed && !explicitDay) {
    const latest = pickRecordedDay(dayList, todayKey());
    if (latest && latest !== ws.day) {
      ws = wsSetDay(ws, latest);
      clock = ws.cursorMS;
      coord.setClock(clock);
      commit();
    }
  }
  await loadDay();

  return () => {
    disposed = true;
    loadGen++;
    stopTailPoll();
    cancelTailRefresh();
    closeActivePopover();
    if (neighborAbort) { try { neighborAbort.abort(); } catch {} }
    if (neighborTimer) clearTimeout(neighborTimer);
    if (tailStatesAbort) { try { tailStatesAbort.abort(); } catch {} }
    if (scopeDaysAbort) { try { scopeDaysAbort.abort(); } catch {} }
    if (loadAbort) { try { loadAbort.abort(); } catch {} }
    if (gapsAbort) { try { gapsAbort.abort(); } catch {} }
    if (daysAbort) { try { daysAbort.abort(); } catch {} }
    cancelAnimationFrame(raf);
    if (tlRaf) cancelAnimationFrame(tlRaf);
    if (locTimer) clearTimeout(locTimer);
    if (urlTimer) clearTimeout(urlTimer);
    ro.disconnect();
    window.removeEventListener("kanjia:themechange", onThemeChange);
    document.removeEventListener("kanjia:theme", onThemeChange);
    document.removeEventListener("visibilitychange", onVis);
    root.removeEventListener("keydown", onKey);
    document.removeEventListener("keydown", onKey);
    for (const p of panes.values()) {
      clearGuard(p);
      try { p.video.pause(); p.video.removeAttribute("src"); p.video.load(); } catch {}
    }
    panes.clear();
  };
}
