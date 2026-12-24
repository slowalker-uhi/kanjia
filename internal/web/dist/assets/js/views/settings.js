// views/settings.js — nine sections: storage, motion (global + per lens, 16x16
// detection grid, 8x8 exclude zones), AI (classes, self-test), streaming/HLS, RTSP, notifications,
//小米凭据, account and about.
//
// Every section saves with PUT /api/settings (partial update: only the fields it
// sends are touched). Range violations come back as 400 with per-field messages
// instead of being silently clamped, which is what used to zero the config.

import { api, mediaURL, download, token } from "../api.js";
import { S, loadCameras, lensName } from "../store.js";
import { esc, fmtAgo, fmtB, fmtDate, fmtDur, dayKey } from "../util.js";
import { toast, confirmDialog, modal, icon, copyText } from "../ui.js";
import { recordQualityLabel, aiReasonText, targetFailText } from "../lensstate.js";
import { getThemePref, setThemePref, currentResolvedTheme } from "../theme.js";

const COCO = {
  0: "人", 1: "自行车", 2: "汽车", 3: "摩托车", 4: "飞机", 5: "公交车", 6: "火车",
  7: "卡车", 8: "船", 9: "红绿灯", 10: "消防栓", 11: "停止标志", 12: "停车计时器",
  13: "长椅", 14: "鸟", 15: "猫", 16: "狗", 17: "马", 18: "羊", 19: "牛",
  20: "大象", 21: "熊", 22: "斑马", 23: "长颈鹿", 24: "背包", 25: "雨伞",
  26: "手提包", 27: "领带", 28: "行李箱", 39: "瓶子", 41: "杯子", 56: "椅子",
  57: "沙发", 58: "盆栽", 60: "餐桌", 62: "电视", 63: "笔记本", 64: "鼠标",
  66: "键盘", 67: "手机", 73: "书", 75: "花瓶",
};
const classLabel = (c) => COCO[c] || `类别 ${c}`;
// COCO 英文名，用来把 /api/ai/status 的 classes 映射回 id。
const COCO_EN = {
  0: "person", 1: "bicycle", 2: "car", 3: "motorcycle", 5: "bus", 7: "truck",
  14: "bird", 15: "cat", 16: "dog", 17: "horse", 18: "sheep", 19: "cow",
  20: "elephant", 21: "bear", 22: "zebra", 23: "giraffe", 24: "backpack",
  26: "handbag", 28: "suitcase", 39: "bottle", 41: "cup", 56: "chair",
  57: "sofa", 58: "potted plant", 67: "cell phone",
};

export async function render(root) {
  // 十三个分区按五组排列：分组只改善查找，不增加一层点击——左侧仍然是
  // 直接跳转的锚点列表（KJ-UI-R13-010 / 设置分组）。
  const NAV = [
    { sec: "rec", label: "录像与存储", ic: "disk", g: "录像与存储" },
    { sec: "plan", label: "计划与保留", ic: "clock" },
    { sec: "motion", label: "运动检测", ic: "events", g: "智能检测" },
    { sec: "ai", label: "AI 检测", ic: "search" },
    { sec: "face", label: "人脸识别", ic: "user" },
    { sec: "stream", label: "播放与码流", ic: "play", g: "媒体与集成" },
    { sec: "look", label: "外观", ic: "sun" },
    { sec: "rtsp", label: "RTSP 取流", ic: "export" },
    { sec: "hook", label: "通知与 MQTT", ic: "alert" },
    { sec: "share", label: "共享与接入", ic: "live" },
    { sec: "xiaomi", label: "小米账号", ic: "user", g: "设备与账户" },
    { sec: "acct", label: "账号与安全", ic: "user" },
    { sec: "maint", label: "备份与诊断", ic: "disk", g: "系统维护" },
    { sec: "about", label: "关于", ic: "check" },
  ];
  root.innerHTML = `
    <div class="page-head">
      <div><h2>设置</h2><p class="sub">每个分区改完都要点该分区右下角的保存按钮才会生效；保存前会校验，越界的值会指出具体字段，不会静默归零。</p></div>
    </div>
    <div class="set">
      <nav class="set-nav" id="setNav" aria-label="设置分区">
        ${NAV.map((n, i) => `${n.g ? `<div class="set-group">${esc(n.g)}</div>` : ""}<a data-sec="${n.sec}" class="${i === 0 ? "on" : ""}">${icon(n.ic)}<span>${n.label}</span></a>`).join("")}
      </nav>
      <div class="set-body" id="setBody"><div class="spin-row">加载中…</div></div>
    </div>`;

  const body = root.querySelector("#setBody");
  let cfg, tok, cams, ai, store, hk;
  try {
    [cfg, tok, cams, ai, store, hk] = await Promise.all([
      api("/api/settings"),
      api("/api/system/xiaomi").catch(() => null),
      api("/api/cameras").catch(() => ({ cameras: [] })),
      api("/api/ai/status").catch(() => null),
      api("/api/storage").catch(() => null),
      api("/api/maintenance/housekeeping").catch(() => null),
    ]);
    S.cfg = cfg;
  } catch (e) {
    body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
    return;
  }

  const lenses = () => (cams.cameras || []).flatMap((c) => (c.lenses || []).map((l) => ({ cam: c, lens: l })));

  const sections = {
    rec: renderRec, motion: renderMotion, plan: renderPlan, ai: renderAI, face: renderFace, stream: renderStream,
    look: renderLook,
    rtsp: renderRTSP, hook: renderHook, share: renderShare, maint: renderMaint,
    xiaomi: renderXiaomi, acct: renderAcct, about: renderAbout,
  };
  let current = "rec";

  function show(sec) {
    if (!sections[sec]) sec = "rec";
    current = sec;
    root.querySelectorAll("#setNav a").forEach((a) => a.classList.toggle("on", a.dataset.sec === sec));
    // On narrow screens the nav is a horizontal scroller; keep the active item
    // in view instead of leaving it half-clipped at the right edge.
    const active = root.querySelector("#setNav a.on");
    if (active && active.scrollIntoView) active.scrollIntoView({ block: "nearest", inline: "nearest" });
    sections[sec]();
  }
  root.querySelector("#setNav").onclick = (e) => {
    const a = e.target.closest("a[data-sec]");
    if (a) show(a.dataset.sec);
  };

  // Field errors are returned per key; surface the first one instead of a
  // generic "400 bad request".
  async function save(patch, note) {
    try {
      const r = await api("/api/settings", { method: "PUT", body: patch });
      S.cfg = r.settings || S.cfg;
      cfg = r.settings || cfg;
      const changed = r.changed && Object.keys(r.changed).length;
      toast(note || (r.restart_needed ? `已保存${changed ? `（${changed} 项变更）` : ""}，服务正在重启（约 3 秒后生效）` : "已保存并立即生效"),
        r.restart_needed ? "warn" : "ok", 2600);
      return true;
    } catch (e) {
      toast(e.message, "err", 4000);
      return false;
    }
  }

  const num = (sel) => Number(body.querySelector(sel).value);
  const txt = (sel) => body.querySelector(sel).value.trim();
  const chk = (sel) => body.querySelector(sel).checked;
  const saveBtn = (id, fn) => { body.querySelector(id).onclick = fn; };

  // AI 目标录像的状态说明：AI 是否可用、当前有多少镜头在用 / 因不健康回退。
  function aiTargetAffectedCount() {
    const rm = (cams && cams.record_modes) || {};
    let n = 0;
    for (const id of Object.keys(rm)) {
      const s = rm[id] || {};
      if (s.configured === "ai_targets" || s.effective === "ai_targets") n++;
    }
    return n;
  }

  // 配置为 AI 目标录像的镜头里，真正开启（启用且开启录像）的与未开启的。
  function aiTargetEnabledCounts() {
    const rm = (cams && cams.record_modes) || {};
    const byId = {};
    for (const c of (cams && cams.cameras) || []) for (const l of c.lenses || []) byId[l.id] = l;
    let enabled = 0, disabled = 0;
    for (const id of Object.keys(rm)) {
      const s = rm[id] || {};
      if (s.configured !== "ai_targets" && s.effective !== "ai_targets") continue;
      const l = byId[id];
      if (l && l.enabled && l.record) enabled++; else disabled++;
    }
    return { enabled, disabled };
  }

  // 正在使用 AI 目标录像的镜头里，多少用公共规则、多少是自定义规则。
  function aiTargetPolicyCounts() {
    const rm = (cams && cams.record_modes) || {};
    const pv = (cams && cams.record_policies) || {};
    let shared = 0, custom = 0;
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

  // 录像画质与存储解释（KJ-R37-004）：画质状态词表与「相机」页共用，
  // 这里只做展示，不重新计算任何判定。
  const MODE_LABEL = { continuous: "连续录像", motion: "有动静时", ai_targets: "AI 目标录像" };
  function fmtKbps(k) {
    if (!k) return "—";
    if (k >= 1000) return (k / 1000).toFixed(2) + " Mbps";
    return Math.round(k) + " kbps";
  }
  function qualityMediaText(q, prefix = "observed") {
    if (!q) return "";
    const parts = [];
    const w = q[prefix + "_width"], h = q[prefix + "_height"];
    if (w && h) parts.push(`${w}×${h}`);
    if (q[prefix + "_codec"]) parts.push(String(q[prefix + "_codec"]).toUpperCase());
    if (q[prefix + "_fps"]) parts.push(`${Math.round(q[prefix + "_fps"])} fps`);
    if (q[prefix + "_video_kbps"]) parts.push(fmtKbps(q[prefix + "_video_kbps"]));
    return parts.join(" · ");
  }
  function qualityBadge(q) {
    if (!q) return '<span class="badge">画质未知</span>';
    const tone = q.status === "verified_max" ? "ok" : q.status === "not_max" ? "err" : (q.status === "native_unverified" || q.status === "starting") ? "warn" : "";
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
    const bytesText = l.unknown ? "未知" : (l.count_24h ? `${fmtB(l.bytes_24h)}（${l.count_24h} 段）` : (l.recording ? "无录像" : "未录像"));
    const covText = l.coverage_ms_24h > 0 ? fmtDur(l.coverage_ms_24h) : "0 分钟";
    const gapNote = l.coverage_ms_24h > 0 && l.gap_ms_24h > 0 ? ` · 无保存 ${fmtDur(l.gap_ms_24h)}` : "";
    const dist = l.distribution || [];
    const distTotal = dist.reduce((a, d) => a + (d.bytes || 0), 0) || 1;
    const distHtml = dist.map((d) => `<div class="row tight fs-11" style="gap:6px;align-items:center">
        <span class="mono" style="min-width:92px">${d.width}×${d.height} ${esc(String(d.codec || "").toUpperCase())}</span>
        <span style="flex:1;height:6px;background:var(--line);border-radius:3px;overflow:hidden"><i style="display:block;height:100%;width:${Math.max(2, Math.round(100 * (d.bytes || 0) / distTotal))}%;background:var(--blue)"></i></span>
        <span class="faint">${d.count} 段 · ${fmtB(d.bytes)} · ${fmtDur(d.coverage_ms)}</span></div>`).join("");
    const openText = l.open
      ? `正在写入：${fmtB(l.open.bytes || 0)} · ${l.open.frames || 0} 帧 · 最近视频 ${l.open.last_video_ms ? fmtAgo(l.open.last_video_ms) : "—"}（未计入上面的 24 小时闭合统计）`
      : "";
    const playLink = lat ? `<a class="fs-12" href="#/playback?lens=${encodeURIComponent(l.lens)}&day=${dayKey(lat.start_ms)}&t=${lat.start_ms}" title="在回放页打开这个镜头最近保留的录像">查看已保存录像</a>` : "";
    return `<div class="card" style="margin:0;padding:12px" data-store-lens="${esc(l.lens)}">
      <div class="row tight" style="flex-wrap:wrap">
        <b>${esc(lensName(l.lens))}</b>
        <span class="badge">${esc(MODE_LABEL[l.mode] || l.mode || "—")}</span>
        ${qualityBadge(q)}
        <span class="grow"></span>
        ${playLink}
        <a class="fs-12" href="#/cameras?lens=${encodeURIComponent(l.lens)}" title="到相机页查看或调整这个镜头">到相机页</a>
      </div>
      <div class="fs-12" style="margin-top:4px">当前原生源：${srcMedia ? esc(srcMedia) : "等待原生视频帧"}${maxText ? `（${esc(maxText)}）` : ""}${q && q.observed_at_ms ? ` · 观察于 ${fmtAgo(q.observed_at_ms)}` : ""}</div>
      <div class="faint fs-11" style="margin-top:4px">${esc(savedLine)}</div>
      ${q && q.reason ? `<div class="faint fs-11" style="margin-top:4px">${esc(q.reason)}</div>` : ""}
      <div class="faint fs-11" style="margin-top:4px">${esc(latLine)}</div>
      <div class="fs-12" style="margin-top:6px">${esc(storageHealthText(l))}</div>
      <div class="fs-12" style="margin-top:6px">24 小时已闭合：${esc(bytesText)} · 索引覆盖 ${esc(covText)}${esc(gapNote)} · 平均码率 ${esc(fmtKbps(l.bitrate_kbps))}</div>
      ${openText ? `<div class="faint fs-11">${esc(openText)}</div>` : ""}
      ${distHtml ? `<div style="margin-top:6px">${distHtml}<div class="faint fs-11">窗口内画质分布（按文件字节；不同分辨率的覆盖时长可能重叠，不能相加当总时长）</div></div>` : ""}
    </div>`;
  }

  function hkPartsText(parts) {
    const label = { recordings: "录像", archive: "归档", clips: "事件短片", thumbs: "缩略图", database: "数据库+WAL/SHM", backups: "备份", models: "模型/运行库", logs: "日志", cache: "缓存", docker: "Docker 文件", temp: "临时包", other: "其他" };
    return (parts || []).map((p) => {
      const b = hkNum(p && p.bytes);
      const ok = p && p.ok === false ? "（未统计）" : "";
      return `${label[p.key] || p.key} ${b === null ? "未知" : fmtB(b)}${ok}`;
    }).join(" · ");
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
  function hkCardHTML(hk) {
    if (!hk || !hk.available) {
      return `<p class="hint">${esc((hk && hk.reason) || "暂无宿主统计")}。这里只显示宿主清理脚本写入的脱敏摘要，不在页面执行宿主命令；未统计时不显示 0。</p>`;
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
    const alertHtml = alerts.length ? `<div class="pill ${stale ? "warn" : (rollbackKnown === false || overBudget === true || minPoints === false || (invalidSets || 0) > 0 ? "err" : "warn")}" style="margin-bottom:6px">${esc(alerts.join("；"))}</div>` : "";
    const lcResult = hkStr(lc.result);
    // KJ-R65-006: logical size and physical reclaim are different numbers. An
    // old summary that only has freed_bytes reported a logical size, so it is
    // shown as logical, never as measured physical reclaim.
    const hasNewSpace = lc.removed_item_logical_bytes != null || s.removed_item_logical_bytes != null ||
      lc.actual_physical_reclaim_bytes != null || s.actual_physical_reclaim_bytes != null;
    const logical = hkNum(lc.removed_item_logical_bytes != null ? lc.removed_item_logical_bytes :
      (s.removed_item_logical_bytes != null ? s.removed_item_logical_bytes :
        (hasNewSpace ? null : (lc.freed_bytes != null ? lc.freed_bytes : s.actual_freed_bytes))));
    const physical = hkNum(lc.actual_physical_reclaim_bytes != null ? lc.actual_physical_reclaim_bytes :
      (s.actual_physical_reclaim_bytes != null ? s.actual_physical_reclaim_bytes :
        (hasNewSpace ? (lc.actual_freed_bytes != null ? lc.actual_freed_bytes : s.actual_freed_bytes) : null)));
    const estimate = hkNum(lc.estimate_freed_bytes != null ? lc.estimate_freed_bytes : (s.estimate_freed_bytes != null ? s.estimate_freed_bytes : s.safe_cleanable_bytes));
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
    return `${alertHtml}<div class="set-grid">
      <div class="disk-card">
        <div class="dim fs-12">本项目已知占用${pu.complete === false ? "（部分统计，有目录未统计）" : (hkBool(pu.complete) === null ? "（完整性未知）" : "")}</div>
        <div class="big">${hkSize(pu.total_bytes)}</div>
        <div class="dim fs-12">${esc(hkPartsText(pu.parts) || "尚无分类明细")}</div>
        <div class="faint fs-11" style="margin-top:4px">由宿主脚本按目录实测；不含未列出的文件与卷外数据。临时包 ${hkInt(tmp.count, " 个")} / ${hkSize(tmp.bytes)}。</div>
      </div>
      <div class="disk-card">
        <div class="dim fs-12">卷容量${volAlias ? "（" + esc(volAlias) + "）" : ""}</div>
        <div class="fs-12">${volLine}</div>
        <div class="faint fs-11" style="margin-top:4px">卷容量与上面的逻辑目录分开统计，不能相加。</div>
      </div>
      <div class="disk-card">
        <div class="dim fs-12">镜像</div>
        <div class="big">${hkInt(im.kanjia_count)}<span class="dim fs-13"> 个 Kanjia 镜像</span></div>
        <div class="dim fs-12">当前 ${esc(hkStr(im.current_tag) || "未知")} · 回滚 ${esc(hkStr(im.rollback_tag) || (rollbackKnown === false ? "未知" : "未知"))} · ${hkSize(im.total_bytes)}</div>
        <div class="faint fs-11">回滚状态：${rollbackKnown === true ? "已确认" : (rollbackKnown === false ? "未知（无法确认可回滚版本）" : "未知")}</div>
      </div>
      <div class="disk-card">
        <div class="dim fs-12">可恢复自动备份</div>
        <div class="big">${hkInt(restorableSets)}<span class="dim fs-13"> / ${autoMax === null ? "未知" : autoMax} 个恢复点</span></div>
        <div class="dim fs-12">有效 ${hkInt(validSets)} 套 · 可恢复 ${hkInt(restorableSets)} 套 · 无效 ${hkInt(invalidSets)} 套 · 旧格式 ${hkInt(bk.legacy_files)} 个（${hkSize(bk.legacy_bytes)}）</div>
        ${notReadyPoints.length ? `<div class="dim fs-12">不可恢复 ${notReadyPoints.length} 套：${esc(notReadyPoints.slice(0, 3).map((p) => `${p.id || "?"}（${(Array.isArray(p.reasons) && p.reasons.length ? p.reasons : ["未知"]).join("/")}）`).join("；"))}${notReadyPoints.length > 3 ? " 等" : ""}</div>` : ""}
        <div class="dim fs-12">最近有效备份：${latestValidAt ? esc(hkTime(latestValidAt)) + "（" + latestValidAge + "）" : "未知"} · 自动组 ${hkSize(bk.valid_bytes != null ? bk.valid_bytes : s.valid_bytes)} / 总 ${hkSize(bk.total_bytes)}</div>
        <div class="dim fs-12">固定保留 ${hkInt(bk.pinned)} 组 · 保护 ${hkInt(bk.protected_sets)} 组（${hkSize(bk.protected_bytes)}） · 最长 ${hkInt(bk.max_age_days != null ? bk.max_age_days : s.max_age_days, " 天")} · 上限 ${hkSize(bk.max_bytes)}</div>
        <div class="faint fs-11">只有清单、哈希、SQLite 校验通过且镜像完整可加载的备份才算恢复点；有效套数不等于可恢复点数。旧格式备份没有清单，按未知处理，不自动删除。</div>
      </div>
      <div class="disk-card">
        <div class="dim fs-12">清理：计划估算 vs 已移除逻辑大小</div>
        <div class="fs-12">计划估算可清理：${hkSize(s.safe_cleanable_bytes)}</div>
        <div class="fs-12">最近已移除项目逻辑大小：${logical === null ? "未知（无记录）" : fmtB(logical)}</div>
        <div class="fs-12">物理回收：${physical === null ? "未知（未做同卷独占测量）" : fmtB(physical)}${delta === null ? "" : `（与估算差 ${delta >= 0 ? "+" : ""}${fmtB(delta)}）`}</div>
        <div class="dim fs-12">${lcLine}${lcExtra}</div>
        <div class="faint fs-11">Docker 显示大小与目录表观大小只是逻辑值，不等于实际回收；物理回收只在同卷独占测量时给出，未测量时保留未知。清理由宿主脚本按白名单执行，页面只读摘要。</div>
      </div>
      <div class="disk-card">
        <div class="dim fs-12">维护计划</div>
        <div class="fs-12">间隔 ${hkInt(sch.interval_hours, " 小时")} · 上次尝试 ${hkTime(sch.last_attempt_ms)}（${esc(hkStr(sch.last_attempt_result) || "未知")}）</div>
        <div class="fs-12">上次成功 ${hkTime(sch.last_success_ms)}${hkStr(sch.last_backup_id) ? " · " + esc(sch.last_backup_id) : ""}</div>
        <div class="fs-12">宿主调度器：${hkBool(sch.scheduler_installed) === true ? `已安装${hkStr(sch.scheduler_kind) ? "（" + esc(sch.scheduler_kind) + "）" : ""}` : (hkBool(sch.scheduler_installed) === false ? "未检测到（不会自动执行）" : "未知")}</div>
        <div class="fs-12">下次运行：${hkNum(sch.next_run_estimated_ms) !== null ? `预计 ${esc(hkTime(sch.next_run_estimated_ms))}（按上次尝试 + 间隔推算，非调度器承诺）` : `未知（旧摘要 ${hkTime(sch.next_run_ms)}）`}</div>
        ${hkStr(sch.last_error) ? `<div class="fs-12">最近错误：${esc(sch.last_error)}</div>` : ""}
        <div class="faint fs-11">上次成功与当前状态分开显示；当前失败不会覆盖上次成功时间。未探测到真实宿主调度项时不会把推算时间当作已安装计划。</div>
      </div>
    </div>
    ${errs.length ? `<div class="faint fs-11" style="margin-top:6px">宿主统计错误项：${esc(errs.join("；"))}</div>` : ""}
    <div class="faint fs-11" style="margin-top:6px">统计生成于 ${esc(gen)}（${esc(genAge)}）${stale ? " · 已过期，显示的是最近一次成功结果" : ""} · 状态 ${esc(hkStr(s.status) || "未知")}${s.freshness && s.freshness.stale === true ? " · 摘要自报过期" : ""}</div>`;
  }
  // ---------------- 1. recordings & storage ----------------
  function renderRec() {
    const rec = (store && store.recordings) || {};
    const cache = (store && store.cache) || {};
    const used = (rec.total_bytes || 0) - (rec.free_bytes || 0);
    const usedPct = rec.total_bytes ? (100 * used) / rec.total_bytes : 0;
    body.innerHTML = `
      <div class="card">
        <h3>录像存储位置</h3>
        <div class="set-grid">
          <div class="set-field">
            <span>录像目录（绝对路径，建议放在大盘上）</span>
            <input id="sRecDir" value="${esc(cfg.recordings_dir || "")}" placeholder="/vol5/1000/kanjia/data/recordings">
            <small>改目录只影响之后写入的新段；旧段留在原处，需要手动迁移。</small>
          </div>
          <div class="set-field">
            <span>转码缓存目录</span>
            <input id="sCacheDir" value="${esc(cfg.cache_dir || "")}" placeholder="/vol5/1000/kanjia/data/cache">
            <small>HLS 切片与临时文件，可清空。</small>
          </div>
          <div class="set-field">
            <span>缓存上限（GB，0 = 不限）</span>
            <input id="sCacheLimit" type="number" min="0" max="4096" value="${cfg.cache_limit_gb ?? 20}">
          </div>
          <div class="set-field">
            <span>默认录像模式</span>
            <select id="sRecMode">
              <option value="continuous" ${(cfg.record_mode || "continuous") === "continuous" ? "selected" : ""}>连续录制（全部保存）</option>
              <option value="motion" ${cfg.record_mode === "motion" ? "selected" : ""}>仅在有动静时（省空间）</option>
              <option value="ai_targets" ${cfg.record_mode === "ai_targets" ? "selected" : ""}>AI 目标录像（只保留目标片段）</option>
            </select>
            <small>单个镜头可以在「相机」页覆盖。全局默认影响所有「跟随全局」的现有镜头，不会自动替某个镜头开启录像；保存后下一次重启生效。动静模式带几秒前摇，画面静止 20 秒后自动收尾；AI 目标录像只把确认的目标片段写到录像盘，普通树影和光线变化不会单独触发保存。</small>
          </div>
          <div class="set-field">
            <span>录像声音</span>
            <label class="row gap-2 fs-13" style="align-items:center">
              <input id="sAudio" type="checkbox" ${cfg.audio !== false ? "checked" : ""}>
              <span>把摄像头的声音一起录下来</span>
            </label>
            <small>关掉后不再向摄像头要音轨，录像只有画面（更省空间）。改动在下一次开机时生效。</small>
            <small class="muted">RTSP 摄像头目前只取画面（不拉音轨），这一项对它们没有作用；米家摄像头才有声音。</small>
          </div>
        </div>
        <details id="sAITargetBox" class="card" style="margin-top:12px" ${(cfg.record_mode === "ai_targets" || aiTargetAffectedCount() > 0) ? "open" : ""}>
        <summary><b>公共 AI 目标录像规则</b> <span class="faint fs-12">（配置为 AI 目标录像 ${aiTargetAffectedCount()} 路：公共规则 ${aiTargetPolicyCounts().shared} 路，自定义 ${aiTargetPolicyCounts().custom} 路；按镜头调整或恢复公共规则请到「相机」页）</span></summary>
        <div class="set-grid" style="margin-top:10px">
          <div class="set-field">
            <span>目标类别（AI 目标录像只保存这些类别）</span>
            <div class="row gap-2 fs-13" style="align-items:center;flex-wrap:wrap">
              <label class="row gap-2" style="align-items:center"><input type="checkbox" id="sAITPerson" ${(cfg.ai_target_classes || []).includes("person") ? "checked" : ""}><span>人</span></label>
              <label class="row gap-2" style="align-items:center"><input type="checkbox" id="sAITVehicle" ${(cfg.ai_target_classes || []).includes("vehicle") ? "checked" : ""}><span>车辆</span></label>
              <label class="row gap-2" style="align-items:center"><input type="checkbox" id="sAITPet" ${(cfg.ai_target_classes || []).includes("pet") ? "checked" : ""}><span>动物</span></label>
            </div>
            <small>只有已确认（连续两帧跟踪确认）且达到类别阈值的检测才会触发录像；人脸识别不是录像门槛。</small>
          </div>
          <div class="set-field">
            <span>目标出现前保留（秒，0–30）</span>
            <input id="sAITPre" type="number" min="0" max="30" value="${cfg.ai_target_pre_sec ?? 5}">
            <small>从有界内存预录缓冲取画面，默认 5 秒；无目标时不写入录像盘。实际能保留多少取决于缓存与关键帧，镜头卡片会显示实际可用秒数。</small>
          </div>
          <div class="set-field">
            <span>目标消失后继续录（秒，5–60）</span>
            <input id="sAITPost" type="number" min="5" max="60" value="${cfg.ai_target_post_sec ?? 10}">
            <small>最后一个目标离开后继续录这么久再收尾；收尾前出现新目标会重新计时。</small>
          </div>
          <div class="set-field">
            <span>AI 不可用时回退</span>
            <label class="row gap-2 fs-13" style="align-items:center">
              <input id="sAITFallback" type="checkbox" ${cfg.ai_target_fallback !== false ? "checked" : ""}>
              <span>AI 进程、模型或解码链路不健康时，自动回退到普通移动录像</span>
            </label>
            <small>回退只能应对 AI 不可用；AI 健康时的漏检无法补回，会表现为片段缺失。关掉后接受漏录风险。</small>
          </div>
          <div class="set-field" style="grid-column:1/-1">
            <div class="msg" id="sAITStatus">${aiTargetStatusText()}</div>
            <small>视频流仍持续接收，预录窗口保存在有界内存中；AI 漏检或镜头不支持音轨时可能导致前摇不足或没有声音。</small>
          </div>
        </div>
        </details>
        <div class="set-grid">
          <div class="set-field">
            <span>归档目录（绝对路径，留空 = 不归档）</span>
            <input id="sArchDir" value="${esc(cfg.archive_dir || "")}" placeholder="/vol1/backup/kanjia-recordings">
            <small>第二块盘或网络挂载。归档只复制（或搬走）老段，正在录的不动。</small>
          </div>
          <div class="set-field">
            <span>多少天前的录像归档（0 = 关闭）</span>
            <input id="sArchDays" type="number" min="0" max="3650" value="${cfg.archive_after_days ?? 0}">
            <small>必须小于保留天数，否则段还没归档就被删了。每小时自动跑一次。</small>
          </div>
          <div class="set-field">
            <span>归档方式</span>
            <label class="row gap-2 fs-13" style="align-items:center">
              <input id="sArchMove" type="checkbox" ${cfg.archive_move ? "checked" : ""}>
              <span>复制后删除本地文件（只留归档那一份）</span>
            </label>
            <small>不勾＝本地和归档各留一份；勾上＝把录像搬到归档盘，本地盘腾出空间。</small>
          </div>
        </div>
        <div class="row mt-2">
          <button class="btn sm ghost" id="sCheckRec">检查录像目录</button>
          <button class="btn sm ghost" id="sCheckCache">检查缓存目录</button>
          <button class="btn sm ghost" id="sArchNow">立即归档一次</button>
          <span class="grow"></span>
          <span class="dim fs-12" id="sDirMsg"></span>
        </div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>磁盘状态 <span class="sub">${esc(rec.path || "")}</span></h3>
        <div class="set-grid">
          <div class="disk-card">
            <div class="dim fs-12">已用 / 总量</div>
            <div class="big">${fmtB(used)} <span class="dim fs-13">/ ${fmtB(rec.total_bytes || 0)}</span></div>
            <div class="meter"><div style="width:${usedPct.toFixed(1)}%;background:${usedPct >= cfg.water_percent ? "var(--danger)" : "var(--blue)"}"></div></div>
            <div class="dim fs-12">${usedPct.toFixed(1)}% 已用 · 剩余 ${fmtB(rec.free_bytes || 0)}</div>
          </div>
          <div class="disk-card">
            <div class="dim fs-12">录像占用</div>
            <div class="big">${fmtB(store ? store.bytes : 0)}</div>
            <div class="dim fs-12">${(store && store.segments) || 0} 段 · 最旧 ${store && store.oldest_ms ? fmtAgo(store.oldest_ms) : "—"}</div>
          </div>
          <div class="disk-card">
            <div class="dim fs-12">过去 24 小时已闭合录像</div>
            <div class="big">${store && store.stats_error ? "统计失败" : (store && store.count_24h ? fmtB(store.bytes_24h || 0) : "数据不足")}</div>
            <div class="dim fs-12">${store && store.stats_error ? esc(store.stats_error) : (store && store.count_24h ? `${store.count_24h} 段 · 与 24 小时窗口相交的闭合分段整文件字节（含跨窗口段，不含正在写的段）` : "还没有可用的 24 小时样本")}</div>
            ${store && store.lenses ? `<div class="dim fs-12">已开启录像 ${store.recording_enabled || 0} 路 / 共 ${store.lenses.length} 路镜头</div>` : ""}
            ${store && store.bytes_24h_estimate ? `<div class="dim fs-12">窗口内估计 ${fmtB(store.bytes_24h_estimate)}（跨窗口段按时长分摊）</div>` : ""}
            ${store && store.estimate_continuous_24h_bytes ? `<div class="dim fs-12">假设这 ${store.recording_enabled || 0} 路 24 小时连续录制约 ${fmtB(store.estimate_continuous_24h_bytes)}/天（按当前原生码率估算，非实测）</div>` : ""}
            ${store && store.capacity_paused ? `<div class="callout err fs-13" data-capacity-paused>容量不足，录制已暂停：录像卷低于安全余量。请等待事件过期、清理或扩容；恢复后会自动继续。原始录像设置未被修改。</div>` : ""}
          </div>
          <div class="disk-card">
            <div class="dim fs-12">近期写入速度（历史估算）</div>
            <div class="big">${fmtB((store && store.bytes_per_day) || 0)}<span class="dim fs-13">/天</span></div>
            <div class="dim fs-12">按近期写入速度约还能录 ${store && store.days_left ? Math.floor(store.days_left) : "—"} 天（保留天数在下方单独设置）</div>
          </div>
        </div>
        ${store && store.lenses && store.lenses.length ? (() => {
          const recL = store.lenses.filter((l) => l.recording);
          const offL = store.lenses.filter((l) => !l.recording);
          return `${recL.length ? `<div class="section-title" style="margin-top:14px">已开启录像（${recL.length} 路）</div><div class="set-grid" style="margin-top:6px">${recL.map(storageLensCard).join("")}</div>` : ""}
            ${offL.length ? `<div class="section-title" style="margin-top:14px">未开启录像（${offL.length} 路）</div><div class="set-grid" style="margin-top:6px">${offL.map(storageLensCard).join("")}</div>` : ""}
            <div class="faint fs-11" style="margin-top:8px">“24 小时已闭合”只统计已闭合且仍在保留中的分段；正在写入的段单独列出，不计入该数字。“索引覆盖”是录像索引中的区间在窗口内的并集（重叠只算一次，未逐文件校验可读性）；“无保存”里可能包含目标模式待命、计划暂停或历史模式未知，不一定是故障。非连续录像模式没有触发时不录像，属正常策略。“最近保留的录像”来自索引（未逐帧解码）；“最近实际录像”来自本次会话已闭合段的统计。</div>`;
        })() : ""}
        ${rec.writable === false ? `<div class="msg err">目录当前不可写：${esc(rec.message || "")}</div>` : ""}
      </div>

      <div class="spacer"></div>
      <div class="card" data-hk-card>
        <h3>本项目占用与维护 <span class="sub">宿主只读统计</span></h3>
        ${hkCardHTML(hk)}
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>转码缓存 <span class="sub" id="sCachePath">${esc(cfg.cache_dir || "")}</span></h3>
        <div class="set-grid">
          <div class="disk-card">
            <div class="dim fs-12">已用 / 上限</div>
            <div class="big" id="sCacheUse">—</div>
            <div class="meter"><div id="sCacheBar" style="width:0%;background:var(--blue)"></div></div>
            <div class="dim fs-12" id="sCacheHint">上限 ${cfg.cache_limit_gb ?? 20} GB，超出后每小时清理最旧的文件</div>
          </div>
          <div class="disk-card">
            <div class="dim fs-12">文件数 / 最旧</div>
            <div class="big" id="sCacheFiles">—</div>
            <div class="dim fs-12" id="sCacheOld">—</div>
          </div>
        </div>
        <div class="row mt-2">
          <span class="dim fs-12" id="sCacheMsg"></span>
          <span class="grow"></span>
          <button class="btn sm ghost" id="sCachePreview">预览清理</button>
          <button class="btn sm" id="sCachePurge">立即清理</button>
        </div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>事件短片 <span class="sub">不改变原始录像模式</span></h3>
        <p class="field-help">每个正常视频事件（包括只检测到移动、没有保留原始录像的时段）在触发时自动保存一段短片：默认前 5 秒 + 事件 + 后 10 秒。短片独立存放，按「事件保留」天数清理，与原始录像的保留天数无关；原始录像仍按上面的模式与规则运行。</p>
        <div class="set-grid">
          <div class="set-field">
            <span>自动保存事件短片</span>
            <label class="row gap-2 fs-13" style="align-items:center">
              <input id="sClipEnabled" type="checkbox" ${cfg.event_clip_enabled !== false ? "checked" : ""}>
              <span>每个新事件自动生成一段可播放短片</span>
            </label>
            <small>关闭后不再为新事件生成短片；已经生成的短片和原始录像不受影响。</small>
          </div>
          <div class="set-field">
            <span>短片前段（秒，0–15）</span>
            <input id="sClipPre" type="number" min="0" max="15" value="${cfg.event_clip_pre_sec ?? 5}">
            <small>从触发前已经接收的画面里取，最多 15 秒；实际起点取决于缓存里的关键帧。</small>
          </div>
          <div class="set-field">
            <span>短片后段（秒，5–30）</span>
            <input id="sClipPost" type="number" min="5" max="30" value="${cfg.event_clip_post_sec ?? 10}">
            <small>触发后继续收集这么久再封装；长事件只保留节选，完整过程看原始录像（若有）。</small>
          </div>
          <div class="set-field">
            <span>短片占用（实际文件）</span>
            ${(() => {
              const c = store && store.clips;
              if (!c) return '<div class="dim fs-12">还没有统计</div>';
              return `<div class="fs-13" id="sClipInv">正在核实短片文件…</div>
                <div class="dim fs-12" id="sClipInvSub">数据库记录 ${c.total || 0} 条 · 24 小时新增 ${c.count_24h || 0} 段 / ${fmtB(c.bytes_24h || 0)}（按短片写入时间）</div>
                <div class="dim fs-12">生成中 ${c.pending || 0} · 失败 ${c.failed || 0} · 无原始素材 ${c.unavailable || 0}</div>`;
            })()}
            <small>「已核实占用」是对短片目录里真实文件的大小统计（分页、限速、只读，有缓存），未核实的记录不计入已核实占用；旧短片若未记录大小也在此核实。按 700 kbps 估算，一条 15 秒短片约 1.3 MB；1000 条/天约 1.3 GB/天、30 天约 39 GB（仅示意，实际取决于码率与事件数量）。</small>
          </div>
        </div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>分段与保留</h3>
        <div class="set-grid">
          <label class="set-field"><span>分段时长（秒）</span><input id="sSeg" type="number" min="60" max="3600" value="${cfg.segment_sec}">
            <small>只按关键帧切分，实际段长 ≥ 该值。改后需重启。</small></label>
          <label class="set-field"><span>录像保留（天，0 = 永久）</span><input id="sRetain" type="number" min="0" max="3650" value="${cfg.retain_days}">
            <small>原始录像文件（含 AI 目标片段）的保留天数。</small></label>
          <label class="set-field"><span>事件保留（天）</span><input id="sEvRetain" type="number" min="0" max="3650" value="${cfg.event_retain_days}">
            <small>事件列表、缩略图与事件剪辑；原始录像按上一项保留。</small></label>
          <label class="set-field"><span>磁盘水位（%）</span><input id="sWater" type="number" min="50" max="95" value="${cfg.water_percent}">
            <small>超过就从最旧的段开始删。</small></label>
          <label class="set-field"><span>最小剩余空间（GB）</span><input id="sMinFree" type="number" min="1" max="500" value="${cfg.min_free_gb}"></label>
        </div>
        <div class="row mt-2"><span class="grow"></span><button class="btn primary" id="sSave">保存</button></div>
      </div>`;

    const check = async (path, btnSel) => {
      const btn = body.querySelector(btnSel);
      btn.disabled = true;
      const msg = body.querySelector("#sDirMsg");
      msg.textContent = "检查中…";
      try {
        const r = await api("/api/storage/check", { method: "POST", body: { path } });
        msg.textContent = r.ok ? `可写 · 剩余 ${fmtB(r.free_bytes)}` : (r.message || "不可用");
        msg.className = r.ok ? "dim" : "err";
        toast(r.ok ? "目录可写" : (r.message || "目录不可用"), r.ok ? "ok" : "err");
      } catch (e) { msg.textContent = e.message; }
      finally { btn.disabled = false; }
    };
    saveBtn("#sCheckRec", () => check(txt("#sRecDir"), "#sCheckRec"));
    saveBtn("#sCheckCache", () => check(txt("#sCacheDir"), "#sCheckCache"));
    // Manual archive pass: reports what the sweep actually did, so "0 copied"
    // reads as "nothing was old enough" rather than "the button is broken".
    saveBtn("#sArchNow", async () => {
      const msg = body.querySelector("#sDirMsg");
      msg.className = "dim";
      msg.textContent = "归档中…";
      try {
        const r = await api("/api/maintenance/archive", { method: "POST", body: {} });
        const x = r.result || {};
        const parts = [`候选 ${x.candidates || 0}`, `复制 ${x.copied || 0}`, `跳过 ${x.present || 0}`, `失败 ${x.failed || 0}`, fmtB(x.bytes || 0)];
        if (x.moved) parts.push(`已搬走 ${x.moved}`);
        msg.textContent = parts.join(" · ");
        toast(x.failed ? "归档完成，有失败项" : "归档完成", x.failed ? "err" : "ok");
      } catch (e) {
        msg.className = "err";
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

    // Cache usage is a separate endpoint because it walks the directory; the
    // settings payload stays cheap enough to poll from the overview page.
    const cacheMsg = body.querySelector("#sCacheMsg");
    const loadCache = async () => {
      try {
        const c = await api("/api/cache");
        const pct = c.limit_bytes ? Math.min(100, (100 * c.bytes) / c.limit_bytes) : 0;
        body.querySelector("#sCachePath").textContent = c.path || "";
        body.querySelector("#sCacheUse").innerHTML =
          `${fmtB(c.bytes)} <span class="dim fs-13">/ ${c.limit_bytes ? fmtB(c.limit_bytes) : "不限"}</span>`;
        body.querySelector("#sCacheFiles").textContent = `${c.files ?? 0} 个文件`;
        body.querySelector("#sCacheOld").textContent = c.oldest_ms ? `最旧 ${fmtAgo(c.oldest_ms)}` : "还没有缓存文件";
        body.querySelector("#sCacheBar").style.width = `${pct.toFixed(1)}%`;
        body.querySelector("#sCacheBar").style.background = pct >= 90 ? "var(--danger)" : "var(--blue)";
      } catch (e) { cacheMsg.textContent = "读取缓存信息失败：" + e.message; }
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

  // ---------------- 2. motion ----------------
  // The threshold is the share of the 16x16 grid that has to move between two
  // sampled frames. One cell is 1/256 (0.0039), so the useful range is far
  // below the 0.25 that used to ship: a person crossing the yard moves a few
  // cells, and the finer grid is what lets a distant one register at all.
  const PRESETS = [
    { name: "低（只看大动作）", th: 0.02, cd: 60, cf: 2 },
    { name: "中（推荐）", th: 0.008, cd: 30, cf: 2 },
    { name: "高（树叶也会触发）", th: 0.004, cd: 15, cf: 1 },
  ];

  function renderMotion() {
    const list = lenses();
    body.innerHTML = `
      <div class="card">
        <h3>运动检测 <span class="sub">16×16 格亮度差，跑在解码帧的缩略图上（160×90）</span></h3>
        <div class="row mb-3">
          ${PRESETS.map((p, i) => `<button class="btn sm ghost" data-preset="${i}">${esc(p.name)}</button>`).join("")}
        </div>
        <div class="set-grid">
          <label class="sw self-end"><input id="mOn" type="checkbox" ${cfg.motion_enabled ? "checked" : ""}><span>启用运动检测</span></label>
          <label class="set-field"><span>灵敏度阈值（越小越敏感）</span><input id="mTh" type="number" step="0.001" min="0.002" max="0.5" value="${cfg.motion_threshold}">
            <small>画面切成 16×16 共 256 格，阈值 = 两帧之间「亮度变化超过 6 级」的格子占比。一格约 0.004：
              0.004 极敏感（一格就报）、0.008 常用、0.02 只抓大动作。</small></label>
          <label class="set-field"><span>采样间隔（毫秒）</span><input id="mIv" type="number" min="100" max="5000" step="100" value="${cfg.motion_interval_ms}">
            <small>越小越灵敏，CPU 越高（500ms = 2fps）。</small></label>
          <label class="set-field"><span>冷却时间（秒）</span><input id="mCd" type="number" min="0" max="3600" value="${cfg.motion_cooldown_sec}">
            <small>触发后这段时间内不再报。</small></label>
          <label class="set-field"><span>连续确认帧数</span><input id="mCf" type="number" min="1" max="10" value="${cfg.motion_confirm_frames}"></label>
        </div>
        <div class="row mt-2"><span class="grow"></span><button class="btn primary" id="mSave">保存</button></div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>实时运动量 <span class="sub">每秒刷新，用来判断「没事件」是画面没动还是检测坏了</span></h3>
        <div class="table-wrap"><table><thead><tr><th>镜头</th><th>最近分数</th><th>变化格数</th><th>累计帧</th><th>最近触发</th></tr></thead><tbody id="mvBody"><tr><td colspan="5" class="dim">读取中…</td></tr></tbody></table></div>
        <p class="field-help mt-2">分数 = 变化格子占未屏蔽格子的比例；变化格数 ≥ 阈值×256 才会触发。站到镜头前走动一下，这里的数字应该立刻跳起来。</p>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>排除区 <span class="sub">在真实画面上圈出不想判定的地方</span></h3>
        <div class="row mb-2">
          <select id="zLens">${list.map(({ cam, lens }) => `<option value="${esc(lens.id)}">${esc(cam.name)} · ${esc(lensName(lens.id))}</option>`).join("")}</select>
          <button class="btn sm ghost" id="zGrab">重新抓帧</button>
          <button class="btn sm ghost" id="zClear">清空</button>
          <button class="btn sm ghost" id="zAll">全选</button>
          <span class="grow"></span>
          <span class="badge" id="zCount"></span>
          <button class="btn sm primary" id="zSave">保存排除区</button>
        </div>
        <div class="zone-stage" id="zStage">
          <img id="zImg" alt="" draggable="false">
          <canvas id="zCanvas" width="960" height="960"></canvas>
          <div class="zone-empty" id="zEmpty">正在取当前画面…</div>
        </div>
        <div class="zone-hint">画面是镜头刚刚解码的一帧。点一格或按住拖动来涂抹/擦除，亮起的区域不参与运动判定。
          适合排除树影、马路、常亮的灯与空调外机。拖动时按第一格的状态决定是涂还是擦。</div>
        <div class="zone-hint faint" id="zShotInfo"></div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>区域规则 <span class="sub">兴趣区 / 越线 / 停留，画在同一张真实画面上</span></h3>
        <div class="row mb-2">
          <select id="rLens">${list.map(({ cam, lens }) => `<option value="${esc(lens.id)}">${esc(cam.name)} · ${esc(lensName(lens.id))}</option>`).join("")}</select>
          <button class="btn sm ghost" id="rGrab">重新抓帧</button>
          <span class="grow"></span>
          <button class="btn sm ghost" id="rModeInc">画兴趣区</button>
          <button class="btn sm ghost" id="rModeDwell">画停留区</button>
          <button class="btn sm ghost" id="rModeLine">画越线</button>
          <select id="rDir" title="越线方向"><option value="any">任意方向</option><option value="in">进入</option><option value="out">离开</option></select>
          <button class="btn sm ghost" id="rUndo">撤销</button>
          <button class="btn sm primary" id="rSave">保存规则</button>
        </div>
        <div class="zone-stage" id="rStage">
          <img id="rImg" alt="" draggable="false">
          <canvas id="rCanvas" width="960" height="960"></canvas>
          <div class="zone-empty" id="rEmpty">正在取当前画面…</div>
        </div>
        <div class="zone-hint" id="rHint">先点一种规则再画：兴趣区与停留区是拖矩形，越线是点两下（起点、终点）。有
          兴趣区时，只有框中心落在区内的目标才会产生事件；停留区默认停 20 秒触发一次；越线按方向只报一次。</div>
        <table class="tbl mt-2"><thead><tr><th>类型</th><th>名称</th><th>参数</th><th></th></tr></thead>
          <tbody id="rBody"></tbody></table>
        <div class="zone-hint faint" id="rInfo"></div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>每镜头覆盖 <span class="sub">镜头 → 相机 → 全局，就近优先；没设过就继承上一层</span></h3>
        <table class="tbl"><thead><tr><th>镜头</th><th>运动</th><th>AI</th><th>阈值</th><th>冷却</th><th>排除区</th><th></th></tr></thead>
        <tbody id="ovBody">${list.map(({ cam, lens }) => `<tr data-ov="${esc(lens.id)}">
          <td><b>${esc(lensName(lens.id))}</b><div class="dim fs-12">${esc(cam.name)}</div></td>
          <td class="ov-m">…</td><td class="ov-a">…</td><td class="ov-t">…</td><td class="ov-c">…</td><td class="ov-z">…</td>
          <td><button class="btn sm ghost" data-edit="${esc(lens.id)}">编辑</button></td></tr>`).join("") || `<tr><td colspan="7">还没有镜头</td></tr>`}
        </tbody></table>
      </div>`;

    body.querySelectorAll("[data-preset]").forEach((b) => {
      b.onclick = () => {
        const p = PRESETS[Number(b.dataset.preset)];
        body.querySelector("#mTh").value = p.th;
        body.querySelector("#mCd").value = p.cd;
        body.querySelector("#mCf").value = p.cf;
      };
    });
    saveBtn("#mSave", () => save({
      motion_enabled: chk("#mOn"),
      motion_threshold: num("#mTh"),
      motion_interval_ms: num("#mIv"),
      motion_cooldown_sec: num("#mCd"),
      motion_confirm_frames: num("#mCf"),
    }));

    // Live motion readout: "no events" is ambiguous otherwise — the scene may be
    // still, or the detector may be dead. This makes the difference visible.
    const mvTimer = setInterval(async () => {
      const tbody = document.getElementById("mvBody");
      if (!tbody) { clearInterval(mvTimer); return; }
      try {
        const info = await api("/api/system/info");
        const rows = (info.motion || []).map((m) => {
          const pct = (m.last_score * 100).toFixed(1);
          const fire = m.last_fire_ms ? fmtAgo(m.last_fire_ms) : "—";
          return `<tr><td>${esc(lensName(m.lens))}</td><td class="num">${pct}%</td><td class="num">${m.last_changed || 0}</td><td class="num">${m.frames}</td><td>${fire}</td></tr>`;
        });
        tbody.innerHTML = rows.length ? rows.join("") : `<tr><td colspan="5" class="dim">没有正在解码的镜头</td></tr>`;
      } catch {
        tbody.innerHTML = `<tr><td colspan="5" class="dim">读取失败</td></tr>`;
      }
    }, 2000);
    mvTimer.unref?.();

    // --- zones: pick cells on a live snapshot instead of a blind grid ---
    // The old editor was 64 anonymous squares, so "exclude the tree" meant
    // guessing which square the tree was in. The canvas now sits on top of the
    // lens's current frame: the picture is the map.
    let mask = new Uint8Array(64);
    const stage = body.querySelector("#zStage");
    const shot = body.querySelector("#zImg");
    const cv = body.querySelector("#zCanvas");
    const ctx = cv.getContext("2d");
    const count = body.querySelector("#zCount");
    const empty = body.querySelector("#zEmpty");
    const shotInfo = body.querySelector("#zShotInfo");

    function drawZones() {
      const w = cv.width, h = cv.height, cw = w / 8, ch = h / 8;
      ctx.clearRect(0, 0, w, h);
      for (let i = 0; i < 64; i++) {
        if (!mask[i]) continue;
        const x = (i % 8) * cw, y = Math.floor(i / 8) * ch;
        ctx.fillStyle = "rgba(255,86,86,0.36)";
        ctx.fillRect(x, y, cw, ch);
        ctx.strokeStyle = "rgba(255,120,120,0.95)";
        ctx.lineWidth = Math.max(1, w / 480);
        ctx.strokeRect(x + 0.5, y + 0.5, cw - 1, ch - 1);
      }
      ctx.beginPath();
      ctx.strokeStyle = "rgba(255,255,255,0.18)";
      ctx.lineWidth = 1;
      for (let i = 1; i < 8; i++) {
        ctx.moveTo(i * cw, 0); ctx.lineTo(i * cw, h);
        ctx.moveTo(0, i * ch); ctx.lineTo(w, i * ch);
      }
      ctx.stroke();
      const n = mask.reduce((a, b) => a + b, 0);
      count.textContent = `已排除 ${n}/64 格 · ${Math.round((n / 64) * 100)}%`;
    }

    function sizeCanvas() {
      const w = shot.naturalWidth || 960, h = shot.naturalHeight || 960;
      if (cv.width !== w || cv.height !== h) { cv.width = w; cv.height = h; }
      drawZones();
    }

    // Fetch the frame instead of assigning <img src>, because an <img> cannot
    // tell "no frame yet" (503 preview_not_ready — retry) from "no such lens"
    // (404 — retrying forever just spams the log). KJ-R16-004.
    let shotAbort = null;
    function loadShot() {
      const id = body.querySelector("#zLens").value;
      if (shotAbort) shotAbort.abort();
      const ac = new AbortController();
      shotAbort = ac;
      empty.style.display = "block";
      empty.textContent = "正在取当前画面…";
      shotInfo.textContent = "";
      const url = () => mediaURL(`/api/preview?lens=${encodeURIComponent(id)}&ts=${Date.now()}`);
      const fail = (msg) => {
        if (ac.signal.aborted) return;
        empty.style.display = "block";
        empty.textContent = msg;
        shot.removeAttribute("src");
        sizeCanvas();
      };
      const attempt = (n) => {
        fetch(url(), { signal: ac.signal, cache: "no-store" })
          .then(async (r) => {
            if (r.status === 503 && n < 3) {
              await new Promise((res) => setTimeout(res, 800 * (n + 1)));
              return attempt(n + 1);
            }
            if (r.status === 404) return fail("取不到画面：这个镜头已经不存在，刷新页面再看");
            if (r.status === 401) return fail("登录已过期，请重新登录");
            if (!r.ok) return fail(`取不到画面（HTTP ${r.status}）`);
            const blob = await r.blob();
            if (ac.signal.aborted) return;
            if (shot.dataset.objurl) URL.revokeObjectURL(shot.dataset.objurl);
            const objurl = URL.createObjectURL(blob);
            shot.dataset.objurl = objurl;
            shot.onload = () => {
              empty.style.display = "none";
              shotInfo.textContent = `画面 ${shot.naturalWidth}×${shot.naturalHeight} · ${new Date().toLocaleTimeString()}`;
              sizeCanvas();
            };
            shot.src = objurl;
          })
          .catch((e) => {
            if (e && e.name === "AbortError") return;
            fail("取不到画面：网络错误，稍后再试");
          });
      };
      attempt(0);
    }

    // Pointer painting: the first cell decides whether the drag paints or
    // erases, which is how every photo-mask editor behaves.
    let painting = null, dragging = false;
    const cellAt = (e) => {
      const r = cv.getBoundingClientRect();
      if (!r.width || !r.height) return -1;
      const x = (e.clientX - r.left) / r.width, y = (e.clientY - r.top) / r.height;
      if (x < 0 || y < 0 || x >= 1 || y >= 1) return -1;
      return Math.min(7, Math.floor(y * 8)) * 8 + Math.min(7, Math.floor(x * 8));
    };
    cv.addEventListener("pointerdown", (e) => {
      const i = cellAt(e);
      if (i < 0) return;
      dragging = true;
      painting = !mask[i];
      mask[i] = painting ? 1 : 0;
      try { cv.setPointerCapture(e.pointerId); } catch { /* old browsers */ }
      drawZones();
      e.preventDefault();
    });
    cv.addEventListener("pointermove", (e) => {
      if (!dragging) return;
      const i = cellAt(e);
      if (i < 0 || !!mask[i] === painting) return;
      mask[i] = painting ? 1 : 0;
      drawZones();
    });
    const endPaint = (e) => {
      if (!dragging) return;
      dragging = false;
      painting = null;
      try { cv.releasePointerCapture(e.pointerId); } catch { /* already released */ }
    };
    cv.addEventListener("pointerup", endPaint);
    cv.addEventListener("pointercancel", endPaint);
    cv.addEventListener("pointerleave", endPaint);

    body.querySelector("#zClear").onclick = () => { mask = new Uint8Array(64); drawZones(); };
    body.querySelector("#zAll").onclick = () => { mask = new Uint8Array(64).fill(1); drawZones(); };
    body.querySelector("#zGrab").onclick = loadShot;

    async function loadZones() {
      const id = body.querySelector("#zLens").value;
      const item = list.find((x) => x.lens.id === id);
      mask = rectsToMask(parseBlob(item ? item.lens : null).exclude || []);
      drawZones();
      loadShot();
      try {
        const d = await api(`/api/lenses/${encodeURIComponent(id)}/zones`);
        if (body.querySelector("#zLens").value !== id) return; // switched while loading
        mask = rectsToMask((d && d.exclude) || []);
        if (item) item.lens.settings = JSON.stringify({ ...parseBlob(item.lens), exclude: (d && d.exclude) || [] });
        drawZones();
        // The mask is only enforced while the lens has a decode pipeline. Say so
        // instead of letting "saved" look like "active".
        const info = body.querySelector("#zShotInfo");
        if (info && d && d.applied === false) {
          info.textContent = "这个镜头当前没有解码管线，排除区要等「检测」打开后才生效";
        }
      } catch { /* the cached copy above is good enough to start from */ }
    }
    body.querySelector("#zLens").onchange = loadZones;
    body.querySelector("#zSave").onclick = async () => {
      const id = body.querySelector("#zLens").value;
      const rects = maskToRects(mask);
      if (rects.length > 8) { toast("排除区最多 8 块，请合并格子", "warn"); return; }
      try {
        await api(`/api/lenses/${encodeURIComponent(id)}/zones`, { method: "PUT", body: { exclude: rects } });
        const item = list.find((x) => x.lens.id === id);
        if (item) item.lens.settings = JSON.stringify({ ...parseBlob(item.lens), exclude: rects });
        toast(rects.length ? "排除区已保存并立即生效" : "已清空排除区", "ok");
      } catch (e) { toast(e.message, "err"); }
    };
    loadZones();

    // --- region rules: interest area, line crossing, dwell ---
    // Same idea as the exclusion editor — draw on the real frame — but these
    // rules decide what becomes an event instead of what is ignored.
    const rImg = body.querySelector("#rImg");
    const rCv = body.querySelector("#rCanvas");
    const rCtx = rCv.getContext("2d");
    const rEmpty = body.querySelector("#rEmpty");
    const rInfo = body.querySelector("#rInfo");
    const rBodyEl = body.querySelector("#rBody");
    const rLens = body.querySelector("#rLens");
    const rDir = body.querySelector("#rDir");
    const KIND_CN = { include: "兴趣区", dwell: "停留", line: "越线" };
    const KIND_LINE = { include: "rgba(74,222,128,0.95)", dwell: "rgba(251,191,36,0.95)", line: "rgba(56,189,248,0.95)" };
    const KIND_FILL = { include: "rgba(74,222,128,0.20)", dwell: "rgba(251,191,36,0.20)" };
    let rrules = [];
    let rmode = "include";
    let dragFrom = null, dragTo = null, lineFrom = null, hoverPt = null;

    const rPoint = (e) => {
      const r = rCv.getBoundingClientRect();
      if (!r.width || !r.height) return null;
      const x = (e.clientX - r.left) / r.width, y = (e.clientY - r.top) / r.height;
      if (x < 0 || y < 0 || x > 1 || y > 1) return null;
      return { x, y };
    };
    const ruleParams = (r) => {
      if (r.kind === "line") {
        const [x1, y1, x2, y2] = r.line;
        const d = r.direction === "in" ? "进入" : r.direction === "out" ? "离开" : "任意";
        return `${d} · (${x1.toFixed(2)},${y1.toFixed(2)})→(${x2.toFixed(2)},${y2.toFixed(2)})`;
      }
      const [x, y, w, h] = r.rect;
      const base = `x ${x.toFixed(2)} y ${y.toFixed(2)} · ${w.toFixed(2)}×${h.toFixed(2)}`;
      return r.kind === "dwell" ? `${base} · ${r.sec || 20} 秒` : base;
    };

    function drawRules() {
      const w = rCv.width, h = rCv.height;
      rCtx.clearRect(0, 0, w, h);
      const box = (kind, x, y, rw, rh) => {
        rCtx.strokeStyle = KIND_LINE[kind] || "#fff";
        rCtx.fillStyle = KIND_FILL[kind] || "rgba(255,255,255,0.12)";
        rCtx.lineWidth = Math.max(2, w / 320);
        rCtx.fillRect(x * w, y * h, rw * w, rh * h);
        rCtx.strokeRect(x * w, y * h, rw * w, rh * h);
      };
      rrules.forEach((r) => {
        if (r.kind === "line") {
          const [x1, y1, x2, y2] = r.line;
          rCtx.strokeStyle = KIND_LINE.line;
          rCtx.lineWidth = Math.max(2, w / 300);
          rCtx.beginPath();
          rCtx.moveTo(x1 * w, y1 * h);
          rCtx.lineTo(x2 * w, y2 * h);
          rCtx.stroke();
          rCtx.fillStyle = KIND_LINE.line;
          rCtx.beginPath();
          rCtx.arc(x1 * w, y1 * h, Math.max(3, w / 90), 0, Math.PI * 2);
          rCtx.fill();
          return;
        }
        const [x, y, rw, rh] = r.rect;
        box(r.kind, x, y, rw, rh);
      });
      if (dragFrom && dragTo && (rmode === "include" || rmode === "dwell")) {
        const x = Math.min(dragFrom.x, dragTo.x), y = Math.min(dragFrom.y, dragTo.y);
        const rw = Math.abs(dragTo.x - dragFrom.x), rh = Math.abs(dragTo.y - dragFrom.y);
        box(rmode, x, y, rw, rh);
      }
      if (rmode === "line" && lineFrom && hoverPt) {
        rCtx.strokeStyle = KIND_LINE.line;
        rCtx.setLineDash([8, 6]);
        rCtx.lineWidth = Math.max(2, w / 320);
        rCtx.beginPath();
        rCtx.moveTo(lineFrom.x * w, lineFrom.y * h);
        rCtx.lineTo(hoverPt.x * w, hoverPt.y * h);
        rCtx.stroke();
        rCtx.setLineDash([]);
      }
    }

    function renderRuleList() {
      rBodyEl.innerHTML = rrules.length ? rrules.map((r, i) => `<tr>
        <td>${KIND_CN[r.kind] || esc(r.kind)}</td>
        <td>${esc(r.name || KIND_CN[r.kind] || "")}</td>
        <td class="mono fs-12">${esc(ruleParams(r))}</td>
        <td><button class="btn sm ghost" data-rdel="${i}">删除</button></td></tr>`).join("")
        : `<tr><td colspan="4" class="dim">还没有规则。不画规则时，所有通过闸门的检测都会成为事件。</td></tr>`;
      rBodyEl.querySelectorAll("[data-rdel]").forEach((b) => {
        b.onclick = () => {
          rrules.splice(Number(b.dataset.rdel), 1);
          renderRuleList();
          drawRules();
        };
      });
      rInfo.textContent = rrules.length ? `共 ${rrules.length} 条规则 · 保存后立即生效` : "当前没有规则";
    }

    function sizeRuleCanvas() {
      const w = rImg.naturalWidth || 960, h = rImg.naturalHeight || 960;
      if (rCv.width !== w || rCv.height !== h) { rCv.width = w; rCv.height = h; }
      drawRules();
    }

    // Same 503/404 split as the zone editor: only "not ready yet" is worth a
    // retry, a missing lens or an expired session is final (KJ-R16-004).
    let ruleAbort = null;
    function loadRuleShot() {
      const id = rLens.value;
      if (ruleAbort) ruleAbort.abort();
      const ac = new AbortController();
      ruleAbort = ac;
      rEmpty.style.display = "block";
      rEmpty.textContent = "正在取当前画面…";
      const url = () => mediaURL(`/api/preview?lens=${encodeURIComponent(id)}&ts=${Date.now()}`);
      const fail = (msg) => {
        if (ac.signal.aborted) return;
        rEmpty.style.display = "block";
        rEmpty.textContent = msg;
        rImg.removeAttribute("src");
        sizeRuleCanvas();
      };
      const attempt = (n) => {
        fetch(url(), { signal: ac.signal, cache: "no-store" })
          .then(async (r) => {
            if (r.status === 503 && n < 3) {
              await new Promise((res) => setTimeout(res, 800 * (n + 1)));
              return attempt(n + 1);
            }
            if (r.status === 404) return fail("取不到画面：这个镜头已经不存在，刷新页面再看");
            if (r.status === 401) return fail("登录已过期，请重新登录");
            if (!r.ok) return fail(`取不到画面（HTTP ${r.status}），先确认它的「检测」是开着的`);
            const blob = await r.blob();
            if (ac.signal.aborted) return;
            if (rImg.dataset.objurl) URL.revokeObjectURL(rImg.dataset.objurl);
            const objurl = URL.createObjectURL(blob);
            rImg.dataset.objurl = objurl;
            rImg.onload = () => {
              rEmpty.style.display = "none";
              sizeRuleCanvas();
            };
            rImg.src = objurl;
          })
          .catch((e) => {
            if (e && e.name === "AbortError") return;
            fail("取不到画面：网络错误，稍后再试");
          });
      };
      attempt(0);
    }

    function setRuleMode(kind) {
      rmode = rmode === kind ? null : kind;
      dragFrom = dragTo = lineFrom = hoverPt = null;
      [["#rModeInc", "include"], ["#rModeDwell", "dwell"], ["#rModeLine", "line"]].forEach(([sel, k]) => {
        const b = body.querySelector(sel);
        if (!b) return;
        b.classList.toggle("primary", rmode === k);
        b.classList.toggle("ghost", rmode !== k);
      });
      drawRules();
    }
    // Paint the initial state so the default mode is visible before any click.
    [["#rModeInc", "include"], ["#rModeDwell", "dwell"], ["#rModeLine", "line"]].forEach(([sel, k]) => {
      const b = body.querySelector(sel);
      if (!b) return;
      b.classList.toggle("primary", rmode === k);
      b.classList.toggle("ghost", rmode !== k);
    });
    body.querySelector("#rModeInc").onclick = () => setRuleMode("include");
    body.querySelector("#rModeDwell").onclick = () => setRuleMode("dwell");
    body.querySelector("#rModeLine").onclick = () => setRuleMode("line");
    body.querySelector("#rGrab").onclick = loadRuleShot;
    body.querySelector("#rUndo").onclick = () => {
      if (lineFrom) { lineFrom = null; hoverPt = null; drawRules(); return; }
      if (rrules.length) { rrules.pop(); renderRuleList(); drawRules(); }
    };

    rCv.addEventListener("pointerdown", (e) => {
      const p = rPoint(e);
      if (!p) return;
      if (!rmode) { toast("先选一种规则：兴趣区、停留区或越线", "warn"); return; }
      if (rmode === "line") {
        if (!lineFrom) { lineFrom = p; hoverPt = p; drawRules(); return; }
        const dx = p.x - lineFrom.x, dy = p.y - lineFrom.y;
        if (Math.hypot(dx, dy) < 0.03) { toast("线太短了，再点远一点", "warn"); return; }
        rrules.push({
          id: `line-${Date.now().toString(36)}`,
          kind: "line",
          name: "越线",
          line: [lineFrom.x, lineFrom.y, p.x, p.y],
          direction: rDir.value || "any",
        });
        lineFrom = null;
        hoverPt = null;
        renderRuleList();
        drawRules();
        return;
      }
      dragFrom = p;
      dragTo = p;
      try { rCv.setPointerCapture(e.pointerId); } catch { /* old browsers */ }
      drawRules();
      e.preventDefault();
    });
    rCv.addEventListener("pointermove", (e) => {
      const p = rPoint(e);
      if (!p) return;
      hoverPt = p;
      if (dragFrom) { dragTo = p; drawRules(); return; }
      if (lineFrom) drawRules();
    });
    const endRuleDrag = (e) => {
      if (!dragFrom) return;
      const to = dragTo || dragFrom;
      const x = Math.min(dragFrom.x, to.x), y = Math.min(dragFrom.y, to.y);
      const w = Math.abs(to.x - dragFrom.x), h = Math.abs(to.y - dragFrom.y);
      dragFrom = dragTo = null;
      try { rCv.releasePointerCapture(e.pointerId); } catch { /* already released */ }
      if (w < 0.03 || h < 0.03) { drawRules(); return; }
      rrules.push({
        id: `${rmode}-${Date.now().toString(36)}`,
        kind: rmode,
        name: KIND_CN[rmode] || rmode,
        rect: [x, y, w, h],
        ...(rmode === "dwell" ? { sec: 20 } : {}),
      });
      renderRuleList();
      drawRules();
    };
    rCv.addEventListener("pointerup", endRuleDrag);
    rCv.addEventListener("pointercancel", endRuleDrag);

    async function loadRules() {
      const id = rLens.value;
      try {
        const d = await api(`/api/lenses/${encodeURIComponent(id)}/rules`);
        if (rLens.value !== id) return;
        rrules = (d && d.rules) || [];
        rInfo.textContent = rrules.length ? `共 ${rrules.length} 条规则 · 保存后立即生效` : "当前没有规则";
      } catch (e) {
        rInfo.textContent = e.message;
      }
      renderRuleList();
      drawRules();
      loadRuleShot();
    }
    rLens.onchange = loadRules;
    body.querySelector("#rSave").onclick = async () => {
      const id = rLens.value;
      try {
        const d = await api(`/api/lenses/${encodeURIComponent(id)}/rules`, { method: "PUT", body: { rules: rrules } });
        rInfo.textContent = `已保存 ${d.count || 0} 条规则，立即生效`;
        toast(rrules.length ? "区域规则已保存" : "已清空区域规则", "ok");
      } catch (e) { toast(e.message, "err"); }
    };
    if (list.length) loadRules();

    // --- per-lens overrides ---
    const rows = body.querySelectorAll("[data-ov]");
    const srcLabel = (src) => (src === "lens" ? "镜头" : src === "camera" ? "相机" : "全局");
    const stateCell = (on, src) => `<span class="badge ${on ? "ok" : ""}">${on ? "开" : "关"}</span><span class="faint fs-11 ml-2">${srcLabel(src)}</span>`;
    rows.forEach(async (tr) => {
      const id = tr.dataset.ov;
      try {
        const d = await api(`/api/lenses/${encodeURIComponent(id)}/settings`);
        const st = d.settings || {}, eff = d.effective || {}, det = d.detection || {};
        tr.querySelector(".ov-m").innerHTML = stateCell(!!det.motion, det.motion_source);
        tr.querySelector(".ov-a").innerHTML = stateCell(!!det.ai, det.ai_source);
        tr.querySelector(".ov-t").textContent = (st.motion && st.motion.threshold != null) ? st.motion.threshold : `${eff.threshold} (全局)`;
        tr.querySelector(".ov-c").textContent = (st.motion && st.motion.cooldown_sec != null) ? `${st.motion.cooldown_sec}s` : `${eff.cooldown_sec}s (全局)`;
        const z = (st.exclude || []).length;
        tr.querySelector(".ov-z").textContent = z ? `${z} 块` : "—";
      } catch (e) { tr.querySelector(".ov-m").textContent = "—"; }
    });
    body.querySelectorAll("[data-edit]").forEach((b) => { b.onclick = () => editLens(b.dataset.edit); });

    if (list.length) loadZones();
    else body.querySelector(".zone-wrap").innerHTML = `<div class="msg">还没有镜头。</div>`;
  }

  async function editLens(id) {
    let d;
    try { d = await api(`/api/lenses/${encodeURIComponent(id)}/settings`); }
    catch (e) { toast(e.message, "err"); return; }
    const st = d.settings || {}, mo = st.motion || {}, aiB = st.ai || {}, eff = d.effective || {};
    const cam = d.camera || {}, glob = d.global || {};
    const tri = (v) => `<option value="inherit" ${v == null ? "selected" : ""}>继承（相机/全局）</option>
      <option value="on" ${v === true ? "selected" : ""}>开</option>
      <option value="off" ${v === false ? "selected" : ""}>关</option>`;
    const m = modal({
      title: `镜头设置 · ${lensName(id)}`,
      html: `
        <div class="set-grid">
          <label class="set-field"><span>运动检测</span><select id="lmMode">${tri(mo.enabled)}</select>
            <small>相机层：${cam.motion == null ? "继承全局" : cam.motion ? "开" : "关"} · 全局：${glob.motion ? "开" : "关"}</small></label>
          <label class="set-field"><span>AI 检测</span><select id="laMode">${tri(aiB.enabled)}</select>
            <small>相机层：${cam.ai == null ? "继承全局" : cam.ai ? "开" : "关"} · 全局：${glob.ai ? "开" : "关"}</small></label>
          <label class="set-field"><span>阈值（留空继承全局 ${eff.threshold}）</span>
            <input id="lmTh" type="number" step="0.001" min="0.002" max="0.5" value="${mo.threshold ?? ""}" placeholder="继承"></label>
          <label class="set-field"><span>冷却秒（留空继承全局 ${eff.cooldown_sec}）</span>
            <input id="lmCd" type="number" min="0" max="3600" value="${mo.cooldown_sec ?? ""}" placeholder="继承"></label>
          <label class="set-field"><span>最小连通格数（留空继承默认 4）</span>
            <input id="lmArea" type="number" min="1" max="64" value="${mo.min_area ?? ""}" placeholder="继承">
            <small>变化区域连成一片至少这么多格才算「确认移动」；否则标为小面积噪声，不删除事件。</small></label>
          <label class="set-field"><span>亮度突跳阈值（留空继承默认 20）</span>
            <input id="lmEnv" type="number" min="1" max="120" step="1" value="${mo.env_luma ?? ""}" placeholder="继承">
            <small>整幅画面亮度突跳超过该值时，事件标为「疑似环境变化」（红外/曝光切换）。</small></label>
        </div>
        <div class="hint">关掉运动检测但保留 AI 时，解码器仍会运行、只跳过运动事件；两个都关才会释放解码管线。保存后该镜头会在 3–5 秒内重建。</div>`,
      footer: `<button class="btn ghost" data-close>取消</button><button class="btn primary" id="lmSave">保存</button>`,
    });
    m.foot.querySelector("[data-close]").onclick = () => m.close();
    m.foot.querySelector("#lmSave").onclick = async () => {
      const thRaw = m.body.querySelector("#lmTh").value.trim();
      const cdRaw = m.body.querySelector("#lmCd").value.trim();
      const areaRaw = m.body.querySelector("#lmArea").value.trim();
      const envRaw = m.body.querySelector("#lmEnv").value.trim();
      const mode = (sel) => {
        const v = m.body.querySelector(sel).value;
        return v === "inherit" ? undefined : v === "on";
      };
      const mv = mode("#lmMode"), av = mode("#laMode");
      const payload = {
        exclude: st.exclude || [],
        motion: {
          ...(mv === undefined ? {} : { enabled: mv }),
          ...(thRaw === "" ? {} : { threshold: Number(thRaw) }),
          ...(cdRaw === "" ? {} : { cooldown_sec: Number(cdRaw) }),
          ...(areaRaw === "" ? {} : { min_area: Number(areaRaw) }),
          ...(envRaw === "" ? {} : { env_luma: Number(envRaw) }),
        },
        ai: { ...(av === undefined ? {} : { enabled: av }) },
      };
      try {
        await api(`/api/lenses/${encodeURIComponent(id)}/settings`, { method: "PUT", body: payload });
        toast("已保存，3–5 秒内该镜头按新设置重建", "ok", 3000);
        m.close();
        renderMotion();
      } catch (e) { toast(e.message, "err", 4000); }
    };
  }

  // ---------------- 3. 计划与保留 ----------------
  const p2 = (n) => String(n).padStart(2, "0");
  const hhmm = (min) => `${p2(Math.floor(min / 60))}:${p2(min % 60)}`;
  const toMin = (s) => {
    const m = /^(\d{1,2}):(\d{2})/.exec(String(s || "").trim());
    return m ? Math.min(1439, Number(m[1]) * 60 + Number(m[2])) : 0;
  };
  const DAY_NAMES = ["一", "二", "三", "四", "五", "六", "日"];

  async function renderPlan() {
    body.innerHTML = `<div class="msg">正在加载计划…</div>`;
    let data = { schedules: [], active: [] };
    try {
      data = await api("/api/schedules");
    } catch (e) {
      body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      return;
    }
    const rows = data.schedules || [];
    const active = data.active || [];
    const lensName = (id) => {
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
          <td>${esc(lensName(sc.lens_id))}</td>
          <td>${sc.motion ? `<span class="badge ok dot">运动</span>` : `<span class="badge">运动</span>`}</td>
          <td>${sc.ai ? `<span class="badge ok dot">AI</span>` : `<span class="badge">AI</span>`}</td>
          <td>${sc.notify ? `<span class="badge ok dot">通知</span>` : `<span class="badge">通知</span>`}</td>
          <td><div class="chips">
            <button class="btn sm ghost" data-plan-edit="${sc.id}">编辑</button>
            <button class="btn sm ghost" data-plan-toggle="${sc.id}">${sc.enabled ? "停用" : "启用"}</button>
            <button class="btn sm ghost danger" data-plan-del="${sc.id}">删除</button>
          </div></td></tr>`).join("")
      : `<tr><td colspan="9"><div class="empty">${icon("clock")}<b>还没有计划</b>没有计划时按镜头/相机/全局的三层开关照常检测。</div></td></tr>`;

    const typeDays = (cfg.event_retain_by_type || {});
    const typeField = (key, label) => `<label class="field c4"><span>${label}（天）</span>
      <input id="rt-${key}" type="number" min="0" max="3650" step="1" value="${Number(typeDays[key] || 0)}">
      <span class="field-help">0 表示沿用上面的统一保留天数</span></label>`;

    body.innerHTML = `
      <div class="card">
        <div class="card-head"><h3>分时段计划</h3>
          <span class="sub right">计划生效时，只有时间窗内的时段才做检测；计划外一律静默，也不发通知</span></div>
        <div class="card-body">
          <div class="chips">
            <button class="btn sm" id="plAdd">${icon("plus")}新建计划</button>
            <button class="btn sm ghost" id="plReload">${icon("refresh")}刷新当前状态</button>
          </div>
          <p class="field-help mt-2">规则：镜头专属计划优先于「全部镜头」计划；同一镜头多个窗口取并集；跨零点（如 22:00–06:00）算到次日凌晨。</p>
        </div>
        <div class="table-wrap">
          <table>
            <thead><tr><th>名称</th><th>状态</th><th>时间窗</th><th>星期</th><th>镜头</th><th>运动</th><th>AI</th><th>通知</th><th>操作</th></tr></thead>
            <tbody>${table}</tbody>
          </table>
        </div>
      </div>

      <div class="card mt-3">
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
          <div class="chips mt-2">
            <button class="btn primary" id="rtSave">${icon("check")}保存保留策略</button>
            <span class="field-help">录像段的保留仍由「录像与存储 → 保留天数」决定，这里只管事件与缩略图/切片。</span>
          </div>
        </div>
      </div>`;

    document.getElementById("plReload").onclick = () => renderPlan();
    document.getElementById("plAdd").onclick = () => editPlan(null);
    document.getElementById("rtSave").onclick = async () => {
      const patch = {};
      for (const key of ["person", "vehicle", "pet", "motion", "object"]) {
        const v = Math.max(0, Math.min(3650, Number(document.getElementById(`rt-${key}`).value) || 0));
        if (v > 0) patch[key] = v;
      }
      await save({ event_retain_by_type: patch });
      toast("保留策略已保存", "ok");
    };

    body.querySelectorAll("[data-plan-edit]").forEach((b) => {
      b.onclick = () => editPlan(rows.find((x) => String(x.id) === b.dataset.planEdit));
    });
    body.querySelectorAll("[data-plan-del]").forEach((b) => {
      b.onclick = async () => {
        const sc = rows.find((x) => String(x.id) === b.dataset.planDel);
        if (!(await confirmDialog({ title: "删除计划？", text: `「${sc.name}」删除后，该时间段恢复按三层开关检测。`, okText: "删除", danger: true }))) return;
        try {
          await api(`/api/schedules/${sc.id}`, { method: "DELETE" });
          toast("已删除", "ok");
          renderPlan();
        } catch (e) { toast(e.message, "err", 4000); }
      };
    });
    body.querySelectorAll("[data-plan-toggle]").forEach((b) => {
      b.onclick = async () => {
        const sc = rows.find((x) => String(x.id) === b.dataset.planToggle);
        try {
          // The API rejects unknown fields, so send the plan shape, not the row.
          await api(`/api/schedules/${sc.id}`, {
            method: "PATCH",
            body: {
              name: sc.name, enabled: !sc.enabled, days: sc.days,
              start_min: sc.start_min, end_min: sc.end_min, lens_id: sc.lens_id || "",
              motion: sc.motion, ai: sc.ai, notify: sc.notify,
            },
          });
          renderPlan();
        } catch (e) { toast(e.message, "err", 4000); }
      };
    });
  }

  function editPlan(sc) {
    const isNew = !sc;
    const days = sc ? sc.days : 127;
    const opts = lenses().map((x) => `<option value="${esc(x.lens.id)}" ${sc && sc.lens_id === x.lens.id ? "selected" : ""}>${esc(x.cam.name)} · ${esc(x.lens.name)}</option>`).join("");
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
        renderPlan();
      } catch (err) {
        toast(err.message, "err", 4000);
      } finally {
        btn.disabled = false;
      }
    };
  }

  // ---------------- 3. AI ----------------
  function renderAI() {
    const ready = ai && ai.ready;
    // cfg.ai_classes is a list of COCO ids; /api/ai/status reports the classes
    // that are actually in use as COCO *names* (english), so map them back.
    const byName = {};
    for (const [id, zh] of Object.entries(COCO)) { byName[zh] = Number(id); byName[COCO_EN[id]] = Number(id); }
    const active = (cfg.ai_classes && cfg.ai_classes.length)
      ? cfg.ai_classes
      : ((ai && ai.classes) || []).map((n) => (typeof n === "number" ? n : byName[n])).filter((n) => n !== undefined);
    const classes = new Set(active);
    const all = [0, 1, 2, 3, 5, 7, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 26, 28, 39, 41, 56, 57, 58, 67];
    // Per-kind thresholds: a cat is a few dozen pixels and scores lower than a
    // car, so one global cut either floods on lanterns or never sees the cat.
    const cms = cfg.ai_class_min_score || {};
    const kindSc = (k, dflt) => (typeof cms[k] === "number" ? cms[k] : dflt);
    body.innerHTML = `
      <div class="card">
        <h3>AI 目标检测 <span class="badge ${ready ? "ok" : "warn"} dot ml-2">${ready ? "运行中" : "未就绪"}</span></h3>
        <div class="kv">
          <dt>运行库</dt><dd>${ai && ai.lib_ready ? `ONNX Runtime ${esc(ai.runtime || "")}` : "缺失"}</dd>
          <dt>模型</dt><dd class="mono-block">${esc((ai && ai.model_path) || "-")}</dd>
          <dt>推理耗时</dt><dd>${ai && ai.last_infer_ms ? `${ai.last_infer_ms} ms/帧` : "—"}</dd>
          <dt>固定目标抑制</dt><dd>${(() => {
            const ls = (ai && ai.lenses) || [];
            const st = ls.reduce((n, l) => n + (l.dropped_static || 0), 0);
            const sk = ls.reduce((n, l) => n + (l.dropped_still || 0), 0);
            const sp = ls.reduce((n, l) => n + (l.skipped_still || 0), 0);
            const tr = ls.reduce((n, l) => n + (l.dropped_transient || 0), 0);
            if (!st && !sk && !sp && !tr) return "—";
            const parts = [`${st} 次重复目标`, `${sk} 次画面无变化`];
            if (tr) parts.push(`${tr} 次单帧误检`);
            if (sp) parts.push(`${sp} 帧静止跳过推理`);
            return parts.join("、");
          })()}</dd>
          ${ai && ai.error ? `<dt>状态</dt><dd class="err">${esc(ai.error)}</dd>` : ""}
        </div>
        <div class="set-grid mt-3">
          <label class="sw self-end"><input id="aOn" type="checkbox" ${cfg.ai_enabled ? "checked" : ""}><span>启用 AI 检测</span></label>
          <label class="set-field"><span>置信度阈值</span><input id="aSc" type="number" step="0.01" min="0.1" max="0.99" value="${cfg.ai_min_score}">
            <small>0.45 平衡；0.30 抓得全但误报多。</small></label>
          <label class="set-field"><span>采样帧率（fps）</span><input id="aFps" type="number" step="0.5" min="0.1" max="10" value="${cfg.ai_fps}">
            <small>与运动检测共用同一条解码管道。</small></label>
          <label class="set-field"><span>同类事件合并窗口（秒）</span><input id="aGap" type="number" min="0" max="3600" value="${cfg.ai_event_gap_sec ?? 20}">
            <small>窗口内重复命中只延长同一条事件。</small></label>
          <label class="set-field"><span>推理后端</span>
            <select id="aProv">
              <option value="cpu" ${(cfg.ai_provider || "cpu") === "cpu" ? "selected" : ""}>CPU（ONNX Runtime）</option>
              <option value="openvino" ${cfg.ai_provider === "openvino" ? "selected" : ""}>OpenVINO（需带该后端的推理库）</option>
            </select>
            <small>OpenVINO 需要替换成带该执行后端的 libonnxruntime；库不支持时自动回落到 CPU 并在日志里说明。</small></label>
          <label class="set-field"><span>推理线程数</span><input id="aThr" type="number" min="0" max="16" value="${cfg.ai_threads ?? 2}">
            <small>0 表示默认 2。线程越多单帧越快，但会和录制、界面抢 CPU。</small></label>
        </div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>按类型阈值 <span class="sub">覆盖上面的全局置信度</span></h3>
        <div class="set-grid">
          <label class="set-field"><span>人 person</span><input id="aTp" type="number" step="0.01" min="0.1" max="0.99" value="${kindSc("person", 0.45)}">
            <small>灯笼、路灯这类固定物体常常稳定在 0.45 左右；调高到 0.55 更干净，代价是远一点的人会漏。</small></label>
          <label class="set-field"><span>宠物 pet</span><input id="aTpet" type="number" step="0.01" min="0.1" max="0.99" value="${kindSc("pet", 0.35)}">
            <small>猫狗在画面里往往只有几十像素，阈值要低于人。</small></label>
          <label class="set-field"><span>车辆 vehicle</span><input id="aTv" type="number" step="0.01" min="0.1" max="0.99" value="${kindSc("vehicle", 0.5)}">
            <small>车大且特征明显，可以提高以减少反光误报。</small></label>
        </div>
        <div class="dim fs-12 mt-2">同一位置反复出现的目标（灯笼、落地灯、停着的拖车）会被另外记成「场景」并停止产生事件，与阈值无关。</div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>关注类别 <span class="sub">其余类别直接丢弃</span></h3>
        <div class="chk-grid">
          ${all.map((c) => `<label class="chk"><input type="checkbox" data-cls="${c}" ${classes.has(c) ? "checked" : ""}>${esc(classLabel(c))}</label>`).join("")}
        </div>
        <div class="row mt-2">
          <button class="btn sm ghost" id="aAll">全选</button>
          <button class="btn sm ghost" id="aNone">全不选</button>
          <span class="grow"></span>
          <span class="dim fs-12">默认：人 / 车 / 宠物</span>
        </div>
      </div>

      <div class="spacer"></div>
      <div class="card">
        <h3>自检 <span class="sub">立即抓一帧跑一次推理</span></h3>
        <div class="row">
          <select id="aTestLens">${lenses().map(({ cam, lens }) => `<option value="${esc(lens.id)}">${esc(cam.name)} · ${esc(lensName(lens.id))}</option>`).join("")}</select>
          <button class="btn sm" id="aTest">开始检测</button>
          <span class="grow"></span><span class="dim fs-12" id="aTestMsg"></span>
        </div>
        <div id="aTestBox" class="mt-3"></div>
      </div>

      <div class="row mt-3"><span class="grow"></span><button class="btn primary" id="aSave">保存</button></div>`;

    saveBtn("#aSave", () => {
      const picked = [...body.querySelectorAll("[data-cls]")].filter((n) => n.checked).map((n) => Number(n.dataset.cls));
      if (!picked.length) { toast("至少选一个类别", "warn"); return; }
      save({
        ai_enabled: chk("#aOn"),
        ai_min_score: num("#aSc"),
        ai_fps: num("#aFps"),
        ai_event_gap_sec: num("#aGap"),
      ai_provider: document.querySelector("#aProv") ? document.querySelector("#aProv").value : undefined,
      ai_threads: num("#aThr"),
        ai_classes: picked,
        ai_class_min_score: {
          person: num("#aTp"),
          pet: num("#aTpet"),
          vehicle: num("#aTv"),
        },
      });
    });
    saveBtn("#aAll", () => body.querySelectorAll("[data-cls]").forEach((n) => { n.checked = true; }));
    saveBtn("#aNone", () => body.querySelectorAll("[data-cls]").forEach((n) => { n.checked = false; }));
    saveBtn("#aTest", async () => {
      const lens = body.querySelector("#aTestLens").value;
      const msg = body.querySelector("#aTestMsg");
      const box = body.querySelector("#aTestBox");
      msg.textContent = "检测中…";
      try {
        const r = await api("/api/ai/test", { method: "POST", body: { lens } });
        msg.textContent = `${r.count} 个目标 · ${r.ms} ms`;
        box.innerHTML = `<div class="grid-2 items-start">
          <img src="${r.thumb}" style="width:100%;border-radius:10px;border:1px solid var(--line)">
          <table class="tbl tight"><thead><tr><th>类型</th><th>置信度</th><th>位置</th></tr></thead><tbody>
            ${(r.detections || []).map((d) => `<tr><td>${esc(d.label || classLabel(d.class))}</td><td>${d.score.toFixed(3)}</td><td class="mono">${d.box.x.toFixed(2)}, ${d.box.y.toFixed(2)} · ${d.box.w.toFixed(2)}×${d.box.h.toFixed(2)}</td></tr>`).join("") || `<tr><td colspan="3">这一帧没有目标</td></tr>`}
          </tbody></table></div>`;
      } catch (e) { msg.textContent = "失败：" + e.message; }
    });
  }

  // ---------------- 外观：浅色 / 深色 / 跟随系统 ----------------
  function renderLook() {
    const pref = getThemePref();
    const resolved = currentResolvedTheme();
    body.innerHTML = `<div class="card">
      <h3>外观</h3>
      <p class="sub">选择界面主题，立即生效（与右上角主题按钮同步，不需要点保存）。</p>
      <div class="seg" id="lookTheme" role="group" aria-label="界面主题">
        <button data-pref="light" class="${pref === "light" ? "on" : ""}" aria-pressed="${pref === "light"}">浅色</button>
        <button data-pref="dark" class="${pref === "dark" ? "on" : ""}" aria-pressed="${pref === "dark"}">深色</button>
        <button data-pref="system" class="${pref === "system" ? "on" : ""}" aria-pressed="${pref === "system"}">跟随系统</button>
      </div>
      <p class="faint fs-12" style="margin-top:10px">当前显示：${resolved === "light" ? "浅色" : "深色"}${pref === "system" ? "（跟随系统）" : ""}</p>
    </div>`;
    body.querySelectorAll("#lookTheme button").forEach((b) => b.addEventListener("click", () => {
      setThemePref(b.dataset.pref);
      renderLook();
    }));
  }

  // ---------------- 4. streaming / HLS ----------------
  function renderStream() {
    const enc = (S.info && S.info.encoder) || {};
    const encNow = enc.vaapi ? `${enc.avc_codec || "h264_vaapi"}（GPU）` : `${enc.avc_codec || "libx264"}（CPU）`;
    body.innerHTML = `<div class="card">
      <h3>直播与回放码流</h3>
      <div class="set-grid">
        <label class="set-field"><span>转码编码器</span>
          <select id="vEncoder">
            <option value="auto" ${(cfg.encoder || "auto") === "auto" ? "selected" : ""}>自动（有 VAAPI 就用 GPU）</option>
            <option value="vaapi" ${cfg.encoder === "vaapi" ? "selected" : ""}>VAAPI（GPU）</option>
            <option value="libx264" ${cfg.encoder === "libx264" ? "selected" : ""}>libx264（CPU）</option>
          </select>
          <small>当前生效：<b id="vEncNow">${esc(encNow)}</b>${enc.error ? " · " + esc(enc.error) : ""}</small></label>
        <label class="set-field"><span>直播默认编码</span>
          <select id="vCodec">
            <option value="h264" ${cfg.live_codec === "h264" ? "selected" : ""}>H.264（浏览器通用，转码）</option>
            <option value="hevc" ${cfg.live_codec === "hevc" ? "selected" : ""}>HEVC 直通（省 CPU，Safari/新 Chrome）</option>
          </select><small>HEVC 直通零转码，但部分浏览器解不出。</small></label>
        <label class="set-field"><span>直播默认高度</span>
          <select id="vLiveH">${[480, 720, 1080].map((h) => `<option value="${h}" ${cfg.live_height === h ? "selected" : ""}>${h}p</option>`).join("")}</select></label>
        <label class="set-field"><span>回放默认高度</span>
          <select id="vPlayH">${[480, 720, 1080].map((h) => `<option value="${h}" ${cfg.playback_height === h ? "selected" : ""}>${h}p</option>`).join("")}</select>
          <small>回放按需转码，每观众约 1 个核。</small></label>
      </div>
      <div class="spacer"></div>
      <h3>HLS</h3>
      <div class="set-grid">
        <label class="set-field"><span>切片时长（秒）</span><input id="hSeg" type="number" min="1" max="10" value="${cfg.hls_segment_sec ?? 2}"></label>
        <label class="set-field"><span>播放列表长度</span><input id="hList" type="number" min="2" max="30" value="${cfg.hls_list_size ?? 6}"></label>
        <label class="set-field"><span>空闲关闭（秒）</span><input id="hIdle" type="number" min="5" max="600" value="${cfg.hls_idle_sec ?? 30}">
          <small>没人拉播放列表超过该时间就停掉 ffmpeg。</small></label>
      </div>
      <div class="row mt-2"><span class="grow"></span><button class="btn primary" id="vSave">保存</button></div>
    </div>`;
    saveBtn("#vSave", () => save({
      encoder: body.querySelector("#vEncoder").value,
      live_codec: body.querySelector("#vCodec").value,
      live_height: num("#vLiveH"),
      playback_height: num("#vPlayH"),
      hls_segment_sec: num("#hSeg"),
      hls_list_size: num("#hList"),
      hls_idle_sec: num("#hIdle"),
    }));
  }

  // ---------------- 5. RTSP ----------------
  function renderRTSP() {
    const host = location.hostname || "nas";
    body.innerHTML = `<div class="card">
      <h3>RTSP 取流 <span class="sub">给 Frigate / HA / VLC 用</span></h3>
      <div class="set-grid">
        <label class="sw self-end"><input id="rOn" type="checkbox" ${cfg.rtsp_enabled ? "checked" : ""}><span>启用 RTSP 服务</span></label>
        <label class="set-field"><span>监听地址</span><input id="rAddr" value="${esc(cfg.rtsp_addr || ":8654")}"></label>
        <label class="set-field"><span>用户名（留空 = 不鉴权）</span><input id="rUser" value="${esc(cfg.rtsp_username || "")}"></label>
        <label class="set-field"><span>密码</span><input id="rPass" type="password" value="${esc(cfg.rtsp_password || "")}" autocomplete="new-password"></label>
      </div>
      <div class="hint">只支持 RTP-over-TCP（interleaved），单视频轨，无音频。ffmpeg / Frigate / HA generic camera 都支持。</div>
      <div class="spacer"></div>
      <table class="tbl tight"><thead><tr><th>镜头</th><th>地址</th></tr></thead><tbody>
        ${lenses().map(({ lens }) => `<tr><td>${esc(lensName(lens.id))}</td>
          <td class="mono-block">rtsp://${esc((cfg.rtsp_username || "") ? cfg.rtsp_username + ":••••@" : "")}${esc(host)}:${esc((cfg.rtsp_addr || ":8654").replace(":", ""))}/lens/${esc(lens.id)}</td></tr>`).join("") || `<tr><td colspan="2">还没有镜头</td></tr>`}
      </tbody></table>
      <div class="row mt-2"><span class="grow"></span><button class="btn primary" id="rSave">保存</button></div>
    </div>`;
    saveBtn("#rSave", () => save({
      rtsp_enabled: chk("#rOn"),
      rtsp_addr: txt("#rAddr"),
      rtsp_username: txt("#rUser"),
      rtsp_password: txt("#rPass"),
    }));
  }

  // ---------------- 6. notifications ----------------
  function renderHook() {
    const TYPES = [["person", "有人"], ["vehicle", "车辆"], ["pet", "宠物"], ["motion", "移动"], ["object", "其它"]];
    const chosen = new Set(cfg.notify_types || []);
    body.innerHTML = `<div class="card">
      <h3>通知策略 <span class="sub">对所有通道生效</span></h3>
      <div class="set-grid">
        <label class="sw self-end"><input id="nOn" type="checkbox" ${cfg.notify_enabled ? "checked" : ""}><span>启用事件通知</span></label>
        <label class="set-field"><span>最低分数</span><input id="nScore" type="number" min="0" max="0.99" step="0.01" value="${cfg.notify_min_score ?? 0}">
          <small>0 = 不按分数过滤。</small></label>
        <label class="set-field"><span>同镜头冷却（秒）</span><input id="nCool" type="number" min="0" max="3600" value="${cfg.notify_cooldown_sec ?? 0}">
          <small>0 = 不限制，连续移动会每条都发。</small></label>
        <label class="set-field"><span>静默开始</span><input id="nQStart" type="time" value="${esc(cfg.notify_quiet_start || "")}"></label>
        <label class="set-field"><span>静默结束</span><input id="nQEnd" type="time" value="${esc(cfg.notify_quiet_end || "")}">
          <small>两项都填才生效，可跨零点（22:00 → 07:00）。</small></label>
      </div>
      <div class="set-field mt-3"><span>推送的事件类型 <small class="dim">（全不选 = 全部）</small></span>
        <div class="chips" id="nTypes">
          ${TYPES.map(([v, label]) => `<button type="button" class="chip-btn ${chosen.has(v) ? "on" : ""}" data-t="${v}">${label}</button>`).join("")}
        </div>
      </div>
    </div>

    <div class="spacer"></div>
    <div class="card">
      <h3>Webhook</h3>
      <div class="set-grid">
        <label class="set-field"><span>URL</span><input id="hUrl" value="${esc(cfg.webhook_url || "")}" placeholder="https://example.com/kanjia-hook"></label>
        <label class="set-field"><span>签名密钥（可选）</span><input id="hSecret" type="password" value="${esc(cfg.webhook_secret || "")}" placeholder="留空则不签名"></label>
      </div>
      <div class="hint">事件触发时 POST JSON，带 <code>X-Kanjia-Signature: sha256=…</code>；失败重试 3 次（0/1/3 秒）。</div>
      <div class="spacer"></div>
      <h3>MQTT</h3>
      <div class="set-grid">
        <label class="sw self-end"><input id="qOn" type="checkbox" ${cfg.mqtt_enabled ? "checked" : ""}><span>启用</span></label>
        <label class="set-field"><span>Broker</span><input id="qBroker" value="${esc(cfg.mqtt_broker || "")}" placeholder="tcp://127.0.0.1:1883"></label>
        <label class="set-field"><span>Topic 前缀</span><input id="qPrefix" value="${esc(cfg.mqtt_prefix || "kanjia")}"></label>
        <label class="set-field"><span>用户名</span><input id="qUser" value="${esc(cfg.mqtt_username || "")}"></label>
        <label class="set-field"><span>密码</span><input id="qPass" type="password" value="${esc(cfg.mqtt_password || "")}" autocomplete="new-password"></label>
      </div>
      <div class="hint">开启后自动向 Home Assistant 发布发现消息（相机 + 移动/有人/车辆/宠物）。</div>
      <div class="spacer"></div>
      <h3>邮件（可选）</h3>
      <div class="set-grid">
        <label class="sw self-end"><input id="mOn" type="checkbox" ${cfg.mail_enabled ? "checked" : ""}><span>事件时发邮件</span></label>
        <label class="sw self-end"><input id="mTLS" type="checkbox" ${cfg.smtp_tls ? "checked" : ""}><span>隐式 TLS（465）</span></label>
        <label class="set-field"><span>SMTP 主机</span><input id="mHost" value="${esc(cfg.smtp_host || "")}" placeholder="smtp.qq.com"></label>
        <label class="set-field"><span>端口</span><input id="mPort" type="number" min="1" max="65535" value="${cfg.smtp_port || 587}"></label>
        <label class="set-field"><span>用户名</span><input id="mUser" value="${esc(cfg.smtp_user || "")}"></label>
        <label class="set-field"><span>密码</span><input id="mPass" type="password" value="${esc(cfg.smtp_pass || "")}" autocomplete="new-password"></label>
        <label class="set-field"><span>发件人</span><input id="mFrom" value="${esc(cfg.smtp_from || "")}"></label>
        <label class="set-field"><span>收件人（逗号分隔）</span><input id="mTo" value="${esc(cfg.smtp_to || "")}"></label>
      </div>
      <div class="spacer"></div>
      <h3>手机推送（ntfy / Telegram）</h3>
      <div class="set-grid">
        <label class="set-field"><span>ntfy 地址</span><input id="fNtfy" value="${esc(cfg.ntfy_url || "")}" placeholder="https://ntfy.sh/kanjia-xxxx"></label>
        <label class="set-field"><span>ntfy token（可选）</span><input id="fNtfyTok" type="password" value="${esc(cfg.ntfy_token || "")}" autocomplete="new-password"></label>
        <label class="set-field"><span>Telegram Bot Token</span><input id="fTgTok" type="password" value="${esc(cfg.telegram_token || "")}" placeholder="123456:ABC-DEF…" autocomplete="new-password"></label>
        <label class="set-field"><span>Telegram Chat ID</span><input id="fTgChat" value="${esc(cfg.telegram_chat_id || "")}" placeholder="-1001234567890"></label>
      </div>
      <div class="hint">这两路只用于运行告警（相机离线、磁盘不足、录像中断），不受上面的类型/分数/静默时段限制；手机装 ntfy 或 Telegram 就能收到。</div>
      <div class="row mt-2">
        <button class="btn sm ghost" id="hTestHook">测试 Webhook</button>
        <button class="btn sm ghost" id="hTestMqtt">测试 MQTT</button>
        <button class="btn sm ghost" id="hTestMail">测试邮件</button>
        <span class="grow"></span>
        <button class="btn primary" id="hSave">保存</button>
      </div>
      <div class="msg" id="hTestMsg"></div>
    </div>`;
    const probe = async (target) => {
      const box = body.querySelector("#hTestMsg");
      box.textContent = "发送中…";
      try {
        await api("/api/notify/test", { method: "POST", body: { target } });
        box.textContent = target === "mqtt" ? "已发布到 <prefix>/camera/<id>/event"
          : target === "mail" ? "测试邮件已发出，检查收件箱（含垃圾箱）"
          : "Webhook 已收到（2xx）";
        toast("测试通知已发送", "ok");
      } catch (e) { box.textContent = "失败：" + e.message; toast(e.message, "err"); }
    };
    saveBtn("#hTestHook", () => probe("webhook"));
    saveBtn("#hTestMqtt", () => probe("mqtt"));
    saveBtn("#hTestMail", () => probe("mail"));
    body.querySelector("#nTypes").onclick = (e) => {
      const b = e.target.closest("button[data-t]");
      if (b) b.classList.toggle("on");
    };
    const selectedTypes = () => Array.from(body.querySelectorAll("#nTypes .chip-btn.on")).map((b) => b.dataset.t);
    saveBtn("#hSave", () => save({
      notify_enabled: chk("#nOn"),
      notify_min_score: num("#nScore"),
      notify_cooldown_sec: num("#nCool"),
      notify_quiet_start: txt("#nQStart"),
      notify_quiet_end: txt("#nQEnd"),
      notify_types: selectedTypes(),
      webhook_url: txt("#hUrl"),
      webhook_secret: txt("#hSecret"),
      ntfy_url: txt("#fNtfy"),
      ntfy_token: txt("#fNtfyTok"),
      telegram_token: txt("#fTgTok"),
      telegram_chat_id: txt("#fTgChat"),
      mqtt_enabled: chk("#qOn"),
      mqtt_broker: txt("#qBroker"),
      mqtt_prefix: txt("#qPrefix"),
      mqtt_username: txt("#qUser"),
      mqtt_password: txt("#qPass"),
      mail_enabled: chk("#mOn"),
      smtp_tls: chk("#mTLS"),
      smtp_host: txt("#mHost"),
      smtp_port: num("#mPort"),
      smtp_user: txt("#mUser"),
      smtp_pass: txt("#mPass"),
      smtp_from: txt("#mFrom"),
      smtp_to: txt("#mTo"),
    }));
  }

  // ---------------- 7. xiaomi ----------------
  function renderXiaomi() {
    const t = tok || {};
    const ok = t.has_refresh;
    const left = t.remaining_sec ? Math.round(t.remaining_sec / 3600) : 0;
    body.innerHTML = `<div class="card">
      <h3>小米账号 <span class="badge ${ok ? "ok" : "warn"} dot ml-2">${ok ? "自动续期已就绪" : "缺少续期凭据"}</span></h3>
      <div class="kv">
        <dt>设备标识</dt><dd class="mono">${esc(t.device_id || "—")}</dd>
        <dt>Access Token</dt><dd>${t.has_token ? `有效 · 剩 ${left} 小时` : "未配置"}</dd>
        <dt>Refresh Token</dt><dd>${ok ? "已保存（每 12 小时自动刷新）" : "无"}</dd>
        <dt>PassToken</dt><dd>${t.has_pass_token ? "已保存（可自动重铸）" : "无"}</dd>
        <dt>上次刷新</dt><dd>${t.last_refresh_ms ? fmtAgo(t.last_refresh_ms) : "—"}</dd>
        ${t.last_error ? `<dt>最近错误</dt><dd class="err">${esc(t.last_error)}</dd>` : ""}
      </div>
      <div class="spacer"></div>
      <div class="row"><button class="btn sm" id="xQr">扫码登录</button>
        <button class="btn sm" id="xForce">立即刷新</button>
        <button class="btn sm" id="xPick">从账户添加摄像头</button>
        <span class="grow"></span><span class="dim fs-12">三种入口任选其一</span></div>
      <div class="spacer"></div>
      <div class="set-grid">
        <label class="set-field"><span>方式一 · refresh_token</span><input id="xRefresh" placeholder="粘贴 refresh_token（217 字符）"></label>
        <label class="set-field"><span>方式二 · passToken</span><input id="xPass" placeholder="passToken"></label>
        <label class="set-field"><span>userId</span><input id="xUser" type="number" placeholder="314355753"></label>
      </div>
      <div class="row mt-2">
        <button class="btn sm ghost" id="xSaveRefresh">保存 refresh_token</button>
        <button class="btn sm ghost" id="xSavePass">用 Cookie 铸造凭据</button>
      </div>
      <div class="hint">扫码在浏览器里完成，凭据只落在本机数据库。passToken 可在 refresh 失效后自动重铸，无需再扫码。</div>
    </div>`;

    saveBtn("#xQr", () => qrLogin());
    saveBtn("#xPick", () => {
      // The picker needs the camera list and the live status, which the cameras
      // page already loads; borrowing it beats a second copy of the same table.
      location.hash = "#/cameras?pick=1";
    });
    saveBtn("#xForce", async (e) => {
      e.currentTarget.disabled = true;
      try {
        await api("/api/system/xiaomi/refresh", { method: "POST" });
        toast("刷新成功，会话正在重建", "ok");
        tok = await api("/api/system/xiaomi").catch(() => tok);
        setTimeout(renderXiaomi, 1200);
      } catch (err) { toast(err.message, "err"); } finally { e.currentTarget.disabled = false; }
    });
    saveBtn("#xSaveRefresh", async () => {
      const v = txt("#xRefresh");
      if (v.length < 40) { toast("refresh_token 太短", "warn"); return; }
      try {
        await api("/api/system/xiaomi", { method: "POST", body: { refresh_token: v } });
        toast("已保存，正在兑换", "ok");
        setTimeout(async () => { tok = await api("/api/system/xiaomi").catch(() => tok); renderXiaomi(); }, 1500);
      } catch (e) { toast(e.message, "err"); }
    });
    saveBtn("#xSavePass", async () => {
      const pass = txt("#xPass");
      const uid = Number(body.querySelector("#xUser").value) || 0;
      if (pass.length < 40) { toast("passToken 太短", "warn"); return; }
      try {
        const r = await api("/api/system/xiaomi", { method: "POST", body: { pass_token: pass, user_id: uid } });
        toast(r.minted ? "已铸造凭据，会话正在重建" : "已保存", "ok");
      } catch (e) { toast(e.message, "err"); }
    });
  }

  async function qrLogin() {
    const m = modal({ title: "米家 App 扫码登录", html: `<div class="spin-row">正在获取二维码…</div>` });
    let timer = 0;
    try {
      const st = await api("/api/system/xiaomi/login", { method: "POST" });
      if (st.state === "done") { m.body.innerHTML = `<div class="msg ok">当前凭据仍然有效，无需重新登录。</div>`; return; }
      const img = document.createElement("img");
      img.src = mediaURL("/api/system/xiaomi/login/qr") + "&r=" + Date.now();
      img.style.cssText = "width:240px;height:240px;border-radius:12px;background:#fff;padding:8px;display:block;margin:0 auto";
      m.body.innerHTML = `<div class="center">打开米家 App → 我的 → 右上角扫一扫</div>`;
      m.body.appendChild(img);
      const hint = document.createElement("div");
      hint.className = "msg";
      hint.textContent = "等待扫码…";
      m.body.appendChild(hint);
      timer = setInterval(async () => {
        try {
          const s = await api("/api/system/xiaomi/login");
          if (s.state === "done") {
            clearInterval(timer); m.close();
            toast("登录成功，凭据已更新", "ok");
            tok = await api("/api/system/xiaomi").catch(() => tok);
            renderXiaomi();
          } else if (s.state === "failed" || s.state === "expired") {
            clearInterval(timer);
            hint.textContent = s.error ? "失败：" + s.error : "二维码已过期，请重试";
            hint.className = "msg err";
          } else if (s.state === "scanned") {
            hint.textContent = "已扫码，请在手机上确认";
          }
        } catch {}
      }, 2500);
      m.root.addEventListener("close", () => clearInterval(timer));
    } catch (e) {
      m.body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
    }
  }

  // ---------------- 8. account ----------------
  async function renderAcct() {
    body.innerHTML = `<div class="card">
      <h3>账号与安全</h3>
      <div class="kv">
        <dt>当前用户</dt><dd>${esc(S.user || "admin")}</dd>
        <dt>会话</dt><dd>30 天有效，改密后其它会话立即失效</dd>
      </div>
      <div class="spacer"></div>
      <div class="set-grid">
        <label class="set-field"><span>原密码</span><input id="pOld" type="password" autocomplete="current-password"></label>
        <label class="set-field"><span>新密码（至少 10 位）</span><input id="pNew" type="password" autocomplete="new-password"></label>
        <label class="set-field"><span>确认新密码</span><input id="pNew2" type="password" autocomplete="new-password"></label>
      </div>
      <div class="row mt-2"><span class="grow"></span><button class="btn primary" id="pSave">修改密码</button></div>
    </div>
    <div class="card">
      <h3>两步验证（TOTP）</h3>
      <div id="tfBody"><div class="spin-row">读取中…</div></div>
    </div>
    <div class="card">
      <h3>登录设备</h3>
      <div id="ssBody"><div class="spin-row">读取中…</div></div>
    </div>
    <div class="card" id="usCard">
      <h3>用户与权限</h3>
      <div id="usBody"><div class="spin-row">读取中…</div></div>
    </div>`;
    saveBtn("#pSave", async () => {
      const oldP = body.querySelector("#pOld").value;
      const n1 = body.querySelector("#pNew").value;
      const n2 = body.querySelector("#pNew2").value;
      if (n1.length < 10) { toast("新密码至少 10 位", "warn"); return; }
      if (n1 !== n2) { toast("两次输入不一致", "warn"); return; }
      try {
        await api("/api/auth/password", { method: "POST", body: { old_password: oldP, new_password: n1 } });
        toast("密码已更新", "ok");
        body.querySelector("#pOld").value = body.querySelector("#pNew").value = body.querySelector("#pNew2").value = "";
      } catch (e) { toast(e.message, "err"); }
    });

    // ---- two-factor ----
    const tf = () => body.querySelector("#tfBody");
    function tfOfferView(st) {
      tf().innerHTML = `<div class="kv">
          <dt>状态</dt><dd>${st.enabled ? "已开启" : "未开启"}</dd>
          <dt>作用</dt><dd>登录时除密码外还要输入验证器里的 6 位验证码</dd>
        </div>
        <div class="row mt-2"><span class="grow"></span>
          ${st.enabled ? `<button class="btn" id="tfOff">关闭</button>` : `<button class="btn primary" id="tfOn">开启</button>`}
        </div>
        <div id="tfStep"></div>`;
      if (st.enabled) {
        tf().querySelector("#tfOff").onclick = () => {
          tf().querySelector("#tfStep").innerHTML = `<div class="set-grid mt-2">
              <label class="set-field"><span>当前密码</span><input id="tfPw" type="password" autocomplete="current-password"></label>
            </div>
            <div class="row mt-2"><span class="grow"></span><button class="btn" id="tfOffOk">确认关闭</button></div>`;
          tf().querySelector("#tfOffOk").onclick = async () => {
            try {
              await api("/api/auth/totp/disable", { method: "POST", body: { password: tf().querySelector("#tfPw").value } });
              toast("两步验证已关闭", "ok");
              loadTOTP();
            } catch (e) { toast(e.message, "err"); }
          };
        };
      } else {
        tf().querySelector("#tfOn").onclick = async () => {
          try {
            const d = await api("/api/auth/totp/setup", { method: "POST" });
            tf().querySelector("#tfStep").innerHTML = `<div class="mt-2">
                <div>在验证器（Google Authenticator / 1Password / 微软 Authenticator）里添加这个密钥：</div>
                <div class="mono-block mt-1">${esc(d.secret)}</div>
                <div class="mt-1"><button class="btn sm" id="tfCopy">复制密钥</button></div>
                <div class="msg mt-1">也可以直接用 otpauth 链接导入：<span class="mono">${esc(d.uri || "")}</span></div>
              </div>
              <div class="set-grid mt-2">
                <label class="set-field"><span>验证器显示的 6 位验证码</span><input id="tfCode" inputmode="numeric" maxlength="7" placeholder="123456"></label>
              </div>
              <div class="row mt-2"><span class="grow"></span><button class="btn primary" id="tfOk">确认开启</button></div>`;
            tf().querySelector("#tfCopy").onclick = () => copyText(d.secret).then(() => toast("已复制", "ok"));
            tf().querySelector("#tfOk").onclick = async () => {
              try {
                await api("/api/auth/totp/enable", { method: "POST", body: { code: tf().querySelector("#tfCode").value.trim() } });
                toast("两步验证已开启", "ok");
                loadTOTP();
              } catch (e) { toast(e.message, "err"); }
            };
          } catch (e) { toast(e.message, "err"); }
        };
      }
    }
    async function loadTOTP() {
      try {
        tfOfferView(await api("/api/auth/totp"));
      } catch (e) {
        tf().innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      }
    }
    loadTOTP();

    // ---- sessions ----
    async function loadSessions() {
      const box = body.querySelector("#ssBody");
      try {
        const d = await api("/api/auth/sessions");
        const rows = d.sessions || [];
        box.innerHTML = rows.length
          ? `<table class="tbl"><thead><tr><th>设备</th><th>登录时间</th><th>最近使用</th><th></th></tr></thead><tbody>
              ${rows.map((s) => `<tr>
                <td>${esc(s.label || "未知浏览器")}${s.current ? ` <span class="badge">当前</span>` : ""}</td>
                <td>${fmtDate(s.created_at)}</td>
                <td>${s.last_used_ms ? fmtAgo(s.last_used_ms) : "—"}</td>
                <td class="right">${s.current ? "" : `<button class="btn sm" data-revoke="${esc(s.id)}">退出</button>`}</td>
              </tr>`).join("")}
            </tbody></table>`
          : `<div class="msg">只有当前这一个会话。</div>`;
        box.querySelectorAll("[data-revoke]").forEach((b) => {
          b.onclick = async () => {
            try {
              await api("/api/auth/sessions/" + encodeURIComponent(b.dataset.revoke), { method: "DELETE" });
              toast("已退出该设备", "ok");
              loadSessions();
            } catch (e) { toast(e.message, "err"); }
          };
        });
      } catch (e) {
        box.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      }
    }
    loadSessions();

    // ---- users (admins only; a viewer gets 403 and the card stays hidden) ----
    const ROLE_CN = { admin: "管理员", viewer: "只读" };
    let usReset = "";       // id whose password is being reset
    let usConfirmDel = "";  // id waiting for a second click
    async function loadUsers() {
      const card = body.querySelector("#usCard");
      const box = body.querySelector("#usBody");
      if (!box) return;
      let d;
      try {
        d = await api("/api/users");
      } catch (e) {
        card.classList.add("hide");
        return;
      }
      card.classList.remove("hide");
      const rows = d.users || [];
      const roles = d.roles || ["admin", "viewer"];
      box.innerHTML = `<table class="tbl"><thead><tr><th>用户名</th><th>角色</th><th>两步验证</th><th>创建时间</th><th></th></tr></thead><tbody>
          ${rows.map((u) => `<tr>
            <td>${esc(u.username)}${u.username === d.me ? ` <span class="badge">我</span>` : ""}</td>
            <td><select data-role="${esc(u.id)}">${roles.map((r) => `<option value="${esc(r)}"${r === u.role ? " selected" : ""}>${esc(ROLE_CN[r] || r)}</option>`).join("")}</select></td>
            <td>${u.totp_enabled ? "已开启" : "—"}</td>
            <td>${fmtDate(u.created_at)}</td>
            <td class="right">
              <button class="btn sm" data-reset="${esc(u.id)}">重置密码</button>
              ${u.username === d.me ? "" : `<button class="btn sm" data-del="${esc(u.id)}">${usConfirmDel === u.id ? "确认删除" : "删除"}</button>`}
            </td>
          </tr>`).join("")}
        </tbody></table>
        ${usReset ? `<div class="set-grid mt-2">
          <label class="set-field"><span>给 ${esc((rows.find((u) => u.id === usReset) || {}).username || "")} 设置新的初始密码（至少 8 位）</span><input id="usNewPass" type="password" autocomplete="new-password"></label>
        </div>
        <div class="row mt-2"><span class="msg grow">对方下次登录会被要求改密码。</span><button class="btn" id="usResetCancel">取消</button><button class="btn primary" id="usResetOk">保存</button></div>` : ""}
        <div class="set-grid mt-2">
          <label class="set-field"><span>用户名</span><input id="usName" placeholder="3-32 位字母数字，如 gran"></label>
          <label class="set-field"><span>初始密码（至少 8 位）</span><input id="usPass" type="password" autocomplete="new-password"></label>
          <label class="set-field"><span>角色</span><select id="usRole"><option value="viewer">只读（能看不能改）</option><option value="admin">管理员</option></select></label>
        </div>
        <div class="row mt-2"><span class="msg grow">只读账号能看实时、回放、事件，但改不了任何设置。新账号首次登录会被要求改密码。</span><button class="btn primary" id="usAdd">添加账号</button></div>`;

      box.querySelectorAll("[data-role]").forEach((sel) => {
        sel.onchange = async () => {
          try {
            await api("/api/users/" + encodeURIComponent(sel.dataset.role), { method: "PATCH", body: { role: sel.value } });
            toast("角色已更新", "ok");
            loadUsers();
          } catch (e) {
            toast(e.message, "err");
            loadUsers();
          }
        };
      });
      box.querySelectorAll("[data-reset]").forEach((b) => {
        b.onclick = () => { usReset = b.dataset.reset; usConfirmDel = ""; loadUsers(); };
      });
      box.querySelectorAll("[data-del]").forEach((b) => {
        b.onclick = async () => {
          const id = b.dataset.del;
          if (usConfirmDel !== id) { usConfirmDel = id; loadUsers(); return; }
          try {
            await api("/api/users/" + encodeURIComponent(id), { method: "DELETE" });
            toast("账号已删除", "ok");
            usConfirmDel = "";
            loadUsers();
          } catch (e) { toast(e.message, "err"); }
        };
      });
      const rc = box.querySelector("#usResetCancel");
      if (rc) rc.onclick = () => { usReset = ""; loadUsers(); };
      const ro = box.querySelector("#usResetOk");
      if (ro) ro.onclick = async () => {
        const v = box.querySelector("#usNewPass").value;
        if (v.length < 8) { toast("初始密码至少 8 位", "warn"); return; }
        try {
          await api("/api/users/" + encodeURIComponent(usReset), { method: "PATCH", body: { password: v } });
          toast("密码已重置", "ok");
          usReset = "";
          loadUsers();
        } catch (e) { toast(e.message, "err"); }
      };
      box.querySelector("#usAdd").onclick = async () => {
        const username = box.querySelector("#usName").value.trim();
        const pass = box.querySelector("#usPass").value;
        if (pass.length < 8) { toast("初始密码至少 8 位", "warn"); return; }
        try {
          await api("/api/users", { method: "POST", body: { username, password: pass, role: box.querySelector("#usRole").value } });
          toast("账号已添加", "ok");
          loadUsers();
        } catch (e) { toast(e.message, "err"); }
      };
    }
    loadUsers();
  }

  // ---------------- 9. about ----------------
  async function renderAbout() {
    let info = {};
    try { info = await api("/api/system/info"); } catch {}
    const c = info.counts || {};
    // /api/system/info 的 version 是对象（version/commit/go/os/arch），不是字符串；
    // 直接插值会渲染成 [object Object]（Round 13 生产截图 KJ-UI-R13-004）。
    const vi = info.version && typeof info.version === "object" ? info.version : { version: info.version || "" };
    const verText = [vi.version, vi.commit && vi.commit !== "dev" ? `(${vi.commit})` : ""].filter(Boolean).join(" ");
    const upSec = info.uptime_sec || 0;
    const upText = upSec >= 3600 ? `${Math.floor(upSec / 3600)} 小时 ${Math.floor((upSec % 3600) / 60)} 分` : `${Math.floor(upSec / 60)} 分钟`;
    body.innerHTML = `<div class="card">
      <h3>关于</h3>
      <div class="kv">
        <dt>版本</dt><dd class="mono">${esc(verText)}</dd>
        <dt>运行时长</dt><dd>${upText}</dd>
        <dt>数据目录</dt><dd class="mono-block">${esc(info.data_dir || "")}</dd>
        <dt>数据库</dt><dd class="mono-block">${esc(info.db_path || "")} · ${fmtB(info.db_bytes || 0)}</dd>
        <dt>统计</dt><dd>${c.cameras || 0} 相机 · ${c.lenses || 0} 镜头 · ${c.segments || 0} 段录像 · ${c.events || 0} 事件</dd>
        <dt>小米源</dt><dd>${esc(info.xiaomi_source || "")} / ${esc(info.xiaomi_region || "")}</dd>
        <dt>MIoT 库</dt><dd>${info.miotlib_ready ? "已加载" : "未找到"}</dd>
        <dt>AI 模型</dt><dd>${info.ai_model_ready ? "已就绪" : "缺失"}</dd>
      </div>
    </div>`;
  }

  root.querySelector("#setNav").onclick = (e) => {
    const a = e.target.closest("a[data-sec]");
    if (a) show(a.dataset.sec);
  };
  // deep link: #/settings?sec=ai
  const params = new URLSearchParams((location.hash.split("?")[1] || ""));
  // ---------- 共享看板 + API 密钥 ----------

  async function renderShare() {
    body.innerHTML = `<div class="spin-row">加载中…</div>`;
    let boards = [], keys = [];
    try {
      const [b, k] = await Promise.all([api("/api/boards"), api("/api/apikeys")]);
      boards = b.boards || [];
      keys = k.keys || [];
    } catch (e) {
      body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      return;
    }
    const lensCells = lenses().map(({ cam, lens }) =>
      `<label class="chk"><input type="checkbox" value="${esc(lens.id)}" data-bd-lens><span>${esc(lens.name || lensName(lens.id))}</span></label>`).join("")
      || `<p class="field-help">还没有镜头。</p>`;

    const stateOf = (b) => {
      if (!b.enabled) return `<span class="badge">已停用</span>`;
      if (b.expires_ms && b.expires_ms < Date.now()) return `<span class="badge err">已过期</span>`;
      return `<span class="badge ok">可用</span>`;
    };
    const boardRows = boards.map((b) => `<tr>
      <td>${esc(b.name)}<div class="ev-sub">${b.lenses.length} 路 · ${b.layout === "wall" ? "四宫格" : b.layout === "carousel" ? "轮播" : "宫格"}${b.show_events ? " · 事件条" : ""}</div></td>
      <td>${stateOf(b)}</td>
      <td class="num">${b.expires_ms ? fmtDate(b.expires_ms) : "永久"}</td>
      <td class="num">${b.last_seen_ms ? fmtAgo(b.last_seen_ms) : "—"}</td>
      <td><div class="chips">
        <button class="btn sm ghost" data-bd-rot="${esc(b.id)}">换链接</button>
        <button class="btn sm ghost" data-bd-toggle="${esc(b.id)}" data-on="${b.enabled ? "1" : ""}">${b.enabled ? "停用" : "启用"}</button>
        <button class="btn sm ghost danger" data-bd-del="${esc(b.id)}">删除</button>
      </div></td></tr>`).join("")
      || `<tr><td colspan="5"><div class="empty">${icon("live")}<b>还没有共享看板</b>创建一个只读看板，把链接发给家人或大屏。</div></td></tr>`;

    const keyRows = keys.map((k) => `<tr>
      <td>${esc(k.name)}<div class="ev-sub">${esc(k.prefix)}… · ${(k.scopes || []).join(" / ") || "read"}</div></td>
      <td class="num">${fmtDate(k.created_at)}</td>
      <td class="num">${k.last_used_ms ? fmtAgo(k.last_used_ms) : "从未使用"}</td>
      <td><button class="btn sm ghost danger" data-key-del="${esc(k.id)}">吊销</button></td></tr>`).join("")
      || `<tr><td colspan="4"><div class="empty">${icon("export")}<b>还没有 API 密钥</b>给脚本或 Home Assistant 一个只读令牌。</div></td></tr>`;

    body.innerHTML = `
      <div class="card">
        <div class="card-head"><h3>共享看板</h3><span class="sub right">免登录只读链接，链接本身即凭证</span></div>
        <div class="card-body">
          <div class="form-grid">
            <label class="field c4"><span>名称</span><input id="bdName" placeholder="客厅大屏"></label>
            <label class="field c3"><span>布局</span><select id="bdLayout"><option value="grid">宫格（自适应）</option><option value="wall">四宫格（固定 2×2）</option><option value="carousel">轮播</option></select></label>
            <label class="field c3"><span>有效期（天）</span><input id="bdDays" type="number" min="0" max="3650" value="7" placeholder="0 = 永久"></label>
            <label class="field c6"><span>包含镜头</span><div class="chk-grid">${lensCells}</div></label>
            <label class="field inline c6"><div><span>显示事件条</span><p class="field-help">最近事件滚动显示；关掉只剩画面</p></div><span class="sw"><input id="bdEvents" type="checkbox" checked></span></label>
          </div>
          <div class="chips mt-3"><button class="btn primary" id="bdAdd">${icon("plus")}创建看板</button></div>
        </div>
      </div>

      <div class="card flush mt-3">
        <div class="table-wrap"><table>
          <thead><tr><th>看板</th><th>状态</th><th>到期</th><th>最近访问</th><th>操作</th></tr></thead>
          <tbody>${boardRows}</tbody>
        </table></div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>API 密钥</h3><span class="sub right">明文只显示一次，服务端只存哈希</span></div>
        <div class="card-body">
          <div class="chips">
            <label class="field c5"><span>名称</span><input id="akName" placeholder="home-assistant"></label>
            <label class="field c3"><span>权限</span><select id="akScope"><option value="read">只读</option><option value="write">读写</option></select></label>
          </div>
          <div class="chips mt-3"><button class="btn primary" id="akAdd">${icon("plus")}生成密钥</button>
          <span class="field-help">用法：<code>curl -H "X-API-Key: kj_…" http://HOST:8600/api/events</code></span></div>
        </div>
      </div>

      <div class="card flush mt-3">
        <div class="table-wrap"><table>
          <thead><tr><th>密钥</th><th>创建</th><th>最近使用</th><th>操作</th></tr></thead>
          <tbody>${keyRows}</tbody>
        </table></div>
      </div>`;

    const showLink = (title, url) => {
      const m = modal({
        title,
        html: `<p class="field-help">这个链接只显示这一次。任何拿到它的人都能只看画面，不能操作设备。</p>
          <div class="chips mt-3"><input id="lnkVal" class="grow" readonly value="${esc(url)}">
          <button class="btn ghost" id="lnkCopy">${icon("check")}复制</button></div>`,
        footer: `<button class="btn" id="lnkClose">关闭</button>`,
      });
      m.foot.querySelector("#lnkClose").onclick = m.close;
      m.body.querySelector("#lnkCopy").onclick = async () => {
        await copyText(url);
        toast("链接已复制", "ok", 1600);
      };
    };

    body.querySelector("#bdAdd").onclick = async (e) => {
      const name = txt("#bdName");
      const picked = [...body.querySelectorAll("[data-bd-lens]:checked")].map((i) => i.value);
      if (!name) return toast("给看板起个名字", "err");
      if (!picked.length) return toast("至少选一路镜头", "err");
      e.currentTarget.disabled = true;
      try {
        const r = await api("/api/boards", {
          method: "POST",
          body: { name, layout: body.querySelector("#bdLayout").value, lenses: picked, show_events: chk("#bdEvents"), expire_days: num("#bdDays") || 0 },
        });
        showLink("看板已创建", r.url);
        renderShare();
      } catch (err) {
        toast(err.message, "err", 4000);
        e.currentTarget.disabled = false;
      }
    };

    body.querySelectorAll("[data-bd-rot]").forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmDialog({ title: "换新链接？", text: "旧链接会立刻失效，已经打开的页面刷新后就不能再看了。", okText: "换链接" }))) return;
        try {
          const r = await api(`/api/boards/${encodeURIComponent(btn.dataset.bdRot)}/rotate`, { method: "POST" });
          showLink("新链接", r.url);
          renderShare();
        } catch (err) { toast(err.message, "err", 4000); }
      };
    });
    body.querySelectorAll("[data-bd-toggle]").forEach((btn) => {
      btn.onclick = async () => {
        try {
          await api(`/api/boards/${encodeURIComponent(btn.dataset.bdToggle)}`, { method: "PATCH", body: { enabled: !btn.dataset.on } });
          renderShare();
        } catch (err) { toast(err.message, "err", 4000); }
      };
    });
    body.querySelectorAll("[data-bd-del]").forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmDialog({ title: "删除看板？", text: "链接立即失效，且不会保留访问记录。", okText: "删除", danger: true }))) return;
        try {
          await api(`/api/boards/${encodeURIComponent(btn.dataset.bdDel)}`, { method: "DELETE" });
          toast("已删除", "ok");
          renderShare();
        } catch (err) { toast(err.message, "err", 4000); }
      };
    });

    body.querySelector("#akAdd").onclick = async (e) => {
      const name = txt("#akName");
      if (!name) return toast("给密钥起个名字", "err");
      e.currentTarget.disabled = true;
      try {
        const r = await api("/api/apikeys", { method: "POST", body: { name, scopes: [body.querySelector("#akScope").value] } });
        const m = modal({
          title: "密钥已生成",
          html: `<p class="field-help">只显示这一次。丢了就吊销重发。</p>
            <div class="chips mt-3"><input class="grow" readonly value="${esc(r.token)}"><button class="btn ghost" id="akCopy">${icon("check")}复制</button></div>`,
          footer: `<button class="btn" id="akClose">关闭</button>`,
        });
        m.foot.querySelector("#akClose").onclick = m.close;
        m.body.querySelector("#akCopy").onclick = async () => { await copyText(r.token); toast("密钥已复制", "ok", 1600); };
        renderShare();
      } catch (err) {
        toast(err.message, "err", 4000);
        e.currentTarget.disabled = false;
      }
    };
    body.querySelectorAll("[data-key-del]").forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmDialog({ title: "吊销密钥？", text: "使用它的脚本会立刻收到 401。", okText: "吊销", danger: true }))) return;
        try {
          await api(`/api/apikeys/${encodeURIComponent(btn.dataset.keyDel)}`, { method: "DELETE" });
          toast("已吊销", "ok");
          renderShare();
        } catch (err) { toast(err.message, "err", 4000); }
      };
    });
  }

  // ---------- 人脸识别 ----------

// queueText answers "is anything still happening?" without opening the logs.
// The queue can be busy while counters are frozen (retry backoff), and it can be
// stuck for a reason that is nobody's fault (a mount that is not mounted yet).
// Those two states used to look identical: both were "0 stored".
function queueText(st) {
  const q = st && st.queue;
  const w = st && st.worker;
  if (!q && !w) return "队列：没有数据（旧版本或未启用识别）。";
  const bits = [];
  if (w) {
    if (w.paused) bits.push("后台已暂停");
    else if (!w.loop) bits.push("后台未启动");
    else if (w.running) bits.push("后台在跑");
    else bits.push("后台空闲");
    if (w.last_run_ms) bits.push(`上次动作 ${fmtAgo(w.last_run_ms)}`);
    if (w.last_tasks) bits.push(`那批 ${w.last_tasks} 个`);
    if (w.deferred) bits.push(`给实时画面让路 ${w.deferred} 次`);
  }
  if (q) {
    bits.push(`待处理 ${q.pending || 0}`);
    if (q.due) bits.push(`其中到期 ${q.due}`);
    if (q.blocked) bits.push(`环境阻塞 ${q.blocked}`);
    if (q.failed) bits.push(`已放弃 ${q.failed}`);
    if (q.done) bits.push(`已完成 ${q.done}`);
    const reasons = Object.entries(q.reasons || {}).sort((a, b) => b[1] - a[1]).slice(0, 3)
      .map(([k, n]) => `${reasonLabel(k)} ${n}`).join(" / ");
    if (reasons) bits.push(`原因：${reasons}`);
  }
  if (w && w.last_error) bits.push(`最近错误：${w.last_error}`);
  return `队列：${bits.join(" · ")}`;
}

// modelText says which file made the vectors that are being compared.
//
// The name "sface-128" only says 128 dimensions: two different files under the
// same name produce unrelated spaces, and comparing across them is silently
// wrong. Legacy means vectors exist that predate any fingerprint — they still
// match, but the system does not claim to know where they came from until
// somebody confirms the file.
function modelText(st) {
  if (!st || !st.model) return "";
  const bits = [`模型 ${st.model}`];
  if (st.model_fp_short) bits.push(`指纹 ${st.model_fp_short}`);
  const state = ({
    ok: "身份已确认",
    legacy: "旧特征待确认",
    changed: "模型文件换过，旧特征已隔离",
    unknown: "身份未知",
  })[st.model_fp_state] || "身份未知";
  bits.push(state);
  // KJ-AI-R26-001: 「已隔离」 was wrong while the model is in the legacy state —
  // store.KnownFaces keeps matching those vectors there. Say what the matcher
  // does, and only call vectors isolated once a different file owns them.
  if (st.faces_usable != null && st.faces) bits.push(`${st.faces_usable}/${st.faces} 张参与匹配`);
  if (st.faces_legacy) bits.push(`${st.faces_legacy} 张旧特征未确认来源`);
  if (st.faces_quarantined && st.model_fp_state !== "legacy") bits.push(`${st.faces_quarantined} 张已隔离`);
  if (st.model_fp_state === "legacy") bits.push("确认前不会重算，也不会删除");
  return bits.join(" · ");
}

function reasonLabel(k) {
  return ({
    mount_missing: "存储没挂上",
    segment_pending: "分段还没写完",
    permission: "权限不对",
    io_timeout: "读取超时",
    corrupt: "文件损坏",
    retention_deleted: "录像已被清理",
    cancelled: "被取消",
    interrupted: "被中断",
    no_frame: "取不到帧",
    event_deleted: "事件已删除",
    store_failed: "入库失败",
    unknown: "未分类",
  })[k] || k;
}

// counterText explains where faces are being lost: the detector looked at N
// person events, pulled M native frames, found K faces, stored S, and dropped
// the rest for a named reason. Without it "no faces" is indistinguishable from
// "the frame never had the pixels".
function counterText(st) {
  const c = (st && st.counters) || {};
  const model = st && st.model ? `${(st.detector || "").toUpperCase()} + ${st.model} ${st.dim || ""} 维 · ` : "";
  if (!c.events) return `${model}还没有跑过识别。`;
  const rej = Object.keys(c).filter((k) => k.startsWith("rejected:"))
    .map((k) => `${k.slice("rejected:".length)} ${c[k]}`).join(" / ");
  return `${model}已看 ${c.events} 个有人事件 · 原生帧 ${c.native_ok || 0} 张 · 检出 ${c.detections || 0} 张脸 · 存下 ${c.candidates || 0} 张${rej ? ` · 丢掉：${rej}` : ""}`;
}

// Read-only face library consistency survey (KJ-R39-004): counts only. A
// suspicious row is reported for the owner to review; nothing is changed.
function consistencyText(fc) {
  if (!fc) return "历史资料一致性：暂无结果";
  if (!fc.checked) return `历史资料一致性：${fc.note || "暂无可检查的人脸"}`;
  const extra = [];
  if (fc.suspect) extra.push(`不一致 ${fc.suspect}`);
  if (fc.missing) extra.push(`图片缺失/不可读 ${fc.missing}`);
  if (fc.unsupported) extra.push(`无法重算 ${fc.unsupported}`);
  if (fc.unknown_model) extra.push(`来源/模型未确认 ${fc.unknown_model}`);
  if (fc.other_model) extra.push(`其他模型 ${fc.other_model}`);
  const tail = extra.length ? `（${extra.join("，")}）` : "";
  return `历史资料一致性：已检查 ${fc.checked} 条，一致 ${fc.consistent} 条，需复核 ${fc.needs_review} 条${tail}${fc.needs_review ? " · 仅报告，不自动修改" : ""}`;
}

// Enrolling one crop at a time is why the library stays thin: five samples in
// one dialog is the difference between "it knows dad" and "it knows one photo
// of dad". The server ranks the queue, the yes still comes from here.
function suggestModal(personID, personName, onDone) {
  const m = modal({
    title: `从候选里挑${personName ? ` · ${esc(personName)}` : ""}`,
    html: `<p class="field-help">这些是最近没认出来的候选里，最像这个人的几张（按相似度排序）。挑几张一起录进来，样本多了才认得稳。</p>
      <div class="face-pick mt-2" id="sgGrid"><div class="msg">加载中…</div></div>`,
    footer: `<button class="btn" data-close>取消</button><button class="btn primary" id="sgGo" disabled>录入选中的 0 张</button>`,
  });
  const grid = m.body.querySelector("#sgGrid");
  const go = m.foot.querySelector("#sgGo");
  const urls = [];
  const chosen = new Set();
  const sync = () => {
    go.disabled = chosen.size === 0;
    go.textContent = `录入选中的 ${chosen.size} 张`;
  };
  (async () => {
    let list = [];
    try {
      list = (await api(`/api/persons/${personID}/faces/suggest?limit=12`)).suggestions || [];
    } catch (err) {
      grid.innerHTML = `<div class="empty">${icon("alert")}<b>取不到建议</b>${esc(err.message)}</div>`;
      return;
    }
    if (!list.length) {
      grid.innerHTML = `<div class="empty">${icon("user")}<b>没有像这个人的候选</b>先给这个人录一张，之后再有类似的就会出现在这里。</div>`;
      return;
    }
    grid.innerHTML = list.map((c) => `<button type="button" class="face-item" data-cid="${c.candidate_id}"
      title="相似度 ${c.score} · 质量 ${c.quality}${c.seen > 1 ? ` · 见过 ${c.seen} 次` : ""}">
      <img data-cid="${c.candidate_id}" alt="候选">
      <span>${c.score.toFixed(2)}${c.seen > 1 ? ` · ${c.seen}次` : ""}</span><i class="face-no" data-no="${c.candidate_id}" title="不是这个人">✕</i></button>`).join("");
    await Promise.all(list.map(async (c) => {
      try {
        const res = await fetch(`/api/faces/candidates/${c.candidate_id}/thumb`, { headers: { Authorization: `Bearer ${token()}` } });
        if (!res.ok) return;
        const url = URL.createObjectURL(await res.blob());
        urls.push(url);
        const img = grid.querySelector(`img[data-cid="${c.candidate_id}"]`);
        if (img) img.src = url;
      } catch { /* 单张失败不影响整批 */ }
    }));
  })();
  grid.onclick = async (e) => {
    const no = e.target.closest(".face-no");
    if (no) {
      const id = Number(no.dataset.no) || 0;
      if (!id) return;
      no.classList.add("busy");
      try {
        await api("/api/faces/labels", { method: "POST", body: { candidate_id: id, person_id: 0 } });
        const row = no.closest(".face-item");
        if (row) row.remove();
        chosen.delete(id);
        sync();
      } catch (err) {
        no.classList.remove("busy");
        toast(err.message, "err", 4000);
      }
      return;
    }
    const item = e.target.closest(".face-item");
    if (!item) return;
    const id = Number(item.dataset.cid) || 0;
    if (!id) return;
    if (chosen.has(id)) chosen.delete(id); else chosen.add(id);
    item.classList.toggle("on", chosen.has(id));
    sync();
  };
  go.onclick = async () => {
    go.disabled = true;
    try {
      const j = await api(`/api/persons/${personID}/faces/batch`, { method: "POST", body: { candidate_ids: [...chosen] } });
      urls.forEach((u) => URL.revokeObjectURL(u));
      m.close();
      if (j.added > 0) toast(`录入了 ${j.added} 张`, "ok");
      if (j.problems && j.problems.length) toast(`${j.problems.length} 张没录上：${j.problems[0]}`, "warn", 5000);
      onDone && onDone();
    } catch (err) {
      toast(err.message, "err", 4500);
      sync();
    }
  };
}

async function renderFace() {
    body.innerHTML = `<div class="spin-row">加载中…</div>`;
    let st = null, people = [];
    try {
      const [s, p] = await Promise.all([
        api("/api/faces/status").catch(() => null),
        api("/api/persons"),
      ]);
      st = s;
      people = p.persons || [];
    } catch (e) {
      body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      return;
    }

    const ready = st && st.ready;
    const badge = !st ? `<span class="badge">未知</span>`
      : ready ? `<span class="badge ok dot">运行中</span>`
        : `<span class="badge warn dot">未运行</span>`;

    const rows = people.map((p) => `<tr>
      <td>${esc(p.name)}${p.note ? `<div class="ev-sub">${esc(p.note)}</div>` : ""}</td>
      <td class="num">${p.face_count}</td>
      <td class="num">${fmtDate(p.created_at)}</td>
      <td><div class="chips">
        <button class="btn sm ghost" data-face-add="${p.id}">${icon("plus")}录入人脸</button>
        <button class="btn sm ghost" data-face-list="${p.id}">查看</button>
        <button class="btn sm ghost danger" data-person-del="${p.id}">删除</button>
      </div></td></tr>`).join("")
      || `<tr><td colspan="4"><div class="empty">${icon("user")}<b>还没有人物</b>先建一个人，再从照片或历史事件里录入人脸。</div></td></tr>`;

    const personChips = people.map((p) =>
      `<button type="button" class="chip-btn ${(cfg.notify_persons || []).includes(p.name) ? "on" : ""}" data-np="${esc(p.name)}">${esc(p.name)}</button>`).join("")
      || `<span class="field-help">还没有人物。</span>`;

    body.innerHTML = `
      <div class="card">
        <div class="card-head"><h3>人脸识别</h3><span class="sub right">${badge}${st && st.error ? ` ${esc(st.error)}` : ""}</span></div>
        <div class="card-body">
          <div class="form-grid">
            <label class="field inline c6"><div><span>启用识别</span><p class="field-help">${st && st.detector ? `${(st.detector || "").toUpperCase()} 找人脸、${st.model || ""} 提特征` : "YuNet 找人脸、SFace 提特征"}，全部在本机完成，不上传云端</p></div>
              <span class="sw"><input id="fOn" type="checkbox" ${cfg.face_enabled ? "checked" : ""}></span></label>
            <label class="field inline c6"><div><span>保留陌生人</span><p class="field-help">未匹配的人脸只记一条「陌生人」，便于回看</p></div>
              <span class="sw"><input id="fKeep" type="checkbox" ${cfg.face_keep_unknown ? "checked" : ""}></span></label>
            <label class="field c3"><span>检测阈值</span><input id="fScore" type="number" step="0.01" min="0.3" max="0.99" value="${cfg.face_min_score}"><p class="field-help">低于此分不算人脸</p></label>
            <label class="field c3"><span>匹配阈值</span><input id="fThr" type="number" step="0.01" min="0.1" max="0.99" value="${cfg.face_match_threshold}"><p class="field-help">余弦相似度，0.42 起</p></label>
            <label class="field c3"><span>领先幅度</span><input id="fMargin" type="number" step="0.01" min="0" max="0.5" value="${cfg.face_match_margin}"><p class="field-help">两个相似的人宁可判未知</p></label>
            <label class="field c3"><span>最小人脸（像素）</span><input id="fPx" type="number" step="1" min="16" max="512" value="${cfg.face_min_face_px}"></label>
            <label class="field c3"><span>识别间隔（秒）</span><input id="fCool" type="number" step="1" min="0" max="3600" value="${cfg.face_cooldown_sec}"><p class="field-help">同一镜头两次识别的最小间隔</p></label>
            <div class="field c9"><span>按人通知</span>
              <div class="chips" id="fPeople">${personChips}</div>
              <p class="field-help">选中的名字才会在识别后单独发一封邮件；不选则沿用普通事件通知。</p></div>
          </div>
          <div class="chips mt-3"><button class="btn primary" id="fSave">${icon("check")}保存识别设置</button>
            <span class="field-help">当前阈值 ${st ? st.match_threshold : "—"} / 幅度 ${st ? st.match_margin : "—"} · ${st ? st.persons : 0} 人 ${st ? st.faces : 0} 张人脸</span></div>
          <div class="chips mt-2">
            <button class="btn sm" id="fScanNative">${icon("refresh")}从录像回扫</button>
            <button class="btn sm" id="fRetryScan" title="把上次放弃的事件重新排队：修好挂载点或补回录像之后用">${icon("refresh")}重试失败项</button>
            <button class="btn sm" id="fScanPause" title="暂停后台回扫，把算力让给实时预览；再点一次继续">${st && st.worker && st.worker.paused ? `${icon("play")}继续回扫` : `${icon("pause")}暂停回扫`}</button>
            <button class="btn sm" id="fCalib" title="按现有的人物库给每张候选打分，告诉你阈值偏高还是偏低">看看分数</button>
            ${st && st.faces_stale ? `<button class="btn sm" id="fRebuild">${icon("refresh")}重算 ${st.faces_stale} 张旧人脸</button>` : ""}
            ${st && st.model_action === "confirm_identity" ? `<button class="btn sm" id="fAdoptModel" title="确认 models 目录里现在的这个模型文件，就是当初生成这些旧特征的那一个">${icon("check")}确认模型身份</button>` : ""}
            <span class="field-help" id="fCounters">${counterText(st)}</span>
          </div>
          <p class="field-help mt-2" id="fModel">${modelText(st)}</p>
          <p class="field-help mt-2" id="fQueue">${queueText(st)}</p>
          <p class="field-help mt-2" id="fConsist">历史资料一致性：检查中…</p>
        </div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>人物库</h3><span class="sub right">一个人可以录入多张，匹配时取最高分</span></div>
        <div class="card-body">
          <div class="chips">
            <label class="field c4"><span>姓名</span><input id="pName" placeholder="张三"></label>
            <label class="field c5"><span>备注</span><input id="pNote" placeholder="家人 / 快递员"></label>
            <button class="btn primary self-end" id="pAdd">${icon("plus")}新建人物</button>
          </div>
        </div>
      </div>

      <div class="card flush mt-3">
        <div class="table-wrap"><table>
          <thead><tr><th>人物</th><th>人脸数</th><th>创建</th><th>操作</th></tr></thead>
          <tbody>${rows}</tbody>
        </table></div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>试一张照片</h3><span class="sub right">不写入人物库，只看会认出谁</span></div>
        <div class="card-body">
          <div class="chips">
            <input id="ftFile" type="file" accept="image/*">
            <button class="btn" id="ftGo">${icon("search")}开始识别</button>
          </div>
          <div class="chips mt-2">
            <select id="ftLens">${lenses().map(({ cam, lens }) => `<option value="${esc(lens.id)}">${esc(cam.name)} · ${esc(lensName(lens.id))}</option>`).join("")}</select>
            <button class="btn" id="ftLive">${icon("video")}用当前画面试一次</button>
          </div>
          <p class="field-help mt-2">「用当前画面试一次」会抓这个镜头此刻的一帧来跑识别，站着别动、脸对着镜头最容易出结果。它不写入人物库，只告诉你现在能不能认出人。</p>
          <div id="ftOut" class="mt-3"></div>
        </div>
      </div>`;

    const upload = async (url, file) => {
      const fd = new FormData();
      fd.append("file", file);
      const res = await fetch(url, {
        method: "POST",
        headers: { Authorization: `Bearer ${token()}` },
        body: fd,
      });
      const j = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(j.message || `HTTP ${res.status}`);
      return j;
    };

    api("/api/faces/consistency").then((fc) => {
      const el = body.querySelector("#fConsist");
      if (el) el.textContent = consistencyText(fc);
    }).catch(() => {
      const el = body.querySelector("#fConsist");
      if (el) el.textContent = "历史资料一致性：检查失败（不影响已有资料）";
    });

    saveBtn("#fSave", async (e) => {
      e.currentTarget.disabled = true;
      await save({
        face_enabled: chk("#fOn"),
        face_keep_unknown: chk("#fKeep"),
        face_min_score: num("#fScore"),
        face_match_threshold: num("#fThr"),
        face_match_margin: num("#fMargin"),
        face_min_face_px: num("#fPx"),
        face_cooldown_sec: num("#fCool"),
        notify_persons: [...body.querySelectorAll("#fPeople .chip-btn.on")].map((b) => b.dataset.np),
      }, "人脸设置已保存");
      e.currentTarget.disabled = false;
    });

    body.querySelector("#fPeople").onclick = (e) => {
      const b = e.target.closest("button[data-np]");
      if (b) b.classList.toggle("on");
    };

    // The recordings hold the stream the camera sent; the event thumbnail does
    // not. A person 59 px tall in the decoded frame gives an 8 px face, so the
    // backfill reads the segment instead. One ffmpeg seek per event, hence the
    // 24 h / 40 event cap and the long timeout.
    const rebuildBtn = body.querySelector("#fRebuild");
    if (rebuildBtn) rebuildBtn.onclick = async (e) => {
      e.target.disabled = true;
      try {
        const r = await api("/api/faces/rebuild", { method: "POST", body: {}, timeout: 300000 });
        toast(r.message || "重算完成");
        renderFace();
      } catch (err) {
        toast(err.message, "err");
        e.target.disabled = false;
      }
    };

    // Confirming the model identity is the one explicit decision that turns
    // legacy vectors into verified ones. Nothing happens automatically: the
    // whole point is that nobody can prove which file made them.
    const adoptBtn = body.querySelector("#fAdoptModel");
    if (adoptBtn) adoptBtn.onclick = async (e) => {
      e.currentTarget.disabled = true;
      try {
        const j = await api("/api/faces/model/adopt", { method: "POST", body: {}, timeout: 60000 });
        toast(`已确认 ${j.adopted || 0} 张旧人脸属于当前模型`);
        renderFace();
      } catch (err) {
        toast(err.message, "err");
        e.currentTarget.disabled = false;
      }
    };

    body.querySelector("#fCalib").onclick = async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      try {
        const j = await api("/api/faces/calibrate", { timeout: 60000 });
        const c = j.calibration || {};
        toast(c.hint || "没有可标定的数据", "ok", 7000);
      } catch (err) {
        toast(err.message, "err", 4500);
      }
      btn.disabled = false;
    };

    // One line an operator can act on. The pass has three different kinds of
    // "nothing happened": the queue was already done, the events were looked at
    // and had no face, or the media could not be read. Saying "看了 0 个事件"
    // for all three is how a broken mount looked like a healthy library.
    const scanSummary = (r) => {
      const parts = [`本次看了 ${r.scanned || 0} 个事件`];
      if (r.stored) parts.push(`新存 ${r.stored} 张`);
      if (r.merged) parts.push(`合并 ${r.merged} 张`);
      if (r.rejected) parts.push(`挡下 ${r.rejected} 张`);
      if (r.failed) parts.push(`${r.failed} 个待重试`);
      if (r.blocked) parts.push(`${r.blocked} 个等存储恢复`);
      if (r.permanent) parts.push(`${r.permanent} 个录像已不可读`);
      if (r.cancelled) parts.push(`${r.cancelled} 个被中断`);
      if (r.pending) parts.push(`队列还剩 ${r.pending} 个`);
      return parts.join("，");
    };

    const retryBtn = body.querySelector("#fRetryScan");
    if (retryBtn) retryBtn.onclick = async (e) => {
      const btn = e.currentTarget;
      const label = btn.innerHTML;
      btn.disabled = true;
      btn.innerHTML = `${icon("refresh")}重试中…`;
      try {
        const j = await api("/api/faces/scan", { method: "POST", body: { hours: 24, limit: 40, retry_failed: true }, timeout: 300000 });
        const r = j.result || {};
        toast(`重新排队 ${j.requeued || 0} 个，${scanSummary(r)}`, j.requeued ? "ok" : "warn", 6000);
        if (j.message) toast(j.message, "warn", 6000);
        renderFace();
      } catch (err) {
        toast(err.message || "重试失败", "err");
      } finally {
        btn.disabled = false;
        btn.innerHTML = label;
      }
    };

    const pauseBtn = body.querySelector("#fScanPause");
    if (pauseBtn) pauseBtn.onclick = async (e) => {
      const btn = e.currentTarget;
      const wasPaused = !!(st && st.worker && st.worker.paused);
      btn.disabled = true;
      try {
        await api(`/api/faces/scan/${wasPaused ? "resume" : "pause"}`, { method: "POST" });
        toast(wasPaused ? "回扫已继续" : "回扫已暂停，实时预览优先", "ok", 3000);
        renderFace();
      } catch (err) {
        toast(err.message || "操作失败", "err");
        btn.disabled = false;
      }
    };

    body.querySelector("#fScanNative").onclick = async (e) => {
      const btn = e.currentTarget;
      const label = btn.innerHTML;
      btn.disabled = true;
      btn.innerHTML = `${icon("refresh")}回扫中…`;
      try {
        const j = await api("/api/faces/scan", { method: "POST", body: { hours: 24, limit: 40 }, timeout: 300000 });
        const r = j.result || {};
        toast(scanSummary(r), r.stored || r.merged ? "ok" : "warn", 6000);
        if (j.message) toast(j.message, "warn", 6000);
        renderFace();
      } catch (err) {
        toast(err.message || "回扫失败", "err");
      } finally {
        btn.disabled = false;
        btn.innerHTML = label;
      }
    };

    body.querySelector("#pAdd").onclick = async (e) => {
      const name = txt("#pName");
      if (!name) return toast("先填姓名", "err");
      e.currentTarget.disabled = true;
      try {
        await api("/api/persons", { method: "POST", body: { name, note: txt("#pNote") } });
        toast("已创建", "ok");
        renderFace();
      } catch (err) {
        toast(err.message, "err", 4000);
        e.currentTarget.disabled = false;
      }
    };

    body.querySelectorAll("[data-person-del]").forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmDialog({ title: "删除人物？", text: "这个人的人脸特征和事件关联都会一起删除。", okText: "删除" }))) return;
        try {
          await api(`/api/persons/${btn.dataset.personDel}`, { method: "DELETE" });
          toast("已删除", "ok");
          renderFace();
        } catch (err) { toast(err.message, "err", 4000); }
      };
    });

    body.querySelectorAll("[data-face-add]").forEach((btn) => {
      btn.onclick = () => {
        const id = btn.dataset.faceAdd;
        const person = people.find((p) => String(p.id) === String(id));
        const m = modal({
          title: `录入人脸${person ? ` · ${esc(person.name)}` : ""}`,
          html: `<p class="field-help">下面是最近事件里检测到的人脸，点一张选中就能录入——不用自己找照片。</p>
            <div class="chips mt-2" id="fpScope">
              <button type="button" class="chip-btn on" data-scope="unknown">还没命名</button>
              <button type="button" class="chip-btn" data-scope="all">全部（含已识别）</button>
              <button type="button" class="btn sm ghost" id="fpScan">${icon("refresh")}扫描最近事件</button>
              <select class="sel-sm" id="fpSort" title="列表顺序">
                <option value="recent">最近</option>
                <option value="quality">最清晰</option>
                <option value="score">检测分最高</option>
              </select>
              <span class="field-help" id="fpInfo"></span>
            </div>
            <div class="face-pick mt-2" id="fpGrid"><div class="msg">加载中…</div></div>
            <details class="mt-3">
              <summary class="field-help">列表里没有？上传一张照片</summary>
              <div class="chips mt-2"><input id="fpFile" type="file" accept="image/*">
                <button class="btn sm" id="fpUp">上传并录入</button></div>
            </details>`,
          footer: `<button class="btn" data-close>取消</button><button class="btn primary" id="fpGo" disabled>录入所选</button>`,
          onClose: () => { closed = true; if (abort) abort.abort(); release(); },
        });
        const grid = m.body.querySelector("#fpGrid");
        const info = m.body.querySelector("#fpInfo");
        const sortSel = m.body.querySelector("#fpSort");
        const curSort = () => (sortSel ? sortSel.value : "recent");
        const go = m.foot.querySelector("#fpGo");
        const urls = [];
        let picked = 0;
        let closed = false;
        let gen = 0;
        let abort = null;
        let submitting = false;
        let listIds = new Set();
        const release = () => { urls.forEach((u) => URL.revokeObjectURL(u)); urls.length = 0; };

        const load = async (scope, sort) => {
          const my = ++gen;
          if (abort) abort.abort();
          abort = new AbortController();
          release();
          picked = 0;
          listIds = new Set();
          go.disabled = true;
          grid.innerHTML = `<div class="msg">加载中…</div>`;
          info.textContent = "";
          let list = [];
          try {
            list = (await api(`/api/faces/candidates?limit=24&scope=${scope}&sort=${sort || "recent"}`, { signal: abort.signal })).candidates || [];
          } catch (err) {
            if (closed || my !== gen) return;
            grid.innerHTML = `<div class="empty">${icon("alert")}<b>读取失败</b>${esc(err.message)}</div>`;
            return;
          }
          if (closed || my !== gen) return;
          if (!list.length) {
            grid.innerHTML = `<div class="empty">${icon("user")}<b>还没有可挑选的人脸</b>只收正对镜头、看得清的脸（检测分 ≥ 0.62、脸宽 ≥ 24 像素、脸必须落在人身上、不能太暗、清晰度和朝向要过质量门限）。电视里的人、墙上挂钟这类固定画面会被丢掉。让人站到镜头前正对镜头，再点「扫描最近事件」；也可以先在下面「用当前画面试一次」看看现在能不能认出来。</div>`;
            return;
          }
          listIds = new Set(list.map((c) => c.id));
          grid.innerHTML = list.map((c) => {
            const state = c.state === "suspect" ? " · 拿不准" : (c.name ? ` · ${esc(c.name)}` : "");
            const q = c.quality ? ` · 质量 ${c.quality}` : "";
            const times = c.seen > 1 ? ` · 出现 ${c.seen} 次` : "";
            return `<button type="button" class="face-item${c.state === "suspect" ? " suspect" : ""}" data-cid="${c.id}" title="${fmtDate(c.created_at)} · 分数 ${c.score}${q}${times}">
            <img data-cid="${c.id}" alt="人脸">
            <span>${fmtDate(c.created_at).slice(5)}${state}${c.seen > 1 ? ` ×${c.seen}` : ""}</span></button>`;
          }).join("");
          await Promise.all(list.map(async (c) => {
            try {
              const res = await fetch(c.thumb, { headers: { Authorization: `Bearer ${token()}` }, signal: abort.signal });
              if (!res.ok) return;
              const url = URL.createObjectURL(await res.blob());
              if (closed || my !== gen) { URL.revokeObjectURL(url); return; }
              urls.push(url);
              const img = grid.querySelector(`img[data-cid="${c.id}"]`);
              if (img) img.src = url;
            } catch { /* 单张失败不影响其它 */ }
          }));
          if (closed || my !== gen) return;
          if (scope === "unknown") info.textContent = "只显示还没命名的人脸。";
        };

        grid.onclick = (e) => {
          const item = e.target.closest(".face-item");
          if (!item || submitting) return;
          const cid = Number(item.dataset.cid) || 0;
          if (!listIds.has(cid)) return;
          grid.querySelectorAll(".face-item.on").forEach((el) => el.classList.remove("on"));
          item.classList.add("on");
          picked = cid;
          go.disabled = !picked;
        };
        m.body.querySelector("#fpScope").onclick = (e) => {
          const b = e.target.closest("button[data-scope]");
          if (!b) return;
          m.body.querySelectorAll("#fpScope .chip-btn").forEach((el) => el.classList.toggle("on", el === b));
          load(b.dataset.scope, curSort());
        };

        const scan = m.body.querySelector("#fpScan");
        scan.onclick = async () => {
          if (scan.disabled || closed) return;
          const label = scan.innerHTML;
          scan.disabled = true;
          scan.innerHTML = "扫描中…";
          try {
            const j = await api("/api/faces/candidates/scan", { method: "POST", body: {} });
            if (closed) return;
            if (j.stored > 0) toast(`找到 ${j.stored} 张人脸`, "ok");
            else toast(j.message || "最近的事件里没有可用的人脸", "warn", 4500);
            const cur = m.body.querySelector("#fpScope .chip-btn.on");
            await load(cur ? cur.dataset.scope : "unknown", curSort());
          } catch (err) {
            if (!closed) toast(err.message, "err", 4500);
          }
          if (!closed) { scan.disabled = false; scan.innerHTML = label; }
        };

        const finish = (msg) => {
          if (closed) return;
          closed = true;
          if (abort) abort.abort();
          toast(msg, "ok");
          release();
          m.close();
          renderFace();
        };

        go.onclick = async () => {
          if (!picked || submitting || closed || !listIds.has(picked)) return;
          submitting = true;
          go.disabled = true;
          try {
            await api(`/api/persons/${id}/faces`, { method: "POST", body: { candidate_id: picked } });
            finish("已录入这张人脸");
          } catch (err) {
            if (!closed) {
              toast(err.message, "err", 4500);
              submitting = false;
              go.disabled = !picked;
            }
          }
        };

        m.body.querySelector("#fpUp").onclick = async (e) => {
          const file = m.body.querySelector("#fpFile").files[0];
          if (!file) return toast("先选一张照片", "err");
          if (submitting || closed) return;
          const btn = e.currentTarget;
          submitting = true;
          btn.disabled = true;
          try {
            await upload(`/api/persons/${id}/faces`, file);
            finish("已从照片录入");
          } catch (err) {
            if (!closed) {
              toast(err.message, "err", 4500);
              submitting = false;
              btn.disabled = false;
            }
          }
        };

        if (sortSel) sortSel.onchange = () => {
          const on = m.body.querySelector("#fpScope .chip-btn.on");
          load(on ? on.dataset.scope : "unknown", curSort());
        };
        load("unknown", curSort());
      };
    });

    body.querySelectorAll("[data-face-list]").forEach((btn) => {
      btn.onclick = async () => {
        const id = btn.dataset.faceList;
        let faces = [];
        try {
          faces = (await api(`/api/persons/${id}/faces`)).faces || [];
        } catch (err) { return toast(err.message, "err"); }
        const list = faces.map((f) => `<tr>
          <td class="num">#${f.id}</td>
          <td>${esc(f.source || "—")}</td>
          <td class="num">${fmtDate(f.created_at)}</td>
          <td><button class="btn sm ghost danger" data-face-del="${f.id}" data-pid="${id}">删除</button></td></tr>`).join("")
          || `<tr><td colspan="4"><div class="empty">${icon("user")}<b>还没有录入人脸</b>至少录一张才能认出这个人。</div></td></tr>`;
        const m = modal({
          title: "已录入的人脸",
          html: `<div class="table-wrap"><table><thead><tr><th>编号</th><th>来源</th><th>时间</th><th></th></tr></thead><tbody>${list}</tbody></table></div>`,
          footer: `<button class="btn primary" id="flSuggest">从候选里挑</button><button class="btn" data-close>关闭</button>`,
        });
        const sg = m.foot.querySelector("#flSuggest");
        if (sg) sg.onclick = () => {
          const person = people.find((p) => String(p.id) === String(id));
          suggestModal(id, person ? person.name : "", () => {
            m.close();
            renderFace();
          });
        };

        m.body.querySelectorAll("[data-face-del]").forEach((b) => {
          b.onclick = async () => {
            try {
              await api(`/api/persons/${b.dataset.pid}/faces/${b.dataset.faceDel}`, { method: "DELETE" });
              m.close();
              renderFace();
              toast("已删除", "ok");
            } catch (err) { toast(err.message, "err", 4000); }
          };
        });
      };
    });

    const rejectText = { low_score: "分数不够", too_small: "脸太小", no_person: "不在人身上", too_dark: "太暗" };
    const drawFaces = (out, faces, hint) => {
      if (!faces.length) {
        out.innerHTML = `<div class="empty">${icon("alert")}<b>没有检测到人脸</b>${esc(hint)}</div>`;
        return;
      }
      const kept = faces.filter((f) => !f.rejected).length;
      out.innerHTML = `<div class="table-wrap"><table><thead><tr><th>结果</th><th>检测分</th><th>匹配分</th><th>人脸尺寸</th><th>会进候选</th></tr></thead><tbody>${
        faces.map((f) => `<tr><td>${f.matched ? `<span class="badge ok">${esc(f.name)}</span>` : `<span class="badge">陌生人</span>`}</td>
          <td class="num">${f.score}</td><td class="num">${f.matched ? f.match : "—"}</td>
          <td class="num">${Math.round(f.box.w)}×${Math.round(f.box.h)}</td>
          <td>${f.rejected ? `<span class="badge warn">不会 · ${esc(rejectText[f.rejected] || f.rejected)}</span>` : `<span class="badge ok">会</span>`}</td></tr>`).join("")}</tbody></table></div>
        <p class="field-help mt-2">${kept ? `其中 ${kept} 张会被收进候选池。` : "这张画面里的脸都不会被收进候选池——真人正对镜头、光线够亮、人框够大时才会。"}</p>`;
    };

    body.querySelector("#ftGo").onclick = async (e) => {
      const btn = e.currentTarget;
      const file = body.querySelector("#ftFile").files[0];
      if (!file) return toast("先选一张照片", "err");
      btn.disabled = true;
      const out = body.querySelector("#ftOut");
      out.innerHTML = `<div class="spin-row">识别中…</div>`;
      try {
        const r = await upload("/api/faces/test", file);
        drawFaces(out, r.faces || [], "换一张更正面、光线更好的照片试试。");
      } catch (err) {
        out.innerHTML = `<div class="msg err">${esc(err.message)}</div>`;
      }
      btn.disabled = false;
    };

    body.querySelector("#ftLive").onclick = async (e) => {
      const btn = e.currentTarget;
      const lens = body.querySelector("#ftLens").value;
      const out = body.querySelector("#ftOut");
      btn.disabled = true;
      out.innerHTML = `<div class="spin-row">抓取画面并识别…</div>`;
      try {
        const res = await fetch(mediaURL(`/api/preview?lens=${encodeURIComponent(lens)}&ts=${Date.now()}`), {
          headers: { Authorization: `Bearer ${token()}` },
        });
        if (!res.ok) throw new Error(`取不到画面（HTTP ${res.status}）：这个镜头现在没有解码，先确认它的「检测」是开着的`);
        const blob = await res.blob();
        const file = new File([blob], "live.jpg", { type: blob.type || "image/jpeg" });
        const r = await upload("/api/faces/test", file);
        drawFaces(out, r.faces || [], "站到镜头前、正面对着镜头、别背光，再点一次。");
      } catch (err) {
        out.innerHTML = `<div class="msg err">${esc(err.message)}</div>`;
      }
      btn.disabled = false;
    };
  }

  function renderMaint() {
    body.innerHTML = `
      <div class="card" id="alerts">
        <div class="card-head"><h3>运行告警</h3><span class="sub right">离线、磁盘、录像中断</span></div>
        <div class="card-body">
          <p class="field-help">后台每 30 秒评估一次：相机掉线超过 1 分钟、录像盘可用低于 5%，以及某路画面超过 45 秒没有写进录像——最后这条不看索引，所以索引落后一个分段也能发现，实测 45–75 秒内报警。同一条问题只占一行（次数累加），恢复后自动关闭；打开 ntfy 或 Telegram 后会同步推到手机。</p>
          <div class="chips mt-3">
            <button class="btn" id="alRefresh">${icon("refresh")}刷新</button>
            <label class="toolbar-field"><span>范围</span>
              <select id="alScope" class="select-sm">
                <option value="1">只看未恢复</option>
                <option value="0">全部（含已恢复）</option>
              </select>
            </label>
            <span class="sub" id="alSummary">正在读取…</span>
          </div>
          <div id="alBody"></div>
        </div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>备份</h3><span class="sub right">数据库快照 + 配置文件</span></div>
        <div class="card-body">
          <p class="field-help">导出为 tar.gz：<code>manifest.json</code> + <code>config.yaml</code> + <code>kanjia.db</code>（用 SQLite <code>VACUUM INTO</code> 生成一致快照，不中断录像）。建议每次改完设置或升级前下载一份。</p>
          <div class="chips mt-3"><button class="btn primary" id="bkExport">${icon("download")}下载备份</button></div>
        </div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>恢复</h3><span class="sub right">先校验，再替换</span></div>
        <div class="card-body">
          <p class="field-help">上传备份包后会先校验 manifest、数据库和配置；通过则暂存并重启服务替换，旧文件自动保存到 <code>data/backup/pre-restore-&lt;时间&gt;/</code>。</p>
          <div class="chips mt-3">
            <input type="file" id="rsFile" accept=".gz,.tgz,application/gzip" class="input">
            <button class="btn danger" id="rsGo">${icon("refresh")}上传并恢复</button>
          </div>
          <div class="msg" id="rsMsg"></div>
        </div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>录像索引对账</h3><span class="sub right">磁盘上的文件 vs 数据库</span></div>
        <div class="card-body">
          <p class="field-help">录像先落盘再写索引；写索引失败的文件回放看不到、保留策略也删不掉。对账会把这类文件补进索引，并清掉文件已不存在的记录。每小时自动跑一次，这里可以手动触发。</p>
          <div class="kv tight-kv mt-3" id="rcLast"><span>上次对账</span><b>还没有跑过</b></div>
          <div class="chips mt-3">
            <button class="btn" id="rcDry">${icon("search")}检查</button>
            <button class="btn primary" id="rcGo">${icon("refresh")}立即对账</button>
          </div>
          <div class="msg" id="rcMsg"></div>
        </div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>事件短片补齐</h3><span class="sub right">历史事件有录像素材但还没有短片</span></div>
        <div class="card-body">
          <p class="field-help">新事件会自动生成短片；历史事件若当时没有留下任何录像素材（例如智能录像待命时段），无法凭空补出短片，会如实标为「无可用原始素材」。补齐会按事件时间找真实覆盖它的录像段，用 <code>-c copy</code> 补切，不重新编码，不覆盖已有短片。每小时自动补一小批，这里可以先只读检查再手动补齐。</p>
          <div class="chips mt-3">
            <button class="btn" id="clDry">${icon("search")}看看缺多少</button>
            <button class="btn primary" id="clGo" disabled>${icon("download")}确认补齐所选范围</button>
          </div>
          <div class="dim fs-12 mt-2" id="clPlan"></div>
          <div class="msg" id="clMsg"></div>
        </div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>存储巡检</h3><span class="sub right">缺口、覆盖与索引一致性</span></div>
        <div class="card-body">
          <p class="field-help">看最近一段时间每路录像的覆盖：哪里断了、断了多久，磁盘和索引是否对得上。只读巡检，不会删除任何文件；清理仍由保留策略负责。</p>
          <div class="toolbar mt-3">
            <label class="toolbar-field"><span>范围</span>
              <select id="ptDays" class="select-sm">
                <option value="1">最近 24 小时</option>
                <option value="7" selected>最近 7 天</option>
                <option value="14">最近 14 天</option>
                <option value="30">最近 30 天</option>
              </select>
            </label>
            <button class="btn" id="ptGo">${icon("search")}开始巡检</button>
          </div>
          <div class="msg" id="ptMsg"></div>
          <div id="ptBody"></div>
        </div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>运行日志</h3><span class="sub right">进程内最近 2000 行 · 按天落盘保留 7 天</span></div>
        <div class="card-body">
          <p class="field-help">容器重建会清空 <code>docker logs</code>，这份副本不会。默认只看警告及以上；<code>data/logs/kanjia-日期.log</code> 里是全部级别，可以直接下载。</p>
          <div class="toolbar mt-3">
            <label class="toolbar-field"><span>级别</span>
              <select id="lgLevel" class="select-sm">
                <option value="warn" selected>警告及以上</option>
                <option value="error">仅错误</option>
                <option value="info">全部</option>
              </select>
            </label>
            <label class="toolbar-field"><span>搜索</span>
              <input class="input" id="lgQ" placeholder="camera / 400 / upstream">
            </label>
            <button class="btn" id="lgGo">${icon("refresh")}刷新</button>
            <span class="sub" id="lgSum">正在读取…</span>
          </div>
          <div id="lgBody"></div>
        </div>
      </div>

      <div class="card mt-3">
        <div class="card-head"><h3>诊断包</h3><span class="sub right">脱敏后的现场信息</span></div>
        <div class="card-body">
          <p class="field-help">包含版本/运行信息、设置（密码类字段已脱敏）、ffmpeg 与硬件编码探测、目录可写性、RTSP 连通性、最近 200 条审计。分享给维护者前可以先自己解压看一眼。</p>
          <div class="chips mt-3"><button class="btn" id="dgExport">${icon("export")}下载诊断包</button></div>
        </div>
      </div>`;

    const stamp = () => {
      const d = new Date();
      const p = (n) => String(n).padStart(2, "0");
      return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}`;
    };
    body.querySelector("#bkExport").onclick = () => download("/api/backup", `kanjia-backup-${stamp()}.tar.gz`);
    body.querySelector("#dgExport").onclick = () => download("/api/diagnostics", `kanjia-diag-${stamp()}.tar.gz`);

    // The log card reads the ring buffer, so it needs no shell and no restart.
    // A viewer gets 403 here; hiding the card is better than showing an error.
    const lgCard = body.querySelector("#lgBody").closest(".card");
    const lgWhen = (s) => {
      const d = new Date(s);
      const p = (n) => String(n).padStart(2, "0");
      return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
    };
    const loadLogs = async () => {
      const level = body.querySelector("#lgLevel").value;
      const q = body.querySelector("#lgQ").value.trim();
      const sum = body.querySelector("#lgSum");
      sum.textContent = "正在读取…";
      try {
        const r = await api(`/api/logs?level=${level}&limit=200${q ? `&q=${encodeURIComponent(q)}` : ""}`);
        const c = r.counts || {};
        sum.textContent = `${r.count} 条 · 启动以来 信息 ${c.info || 0} / 警告 ${c.warn || 0} / 错误 ${c.error || 0}`;
        if (!r.entries.length) {
          body.querySelector("#lgBody").innerHTML = `<p class="empty">这个级别下没有记录。</p>`;
          return;
        }
        body.querySelector("#lgBody").innerHTML = `<div class="tbl-wrap"><table class="tbl tight">
          <thead><tr><th>时间</th><th>级别</th><th>内容</th></tr></thead><tbody>
          ${r.entries.map((e) => `<tr>
            <td class="mono nowrap">${lgWhen(e.time)}</td>
            <td><span class="badge ${e.level === "ERROR" ? "warn" : e.level === "WARN" ? "" : "ok"}">${e.level}</span></td>
            <td>${esc(e.msg)}${e.fields ? ` <span class="sub mono">${esc(Object.keys(e.fields).sort().map((k) => `${k}=${e.fields[k]}`).join(" "))}</span>` : ""}</td>
          </tr>`).join("")}
          </tbody></table></div>`;
      } catch (err) {
        if (/read_only|403/.test(err.message) && lgCard) {
          lgCard.classList.add("hide");
          return;
        }
        sum.textContent = err.message;
        body.querySelector("#lgBody").innerHTML = "";
      }
    };
    body.querySelector("#lgGo").onclick = loadLogs;
    body.querySelector("#lgLevel").onchange = loadLogs;
    body.querySelector("#lgQ").onkeydown = (e) => { if (e.key === "Enter") loadLogs(); };
    loadLogs();

    const rcLine = (r) => {
      const box = body.querySelector("#rcLast");
      if (!box) return;
      if (!r) {
        box.innerHTML = "<span>上次对账</span><b>还没有跑过</b>";
        return;
      }
      box.innerHTML = `<span>上次对账</span><b>${fmtDate(r.at_ms)} · 扫描 ${r.scanned} · 补录 ${r.indexed} · 清理 ${r.deleted_rows} · 切片 ${r.deleted_clips || 0}</b>`;
    };
    const rcRun = async (dry) => {
      const msg = body.querySelector("#rcMsg");
      const btns = [body.querySelector("#rcDry"), body.querySelector("#rcGo")];
      btns.forEach((b) => { b.disabled = true; });
      msg.className = "msg";
      msg.textContent = dry ? "检查中…" : "对账中…";
      try {
        const r = await api("/api/maintenance/reconcile", { method: "POST", body: { dry_run: dry }, timeout: 180000 });
        rcLine(r.last);
        const res = r.result || {};
        msg.className = "msg ok";
        const extra = `切片 ${res.deleted_clips || 0} 个孤儿 / ${res.cleared_clips || 0} 条失效引用`;
        msg.textContent = dry
          ? `会补录 ${res.indexed} 个文件（${fmtB(res.bytes || 0)}），清理 ${res.deleted_rows} 条失效段记录、${extra}，跳过 ${res.skipped} 个正在写入的。`
          : `已补录 ${res.indexed} 个文件（${fmtB(res.bytes || 0)}），清理 ${res.deleted_rows} 条失效段记录、${extra}，用时 ${((res.took_ms || 0) / 1000).toFixed(1)}s。`;
      } catch (e) {
        msg.className = "msg err";
        msg.textContent = e.message || "对账失败";
      } finally {
        btns.forEach((b) => { b.disabled = false; });
      }
    };
    body.querySelector("#rcDry").onclick = () => rcRun(true);
    body.querySelector("#rcGo").onclick = () => rcRun(false);
    api("/api/maintenance/reconcile").then((r) => rcLine(r.last)).catch(() => {});

    // Real file inventory (KJ-R42-007): bounded, cached, read-only. The old
    // aggregate showed "17585 段 · 0 B" because legacy rows have no byte size.
    (async () => {
      const line = body.querySelector("#sClipInv");
      if (!line) return;
      try {
        const r = await api("/api/maintenance/clips/inventory", { timeout: 60000 });
        const inv = r.result || {};
        const unverified = inv.unverified || 0;
        const tail = unverified > 0 ? `（仍有 ${unverified} 条未核实）` : "（全部已核实）";
        line.textContent = `已核实短片占用 ${fmtB(inv.known_bytes || 0)}（${inv.verified || 0} 个${tail}）`;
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
        line.textContent = "短片文件占用暂未核实（" + (e.message || "扫描失败") + "）";
      }
    })();

    let clipPlan = "";
    const clMsg = body.querySelector("#clMsg");
    const clPlanEl = body.querySelector("#clPlan");
    const clDryBtn = body.querySelector("#clDry");
    const clGoBtn = body.querySelector("#clGo");
    const clRun = async (dry) => {
      if (!dry && !clipPlan) {
        clMsg.className = "msg err";
        clMsg.textContent = "请先点「看看缺多少」做只读预检，再确认补齐同一范围。";
        return;
      }
      const btns = [clDryBtn, clGoBtn];
      btns.forEach((b) => { b.disabled = true; });
      clMsg.className = "msg";
      clMsg.textContent = dry ? "只读预检中…" : "补齐中…（按事件逐条切，可能要一会儿）";
      try {
        const payload = dry ? { dry_run: true, limit: 200 } : { plan_id: clipPlan, limit: 200 };
        const r = await api("/api/maintenance/clips", { method: "POST", body: payload, timeout: 300000 });
        const res = r.result || {};
        clMsg.className = "msg ok";
        const parts = [];
        if (dry) {
          clipPlan = res.plan_id || "";
          clPlanEl.textContent = clipPlan
            ? `预检计划 ${clipPlan}：扫描 ${res.scanned || 0} 条候选事件，其中可完整补切 ${res.recoverable || 0} 条、可部分补切 ${res.partial || 0} 条；确认后只对同一范围执行（计划 10 分钟内有效，只读预检不写入任何文件、不改变补齐进度）。`
            : "没有需要补齐的候选事件。";
          parts.push(`待检查 ${res.candidates || 0} 条`);
          if (res.recoverable) parts.push(`可完整补切 ${res.recoverable} 条`);
          if (res.partial) parts.push(`可部分补切 ${res.partial} 条`);
          if (res.pending) parts.push(`等待录像段闭合 ${res.pending} 条`);
          if (res.unavailable) parts.push(`确认无原始素材 ${res.unavailable} 条`);
          if (res.unknown) parts.push(`状态未知 ${res.unknown} 条`);
          if (res.failed) parts.push(`查询失败 ${res.failed} 条`);
          msg_finish(parts.join("，") + "（只读预检）。");
        } else {
          clipPlan = "";
          clPlanEl.textContent = "";
          parts.push(`补出完整短片 ${res.made || 0} 个、节选 ${res.partial || 0} 个（${fmtB(res.bytes || 0)}）`);
          if (res.failed) parts.push(`失败 ${res.failed} 条`);
          if (res.unavailable) parts.push(`无原始素材 ${res.unavailable} 条`);
          if (res.pending) parts.push(`等待中 ${res.pending} 条`);
          clMsg.textContent = parts.join("，") + `，用时 ${((res.took_ms || 0) / 1000).toFixed(1)}s。`;
        }
        if (res.errors && res.errors.length) clMsg.textContent += ` 首个错误：${res.errors[0]}`;
      } catch (e) {
        clMsg.className = "msg err";
        clMsg.textContent = e.message || "补齐失败";
        if (e.code === "plan_expired" || (e.message || "").includes("过期")) {
          clipPlan = "";
          clPlanEl.textContent = "计划已过期，请重新点「看看缺多少」。";
        }
      } finally {
        clDryBtn.disabled = false;
        clGoBtn.disabled = !clipPlan;
      }
    };
    const msg_finish = (text) => { clMsg.textContent = text; };
    clDryBtn.onclick = () => clRun(true);
    clGoBtn.onclick = () => clRun(false);

    const ptRun = async () => {
      const msg = body.querySelector("#ptMsg");
      const box = body.querySelector("#ptBody");
      const btn = body.querySelector("#ptGo");
      const days = Number(body.querySelector("#ptDays").value) || 7;
      btn.disabled = true;
      msg.className = "msg";
      msg.textContent = "巡检中…（要扫录像目录，录像多时十几秒）";
      box.innerHTML = "";
      try {
        const r = await api(`/api/maintenance/patrol?days=${days}`, { timeout: 180000 });
        const res = r.result || {};
        msg.className = "msg ok";
        const pct = (res.coverage_pct || 0).toFixed(1);
        msg.textContent = `最近 ${res.days} 天：${res.segments} 段 / ${fmtB(res.bytes || 0)}，平均覆盖 ${pct}%；磁盘上 ${res.orphan_files} 个文件没入库，索引里 ${res.missing_files} 条找不到文件，${res.zero_byte_files} 个空文件。用时 ${((res.took_ms || 0) / 1000).toFixed(1)}s。`;
        if (!(res.lenses || []).length) {
          box.innerHTML = `<p class="field-help mt-2">这段时间没有任何录像段。</p>`;
          return;
        }
        const names = new Map(lenses().map((p) => [p.lens.id, p.lens.name]));
        const hm = (ms) => { const d = new Date(ms); const p = (n) => String(n).padStart(2, "0"); return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`; };
        const rows = res.lenses.map((l) => {
          const cover = ((l.covered_ms || 0) / (res.to_ms - res.from_ms) * 100).toFixed(1);
          const gaps = l.gaps || [];
          const top = gaps.slice(0, 3).map((g) => `${hm(g.from_ms)}–${hm(g.to_ms)}（${g.minutes} 分）`).join("<br>");
          const more = gaps.length > 3 ? `<br><span class="hint">另有 ${gaps.length - 3} 处</span>` : "";
          const gapCell = gaps.length ? top + more : `<span class="badge ok">无缺口</span>`;
          return `<tr><td>${esc(names.get(l.lens_id) || l.lens_id)}</td>
            <td class="num">${cover}%</td>
            <td class="num">${l.segments}</td>
            <td class="num">${fmtB(l.bytes || 0)}</td>
            <td class="fs-12">${gapCell}</td></tr>`;
        }).join("");
        box.innerHTML = `<div class="table-wrap mt-3"><table>
          <thead><tr><th>镜头</th><th class="num">覆盖</th><th class="num">段数</th><th class="num">大小</th><th>缺口（最长的几处）</th></tr></thead>
          <tbody>${rows}</tbody></table></div>`;
      } catch (e) {
        msg.className = "msg err";
        msg.textContent = e.message || "巡检失败";
      } finally {
        btn.disabled = false;
      }
    };
    body.querySelector("#ptGo").onclick = ptRun;

    const alLoad = async () => {
      const sum = body.querySelector("#alSummary");
      const box = body.querySelector("#alBody");
      const scope = body.querySelector("#alScope").value;
      const openOnly = scope !== "0";
      try {
        const r = await api(`/api/alerts?open=${openOnly ? 1 : 0}&limit=50`);
        const list = r.alerts || [];
        const labels = r.labels || {};
        if (!list.length) {
          sum.textContent = openOnly ? "当前没有未处理的告警" : "还没有任何告警记录";
          box.innerHTML = openOnly
            ? `<p class="field-help mt-2">相机在线、录像盘充足、每路都在正常写入。</p>`
            : `<p class="field-help mt-2">这台机器还没有触发过告警。</p>`;
          return;
        }
        sum.textContent = openOnly ? `${list.length} 条未处理` : `${list.length} 条记录`;
        const hm = (ms) => { const d = new Date(ms); const p = (n) => String(n).padStart(2, "0"); return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`; };
        const rows = list.map((a) => {
          const acked = a.ack_ms > 0;
          const resolved = a.resolved_ms > 0;
          const tail = resolved
            ? `<span class="badge ok">已恢复</span>`
            : (acked ? `<span class="badge ok">已确认</span>` : `<button class="btn sm ghost" data-ack="${a.id}">确认</button>`);
          return `<tr>
            <td>${esc(labels[a.kind] || a.kind)}</td>
            <td class="fs-12">${esc(a.detail || "")}${resolved && a.resolved_note ? ` <span class="hint">(${esc(a.resolved_note)})</span>` : ""}</td>
            <td class="num">${a.count}</td>
            <td class="fs-12">${hm(a.last_ms)}</td>
            <td class="fs-12">${resolved ? hm(a.resolved_ms) : `<span class="hint">进行中</span>`}</td>
            <td>${tail}</td>
          </tr>`;
        }).join("");
        box.innerHTML = `<div class="table-wrap mt-3"><table>
          <thead><tr><th>类型</th><th>说明</th><th class="num">次数</th><th>最近</th><th>恢复</th><th></th></tr></thead>
          <tbody>${rows}</tbody></table></div>`;
        box.querySelectorAll("button[data-ack]").forEach((b) => {
          b.onclick = async () => {
            b.disabled = true;
            try { await api(`/api/alerts/${b.dataset.ack}/ack`, { method: "POST" }); await alLoad(); }
            catch (e) { b.disabled = false; toast(e.message, "err"); }
          };
        });
      } catch (e) {
        sum.textContent = "读取失败：" + (e.message || e);
      }
    };
    body.querySelector("#alRefresh").onclick = alLoad;
    body.querySelector("#alScope").onchange = alLoad;
    alLoad();

    body.querySelector("#rsGo").onclick = async (e) => {
      const f = body.querySelector("#rsFile").files[0];
      const msg = body.querySelector("#rsMsg");
      if (!f) return toast("先选一个备份包", "err");
      const ok = await confirmDialog({
        title: "用这个备份覆盖当前数据？",
        text: `将上传 ${f.name}（${fmtB(f.size)}）。校验通过后服务会重启替换数据库与配置，当前文件会保留在 data/backup/ 下。`,
        okText: "上传并恢复",
        danger: true,
      });
      if (!ok) return;
      e.currentTarget.disabled = true;
      msg.className = "msg";
      msg.textContent = "上传中…";
      try {
        const fd = new FormData();
        fd.append("file", f);
        const res = await fetch("/api/backup/restore", {
          method: "POST",
          headers: { Authorization: `Bearer ${token()}` },
          body: fd,
        });
        const j = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(j.error || `HTTP ${res.status}`);
        msg.className = "msg ok";
        msg.textContent = j.message || "已暂存，服务正在重启…";
        toast("恢复已排队，服务重启中", "warn", 4000);
        // Wait for the process to come back, then reload into the restored DB.
        setTimeout(async () => {
          for (let i = 0; i < 30; i++) {
            try {
              const r = await fetch("/api/health");
              if (r.ok) { location.reload(); return; }
            } catch { /* still restarting */ }
            await new Promise((r) => setTimeout(r, 1000));
          }
          msg.textContent = "服务没有按时回来，请查看日志。";
        }, 2500);
      } catch (err) {
        msg.className = "msg err";
        msg.textContent = err.message;
        e.currentTarget.disabled = false;
      }
    };
  }

  show(params.get("sec") || "rec");
  return () => { S.cfg = cfg; };
}

// ---------- helpers ----------

function parseBlob(lens) {
  if (!lens || !lens.settings) return {};
  try { return JSON.parse(lens.settings) || {}; } catch { return {}; }
}

function rectsToMask(rects) {
  const mask = new Uint8Array(64);
  for (const r of rects || []) {
    const [x, y, w, h] = r;
    for (let by = 0; by < 8; by++) {
      for (let bx = 0; bx < 8; bx++) {
        const cx = (bx + 0.5) / 8, cy = (by + 0.5) / 8;
        if (cx >= x && cx <= x + w && cy >= y && cy <= y + h) mask[by * 8 + bx] = 1;
      }
    }
  }
  return mask;
}

function maskToRects(mask) {
  const rects = [];
  for (let by = 0; by < 8; by++) {
    let bx = 0;
    while (bx < 8) {
      if (!mask[by * 8 + bx]) { bx++; continue; }
      const start = bx;
      while (bx < 8 && mask[by * 8 + bx]) bx++;
      rects.push([start / 8, by / 8, (bx - start) / 8, 1 / 8]);
    }
  }
  return rects;
}
