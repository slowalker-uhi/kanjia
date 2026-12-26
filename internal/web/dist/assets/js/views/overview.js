// views/overview.js — camera & recording health home ("Calm Precision NVR").
//
// The hero banner, status filter band, alert bar, and lens rows all derive from
// ONE /api/cameras/health snapshot via lensstate.js (KJ-UI-R33-006). Every
// interactive control inside the dynamic region uses a single delegated click
// handler on root so polling refreshes never duplicate or drop listeners.

import { api, mediaURL } from "../api.js";
import { S, lensList, lensName } from "../store.js";
import {
  esc, fmtB, fmtHM, fmtAgo, fmtWhen, fmtT, labelOf,
  themePalette, getEventTypeColor,
} from "../util.js";
import { icon, statusBadge, emptyState, drawer, toast } from "../ui.js";
import { navigate } from "../router.js";
import {
  overviewState, overviewCounts, overviewAction, overviewIssues,
  OVERVIEW_KEYS, OVERVIEW_LABEL, clockText,
} from "../lensstate.js";

const REFRESH_MS = 10000;
const BAND_TONE = {
  picture: "ok",
  stalled: "err",
  recovering: "warn",
  recovery_failed: "err",
  offline: "err",
  unknown: "",
  idle: "",
  standby: "",
};
const EV_TYPES_LEGEND = ["person", "vehicle", "pet", "motion"];

export async function render(root) {
  root.innerHTML = `
    <div class="ov-skeleton" aria-busy="true">
      <div class="skeleton ov-sk-hero"></div>
      <div class="ov-sk-kpis">
        ${[1, 2, 3, 4].map(() => `
          <div class="ov-sk-stat">
            <div class="skeleton ov-sk-line-sm"></div>
            <div class="skeleton ov-sk-line-lg"></div>
            <div class="skeleton ov-sk-line-md"></div>
          </div>`).join("")}
      </div>
      <div class="ov-sk-body">
        <div class="skeleton ov-sk-panel"></div>
        <div class="skeleton ov-sk-panel"></div>
      </div>
    </div>`;

  let info, stats, events24, tok, ai, face, store, cfg, media, openAlerts;
  try {
    [info, stats, events24, tok, ai, face, store, cfg, media, openAlerts] = await Promise.all([
      api("/api/system/info"),
      api("/api/recordings/stats").catch(() => null),
      api(`/api/events?from=${Date.now() - 86400e3}&limit=300`).catch(() => ({ events: [] })),
      api("/api/system/xiaomi").catch(() => null),
      api("/api/ai/status").catch(() => null),
      api("/api/faces/status").catch(() => null),
      api("/api/storage").catch(() => null),
      api("/api/settings").catch(() => null),
      // Single source of truth for per-lens picture & recording state.
      api("/api/cameras/health").catch(() => null),
      api("/api/alerts?open=1&limit=20").catch(() => null),
    ]);
  } catch (e) {
    root.innerHTML = emptyState({
      icon: "alert",
      title: "加载失败",
      desc: e.message || "无法获取系统概览数据",
    });
    return;
  }
  if (cfg) S.cfg = cfg;

  const counts = info.counts || {};
  const evs = events24.events || [];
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
  } catch (_) {
    person24 = null;
  }

  // Disk & retention metrics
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
  const storeBytes = store ? store.bytes : (stats ? stats.bytes : 0);

  // Subsystem status for KPI & Level-3 diagnostics
  const tokenOk = !!(tok && tok.has_refresh);
  const tokenLeft = tok && tok.remaining_sec ? Math.round(tok.remaining_sec / 3600) : 0;
  const aiEnabled = !!(ai && ai.enabled);
  const aiReady = !!(ai && ai.enabled && ai.ready !== false);
  const motionOn = !!(info.motion_enabled ?? (S.cfg && S.cfg.motion_enabled));

  const faceEnabled = !!(face && face.enabled);
  const facePersons = (face && Number(face.persons)) || 0;
  const faceFaces = (face && Number(face.faces)) || 0;
  const faceErr = faceEnabled && face && face.error ? String(face.error) : "";

  const aiKpi = (() => {
    if (aiReady) {
      const subParts = [];
      if (ai.fps) subParts.push(`${ai.fps} fps`);
      if (faceEnabled) {
        subParts.push(faceErr ? "人脸待检" : `人脸 ${facePersons} 人`);
      } else {
        subParts.push("人脸未启用");
      }
      return {
        dot: faceErr ? "warn" : "ok",
        val: "运行中",
        badgeTone: faceErr ? "warn" : "ok",
        badgeText: ai.runtime || "ONNX",
        sub: subParts.join(" · "),
      };
    }
    if (aiEnabled) {
      return {
        dot: "warn",
        val: "异常",
        badgeTone: "warn",
        badgeText: "需处理",
        sub: (ai && ai.error) || "运行库或模型未就绪",
      };
    }
    return {
      dot: "muted",
      val: "未启用",
      badgeTone: "muted",
      badgeText: motionOn ? "仅移动" : "待开启",
      sub: faceEnabled ? `人脸库 ${facePersons} 人 / ${faceFaces} 张` : "可在设置中开启 AI 与人脸识别",
    };
  })();

  const verRaw = info.version;
  const verText = verRaw && typeof verRaw === "object"
    ? [verRaw.version || verRaw.tag || "", verRaw.commit || ""].filter(Boolean).join(" · ") || "dev"
    : String(verRaw || "dev");
  const upSec = info.uptime_sec || 0;
  const upText = upSec >= 86400
    ? `${Math.floor(upSec / 86400)} 天 ${Math.floor((upSec % 86400) / 3600)} 小时`
    : `${Math.floor(upSec / 3600)} 小时 ${Math.floor((upSec % 3600) / 60)} 分`;
  const RESTART_REASON = { "scheduled refresh": "令牌刷新", "backup restore": "恢复备份" };
  const lr = info.last_restart;
  const restartText = lr && lr.planned
    ? `上次重启：计划内（${RESTART_REASON[lr.reason] || lr.reason}），停机约 ${Math.max(0, Math.round(lr.gap_s || 0))} 秒`
    : "";

  const techHealth = [
    { k: "小米凭据", ok: tokenOk, text: tokenOk ? `自动续期 · 剩 ${tokenLeft}h` : (tok && tok.has_token ? `无 refresh，剩 ${tokenLeft}h` : "未配置") },
    { k: "AI 检测", ok: aiReady, text: aiReady ? `${ai.runtime || "ONNX"} · ${ai.fps}fps · ${ai.classes ? ai.classes.length : 0} 类` : (ai && (ai.error || "未启用")) || "未启用" },
    { k: "人脸引擎", ok: faceEnabled && !faceErr, text: faceEnabled ? (faceErr || `已启用 · ${facePersons} 人 / ${faceFaces} 张`) : "未启用" },
    { k: "运动检测", ok: motionOn, text: motionOn ? "运行中" : "已关闭" },
    { k: "RTSP", ok: !!info.rtsp_addr, text: info.rtsp_addr || "未监听" },
    { k: "磁盘水位", ok: usedPct < water, text: `已用 ${usedPct.toFixed(1)}% / 阈值 ${water}%` },
  ];

  // Live snapshot state (refreshed every 10 s)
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

  const diskPctTone = usedPct >= water ? "err" : usedPct >= water * 0.9 ? "warn" : "";
  const recentEvs = evs.slice(0, 8);
  const evById = new Map(recentEvs.map((e) => [String(e.id), e]));

  root.innerHTML = `
    <section class="ov-hero" id="ovHero" aria-label="系统健康状态">
      <div class="ov-hero-top">
        <div class="ov-hero-main">
          <div class="ov-hero-orb" id="ovHeroOrb">${icon("check")}</div>
          <div class="ov-hero-copy">
            <div class="ov-hero-title-row">
              <h2 class="ov-hero-title" id="ovHeroTitle">正在检查相机与录像状态…</h2>
              <span id="ovHeroBadge"></span>
            </div>
            <p class="ov-hero-summary" id="ovHeroSummary">正在从健康快照汇总实时画面、录像与告警状态。</p>
            <div class="ov-hero-meta" id="ovBandMeta">同一份健康快照</div>
          </div>
        </div>
        <div class="ov-hero-actions">
          <a class="btn primary" href="#/live">${icon("live")}实时预览</a>
          <a class="btn" href="#/playback">${icon("playback")}今日回放</a>
        </div>
      </div>
      <div id="ovAlerts" class="ov-alerts"></div>
    </section>

    <section class="ov-kpis stats" aria-label="核心运行指标">
      <div class="ov-kpi stat" tabindex="0" role="button" data-go="/cameras">
        <div class="ov-kpi-head">
          <span class="k">${icon("cameras")}在线 / 录像镜头</span>
          <span class="ov-kpi-pct" id="ovLensKpiTag">${counts.cameras || 0} 台</span>
        </div>
        <div class="v" id="ovLensKpiVal">-- / ${counts.lenses || 0}</div>
        <div class="s" id="ovStatSub">正在同步镜头状态</div>
      </div>

      <div class="ov-kpi stat" tabindex="0" role="button" data-go="/events">
        <div class="ov-kpi-head">
          <span class="k">${icon("events")}近 24 小时事件</span>
          <span class="ov-kpi-pct">24h</span>
        </div>
        <div class="v">${evTotal}</div>
        <div class="s">
          <span class="ov-kpi-hl"><span class="ov-dot-person"></span>人 ${person24 == null ? "未知" : `${person24} 次`}</span>
          <span> · 点击查看全部</span>
        </div>
      </div>

      <div class="ov-kpi stat" tabindex="0" role="button" data-go="/playback">
        <div class="ov-kpi-head">
          <span class="k">${icon("disk")}录像磁盘占用</span>
          <span class="ov-kpi-pct ${diskPctTone}">${usedPct.toFixed(1)}%</span>
        </div>
        <div class="v" title="${esc(fmtB(storeBytes))}">${fmtB(storeBytes)}</div>
        ${meterSVG(usedPct, water)}
        <div class="s">剩余 ${fmtB(free)} · ${daysLeft ? `预计可存 ${Math.floor(daysLeft)} 天` : `水位 ${water}%`}</div>
      </div>

      <div class="ov-kpi stat" tabindex="0" role="button" data-go="/settings?sec=ai">
        <div class="ov-kpi-head">
          <span class="k">${icon("eye")}AI / 人脸引擎</span>
          ${statusBadge(aiKpi.badgeTone, aiKpi.badgeText, { dot: false })}
        </div>
        <div class="ov-kpi-val-row">
          <span class="ov-dot-${aiKpi.dot}"></span>
          <span class="v">${esc(aiKpi.val)}</span>
        </div>
        <div class="s">${esc(aiKpi.sub)}</div>
      </div>
    </section>

    <section class="ov-workspace">
      <div class="ov-main-col">
        <div class="card flush">
          <div class="card-head">
            <h3>${icon("cameras")}镜头运行状态</h3>
            <a class="btn ghost sm" href="#/cameras">相机管理</a>
          </div>
          <div class="ov-band" id="ovBand" role="group" aria-label="镜头状态筛选"></div>
          <div class="ov-lens-list" id="ovLens"></div>
        </div>

        <div class="card">
          <div class="card-head">
            <h3>${icon("events")}近 24 小时事件趋势</h3>
            <span class="sub">按小时与类型堆叠</span>
          </div>
          <div class="ov-chart-wrap">
            <canvas id="ovChart" class="ov-chart-canvas" role="img" aria-label="近 24 小时事件柱状图"></canvas>
          </div>
          <div class="ov-legend">
            ${EV_TYPES_LEGEND.map((t) => `<span class="ov-legend-item" data-ev-type="${esc(t)}"><i class="ov-legend-dot"></i>${esc(labelOf(t))}</span>`).join("")}
            <span class="ov-legend-hint">悬停或轻触查看每小时明细</span>
          </div>
        </div>
      </div>

      <div class="ov-side-col">
        <div class="card flush">
          <div class="card-head">
            <h3>${icon("clock")}最近事件</h3>
            <a class="btn ghost sm" href="#/events">查看全部</a>
          </div>
          <div class="ov-recent-list" id="ovRecent">
            ${recentEvs.length
              ? recentEvs.map((e) => {
                  const thumb480 = mediaURL(`/api/events/${e.id}/thumb?w=480`);
                  const thumbFull = mediaURL(`/api/events/${e.id}/thumb`);
                  const personTag = e.person_name ? `<span class="ov-ev-person">${esc(e.person_name)}</span>` : "";
                  return `<button type="button" class="ev-card ov-ev-row" data-ev="${esc(e.id)}" data-ev-type="${esc(e.type || "object")}">
                    <div class="ev-shot ov-ev-thumb">
                      <span class="ov-ev-bar"></span>
                      <img loading="lazy" decoding="async" src="${thumb480}" srcset="${thumb480} 480w, ${thumbFull} 960w" sizes="96px" alt="" onerror="this.parentNode.classList.add('missing')">
                      <span class="ev-shot-ph">无快照</span>
                    </div>
                    <div class="ov-ev-body">
                      <div class="ov-ev-top">
                        <span class="ov-ev-type"><span class="ov-ev-type-dot"></span>${esc(labelOf(e.type))}</span>
                        <span class="ov-ev-time">${esc(fmtWhen(e.start_ms))}</span>
                      </div>
                      <div class="ov-ev-sub">
                        <span class="ov-ev-lens">${esc(lensName(e.lens_id))}</span>
                        ${personTag}
                      </div>
                    </div>
                  </button>`;
                }).join("")
              : emptyState({
                  icon: "events",
                  title: "最近 24 小时没有事件",
                  desc: "检测到人、车、宠物或移动后会第一时间出现在这里。",
                })}
          </div>
        </div>
      </div>
    </section>

    <details class="ov-tech">
      <summary>${icon("settings")}存储与系统诊断 <span class="sub">容量明细、版本与子系统状态（排障时展开）</span></summary>
      <div class="ov-tech-body">
        <div class="ov-tech-grid">
          <div>
            <div class="ov-tech-subhead">
              <span>录像存储明细</span>
              <a class="btn ghost sm" href="#/settings?sec=rec">调整保留策略</a>
            </div>
            <div class="kv">
              <dt>录像目录</dt><dd><small class="mono">${esc(recPath || "-")}</small></dd>
              <dt>总容量</dt><dd class="num">${fmtB(total)}</dd>
              <dt>已用 / 剩余</dt><dd class="num">${fmtB(total - free)} / ${fmtB(free)} <span class="dim">(${usedPct.toFixed(1)}%)</span></dd>
              <dt>保留策略</dt><dd class="num">${S.cfg ? S.cfg.retain_days : "-"} 天${S.cfg && S.cfg.retain_days === 0 ? "（永久）" : ""} · 水位 ${water}%</dd>
              <dt>最旧录像</dt><dd>${store && store.oldest_ms ? fmtAgo(store.oldest_ms) : "-"}</dd>
            </div>
          </div>
          <div>
            <div class="ov-tech-subhead">
              <span>按镜头占用</span>
              <span class="dim">${store && store.lenses ? `${store.lenses.length} 路` : ""}</span>
            </div>
            ${store && store.lenses && store.lenses.length
              ? `<div class="table-wrap"><table class="tbl tight">
                  <thead><tr><th>镜头</th><th class="num">占用</th><th class="num">段</th><th class="num">最旧</th></tr></thead>
                  <tbody>${store.lenses.map((l) => `<tr>
                    <td>${esc(lensName(l.lens))}</td>
                    <td class="num">${fmtB(l.bytes)}</td>
                    <td class="num">${l.count}</td>
                    <td class="num">${l.oldest_ms ? fmtAgo(l.oldest_ms) : "-"}</td>
                  </tr>`).join("")}</tbody>
                </table></div>`
              : `<div class="dim">暂无分段存储统计</div>`}
          </div>
        </div>

        <div>
          <div class="ov-tech-subhead">
            <span>子系统与版本</span>
            <span class="dim">${esc(verText)} · 已运行 ${esc(upText)}</span>
          </div>
          <div class="grid-3">
            ${techHealth.map((h) => `<div class="hstat">
              <span class="k">${esc(h.k)}</span>
              ${statusBadge(h.ok ? "ok" : "warn", h.ok ? "正常" : "注意", { dot: true })}
              <span class="v">${esc(h.text)}</span>
            </div>`).join("")}
            <div class="hstat">
              <span class="k">版本与运行</span>
              ${statusBadge("ok", verText, { dot: false })}
              <span class="v">已运行 ${esc(upText)}</span>
              ${restartText ? `<span class="v dim">${esc(restartText)}</span>` : ""}
            </div>
          </div>
        </div>
      </div>
    </details>`;

  const heroEl = root.querySelector("#ovHero");
  const heroOrbEl = root.querySelector("#ovHeroOrb");
  const heroTitleEl = root.querySelector("#ovHeroTitle");
  const heroBadgeEl = root.querySelector("#ovHeroBadge");
  const heroSummaryEl = root.querySelector("#ovHeroSummary");
  const bandEl = root.querySelector("#ovBand");
  const lensEl = root.querySelector("#ovLens");
  const alertsEl = root.querySelector("#ovAlerts");
  const metaEl = root.querySelector("#ovBandMeta");
  const subEl = root.querySelector("#ovStatSub");
  const lensKpiValEl = root.querySelector("#ovLensKpiVal");

  // Match open alert IDs to merged overview issues so operators can acknowledge
  // active alerts directly from the hero bar via POST /api/alerts/{id}/ack.
  const findAlertIDs = (issue, openList) => {
    const ids = [];
    for (const a of openList || []) {
      if (!a || !a.id) continue;
      if (issue.kind === "offline" && a.kind === "camera_offline" && ("offline|" + a.subject) === issue.key) {
        ids.push(a.id);
      } else if (issue.kind === "lens" && (a.kind === "record_gap" || a.kind === "target_fail") && ("lens|" + a.subject) === issue.key) {
        ids.push(a.id);
      } else if (issue.kind === "disk" && (a.kind === "disk_low" || a.kind === "disk_failing")) {
        ids.push(a.id);
      }
    }
    return ids;
  };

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
      openList.map((a) => a && a.id),
    ]);
    if (!force && sig === lastSig) return;
    lastSig = sig;

    const totalLenses = snap.entries.length;
    const healthyLenses = (stCounts.picture || 0) + (stCounts.idle || 0);
    const errCount = (stCounts.offline || 0) + (stCounts.stalled || 0) + (stCounts.recovery_failed || 0);
    const warnCount = stCounts.recovering || 0;
    const diskCritical = !!(free && free < minFree) || !!(snap.rep && snap.rep.storage && snap.rep.storage.ok === false);
    const diskWarn = !diskCritical && usedPct >= water;
    const realErrIssues = issues.filter((it) => it.tone === "err");
    const realWarnIssues = issues.filter((it) => it.tone !== "err");

    // 1) Hero Status Banner — strictly derived from /api/cameras/health + open alerts
    //    Distinguishes real faults vs healthy policy_idle ("按策略等待目标").
    let heroTone = "tone-ok";
    let heroIcon = "check";
    let heroBadgeTone = "ok";
    let heroBadgeText = "运行正常";
    let heroTitle = "";
    let heroSummary = "";

    if (!totalLenses) {
      heroTone = "";
      heroIcon = "cameras";
      heroBadgeTone = "muted";
      heroBadgeText = "未配置";
      heroTitle = "还没有添加相机";
      heroSummary = "前往「相机」页接入米家或 RTSP 摄像头后即可开始预览与录像。";
    } else if (!snap.loaded) {
      heroTone = "tone-warn";
      heroIcon = "warn";
      heroBadgeTone = "warn";
      heroBadgeText = "状态未知";
      heroTitle = "暂未取得健康快照";
      heroSummary = "健康接口暂不可用，页面将在 10 秒后自动重试，不以过期绿色状态替代。";
    } else if (errCount > 0 || diskCritical || realErrIssues.length > 0) {
      heroTone = "tone-err";
      heroIcon = "alert";
      heroBadgeTone = "err";
      heroBadgeText = `${Math.max(errCount, realErrIssues.length) || 1} 项故障`;
      heroTitle = errCount > 0 ? `${errCount} 路镜头存在故障，请及时处理` : "存储或录制链路异常";
      const segs = [];
      if (stCounts.offline) segs.push(`${stCounts.offline} 路离线`);
      if (stCounts.stalled) segs.push(`${stCounts.stalled} 路画面停滞`);
      if (stCounts.recovery_failed) segs.push(`${stCounts.recovery_failed} 路恢复失败`);
      if (stCounts.picture) segs.push(`${stCounts.picture} 路正常有画面`);
      if (stCounts.idle) segs.push(`${stCounts.idle} 路按策略等待目标（正常）`);
      if (stCounts.standby) segs.push(`${stCounts.standby} 路按策略待机（非故障）`);
      heroSummary = segs.join(" · ") || "请查看下方告警详情并确认处理。";
    } else if (warnCount > 0 || diskWarn || realWarnIssues.length > 0 || (stCounts.unknown || 0) > 0) {
      heroTone = "tone-warn";
      heroIcon = "warn";
      heroBadgeTone = "warn";
      heroBadgeText = "需关注";
      heroTitle = warnCount > 0
        ? `${warnCount} 路镜头正在自动恢复画面`
        : diskWarn
          ? `录像磁盘已达水位 ${usedPct.toFixed(1)}%`
          : "系统基本正常，有待关注项";
      const segs = [];
      if (stCounts.picture) segs.push(`${stCounts.picture} 路有画面`);
      if (stCounts.idle) segs.push(`${stCounts.idle} 路按策略等待目标`);
      if (stCounts.standby) segs.push(`${stCounts.standby} 路按策略待机（未取流，非故障）`);
      if (warnCount) segs.push(`${warnCount} 路恢复中`);
      if (stCounts.unknown) segs.push(`${stCounts.unknown} 路状态未知`);
      heroSummary = segs.join(" · ");
    } else {
      heroTone = "tone-ok";
      heroIcon = "check";
      heroBadgeTone = "ok";
      heroBadgeText = "全部健康";
      const liveCount = (stCounts.picture || 0) + (stCounts.idle || 0);
      if (stCounts.standby > 0 && liveCount === 0) {
        heroTitle = `${stCounts.standby} 路镜头按策略待机（未取流，非故障）`;
      } else if (stCounts.standby > 0) {
        heroTitle = `${liveCount} 路镜头有画面，${stCounts.standby} 路按策略待机`;
      } else {
        heroTitle = stCounts.idle > 0 && stCounts.picture === 0
          ? `${totalLenses} 路镜头在线，按策略等待目标`
          : `${healthyLenses} / ${totalLenses} 路镜头状态健康`;
      }
      const segs = [];
      if (stCounts.picture) segs.push(`${stCounts.picture} 路有画面`);
      if (stCounts.idle) segs.push(`${stCounts.idle} 路按 AI 目标策略预缓冲等待（非故障）`);
      if (stCounts.standby) segs.push(`${stCounts.standby} 路按策略待机（未取流，非故障）`);
      heroSummary = segs.length
        ? segs.join(" · ")
        : "所有启用镜头均正常出图与按计划工作，当前无未处理故障告警。";
    }

    heroEl.className = "ov-hero" + (heroTone ? " " + heroTone : "");
    heroOrbEl.innerHTML = icon(heroIcon);
    heroTitleEl.textContent = heroTitle;
    heroBadgeEl.innerHTML = statusBadge(heroBadgeTone, heroBadgeText, { dot: true, pulse: heroBadgeTone === "ok" });
    heroSummaryEl.textContent = heroSummary;
    metaEl.textContent = snap.loaded
      ? `健康快照采样 ${clockText(snap.atMS)} · 每 10 秒自动刷新`
      : "未能取得最新健康报告";

    // Update KPI 1 (online / recording lenses)
    if (lensKpiValEl) lensKpiValEl.textContent = `${healthyLenses} / ${totalLenses}`;
    if (subEl) {
      const parts = [`${stCounts.picture} 路有画面`];
      if (stCounts.idle) parts.push(`${stCounts.idle} 路等待目标`);
      if (stCounts.standby) parts.push(`${stCounts.standby} 路按策略待机`);
      if (errCount) parts.push(`${errCount} 路异常`);
      subEl.textContent = parts.join(" · ");
    }

    // 2) Structured compact alert bar inside Hero (real faults only; policy_idle excluded)
    const alertRows = [];
    const hasDiskIssue = issues.some((it) => it.kind === "disk");
    for (const it of issues) {
      const qs = new URLSearchParams(it.query || {}).toString();
      const href = `#${it.path}${qs ? "?" + qs : ""}`;
      const ackIDs = findAlertIDs(it, openList);
      alertRows.push(`<div class="ov-alert-row ${it.tone === "err" ? "err" : "warn"}">
        ${icon(it.tone === "err" ? "alert" : "warn")}
        <span class="ov-alert-text">${esc(it.text)}</span>
        <div class="ov-alert-acts">
          ${ackIDs.length ? `<button type="button" class="btn sm" data-ack-ids="${esc(ackIDs.join(","))}">确认告警</button>` : ""}
          <a class="btn sm ghost" href="${esc(href)}">去处理</a>
        </div>
      </div>`);
    }
    if (!hasDiskIssue) {
      if (free && free < minFree) {
        alertRows.push(`<div class="ov-alert-row err">
          ${icon("alert")}
          <span class="ov-alert-text">磁盘仅剩 ${fmtB(free)}，低于保留下限 ${fmtB(minFree)}；超出保留期的录像将被自动清理。</span>
          <div class="ov-alert-acts"><a class="btn sm ghost" href="#/settings?sec=rec">检查存储</a></div>
        </div>`);
      } else if (usedPct >= water) {
        alertRows.push(`<div class="ov-alert-row warn">
          ${icon("warn")}
          <span class="ov-alert-text">磁盘已用 ${usedPct.toFixed(1)}%，达到水位 ${water}%，系统将按最旧优先回收录像。</span>
          <div class="ov-alert-acts"><a class="btn sm ghost" href="#/settings?sec=rec">查看策略</a></div>
        </div>`);
      }
    }
    if (snap.rep && snap.rep.storage && snap.rep.storage.ok === false && !hasDiskIssue) {
      alertRows.push(`<div class="ov-alert-row err">
        ${icon("alert")}
        <span class="ov-alert-text">录像存储不可用：${esc(snap.rep.storage.why || "写入路径不可读")}。</span>
        <div class="ov-alert-acts"><a class="btn sm ghost" href="#/settings?sec=rec">排查存储</a></div>
      </div>`);
    }
    if (aiEnabled && !aiReady) {
      alertRows.push(`<div class="ov-alert-row warn">
        ${icon("warn")}
        <span class="ov-alert-text">AI 检测已开启但未就绪：${esc((ai && ai.error) || "运行库或模型缺失")}。</span>
        <div class="ov-alert-acts"><a class="btn sm ghost" href="#/settings?sec=ai">前往设置</a></div>
      </div>`);
    }
    if (tok && tok.has_token && !tokenOk && tokenLeft < 48) {
      alertRows.push(`<div class="ov-alert-row warn">
        ${icon("warn")}
        <span class="ov-alert-text">小米凭据将在 ${tokenLeft} 小时内失效且无自动续期令牌，过期后无法新开取流。</span>
        <div class="ov-alert-acts"><a class="btn sm ghost" href="#/settings?sec=acct">更新凭据</a></div>
      </div>`);
    }
    alertsEl.innerHTML = alertRows.join("");

    // 3) Status filter band (only non-zero states plus active filter kept compact, or all states)
    const allBtn = `<button type="button" class="ov-band-item${filter === "" ? " on" : ""}" data-band="" aria-pressed="${filter === ""}">
      <b>${totalLenses}</b><span>全部</span></button>`;
    const stateBtns = OVERVIEW_KEYS.map((k) => {
      const n = stCounts[k] || 0;
      const on = filter === k;
      const tone = BAND_TONE[k] || "";
      return `<button type="button" class="ov-band-item ${tone}${on ? " on" : ""}" data-band="${esc(k)}" aria-pressed="${on}">
        <b>${n}</b><span>${esc(OVERVIEW_LABEL[k])}</span></button>`;
    }).join("");
    bandEl.innerHTML = allBtn + stateBtns;

    // 4) Crisp lens runtime list: state badge + today's events + quick live/playback/diag actions
    const shown = filter ? snap.entries.filter((e) => e.st.key === filter) : snap.entries;
    lensEl.innerHTML = shown.length
      ? shown.map((e) => {
          const act = overviewAction(e.st.key, e.id);
          const badgeTone = e.st.tone === "ok" ? "ok" : e.st.tone === "err" ? "err" : e.st.tone === "warn" ? "warn" : "muted";
          const isPicture = e.st.key === "picture";
          return `<div class="ov-lens" data-state="${esc(e.st.key)}">
            <div class="ov-lens-info">
              <div class="ov-lens-top">
                <span class="ov-lens-name" title="${esc(e.name)}">${esc(e.name)}</span>
                ${statusBadge(badgeTone, e.st.text, { dot: true, pulse: isPicture })}
              </div>
              <div class="ov-lens-meta">
                <span>${esc(e.camName)} · 通道 ${esc(String(e.channel ?? "-"))}</span>
                <span class="ov-lens-ev">· 近 24h ${e.today == null ? "—" : `${e.today} 事件`}</span>
              </div>
              <div class="ov-lens-detail">${esc(e.st.detail)}</div>
            </div>
            <div class="ov-lens-act">
              ${isPicture
                ? `<button type="button" class="btn sm" data-lens-go="/live" data-lid="${esc(e.id)}">${icon("live")}实时</button>
                   <button type="button" class="btn sm ghost" data-lens-go="/playback" data-lid="${esc(e.id)}">${icon("playback")}回放</button>`
                : `<button type="button" class="btn sm" data-lens-act="${esc(e.st.key)}" data-lid="${esc(e.id)}">${esc(act.label)}</button>
                   <button type="button" class="btn sm ghost" data-lens-go="/playback" data-lid="${esc(e.id)}">回放</button>`}
            </div>
          </div>`;
        }).join("")
      : emptyState({
          icon: "cameras",
          title: filter ? "该状态下当前没有镜头" : "还没有相机",
          desc: filter ? "点击「全部」查看其它镜头状态。" : "前往「相机」页添加设备后将在此显示运行状态。",
        });
  };

  // Quick event detail drawer so clicking an event in Overview lets the operator
  // preview snapshot/clip immediately or jump to Events/Playback.
  const openRecentDrawer = (ev) => {
    const thumb = mediaURL(`/api/events/${ev.id}/thumb`);
    const clip = mediaURL(`/api/events/${ev.id}/clip?codec=h264&h=720`);
    const typeLabel = labelOf(ev.type);
    const lName = lensName(ev.lens_id);
    const d = drawer({
      title: `${typeLabel} · ${lName}`,
      subtitle: fmtT(ev.start_ms),
      width: 500,
      html: `
        <div class="ov-ev-drawer-media">
          <img id="ovDrImg" src="${thumb}" alt="">
        </div>
        <div class="kv ov-ev-drawer-kv">
          <dt>事件类型</dt><dd>${esc(typeLabel)}</dd>
          <dt>镜头</dt><dd>${esc(lName)}</dd>
          <dt>发生时间</dt><dd class="num">${esc(fmtT(ev.start_ms))}</dd>
          ${ev.person_name ? `<dt>识别人物</dt><dd>${esc(ev.person_name)}</dd>` : ""}
          ${ev.score ? `<dt>置信度</dt><dd class="num">${Math.round(Number(ev.score) * 100)}%</dd>` : ""}
        </div>`,
      footer: `
        <button type="button" class="btn ghost" id="ovDrPlay">${icon("play")}播放片段</button>
        <span class="grow"></span>
        <button type="button" class="btn" id="ovDrPlayback">${icon("playback")}去回放定位</button>
        <button type="button" class="btn primary" id="ovDrEvents">打开完整详情</button>`,
    });
    const playBtn = d.foot.querySelector("#ovDrPlay");
    playBtn.onclick = () => {
      const box = d.body.querySelector(".ov-ev-drawer-media");
      if (!box) return;
      box.innerHTML = `<video controls autoplay playsinline src="${clip}" poster="${thumb}"></video>`;
      playBtn.disabled = true;
    };
    d.foot.querySelector("#ovDrPlayback").onclick = () => {
      d.close();
      navigate("/playback", { lens: ev.lens_id, at: ev.start_ms });
    };
    d.foot.querySelector("#ovDrEvents").onclick = () => {
      d.close();
      navigate("/events", { id: ev.id });
    };
  };

  const ackAlerts = async (btn, idStr) => {
    const ids = String(idStr || "").split(",").map((s) => s.trim()).filter(Boolean);
    if (!ids.length) return;
    btn.disabled = true;
    try {
      await Promise.all(ids.map((id) => api(`/api/alerts/${encodeURIComponent(id)}/ack`, { method: "POST" })));
      toast("告警已确认", "ok");
      const fresh = await api("/api/alerts?open=1&limit=20").catch(() => null);
      if (!disposed && fresh && Array.isArray(fresh.alerts)) {
        alertsBody = fresh;
        paint(true);
      }
    } catch (e) {
      toast("确认失败：" + (e.message || "请求异常"), "err");
      btn.disabled = false;
    }
  };

  // Single delegated click & keyboard handler on root
  const onClick = (ev) => {
    const t = ev.target;
    if (!t || !t.closest) return;

    const ackBtn = t.closest("[data-ack-ids]");
    if (ackBtn && root.contains(ackBtn)) {
      ackAlerts(ackBtn, ackBtn.dataset.ackIds);
      return;
    }

    const band = t.closest(".ov-band-item");
    if (band && root.contains(band)) {
      const k = band.dataset.band || "";
      filter = k === "" ? "" : (filter === k ? "" : k);
      paint(true);
      return;
    }

    const lensGo = t.closest("[data-lens-go]");
    if (lensGo && root.contains(lensGo)) {
      navigate(lensGo.dataset.lensGo, { lens: lensGo.dataset.lid });
      return;
    }

    const act = t.closest("[data-lens-act]");
    if (act && root.contains(act)) {
      const a = overviewAction(act.dataset.lensAct, act.dataset.lid);
      navigate(a.path, a.query || {});
      return;
    }

    const evCard = t.closest("[data-ev]");
    if (evCard && root.contains(evCard)) {
      const item = evById.get(String(evCard.dataset.ev));
      if (item) openRecentDrawer(item);
      else navigate("/events", { id: evCard.dataset.ev });
      return;
    }

    const go = t.closest("[data-go]");
    if (go && root.contains(go)) {
      const [path, qs] = go.dataset.go.split("?");
      const q = Object.fromEntries(new URLSearchParams(qs || ""));
      navigate(path, q);
    }
  };

  const onKeyDown = (ev) => {
    if (ev.key !== "Enter" && ev.key !== " ") return;
    const go = ev.target && ev.target.closest ? ev.target.closest("[data-go]") : null;
    if (go && root.contains(go)) {
      ev.preventDefault();
      const [path, qs] = go.dataset.go.split("?");
      const q = Object.fromEntries(new URLSearchParams(qs || ""));
      navigate(path, q);
    }
  };

  root.addEventListener("click", onClick);
  root.addEventListener("keydown", onKeyDown);

  paint(true);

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

  const disposeChart = drawChart(root.querySelector("#ovChart"), evs);

  return () => {
    disposed = true;
    clearInterval(timer);
    root.removeEventListener("click", onClick);
    root.removeEventListener("keydown", onKeyDown);
    if (typeof disposeChart === "function") disposeChart();
  };
}

// Inline-style-free SVG disk meter with watermark marker.
function meterSVG(usedPct, water) {
  const pct = Math.max(0, Math.min(100, Number(usedPct) || 0));
  const wm = Math.max(0, Math.min(100, Number(water) || 85));
  const tone = pct >= wm ? "err" : pct >= wm * 0.9 ? "warn" : "";
  return `<svg class="ov-meter-svg ${tone}" viewBox="0 0 100 8" preserveAspectRatio="none" aria-hidden="true">
    <rect class="ov-meter-track" x="0" y="1" width="100" height="6" rx="3"></rect>
    <rect class="ov-meter-fill" x="0" y="1" width="${pct.toFixed(1)}" height="6" rx="3"></rect>
    <line class="ov-meter-mark" x1="${wm.toFixed(1)}" y1="0" x2="${wm.toFixed(1)}" y2="8"></line>
  </svg>`;
}

// 24h rounded stacked bar chart reading colors dynamically from themePalette()
// and getEventTypeColor(), and repainting whenever window dispatches
// "kanjia:themechange" (or legacy document "kanjia:theme").
function drawChart(canvas, events) {
  if (!canvas) return null;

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
  let geo = { w: 0, h: 0, padT: 14, padB: 22, bw: 0 };

  const drawRoundedBar = (c, x, y, w, h, topRadius) => {
    const r = Math.min(topRadius, w / 2, h);
    if (r <= 0.5) {
      c.fillRect(x, y, w, h);
      return;
    }
    c.beginPath();
    c.moveTo(x, y + h);
    c.lineTo(x, y + r);
    c.quadraticCurveTo(x, y, x + r, y);
    c.lineTo(x + w - r, y);
    c.quadraticCurveTo(x + w, y, x + w, y + r);
    c.lineTo(x + w, y + h);
    c.closePath();
    c.fill();
  };

  const drawRoundedBox = (c, x, y, w, h, r) => {
    const rad = Math.min(r, w / 2, h / 2);
    c.beginPath();
    c.moveTo(x + rad, y);
    c.lineTo(x + w - rad, y);
    c.quadraticCurveTo(x + w, y, x + w, y + rad);
    c.lineTo(x + w, y + h - rad);
    c.quadraticCurveTo(x + w, y + h, x + w - rad, y + h);
    c.lineTo(x + rad, y + h);
    c.quadraticCurveTo(x, y + h, x, y + h - rad);
    c.lineTo(x, y + rad);
    c.quadraticCurveTo(x, y, x + rad, y);
    c.closePath();
  };

  const paint = () => {
    const css = getComputedStyle(document.documentElement);
    const pal = themePalette();
    const colGrid = pal.chart.grid;
    const colAxis = pal.chart.axis;
    const colFocusFill = pal.chart.focusFill;
    const colSurface = css.getPropertyValue("--surface-2").trim() || pal.chart.empty;
    const colLine = css.getPropertyValue("--line-2").trim() || pal.chart.grid;
    const colText = css.getPropertyValue("--text").trim() || pal.chart.focus;
    const colDim = css.getPropertyValue("--dim").trim() || pal.chart.axis;
    const fontSans = css.getPropertyValue("--font-sans").trim() || "sans-serif";

    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const w = canvas.clientWidth || 600;
    const h = canvas.clientHeight || 184;
    if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
    }
    const c = canvas.getContext("2d");
    c.setTransform(dpr, 0, 0, dpr, 0, 0);
    c.clearRect(0, 0, w, h);

    const padT = 14;
    const padB = 22;
    const plotH = Math.max(40, h - padT - padB);
    const bw = w / buckets;
    geo = { w, h, padT, padB, bw };

    // Horizontal grid lines + y-axis labels
    c.font = `10px ${fontSans}`;
    c.textBaseline = "middle";
    for (const f of [0, 0.5, 1]) {
      const y = padT + plotH * (1 - f);
      c.strokeStyle = colGrid;
      c.lineWidth = 1;
      c.beginPath();
      c.moveTo(0, Math.round(y) + 0.5);
      c.lineTo(w, Math.round(y) + 0.5);
      c.stroke();
      if (f > 0) {
        c.fillStyle = colAxis;
        c.textAlign = "left";
        c.fillText(String(Math.round(max * f)), 2, y - 7);
      }
    }

    // Hover column highlight
    if (hover >= 0) {
      c.fillStyle = colFocusFill;
      drawRoundedBox(c, hover * bw + 1, padT, Math.max(2, bw - 2), plotH, 4);
      c.fill();
    }

    // Stacked rounded bars
    const order = ["motion", "pet", "vehicle", "person", "object", "line", "dwell"];
    for (let i = 0; i < buckets; i++) {
      const keys = Object.keys(rows[i]).sort((a, b) => {
        const ia = order.indexOf(a);
        const ib = order.indexOf(b);
        return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib);
      });
      let y = padT + plotH;
      const barW = Math.max(3, bw - Math.min(8, bw * 0.28));
      const x = i * bw + (bw - barW) / 2;
      keys.forEach((t, idx) => {
        const v = rows[i][t];
        const bh = Math.max(2, (v / max) * plotH);
        const isTop = idx === keys.length - 1;
        c.fillStyle = getEventTypeColor(t);
        c.globalAlpha = hover === -1 || hover === i ? 1 : 0.42;
        drawRoundedBar(c, x, y - bh, barW, bh, isTop ? 3.5 : 0);
        y -= bh;
      });
      c.globalAlpha = 1;
    }

    // X-axis hour labels (every 4h, responsive spacing on narrow widths)
    const step = w < 360 ? 6 : 4;
    c.fillStyle = colAxis;
    c.font = `10px ${fontSans}`;
    c.textAlign = "left";
    c.textBaseline = "middle";
    for (let i = 0; i < buckets; i += step) {
      c.fillText(fmtHM(start + i * 3600e3), i * bw + 2, h - padB / 2);
    }

    // Hover tooltip
    if (hover >= 0) {
      const parts = Object.entries(rows[hover]).sort((a, b) => b[1] - a[1]);
      const line1 = `${fmtHM(start + hover * 3600e3)} · ${totals[hover]} 条事件`;
      const line2 = parts.length ? parts.map(([t, v]) => `${labelOf(t)} ${v}`).join(" · ") : "该时段无事件";
      c.font = `11px ${fontSans}`;
      const tw = Math.min(w - 8, Math.max(c.measureText(line1).width, c.measureText(line2).width) + 20);
      const th = 38;
      const bx = Math.min(w - tw - 4, Math.max(4, hover * bw + bw / 2 - tw / 2));
      const by = padT + 2;

      c.fillStyle = colSurface;
      drawRoundedBox(c, bx, by, tw, th, 6);
      c.fill();
      c.strokeStyle = colLine;
      c.lineWidth = 1;
      c.stroke();

      c.textAlign = "left";
      c.textBaseline = "middle";
      c.fillStyle = colText;
      c.fillText(line1, bx + 10, by + 13);
      c.fillStyle = colDim;
      c.fillText(line2, bx + 10, by + 27);
    }
  };

  paint();

  const pickBucket = (clientX) => {
    const r = canvas.getBoundingClientRect();
    const i = Math.floor((clientX - r.left) / (geo.bw || 1));
    return i >= 0 && i < buckets ? i : -1;
  };
  const onMove = (e) => {
    const next = pickBucket(e.clientX);
    if (next !== hover) { hover = next; paint(); }
  };
  const onLeave = () => { if (hover !== -1) { hover = -1; paint(); } };
  const onClick = (e) => {
    const next = pickBucket(e.clientX);
    hover = hover === next ? -1 : next;
    paint();
  };
  const onThemeChange = () => paint();

  canvas.addEventListener("mousemove", onMove);
  canvas.addEventListener("mouseleave", onLeave);
  canvas.addEventListener("click", onClick);
  window.addEventListener("kanjia:themechange", onThemeChange);
  document.addEventListener("kanjia:theme", onThemeChange);
  const ro = new ResizeObserver(() => paint());
  ro.observe(canvas);

  return () => {
    ro.disconnect();
    canvas.removeEventListener("mousemove", onMove);
    canvas.removeEventListener("mouseleave", onLeave);
    canvas.removeEventListener("click", onClick);
    window.removeEventListener("kanjia:themechange", onThemeChange);
    document.removeEventListener("kanjia:theme", onThemeChange);
  };
}
