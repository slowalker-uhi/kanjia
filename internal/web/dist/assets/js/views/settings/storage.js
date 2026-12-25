// views/settings/storage.js — Recordings & storage (`rec`) + Schedules & retention (`plan`).
// Fixes:
// - P2: fetches `/api/maintenance/clips/inventory` asynchronously right after rendering `rec`
//   so `#sClipInv` actually resolves instead of sitting in `maint`.
// - Redesigns per-lens storage cards: header + 3-metric strip + quality bar + collapsible diagnostics.
// - Migrates `.set-grid`/`.set-field` to `.form-grid`/`.field` and removes static inline styles.
// - Ensures 320px zero-overflow including the public AI target rule card (`#sAITargetBox`).

import { api } from "../../api.js";
import { lensName } from "../../store.js";
import { esc, fmtAgo, fmtB, fmtDur, dayKey } from "../../util.js";
import { toast, confirmDialog, modal, icon } from "../../ui.js";
import { recordQualityLabel, aiReasonText, targetFailText } from "../../lensstate.js";

const MODE_LABEL = { continuous: "连续录像", motion: "有动静时", ai_targets: "AI 目标录像" };
const DAY_NAMES = ["一", "二", "三", "四", "五", "六", "日"];

const p2 = (n) => String(n).padStart(2, "0");
const hhmm = (min) => `${p2(Math.floor(min / 60))}:${p2(min % 60)}`;
const toMin = (s) => {
  const m = /^(\d{1,2}):(\d{2})/.exec(String(s || "").trim());
  return m ? Math.min(1439, Number(m[1]) * 60 + Number(m[2])) : 0;
};

function fmtKbps(k) {
  if (!k) return "—";
  if (k >= 1000) return (k / 1000).toFixed(2) + " Mbps";
  return Math.round(k) + " kbps";
}

function qualityMediaText(q, prefix = "observed") {
  if (!q) return "";
  const parts = [];
  const w = q[prefix + "_width"];
  const h = q[prefix + "_height"];
  if (w && h) parts.push(`${w}×${h}`);
  if (q[prefix + "_codec"]) parts.push(String(q[prefix + "_codec"]).toUpperCase());
  if (q[prefix + "_fps"]) parts.push(`${Math.round(q[prefix + "_fps"])} fps`);
  if (q[prefix + "_video_kbps"]) parts.push(fmtKbps(q[prefix + "_video_kbps"]));
  return parts.join(" · ");
}

function qualityBadge(q) {
  if (!q) return '<span class="badge">画质未知</span>';
  const tone = q.status === "verified_max" ? "ok"
    : q.status === "not_max" ? "err"
      : (q.status === "native_unverified" || q.status === "starting" || q.status === "source_stale") ? "warn" : "";
  return `<span class="badge ${tone}" title="${esc(q.reason || "")}">${esc(recordQualityLabel(q.status))}</span>`;
}

function storageHealthText(l) {
  const h = l.health || {};
  const ms = l.mode_state || {};
  if (!l.recording) return "未开启录像";
  if (ms.schedule_paused) return "按计划暂停";
  if (l.mode === "ai_targets" && ms.fallback) {
    return "故障回退：AI 不可用，已改用移动录像" + (ms.motion_ready === false ? "（移动检测也不可用）" : "");
  }
  if (l.open) {
    const stale = h.last_video_ms && Date.now() - h.last_video_ms > 90000;
    return stale ? `写入停滞：最近视频 ${fmtAgo(h.last_video_ms)}` : "正在写入";
  }
  if (l.mode === "ai_targets") {
    if (ms.ai_healthy === false) return "检测不可用" + (ms.ai_reason ? "：" + aiReasonText(ms.ai_reason) : "");
    if (h.target_fail) return "目标未录成：" + targetFailText(h.target_fail);
    if (h.buf_ms > 0) return `AI 目标待命中 · 预录可用 ${Math.floor(h.buf_ms / 1000)} 秒`;
    return "缓冲尚未建立";
  }
  if (l.mode === "motion") return ms.motion_ready === false ? "移动检测不可用" : (h.armed ? "等待动静" : "缓冲尚未建立");
  return "当前没有在写段";
}

function storageLensCard(l) {
  const q = l.quality;
  const srcMedia = qualityMediaText(q, "observed");
  const maxText = q && q.capability_known && q.max_width ? `最高 ${q.max_width}×${q.max_height}` : "";
  const savedMedia = qualityMediaText(q, "saved");
  const savedLine = savedMedia
    ? `最近实际录像 ${q.saved_media_ms ? fmtDur(q.saved_media_ms) : "—"} · ${savedMedia}${q.saved_at_ms ? " · " + fmtAgo(q.saved_at_ms) : ""}`
    : "尚无本次会话实际录像";
  const lat = l.latest;
  const latLine = lat
    ? `最近保留的录像（索引）：${fmtB(lat.bytes)} · ${String(lat.codec || "").toUpperCase()} ${lat.width}×${lat.height} · ${fmtAgo(lat.end_ms)}`
    : "还没有保留的录像";
  const bytesText = l.unknown ? "未知" : (l.count_24h ? `${fmtB(l.bytes_24h)}` : (l.recording ? "无录像" : "未录像"));
  const segSub = l.count_24h ? `${l.count_24h} 段` : "24h 闭合";
  const covText = l.coverage_ms_24h > 0 ? fmtDur(l.coverage_ms_24h) : "0 分钟";
  const gapSub = l.coverage_ms_24h > 0 && l.gap_ms_24h > 0 ? `无保存 ${fmtDur(l.gap_ms_24h)}` : "索引覆盖";
  const dist = l.distribution || [];
  const distTotal = dist.reduce((a, d) => a + (d.bytes || 0), 0) || 1;
  const distHtml = dist.map((d) => {
    const pct = Math.max(2, Math.round((100 * (d.bytes || 0)) / distTotal));
    return `<div class="sl-dist-row">
      <span class="sl-dist-spec mono">${d.width}×${d.height} ${esc(String(d.codec || "").toUpperCase())}</span>
      <span class="sl-dist-track"><i class="sl-dist-fill" data-bar-pct="${pct}"></i></span>
      <span class="sl-dist-meta faint">${d.count} 段 · ${fmtB(d.bytes)} · ${fmtDur(d.coverage_ms)}</span>
    </div>`;
  }).join("");
  const openText = l.open
    ? `正在写入：${fmtB(l.open.bytes || 0)} · ${l.open.frames || 0} 帧 · 最近视频 ${l.open.last_video_ms ? fmtAgo(l.open.last_video_ms) : "—"}（未计入 24 小时闭合统计）`
    : "";
  const playLink = lat
    ? `<a class="btn sm ghost" href="#/playback?lens=${encodeURIComponent(l.lens)}&day=${dayKey(lat.start_ms)}&t=${lat.start_ms}" title="在回放页打开这个镜头最近保留的录像">回放</a>`
    : "";

  return `<article class="sl-card" data-store-lens="${esc(l.lens)}">
    <div class="sl-head">
      <div class="sl-title">
        <b>${esc(lensName(l.lens))}</b>
        <span class="badge">${esc(MODE_LABEL[l.mode] || l.mode || "—")}</span>
        ${qualityBadge(q)}
      </div>
      <div class="sl-links">
        ${playLink}
        <a class="btn sm ghost" href="#/cameras?lens=${encodeURIComponent(l.lens)}" title="到相机页查看或调整这个镜头">配置</a>
      </div>
    </div>

    <div class="sl-state">${esc(storageHealthText(l))}</div>

    <div class="sl-metrics">
      <div class="sl-metric">
        <span class="sl-metric-k">24h 闭合量</span>
        <strong class="sl-metric-v mono">${esc(bytesText)}</strong>
        <span class="sl-metric-s">${esc(segSub)}</span>
      </div>
      <div class="sl-metric">
        <span class="sl-metric-k">索引覆盖</span>
        <strong class="sl-metric-v mono">${esc(covText)}</strong>
        <span class="sl-metric-s">${esc(gapSub)}</span>
      </div>
      <div class="sl-metric">
        <span class="sl-metric-k">平均码率</span>
        <strong class="sl-metric-v mono">${esc(fmtKbps(l.bitrate_kbps))}</strong>
        <span class="sl-metric-s">${srcMedia ? esc(srcMedia.split(" · ")[0]) : "—"}</span>
      </div>
    </div>

    ${distHtml ? `<div class="sl-dist">${distHtml}<div class="faint fs-11">窗口内画质分布（按文件字节；不同分辨率的覆盖时长可能重叠）</div></div>` : ""}

    <details class="sl-diag">
      <summary>高级诊断与源流明细</summary>
      <div class="sl-diag-body">
        <div>当前原生源：${srcMedia ? esc(srcMedia) : "等待原生视频帧"}${maxText ? `（${esc(maxText)}）` : ""}${q && q.observed_at_ms ? ` · 观察于 ${fmtAgo(q.observed_at_ms)}` : ""}</div>
        <div>${esc(savedLine)}</div>
        ${q && q.reason ? `<div>${esc(q.reason)}</div>` : ""}
        <div>${esc(latLine)}</div>
        ${openText ? `<div>${esc(openText)}</div>` : ""}
      </div>
    </details>
  </article>`;
}

// ---- host housekeeping summary: null/missing is unknown, never 0 ----
function hkNum(v) { return typeof v === "number" && isFinite(v) ? v : null; }
function hkBool(v) { return typeof v === "boolean" ? v : null; }
function hkStr(v) { return typeof v === "string" && v ? v : null; }
function hkSize(v) { const n = hkNum(v); return n === null ? "未知" : fmtB(n); }
function hkInt(v, suffix) { const n = hkNum(v); return n === null ? "未知" : `${n}${suffix || ""}`; }
function hkTime(v) { const n = hkNum(v); return n && n > 0 ? new Date(n).toLocaleString() : "未知"; }
function hkAge(ms) {
  const n = hkNum(ms);
  if (n === null || n < 0) return "未知";
  const m = Math.floor(n / 60000);
  if (m < 60) return `${m} 分钟前`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} 小时前`;
  return `${Math.floor(h / 24)} 天前`;
}

function hkPartsText(parts) {
  const label = {
    recordings: "录像", archive: "归档", clips: "事件短片", thumbs: "缩略图",
    database: "数据库+WAL/SHM", backups: "备份", models: "模型/运行库",
    logs: "日志", cache: "缓存", docker: "Docker 文件", temp: "临时包", other: "其他",
  };
  return (parts || []).map((p) => {
    const b = hkNum(p && p.bytes);
    const ok = p && p.ok === false ? "（未统计）" : "";
    return `${label[p.key] || p.key} ${b === null ? "未知" : fmtB(b)}${ok}`;
  }).join(" · ");
}

function hkCardHTML(hk) {
  if (!hk || !hk.available) {
    return `<p class="field-help">${esc((hk && hk.reason) || "暂无宿主统计")}。这里只显示宿主清理脚本写入的脱敏摘要，不在页面执行宿主命令；未统计时不显示 0。</p>`;
  }
  const s = hk.summary || {};
  const stale = hk.stale === true || s.status === "stale";
  const fresh = s.freshness || {};
  const gen = hkTime(s.generated_at_ms);
  const genAge = hkAge(fresh.age_ms != null ? fresh.age_ms : (s.generated_at_ms ? Date.now() - s.generated_at_ms : null));
  const lc = s.last_cleanup || {};
  const vol = s.volume || {};
  const pu = s.project_usage || {};
  const im = s.images || {};
  const bk = s.backups || {};
  const sch = s.schedule || {};
  const errText = hkStr(s.error);
  const errs = Array.isArray(s.errors) ? s.errors.filter((x) => typeof x === "string" && x) : [];
  const rollbackKnown = hkBool(s.rollback_known != null ? s.rollback_known : im.rollback_known);
  const minPoints = hkBool(s.minimum_restore_points != null ? s.minimum_restore_points : bk.minimum_restore_points);
  const overBudget = hkBool(s.over_budget != null ? s.over_budget : bk.over_budget);
  const overReason = hkStr(s.over_budget_reason) || hkStr(bk.over_budget_reason);
  const invalidSets = hkNum(s.invalid_sets != null ? s.invalid_sets : bk.invalid_sets);
  const validSets = hkNum(bk.auto_sets);
  const restorableSets = hkNum(bk.restorable_sets);
  const autoMax = hkNum(bk.auto_max);
  const points = Array.isArray(bk.restore_points) ? bk.restore_points : [];
  const notReadyPoints = points.filter((p) => p && p.restore_ready === false);
  const alerts = [];
  if (rollbackKnown === false) alerts.push("回滚镜像未知：无法确认可回滚版本");
  if (rollbackKnown === null) alerts.push("回滚状态未知");
  if (minPoints === false) alerts.push("可恢复自动备份不足 2 个恢复点");
  if (minPoints === null) alerts.push("恢复点是否达标未知");
  if (overBudget === true) alerts.push(`保护集超出预算${overReason ? "：" + overReason : ""}`);
  if (overBudget === null) alerts.push("保护集预算状态未知");
  if (invalidSets !== null && invalidSets > 0) alerts.push(`无效自动备份 ${invalidSets} 套`);
  if (errText) alerts.push(`摘要错误：${errText}`);
  const alertTone = stale ? "warn" : (rollbackKnown === false || overBudget === true || minPoints === false || (invalidSets || 0) > 0 ? "err" : "warn");
  const alertHtml = alerts.length ? `<div class="msg ${alertTone} mb-2">${esc(alerts.join("；"))}</div>` : "";
  const lcResult = hkStr(lc.result);
  const hasNewSpace = lc.removed_item_logical_bytes != null || s.removed_item_logical_bytes != null ||
    lc.actual_physical_reclaim_bytes != null || s.actual_physical_reclaim_bytes != null;
  const logical = hkNum(lc.removed_item_logical_bytes != null ? lc.removed_item_logical_bytes :
    (s.removed_item_logical_bytes != null ? s.removed_item_logical_bytes :
      (hasNewSpace ? null : (lc.freed_bytes != null ? lc.freed_bytes : s.actual_freed_bytes))));
  const physical = hkNum(lc.actual_physical_reclaim_bytes != null ? lc.actual_physical_reclaim_bytes :
    (s.actual_physical_reclaim_bytes != null ? s.actual_physical_reclaim_bytes :
      (hasNewSpace ? (lc.actual_freed_bytes != null ? lc.actual_freed_bytes : s.actual_freed_bytes) : null)));
  const delta = physical === null ? null : hkNum(s.freed_delta_bytes);
  const lcLine = hkNum(lc.at_ms) ? `${hkTime(lc.at_ms)} · ${esc(lcResult || "未知")}` : "尚无清理记录";
  const lcExtra = hkNum(lc.at_ms) ? ` · 删除镜像 ${hkInt(lc.removed_images)} / 备份 ${hkInt(lc.removed_backups)} / 临时包 ${hkInt(lc.removed_tars)}` : "";
  const latestValidAt = hkNum(bk.latest_valid_at_ms);
  const latestValidAge = hkNum(bk.latest_valid_age_ms) != null ? hkAge(bk.latest_valid_age_ms) : (latestValidAt ? hkAge(Date.now() - latestValidAt) : "未知");
  const tmp = s.temp_tars || {};
  const volKnown = hkBool(vol.known);
  const volAlias = hkStr(vol.alias);
  const volLine = volKnown === false
    ? "卷容量未知（宿主未能读取）"
    : `总量 ${hkSize(vol.total_bytes)} · 已用 ${hkSize(vol.used_bytes)} · 可用 ${hkSize(vol.free_bytes)}`;

  return `${alertHtml}<div class="form-grid">
    <div class="disk-card c6">
      <div class="dim fs-12">本项目已知占用${pu.complete === false ? "（部分统计，有目录未统计）" : (hkBool(pu.complete) === null ? "（完整性未知）" : "")}</div>
      <div class="big">${hkSize(pu.total_bytes)}</div>
      <div class="dim fs-12">${esc(hkPartsText(pu.parts) || "尚无分类明细")}</div>
      <div class="faint fs-11 mt-1">由宿主脚本按目录实测；不含未列出的文件与卷外数据。临时包 ${hkInt(tmp.count, " 个")} / ${hkSize(tmp.bytes)}。</div>
    </div>
    <div class="disk-card c6">
      <div class="dim fs-12">卷容量${volAlias ? "（" + esc(volAlias) + "）" : ""}</div>
      <div class="fs-12 mt-1">${volLine}</div>
      <div class="faint fs-11 mt-1">卷容量与上面的逻辑目录分开统计，不能相加。</div>
    </div>
    <div class="disk-card c6">
      <div class="dim fs-12">镜像</div>
      <div class="big">${hkInt(im.kanjia_count)}<span class="dim fs-13"> 个 Kanjia 镜像</span></div>
      <div class="dim fs-12">当前 ${esc(hkStr(im.current_tag) || "未知")} · 回滚 ${esc(hkStr(im.rollback_tag) || "未知")} · ${hkSize(im.total_bytes)}</div>
      <div class="faint fs-11">回滚状态：${rollbackKnown === true ? "已确认" : (rollbackKnown === false ? "未知（无法确认可回滚版本）" : "未知")}</div>
    </div>
    <div class="disk-card c6">
      <div class="dim fs-12">可恢复自动备份</div>
      <div class="big">${hkInt(restorableSets)}<span class="dim fs-13"> / ${autoMax === null ? "未知" : autoMax} 个恢复点</span></div>
      <div class="dim fs-12">有效 ${hkInt(validSets)} 套 · 可恢复 ${hkInt(restorableSets)} 套 · 无效 ${hkInt(invalidSets)} 套 · 旧格式 ${hkInt(bk.legacy_files)} 个（${hkSize(bk.legacy_bytes)}）</div>
      ${notReadyPoints.length ? `<div class="dim fs-12">不可恢复 ${notReadyPoints.length} 套：${esc(notReadyPoints.slice(0, 3).map((p) => `${p.id || "?"}（${(Array.isArray(p.reasons) && p.reasons.length ? p.reasons : ["未知"]).join("/")}）`).join("；"))}${notReadyPoints.length > 3 ? " 等" : ""}</div>` : ""}
      <div class="dim fs-12">最近有效备份：${latestValidAt ? esc(hkTime(latestValidAt)) + "（" + latestValidAge + "）" : "未知"} · 自动组 ${hkSize(bk.valid_bytes != null ? bk.valid_bytes : s.valid_bytes)} / 总 ${hkSize(bk.total_bytes)}</div>
      <div class="dim fs-12">固定保留 ${hkInt(bk.pinned)} 组 · 保护 ${hkInt(bk.protected_sets)} 组（${hkSize(bk.protected_bytes)}） · 最长 ${hkInt(bk.max_age_days != null ? bk.max_age_days : s.max_age_days, " 天")} · 上限 ${hkSize(bk.max_bytes)}</div>
      <div class="faint fs-11">只有清单、哈希、SQLite 校验通过且镜像完整可加载的备份才算恢复点；旧格式备份没有清单，按未知处理，不自动删除。</div>
    </div>
    <div class="disk-card c6">
      <div class="dim fs-12">清理：计划估算 vs 已移除逻辑大小</div>
      <div class="fs-12">计划估算可清理：${hkSize(s.safe_cleanable_bytes)}</div>
      <div class="fs-12">最近已移除项目逻辑大小：${logical === null ? "未知（无记录）" : fmtB(logical)}</div>
      <div class="fs-12">物理回收：${physical === null ? "未知（未做同卷独占测量）" : fmtB(physical)}${delta === null ? "" : `（与估算差 ${delta >= 0 ? "+" : ""}${fmtB(delta)}）`}</div>
      <div class="dim fs-12">${lcLine}${lcExtra}</div>
      <div class="faint fs-11">Docker 显示大小与目录表观大小只是逻辑值，不等于实际回收；物理回收只在同卷独占测量时给出。</div>
    </div>
    <div class="disk-card c6">
      <div class="dim fs-12">维护计划</div>
      <div class="fs-12">间隔 ${hkInt(sch.interval_hours, " 小时")} · 上次尝试 ${hkTime(sch.last_attempt_ms)}（${esc(hkStr(sch.last_attempt_result) || "未知")}）</div>
      <div class="fs-12">上次成功 ${hkTime(sch.last_success_ms)}${hkStr(sch.last_backup_id) ? " · " + esc(sch.last_backup_id) : ""}</div>
      <div class="fs-12">宿主调度器：${hkBool(sch.scheduler_installed) === true ? `已安装${hkStr(sch.scheduler_kind) ? "（" + esc(sch.scheduler_kind) + "）" : ""}` : (hkBool(sch.scheduler_installed) === false ? "未检测到（不会自动执行）" : "未知")}</div>
      <div class="fs-12">下次运行：${hkNum(sch.next_run_estimated_ms) !== null ? `预计 ${esc(hkTime(sch.next_run_estimated_ms))}（按上次尝试 + 间隔推算，非调度器承诺）` : `未知（旧摘要 ${hkTime(sch.next_run_ms)}）`}</div>
      ${hkStr(sch.last_error) ? `<div class="fs-12">最近错误：${esc(sch.last_error)}</div>` : ""}
      <div class="faint fs-11">上次成功与当前状态分开显示；当前失败不会覆盖上次成功时间。</div>
    </div>
  </div>
  ${errs.length ? `<div class="faint fs-11 mt-2">宿主统计错误项：${esc(errs.join("；"))}</div>` : ""}
  <div class="faint fs-11 mt-2">统计生成于 ${esc(gen)}（${esc(genAge)}）${stale ? " · 已过期，显示的是最近一次成功结果" : ""} · 状态 ${esc(hkStr(s.status) || "未知")}${s.freshness && s.freshness.stale === true ? " · 摘要自报过期" : ""}</div>`;
}

export function renderRec(ctx) {
  const { body, state, save, num, txt, saveBtn } = ctx;
  const cfg = state.cfg;
  const cams = state.cams;
  const ai = state.ai;
  const store = state.store;
  const hk = state.hk;

  function aiTargetAffectedCount() {
    const rm = (cams && cams.record_modes) || {};
    let n = 0;
    for (const id of Object.keys(rm)) {
      const s = rm[id] || {};
      if (s.configured === "ai_targets" || s.effective === "ai_targets") n++;
    }
    return n;
  }

  function aiTargetEnabledCounts() {
    const rm = (cams && cams.record_modes) || {};
    const byId = {};
    for (const c of (cams && cams.cameras) || []) for (const l of c.lenses || []) byId[l.id] = l;
    let enabled = 0;
    let disabled = 0;
    for (const id of Object.keys(rm)) {
      const s = rm[id] || {};
      if (s.configured !== "ai_targets" && s.effective !== "ai_targets") continue;
      const l = byId[id];
      if (l && l.enabled && l.record) enabled++; else disabled++;
    }
    return { enabled, disabled };
  }

  function aiTargetPolicyCounts() {
    const rm = (cams && cams.record_modes) || {};
    const pv = (cams && cams.record_policies) || {};
    let shared = 0;
    let custom = 0;
    for (const id of Object.keys(rm)) {
      const s = rm[id] || {};
      if (s.configured !== "ai_targets" && s.effective !== "ai_targets") continue;
      if (pv[id] && pv[id].source === "lens") custom++; else shared++;
    }
    return { shared, custom, total: shared + custom };
  }

  function aiTargetStatusText() {
    const parts = [];
    if (ai && ai.ready) parts.push("AI 检测可用");
    else if (ai) parts.push("AI 检测不可用" + (ai.error ? "：" + ai.error : (ai.enabled ? "：模型未就绪" : "：未在设置中开启")));
    else parts.push("AI 检测状态未知");
    const rm = (cams && cams.record_modes) || {};
    const fb = Object.values(rm).filter((s) => s && s.fallback).length;
    const cnt = aiTargetEnabledCounts();
    if (cnt.enabled || cnt.disabled) {
      parts.push(`当前 ${cnt.enabled} 路已开启 AI 目标录像` + (cnt.disabled ? `，另有 ${cnt.disabled} 路已配置但未开启录像或已停用` : ""));
    } else {
      parts.push("当前没有镜头配置为 AI 目标录像");
    }
    if (fb) parts.push(`当前有 ${fb} 路正在回退到移动录像`);
    else parts.push("当前没有镜头处于回退状态");
    return esc(parts.join("；"));
  }

  const rec = (store && store.recordings) || {};
  const used = (rec.total_bytes || 0) - (rec.free_bytes || 0);
  const usedPct = rec.total_bytes ? (100 * used) / rec.total_bytes : 0;
  const polCnt = aiTargetPolicyCounts();

  body.innerHTML = `
    <div class="card">
      <div class="card-head"><h3>录像存储位置</h3><span class="sub right">目录、模式与归档</span></div>
      <div class="card-body">
        <div class="form-grid">
          <label class="field c6">
            <span>录像目录（绝对路径，建议放在大盘上）</span>
            <input id="sRecDir" value="${esc(cfg.recordings_dir || "")}" placeholder="/vol5/1000/kanjia/data/recordings">
            <span class="field-help">改目录只影响之后写入的新段；旧段留在原处，需要手动迁移。</span>
          </label>
          <label class="field c6">
            <span>转码缓存目录</span>
            <input id="sCacheDir" value="${esc(cfg.cache_dir || "")}" placeholder="/vol5/1000/kanjia/data/cache">
            <span class="field-help">HLS 切片与临时文件，可清空。</span>
          </label>
          <label class="field c4">
            <span>缓存上限（GB，0 = 不限）</span>
            <input id="sCacheLimit" type="number" min="0" max="4096" value="${cfg.cache_limit_gb ?? 20}">
          </label>
          <label class="field c4">
            <span>默认录像模式</span>
            <select id="sRecMode">
              <option value="continuous" ${(cfg.record_mode || "continuous") === "continuous" ? "selected" : ""}>连续录制（全部保存）</option>
              <option value="motion" ${cfg.record_mode === "motion" ? "selected" : ""}>仅在有动静时（省空间）</option>
              <option value="ai_targets" ${cfg.record_mode === "ai_targets" ? "selected" : ""}>AI 目标录像（只保留目标片段）</option>
            </select>
            <span class="field-help">单个镜头可在「设备」页覆盖；全局默认影响「跟随全局」的镜头。</span>
          </label>
          <label class="field inline c4">
            <div>
              <span>录像声音</span>
              <p class="field-help">把摄像头的声音一起录下来（米家有效；RTSP 仅视频轨）</p>
            </div>
            <span class="sw"><input id="sAudio" type="checkbox" ${cfg.audio !== false ? "checked" : ""}></span>
          </label>
        </div>

        <details id="sAITargetBox" class="set-subcard mt-3" ${(cfg.record_mode === "ai_targets" || aiTargetAffectedCount() > 0) ? "open" : ""}>
          <summary class="set-subcard-sum">
            <b>公共 AI 目标录像规则</b>
            <span class="faint fs-12">配置为 AI 目标录像 ${aiTargetAffectedCount()} 路（公共 ${polCnt.shared} · 自定义 ${polCnt.custom}；按镜头调整请到「设备」页）</span>
          </summary>
          <div class="form-grid mt-3">
            <div class="field c6">
              <span>目标类别（AI 目标录像只保存这些类别）</span>
              <div class="chips">
                <label class="chk"><input type="checkbox" id="sAITPerson" ${(cfg.ai_target_classes || []).includes("person") ? "checked" : ""}><span>人</span></label>
                <label class="chk"><input type="checkbox" id="sAITVehicle" ${(cfg.ai_target_classes || []).includes("vehicle") ? "checked" : ""}><span>车辆</span></label>
                <label class="chk"><input type="checkbox" id="sAITPet" ${(cfg.ai_target_classes || []).includes("pet") ? "checked" : ""}><span>动物</span></label>
              </div>
              <span class="field-help">只有连续两帧跟踪确认且达到类别阈值的检测才会触发录像；人脸识别不是录像门槛。</span>
            </div>
            <label class="field c3">
              <span>目标出现前保留（秒，0–30）</span>
              <input id="sAITPre" type="number" min="0" max="30" value="${cfg.ai_target_pre_sec ?? 5}">
              <span class="field-help">有界内存预录缓冲，默认 5 秒。</span>
            </label>
            <label class="field c3">
              <span>目标消失后继续录（秒，5–60）</span>
              <input id="sAITPost" type="number" min="5" max="60" value="${cfg.ai_target_post_sec ?? 10}">
              <span class="field-help">最后一个目标离开后继续录。</span>
            </label>
            <label class="field inline c12">
              <div>
                <span>AI 不可用时回退到普通移动录像</span>
                <p class="field-help">AI 进程、模型或解码链路不健康时自动回退；AI 健康时的漏检无法补回。</p>
              </div>
              <span class="sw"><input id="sAITFallback" type="checkbox" ${cfg.ai_target_fallback !== false ? "checked" : ""}></span>
            </label>
            <div class="field c12">
              <div class="msg" id="sAITStatus">${aiTargetStatusText()}</div>
              <span class="field-help">视频流持续接收，预录窗口保存在有界内存中。</span>
            </div>
          </div>
        </details>

        <div class="form-grid mt-3">
          <label class="field c5">
            <span>归档目录（绝对路径，留空 = 不归档）</span>
            <input id="sArchDir" value="${esc(cfg.archive_dir || "")}" placeholder="/vol1/backup/kanjia-recordings">
            <span class="field-help">第二块盘或网络挂载，只复制或搬走老段。</span>
          </label>
          <label class="field c3">
            <span>多少天前的录像归档（0 = 关闭）</span>
            <input id="sArchDays" type="number" min="0" max="3650" value="${cfg.archive_after_days ?? 0}">
            <span class="field-help">需小于保留天数，每小时运行。</span>
          </label>
          <label class="field inline c4">
            <div>
              <span>归档后删除本地文件</span>
              <p class="field-help">不勾各留一份；勾上则搬到归档盘腾空间</p>
            </div>
            <span class="sw"><input id="sArchMove" type="checkbox" ${cfg.archive_move ? "checked" : ""}></span>
          </label>
        </div>

        <div class="row mt-3">
          <button class="btn sm ghost" id="sCheckRec">检查录像目录</button>
          <button class="btn sm ghost" id="sCheckCache">检查缓存目录</button>
          <button class="btn sm ghost" id="sArchNow">立即归档一次</button>
          <span class="grow"></span>
          <span class="dim fs-12" id="sDirMsg"></span>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>磁盘状态</h3><span class="sub right mono">${esc(rec.path || "")}</span></div>
      <div class="card-body">
        <div class="form-grid">
          <div class="disk-card c6">
            <div class="dim fs-12">已用 / 总量</div>
            <div class="big">${fmtB(used)} <span class="dim fs-13">/ ${fmtB(rec.total_bytes || 0)}</span></div>
            <div class="meter"><div id="sDiskBar" class="${usedPct >= cfg.water_percent ? "meter-danger" : "meter-accent"}"></div></div>
            <div class="dim fs-12">${usedPct.toFixed(1)}% 已用 · 剩余 ${fmtB(rec.free_bytes || 0)}</div>
          </div>
          <div class="disk-card c6">
            <div class="dim fs-12">录像占用</div>
            <div class="big">${fmtB(store ? store.bytes : 0)}</div>
            <div class="dim fs-12">${(store && store.segments) || 0} 段 · 最旧 ${store && store.oldest_ms ? fmtAgo(store.oldest_ms) : "—"}</div>
          </div>
          <div class="disk-card c6">
            <div class="dim fs-12">过去 24 小时已闭合录像</div>
            <div class="big">${store && store.stats_error ? "统计失败" : (store && store.count_24h ? fmtB(store.bytes_24h || 0) : "数据不足")}</div>
            <div class="dim fs-12">${store && store.stats_error ? esc(store.stats_error) : (store && store.count_24h ? `${store.count_24h} 段 · 与 24 小时窗口相交的闭合分段整文件字节` : "还没有可用的 24 小时样本")}</div>
            ${store && store.lenses ? `<div class="dim fs-12">已开启录像 ${store.recording_enabled || 0} 路 / 共 ${store.lenses.length} 路镜头</div>` : ""}
            ${store && store.bytes_24h_estimate ? `<div class="dim fs-12">窗口内估计 ${fmtB(store.bytes_24h_estimate)}（跨窗口段按时长分摊）</div>` : ""}
            ${store && store.estimate_continuous_24h_bytes ? `<div class="dim fs-12">假设这 ${store.recording_enabled || 0} 路 24 小时连续录制约 ${fmtB(store.estimate_continuous_24h_bytes)}/天（按原生码率估算）</div>` : ""}
            ${store && store.capacity_paused ? `<div class="msg err mt-2" data-capacity-paused>容量不足，录制已暂停：录像卷低于安全余量。恢复后会自动继续。</div>` : ""}
          </div>
          <div class="disk-card c6">
            <div class="dim fs-12">近期写入速度（历史估算）</div>
            <div class="big">${fmtB((store && store.bytes_per_day) || 0)}<span class="dim fs-13">/天</span></div>
            <div class="dim fs-12">按近期写入速度约还能录 ${store && store.days_left ? Math.floor(store.days_left) : "—"} 天（保留天数在下方单独设置）</div>
          </div>
        </div>
        ${store && store.lenses && store.lenses.length ? (() => {
          const recL = store.lenses.filter((l) => l.recording);
          const offL = store.lenses.filter((l) => !l.recording);
          return `${recL.length ? `<div class="section-title mt-3">已开启录像（${recL.length} 路）</div><div class="sl-grid mt-2">${recL.map(storageLensCard).join("")}</div>` : ""}
            ${offL.length ? `<div class="section-title mt-3">未开启录像（${offL.length} 路）</div><div class="sl-grid mt-2">${offL.map(storageLensCard).join("")}</div>` : ""}
            <p class="field-help mt-2">“24h 闭合量”只统计已闭合且仍在保留中的分段；正在写入的段收在高级诊断里。“索引覆盖”是录像索引在窗口内的并集；非连续模式待命期无保存属正常策略。</p>`;
        })() : ""}
        ${rec.writable === false ? `<div class="msg err mt-2">目录当前不可写：${esc(rec.message || "")}</div>` : ""}
      </div>
    </div>

    <div class="card" data-hk-card>
      <div class="card-head"><h3>本项目占用与维护</h3><span class="sub right">宿主只读统计</span></div>
      <div class="card-body">${hkCardHTML(hk)}</div>
    </div>

    <div class="card">
      <div class="card-head"><h3>转码缓存</h3><span class="sub right mono" id="sCachePath">${esc(cfg.cache_dir || "")}</span></div>
      <div class="card-body">
        <div class="form-grid">
          <div class="disk-card c6">
            <div class="dim fs-12">已用 / 上限</div>
            <div class="big" id="sCacheUse">—</div>
            <div class="meter"><div id="sCacheBar" class="meter-accent"></div></div>
            <div class="dim fs-12" id="sCacheHint">上限 ${cfg.cache_limit_gb ?? 20} GB，超出后每小时清理最旧的文件</div>
          </div>
          <div class="disk-card c6">
            <div class="dim fs-12">文件数 / 最旧</div>
            <div class="big" id="sCacheFiles">—</div>
            <div class="dim fs-12" id="sCacheOld">—</div>
          </div>
        </div>
        <div class="row mt-3">
          <span class="dim fs-12" id="sCacheMsg"></span>
          <span class="grow"></span>
          <button class="btn sm ghost" id="sCachePreview">预览清理</button>
          <button class="btn sm" id="sCachePurge">立即清理</button>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>事件短片</h3><span class="sub right">不改变原始录像模式</span></div>
      <div class="card-body">
        <p class="field-help mb-3">每个正常视频事件在触发时自动保存一段短片：默认前 5 秒 + 事件 + 后 10 秒。短片独立存放，按「事件保留」天数清理，与原始录像的保留天数无关。</p>
        <div class="form-grid">
          <label class="field inline c6">
            <div>
              <span>自动保存事件短片</span>
              <p class="field-help">每个新事件自动生成一段可播放短片；关闭不影响已有短片</p>
            </div>
            <span class="sw"><input id="sClipEnabled" type="checkbox" ${cfg.event_clip_enabled !== false ? "checked" : ""}></span>
          </label>
          <label class="field c3">
            <span>短片前段（秒，0–15）</span>
            <input id="sClipPre" type="number" min="0" max="15" value="${cfg.event_clip_pre_sec ?? 5}">
            <span class="field-help">从触发前缓存取，起点取决于关键帧。</span>
          </label>
          <label class="field c3">
            <span>短片后段（秒，5–30）</span>
            <input id="sClipPost" type="number" min="5" max="30" value="${cfg.event_clip_post_sec ?? 10}">
            <span class="field-help">触发后继续收集再封装。</span>
          </label>
          <div class="field c12">
            <span>短片占用（实际文件）</span>
            ${(() => {
              const c = store && store.clips;
              if (!c) return '<div class="dim fs-12">还没有统计</div>';
              return `<div class="fs-13" id="sClipInv">正在核实短片文件…</div>
                <div class="dim fs-12" id="sClipInvSub">数据库记录 ${c.total || 0} 条 · 24 小时新增 ${c.count_24h || 0} 段 / ${fmtB(c.bytes_24h || 0)}（按短片写入时间）</div>
                <div class="dim fs-12">生成中 ${c.pending || 0} · 失败 ${c.failed || 0} · 无原始素材 ${c.unavailable || 0}</div>`;
            })()}
            <span class="field-help">「已核实占用」是对短片目录真实文件的分页只读统计（有缓存），未核实记录不计入已核实占用。</span>
          </div>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>分段与保留</h3><span class="sub right">修改后点右下角保存生效</span></div>
      <div class="card-body">
        <div class="form-grid">
          <label class="field c4"><span>分段时长（秒）</span><input id="sSeg" type="number" min="60" max="3600" value="${cfg.segment_sec}">
            <span class="field-help">只按关键帧切分，实际段长 ≥ 该值。改后需重启。</span></label>
          <label class="field c4"><span>录像保留（天，0 = 永久）</span><input id="sRetain" type="number" min="0" max="3650" value="${cfg.retain_days}">
            <span class="field-help">原始录像文件（含 AI 目标片段）的保留天数。</span></label>
          <label class="field c4"><span>事件保留（天）</span><input id="sEvRetain" type="number" min="0" max="3650" value="${cfg.event_retain_days}">
            <span class="field-help">事件列表、缩略图与事件剪辑的保留天数。</span></label>
          <label class="field c4"><span>磁盘水位（%）</span><input id="sWater" type="number" min="50" max="95" value="${cfg.water_percent}">
            <span class="field-help">超过就从最旧的段开始删。</span></label>
          <label class="field c4"><span>最小剩余空间（GB）</span><input id="sMinFree" type="number" min="1" max="500" value="${cfg.min_free_gb}"></label>
        </div>
      </div>
      <div class="card-foot">
        <span class="grow"></span>
        <button class="btn primary" id="sSave">${icon("check")}保存</button>
      </div>
    </div>`;

  // Apply dynamic meter widths via DOM style (keeps HTML template free of inline styles).
  const diskBar = body.querySelector("#sDiskBar");
  if (diskBar) diskBar.style.width = `${Math.min(100, Math.max(0, usedPct)).toFixed(1)}%`;
  body.querySelectorAll("[data-bar-pct]").forEach((el) => {
    el.style.width = `${el.dataset.barPct}%`;
  });

  // P2 fix (KJ-R42-007): fetch real clip file inventory inside `sec=rec` where
  // `#sClipInv` actually lives instead of in `maint`.
  const clipLine = body.querySelector("#sClipInv");
  if (clipLine) {
    (async () => {
      try {
        const r = await api("/api/maintenance/clips/inventory", { timeout: 60000 });
        if (!body.contains(clipLine)) return;
        const inv = r.result || {};
        const unverified = inv.unverified || 0;
        const tail = unverified > 0 ? `（仍有 ${unverified} 条未核实）` : "（全部已核实）";
        clipLine.textContent = `已核实短片占用 ${fmtB(inv.known_bytes || 0)}（${inv.verified || 0} 个${tail}）`;
        const sub = body.querySelector("#sClipInvSub");
        if (sub) {
          const extra = [];
          if (inv.missing) extra.push(`文件缺失 ${inv.missing}`);
          if (inv.unknown) extra.push(`状态未知 ${inv.unknown}`);
          if (inv.failed) extra.push(`失败 ${inv.failed}`);
          if (inv.blocked) extra.push(`策略阻止 ${inv.blocked}`);
          if (inv.unavailable) extra.push(`无素材 ${inv.unavailable}`);
          if (inv.pending) extra.push(`生成中 ${inv.pending}`);
          if (inv.truncated) extra.push("扫描已截断");
          const scanned = `扫描 ${inv.scanned || 0} 条引用${extra.length ? " · " + extra.join(" · ") : ""}`;
          sub.textContent = sub.textContent + " · " + scanned;
        }
      } catch (e) {
        if (body.contains(clipLine)) {
          clipLine.textContent = "短片文件占用暂未核实（" + (e.message || "扫描失败") + "）";
        }
      }
    })();
  }

  const check = async (path, btnSel) => {
    const btn = body.querySelector(btnSel);
    btn.disabled = true;
    const msg = body.querySelector("#sDirMsg");
    msg.textContent = "检查中…";
    try {
      const r = await api("/api/storage/check", { method: "POST", body: { path } });
      msg.textContent = r.ok ? `可写 · 剩余 ${fmtB(r.free_bytes)}` : (r.message || "不可用");
      msg.className = r.ok ? "dim fs-12" : "err fs-12";
      toast(r.ok ? "目录可写" : (r.message || "目录不可用"), r.ok ? "ok" : "err");
    } catch (e) {
      msg.textContent = e.message;
    } finally {
      btn.disabled = false;
    }
  };
  saveBtn("#sCheckRec", () => check(txt("#sRecDir"), "#sCheckRec"));
  saveBtn("#sCheckCache", () => check(txt("#sCacheDir"), "#sCheckCache"));
  saveBtn("#sArchNow", async () => {
    const msg = body.querySelector("#sDirMsg");
    msg.className = "dim fs-12";
    msg.textContent = "归档中…";
    try {
      const r = await api("/api/maintenance/archive", { method: "POST", body: {} });
      const x = r.result || {};
      const parts = [`候选 ${x.candidates || 0}`, `复制 ${x.copied || 0}`, `跳过 ${x.present || 0}`, `失败 ${x.failed || 0}`, fmtB(x.bytes || 0)];
      if (x.moved) parts.push(`已搬走 ${x.moved}`);
      msg.textContent = parts.join(" · ");
      toast(x.failed ? "归档完成，有失败项" : "归档完成", x.failed ? "err" : "ok");
    } catch (e) {
      msg.className = "err fs-12";
      msg.textContent = e.message;
      toast(e.message, "err");
    }
  });

  saveBtn("#sSave", () => save({
    recordings_dir: txt("#sRecDir"),
    cache_dir: txt("#sCacheDir"),
    cache_limit_gb: num("#sCacheLimit"),
    record_mode: body.querySelector("#sRecMode") ? body.querySelector("#sRecMode").value : undefined,
    ai_target_classes: ["person", "vehicle", "pet"].filter((c) => {
      const el = body.querySelector(c === "person" ? "#sAITPerson" : c === "vehicle" ? "#sAITVehicle" : "#sAITPet");
      return el && el.checked;
    }),
    ai_target_pre_sec: num("#sAITPre"),
    ai_target_post_sec: num("#sAITPost"),
    ai_target_fallback: body.querySelector("#sAITFallback") ? body.querySelector("#sAITFallback").checked : undefined,
    audio: body.querySelector("#sAudio") ? body.querySelector("#sAudio").checked : undefined,
    archive_dir: txt("#sArchDir"),
    archive_after_days: num("#sArchDays"),
    archive_move: body.querySelector("#sArchMove") ? body.querySelector("#sArchMove").checked : undefined,
    event_clip_enabled: body.querySelector("#sClipEnabled") ? body.querySelector("#sClipEnabled").checked : undefined,
    event_clip_pre_sec: num("#sClipPre"),
    event_clip_post_sec: num("#sClipPost"),
    segment_sec: num("#sSeg"),
    retain_days: num("#sRetain"),
    event_retain_days: num("#sEvRetain"),
    water_percent: num("#sWater"),
    min_free_gb: num("#sMinFree"),
  }));

  const cacheMsg = body.querySelector("#sCacheMsg");
  const loadCache = async () => {
    try {
      const c = await api("/api/cache");
      const pathEl = body.querySelector("#sCachePath");
      if (!pathEl) return;
      const pct = c.limit_bytes ? Math.min(100, (100 * c.bytes) / c.limit_bytes) : 0;
      pathEl.textContent = c.path || "";
      body.querySelector("#sCacheUse").innerHTML =
        `${fmtB(c.bytes)} <span class="dim fs-13">/ ${c.limit_bytes ? fmtB(c.limit_bytes) : "不限"}</span>`;
      body.querySelector("#sCacheFiles").textContent = `${c.files ?? 0} 个文件`;
      body.querySelector("#sCacheOld").textContent = c.oldest_ms ? `最旧 ${fmtAgo(c.oldest_ms)}` : "还没有缓存文件";
      const bar = body.querySelector("#sCacheBar");
      bar.style.width = `${pct.toFixed(1)}%`;
      bar.className = pct >= 90 ? "meter-danger" : "meter-accent";
    } catch (e) {
      if (cacheMsg) cacheMsg.textContent = "读取缓存信息失败：" + e.message;
    }
  };
  loadCache();

  saveBtn("#sCachePreview", async () => {
    cacheMsg.textContent = "统计中…";
    try {
      const r = await api("/api/cache/purge", { method: "POST", body: { dry_run: true } });
      const res = r.result || {};
      cacheMsg.textContent = res.candidates
        ? `将删除 ${res.candidates} 个文件，释放 ${fmtB(res.candidate_bytes)}`
        : "没有可清理的文件（10 分钟内写入的会跳过）";
    } catch (e) { cacheMsg.textContent = e.message; }
  });
  saveBtn("#sCachePurge", async () => {
    if (!(await confirmDialog({ title: "清理转码缓存", text: "只删除缓存目录里的临时文件，不动录像。正在播放的切片会跳过。", okText: "清理" }))) return;
    cacheMsg.textContent = "清理中…";
    try {
      const r = await api("/api/cache/purge", { method: "POST", body: { dry_run: false } });
      const res = r.result || {};
      toast(res.removed ? `已删除 ${res.removed} 个文件，释放 ${fmtB(res.removed_bytes)}` : "没有可清理的文件", res.removed ? "ok" : "warn");
      loadCache();
    } catch (e) { cacheMsg.textContent = e.message; toast(e.message, "err"); }
  });
}

export async function renderPlan(ctx) {
  const { body, state, lenses, save } = ctx;
  const cfg = state.cfg;
  body.innerHTML = `<div class="spin-row"><div class="spinner"></div>正在加载计划…</div>`;
  let data = { schedules: [], active: [] };
  try {
    data = await api("/api/schedules");
  } catch (e) {
    body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
    return;
  }
  const rows = data.schedules || [];
  const active = data.active || [];
  const nameOf = (id) => {
    if (!id) return "全部镜头";
    const hit = lenses().find((x) => x.lens.id === id);
    return hit ? hit.lens.name : id;
  };

  const table = rows.length
    ? rows.map((sc, i) => `<tr>
        <td><b>${esc(sc.name)}</b></td>
        <td>${sc.enabled ? (active[i] ? `<span class="badge ok">生效中</span>` : `<span class="badge">未到时段</span>`) : `<span class="badge">已停用</span>`}</td>
        <td class="num">${hhmm(sc.start_min)}–${hhmm(sc.end_min)}</td>
        <td>${DAY_NAMES.filter((_, d) => sc.days & (1 << d)).join("") || "—"}</td>
        <td>${esc(nameOf(sc.lens_id))}</td>
        <td>${sc.motion ? `<span class="badge ok dot">运动</span>` : `<span class="badge">运动</span>`}</td>
        <td>${sc.ai ? `<span class="badge ok dot">AI</span>` : `<span class="badge">AI</span>`}</td>
        <td>${sc.notify ? `<span class="badge ok dot">通知</span>` : `<span class="badge">通知</span>`}</td>
        <td><div class="chips">
          <button class="btn sm ghost" data-plan-edit="${sc.id}">编辑</button>
          <button class="btn sm ghost" data-plan-toggle="${sc.id}">${sc.enabled ? "停用" : "启用"}</button>
          <button class="btn sm ghost danger" data-plan-del="${sc.id}">删除</button>
        </div></td></tr>`).join("")
    : `<tr><td colspan="9"><div class="empty">${icon("clock")}<b>还没有计划</b>没有计划时按镜头/相机/全局的三层开关照常检测。</div></td></tr>`;

  const typeDays = cfg.event_retain_by_type || {};
  const typeField = (key, label) => `<label class="field c4"><span>${label}（天）</span>
    <input id="rt-${key}" type="number" min="0" max="3650" step="1" value="${Number(typeDays[key] || 0)}">
    <span class="field-help">0 表示沿用上面的统一保留天数</span></label>`;

  body.innerHTML = `
    <div class="card">
      <div class="card-head"><h3>分时段计划</h3>
        <span class="sub right">计划生效时仅时间窗内做检测；计划外静默</span></div>
      <div class="card-body">
        <div class="chips">
          <button class="btn sm primary" id="plAdd">${icon("plus")}新建计划</button>
          <button class="btn sm ghost" id="plReload">${icon("refresh")}刷新当前状态</button>
        </div>
        <p class="field-help mt-2">规则：镜头专属计划优先于「全部镜头」计划；同一镜头多个窗口取并集；跨零点（如 22:00–06:00）算到次日凌晨。</p>
      </div>
      <div class="table-wrap">
        <table class="tbl">
          <thead><tr><th>名称</th><th>状态</th><th>时间窗</th><th>星期</th><th>镜头</th><th>运动</th><th>AI</th><th>通知</th><th>操作</th></tr></thead>
          <tbody>${table}</tbody>
        </table>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>按类型保留事件</h3>
        <span class="sub right">当前统一保留 ${cfg.event_retain_days || 0} 天 · 0 = 永久</span></div>
      <div class="card-body">
        <div class="form-grid">
          ${typeField("person", "人")}
          ${typeField("vehicle", "车")}
          ${typeField("pet", "宠物")}
          ${typeField("motion", "移动")}
          ${typeField("object", "物体")}
        </div>
        <p class="field-help mt-2">录像段的保留仍由「录像与存储 → 保留天数」决定，这里只管事件与缩略图/切片。</p>
      </div>
      <div class="card-foot">
        <span class="grow"></span>
        <button class="btn primary" id="rtSave">${icon("check")}保存保留策略</button>
      </div>
    </div>`;

  body.querySelector("#plReload").onclick = () => renderPlan(ctx);
  body.querySelector("#plAdd").onclick = () => editPlan(ctx, null);
  body.querySelector("#rtSave").onclick = async () => {
    const patch = {};
    for (const key of ["person", "vehicle", "pet", "motion", "object"]) {
      const v = Math.max(0, Math.min(3650, Number(body.querySelector(`#rt-${key}`).value) || 0));
      if (v > 0) patch[key] = v;
    }
    await save({ event_retain_by_type: patch }, "保留策略已保存");
  };

  body.querySelectorAll("[data-plan-edit]").forEach((b) => {
    b.onclick = () => editPlan(ctx, rows.find((x) => String(x.id) === b.dataset.planEdit));
  });
  body.querySelectorAll("[data-plan-del]").forEach((b) => {
    b.onclick = async () => {
      const sc = rows.find((x) => String(x.id) === b.dataset.planDel);
      if (!(await confirmDialog({ title: "删除计划？", text: `「${sc.name}」删除后，该时间段恢复按三层开关检测。`, okText: "删除", danger: true }))) return;
      try {
        await api(`/api/schedules/${sc.id}`, { method: "DELETE" });
        toast("已删除", "ok");
        renderPlan(ctx);
      } catch (e) { toast(e.message, "err", 4000); }
    };
  });
  body.querySelectorAll("[data-plan-toggle]").forEach((b) => {
    b.onclick = async () => {
      const sc = rows.find((x) => String(x.id) === b.dataset.planToggle);
      try {
        await api(`/api/schedules/${sc.id}`, {
          method: "PATCH",
          body: {
            name: sc.name, enabled: !sc.enabled, days: sc.days,
            start_min: sc.start_min, end_min: sc.end_min, lens_id: sc.lens_id || "",
            motion: sc.motion, ai: sc.ai, notify: sc.notify,
          },
        });
        renderPlan(ctx);
      } catch (e) { toast(e.message, "err", 4000); }
    };
  });
}

function editPlan(ctx, sc) {
  const isNew = !sc;
  const days = sc ? sc.days : 127;
  const opts = ctx.lenses().map((x) => `<option value="${esc(x.lens.id)}" ${sc && sc.lens_id === x.lens.id ? "selected" : ""}>${esc(x.cam.name)} · ${esc(x.lens.name)}</option>`).join("");
  const m = modal({
    title: isNew ? "新建计划" : "编辑计划",
    wide: true,
    html: `
      <div class="form-grid">
        <label class="field c6"><span>名称</span>
          <input id="planName" type="text" maxlength="40" value="${esc(sc ? sc.name : "")}" placeholder="例如：夜间看守"></label>
        <label class="field c3"><span>开始</span><input id="planStart" type="time" value="${hhmm(sc ? sc.start_min : 22 * 60)}"></label>
        <label class="field c3"><span>结束</span><input id="planEnd" type="time" value="${hhmm(sc ? sc.end_min : 7 * 60)}"></label>
      </div>
      <div class="field mt-3"><span>星期</span>
        <div class="chips" id="planDays">${DAY_NAMES.map((n, d) =>
          `<button type="button" class="chip-btn ${days & (1 << d) ? "on" : ""}" data-day="${d}">周${n}</button>`).join("")}</div>
      </div>
      <div class="form-grid mt-3">
        <label class="field c6"><span>适用镜头</span>
          <select id="planLens"><option value="">全部镜头</option>${opts}</select>
          <span class="field-help">镜头专属计划优先于「全部镜头」计划</span></label>
        <div class="field c6"><span>这段时间内</span>
          <div class="chips">
            <label class="sw"><input id="planMotion" type="checkbox" ${!sc || sc.motion ? "checked" : ""}><span>运动检测</span></label>
            <label class="sw"><input id="planAI" type="checkbox" ${!sc || sc.ai ? "checked" : ""}><span>AI 检测</span></label>
            <label class="sw"><input id="planNotify" type="checkbox" ${!sc || sc.notify ? "checked" : ""}><span>发通知</span></label>
          </div>
        </div>
      </div>
      <p class="field-help mt-2">计划外时段：该镜头不检测、不录像触发、不发通知。若只想限制通知而保持检测，把「运动/AI」都勾上、只取消「发通知」。</p>`,
    footer: `<button class="btn" data-close>取消</button><button class="btn primary" id="planSave">${isNew ? "创建" : "保存"}</button>`,
  });

  m.body.querySelector("#planDays").onclick = (e) => {
    const b = e.target.closest("button[data-day]");
    if (b) b.classList.toggle("on");
  };
  m.foot.querySelector("#planSave").onclick = async (e) => {
    const btn = e.currentTarget;
    const picked = [...m.body.querySelectorAll("#planDays .chip-btn.on")].reduce((acc, b) => acc | (1 << Number(b.dataset.day)), 0);
    const payload = {
      name: m.body.querySelector("#planName").value.trim(),
      enabled: sc ? sc.enabled : true,
      days: picked,
      start_min: toMin(m.body.querySelector("#planStart").value),
      end_min: toMin(m.body.querySelector("#planEnd").value),
      lens_id: m.body.querySelector("#planLens").value,
      motion: m.body.querySelector("#planMotion").checked,
      ai: m.body.querySelector("#planAI").checked,
      notify: m.body.querySelector("#planNotify").checked,
    };
    if (!payload.name) { toast("计划名称不能为空", "err"); return; }
    if (!picked) { toast("至少选择一天", "err"); return; }
    btn.disabled = true;
    try {
      if (isNew) await api("/api/schedules", { method: "POST", body: payload });
      else await api(`/api/schedules/${sc.id}`, { method: "PATCH", body: payload });
      toast(isNew ? "计划已创建" : "计划已保存", "ok");
      m.close();
      renderPlan(ctx);
    } catch (err) {
      toast(err.message, "err", 4000);
    } finally {
      btn.disabled = false;
    }
  };
}
