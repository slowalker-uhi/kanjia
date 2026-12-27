// Run: node --test scripts/testing/eventnav_test.mjs
//
// Round 74 (KJ-R74-007): event card quick action and the detail drawer's
// default jump must share one computation — the first saved moment inside the
// event body, else a confirmed pre-roll (labelled explicitly), else no jump.
// Before the fix both default entries jumped to e.start_ms and landed in the
// gap before the first saved frame (event 10–20s, saved 13–19s -> 10s).
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import {
  bodyJumpInfo,
  preJumpInfo,
  defaultReplayInfo,
  cardReplayAction,
  covPlayable,
  rawWriting,
  bodyCoverageProven,
  clipTailInfo,
  clipTailHint,
} from "../../internal/web/dist/assets/js/eventnav.js";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "internal", "web", "dist");
const events = readFileSync(join(ROOT, "assets", "js", "views", "events.js"), "utf8");

const T0 = new Date(2026, 11, 27, 3, 0, 0).getTime(); // local 03:00:00
const s = (sec) => T0 + sec * 1000;

function baseEvent(extra = {}) {
  return {
    id: 9001, type: "motion", lens_id: "cam-1/lens-1",
    start_ms: s(10), end_ms: s(20),
    clip_state: "ready", raw_status: "partial", raw_media_state: "partial",
    coverage: {
      status: "partial", historical: false, segments: 1,
      available_spans: [[s(13), s(19)]],
      required_from_ms: s(10), required_to_ms: s(20),
      first_seen_ms: s(10), first_confirm_ms: s(10), last_confirm_ms: s(20),
      policy_pre_ms: 0, policy_post_ms: 0, pre_state: "satisfied",
      missing_truncated: false,
    },
    ...extra,
  };
}

test("event 10–20s with saved 13–19s: default replay lands on the first saved moment (13s), not start (10s)", () => {
  const e = baseEvent();
  const info = defaultReplayInfo(e);
  assert.equal(info.kind, "body");
  assert.equal(info.at, s(13));
  assert.equal(info.detailLabel, "去回放此刻");
  assert.equal(info.label, "回放");
  const card = cardReplayAction(e);
  assert.equal(card.act, "jump");
  assert.equal(card.at, s(13));
  assert.equal(card.label, "回放");
  assert.match(card.title, /事件本体内首个已保存时刻/);
  assert.equal(bodyJumpInfo(e).at, s(13));
  assert.equal(bodyJumpInfo(e).label, "从事件本体播放");
  assert.equal(preJumpInfo(e), null);
});

test("multiple spans: earliest saved moment inside the body wins", () => {
  const e = baseEvent();
  e.coverage.available_spans = [[s(12), s(13)], [s(15), s(19)]];
  assert.equal(defaultReplayInfo(e).at, s(12));
  e.coverage.available_spans = [[s(5), s(8)], [s(13), s(19)]];
  assert.equal(defaultReplayInfo(e).at, s(13)); // 5–8 is before the body, ignored
});

test("span only before the body with no pre-roll: no target, no guess", () => {
  const e = baseEvent();
  e.coverage.available_spans = [[s(5), s(9)]];
  e.coverage.policy_pre_ms = 0;
  assert.equal(bodyJumpInfo(e), null);
  assert.equal(preJumpInfo(e), null);
  assert.equal(defaultReplayInfo(e), null);
  const card = cardReplayAction(e);
  assert.equal(card.act, "play"); // clip is playable -> detail to play the clip
  assert.equal(card.label, "播放");
  e.clip_state = "unavailable";
  assert.equal(cardReplayAction(e).act, "detail");
});

test("only confirmed pre-roll: default entry IS the pre-roll and says so explicitly", () => {
  const e = baseEvent();
  e.coverage.available_spans = [[s(5), s(9)]];
  e.coverage.policy_pre_ms = 5000;
  e.coverage.required_from_ms = s(5);
  e.coverage.first_seen_ms = s(10);
  e.coverage.pre_saved_from_ms = s(5);
  e.coverage.pre_saved_ms = 4000;
  e.coverage.pre_state = "satisfied";
  e.coverage.anchor_quality = "decoded";
  const pre = preJumpInfo(e);
  assert.equal(pre.at, s(5));
  assert.equal(pre.label, "从已保存的前录播放");
  assert.equal(pre.mode, "full");
  const info = defaultReplayInfo(e);
  assert.equal(info.kind, "pre");
  assert.equal(info.at, s(5));
  assert.equal(info.label, "前录回放");
  assert.equal(info.detailLabel, "从已保存的前录播放");
  const card = cardReplayAction(e);
  assert.equal(card.act, "jump");
  assert.equal(card.kind, "pre");
  assert.equal(card.at, s(5));
  assert.equal(card.label, "前录回放");
  assert.match(card.title, /前录/);
});

test("pre-roll incomplete / unknown keeps its explicit downgraded wording", () => {
  const e = baseEvent();
  e.coverage.available_spans = [[s(5), s(7)]];
  e.coverage.policy_pre_ms = 5000;
  e.coverage.required_from_ms = s(5);
  e.coverage.first_seen_ms = s(10);
  e.coverage.pre_saved_from_ms = s(5);
  e.coverage.pre_saved_ms = 2000;
  e.coverage.pre_state = "partial";
  assert.equal(preJumpInfo(e).label, "从已保存的前录播放（前录不完整）");
  e.coverage.pre_state = "unknown";
  assert.equal(preJumpInfo(e).label, "从已保存的前录播放（按可用区间）");
});

test("no recording at all: default is null and the card opens the detail", () => {
  const e = baseEvent({
    clip_state: "unavailable", raw_status: "none", raw_media_state: "none",
    coverage: { status: "none", historical: false, available_spans: [], policy_pre_ms: 0 },
  });
  assert.equal(bodyJumpInfo(e), null);
  assert.equal(preJumpInfo(e), null);
  assert.equal(defaultReplayInfo(e), null);
  const card = cardReplayAction(e);
  assert.equal(card.act, "detail");
  assert.equal(card.label, "详情");
  assert.equal(card.at, 0);
});

test("missing / truncated span list: never invents the event start", () => {
  const e = baseEvent();
  delete e.coverage.available_spans;
  e.coverage.status = "partial";
  assert.equal(defaultReplayInfo(e), null);
  // historical events without coverage also have no target
  assert.equal(defaultReplayInfo({ start_ms: s(10), end_ms: s(20), coverage: { historical: true } }), null);
  // spans that do not intersect the body at all
  const far = baseEvent();
  far.coverage.available_spans = [[s(30), s(40)]];
  assert.equal(defaultReplayInfo(far), null);
});

test("still-writing event: saved span gives a real target; no span gives none", () => {
  const e = baseEvent({ raw_status: "pending", raw_media_state: "writing" });
  e.coverage.status = "pending";
  e.coverage.pending_tail_ms = 2000;
  e.coverage.available_spans = [[s(13), s(17)]];
  assert.equal(rawWriting(e), true);
  assert.equal(covPlayable(e), true);
  assert.equal(defaultReplayInfo(e).at, s(13));
  // writing without any indexed span -> no guess
  e.coverage.available_spans = [];
  assert.equal(defaultReplayInfo(e), null);
});

test("cross-day event (23:59:50–00:00:10, saved 23:59:53–00:00:08): lands on 23:59:53", () => {
  const day = new Date(2026, 11, 27, 0, 0, 0).getTime();
  const start = day + 23 * 3600e3 + 59 * 60e3 + 50e3;
  const end = day + 24 * 3600e3 + 10e3;
  const a = day + 23 * 3600e3 + 59 * 60e3 + 53e3;
  const b = day + 24 * 3600e3 + 8e3;
  const e = baseEvent({
    start_ms: start, end_ms: end,
    coverage: { status: "partial", historical: false, available_spans: [[a, b]], policy_pre_ms: 0 },
  });
  assert.equal(defaultReplayInfo(e).at, a);
  assert.equal(cardReplayAction(e).at, a);
  assert.equal(new Date(a).getDate(), 27); // dayKey(at) stays on the event's first day
});

test("zero-length event (start_ms == end_ms): a span covering the point keeps the replay entry", () => {
  const e = baseEvent({ start_ms: s(10), end_ms: s(10) });
  e.coverage.available_spans = [[s(5), s(15)]];
  assert.equal(bodyJumpInfo(e).at, s(10));
  const info = defaultReplayInfo(e);
  assert.equal(info.kind, "body");
  assert.equal(info.at, s(10));
  const card = cardReplayAction(e);
  assert.equal(card.act, "jump");
  assert.equal(card.at, s(10));
  // half-open [a, b): a span starting at the point covers it ...
  e.coverage.available_spans = [[s(10), s(15)]];
  assert.equal(bodyJumpInfo(e).at, s(10));
  // ... a span ending at the point does not
  e.coverage.available_spans = [[s(5), s(10)]];
  assert.equal(bodyJumpInfo(e), null);
  assert.equal(defaultReplayInfo(e), null);
});

test("positive-length body: spans touching only an endpoint do not count", () => {
  const e = baseEvent(); // body 10–20
  e.coverage.available_spans = [[s(5), s(10)]]; // ends at start -> not covered
  assert.equal(bodyJumpInfo(e), null);
  e.coverage.available_spans = [[s(20), s(25)]]; // starts at end -> not covered
  assert.equal(bodyJumpInfo(e), null);
  e.coverage.available_spans = [[s(10), s(15)]]; // starts at start -> covered
  assert.equal(bodyJumpInfo(e).at, s(10));
  e.coverage.available_spans = [[s(5), s(20)]]; // ends at end -> covered from start
  assert.equal(bodyJumpInfo(e).at, s(10));
});

test("events.js wiring: card and detail default jump share defaultReplayInfo (no start_ms jump)", () => {
  assert.match(events, /from "\.\.\/eventnav\.js"/);
  assert.match(events, /import \{[^}]*defaultReplayInfo[^}]*\} from "\.\.\/eventnav\.js"/);
  assert.match(events, /import \{[^}]*cardReplayAction[^}]*\} from "\.\.\/eventnav\.js"/);
  assert.match(events, /const nav = cardReplayAction\(e\);/);
  assert.match(events, /const nav = defaultReplayInfo\(e\);/);
  assert.match(events, /const info = e \? defaultReplayInfo\(e\) : null;\s*\n\s*if \(info\) jumpRaw\(e, info\.at\); else openDetail\(id\);/);
  assert.match(events, /const info = defaultReplayInfo\(cur\);\s*\n\s*if \(!info\) return;\s*\n\s*m\.close\(\);\s*\n\s*jumpRaw\(cur, info\.at\);/);
  assert.match(events, /jumpRaw\(cur, info\.at\)/); // jump-pre / jump-body keep their explicit targets
  assert.doesNotMatch(events, /jumpRaw\(e, e\.start_ms\)/);
  assert.doesNotMatch(events, /jumpRaw\(cur, cur\.start_ms\)/);
  assert.match(events, /const showPre = !!pre && !!body;/);
  // KJ-R74-007 follow-up: the removed card predicate must not linger in the
  // template (it rendered the event list as 加载失败 with "rawKept is not defined").
  assert.doesNotMatch(events, /\brawKept\b/);
  assert.doesNotMatch(events, /\brawKeptOf\b/);
  assert.match(events, /class="btn sm \$\{nav\.act === "jump" \? "" : "ghost"\}"/);
});

// ---- Round 75 (v0.37.7): clip tail vs event body ---------------------------
//
// The clip window is anchored on the trigger (anchor - pre .. anchor + post),
// not on [start_ms, end_ms], so a long event's clip can be ready and still end
// seconds before the event body ends (production sample: 3.33 s). The media
// hint says how many seconds early the clip ends exactly once; it only points
// at the existing 「去回放此刻」 entry when the raw recording API proves
// whole-body coverage (index_only, not decoded frames) AND the existing
// v0.37.6 jump target lands on the body start. Explicit non-full states,
// internal span holes and the v0.37.6 no-span rules must never be overridden.

function tailEvent(extra = {}) {
  return baseEvent({
    clip_state: "ready",
    clip_actual_from_ms: s(5.52),
    clip_actual_to_ms: s(20) - 3330,
    raw_status: "full",
    raw_media_state: "available",
    coverage: {
      status: "full", historical: false, segments: 1,
      required_from_ms: s(5), required_to_ms: s(30),
      covered_ms: 25000, required_ms: 25000,
      available_spans: [[s(5), s(30)]],
      first_available_ms: s(5),
      policy_pre_ms: 5000, policy_post_ms: 10000, pre_state: "satisfied",
    },
    ...extra,
  });
}

test("playable clip ending 3.33 s before the body end: gap once in hint, existing 去回放此刻 points at body start", () => {
  const e = tailEvent();
  const tail = clipTailInfo(e);
  assert.ok(tail);
  assert.equal(tail.gapMs, 3330);
  assert.equal(tail.gapSec, "3.33");
  assert.equal(tail.complete, true);
  assert.equal(tail.startTarget, true);
  assert.equal(tail.jumpAt, s(10));
  assert.equal(bodyCoverageProven(e), true);
  const hint = clipTailHint(e);
  assert.match(hint, /短片到 \d\d:\d\d:\d\d，比事件结束早 3\.33 秒；原始录像覆盖整个事件，点「去回放此刻」查看。$/);
  assert.equal((hint.match(/比事件结束早/g) || []).length, 1);
  assert.doesNotMatch(hint, /丢|已保存并连续|完整事件/);
});

test("clip covering the body or ending within 1 s: no tail warning; missing clip_actual never guesses", () => {
  for (const to of [s(20), s(20) - 1000, s(25)]) {
    const e = tailEvent({ clip_actual_to_ms: to });
    assert.equal(clipTailInfo(e), null, String(to));
    assert.equal(clipTailHint(e), "");
  }
  // 1 ms past the tolerance is a real tail gap again
  const justOver = tailEvent({ clip_actual_to_ms: s(20) - 1001 });
  assert.equal(clipTailInfo(justOver).gapMs, 1001);
  // clip_actual_to_ms missing -> no conclusion, never invented
  const missing = tailEvent();
  delete missing.clip_actual_from_ms;
  delete missing.clip_actual_to_ms;
  assert.equal(clipTailInfo(missing), null);
  assert.equal(clipTailHint(missing), "");
  // only playable clips (ready / partial) are described
  assert.ok(clipTailInfo(tailEvent({ clip_state: "partial" })));
  for (const st of ["pending", "failed", "unavailable", "blocked", "missing", "none", ""]) {
    assert.equal(clipTailInfo(tailEvent({ clip_state: st })), null, st);
  }
});

test("explicit non-full states or internal span holes never count as full coverage", () => {
  // The policy/raw window says full, but the state is explicitly non-full:
  // the window verdict must not win.
  for (const [rawStatus, rawState, re] of [
    ["pending", "writing", /写入/],
    ["unknown", "unknown", /未知/],
    ["partial", "partial", /部分/],
    ["none", "missing", /未覆盖到事件结束/],
    ["none", "blocked", /未保留到事件结束/],
    ["none", "expired", /已过期/],
  ]) {
    const e = tailEvent();
    e.raw_status = rawStatus; e.raw_media_state = rawState;
    e.coverage.status = "full";
    e.coverage.available_spans = [[s(5), s(30)]];
    e.coverage.required_from_ms = s(5); e.coverage.required_to_ms = s(30);
    assert.equal(bodyCoverageProven(e), false, rawState);
    const tail = clipTailInfo(e);
    assert.equal(tail.complete, false, rawState);
    const hint = clipTailHint(e);
    assert.match(hint, re, rawState);
    assert.doesNotMatch(hint, /原始录像覆盖整个事件|「去回放此刻」|丢/, rawState);
  }

  // Internal hole in the span chain, even with raw_status full and window full.
  const hole = tailEvent();
  hole.coverage.available_spans = [[s(10), s(15)], [s(16), s(20)]];
  assert.equal(bodyCoverageProven(hole), false);
  let hint = clipTailHint(hole);
  assert.match(hint, /不足以确认覆盖整个事件/);
  assert.doesNotMatch(hint, /原始录像覆盖整个事件|「去回放此刻」|丢/);

  // Truncated span chain that stops before the body end.
  const short = tailEvent();
  short.coverage.available_spans = [[s(10), s(16)]];
  assert.equal(bodyCoverageProven(short), false);
  hint = clipTailHint(short);
  assert.match(hint, /不足以确认覆盖整个事件/);
  assert.doesNotMatch(hint, /原始录像覆盖整个事件|「去回放此刻」|丢/);
});

test("v0.37.6 bodyJumpInfo/covPlayable are unchanged: raw full without spans never invents a start", () => {
  const e = tailEvent();
  delete e.coverage.available_spans;
  delete e.coverage.first_available_ms;
  e.coverage.status = "";
  e.coverage.required_from_ms = 0; e.coverage.required_to_ms = 0;
  assert.equal(bodyCoverageProven(e), true); // raw_status full over the body (index_only)
  assert.equal(bodyJumpInfo(e), null);       // v0.37.6: no span list, no target
  assert.equal(defaultReplayInfo(e), null);
  assert.equal(covPlayable(e), false);
  const tail = clipTailInfo(e);
  assert.equal(tail.complete, true);
  assert.equal(tail.startTarget, false);
  const hint = clipTailHint(e);
  assert.match(hint, /原始录像覆盖整个事件。$/);
  assert.doesNotMatch(hint, /「去回放此刻」|丢/);
  // partial raw with the same empty span list never proves anything either
  e.raw_status = "partial"; e.raw_media_state = "partial";
  assert.equal(bodyCoverageProven(e), false);
  assert.equal(bodyJumpInfo(e), null);
  // existing v0.37.6 full-status fallback still works when first_available_ms is present
  const f = tailEvent();
  delete f.coverage.available_spans;
  f.coverage.status = "full";
  f.coverage.first_available_ms = s(10);
  f.coverage.required_from_ms = s(10); f.coverage.required_to_ms = s(20);
  assert.equal(covPlayable(f), true);
  assert.equal(bodyJumpInfo(f).at, s(10));
  assert.equal(clipTailInfo(f).startTarget, true);
  assert.match(clipTailHint(f), /原始录像覆盖整个事件，点「去回放此刻」查看/);
});

test("full coverage window alone only proves the body when its required range contains it", () => {
  const e = tailEvent();
  delete e.coverage.available_spans;
  e.coverage.first_available_ms = s(10);
  e.coverage.status = "full";
  e.coverage.required_from_ms = s(10); e.coverage.required_to_ms = s(20);
  assert.equal(bodyCoverageProven(e), true);
  e.coverage.required_to_ms = s(18);
  assert.equal(bodyCoverageProven(e), false);
  // contiguous span chain that reaches the end -> proof
  e.coverage.required_to_ms = s(30);
  e.coverage.available_spans = [[s(10), s(16)], [s(16), s(20)]];
  assert.equal(bodyCoverageProven(e), true);
  // partial window status with no span list -> not proof
  delete e.coverage.available_spans;
  e.coverage.status = "partial";
  assert.equal(bodyCoverageProven(e), false);
});

test("hint follows a coverage update from writing to full without touching the clip", () => {
  const e = tailEvent();
  e.raw_status = "pending"; e.raw_media_state = "writing";
  e.coverage.status = "pending";
  e.coverage.available_spans = [[s(10), s(15)]];
  assert.match(clipTailHint(e), /仍在写入/);
  assert.doesNotMatch(clipTailHint(e), /「去回放此刻」/);
  e.raw_status = "full"; e.raw_media_state = "available";
  e.coverage.status = "full";
  e.coverage.available_spans = [[s(5), s(30)]];
  assert.match(clipTailHint(e), /原始录像覆盖整个事件，点「去回放此刻」查看/);
});

test("zero-length event: v0.37.6 point entry kept, tail helper never promises full coverage", () => {
  const e = tailEvent({ start_ms: s(10), end_ms: s(10), clip_actual_to_ms: s(8) });
  const tail = clipTailInfo(e);
  assert.ok(tail);
  assert.equal(tail.complete, false);
  assert.doesNotMatch(clipTailHint(e), /原始录像覆盖整个事件|「去回放此刻」/);
  e.coverage.available_spans = [[s(5), s(15)]];
  assert.equal(bodyJumpInfo(e).at, s(10));
  assert.equal(defaultReplayInfo(e).at, s(10));
});

test("events.js detail: clip range to the second, tail seconds once in hint, real button name, no new button", () => {
  assert.match(events, /import \{[^}]*clipTailInfo[^}]*clipTailHint[^}]*\} from "\.\.\/eventnav\.js"/);
  assert.match(events, /import \{[^}]*bodyCoverageProven[^}]*\} from "\.\.\/eventnav\.js"/);
  assert.match(events, /实际覆盖 \$\{fmtHMS\(e\.clip_actual_from_ms\)\}–\$\{fmtHMS\(e\.clip_actual_to_ms\)\}/);
  // the "N s early" wording is not repeated in the player info line or kv row
  assert.doesNotMatch(events, /比事件结束早/);
  assert.doesNotMatch(events, /clipTail\.gapSec|tail\.gapSec/);
  assert.match(events, /const tail = clipTailInfo\(e\);/);
  assert.match(events, /if \(tail\) return `<div class="hint">\$\{esc\(clipTailHint\(e\)\)\}<\/div>`;/);
  assert.match(events, /原始录像覆盖整个事件，点「去回放此刻」查看。/);
  assert.match(events, /原始录像未确认覆盖整个事件/);
  assert.match(events, /if \(jump && start && jump\.at === start\)/);
  assert.doesNotMatch(events, /跳转回放/);
  // the guidance reuses the existing entry: no new button/act was added
  assert.doesNotMatch(events, /jump-tail|data-act="jump-full"/);
  assert.match(events, /id="evClipHint">\$\{esc\(clipInfo\)\}/);
  // live refresh still patches the hint and keeps the quality filter wired
  assert.match(events, /const mh = m\.body\.querySelector\("\[data-media-hint\]"\);\s*\n\s*if \(mh\) mh\.innerHTML = mediaHintHTML\(e\);/);
  assert.match(events, /set\("evQual", state\.quality\);/);
  assert.match(events, /\$\("evQual"\)\.onchange = \(e\) => \{ state\.quality = e\.target\.value; updateFilterBadge\(\); load\(true\); \};/);
  assert.match(events, /if \(state\.quality\) q\.set\("motion_quality", state\.quality\);/);
});

test("#evQual lists all motion-quality buckets with the shared labels", () => {
  const m = events.match(/const QUALITY_FILTERS = \[([^\]]+)\];/);
  assert.ok(m, "QUALITY_FILTERS missing");
  for (const q of ["confirmed_motion", "environment_change", "static_suspect", "low_area_noise", "needs_review"]) {
    assert.ok(m[1].includes(`"${q}"`), q);
  }
  assert.match(events, /<select id="evQual"[\s\S]*?QUALITY_FILTERS\.map[\s\S]*?MOTION_QUALITY_LABEL\[k\][\s\S]*?<\/select>/);
});

test("sw.js cache revision is bumped for v0.37.7", () => {
  const sw = readFileSync(join(ROOT, "sw.js"), "utf8");
  assert.match(sw, /const CACHE_REV = "r75-v1";/);
});
