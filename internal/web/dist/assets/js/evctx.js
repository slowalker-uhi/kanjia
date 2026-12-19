// evctx.js — per-tab, bounded context for the events → playback → events loop.
// Only anonymous identifiers and numbers are persisted (sessionStorage), only
// for the signed-in user, and only for TTL_MS. Free text (search phrase, person
// display name) stays in module memory for the same page session and is never
// written to storage, the URL, the server or logs.

const V = 2;
const LIST = "kanjia.evlist";
const SOURCE = "kanjia.evsource";
const TTL_MS = 30 * 60e3;
const MAX_LOADED = 2000;
const MAX_SCROLL = 1e7;
const RANGES = ["1d", "7d", "30d", "all"];
const BUCKETS = [3600e3, 86400e3];
const CLIP_STATES = ["playable", "generating", "recoverable", "unavailable"];

// Same-document memory: survives view switches, never a reload.
let mem = { user: "", q: "", personName: "" };

function read(key, user) {
  try {
    const raw = sessionStorage.getItem(key);
    if (!raw) return null;
    const v = JSON.parse(raw);
    if (!v || v.v !== V) return null;
    if (!user || v.u !== user) return null;
    const now = Date.now();
    if (!Number.isFinite(v.at) || v.at > now + 60e3 || now - v.at > TTL_MS) return null;
    return v;
  } catch {
    return null;
  }
}

function write(key, value, user) {
  try {
    if (value == null) sessionStorage.removeItem(key);
    else sessionStorage.setItem(key, JSON.stringify({ ...value, v: V, u: user || "", at: Date.now() }));
  } catch {
    // Private mode or a full quota: the navigation still works, it just does
    // not remember the list state.
  }
}

function num(v, fallback = 0) {
  const n = Number(v);
  return Number.isFinite(n) ? n : fallback;
}

function int(v, min, max, fallback = 0) {
  const n = Math.trunc(Number(v));
  if (!Number.isFinite(n)) return fallback;
  return Math.min(max, Math.max(min, n));
}

function str(v, max) {
  return typeof v === "string" ? v.slice(0, max) : "";
}

export function saveEventList(s) {
  const user = str(s.user, 64);
  mem = { user, q: str(s.q, 120), personName: str(s.personName, 80) };
  write(LIST, {
    type: str(s.type, 20),
    lens: str(s.lens, 64),
    handled: ["", "0", "1"].includes(s.handled) ? s.handled : "",
    clip: ["", "0", "1"].includes(s.clip) ? s.clip : "",
    clipState: CLIP_STATES.includes(s.clipState) ? s.clipState : "",
    person: int(s.person, 0, 1e12, 0),
    range: RANGES.includes(s.range) ? s.range : "7d",
    hour: s.hour == null ? null : num(s.hour, null),
    bucket: BUCKETS.includes(Number(s.bucket)) ? Number(s.bucket) : 3600e3,
    windowFrom: int(s.windowFrom, 0, 1e14, 0),
    windowTo: int(s.windowTo, 0, 1e14, 0),
    loaded: int(s.loaded, 0, MAX_LOADED, 0),
    scrollY: int(s.scrollY, 0, MAX_SCROLL, 0),
    anchorId: int(s.anchorId, 0, 1e12, 0),
    anchorTop: int(s.anchorTop, -4000, 4000, 0),
  }, user);
}

export function readEventList(user) {
  const v = read(LIST, user);
  if (!v) return null;
  const same = mem.user === user;
  return {
    type: str(v.type, 20),
    lens: str(v.lens, 64),
    handled: ["", "0", "1"].includes(v.handled) ? v.handled : "",
    clip: ["", "0", "1"].includes(v.clip) ? v.clip : "",
    clipState: CLIP_STATES.includes(v.clipState) ? v.clipState : "",
    person: int(v.person, 0, 1e12, 0),
    personName: same ? mem.personName : "",
    q: same ? mem.q : "",
    range: RANGES.includes(v.range) ? v.range : "7d",
    hour: v.hour == null ? null : num(v.hour, null),
    bucket: BUCKETS.includes(Number(v.bucket)) ? Number(v.bucket) : 3600e3,
    windowFrom: int(v.windowFrom, 0, 1e14, 0),
    windowTo: int(v.windowTo, 0, 1e14, 0),
    loaded: int(v.loaded, 0, MAX_LOADED, 0),
    scrollY: int(v.scrollY, 0, MAX_SCROLL, 0),
    anchorId: int(v.anchorId, 0, 1e12, 0),
    anchorTop: int(v.anchorTop, -4000, 4000, 0),
  };
}

export function clearEventList() {
  write(LIST, null, "");
}

export function saveEventSource(e, user) {
  write(SOURCE, {
    id: int(e.id, 0, 1e12, 0),
    type: str(e.type, 20),
    lens: str(e.lens, 64),
    start: int(e.start, 0, 1e14, 0),
    end: Math.max(int(e.start, 0, 1e14, 0), int(e.end, 0, 1e14, 0)),
    clip: !!e.clip,
  }, str(user, 64));
}

export function readEventSource(user) {
  const v = read(SOURCE, user);
  if (!v) return null;
  return {
    id: int(v.id, 0, 1e12, 0),
    type: str(v.type, 20),
    lens: str(v.lens, 64),
    start: int(v.start, 0, 1e14, 0),
    end: int(v.end, 0, 1e14, 0),
    clip: !!v.clip,
  };
}

export function clearEventSource() {
  write(SOURCE, null, "");
}

// Everything tied to the signed-in identity goes away together: logout, a 401,
// or a different account taking over this tab.
export function clearEventCtx() {
  mem = { user: "", q: "", personName: "" };
  try {
    sessionStorage.removeItem(LIST);
    sessionStorage.removeItem(SOURCE);
  } catch {}
}
