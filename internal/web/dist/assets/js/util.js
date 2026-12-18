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
export const TYPE_COLOR = { person: "#f85149", vehicle: "#4493f8", pet: "#d29922", motion: "#a371f7", object: "#8b949e", line: "#38bdf8", dwell: "#fbbf24" };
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
// the theme changes (kanjia:theme event).
let _pal = null;
export function invalidatePalette() { _pal = null; }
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
    track: get("--tl-track", "#141a23"),
    tick: get("--tl-tick", "#232c39"),
    label: get("--tl-label", "#7b8899"),
    failed: get("--tl-failed", "rgba(139,148,158,.18)"),
    failedText: get("--tl-failed-text", "#8b949e"),
    eventOnly: get("--tl-event-only", "rgba(210,153,34,.85)"),
    segment: get("--tl-segment", "#2f81f7"),
    sel: get("--tl-sel", "rgba(68,147,248,.22)"),
    selEdge: get("--tl-sel-edge", "rgba(68,147,248,.9)"),
    playhead: get("--tl-playhead", "#e7edf5"),
    hover: get("--tl-hover", "rgba(231,237,245,.22)"),
    span: get("--tl-span", "rgba(47,129,247,.30)"),
    matte: get("--media-matte", "#0b0e13"),
    types: {
      person: get("--type-person", TYPE_COLOR.person),
      vehicle: get("--type-vehicle", TYPE_COLOR.vehicle),
      pet: get("--type-pet", TYPE_COLOR.pet),
      motion: get("--type-motion", TYPE_COLOR.motion),
      object: get("--type-object", TYPE_COLOR.object),
      line: get("--type-line", TYPE_COLOR.line),
      dwell: get("--type-dwell", TYPE_COLOR.dwell),
    },
  };
  return _pal;
}
export const colorOf = (t) => themePalette().types[t] || themePalette().types.object;

// fmtHMS etc. above; fmtClockLabel is used by playback/sync headers.
export const fmtClockLabel = (ms) => {
  const d = new Date(ms);
  return pad(d.getHours()) + ":" + pad(d.getMinutes()) + ":" + pad(d.getSeconds());
};
