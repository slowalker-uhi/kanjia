// workspace.js — pure state for the unified playback workspace (Round 50).
//
// Single-lens and multi-lens playback read and write ONE state object: day,
// main time (cursorMS), selected lenses, primary/focused lens, mode, layout,
// density and play state. Nothing here touches the DOM or the network, so the
// transitions that must survive a mode switch, a filter or a repeat seek are
// unit-tested in scripts/testing/workspace_test.mjs.

export const WS_MODES = ["single", "multi"];
export const WS_LAYOUTS = [1, 2, 4, 6];
export const WS_DENSITIES = ["focus", "screen", "timeline"];
export const WS_MAX_LENSES = 6;
export const WS_PLAY = {
  IDLE: "idle",
  PLAYING: "playing",
  PAUSED: "paused",
  LOCATING: "locating",
  PARTIAL: "partial",
  GAP: "gap",
  FAILED: "failed",
};
export const WS_LENS_AVAIL = {
  PLAYABLE: "playable",
  GAP: "gap",
  NONE: "no_recording",
  ERROR: "error",
};

export function normDay(s) {
  const m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(String(s ?? "").trim());
  return m ? `${m[1]}-${String(m[2]).padStart(2, "0")}-${String(m[3]).padStart(2, "0")}` : "";
}

export function dayKeyOf(ms) {
  const d = new Date(ms);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function dayBoundsOf(dayKey) {
  const from = new Date(dayKey + "T00:00:00").getTime();
  const d = new Date(from);
  d.setDate(d.getDate() + 1);
  return { from, to: d.getTime() };
}

export function clampCursor(ms, dayKey) {
  const { from, to } = dayBoundsOf(dayKey);
  const n = Number(ms);
  if (!Number.isFinite(n) || n <= 0) return from;
  return Math.min(Math.max(n, from), to - 1);
}

function uniqValid(ids, valid) {
  const out = [];
  for (const id of ids || []) {
    if (!id || !valid.has(id) || out.includes(id)) continue;
    out.push(id);
    if (out.length >= WS_MAX_LENSES) break;
  }
  return out;
}

export function createWorkspace({
  day, cursorMS = 0, lenses = [], mode = "single", layout = 2,
  density = "screen", primary = "", focused = "", playState = WS_PLAY.IDLE,
} = {}) {
  const d = normDay(day) || dayKeyOf(Date.now());
  const sel = (lenses || []).slice(0, WS_MAX_LENSES);
  const p = sel.includes(primary) ? primary : (sel[0] || "");
  return {
    day: d,
    cursorMS: clampCursor(cursorMS, d),
    lenses: sel,
    mode: WS_MODES.includes(mode) ? mode : "single",
    layout: WS_LAYOUTS.includes(Number(layout)) ? Number(layout) : 2,
    density: WS_DENSITIES.includes(density) ? density : "screen",
    primary: p,
    focused: sel.includes(focused) ? focused : p,
    playState: Object.values(WS_PLAY).includes(playState) ? playState : WS_PLAY.IDLE,
  };
}

// fromQuery builds the workspace from a deep link (?day=&lens=&lenses=&t=) or
// from the last saved selection. An explicit lens always opens single-lens
// playback; a bookmark's day/time is never reset to today.
export function fromQuery(query = {}, allLensIds = [], opts = {}) {
  const nowMS = opts.nowMS ?? Date.now();
  const valid = new Set(allLensIds);
  const saved = opts.saved || {};
  const day = normDay(query.day) || normDay(saved.day) || dayKeyOf(nowMS);
  const qLens = query.lens && valid.has(query.lens) ? query.lens : "";
  const qLensList = uniqValid(String(query.lenses || "").split(",").map((s) => s.trim()), valid);
  let lenses = qLensList;
  if (!lenses.length && qLens) lenses = [qLens];
  if (!lenses.length) lenses = uniqValid(saved.lenses || [], valid);
  if (!lenses.length) lenses = allLensIds.slice(0, Math.min(4, allLensIds.length));
  let mode = WS_MODES.includes(query.mode) ? query.mode : "";
  if (!mode) mode = qLens ? "single" : (WS_MODES.includes(saved.mode) ? saved.mode : "single");
  if (qLens && !query.mode) mode = "single";
  let primary = qLens || "";
  if (!primary && valid.has(query.focus)) primary = query.focus;
  if (!primary && saved.primary && lenses.includes(saved.primary)) primary = saved.primary;
  if (!primary) primary = lenses[0] || "";
  let cursorMS;
  if (query.t != null && query.t !== "" && Number.isFinite(Number(query.t))) {
    cursorMS = clampCursor(Number(query.t), day);
  } else if (saved.day === day && Number.isFinite(Number(saved.cursorMS)) && Number(saved.cursorMS) > 0) {
    cursorMS = clampCursor(Number(saved.cursorMS), day);
  } else {
    cursorMS = dayBoundsOf(day).from;
  }
  let layout = WS_LAYOUTS.includes(Number(query.layout)) ? Number(query.layout)
    : (WS_LAYOUTS.includes(Number(saved.layout)) ? Number(saved.layout)
      : (lenses.length >= 3 ? 4 : 2));
  return createWorkspace({
    day, cursorMS, lenses, mode, layout,
    density: opts.density || "screen", primary, focused: primary,
  });
}

export function toQuery(ws) {
  return {
    day: ws.day,
    mode: ws.mode,
    lens: ws.primary,
    lenses: ws.lenses.join(","),
    t: Math.round(ws.cursorMS),
    layout: ws.layout,
  };
}

export function setDay(ws, day) {
  const d = normDay(day) || ws.day;
  return { ...ws, day: d, cursorMS: dayBoundsOf(d).from, playState: WS_PLAY.IDLE };
}

export function setCursor(ws, ms) {
  return { ...ws, cursorMS: clampCursor(ms, ws.day) };
}

export function setLenses(ws, ids, allLensIds) {
  const valid = new Set(allLensIds || ws.lenses);
  let sel = uniqValid(ids, valid);
  if (!sel.length) sel = ws.lenses.slice(0, WS_MAX_LENSES);
  const primary = sel.includes(ws.primary) ? ws.primary : sel[0];
  const focused = sel.includes(ws.focused) ? ws.focused : primary;
  return { ...ws, lenses: sel, primary, focused };
}

export function setMode(ws, mode) {
  if (!WS_MODES.includes(mode)) return ws;
  return { ...ws, mode };
}

export function setLayout(ws, layout) {
  const n = Number(layout);
  if (!WS_LAYOUTS.includes(n)) return ws;
  return { ...ws, layout: n };
}

export function setDensity(ws, density) {
  if (!WS_DENSITIES.includes(density)) return ws;
  return { ...ws, density };
}

export function setPlayState(ws, ps) {
  if (!Object.values(WS_PLAY).includes(ps)) return ws;
  return { ...ws, playState: ps };
}

export function setPrimary(ws, id) {
  if (!ws.lenses.includes(id)) return ws;
  return { ...ws, primary: id, focused: id };
}

export function setFocused(ws, id) {
  if (!ws.lenses.includes(id)) return ws;
  return { ...ws, focused: id };
}

export function activeLenses(ws) {
  return ws.mode === "single" ? (ws.primary ? [ws.primary] : []) : ws.lenses.slice();
}

export function effectiveLayout(ws) {
  return ws.mode === "single" ? 1 : ws.layout;
}

// lensAvailability answers "does this lens have a recording at ms?" from the
// day's segment list (null means the day's request failed).
export function lensAvailability(segments, ms) {
  if (segments == null) return WS_LENS_AVAIL.ERROR;
  if (!segments.length) return WS_LENS_AVAIL.NONE;
  for (let i = 0; i < segments.length; i++) {
    const s = segments[i];
    if (ms >= s.start_ms && (ms < s.end_ms || (i === segments.length - 1 && ms <= s.end_ms))) {
      return WS_LENS_AVAIL.PLAYABLE;
    }
  }
  return WS_LENS_AVAIL.GAP;
}

export function pickerItems(lenses, segmentsByLens, errors, ms) {
  return lenses.map((l) => {
    const failed = errors && errors.has(l.id);
    const segs = failed ? null : (segmentsByLens.get(l.id) || []);
    return {
      id: l.id,
      name: l.name || l.id,
      camName: l.camName || "",
      state: lensAvailability(segs, ms),
    };
  });
}

export function filterPicker(items, filter) {
  if (filter === "playable") return items.filter((it) => it.state === WS_LENS_AVAIL.PLAYABLE);
  return items.slice();
}

export const AVAIL_LABEL = {
  playable: "有录像",
  gap: "空档",
  no_recording: "当天无录像",
  error: "读取失败",
};

// locateCounts summarizes per-pane states for the locate bar.
export function locateCounts(states) {
  const c = { total: 0, loading: 0, ready: 0, gap: 0, failed: 0, tail: 0, unsupported: 0 };
  for (const st of states) {
    const s = typeof st === "string" ? st : (st && st.state);
    c.total++;
    if (s === "ready" || s === "playing" || s === "paused") c.ready++;
    else if (s === "gap" || s === "no_recording") c.gap++;
    else if (s === "after_last") c.tail++;
    else if (s === "unsupported") c.unsupported++;
    else if (s === "error" || s === "stale") c.failed++;
    else c.loading++;
  }
  return c;
}

// driftInfo describes one pane against the master clock from real video
// metadata (currentTime + the wall time of currentTime 0). No frame yet or no
// playable segment are stated as such — never a fake 0 s.
export function driftInfo({ state, baseMS, currentTime, clockMS, ready, threshold = 2000 }) {
  // Round 68 (KJ-R67-008): the live tail is not a gap and not a failure.
  if (state === "after_last") return { label: "已到录像末尾", kind: "none", delta: null };
  if (state === "unsupported") return { label: "编码不支持", kind: "none", delta: null };
  if (state === "gap" || state === "no_recording" || state === "error") {
    return { label: "无可播片段", kind: "none", delta: null };
  }
  if (!ready || !Number.isFinite(currentTime)) return { label: "待首帧", kind: "pending", delta: null };
  if (!baseMS) return { label: "待首帧", kind: "pending", delta: null };
  const wall = baseMS + Math.max(0, currentTime) * 1000;
  const delta = wall - clockMS;
  if (Math.abs(delta) <= threshold) return { label: "已对齐", kind: "ok", delta };
  if (delta < 0) return { label: `已落后 ${(Math.abs(delta) / 1000).toFixed(1)} 秒`, kind: "behind", delta };
  return { label: "正在校正", kind: "ahead", delta };
}

// loadSaved reads the last workspace selection (lenses/mode/layout/day).
export function loadSaved() {
  try {
    const raw = JSON.parse(localStorage.getItem("kanjia_ws") || "{}");
    return raw && typeof raw === "object" ? raw : {};
  } catch {
    return {};
  }
}

export function saveState(ws) {
  try {
    localStorage.setItem("kanjia_ws", JSON.stringify({
      day: ws.day, lenses: ws.lenses, mode: ws.mode, layout: ws.layout,
      primary: ws.primary, cursorMS: ws.cursorMS,
    }));
  } catch {}
}

// ---- Round 66: recorded-day availability (pure, unit-tested) -------------
// GET /api/recordings/days returns only days that really have indexed recording
// segments: [{ day: "YYYY-MM-DD", segment_count, lens_count }], newest first.
// Everything below is about that list: which day to open by default, how the
// prev/next buttons step over days without recordings, and what a typed or
// deep-linked date may become. A future day is never a valid day.

export function recordedDayKeys(days) {
  const seen = new Set();
  const out = [];
  for (const d of days || []) {
    const k = normDay(d && d.day);
    if (!k || seen.has(k)) continue;
    seen.add(k);
    out.push(k);
  }
  return out.sort();
}

export function dayStatsOf(days, day) {
  const k = normDay(day);
  for (const d of days || []) {
    if (d && normDay(d.day) === k) {
      return {
        day: k,
        segment_count: Math.max(0, Number(d.segment_count) || 0),
        lens_count: Math.max(0, Number(d.lens_count) || 0),
      };
    }
  }
  return null;
}

// pickRecordedDay returns the most recent recorded day at or before today.
export function pickRecordedDay(days, nowDay) {
  const today = normDay(nowDay) || dayKeyOf(Date.now());
  const keys = recordedDayKeys(days).filter((k) => k <= today);
  return keys.length ? keys[keys.length - 1] : "";
}

// stepRecordedDay jumps to the previous (dir<0) or next (dir>0) day that has
// recordings; "" when there is none. It never returns a future day.
export function stepRecordedDay(days, day, dir, nowDay) {
  const today = normDay(nowDay) || dayKeyOf(Date.now());
  const cur = normDay(day);
  const keys = recordedDayKeys(days).filter((k) => k <= today);
  if (!keys.length) return "";
  if (!cur) return dir > 0 ? keys[0] : keys[keys.length - 1];
  if (dir > 0) {
    for (const k of keys) if (k > cur) return k;
    return "";
  }
  for (let i = keys.length - 1; i >= 0; i--) if (keys[i] < cur) return keys[i];
  return "";
}

// nearestRecordedDay is the closest recorded day to `day` (ties prefer the
// later day). Used by the empty state's "跳到最近录像日期" action.
export function nearestRecordedDay(days, day, nowDay) {
  const today = normDay(nowDay) || dayKeyOf(Date.now());
  const keys = recordedDayKeys(days).filter((k) => k <= today);
  if (!keys.length) return "";
  const cur = normDay(day);
  if (!cur) return keys[keys.length - 1];
  const target = dayBoundsOf(cur).from;
  let best = keys[0];
  let bestD = Math.abs(dayBoundsOf(best).from - target);
  for (const k of keys) {
    const dd = Math.abs(dayBoundsOf(k).from - target);
    if (dd < bestD || (dd === bestD && k > best)) { best = k; bestD = dd; }
  }
  return best;
}

// normalizeDayInput turns a date-input value into a selectable day: a future
// date is clamped to today (never treated as a day with recordings); garbage
// returns "".
export function normalizeDayInput(value, nowDay) {
  const today = normDay(nowDay) || dayKeyOf(Date.now());
  const d = normDay(value);
  if (!d) return "";
  // normDay only checks the shape (2026-13-40 passes it), so validate the
  // calendar date before clamping: a nonexistent date is not "future".
  const [y, mo, da] = d.split("-").map(Number);
  const dt = new Date(y, mo - 1, da, 12);
  if (dt.getFullYear() !== y || dt.getMonth() !== mo - 1 || dt.getDate() !== da) return "";
  return d > today ? today : d;
}
