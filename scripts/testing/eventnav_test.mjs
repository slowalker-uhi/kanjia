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
