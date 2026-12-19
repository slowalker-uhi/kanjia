// views/playback.js — day timeline + seamless segment playback.

import { api, mediaURL, download } from "../api.js";
import { S, lensList } from "../store.js";
import { esc, fmtB, fmtDur, fmtHM, fmtHMS, fmtT, fmtDate, fmtAgo, labelOf, colorOf, dayStart, dayKey, pad, TYPE_LABEL } from "../util.js";
import { confirmDialog, modal, toast, empty, icon } from "../ui.js";
import { DualVideo, snapshot, supportsHEVC } from "../player.js";
import { Timeline } from "../timeline.js";
import { navigate } from "../router.js";
import { readEventSource, clearEventSource } from "../evctx.js";
import { densitySegHTML, bindDensitySeg, loadDensity } from "../workbench.js";

const SPEEDS = [0.5, 1, 2, 4, 8, 16];
const GAP_JOIN = 5e3;      // segments closer than this play through
const GAP_SKIP = 5 * 60e3;  // beyond this ask before jumping

export async function render(root, query = {}, opts = {}) {
  const lenses = lensList();
  if (!lenses.length) {
    root.innerHTML = `<div class="empty">还没有镜头可以回放。</div>`;
    return;
  }

  const today = new Date();
  // Deep links may carry "2026-12-1" (locale text) or an empty value; the date
  // input and dayStart() both need zero-padded YYYY-MM-DD.
  const normDay = (s) => {
    const m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(String(s ?? "").trim());
    return m ? `${m[1]}-${pad(m[2])}-${pad(m[3])}` : "";
  };
  let day = normDay(query.day) || dayKey(today.getTime());
  // An explicit lens in the link is a promise about *which* camera the user is
  // asking for. If it does not exist any more (deleted, or not visible to this
  // account) stay empty and say so; only the plain entry without ?lens= picks
  // the first lens.
  let lens = "";
  let lensMissing = false;
  if (query.lens) {
    const want = lenses.find((l) => l.id === query.lens);
    if (want) lens = want.id; else lensMissing = true;
  } else {
    lens = lenses[0].id;
  }
  let segments = [];
  let events = [];
  let idx = -1;           // playing segment index
  let speed = 1;
  let loop = false;
  let autoNext = true;
  let autoSkip = false;   // "自动跳过无录像": jump across long gaps without asking
  let neighbors = null;   // last /api/recordings/neighbors answer for an empty day
  let cursorMS = 0;
  let clockBase = 0;      // wall-clock ms that maps to video.currentTime === 0
  let seekMS = Number(query.t) || 0;
  // Set by the events page's "跳转回放". Only valid while the URL still points
  // at the same lens/day/time; a deep link that does not match starts clean.
  let source = readEventSource(S.user);
  if (source && (!lens || !(source.lens === lens && source.start && day === dayKey(source.start) && Math.abs(seekMS - source.start) <= 1000))) {
    clearEventSource();
    source = null;
  }
  let loadError = "";
  let jumpNotice = false;    // a "no recording here" explanation owns the stage
  // Every day load and every disposal bumps gen. Async work (index, stats,
  // strip, target frame, detections) compares its gen before touching state, so
  // a slow answer for the previous lens/day cannot overwrite the current one.
  let gen = 0;
  let loadAbort = null;      // AbortController of the current load + stats
  let targetToken = 0;       // identifies the one pending target playback
  let targetTimer = 0;
  let preloadPending = false; // waiting for the current target's first frame
  let pendingNote = "";       // "clamped to segment start" note, shown on frame
  let stripTimer = 0;
  let stripAfterTarget = null; // { from, to, gen } — deferred until frame/jump answer
  let disposed = false;
  const routeSignal = opts && opts.signal;
  let selected = new Set();   // segment ids ticked in the list, for bulk delete
  let selRange = null;        // timeline drag selection, drives the export range
  let frameDur = 1 / 25;      // measured from requestVideoFrameCallback when available
  let pane = "segs";          // which lower pane is visible: segs | detect
  let detTypes = new Set();   // empty = every type
  let detItems = [];          // event rows for the index list, oldest first
  let detPoints = [];         // histogram buckets for the ribbon
  let detLoading = false;
  // Preview band under the timeline: one JPEG of `stripCols` cells spanning the
  // day, fetched once per day/lens and cached by the server for 30 minutes.
  let stripFrom = 0;
  let stripTo = 0;
  const stripCols = 12;

  // Declared before the HTML because the control bar renders the quality menu.
  // The quality menu is a playback rendition, not the stored resolution.
  // 0 = original: stream the stored file as-is (HEVC needs a browser decoder).
  const QUALITIES = [
    { h: 480, label: "480p 兼容转码（省流）" },
    { h: 720, label: "720p 兼容转码（默认）" },
    { h: 1080, label: "1080p 兼容转码" },
    { h: 0, label: "原画（原始文件不转码）" },
  ];
  let playHeight = Number(localStorage.getItem("kanjia_play_height") ?? ((S.cfg && S.cfg.playback_height) || 720));
  // Stage display: contain (原比例) by default, cover (填满裁切) when the
  // viewer picks it; the stage aspect follows the source metadata, never a
  // fixed 16:9 (KJ-R45).
  let fitMode = localStorage.getItem("kanjia_pb_fit") === "cover" ? "cover" : "contain";
  let dayMeta = null; // /api/timeline summary: spans, open, index_newest_ms, last_frame_ms, mode

  root.innerHTML = `
    <div class="page-head">
      <div><h2>回放工作台</h2><p class="sub pb-sub">按天回看；时间轴拖选一段可直接导出，空格播放，<kbd>,</kbd>/<kbd>.</kbd> 逐帧。</p></div>
      <div class="page-actions">
        <div class="seg" id="pbMode" role="group" aria-label="回放模式">
          <button data-mode="single" class="on" aria-pressed="true">单镜头</button>
          <button data-mode="multi" aria-pressed="false">多镜头</button>
        </div>
        <div class="seg" id="pbDensity" role="group" aria-label="布局密度">
          ${densitySegHTML()}
        </div>
        <span class="badge" id="pbHeadDay">${esc(day)}</span>
        <button class="btn sm subtle" id="pbHeadToday">${icon("refresh")}回到今天</button>
      </div>
    </div>
    <div class="pb-source hide" id="pbSource" role="status">
      <span id="pbSourceText"></span>
      <span class="faint" id="pbJumpState"></span>
      <span class="grow"></span>
      <button class="btn sm subtle" id="pbBackEv">← 返回事件</button>
    </div>
    <div class="pb">
      <aside class="pb-side">
        <section>
          <h4>镜头</h4>
          <div id="pbLenses"></div>
        </section>
        <section>
          <h4>日期</h4>
          <div class="daystrip" id="pbDays"></div>
          <div class="row tight">
            <input type="date" id="pbDate" value="${day}" style="flex:1">
            <button class="btn sm icon" id="pbPrev" title="前一天" aria-label="前一天">${icon("prev")}</button>
            <button class="btn sm icon" id="pbNext" title="后一天" aria-label="后一天">${icon("next")}</button>
          </div>
        </section>
        <section class="pb-summary-sec">
          <h4>当天</h4>
          <div id="pbSummary" class="dim"></div>
          <div id="pbQuick" class="row tight" style="margin-top:6px;flex-wrap:wrap"></div>
        </section>
      </aside>

      <div class="pb-main">
        <div class="pb-status" id="pbStatus" role="status">
          <span id="pbStatLens" class="mono"></span>
          <span id="pbStatDay" class="faint"></span>
          <span id="pbStatFrame" class="pb-frame-state faint fs-12"></span>
          <span class="grow"></span>
          <span id="pbStatTimes" class="faint fs-12"></span>
        </div>
        <div class="pb-player">
          <div class="pb-stage" id="pbStage">
            <video id="pbA" playsinline muted></video>
            <video id="pbB" playsinline muted></video>
            <div class="pb-empty" id="pbEmpty">选择时间轴上的位置开始播放</div>
            <div class="pb-gap hide" id="pbGap">
              <div id="pbGapText"></div>
              <div class="row tight" style="justify-content:center;margin-top:8px">
                <button class="btn sm" id="pbGapPrev">上一段</button>
                <button class="btn sm" id="pbGapNext">下一段</button>
              </div>
            </div>
            <div class="pb-buf hide" id="pbBuf"><span class="spin"></span>缓冲中…</div>
          </div>
          <div class="pctl">
            <button class="btn sm" id="pbPlay" title="播放/暂停（空格）">${icon("play")}播放</button>
            <button class="btn sm" id="pbMute" title="声音（M）">${icon("volume")}静音</button>
            <button class="btn sm icon" id="pbBack" title="后退 10 秒" aria-label="后退 10 秒">${icon("stepback")}</button>
            <button class="btn sm icon" id="pbFwd" title="前进 10 秒" aria-label="前进 10 秒">${icon("stepfwd")}</button>
            <span class="time" id="pbClock">--:--:--</span>
            <select id="pbSpeed" title="播放速度">
              ${SPEEDS.map((s) => `<option value="${s}" ${s === 1 ? "selected" : ""}>${s}×</option>`).join("")}
            </select>
            <span class="grow"></span>
            <button class="btn sm subtle" id="pbFit" title="画面填充方式">${fitMode === "cover" ? "填满裁切" : "原比例"}</button>
            <button class="btn sm subtle pctl-morebtn" id="pbMore" aria-expanded="false" aria-controls="pbMorePanel" title="更多播放操作">更多</button>
            <span class="pctl-more" id="pbMorePanel">
              <button class="btn sm" id="pbFrameBack" title="上一帧（,）">‹帧</button>
              <button class="btn sm" id="pbFrameFwd" title="下一帧（.）">帧›</button>
              <button class="btn sm" id="pbPrevSeg" title="上一段">${icon("prev")}上一段</button>
              <button class="btn sm" id="pbNextSeg" title="下一段">下一段${icon("next")}</button>
              <select id="pbQual" title="回放画质">
                ${QUALITIES.map((q) => `<option value="${q.h}" ${q.h === playHeight ? "selected" : ""}>${q.label}</option>`).join("")}
              </select>
              <button class="btn sm" id="pbLoop" title="循环当前段">${icon("refresh")}循环</button>
              <button class="btn sm subtle" id="pbSnap" title="抓拍当前帧">${icon("snap")}抓拍</button>
              <button class="btn sm subtle" id="pbSave" title="下载当前段">${icon("download")}下载</button>
              <button class="btn sm subtle" id="pbExport" title="导出时间轴选区（未选则导出当天）">${icon("export")}导出</button>
            </span>
            <button class="btn sm icon" id="pbFs" title="全屏" aria-label="全屏">${icon("expand")}</button>
          </div>
        </div>

        <div class="tl-wrap">
          <div class="tl-head">
            <span id="pbRange" class="mono"></span>
            <span id="pbSegInfo" class="faint fs-12"></span>
            <button class="btn sm ghost" id="pbZoomDay">全天</button>
            <button class="btn sm ghost" id="pbZoomHour">1 小时</button>
            <span class="grow"></span>
            <label class="inline fs-12"><input type="checkbox" id="pbAuto" checked> 自动连播</label>
            <label class="inline fs-12" title="跨过没有录像的时间段时直接跳到下一段，不再询问"><input type="checkbox" id="pbSkip"> 自动跳过无录像</label>
            <button class="btn sm ghost" id="pbNow">→ 最新</button>
          </div>
          <canvas class="tl-canvas" id="pbTl"></canvas>
          <div class="tl-strip" id="pbStripWrap">
            <img class="tl-strip-img hide" id="pbStrip" alt="">
            <div class="tl-strip-empty" id="pbStripHint">缩略图加载中…</div>
            <div class="tl-strip-cursor hide" id="pbStripCursor"></div>
            <div class="tl-strip-tip hide" id="pbStripTip"></div>
          </div>
          <div class="tl-legend">
            <span><i style="background:#2f81f7"></i>录像</span>
            <span><i style="background:${colorOf("person")}"></i>人</span>
            <span><i style="background:${colorOf("motion")}"></i>移动</span>
            <span><i style="background:#d29922"></i>有事件未保存</span>
            <span><i style="background:#8b949e"></i>查询未知/异常</span>
            <span class="faint pb-tl-hint">滚轮缩放 · 拖动选择 · 双击全天</span>
          </div>
        </div>

        <div class="row">
          <div class="seg" id="pbTabs">
            <button data-tab="segs" class="on">录像段</button>
            <button data-tab="detect">检测索引</button>
          </div>
          <span class="sub" id="pbSegCount"></span>
          <span class="grow"></span>
          <button class="btn sm ghost" id="pbToggleList">显示列表</button>
        </div>
        <div id="pbPaneSegs">
          <div class="pb-list hide" id="pbList"></div>
          <div class="pb-sel hide" id="pbSelBar">
            <span id="pbSelInfo"></span>
            <span class="grow"></span>
            <button class="btn sm ghost" id="pbSelClear">清除选择</button>
            <button class="btn sm danger" id="pbSelDel">批量删除</button>
          </div>
        </div>
        <div id="pbPaneDetect" class="hide">
          <div class="det-bar">
            <div class="chips" id="pbDetTypes"></div>
            <span class="grow"></span>
            <span class="faint fs-12" id="pbDetInfo">加载中…</span>
          </div>
          <canvas id="pbDetStrip" class="det-strip" height="44"></canvas>
          <div class="det-list" id="pbDetList"></div>
        </div>
      </div>
    </div>`;

  const $ = (id) => root.querySelector("#" + id);
  const dual = new DualVideo($("pbA"), $("pbB"));
  const setPlay = (on) => { $("pbPlay").innerHTML = on ? icon("pause") + "暂停" : icon("play") + "播放"; };
  const showBuf = (on) => { const n = $("pbBuf"); if (n) n.classList.toggle("hide", !on); };
  // Density: 聚焦 / 同屏 / 专注时间轴. It only changes how much room the media
  // takes; lens and day stay whatever the deep link or the user chose.
  let density = loadDensity();
  function applyDensity(v) {
    root.dataset.density = v;
    // 专注时间轴 opens the segment list so the timeline and list own the screen.
    if (v === "timeline") {
      const list = $("pbList");
      if (list && list.classList.contains("hide")) {
        list.classList.remove("hide");
        $("pbToggleList").textContent = "隐藏列表";
      }
    }
  }
  applyDensity(density);
  bindDensitySeg($("pbDensity"), (v) => { density = v; applyDensity(v); });
  // The stage only shows a video that has decoded a frame. Everything else —
  // empty stage before the first frame, gap, error — is a state card, never a
  // black rectangle that looks broken.
  const setStageFrame = (on) => {
    const st = $("pbStage");
    if (st) st.classList.toggle("has-frame", !!on);
    const f = $("pbStatFrame");
    if (f) f.textContent = on ? "已收到视频帧" : "";
  };
  dual.onPlayError = (err, v) => {
    if (v !== dual.current) return;
    if (err && err.name === "AbortError") return;
    clearTimeout(targetTimer);
    preloadPending = false;
    setPlay(false);
    setStageFrame(false);
    setJumpState("播放启动失败");
    toast("播放启动失败：" + ((err && err.message) || "浏览器拒绝播放"), "err");
    releaseStrip();
  };
  const fmtClockLabel = (ms) => (dayKey(ms) === day ? fmtHMS(ms) : fmtT(ms));
  // status bar: lens / day + the three distinct times the page must not blur
  // (indexed newest closed segment, open segment being written, last video frame).
  function paintDayMeta() {
    const ln = (lenses.find((l) => l.id === lens) || {}).name || lens;
    $("pbStatLens").textContent = ln;
    $("pbStatDay").textContent = day;
    const m = dayMeta;
    if (!m) { $("pbStatTimes").textContent = ""; return; }
    const parts = [];
    if (m.index_newest_ms) parts.push(`索引最新 ${fmtT(m.index_newest_ms)}`);
    else parts.push("索引暂无录像");
    if (m.open) {
      if (m.open.open) {
        const upto = Math.max(m.open.last_video_ms || 0, m.open.last_write_ms || 0);
        parts.push(`正在写入至 ${fmtT(upto || Date.now())}`);
      } else if (m.day === undefined) {
        parts.push("当前未在写入");
      }
    }
    if (m.last_frame_ms) parts.push(`最后收到视频帧 ${fmtT(m.last_frame_ms)}`);
    const mode = m.mode && (m.mode.effective || m.mode.configured);
    if (mode === "ai_targets") parts.push("录像模式：AI 目标（仅在确认的目标前后保存）");
    $("pbStatTimes").textContent = parts.join(" · ");
    $("pbStatTimes").title = parts.join("\n");
  }
  // When today's window holds no segment yet, say WHY honestly: policy idle
  // (ai_targets waits for a confirmed person/vehicle/pet), open segment still
  // being written, or index not closed yet. Never claim "no recording" without
  // evidence.
  function idleReason(from, to) {
    const m = dayMeta;
    const open = m && m.open;
    if (m && open && open.open) return `录像正在写入（${fmtHMS(open.start_ms || Date.now())} 开始，尚未闭合进索引）`;
    const mode = m && m.mode && (m.mode.effective || m.mode.configured);
    if (mode === "ai_targets") return "这段时间没有保存录像：AI 目标录像模式下，没有确认的人/车/宠物目标，属于策略结果，不是故障";
    if (mode === "schedule" || (m && m.mode && m.mode.schedule_paused)) return "这一刻处于录像计划之外，没有保存录像";
    if (m && m.last_frame_ms) return "这一刻没有索引录像；画面仍在输入，录像按当前模式尚未产生可播片段";
    return "这一天没有录像";
  }
  // Stage ratio follows the source video's metadata (not a fixed 16:9).
  function syncStageAR(v) {
    if (!v || !v.videoWidth || !v.videoHeight) return;
    const st = $("pbStage");
    if (st) st.style.setProperty("--stage-ar", `${v.videoWidth}/${v.videoHeight}`);
  }
  function setFit(mode) {
    fitMode = mode === "cover" ? "cover" : "contain";
    localStorage.setItem("kanjia_pb_fit", fitMode);
    $("pbStage").classList.toggle("fit-cover", fitMode === "cover");
    $("pbFit").textContent = fitMode === "cover" ? "填满裁切" : "原比例";
  }
  $("pbFit").onclick = () => setFit(fitMode === "cover" ? "contain" : "cover");
  setFit(fitMode);
  function showGap(text, prevSeg, nextSeg) {
    const g = $("pbGap");
    if (!g) return;
    $("pbGapText").textContent = text || "";
    g.classList.toggle("hide", !text);
    const p = $("pbGapPrev"), n = $("pbGapNext");
    p.classList.toggle("hide", !prevSeg); p.onclick = prevSeg ? () => startAt(prevSeg.start_ms) : null;
    n.classList.toggle("hide", !nextSeg); n.onclick = nextSeg ? () => startAt(nextSeg.start_ms) : null;
  }
  function gapAround(ms) {
    let prevSeg = null, nextSeg = null;
    for (const s of segments) {
      if (s.end_ms <= ms) prevSeg = s;
      else if (s.start_ms > ms && !nextSeg) nextSeg = s;
    }
    return { prevSeg, nextSeg };
  }
  function setJumpState(text) {
    const el = $("pbJumpState");
    if (el) el.textContent = text || "";
  }
  function paintSource() {
    const box = $("pbSource");
    if (!box) return;
    box.classList.toggle("hide", !source);
    if (!source) return;
    const ln = (lenses.find((l) => l.id === source.lens) || {}).name || source.lens;
    $("pbSourceText").textContent = `来自事件：${labelOf(source.type)} · ${ln} · ${fmtT(source.start)}${source.clip ? "" : "（切片未生成）"}`;
  }
  $("pbBackEv").onclick = () => { clearEventSource(); navigate("/events"); };
  paintSource();

  // Recordings carry the camera's sound since v0.27. Browsers refuse to start
  // playback with sound, so the page opens muted and remembers the choice.
  let pbMuted = localStorage.getItem("kanjia_pb_muted") !== "0";
  const setMuted = (on) => {
    pbMuted = on;
    localStorage.setItem("kanjia_pb_muted", on ? "1" : "0");
    for (const id of ["pbA", "pbB"]) $(id).muted = on;
    $("pbMute").innerHTML = icon("volume") + (on ? "静音" : "有声");
  };
  setMuted(pbMuted);

  ["pbA", "pbB"].forEach((id) => {
    const v = $(id);
    v.addEventListener("waiting", () => { if (v === dual.current) showBuf(true); });
    v.addEventListener("playing", () => {
      if (v !== dual.current) return;
      showBuf(false);
      setPlay(true);
      syncStageAR(v);
      setStageFrame(true);
      targetReady(v);
    });
    v.addEventListener("pause", () => { if (v === dual.current) setPlay(false); });
    v.addEventListener("loadedmetadata", () => { if (v === dual.current) syncStageAR(v); });
    v.addEventListener("resize", () => { if (v === dual.current) syncStageAR(v); });
    v.addEventListener("canplay", () => { if (v === dual.current) showBuf(false); });
    v.addEventListener("error", () => {
      if (v !== dual.current) return;
      showBuf(false);
      setPlay(false);
      setStageFrame(false);
      if (!v.currentSrc) return;
      clearTimeout(targetTimer);
      preloadPending = false;
      $("pbEmpty").classList.remove("hide");
      $("pbEmpty").textContent = "这段录像读取失败（文件不可读，或已过保留期）";
      setJumpState("读取失败");
      releaseStrip();
    });
    // Preloading the first segment paints a frame before the user presses play;
    // keeping the hint on top of it looks like a rendering bug. Either element
    // may be the one holding that frame.
    v.addEventListener("loadeddata", () => {
      if (v !== dual.current || !v.videoWidth) return;
      syncStageAR(v);
      setStageFrame(true);
      if (!jumpNotice) $("pbEmpty").classList.add("hide");
      targetReady(v);
    });
  });
  const tl = new Timeline($("pbTl"), {
    onSeek: (t) => startAt(t),
    onSelect: (a, b) => { selRange = { from: a, to: b }; startAt(a, b); },
    onHover: (t) => hoverStrip(t),
    onZoom: (from, to) => {
      $("pbRange").textContent = rangeLabel(from, to);
    },
  });
  $("pbTl").addEventListener("pointerleave", () => {
    $("pbStripCursor").classList.add("hide");
    $("pbStripTip").classList.add("hide");
  });

  // "00:00 – 00:00" reads like a bug; a full-day view names the day instead.
  const rangeLabel = (a, b) => (b - a >= 20 * 3600e3 ? `${day} 全天` : `${fmtHM(a)} – ${fmtHM(b)}`);
  function renderLenses() {
    $("pbLenses").innerHTML = lenses.map((l) => `
      <div class="lens-item ${l.id === lens ? "on" : ""}" data-lens="${esc(l.id)}">
        <span class="dot ${l.lens.record ? "on" : ""}"></span>
        <span>${esc(l.name)}</span>
      </div>`).join("");
    $("pbLenses").querySelectorAll("[data-lens]").forEach((n) => n.addEventListener("click", () => {
      lens = n.dataset.lens;
      lensMissing = false;
      renderLenses();
      loadDay();
    }));
  }

  function renderDays() {
    const base = dayStart(day);
    const days = [];
    for (let i = 6; i >= 0; i--) {
      const d = new Date(base);
      d.setDate(d.getDate() - i);
      days.push({ key: dayKey(d.getTime()), label: `${d.getMonth() + 1}/${d.getDate()}`, wd: "日一二三四五六"[d.getDay()] });
    }
    $("pbDays").innerHTML = days.map((d) => `
      <button data-day="${d.key}" class="${d.key === day ? "on" : ""}">${d.wd}<b>${d.label}</b></button>`).join("");
    $("pbDays").querySelectorAll("[data-day]").forEach((b) => b.addEventListener("click", () => {
      day = b.dataset.day;
      $("pbDate").value = day;
      renderDays();
      loadDay();
    }));
  }

  // Explain why the event's moment has no playable recording, in terms of the
  // data actually at hand. The message goes on the stage and into the source
  // bar; the wording never claims more than the index can prove.
  function jumpProblem(msg, kind) {
    jumpNotice = true;
    pendingNote = "";
    setStageFrame(false);
    const box = $("pbEmpty");
    box.classList.remove("hide");
    box.textContent = msg;
    setJumpState("没有可用录像");
    releaseStrip();
    if (kind !== "quiet") toast(msg, kind === "info" ? "" : "warn");
  }

  function jumpOffer(msg, seg) {
    jumpNotice = true;
    pendingNote = "";
    setStageFrame(false);
    const box = $("pbEmpty");
    box.classList.remove("hide");
    box.innerHTML = `${esc(msg)}<br><button class="btn sm" id="pbJumpEv">跳到最近一段 ${esc(fmtHMS(seg.start_ms))}</button>`;
    const b = box.querySelector("#pbJumpEv");
    if (b) b.onclick = () => { startAt(seg.start_ms); };
    setJumpState("该时刻没有录像");
    releaseStrip();
    toast(msg, "warn");
  }

  // 空日期不是错误：说明为什么没有，并给出可执行的动作（最近一段 / 前后有录像的日期）。
  async function loadEmptyState(myGen, from) {
    const box = $("pbEmpty");
    box.classList.remove("hide");
    box.textContent = "这一天没有录像";
    let nb = null;
    try {
      nb = await api(`/api/recordings/neighbors?lens=${encodeURIComponent(lens)}&t=${from}`, { signal: loadAbort ? loadAbort.signal : undefined });
    } catch (e) {
      if (myGen !== gen) return;
      box.innerHTML = `<div>这一天没有录像</div><div class="hint">无法确认其他日期是否有录像：${esc(e.message)}</div>`;
      return;
    }
    if (myGen !== gen) return;
    neighbors = nb;
    const shortDay = (ms) => fmtDate(ms).slice(5);
    let head = "这一天没有录像";
    if (!nb.count) head = "这个镜头还没有已保存的录像";
    let note = "";
    const m = nb.mode || null;
    const op = nb.open || null;
    if (op && op.open) {
      note = `当前正在写入一段录像（尚未闭合，索引里暂不可见）${op.last_video_ms ? ` · 最近画面 ${fmtAgo(op.last_video_ms)}` : ""}`;
    } else if (op && m && m.effective === "ai_targets" && op.buf_ms > 0) {
      note = `AI 目标待命中：预缓冲已覆盖 ${Math.round(op.buf_ms / 1000)} 秒，确认目标后才保存。`;
    } else if (m) {
      if (m.schedule_paused) note = "当前处于录像计划暂停时段，恢复后才会保存。";
      else if (m.fallback) note = "AI 检测不可用，已回退到动静录像；正在等待动静。";
      else if (m.effective === "ai_targets" && m.ai_healthy === false) note = `AI 检测不可用（${m.ai_reason || "未就绪"}），AI 目标录像不会触发。`;
      else if (m.effective === "ai_targets") note = "当前为 AI 目标录像：待命中不落盘，只有确认目标时才保存。";
      else if (m.effective === "motion") note = "当前为动静录像：只有画面变化时才保存。";
    }
    const btns = [];
    if (nb.latest) btns.push(`<button class="btn sm" data-empty="latest">播放最近已保存录像 · ${esc(shortDay(nb.latest.start_ms))} ${esc(fmtHMS(nb.latest.start_ms))}</button>`);
    if (nb.prev) btns.push(`<button class="btn sm subtle" data-empty="prev">前一个有录像的日期 · ${esc(shortDay(nb.prev.start_ms))}</button>`);
    if (nb.next) btns.push(`<button class="btn sm subtle" data-empty="next">后一个有录像的日期 · ${esc(shortDay(nb.next.start_ms))}</button>`);
    box.innerHTML = `<div>${esc(head)}</div>${note ? `<div class="hint">${esc(note)}</div>` : ""}${
      btns.length ? `<div class="row tight" style="justify-content:center;flex-wrap:wrap">${btns.join("")}</div>` : ""}`;
    box.querySelectorAll("[data-empty]").forEach((b) => {
      b.onclick = () => {
        const seg = b.dataset.empty === "latest" ? nb.latest : nb[b.dataset.empty];
        if (seg) goToSegment(seg);
      };
    });
  }

  // 跳到某段录像所在的日期，并直接定位到它的开头。
  function goToSegment(seg) {
    day = dayKey(seg.start_ms);
    const di = $("pbDate");
    if (di) di.value = day;
    renderDays();
    seekMS = seg.start_ms;
    loadDay();
  }

  // 当天有录像时：给最早/最近两段一个一键入口，不必在时间轴上找。
  function renderQuick() {
    const q = $("pbQuick");
    if (!q) return;
    if (!segments.length) { q.innerHTML = ""; return; }
    const first = segments[0], last = segments[segments.length - 1];
    q.innerHTML = `<button class="btn sm ghost" data-q="first">最早 ${esc(fmtHMS(first.start_ms))}</button>
      <button class="btn sm ghost" data-q="last">最近 ${esc(fmtHMS(last.start_ms))}</button>`;
    q.querySelectorAll("[data-q]").forEach((b) => {
      b.onclick = () => startAt((b.dataset.q === "first" ? first : last).start_ms);
    });
  }

  // Land the event's own time on the same lens, or say precisely why it
  // cannot: never silently slide onto an unrelated segment or another lens.
  // Deep links without an event source keep the old seek behaviour.
  async function resolveJump(t) {
    const myGen = gen;
    if (!source) { startAt(t); return; }
    if (loadError) { jumpProblem(`录像数据加载失败：${loadError}`); return; }
    const evStart = source.start;
    const evEnd = Math.max(evStart, source.end || evStart);
    // Half-open segment intervals: a moment exactly on a boundary belongs to
    // the segment that starts there, not the one that ended there.
    let hit = segments.find((s, i) => t >= s.start_ms && (t < s.end_ms || (i === segments.length - 1 && t <= s.end_ms)));
    let at = t;
    let note = "";
    if (!hit) {
      // The event may begin before the recording does, or end inside a segment
      // that started after it. Land on the first frame that actually exists.
      hit = segments.find((s) => s.start_ms <= evEnd && s.end_ms > evStart);
      if (hit) {
        at = Math.max(t, hit.start_ms);
        if (at > t) note = `事件时刻没有录像，从本段开头 ${fmtHMS(hit.start_ms)} 开始`;
      }
    }
    if (hit) {
      pendingNote = note;
      startAt(at);
      if (hit.error) toast(`该录像段报告异常：${hit.error}`, "warn");
      return;
    }
    let stats = null;
    let statsFailed = false;
    try {
      stats = await api(`/api/recordings/stats?lens=${encodeURIComponent(lens)}`, { signal: loadAbort ? loadAbort.signal : undefined });
    } catch (e) {
      if (myGen !== gen) return;
      statsFailed = true;
    }
    if (myGen !== gen) return;
    if (statsFailed || !stats) {
      jumpProblem("录像索引查询失败，暂时无法确认该时刻有没有录像");
      return;
    }
    if (!stats.count) {
      jumpProblem("这个镜头目前没有任何录像");
      return;
    }
    if (stats.oldest_ms && evEnd < stats.oldest_ms) {
      jumpProblem(`事件时间早于最早可用录像（最早 ${fmtT(stats.oldest_ms)}）`, "info");
      return;
    }
    const ahead = stats.newest_ms && t > stats.newest_ms
      ? `当前索引最新录像到 ${fmtT(stats.newest_ms)}，还没有 ${fmtHMS(t)} 的录像（可能尚未生成或尚未写入索引）`
      : "";
    if (!segments.length) {
      jumpProblem(`这一天（${day}）没有该镜头的录像${ahead ? "；" + ahead : ""}`, ahead ? "info" : "quiet");
      return;
    }
    if (ahead) {
      jumpProblem(ahead, "info");
      return;
    }
    if (segments.length) {
      const dist = (s) => (t < s.start_ms ? s.start_ms - t : t > s.end_ms ? t - s.end_ms : 0);
      const nearest = segments.reduce((a, s) => (dist(s) < dist(a) ? s : a));
      jumpOffer(`事件时间 ${fmtHMS(t)} 没有录像；当天最近一段在 ${fmtHMS(nearest.start_ms)}–${fmtHMS(nearest.end_ms)}`, nearest);
      return;
    }
  }

  // Local calendar day → [from, to). setDate keeps DST days at 23/25 h instead
  // of assuming every day is 86400e3 ms.
  function dayBounds() {
    const from = dayStart(day);
    const d = new Date(from);
    d.setDate(d.getDate() + 1);
    return { from, to: d.getTime() };
  }

  // Drop the current playback and any pending target. Called before a new day
  // load and on disposal so a slow request/transcode cannot keep running or
  // write its frame into the next view.
  function cancelPlayback() {
    clearTimeout(targetTimer);
    targetToken++;
    preloadPending = false;
    pendingNote = "";
    stripAfterTarget = null;
    idx = -1;
    clockBase = 0;
    cursorMS = 0;
    dual.stop();
    setPlay(false);
    showBuf(false);
  }

  // The strip costs up to twelve ffmpeg seeks the first time. It is only
  // fetched after the target's first frame (or its no-recording answer), and
  // never ahead of the target request: see releaseStrip().
  function releaseStrip() {
    if (!stripAfterTarget) return;
    const st = stripAfterTarget;
    stripAfterTarget = null;
    clearTimeout(stripTimer);
    stripTimer = setTimeout(() => {
      if (st.gen !== gen) return;
      loadStrip(st.from, st.to, st.gen);
    }, 600);
  }

  async function loadDay() {
    if (!lens) return;
    const myGen = ++gen;
    if (loadAbort) { try { loadAbort.abort(); } catch {} }
    loadAbort = new AbortController();
    const sig = loadAbort.signal;
    clearTimeout(stripTimer);
    cancelPlayback();
    setStageFrame(false);
    const { from, to } = dayBounds();
    const wantJump = !!seekMS;
    selected.clear();
    selRange = null;
    loadError = "";
    jumpNotice = false;
    pendingNote = "";
    neighbors = null;
    setJumpState(wantJump ? "正在定位事件时间…" : "");
    $("pbSummary").textContent = "加载中…";
    let recs = null, evs = null, tli = null;
    try {
      [recs, evs, tli] = await Promise.all([
        api(`/api/recordings?lens=${encodeURIComponent(lens)}&from=${from}&to=${to}&limit=2000`, { signal: sig }),
        api(`/api/events?lens=${encodeURIComponent(lens)}&from=${from}&to=${to}&limit=500`, { signal: sig }).catch(() => ({ events: [] })),
        api(`/api/timeline?lens=${encodeURIComponent(lens)}&from=${from}&to=${to}&limit=2000`, { signal: sig }).catch(() => null),
      ]);
    } catch (e) {
      if (myGen !== gen) return;
      loadError = e.message;
      toast(e.message, "err");
      recs = { segments: [] }; evs = { events: [] };
    }
    if (myGen !== gen) return;
    dayMeta = tli || null;
    segments = ((recs && recs.segments) || []).slice().sort((a, b) => a.start_ms - b.start_ms);
    events = (evs && evs.events) || [];
    paintDayMeta();
    const bytes = segments.reduce((s, x) => s + (x.bytes || 0), 0);
    const limitHit = segments.length >= 2000;
    const dayName = (lenses.find((l) => l.id === lens) || {}).name || lens;
    $("pbSummary").innerHTML = `<div class="kv tight-kv">
      <dt>镜头</dt><dd>${esc(dayName)}</dd>
      <dt>录像</dt><dd class="num">${segments.length}${limitHit ? "+" : ""} 段 · ${fmtB(bytes)}</dd>
      <dt>事件</dt><dd class="num">${events.length} 条</dd>
    </div>${limitHit ? `<div class="faint fs-12">索引已达 2000 段上限，较早的录像未列出</div>` : ""}`;
    $("pbSegCount").textContent = `${segments.length} 段`;
    const hd = $("pbHeadDay");
    if (hd) hd.textContent = `${dayName} · ${day}`;
    tl.day = { from, to };
    tl.setData(segments, events, { queryFailed: !!loadError, spans: (dayMeta && dayMeta.spans) || [], open: (dayMeta && dayMeta.open) || null });
    tl.setView(from, to);
    $("pbRange").textContent = rangeLabel(from, to);
    idx = -1;
    $("pbSegInfo").textContent = "";
    $("pbEmpty").classList.remove("hide");
    $("pbEmpty").textContent = segments.length ? "选择时间轴上的位置开始播放" : idleReason(from, to);
    if (loadError) $("pbEmpty").textContent = `录像数据加载失败：${loadError}`;
    if (wantJump && !loadError) $("pbEmpty").textContent = "正在定位事件时间…";
    renderList();
    renderQuick();
    detItems = [];
    detPoints = [];
    if (pane === "detect") loadDetections();
    if (!wantJump) {
      if (loadError) {
        $("pbStrip").classList.add("hide");
        $("pbStripHint").classList.remove("hide");
        $("pbStripHint").textContent = "索引查询失败，录像状态未知";
      } else {
        loadStrip(from, to, myGen);
      }
      // No target: park the clock on the first segment so it does not read
      // --:--:-- while the page sits idle waiting for a click.
      if (segments.length) {
        const first = segments[0];
        dual.preload(segURL(first, 0), first.start_ms);
        $("pbClock").textContent = fmtClockLabel(first.start_ms);
        $("pbClock").title = fmtT(first.start_ms);
      } else if (!loadError) {
        await loadEmptyState(myGen, from);
      }
    } else {
      // Target-first: nothing is preloaded or transcoded for the first segment
      // and the preview strip waits until the target frame (or the answer that
      // there is none) so they cannot compete with the one request that matters.
      $("pbClock").textContent = "--:--:--";
      $("pbClock").title = "";
      stripAfterTarget = { from, to, gen: myGen };
      const t = seekMS;
      seekMS = 0;
      await resolveJump(t);
      if (myGen !== gen) return;
    }
  }

  // The strip answers "what is in this day" before the user clicks: twelve
  // frames across 24 h, drawn as one JPEG. It costs the server a dozen ffmpeg
  // seeks the first time and nothing afterwards, so it is fetched per day
  // rather than per hover.
  function loadStrip(from, to, myGen) {
    stripFrom = from;
    stripTo = to;
    const img = $("pbStrip");
    const hint = $("pbStripHint");
    img.classList.add("hide");
    hint.classList.remove("hide");
    if (!segments.length) {
      hint.textContent = "这一天没有录像";
      return;
    }
    hint.textContent = "缩略图加载中…";
    const url = mediaURL(
      `/api/thumbs/strip?lens=${encodeURIComponent(lens)}&from=${from}&to=${to}&cols=${stripCols}`
    );
    // A detached Image keeps a failed request from leaving a broken icon in
    // the band; only a load that still matches the current day is painted.
    const probe = new Image();
    probe.onload = () => {
      if (myGen !== gen || stripFrom !== from || stripTo !== to) return;
      img.src = probe.src;
      img.classList.remove("hide");
      hint.classList.add("hide");
    };
    probe.onerror = () => {
      if (myGen !== gen || stripFrom !== from || stripTo !== to) return;
      hint.textContent = "这一天没有可用的缩略图";
    };
    probe.src = url;
  }

  // Hovering the timeline shows which cell the cursor is over and what span it
  // covers — a preview that is two hours wide is still enough to tell daylight
  // from IR, or a car from an empty yard.
  function hoverStrip(t) {
    const cursor = $("pbStripCursor");
    const tip = $("pbStripTip");
    if (!stripTo || stripTo <= stripFrom) return;
    const frac = Math.min(1, Math.max(0, (t - stripFrom) / (stripTo - stripFrom)));
    cursor.style.left = `calc(${(frac * 100).toFixed(3)}% - 1px)`;
    cursor.classList.remove("hide");
    const cellMS = (stripTo - stripFrom) / stripCols;
    const i = Math.min(stripCols - 1, Math.floor(frac * stripCols));
    const a = stripFrom + i * cellMS;
    tip.textContent = `${fmtHMS(a)} – ${fmtHMS(a + cellMS)}`;
    // Keep the label inside the band: at the far right it would hang off.
    tip.style.left = `${Math.min(86, Math.max(0, frac * 100 - 6)).toFixed(2)}%`;
    tip.classList.remove("hide");
  }

  // 每段录像里出现过的检测类别（只统计与片段区间相交的事件），用于在列表里
  // 直接判断哪段值得看。没有事件就留空，不写"无事件"占位。
  function segEvents(s) {
    const counts = {};
    for (const e of events) {
      if (e.end_ms > s.start_ms && e.start_ms < s.end_ms) counts[e.type] = (counts[e.type] || 0) + 1;
    }
    return Object.entries(counts).sort((a, b) => b[1] - a[1]).slice(0, 3)
      .map(([t, n]) => `${labelOf(t)}×${n}`).join(" ");
  }

  function renderList() {
    const box = $("pbList");
    box.innerHTML = segments.length ? `<div class="table-wrap"><table><thead><tr>
        <th style="width:34px"><input type="checkbox" id="pbAll" title="全选当天" ${selected.size && selected.size === segments.length ? "checked" : ""}></th>
        <th>开始</th><th>时长</th><th>大小</th><th>分辨率</th><th>事件</th><th></th></tr></thead><tbody>
      ${segments.map((s, i) => `<tr class="${selected.has(s.id) ? "sel" : ""}">
        <td><input type="checkbox" data-pick="${s.id}" ${selected.has(s.id) ? "checked" : ""}></td>
        <td>${fmtHM(s.start_ms)}</td><td>${fmtDur(s.end_ms - s.start_ms)}</td><td>${fmtB(s.bytes)}</td>
        <td>${s.width}×${s.height} ${esc(s.codec)}</td>
        <td class="fs-12">${esc(segEvents(s))}</td>
        <td style="text-align:right;white-space:nowrap"><button class="btn sm" data-play="${i}">播放</button>
          <a class="btn sm ghost" href="${mediaURL("/media/" + s.id)}" download>下载</a>
          <button class="btn sm danger" data-del="${s.id}">删除</button></td></tr>`).join("")}
      </tbody></table></div>` : empty("这一天没有已保存的录像");

    box.querySelectorAll("[data-play]").forEach((b) => b.addEventListener("click", () => {
      const s = segments[Number(b.dataset.play)];
      startAt(s.start_ms);
    }));
    box.querySelectorAll("[data-del]").forEach((b) => b.addEventListener("click", async () => {
      const ok = await confirmDialog({ title: "删除录像段", text: "文件会立即从磁盘删除，无法恢复。", danger: true, okText: "删除" });
      if (!ok) return;
      try {
        await api("/api/recordings/" + b.dataset.del, { method: "DELETE" });
        toast("已删除", "ok");
        loadDay();
      } catch (e) { toast(e.message, "err"); }
    }));
    box.querySelectorAll("[data-pick]").forEach((cb) => cb.addEventListener("change", () => {
      const id = Number(cb.dataset.pick);
      if (cb.checked) selected.add(id); else selected.delete(id);
      cb.closest("tr")?.classList.toggle("sel", cb.checked);
      updateSelBar();
    }));
    const all = box.querySelector("#pbAll");
    if (all) all.addEventListener("change", () => {
      selected.clear();
      if (all.checked) segments.forEach((s) => selected.add(s.id));
      box.querySelectorAll("[data-pick]").forEach((cb) => { cb.checked = all.checked; cb.closest("tr")?.classList.toggle("sel", all.checked); });
      updateSelBar();
    });
    updateSelBar();
  }

  // Bulk removal: a month of motion-only nights is hundreds of segments, and
  // deleting them one dialog at a time is the kind of detail that makes the
  // page feel unfinished.
  function updateSelBar() {
    const bar = $("pbSelBar");
    const n = selected.size;
    bar.classList.toggle("hide", n === 0);
    if (!n) return;
    let bytes = 0, dur = 0;
    for (const s of segments) {
      if (selected.has(s.id)) { bytes += s.bytes || 0; dur += s.end_ms - s.start_ms; }
    }
    $("pbSelInfo").textContent = `已选 ${n} 段 · ${fmtB(bytes)} · ${fmtDur(dur)}`;
  }

  // ---- detection index -------------------------------------------------
  // The ribbon answers "when was something happening today" without replaying
  // the day: 5-minute buckets from /api/detections, stacked by type, plus a
  // thumbnail list that jumps straight to the moment.

  function setPane(p) {
    pane = p;
    $("pbTabs").querySelectorAll("[data-tab]").forEach((b) => b.classList.toggle("on", b.dataset.tab === p));
    $("pbPaneSegs").classList.toggle("hide", p !== "segs");
    $("pbPaneDetect").classList.toggle("hide", p !== "detect");
    $("pbToggleList").classList.toggle("hide", p !== "segs");
    if (p === "detect") loadDetections();
  }

  function renderDetChips() {
    const box = $("pbDetTypes");
    box.innerHTML = Object.keys(TYPE_LABEL).map((t) => `
      <button class="chip-btn ${detTypes.has(t) ? "on" : ""}" data-det-type="${t}">
        <i class="det-dot" style="background:${colorOf(t)}"></i>${labelOf(t)}</button>`).join("");
    box.querySelectorAll("[data-det-type]").forEach((b) => {
      b.onclick = () => {
        const t = b.dataset.detType;
        if (detTypes.has(t)) detTypes.delete(t); else detTypes.add(t);
        b.classList.toggle("on");
        loadDetections();
      };
    });
  }

  async function loadDetections() {
    if (detLoading) return;
    const myGen = gen;
    detLoading = true;
    $("pbDetInfo").textContent = "加载中…";
    const { from, to } = dayBounds();
    const types = [...detTypes].join(",");
    const qs = `/api/detections?lens=${encodeURIComponent(lens)}&from=${from}&to=${to}&bucket=5m&limit=200${types ? `&types=${encodeURIComponent(types)}` : ""}`;
    try {
      const r = await api(qs);
      if (myGen !== gen) { detLoading = false; return; }
      detPoints = r.points || [];
      detItems = (r.items || []).slice().sort((a, b) => a.start_ms - b.start_ms);
      renderDetChips();
      drawDetStrip();
      renderDetList();
      $("pbDetInfo").textContent = detItems.length
        ? `${r.total} 次检测 · ${detItems.length} 条可跳转`
        : "这一天没有检测记录";
    } catch (e) {
      if (myGen !== gen) { detLoading = false; return; }
      $("pbDetInfo").textContent = e.message;
    }
    detLoading = false;
  }

  function drawDetStrip() {
    const c = $("pbDetStrip");
    if (!c) return;
    const w = c.clientWidth || 600, h = 44;
    const dpr = window.devicePixelRatio || 1;
    c.width = Math.round(w * dpr);
    c.height = Math.round(h * dpr);
    const g = c.getContext("2d");
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
    g.clearRect(0, 0, w, h);
    const { from, to } = dayBounds();
    const span = to - from;
    g.fillStyle = "rgba(255,255,255,.04)";
    g.fillRect(0, 0, w, h);
    // 6-hour grid so the ribbon can be read without the axis below it.
    g.strokeStyle = "rgba(255,255,255,.08)";
    for (let i = 1; i < 4; i++) {
      const x = Math.round((w * i) / 4) + 0.5;
      g.beginPath(); g.moveTo(x, 0); g.lineTo(x, h); g.stroke();
    }
    const sums = new Map();
    for (const p of detPoints) {
      const k = p.ms;
      if (!sums.has(k)) sums.set(k, {});
      const m = sums.get(k);
      m[p.type] = (m[p.type] || 0) + p.count;
    }
    const buckets = [...sums.keys()].sort((a, b) => a - b);
    let max = 1;
    for (const k of buckets) {
      let t = 0;
      for (const v of Object.values(sums.get(k))) t += v;
      if (t > max) max = t;
    }
    const bw = Math.max(1, Math.ceil((5 * 60e3 / span) * w));
    for (const k of buckets) {
      const x = ((k - from) / span) * w;
      let y = h;
      for (const [t, n] of Object.entries(sums.get(k))) {
        const bh = Math.max(1, (n / max) * (h - 4));
        g.fillStyle = colorOf(t);
        g.fillRect(x, y - bh, bw, bh);
        y -= bh;
      }
    }
    if (clockBase >= from && clockBase < from + span) {
      const x = Math.round(((clockBase - from) / span) * w) + 0.5;
      g.strokeStyle = "#e7edf5";
      g.beginPath(); g.moveTo(x, 0); g.lineTo(x, h); g.stroke();
    }
  }

  function renderDetList() {
    const box = $("pbDetList");
    if (!detItems.length) {
      box.innerHTML = empty("没有检测记录，先确认该镜头的运动或 AI 检测是开着的");
      return;
    }
    box.innerHTML = detItems.slice().reverse().map((e) => `
      <div class="det-item" data-det="${e.id}">
        <img class="det-thumb" loading="lazy" src="${mediaURL(`/api/events/${e.id}/thumb`)}" alt="">
        <div class="det-main">
          <div class="row tight">
            <span class="badge" style="border-color:${colorOf(e.type)}"><i class="det-dot" style="background:${colorOf(e.type)}"></i>${labelOf(e.type)}</span>
            <b class="mono">${fmtHMS(e.start_ms)}</b>
            <span class="faint fs-12">${fmtDur(e.end_ms - e.start_ms)}</span>
            ${e.score ? `<span class="faint fs-12">${Math.round(e.score * 100)}%</span>` : ""}
          </div>
          <div class="det-sub faint fs-12">${e.has_person ? "含人" : ""}${e.clip_path ? " · 有切片" : ""}</div>
        </div>
        <button class="btn sm" data-det-play="${e.id}">播放</button>
      </div>`).join("");
    const jump = (id) => {
      const e = detItems.find((x) => x.id === id);
      if (e) jumpToDetection(e);
    };
    box.querySelectorAll("[data-det]").forEach((n) => { n.onclick = () => jump(Number(n.dataset.det)); });
    box.querySelectorAll("[data-det-play]").forEach((b) => {
      b.onclick = (ev) => { ev.stopPropagation(); jump(Number(b.dataset.detPlay)); };
    });
  }

  // Start a couple of seconds early: a person is usually already in frame when
  // the detector fires, and landing exactly on start_ms cuts that away.
  function jumpToDetection(e) {
    const target = Math.max(e.start_ms - 3000, (segments[0] || {}).start_ms || 0);
    startAt(target);
    tl.setCursor(e.start_ms);
  }

  function stepDetection(dir) {
    if (!detItems.length) { toast("没有检测记录", "warn"); return; }
    const now = clockBase + (dual.current ? dual.current.currentTime * 1000 : 0);
    let pick = null;
    if (dir > 0) pick = detItems.find((e) => e.start_ms > now + 500);
    else pick = [...detItems].reverse().find((e) => e.start_ms < now - 1500);
    if (!pick) { toast(dir > 0 ? "已经是最后一个检测" : "已经是第一个检测", "", 1200); return; }
    jumpToDetection(pick);
  }

  // Recordings are HEVC. Chrome/Firefox only decode that with hardware support,
  // and a 36 MB segment does not fit through a thin link anyway, so playback
  // defaults to a 720p H.264 rendition that the server transcodes on the fly
  // starting at the requested offset. ?h=1080 / hevc keeps the original.
  const segURL = (s, from = 0) => {
    const base = mediaURL("/media/" + s.id);
    // h=0 means "original": no transcode unless the client cannot decode HEVC.
    if (s.codec === "h264") return base;
    if (!playHeight) return base;
    return base + "&codec=h264&h=" + playHeight + "&from=" + Math.max(0, from).toFixed(2);
  };

  function findIndex(ms) {
    for (let i = 0; i < segments.length; i++) {
      const last = i === segments.length - 1;
      if (ms >= segments[i].start_ms && (ms < segments[i].end_ms || (last && ms <= segments[i].end_ms))) return i;
    }
    // next segment that starts after ms
    for (let i = 0; i < segments.length; i++) if (segments[i].start_ms > ms) return i;
    return -1;
  }

  // A target is "located" only once the current element really decoded a frame
  // for the current request. loadeddata/playing from a retired element, or for
  // an earlier generation, are ignored.
  function targetReady(v) {
    if (!v || v !== dual.current || !preloadPending) return;
    if (v.readyState < 2 || !v.videoWidth) return;
    preloadPending = false;
    clearTimeout(targetTimer);
    setJumpState(source ? (pendingNote || "已定位到事件时间") : "");
    if (pendingNote) { toast(pendingNote, "", 2200); pendingNote = ""; }
    releaseStrip();
    if (autoNext) preloadNext();
  }

  // The selected segment's stored codec/resolution/bitrate is independent of
  // the playback rendition chosen in the quality menu. Show both so "720p" is
  // never mistaken for the saved quality.
  function segInfoText(s) {
    if (!s) return "";
    const codec = (s.codec || "").toUpperCase();
    const res = s.width && s.height ? `${s.width}×${s.height}` : "";
    const dur = Math.max(0, (s.end_ms - s.start_ms) / 1000);
    const kbps = dur > 0 && s.bytes ? Math.round((s.bytes * 8) / dur / 1000) : 0;
    const direct = s.codec === "h264" || !playHeight;
    const play = direct
      ? (s.codec === "hevc" ? "原始 HEVC 直出（不转码）" : "原始文件直出（不转码）")
      : `${playHeight}p 兼容转码（H.264）`;
    return `分段 ${[codec, res, kbps ? `${kbps} kbps` : ""].filter(Boolean).join(" ")} · 播放 ${play}`;
  }

  function startAt(ms, endMS, opts) {
    if (!segments.length) return;
    const autoplay = !opts || opts.autoplay !== false;
    let i = findIndex(ms);
    if (i < 0) { toast("该时间之后没有录像", "warn"); releaseStrip(); return; }
    const s = segments[i];
    let at = ms;
    if (at < s.start_ms) {
      // The requested moment is in a gap; findIndex returned the next segment.
      // Say where we actually land instead of claiming the gap was played, and
      // show how long the gap is with previous/next segment buttons.
      const g = gapAround(ms);
      const gFrom = g.prevSeg ? g.prevSeg.end_ms : (tl.day && tl.day.from) || s.start_ms;
      const gapSec = Math.max(0, Math.round((s.start_ms - Math.min(ms, gFrom)) / 1000));
      at = s.start_ms;
      showGap(`该时刻没有录像（空档约 ${fmtDur(gapSec * 1000)}），已从下一段 ${fmtHMS(s.start_ms)} 开始`, g.prevSeg, s);
      toast(`该时刻没有录像，从下一段 ${fmtHMS(s.start_ms)} 开始`, "", 2200);
    } else {
      showGap("");
    }
    jumpNotice = false;
    const offset = Math.max(0, (at - s.start_ms) / 1000);
    idx = i;
    cursorMS = at;
    $("pbSegInfo").textContent = segInfoText(s);
    $("pbEmpty").classList.add("hide");
    showBuf(true);
    clearTimeout(targetTimer);
    const token = ++targetToken;
    preloadPending = true;
    // The transcoded stream already starts at the requested offset, so only a
    // direct (H.264) segment needs an in-element seek.
    const seek = s.codec === "h264" || !playHeight ? offset : 0;
    // A direct segment is seeked inside the element, so its timeline already
    // carries the offset. A transcoded response is rebased to zero at the
    // offset the server started from, so the base has to include it.
    clockBase = s.start_ms + (seek > 0 ? 0 : offset * 1000);
    setStageFrame(false);
    const v = dual.play(segURL(s, offset), seek, { autoplay });
    v.dataset.base = String(clockBase);
    dual.setRate(speed);
    updateClock();
    setJumpState(source ? "正在加载目标录像…" : "正在加载…");
    // The swapped-in element may already hold the preloaded frame (loadeddata
    // fires before the visibility swap for a preloaded segment).
    if (v.readyState >= 2 && v.videoWidth) {
      setStageFrame(true);
      if (!jumpNotice) $("pbEmpty").classList.add("hide");
      showBuf(false);
    }
    if (autoplay) {
      // The play button follows real playback (playing/pause events), not the
      // mere request to play.
      setPlay(false);
    } else {
      // Frame stepping while paused must not run the stream: any playback that
      // slips through shifts the wall clock away from the frame we asked for.
      v.pause();
      setPlay(false);
    }
    targetTimer = setTimeout(() => {
      if (token !== targetToken) return;
      if (v === dual.current && v.readyState >= 2 && v.videoWidth) return;
      setJumpState(source ? "正在加载目标录像（较慢，仍在等待）…" : "正在加载（较慢，仍在等待）…");
      // The timeline strip must not stay empty forever while a slow transcode
      // runs; after this long the user needs the rest of the page to work.
      releaseStrip();
    }, 12000);
    if (endMS) {
      // selection playback: stop at the end of the selected range
      const stopAt = endMS;
      const onTime = () => {
        if (v !== dual.current) return;
        const now = clockBase + v.currentTime * 1000;
        if (now >= stopAt) {
          v.pause();
          v.removeEventListener("timeupdate", onTime);
          setPlay(false);
        }
      };
      v.addEventListener("timeupdate", onTime);
    }
  }

  // 下一段开始时间：两段区间重叠时（共享前录/尾段），从上一段已经播到的位置之后
  // 接上，避免把同一段画面再放一遍；完全被覆盖的段会自然跳到再下一段。
  function nextStart(i) {
    const prev = i > 0 ? segments[i - 1] : null;
    let at = segments[i].start_ms;
    if (prev && prev.end_ms > at) at = prev.end_ms;
    return at;
  }

  function preloadNext() {
    if (!autoNext) return;
    const i = idx + 1;
    const next = segments[i];
    if (!next) return;
    const at = nextStart(i);
    if (at >= next.end_ms && i < segments.length - 1) return; // 完全被覆盖，等 onEnded 再算
    dual.preload(segURL(next, Math.max(0, (at - next.start_ms) / 1000)), at);
  }

  function playIndex(i) {
    if (i < 0 || i >= segments.length) return;
    startAt(nextStart(i));
  }

  dual.onEnded = () => {
    const cur = segments[idx];
    const next = segments[idx + 1];
    if (loop && cur) { startAt(cur.start_ms); return; }
    if (!next) { setPlay(false); $("pbEmpty").classList.remove("hide"); $("pbEmpty").textContent = "当天录像已结束"; return; }
    if (!autoNext) { setPlay(false); return; }
    const gap = next.start_ms - (cur ? cur.end_ms : Date.now());
    if (gap > GAP_SKIP) {
      if (autoSkip) { toast(`已跳过未保存的 ${fmtDur(gap)}`, "", 2200); playIndex(idx + 1); return; }
      $("pbEmpty").classList.remove("hide");
      $("pbEmpty").innerHTML = `距下一段还有 ${fmtDur(gap)}<br><button class="btn sm" id="pbJump">跳到下一段</button>`;
      const jump = root.querySelector("#pbJump");
      if (jump) jump.onclick = () => playIndex(idx + 1);
      setPlay(false);
      return;
    }
    if (gap > 1000) toast(`已跳过未保存的 ${fmtDur(gap)}`, "", 1600);
    playIndex(idx + 1);
  };

  function updateClock() {
    const s = segments[idx];
    if (!s) return;
    const v = dual.current;
    const now = clockBase + (v.currentTime || 0) * 1000;
    cursorMS = now;
    $("pbClock").textContent = fmtClockLabel(now);
    $("pbClock").title = fmtT(now);
    tl.setCursor(now);
  }

  ["pbA", "pbB"].forEach((id) => {
    $(id).addEventListener("timeupdate", () => {
      if (dual.current && dual.current.id === id) updateClock();
    });
  });

  $("pbPlay").onclick = () => {
    const v = dual.current;
    // After DualVideo.stop() the element has no src attribute, but Chrome keeps
    // the stale currentSrc of the previous resource; only the attribute tells
    // whether this element actually has something to play.
    if (!v.getAttribute("src")) { startAt(segments[0] ? segments[0].start_ms : Date.now()); return; }
    if (v.paused) {
      v.play().catch((err) => {
        if (err && err.name === "AbortError") return;
        toast("播放启动失败：" + ((err && err.message) || "浏览器拒绝播放"), "err");
        setPlay(false);
      });
    }
    else { v.pause(); setPlay(false); }
  };
  $("pbMute").onclick = () => setMuted(!pbMuted);
  $("pbBack").onclick = () => seekBy(-10);
  $("pbFwd").onclick = () => seekBy(10);
  $("pbPrevSeg").onclick = () => playIndex(idx - 1);
  $("pbNextSeg").onclick = () => playIndex(idx + 1);
  $("pbSpeed").onchange = (e) => { speed = Number(e.target.value); dual.setRate(speed); };
  $("pbQual").onchange = (e) => {
    let h = Number(e.target.value);
    if (h === 0 && !supportsHEVC()) {
      toast("当前浏览器解码不了 HEVC，已保持 720p 转码", "warn");
      h = 720;
      e.target.value = "720";
    }
    playHeight = h;
    localStorage.setItem("kanjia_play_height", String(h));
    const at = clockBase + (dual.current.currentTime || 0) * 1000;
    if (dual.current.src) startAt(at);
    else toast("画质：" + (h ? h + "p 兼容转码" : "原画（原始文件不转码）"), "", 1200);
  };
  $("pbLoop").onclick = (e) => {
    loop = !loop;
    e.currentTarget.classList.toggle("primary", loop);
    toast(loop ? "循环当前段" : "取消循环", "", 1200);
  };
  $("pbSnap").onclick = () => {
    if (!snapshot(dual.current, `kanjia-${fmtHMS(cursorMS || Date.now()).replace(/:/g, "")}.png`)) toast("画面未就绪", "warn");
  };
  $("pbSave").onclick = () => {
    const s = segments[idx];
    if (!s) return;
    download(`/media/${s.id}`, `kanjia-${s.start_ms}.mp4`).catch((e) => toast(e.message, "err"));
  };
  // Frame stepping needs the real frame interval; rVFC reports mediaTime per
  // presented frame, so the deltas give us 1/fps without trusting any metadata.
  ["pbA", "pbB"].forEach((id) => {
    const v = $(id);
    if (!v.requestVideoFrameCallback) return;
    let lastMT = -1;
    const tick = (now, meta) => {
      if (lastMT >= 0 && meta.mediaTime > lastMT) {
        const d = meta.mediaTime - lastMT;
        if (d > 0.004 && d < 0.2) frameDur = d;
      }
      lastMT = meta.mediaTime;
      v.requestVideoFrameCallback(tick);
    };
    v.requestVideoFrameCallback(tick);
  });
  // A transcoded response is one fragment per request: the element rebases its
  // timeline to the requested offset and often reports seekable [0,0], so an
  // in-element seek snaps to zero. Anything that moves in time asks the server
  // for the new offset instead.
  const isTranscoded = () => /[?&]codec=h264/.test((dual.current && dual.current.currentSrc) || "");
  const canSeekNow = () => {
    const v = dual.current;
    return !!(v && !isTranscoded() && v.seekable && v.seekable.length);
  };
  // clockBase is authoritative: startAt() sets it to the wall-clock time the
  // element's currentTime 0 maps to. The element's dataset can be stale after an
  // A/B swap, so it is only a fallback.
  const baseOf = () => {
    if (clockBase > 0) return clockBase;
    const v = dual.current;
    const b = Number(v && v.dataset ? v.dataset.base : NaN);
    return Number.isFinite(b) && b > 0 ? b : clockBase;
  };
  const seekBy = (deltaSec) => {
    const v = dual.current;
    if (!v || !v.getAttribute("src")) return;
    if (canSeekNow()) {
      v.currentTime = Math.max(0, (v.currentTime || 0) + deltaSec);
      cursorMS = baseOf() + v.currentTime * 1000;
      updateClock();
      return;
    }
    // Step from the time we last asked for, not from the element's own clock:
    // a transcoded fragment starts at its first frame (often +0.05s), so
    // element time drifts from the cursor and steps would cancel out.
    const from = cursorMS || baseOf() + (v.currentTime || 0) * 1000;
    startAt(from + deltaSec * 1000);
  };
  const stepFrame = (dir) => {
    const v = dual.current;
    if (!v || !v.getAttribute("src")) return;
    const wasPaused = v.paused;
    if (canSeekNow()) {
      if (!wasPaused) v.pause();
      const d = v.duration;
      const max = Number.isFinite(d) && d > 0 ? d - 0.001 : Infinity;
      v.currentTime = Math.max(0, Math.min(max, (v.currentTime || 0) + dir * frameDur));
      cursorMS = baseOf() + v.currentTime * 1000;
      setPlay(false);
      updateClock();
      return;
    }
    const from = cursorMS || baseOf() + (v.currentTime || 0) * 1000;
    const target = from + dir * frameDur * 1000;
    startAt(target, undefined, { autoplay: !wasPaused });
    updateClock();
  };
  $("pbFrameBack").onclick = () => stepFrame(-1);
  $("pbFrameFwd").onclick = () => stepFrame(1);
  // Read-only state hook: the acceptance script uses it to measure wall clock
  // across an A/B swap, where the retiring element keeps a stale base.
  window.__pbState = () => ({
    clockBase,
    base: baseOf(),
    cursor: cursorMS,
    cur: dual.current && dual.current.id,
    t: dual.current && dual.current.currentTime,
    src: (dual.current && dual.current.currentSrc || "").slice(-40),
    idx,
    segStart: segments[idx] && segments[idx].start_ms,
    segEnd: segments[idx] && segments[idx].end_ms,
    sel: selRange,
    source: source ? source.id : null,
    lens,
    lensMissing,
    gen,
    pending: preloadPending,
    ready: dual.current ? dual.current.readyState : 0,
    width: dual.current ? dual.current.videoWidth : 0,
    clockText: $("pbClock").textContent,
    clockTitle: $("pbClock").title,
    jumpState: $("pbJumpState") && $("pbJumpState").textContent,
    empty: $("pbEmpty").classList.contains("hide") ? "" : $("pbEmpty").textContent,
    density: root.dataset.density || "",
    hasFrame: $("pbStage") ? $("pbStage").classList.contains("has-frame") : false,
    stageAr: $("pbStage") ? ($("pbStage").style.getPropertyValue("--stage-ar") || "") : "",
  });
  $("pbExport").onclick = async () => {
    const { from: base, to: dayEnd } = dayBounds();
    const from = selRange ? Math.max(base, selRange.from) : base;
    const to = selRange ? Math.min(dayEnd, selRange.to) : dayEnd;
    if (to - from < 1000) { toast("选区太短，先在时间轴上拖一段", "warn"); return; }
    let plan;
    try {
      plan = await api(`/api/export/plan?lens=${encodeURIComponent(lens)}&from=${from}&to=${to}`);
    } catch (e) { toast(e.message, "err"); return; }
    if (!plan.segments) { toast("这个时间段没有录像", "warn"); return; }
    const gaps = (plan.gaps || []).length;
    // A full day starts at 00:00:00 and ends at 00:00:00 of the next one, so
    // the old range read as "nothing selected" while the plan was minutes long.
    const wholeDay = from <= base && to >= dayEnd;
    const rangeText = wholeDay ? `全天 ${day}` : `${fmtHMS(from)} – ${fmtHMS(to)}`;
    let text = `${rangeText} · ${fmtDur(plan.duration_ms)}\n${plan.segments} 段 · ${fmtB(plan.bytes)}`;
    if (gaps) text += `\n中间有 ${gaps} 处空隙，导出后会跳帧。`;
    if (plan.truncated) text += `\n段数超过 600，只导出最早的 600 段。`;
    const ok = await confirmDialog({ title: "导出录像", text, okText: "开始导出" });
    if (!ok) return;
    const url = `/api/export?lens=${encodeURIComponent(lens)}&from=${from}&to=${to}`;
    // 大文件走浏览器原生下载：服务端是流式响应、不发 Content-Length，用 fetch 读完
    // 再拼 Blob 会把整段录像压在标签页内存里（上一轮实测一个 276 MB 的导出），
    // 而且进度条只能显示"已接收多少"这种没有分母的数字。交给下载栏更诚实：
    // 浏览器自己落盘、自己报进度，取消下载会让服务端写入失败并结束这次导出。
    //
    // 用隐藏 iframe 而不是 <a download>：这段代码在 await 之后才执行，用户手势已经
    // 用掉了，Chrome 会把合成点击的下载拦掉（实测 Playwright 里 180 秒都没有
    // download 事件）。iframe 导航靠服务端的 Content-Disposition: attachment 落盘，
    // 不需要手势。
    const frame = document.createElement("iframe");
    frame.style.display = "none";
    frame.src = mediaURL(url);
    document.body.appendChild(frame);
    setTimeout(() => frame.remove(), 120000);
    const m = modal({
      title: "已开始导出",
      html: `<div class="exp-prog">
        <div class="dim" id="expPhase">浏览器正在下载这个文件。</div>
        <div class="mono fs-12" id="expBytes">${plan.segments} 段 · 约 ${fmtB(plan.bytes)}${gaps ? ` · ${gaps} 处空隙` : ""}</div>
        <div class="dim fs-12" style="margin-top:8px">进度见浏览器的下载栏；要中止就在那里取消，服务端会随之停止写入。这里不显示百分比，因为服务端不提供文件大小。</div>
      </div>`,
      footer: `<button class="btn sm" id="expClose">关闭</button>`,
    });
    m.foot.querySelector("#expClose").onclick = () => m.close();
  };
  // 低频控制收进"更多"：手机上原来的控制条会折成四行，把时间轴挤到屏幕外，
  // 而时间轴才是找录像时最常用的东西。桌面端这些按钮仍然全部可见。
  $("pbMore").onclick = () => {
    const open = $("pbMorePanel").classList.toggle("open");
    $("pbMore").setAttribute("aria-expanded", open ? "true" : "false");
  };
  $("pbFs").onclick = () => {
    const stage = $("pbStage");
    if (document.fullscreenElement) document.exitFullscreen();
    else stage.requestFullscreen?.().catch(() => {});
  };
  $("pbZoomDay").onclick = () => tl.setView(tl.day.from, tl.day.to);
  $("pbZoomHour").onclick = () => {
    const center = cursorMS || (tl.day.from + tl.day.to) / 2;
    tl.setView(center - 1800e3, center + 1800e3);
    $("pbRange").textContent = rangeLabel(tl.view.from, tl.view.to);
  };
  $("pbNow").onclick = () => {
    const last = segments[segments.length - 1];
    if (!last) return;
    startAt(Math.min(last.end_ms, last.start_ms + 500));
    tl.setCursor(last.start_ms);
  };
  $("pbAuto").onchange = (e) => { autoNext = e.target.checked; };
  $("pbSkip").onchange = (e) => { autoSkip = e.target.checked; };
  $("pbTabs").onclick = (e) => {
    const b = e.target.closest("[data-tab]");
    if (b) setPane(b.dataset.tab);
  };
  $("pbDetStrip").onclick = (e) => {
    const r = e.currentTarget.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (e.clientX - r.left) / Math.max(1, r.width)));
    const { from, to } = dayBounds();
    startAt(from + ratio * (to - from));
  };
  const onResize = () => { if (pane === "detect") drawDetStrip(); };
  window.addEventListener("resize", onResize);
  $("pbToggleList").onclick = (e) => {
    const list = $("pbList");
    const hidden = list.classList.toggle("hide");
    e.currentTarget.textContent = hidden ? "显示列表" : "隐藏列表";
  };
  $("pbSelClear").onclick = () => {
    selected.clear();
    renderList();
  };
  $("pbSelDel").onclick = async () => {
    const ids = [...selected];
    if (!ids.length) return;
    const ok = await confirmDialog({
      title: "批量删除录像段",
      text: `将删除 ${ids.length} 段，文件立即从磁盘移除，无法恢复。`,
      danger: true,
      okText: "全部删除",
    });
    if (!ok) return;
    let deleted = 0, failed = 0;
    for (let i = 0; i < ids.length; i += 100) {
      try {
        const r = await api("/api/recordings/delete", { method: "POST", body: { ids: ids.slice(i, i + 100) } });
        deleted += r.deleted || 0;
        failed += r.failed || 0;
      } catch (e) {
        toast(e.message, "err");
        break;
      }
    }
    selected.clear();
    toast(`已删除 ${deleted} 段${failed ? `，${failed} 段失败` : ""}`, failed ? "warn" : "ok");
    loadDay();
  };
  $("pbDate").onchange = (e) => {
    day = e.target.value || dayKey(Date.now());
    renderDays();
    loadDay();
  };
  $("pbPrev").onclick = () => shiftDay(-1);
  $("pbNext").onclick = () => shiftDay(1);
  const headToday = $("pbHeadToday");
  if (headToday) headToday.onclick = () => {
    day = dayKey(Date.now());
    $("pbDate").value = day;
    renderDays();
    loadDay();
  };
  // KJ-UI-R17-003: 同步回放 is a way of watching recordings, not a separate
  // product. The mode switch lives in both pages, keeps the routes (#/playback,
  // #/sync) and therefore every bookmark, and carries the day across so the
  // operator does not land on today after choosing a date.
  const modeSeg = $("pbMode");
  if (modeSeg) modeSeg.onclick = (e) => {
    const b = e.target.closest("button[data-mode]");
    if (!b || b.dataset.mode === "single") return;
    location.hash = "#/sync?day=" + encodeURIComponent(day);
  };

  function shiftDay(delta) {
    const d = new Date(dayStart(day));
    d.setDate(d.getDate() + delta);
    day = dayKey(d.getTime());
    $("pbDate").value = day;
    renderDays();
    loadDay();
  }

  const onKey = (e) => {
    if (e.target.matches("input,select,textarea")) return;
    const v = dual.current;
    switch (e.key) {
      case " ": e.preventDefault(); $("pbPlay").click(); break;
      case "m":
      case "M": setMuted(!pbMuted); break;
      case "ArrowLeft": e.preventDefault(); seekBy(e.shiftKey ? -30 : -5); break;
      case "ArrowRight": e.preventDefault(); seekBy(e.shiftKey ? 30 : 5); break;
      case "[":
      case "]": {
        const i = SPEEDS.indexOf(speed);
        speed = SPEEDS[Math.max(0, Math.min(SPEEDS.length - 1, i + (e.key === "]" ? 1 : -1)))];
        $("pbSpeed").value = String(speed);
        dual.setRate(speed);
        toast(speed + "×", "", 900);
        break;
      }
      case "f": $("pbFs").click(); break;
      case ",": e.preventDefault(); stepFrame(-1); break;
      case ".": e.preventDefault(); stepFrame(1); break;
      case "n": case "N": e.preventDefault(); stepDetection(1); break;
      case "p": case "P": e.preventDefault(); stepDetection(-1); break;
    }
  };
  document.addEventListener("keydown", onKey);

  renderLenses();
  renderDays();
  window.scrollTo(0, 0);

  function cleanup() {
    if (disposed) return;
    disposed = true;
    gen++;
    if (loadAbort) { try { loadAbort.abort(); } catch {} loadAbort = null; }
    clearTimeout(targetTimer);
    clearTimeout(stripTimer);
    targetToken++;
    preloadPending = false;
    stripAfterTarget = null;
    if (routeSignal) routeSignal.removeEventListener("abort", cleanup);
    document.removeEventListener("keydown", onKey);
    window.removeEventListener("resize", onResize);
    dual.stop();
    tl.destroy();
  }
  // Registered before the first await: navigating away while the day index is
  // still loading must cancel it now, not when render finally returns.
  if (routeSignal) routeSignal.addEventListener("abort", cleanup, { once: true });

  if (lensMissing) {
    $("pbEmpty").classList.remove("hide");
    $("pbEmpty").textContent = "找不到指定的镜头（可能已删除，或当前账号没有权限）";
    $("pbSummary").textContent = "未选择镜头";
  } else {
    await loadDay();
    if (disposed) return cleanup;
  }
  return cleanup;
}
