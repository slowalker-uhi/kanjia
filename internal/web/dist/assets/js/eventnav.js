// eventnav.js — one computation for the event's default replay entry
// (Round 74, KJ-R74-007).
//
// Before: the event card's quick action and the detail drawer's 「去回放此刻」
// both jumped to e.start_ms. When the event start falls in an unindexed gap
// (event 10–20s, saved 13–19s) the player landed on 「首段录像之前」 with no
// picture, while 「从事件本体播放」 landed on the first saved frame.
//
// Both default entries now call defaultReplayInfo(e):
//   1. first saved moment inside the event body [start_ms, end_ms] from the
//      confirmed available spans (coverage.available_spans pairs);
//   2. only when the body has no saved moment: a confirmed pre-roll
//      (preJumpInfo), labelled explicitly as pre-roll;
//   3. otherwise null — missing, truncated or still-writing coverage never
//      invents a target (the card falls back to the detail, the detail hides
//      the default jump).
//
// No imports, so a Node test can import it directly (like eventclip.js).
// bodyJumpInfo / preJumpInfo are kept 1:1 with scripts/testing/event_jump_rules.py.

// rawStateOf / rawWriting / covPlayable mirror the wording predicates the
// events view already used; they live here so the module has no view imports.
export function rawStateOf(e) {
  if (e.raw_media_state) return e.raw_media_state;
  const c = e.coverage || {};
  if (c.raw_media_state) return c.raw_media_state;
  if (e.raw_status === "full") return "available";
  if (e.raw_status === "partial") return "partial";
  if (e.raw_status === "pending") return "writing";
  return "unknown";
}

export function rawWriting(e) {
  if (!e) return false;
  if (rawStateOf(e) === "writing") return true;
  const c = e.coverage && !e.coverage.historical ? e.coverage : null;
  if (!c) return false;
  return c.status === "pending" || (Number(c.pending_tail_ms) || 0) > 0;
}

// A jump target only exists for a confirmed readable span: available_spans
// pairs, or a full/partial coverage with first_available_ms. Writing / unknown
// / unindexed intervals never offer an entry (KJ-R69-B).
export function covPlayable(e) {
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

// Earliest saved moment inside the event body. Never the gap before it, never
// a guessed start when the span list is missing or does not intersect.
export function bodyJumpInfo(e) {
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
      if (start === end) {
        // Zero-length event body (start_ms == end_ms): a point event. A saved
        // half-open span [a, b) covers the point when a <= start < b.
        if (a <= start && start < b) { at = start; break; }
        continue;
      }
      const x = Math.max(a, start), y = Math.min(b, end);
      if (y > x && (!at || x < at)) at = x;
    }
  } else if (cov.status === "full") {
    at = start;
  }
  if (!at) return null;
  return { at, label: "从事件本体播放" };
}

// Confirmed pre-roll only. The server-confirmed pre_saved_* fields come from
// the full merged intervals; older servers fall back to intersecting spans.
export function preJumpInfo(e) {
  const cov = e && e.coverage && !e.coverage.historical ? e.coverage : null;
  if (!cov) return null;
  if (!covPlayable(e) && !(Number(cov.pre_saved_ms) > 0 && Number(cov.pre_saved_from_ms) > 0)) return null;
  if (!(Number(cov.policy_pre_ms) > 0)) return null;
  const firstSeen = Number(cov.first_seen_ms) || Number(e.first_seen_ms) || 0;
  const reqFrom = Number(cov.required_from_ms) || 0;
  let from = Number(cov.pre_saved_from_ms) || 0;
  let total = Number(cov.pre_saved_ms) || 0;
  if (!from && firstSeen && reqFrom && Array.isArray(cov.available_spans)) {
    for (const sp of cov.available_spans) {
      const a = Number(sp && sp[0]) || 0, b = Number(sp && sp[1]) || 0;
      const x = Math.max(a, reqFrom);
      const y = Math.min(b, firstSeen);
      if (y > x) { if (!from || x < from) from = x; total += y - x; }
    }
  }
  if (!from || from <= 0 || !total) return null;
  if (cov.anchor_quality === "unavailable" || cov.pre_state === "unknown") {
    return { at: from, label: "从已保存的前录播放（按可用区间）", mode: "partial", why: "前录状态/锚点未知，只按已保存的可用区间跳转" };
  }
  const estimated = cov.anchor_quality === "estimated" || cov.anchor_quality === "legacy";
  if (cov.pre_state === "satisfied" && from <= reqFrom + 500) {
    return { at: from, label: "从已保存的前录播放", mode: "full", why: estimated ? "跳到已保存的前录起点（按推算时间定位）" : "跳到已保存的前录起点" };
  }
  return { at: from, label: "从已保存的前录播放（前录不完整）", mode: "partial", why: "只跳到已保存的部分，前录不完整" };
}

// The one default replay target for the card quick action and the detail's
// default jump: body first, confirmed pre-roll only when the body has nothing.
export function defaultReplayInfo(e) {
  const body = bodyJumpInfo(e);
  if (body) return { kind: "body", at: body.at, label: "回放", detailLabel: "去回放此刻", why: "", mode: "" };
  const pre = preJumpInfo(e);
  if (pre) return { kind: "pre", at: pre.at, label: "前录回放", detailLabel: pre.label, why: pre.why || "", mode: pre.mode || "" };
  return null;
}

// Event card quick action derived from the same computation.
//   jump   -> defaultReplayInfo target (body first saved, else confirmed pre-roll)
//   play   -> clip is playable, open detail to play the clip
//   detail -> nothing saved: open the detail, never invent a jump target
export function cardReplayAction(e) {
  const info = defaultReplayInfo(e);
  if (info) {
    return {
      act: "jump",
      kind: info.kind,
      at: info.at,
      label: info.kind === "pre" ? "前录回放" : "回放",
      title: info.kind === "pre"
        ? "从已保存的前录播放（事件本体没有已保存录像）"
        : "去回放此刻（事件本体内首个已保存时刻）",
    };
  }
  const clip = !!(e && (e.clip_state === "ready" || e.clip_state === "partial"));
  return {
    act: clip ? "play" : "detail",
    kind: "none",
    at: 0,
    label: clip ? "播放" : "详情",
    title: clip ? "打开详情播放短片" : "打开事件详情",
  };
}
