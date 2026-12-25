// views/cameras.js — Camera & lens management: level-1 summary cards, compact
// lens rows with quick switches, and slide-over lens configuration drawer.

import { api, mediaURL } from "../api.js";
import { S, loadCameras, rtspBase } from "../store.js";
import { esc, fmtAgo, fmtB, fmtT, fmtDur, dayKey } from "../util.js";
import { modal, drawer, toast, confirmDialog, copyText, emptyState, icon } from "../ui.js";
import {
  healthById,
  lensState,
  LENS_STATE,
  mediaState,
  MEDIA_STATE,
  tally,
  aiReasonText,
  targetFailText,
  recordQualityLabel,
  elapsedText,
  gapKindLabel,
  gapEvidenceLabel,
  gapConfidenceLabel,
  gapIsConfirmed,
} from "../lensstate.js";

const QUALITY = [
  { v: 3, t: "主码流（最高）" },
  { v: 2, t: "次高" },
  { v: 1, t: "流畅" },
  { v: 0, t: "自动" },
];

const TARGET_KIND = { person: "人", vehicle: "车辆", pet: "宠物" };
const POLICY_CLASS = { person: "人", vehicle: "车辆", pet: "动物" };

const NO_SIGNAL_SVG =
  `<svg class="cam-ph-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` +
  `<rect x="3" y="6" width="13" height="12" rx="2"/><path d="M16 10l5-3v10l-5-3z"/><path d="M3 3l18 18"/></svg>`;

function placeholderHTML(label = "暂无预览", compact = true) {
  return `<span class="cam-thumb-none${compact ? " compact" : ""}" title="${esc(label)}">${NO_SIGNAL_SVG}${compact ? "" : `<span>${esc(label)}</span>`}</span>`;
}

function fmtKbps(k) {
  if (!k) return "";
  if (k >= 1000) return (k / 1000).toFixed(2) + " Mbps";
  return Math.round(k) + " kbps";
}

function qualityMediaText(q) {
  if (!q) return "";
  const parts = [];
  if (q.observed_width && q.observed_height) parts.push(`${q.observed_width}×${q.observed_height}`);
  if (q.observed_codec) parts.push(String(q.observed_codec).toUpperCase());
  if (q.observed_fps) parts.push(`${Math.round(q.observed_fps)} fps`);
  if (q.observed_video_kbps) parts.push(fmtKbps(q.observed_video_kbps));
  return parts.join(" · ");
}

function savedMediaText(q, prefix = "saved") {
  if (!q) return "";
  const parts = [];
  if (q[prefix + "_width"] && q[prefix + "_height"]) parts.push(`${q[prefix + "_width"]}×${q[prefix + "_height"]}`);
  if (q[prefix + "_codec"]) parts.push(String(q[prefix + "_codec"]).toUpperCase());
  if (q[prefix + "_fps"]) parts.push(`${Math.round(q[prefix + "_fps"])} fps`);
  if (q[prefix + "_video_kbps"]) parts.push(fmtKbps(q[prefix + "_video_kbps"]));
  return parts.join(" · ");
}

function policySummary(p) {
  if (!p) return "";
  const classes = (p.classes || []).map((c) => POLICY_CLASS[c] || c).join("、") || "未选类别";
  return `${classes} · 前 ${p.pre_sec} 秒 / 后 ${p.post_sec} 秒 · 回退${p.fallback ? "开" : "关"}`;
}

function modeLabel(m) {
  if (m === "continuous") return "连续";
  if (m === "motion") return "有动静时";
  if (m === "ai_targets") return "AI 目标";
  return "跟随全局";
}

function sourceLabel(c) {
  if (c.source === "rtsp") return "RTSP";
  if (c.source === "onvif") return "ONVIF";
  return "MIoT";
}

function camDetect(c) {
  try {
    const j = JSON.parse(c.settings || "{}");
    return j.detect || {};
  } catch {
    return {};
  }
}

function triOptions(v) {
  return `<option value="inherit" ${v == null ? "selected" : ""}>继承</option>
    <option value="on" ${v === true ? "selected" : ""}>开</option>
    <option value="off" ${v === false ? "selected" : ""}>关</option>`;
}

export async function render(root) {
  root.innerHTML = `
    <div class="page-head">
      <div>
        <h2>设备与镜头</h2>
        <p class="sub">每台相机的主/子码流各算一个镜头；常用开关直达，详细画质、模式与 AI 规则收进右侧配置抽屉。</p>
      </div>
      <div class="page-actions">
        <button class="btn sm subtle" id="camReload">${icon("refresh")}重载相机配置</button>
        <button class="btn sm primary" id="camAdd">${icon("plus")}添加摄像头</button>
      </div>
    </div>
    <div id="camList"><div class="spin-row"><div class="spinner"></div>加载中…</div></div>`;

  const listEl = root.querySelector("#camList");
  let liveMap = new Map();
  let usage = new Map();
  let health = new Map();
  let healthLoaded = false;
  let healthStorage = true;
  let recModes = {};
  let recorders = new Map();
  let aiInfo = null;
  let defaultRecMode = "continuous";
  let policies = {};
  let qualityStates = {};
  let recentGaps = new Map();
  let gapFetchAt = 0;
  let gapFetching = false;
  let activeDrawer = null;
  let activeDrawerLensId = "";
  let destroyed = false;

  if (/[?&]pick=1/.test(location.hash)) {
    history.replaceState(null, "", location.hash.replace(/[?&]pick=1/, ""));
    openPicker();
  }
  let focusLens = "";
  const lensParam = /[?&]lens=([^&]+)/.exec(location.hash);
  if (lensParam) {
    try { focusLens = decodeURIComponent(lensParam[1]); } catch { focusLens = lensParam[1]; }
    history.replaceState(null, "", location.hash.replace(/[?&]lens=[^&]+/, ""));
  }

  function findCamLens(lensId) {
    for (const c of S.cams) {
      const l = (c.lenses || []).find((x) => x.id === lensId);
      if (l) return { cam: c, lens: l };
    }
    return null;
  }

  function lensHealth(l) {
    const h = health.get(l.id);
    if (h && h.video_stalled) {
      const last = Number(h.last_frame_ms || 0);
      return {
        key: LENS_STATE.STALLED,
        text: "视频画面停滞",
        tone: "err",
        detail: "这一路已经 " + elapsedText(Date.now() - last) + "没有新视频帧",
      };
    }
    return lensState(l, h, { loaded: healthLoaded, storageOk: healthStorage });
  }

  function reasonLabel(reason) {
    if (reason === "ai_unavailable" && aiInfo && aiInfo.error) return aiInfo.error;
    return aiReasonText(reason);
  }

  function lensRecState(l) {
    const h = health.get(l.id) || null;
    const st = lensState(l, h, { loaded: healthLoaded, storageOk: healthStorage, now: Date.now() });
    const text = st.text === "正在录像" ? "连续录像中" : st.text === "目标录制中" ? "目标触发录制" : st.text;
    let detail = st.detail || "";
    if (h && h.ai_reason) {
      const base = aiReasonText(h.ai_reason);
      const label = reasonLabel(h.ai_reason);
      if (label !== base && detail.includes(base)) detail = detail.replace(base, label);
    }
    if (st.text === "目标未录成" && h && h.target_fail) detail = targetFailText(h.target_fail);
    return { text, tone: st.tone, title: detail, key: st.key };
  }

  // Gate /api/preview requests to lenses that actually have a running decode
  // pipeline and live upstream, avoiding 503 console/network noise on disabled,
  // offline, or detect-off lenses.
  function canRequestPreview(cam, lens, st) {
    if (!cam || !cam.enabled || !lens || !lens.enabled) return false;
    if (!lens.detect) return false;
    if (!st || !st.frames || st.frames <= 0) return false;
    const ms = mediaState(lens.id, st, { now: Date.now() });
    if (ms.key !== MEDIA_STATE.LIVE) return false;
    const h = health.get(lens.id);
    if (h && h.video_stalled) return false;
    return true;
  }

  function attachPreviewErrorFallback(container) {
    container.querySelectorAll("img[data-preview-img]").forEach((img) => {
      img.onerror = () => {
        const compact = img.dataset.previewCompact !== "0";
        const label = img.dataset.previewFallback || "暂无预览";
        const wrap = img.parentElement;
        if (wrap) wrap.innerHTML = placeholderHTML(label, compact);
      };
    });
  }

  function thumbHTML(cam, lens, st, compact = true) {
    if (!lens) return placeholderHTML("无镜头", compact);
    if (!cam.enabled) return placeholderHTML("相机已停用", compact);
    if (!lens.enabled) return placeholderHTML("镜头已关闭", compact);
    if (!canRequestPreview(cam, lens, st)) {
      const why = !lens.detect ? "未开启检测解码" : "等待画面";
      return placeholderHTML(why, compact);
    }
    const url = mediaURL("/api/preview?lens=" + encodeURIComponent(lens.id));
    return `<img loading="lazy" alt="${esc(lens.name || cam.name || "")}" src="${url}" data-preview-img="1" data-preview-compact="${compact ? "1" : "0"}" data-preview-fallback="暂无预览">`;
  }

  async function load() {
    let data;
    try {
      data = await api("/api/cameras");
    } catch (e) {
      listEl.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      return;
    }
    if (destroyed) return;
    S.cams = data.cameras || [];
    liveMap = new Map((data.live || []).map((l) => [l.id, l]));
    recModes = data.record_modes || {};
    recorders = new Map((data.recorders || []).map((r) => [r.lens, r]));
    aiInfo = data.ai || null;
    defaultRecMode = data.default_record_mode || "continuous";
    policies = data.record_policies || {};
    qualityStates = data.record_quality || {};

    if (!S.cams.length) {
      listEl.innerHTML = emptyState({
        icon: "cameras",
        title: "还没有添加摄像头",
        desc: "支持手动 RTSP、ONVIF 局域网扫描，或从已登录的小米账户一键导入。",
        actionHtml: `<button class="btn primary" id="camEmptyAdd">${icon("plus")}添加摄像头</button>`,
      });
      const b = listEl.querySelector("#camEmptyAdd");
      if (b) b.onclick = () => openAddDialog();
      return;
    }

    usage = new Map();
    await Promise.all(
      S.cams.flatMap((c) =>
        (c.lenses || []).map((l) =>
          api("/api/recordings/stats?lens=" + encodeURIComponent(l.id))
            .then((u) => usage.set(l.id, u))
            .catch(() => {})
        )
      )
    );

    health = new Map();
    healthLoaded = false;
    healthStorage = true;
    try {
      const h = await api("/api/cameras/health");
      health = healthById(h);
      healthStorage = !h || !h.report || !h.report.storage || h.report.storage.ok !== false;
      healthLoaded = true;
    } catch { /* health is optional decoration */ }

    if (destroyed) return;
    listEl.innerHTML = S.cams.map((c) => camCardHTML(c, liveMap.get(c.id))).join("");
    bind();
    loadRecentGaps();

    if (activeDrawer && activeDrawerLensId) {
      const found = findCamLens(activeDrawerLensId);
      if (found) renderLensDrawerBody(activeDrawer, found.cam, found.lens, liveMap.get(found.cam.id));
    }

    if (focusLens) {
      const found = findCamLens(focusLens);
      const targetId = focusLens;
      focusLens = "";
      if (found) {
        const card = listEl.querySelector(`[data-cam="${cssEsc(found.cam.id)}"]`);
        if (card) card.scrollIntoView({ block: "start", behavior: "smooth" });
        openLensDrawer(targetId);
      }
    }
  }

  function camMetaText(c) {
    const lenses = c.lenses || [];
    const enabled = lenses.filter((l) => l.enabled);
    const recOn = enabled.filter((l) => l.record).length;
    const t = tally(lenses, health, { loaded: healthLoaded, storageOk: healthStorage });
    const recText = recOn
      ? ` · ${recOn} 路已开启录像` + (healthLoaded
        ? `（${t.writing} 路正在写入${t.stalled ? `，${t.stalled} 路异常` : ""}${t.unknown ? `，${t.unknown} 路未知` : ""}）`
        : "")
      : "";
    return `${c.model || "未知型号"} · ${lenses.length} 镜头${recText}`;
  }

  function lensRowMetaHTML(l) {
    const q = qualityStates[l.id];
    const parts = [];
    if (q && q.observed_width && q.observed_height) {
      parts.push(`${q.observed_width}×${q.observed_height}`);
    }
    if (q && q.observed_fps) parts.push(`${Math.round(q.observed_fps)} fps`);
    if (q && q.status && q.status !== "off") {
      parts.push(recordQualityLabel(q.status));
    }
    const mode = l.record ? modeLabel(l.record_mode || defaultRecMode) : "";
    if (mode && !parts.length) parts.push(mode);
    return parts.length
      ? `<span class="cam-lens-spec mono" title="${esc(qualityMediaText(q) || "")}">${esc(parts.join(" · "))}</span>`
      : "";
  }

  function lensRowHTML(c, l) {
    const hh = lensHealth(l);
    const tone = hh.tone ? ` ${hh.tone}` : "";
    const recDisabled = !c.enabled || !l.enabled;
    return `<div class="cam-lens-row" data-lens-row="${esc(l.id)}">
      <div class="cam-lens-info">
        <div class="cam-lens-head">
          <b class="cam-lens-name">${esc(l.name || ("镜头 " + l.channel))}</b>
          <span class="badge${tone} dot" data-lens-badge="${esc(l.id)}" title="${esc(hh.detail || "")}">${esc(hh.text)}</span>
          ${l.enabled ? "" : '<span class="badge warn">已关闭</span>'}
          <span data-lens-spec="${esc(l.id)}">${lensRowMetaHTML(l)}</span>
        </div>
      </div>
      <div class="cam-lens-ctl">
        <label class="sw" title="开启或停止该镜头录像"><input type="checkbox" data-lens-record="${esc(l.id)}" ${l.record ? "checked" : ""} ${recDisabled ? "disabled" : ""}><span>录像</span></label>
        <label class="sw" title="开启或关闭运动/AI 解码检测"><input type="checkbox" data-lens-detect="${esc(l.id)}" ${l.detect ? "checked" : ""} ${recDisabled ? "disabled" : ""}><span>检测</span></label>
        <button class="btn sm ghost" type="button" data-lens-config="${esc(l.id)}">配置镜头 →</button>
      </div>
    </div>`;
  }

  function camCardHTML(c, st) {
    const lenses = c.lenses || [];
    const firstLens = lenses.find((l) => l.enabled && l.detect) || lenses.find((l) => l.enabled) || lenses[0] || null;
    const ms = mediaState(firstLens ? firstLens.id : "", st, { now: Date.now() });
    const stateTone = ms.key === MEDIA_STATE.LIVE ? "ok" : ms.key === MEDIA_STATE.UNAVAILABLE ? (ms.tone === "warn" ? "warn" : "err") : "";
    const det = camDetect(c);
    const liveHref = firstLens ? `#/live?lens=${encodeURIComponent(firstLens.id)}` : "#/live";

    return `<section class="cam-card-v2" data-cam="${esc(c.id)}">
      <div class="cam-card-top">
        <button class="cam-thumb" type="button" data-cam-thumb="${esc(firstLens ? firstLens.id : "")}" title="查看镜头配置与预览">
          ${thumbHTML(c, firstLens, st, true)}
        </button>
        <div class="cam-main">
          <div class="cam-title">
            <b>${esc(c.name)}</b>
            <span class="badge">${esc(sourceLabel(c))}</span>
            <span class="badge ${stateTone} dot" data-cam-state title="${esc(ms.detail)}">${esc(ms.text)}</span>
            ${c.enabled ? "" : '<span class="badge warn">已停用</span>'}
            ${!c.host && c.source !== "rtsp" ? '<span class="badge warn" title="本机没有它的局域网地址，取流走云端中继">异地</span>' : ""}
            ${c.transport === "wan" ? '<span class="badge" title="强制走小米云中继，不用局域网">外网</span>' : ""}
            ${c.low_bandwidth ? '<span class="badge" title="向相机要它的小码流（480p），窄带也能看">省流</span>' : ""}
          </div>
          <div class="cam-meta">${esc(camMetaText(c))}</div>
        </div>
        <div class="cam-actions">
          <label class="sw" title="停用后不取流、不录像"><input type="checkbox" data-cam-enable ${c.enabled ? "checked" : ""}><span>启用</span></label>
          <a class="btn sm ghost" href="${liveHref}">${icon("live")}实时</a>
          <button class="btn sm ghost" type="button" data-cam-edit>编辑</button>
          <button class="btn sm ghost danger" type="button" data-cam-del>删除</button>
        </div>
      </div>

      <div class="cam-lens-list">
        ${lenses.map((l) => lensRowHTML(c, l)).join("") || `<div class="dim fs-12">这台设备还没有可用镜头</div>`}
      </div>

      <div class="cam-gap-list hide" data-cam-gaps="${esc(c.id)}"></div>

      <details class="cam-diag">
        <summary>相机级检测覆盖与会话诊断</summary>
        <div class="cam-diag-body">
          <div class="cam-det">
            <span class="faint fs-12">相机级开关（可被单个镜头覆盖）</span>
            <label class="det-pick">运动 <select class="select-sm" data-cam-motion>${triOptions(det.motion)}</select></label>
            <label class="det-pick">AI <select class="select-sm" data-cam-ai>${triOptions(det.ai)}</select></label>
            <span class="grow"></span>
            <span class="dim mono fs-11">${esc(c.did || c.id)} · ${c.channels} 通道${c.host ? " · " + esc(c.host) : ""}</span>
          </div>
          <div class="dim mono fs-12" data-cam-session="${esc(c.id)}">${sessionDiagText(st)}</div>
        </div>
      </details>
    </section>`;
  }

  function sessionDiagText(st) {
    if (!st) return "还没有会话";
    return `会话代次 ${st.generation} · 订阅 ${st.subs} · 累计帧 ${st.frames} · 丢帧 ${st.drops} · 重连 ${st.reconnects}` +
      (st.last_error ? ` <span class="badge err">${esc(st.last_error)}</span>` : "");
  }

  function lensStateHTML(l) {
    const st = lensRecState(l);
    const rs = recorders.get(l.id) || {};
    const ms = recModes[l.id] || {};
    const bits = [`<span class="badge ${st.tone} dot" title="${esc(st.title || "")}">${esc(st.text)}</span>`];
    const configured = ms.configured || l.record_mode || defaultRecMode;
    if (configured === "ai_targets") {
      if (rs.buf_ms > 0 && !rs.open && ms.ai_healthy !== false) {
        bits.push(`<span class="faint fs-11">预缓冲可用 ${(rs.buf_ms / 1000).toFixed(1)} 秒</span>`);
      }
      bits.push(
        rs.target_kind && rs.target_ms
          ? `<span class="faint fs-11">最近确认：${esc(TARGET_KIND[rs.target_kind] || rs.target_kind)} · ${esc(fmtAgo(rs.target_ms))}</span>`
          : `<span class="faint fs-11">尚无目标确认</span>`
      );
    }
    return bits.join("");
  }

  function qualityLineHTML(l) {
    const q = qualityStates[l.id];
    if (!q) return "";
    const label = recordQualityLabel(q.status);
    const tone = q.status === "verified_max" ? "ok" : q.status === "not_max" ? "err" : (q.status === "native_unverified" || q.status === "starting" || q.status === "source_stale") ? "warn" : "";
    const text = qualityMediaText(q);
    const saved = savedMediaText(q);
    const title = [q.reason, q.requested_label ? "请求：" + q.requested_label : ""].filter(Boolean).join("；");
    return `<div class="drawer-kv-note" data-drawer-quality>
      <div class="row tight">
        <span class="badge ${tone}" title="${esc(title)}">${esc(label)}</span>
        <span class="grow"></span>
        <button class="btn sm ghost" type="button" data-lens-quality-edit="${esc(l.id)}">画质说明</button>
      </div>
      ${text ? `<div class="faint fs-11">当前原生源：${esc(text)}${q.observed_at_ms ? ` · 观察于 ${esc(fmtAgo(q.observed_at_ms))}` : ""}</div>` : ""}
      ${saved ? `<div class="faint fs-11">最近实际录像：${esc(saved)}</div>` : '<div class="faint fs-11">尚无本次会话实际录像</div>'}
    </div>`;
  }

  function policyLineHTML(l) {
    const pv = policies[l.id];
    if (!pv) return "";
    const ms = recModes[l.id] || {};
    const configured = ms.configured || l.record_mode || defaultRecMode;
    const custom = pv.source === "lens";
    if (configured !== "ai_targets" && !custom) return "";
    const src = custom ? "自定义规则" : "跟随公共规则";
    const stale = pv.applied_revision && pv.revision && pv.applied_revision < pv.revision;
    return `<div class="drawer-policy-box" data-drawer-policy>
      <div class="row tight">
        <span class="badge">${esc(src)}</span>
        ${stale ? '<span class="badge warn">待应用</span>' : ""}
        <span class="grow"></span>
        <button class="btn sm ghost" type="button" data-lens-policy-edit="${esc(l.id)}">调整规则</button>
      </div>
      <div class="dim fs-12">${esc(policySummary(pv.resolved))}</div>
    </div>`;
  }

  function openLensDrawer(lensId) {
    const found = findCamLens(lensId);
    if (!found) return;
    if (activeDrawer) activeDrawer.close();
    activeDrawerLensId = lensId;
    const d = drawer({
      title: found.lens.name || `镜头 ${found.lens.channel}`,
      subtitle: `${found.cam.name} · #${found.lens.channel} ${found.lens.role || ""}`,
      width: 520,
      footer: `<a class="btn ghost" href="#/live?lens=${encodeURIComponent(lensId)}" data-close>${icon("live")}实时查看</a>
        <a class="btn ghost" href="#/settings?sec=motion" data-close>${icon("events")}运动与区域规则</a>
        <button class="btn primary" type="button" data-close>完成</button>`,
      onClose: () => {
        activeDrawer = null;
        activeDrawerLensId = "";
      },
    });
    activeDrawer = d;
    renderLensDrawerBody(d, found.cam, found.lens, liveMap.get(found.cam.id));
  }

  function renderLensDrawerBody(d, c, l, st) {
    const rtsp = `${rtspBase()}/${c.id}/${l.channel}`;
    const u = usage.get(l.id);
    const usageText = !u || !u.count
      ? "还没有录像"
      : `占用 ${fmtB(u.bytes)} · ${u.count} 段 · 最旧 ${fmtAgo(u.oldest_ms)}`;
    const canPrev = canRequestPreview(c, l, st);
    const previewInner = thumbHTML(c, l, st, false);

    d.body.innerHTML = `
      <div class="lens-drawer-stack">
        <div class="lens-drawer-preview">
          <div class="lens-drawer-stage" id="ldPreviewStage">${previewInner}</div>
          <div class="row tight mt-2">
            <div class="row tight grow" data-drawer-state>${lensStateHTML(l)}</div>
            ${canPrev ? `<button class="btn sm ghost" type="button" id="ldRefreshPrev">${icon("refresh")}刷新预览</button>` : ""}
          </div>
          <div class="faint fs-11 mt-1">${esc(usageText)}</div>
        </div>

        <div class="lens-drawer-sec">
          <h4>录制与检测开关</h4>
          <div class="form-grid">
            <label class="field inline c6">
              <div><span>录像开关</span><p class="field-help">控制此镜头是否写入磁盘</p></div>
              <span class="sw"><input type="checkbox" id="ldRecord" ${l.record ? "checked" : ""} ${!c.enabled || !l.enabled ? "disabled" : ""}></span>
            </label>
            <label class="field inline c6">
              <div><span>检测解码</span><p class="field-help">开启后支持运动/AI 与预览抓帧</p></div>
              <span class="sw"><input type="checkbox" id="ldDetect" ${l.detect ? "checked" : ""} ${!c.enabled || !l.enabled ? "disabled" : ""}></span>
            </label>
            <label class="field c6">
              <span>录像模式</span>
              <select id="ldMode">
                <option value="" ${!l.record_mode ? "selected" : ""}>跟随全局（${esc(modeLabel(defaultRecMode))}）</option>
                <option value="continuous" ${l.record_mode === "continuous" ? "selected" : ""}>连续录像</option>
                <option value="motion" ${l.record_mode === "motion" ? "selected" : ""}>有动静时</option>
                <option value="ai_targets" ${l.record_mode === "ai_targets" ? "selected" : ""}>AI 目标录像</option>
              </select>
            </label>
            <label class="field c6">
              <span>预览清晰度档位</span>
              <select id="ldQuality">
                ${QUALITY.map((q) => `<option value="${q.v}" ${q.v === l.quality ? "selected" : ""}>${q.t}</option>`).join("")}
              </select>
              <span class="field-help">开启录像的镜头自动请求设备最高原生档位，不受此项降低。</span>
            </label>
          </div>
        </div>

        ${policyLineHTML(l) ? `<div class="lens-drawer-sec"><h4>AI 目标策略</h4>${policyLineHTML(l)}</div>` : ""}

        ${qualityLineHTML(l) ? `<div class="lens-drawer-sec"><h4>录像画质核验</h4>${qualityLineHTML(l)}</div>` : ""}

        <div class="lens-drawer-sec">
          <h4>RTSP 取流地址</h4>
          <div class="row tight">
            <input value="${esc(rtsp)}" readonly class="mono grow" aria-label="RTSP 地址">
            <button class="btn sm ghost" type="button" id="ldCopyRtsp">复制</button>
          </div>
          <p class="field-help mt-1">仅供外部播放器或 NVR 只读拉流；详细运动灵敏度、排除区与区域规则请点下方「运动与区域规则」。</p>
        </div>
      </div>`;

    attachPreviewErrorFallback(d.body);

    const refBtn = d.body.querySelector("#ldRefreshPrev");
    if (refBtn) {
      refBtn.onclick = () => {
        const stage = d.body.querySelector("#ldPreviewStage");
        if (!stage) return;
        const url = mediaURL(`/api/preview?lens=${encodeURIComponent(l.id)}&r=${Date.now()}`);
        stage.innerHTML = `<img alt="${esc(l.name || "")}" src="${url}" data-preview-img="1" data-preview-compact="0" data-preview-fallback="暂无预览">`;
        attachPreviewErrorFallback(stage);
      };
    }

    const recCb = d.body.querySelector("#ldRecord");
    if (recCb) {
      recCb.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(l.id), { method: "PATCH", body: { record: recCb.checked } });
          toast(recCb.checked ? "开始录像" : "停止录像", "ok");
          await load();
        } catch (e) {
          toast(e.message, "err");
          recCb.checked = !recCb.checked;
        }
      };
    }

    const detCb = d.body.querySelector("#ldDetect");
    if (detCb) {
      detCb.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(l.id), { method: "PATCH", body: { detect: detCb.checked } });
          toast(detCb.checked ? "已开启检测" : "已关闭检测", "ok");
          await load();
        } catch (e) {
          toast(e.message, "err");
          detCb.checked = !detCb.checked;
        }
      };
    }

    const modeSel = d.body.querySelector("#ldMode");
    if (modeSel) {
      modeSel.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(l.id), { method: "PATCH", body: { record_mode: modeSel.value } });
          toast(
            modeSel.value === "ai_targets" ? "改为：AI 目标录像"
              : modeSel.value === "motion" ? "改为：有动静时录像"
                : modeSel.value === "continuous" ? "改为：连续录像"
                  : "改为：跟随全局",
            "ok"
          );
          await load();
        } catch (e) {
          toast(e.message, "err");
          await load();
        }
      };
    }

    const qSel = d.body.querySelector("#ldQuality");
    if (qSel) {
      qSel.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(l.id), { method: "PATCH", body: { quality: Number(qSel.value) } });
          toast("码流档位已更新，会话将重连", "ok");
          await load();
        } catch (e) {
          toast(e.message, "err");
        }
      };
    }

    const copyBtn = d.body.querySelector("#ldCopyRtsp");
    if (copyBtn) {
      copyBtn.onclick = () => copyText(rtsp);
    }

    const polBtn = d.body.querySelector("[data-lens-policy-edit]");
    if (polBtn) polBtn.onclick = () => openPolicyEditor(l);
    const qualBtn = d.body.querySelector("[data-lens-quality-edit]");
    if (qualBtn) qualBtn.onclick = () => openQualityInfo(l);
  }

  function openQualityInfo(l) {
    const q = qualityStates[l.id] || {};
    const cam = S.cams.find((c) => (c.lenses || []).some((x) => x.id === l.id));
    const status = recordQualityLabel(q.status);
    const sourceText = q.source === "miss" ? "小米 MISS（设备协议）" : q.source === "miot" ? "小米 MIoT 库" : q.source === "rtsp" ? "手动 RTSP 地址" : "—";
    const rows = [
      ["录像画质状态", status],
      ["请求档位", q.requested_label || "—"],
      ["最高原生能力", q.capability_known && q.max_width ? `${q.max_width}×${q.max_height}` : (q.source === "rtsp" ? "手动 RTSP：未自动核验" : "未知（缺少该型号基准）")],
      ["当前原生源", qualityMediaText(q) || "尚未观察到原生视频帧"],
      ["最近实际录像", savedMediaText(q) ? `${savedMediaText(q)}${q.saved_media_ms ? " · 时长 " + (q.saved_media_ms / 1000).toFixed(1) + " 秒" : ""}${q.saved_at_ms ? " · " + fmtAgo(q.saved_at_ms) : ""}` : "尚无本次会话实际录像"],
      ["取流来源", sourceText],
      ["最近观察", q.observed_at_ms ? fmtAgo(q.observed_at_ms) : "—"],
    ];
    let tip = "";
    if (q.status === "verified_max") tip = "当前原生源已达到设备最高档位（请求档位与实测分辨率一致），原始码流直接写入。";
    else if (q.status === "not_max") tip = "当前收到的原生流低于设备最高档位。请确认摄像头在线、局域网可达，或稍等重连后刷新；持续未达最高会一直显示此状态。";
    else if (q.status === "native_unverified" && q.source === "rtsp") tip = "当前使用手动 RTSP 地址，无法自动核验是否为设备最高档。要保证最高原生画质，请把相机地址改为摄像头的主码流地址（例如 1080p/2K 主码流），或在摄像头管理端确认已输出主码流。";
    else if (q.status === "native_unverified") tip = "已请求最高档位，但该型号没有可核验的分辨率基准；可在摄像头管理端确认主码流输出。";
    else if (q.status === "off") tip = "这个镜头没有开启录像；画质状态只在录像时统计。";
    else if (q.status === "starting") tip = "还没有观察到原生视频帧，稍后会自动刷新。";
    else if (q.status === "source_stale") tip = "原生视频帧已经停止超过 15 秒：请检查摄像头在线、局域网与取流状态；最近实际录像显示的是上一次成功写入的片段，不代表现在还在录。";
    const m = modal({
      title: `录像画质 · ${l.name || "镜头 " + l.channel}`,
      html: `<div class="kv">${rows.map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`).join("")}</div>
        <p class="msg fs-12 mt-2">${esc(tip)}</p>
        <p class="faint fs-11 mt-2">录像画质读取的是摄像头上游原始流，与实时预览的清晰度档位、AI 检测采样独立；开启录像的镜头会自动请求设备最高原生档位。</p>`,
      footer: `<button class="btn" type="button" data-cancel>关闭</button>${cam && cam.source === "rtsp" ? '<button class="btn primary" type="button" id="qEditCam">编辑 RTSP 地址</button>' : ""}`,
    });
    m.foot.querySelector("[data-cancel]").onclick = m.close;
    const ec = m.foot.querySelector("#qEditCam");
    if (ec) ec.onclick = () => { m.close(); editCamera(cam); };
  }

  function openPolicyEditor(l) {
    const pv = policies[l.id] || {};
    const global = pv.global || { classes: ["person", "vehicle", "pet"], pre_sec: 5, post_sec: 10, fallback: true };
    const custom = pv.source === "lens";
    const cur = custom && pv.resolved ? pv.resolved : global;
    const cls = new Set(cur.classes || []);
    const m = modal({
      title: `AI 目标录像规则 · ${l.name || "镜头 " + l.channel}`,
      html: `<div class="form">
        <label class="field"><span>规则来源</span>
          <select id="rpSource">
            <option value="global" ${custom ? "" : "selected"}>跟随公共规则</option>
            <option value="custom" ${custom ? "selected" : ""}>自定义规则</option>
          </select>
        </label>
        <div class="msg fs-12" id="rpGlobalHint">公共规则：${esc(policySummary(global))}（在「设置 → 录像与存储」修改；所有跟随公共规则的 AI 目标镜头共用）</div>
        <div id="rpCustomBox" class="form" ${custom ? "" : "hidden"}>
          <div class="field">
            <span>目标类别</span>
            <div class="chips">
              <label class="chk"><input type="checkbox" id="rpPerson" ${cls.has("person") ? "checked" : ""}><span>人</span></label>
              <label class="chk"><input type="checkbox" id="rpVehicle" ${cls.has("vehicle") ? "checked" : ""}><span>车辆</span></label>
              <label class="chk"><input type="checkbox" id="rpPet" ${cls.has("pet") ? "checked" : ""}><span>动物</span></label>
            </div>
          </div>
          <label class="field"><span>目标出现前保留（秒，0–30）</span><input id="rpPre" type="number" min="0" max="30" value="${cur.pre_sec ?? 5}"></label>
          <label class="field"><span>目标消失后继续录（秒，5–60）</span><input id="rpPost" type="number" min="5" max="60" value="${cur.post_sec ?? 10}"></label>
          <label class="chk"><input id="rpFallback" type="checkbox" ${cur.fallback !== false ? "checked" : ""}><span>AI 不可用时回退到普通移动录像</span></label>
          <span class="field-help">只影响这个镜头的 AI 目标录像；其他镜头不受影响。切换回非 AI 模式时这份自定义规则会保留。</span>
        </div>
        <div class="msg err" id="rpErr" hidden></div>
      </div>`,
      footer: `<button class="btn" type="button" data-cancel>取消</button>
        <button class="btn ghost" type="button" id="rpRestore" ${custom ? "" : "hidden"}>恢复公共规则</button>
        <button class="btn primary" type="button" id="rpSave">保存</button>`,
    });
    const $ = (s) => m.body.querySelector(s);
    const sync = () => {
      const isCustom = $("#rpSource").value === "custom";
      $("#rpCustomBox").toggleAttribute("hidden", !isCustom);
      $("#rpGlobalHint").toggleAttribute("hidden", isCustom);
    };
    $("#rpSource").onchange = sync;
    sync();
    const showErr = (msg) => {
      const box = $("#rpErr");
      box.textContent = msg;
      box.toggleAttribute("hidden", !msg);
    };
    m.foot.querySelector("[data-cancel]").onclick = m.close;
    const put = async (policy) => {
      const btn = m.foot.querySelector("#rpSave");
      btn.disabled = true;
      showErr("");
      try {
        await api("/api/lenses/" + encodeURIComponent(l.id) + "/record-policy", { method: "PUT", body: { policy } });
        m.close();
        toast(policy ? "规则已保存并应用" : "已恢复公共规则", "ok");
        await load();
      } catch (e) {
        showErr(e.message || "保存失败");
        toast(e.message || "保存失败", "err");
      } finally {
        btn.disabled = false;
      }
    };
    m.foot.querySelector("#rpRestore").onclick = () => put(null);
    m.foot.querySelector("#rpSave").onclick = async () => {
      const isCustom = $("#rpSource").value === "custom";
      if (!isCustom) { await put(null); return; }
      const classes = [];
      if ($("#rpPerson").checked) classes.push("person");
      if ($("#rpVehicle").checked) classes.push("vehicle");
      if ($("#rpPet").checked) classes.push("pet");
      const pre = Number($("#rpPre").value);
      const post = Number($("#rpPost").value);
      if (!classes.length) { showErr("至少选择一种目标类别"); return; }
      if (!Number.isInteger(pre) || pre < 0 || pre > 30) { showErr("前录秒数必须是 0 到 30 之间的整数"); return; }
      if (!Number.isInteger(post) || post < 5 || post > 60) { showErr("后录秒数必须是 5 到 60 之间的整数"); return; }
      await put({ classes, pre_sec: pre, post_sec: post, fallback: $("#rpFallback").checked });
    };
  }

  function gapRowHTML(l, gap) {
    if (!gap) return "";
    const start = Number(gap.start_ms) || 0;
    const end = Number(gap.end_ms) || 0;
    const next = Number(gap.next_playable_ms) || 0;
    const lastFrame = Number(gap.last_frame_ms) || 0;
    const kind = gapKindLabel(gap.kind);
    const evidence = gapEvidenceLabel(gap.evidence);
    const conf = gapConfidenceLabel(gap.confidence);
    const alertDerived = gap.evidence === "camera_offline_overlap" || gap.confidence === "related";
    const confirmed = gapIsConfirmed(gap);
    const verdict = confirmed
      ? `镜头级证据（${evidence}）：已确认这段时间没有可播放画面`
      : alertDerived
        ? `告警重叠（${evidence}）：只是时间上重叠，未确认是镜头无源帧`
        : `${conf}：${evidence}`;
    const href = `#/playback?lens=${encodeURIComponent(l.id)}&day=${encodeURIComponent(dayKey(start))}&t=${start}`;
    return `<div class="cam-gap-row" data-gap-lens="${esc(l.id)}">
      <span class="cam-gap-name">${esc(l.name || ("镜头 " + l.channel))}</span>
      <span class="badge warn">${esc(kind)}</span>
      <span class="cam-gap-time">开始 ${esc(fmtT(start))}</span>
      <span class="cam-gap-time">最后画面 ${lastFrame ? esc(fmtT(lastFrame)) : "—"}</span>
      <span class="cam-gap-time">${next ? "恢复 " + esc(fmtT(next)) : "尚无恢复录像"}</span>
      <a class="cam-gap-link" href="${href}">查看回放</a>
      <details class="cam-gap-more"><summary>详情</summary>
        <div class="cam-gap-detail">
          <div>中断 ${esc(fmtDur(Math.max(0, end - start)))} · 类型 ${esc(kind)} · 证据 ${esc(evidence)} · 置信 ${esc(conf)}</div>
          <div>${esc(verdict)}</div>
          ${gap.detail ? `<div>${esc(gap.detail)}</div>` : ""}
          ${next ? `<div>恢复后的首段可播：${esc(fmtT(next))}</div>` : `<div>尚未找到恢复后的可播放段。</div>`}
        </div>
      </details>
    </div>`;
  }

  function renderGapRows() {
    listEl.querySelectorAll("[data-cam-gaps]").forEach((box) => {
      const cam = S.cams.find((c) => c.id === box.dataset.camGaps);
      const html = ((cam && cam.lenses) || [])
        .filter((l) => l.enabled && l.record)
        .map((l) => gapRowHTML(l, recentGaps.get(l.id))).join("");
      if (box._gapHTML === html) return;
      const open = new Set(
        [...box.querySelectorAll("details[open]")]
          .map((d) => { const row = d.closest("[data-gap-lens]"); return row ? row.dataset.gapLens : ""; })
      );
      box._gapHTML = html;
      box.innerHTML = html;
      box.querySelectorAll("details").forEach((d) => {
        const row = d.closest("[data-gap-lens]");
        if (row && open.has(row.dataset.gapLens)) d.open = true;
      });
      box.classList.toggle("hide", !html);
    });
  }

  async function loadRecentGaps() {
    if (gapFetching) return;
    gapFetching = true;
    gapFetchAt = Date.now();
    try {
      const now = Date.now();
      const from = now - 24 * 3600 * 1000;
      const lenses = S.cams.flatMap((c) => c.lenses || []).filter((l) => l.enabled && l.record);
      const next = new Map();
      await Promise.all(lenses.map(async (l) => {
        try {
          const r = await api.recordingGaps(l.id, from, now, { timeout: 20000 });
          const spans = Array.isArray(r && r.spans) ? r.spans : [];
          if (!spans.length) return;
          const gap = spans.reduce((a, b) => ((Number(b.start_ms) || 0) >= (Number(a.start_ms) || 0) ? b : a));
          const start = Number(gap.start_ms) || 0;
          let lastFrame = 0;
          try {
            const ls = await api.lensStates(l.id, Math.max(0, start - 15 * 60 * 1000), Number(gap.end_ms) || now, 200, { timeout: 15000 });
            for (const st of (ls && ls.states) || []) {
              const at = Number(st.at_ms) || 0;
              const lf = Number(st.last_frame_ms) || 0;
              if (at <= start + 1000 && lf > lastFrame) lastFrame = lf;
            }
          } catch { /* diagnostics optional */ }
          next.set(l.id, { ...gap, last_frame_ms: lastFrame });
        } catch { /* endpoint absent or failed */ }
      }));
      recentGaps = next;
    } finally {
      gapFetching = false;
    }
    if (!destroyed) renderGapRows();
  }

  function bind() {
    attachPreviewErrorFallback(listEl);

    listEl.querySelectorAll("[data-cam-thumb]").forEach((btn) => {
      btn.onclick = () => {
        const lid = btn.dataset.camThumb;
        if (lid) openLensDrawer(lid);
      };
    });

    listEl.querySelectorAll("[data-lens-config]").forEach((btn) => {
      btn.onclick = () => openLensDrawer(btn.dataset.lensConfig);
    });

    listEl.querySelectorAll("[data-cam-motion],[data-cam-ai]").forEach((n) => {
      n.onchange = async () => {
        const id = n.closest("[data-cam]").dataset.cam;
        const key = n.hasAttribute("data-cam-motion") ? "motion" : "ai";
        const v = n.value === "inherit" ? null : n.value === "on";
        try {
          await api("/api/cameras/" + id, { method: "PATCH", body: { detection: { [key]: v } } });
          toast(v === null ? "已改为继承全局" : v ? "已开启" : "已关闭", "ok");
          await load();
        } catch (e) { toast(e.message, "err"); }
      };
    });

    listEl.querySelectorAll("[data-cam-enable]").forEach((n) => {
      n.onchange = async () => {
        const id = n.closest("[data-cam]").dataset.cam;
        try {
          await api("/api/cameras/" + id, { method: "PATCH", body: { enabled: n.checked } });
          toast(n.checked ? "已启用" : "已停用", "ok");
          await load();
        } catch (e) { toast(e.message, "err"); n.checked = !n.checked; }
      };
    });

    listEl.querySelectorAll("[data-cam-del]").forEach((n) => {
      n.onclick = async () => {
        const id = n.closest("[data-cam]").dataset.cam;
        const ok = await confirmDialog({ title: "删除相机", text: "会停止该相机的会话与录像，历史录像文件保留。", danger: true, okText: "删除" });
        if (!ok) return;
        try {
          await api("/api/cameras/" + id, { method: "DELETE" });
          toast("已删除", "ok");
          await loadCameras();
          await load();
        } catch (e) { toast(e.message, "err"); }
      };
    });

    listEl.querySelectorAll("[data-cam-edit]").forEach((n) => {
      n.onclick = () => editCamera(S.cams.find((c) => c.id === n.closest("[data-cam]").dataset.cam));
    });

    listEl.querySelectorAll("[data-lens-record]").forEach((n) => {
      n.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(n.dataset.lensRecord), { method: "PATCH", body: { record: n.checked } });
          toast(n.checked ? "开始录像" : "停止录像", "ok");
          await load();
        } catch (e) { toast(e.message, "err"); n.checked = !n.checked; }
      };
    });

    listEl.querySelectorAll("[data-lens-detect]").forEach((n) => {
      n.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(n.dataset.lensDetect), { method: "PATCH", body: { detect: n.checked } });
          toast(n.checked ? "已开启检测" : "已关闭检测", "ok");
          await load();
        } catch (e) { toast(e.message, "err"); n.checked = !n.checked; }
      };
    });
  }

  async function openPicker() {
    let devices = [];
    try {
      toast("正在读取小米账户…");
      const d = await api("/api/xiaomi/devices");
      devices = (d.devices || []).filter((x) => x.camera);
    } catch (e) {
      toast(e.code === "xiaomi_auth" ? "小米账户还没登录，先到设置里登录" : e.message, "err");
      return;
    }
    if (!devices.length) {
      modal({
        title: "从小米账户添加",
        html: `<p class="msg">这个账户里没有摄像头。确认登录的是有设备的那个小米账户。</p>`,
        footer: `<button class="btn" type="button" data-cancel>关闭</button>`,
      });
      return;
    }
    const rows = devices.map((d) => `
      <tr class="${d.added ? "row-muted" : ""}">
        <td><input type="checkbox" data-pick-did="${esc(d.did)}" ${d.added ? "disabled" : ""}></td>
        <td><b>${esc(d.name || "未命名")}</b>${d.added ? ' <span class="badge">已添加</span>' : ""}
          <div class="mono fs-11 dim">${esc(d.model || "")}</div></td>
        <td>${esc([d.home, d.room].filter(Boolean).join(" / ") || "—")}</td>
        <td>${d.online ? '<span class="badge ok dot">在线</span>' : '<span class="badge">离线</span>'}</td>
        <td><select class="select-sm" ${d.added ? "disabled" : ""}>
          <option value="record">录制 + 检测</option>
          <option value="live">只看实时</option>
        </select></td>
      </tr>`).join("");
    const m = modal({
      title: "从小米账户添加",
      wide: true,
      html: `<div class="table-wrap"><table class="tbl">
          <thead><tr><th></th><th>摄像头</th><th>位置</th><th>状态</th><th>加入方式</th></tr></thead>
          <tbody>${rows}</tbody>
        </table></div>
        <p class="field-help mt-2">「录制 + 检测」会录像并跑运动/目标识别；「只看实时」只在实时页出画面，不占盘、不推理。</p>`,
      footer: `<button class="btn" type="button" data-cancel>取消</button><button class="btn primary" type="button" data-add>添加所选</button>`,
    });
    m.foot.querySelector("[data-cancel]").onclick = () => m.close();
    m.foot.querySelector("[data-add]").onclick = async () => {
      const items = [];
      m.body.querySelectorAll("[data-pick-did]").forEach((cb) => {
        if (!cb.checked) return;
        const row = cb.closest("tr");
        const sel = row ? row.querySelector("select") : null;
        const dev = devices.find((d) => d.did === cb.dataset.pickDid) || {};
        items.push({
          did: cb.dataset.pickDid,
          name: dev.name || "",
          model: dev.model || "",
          mode: sel ? sel.value : "record",
        });
      });
      if (!items.length) {
        toast("先勾选要添加的摄像头", "warn");
        return;
      }
      const btn = m.foot.querySelector("[data-add]");
      btn.disabled = true;
      try {
        const r = await api("/api/cameras/import", { method: "POST", body: { items } });
        const skipped = (r.skipped || []).length;
        toast(`已添加 ${r.count} 台${skipped ? `，${skipped} 台已在列表里` : ""}`, "ok");
        m.close();
        await loadCameras();
        await load();
      } catch (e) {
        toast(e.message, "err");
      } finally {
        btn.disabled = false;
      }
    };
  }

  function formHTML(c, editing) {
    const v = c || {};
    const isRTSP = v.source === "rtsp";
    return `<div class="form">
      ${!editing ? `<div class="cam-import-banner">
        <span class="dim fs-12">已登录小米账号？可直接拉取设备列表一键导入。</span>
        <button class="btn sm subtle" type="button" id="fMiImport">${icon("search")}从米家账号导入</button>
      </div>` : ""}
      <label class="field"><span>名称</span><input id="fName" value="${esc(v.name || "")}" placeholder="例如 门口"></label>
      <label class="field"><span>接入方式</span><select id="fSource" ${editing ? "disabled" : ""}>
        <option value="auto"${isRTSP ? "" : " selected"}>米家（MIoT）</option>
        <option value="rtsp"${isRTSP ? " selected" : ""}>RTSP / ONVIF 地址</option>
      </select></label>
      <div id="fMi" class="form ${isRTSP ? "hide" : ""}">
        <label class="field"><span>设备 DID</span><input id="fDid" value="${esc(v.did || "")}" placeholder="米家设备 did" ${editing ? "disabled" : ""}></label>
        <label class="field"><span>型号</span><input id="fModel" value="${esc(v.model || "")}" placeholder="例如 isa.camera.hlmax" ${editing ? "disabled" : ""}></label>
        <label class="field"><span>通道数</span><input id="fChannels" type="number" min="1" max="4" value="${v.channels || 1}"></label>
      </div>
      <label id="fUrlWrap" class="field ${isRTSP ? "" : "hide"}"><span>RTSP 地址</span><input id="fUrl" value="${esc(v.host || "")}" placeholder="rtsp://用户名:口令@192.168.1.10:554/stream1"></label>
      <label class="field"><span>码流档位</span><select id="fQuality">${QUALITY.map((q) => `<option value="${q.v}" ${q.v === (v.quality || 3) ? "selected" : ""}>${q.t}</option>`).join("")}</select></label>
      <label id="fTransportWrap" class="field ${isRTSP ? "hide" : ""}"><span>连接方式</span><select id="fTransport">
        <option value="auto"${v.transport === "lan" || v.transport === "wan" ? "" : " selected"}>自动（先局域网，连不上再走小米云）</option>
        <option value="lan"${v.transport === "lan" ? " selected" : ""}>只走局域网</option>
        <option value="wan"${v.transport === "wan" ? " selected" : ""}>只走外网（异地相机）</option>
      </select></label>
      <div id="fLowBandWrap" class="field ${isRTSP ? "hide" : ""}">
        <label class="chk"><input id="fLowBand" type="checkbox" ${v.low_bandwidth ? "checked" : ""}><span>启用省流档（480p）</span></label>
        <span class="field-help">窄带链路用：向相机要它的小码流，画面先到、不再糊。没有局域网地址的相机自动走这一档，不用勾。</span>
      </div>
      <div id="fOnvif" class="form ${isRTSP ? "" : "hide"}">
        <div class="form-grid">
          <label class="field c6"><span>ONVIF 用户名</span><input id="fOnvifUser" placeholder="admin" autocomplete="username"></label>
          <label class="field c6"><span>ONVIF 口令</span><input id="fOnvifPass" type="password" autocomplete="new-password" placeholder="设备口令"></label>
        </div>
        <div><button class="btn sm" id="fOnvifScan" type="button">${icon("search")}搜索局域网 ONVIF 设备</button></div>
        <div id="fOnvifList" class="msg fs-12">搜到设备后点一下，会用上面的用户名口令去取它的 RTSP 地址。</div>
      </div>
    </div>
    <div class="msg fs-12 mt-2" id="fHint">双摄机型（CW500 等）填 2 个通道：一条上游会话、两路画面，不额外占用设备连接。</div>`;
  }

  function syncFormMode(body) {
    const rtsp = body.querySelector("#fSource").value === "rtsp";
    body.querySelector("#fMi").classList.toggle("hide", rtsp);
    body.querySelector("#fUrlWrap").classList.toggle("hide", !rtsp);
    const tr = body.querySelector("#fTransportWrap");
    if (tr) tr.classList.toggle("hide", rtsp);
    const lb = body.querySelector("#fLowBandWrap");
    if (lb) lb.classList.toggle("hide", rtsp);
    const onvif = body.querySelector("#fOnvif");
    if (onvif) onvif.classList.toggle("hide", !rtsp);
    const hint = body.querySelector("#fHint");
    if (hint) {
      hint.textContent = rtsp
        ? "任何支持 RTSP 的摄像头都行（海康、大华、TP-Link、ONVIF 设备、Frigate 转发都可以）。地址里带用户名口令时会被保存到本机数据库；添加前会先探测一次，连不上就直接报错。"
        : "双摄机型（CW500 等）填 2 个通道：一条上游会话、两路画面，不额外占用设备连接。";
    }
    return rtsp;
  }

  function bindONVIFScan(body) {
    const btn = body.querySelector("#fOnvifScan");
    const list = body.querySelector("#fOnvifList");
    if (!btn || !list) return;
    btn.onclick = async () => {
      btn.disabled = true;
      list.textContent = "正在搜索…（最多 3 秒）";
      try {
        const d = await api("/api/onvif/discover?timeout=3");
        const devs = d.devices || [];
        if (!devs.length) {
          list.textContent = "没有搜到设备。确认相机和 NAS 在同一网段，并且相机里已经打开 ONVIF。";
          return;
        }
        list.innerHTML = `<div class="chips">${devs
          .map((v, i) => `<button class="btn sm" type="button" data-onvif="${i}">${esc(v.name || v.xaddr)}</button>`)
          .join("")}</div>`;
        list.querySelectorAll("[data-onvif]").forEach((b) => {
          b.onclick = async () => {
            const dev = devs[Number(b.dataset.onvif)];
            const user = body.querySelector("#fOnvifUser").value.trim();
            const pw = body.querySelector("#fOnvifPass").value;
            b.disabled = true;
            try {
              const r = await api("/api/onvif/stream", {
                method: "POST",
                body: { xaddr: dev.xaddr, username: user, ["p" + "ass"]: pw },
              });
              body.querySelector("#fUrl").value = r.uri;
              toast("已填入这个设备的 RTSP 地址", "ok");
            } catch (e) {
              toast(e.message, "err");
            } finally {
              b.disabled = false;
            }
          };
        });
      } catch (e) {
        list.textContent = e.message;
      } finally {
        btn.disabled = false;
      }
    };
  }

  function readForm(body) {
    return {
      name: body.querySelector("#fName").value.trim(),
      did: body.querySelector("#fDid").value.trim(),
      model: body.querySelector("#fModel").value.trim(),
      channels: Number(body.querySelector("#fChannels").value) || 1,
      quality: Number(body.querySelector("#fQuality").value),
      source: body.querySelector("#fSource").value,
      transport: (body.querySelector("#fTransport") || {}).value || "auto",
      low_bandwidth: !!(body.querySelector("#fLowBand") || {}).checked,
      host: body.querySelector("#fUrl").value.trim(),
    };
  }

  function editCamera(c) {
    if (!c) return;
    const m = modal({
      title: "编辑相机",
      html: formHTML(c, true),
      footer: `<button class="btn" type="button" data-cancel>取消</button><button class="btn primary" type="button" data-save>保存</button>`,
    });
    m.foot.querySelector("[data-cancel]").onclick = m.close;
    m.foot.querySelector("[data-save]").onclick = async () => {
      const f = readForm(m.body);
      if (!f.name) { toast("名称不能为空", "warn"); return; }
      const body = c.source === "rtsp"
        ? { name: f.name, host: f.host, quality: f.quality }
        : { name: f.name, channels: f.channels, quality: f.quality, transport: f.transport, low_bandwidth: f.low_bandwidth };
      try {
        await api("/api/cameras/" + c.id, { method: "PATCH", body });
        m.close();
        toast("已保存", "ok");
        await loadCameras();
        await load();
      } catch (e) { toast(e.message, "err"); }
    };
  }

  function openAddDialog() {
    const m = modal({
      title: "添加摄像头",
      html: formHTML(null, false),
      footer: `<button class="btn" type="button" data-cancel>取消</button><button class="btn primary" type="button" data-save>添加</button>`,
    });
    m.foot.querySelector("[data-cancel]").onclick = m.close;
    const imp = m.body.querySelector("#fMiImport");
    if (imp) imp.onclick = () => { m.close(); openPicker(); };
    m.body.querySelector("#fSource").onchange = () => syncFormMode(m.body);
    syncFormMode(m.body);
    bindONVIFScan(m.body);
    m.foot.querySelector("[data-save]").onclick = async () => {
      const f = readForm(m.body);
      const rtsp = f.source === "rtsp";
      if (!f.name) { toast("名称不能为空", "warn"); return; }
      if (!rtsp && !f.did) { toast("名称与 DID 必填", "warn"); return; }
      if (rtsp && !/^rtsps?:\/\//i.test(f.host)) { toast("RTSP 地址要以 rtsp:// 开头", "warn"); return; }
      const body = rtsp
        ? { name: f.name, source: "rtsp", host: f.host, quality: f.quality }
        : { name: f.name, did: f.did, model: f.model, channels: f.channels, quality: f.quality, transport: f.transport, low_bandwidth: f.low_bandwidth };
      try {
        const d = await api("/api/cameras", { method: "POST", body });
        m.close();
        if (d && d.stream) {
          const s = d.stream;
          toast(`已添加 · ${s.codec} ${s.width}×${s.height}${s.fps ? " @" + Math.round(s.fps) + "fps" : ""}`, "ok");
        } else {
          toast("已添加，正在建立会话", "ok");
        }
        await loadCameras();
        await load();
      } catch (e) { toast(e.message, "err"); }
    };
  }

  root.querySelector("#camAdd").onclick = () => openAddDialog();
  root.querySelector("#camReload").onclick = async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      await api("/api/cameras/reload", { method: "POST" });
      toast("相机配置已重载", "ok");
      await load();
    } catch (err) {
      toast(err.message, "err");
    } finally {
      btn.disabled = false;
    }
  };

  await load();

  // Refresh live counters, recorder state, and health every 5s in place so open
  // details, selects, and the slide-over drawer stay stable.
  let pollGen = 0;
  const timer = setInterval(async () => {
    if (document.hidden || destroyed) return;
    const gen = ++pollGen;
    try {
      const [d, h] = await Promise.all([
        api("/api/cameras"),
        api("/api/cameras/health").catch(() => null),
      ]);
      if (gen !== pollGen || destroyed) return;
      S.cams = d.cameras || [];
      liveMap = new Map((d.live || []).map((l) => [l.id, l]));
      recModes = d.record_modes || recModes;
      recorders = new Map((d.recorders || []).map((r) => [r.lens, r]));
      aiInfo = d.ai || aiInfo;
      defaultRecMode = d.default_record_mode || defaultRecMode;
      policies = d.record_policies || policies;
      qualityStates = d.record_quality || qualityStates;
      if (h) {
        health = healthById(h);
        healthStorage = !h || !h.report || !h.report.storage || h.report.storage.ok !== false;
        healthLoaded = true;
      } else {
        healthLoaded = false;
      }

      for (const c of S.cams) {
        const card = listEl.querySelector(`[data-cam="${cssEsc(c.id)}"]`);
        if (!card) continue;
        const st = liveMap.get(c.id);
        const lenses = c.lenses || [];
        const firstLens = lenses.find((l) => l.enabled && l.detect) || lenses.find((l) => l.enabled) || lenses[0] || null;
        const ms = mediaState(firstLens ? firstLens.id : "", st, { now: Date.now() });
        const badge = card.querySelector("[data-cam-state]");
        if (badge) {
          const stateTone = ms.key === MEDIA_STATE.LIVE ? "ok" : ms.key === MEDIA_STATE.UNAVAILABLE ? (ms.tone === "warn" ? "warn" : "err") : "";
          badge.className = "badge " + stateTone + " dot";
          badge.textContent = ms.text;
          badge.title = ms.detail || "";
        }
        const metaEl = card.querySelector(".cam-meta");
        if (metaEl) metaEl.textContent = camMetaText(c);
        const diagEl = card.querySelector(`[data-cam-session="${cssEsc(c.id)}"]`);
        if (diagEl) diagEl.innerHTML = sessionDiagText(st);

        for (const l of lenses) {
          const hh = lensHealth(l);
          const lb = card.querySelector(`[data-lens-badge="${cssEsc(l.id)}"]`);
          if (lb) {
            lb.className = `badge${hh.tone ? " " + hh.tone : ""} dot`;
            lb.textContent = hh.text;
            lb.title = hh.detail || "";
          }
          const sp = card.querySelector(`[data-lens-spec="${cssEsc(l.id)}"]`);
          if (sp) sp.innerHTML = lensRowMetaHTML(l);
        }
      }

      if (activeDrawer && activeDrawerLensId) {
        const found = findCamLens(activeDrawerLensId);
        if (found) {
          const stateEl = activeDrawer.body.querySelector("[data-drawer-state]");
          if (stateEl) stateEl.innerHTML = lensStateHTML(found.lens);
          const qualEl = activeDrawer.body.querySelector("[data-drawer-quality]");
          if (qualEl) {
            const qHTML = qualityLineHTML(found.lens);
            if (qHTML) {
              qualEl.outerHTML = qHTML;
              const qb = activeDrawer.body.querySelector("[data-lens-quality-edit]");
              if (qb) qb.onclick = () => openQualityInfo(found.lens);
            }
          }
          const polEl = activeDrawer.body.querySelector("[data-drawer-policy]");
          if (polEl) {
            const pHTML = policyLineHTML(found.lens);
            if (pHTML) {
              polEl.outerHTML = pHTML;
              const pb = activeDrawer.body.querySelector("[data-lens-policy-edit]");
              if (pb) pb.onclick = () => openPolicyEditor(found.lens);
            }
          }
        }
      }

      if (Date.now() - gapFetchAt > 60000) loadRecentGaps();
    } catch {
      healthLoaded = false;
    }
  }, 5000);

  return () => {
    destroyed = true;
    clearInterval(timer);
    if (activeDrawer) activeDrawer.close();
  };
}

function cssEsc(s) {
  return String(s).replace(/["\\]/g, "\\$&");
}
