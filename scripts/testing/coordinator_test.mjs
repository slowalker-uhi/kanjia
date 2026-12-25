// Run: node --test scripts/testing/coordinator_test.mjs
//
// Round 45 (KJ-R45): pure-logic tests for the multi-camera PlaybackCoordinator
// and the local-day helpers. No DOM, no browser.
import test from "node:test";
import assert from "node:assert/strict";
import { PlaybackCoordinator, PANE, DRIFT_MS } from "../../internal/web/dist/assets/js/coordinator.js";

const seg = (id, start, end, codec = "hevc") => ({ id, start_ms: start, end_ms: end, codec });

function wall(ids) {
  const from = 1_000_000, to = from + 3600_000;
  const c = new PlaybackCoordinator({ lenses: ids, from, to });
  for (const id of ids) {
    c.setSegments(id, [
      seg(id + "-a", from, from + 60_000),
      seg(id + "-b", from + 600_000, from + 660_000),
    ]);
  }
  return { c, from, to };
}

test("plan loads every lens at a covered time and reports per-pane state", () => {
  const ids = ["l1", "l2", "l3", "l4", "l5", "l6"];
  const { c, from } = wall(ids);
  const acts = c.plan(from + 10_000);
  assert.equal(acts.length, 6);
  for (const a of acts) {
    assert.equal(a.kind, "load");
    assert.equal(a.state, PANE.LOADING);
    assert.equal(a.segment.id, a.lens + "-a");
    assert.equal(a.mediaMS, 10_000);
    assert.equal(a.baseMS, from);
    assert.equal(a.gen, 1);
  }
});

test("repeated click inside the same segment is a seek, never a reload", () => {
  const { c, from } = wall(["l1", "l2"]);
  const a1 = c.plan(from + 10_000);
  for (const a of a1) assert.ok(c.apply(a));
  for (const a of a1) assert.ok(c.markLoaded(a.lens, a.gen, true));
  const a2 = c.plan(from + 20_000);
  for (const a of a2) {
    assert.equal(a.kind, "seek");
    assert.equal(a.reason, "same_segment");
    assert.equal(a.mediaMS, 20_000);
  }
  assert.equal(c.snapshot()[0].state, PANE.LOADING, "a seek leaves the pane loading until the frame confirms");
});

test("crossing into a new segment or into a gap is a fresh decision", () => {
  const { c, from } = wall(["l1"]);
  const a1 = c.plan(from + 10_000);
  c.apply(a1[0]);
  c.markLoaded("l1", a1[0].gen, true);
  const a2 = c.plan(from + 120_000); // between segment A (ends 60s) and B (starts 600s)
  assert.equal(a2[0].kind, "none");
  assert.equal(a2[0].state, PANE.GAP);
  assert.equal(a2[0].reason, "gap");
  assert.ok(a2[0].gapMS > 0);
  assert.equal(a2[0].prev.id, "l1-a");
  assert.equal(a2[0].next.id, "l1-b");
  const a3 = c.plan(from + 620_000);
  assert.equal(a3[0].kind, "load");
  assert.equal(a3[0].segment.id, "l1-b");
  assert.equal(a3[0].mediaMS, 20_000);
});

test("a lens with no segment at all reports no_recording, not a hidden black block", () => {
  const { c, from, to } = wall(["l1"]);
  c.setSegments("l1", []);
  const a = c.plan(from + 10_000);
  assert.equal(a[0].state, PANE.NO_RECORDING);
  assert.equal(a[0].reason, "no_recording");
  assert.equal(a[0].gapMS, to - (from + 10_000));
  assert.equal(a[0].prev, null);
  assert.equal(a[0].next, null);
});

test("a lens whose only segment is in the past reports after_last once past the end", () => {
  const { c, from } = wall(["l1"]);
  c.setSegments("l1", [seg("old", from - 120_000, from - 60_000)]);
  const a = c.plan(from + 10_000);
  assert.equal(a[0].state, PANE.AFTER_LAST);
  assert.equal(a[0].reason, "after_last");
  assert.equal(a[0].prev.id, "old");
});

test("after_last is only the tail: a later segment or an earlier gap is not after_last", () => {
  const { c, from, to } = wall(["l1"]);
  c.setSegments("l1", [seg("a", from + 60_000, from + 120_000), seg("b", from + 300_000, from + 360_000)]);
  // between a and b: a real gap with a known next segment
  const gap = c.plan(from + 200_000);
  assert.equal(gap[0].state, PANE.GAP);
  assert.equal(gap[0].reason, "gap");
  assert.equal(gap[0].next.id, "b");
  // past the last indexed segment: live tail
  const tail = c.plan(from + 400_000);
  assert.equal(tail[0].state, PANE.AFTER_LAST);
  assert.equal(tail[0].reason, "after_last");
  assert.equal(tail[0].next, null);
  assert.equal(tail[0].prev.id, "b");
  // exactly at the end of the last segment segAt still covers it (last end
  // is inclusive), so that point loads the segment instead of being a tail
  const edge = c.plan(from + 360_000);
  assert.equal(edge[0].state, PANE.LOADING);
  const justPast = c.plan(from + 360_001);
  assert.equal(justPast[0].state, PANE.AFTER_LAST);
  // before the first segment the day has a known next one: before_first, not
  // an inter-segment gap and not "no recording today"
  const early = c.plan(from + 1_000);
  assert.equal(early[0].state, PANE.BEFORE_FIRST);
  assert.equal(early[0].reason, "before_first");
  assert.equal(early[0].next.id, "a");
  assert.equal(early[0].prev, null);
  assert.ok(to > from);
});

test("before_first, gap and after_last are three different uncovered states", () => {
  const { c, from } = wall(["l1"]);
  c.setSegments("l1", [seg("a", from + 60_000, from + 120_000), seg("b", from + 300_000, from + 360_000)]);
  const before = c.plan(from + 1_000);
  assert.equal(before[0].state, PANE.BEFORE_FIRST);
  assert.equal(before[0].reason, "before_first");
  assert.equal(before[0].next.id, "a");
  const gap = c.plan(from + 200_000);
  assert.equal(gap[0].state, PANE.GAP);
  assert.equal(gap[0].reason, "gap");
  assert.equal(gap[0].prev.id, "a");
  assert.equal(gap[0].next.id, "b");
  const after = c.plan(from + 400_000);
  assert.equal(after[0].state, PANE.AFTER_LAST);
  assert.equal(after[0].reason, "after_last");
  assert.equal(after[0].prev.id, "b");
  // The same cursor on a day with no segments at all stays no_recording.
  c.setSegments("l1", []);
  const none = c.plan(from + 1_000);
  assert.equal(none[0].state, PANE.NO_RECORDING);
  assert.equal(none[0].reason, "no_recording");
});

test("planLens re-plans one pane without touching the others", () => {
  const { c, from } = wall(["l1", "l2"]);
  const acts = c.plan(from + 10_000);
  for (const a of acts) { c.apply(a); c.markLoaded(a.lens, a.gen, true); }
  const genBefore = Object.fromEntries(c.snapshot().map((p) => [p.lens, p.gen]));
  // l1 gets a new tail segment; l2 keeps playing its own segment.
  c.setSegments("l1", [seg("l1-a", from, from + 60_000), seg("l1-b", from + 300_000, from + 360_000)]);
  const a = c.planLens("l1", from + 400_000);
  assert.equal(a.state, PANE.AFTER_LAST);
  assert.ok(a.gen > genBefore.l1);
  const snap = Object.fromEntries(c.snapshot().map((p) => [p.lens, p]));
  assert.equal(snap.l1.state, PANE.AFTER_LAST);
  assert.equal(snap.l2.gen, genBefore.l2, "the other pane's generation is untouched");
  assert.equal(snap.l2.state, PANE.PLAYING);
  // Now l1's new segment covers the cursor: planLens loads it alone.
  const b = c.planLens("l1", from + 320_000);
  assert.equal(b.kind, "load");
  assert.equal(b.segment.id, "l1-b");
  assert.equal(c.planLens("nope", 0), null);
});

test("half-open segment boundaries keep adjacent segments from double-covering", () => {
  const from = 5000;
  const c = new PlaybackCoordinator({ lenses: ["l1"], from, to: from + 2000 });
  c.setSegments("l1", [seg("a", 1000, 2000), seg("b", 2000, 3000)]);
  assert.equal(c.segAt("l1", 2000).id, "b");
  assert.equal(c.segAt("l1", 1999).id, "a");
  // last segment's end is inclusive
  assert.equal(c.segAt("l1", 3000).id, "b");
  assert.equal(c.segAt("l1", 3001), null);
});

test("stale generation results can never overwrite a newer jump", () => {
  const { c, from } = wall(["l1", "l2"]);
  const oldActs = c.plan(from + 10_000); // gen 1
  const newActs = c.plan(from + 620_000); // gen 2 -> segment B
  assert.equal(oldActs[0].gen, 1);
  assert.equal(newActs[0].gen, 2);
  assert.equal(c.apply(oldActs[0]), false, "old apply ignored");
  assert.equal(c.markLoaded("l1", oldActs[0].gen, true), false, "old loaded ignored");
  assert.equal(c.markError("l1", oldActs[0].gen, "media_error"), false, "old error ignored");
  assert.ok(c.apply(newActs[0]));
  assert.ok(c.markLoaded("l1", newActs[0].gen));
  const snap = c.snapshot();
  const p = snap.find((x) => x.lens === "l1");
  assert.equal(p.segId, "l1-b");
  assert.equal(p.state, PANE.READY);
  assert.equal(p.error, "");
});

test("one pane failing does not touch the other panes", () => {
  const { c, from } = wall(["l1", "l2", "l3"]);
  const acts = c.plan(from + 10_000);
  for (const a of acts) c.apply(a);
  c.markError("l2", acts[1].gen, "decode");
  c.markLoaded("l1", acts[0].gen, true);
  c.markLoaded("l3", acts[2].gen, true);
  const snap = Object.fromEntries(c.snapshot().map((p) => [p.lens, p]));
  assert.equal(snap.l1.state, PANE.PLAYING);
  assert.equal(snap.l2.state, PANE.ERROR);
  assert.equal(snap.l2.error, "decode");
  assert.equal(snap.l3.state, PANE.PLAYING);
  // A later jump recovers the failed pane with a fresh load (media must be replaced).
  const next = c.plan(from + 30_000);
  assert.equal(next.find((a) => a.lens === "l2").kind, "load");
  c.apply(next.find((a) => a.lens === "l2"));
  c.markLoaded("l2", next[0].gen, false);
  assert.equal(c.snapshot().find((p) => p.lens === "l2").state, PANE.READY);
});

test("drift detection only flags panes more than DRIFT_MS off, and drift fixes only those panes", () => {
  const { c, from } = wall(["l1", "l2", "l3"]);
  const acts = c.plan(from + 10_000);
  for (const a of acts) {
    c.apply(a);
    c.markLoaded(a.lens, a.gen, true);
  }
  const clock = from + 30_000;
  c.setClock(clock);
  // l1 on time, l2 3s behind, l3 on time.
  // currentTime is media seconds from the segment start (baseMS = seg.start_ms).
  const times = new Map([
    ["l1", 30.0],
    ["l2", 27.0],
    ["l3", 30.5],
  ]);
  const drifted = c.drifting(clock, times);
  assert.deepEqual(drifted.map((d) => d.lens), ["l2"]);
  assert.ok(Math.abs(drifted[0].delta - (-3000)) < 1);
  const fix = c.planDrift("l2", clock);
  assert.equal(fix.kind, "seek");
  assert.equal(fix.mediaMS, 30_000);
  assert.equal(c.drifting(clock, times).length, 1, "planDrift leaves the other panes untouched");
  assert.equal(DRIFT_MS, 2000);
});

test("planDrift returns null for an uncovered time so the tick can show gap/no_recording", () => {
  const { c, from } = wall(["l1"]);
  const a = c.plan(from + 10_000);
  c.apply(a[0]);
  c.markLoaded("l1", a[0].gen, true);
  assert.equal(c.planDrift("l1", from + 200_000), null);
});

test("window change clamps the clock into the new day", () => {
  const c = new PlaybackCoordinator({ lenses: ["l1"], from: 0, to: 1000 });
  c.setClock(5000);
  c.setWindow(10_000, 20_000);
  assert.equal(c.clock, 10_000);
  c.setClock(99_000);
  c.setWindow(10_000, 20_000);
  assert.equal(c.clock, 20_000);
});

test("event list is sorted and setLenses keeps existing pane state", () => {
  const { c, from } = wall(["l1", "l2"]);
  const acts = c.plan(from + 10_000);
  c.apply(acts[0]);
  c.markLoaded("l1", acts[0].gen, true);
  c.setEvents([{ lens: "l1", start_ms: 200, end_ms: 300, type: "motion" }, { lens: "l2", start_ms: 100, end_ms: 150, type: "person" }]);
  assert.equal(c.events[0].start_ms, 100);
  c.setLenses(["l1", "l3"]);
  const snap = Object.fromEntries(c.snapshot().map((p) => [p.lens, p]));
  assert.equal(snap.l1.state, PANE.PLAYING, "kept lens keeps its state");
  assert.equal(snap.l2, undefined, "removed lens is gone");
  assert.equal(snap.l3.state, PANE.IDLE);
});

test("empty selection and empty segment lists are safe", () => {
  const c = new PlaybackCoordinator({ lenses: [], from: 0, to: 1000 });
  assert.deepEqual(c.plan(500), []);
  assert.deepEqual(c.drifting(500, {}), []);
  c.setSegments("x", null);
  assert.deepEqual(c.segmentsOf("x"), []);
  assert.equal(c.segAt("x", 1), null);
  assert.equal(c.wallMS("x", 1), null);
});

test("a segment crossing midnight is clipped to the day window (Round 69)", () => {
  const from = 1_000_000, to = from + 60_000;
  const c = new PlaybackCoordinator({ lenses: ["l1"], from, to });
  const cross = seg("x", to - 39_000, to + 23_000, "h264");
  c.setSegments("l1", [seg("a", from, from + 20_000), cross]);
  assert.equal(c.segAt("l1", to - 1), cross, "still covered at the last millisecond of the day");
  assert.equal(c.segAt("l1", to), null, "the day end is outside the day");
  const a = c.plan(to);
  assert.equal(a[0].state, PANE.AFTER_LAST);
  assert.equal(a[0].prev.id, "x", "the crossing segment is the day's last one");
  const g = c.gapAround("l1", to);
  assert.equal(g.prev.id, "x");
  assert.equal(g.next, null);
  assert.equal(g.gapMS, 0);
});
