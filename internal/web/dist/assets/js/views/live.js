// views/live.js — immersive multi-camera live wall ("Calm Precision NVR").
//
// Streams are owned by streams.js, not by this view: leaving the page stops or
// parks streams under the bounded grace window, and returning reuses live
// elements without cold re-negotiation. All pool leases, WebSocket mux/MSE/HLS
// fallbacks, WebRTC low-latency mode, carousel, monitor fullscreen, PTZ, and
// keyboard shortcuts are preserved.

import { S, lensList, liveStats } from "../store.js";
import { esc } from "../util.js";
import { modal, popover, closeActivePopover, emptyState, toast, icon } from "../ui.js";
import { api, token } from "../api.js";
import { navigate } from "../router.js";
import { snapshot, supportsHEVC } from "../player.js";
import { pool } from "../streams.js";
import { muxSupported, MUX_MAX_SUBS } from "../livews.js";
import { createCarousel, renderDots, pauseOnHover } from "../carousel.js";
import { mediaState, MEDIA_STATE, liveStandbyIDs, liveDefaultSelection, liveTileConnectHint, LIVE_STANDBY_MAX_RETRIES, liveStandbyRetry, liveStandbyAttempt } from "../lensstate.js";

const QUALITY_OPTS = [
  { v: "auto", label: "自动画质", desc: "按网速自适应 H.264" },
  { v: "720", label: "720p 转码", desc: "均衡省流 · H.264" },
  { v: "480", label: "480p 转码", desc: "弱网流畅 · H.264" },
  { v: "hevc", label: "原画 HEVC", desc: "直通不转码" },
];

export function render(root, query = {}) {
  // Debug handle used by automated tests to inspect settled rungs.
  window.__pool = pool;
  const lenses = lensList();
  if (!lenses.length) {
    root.innerHTML = emptyState({
      icon: "live",
      title: "还没有相机",
      desc: "先去「相机」页添加一台米家或 RTSP 摄像头即可开始实时监看。",
      actionHtml: `<a class="btn primary" href="#/cameras">${icon("cameras")}前往添加相机</a>`,
    });
    return;
  }

  const CAPS = [1, 2, 4, 6, 9, 16];
  const MEDIA_BUDGET = 4;
  const LIVE_GRACE_MS = 30000;
  const autoCap = (n) => (n <= 1 ? 1 : n === 2 ? 2 : n <= 4 ? 4 : n <= 6 ? 6 : n <= 9 ? 9 : 16);
  const allIDs = lenses.map((l) => l.id);
  const byID = new Map(lenses.map((l) => [l.id, l]));

  // Round 72 (D1 option A): policy_idle lenses from /api/cameras/health.
  // Empty until the one-shot health read answers; a failure keeps the old
  // behaviour and never blocks playback.
  let standbyLenses = new Set();
  let selPinnedByUser = false;
  let disposed = false;

  const loadSel = (ids) => {
    let stored = [];
    try { stored = JSON.parse(localStorage.getItem("kanjia_live_sel") || "[]"); } catch { stored = []; }
    const seen = new Set();
    const kept = (Array.isArray(stored) ? stored : [])
      .filter((id) => ids.includes(id) && !seen.has(id) && seen.add(id));
    if (kept.length) { selPinnedByUser = true; return kept; }
    return liveDefaultSelection(ids, standbyLenses, 6);
  };

  let sel = loadSel(allIDs);
  let layoutMode = localStorage.getItem("kanjia_live_layout") || "auto";
  if (layoutMode !== "auto" && !CAPS.includes(Number(layoutMode))) layoutMode = "auto";
  let page = Math.max(0, Number(localStorage.getItem("kanjia_live_page") || 0) || 0);
  const capNow = () => (layoutMode === "auto" ? autoCap(sel.length) : Number(layoutMode));
  let solo = query.lens && lenses.find((l) => l.id === query.lens) ? query.lens : "";
  let focusedLens = solo || (sel[0] || allIDs[0] || "");

  let muted = localStorage.getItem("kanjia_live_muted") !== "0";
  const tileMuted = new Map(); // per-tile override (boolean)
  let diag = localStorage.getItem("kanjia_live_diag") === "1";
  let mode = localStorage.getItem("kanjia_live_mode") === "carousel" ? "carousel" : "grid";
  let carouselSec = clampSec(localStorage.getItem("kanjia_live_carousel_sec"));
  let active = 0;
  let carousel = null;
  let monitoring = false;

  const entries = new Map(); // lensID -> { entry, onState, mark }
  const recovering = new Set();
  const tiles = new Map();   // lensID -> { node, stateBadge, statsBadge, resEl, offline, away, camID, lensID }
  // Round 73 (KJ-R73-001): standby lenses that used up their retries. Kept for
  // the view's lifetime (across mountTiles) so syncStreams cannot silently
  // re-attach them; cleared by the tile's 重连 button or reconnectAll().
  const gaveUp = new Set();
  const rtcSet = new Set();  // lenses currently on WebRTC peer connection
  let activePTZ = null;      // { lensID, close() }

  const cfgCodec = (S.cfg && S.cfg.live_codec) === "hevc" ? "hevc" : "h264";
  const cfgHeight = (S.cfg && S.cfg.live_height) || 720;
  let quality = localStorage.getItem("kanjia_live_quality") || (cfgCodec === "hevc" ? "hevc" : String(cfgHeight));
  if (!QUALITY_OPTS.some((o) => o.v === quality)) quality = "720";
  let autoHeight = 720;

  const badgeText = () => (
    quality === "hevc" ? "原画 HEVC"
      : quality === "auto" ? `自动 · ${autoHeight}p`
        : `${quality}p`
  );

  const streamOpts = () => {
    if (quality === "hevc") return { codec: "hevc", height: 0 };
    if (quality === "auto") return { codec: "h264", height: 720, adaptive: true };
    return { codec: "h264", height: Number(quality) || 720 };
  };

  const mediaBudget = () => (streamOpts().codec === "h264" && muxSupported() ? MUX_MAX_SUBS : MEDIA_BUDGET);

  const isTileMuted = (lensID) => (tileMuted.has(lensID) ? tileMuted.get(lensID) : muted);

  root.innerHTML = `
    <div class="lv-bar" role="toolbar" aria-label="实时墙控制">
      <div class="lv-bar-left">
        <div class="seg" id="lvSeg" role="group" aria-label="画面布局">
          <button type="button" data-lay="1" title="单画面 (1)">1</button>
          <button type="button" data-lay="4" title="四宫格 (2×2)">2×2</button>
          <button type="button" data-lay="9" title="九宫格 (3×3)">3×3</button>
          <button type="button" data-lay="carousel" title="轮播模式">轮播</button>
        </div>
        <select id="lvLayout" class="lv-layout-sel" aria-label="全部宫格布局">
          <option value="auto">自动</option>
          <option value="1">1 画面</option>
          <option value="2">2 宫格</option>
          <option value="4">4 宫格</option>
          <option value="6">6 宫格</option>
          <option value="9">9 宫格</option>
          <option value="16">16 宫格</option>
        </select>
        <button type="button" class="btn ghost sm" id="lvPick">${icon("cameras")}<span class="lv-hide-xs">镜头</span><span class="lv-count-pill" id="lvCount"></span></button>
        <span class="pager hide" id="lvPager">
          <button type="button" class="btn ghost sm" data-pg="-1" aria-label="上一页">‹</button>
          <span class="pager-text" id="lvPageText"></span>
          <button type="button" class="btn ghost sm" data-pg="1" aria-label="下一页">›</button>
        </span>
      </div>

      <div class="lv-bar-right">
        <button type="button" class="btn ghost sm" id="lvMute" aria-pressed="${muted ? "true" : "false"}" title="全局静音切换 (M)">${icon("volume")}<span id="lvMuteText">${muted ? "已静音" : "有声"}</span></button>
        <button type="button" class="btn ghost sm" id="lvTransport" aria-haspopup="dialog" aria-expanded="false" title="画质、编解码、诊断与监看设置">
          ${icon("settings")}<span>显示与传输</span><span class="badge lv-codec-chip" id="lvCodec"></span>
        </button>
        <button type="button" class="btn ghost icon sm" id="lvMonitor" title="全屏监看墙" aria-label="全屏监看墙">${icon("expand")}</button>
        <select id="lvQuality" class="sr-only" tabindex="-1" aria-hidden="true">
          ${QUALITY_OPTS.map((o) => `<option value="${esc(o.v)}">${esc(o.label)}</option>`).join("")}
        </select>
        <button type="button" class="sr-only" id="lvDiag" tabindex="-1" aria-hidden="true" aria-pressed="${diag ? "true" : "false"}">诊断</button>
        <button type="button" class="sr-only" id="lvReload" tabindex="-1" aria-hidden="true">重新连接</button>
      </div>
    </div>

    <div class="grid-live" id="lvGrid"></div>

    <div class="lv-carousel-bar hide" id="lvCarouselBar">
      <button type="button" class="btn ghost sm" id="lvCarPrev" aria-label="上一路">${icon("prev")}上一路</button>
      <div class="lv-carousel-dots" id="lvCarDots"></div>
      <button type="button" class="btn ghost sm" id="lvCarNext" aria-label="下一路">下一路${icon("next")}</button>
    </div>

    <div class="monitor-bar hide" id="lvMonBar">
      <div class="seg" id="lvMonMode" role="group" aria-label="监看布局">
        <button type="button" data-m="grid">四宫格</button>
        <button type="button" data-m="carousel">轮播</button>
      </div>
      <label class="mono-sec">每路
        <select id="lvMonSec">${[8, 12, 20, 30].map((n) => `<option value="${n}" ${n === carouselSec ? "selected" : ""}>${n} 秒</option>`).join("")}</select>
      </label>
      <div class="mono-dots" id="lvDots"></div>
      <span class="grow"></span>
      <button type="button" class="btn sm ghost" id="lvMonExit">退出监看</button>
    </div>`;

  const grid = root.querySelector("#lvGrid");
  const codecBadge = root.querySelector("#lvCodec");
  const qualitySel = root.querySelector("#lvQuality");
  const layoutSel = root.querySelector("#lvLayout");
  const segEl = root.querySelector("#lvSeg");
  const monBar = root.querySelector("#lvMonBar");
  const carBar = root.querySelector("#lvCarouselBar");
  const carDots = root.querySelector("#lvCarDots");
  const dots = root.querySelector("#lvDots");
  const diagBtn = root.querySelector("#lvDiag");
  const transportBtn = root.querySelector("#lvTransport");

  qualitySel.value = quality;
  codecBadge.textContent = badgeText();

  function setQuality(next) {
    if (!QUALITY_OPTS.some((o) => o.v === next) || next === quality) return;
    quality = next;
    qualitySel.value = quality;
    localStorage.setItem("kanjia_live_quality", quality);
    codecBadge.textContent = badgeText();
    for (const { entry } of entries.values()) pool.stopOne(entry.key);
    entries.clear();
    mountTiles();
  }

  qualitySel.onchange = () => {
    setQuality(qualitySel.value);
  };

  function tilesFor() {
    if (solo) return lenses.filter((l) => l.id === solo);
    if (mode === "carousel") return lenses;
    const cap = capNow();
    const maxPage = Math.max(0, Math.ceil(sel.length / cap) - 1);
    if (page > maxPage) page = maxPage;
    return sel.slice(page * cap, page * cap + cap)
      .map((id) => byID.get(id)).filter(Boolean);
  }

  function pages() {
    const cap = capNow();
    return Math.max(1, Math.ceil(sel.length / cap));
  }

  function shouldStream(l, i) {
    if (rtcSet.has(l.id)) return false;
    if (mode !== "carousel" || solo) return true;
    const n = lenses.length;
    return i === active || i === (active + 1) % n;
  }

  // Sync segmented buttons & layout select with current state
  function syncLayoutControls() {
    layoutSel.value = layoutMode;
    segEl.querySelectorAll("button[data-lay]").forEach((b) => {
      const v = b.dataset.lay;
      const isOn = (mode === "carousel" && !solo && v === "carousel")
        || (mode !== "carousel" && !solo && v === String(capNow()) && (v === "1" || v === "4" || v === "9"))
        || (!!solo && v === "1");
      b.classList.toggle("on", isOn);
      b.setAttribute("aria-pressed", isOn ? "true" : "false");
    });
    root.querySelectorAll("#lvMonMode button").forEach((b) => b.classList.toggle("on", b.dataset.m === mode));
    carBar.classList.toggle("hide", monitoring || mode !== "carousel" || !!solo || lenses.length < 2);
  }

  // ---- PTZ Capability Probe & Translucent Floating Bottom-Right Dial ----
  const ptzCaps = new Map();
  const PTZ_BACKOFF_MS = 5 * 60e3;

  function closeFloatingPTZ() {
    if (activePTZ) {
      activePTZ.close();
      activePTZ = null;
    }
  }

  function setupPTZ(btn, l, tileNode) {
    if (!btn) return;
    btn.classList.add("hide");
    const show = (caps) => {
      if (!caps || !caps.supported) return;
      btn.classList.remove("hide");
      btn.onclick = (e) => {
        e.stopPropagation();
        toggleFloatingPTZ(l, caps, tileNode, btn);
      };
    };
    const probe = async () => {
      const hit = ptzCaps.get(l.id);
      if (hit) {
        if (hit.supported) return show(hit);
        if (hit.until && hit.until > Date.now()) return;
      }
      let caps;
      try {
        caps = await api("/api/ptz/" + encodeURIComponent(l.id));
      } catch {
        caps = { supported: false, until: Date.now() + PTZ_BACKOFF_MS };
      }
      ptzCaps.set(l.id, caps);
      show(caps);
    };
    const v = tileNode && tileNode.querySelector(".stage video");
    if (v && v.readyState >= 3) probe();
    else if (v) v.addEventListener("playing", probe, { once: true });
  }

  function toggleFloatingPTZ(l, caps, tileNode, triggerBtn) {
    if (activePTZ && activePTZ.lensID === l.id) {
      closeFloatingPTZ();
      return;
    }
    closeFloatingPTZ();

    const stage = tileNode.querySelector(".stage");
    if (!stage) return;

    const panel = document.createElement("div");
    panel.className = "ptz-float";
    panel.setAttribute("role", "dialog");
    panel.setAttribute("aria-label", `云台控制 · ${l.name}`);
    panel.innerHTML = `
      <div class="ptz-float-head">
        <span class="ptz-float-title">${icon("ptz")} ${esc(l.name)}</span>
        <button type="button" class="btn ghost icon sm" data-ptz-close aria-label="关闭云台">${icon("x")}</button>
      </div>
      ${caps.move ? `
        <div class="ptz-pad" role="group" aria-label="云台方向盘">
          <button type="button" class="btn sm" data-move="up" title="向上 (↑)" aria-label="向上">▲</button>
          <button type="button" class="btn sm" data-move="left" title="向左 (←)" aria-label="向左">◀</button>
          <button type="button" class="btn sm" data-move="stop" title="停止" aria-label="停止">■</button>
          <button type="button" class="btn sm" data-move="right" title="向右 (→)" aria-label="向右">▶</button>
          <button type="button" class="btn sm" data-move="down" title="向下 (↓)" aria-label="向下">▼</button>
        </div>` : ""}
      <div class="ptz-presets" role="group" aria-label="预置位">
        ${[0, 1, 2, 3, 4].map((n) => `<button type="button" class="btn sm ${caps.active_preset === n ? "on" : ""}" data-preset="${n}">${n === 0 ? "原位" : `位 ${n}`}</button>`).join("")}
      </div>
      ${(caps.tracking || caps.calibrate) ? `
        <div class="ptz-foot">
          ${caps.tracking ? `<label class="sw"><input type="checkbox" data-ptz-track><span>移动追踪</span></label>` : "<span></span>"}
          ${caps.calibrate ? `<button type="button" class="btn sm" data-ptz-cal>校准</button>` : ""}
        </div>` : ""}
      <div class="ptz-msg" data-ptz-msg></div>`;

    // Prevent clicks inside the floating PTZ dial from toggling the tile HUD
    panel.addEventListener("click", (e) => e.stopPropagation());
    stage.appendChild(panel);
    tileNode.classList.add("hud-open");
    if (triggerBtn) triggerBtn.classList.add("active");

    const msg = panel.querySelector("[data-ptz-msg]");
    const say = (t, kind = "") => {
      msg.textContent = t;
      msg.className = "ptz-msg" + (kind ? " " + kind : "");
    };
    const send = async (body, okText) => {
      say("执行中…");
      try {
        await api("/api/ptz/" + encodeURIComponent(l.id), { method: "POST", body });
        say(okText, "ok");
      } catch (e) {
        say("失败：" + e.message, "err");
      }
    };

    panel.querySelectorAll("[data-preset]").forEach((b) => {
      b.onclick = () => {
        panel.querySelectorAll("[data-preset]").forEach((x) => x.classList.toggle("on", x === b));
        send({ op: "preset", value: Number(b.dataset.preset) }, `已切到${b.dataset.preset === "0" ? "原位" : "位置 " + b.dataset.preset}`);
      };
    });

    const DIR_CN = { left: "左", right: "右", up: "上", down: "下" };
    const step = (dir) => {
      if (dir === "stop") return send({ op: "move", direction: "stop" }, "已停下");
      send({ op: "move", direction: dir, ms: 400 }, `已向${DIR_CN[dir]}转一步`);
    };

    panel.querySelectorAll("[data-move]").forEach((b) => {
      b.onclick = () => step(b.dataset.move);
    });

    const track = panel.querySelector("[data-ptz-track]");
    if (track) track.onchange = () => send({ op: "tracking", on: track.checked }, track.checked ? "已开启移动追踪" : "已关闭移动追踪");
    const cal = panel.querySelector("[data-ptz-cal]");
    if (cal) cal.onclick = () => send({ op: "calibrate" }, "校准指令已下发");

    const onPTZKey = (e) => {
      if (!document.body.contains(panel)) { close(); return; }
      if (e.target && /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName)) return;
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        close();
        return;
      }
      if (!caps.move) return;
      const dir = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" }[e.key];
      if (!dir) return;
      e.preventDefault();
      step(dir);
    };

    const close = () => {
      document.removeEventListener("keydown", onPTZKey, true);
      panel.remove();
      tileNode.classList.remove("hud-open");
      if (triggerBtn) triggerBtn.classList.remove("active");
      if (activePTZ && activePTZ.lensID === l.id) activePTZ = null;
    };

    panel.querySelector("[data-ptz-close]").onclick = close;
    document.addEventListener("keydown", onPTZKey, true);
    activePTZ = { lensID: l.id, close };
  }

  function awayCamera(cam) {
    return !!cam && cam.source !== "rtsp" && !cam.host;
  }

  function tileHTML(l, i) {
    const isFocused = l.id === focusedLens;
    const isMutedNow = isTileMuted(l.id);
    const cls = [
      "tile",
      mode === "carousel" && !solo ? (i === active ? "on" : "") : "",
      solo ? "solo" : "",
      isFocused ? "focused" : "",
    ].filter(Boolean).join(" ");

    return `<div class="${cls}" data-lens="${esc(l.id)}" data-i="${i}" data-tone="">
      <div class="stage">
        <div class="overlay-top">
          <span class="tile-lead">
            <span class="tile-dot" aria-hidden="true"></span>
            <span class="name" title="${esc(l.name)}">${esc(l.name)}</span>
          </span>
          <span class="badge" data-role="state">连接中</span>
          <span class="badge" data-role="stats"></span>
        </div>
        <div class="status"><span data-role="res"></span></div>
        <div class="ctl" role="group" aria-label="单镜头控制">
          <button type="button" class="btn sm icon${isMutedNow ? "" : " active"}" data-act="mute" title="${isMutedNow ? "取消静音" : "静音"}" aria-label="${isMutedNow ? "取消静音" : "静音"}">${icon("volume")}</button>
          <button type="button" class="btn sm icon" data-act="snap" title="抓拍当前画面" aria-label="抓拍">${icon("snap")}</button>
          <button type="button" class="btn sm icon hide" data-act="ptz" title="云台控制" aria-label="云台">${icon("ptz")}</button>
          <button type="button" class="btn sm icon" data-act="pb" title="查看回放" aria-label="查看回放">${icon("playback")}</button>
          <button type="button" class="btn sm" data-act="rtc" title="WebRTC 低延迟（约 0.3 秒，H.264）">低延迟</button>
          <button type="button" class="btn sm icon" data-act="fs" title="全屏" aria-label="全屏">${icon("expand")}</button>
          ${solo
            ? `<button type="button" class="btn sm" data-act="grid">返回宫格</button>`
            : `<button type="button" class="btn sm" data-act="solo">单画面</button>`}
        </div>
        <div class="offline hide" data-role="offline">
          <div class="spinner" aria-hidden="true"></div>
          <div class="offline-t" data-role="offline-t" role="status" aria-live="polite">正在连接画面…</div>
          <div class="offline-d hide" data-role="offline-d"></div>
          <button type="button" class="btn sm hide" data-role="retry" aria-label="重连">重连</button>
        </div>
        <div class="idle hide" data-role="idle"><div>轮播等待中</div></div>
        <div class="away hide" data-role="away">
          <div class="away-t">这台相机在别的网络</div>
          <div class="away-d">它在云端注册，本机没有它的局域网地址。服务端会走云端中继取流，首次连上需要十几秒；一直停在这里请检查相机是否离线。</div>
        </div>
      </div>
    </div>`;
  }

  // ---- WebRTC per-tile low-latency handover ----
  let rtcPC = null;
  async function startWebRTC(l, video, node) {
    if (!window.RTCPeerConnection) { toast("这个浏览器不支持 WebRTC", "warn"); return; }
    const btn = node.querySelector('[data-act="rtc"]');
    const badge = node.querySelector('[data-role="state"]');
    const offline = node.querySelector('[data-role="offline"]');
    btn.disabled = true;
    badge.className = "badge warn dot";
    badge.textContent = "低延迟协商中";
    node.dataset.tone = "warn";
    let pc = null;
    try {
      pc = new RTCPeerConnection({ iceServers: [] });
      rtcPC = pc;
      window.__kanjiaRTC = pc;
      pc.addTransceiver("video", { direction: "recvonly" });
      pc.addTransceiver("audio", { direction: "recvonly" });
      const remote = new MediaStream();
      pc.ontrack = (e) => {
        remote.addTrack(e.track);
        video.srcObject = remote;
        video.muted = isTileMuted(l.id);
        video.play().catch(() => {});
      };
      pc.onconnectionstatechange = () => {
        if (pc.connectionState === "failed" || pc.connectionState === "disconnected") {
          toast("WebRTC 断开了，回到默认直播", "warn");
          try { pc.close(); } catch (_) {}
          if (rtcPC === pc) rtcPC = null;
          rtcSet.delete(l.id);
          mountTiles();
        }
      };
      await pc.setLocalDescription(await pc.createOffer());
      await new Promise((res) => {
        if (pc.iceGatheringState === "complete") return res();
        pc.addEventListener("icegatheringstatechange", () => {
          if (pc.iceGatheringState === "complete") res();
        });
        setTimeout(res, 2500);
      });
      const res = await fetch(`/api/webrtc/${encodeURIComponent(l.id)}`, {
        method: "POST",
        headers: { "Content-Type": "application/sdp", Authorization: "Bearer " + token() },
        body: pc.localDescription.sdp,
      });
      if (!res.ok) {
        let msg = "";
        try { msg = (await res.json()).error || ""; } catch (_) { msg = await res.text(); }
        throw new Error(msg || `HTTP ${res.status}`);
      }
      const answer = await res.text();
      const held = entries.get(l.id);
      if (held) { pool.stopOne(held.entry.key); entries.delete(l.id); }
      rtcSet.add(l.id);
      await pc.setRemoteDescription({ type: "answer", sdp: answer });
      badge.className = "badge ok dot";
      badge.textContent = "低延迟";
      node.dataset.tone = "ok";
      btn.classList.add("active");
      offline.classList.add("hide");
      video.addEventListener("playing", () => {
        badge.className = "badge ok dot";
        badge.textContent = "低延迟";
        node.dataset.tone = "ok";
        offline.classList.add("hide");
      }, { once: true });
    } catch (e) {
      if (pc) { try { pc.close(); } catch (_) {} }
      if (rtcPC === pc) rtcPC = null;
      badge.className = "badge";
      badge.textContent = "连接中";
      node.dataset.tone = "";
      btn.classList.remove("active");
      toast("WebRTC 没连上：" + e.message, "err", 4000);
      mountTiles();
    } finally {
      btn.disabled = false;
    }
  }

  function releaseAll() {
    for (const { entry, onState } of entries.values()) pool.release(entry, onState);
    entries.clear();
  }

  function attachStream(l, node, i) {
    const stage = node.querySelector(".stage");
    const stateBadge = node.querySelector('[data-role="state"]');
    const offline = node.querySelector('[data-role="offline"]');
    const idle = node.querySelector('[data-role="idle"]');
    const tile = tiles.get(l.id) || { node, stateBadge, offline, lensID: l.id };
    const entry = pool.acquire({ lens: l.id, ...streamOpts() });
    const onState = (state) => {
      if (tile.stopped) return;
      if (quality === "auto") {
        autoHeight = (entry.player && entry.player.height) || autoHeight;
        codecBadge.textContent = badgeText();
      }
      // Round 72: count connection attempts that ended without a picture on
      // real state transitions (not on the 2 s repaint), so a retrying tile can
      // say「连接超时，正在重试（第 N 次）」.
      // Round 73 (KJ-R73-001): a standby lens gets LIVE_STANDBY_MAX_RETRIES
      // retries; the next entry into reconnecting stops the automatic retry
      // until the user clicks 重连. Active lenses are never capped.
      const r = liveStandbyRetry({
        standby: standbyLenses.has(l.id),
        fails: tile.fails,
        state,
        lastState: tile.lastState,
      });
      tile.fails = r.count;
      tile.lastState = state;
      if (r.stop) {
        gaveUp.add(l.id);
        tile.stopped = true;
        pool.stopOne(entry.key);
        entries.delete(l.id);
        paintBadge(tile, null);
        return;
      }
      paintBadge(tile, { entry });
    };
    pool.attach(entry, stage, onState);
    entry.video.muted = isTileMuted(l.id);
    entries.set(l.id, { entry, onState });

    const away = node.querySelector('[data-role="away"]');
    if (away && awayCamera(l.cam)) {
      const hint = setTimeout(() => {
        // A standby lens already shows its own on-demand hint; the away panel
        // would cover it (Round 72).
        if (entry.video.readyState < 2 && !standbyLenses.has(l.id)) away.classList.remove("hide");
      }, 15000);
      entry.video.addEventListener("playing", () => {
        clearTimeout(hint);
        away.classList.add("hide");
      }, { once: true });
    }

    entry.video.addEventListener("playing", () => {
      paintBadge(tile, { entry });
      idle.classList.add("hide");
    }, { once: true });
    node._lensIndex = i;
    return entry;
  }

  function lensMedia(l) {
    return mediaState(l.id, liveStats(l.cam.id), { infoAt: S.infoAt, now: Date.now() });
  }

  function showIdle(node, text, title, detail) {
    const idle = node && node.querySelector('[data-role="idle"]');
    if (!idle) return;
    idle.classList.remove("hide");
    idle.textContent = "";
    const main = document.createElement("div");
    main.className = "idle-main";
    main.textContent = text;
    idle.appendChild(main);
    if (detail) {
      const sub = document.createElement("div");
      sub.className = "idle-detail";
      sub.textContent = detail;
      idle.appendChild(sub);
    }
    idle.title = title || "";
  }

  function hideIdle(node) {
    const idle = node && node.querySelector('[data-role="idle"]');
    if (idle) idle.classList.add("hide");
  }

  function paintIdleTile(node, l, ms) {
    const badge = node && node.querySelector('[data-role="state"]');
    const offline = node && node.querySelector('[data-role="offline"]');
    const away = node && node.querySelector('[data-role="away"]');
    if (offline) offline.classList.add("hide");
    if (away) away.classList.add("hide");
    if (ms.key === MEDIA_STATE.UNAVAILABLE) {
      const gone = ms.text === "离线";
      const soft = ms.text === "正在恢复画面";
      if (node) node.dataset.tone = soft ? "warn" : "err";
      if (badge) {
        badge.className = "badge " + (soft ? "warn" : "err");
        badge.textContent = ms.text || (gone ? "离线" : "视频画面停滞");
      }
      showIdle(node, gone ? "相机离线，取不到画面" : ms.text, ms.detail, ms.detail);
    } else {
      if (node) node.dataset.tone = "";
      if (badge) { badge.className = "badge"; badge.textContent = "等待资源"; }
      showIdle(node, "等待资源", `同一时间最多看 ${mediaBudget()} 路，这一路要等前面的镜头让出连接`);
    }
  }

  function syncStreams() {
    const list = tilesFor();
    const cand = list
      .map((l, i) => ({ l, i, ms: lensMedia(l) }))
      .filter((x) => shouldStream(x.l, x.i) && x.ms.key !== MEDIA_STATE.UNAVAILABLE && !gaveUp.has(x.l.id));
    cand.sort((a, b) => (a.ms.key === MEDIA_STATE.LIVE ? 0 : 1) - (b.ms.key === MEDIA_STATE.LIVE ? 0 : 1));
    const granted = new Set(cand.slice(0, mediaBudget()).map((x) => x.l.id));
    for (const [i, l] of list.entries()) {
      const node = grid.querySelector(`[data-lens="${cssEscape(l.id)}"]`);
      const have = entries.get(l.id);
      const ms = lensMedia(l);
      const unavailable = ms.key === MEDIA_STATE.UNAVAILABLE;
      if (unavailable) recovering.add(l.id);
      if (gaveUp.has(l.id)) {
        // Round 73 (KJ-R73-001): a standby lens that used up its retries stays
        // stopped until 重连 is clicked; never re-attach it from the 2 s tick.
        if (have) { pool.stopOne(have.entry.key); entries.delete(l.id); }
        paintStoppedTile(node, l);
        continue;
      }
      const want = granted.has(l.id);
      if (want && !have) {
        hideIdle(node);
        const badge = node && node.querySelector('[data-role="state"]');
        if (badge) { badge.className = "badge"; badge.textContent = recovering.has(l.id) ? "恢复中" : "连接中"; }
        if (node) attachStream(l, node, i);
      } else if (!want && have) {
        pool.stopOne(have.entry.key);
        entries.delete(l.id);
        // Round 73 (KJ-R73-001): a standby lens whose media state is UNAVAILABLE
        // (recovering / recovery failed) is stopped here without an
        // onState("reconnecting") transition. That stop is still a failed
        // attempt: count it once (the onState path already counted the
        // transition when lastState is "reconnecting") and enforce the cap.
        if (unavailable && standbyLenses.has(l.id)) {
          const t = tiles.get(l.id);
          if (t && t.lastState !== "reconnecting") {
            const r = liveStandbyAttempt({ standby: true, fails: t.fails, unavailable: true });
            t.fails = r.count;
            if (r.stop) {
              gaveUp.add(l.id);
              t.stopped = true;
              paintStoppedTile(node, l);
              continue;
            }
          }
        }
        paintIdleTile(node, l, ms);
      } else if (!want) {
        paintIdleTile(node, l, ms);
      }
    }
  }

  function setActive(i, { manual = false } = {}) {
    active = i;
    if (mode !== "carousel" || solo) return;
    grid.querySelectorAll(".tile").forEach((n) => {
      n.classList.toggle("on", Number(n.dataset.i) === i);
    });
    renderDots(dots, lenses.length, i, (k) => { carousel && carousel.jump(k); });
    renderDots(carDots, lenses.length, i, (k) => { carousel && carousel.jump(k); });
    syncStreams();
    if (manual && carousel) carousel.pause();
  }

  // ---- Lens Picker Modal ----
  function openPicker() {
    const groups = new Map();
    for (const l of lenses) {
      if (!groups.has(l.cam.id)) groups.set(l.cam.id, { cam: l.cam, items: [] });
      groups.get(l.cam.id).items.push(l);
    }
    const recCount = (l) => !!(l.lens && l.lens.record);
    const rows = [...groups.values()].map(({ cam, items }) => `
      <div class="pick-group">
        <div class="pick-cam">${esc(cam.name)}<span class="dim"> · ${items.length} 镜头</span></div>
        ${items.map((l) => `
          <label class="pick-row">
            <input type="checkbox" data-pick="${esc(l.id)}" ${sel.includes(l.id) ? "checked" : ""}>
            <span class="pick-name">${esc(l.name)}</span>
            <span class="badge ${recCount(l) ? "ok" : ""}">${recCount(l) ? "录像中" : "仅实时"}</span>
          </label>`).join("")}
      </div>`).join("");
    const m = modal({
      title: "选择实时墙镜头",
      wide: true,
      html: `<p class="sub">勾选要在实时墙展示的镜头。未开录像的镜头也可观看，不会因此开启录像。</p>
        <div class="pick-tools">
          <label class="chk"><input type="checkbox" id="pickOnlyRec"> 只看正在录像</label>
          <span class="grow"></span>
          <button type="button" class="btn sm ghost" id="pickAll">全选</button>
          <button type="button" class="btn sm ghost" id="pickNone">清空</button>
        </div>
        <div class="pick-list" id="pickList">${rows}</div>`,
      footer: `<span class="dim" id="pickCount"></span><span class="grow"></span>
        <button type="button" class="btn ghost" data-close>取消</button>
        <button type="button" class="btn primary" id="pickApply">应用</button>`,
    });
    const list = m.body.querySelector("#pickList");
    const onlyRec = m.body.querySelector("#pickOnlyRec");
    const count = m.foot.querySelector("#pickCount");
    const boxes = () => [...list.querySelectorAll("input[data-pick]")];
    const refresh = () => {
      const n = boxes().filter((b) => b.checked).length;
      count.textContent = `已选 ${n} 路`;
      m.foot.querySelector("#pickApply").disabled = n === 0;
    };
    onlyRec.onchange = () => {
      for (const b of boxes()) {
        const lens = byID.get(b.dataset.pick);
        const row = b.closest(".pick-row");
        const hide = onlyRec.checked && !(lens && lens.lens && lens.lens.record);
        row.classList.toggle("hide", hide);
        if (hide) b.checked = false;
      }
      refresh();
    };
    m.body.querySelector("#pickAll").onclick = () => {
      for (const b of boxes()) {
        if (!b.closest(".pick-row").classList.contains("hide")) b.checked = true;
      }
      refresh();
    };
    m.body.querySelector("#pickNone").onclick = () => { for (const b of boxes()) b.checked = false; refresh(); };
    list.onchange = refresh;
    m.foot.querySelector("#pickApply").onclick = () => {
      const next = boxes().filter((b) => b.checked).map((b) => b.dataset.pick);
      sel = next.length ? next : sel;
      localStorage.setItem("kanjia_live_sel", JSON.stringify(sel));
      page = 0;
      localStorage.setItem("kanjia_live_page", "0");
      solo = "";
      m.close();
      mountTiles();
    };
    refresh();
  }
  root.querySelector("#lvPick").onclick = openPicker;

  // ---- "显示与传输" Popover (quality / codec / transport / diag / reconnect) ----
  function openTransportPopover() {
    const useMux = streamOpts().codec === "h264" && muxSupported();
    const hevcOk = supportsHEVC();
    const transportDesc = quality === "hevc"
      ? (hevcOk ? "fMP4 直通（HEVC，每路独立连接）" : "当前浏览器对 HEVC 支持有限，若黑屏请切回 H.264")
      : (useMux ? `WebSocket 多路复用 MSE（上限 ${MUX_MAX_SUBS} 路）` : `HTTP fMP4 / HLS（上限 ${MEDIA_BUDGET} 路）`);

    const pop = popover(transportBtn, {
      align: "end",
      label: "显示与传输设置",
      html: `<div class="lv-pop">
        <div class="lv-pop-sec">
          <div class="lv-pop-label">
            <span>画质与编码</span>
            <span>${esc(badgeText())}</span>
          </div>
          <div class="lv-pop-pills">
            ${QUALITY_OPTS.map((o) => `
              <button type="button" class="lv-pop-pill${quality === o.v ? " on" : ""}" data-q="${esc(o.v)}">
                <b>${esc(o.label)}</b>
                <small>${esc(o.desc)}</small>
              </button>`).join("")}
          </div>
        </div>

        <div class="lv-pop-sec">
          <div class="lv-pop-label"><span>当前传输链路</span></div>
          <div class="lv-pop-info">
            <div><b>${esc(transportDesc)}</b></div>
            <div>WebRTC 低延迟可在单个画面悬浮栏按需开启。离开页面后最多保活 30 秒自动释放。</div>
          </div>
        </div>

        <div class="lv-pop-sec">
          <div class="lv-pop-row">
            <label class="sw"><input type="checkbox" id="lvPopDiag" ${diag ? "checked" : ""}><span>显示码率与帧诊断</span></label>
          </div>
          ${mode === "carousel" ? `
            <div class="lv-pop-row">
              <span class="dim">轮播间隔</span>
              <select id="lvPopSec">${[8, 12, 20, 30].map((n) => `<option value="${n}" ${n === carouselSec ? "selected" : ""}>${n} 秒</option>`).join("")}</select>
            </div>` : ""}
        </div>

        <div class="lv-pop-row">
          <button type="button" class="btn sm ghost" id="lvPopReconnect">${icon("refresh")}重新连接</button>
          <button type="button" class="btn sm" id="lvPopMonitor">${icon("expand")}全屏监看</button>
        </div>
      </div>`,
    });
    if (!pop) return;

    pop.panel.querySelectorAll("[data-q]").forEach((b) => {
      b.onclick = () => {
        setQuality(b.dataset.q);
        pop.close();
      };
    });
    const popDiag = pop.panel.querySelector("#lvPopDiag");
    if (popDiag) {
      popDiag.onchange = () => {
        diag = popDiag.checked;
        localStorage.setItem("kanjia_live_diag", diag ? "1" : "0");
        applyDiag();
      };
    }
    const popSec = pop.panel.querySelector("#lvPopSec");
    if (popSec) {
      popSec.onchange = () => {
        carouselSec = clampSec(popSec.value);
        localStorage.setItem("kanjia_live_carousel_sec", String(carouselSec));
        root.querySelector("#lvMonSec").value = String(carouselSec);
        if (carousel) carousel.setSec(carouselSec);
      };
    }
    pop.panel.querySelector("#lvPopReconnect").onclick = () => {
      pop.close();
      reconnectAll();
    };
    pop.panel.querySelector("#lvPopMonitor").onclick = () => {
      pop.close();
      enterMonitor(mode === "carousel" ? "carousel" : "grid");
    };
  }
  transportBtn.onclick = openTransportPopover;

  function setFocusTile(lensID) {
    focusedLens = lensID;
    grid.querySelectorAll(".tile").forEach((n) => {
      n.classList.toggle("focused", n.dataset.lens === lensID);
    });
  }

  function mountTiles() {
    closeFloatingPTZ();
    if (rtcPC) { try { rtcPC.close(); } catch (_) {} rtcPC = null; }
    const list = tilesFor();
    const keep = new Set(list.map((l) => l.id));
    for (const [id, rec] of entries) {
      if (!keep.has(id)) {
        pool.stopOne(rec.entry.key);
        entries.delete(id);
      }
    }
    releaseAll();
    if (list.length && !list.some((l) => l.id === focusedLens)) focusedLens = list[0].id;

    grid.className = "grid-live n" + (solo ? 1 : capNow()) + (mode === "carousel" && !solo ? " carousel" : "");
    grid.innerHTML = list.map((l, i) => tileHTML(l, i)).join("");
    tiles.clear();

    const totalPages = pages();
    const pager = root.querySelector("#lvPager");
    pager.classList.toggle("hide", !!solo || mode === "carousel" || totalPages < 2);
    root.querySelector("#lvPageText").textContent = `${page + 1}/${totalPages}`;
    root.querySelector("#lvCount").textContent = solo
      ? "单画面"
      : `${sel.length} 路`;

    for (const [i, l] of list.entries()) {
      const node = grid.querySelector(`[data-lens="${cssEscape(l.id)}"]`);
      if (!node) continue;
      const stateBadge = node.querySelector('[data-role="state"]');
      const statsBadge = node.querySelector('[data-role="stats"]');
      const resEl = node.querySelector('[data-role="res"]');
      const offline = node.querySelector('[data-role="offline"]');
      const away = node.querySelector('[data-role="away"]');
      tiles.set(l.id, { node, stateBadge, statsBadge, resEl, offline, away, camID: l.cam.id, lensID: l.id, stopped: gaveUp.has(l.id), fails: gaveUp.has(l.id) ? LIVE_STANDBY_MAX_RETRIES + 1 : 0, lastState: "" });

      // Click tile to focus & toggle HUD on touch devices
      node.addEventListener("click", (e) => {
        if (e.target && e.target.closest && e.target.closest(".ctl, .ptz-float")) return;
        setFocusTile(l.id);
        const wasOpen = node.classList.contains("hud-open");
        grid.querySelectorAll(".tile.hud-open").forEach((other) => {
          if (other !== node) other.classList.remove("hud-open");
        });
        node.classList.toggle("hud-open", !wasOpen);
      });

      // Round 73 (KJ-R73-001): the 重连 button on a stopped standby tile resets
      // the retry budget and asks syncStreams to attach again.
      const retryBtn = node.querySelector('[data-role="retry"]');
      if (retryBtn) {
        retryBtn.addEventListener("click", (e) => {
          e.stopPropagation();
          gaveUp.delete(l.id);
          const t = tiles.get(l.id);
          if (t) { t.stopped = false; t.fails = 0; t.lastState = ""; }
          const held = entries.get(l.id);
          if (held) { pool.stopOne(held.entry.key); entries.delete(l.id); }
          syncStreams();
        });
      }

      // Double-click to toggle solo view
      node.addEventListener("dblclick", (e) => {
        if (e.target && e.target.closest && e.target.closest(".ctl, .ptz-float")) return;
        solo = solo === l.id ? "" : l.id;
        mountTiles();
      });

      // Per-tile mute button
      const muteBtn = node.querySelector('[data-act="mute"]');
      if (muteBtn) {
        muteBtn.onclick = (e) => {
          e.stopPropagation();
          const nextMuted = !isTileMuted(l.id);
          tileMuted.set(l.id, nextMuted);
          const v = node.querySelector(".stage video");
          if (v) v.muted = nextMuted;
          muteBtn.classList.toggle("active", !nextMuted);
          muteBtn.title = nextMuted ? "取消静音" : "静音";
          muteBtn.setAttribute("aria-label", nextMuted ? "取消静音" : "静音");
        };
      }

      node.querySelector('[data-act="snap"]').onclick = (e) => {
        e.stopPropagation();
        const v = node.querySelector(".stage video");
        if (!v || !snapshot(v, `${l.cam.name}-${Date.now()}.png`)) toast("画面还没准备好", "warn");
      };

      const pbBtn = node.querySelector('[data-act="pb"]');
      if (pbBtn) {
        pbBtn.onclick = (e) => {
          e.stopPropagation();
          navigate("/playback", { lens: l.id });
        };
      }

      node.querySelector('[data-act="fs"]').onclick = (e) => {
        e.stopPropagation();
        const st = node.querySelector(".stage");
        if (document.fullscreenElement) document.exitFullscreen();
        else st.requestFullscreen?.().catch(() => {});
      };

      const soloBtn = node.querySelector('[data-act="solo"]');
      if (soloBtn) soloBtn.onclick = (e) => { e.stopPropagation(); solo = l.id; mountTiles(); };
      const gridBtn = node.querySelector('[data-act="grid"]');
      if (gridBtn) gridBtn.onclick = (e) => { e.stopPropagation(); solo = ""; mountTiles(); };

      node.querySelector('[data-act="rtc"]').onclick = (e) => {
        e.stopPropagation();
        const v = node.querySelector(".stage video");
        if (v) startWebRTC(l, v, node);
        else toast("画面还没准备好", "warn");
      };
      setupPTZ(node.querySelector('[data-act="ptz"]'), l, node);
    }

    syncStreams();
    if (mode === "carousel" && !solo) {
      if (!carousel) carousel = makeCarousel();
      renderDots(dots, lenses.length, active, (k) => { carousel && carousel.jump(k); });
      renderDots(carDots, lenses.length, active, (k) => { carousel && carousel.jump(k); });
      carousel.start();
    } else if (carousel) {
      carousel.stop();
    }
    syncLayoutControls();
  }

  function makeCarousel() {
    return createCarousel({
      count: lenses.length,
      sec: carouselSec,
      onChange: (i) => setActive(i),
      prewarm: (i) => {
        const l = lenses[i];
        if (!l || rtcSet.has(l.id) || entries.has(l.id)) return;
        const node = grid.querySelector(`[data-lens="${cssEscape(l.id)}"]`);
        if (node) attachStream(l, node, i);
      },
    });
  }

  function frameMark(v) {
    let frames = 0;
    try {
      frames = v.getVideoPlaybackQuality ? v.getVideoPlaybackQuality().totalVideoFrames : 0;
    } catch { frames = 0; }
    return { frames, ct: v.currentTime || 0, w: v.videoWidth || 0, h: v.videoHeight || 0 };
  }

  // Round 72: the connecting overlay is no longer only for `reconnecting`.
  // `connecting` and `state === "live" && bytes === 0` (fetch answered before
  // the first keyframe) are also "connecting" — previously those tiles were
  // plain black with just a 「连接中」 badge for the whole 6 s keyframe wait.
  function paintConnOverlay(t, hint) {
    const box = t && t.offline;
    if (!box) return;
    box.classList.toggle("hide", !hint.overlay);
    const rb = box.querySelector('[data-role="retry"]');
    if (rb) {
      const show = !!hint.overlay && hint.action === "retry";
      rb.classList.toggle("hide", !show);
      rb.disabled = !show;
    }
    if (!hint.overlay) return;
    const titleEl = box.querySelector('[data-role="offline-t"]');
    const detailEl = box.querySelector('[data-role="offline-d"]');
    if (titleEl && titleEl.textContent !== hint.title) titleEl.textContent = hint.title;
    if (detailEl) {
      const detail = hint.detail || "";
      if (detailEl.textContent !== detail) detailEl.textContent = detail;
      detailEl.classList.toggle("hide", !detail);
    }
  }

  // Round 73 (KJ-R73-001): a stopped standby tile has no stream entry any
  // more; paint its badge/overlay straight from the stopped hint.
  function paintStoppedTile(node, l) {
    const t = tiles.get(l.id);
    if (!t) return;
    t.stopped = true;
    if (t.fails <= LIVE_STANDBY_MAX_RETRIES) t.fails = LIVE_STANDBY_MAX_RETRIES + 1;
    const idle = node && node.querySelector('[data-role="idle"]');
    if (idle) idle.classList.add("hide");
    paintBadge(t, null);
  }

  function paintBadge(t, held) {
    if (!t) return;
    if (t.stopped) {
      const stoppedHint = liveTileConnectHint({ stopped: true, standby: true, fails: t.fails || 0 });
      if (t.stateBadge && (t.stateBadge.textContent !== stoppedHint.badge || t.stateBadge.className !== stoppedHint.badgeClass)) {
        t.stateBadge.className = stoppedHint.badgeClass;
        t.stateBadge.textContent = stoppedHint.badge;
      }
      if (t.node && t.node.dataset.tone !== stoppedHint.tone) t.node.dataset.tone = stoppedHint.tone;
      paintConnOverlay(t, stoppedHint);
      return;
    }
    if (!held) return;
    const v = held.entry.video;
    const player = held.entry.player;
    const bytes = (player && player.bytes) || 0;
    const state = player && player.state;
    const now = frameMark(v);
    const prev = held.mark;
    held.mark = now;
    const progressed = !!prev && (now.frames > prev.frames || now.ct > prev.ct + 0.05);
    const w = now.w;
    const live = state !== "reconnecting" && w > 0 && v.readyState >= 3 && progressed;
    // A decoded picture means the current connection attempt succeeded.
    if (w > 0) t.fails = 0;
    if (live && t.lensID) recovering.delete(t.lensID);
    const hint = liveTileConnectHint({
      state,
      bytes,
      width: w,
      live,
      recovering: !!(t.lensID && recovering.has(t.lensID)),
      standby: !!(t.lensID && standbyLenses.has(t.lensID)),
      fails: t.fails || 0,
    });
    if (t.stateBadge.textContent !== hint.badge || t.stateBadge.className !== hint.badgeClass) {
      t.stateBadge.className = hint.badgeClass;
      t.stateBadge.textContent = hint.badge;
    }
    if (t.node && t.node.dataset.tone !== hint.tone) t.node.dataset.tone = hint.tone;
    paintConnOverlay(t, hint);
  }

  // Repaint only the tiles that already hold a stream (used when the standby
  // set arrives after the tiles were mounted).
  function refreshStandbyHints() {
    for (const [id, t] of tiles) {
      const held = entries.get(id);
      if (held) paintBadge(t, held);
    }
  }

  // Round 72 (D1 option A): apply the policy_idle set from /api/cameras/health.
  // - no saved kanjia_live_sel: reorder the default selection active-first
  //   (same count; standby lenses after), then re-mount once if it changed;
  // - a saved selection or ?lens= solo view is never reordered;
  // - either way the connecting tiles repaint with the standby hint.
  function applyStandby(ids) {
    standbyLenses = ids || new Set();
    if (!selPinnedByUser && !solo && standbyLenses.size) {
      const ordered = liveDefaultSelection(allIDs, standbyLenses, 6);
      if (ordered.join(",") !== sel.join(",")) {
        sel = ordered;
        page = 0;
        if (tiles.size) { mountTiles(); return; }
      }
    }
    refreshStandbyHints();
  }

  const statsTimer = setInterval(() => {
    for (const [id, t] of tiles) {
      const held = entries.get(id);
      if (!held) continue;
      const s = held.entry.player.stats();
      const kb = held.entry.player.bytes / 1024;
      const vw = (held.entry.video && held.entry.video.videoWidth) || 0;
      const vh = (held.entry.video && held.entry.video.videoHeight) || 0;
      t.resEl.textContent = !diag ? "" : held.entry.player.bytes > 0
        ? `${vw || s.width || 0}×${vh || s.height || 0} · ${(kb / 1024).toFixed(1)} MB`
        : "尚未收到数据";
      paintBadge(t, held);
      const st = liveStats(t.camID);
      t.statsBadge.textContent = diag && st && st.subs ? `订阅 ${st.subs} · 丢帧 ${st.drops}` : "";
    }
    syncStreams();
  }, 2000);

  // ---- Top Bar Controls ----
  segEl.onclick = (e) => {
    const b = e.target.closest("button[data-lay]");
    if (!b) return;
    const v = b.dataset.lay;
    solo = "";
    page = 0;
    localStorage.setItem("kanjia_live_page", "0");
    if (v === "carousel") {
      mode = "carousel";
      localStorage.setItem("kanjia_live_mode", "carousel");
    } else {
      mode = "grid";
      layoutMode = v;
      localStorage.setItem("kanjia_live_mode", "grid");
      localStorage.setItem("kanjia_live_layout", layoutMode);
    }
    mountTiles();
  };

  layoutSel.onchange = (e) => {
    layoutMode = e.target.value;
    page = 0;
    solo = "";
    mode = "grid";
    localStorage.setItem("kanjia_live_layout", layoutMode);
    localStorage.setItem("kanjia_live_page", "0");
    localStorage.setItem("kanjia_live_mode", "grid");
    mountTiles();
  };

  root.querySelector("#lvPager").onclick = (e) => {
    const b = e.target.closest("button[data-pg]");
    if (!b) return;
    page = Math.max(0, Math.min(pages() - 1, page + Number(b.dataset.pg)));
    localStorage.setItem("kanjia_live_page", String(page));
    mountTiles();
  };

  root.querySelector("#lvCarPrev").onclick = () => { if (carousel) carousel.prev(); };
  root.querySelector("#lvCarNext").onclick = () => { if (carousel) carousel.next(); };

  const muteBtnGlobal = root.querySelector("#lvMute");
  const syncMuteUI = () => {
    muteBtnGlobal.setAttribute("aria-pressed", muted ? "true" : "false");
    muteBtnGlobal.classList.toggle("active", !muted);
    const lbl = muteBtnGlobal.querySelector("#lvMuteText");
    if (lbl) lbl.textContent = muted ? "已静音" : "有声";
  };
  muteBtnGlobal.onclick = () => {
    muted = !muted;
    tileMuted.clear();
    localStorage.setItem("kanjia_live_muted", muted ? "1" : "0");
    syncMuteUI();
    for (const [id, { entry }] of entries.entries()) {
      entry.video.muted = muted;
      const t = tiles.get(id);
      const b = t && t.node.querySelector('[data-act="mute"]');
      if (b) {
        b.classList.toggle("active", !muted);
        b.title = muted ? "取消静音" : "静音";
        b.setAttribute("aria-label", muted ? "取消静音" : "静音");
      }
    }
  };
  syncMuteUI();

  function reconnectAll() {
    gaveUp.clear();
    for (const { entry } of entries.values()) pool.stopOne(entry.key);
    entries.clear();
    mountTiles();
  }
  root.querySelector("#lvReload").onclick = reconnectAll;

  const applyDiag = () => {
    diagBtn.setAttribute("aria-pressed", diag ? "true" : "false");
    diagBtn.classList.toggle("on", diag);
    root.classList.toggle("live-diag", diag);
    for (const t of tiles.values()) {
      if (!diag) { t.resEl.textContent = ""; t.statsBadge.textContent = ""; }
    }
  };
  diagBtn.onclick = () => {
    diag = !diag;
    localStorage.setItem("kanjia_live_diag", diag ? "1" : "0");
    applyDiag();
  };
  applyDiag();

  // ---- Monitor Wall Fullscreen ----
  function enterMonitor(m) {
    closeActivePopover();
    monitoring = true;
    mode = m;
    localStorage.setItem("kanjia_live_mode", m);
    if (m === "grid" && layoutMode === "auto") layoutMode = "4";
    root.classList.add("monitor");
    monBar.classList.remove("hide");
    mountTiles();
    if (root.requestFullscreen) root.requestFullscreen().catch(() => {});
  }

  function exitMonitor() {
    monitoring = false;
    root.classList.remove("monitor");
    monBar.classList.add("hide");
    if (carousel) { carousel.stop(); carousel = null; }
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    mode = "grid";
    localStorage.setItem("kanjia_live_mode", "grid");
    mountTiles();
  }

  root.querySelector("#lvMonitor").onclick = () => enterMonitor(mode === "carousel" ? "carousel" : "grid");
  root.querySelector("#lvMonExit").onclick = exitMonitor;
  root.querySelector("#lvMonMode").onclick = (e) => {
    const b = e.target.closest("button[data-m]");
    if (!b || b.dataset.m === mode) return;
    mode = b.dataset.m;
    localStorage.setItem("kanjia_live_mode", mode);
    if (carousel) { carousel.stop(); carousel = null; }
    mountTiles();
  };
  root.querySelector("#lvMonSec").onchange = (e) => {
    carouselSec = clampSec(e.target.value);
    localStorage.setItem("kanjia_live_carousel_sec", String(carouselSec));
    if (carousel) carousel.setSec(carouselSec);
  };
  const onFsChange = () => {
    if (monitoring && !document.fullscreenElement) exitMonitor();
  };
  document.addEventListener("fullscreenchange", onFsChange);

  // ---- Keyboard Shortcuts ----
  const onKey = (e) => {
    if (e.target && e.target.matches && e.target.matches("input,select,textarea")) return;
    if (monitoring && e.key === "Escape") { exitMonitor(); return; }
    if (mode === "carousel" && carousel && !activePTZ) {
      if (e.key === "ArrowRight") { carousel.next(); return; }
      if (e.key === "ArrowLeft") { carousel.prev(); return; }
    }
    const list = tilesFor();
    const n = Number(e.key);
    if (n >= 1 && n <= list.length) {
      solo = list[n - 1].id;
      mountTiles();
    } else if (e.key === "Escape" && solo) {
      solo = "";
      mountTiles();
    } else if (e.key.toLowerCase() === "m") {
      muteBtnGlobal.click();
    }
  };

  const onVis = () => {
    if (document.hidden) { pool.park(LIVE_GRACE_MS); return; }
    if (pool.size === 0) { mountTiles(); return; }
    for (const { entry } of entries.values()) {
      entry.video.play().catch(() => {});
    }
  };

  document.addEventListener("keydown", onKey);
  document.addEventListener("visibilitychange", onVis);

  // Round 72 (D1 option A): one read of GET /api/cameras/health for the
  // policy_idle (standby) lenses. It never blocks playback: tiles mount right
  // away and a failed request simply leaves the wall on its old behaviour.
  const healthCtl = typeof AbortController !== "undefined" ? new AbortController() : null;
  api("/api/cameras/health", { timeout: 5000, signal: healthCtl ? healthCtl.signal : undefined })
    .then((body) => {
      if (disposed) return;
      applyStandby(liveStandbyIDs(body, lenses.map((l) => ({ id: l.id, camID: l.cam && l.cam.id }))));
    })
    .catch(() => {});

  mountTiles();
  pauseOnHover(grid, {
    pause() { if (carousel) carousel.pause(); },
    resume() { if (carousel) carousel.resume(); },
  });

  return () => {
    disposed = true;
    if (healthCtl) { try { healthCtl.abort(); } catch (_) {} }
    closeFloatingPTZ();
    closeActivePopover();
    clearInterval(statsTimer);
    document.removeEventListener("keydown", onKey);
    document.removeEventListener("visibilitychange", onVis);
    document.removeEventListener("fullscreenchange", onFsChange);
    if (carousel) { carousel.stop(); carousel = null; }
    if (rtcPC) { try { rtcPC.close(); } catch (_) {} rtcPC = null; }
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    releaseAll();
    if (document.hidden) pool.park(LIVE_GRACE_MS);
    else pool.stopAll();
  };
}

function clampSec(v) {
  const n = Number(v);
  return [8, 12, 20, 30].includes(n) ? n : 12;
}

function cssEscape(s) {
  return String(s).replace(/["\\]/g, "\\$&");
}
