// Run: node --test scripts/testing/workspace_test.mjs
//
// Round 50: pure-logic tests for the unified playback workspace state
// (internal/web/dist/assets/js/workspace.js). No DOM, no browser.
import test from "node:test";
import assert from "node:assert/strict";
import {
  WS_MODES, WS_LAYOUTS, WS_DENSITIES, WS_MAX_LENSES, WS_PLAY, WS_LENS_AVAIL,
  normDay, dayKeyOf, dayBoundsOf, clampCursor, createWorkspace,
  fromQuery, toQuery, setDay, setCursor, setLenses, setMode, setLayout,
  setDensity, setPlayState, setPrimary, setFocused, activeLenses,
  effectiveLayout, lensAvailability, pickerItems, filterPicker, AVAIL_LABEL,
  locateCounts, driftInfo,
  recordedDayKeys, dayStatsOf, pickRecordedDay, stepRecordedDay, nearestRecordedDay, normalizeDayInput,
  TAIL_PHASE, tailPhase, segmentIndexDiff, classifyTailEvidence, TAIL_EVIDENCE, tailEvidenceText,
} from "../../internal/web/dist/assets/js/workspace.js";

const DAY = "2026-12-20";
const T0 = dayBoundsOf(DAY).from;
const ALL = ["l1", "l2", "l3", "l4", "l5", "l6", "l7"];
const seg = (id, start, end) => ({ id, start_ms: start, end_ms: end, codec: "hevc" });

test("fromQuery: explicit lens opens single-lens with that lens primary", () => {
  const ws = fromQuery({ day: DAY, lens: "l3", t: String(T0 + 90_000) }, ALL);
  assert.equal(ws.mode, "single");
  assert.equal(ws.primary, "l3");
  assert.deepEqual(ws.lenses, ["l3"]);
  assert.equal(ws.cursorMS, T0 + 90_000);
});

test("fromQuery: a bookmark keeps its day and time (never resets to today)", () => {
  const dayFrom = dayBoundsOf("2026-12-18").from;
  const ws = fromQuery({ day: "2026-12-18", lenses: "l1,l2", mode: "multi", t: String(dayFrom + 3600_000), layout: "4" }, ALL);
  assert.equal(ws.day, "2026-12-18");
  assert.equal(ws.cursorMS, dayFrom + 3600_000);
  assert.equal(ws.mode, "multi");
  assert.deepEqual(ws.lenses, ["l1", "l2"]);
  assert.equal(ws.layout, 4);
});

test("fromQuery: saved selection is the fallback; invalid lens ids are dropped", () => {
  const saved = { day: DAY, lenses: ["l2", "l9", "l2", "l4"], mode: "multi", layout: 4, primary: "l4", cursorMS: T0 + 5000 };
  const ws = fromQuery({}, ALL, { saved, nowMS: T0 + 123456 });
  assert.equal(ws.day, DAY);
  assert.deepEqual(ws.lenses, ["l2", "l4"]);
  assert.equal(ws.mode, "multi");
  assert.equal(ws.primary, "l4");
  assert.equal(ws.cursorMS, T0 + 5000);
});

test("fromQuery: a saved cursor from another day is not carried over", () => {
  const saved = { day: "2026-12-19", cursorMS: T0 + 5000, lenses: ["l1"], mode: "single" };
  const ws = fromQuery({ day: DAY }, ALL, { saved, nowMS: T0 });
  assert.equal(ws.day, DAY);
  assert.equal(ws.cursorMS, T0);
});

test("toQuery round-trips through fromQuery with the same day, time, lenses and mode", () => {
  const ws0 = fromQuery({ day: DAY, lenses: "l1,l3,l5", mode: "multi", t: String(T0 + 77_000), layout: "4" }, ALL);
  const q = toQuery(ws0);
  const ws1 = fromQuery(q, ALL);
  assert.equal(ws1.day, ws0.day);
  assert.equal(ws1.cursorMS, ws0.cursorMS);
  assert.deepEqual(ws1.lenses, ws0.lenses);
  assert.equal(ws1.mode, ws0.mode);
  assert.equal(ws1.layout, ws0.layout);
  assert.equal(ws1.primary, ws0.primary);
});

test("setMode keeps day, time, lenses, primary and focused untouched", () => {
  const ws = fromQuery({ day: DAY, lenses: "l1,l2,l3", mode: "multi", t: String(T0 + 42_000) }, ALL);
  const single = setMode(ws, "single");
  assert.equal(single.mode, "single");
  assert.equal(single.day, ws.day);
  assert.equal(single.cursorMS, ws.cursorMS);
  assert.deepEqual(single.lenses, ws.lenses);
  assert.equal(single.primary, ws.primary);
  assert.equal(single.focused, ws.focused);
  const multi = setMode(single, "multi");
  assert.equal(multi.mode, "multi");
  assert.equal(multi.cursorMS, ws.cursorMS);
  assert.deepEqual(multi.lenses, ws.lenses);
  assert.equal(setMode(ws, "bogus").mode, "multi");
});

test("setDay moves to the day start and resets play state to idle", () => {
  const ws = setPlayState(fromQuery({ day: DAY, t: String(T0 + 50_000) }, ALL), WS_PLAY.PLAYING);
  const next = setDay(ws, "2026-12-21");
  assert.equal(next.day, "2026-12-21");
  assert.equal(next.cursorMS, dayBoundsOf("2026-12-21").from);
  assert.equal(next.playState, WS_PLAY.IDLE);
  assert.equal(setDay(ws, "not-a-day").day, DAY);
});

test("setCursor clamps into the day and setPlayState ignores unknown values", () => {
  const ws = createWorkspace({ day: DAY, lenses: ["l1"] });
  assert.equal(setCursor(ws, T0 - 1).cursorMS, T0);
  assert.equal(setCursor(ws, T0 + 999 * 3600_000).cursorMS, dayBoundsOf(DAY).to - 1);
  assert.equal(setPlayState(ws, "nope").playState, WS_PLAY.IDLE);
  assert.equal(setPlayState(ws, WS_PLAY.PAUSED).playState, WS_PLAY.PAUSED);
});

test("setLenses dedupes, caps at 6, never empties, and repairs primary/focused", () => {
  const ws = fromQuery({ day: DAY, lenses: "l1,l2", mode: "multi", focus: "l2" }, ALL);
  const next = setLenses(ws, ["l3", "l3", "l9", "l4", "l5", "l6", "l7", "l1", "l2", "l8"], ALL);
  assert.deepEqual(next.lenses, ["l3", "l4", "l5", "l6", "l7", "l1"]);
  assert.equal(next.lenses.length, WS_MAX_LENSES);
  assert.equal(next.primary, "l3");
  assert.equal(next.focused, "l3");
  // Removing the primary lens falls back to the first remaining lens.
  const removed = setLenses(next, ["l4", "l5"], ALL);
  assert.deepEqual(removed.lenses, ["l4", "l5"]);
  assert.equal(removed.primary, "l4");
  assert.equal(removed.focused, "l4");
  // An empty selection is rejected: the previous selection stays.
  assert.deepEqual(setLenses(removed, [], ALL).lenses, ["l4", "l5"]);
});

test("setLayout/setDensity validate and activeLenses/effectiveLayout follow the mode", () => {
  const ws = fromQuery({ day: DAY, lenses: "l1,l2,l3", mode: "multi" }, ALL);
  assert.equal(setLayout(ws, 6).layout, 6);
  assert.equal(setLayout(ws, 3).layout, ws.layout);
  assert.equal(setDensity(ws, "timeline").density, "timeline");
  assert.equal(setDensity(ws, "x").density, ws.density);
  assert.deepEqual(activeLenses(ws), ["l1", "l2", "l3"]);
  assert.equal(effectiveLayout(ws), 4);
  const single = setMode(ws, "single");
  assert.deepEqual(activeLenses(single), [single.primary]);
  assert.equal(effectiveLayout(single), 1);
});

test("setPrimary selects a lens and setFocused only moves the focus", () => {
  const ws = fromQuery({ day: DAY, lenses: "l1,l2,l3", mode: "multi" }, ALL);
  const p = setPrimary(ws, "l2");
  assert.equal(p.primary, "l2");
  assert.equal(p.focused, "l2");
  assert.equal(setPrimary(ws, "nope").primary, ws.primary);
  const f = setFocused(ws, "l3");
  assert.equal(f.focused, "l3");
  assert.equal(f.primary, ws.primary);
});

test("lensAvailability: playable inside segments, gap between, none without segments, error when the day failed", () => {
  const segs = [seg("a", T0 + 1000, T0 + 5000), seg("b", T0 + 60_000, T0 + 70_000)];
  assert.equal(lensAvailability(segs, T0 + 1000), WS_LENS_AVAIL.PLAYABLE);
  assert.equal(lensAvailability(segs, T0 + 4999), WS_LENS_AVAIL.PLAYABLE);
  assert.equal(lensAvailability(segs, T0 + 5000), WS_LENS_AVAIL.GAP, "end of a non-last segment is half-open");
  assert.equal(lensAvailability(segs, T0 + 70_000), WS_LENS_AVAIL.PLAYABLE, "the last segment includes its end");
  assert.equal(lensAvailability(segs, T0 + 30_000), WS_LENS_AVAIL.GAP);
  assert.equal(lensAvailability([], T0 + 30_000), WS_LENS_AVAIL.NONE);
  assert.equal(lensAvailability(null, T0 + 30_000), WS_LENS_AVAIL.ERROR);
  assert.equal(AVAIL_LABEL.playable, "有录像");
  assert.equal(AVAIL_LABEL.gap, "空档");
});

test("pickerItems states per lens; filtering by playable never hides states from the full list", () => {
  const segsBy = new Map([["l1", [seg("a", T0, T0 + 10_000)]], ["l2", []]]);
  const errors = new Set(["l3"]);
  const lenses = [
    { id: "l1", name: "前院", camName: "摄像头1" },
    { id: "l2", name: "客厅", camName: "摄像头2" },
    { id: "l3", name: "车库", camName: "摄像头3" },
    { id: "l4", name: "后院", camName: "摄像头4" },
  ];
  const items = pickerItems(lenses, segsBy, errors, T0 + 5000);
  assert.deepEqual(items.map((i) => i.state), ["playable", "no_recording", "error", "no_recording"]);
  assert.equal(items[0].name, "前院");
  assert.equal(items[0].camName, "摄像头1");
  const playable = filterPicker(items, "playable");
  assert.deepEqual(playable.map((i) => i.id), ["l1"]);
  assert.equal(filterPicker(items, "all").length, 4);
  assert.equal(new Set(items.map((i) => i.id)).size, 4, "every lens keeps its own state");
});

test("locateCounts summarizes loading/ready/gap/failed states", () => {
  const c = locateCounts(["loading", "ready", "playing", "paused", "gap", "no_recording", "error", "stale", "idle"]);
  assert.deepEqual(c, { total: 9, loading: 2, ready: 3, gap: 2, failed: 2, tail: 0, unsupported: 0 });
  assert.deepEqual(locateCounts([]), { total: 0, loading: 0, ready: 0, gap: 0, failed: 0, tail: 0, unsupported: 0 });
});

test("locateCounts keeps the live tail and an unsupported codec out of loading/gap/failed", () => {
  const c = locateCounts(["after_last", "unsupported", "ready", "after_last"]);
  assert.equal(c.loading, 0);
  assert.equal(c.gap, 0);
  assert.equal(c.failed, 0);
  assert.equal(c.tail, 2);
  assert.equal(c.unsupported, 1);
  assert.equal(c.ready, 1);
});

test("driftInfo reports pending/none before any fake 0s, then aligned/behind/ahead from real metadata", () => {
  const base = { baseMS: T0, clockMS: T0 + 30_000 };
  assert.equal(driftInfo({ ...base, state: "gap", ready: false, currentTime: null }).label, "无可播片段");
  assert.equal(driftInfo({ ...base, state: "no_recording", ready: false, currentTime: null }).label, "无可播片段");
  assert.equal(driftInfo({ ...base, state: "after_last", ready: false, currentTime: null }).label, "已到录像末尾");
  assert.equal(driftInfo({ ...base, state: "unsupported", ready: false, currentTime: null }).label, "编码不支持");
  assert.equal(driftInfo({ ...base, state: "error", ready: false, currentTime: null }).label, "无可播片段");
  assert.equal(driftInfo({ ...base, state: "loading", ready: false, currentTime: null }).label, "待首帧");
  assert.equal(driftInfo({ ...base, state: "playing", ready: true, currentTime: NaN }).label, "待首帧");
  assert.equal(driftInfo({ ...base, state: "playing", ready: true, currentTime: 30 }).label, "已对齐");
  assert.equal(driftInfo({ ...base, state: "playing", ready: true, currentTime: 28 }).label, "已对齐");
  assert.equal(driftInfo({ ...base, state: "playing", ready: true, currentTime: 27.5 }).label, "已落后 2.5 秒");
  assert.equal(driftInfo({ ...base, state: "playing", ready: true, currentTime: 35 }).label, "正在校正");
  assert.equal(driftInfo({ ...base, state: "playing", ready: true, currentTime: 27.5, threshold: 1500 }).kind, "behind");
});

test("createWorkspace normalizes defaults and clamps the cursor", () => {
  const ws = createWorkspace({ day: "2026-1-5", cursorMS: 5, lenses: ["l1", "l2"], mode: "nope", layout: 9, density: "nope", primary: "l9" });
  assert.equal(ws.day, "2026-01-05");
  assert.equal(ws.cursorMS, dayBoundsOf("2026-01-05").from);
  assert.equal(ws.mode, "single");
  assert.equal(ws.layout, 2);
  assert.equal(ws.density, "screen");
  assert.equal(ws.primary, "l1");
  assert.equal(ws.focused, "l1");
  assert.equal(normDay("x"), "");
  assert.equal(dayKeyOf(T0), DAY);
  assert.equal(clampCursor(T0 + 10, DAY), T0 + 10);
  assert.ok(WS_MODES.includes("multi") && WS_LAYOUTS.includes(4) && WS_DENSITIES.includes("focus"));
});

// ---------------- Round 66: recorded-day helpers (no empty, no future days) ----------------
const RDAYS = [
  { day: "2026-12-22", segment_count: 12, lens_count: 2 },
  { day: "2026-12-20", segment_count: 3, lens_count: 1 },
  { day: "2026-12-15", segment_count: 40, lens_count: 3 },
  { day: "2026-12-28", segment_count: 5, lens_count: 1 }, // future relative to today
];
const TODAY = "2026-12-24";

test("recordedDayKeys sorts ascending, dedupes and drops malformed days", () => {
  const keys = recordedDayKeys([...RDAYS, { day: "2026-12-20", segment_count: 99 }, { day: "" }, { day: "nope" }, null]);
  assert.deepEqual(keys, ["2026-12-15", "2026-12-20", "2026-12-22", "2026-12-28"]);
  assert.deepEqual(recordedDayKeys(null), []);
});

test("dayStatsOf returns the counts of one day and null when the day is absent", () => {
  assert.deepEqual(dayStatsOf(RDAYS, "2026-12-22"), { day: "2026-12-22", segment_count: 12, lens_count: 2 });
  assert.equal(dayStatsOf(RDAYS, "2026-12-21"), null);
  assert.equal(dayStatsOf([], "2026-12-22"), null);
});

test("pickRecordedDay returns the latest recorded day not later than today", () => {
  assert.equal(pickRecordedDay(RDAYS, TODAY), "2026-12-22");
  assert.equal(pickRecordedDay([{ day: "2026-12-28", segment_count: 1 }], TODAY), "");
  assert.equal(pickRecordedDay([], TODAY), "");
  assert.equal(pickRecordedDay([{ day: TODAY, segment_count: 1 }], TODAY), TODAY);
});

test("stepRecordedDay jumps over days without recordings and never lands on a future day", () => {
  assert.equal(stepRecordedDay(RDAYS, "2026-12-22", 1, TODAY), "");
  assert.equal(stepRecordedDay(RDAYS, "2026-12-20", 1, TODAY), "2026-12-22");
  assert.equal(stepRecordedDay(RDAYS, "2026-12-20", -1, TODAY), "2026-12-15");
  assert.equal(stepRecordedDay(RDAYS, "2026-12-15", -1, TODAY), "");
  assert.equal(stepRecordedDay(RDAYS, "2026-12-24", -1, TODAY), "2026-12-22");
  assert.equal(stepRecordedDay(RDAYS, "2026-12-28", 1, TODAY), "");
  assert.equal(stepRecordedDay([], "2026-12-20", 1, TODAY), "");
});

test("nearestRecordedDay picks the closest recorded day and prefers the later one on a tie", () => {
  assert.equal(nearestRecordedDay(RDAYS, "2026-12-19", TODAY), "2026-12-20");
  assert.equal(nearestRecordedDay(RDAYS, "2026-12-21", TODAY), "2026-12-22"); // tie -> later
  const tie = [{ day: "2026-12-19", segment_count: 1 }, { day: "2026-12-21", segment_count: 1 }];
  assert.equal(nearestRecordedDay(tie, "2026-12-20", TODAY), "2026-12-21");
  assert.equal(nearestRecordedDay(RDAYS, "2026-12-30", TODAY), "2026-12-22");
  assert.equal(nearestRecordedDay([], "2026-12-20", TODAY), "");
});

test("normalizeDayInput clamps a future date to today and rejects garbage", () => {
  assert.equal(normalizeDayInput("2026-12-28", TODAY), TODAY);
  assert.equal(normalizeDayInput("2026-12-22", TODAY), "2026-12-22");
  assert.equal(normalizeDayInput("", TODAY), "");
  assert.equal(normalizeDayInput("2026-13-40", TODAY), "");
  assert.equal(normalizeDayInput("2026-02-30", TODAY), "");
  assert.equal(normalizeDayInput(null, TODAY), "");
});

// ---------------- Round 69: tail phases, index diff and tail evidence ----------------
test("tailPhase separates a finished historical day from today's live tail", () => {
  assert.equal(tailPhase("2026-12-24", TODAY), TAIL_PHASE.TODAY_TAIL);
  assert.equal(tailPhase("2026-12-22", TODAY), TAIL_PHASE.HISTORICAL_END);
  assert.equal(tailPhase("2026-12-28", TODAY), ""); // a future day is neither
  assert.equal(tailPhase("nope", TODAY), "");
});

test("segmentIndexDiff detects end_ms edits, additions and removals by id", () => {
  const a = [
    { id: "s1", start_ms: 0, end_ms: 60_000, codec: "hevc" },
    { id: "s2", start_ms: 120_000, end_ms: 180_000, codec: "hevc" },
  ];
  // Same ids and length, but s2 was extended: the old length+last-id check missed this.
  const extended = [
    { id: "s1", start_ms: 0, end_ms: 60_000, codec: "hevc" },
    { id: "s2", start_ms: 120_000, end_ms: 200_000, codec: "hevc" },
  ];
  const d1 = segmentIndexDiff(a, extended);
  assert.equal(d1.changed, true);
  assert.equal(d1.modified, 1);
  assert.equal(d1.added, 0);
  assert.equal(d1.removed, 0);
  // A new segment appears at the tail.
  const added = [...a, { id: "s3", start_ms: 240_000, end_ms: 300_000, codec: "hevc" }];
  const d2 = segmentIndexDiff(a, added);
  assert.equal(d2.changed, true);
  assert.equal(d2.added, 1);
  // A segment was deleted.
  const d3 = segmentIndexDiff(a, [a[0]]);
  assert.equal(d3.changed, true);
  assert.equal(d3.removed, 1);
  // Identical lists (even re-ordered) are not a change.
  assert.equal(segmentIndexDiff(a, [a[1], a[0]]).changed, false);
  assert.equal(segmentIndexDiff([], []).changed, false);
});

test("classifyTailEvidence only reports server-recorded evidence and never guesses", () => {
  const lastEnd = T0 + 60_000;
  const none = classifyTailEvidence({ gaps: [], states: [], lastEndMS: lastEnd, nowMS: lastEnd + 30_000 });
  assert.equal(none.kind, TAIL_EVIDENCE.NONE);
  assert.equal(none.text, "暂未发现新录像");
  assert.equal(tailEvidenceText(TAIL_EVIDENCE.NONE), "暂未发现新录像");
  // A lens-state row after the last indexed end.
  const idle = classifyTailEvidence({
    gaps: [], states: [{ state: "policy_idle", at_ms: lastEnd + 5_000 }], lastEndMS: lastEnd, nowMS: lastEnd + 30_000,
  });
  assert.equal(idle.kind, TAIL_EVIDENCE.POLICY_IDLE);
  assert.match(idle.text, /按录像策略未触发/);
  assert.match(idle.text, /未改任何录像模式/);
  // Still recording and sending frames → the index is simply behind.
  const writing = classifyTailEvidence({
    gaps: [], states: [{ state: "recording", at_ms: lastEnd + 1_000, last_frame_ms: lastEnd + 2_000 }], lastEndMS: lastEnd, nowMS: lastEnd + 30_000,
  });
  assert.equal(writing.kind, TAIL_EVIDENCE.INDEXING);
  // A stale "recording" row whose last frame is older than the index proves nothing.
  const stale = classifyTailEvidence({
    gaps: [], states: [{ state: "recording", at_ms: lastEnd + 1_000, last_frame_ms: lastEnd - 60_000 }], lastEndMS: lastEnd, nowMS: lastEnd + 30_000,
  });
  assert.equal(stale.kind, TAIL_EVIDENCE.NONE);
  // The tail gap span: camera offline overlap is reported as offline/stream loss.
  const offline = classifyTailEvidence({
    gaps: [{ start_ms: lastEnd, end_ms: lastEnd + 30_000, kind: "camera_offline_overlap" }],
    states: [], lastEndMS: lastEnd, nowMS: lastEnd + 30_000,
  });
  assert.equal(offline.kind, TAIL_EVIDENCE.OFFLINE);
  // A gap that ended before the last indexed segment is not the tail gap.
  const oldGap = classifyTailEvidence({
    gaps: [{ start_ms: T0 - 600_000, end_ms: T0 - 300_000, kind: "no_source_frames" }],
    states: [], lastEndMS: lastEnd, nowMS: lastEnd + 30_000,
  });
  assert.equal(oldGap.kind, TAIL_EVIDENCE.NONE);
  // A row inside the 10-minute lookback still describes the state the lens
  // was already in when the index stopped growing.
  const before = classifyTailEvidence({
    gaps: [], states: [{ state: "no_source_frames", at_ms: lastEnd - 5_000 }], lastEndMS: lastEnd, nowMS: lastEnd + 30_000,
  });
  assert.equal(before.kind, TAIL_EVIDENCE.NO_FRAMES);
  // Rows older than the lookback are history, not current evidence.
  const oldRow = classifyTailEvidence({
    gaps: [], states: [{ state: "no_source_frames", at_ms: lastEnd - 15 * 60_000 }], lastEndMS: lastEnd, nowMS: lastEnd + 30_000,
  });
  assert.equal(oldRow.kind, TAIL_EVIDENCE.NONE);
});

test("locateCounts and driftInfo treat before_first as uncovered, never as loading", () => {
  const c = locateCounts(["before_first", "gap", "no_recording"]);
  assert.equal(c.loading, 0);
  assert.equal(c.gap, 3);
  assert.equal(driftInfo({ baseMS: T0, clockMS: T0, state: "before_first", ready: false, currentTime: null }).label, "无可播片段");
});
