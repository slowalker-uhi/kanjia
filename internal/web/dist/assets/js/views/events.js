// views/events.js — event browser: filters, infinite scroll, batch actions, detail.

import { api, mediaURL, download, ApiError } from "../api.js";
import { S, lensList, lensName } from "../store.js";
import { esc, fmtT, fmtHM, fmtHMS, fmtWhen, fmtDayLabel, fmtAgo, labelOf, colorOf, fmtDur, fmtB, dayKey, motionQualityOf, motionQualityLabel, MOTION_QUALITY_LABEL, MOTION_REASON_LABEL, themePalette } from "../util.js";
import { confirmDialog, drawer, toast, empty, emptyState, icon, statusBadge } from "../ui.js";
import { navigate } from "../router.js";
import { saveEventList, readEventList, saveEventSource } from "../evctx.js";

const PAGE = 60;
// Round 70: the type capsule row. "zone" is a client-side group that asks the
// server for both region-rule event types (line + dwell) through the search
// phrase parser, because the backend `type` filter is single-valued.
const TYPES = [
  { k: "", label: "全部" },
  { k: "person", label: "有人", type: "person" },
  { k: "vehicle", label: "车辆", type: "vehicle" },
  { k: "pet", label: "宠物", type: "pet" },
  { k: "motion", label: "移动", type: "motion" },
  { k: "zone", label: "区域规则", type: "line" },
];
// The clip-state buckets mirror the server's clip_state filter values
// (KJ-R46). Clicking a band item narrows the list to that bucket.
const CLIP_STATES = ["playable", "generating", "recoverable", "unavailable", "none"];
const CLIP_BUCKETS = [
  { k: "playable", label: "可播放", cls: "ok" },
  { k: "generating", label: "生成中", cls: "info" },
  { k: "recoverable", label: "可恢复失败", cls: "warn" },
  { k: "unavailable", label: "无可用源素材或策略阻止", cls: "err" },
];
// The snapshot is its own lifecycle, separate from the clip (KJ-R51). These
// words mirror the server's thumb_state plus the derived missing/failed file
// state, so a card can say "快照生成中" without implying anything about the clip.
const THUMB_LABEL = {
  ready: "快照可用",
  pending: "快照生成中",
  unavailable: "无可用画面",
  failed: "快照生成失败",
  missing: "快照文件缺失",
};
const THUMB_CLS = { ready: "ok", pending: "info", unavailable: "", failed: "warn", missing: "err" };
const THUMB_ERROR_LABEL = {
  no_rgb_frame: "触发帧没有画面数据",
  invalid_dimensions: "触发帧尺寸无效",
  concealment_frame: "触发帧是遮挡画面",
  jpeg_encode_failed: "快照编码失败",
  thumb_dir_failed: "快照目录不可写",
  thumb_write_failed: "快照写入失败",
  source_frame_expired: "原始录像没有覆盖触发时刻",
  file_missing: "快照文件缺失",
  file_unreadable: "快照文件无法解码",
};
const THUMB_POLL_MS = 2500;
const THUMB_POLL_MAX = 20;
function thumbStateOf(e) {
  const st = e && e.thumb_state;
  if (st === "ready" || st === "pending" || st === "unavailable" || st === "failed" || st === "missing") return st;
  // Legacy rows (or a live event without annotation): the path decides.
  return e && e.thumb_path ? "ready" : "unavailable";
}
// KJ-R69-C1: a canceled read (route change, closed modal, fast filter switch)
// is not a failure; it must never flash "加载失败".
function isCanceledError(e) {
  return !!e && (e.code === "aborted" || e.name === "AbortError");
}
// Round 69 (KJ-R69-B): one GET /api/events/{id} in flight per id, shared by
// the list's pending poll and the open detail. The detail attaches its own
// abort signal: closing the modal releases its claim and aborts the request
// when no list poll still holds it; another waiter keeps the same request.
const eventInflight = new Map();
function fetchEventShared(id, signal) {
  const key = String(id);
  if (signal && signal.aborted) return Promise.reject(new ApiError("请求已取消", 0, "aborted"));
  let slot = eventInflight.get(key);
  if (!slot) {
    const ac = new AbortController();
    const promise = api("/api/events/" + key, { signal: ac.signal });
    slot = { ac, promise, waiters: 0 };
    eventInflight.set(key, slot);
    const done = () => { if (eventInflight.get(key) === slot) eventInflight.delete(key); };
    promise.then(done, done);
  }
  slot.waiters++;
  let released = false;
  const release = () => {
    if (released) return;
    released = true;
    slot.waiters--;
    if (slot.waiters <= 0 && eventInflight.get(key) === slot) {
      eventInflight.delete(key);
      try { slot.ac.abort(); } catch (_) { /* ignore */ }
    }
  };
  let onAbort = null;
  const abortP = new Promise((_, reject) => {
    if (!signal) return;
    onAbort = () => { release(); reject(new ApiError("请求已取消", 0, "aborted")); };
    signal.addEventListener("abort", onAbort, { once: true });
  });
  return Promise.race([slot.promise, abortP]).then(
    (v) => { if (onAbort) signal.removeEventListener("abort", onAbort); release(); return v; },
    (e) => { if (onAbort) signal.removeEventListener("abort", onAbort); release(); throw e; }
  );
}
function thumbLabelOf(e) {
  return THUMB_LABEL[thumbStateOf(e)] || "快照状态未知";
}
function thumbErrOf(e) {
  const r = (e && e.thumb_error) || "";
  return r ? (THUMB_ERROR_LABEL[r] || r) : "";
}
// thumbURL carries the snapshot version so a pending placeholder that turns
// ready never hits a stale 404/placeholder cache in the browser.
function thumbURL(e, w) {
  const v = e.thumb_updated_ms || e.thumb_attempt || 1;
  return mediaURL(w ? `/api/events/${e.id}/thumb?w=${w}&v=${v}` : `/api/events/${e.id}/thumb?v=${v}`);
}
// 当前封面的来源标签：只依据当前封面的证据（thumb_cur_evidence / thumb_hash），
// 不拿事件分类（motion_quality）或不可变的触发帧证据（thumb_evidence）推断。
// 只有当前封面就是被哈希绑定的触发帧且质量已确认，才叫“触发同帧已确认”。
function coverInfoOf(e) {
  let cur = null, trigger = null;
  try { cur = e && e.thumb_cur_evidence ? JSON.parse(e.thumb_cur_evidence) : null; } catch (_) { cur = null; }
  try { trigger = e && e.thumb_evidence ? JSON.parse(e.thumb_evidence) : null; } catch (_) { trigger = null; }
  if (!cur || typeof cur !== "object") cur = null;
  const hash = String((e && e.thumb_hash) || "");
  const triggerHash = trigger && typeof trigger === "object" ? String(trigger.hash || "") : "";
  const src = cur ? String(cur.source || "") : "";
  const confirmed = !!cur && src === "trigger_frame" && cur.quality === "motion_confirmed" &&
    (e && e.thumb_quality) === "motion_confirmed" && hash !== "" &&
    String(cur.hash || "") === hash && triggerHash !== "" && triggerHash === hash;
  let label = "未验证", cls = "warn";
  if (confirmed) { label = "触发同帧已确认"; cls = "ok"; }
  else if (cur && cur.manual === true) { label = "手动选择"; cls = "info"; }
  else if (cur && src === "auto_cover") { label = "自动推荐帧"; cls = "info"; }
  else if (cur && (src === "event_clip_representative" || src === "clip_representative")) { label = "代表封面"; cls = ""; }
  return { cur, hash, src, confirmed, label, cls };
}
function coverTagHTML(e) {
  if (thumbStateOf(e) !== "ready") return "";
  const ci = coverInfoOf(e);
  return `<span class="ev-cover-tag ${ci.cls}" data-cover-tag="${esc(ci.label)}">${esc(ci.label)}</span>`;
}
function shotPlaceholder(e, cls) {
  return `<span class="ev-shot-ph"><span class="ev-shot-ph-type"><i></i>${esc(labelOf(e.type))} · ${esc(lensName(e.lens_id))}</span><span class="ev-shot-ph-time">${esc(fmtHM(e.start_ms))}</span><span class="ev-shot-ph-state ${cls}">${esc(THUMB_LABEL[thumbStateOf(e)] || "快照状态未知")}${thumbErrOf(e) ? `：${esc(thumbErrOf(e))}` : ""}</span></span>`;
}
function snapBlock(e) {
  const ts = thumbStateOf(e);
  const ph = shotPlaceholder(e, THUMB_CLS[ts] || "");
  if (ts === "ready") {
    return `<div class="ev-shot big loading"><img src="${thumbURL(e, 0)}" alt="事件快照"
      onload="this.parentNode.classList.remove('loading')"
      onerror="this.parentNode.classList.remove('loading');this.parentNode.classList.add('missing');var s=this.parentNode.querySelector('.ev-shot-ph-state');if(s)s.textContent='快照文件缺失'">${ph}${coverTagHTML(e)}</div>`;
  }
  return `<div class="ev-shot big noimg" data-thumb="${esc(ts)}">${ph}</div>`;
}
function coverCellHTML(e) {
  if (thumbStateOf(e) !== "ready") return '<span class="hint">—</span>';
  return `<span class="ev-cover-cell"><img src="${thumbURL(e, 0)}" alt="当前封面" onerror="this.replaceWith(Object.assign(document.createElement('span'),{className:'hint',textContent:'封面加载失败，稍后刷新'}))">${coverTagHTML(e)}</span>`;
}
// Round 70: 16:9 cover with a loading shimmer placeholder, a graceful missing
// fallback (never a broken-image icon) and an optional overlay slot (checkbox /
// handled badge / type capsule) supplied by card().
function cardShot(e, extra = "") {
  const ts = thumbStateOf(e);
  const ph = shotPlaceholder(e, THUMB_CLS[ts] || "");
  if (ts === "ready") {
    return `<div class="ev-shot loading" data-thumb="ready"><img loading="lazy" decoding="async" src="${thumbURL(e, 480)}" srcset="${thumbURL(e, 480)} 480w, ${thumbURL(e, 0)} 960w" sizes="(max-width: 720px) 45vw, 232px" alt="事件快照"
      onload="this.parentNode.classList.remove('loading')"
      onerror="this.parentNode.classList.remove('loading');this.parentNode.classList.add('missing');var s=this.parentNode.querySelector('.ev-shot-ph-state');if(s)s.textContent='快照文件缺失'">${ph}${extra}</div>`;
  }
  return `<div class="ev-shot noimg" data-thumb="${esc(ts)}">${ph}${extra}</div>`;
}
function thumbLineOf(e) {
  const ts = thumbStateOf(e);
  let text = THUMB_LABEL[ts] || "快照状态未知";
  const err = thumbErrOf(e);
  if (err) text += `（${err}）`;
  if (ts === "ready" && e.thumb_source === "raw_segment") text += "（从原始录像回溯）";
  if (ts === "ready" && e.thumb_source === "clip_anchor") text += "（事件时刻回补帧）";
  if (ts === "ready" && e.thumb_source === "event_clip_representative") text += "（代表封面，非触发时刻）";
  return text;
}
// On-demand snapshot repair (KJ-R52): the server only offers it when the
// event's own start moment is covered by a readable raw segment. The page
// renders thumb_repair / thumb_repair_reason verbatim and never invents the
// offer, so a "no source" event cannot be clicked into a pointless task.
const THUMB_REPAIR_REASON_LABEL = {
  source_pending: "原始录像还在写入，等写入闭合后再重新生成快照",
  coverage_unknown: "录像索引暂时无法查询，稍后再试",
  no_source: "没有可回补的原始画面（原始录像没有覆盖触发时刻）",
  representative_required: "原始录像没有覆盖事件时刻，可从事件短片生成代表封面（非触发时刻）",
  clip_pending: "事件短片还在生成，完成后可从短片回补封面",
  no_clip_source: "没有可用的短片或原始录像",
  anchor_frame_gap: "原始录像没有覆盖事件时刻的画面",
  no_frame_at_anchor: "事件时刻没有可用画面",
  clip_decode_failed: "短片无法解码取帧",
  jpeg_verify_failed: "快照文件校验未通过",
  verifier_divergence: "校验引擎结果不一致",
  source_changed: "原始素材已变化，请重试",
  unsafe_source_path: "素材路径不安全",
  task_timeout: "快照生成超时",
  task_cancelled: "快照任务已取消",
  orphaned_task: "快照任务被中断",
};
function thumbRepairOffered(e) {
  const ts = thumbStateOf(e);
  return (ts === "unavailable" || ts === "missing" || ts === "failed") && !!e && e.thumb_repair === true;
}
function thumbRepresentativeOffered(e) {
  const ts = thumbStateOf(e);
  return (ts === "unavailable" || ts === "missing" || ts === "failed") && !!e && e.thumb_representative_offered === true;
}
function thumbRepairReasonText(e) {
  const r = (e && e.thumb_repair_reason) || "";
  return THUMB_REPAIR_REASON_LABEL[r] || (r ? r : "当前无法重新生成快照");
}
// Fields that, when changed by a poll, mean the one card can stay mounted and
// only its lifecycle text/cover updated.
function eventChanged(a, b) {
  for (const k of ["thumb_state", "thumb_error", "thumb_updated_ms", "thumb_source", "thumb_attempt", "thumb_requested_ms", "thumb_retry_after_ms", "thumb_repair", "thumb_repair_reason", "thumb_requested_mode", "thumb_source_offset_ms", "thumb_verify_engine", "source_capability", "source_reason", "thumb_source_type", "frame_time_quality", "thumb_representative", "thumb_representative_offered", "thumb_quality", "thumb_frame_ms", "thumb_path", "thumb_hash", "thumb_rev", "thumb_cur_evidence", "thumb_evidence", "clip_state", "clip_error", "clip_path", "clip_bytes", "clip_duration_ms", "clip_width", "clip_height", "clip_codec", "raw_status"]) {
    if ((a[k] || "") !== (b[k] || "")) return true;
  }
  if (JSON.stringify(a.coverage || null) !== JSON.stringify(b.coverage || null)) return true;
  return false;
}

function rangeFrom(range, now) {
  if (range === "1d") return new Date(now).setHours(0, 0, 0, 0);
  if (range === "7d") return now - 7 * 86400e3;
  if (range === "30d") return now - 30 * 86400e3;
  return 0;
}

export function render(root, query = {}, opts = {}) {
  const lenses = lensList();
  // Coming back from playback (button or browser Back) must land on the same
  // filters, loaded pages and scroll offset. A deep link carrying its own
  // filter or an event id starts fresh instead of inheriting old state.
  const saved = !query.type && !query.lens && !query.range && !query.id && !query.clip_state ? readEventList(S.user) : null;
  const now0 = Date.now();
  const initialWindow = saved && saved.windowTo > 0
    ? { from: saved.windowFrom, to: saved.windowTo }
    : { from: rangeFrom("7d", now0), to: now0 };
  const state = {
    type: TYPES.some((t) => t.k === query.type)
      ? query.type
      : ((saved && saved.type && TYPES.some((t) => t.k === saved.type)) ? saved.type : ""),
    lens: query.lens || (saved && saved.lens && lenses.some((l) => l.id === saved.lens) ? saved.lens : ""),
    handled: (saved && saved.handled) || "",
    clip: query.clip || (saved && saved.clip) || "",
    clipState: CLIP_STATES.includes(query.clip_state) ? query.clip_state : ((saved && saved.clipState) || ""),
    quality: query.motion_quality || (saved && saved.quality) || "",
    q: (saved && saved.q) || "",
    person: (saved && saved.person) || 0,
    personName: (saved && saved.personName) || "",
    total: 0,
    range: query.range || (saved && saved.range) || "7d",
    hour: saved && saved.hour != null ? saved.hour : null,
    bucket: saved && saved.bucket ? saved.bucket : 3600e3,
    windowFrom: initialWindow.from,
    windowTo: initialWindow.to,
    offset: 0,
    items: [],
    more: true,
    loading: false,
    selected: new Set(),
    summary: null,
  };
  const restore = saved ? {
    loaded: saved.loaded || 0,
    scrollY: saved.scrollY || 0,
    anchorId: saved.anchorId || 0,
    anchorTop: saved.anchorTop || 0,
  } : null;
  let disposed = false;
  const routeSignal = opts && opts.signal;
  // When the restored range was the old default the saved window may be older
  // than the saved range's start; recompute once so the window is valid.
  if (state.range === "1d" && state.hour == null) {
    const midnight = new Date().setHours(0, 0, 0, 0);
    if (state.windowFrom < midnight) state.windowFrom = midnight;
  }

  // Detection can be switched off per lens (and per camera). When it is, that
  // lens silently produces no events at all, which reads as "the feature is
  // broken". Say it out loud instead of leaving an empty list unexplained.
  const offLenses = lenses.filter((l) => l.lens && l.lens.enabled !== false && l.lens.detect === false);
  let offDismissed = false;
  try { offDismissed = sessionStorage.getItem("kanjia_ev_off_dismissed") === "1"; } catch (_) { offDismissed = false; }
  const offNote = offLenses.length
    ? `<div class="ev-off-strip${offDismissed ? " hide" : ""}" id="evOffStrip" role="status">
         ${icon("warn")}
         <span class="ev-off-strip-text">${offLenses.length} 路镜头的检测已关闭（${esc(offLenses.slice(0, 3).map((l) => l.name).join("、"))}${offLenses.length > 3 ? " 等" : ""}），这些镜头不会产生新事件。<a class="ev-off-strip-link" href="#/cameras">去相机页打开「检测」</a></span>
         <button type="button" class="btn ghost icon sm ev-off-strip-close" id="evOffClose" aria-label="收起检测关闭提示">${icon("x")}</button>
       </div>`
    : "";

  root.innerHTML = `
    <div class="page-head">
      <div><h2>事件</h2><p class="sub">按类型、镜头和时间筛选；点卡片看短片、封面与识别明细，勾选可批量处理。</p></div>
      <div class="page-actions">
        <span class="badge" id="evCount"></span>
      </div>
    </div>

    ${offNote}

    <div class="ev-bar" id="evBar">
      <div class="ev-bar-row1">
        <div class="ev-type-seg" id="evTypes" role="group" aria-label="事件类型">
          ${TYPES.map((t) => `<button type="button" class="chip-btn ${t.k === state.type ? "on" : ""}" data-type="${t.k}" aria-pressed="${t.k === state.type}">${t.type ? `<i class="ev-type-dot" style="--type-color:${colorOf(t.type)}"></i>` : ""}<span>${esc(t.label)}</span></button>`).join("")}
        </div>
        <div class="ev-bar-controls">
          <select id="evRange" class="ev-range-sel" aria-label="时间范围">
            <option value="1d" ${state.range === "1d" ? "selected" : ""}>今天</option>
            <option value="7d" ${state.range === "7d" ? "selected" : ""}>近 7 天</option>
            <option value="30d" ${state.range === "30d" ? "selected" : ""}>近 30 天</option>
            <option value="all" ${state.range === "all" ? "selected" : ""}>全部</option>
          </select>
          <label class="ev-search-wrap" title="搜索：车 昨天 / 人名 / 规则名">
            ${icon("search")}
            <input id="evQ" type="search" placeholder="搜索 人名 / 规则 / 时间…" autocomplete="off" value="${esc(state.q)}" aria-label="搜索事件">
          </label>
          <button type="button" class="btn sm ghost ev-filter-toggle" id="evFilterToggle" aria-expanded="false" aria-controls="evBarRow2">
            ${icon("filter")}<span>筛选</span><span class="ev-filter-badge" id="evFilterN" hidden>0</span>
          </button>
          <span class="ev-live-pill" id="evLive" title="新事件会自己冒出来；断线时这里变灰，EventSource 会自动重连">连接中</span>
        </div>
      </div>
      <div class="ev-bar-row2" id="evBarRow2">
        <label class="ev-sel-wrap"><span class="ev-sel-label">镜头</span>
          <select id="evLens" aria-label="镜头">
            <option value="">全部镜头</option>
            ${lenses.map((l) => `<option value="${esc(l.id)}" ${l.id === state.lens ? "selected" : ""}>${esc(l.name)}</option>`).join("")}
          </select>
        </label>
        <label class="ev-sel-wrap"><span class="ev-sel-label">处理状态</span>
          <select id="evHandled" aria-label="处理状态">
            <option value="">全部状态</option>
            <option value="0" ${state.handled === "0" ? "selected" : ""}>未处理</option>
            <option value="1" ${state.handled === "1" ? "selected" : ""}>已处理</option>
          </select>
        </label>
        <label class="ev-sel-wrap"><span class="ev-sel-label">短片状态</span>
          <select id="evClipSel" aria-label="短片状态">
            <option value="">全部短片</option>
            <option value="1" ${state.clip === "1" ? "selected" : ""}>仅有切片</option>
            <option value="0" ${state.clip === "0" ? "selected" : ""}>无切片</option>
          </select>
        </label>
        <label class="ev-sel-wrap"><span class="ev-sel-label">运动质量</span>
          <select id="evQual" aria-label="运动质量">
            <option value="">全部运动质量</option>
            <option value="confirmed_motion" ${state.quality === "confirmed_motion" ? "selected" : ""}>确认移动</option>
            <option value="environment_change" ${state.quality === "environment_change" ? "selected" : ""}>疑似环境变化</option>
          </select>
        </label>
        <label class="ev-sel-wrap"><span class="ev-sel-label">人物</span>
          <select id="evPerson" aria-label="人物"><option value="">全部人物</option></select>
        </label>
        <span class="chip-btn ${state.person ? "" : "hide"}" id="evPersonChip" title="点击取消人物筛选">
          <span id="evPersonName">${esc(state.personName)}</span> ${icon("x")}
        </span>
        <div class="ev-bar-row2-end">
          <button type="button" class="btn sm ghost" id="evResetFilters" title="清除镜头、状态、短片、运动质量、人物、搜索与小时筛选">清除筛选</button>
          <button type="button" class="btn sm ghost" id="evDiagBtn" title="最近 60 分钟移动检测诊断">${icon("events")}<span>60 分钟检测诊断</span></button>
          <button type="button" class="btn sm subtle" id="evReload" title="刷新列表与密度图">${icon("refresh")}<span>刷新</span></button>
        </div>
      </div>
    </div>

    <div class="chips ev-parsed hide" id="evParsed" aria-live="polite"></div>

    <div class="ev-band" id="evBand" role="group" aria-label="短片状态汇总"></div>

    <details class="ev-den-wrap" id="evDenWrap">
      <summary class="ev-den-sum">${icon("events")}<span>事件密度</span><span class="ev-den-sum-meta" id="evDenTitle">按小时看今天什么时候最忙</span></summary>
      <div class="ev-den-body" id="evDensity">
        <div class="ev-den-head">
          <span class="grow"></span>
          <button type="button" class="btn sm ghost hide" id="evDenClear">${icon("x")}清除小时筛选</button>
        </div>
        <canvas id="evDenCanvas" height="56" role="img" aria-label="事件密度直方图：点击柱子筛选该时段"></canvas>
      </div>
    </details>

    <div class="floating-bar ev-batch-bar hide" id="evBatch" role="region" aria-label="批量操作">
      <span class="badge blue" id="evSelCount">已选 0 条</span>
      <button type="button" class="btn sm" id="evMark">${icon("check")}标为已处理</button>
      <button type="button" class="btn sm danger" id="evDel">${icon("trash")}删除</button>
      <button type="button" class="btn sm ghost" id="evClearSel">取消选择</button>
    </div>

    <div class="ev-grid" id="evGrid"></div>
    <div class="ev-sentinel" id="evSentinel"></div>
    <button type="button" class="ev-new-float hide" id="evNew" aria-live="polite"></button>`;

  const $ = (id) => root.querySelector("#" + id) || document.getElementById(id);
  const grid = $("evGrid");
  let pendingLive = [];
  const pendingIds = new Set();
  let pendingOverflow = false;
  const MAX_PENDING = 50;
  let loadSeq = 0;
  let qTimer = null;
  let detailTimer = 0;
  let diagDrawer = null;
  let filterDrawer = null;

  function persist() {
    if (disposed) return;
    const anchor = [...grid.querySelectorAll(".ev-card")].find((n) => n.getBoundingClientRect().bottom > 0);
    saveEventList({
      ...state,
      user: S.user,
      loaded: state.offset,
      scrollY: window.scrollY || 0,
      anchorId: anchor ? Number(anchor.dataset.id) || 0 : 0,
      anchorTop: anchor ? Math.round(anchor.getBoundingClientRect().top) : 0,
    });
  }

  function clearPending() {
    pendingLive = [];
    pendingIds.clear();
    pendingOverflow = false;
    const b = $("evNew");
    if (b) { b.classList.add("hide"); b.textContent = ""; }
  }

  // Freeze the requested window when a filter changes. Every page of one list
  // then asks the server the same [from, to), so offset pagination cannot skip
  // or repeat an event because "now" moved between pages. Newer events arrive
  // through SSE and wait behind the new-events chip.
  function setWindow() {
    const now = Date.now();
    state.windowTo = now;
    state.windowFrom = rangeFrom(state.range, now);
  }

  // The density strip always covers a bounded window; "全部" uses the same 30
  // days as the list, otherwise the bar chart would be meaningless.
  function densityWindow() {
    // Buckets returned by /api/stats/series are aligned to the epoch (hour or
    // day), so the window has to be aligned too — otherwise every lookup misses
    // and the strip draws nothing.
    const bucket = state.range === "1d" || state.range === "7d" ? 3600e3 : 86400e3;
    const now = Date.now();
    const rawFrom = state.range === "1d" ? new Date().setHours(0, 0, 0, 0) : now - (state.range === "7d" ? 7 : 30) * 86400e3;
    const from = Math.floor(rawFrom / bucket) * bucket;
    const to = Math.ceil(now / bucket) * bucket;
    return { from, to, bucket };
  }

  function queryString(offset) {
    const q = new URLSearchParams({ limit: String(PAGE), offset: String(offset) });
    // Round 70: the "区域规则" capsule maps to both region-rule event types
    // (line + dwell). The backend `type` filter is single-valued, but the
    // phrase parser understands "越线 停留" and turns it into type IN (...).
    if (state.type === "zone") {
      const zoneQ = [state.q.trim(), "越线", "停留"].filter(Boolean).join(" ");
      q.set("q", zoneQ);
    } else {
      if (state.type) q.set("type", state.type);
      if (state.q) q.set("q", state.q);
    }
    if (state.lens) q.set("lens", state.lens);
    if (state.handled) q.set("handled", state.handled);
    if (state.clip) q.set("clip", state.clip);
    if (state.clipState) q.set("clip_state", state.clipState);
    if (state.quality) q.set("motion_quality", state.quality);
    if (state.person) q.set("person", String(state.person));
    if (state.hour != null) {
      q.set("from", String(state.hour));
      q.set("to", String(state.hour + state.bucket));
    } else {
      if (state.windowFrom) q.set("from", String(state.windowFrom));
      if (state.windowTo) q.set("to", String(state.windowTo));
    }
    return q.toString();
  }

  async function load(reset) {
    if (disposed) return false;
    const mySeq = ++loadSeq;
    if (reset) {
      clearPending();
      state.offset = 0;
      state.items = [];
      state.more = true;
      state.selected.clear();
      updateBatchBar();
      setWindow();
      pollTries.clear();
      grid.innerHTML = skeleton();
      if (diagDrawer) loadMotionDiag();
    }
    state.loading = true;
    try {
      const d = await api("/api/events?" + queryString(state.offset), routeSignal ? { signal: routeSignal } : {});
      // A newer filter/page request owns the list now; a slow older answer is
      // dropped instead of overwriting it.
      if (disposed || mySeq !== loadSeq) return false;
      const list = d.events || [];
      state.items = state.items.concat(list);
      state.offset += list.length;
      state.more = list.length === PAGE;
      state.total = typeof d.total === "number" ? d.total : state.items.length;
      state.summary = d.clip_summary || null;
      renderGrid();
      renderBand();
      renderParsed(d.parsed);
      updateFilterBadge();
      $("evCount").textContent = countText();
      persist();
      ensurePoll();
      return true;
    } catch (e) {
      if (disposed || mySeq !== loadSeq) return false;
      // C1 (KJ-R69): leaving the page aborts the read, and an expired session
      // (401) is handled by api.js; neither is a list failure banner.
      if (isCanceledError(e) || (e && e.status === 401)) return false;
      toast(e.message, "err");
      if (reset) grid.innerHTML = empty("加载失败");
      return false;
    } finally {
      if (mySeq === loadSeq) state.loading = false;
    }
  }

  function countText() {
    return state.total === state.items.length
      ? `${state.total} 条`
      : `${state.items.length} / ${state.total} 条`;
  }

  // One bucket per backend clip_state so the band, the list filter and SSE
  // acceptLive agree on what "playable" means.
  function clipBucket(st) {
    switch (st) {
      case "ready": case "partial": return "playable";
      case "pending": return "generating";
      case "failed": return "recoverable";
      case "unavailable": case "blocked": case "missing": return "unavailable";
      default: return "none";
    }
  }

  // Status band: real counts from the list API's clip_summary. Clicking an item
  // reuses the existing clip_state filter; the counts always show the full
  // distribution under the other active filters so the numbers match the list.
  function renderBand() {
    const el = $("evBand");
    if (!el) return;
    const s = state.summary;
    if (!s) { el.innerHTML = ""; el.classList.add("hide"); return; }
    el.classList.remove("hide");
    const item = (k, label, cls, n) =>
      `<button type="button" class="ev-band-item ${cls} ${state.clipState === k ? "on" : ""}" data-clip-state="${k}" aria-pressed="${state.clipState === k}"><b>${n || 0}</b><span>${esc(label)}</span></button>`;
    el.innerHTML = CLIP_BUCKETS.map((b) => item(b.k, b.label, b.cls, s[b.k])).join("")
      + item("", "当前筛选命中", "total", s.total);
  }
  $("evBand").onclick = (e) => {
    const b = e.target.closest("[data-clip-state]");
    if (!b) return;
    const v = b.dataset.clipState;
    state.clipState = state.clipState === v && v ? "" : v;
    updateFilterBadge();
    load(true);
  };

  // Show what the phrase was understood as, so a word that narrowed the list
  // is visible instead of mysterious.
  function renderParsed(p) {
    const box = $("evParsed");
    if (!box) return;
    const chips = (p && p.chips) || [];
    box.innerHTML = chips.map((c) => `<span class="chip-btn on">${esc(c)}</span>`).join("");
    box.classList.toggle("hide", chips.length === 0);
  }

  const skeleton = () => Array.from({ length: 8 }, () => `<div class="ev-card"><div class="skeleton ev-skel-shot"></div><div class="ev-card-body"><div class="skeleton ev-skel-line"></div><div class="skeleton ev-skel-line short"></div></div></div>`).join("");

  // A busy doorway produces dozens of near-identical motion events. Collapse
  // runs of the same lens+type that follow each other within two minutes into a
  // single card that carries the repeat count, so the wall stays readable.
  const GROUP_GAP_MS = 120000;
  function group(items) {
    const out = [];
    for (const e of items) {
      const prev = out[out.length - 1];
      if (prev && prev.lens_id === e.lens_id && prev.type === e.type && (prev.motion_quality || "") === (e.motion_quality || "") && Math.abs(prev.start_ms - e.start_ms) <= GROUP_GAP_MS) {
        prev._members.push(e);
        prev._n = prev._members.length;
        prev._last = Math.min(prev._last || prev.start_ms, e.start_ms);
        if (e.score > (prev._score || 0)) prev._score = e.score;
        continue;
      }
      out.push({ ...e, _n: 1, _last: e.start_ms, _score: e.score, _members: [e] });
    }
    // Member media states are independent: the representative row must not
    // speak for the whole group (KJ-R60-006).
    for (const g of out) {
      const counts = { available: 0, partial: 0, writing: 0, missing: 0, other: 0 };
      for (const m of g._members) {
        const st = rawStateOf(m);
        if (st === "available") counts.available++;
        else if (st === "partial") counts.partial++;
        else if (st === "writing") counts.writing++;
        else if (st === "missing") counts.missing++;
        else counts.other++;
      }
      g._rawCounts = counts;
    }
    return out;
  }

  // faceButtons renders the recognised names as small capsules in the card's
  // first line. The name is the answer the operator actually wants ("who was
  // that"), and clicking it narrows the list to that person.
  function faceButtons(e) {
    const seen = new Set();
    const out = [];
    for (const f of e.faces || []) {
      if (!f.name || !f.person_id || seen.has(f.person_id)) continue;
      seen.add(f.person_id);
      out.push(`<button type="button" class="ev-face-btn" data-person="${f.person_id}" data-name="${esc(f.name)}" title="只看 ${esc(f.name)} 的事件">${icon("user")}${esc(f.name)}</button>`);
    }
    return out.join("");
  }

  // The event card has to say why it has no name, otherwise "recognition is bad"
  // is all the operator can ever conclude. The server writes one verdict per
  // event; this turns it into four words.
  const WHY = {
    no_person: "\u6ca1\u6709\u8eab\u4f53",
    too_small: "\u592a\u5c0f",
    too_dark: "\u592a\u6697",
    low_quality: "\u592a\u7cca",
    low_score: "\u4e0d\u50cf\u8138",
    side_face: "\u4fa7\u8138",
  };
  const VERDICT = {
    unknown: "\u6ca1\u8ba4\u51fa\u6765",
    small: "\u592a\u5c0f",
    night: "\u591c\u95f4",
    no_face: "\u6ca1\u68c0\u51fa",
    cooldown: "\u51b7\u5374\u4e2d",
  };

  function faceWhy(e) {
    const st = e.face_status || "";
    if (!st || st === "named") return "";
    let text = VERDICT[st] || st;
    if (st.startsWith("rejected:")) {
      const why = st.slice(9);
      text = WHY[why] || why;
    }
    return `<span class="ev-why" title="\u4eba\u8138\u8bc6\u522b\uff1a${esc(text)}">\u4eba\u8138 ${esc(text)}</span>`;
  }

  // Round 70: one unified material sentence for the card's second line. The
  // clip and the raw recording stay separate facts (KJ-R41 / KJ-R35-007), just
  // joined by "·" behind a single semantic dot; the long wording lives in the
  // detail drawer and the element title.
  function materialState(e) {
    const st = e.clip_state || "none";
    let clip, clipCls;
    if (st === "ready" || st === "partial") {
      clip = st === "partial" ? "短片可播（节选）" : "短片可播";
      clipCls = "ok";
    } else if (st === "pending") { clip = "短片生成中"; clipCls = "info"; }
    else if (st === "failed") { clip = "短片生成失败"; clipCls = "warn"; }
    else if (st === "missing" || st === "unavailable" || st === "blocked") { clip = "无可用短片"; clipCls = "err"; }
    else { clip = "未生成短片"; clipCls = ""; }
    const rs = rawStateOf(e);
    let raw, rawCls = "";
    if (rs === "available") { raw = "原始可用"; rawCls = "ok"; }
    else if (rs === "partial") { raw = "原始部分可用"; rawCls = "ok"; }
    else if (rs === "writing") { raw = "原始写入中"; rawCls = "info"; }
    else if (rs === "blocked") { raw = "录像已关闭"; rawCls = "warn"; }
    else if (rs === "expired") { raw = "原始已过期"; rawCls = "warn"; }
    else if (rs === "missing") { raw = "原始缺失"; rawCls = "warn"; }
    else { raw = "原始未知"; rawCls = ""; }
    const cls = clipCls === "ok" ? "ok" : (clipCls || rawCls);
    const durNote = clipPlayable(e) && e.clip_duration_ms ? `（${fmtDur(e.clip_duration_ms)}）` : "";
    return {
      text: `${clip} · ${raw}`,
      cls,
      title: `${clipLabel(e)}${durNote}；${rawLabel(e)}`,
    };
  }

  function card(e) {
    const sel = state.selected.has(e.id);
    // A grouped card covers a run, and the list is newest-first, so the row's own
    // start_ms is the *end* of the run. Sort the two before printing or a merged
    // card reads "07:41 – 07:40".
    const lo = e._n > 1 ? Math.min(e.start_ms, e._last) : e.start_ms;
    const hi = e._n > 1 ? Math.max(e.start_ms, e._last) : 0;
    const when = hi ? `${fmtHM(lo)}–${fmtHM(hi)}` : fmtHM(lo);
    const timeTitle = hi ? `${fmtT(lo)} – ${fmtT(hi)}` : fmtT(lo);
    // 短片是第一入口：卡片只给一个统一素材态与一个快速操作；原始录像是否存在
    // 仍是独立事实（KJ-R41 / KJ-R35-007），在统一素材态里以「·」并列，不混写。
    const mat = materialState(e);
    const rawKept = covPlayable(e);
    const quickAct = rawKept ? "jump" : "play";
    const quickLabel = rawKept ? "回放" : (clipPlayable(e) ? "播放" : "详情");
    const quickIcon = rawKept ? "playback" : (clipPlayable(e) ? "play" : "eye");
    const quickTitle = rawKept ? "去回放此刻（原始录像）" : (clipPlayable(e) ? "打开详情播放短片" : "打开事件详情");
    const motionNote = e.type === "motion" && motionQualityLabel(e) ? `${labelOf(e.type)} · ${motionQualityLabel(e)}` : labelOf(e.type);
    const typeTitle = e.type === "motion" && e.motion_reason
      ? `${motionNote}（${MOTION_REASON_LABEL[e.motion_reason] || e.motion_reason}）` : motionNote;
    const memberHtml = e._n > 1 ? `<div class="ev-members" hidden>${e._members.map((m) => {
      const st = clipLabel(m);
      return `<button type="button" class="btn sm ev-member" data-open="${m.id}">
        <span class="mono">${esc(fmtHM(m.start_ms))}</span>
        <span>${esc(labelOf(m.type))}</span>
        <span>${esc(st)}</span>
        <span class="ev-member-raw">${esc(rawLabel(m))}</span>
        ${m.clip_duration_ms ? `<span class="num">${esc(fmtDur(m.clip_duration_ms))}</span>` : ""}
      </button>`;
    }).join("")}</div>` : "";
    const overlays = `
      <div class="ev-shot-top">
        <span class="ev-handled-mark ${e.handled ? "done" : "unread"}">${e.handled ? "已处理" : "未处理"}</span>
        <label class="ev-pick-wrap" title="选择事件">
          <input type="checkbox" class="pick" data-pick="${e.id}" ${sel ? "checked" : ""} aria-label="选择事件">
        </label>
      </div>
      <div class="ev-shot-bot">
        <span class="ev-type-pill" title="${esc(typeTitle)}"><i></i>${esc(motionNote)}</span>
        ${coverTagHTML(e)}
        ${ruleName(e) ? `<span class="ev-rule-pill" title="区域规则">${icon("filter")}<span>${esc(ruleName(e))}</span></span>` : ""}
      </div>`;
    return `<div class="ev-card ${e.handled ? "" : "unread"} ${sel ? "sel" : ""}" data-id="${e.id}" style="--type-color:${colorOf(e.type)}">
      ${cardShot(e, overlays)}
      <div class="ev-card-body">
        <div class="ev-card-row1">
          <div class="ev-card-id">
            <span class="ev-lens-name" title="${esc(lensName(e.lens_id))}">${esc(lensName(e.lens_id))}</span>
            <span class="ev-card-time" title="${esc(timeTitle)}">${esc(when)}</span>
            ${faceButtons(e)}
            ${e._n > 1 ? `<button type="button" class="badge ev-group-btn" data-members="${e.id}" title="展开这组事件">组内 ${e._n} 次</button>` : ""}
          </div>
        </div>
        <div class="ev-card-row2">
          <span class="ev-main-state ${mat.cls}" title="${esc(mat.title)}">${esc(mat.text)}</span>
          <span class="ev-main-acts">
            <button type="button" class="btn sm ${rawKept ? "" : "ghost"}" data-card-act="${quickAct}" data-id="${e.id}" title="${esc(quickTitle)}" aria-label="${esc(quickTitle)}">${icon(quickIcon)}<span>${esc(quickLabel)}</span></button>
          </span>
        </div>
      </div>
      ${memberHtml}
    </div>`;
  }

  // 原始录像与事件切片是两个不同的资源：切片指针存在不代表文件还在，
  // 没有切片也不代表原始录像没保存（KJ-R35-007）。
  const RAW_STATE_LABEL = {
    available: "原始录像已保存",
    partial: "原始录像部分保存",
    writing: "原始录像写入中",
    missing: "原始录像缺失",
    blocked: "录像已关闭",
    expired: "原始录像已过期",
    unknown: "原始录像状态未知",
  };
  const RAW_REASON_LABEL = {
    ok: "索引有记录，文件可读",
    partial: "只覆盖了部分要求窗口",
    writing: "正在写入，尚未闭合",
    not_recorded: "没有找到对应录像",
    record_disabled: "录像已关闭",
    policy_not_triggered: "录像策略未触发",
    file_missing: "索引有记录但文件缺失",
    storage_unavailable: "源存储暂不可用",
    expired: "已过期或被容量回收",
    query_failed: "录像索引查询失败",
    clip_only: "仅保留事件短片",
    no_overlap: "事件窗口与可读录像区间没有重叠",
    camera_offline: "摄像头离线期间没有画面",
    unknown: "原因未知",
  };
  // raw_status 只是覆盖分类；raw_media_state/raw_reason_code 说明实际发生了什么（KJ-R58-003）。
  // 顶层字段由同一个 rawMediaContract 写入（KJ-R64-007），coverage 缺失时
  // 仍然给出有类型的答案；未知就是未知，不推断成「没录」。
  function rawStateOf(e) {
    if (e.raw_media_state) return e.raw_media_state;
    const c = e.coverage || {};
    if (c.raw_media_state) return c.raw_media_state;
    if (e.raw_status === "full") return "available";
    if (e.raw_status === "partial") return "partial";
    if (e.raw_status === "pending") return "writing";
    return "unknown";
  }
  function rawReasonOf(e) {
    if (e.raw_reason_code) return e.raw_reason_code;
    const c = e.coverage || {};
    return c.raw_reason_code || "";
  }
  // R65 A3: the evidence level behind the raw state. index_only means the
  // recording index (and file readability) was consulted, not every segment
  // decoded — the wording must say so and never claim a per-frame check.
  function rawEvidenceOf(e) {
    if (e.raw_evidence_level) return e.raw_evidence_level;
    const c = e.coverage || {};
    return c.raw_evidence_level || "";
  }
  // Round 69 (KJ-R69-B): "still writing" is its own state. A freshly created
  // event can carry a raw snapshot that still says none/missing/blocked
  // because the segment has not closed yet (KJ-R65-012); pending_tail_ms /
  // coverage pending / raw writing all mean the index is not final, never 缺失.
  function rawWriting(e) {
    if (!e) return false;
    if (rawStateOf(e) === "writing") return true;
    const c = e.coverage && !e.coverage.historical ? e.coverage : null;
    if (!c) return false;
    return c.status === "pending" || (Number(c.pending_tail_ms) || 0) > 0;
  }
  // Coverage state vocabulary used for wording: writing | unknown | missing |
  // full/partial (playable). missing is reserved for a definite terminal
  // answer, never for a snapshot taken while the tail is still being written.
  function covPhaseOf(e) {
    if (!e) return "unknown";
    const c = e.coverage && !e.coverage.historical ? e.coverage : null;
    if (rawWriting(e)) return "writing";
    if (c && (c.status === "full" || c.status === "partial")) return c.status;
    const st = rawStateOf(e);
    if (st === "unknown" || (c && c.status === "unknown")) return "unknown";
    if (c && c.status === "none") return "missing";
    if (st === "blocked" || st === "expired" || st === "missing") return "missing";
    if (st === "available" || st === "partial") return "partial";
    return "unknown";
  }
  // 跳转原始录像只对真实可信的可播放区间成立：有已保存区间（available_spans）
  // 或服务端给出 first_available_ms 且覆盖状态为 full/partial。写入中、未知、
  // 未索引的区间一律不提供入口（KJ-R69-B）。历史记录没有 coverage 时退回原始状态。
  function covPlayable(e) {
    if (!e) return false;
    const cov = e.coverage && !e.coverage.historical ? e.coverage : null;
    if (!cov) {
      const st = rawStateOf(e);
      return st === "available" || st === "partial";
    }
    const spans = Array.isArray(cov.available_spans) ? cov.available_spans : [];
    if (spans.some((sp) => sp && Number(sp[1]) > Number(sp[0]))) return true;
    return (cov.status === "full" || cov.status === "partial") && Number(cov.first_available_ms) > 0;
  }
  function rawKeptOf(e) {
    return covPlayable(e);
  }
  function rawLabel(e) {
    const st = rawStateOf(e);
    const r = rawReasonOf(e);
    if (st === "blocked") {
      if (r === "record_disabled") return "录像已关闭";
      if (r === "policy_not_triggered") return "当时计划未允许";
      return "原始录像未保留（原因未知）";
    }
    if (st === "unknown") return e.raw_status === "none" ? "原始录像状态未知（索引无对应录像，未验证）" : "原始录像状态未知（未验证）";
    if (RAW_STATE_LABEL[st]) return RAW_STATE_LABEL[st];
    return "原始录像状态未知（未验证）";
  }

  function clipLabel(e) {
    switch (e.clip_state) {
      case "ready": return "短片可播放";
      case "partial": return "短片可播放（节选）";
      case "pending": return "短片生成中";
      case "failed": return "短片生成失败，可重试";
      case "unavailable": return "无可用原始素材，无法生成短片";
      case "blocked": return "未开启录像，未生成短片";
      case "missing": return "短片文件缺失";
      default: return "暂无短片";
    }
  }

  function clipPlayable(e) {
    return e.clip_state === "ready" || e.clip_state === "partial";
  }

  const CLIP_ERROR_LABEL = {
    restart: "服务重启导致生成中断",
    queue_full: "生成队列已满",
    no_anchor: "原始录像段没有覆盖事件触发时刻",
    no_source: "没有可用的原始录像素材",
    cut_failed: "从原始录像截取短片失败",
  };
  function clipErrorText(e) {
    if (!e.clip_error) return "";
    return CLIP_ERROR_LABEL[e.clip_error] || e.clip_error;
  }
  function clipStateText(e) {
    switch (e.clip_state) {
      case "ready": return "可播放";
      case "partial": return "可播放（节选）";
      case "pending": return "正在生成";
      case "failed": return "生成失败";
      case "unavailable": return "无可用源素材";
      case "blocked": return "未开启录像";
      case "missing": return "短片文件缺失";
      default: return "未生成短片";
    }
  }

  // Update one event in the list after a clip state change, keeping the band
  // counts and the active clip_state filter in sync without reloading the page.
  function applyFresh(id, fresh) {
    const idx = state.items.findIndex((x) => x.id === id);
    if (idx < 0) return;
    const old = state.items[idx];
    const oldB = clipBucket(old.clip_state || "none");
    const newB = clipBucket(fresh.clip_state || "none");
    if (state.summary && oldB !== newB) {
      if (typeof state.summary[oldB] === "number") state.summary[oldB] = Math.max(0, state.summary[oldB] - 1);
      if (typeof state.summary[newB] === "number") state.summary[newB] += 1;
    }
    if (!state.clipState || newB === state.clipState) {
      state.items[idx] = { ...old, ...fresh };
    } else {
      state.items.splice(idx, 1);
      state.offset = Math.max(0, state.offset - 1);
      state.total = Math.max(0, state.total - 1);
    }
    renderGrid();
    renderBand();
    $("evCount").textContent = countText();
    persist();
    // A terminal state ends the bounded poll for this event; a still-pending
    // one keeps its own remaining tries (KJ-R51).
    if (thumbStateOf(fresh) !== "pending" && fresh.clip_state !== "pending") pollTries.delete(id);
    ensurePoll();
  }

  // --- snapshot / clip bounded list poll (KJ-R51) ---------------------------
  // A card whose snapshot or clip is still generating updates in place: every
  // 2.5 s read the event once, at most 20 tries per event, and stop at the
  // first terminal state. No page refresh and no unbounded loop.
  const pollTries = new Map();
  let pollTimer = null;
  let pollBusy = false;
  function needsPoll(e) {
    return thumbStateOf(e) === "pending" || e.clip_state === "pending";
  }
  function pendingPollList() {
    const out = [];
    for (const e of state.items) {
      if (!needsPoll(e)) continue;
      if ((pollTries.get(e.id) || 0) >= THUMB_POLL_MAX) continue;
      out.push(e);
    }
    return out;
  }
  function ensurePoll() {
    if (disposed || pollTimer) return;
    if (!pendingPollList().length) return;
    pollTimer = setTimeout(pollTick, THUMB_POLL_MS);
  }
  async function pollTick() {
    pollTimer = null;
    if (disposed || pollBusy) return;
    const list = pendingPollList().slice(0, 4);
    if (!list.length) return;
    pollBusy = true;
    try {
      for (const e of list) {
        if (disposed) return;
        const id = e.id;
        pollTries.set(id, (pollTries.get(id) || 0) + 1);
        let fresh = null;
        // Shared single-flight with the open detail: if the detail refresh is
        // already fetching this id, reuse that request instead of duplicating it.
        try { fresh = await fetchEventShared(id, null); } catch { fresh = null; }
        if (disposed || !fresh) continue;
        const old = state.items.find((x) => x.id === id);
        if (!old) { pollTries.delete(id); continue; }
        if (eventChanged(old, fresh)) applyFresh(id, fresh);
        else if (!needsPoll(fresh)) pollTries.delete(id);
      }
    } finally {
      pollBusy = false;
      if (!disposed) ensurePoll();
    }
  }

  // 今天的事件只显示时分秒；跨天的显示完整日期时间，避免 00:10 被误读。
  const fmtClockLabel = (ms) => (dayKey(ms) === dayKey(Date.now()) ? fmtHM(ms) : fmtT(ms));

  // 本次录像范围：策略要求的窗口（首次发现前 pre 秒 ~ 最后确认后 post 秒）与
  // 索引里实际可读区间的对照。历史事件没有锚点/策略时如实说明未知（KJ-R38-006）。
  function coverageLabel(c) {
    if (c.status === "full") return "完整（可播放）";
    if (c.status === "partial") return "部分覆盖（可播放）";
    if (c.status === "none") return "终态缺失（没有可用录像）";
    if (c.status === "pending") return "写入中，尚待索引闭合";
    return "未知";
  }

  const COVERAGE_GAP_LABEL = {
    pre_roll_missing: "前录缺失",
    post_roll_missing: "收尾缺失",
    recording_gap: "录像中断",
    writing_tail: "收尾写入中",
    camera_offline: "摄像头离线期间没有画面",
  };

  // mode: "" (terminal answer) | "writing" | "unknown" — only the terminal
  // answer is allowed to say 缺失.
  function coverageGapText(g, mode) {
    let label;
    if (mode === "writing") {
      const wl = { pre_roll_missing: "前录待写入", post_roll_missing: "收尾待写入", recording_gap: "录像尚未覆盖", writing_tail: "收尾写入中", camera_offline: "摄像头离线期间没有画面" };
      label = wl[g.reason] || (g.kind === "pending" ? "收尾写入中" : "待写入");
    } else if (mode === "unknown") {
      const ul = { pre_roll_missing: "前录未确认", post_roll_missing: "收尾未确认", recording_gap: "录像区间未确认", writing_tail: "收尾写入中", camera_offline: "摄像头离线期间没有画面" };
      label = ul[g.reason] || (g.kind === "pending" ? "收尾写入中" : "未确认");
    } else {
      label = COVERAGE_GAP_LABEL[g.reason] || (g.kind === "pending" ? "收尾写入中" : "缺失");
    }
    const dur = fmtDur(Math.max(0, (g.to || 0) - (g.from || 0)));
    return `${label} ${fmtClockLabel(g.from)}–${fmtClockLabel(g.to)}（${dur}）`;
  }

  const PRE_STATE_LABEL = {
    satisfied: "满足",
    pending: "待写入",
    missing: "缺失",
    unknown: "未知",
  };

  function anchorQualityText(c) {
    const q = (c && c.anchor_quality) || "";
    if (q === "estimated") return "解码输出时钟推算（非源媒体 PTS）";
    if (q === "legacy") return "旧记录未保存锚点来源";
    if (q === "unavailable") return "无可靠锚点";
    if (q === "media_pts" || q === "source_pts" || q === "media") return "源媒体时间（可信）";
    return "未记录";
  }


  const MEDIA_CHECK_STATE = {
    unverified: "未核验",
    verifying: "核验中",
    passed: "抽查通过",
    partial: "部分核验",
    failed: "发现异常",
    unavailable: "无法核验",
    stale: "已失效",
  };
  const MEDIA_CHECK_ROLE = {
    pre_start: "前录起点", pre_end: "前录终点", event_start: "事件起点",
    event_mid: "事件中段", post_start: "收尾起点", post_end: "收尾终点",
  };
  const MEDIA_CHECK_ERROR = {
    decode_failed: "解码失败",
    no_frame: "没有解出视频帧",
    pts_unverified: "帧时间无法确认",
    time_mismatch: "帧时间与计划位置不符",
    ffmpeg_unavailable: "解码器不可用",
    ffprobe_unavailable: "探测工具不可用",
    timeout: "核验超时",
    canceled: "核验已取消",
    file_missing: "文件已不存在",
    file_changed: "文件在校验期间发生变化",
    not_regular: "不是普通文件",
    outside_root: "文件不在允许的录像目录内",
    no_eligible_segment: "没有可核验的已闭合录像段",
  };

  function mediaCheckBlock(e) {
    const mc = e.media_check || null;
    const st = mc && mc.state ? mc.state : "unverified";
    const label = MEDIA_CHECK_STATE[st] || "未核验";
    const cov = e.coverage && !e.coverage.historical ? e.coverage : null;
    const eligible = (cov && (cov.segments || 0) > 0) ||
      e.raw_status === "full" || e.raw_status === "partial" || e.raw_status === "pending";
    const busy = st === "verifying";
    const lines = [];
    if (mc && mc.checked_at_ms) lines.push(`核验时间 ${fmtT(mc.checked_at_ms)}`);
    if (mc && mc.scope) lines.push(`范围 ${mc.scope === "policy" ? "策略要求窗口" : "事件本体"}`);
    if (mc && (mc.plan_count || mc.attempted)) {
      lines.push(`计划 ${mc.plan_count || 0} 点 · 已尝试 ${mc.attempted || 0} · 解出 ${mc.decoded || 0} · 失败 ${mc.failed || 0} · 未知 ${mc.unknown || 0}${mc.skipped ? ` · 跳过 ${mc.skipped}` : ""}`);
    }
    if (mc && mc.reason_code) lines.push(`原因 ${MEDIA_CHECK_ERROR[mc.reason_code] || mc.reason_code}`);
    if (mc && mc.shadow && mc.shadow.status) {
      lines.push(`Rust 影子 ${mc.shadow.status === "matched" ? "一致" : (mc.shadow.status === "diverged" ? "不一致（以 Go 结果为准）" : "不可用")}`);
    }
    const samples = mc && Array.isArray(mc.samples) ? mc.samples.map((s) => {
      const role = MEDIA_CHECK_ROLE[s.role] || s.role || "";
      const t = s.media_time_ms ? fmtT(s.media_time_ms) : "—";
      const res = s.result === "decoded"
        ? (s.mapping === "estimated" ? "已解出（时间推算）" : "已解出")
        : (s.result === "failed" ? "失败" : (s.result === "unknown" ? "未知" : "跳过"));
      const err = s.error ? `：${MEDIA_CHECK_ERROR[s.error] || s.error}` : "";
      const jump = s.result === "decoded" && Number(s.media_time_ms) > 0
        ? ` <button class="btn xs" data-mc-jump="${Number(s.media_time_ms)}">查看此点</button>` : "";
      return `<li>${esc(role)} · ${esc(res)}${esc(err)} · 媒体时间 ${esc(t)}${jump}</li>`;
    }).join("") : "";
    return `<div class="ev-mediacheck">
      <div class="section-title">录像抽查</div>
      <dl class="kv"><dt>抽查状态</dt><dd data-mc-state>${esc(label)}${mc && mc.stale ? "（事件或索引已变化，需重新核验）" : ""}</dd></dl>
      ${lines.length ? `<div class="hint">${esc(lines.join(" · "))}</div>` : ""}
      ${samples ? `<ul class="hint">${samples}</ul>` : ""}
      ${st === "passed" || st === "partial" ? '<div class="hint">抽查只覆盖列出的采样点，不代表整段录像逐帧无错误；抽查通过也不等于浏览器可直接播放。</div>' : ""}
      ${eligible ? `<button class="btn sm" data-mc-run ${busy ? "disabled" : ""}>${busy ? "正在核验…" : (mc ? "重新核验原始录像" : "核验原始录像")}</button>` : '<span class="hint">没有已闭合可读的录像段可核验。</span>'}
    </div>`;
  }

  function rawIndexText(e) {
    const cov = e.coverage && !e.coverage.historical ? e.coverage : null;
    const st = rawStateOf(e);
    const reason = rawReasonOf(e);
    const rtext = reason && RAW_REASON_LABEL[reason] ? RAW_REASON_LABEL[reason] : "";
    const part = e.raw_status === "partial" && e.raw_coverage_ms ? `（覆盖约 ${fmtDur(e.raw_coverage_ms)}）` : "";
    const idxNote = rawEvidenceOf(e) === "index_only" ? "索引覆盖/文件可读，未逐段验证" : "";
    // KJ-R69-B: while the segment is still closing the snapshot can still
    // say none/missing/blocked (KJ-R65-012). Say "写入中" with the covered
    // amount; never 缺失 / 最终未保存.
    if (rawWriting(e)) {
      const have = Number(cov && cov.covered_ms) || Number(e.raw_coverage_ms) || 0;
      const want = Number(cov && cov.required_ms) || 0;
      return `原始录像写入中，已保存 ${fmtDur(have)} / 目标窗口 ${want > 0 ? fmtDur(want) : "未知"}`;
    }
    if (st === "available") return `原始录像已保存，覆盖事件本体${part}${idxNote ? "；" + idxNote : ""}${rtext ? "；" + rtext : ""}`;
    if (st === "partial") return `原始录像部分保存${part}${idxNote ? "；" + idxNote : ""}${rtext ? "；" + rtext : ""}`;
    // Unknown is its own answer: never dressed up as "no recording".
    if (st === "unknown") return "原始录像状态未知（未验证）";
    if (st === "missing") return `原始录像缺失${rtext ? "（" + rtext + "）" : ""}`;
    if (st === "blocked") return `原始录像未保留（${rtext || "原因未知"}）`;
    if (st === "expired") return `原始录像已过期${rtext ? "（" + rtext + "）" : ""}`;
    if (cov && cov.status === "unknown") return "索引状态未知（未验证）";
    return "原始录像状态未知（未验证）";
  }

  function coverageBlock(e, lastCheckAt) {
    const c = e.coverage;
    if (!c) return "";
    if (c.historical) {
      return `<div class="ev-cover"><div class="section-title">本次录像范围</div>
        <div class="hint">历史策略窗口未知：这条事件记录时还没有保存策略窗口与目标锚点，仅能显示上方「原始录像」状态。</div>
        ${mediaCheckBlock(e)}</div>`;
    }
    const status = c.status || "unknown";
    // KJ-R69-B: writing / unknown are not terminal answers. While the segment
    // is still closing, the raw snapshot can still say none/missing/blocked
    // (KJ-R65-012) — that snapshot is stale by construction, so no 缺失 /
    // 未保存 / 未保留 wording in this block until a definite terminal state.
    const writing = rawWriting(e);
    const phase = covPhaseOf(e);
    const unknown = !writing && phase === "unknown";
    const statusKnown = !writing && !unknown && status !== "unknown";
    const missing = (c.missing || []).map(([a, b]) => `${fmtClockLabel(a)}–${fmtClockLabel(b)}`).join("、");
    const reqKnown = !!(c.required_from_ms && c.required_to_ms && c.required_ms > 0);
    const req = reqKnown
      ? `${fmtT(c.required_from_ms)} – ${fmtClockLabel(c.required_to_ms)}（前录 ${Math.round((c.policy_pre_ms || 0) / 1000)} 秒 + 目标 + 收尾 ${Math.round((c.policy_post_ms || 0) / 1000)} 秒）`
      : "未知";
    const unrecoverable = c.unrecoverable_ms || 0;
    const pendingTail = c.pending_tail_ms || 0;
    const gapMode = writing ? "writing" : (unknown ? "unknown" : "");
    const gapTexts = (c.gaps || []).map((g) => coverageGapText(g, gapMode));
    const gapSummary = [];
    if (writing) {
      if (unrecoverable > 0) gapSummary.push(`尚未覆盖 ${fmtDur(unrecoverable)}`);
      if (pendingTail > 0) gapSummary.push(`收尾写入中 ${fmtDur(pendingTail)}`);
    } else if (statusKnown) {
      if (unrecoverable > 0) gapSummary.push(`已缺失 ${fmtDur(unrecoverable)}`);
      if (pendingTail > 0) gapSummary.push(`收尾写入中 ${fmtDur(pendingTail)}`);
    }
    const coveredMs = Number(c.covered_ms) || Number(e.raw_coverage_ms) || 0;
    const requiredMs = Number(c.required_ms) || 0;
    const checkAt = lastCheckAt ? fmtHMS(lastCheckAt) : "";
    let cover;
    if (writing) {
      cover = `原始录像写入中，已保存 ${fmtDur(coveredMs)} / 目标窗口 ${requiredMs > 0 ? fmtDur(requiredMs) : "未知"}` +
        (gapSummary.length ? `（${gapSummary.join(" · ")}）` : "") +
        (checkAt ? `；最近检查 ${checkAt}` : "");
    } else if (statusKnown && reqKnown) {
      cover = `${coverageLabel(c)}，约 ${fmtDur(coveredMs)} / ${fmtDur(requiredMs)}${gapSummary.length ? "（" + gapSummary.join(" · ") + "）" : ""}${c.segments ? `（${c.segments} 个录像段，重叠不重复计）` : ""}`;
    } else if (unknown) {
      cover = `未知（未验证）${checkAt ? `；最近检查 ${checkAt}` : ""}`;
    } else {
      cover = coverageLabel(c);
    }
    const spans = (c.available_spans || []).slice(0, 4).map(([a, b]) => `${fmtClockLabel(a)}–${fmtClockLabel(b)}`).join("、");
    const preRequired = reqKnown && (Number(c.policy_pre_ms) || 0) > 0;
    const preState = c.pre_state || (c.pre_ok ? "satisfied" : ((Number(c.pre_missing_ms) || 0) > 0 ? "missing" : "unknown"));
    let preText = "未知";
    if (!preRequired) preText = "不要求前录";
    else if (writing) {
      if (preState === "satisfied") preText = "满足";
      else if (preState === "pending") preText = `待写入 ${fmtDur(c.pre_pending_ms || 0)}`;
      else if (preState === "missing") preText = "待写入（前录尚未闭合）";
      else preText = "待写入";
    } else if (unknown) preText = "未知";
    else if (preState === "satisfied") preText = "满足";
    else if (preState === "pending") preText = `待写入 ${fmtDur(c.pre_pending_ms || 0)}`;
    else if (preState === "missing") preText = `缺失 ${fmtDur(c.pre_missing_ms || 0)}`;
    const firstSeen = c.first_seen_ms || e.first_seen_ms;
    const lastConfirm = c.last_confirm_ms || e.last_confirm_ms;
    // R65 A3: the event body and the policy pre/post windows are separate
    // claims. Pre-roll has a server-computed saved amount (full merged
    // intervals); the post window is derived from the bounded available spans
    // and labelled as such, so neither reads as "the whole event is covered".
    const preSavedMs = Number(c.pre_saved_ms) || 0;
    const postRequired = Number(c.policy_post_ms) > 0;
    let postText = "未知";
    if (!postRequired) postText = "不要求后录";
    else if (writing) {
      if (reqKnown) {
        const postFrom = Number(lastConfirm) || 0;
        const postTo = Number(c.required_to_ms) || 0;
        let got = 0;
        for (const sp of (c.available_spans || [])) {
          const x = Math.max(Number(sp[0]) || 0, postFrom);
          const y = Math.min(Number(sp[1]) || 0, postTo);
          if (y > x) got += y - x;
        }
        const need = Math.max(0, postTo - postFrom);
        postText = `要求 ${fmtDur(need)}，可用区间覆盖约 ${fmtDur(got)}` + (need > 0 && got >= need ? "（满足）" : "（写入中，尚未闭合）");
      } else postText = "写入中";
    } else if (unknown) postText = "未知";
    else if (reqKnown && statusKnown) {
      const postFrom = Number(lastConfirm) || 0;
      const postTo = Number(c.required_to_ms) || 0;
      let got = 0;
      for (const sp of (c.available_spans || [])) {
        const x = Math.max(Number(sp[0]) || 0, postFrom);
        const y = Math.min(Number(sp[1]) || 0, postTo);
        if (y > x) got += y - x;
      }
      const need = Math.max(0, postTo - postFrom);
      postText = `要求 ${fmtDur(need)}，可用区间覆盖约 ${fmtDur(got)}` + (need > 0 && got >= need ? "（满足）" : got > 0 ? "（不完整）" : "（未保存）");
    }
    const evidence = c.evidence === "index_only"
      ? "仅录像索引区间（未逐帧解码验证；可点下方「核验原始录像」抽查）"
      : (c.evidence === "unknown" ? "未知（索引查询失败）" : (c.evidence || "未记录"));
    const anchorNote = c.anchor_reason || "";
    const preSeconds = Math.round((c.policy_pre_ms || 0) / 1000);
    const postSeconds = Math.round((c.policy_post_ms || 0) / 1000);
    const detailWord = writing ? "写入" : (unknown ? "未确认" : "缺失");
    const gapLabel = writing ? "写入/未覆盖" : (unknown ? "未确认区间" : "缺失/写入");
    return `<div class="ev-cover"><div class="section-title">本次录像范围</div>
      <dl class="kv">
        <dt>要求窗口</dt><dd>${esc(req)}</dd>
        <dt>实际覆盖</dt><dd>${esc(cover)}</dd>
        <dt>首次有效发现</dt><dd>${firstSeen ? fmtT(firstSeen) : "—"}</dd>
        <dt>首次确认</dt><dd>${e.confirm_ms ? fmtT(e.confirm_ms) : (firstSeen ? "同首次发现（或未记录）" : "—")}</dd>
        <dt>最后确认</dt><dd>${lastConfirm ? fmtT(lastConfirm) : "—"}</dd>
        <dt>原始录像（事件本体）</dt><dd>${esc(rawIndexText(e))}</dd>
        <dt>前录（按策略，要求前 ${preSeconds} 秒）</dt><dd>${esc(preText)}${preSavedMs > 0 ? `；已保存 ${esc(fmtDur(preSavedMs))}` : ""}</dd>
        ${postRequired ? `<dt>后录（按策略，要求后 ${postSeconds} 秒）</dt><dd>${esc(postText)}</dd>` : ""}
        ${spans ? `<dt>可用区间</dt><dd>${esc(spans)}</dd>` : ""}
      </dl>
      <details class="ev-cover-more">
        <summary>技术细节（锚点来源、证据等级与${detailWord}区间）</summary>
        <dl class="kv">
          <dt>锚点来源</dt><dd>${esc(anchorQualityText(c))}${anchorNote ? `：${esc(anchorNote)}` : ""}</dd>
          <dt>证据等级</dt><dd>${esc(evidence)}</dd>
          ${gapTexts.length ? `<dt>${gapLabel}</dt><dd>${esc(gapTexts.slice(0, 8).join("；"))}${(c.gap_details_truncated || (c.gaps || []).length > 8) ? "（仅显示前 8 处）" : ""}</dd>` : ""}
          ${missing && statusKnown ? `<dt>缺失区间</dt><dd>${esc(missing)}${c.missing_truncated ? "（仅显示前 8 处）" : ""}</dd>` : ""}
          ${c.reason && !writing && !unknown ? `<dt>说明</dt><dd>${esc(c.reason)}</dd>` : ""}
        </dl>
      </details>
      ${mediaCheckBlock(e)}
      <div class="hint">「实际覆盖」按要求窗口（首次有效发现前 ${preSeconds} 秒 + 目标 + 最后确认后 ${postSeconds} 秒）对照已闭合可读录像段；待写入与收尾写入中不等于已覆盖。首次发现若为推算时间（解码输出时钟），不能当作源媒体 PTS；「索引有记录」不等于逐帧解码验证，抽查只覆盖列出的采样点。</div></div>`;
  }

  // Always renders the whole list from state.items. Re-rendering everything is
  // the only way group() can merge a run that straddles a page boundary, and
  // it also guarantees the skeleton placeholders are replaced on the first page
  // instead of being appended to.
  function renderGrid() {
    // A 30 day range otherwise reads as one continuous scroll of "08:15",
    // so stamp a separator the moment the calendar day changes.
    const now = Date.now();
    let day = null;
    const html = [];
    for (const e of group(state.items)) {
      const key = dayKey(e._last || e.start_ms);
      if (key !== day) {
        day = key;
        html.push(`<div class="ev-day"><span>${esc(fmtDayLabel(e.start_ms, now))}</span></div>`);
      }
      html.push(card(e));
    }
    grid.innerHTML = html.join("") || emptyState({
      icon: "events",
      title: "没有匹配的事件",
      desc: "试试放宽时间范围，或清除镜头 / 状态 / 搜索等筛选条件。",
      actionHtml: `<button type="button" class="btn sm" data-ev-reset>清除全部筛选</button>`,
    });
    bindCards();
    updateBatchBar();
  }

  function bindCards() {
    const resetBtn = grid.querySelector("[data-ev-reset]");
    if (resetBtn) resetBtn.onclick = () => clearFilters(true);
    grid.querySelectorAll(".ev-card").forEach((n) => {
      n.onclick = (ev) => {
        if (ev.target.closest("[data-pick], .ev-pick-wrap")) return;
        openDetail(Number(n.dataset.id));
      };
      const pick = n.querySelector("[data-pick]");
      if (pick) pick.onchange = () => {
        const id = Number(pick.dataset.pick);
        if (pick.checked) state.selected.add(id); else state.selected.delete(id);
        n.classList.toggle("sel", pick.checked);
        updateBatchBar();
      };
    });
    grid.querySelectorAll("[data-members]").forEach((b) => {
      b.onclick = (ev) => {
        ev.stopPropagation();
        const card = b.closest(".ev-card");
        const list = card && card.querySelector(".ev-members");
        if (list) list.hidden = !list.hidden;
      };
    });
    grid.querySelectorAll("[data-open]").forEach((b) => {
      b.onclick = (ev) => {
        ev.stopPropagation();
        openDetail(Number(b.dataset.open));
      };
    });
    // A recognised face is the strongest filter there is ("show me everyone
    // called 奶奶"), so the badge on the card doubles as the entry point.
    grid.querySelectorAll(".ev-face-btn").forEach((b) => {
      b.onclick = (ev) => {
        ev.stopPropagation();
        setPerson(Number(b.dataset.person), b.dataset.name || "");
      };
    });
    grid.querySelectorAll("[data-card-act]").forEach((b) => {
      b.onclick = (ev) => {
        ev.stopPropagation();
        const id = Number(b.dataset.id);
        const act = b.dataset.cardAct;
        if (act === "jump") {
          const e = state.items.find((x) => x.id === id);
          if (e) jumpRaw(e, e.start_ms);
          return;
        }
        if (act === "retry") { openDetail(id, { retry: true }); return; }
        if (act === "thumb") { openDetail(id, { thumb: true }); return; }
        openDetail(id);
      };
    });
  }

  function jumpRaw(e, at) {
    // The playback view only keeps the event context when its clock is within
    // 1 s of the saved start (playback.js mount check). A pre-roll jump lands
    // seconds before the event start and a partial-coverage body jump lands on
    // the first available span, so save the actual anchor we are navigating to
    // — otherwise the source bar and "返回事件" vanish right after the jump.
    const anchor = at > 0 ? at : e.start_ms;
    saveEventSource({ id: e.id, type: e.type, lens: e.lens_id, start: anchor, end: e.end_ms, clip: clipPlayable(e) }, S.user);
    persist();
    navigate("/playback", { lens: e.lens_id, day: dayKey(at), t: String(at) });
  }

  // loadPersons fills the dropdown with the people who actually have a stored
  // face; an empty library leaves just "全部人物" rather than a list of names
  // that can never match.
  async function loadPersons() {
    const sel = $("evPerson");
    if (!sel) return;
    try {
      const res = await api("/api/persons", routeSignal ? { signal: routeSignal } : {});
      // C1 (KJ-R69): a cancelled or stale persons read must not populate the
      // filter; a person filter restored from saved state that no longer
      // exists must not silently keep narrowing the list.
      if (disposed || (routeSignal && routeSignal.aborted)) return;
      const rows = (res.persons || []).filter((p) => (p.face_count || 0) > 0);
      sel.insertAdjacentHTML("beforeend", rows
        .map((p) => `<option value="${p.id}">${esc(p.name)}</option>`)
        .join(""));
      if (state.person && !rows.some((p) => String(p.id) === String(state.person))) {
        state.person = 0;
        state.personName = "";
        const chip = $("evPersonChip");
        if (chip) chip.classList.add("hide");
        const pn = $("evPersonName");
        if (pn) pn.textContent = "";
        persist();
        sel.value = "";
        load(true);
        return;
      }
      sel.value = String(state.person || "");
    } catch {
      // Clicking a name on a card still filters, so a failed fetch is not fatal.
    }
  }

  function setPerson(id, name) {
    state.person = id || 0;
    state.personName = id ? (name || "") : "";
    const sel = $("evPerson");
    if (sel) sel.value = String(state.person || "");
    const chip = $("evPersonChip");
    if (chip) chip.classList.toggle("hide", !state.person);
    const pn = $("evPersonName");
    if (pn) pn.textContent = state.personName;
    updateFilterBadge();
    load(true);
  }

  function updateBatchBar() {
    const n = state.selected.size;
    const bar = $("evBatch");
    if (bar) bar.classList.toggle("hide", n === 0);
    const c = $("evSelCount");
    if (c) c.textContent = `已选 ${n} 条`;
  }

  async function openDetail(id, opts = {}) {
    // One controller for everything that happens inside the drawer (KJ-R56-004):
    // a single timer, a single in-flight request, a generation token so stale
    // responses are discarded, and in-place patches that never replace the
    // video element for coverage/thumbnail-only updates.
    const ctl = {
      id, closed: false, current: null, timer: null, timerGen: 0,
      inFlight: false, abort: null, tries: 0, startedAt: 0, stopped: "",
      retryBusy: false, retryAt: 0, retryMsg: "",
      thumbBusy: false, thumbAt: 0, thumbMsg: "", thumbCdTimer: null,
      pollLimit: 60, pollMaxMS: 300000,
      mcBusy: false, mcMsg: "",
      // Round 68 (KJ-R67-007): one bounded retry for a 404 on the detail read.
      retryCount: 0, retryTimer: 0, requestId: "", finalStatus: 0,
      // Round 69 (KJ-R69-B): coverage freshness + manual refresh state.
      lastOkAt: 0, lastCheckAt: 0, refreshBusy: false, pollErr: "",
      // Round 70: active detail tab (overview | cover | diag).
      tab: ["overview", "cover", "diag"].includes(opts.tab) ? opts.tab : "overview",
    };
    // Round 70: the long modal became a wide right slide-over (620px, full-height
    // sheet on mobile) mounted inside #modalHost by the shared drawer primitive.
    const m = drawer({
      title: "事件", html: `<div class="spin-row">加载中…</div>`,
      width: 620, fullMobile: true,
      onClose: () => {
        ctl.closed = true;
        ctl.timerGen++;
        stopPoll();
        clearThumbTimer();
        if (ctl.abort) { try { ctl.abort.abort(); } catch (_) { /* ignore */ } ctl.abort = null; }
        if (ctl.retryTimer) { clearTimeout(ctl.retryTimer); ctl.retryTimer = 0; }
      },
    });

    function clearThumbTimer() {
      if (ctl.thumbCdTimer) { clearTimeout(ctl.thumbCdTimer); ctl.thumbCdTimer = null; }
    }
    function stopPoll() {
      if (ctl.timer) { clearTimeout(ctl.timer); ctl.timer = null; }
      if (typeof stopCoverPoll === "function") stopCoverPoll();
    }
    function fetchDetail(signal) {
      // Shared single-flight: the list pollTick may already be fetching this
      // same id, so the detail refresh rides that request instead of issuing
      // a duplicate (one GET /api/events/{id} per id at a time).
      return fetchEventShared(id, signal || null);
    }

    // The clip player (also reused when a pending clip becomes ready while the
    // detail is open — the modal is updated in place, never closed/reopened).
    function attachVideo(scope) {
      const v = scope.querySelector("#evClipVideo");
      if (!v) return;
      const status = () => scope.querySelector("#evClipPlayState");
      const setStatus = (t) => { const s = status(); if (s) s.textContent = t; };
      let compat = false;
      let started = false;
      v.onwaiting = () => { if (!started) setStatus("短片加载中，等待首帧…"); };
      v.onloadeddata = () => { if (!started) setStatus("已收到短片数据，准备播放"); };
      v.onplaying = () => { started = true; setStatus("短片正在播放"); };
      v.onerror = () => {
        started = false;
        if (!compat) {
          compat = true;
          setStatus("浏览器不支持原始编码，正在转码为 H.264 兼容播放…");
          v.src = mediaURL(`/api/events/${id}/clip?codec=h264&h=720`);
          v.load();
          const p = v.play();
          if (p && p.catch) p.catch(() => {});
          return;
        }
        setStatus("短片无法在此浏览器播放，可尝试「下载短片」。");
      };
    }

    function clipSig(e) {
      return [e.clip_state, e.clip_error, e.clip_path, e.clip_bytes, e.clip_duration_ms,
        e.clip_width, e.clip_height, e.clip_codec, e.clip_actual_from_ms, e.clip_actual_to_ms].join("|");
    }
    // The writing tail is an independent dimension: a mixed partial/none
    // result can still have pending_tail_ms > 0 after clip and snapshot are
    // ready (KJ-R55-004).
    function coveragePending(e) {
      const c = e && e.coverage;
      if (!c || c.historical) return false;
      return (Number(c.pending_tail_ms) || 0) > 0 || c.status === "pending";
    }
    function needsDetailPoll(e) {
      if (!e) return false;
      const cov = e.coverage && !e.coverage.historical ? e.coverage : null;
      return e.clip_state === "pending" || thumbStateOf(e) === "pending"
        || coveragePending(e) || rawStateOf(e) === "writing"
        || (!!cov && cov.status === "unknown");
    }
    function covWrapHTML(e) {
      // Round 69 (KJ-R69-B): the refresh entry is always reachable (coverage
      // can change after the last poll), and a failed refresh keeps the last
      // trustworthy result while flagging that it may be stale. A network/DB
      // error never turns into "no recording" wording.
      const stale = ctl.lastOkAt
        ? `状态可能已过期（最后成功 ${fmtHMS(ctl.lastOkAt)}）`
        : "状态可能已过期";
      const note = ctl.stopped
        ? `<div class="hint" data-poll-note>${esc(ctl.stopped)}；${esc(stale)}</div>`
        : (ctl.pollErr ? `<div class="hint" data-poll-note>${esc(stale)}</div>` : "");
      const checkAt = ctl.lastCheckAt ? `最近检查 ${fmtHMS(ctl.lastCheckAt)}` : "";
      return coverageBlock(e, ctl.lastCheckAt)
        + `<div class="hint ev-cov-act" data-cov-refresh-row><button class="btn sm" data-cov-refresh${ctl.refreshBusy ? " disabled" : ""}>${ctl.refreshBusy ? "刷新中…" : "刷新录像状态"}</button> <span class="faint" data-last-check>${esc(checkAt)}</span></div>`
        + note;
    }
    function bindCoverageNote() {
      const btn = m.body.querySelector("[data-cov-refresh]");
      if (btn) btn.onclick = () => refreshDetailNow();
      const mc = m.body.querySelector("[data-mc-run]");
      if (mc) mc.onclick = doMediaCheck;
      m.body.querySelectorAll("[data-mc-jump]").forEach((b) => {
        b.onclick = () => {
          const cur = ctl.current;
          const at = Number(b.dataset.mcJump);
          if (cur && at > 0) jumpRaw(cur, at);
        };
      });
    }
    // Round 70: read/retry diagnostics shown in the 诊断 tab. Request id and the
    // bounded 404 retry count (KJ-R67-007) stay visible instead of only living in
    // window.__evDetailDiag.
    function readDiagHTML() {
      const bits = [];
      bits.push(`读取状态：${ctl.finalStatus ? ctl.finalStatus : "—"}`);
      bits.push(`404 自动重试：${ctl.retryCount} 次（上限 1 次）`);
      bits.push(`请求 ID：${ctl.requestId ? esc(ctl.requestId) : "—"}`);
      if (ctl.lastOkAt) bits.push(`最后成功：${fmtHMS(ctl.lastOkAt)}`);
      if (ctl.lastCheckAt) bits.push(`最后检查：${fmtHMS(ctl.lastCheckAt)}`);
      return `<span class="hint ev-read-diag">${bits.join(" · ")}</span>`;
    }
    // Coverage-only / snapshot-only / info updates patch their own regions;
    // the video element, playback state, focus and scroll stay intact.
    function refreshCoverage(e) {
      const wrap = m.body.querySelector("[data-cov-wrap]");
      if (wrap) { wrap.innerHTML = covWrapHTML(e); bindCoverageNote(); }
      const raw = m.body.querySelector("[data-raw-val]");
      if (raw) raw.textContent = rawIndexText(e);
      const mh = m.body.querySelector("[data-media-hint]");
      if (mh) mh.innerHTML = mediaHintHTML(e);
      const rd = m.body.querySelector("[data-read-diag]");
      if (rd) rd.innerHTML = readDiagHTML();
      refreshJumpPre(e);
      refreshJumpBody(e);
    }
    // Only a readable, trustworthy stored pre-roll gets a jump button. The
    // handler reads the latest controller state at click time, so a later
    // coverage refresh can never leave a stale target behind.
    // A saved pre-roll jump exists only when the readable index really
    // intersects [required_from, first_seen) (KJ-R57-002). The backend
    // pre_saved_* fields come from the full merged intervals, never from the
    // truncated span list; older servers fall back to intersecting spans.
    function preJumpInfo(e) {
      const cov = e && e.coverage && !e.coverage.historical ? e.coverage : null;
      if (!cov) return null;
      // KJ-R69-B: never jump into an unindexed region. A pending/writing
      // tail with no saved span gets no button; a server-confirmed saved
      // pre-roll (pre_saved_ms + pre_saved_from_ms) still counts as saved.
      if (!covPlayable(e) && !(Number(cov.pre_saved_ms) > 0 && Number(cov.pre_saved_from_ms) > 0)) return null;
      if (!(Number(cov.policy_pre_ms) > 0)) return null;
      const firstSeen = Number(cov.first_seen_ms) || Number(e.first_seen_ms) || 0;
      const reqFrom = Number(cov.required_from_ms) || 0;
      let from = Number(cov.pre_saved_from_ms) || 0;
      let total = Number(cov.pre_saved_ms) || 0;
      if (!from && firstSeen && reqFrom && Array.isArray(cov.available_spans)) {
        for (const [a, b] of cov.available_spans) {
          const x = Math.max(Number(a) || 0, reqFrom);
          const y = Math.min(Number(b) || 0, firstSeen);
          if (y > x) { if (!from || x < from) from = x; total += y - x; }
        }
      }
      if (!from || from <= 0 || !total) return null;
      // R65 A3: raw partial/missing still gets a pre-roll jump when a real
      // saved span exists. Anchor/pre-state being unknown only downgrades the
      // label; it never invents a target.
      if (cov.anchor_quality === "unavailable" || cov.pre_state === "unknown") {
        return { at: from, label: "从已保存的前录播放（按可用区间）", mode: "partial", why: "前录状态/锚点未知，只按已保存的可用区间跳转" };
      }
      const estimated = cov.anchor_quality === "estimated" || cov.anchor_quality === "legacy";
      if (cov.pre_state === "satisfied" && from <= reqFrom + 500) {
        return { at: from, label: "从已保存的前录播放", mode: "full", why: estimated ? "跳到已保存的前录起点（按推算时间定位）" : "跳到已保存的前录起点" };
      }
      return { at: from, label: "从已保存的前录播放（前录不完整）", mode: "partial", why: "只跳到已保存的部分，前录不完整" };
    }
    function preStartOf(e) {
      const info = preJumpInfo(e);
      return info ? info.at : 0;
    }
    function refreshJumpPre(e) {
      const info = preJumpInfo(e);
      const bar = m.body.querySelector(".ev-quick-bar");
      if (!bar) return;
      let jp = bar.querySelector('[data-act="jump-pre"]');
      if (info && !jp) {
        jp = document.createElement("button");
        jp.type = "button";
        jp.className = "btn sm"; jp.dataset.act = "jump-pre";
        const del = bar.querySelector('[data-act="del"]');
        if (del) bar.insertBefore(jp, del); else bar.appendChild(jp);
      } else if (!info && jp) {
        jp.remove();
        return;
      }
      if (!info) return;
      jp.textContent = info.label;
      jp.title = info.why || (info.mode === "full" ? "跳到已保存的前录起点" : "只跳到已保存的部分，前录不完整");
      jp.onclick = () => {
        const cur = ctl.current;
        const now = preJumpInfo(cur);
        if (!cur || !now) return;
        m.close();
        jumpRaw(cur, now.at);
      };
    }
    // One bounded, read-only original-recording verification (KJ-R57-001).
    // The video element is never rebuilt: only the coverage/check regions and
    // footer entries are patched in place.
    async function doMediaCheck() {
      if (ctl.mcBusy || ctl.closed) return;
      ctl.mcBusy = true;
      ctl.mcMsg = "";
      if (ctl.current) refreshCoverage(ctl.current);
      let errText = "";
      try {
        await api(`/api/events/${id}/media-check`, { method: "POST" });
      } catch (err) {
        errText = (err && err.message) || "核验请求失败";
      }
      ctl.mcBusy = false;
      if (ctl.closed) return;
      let fresh = null;
      try { fresh = await fetchDetail(); } catch (_) { /* keep current */ }
      if (ctl.closed) return;
      if (errText) {
        ctl.mcMsg = errText;
        toast(errText, "err");
      }
      if (fresh) {
        applyFresh(id, fresh);
        if (ctl.current && clipSig(ctl.current) === clipSig(fresh)) {
          ctl.current = fresh;
          refreshCoverage(fresh);
          refreshFoot(fresh);
          if (ctl.mcMsg) toast(ctl.mcMsg, "warn");
        } else {
          paint(fresh);
        }
      } else if (ctl.current) {
        refreshCoverage(ctl.current);
      }
    }

    async function refreshDetailNow() {
      if (ctl.closed || ctl.refreshBusy) return;
      stopPoll();
      const gen = ++ctl.timerGen;
      if (ctl.abort) { try { ctl.abort.abort(); } catch (_) { /* ignore */ } }
      const ac = new AbortController();
      ctl.abort = ac;
      ctl.inFlight = true;
      ctl.refreshBusy = true;
      ctl.pollErr = "";
      if (ctl.current) refreshCoverage(ctl.current);
      let fresh = null;
      let err = null;
      try { fresh = await fetchDetail(ac.signal); } catch (e) { err = e; }
      // Only the request that still owns the slot may clear it: a newer
      // refresh/loadInitial has already replaced ctl.abort and set inFlight.
      if (ctl.abort === ac) { ctl.abort = null; ctl.inFlight = false; }
      ctl.refreshBusy = false;
      if (ctl.closed || gen !== ctl.timerGen) return;
      ctl.lastCheckAt = Date.now();
      if (err || !fresh) {
        if (isCanceledError(err)) {
          if (ctl.current) refreshCoverage(ctl.current);
          ensurePoll();
          return;
        }
        const st = (err && err.status) || 0;
        ctl.stopped = st === 404
          ? "刷新失败：事件暂时不可用"
          : "刷新失败：" + ((err && err.message) || "请求失败");
        if (ctl.current) refreshCoverage(ctl.current);
        if (st !== 404) ensurePoll();
        return;
      }
      ctl.stopped = "";
      ctl.pollErr = "";
      ctl.lastOkAt = ctl.lastCheckAt;
      ctl.tries = 0;
      ctl.startedAt = Date.now();
      applyFresh(id, fresh);
      const cur = ctl.current;
      if (!cur) { paint(fresh); return; }
      if (clipSig(cur) !== clipSig(fresh)) { paint(fresh); return; }
      ctl.current = fresh;
      refreshThumb(fresh);
      refreshCoverage(fresh);
      refreshRetryInfo(fresh);
      refreshFoot(fresh);
      ensurePoll();
    }

    // A snapshot-only change (clip still pending) swaps the cover box and the
    // snapshot action block in place. It must never rebuild a <video>.
    function refreshThumb(e) {
      const mediaEl = m.body.querySelector(".ev-media");
      if (mediaEl && !clipPlayable(e)) {
        const oldShot = mediaEl.querySelector(".ev-shot");
        if (oldShot) oldShot.outerHTML = snapBlock(e);
      }
      const info = m.body.querySelector("[data-thumb-info]");
      if (info) info.textContent = thumbLineOf(e);
      // The cover cell stays visible while the clip video plays, so a
      // reselected cover is observable without rebuilding the video element.
      const cell = m.body.querySelector("[data-cover-cell]");
      if (cell) cell.innerHTML = coverCellHTML(e);
      refreshThumbAct(e);
    }
    function refreshThumbAct(e) {
      const act = m.body.querySelector("[data-thumb-act]");
      if (act) { act.outerHTML = thumbRepairBlock(e); bindThumbAct(); }
    }

    function bindThumbAct() {
      const tb = m.body.querySelector("#evThumbRetry");
      if (tb) tb.onclick = () => doThumbRepair("anchor");
      const rb = m.body.querySelector("#evThumbRepresentative");
      if (rb) rb.onclick = () => doThumbRepair("representative");
      const sb = m.body.querySelector("#evThumbReselect");
      if (sb) sb.onclick = () => startCoverWorkbench();
      bindCoverWorkbench();
    }

    // ---- 封面候选工作台 (KJ-R60-001/002/003) ------------------------------
    // 只读提取候选帧、用户明确选择后才 CAS 应用；旧封面在应用前一直可读，
    // 应用后可在有限时间内撤销。不自动解码列表/SSE，不重建正在播放的视频。
    function coverReasonText(code) {
      const map = {
        no_eligible_segment: "没有可用的原始录像或短片片段",
        no_readable_segment: "原始录像文件不可读",
        too_many_candidates: "候选过多",
        busy: "已有任务在进行",
        timeout: "处理超时",
        canceled: "已取消",
        extract_failed: "取帧失败",
        decode_failed: "解码失败",
        no_usable_frames: "没有可用的候选帧",
        helper_unavailable: "评分辅助程序不可用",
        no_media: "没有可用的媒体源",
      };
      return map[code] || code || "未知原因";
    }
    function coverTimeText(c) {
      const rel = Number(c.relative_offset_ms) || 0;
      const kind = String(c.source_kind || "");
      const root = String(c.root_alias || "");
      let src = "原始录像";
      if (kind.indexOf("clip") === 0 || root === "clip") src = "事件短片";
      else if (root === "archive") src = "归档录像";
      const q = c.time_quality === "estimated" ? "（时间推算）" : (c.time_quality === "unknown" ? "（时间未证实）" : "");
      const relTxt = rel >= 0 ? `+${(rel / 1000).toFixed(1)}s` : `${(rel / 1000).toFixed(1)}s`;
      return `${src} · 片段内 ${relTxt}${q}`;
    }
    function coverQualityText(c) {
      const m = { motion_confirmed: "已确认运动（候选帧自身）", trigger_visible: "触发时刻可见画面", target_present: "检测记录邻近（画面未验证）", motion_nearby: "局部运动证据（启发式）", representative: "代表画面（非触发时刻）", unverified: "内容未验证", no_target: "未确认目标" };
      const p = c.present === "current" ? "局部证据偏向当前帧" : (c.present === "previous" ? "局部证据偏向前一帧" : "主体位置不确定");
      return `${m[c.quality] || c.quality || "未验证"} · ${p}`;
    }
    function coverWorkbenchHTML() {
      if (!ctl.covJob) return "";
      const j = ctl.covJob;
      if (j.state === "queued" || j.state === "running") {
        return `<div class="ev-cover-wb" data-cover-wb><div class="hint">正在从该事件的原始录像/短片寻找运动画面…（旧封面保持不变）</div></div>`;
      }
      if (j.state !== "ready") {
        return `<div class="ev-cover-wb" data-cover-wb><div class="hint">未找到候选画面：${esc(coverReasonText(j.reason_code))}。旧封面保持不变。</div><button class="btn sm" data-cov-close>关闭</button></div>`;
      }
      const cs = j.candidates || [];
      if (!cs.length) {
        return `<div class="ev-cover-wb" data-cover-wb><div class="hint">没有提取到可用候选帧，旧封面保持不变。</div><button class="btn sm" data-cov-close>关闭</button></div>`;
      }
      const cards = cs.map((c) => {
        const idx = c.index;
        const src = mediaURL(`/api/events/${id}/cover-candidates/${encodeURIComponent(j.job_id)}/frames/${idx}`);
        const rec = c.recommended || j.recommended === idx;
        return `<div class="ev-cov-cand" data-cov-idx="${idx}">
          <img src="${src}" alt="候选画面 ${idx + 1}" loading="lazy" onerror="this.replaceWith(Object.assign(document.createElement('span'),{className:'hint',textContent:'候选帧加载失败'}))">
          <div class="ev-cov-meta"><b>${idx + 1}${rec ? " · 推荐" : ""}</b><span class="hint">${esc(coverTimeText(c))}</span><span class="hint">${esc(coverQualityText(c))}</span></div>
          <button class="btn sm" data-cov-apply="${idx}" ${ctl.covBusy ? "disabled" : ""}>设为事件封面</button>
        </div>`;
      }).join("");
      const applied = j.applied_index >= 0 ? `<div class="hint">已应用候选 ${j.applied_index + 1}${j.undo_until_ms > Date.now() ? "，可在倒计时内撤销" : ""}</div>` : "";
      const undo = (j.applied_index >= 0 && j.undo_until_ms > Date.now())
        ? `<button class="btn sm" data-cov-undo ${ctl.covBusy ? "disabled" : ""}>撤销更换</button>` : "";
      return `<div class="ev-cover-wb" data-cover-wb><div class="ev-cov-grid">${cards}</div>${applied}${ctl.covMsg ? `<div class="hint">${esc(ctl.covMsg)}</div>` : ""}<div class="ev-cov-act">${undo}<button class="btn sm" data-cov-close>关闭候选</button></div></div>`;
    }
    function bindCoverWorkbench() {
      const wb = m.body.querySelector("[data-cover-wb]");
      if (!wb) return;
      wb.querySelectorAll("[data-cov-apply]").forEach((b) => {
        b.onclick = () => applyCoverCandidate(Number(b.dataset.covApply));
      });
      const ub = wb.querySelector("[data-cov-undo]");
      if (ub) ub.onclick = () => undoCoverCandidate();
      const cb = wb.querySelector("[data-cov-close]");
      if (cb) cb.onclick = () => { stopCoverPoll(); ctl.covJob = null; ctl.covMsg = ""; if (ctl.current) refreshThumbAct(ctl.current); };
    }
    function stopCoverPoll() {
      if (ctl.covTimer) { clearTimeout(ctl.covTimer); ctl.covTimer = null; }
    }
    async function startCoverWorkbench() {
      if (ctl.covBusy || ctl.closed) return;
      ctl.covBusy = true; ctl.covMsg = ""; ctl.covTries = 0;
      if (ctl.current) refreshThumbAct(ctl.current);
      try {
        const j = await api(`/api/events/${id}/cover-candidates`, { method: "POST" });
        if (ctl.closed) return;
        ctl.covJob = j;
        toast("已开始寻找运动画面", "ok");
        pollCoverJob();
      } catch (err) {
        ctl.covBusy = false;
        ctl.covMsg = (err && err.message) || "无法开始寻找运动画面";
        if (ctl.current) refreshThumbAct(ctl.current);
        toast(ctl.covMsg, "warn");
      }
    }
    function pollCoverJob() {
      stopCoverPoll();
      const jobID = ctl.covJob && ctl.covJob.job_id;
      if (!jobID || ctl.closed) return;
      ctl.covTries = (ctl.covTries || 0) + 1;
      ctl.covTimer = setTimeout(async () => {
        ctl.covTimer = null;
        if (ctl.closed || !ctl.covJob || ctl.covJob.job_id !== jobID) return;
        try {
          const j = await api(`/api/events/${id}/cover-candidates/${encodeURIComponent(jobID)}`);
          if (ctl.closed || !ctl.covJob || ctl.covJob.job_id !== jobID) return;
          ctl.covJob = j;
          if (j.state === "queued" || j.state === "running") {
            if (ctl.covTries < 20) { pollCoverJob(); }
            else {
              ctl.covBusy = false;
              ctl.covMsg = "仍在处理，状态暂未知，可关闭后重新尝试。";
              if (ctl.current) refreshThumbAct(ctl.current);
            }
            return;
          }
          ctl.covBusy = false;
          ctl.covTries = 0;
          if (j.state !== "ready") ctl.covMsg = coverReasonText(j.reason_code);
          if (ctl.current) refreshThumbAct(ctl.current);
        } catch (err) {
          ctl.covBusy = false;
          ctl.covMsg = "查询候选任务失败：" + ((err && err.message) || "网络错误");
          if (ctl.current) refreshThumbAct(ctl.current);
        }
      }, 1500);
    }
    async function applyCoverCandidate(idx) {
      if (ctl.covBusy || ctl.closed || !ctl.covJob) return;
      ctl.covBusy = true; ctl.covMsg = "";
      if (ctl.current) refreshThumbAct(ctl.current);
      try {
        const j = await api(`/api/events/${id}/cover-candidates/${encodeURIComponent(ctl.covJob.job_id)}/apply`, { method: "POST", body: { index: idx } });
        ctl.covJob = j;
        ctl.covBusy = false;
        ctl.covMsg = "已设为事件封面";
        toast("封面已更新", "ok");
        await refreshDetailNow();
      } catch (err) {
        ctl.covBusy = false;
        ctl.covMsg = (err && err.message) || "应用失败";
        if (String(ctl.covMsg).includes("cover_stale") || String(ctl.covMsg).includes("已被其他操作修改")) {
          ctl.covMsg = "封面已被其他操作修改，请重新寻找运动画面。";
        }
        if (ctl.current) refreshThumbAct(ctl.current);
        toast(ctl.covMsg, "warn");
      }
    }
    async function undoCoverCandidate() {
      if (ctl.covBusy || ctl.closed || !ctl.covJob) return;
      ctl.covBusy = true;
      try {
        const j = await api(`/api/events/${id}/cover-candidates/${encodeURIComponent(ctl.covJob.job_id)}/undo`, { method: "POST" });
        ctl.covJob = j;
        ctl.covBusy = false;
        ctl.covMsg = "已恢复原封面";
        await refreshDetailNow();
      } catch (err) {
        ctl.covBusy = false;
        ctl.covMsg = (err && err.message) || "撤销失败";
        if (ctl.current) refreshThumbAct(ctl.current);
      }
    }

    // 对已就绪但内容不理想的封面重新选帧；旧封面在新帧通过校验并 CAS 发布前保持不变（KJ-R58-004）。
    async function doThumbReselect() {
      if (ctl.thumbBusy || ctl.closed) return;
      ctl.thumbBusy = true;
      ctl.thumbAt = Date.now();
      ctl.thumbMsg = "";
      if (ctl.current) refreshThumbAct(ctl.current);
      let msg = "";
      let pollIt = false;
      try {
        const res = await api(`/api/events/${id}/thumb/reselect`, { method: "POST" });
        if (res && res.accepted) {
          msg = "已提交重新选择封面请求，正在从原始录像/短片中选取较有内容的画面…";
          toast("已提交重新选择封面请求", "ok");
          pollIt = true;
        } else if (res && res.reason === "rate_limited") {
          msg = "请求过于频繁，请稍后再试。";
        } else if (res && res.reason === "already_pending") {
          msg = "已有封面任务在生成中。";
        } else if (res && res.reason === "not_ready") {
          msg = "当前封面尚未就绪，无需重新选择。";
        } else {
          msg = "当前无法重新选择封面。";
        }
      } catch (err) {
        msg = (err && err.message) || "提交失败";
      }
      if (pollIt && !ctl.closed) {
        // Bounded in-place poll: reselect runs in the background; refresh the
        // detail without rebuilding the playing clip. Stop when the thumb
        // update timestamp changes or the bounded window ends.
        const startedAt = ctl.thumbAt;
        let done = false;
        for (let i = 0; i < 15 && !ctl.closed && !done; i++) {
          await new Promise((r) => setTimeout(r, 2000));
          if (ctl.closed) return;
          await refreshDetailNow();
          const cur = ctl.current;
          if (cur && (cur.thumb_updated_ms || 0) >= startedAt - 1500 && (cur.thumb_error || "") === "") {
            if (thumbStateOf(cur) === "ready" && (cur.thumb_updated_ms || 0) > startedAt - 1500) done = true;
          }
        }
        if (ctl.closed) return;
        if (done) {
          msg = "封面已更新为新的候选画面（内容依据见封面说明）。";
        } else {
          msg = "未找到更合适的新封面，已保留原封面。";
        }
      }
      ctl.thumbBusy = false;
      ctl.thumbMsg = msg;
      if (ctl.closed) return;
      if (ctl.current) refreshThumbAct(ctl.current);
      if (msg) toast(msg, "info");
    }

    // The cooldown timer only patches the snapshot action block; painting the
    // whole modal here is what used to tear down a playing clip (KJ-R56-004).
    function armThumbCooldown(cd) {
      clearThumbTimer();
      if (!(cd > 0)) return;
      ctl.thumbCdTimer = setTimeout(() => {
        ctl.thumbCdTimer = null;
        if (!ctl.closed && ctl.current && ctl.current.thumb_state !== "ready") {
          ctl.current = { ...ctl.current, thumb_retry_after_ms: 0 };
          refreshThumbAct(ctl.current);
        }
      }, cd + 120);
    }

    // Snapshot repair is its own lifecycle: it never touches the clip player
    // or the clip retry controls. Anchor repair exists only when the API
    // proved the event anchor is covered by a readable raw segment or a
    // trustworthy completed clip (KJ-R53); a legacy clip without trustworthy
    // time metadata gets a separate, explicit representative-cover action.
    function thumbRepairBlock(e) {
      const ts = thumbStateOf(e);
      if (ts === "pending") {
        const at = ctl.thumbAt || (e.thumb_requested_ms || 0);
        const rep = e.thumb_requested_mode === "representative";
        return `<div class="ev-snap-act" data-thumb-act>
          <span class="badge info">快照生成中</span>
          <span class="hint">${esc(ctl.thumbMsg || (rep ? "正在从事件短片取帧生成代表封面，完成后会自动换成新封面。" : "正在从原始录像取帧，完成后会自动换成新快照。"))}${at ? ` · 请求时间 ${fmtHMS(at)}` : ""}${e.thumb_attempt ? ` · 第 ${e.thumb_attempt} 次` : ""}</span>
        </div>`;
      }
      if (ts === "ready") {
        const src = e.thumb_source;
        const ci = coverInfoOf(e);
        let text = "快照可用。";
        if (src === "raw_segment") text += "（从原始录像回溯）";
        else if (src === "clip_anchor") text += "（事件时刻回补帧）";
        else if (src === "event_clip_representative") text = "代表封面（非触发时刻）：从事件短片选取的一帧，不代表事件触发瞬间。";
        // 只有当前封面自身的证据与哈希确认它仍是触发同帧，才能这么说；
        // 事件分类 motion_quality 或不可变的触发帧证据都不代表当前这张图。
        if (ci.confirmed) text += " 当前封面为触发时刻的已确认运动画面。";
        else if (e.thumb_quality === "motion_confirmed") text += " 当前封面来源未经触发同帧哈希确认。";
        else if (e.thumb_quality === "motion_nearby") text += " 当前封面为附近较有内容的画面（非目标验证）。";
        else if (e.thumb_quality === "unverified") text += " 封面内容未验证。";
        const rst = rawStateOf(e);
        const canRe = (rst === "available" || rst === "partial" ||
          e.clip_state === "ready" || e.clip_state === "partial");
        return `<div class="ev-snap-act" data-thumb-act><span class="hint">${esc(text)}</span>${canRe
          ? `<button class="btn sm" id="evThumbReselect" data-act="cover-wb" ${ctl.covBusy ? "disabled" : ""}>${ctl.covBusy ? "正在寻找…" : "寻找运动画面"}</button>`
          : ""}${coverWorkbenchHTML()}</div>`;
      }
      const cd = Math.max(0, Number(e.thumb_retry_after_ms) || 0);
      if (thumbRepairOffered(e)) {
        armThumbCooldown(cd);
        const tip = ctl.thumbMsg
          ? esc(ctl.thumbMsg)
          : (cd > 0
            ? `请约 ${Math.max(1, Math.ceil(cd / 1000))} 秒后再试`
            : "只重新读取该事件在原始录像或事件短片里的触发帧；不会改动检测结果、人脸状态或短片。");
        return `<div class="ev-snap-act" data-thumb-act>
          <button class="btn sm" id="evThumbRetry" data-act="thumb-retry" ${ctl.thumbBusy || cd > 0 ? "disabled" : ""}>${ctl.thumbBusy ? "正在请求…" : "重新生成快照"}</button>
          <span class="hint">${tip}${ctl.thumbAt && !ctl.thumbMsg ? ` · 请求时间 ${fmtHMS(ctl.thumbAt)}` : ""}</span>
        </div>`;
      }
      if (thumbRepresentativeOffered(e)) {
        armThumbCooldown(cd);
        const tip = ctl.thumbMsg
          ? esc(ctl.thumbMsg)
          : (cd > 0
            ? `请约 ${Math.max(1, Math.ceil(cd / 1000))} 秒后再试`
            : "原始录像没有覆盖事件时刻；将从该事件短片选取一帧作为代表封面，不代表触发瞬间；不会改动短片、检测结果或人脸状态。");
        return `<div class="ev-snap-act" data-thumb-act>
          <button class="btn sm" id="evThumbRepresentative" data-act="thumb-representative" ${ctl.thumbBusy || cd > 0 ? "disabled" : ""}>${ctl.thumbBusy ? "正在请求…" : "从事件短片生成代表封面"}</button>
          <span class="hint">${tip}${ctl.thumbAt && !ctl.thumbMsg ? ` · 请求时间 ${fmtHMS(ctl.thumbAt)}` : ""}</span>
        </div>`;
      }
      return `<div class="ev-snap-act" data-thumb-act><span class="hint">${esc(ctl.thumbMsg || thumbRepairReasonText(e))}</span></div>`;
    }

    function retryInfoHTML(e) {
      const clipErr = clipErrorText(e);
      const show = ctl.retryAt || ctl.retryBusy || ctl.retryMsg || e.clip_state === "failed";
      if (!show) return "";
      return `<div class="hint ev-retry-info">事件 #${id}${ctl.retryAt ? ` · 请求时间 ${fmtHMS(ctl.retryAt)}` : ""} · 后端状态：${esc(clipStateText(e))}${clipErr ? `（${esc(clipErr)}）` : ""}${ctl.retryMsg ? ` · ${esc(ctl.retryMsg)}` : ""}</div>`;
    }
    function refreshRetryInfo(e) {
      const wrap = m.body.querySelector("[data-retry-wrap]");
      if (wrap) wrap.innerHTML = retryInfoHTML(e);
    }
    function refreshFoot(e) {
      const bar = m.body.querySelector(".ev-quick-bar");
      if (!bar) return;
      const rc = bar.querySelector('[data-act="retry-clip"]');
      if (rc) {
        const canRetry = e.clip_state === "failed" || e.clip_state === "none";
        if (canRetry || ctl.retryBusy) {
          rc.disabled = ctl.retryBusy;
          rc.textContent = ctl.retryBusy ? "正在重试…" : (ctl.retryAt ? "再次重试" : (e.clip_state === "none" ? "生成短片" : "重试此事件"));
        }
      }
      // The raw-recording jump entry depends on raw_status, which can change
      // while the detail stays open (KJ-R57-002): add/remove it in place.
      const rawKept = rawKeptOf(e);
      let jb = bar.querySelector('[data-act="jump"]');
      if (rawKept && !jb) {
        jb = document.createElement("button");
        jb.type = "button";
        jb.className = "btn sm"; jb.dataset.act = "jump";
        jb.innerHTML = `${icon("playback")}<span>去回放此刻</span>`;
        const pre = bar.querySelector('[data-act="jump-pre"]');
        const del = bar.querySelector('[data-act="del"]');
        if (pre) bar.insertBefore(jb, pre); else if (del) bar.insertBefore(jb, del); else bar.appendChild(jb);
      } else if (!rawKept && jb) {
        jb.remove();
        jb = null;
      }
      if (jb) {
        jb.onclick = () => {
          const cur = ctl.current;
          if (!cur) return;
          m.close();
          jumpRaw(cur, cur.start_ms);
        };
      }
      refreshJumpPre(e);
      refreshJumpBody(e);
    }

    // Round 65 A3: the event-body jump is only offered when the server
    // confirms readable recording inside [start_ms, end_ms]. The target is the
    // earliest saved span that overlaps the body (never the gap before it),
    // and an older server that reports full coverage without a span list falls
    // back to the event start. No confirmed recording -> no button, so the
    // player is never opened on an empty window.
    function bodyJumpInfo(e) {
      const cov = e && e.coverage && !e.coverage.historical ? e.coverage : null;
      const start = Number(e && e.start_ms) || 0;
      if (!cov || !start) return null;
      if (!covPlayable(e)) return null;
      const end = Math.max(start, Number(e.end_ms) || start);
      const spans = Array.isArray(cov.available_spans) ? cov.available_spans : null;
      let at = 0;
      if (spans) {
        for (const sp of spans) {
          const a = Number(sp && sp[0]) || 0, b = Number(sp && sp[1]) || 0;
          const x = Math.max(a, start), y = Math.min(b, end);
          if (y > x && (!at || x < at)) at = x;
        }
      } else if (cov.status === "full") {
        at = start;
      }
      if (!at) return null;
      return { at, label: "从事件本体播放" };
    }
    function refreshJumpBody(e) {
      const info = bodyJumpInfo(e);
      const bar = m.body.querySelector(".ev-quick-bar");
      if (!bar) return;
      let jj = bar.querySelector('[data-act="jump-body"]');
      if (info && !jj) {
        jj = document.createElement("button");
        jj.type = "button";
        jj.className = "btn sm"; jj.dataset.act = "jump-body";
        const pre = bar.querySelector('[data-act="jump-pre"]');
        const del = bar.querySelector('[data-act="del"]');
        if (pre) bar.insertBefore(jj, pre.nextSibling); else if (del) bar.insertBefore(jj, del); else bar.appendChild(jj);
      } else if (!info && jj) {
        jj.remove();
        return;
      }
      if (!info) return;
      const start = Number(e.start_ms) || 0;
      jj.textContent = info.label;
      jj.title = info.at <= start + 500
        ? "跳到事件本体起点（已确认有可读录像）"
        : `事件起点没有可读录像，跳到本体内的可读位置 ${fmtT(info.at)}`;
      jj.onclick = () => {
        const cur = ctl.current;
        const now = bodyJumpInfo(cur);
        if (!cur || !now) return;
        m.close();
        jumpRaw(cur, now.at);
      };
    }

    // --- polling controller -------------------------------------------------
    function schedulePoll(delay) {
      stopPoll();
      if (ctl.closed) return;
      const gen = ++ctl.timerGen;
      ctl.timer = setTimeout(() => {
        ctl.timer = null;
        if (!ctl.closed && gen === ctl.timerGen) pollOnce(gen);
      }, delay);
    }
    function ensurePoll() {
      if (ctl.closed || ctl.timer || ctl.inFlight) return;
      if (!needsDetailPoll(ctl.current)) return;
      if (!ctl.startedAt) ctl.startedAt = Date.now();
      schedulePoll(THUMB_POLL_MS);
    }
    async function pollOnce(gen) {
      if (ctl.closed || gen !== ctl.timerGen || ctl.inFlight) return;
      const now = Date.now();
      if (!ctl.startedAt) ctl.startedAt = now;
      if (ctl.tries >= ctl.pollLimit || now - ctl.startedAt >= ctl.pollMaxMS) {
        ctl.stopped = `尚未完成，最后检查时间 ${fmtHMS(now)}`;
        ctl.lastCheckAt = now;
        if (ctl.current) refreshCoverage(ctl.current);
        return;
      }
      ctl.inFlight = true;
      const ac = new AbortController();
      ctl.abort = ac;
      let fresh = null;
      let err = null;
      try { fresh = await fetchDetail(ac.signal); } catch (e) { err = e; }
      if (ctl.abort === ac) { ctl.abort = null; ctl.inFlight = false; }
      if (ctl.closed || gen !== ctl.timerGen) return;
      ctl.tries++;
      ctl.lastCheckAt = Date.now();
      if (fresh) {
        ctl.lastOkAt = ctl.lastCheckAt;
        ctl.stopped = "";
        ctl.pollErr = "";
        applyFresh(id, fresh);
        const cur = ctl.current;
        // Only a real clip change (pending -> ready / failed) may rebuild the
        // media element. Coverage/raw changes patch in place, so the modal,
        // the video and the scroll position stay intact.
        if (cur && clipSig(cur) !== clipSig(fresh)) { paint(fresh); return; }
        ctl.current = fresh;
        refreshThumb(fresh);
        refreshCoverage(fresh);
        refreshRetryInfo(fresh);
        refreshFoot(fresh);
      } else if (err && !isCanceledError(err)) {
        const st = err.status || 0;
        ctl.pollErr = st === 404 ? "事件暂时不可用（刷新失败）" : "刷新失败：" + (err.message || "请求失败");
        ctl.stopped = ctl.pollErr;
        if (ctl.current) refreshCoverage(ctl.current);
        if (st === 404 || st === 401 || st === 403) { stopPoll(); return; }
      }
      const cur = ctl.current;
      if (needsDetailPoll(cur)) {
        schedulePoll(Math.min(10000, Math.round(THUMB_POLL_MS * (1 + ctl.tries * 0.5))));
      } else {
        ctl.stopped = "";
        if (cur) refreshCoverage(cur);
        stopPoll();
      }
    }

    // Round 69 (KJ-R69-B): the hint under the coverage block is rebuilt in
    // place on every coverage refresh, so it speaks the same layered language
    // (writing / unknown / terminal) as the coverage block and never calls a
    // still-writing recording "missing".
    function mediaHintHTML(e) {
      const clipReady = clipPlayable(e);
      const clipPending = e.clip_state === "pending";
      const clipErr = clipErrorText(e);
      const cov = e.coverage && !e.coverage.historical ? e.coverage : null;
      const writing = rawWriting(e);
      const phase = covPhaseOf(e);
      const have = Number(cov && cov.covered_ms) || Number(e.raw_coverage_ms) || 0;
      const want = Number(cov && cov.required_ms) || 0;
      const wrote = `原始录像写入中，已保存 ${fmtDur(have)} / 目标窗口 ${want > 0 ? fmtDur(want) : "未知"}`;
      if (clipReady) {
        if (writing) return `<div class="hint">${esc(wrote)}；短片是独立保存的节选，完成后会更新回放入口。</div>`;
        if (phase === "unknown") return '<div class="hint">短片是事件节选；原始录像状态未知（未验证），可稍后刷新录像状态。</div>';
        if (phase === "missing" && e.raw_status === "none") {
          return '<div class="hint">短片可直接播放；按智能录像规则，这个时段没有保留原始录像（短片是独立保存的节选）。</div>';
        }
        return '<div class="hint">短片是事件节选；完整上下文可用「跳转回放」查看原始录像。</div>';
      }
      if (clipPending) return '<div class="hint">短片正在生成，完成后会自动显示播放器…</div>';
      if (e.clip_state === "failed") {
        return `<div class="hint">短片生成失败${clipErr ? `：${esc(clipErr)}` : ""}。${ctl.retryBusy ? "正在重试…" : "可点下方「再次重试」。"}</div>`;
      }
      if (e.clip_state === "unavailable" || e.clip_state === "blocked" || e.clip_state === "missing") {
        if (writing) return '<div class="hint">短片尚未就绪；原始录像写入中，索引尚未闭合，稍后会自动更新。</div>';
        return `<div class="hint">${esc(clipLabel(e))}；当前无法恢复，可查看原始录像是否仍在。</div>`;
      }
      if (writing) return '<div class="hint">原始录像写入中，索引尚未闭合；稍后会自动更新。</div>';
      if (phase === "unknown") return '<div class="hint">录像状态未知（未验证）：可稍后刷新录像状态。</div>';
      return "";
    }
    // ---- Round 70 detail drawer helpers -----------------------------------
    const DETAIL_TABS = [
      { k: "overview", label: "概览与识别", ic: "events" },
      { k: "cover", label: "封面工作台", ic: "snap" },
      { k: "diag", label: "诊断", ic: "alert" },
    ];
    function switchTab(k) {
      if (!DETAIL_TABS.some((t) => t.k === k)) return;
      ctl.tab = k;
      m.body.querySelectorAll("[data-ev-tab]").forEach((b) => {
        const on = b.dataset.evTab === k;
        b.classList.toggle("on", on);
        b.setAttribute("aria-selected", on ? "true" : "false");
        b.setAttribute("tabindex", on ? "0" : "-1");
      });
      m.body.querySelectorAll(".ev-tab-panel").forEach((p) => { p.hidden = p.dataset.panel !== k; });
    }
    function bindTabs() {
      const tabs = [...m.body.querySelectorAll("[data-ev-tab]")];
      tabs.forEach((b) => {
        b.onclick = () => switchTab(b.dataset.evTab);
        b.onkeydown = (ev) => {
          if (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight" && ev.key !== "Home" && ev.key !== "End") return;
          ev.preventDefault();
          const i = tabs.indexOf(b);
          let j = i;
          if (ev.key === "ArrowLeft") j = (i - 1 + tabs.length) % tabs.length;
          else if (ev.key === "ArrowRight") j = (i + 1) % tabs.length;
          else if (ev.key === "Home") j = 0;
          else j = tabs.length - 1;
          switchTab(tabs[j].dataset.evTab);
          tabs[j].focus();
        };
      });
    }
    function quickBarHTML(e) {
      const clipReady = clipPlayable(e);
      const rawKept = rawKeptOf(e);
      const canRetry = e.clip_state === "failed" || e.clip_state === "none";
      const retryLabel = ctl.retryBusy ? "正在重试…" : (ctl.retryAt ? "再次重试" : (e.clip_state === "none" ? "生成短片" : "重试此事件"));
      const pre = preJumpInfo(e);
      const body = bodyJumpInfo(e);
      return `<div class="ev-quick-bar" role="group" aria-label="关键操作">
        <button type="button" class="btn sm primary" data-act="handled">${icon(e.handled ? "x" : "check")}<span>${e.handled ? "标记未处理" : "标为已处理"}</span></button>
        ${rawKept ? `<button type="button" class="btn sm" data-act="jump">${icon("playback")}<span>去回放此刻</span></button>` : ""}
        ${pre ? `<button type="button" class="btn sm" data-act="jump-pre">${esc(pre.label)}</button>` : ""}
        ${body ? `<button type="button" class="btn sm" data-act="jump-body">${esc(body.label)}</button>` : ""}
        ${canRetry || ctl.retryBusy ? `<button type="button" class="btn sm" data-act="retry-clip" ${ctl.retryBusy ? "disabled" : ""}>${esc(retryLabel)}</button>` : ""}
        ${clipReady ? `<button type="button" class="btn sm" data-act="dl">${icon("download")}<span>下载短片</span></button>` : ""}
        <button type="button" class="btn sm danger" data-act="del">${icon("trash")}<span>删除</span></button>
      </div>`;
    }
    async function toggleHandled() {
      const cur = ctl.current;
      if (!cur) return;
      const next = !cur.handled;
      const hb = m.body.querySelector('.ev-quick-bar [data-act="handled"]');
      if (hb) hb.disabled = true;
      try {
        await api(`/api/events/${id}/handled`, { method: "POST", body: { handled: next } });
        if (ctl.closed) return;
        ctl.current = { ...ctl.current, handled: next };
        const idx = state.items.findIndex((x) => x.id === id);
        if (idx >= 0) { state.items[idx] = { ...state.items[idx], handled: next }; renderGrid(); persist(); }
        if (hb) {
          hb.disabled = false;
          hb.innerHTML = `${icon(next ? "x" : "check")}<span>${next ? "标记未处理" : "标为已处理"}</span>`;
        }
        const badge = m.body.querySelector("[data-handled-badge]");
        if (badge) badge.innerHTML = statusBadge(next ? "ok" : "muted", next ? "已处理" : "未处理", { dot: false });
        toast(next ? "已标为已处理" : "已标为未处理", "ok");
      } catch (err) {
        if (hb) hb.disabled = false;
        toast((err && err.message) || "操作失败", "err");
      }
    }
    async function deleteEvent() {
      const ok = await confirmDialog({ title: "删除事件", text: "将同时删除缩略图与切片。", danger: true, okText: "删除" });
      if (!ok) return;
      try {
        await api("/api/events/" + id, { method: "DELETE" });
        m.close();
        load(true);
      } catch (err) { toast(err.message, "err"); }
    }
    function bindDetailActs() {
      const bar = m.body.querySelector(".ev-quick-bar");
      if (bar) {
        const hb = bar.querySelector('[data-act="handled"]');
        if (hb) hb.onclick = toggleHandled;
        const jb = bar.querySelector('[data-act="jump"]');
        if (jb) jb.onclick = () => { const cur = ctl.current; if (!cur) return; m.close(); jumpRaw(cur, cur.start_ms); };
        const jp = bar.querySelector('[data-act="jump-pre"]');
        if (jp) jp.onclick = () => { const cur = ctl.current; const info = preJumpInfo(cur); if (!cur || !info) return; m.close(); jumpRaw(cur, info.at); };
        const jj = bar.querySelector('[data-act="jump-body"]');
        if (jj) jj.onclick = () => { const cur = ctl.current; const info = bodyJumpInfo(cur); if (!cur || !info) return; m.close(); jumpRaw(cur, info.at); };
        const dl = bar.querySelector('[data-act="dl"]');
        if (dl) dl.onclick = () => download(`/api/events/${id}/clip`, `kanjia-event-${id}.mp4`).catch((err) => toast(err.message, "err"));
        const rc = bar.querySelector('[data-act="retry-clip"]');
        if (rc) rc.onclick = doRetry;
        const db = bar.querySelector('[data-act="del"]');
        if (db) db.onclick = deleteEvent;
      }
      m.body.querySelectorAll("[data-face-filter]").forEach((b) => {
        b.onclick = () => { setPerson(Number(b.dataset.faceFilter), b.dataset.faceName || ""); m.close(); };
      });
      m.body.querySelectorAll("[data-face-fix]").forEach((a) => {
        a.onclick = () => { m.close(); };
      });
    }

    function paint(e) {
      // Round 69 (KJ-R69-B): a paint can be triggered by a clip change or by
      // a coverage/raw state change. Keep the scroll position of the detail
      // body, the active tab and the playback state of an already-playing clip
      // across the innerHTML rebuild.
      const bodyEl = m.body;
      const prevScroll = bodyEl ? bodyEl.scrollTop : 0;
      const oldV = bodyEl ? bodyEl.querySelector("#evClipVideo") : null;
      const vState = oldV && oldV.currentSrc
        ? { src: oldV.currentSrc, t: oldV.currentTime || 0, paused: oldV.paused, muted: oldV.muted }
        : null;
      ctl.current = e;
      const dets = safeParse(e.detections);
      const dur = Math.max(1, e.end_ms - e.start_ms);
      const who = [...new Set((e.faces || []).filter((f) => f.name).map((f) => f.name))];
      const typeLabel = labelOf(e.type);
      const title = who.length ? `${who.join("、")} · ${lensName(e.lens_id)}` : `${typeLabel} · ${lensName(e.lens_id)}`;
      m.setTitle(title, `${fmtT(e.start_ms)} · ${fmtDur(dur)}`);
      const clipReady = clipPlayable(e);
      const clipErr = clipErrorText(e);
      const clipInfo = clipPlayable(e)
        ? `${e.clip_width && e.clip_height ? `${e.clip_width}×${e.clip_height} · ` : ""}${(e.clip_codec || "").toUpperCase()}${e.clip_bytes ? ` · ${fmtB(e.clip_bytes)}` : ""}${e.clip_duration_ms ? ` · 实际时长 ${fmtDur(e.clip_duration_ms)}` : ""}${e.clip_actual_from_ms && e.clip_actual_to_ms ? ` · 实际覆盖 ${fmtHM(e.clip_actual_from_ms)}–${fmtHM(e.clip_actual_to_ms)}` : ""}`
        : "";
      const mediaHint = `<div data-media-hint>${mediaHintHTML(e)}</div>`;
      const media = clipReady
        ? `<video id="evClipVideo" controls autoplay playsinline src="${mediaURL(`/api/events/${id}/clip`)}"></video>
           <div class="hint" id="evClipHint">${esc(clipInfo)}</div>
           <div class="hint" id="evClipPlayState" aria-live="polite"></div>`
        : `${snapBlock(e)}<div class="hint">${esc(clipLabel(e))}${clipErr ? `：${esc(clipErr)}` : ""}</div>`;

      // Round 70: recognition rows carry the direct naming / correction entry.
      // Named faces can jump to "only this person" or to the face library to
      // rename/correct; unknown faces link straight to the face library.
      const faceRows = (e.faces || []).map((f) => f.name
        ? `<div class="ev-face-item">
             <span class="badge ok">${icon("user")}${esc(f.name)} <span class="num">${(f.score || 0).toFixed(2)}</span></span>
             <span class="grow"></span>
             ${f.person_id ? `<button type="button" class="btn sm ghost" data-face-filter="${f.person_id}" data-face-name="${esc(f.name)}" title="只看 ${esc(f.name)} 的事件">只看此人</button>` : ""}
             <a class="btn sm ghost" href="#/settings?sec=face" data-face-fix title="去人脸库改名或纠错">${icon("user")}<span>改名/纠错</span></a>
           </div>`
        : `<div class="ev-face-item">
             <span class="badge">陌生人 <span class="num">${(f.score || 0).toFixed(2)}</span></span>
             ${faceWhy(e)}
             <span class="grow"></span>
             <a class="btn sm ghost" href="#/settings?sec=face" data-face-fix title="去人脸库命名这张脸">${icon("user")}<span>去命名</span></a>
           </div>`).join("");

      const overviewPanel = `
        <div class="ev-section-card">
          <div class="chips">
            <span class="badge ev-type-badge">${esc(typeLabel)}</span>
            <span class="badge">${esc(lensName(e.lens_id))}</span>
            ${who.length ? `<span class="badge ok">${icon("user")}${esc(who.join("、"))}</span>` : (e.has_person ? '<span class="badge warn">有人</span>' : "")}
            <span data-handled-badge>${statusBadge(e.handled ? "ok" : "muted", e.handled ? "已处理" : "未处理", { dot: false })}</span>
            ${e.type === "motion" && motionQualityLabel(e) ? statusBadge(e.motion_quality === "confirmed_motion" ? "ok" : (e.motion_quality === "environment_change" ? "warn" : "muted"), motionQualityLabel(e), { dot: false, title: MOTION_REASON_LABEL[e.motion_reason] || e.motion_reason || "" }) : ""}
          </div>
          <dl class="kv">
            <dt>时间</dt><dd>${fmtT(e.start_ms)}</dd>
            <dt>持续</dt><dd class="num">${fmtDur(dur)}</dd>
            <dt>分数</dt><dd class="num">${e.score ? e.score.toFixed(2) : "—"}</dd>
            ${e.type === "motion" ? `<dt>移动分类</dt><dd>${esc(motionQualityLabel(e))}${e.motion_reason ? `（${esc(MOTION_REASON_LABEL[e.motion_reason] || e.motion_reason)}）` : ""}<span class="hint"> 分类只是给原始移动事件打标签，不删除事件；确认移动仍保留全部原始事件。</span></dd>` : ""}
            <dt>事件短片</dt><dd>${esc(clipLabel(e))}${clipErr ? `（${esc(clipErr)}）` : ""}${clipInfo ? `（${esc(clipInfo)}）` : ""}</dd>
            <dt>原始录像（事件本体）</dt><dd data-raw-val>${esc(rawIndexText(e))}</dd>
          </dl>
          ${mediaHint}
        </div>
        <div class="ev-section-card">
          <div class="section-title">识别到的人</div>
          ${faceRows ? `<div class="ev-face-list">${faceRows}</div>` : `<div class="hint">${e.has_person ? "检测到有人，但没有可用的识别结果。" : "这条事件没有识别到人脸。"}</div>`}
          ${faceRows && faceWhy(e) ? faceWhy(e) : ""}
        </div>
        <div class="ev-section-card">
          <div class="section-title">检测明细</div>
          ${dets.length ? `<div class="table-wrap"><table class="tbl tight">
            <thead><tr><th>类别</th><th class="num">分数</th><th>位置</th></tr></thead><tbody>
            ${dets.map((d) => `<tr><td>${esc(labelOf(d.label) + " " + d.label)}</td><td class="num">${(d.score || 0).toFixed(2)}</td>
            <td class="mono">x${(d.box.x * 100).toFixed(0)}% y${(d.box.y * 100).toFixed(0)}% w${(d.box.w * 100).toFixed(0)}% h${(d.box.h * 100).toFixed(0)}%</td></tr>`).join("")}
            </tbody></table></div>` : `<div class="hint">这条事件没有检测明细。</div>`}
        </div>
        <div class="hint">原始录像覆盖核查、请求 ID 与重试诊断在「诊断」页。</div>`;

      const coverPanel = `
        <div class="ev-section-card">
          <div class="section-title">当前封面</div>
          <dl class="kv">
            <dt>事件快照</dt><dd data-thumb-info>${esc(thumbLineOf(e))}</dd>
            <dt>当前封面</dt><dd data-cover-cell>${coverCellHTML(e)}</dd>
          </dl>
          <div data-thumb-act>${thumbRepairBlock(e)}</div>
          <div class="hint">只在需要修封面时才展开候选帧；应用前旧封面一直可读，应用后可在倒计时内撤销。</div>
        </div>`;

      // Round 69 (KJ-R69-B) lifecycle (writing / unknown / terminal) and the
      // Round 68 (KJ-R67-007) 404 bounded retry diagnostics live in the 诊断 tab
      // as three collapsible blocks; the coverage block stays open by default.
      const diagPanel = `
        <details class="ev-diag-details" open>
          <summary>原始录像覆盖核查（写入中 / 未知 / 终态）</summary>
          <div class="ev-diag-details-body">
            <div data-cov-wrap>${covWrapHTML(e)}</div>
          </div>
        </details>
        <details class="ev-diag-details" open>
          <summary>读取与重试诊断</summary>
          <div class="ev-diag-details-body">
            <div data-read-diag>${readDiagHTML()}</div>
            <div data-retry-wrap>${retryInfoHTML(e)}</div>
            <div class="hint">详情读取遇到 404 时只自动重试 1 次（间隔 0.6 秒），不会循环重试；再次失败会直接提示并给出手动重试。</div>
          </div>
        </details>
        <details class="ev-diag-details">
          <summary>事件标识</summary>
          <div class="ev-diag-details-body">
            <dl class="kv">
              <dt>事件 ID</dt><dd class="mono">${id}</dd>
              <dt>镜头 ID</dt><dd class="mono">${esc(e.lens_id || "")}</dd>
              <dt>开始时间戳</dt><dd class="mono">${Number(e.start_ms) || 0}</dd>
              <dt>结束时间戳</dt><dd class="mono">${Number(e.end_ms) || 0}</dd>
            </dl>
          </div>
        </details>`;

      const panels = { overview: overviewPanel, cover: coverPanel, diag: diagPanel };
      if (!DETAIL_TABS.some((t) => t.k === ctl.tab)) ctl.tab = "overview";
      m.body.innerHTML = `
        <div class="ev-detail" style="--type-color:${colorOf(e.type)}">
          <div class="ev-detail-sticky">
            <div class="ev-media">${media}</div>
            ${quickBarHTML(e)}
          </div>
          <div class="ev-tabs" role="tablist" aria-label="事件详情分区">
            ${DETAIL_TABS.map((t) => `<button type="button" class="ev-tab-btn ${ctl.tab === t.k ? "on" : ""}" role="tab" id="evTab-${t.k}" data-ev-tab="${t.k}" aria-selected="${ctl.tab === t.k}" aria-controls="evPanel-${t.k}" tabindex="${ctl.tab === t.k ? "0" : "-1"}">${icon(t.ic)}<span>${esc(t.label)}</span></button>`).join("")}
          </div>
          ${DETAIL_TABS.map((t) => `<div class="ev-tab-panel" role="tabpanel" id="evPanel-${t.k}" data-panel="${t.k}" aria-labelledby="evTab-${t.k}"${ctl.tab === t.k ? "" : " hidden"}>${panels[t.k]}</div>`).join("")}
        </div>`;

      attachVideo(m.body);
      // Restore playback position when the same clip was rebuilt; a paused
      // clip stays paused, a playing clip resumes from where it was.
      const newV = m.body.querySelector("#evClipVideo");
      if (newV && vState && (newV.src === vState.src || newV.currentSrc === vState.src)) {
        newV.muted = vState.muted;
        newV.autoplay = false;
        const restore = () => {
          try { if (vState.t > 0.2) newV.currentTime = vState.t; } catch (_) { /* ignore */ }
          if (vState.paused) { try { newV.pause(); } catch (_) { /* ignore */ } }
          else { const p = newV.play(); if (p && p.catch) p.catch(() => {}); }
        };
        if (newV.readyState >= 1) restore();
        else newV.addEventListener("loadedmetadata", restore, { once: true });
      }
      if (bodyEl) bodyEl.scrollTop = prevScroll;
      bindTabs();
      bindThumbAct();
      bindCoverageNote();
      bindDetailActs();
      ensurePoll();
    }

    // Single-event clip retry: one POST, anti-double-click, then the shared
    // controller polls it in place. The modal (and any playing video) stays.
    async function doRetry() {
      if (ctl.retryBusy || ctl.closed) return;
      ctl.retryBusy = true;
      ctl.retryAt = Date.now();
      ctl.retryMsg = "";
      if (ctl.current) { refreshRetryInfo(ctl.current); refreshFoot(ctl.current); }
      let errCode = "";
      let errText = "";
      try {
        const res = await api(`/api/events/${id}/clip`, { method: "POST" });
        if (!ctl.closed) {
          const ok = res.status === "ready" || res.status === "partial";
          toast(ok ? "短片已生成" : (res.status === "pending" ? "正在生成短片…" : "短片生成结束"), ok ? "ok" : "warn");
        }
      } catch (err) {
        errCode = err.code || "";
        errText = err.message || "重试失败";
      }
      ctl.retryBusy = false;
      if (ctl.closed) return;
      let fresh = null;
      try { fresh = await fetchDetail(); } catch (_) { /* keep current */ }
      if (ctl.closed) return;
      if (errCode === "clip_retry_in_progress") {
        toast(errText, "warn");
      } else if (errText) {
        ctl.retryMsg = errText;
        toast(errText, "err");
      }
      if (fresh) {
        applyFresh(id, fresh);
        ctl.startedAt = Date.now();
        ctl.tries = 0;
        ctl.stopped = "";
        if (ctl.current && clipSig(ctl.current) === clipSig(fresh)) {
          ctl.current = fresh;
          refreshCoverage(fresh);
          refreshThumb(fresh);
          refreshRetryInfo(fresh);
          refreshFoot(fresh);
          ensurePoll();
        } else {
          paint(fresh);
        }
      } else if (ctl.current) {
        refreshRetryInfo(ctl.current);
        refreshFoot(ctl.current);
      }
    }

    async function doThumbRepair(mode = "anchor") {
      if (ctl.thumbBusy || ctl.closed) return;
      const rep = mode === "representative";
      ctl.thumbBusy = true;
      ctl.thumbAt = Date.now();
      ctl.thumbMsg = "";
      // Only the snapshot action block changes while the request is in flight —
      // the modal (and any playing clip video) stays exactly where it was.
      if (ctl.current) refreshThumbAct(ctl.current);
      let errText = "";
      let accepted = false;
      try {
        const res = await api(`/api/events/${id}/thumb/retry`, {
          method: "POST",
          body: rep ? { mode: "representative" } : undefined,
        });
        if (res && res.accepted) {
          accepted = true;
          ctl.thumbMsg = rep ? "请求已提交，正在从事件短片取帧…" : "请求已提交，正在从原始录像取帧…";
          toast(rep ? "已提交代表封面生成请求" : "已提交快照重新生成请求", "ok");
        } else if (res && res.reason === "already_ready") {
          ctl.thumbMsg = "快照已经可用，无需重新生成。";
          toast(ctl.thumbMsg, "info");
        } else if (res && res.reason === "already_pending") {
          ctl.thumbMsg = "已有快照任务在生成中，未重复提交。";
          toast(ctl.thumbMsg, "info");
        } else {
          ctl.thumbMsg = "快照任务当前无法接受新请求。";
          toast(ctl.thumbMsg, "warn");
        }
      } catch (err) {
        errText = (err && err.message) || "提交失败";
        ctl.thumbMsg = errText;
        toast(errText, "err");
      }
      ctl.thumbBusy = false;
      if (ctl.closed) return;
      let fresh = null;
      try { fresh = await fetchDetail(); } catch (_) { /* keep current */ }
      if (ctl.closed) return;
      if (fresh) {
        applyFresh(id, fresh);
        ctl.startedAt = Date.now();
        ctl.tries = 0;
        ctl.stopped = "";
        if (ctl.current && clipSig(ctl.current) === clipSig(fresh)) {
          ctl.current = fresh;
          refreshThumb(fresh);
          refreshCoverage(fresh);
          refreshFoot(fresh);
          ensurePoll();
        } else {
          paint(fresh);
        }
      } else if (ctl.current) {
        refreshThumbAct(ctl.current);
      }
      void accepted;
      void errText;
    }

    // Round 68 (KJ-R67-007): a detail read that answers 404 once can be a read
    // that raced the event's commit. Retry exactly once after a short backoff,
    // stop if the modal closed, and never spin: a second 404 is reported.
    function noteDetailDiag(status) {
      ctl.finalStatus = status;
      try {
        window.__evDetailDiag = {
          id, retryCount: ctl.retryCount, finalStatus: ctl.finalStatus,
          requestId: ctl.requestId, at: Date.now(),
        };
      } catch (_) { /* ignore */ }
    }
    async function fetchDetailOnce(signal) {
      try {
        return await fetchDetail(signal);
      } catch (e) {
        ctl.requestId = (e && e.requestId) || ctl.requestId;
        throw e;
      }
    }
    async function fetchDetailWithRetry(signal) {
      try {
        return await fetchDetailOnce(signal);
      } catch (e) {
        // Round 68 (KJ-R67-007): only a 404 is auto-retried, exactly once.
        // A cancel (AbortError) or timeout (status 0) is never a 404.
        if (ctl.closed || !e || e.status !== 404 || isCanceledError(e)) throw e;
        ctl.retryCount += 1;
        await new Promise((res, rej) => {
          const t = setTimeout(() => { ctl.retryTimer = 0; res(); }, 600);
          ctl.retryTimer = t;
          if (signal) {
            if (signal.aborted) {
              clearTimeout(t); ctl.retryTimer = 0;
              rej(new ApiError("请求已取消", 0, "aborted"));
              return;
            }
            signal.addEventListener("abort", () => {
              clearTimeout(t); ctl.retryTimer = 0;
              rej(new ApiError("请求已取消", 0, "aborted"));
            }, { once: true });
          }
        });
        if (ctl.closed || (signal && signal.aborted)) throw e;
        return await fetchDetailOnce(signal);
      }
    }
    async function loadInitial() {
      if (ctl.closed) return;
      stopPoll();
      const gen = ++ctl.timerGen;
      if (ctl.abort) { try { ctl.abort.abort(); } catch (_) { /* ignore */ } }
      const ac = new AbortController();
      ctl.abort = ac;
      m.body.innerHTML = `<div class="spin-row">加载中…</div>`;
      ctl.retryCount = 0;
      ctl.requestId = "";
      ctl.finalStatus = 0;
      ctl.stopped = "";
      ctl.pollErr = "";
      try {
        const e = await fetchDetailWithRetry(ac.signal);
        ctl.lastCheckAt = Date.now();
        if (ctl.closed || gen !== ctl.timerGen) return;
        ctl.lastOkAt = ctl.lastCheckAt;
        ctl.startedAt = Date.now();
        noteDetailDiag(200);
        paint(e);
        if (opts.retry && (e.clip_state === "failed" || e.clip_state === "none")) doRetry();
        if (opts.thumb) {
          switchTab("cover");
          const tb = m.body.querySelector("#evThumbRetry") || m.body.querySelector("#evThumbRepresentative") || m.body.querySelector("#evThumbReselect");
          if (tb && !tb.disabled) tb.focus();
        }
      } catch (e) {
        ctl.lastCheckAt = Date.now();
        if (ctl.closed || gen !== ctl.timerGen) return;
        // C1 (KJ-R69): a cancelled read (fast event switch / page leave) or a
        // 401 (session expired, api.js already handles the redirect) must not
        // flash 加载失败 / 事件暂时不可用.
        if (isCanceledError(e)) return;
        const st = (e && e.status) || 0;
        noteDetailDiag(st);
        if (st === 401) return;
        const msg = st === 404 ? "事件暂时不可用，请稍后重试" : esc(e.message || "加载失败");
        const bits = [];
        if (ctl.retryCount) bits.push(`已自动重试 ${ctl.retryCount} 次`);
        if (ctl.requestId) bits.push(`请求 ${esc(ctl.requestId)}`);
        m.body.innerHTML = `<div class="msg err ev-detail-err">` +
          `<div>${msg}</div>` +
          `<div class="row tight ev-err-actions"><button type="button" class="btn sm" data-act="ev-reload">重试</button></div>` +
          (bits.length ? `<div class="faint fs-12 ev-err-meta">${bits.join(" · ")}</div>` : "") +
          `</div>`;
        const rb = m.body.querySelector('[data-act="ev-reload"]');
        if (rb) rb.onclick = () => { loadInitial(); };
      }
    }
    loadInitial();
  }

  function safeParse(s) {
    if (!s) return [];
    try { const v = JSON.parse(s); return Array.isArray(v) ? v : []; } catch { return []; }
  }

  // Region-rule events carry {"rule":"门口","track_id":4} in zones. Showing the
  // rule name on the card is what makes a "停留" card actionable: without it the
  // operator has to open the detail to learn which area fired.
  function ruleName(e) {
    if (!e.zones) return "";
    try {
      const z = JSON.parse(e.zones);
      return (z && typeof z.rule === "string" && z.rule) || "";
    } catch { return ""; }
  }

  // --- density strip -------------------------------------------------------
  // A day of "someone walked past" events is unreadable as a list of cards, but
  // the shape of the day is obvious as a histogram. Clicking a bar filters the
  // list to that hour/day. Round 70: the canvas reads --chart-* / --ev-* tokens
  // through themePalette() and repaints on every kanjia:themechange, so the
  // light theme no longer draws white-on-white bars or selection frames.
  let density = { from: 0, to: 0, bucket: 3600e3, bars: [], base: "" };

  async function drawDensity() {
    const { from, to, bucket } = densityWindow();
    const q = new URLSearchParams({ from: String(from), to: String(to), bucket: bucket === 3600e3 ? "hour" : "day" });
    if (state.lens) q.set("lens", state.lens);
    try {
      const d = await api("/api/stats/series?" + q.toString());
      if (disposed) return;
      const byBucket = new Map();
      for (const p of d.points || []) {
        const b = byBucket.get(p.bucket_ms) || {};
        b[p.type] = (b[p.type] || 0) + p.count;
        byBucket.set(p.bucket_ms, b);
      }
      const bars = [];
      for (let t = from; t < to; t += bucket) bars.push({ at: t, types: byBucket.get(t) || {} });
      density = {
        from, to, bucket, bars,
        base: state.range === "1d" ? "按小时 · 今天"
          : (state.range === "7d" ? "按小时 · 近 7 天" : "按天 · 近 30 天"),
      };
      updateDenTitle();
      paintDensity();
    } catch {
      /* the strip is a nicety: a failed fetch must not break the list */
    }
  }

  function updateDenTitle() {
    const t = $("evDenTitle");
    if (!t) return;
    t.textContent = state.hour == null
      ? (density.base || "按小时看今天什么时候最忙")
      : `已筛选 ${fmtHM(state.hour)} – ${fmtHM(state.hour + state.bucket)}（点同一根柱取消）`;
  }

  function paintDensity() {
    const cv = $("evDenCanvas");
    if (!cv) return;
    const pal = themePalette();
    const dpr = window.devicePixelRatio || 1;
    const w = cv.clientWidth || 600;
    const h = cv.clientHeight || 56;
    cv.width = Math.round(w * dpr);
    cv.height = Math.round(h * dpr);
    const g = cv.getContext("2d");
    if (!g) return;
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
    g.clearRect(0, 0, w, h);
    const { bars, bucket } = density;
    if (!bars.length) return;
    const bw = w / bars.length;
    let max = 0;
    for (const b of bars) max = Math.max(max, Object.values(b.types).reduce((s, n) => s + n, 0));
    max = Math.max(1, max);
    const baseY = h - 2;
    // Baseline + empty slots use the theme chart tokens (visible in both themes).
    g.fillStyle = pal.chart.grid;
    g.fillRect(0, baseY, w, 1);
    bars.forEach((b, i) => {
      const x = i * bw;
      const total = Object.values(b.types).reduce((s, n) => s + n, 0);
      const selected = state.hour != null && state.hour === b.at;
      if (selected) {
        g.fillStyle = pal.chart.focusFill;
        g.fillRect(x, 0, Math.max(1, bw), h);
      }
      let y = baseY;
      for (const [type, n] of Object.entries(b.types)) {
        const hh = Math.max(1, (n / max) * (h - 8));
        g.fillStyle = pal.types[type] || pal.types.object || pal.chart.axis;
        g.fillRect(x + 1, y - hh, Math.max(1, bw - 2), hh);
        y -= hh;
      }
      if (!total) {
        g.fillStyle = pal.chart.empty;
        g.fillRect(x + 1, baseY - 1, Math.max(1, bw - 2), 1);
      }
      if (selected) {
        g.strokeStyle = pal.chart.focus;
        g.lineWidth = 1;
        g.strokeRect(x + 0.5, 0.5, Math.max(1, bw - 1), h - 1);
      }
    });
    cv.title = `${bars.length} 个区间 · 最高 ${max} 条`;
    cv.dataset.bucket = String(bucket);
  }

  $("evDenCanvas").addEventListener("click", (e) => {
    const cv = e.currentTarget;
    const rect = cv.getBoundingClientRect();
    const { bars, bucket } = density;
    if (!bars.length) return;
    const i = Math.floor(((e.clientX - rect.left) / rect.width) * bars.length);
    const b = bars[Math.max(0, Math.min(bars.length - 1, i))];
    if (!b) return;
    if (state.hour === b.at) {
      state.hour = null;
    } else {
      state.hour = b.at;
      state.bucket = bucket;
    }
    $("evDenClear").classList.toggle("hide", state.hour == null);
    updateDenTitle();
    paintDensity();
    updateFilterBadge();
    load(true);
  });
  $("evDenClear").onclick = () => {
    state.hour = null;
    $("evDenClear").classList.add("hide");
    updateDenTitle();
    paintDensity();
    updateFilterBadge();
    load(true);
  };
  const onEvResize = () => paintDensity();
  const onEvTheme = () => paintDensity();
  window.addEventListener("resize", onEvResize);
  window.addEventListener("kanjia:themechange", onEvTheme);
  document.addEventListener("kanjia:theme", onEvTheme);
  $("evDenWrap").addEventListener("toggle", () => { if ($("evDenWrap").open) paintDensity(); });

  function updateFilterBadge() {
    const n = [state.lens, state.handled, state.clip, state.clipState, state.quality, state.person ? "1" : "", state.hour != null ? "1" : ""].filter(Boolean).length;
    const badge = $("evFilterN");
    if (badge) { badge.textContent = String(n); badge.hidden = n === 0; }
  }
  function syncFilterInputs() {
    const set = (id, v) => { const el = $(id); if (el) el.value = v; };
    set("evLens", state.lens);
    set("evHandled", state.handled);
    set("evClipSel", state.clip);
    set("evQual", state.quality);
    set("evPerson", String(state.person || ""));
    set("evQ", state.q);
    const chip = $("evPersonChip");
    if (chip) chip.classList.toggle("hide", !state.person);
    const pn = $("evPersonName");
    if (pn) pn.textContent = state.personName || "";
  }
  function clearFilters(includeTypeRange) {
    state.lens = ""; state.handled = ""; state.clip = ""; state.clipState = "";
    state.quality = ""; state.person = 0; state.personName = ""; state.q = ""; state.hour = null;
    if (includeTypeRange) { state.type = ""; state.range = "7d"; }
    syncFilterInputs();
    root.querySelectorAll("#evTypes .chip-btn").forEach((x) => {
      const on = x.dataset.type === state.type;
      x.classList.toggle("on", on);
      x.setAttribute("aria-pressed", on ? "true" : "false");
    });
    const rangeSel = $("evRange");
    if (rangeSel) rangeSel.value = state.range;
    $("evDenClear").classList.add("hide");
    updateDenTitle();
    updateFilterBadge();
    drawDensity();
    load(true);
  }

  $("evTypes").onclick = (e) => {
    const b = e.target.closest("[data-type]");
    if (!b) return;
    state.type = b.dataset.type;
    root.querySelectorAll("#evTypes .chip-btn").forEach((x) => {
      const on = x === b;
      x.classList.toggle("on", on);
      x.setAttribute("aria-pressed", on ? "true" : "false");
    });
    load(true);
  };
  $("evLens").onchange = (e) => { state.lens = e.target.value; updateFilterBadge(); drawDensity(); load(true); };
  $("evHandled").onchange = (e) => { state.handled = e.target.value; updateFilterBadge(); load(true); };
  $("evClipSel").onchange = (e) => { state.clip = e.target.value; updateFilterBadge(); load(true); };
  $("evQual").onchange = (e) => { state.quality = e.target.value; updateFilterBadge(); load(true); };
  $("evPersonChip").onclick = () => setPerson(0, "");
  $("evPerson").onchange = (e) => {
    const sel = e.target;
    setPerson(Number(sel.value) || 0, sel.value ? (sel.selectedOptions[0]?.textContent || "") : "");
  };
  $("evResetFilters").onclick = () => clearFilters(false);

  // Round 70: on phones the secondary filters move into a slide-over drawer
  // (the same DOM nodes are relocated, so every id and handler keeps working);
  // on desktop the "筛选" button collapses/expands the second row in place.
  function openFilterDrawer() {
    if (filterDrawer) return;
    const row2 = $("evBarRow2");
    const barEl = $("evBar");
    if (!row2 || !barEl) return;
    const d = drawer({
      title: "筛选事件",
      subtitle: "镜头、处理状态、短片状态、运动质量与人物",
      width: 420,
      fullMobile: true,
      html: `<div class="ev-filter-drawer" id="evFilterDrawerBody"></div>`,
      footer: `<button type="button" class="btn primary" data-close>完成</button>`,
      onClose: () => {
        if (row2.parentNode !== barEl) barEl.appendChild(row2);
        filterDrawer = null;
        const btn = $("evFilterToggle");
        if (btn) btn.setAttribute("aria-expanded", "false");
      },
    });
    filterDrawer = d;
    const body = d.body.querySelector("#evFilterDrawerBody");
    if (body) body.appendChild(row2);
    const btn = $("evFilterToggle");
    if (btn) btn.setAttribute("aria-expanded", "true");
  }
  $("evFilterToggle").onclick = () => {
    const btn = $("evFilterToggle");
    if (window.matchMedia("(max-width: 720px)").matches) { openFilterDrawer(); return; }
    const row2 = $("evBarRow2");
    if (!row2) return;
    const collapsed = row2.classList.toggle("collapsed");
    if (btn) btn.setAttribute("aria-expanded", collapsed ? "false" : "true");
  };

  // The 60-minute motion diagnostics moved from a permanent card in the list
  // flow into a drawer opened from the second filter row.
  async function loadMotionDiag() {
    const box = document.getElementById("evDiag");
    if (!box) return;
    box.innerHTML = `<div class="spin-row"><div class="spinner"></div>加载中…</div>`;
    try {
      const q = state.lens ? `?minutes=60&lens=${encodeURIComponent(state.lens)}` : "?minutes=60";
      const d = await api("/api/motion/diagnostics" + q);
      if (disposed) return;
      const ls = d.lenses || [];
      if (!ls.length) {
        box.innerHTML = emptyState({ icon: "events", title: "没有启用了移动检测的镜头", desc: "可在 设置 → 运动检测 中为镜头打开移动检测。" });
        return;
      }
      box.innerHTML = `<div class="table-wrap"><table class="tbl tight">
        <thead><tr><th>镜头</th><th class="num">帧</th><th class="num">事件</th><th class="num">最后分数</th><th class="num">变化格</th>
        <th class="num">确认</th><th class="num">环境</th><th class="num">小面积</th><th class="num">静态</th><th class="num">待复核</th>
        <th class="num">阈值</th><th>60 分钟事件（有切片/总数）</th></tr></thead><tbody>
        ${ls.map((l) => {
          const cnt = (l.counts || []).map((c) => `${esc(MOTION_QUALITY_LABEL[c.quality] || c.quality || "未分类")} ${c.clips || 0}/${c.events || 0}`).join("，") || "—";
          return `<tr><td>${esc(lensName(l.lens))}</td><td class="num">${l.frames || 0}</td><td class="num">${l.events || 0}</td>
            <td class="num">${(l.last_score || 0).toFixed(3)}</td><td class="num">${l.last_changed || 0}</td>
            <td class="num">${l.confirmed || 0}</td><td class="num">${l.env_changes || 0}</td><td class="num">${l.low_area || 0}</td>
            <td class="num">${l.static_suspect || 0}</td><td class="num">${l.needs_review || 0}</td>
            <td class="num mono">${l.threshold || 0} / ${l.min_area || 0} / ${l.env_luma || 0}</td><td class="fs-13">${cnt}</td></tr>`;
        }).join("")}
        </tbody></table></div>
        <div class="hint">「阈值」为 变化面积阈值 / 最小连通格数 / 亮度突跳阈值（本镜头实际生效值）。分类在事件写入时计算，旧事件为「未分类」。</div>`;
    } catch (e) {
      if (!disposed) box.innerHTML = `<div class="msg err">读取失败：${esc(e.message)}</div>`;
    }
  }
  function openDiagDrawer() {
    if (diagDrawer) return;
    const d = drawer({
      title: "移动检测诊断",
      subtitle: "最近 60 分钟：分类计数、最后分数与变化格数",
      width: 680,
      fullMobile: true,
      html: `<div id="evDiag"><div class="spin-row"><div class="spinner"></div>加载中…</div></div>`,
      footer: `<button type="button" class="btn" id="evDiagReload">${icon("refresh")}刷新诊断</button><button type="button" class="btn primary" data-close>关闭</button>`,
      onClose: () => { diagDrawer = null; },
    });
    diagDrawer = d;
    const rb = d.foot.querySelector("#evDiagReload");
    if (rb) rb.onclick = () => loadMotionDiag();
    loadMotionDiag();
  }
  $("evDiagBtn").onclick = openDiagDrawer;

  const offCloseBtn = $("evOffClose");
  if (offCloseBtn) offCloseBtn.onclick = () => {
    const s = $("evOffStrip");
    if (s) s.classList.add("hide");
    try { sessionStorage.setItem("kanjia_ev_off_dismissed", "1"); } catch (_) { /* ignore */ }
  };

  loadPersons();
  // Typing fires on every keystroke; wait for a pause so the server sees one
  // query instead of one per character.
  $("evQ").oninput = (e) => {
    const v = e.target.value.trim();
    clearTimeout(qTimer);
    qTimer = setTimeout(() => {
      if (disposed) return;
      if (v === state.q) return;
      state.q = v;
      load(true);
    }, 300);
  };
  $("evRange").onchange = (e) => {
    state.range = e.target.value; state.hour = null;
    $("evDenClear").classList.add("hide");
    updateDenTitle();
    updateFilterBadge();
    drawDensity();
    load(true);
  };

  // Defaults: on wide desktops the density strip is open and the secondary
  // filter row is expanded; on phones/tablets both stay collapsed so the event
  // grid gets the first screen (phones reach the filters through 筛选 (N)).
  $("evDenWrap").open = window.matchMedia("(min-width: 1024px)").matches;
  if (window.matchMedia("(min-width: 721px)").matches) {
    $("evFilterToggle").setAttribute("aria-expanded", "true");
  } else {
    $("evBarRow2").classList.add("collapsed");
    $("evFilterToggle").setAttribute("aria-expanded", "false");
  }
  updateFilterBadge();
  updateDenTitle();
  $("evReload").onclick = () => { drawDensity(); load(true); if (diagDrawer) loadMotionDiag(); };
  $("evClearSel").onclick = () => {
    state.selected.clear();
    grid.querySelectorAll(".ev-card").forEach((n) => { n.classList.remove("sel"); const p = n.querySelector("[data-pick]"); if (p) p.checked = false; });
    updateBatchBar();
  };
  $("evMark").onclick = async () => {
    const ids = [...state.selected];
    if (!ids.length) return;
    let ok = 0, failed = 0;
    for (const id of ids) {
      if (disposed) return;
      try { await api(`/api/events/${id}/handled`, { method: "POST", body: { handled: true } }); ok += 1; }
      catch { failed += 1; }
    }
    if (disposed) return;
    toast(`已处理 ${ok} 条${failed ? `，${failed} 条失败` : ""}`, failed ? "warn" : "ok");
    state.selected.clear();
    load(true);
  };
  $("evDel").onclick = async () => {
    const ids = [...state.selected];
    if (!ids.length) return;
    const ok = await confirmDialog({ title: "删除事件", text: `将删除选中的 ${ids.length} 条事件及其文件。`, danger: true, okText: "删除" });
    if (!ok || disposed) return;
    let deleted = 0, failed = 0;
    for (const id of ids) {
      if (disposed) return;
      try { await api("/api/events/" + id, { method: "DELETE" }); deleted += 1; }
      catch { failed += 1; }
    }
    if (disposed) return;
    toast(`已删除 ${deleted} 条${failed ? `，${failed} 条失败` : ""}`, failed ? "warn" : "ok");
    state.selected.clear();
    load(true);
  };

  const io = new IntersectionObserver((entries) => {
    if (entries.some((x) => x.isIntersecting) && state.more && !state.loading) load(false);
  }, { rootMargin: "300px" });
  io.observe($("evSentinel"));

  // Live updates. The server pushes every new event over SSE, so a doorway that
  // catches someone shows up without the operator pressing 刷新. The stream is
  // an optimisation, not a dependency: if it errors, EventSource retries on its
  // own and the manual button still works, which is why the chip only reports
  // the connection state instead of hiding the list.
  let es = null;
  const liveChip = $("evLive");
  const setLive = (on) => { if (liveChip) { liveChip.classList.toggle("on", on); liveChip.textContent = on ? "实时" : "重连中"; } };
  function showNewChip() {
    const b = $("evNew");
    if (!b) return;
    const n = pendingLive.length;
    b.classList.toggle("hide", n === 0 && !pendingOverflow);
    b.textContent = pendingOverflow ? "有新事件 · 点击刷新列表" : n ? `${n} 条新事件 · 点击查看` : "";
  }
  // New events are buffered behind a chip instead of re-rendering under the
  // operator's cursor. Applying them keeps the first visible card anchored so
  // the row being read does not jump away.
  function applyPending() {
    if (!pendingLive.length) { pendingOverflow = false; showNewChip(); return; }
    const anchor = [...grid.querySelectorAll(".ev-card")].find((n) => n.getBoundingClientRect().bottom > 0);
    const anchorId = anchor ? anchor.dataset.id : null;
    const anchorTop = anchor ? anchor.getBoundingClientRect().top : 0;
    const added = pendingLive;
    pendingLive = [];
    pendingIds.clear();
    pendingOverflow = false;
    for (const e of added) {
      if (state.items.some((x) => x.id === e.id)) continue;
      state.items.unshift(e);
      state.total += 1;
      if (state.summary) {
        const b = clipBucket(e.clip_state || "none");
        if (state.summary[b] != null) state.summary[b] += 1;
        state.summary.total += 1;
      }
    }
    renderGrid();
    renderBand();
    $("evCount").textContent = state.total === state.items.length
      ? `${state.total} 条`
      : `${state.items.length} / ${state.total} 条`;
    showNewChip();
    if (anchorId) {
      const now = grid.querySelector(`.ev-card[data-id="${anchorId}"]`);
      if (now) window.scrollBy(0, now.getBoundingClientRect().top - anchorTop);
    }
    persist();
    ensurePoll();
  }
  $("evNew").onclick = () => {
    // Overflowed buffer: the bounded queue dropped the middle, so fetch a
    // fresh list rather than show a partial patch.
    if (pendingOverflow) load(true);
    else applyPending();
  };
  function acceptLive(e) {
    if (state.type === "zone") {
      if (e.type !== "line" && e.type !== "dwell") return false;
    } else if (state.type && e.type !== state.type) return false;
    if (state.lens && e.lens_id !== state.lens) return false;
    if (state.handled === "0" && e.handled) return false;
    if (state.handled === "1" && !e.handled) return false;
    if (state.clip) {
      const playable = e.clip_state !== undefined
        ? (e.clip_state === "ready" || e.clip_state === "partial")
        : !!e.clip_path;
      if (state.clip === "1" && !playable) return false;
      if (state.clip === "0" && playable) return false;
    }
    if (state.clipState && clipBucket(e.clip_state || "none") !== state.clipState) return false;
    if (state.quality) {
      if (e.type !== "motion" || motionQualityOf(e) !== state.quality) return false;
    }
    // A text query or a person filter is a server-side judgement; guessing here
    // would show a card that the filter says should be hidden.
    if (state.q.trim() || state.person) return false;
    const start = e.start_ms || 0;
    if (state.hour != null) {
      if (start < state.hour || start >= state.hour + state.bucket) return false;
    } else {
      // Only events newer than the frozen list window are "new"; anything
      // inside the window belongs to the server's offset pages and would
      // shift them if inserted here.
      if (!state.windowTo || start <= state.windowTo) return false;
      if (state.windowFrom && start < state.windowFrom) return false;
    }
    return true;
  }
  function connectLive() {
    const t = localStorage.getItem("kanjia_token") || "";
    if (!t) return;
    try {
      es = new EventSource("/api/events/stream?t=" + encodeURIComponent(t));
    } catch (e) {
      setLive(false);
      return;
    }
    es.onopen = () => setLive(true);
    es.onerror = () => setLive(false);
    es.addEventListener("event", (ev) => {
      let note = null;
      try { note = JSON.parse(ev.data); } catch (e) { return; }
      const e = note && note.event;
      if (!e || !e.id || !acceptLive(e)) return;
      if (state.items.some((x) => x.id === e.id)) return;
      if (pendingIds.has(e.id)) return;
      if (pendingLive.length >= MAX_PENDING) { pendingOverflow = true; showNewChip(); return; }
      pendingIds.add(e.id);
      pendingLive.push(e);
      showNewChip();
    });
  }

  // Restore the loaded-page depth and scroll offset once the first page is
  // rendered. Extra pages are fetched sequentially and bounded by what had
  // been loaded before; a failed fetch stops the loop instead of spinning.
  async function restoreList() {
    if (!restore || disposed) return;
    while (!disposed && state.items.length < restore.loaded && state.more) {
      let ok;
      try { ok = await load(false); } catch (e) { console.error("restoreList", e); break; }
      if (!ok || disposed) break;
    }
    if (disposed) return;
    requestAnimationFrame(() => requestAnimationFrame(() => {
      if (disposed) return;
      if (restore.anchorId) {
        const card = grid.querySelector(`.ev-card[data-id="${restore.anchorId}"]`);
        if (card) {
          window.scrollBy(0, card.getBoundingClientRect().top - restore.anchorTop);
          return;
        }
      }
      if (restore.scrollY > 0) window.scrollTo(0, restore.scrollY);
    }));
  }

  drawDensity();
  load(true).then(() => { if (!disposed) return restoreList(); });
  connectLive();
  window.addEventListener("pagehide", persist);
  $("evDenClear").classList.toggle("hide", state.hour == null);
  if (query.id) detailTimer = setTimeout(() => { if (!disposed) openDetail(Number(query.id)); }, 120);

  function cleanup() {
    if (disposed) return;
    persist();
    disposed = true;
    loadSeq += 1;
    clearTimeout(qTimer);
    clearTimeout(detailTimer);
    clearTimeout(pollTimer);
    pollTimer = null;
    window.removeEventListener("resize", onEvResize);
    window.removeEventListener("kanjia:themechange", onEvTheme);
    document.removeEventListener("kanjia:theme", onEvTheme);
    window.removeEventListener("pagehide", persist);
    io.disconnect();
    if (es) { es.close(); es = null; }
    if (routeSignal) routeSignal.removeEventListener("abort", cleanup);
  }
  if (routeSignal) routeSignal.addEventListener("abort", cleanup, { once: true });
  return cleanup;
}
