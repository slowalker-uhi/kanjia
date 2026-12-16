// evctx.js — per-tab, bounded context for the events → playback → events loop.
// sessionStorage keeps the operator's filters, loaded page count, scroll
// position and the source event while moving between views and across a
// browser Back. Nothing here is written to the URL, the server or logs; only
// identifiers and numbers, never names, media URLs or tokens.

const V = 1;
const LIST = "kanjia.evlist";
const SOURCE = "kanjia.evsource";

function read(key) {
  try {
    const raw = sessionStorage.getItem(key);
    if (!raw) return null;
    const v = JSON.parse(raw);
    return v && v.v === V ? v : null;
  } catch {
    return null;
  }
}

function write(key, value) {
  try {
    if (value == null) sessionStorage.removeItem(key);
    else sessionStorage.setItem(key, JSON.stringify({ ...value, v: V }));
  } catch {
    // Private mode or a full quota: the navigation still works, it just does
    // not remember the list state.
  }
}

function num(v, fallback = 0) {
  const n = Number(v);
  return Number.isFinite(n) ? n : fallback;
}

function str(v, max) {
  return typeof v === "string" ? v.slice(0, max) : "";
}

export function saveEventList(s) {
  write(LIST, {
    type: str(s.type, 20),
    lens: str(s.lens, 64),
    handled: str(s.handled, 1),
    clip: str(s.clip, 1),
    q: str(s.q, 120),
    person: Math.max(0, num(s.person)),
    personName: str(s.personName, 80),
    range: ["1d", "7d", "30d", "all"].includes(s.range) ? s.range : "7d",
    hour: s.hour == null ? null : num(s.hour, null),
    bucket: num(s.bucket, 3600e3),
    loaded: Math.max(0, num(s.loaded)),
    scrollY: Math.max(0, num(s.scrollY)),
  });
}

export function readEventList() {
  return read(LIST);
}

export function clearEventList() {
  write(LIST, null);
}

export function saveEventSource(e) {
  write(SOURCE, {
    id: num(e.id),
    type: str(e.type, 20),
    lens: str(e.lens, 64),
    start: num(e.start),
    end: Math.max(num(e.start), num(e.end)),
    clip: !!e.clip,
  });
}

export function readEventSource() {
  return read(SOURCE);
}

export function clearEventSource() {
  write(SOURCE, null);
}
