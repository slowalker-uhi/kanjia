// views/overview.js — camera & recording health home.
//
// The summary band, the alert summary and the lens rows all come from ONE
// /api/cameras/health snapshot. Before this the band counted live sessions
// while the table judged each lens a different way, and an AI-target
// pre-buffer could read as no picture (KJ-UI-R33-006). Every state decision
// lives in lensstate.js; this page only renders them, and the single click
// handler on the root keeps the filters working across refreshes.

import { api, mediaURL } from "../api.js";
import { S, lensList, lensName } from "../store.js";
import { esc, fmtB, fmtHM, fmtAgo, labelOf, colorOf } from "../util.js";
import { empty, icon } from "../ui.js";
import { navigate } from "../router.js";
import {
  overviewState, overviewCounts, overviewAction, overviewIssues,
  OVERVIEW_KEYS, OVERVIEW_LABEL, clockText,
} from "../lensstate.js";

const REFRESH_MS = 10000;
const BAND_TONE = { picture: "ok", stalled: "err", recovering: "warn", recovery_failed: "err", offline: "err", unknown: "", idle: "" };

export async function render(root) {
  root.innerHTML = `<div class="stats">${[1, 2, 3, 4, 5, 6].map(() => `<div class="stat"><div class="skeleton" style="width:60%"></div><div class="skeleton" style="height:26px;margin-top:8px"></div></div>`).join("")}</div>`;

  let info, stats, events24, tok, ai, store, cfg, media, openAlerts;
  try {
    [info, stats, events24, tok, ai, store, cfg, media, openAlerts] = await Promise.all([
      api("/api/system/info"),
      api("/api/recordings/stats").catch(() => null),
      api(`/api/events?from=${Date.now() - 86400e3}&limit=300`).catch(() => ({ events: [] })),
      api("/api/system/xiaomi").catch(() => null),
      api("/api/ai/status").catch(() => null),
      api("/api/storage").catch(() => null),
      api("/api/settings").catch(() => null),
      // "Online" and "recording" are different questions: /api/system/info
      // only knows about sessions, and a camera with a session writes nothing.
      api("/api/cameras/health").catch(() => null),
      api("/api/alerts?open=1&limit=20").catch(() => null),
    ]);
  } catch (e) {
    root.innerHTML = `<div class="empty">${icon("alert")}<b>加载失败</b><span>${esc(e.message)}</span></div>`;
    return;
  }
  if (cfg) S.cfg = cfg;            // the storage card reads retain_days / water_percent

  const counts = info.counts || {};
  const evs = events24.events || [];
  // The list request is capped at 300 rows, so it cannot answer "how many
  // people today": totals come from the server's COUNT, which honours the
  // same filters; a failed count shows 未知 instead of a wrong zero.
  const evTotal = Number(events24.total != null ? events24.total : evs.length);
  const since24 = Date.now() - 86400e3;
  let person24 = null;
  const lens24 = new Map();
  try {
    const [p, ...perLens] = await Promise.all([
      api(`/api/events?from=${since24}&type=person&limit=1`).catch(() => null),
      ...lensList().map(({ id }) =>
        api(`/api/events?from=${since24}&lens=${encodeURIComponent(id)}&limit=1`).catch(() => null)),
    ]);
    person24 = p ? Number(p.total) || 0 : null;
    lensList().forEach(({ id }, i) => {
      const r = perLens[i];
      lens24.set(id, r ? Number(r.total) || 0 : null);
    });
  } catch (e) {
    person24 = null;
  }

  // daily growth → days left, based on the oldest segment we still keep.
  const now = Date.now();
  const days = stats && stats.oldest_ms ? Math.max(1, (now - stats.oldest_ms) / 86400e3) : 0;
  const perDay = (store && store.bytes_per_day) || (stats && days ? stats.bytes / days : 0);
  const free = (info.recordings || {}).free_bytes || 0;
  const total = (info.recordings || {}).total_bytes || 0;
  const daysLeft = (store && store.days_left) || (perDay > 0 ? free / perDay : 0);
  const usedPct = total ? (100 * (total - free)) / total : 0;
  const recPath = (store && store.recordings && store.recordings.path) || (info.recordings || {}).path || "";
  const water = S.cfg ? S.cfg.water_percent : 85;
  const minFree = (S.cfg ? S.cfg.min_free_gb : 20) * 1e9;

  const tokenOk = tok && tok.has_refresh;
  const tokenLeft = tok && tok.remaining_sec ? Math.round(tok.remaining_sec / 3600) : 0;
  const aiReady = ai && ai.enabled && ai.ready !== false;
  const motionOn = !!(info.motion_enabled ?? (S.cfg && S.cfg.motion_enabled));

  // The health report is the only source of per-lens picture state. `report`
  // carries the camera-level online / running / stalled flags and one row
  // per lens with the last frame timestamp (ms).
  let healthBody = media;
  let alertsBody = openAlerts;
  let filter = "";
  let disposed = false;
  let lastSig = "";

  const camName = (id) => {
    const c = (S.cams || []).find((x) => x.id === id);
    return c ? c.name : id;
  };
  const snapshot = () => {
    const rep = (healthBody && healthBody.report) || null;
    const loaded = !!rep;
    const atMS = rep ? Number(rep.at_ms || 0) : 0;
    const nowMS = Date.now();
    const cams = new Map(((rep && rep.cameras) || []).map((c) => [c.id, c]));
    const lensHealth = new Map();
    for (const c of (rep && rep.cameras) || []) {
      for (const l of c.lenses || []) if (l && l.lens) lensHealth.set(l.lens, l);
    }
    const entries = lensList().map(({ id, cam, lens, name }) => {
      const camRow = cams.get(cam.id) || null;
      const h = lensHealth.get(id) || null;
      const st = overviewState(lens, camRow, h, { loaded, now: nowMS, atMS });
      const today = lens24.has(id) ? lens24.get(id) : null;
      return { id, camID: cam.id, name, camName: camName(cam.id), channel: lens.channel, today, st };
    });
    return { rep, loaded, atMS, entries };
  };

  const initialSnap = snapshot();
  const initialCounts = overviewCounts(initialSnap.entries.map((e) => e.st));

  // 六张卡片压成三张：相机、事件、存储（占用/剩余/可存天数合并在一张里）。
  const storeBytes = store ? store.bytes : (stats ? stats.bytes : 0);
  const statCards = [
    { icon: "cameras", k: "相机 / 镜头", v: `${counts.cameras || 0} / ${counts.lenses || 0}`, s: `${initialCounts.picture} 路有画面 · ${initialCounts.idle} 路等待目标`, to: "/cameras" },
    { icon: "events", k: "近 24 小时事件", v: `${evTotal}`, s: person24 == null ? "其中人 未知" : `其中人 ${person24} 次`, to: "/events" },
    { icon: "disk", k: "录像存储", v: fmtB(storeBytes), s: `剩余 ${fmtB(free)} · ${daysLeft ? `约 ${Math.floor(daysLeft)} 天` : "按保留策略"}`, to: "/playback" },
  ];

  // /api/system/info reports version as a build object, not a string.
  const verRaw = info.version;
  const verText = verRaw && typeof verRaw === "object"
    ? [verRaw.version || verRaw.tag || "", verRaw.commit || ""].filter(Boolean).join(" · ") || "dev"
    : String(verRaw || "dev");
  const upSec = info.uptime_sec || 0;
  const upText = upSec >= 86400
    ? `${Math.floor(upSec / 86400)} 天 ${Math.floor((upSec % 86400) / 3600)} 小时`
    : `${Math.floor(upSec / 3600)} 小时 ${Math.floor((upSec % 3600) / 60)} 分`;
  // 计划内重启以前只有一个跳动的重启计数，看起来和崩溃一样。进程退出前会
  // 写下原因：是计划内就说明原因与停机时长，没有记录就不猜。（KJ-R20-001）
  const RESTART_REASON = { "scheduled refresh": "令牌刷新", "backup restore": "恢复备份" };
  const lr = info.last_restart;
  const restartText = lr && lr.planned
    ? `上次重启：计划内（${RESTART_REASON[lr.reason] || lr.reason}），停机约 ${Math.max(0, Math.round(lr.gap_s || 0))} 秒`
    : "";

  const health = [
    { k: "小米凭据", ok: tokenOk, text: tokenOk ? `自动续期 · 剩 ${tokenLeft}h` : (tok && tok.has_token ? `无 refresh，剩 ${tokenLeft}h` : "未配置") },
    { k: "AI 检测", ok: aiReady, text: aiReady ? `${ai.runtime || "ONNX"} · ${ai.fps}fps · ${ai.classes ? ai.classes.length : 0} 类` : (ai && (ai.error || "未启用")) || "未启用" },
    { k: "运动检测", ok: motionOn, text: motionOn ? "运行中" : "已关闭" },
    { k: "RTSP", ok: !!info.rtsp_addr, text: info.rtsp_addr || "未监听" },
    { k: "磁盘水位", ok: usedPct < water, text: `已用 ${usedPct.toFixed(1)}% / 阈值 ${water}%` },
  ];

  root.innerHTML = `
    <div class="page-head">
      <div><h2>概览</h2><p class="sub">相机与录像健康：先看谁有画面、谁停滞或离线、谁在等待目标。</p></div>
      <div class="page-actions">
        <a class="btn subtle sm" href="#/events">${icon("events")}全部事件</a>
        <a class="btn sm" href="#/live">${icon("live")}看实时</a>
      </div>
    </div>
    <div id="ovAlerts" class="ov-alerts"></div>

    <div class="section-title">${icon("cameras")}相机健康 <span class="sub" id="ovBandMeta">同一份健康快照</span></div>
    <div class="ov-band" id="ovBand" role="group" aria-label="镜头状态汇总"></div>
    <div class="card flush lens-health">
      <div class="ov-lens-list" id="ovLens"></div>
    </div>

    <div class="stats">
      ${statCards.map((c) => `<div class="stat clickable"${c.to ? ` data-go="${esc(c.to)}"` : ""}><div class="k">${icon(c.icon)}${esc(c.k)}</div>
        <div class="v" title="${esc(c.v)}">${c.v}</div><div class="s"${c.k === "相机 / 镜头" ? ` id="ovStatSub"` : ""}>${esc(c.s)}</div></div>`).join("")}
    </div>

    <div class="section-title">${icon("clock")}最近事件 <span class="sub">点击查看详情</span></div>
    <div class="ev-grid" id="ovRecent">
      ${evs.slice(0, 8).map((e) => `<div class="ev-card" data-ev="${e.id}" style="--type-color:${colorOf(e.type)}">
        <div class="ev-shot"><img loading="lazy" decoding="async" src="${mediaURL(`/api/events/${e.id}/thumb?w=480`)}" srcset="${mediaURL(`/api/events/${e.id}/thumb?w=480`)} 480w, ${mediaURL(`/api/events/${e.id}/thumb`)} 960w" sizes="(max-width: 720px) 45vw, 232px" alt="" onerror="this.parentNode.classList.add('missing')"><span class="ev-shot-ph">无快照</span></div>
        <div class="meta"><span><b>${esc(labelOf(e.type))}</b> · ${esc(lensName(e.lens_id))}</span><span>${fmtHM(e.start_ms)}</span></div>
      </div>`).join("") || empty("最近 24 小时没有事件")}
    </div>

    <div class="grid-2">
      <div class="card">
        <div class="card-head"><h3>${icon("events")}近 24 小时活动</h3><span class="sub">按事件类型堆叠</span></div>
        <canvas id="ovChart" role="img" aria-label="近 24 小时事件柱状图" height="168" style="width:100%;height:168px"></canvas>
        <div class="tl-legend">
          ${["person", "vehicle", "pet", "motion"].map((t) => `<span><i style="background:${colorOf(t)}"></i>${labelOf(t)}</span>`).join("")}
          <span class="grow"></span><span>每小时一列，悬停看明细</span>
        </div>
      </div>
      <div class="card">
        <div class="card-head"><h3>${icon("disk")}存储</h3><span class="sub"><a href="#/settings?sec=rec">调整</a></span></div>
        <div class="kv">
          <dt>录像目录</dt><dd><small class="mono">${esc(recPath || "-")}</small></dd>
          <dt>总容量</dt><dd class="num">${fmtB(total)}</dd>
          <dt>已用</dt><dd class="num">${fmtB(total - free)} <span class="dim">(${usedPct.toFixed(1)}%)</span></dd>
          <dt>保留策略</dt><dd class="num">${S.cfg ? S.cfg.retain_days : "-"} 天${S.cfg && S.cfg.retain_days === 0 ? "（永久）" : ""}</dd>
          <dt>最旧录像</dt><dd>${store && store.oldest_ms ? fmtAgo(store.oldest_ms) : "-"}</dd>
        </div>
        <div>${meterHTML(usedPct, water)}</div>
        ${store && store.lenses && store.lenses.length ? `<div class="table-wrap"><table class="tbl tight">
          <thead><tr><th>镜头</th><th class="num">占用</th><th class="num">段</th><th class="num">最旧</th></tr></thead><tbody>
          ${store.lenses.map((l) => `<tr><td>${esc(lensName(l.lens))}</td><td class="num">${fmtB(l.bytes)}</td><td class="num">${l.count}</td><td class="num">${l.oldest_ms ? fmtAgo(l.oldest_ms) : "-"}</td></tr>`).join("")}
        </tbody></table></div>` : ""}
      </div>
    </div>

    <details class="ov-tech">
      <summary class="section-title">${icon("check")}系统状态 <span class="sub">技术细节，排障时才需要看</span></summary>
      <div class="card">
        <div class="grid-3">
          ${health.map((h) => `<div class="hstat"><span class="k">${esc(h.k)}</span>
            <span class="pill ${h.ok ? "ok" : "warn"}">${h.ok ? "正常" : "注意"}</span>
            <span class="v">${esc(h.text)}</span></div>`).join("")}
          <div class="hstat"><span class="k">版本</span>
            <span class="pill ok">${esc(verText)}</span>
            <span class="v">已运行 ${esc(upText)}</span>
            ${restartText ? `<span class="v dim">${esc(restartText)}</span>` : ""}</div>
        </div>
      </div>
    </details>`;

  const bandEl = root.querySelector("#ovBand");
  const lensEl = root.querySelector("#ovLens");
  const alertsEl = root.querySelector("#ovAlerts");
  const metaEl = root.querySelector("#ovBandMeta");
  const subEl = root.querySelector("#ovStatSub");

  const paint = (force) => {
    if (disposed) return;
    const snap = snapshot();
    const stCounts = overviewCounts(snap.entries.map((e) => e.st));
    const issueEntries = snap.entries.map((e) => ({ id: e.id, camID: e.camID, key: e.st.key, detail: e.st.detail }));
    const openList = (alertsBody && alertsBody.alerts) || [];
    const issues = overviewIssues(issueEntries, openList, { lensName, camName });
    const sig = JSON.stringify([
      filter, snap.loaded, snap.atMS, stCounts,
      snap.entries.map((e) => [e.id, e.st.key, e.st.text, e.st.detail, e.today]),
      issues.map((it) => [it.key, it.kind, it.tone, it.text]),
    ]);
    if (!force && sig === lastSig) return;
    lastSig = sig;

    // 1) the five-state band: real counts from this snapshot, buttons only
    // filter the lens list below (no route change, no new navigation).
    bandEl.innerHTML = OVERVIEW_KEYS.map((k) => {
      const n = stCounts[k] || 0;
      const on = filter === k;
      const tone = BAND_TONE[k] || "";
      return `<button type="button" class="ov-band-item ${tone}${on ? " on" : ""}" data-band="${esc(k)}" aria-pressed="${on}">
        <b>${n}</b><span>${esc(OVERVIEW_LABEL[k])}</span></button>`;
    }).join("");
    metaEl.textContent = snap.loaded
      ? `同一份健康快照 · 采样 ${clockText(snap.atMS)}`
      : "没有取得健康报告";

    // 2) one row per lens: one main state, one main action.
    const shown = filter ? snap.entries.filter((e) => e.st.key === filter) : snap.entries;
    lensEl.innerHTML = shown.length
      ? shown.map((e) => {
          const act = overviewAction(e.st.key, e.id);
          const pill = e.st.tone === "ok" ? "ok live" : e.st.tone === "err" ? "err" : e.st.tone === "warn" ? "warn" : "";
          return `<div class="ov-lens" data-state="${esc(e.st.key)}">
            <div class="ov-lens-name">
              <b>${esc(e.name)}</b>
              <span class="dim">${esc(e.camName)} · 通道 ${esc(String(e.channel ?? "-"))} · 近24h ${e.today == null ? "—" : `${e.today} 条`}</span>
            </div>
            <div class="ov-lens-state">
              <span class="pill ${pill}">${esc(e.st.text)}</span>
              <span class="ov-lens-detail">${esc(e.st.detail)}</span>
            </div>
            <div class="ov-lens-act">
              <button type="button" class="btn sm${e.st.key === "picture" ? "" : " subtle"}" data-lens-act="${esc(e.st.key)}" data-lid="${esc(e.id)}">${esc(act.label)}</button>
            </div>
          </div>`;
        }).join("")
      : empty(filter ? "这个状态下当前没有镜头" : "还没有相机");

    // 3) ONE alert summary: health-derived problems and open alerts merged by
    // object. Closed alerts live on the alerts page only; a healthy lens or an
    // AI target waiting for a subject produces no banner here.
    const banners = [];
    const hasDiskIssue = issues.some((it) => it.kind === "disk");
    for (const it of issues) {
      const qs = new URLSearchParams(it.query || {}).toString();
      const href = `#${it.path}${qs ? "?" + qs : ""}`;
      banners.push(`<a class="banner ${it.tone === "err" ? "err" : "warn"}" href="${esc(href)}">${icon(it.tone === "err" ? "alert" : "warn")}<span>${esc(it.text)} · 查看</span></a>`);
    }
    if (!hasDiskIssue) {
      if (free && free < minFree) {
        banners.push(`<a class="banner err" href="#/settings?sec=rec">${icon("alert")}<span>磁盘只剩 ${fmtB(free)}，低于保留的下限 ${fmtB(minFree)}；超出保留期的录像会被自动清理，请检查保留天数或扩容。</span></a>`);
      } else if (usedPct >= water) {
        banners.push(`<a class="banner warn" href="#/settings?sec=rec">${icon("warn")}<span>磁盘已用 ${usedPct.toFixed(1)}%，到了水位 ${water}%，正在按最旧优先删除录像。</span></a>`);
      }
    }
    if (snap.rep && snap.rep.storage && snap.rep.storage.ok === false && !hasDiskIssue) {
      banners.push(`<a class="banner err" href="#/settings?sec=rec">${icon("alert")}<span>录像存储不可用：${esc(snap.rep.storage.why || "写入路径不可读")}。</span></a>`);
    }
    if (ai && ai.enabled && ai.ready === false) {
      banners.push(`<a class="banner warn" href="#/settings?sec=ai">${icon("warn")}<span>AI 检测开着但没跑起来：${esc(ai.error || "运行库或模型缺失")}。</span></a>`);
    }
    if (tok && tok.has_token && !tokenOk && tokenLeft < 48) {
      banners.push(`<a class="banner warn" href="#/settings?sec=acct">${icon("warn")}<span>小米凭据将在 ${tokenLeft} 小时内失效且没有 refresh token，过期后无法新开取流。</span></a>`);
    }
    alertsEl.innerHTML = banners.join("");
    if (subEl) subEl.textContent = `${stCounts.picture} 路有画面 · ${stCounts.idle} 路等待目标`;
  };

  // One click handler on the root: the band and rows are re-rendered every
  // poll, so per-element listeners would be lost (and duplicated).
  const onClick = (ev) => {
    const t = ev.target;
    if (!t || !t.closest) return;
    const band = t.closest(".ov-band-item");
    if (band && root.contains(band)) {
      const k = band.dataset.band || "";
      filter = filter === k ? "" : k;
      paint(true);
      return;
    }
    const act = t.closest("[data-lens-act]");
    if (act && root.contains(act)) {
      const a = overviewAction(act.dataset.lensAct, act.dataset.lid);
      navigate(a.path, a.query || {});
    }
  };
  root.addEventListener("click", onClick);
  root.querySelectorAll("[data-go]").forEach((n) => n.addEventListener("click", () => {
    const [path, qs] = n.dataset.go.split("?");
    const q = Object.fromEntries(new URLSearchParams(qs || ""));
    navigate(path, q);
  }));
  root.querySelectorAll("[data-ev]").forEach((n) => n.addEventListener("click", () => navigate("/events", { id: n.dataset.ev })));

  paint(true);

  // Refresh the health snapshot and open alerts every 10 s; the lens configs
  // come from S.cams (loaded at boot). A failed poll clears the health body so
  // the page says 状态未知 instead of showing a stale green.
  let busy = false;
  const timer = setInterval(async () => {
    if (disposed || busy) return;
    busy = true;
    try {
      const [m, a] = await Promise.all([
        api("/api/cameras/health").catch(() => null),
        api("/api/alerts?open=1&limit=20").catch(() => null),
      ]);
      if (disposed) return;
      healthBody = (m && m.report) ? m : null;
      if (a && Array.isArray(a.alerts)) alertsBody = a;
      paint(false);
    } finally {
      busy = false;
    }
  }, REFRESH_MS);

  const disposeChart = drawChart(document.getElementById("ovChart"), evs);

  return () => {
    disposed = true;
    clearInterval(timer);
    root.removeEventListener("click", onClick);
    if (typeof disposeChart === "function") disposeChart();
  };
}

function meterHTML(usedPct, water) {
  return `<div class="meter ${usedPct >= water ? "err" : usedPct >= water * 0.9 ? "warn" : ""}"><div style="width:${Math.min(100, usedPct).toFixed(1)}%"></div></div>`;
}

// Stacked bars per hour with a light grid and a hover readout. Canvas rather
// than DOM: 24 bars × up to 5 types would be 120 nodes repainted every visit.
function drawChart(canvas, events) {
  if (!canvas) return null;
  const css = getComputedStyle(document.documentElement);
  const colLine = css.getPropertyValue("--line").trim() || "#232c39";
  const colFaint = css.getPropertyValue("--faint").trim() || "#7d8b9c";
  const colSurface = css.getPropertyValue("--surface-3").trim() || "#1d2531";
  const colText = css.getPropertyValue("--text").trim() || "#e7edf5";

  const now = Date.now();
  const buckets = 24;
  const start = now - buckets * 3600e3;
  const rows = Array.from({ length: buckets }, () => ({}));
  for (const e of events) {
    const i = Math.floor((e.start_ms - start) / 3600e3);
    if (i < 0 || i >= buckets) continue;
    rows[i][e.type] = (rows[i][e.type] || 0) + 1;
  }
  const totals = rows.map((r) => Object.values(r).reduce((a, b) => a + b, 0));
  const max = Math.max(1, ...totals);

  let hover = -1;
  let geo = { w: 0, h: 0, padT: 10, padB: 20, bw: 0 };

  const paint = () => {
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const w = canvas.clientWidth || 600, h = canvas.clientHeight || 168;
    if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
    }
    const c = canvas.getContext("2d");
    c.setTransform(dpr, 0, 0, dpr, 0, 0);
    c.clearRect(0, 0, w, h);

    const padT = 10, padB = 20;
    const plotH = h - padT - padB;
    const bw = w / buckets;
    geo = { w, h, padT, padB, bw };

    // horizontal grid + right-aligned counts
    c.font = "10px " + (css.getPropertyValue("--font-sans").trim() || "sans-serif");
    c.textBaseline = "middle";
    for (const f of [0, 0.5, 1]) {
      const y = padT + plotH * (1 - f);
      c.strokeStyle = colLine;
      c.globalAlpha = f === 0 ? 1 : 0.55;
      c.beginPath(); c.moveTo(0, y + 0.5); c.lineTo(w, y + 0.5); c.stroke();
      c.globalAlpha = 1;
      if (f > 0) {
        c.fillStyle = colFaint;
        c.textAlign = "left";
        c.fillText(String(Math.round(max * f)), 2, y - 6);
      }
    }

    // bars
    for (let i = 0; i < buckets; i++) {
      let y = padT + plotH;
      for (const t of Object.keys(rows[i])) {
        const v = rows[i][t];
        const bh = (v / max) * plotH;
        c.fillStyle = colorOf(t);
        c.globalAlpha = hover === -1 || hover === i ? 1 : 0.45;
        c.fillRect(i * bw + 1.5, y - bh, Math.max(1, bw - 3), bh);
        y -= bh;
      }
      if (hover === i) {
        c.globalAlpha = 1;
        c.strokeStyle = colText;
        c.globalAlpha = 0.25;
        c.strokeRect(i * bw + 0.5, padT, bw - 1, plotH);
        c.globalAlpha = 1;
      }
    }

    // hour ticks every 4 buckets
    c.fillStyle = colFaint;
    c.textAlign = "left";
    for (let i = 0; i < buckets; i += 4) {
      c.fillText(fmtHM(start + i * 3600e3), i * bw + 2, h - padB / 2);
    }

    // hover readout
    if (hover >= 0) {
      const parts = Object.entries(rows[hover]).sort((a, b) => b[1] - a[1]);
      const line1 = `${fmtHM(start + hover * 3600e3)} · ${totals[hover]} 条`;
      const line2 = parts.length ? parts.map(([t, v]) => `${labelOf(t)} ${v}`).join("  ") : "没有事件";
      c.font = "11px " + (css.getPropertyValue("--font-sans").trim() || "sans-serif");
      const tw = Math.max(c.measureText(line1).width, c.measureText(line2).width) + 16;
      const bx = Math.min(w - tw - 2, Math.max(2, hover * bw + bw / 2 - tw / 2));
      const by = padT + 2;
      c.fillStyle = colSurface;
      c.globalAlpha = 0.96;
      c.fillRect(bx, by, tw, 34);
      c.globalAlpha = 1;
      c.fillStyle = colText;
      c.textBaseline = "middle";
      c.fillText(line1, bx + 8, by + 11);
      c.fillStyle = colFaint;
      c.fillText(line2, bx + 8, by + 25);
    }
  };

  paint();
  const onMove = (e) => {
    const r = canvas.getBoundingClientRect();
    const i = Math.floor((e.clientX - r.left) / (geo.bw || 1));
    const next = i >= 0 && i < buckets ? i : -1;
    if (next !== hover) { hover = next; paint(); }
  };
  const onLeave = () => { if (hover !== -1) { hover = -1; paint(); } };
  canvas.addEventListener("mousemove", onMove);
  canvas.addEventListener("mouseleave", onLeave);
  const ro = new ResizeObserver(() => paint());
  ro.observe(canvas);
  return () => {
    ro.disconnect();
    canvas.removeEventListener("mousemove", onMove);
    canvas.removeEventListener("mouseleave", onLeave);
  };
}
