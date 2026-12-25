// util.js — formatting + small helpers shared by every view.

export const pad = (n, w = 2) => String(n).padStart(w, "0");

export function fmtB(n) {
  n = Number(n) || 0;
  const u = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i ? n.toFixed(n < 10 ? 2 : 1) : n.toFixed(0)) + " " + u[i];
}

export const fmtT = (ms) => new Date(ms).toLocaleString("zh-CN", { hour12: false });
export const fmtHM = (ms) => { const d = new Date(ms); return pad(d.getHours()) + ":" + pad(d.getMinutes()); };
export const fmtHMS = (ms) => { const d = new Date(ms); return pad(d.getHours()) + ":" + pad(d.getMinutes()) + ":" + pad(d.getSeconds()); };
export const fmtDate = (ms) => { const d = new Date(ms); return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()); };

// fmtWhen keeps a list of events readable across days: today only needs the
// clock, anything older needs the date in front of it, and last year needs the
// year too. Same-day comparison is local-midnight based, not a 24h window, so
// 00:10 today and 23:50 yesterday never look like the same day.
export const startOfDay = (ms) => { const d = new Date(ms); d.setHours(0, 0, 0, 0); return d.getTime(); };
export const fmtWhen = (ms, nowMs = Date.now()) => {
  const d = new Date(ms);
  const hm = pad(d.getHours()) + ":" + pad(d.getMinutes());
  const today = startOfDay(nowMs);
  if (ms >= today) return hm;
  const y = new Date(today);
  y.setFullYear(y.getFullYear() - 1);
  const md = pad(d.getMonth() + 1) + "-" + pad(d.getDate()) + " " + hm;
  if (ms >= y.getTime()) return md;
  return d.getFullYear() + "-" + md;
};

// fmtDayLabel is the separator text used between event cards: today and
// yesterday get words, everything else gets a weekday so a 30 day list can be
// scanned without counting.
export function fmtDayLabel(ms, nowMs = Date.now()) {
  const today = startOfDay(nowMs);
  if (ms >= today) return "今天";
  if (ms >= today - 86400e3) return "昨天";
  const d = new Date(ms);
  const wd = "日一二三四五六"[d.getDay()];
  const y = d.getFullYear() === new Date(nowMs).getFullYear() ? "" : d.getFullYear() + " 年 ";
  return y + (d.getMonth() + 1) + " 月 " + d.getDate() + " 日 周" + wd;
}

export function fmtDur(ms) {
  const s = Math.max(0, Math.round(ms / 1000));
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), x = s % 60;
  return h ? `${h}:${pad(m)}:${pad(x)}` : `${m}:${pad(x)}`;
}

export function fmtAgo(ms) {
  const d = Date.now() - ms;
  if (d < 60e3) return "刚刚";
  if (d < 3600e3) return Math.floor(d / 60e3) + " 分钟前";
  if (d < 86400e3) return Math.floor(d / 3600e3) + " 小时前";
  return Math.floor(d / 86400e3) + " 天前";
}

export const dayStart = (key) => new Date(key + "T00:00:00").getTime();
export const dayKey = (ms) => fmtDate(ms);
export const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

export function debounce(fn, wait = 200) {
  let t = 0;
  const wrapped = (...args) => { clearTimeout(t); t = setTimeout(() => fn(...args), wait); };
  wrapped.cancel = () => clearTimeout(t);
  return wrapped;
}

export const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export const TYPE_LABEL = { person: "人", vehicle: "车", pet: "宠物", motion: "移动", object: "物体", line: "越线", dwell: "停留" };
export const TYPE_COLOR = { person: "#f87171", vehicle: "#60a5fa", pet: "#fbbf24", motion: "#c084fc", object: "#94a3b8", line: "#38bdf8", dwell: "#fb923c" };
export const labelOf = (t) => TYPE_LABEL[t] || t;

// Motion event governance labels (KJ-R45). The classification is written on
// the event row at detection time and never replaces the original event.
export const MOTION_QUALITY_LABEL = {
  confirmed_motion: "确认移动",
  environment_change: "疑似环境变化",
  static_suspect: "疑似静态/重复画面",
  low_area_noise: "小面积噪声",
  needs_review: "待复核",
  unclassified: "未分类",
};
export const MOTION_REASON_LABEL = {
  large_motion: "变化面积大、相邻帧持续",
  moderate_motion: "变化面积中等",
  luma_jump: "画面亮度突跳（可能为红外/曝光切换）",
  global_change: "整幅画面同时变化（环境光/切换）",
  small_region: "变化区域过小或过于分散",
  near_duplicate: "相邻帧几乎相同",
  same_scene: "十分钟内出现相同场景",
  unclassified: "",
};
export const motionQualityOf = (e) => (e && e.motion_quality) || (e && e.type === "motion" ? "unclassified" : "");
export const motionQualityLabel = (e) => {
  const q = motionQualityOf(e);
  return q ? (MOTION_QUALITY_LABEL[q] || q) : "";
};

// Theme palette: canvas code cannot use CSS variables directly, so read the
// computed custom properties once per theme and cache them. Invalidated when
// the theme changes (window "kanjia:themechange" or legacy document "kanjia:theme").
let _pal = null;
export function invalidatePalette() { _pal = null; }
if (typeof window !== "undefined") {
  window.addEventListener("kanjia:themechange", invalidatePalette);
}
if (typeof document !== "undefined") {
  document.addEventListener("kanjia:theme", invalidatePalette);
}
export function cssVar(name, fallback = "") {
  try {
    const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
    return v || fallback;
  } catch (_) { return fallback; }
}
export function themePalette() {
  if (_pal) return _pal;
  const cs = typeof document !== "undefined" ? getComputedStyle(document.documentElement) : null;
  const get = (name, fb) => { try { return (cs && cs.getPropertyValue(name).trim()) || fb; } catch (_) { return fb; } };
  _pal = {
    track: get("--tl-track", "#141a24"),
    tick: get("--tl-tick", "#253041"),
    label: get("--tl-label", "#8896aa"),
    failed: get("--tl-failed", "rgba(148,163,184,0.18)"),
    failedText: get("--tl-failed-text", "#94a3b8"),
    eventOnly: get("--tl-event-only", "rgba(234,179,8,0.85)"),
    segment: get("--tl-segment", "#3b82f6"),
    sel: get("--tl-sel", "rgba(59,130,246,0.22)"),
    selEdge: get("--tl-sel-edge", "rgba(96,165,250,0.92)"),
    playhead: get("--tl-playhead", "#eef2f7"),
    hover: get("--tl-hover", "rgba(238,242,247,0.22)"),
    span: get("--tl-span", "rgba(59,130,246,0.30)"),
    matte: get("--media-matte", "#07090d"),
    chart: {
      grid: get("--chart-grid", "rgba(226,232,240,0.10)"),
      axis: get("--chart-axis", "#8896aa"),
      empty: get("--chart-empty", "#1e2634"),
      focus: get("--chart-focus", "#eef2f7"),
      focusFill: get("--chart-focus-fill", "rgba(59,130,246,0.18)"),
    },
    types: {
      person: get("--ev-person", TYPE_COLOR.person),
      vehicle: get("--ev-vehicle", TYPE_COLOR.vehicle),
      pet: get("--ev-pet", TYPE_COLOR.pet),
      motion: get("--ev-motion", TYPE_COLOR.motion),
      object: get("--ev-object", TYPE_COLOR.object),
      line: get("--ev-line", TYPE_COLOR.line),
      dwell: get("--ev-dwell", TYPE_COLOR.dwell),
    },
  };
  return _pal;
}

// getEventTypeColor resolves the current theme's WCAG AA event color token
// (--ev-person / --ev-vehicle / --ev-pet / --ev-motion / --ev-object / --ev-line / --ev-dwell).
export function getEventTypeColor(type) {
  const pal = themePalette();
  return pal.types[type] || pal.types.object;
}
export const colorOf = (t) => getEventTypeColor(t);

// fmtHMS etc. above; fmtClockLabel is used by playback/sync headers.
export const fmtClockLabel = (ms) => {
  const d = new Date(ms);
  return pad(d.getHours()) + ":" + pad(d.getMinutes()) + ":" + pad(d.getSeconds());
};
