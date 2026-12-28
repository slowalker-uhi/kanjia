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
// Round 75 (v0.37.7): clipTailInfo / clipTailHint describe a playable clip
// that ends more than 1 s before the event body ends. Only a body proven
// covered over its whole range by the raw recording API (index_only evidence,
// not decoded frames) may say the recording covers the whole event, and only
// an existing v0.37.6 jump target that actually lands on the body start may
// point at 「去回放此刻」. Explicit writing / unknown / partial / missing /
// blocked / expired states and span lists with internal holes never count as
// full coverage, and never claim the recording is lost.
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

// Round 75 (v0.37.7): true only when the raw recording API proves coverage of
// the whole event body [start_ms, end_ms). raw_status "full" is index_only
// evidence, not decoded-frame proof. Explicit writing / unknown / partial /
// missing / blocked / expired states never count, even when a policy window
// says "full". When available_spans is present it must form a contiguous chain
// over the body (an internal hole is not proof); only without a span list does
// a full coverage window whose required range contains the body count.
export function bodyCoverageProven(e) {
  if (!e) return false;
  const start = Number(e.start_ms) || 0;
  const end = Number(e.end_ms) || 0;
  if (!start || end <= start) return false;
  if (rawStateOf(e) !== "available") return false;
  const cov = e.coverage && !e.coverage.historical ? e.coverage : null;
  const spans = cov && Array.isArray(cov.available_spans) ? cov.available_spans : null;
  if (spans && spans.length) return spansCoverBody(cov, start, end);
  if (cov && cov.status && cov.status !== "full") return false;
  if (cov && cov.status === "full") {
    const rf = Number(cov.required_from_ms) || 0, rt = Number(cov.required_to_ms) || 0;
    if (!(rf > 0 && rt > 0 && rf <= start && rt >= end)) return false;
  }
  return true;
}

// A contiguous chain of merged readable spans must cover [start, end) without
// a gap. Touching spans count as continuous; a span list that stops short, has
// an internal hole or was truncated by the server is not proof.
function spansCoverBody(cov, start, end) {
  const spans = Array.isArray(cov && cov.available_spans) ? cov.available_spans : null;
  if (!spans || !spans.length) return false;
  const list = [];
  for (const sp of spans) {
    const a = Number(sp && sp[0]) || 0, b = Number(sp && sp[1]) || 0;
    if (b > a) list.push([a, b]);
  }
  if (!list.length) return false;
  list.sort((x, y) => x[0] - y[0] || x[1] - y[1]);
  let cursor = start;
  for (const [a, b] of list) {
    if (b <= cursor) continue;
    if (a > cursor) return false;
    cursor = b;
    if (cursor >= end) return true;
  }
  return cursor >= end;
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

// ---- Round 75 (v0.37.7): clip tail vs event body ---------------------------
// The clip window is anchored on the trigger (anchor - pre .. anchor + post),
// not on [start_ms, end_ms] (clipcapture.go), so a long event's ready clip can
// still end seconds before the event body ends (production sample: 3.33 s).
// clipTailInfo describes that gap; clipTailHint words it once. The full-event
// guidance only appears when the raw API proves whole-body coverage and the
// existing v0.37.6 jump target actually lands on the body start. Writing /
// unknown / partial / missing / blocked / expired states and span lists with
// internal holes never promise full coverage and never claim a lost recording.

const CLIP_TAIL_TOLERANCE_MS = 1000;

function clockOf(ms) {
  const d = new Date(ms);
  const p = (n) => String(n).padStart(2, "0");
  return p(d.getHours()) + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds());
}

// Seconds with up to two decimals, trailing zeros trimmed: 3330 -> "3.33".
export function clipTailSeconds(ms) {
  const s = Math.max(0, Number(ms) || 0) / 1000;
  return String(Number(s.toFixed(2)));
}

// null unless the clip is playable (ready / partial) and ends more than 1 s
// before the event body end. clip_actual_to_ms == 0 means "not recorded", not
// "early": never draw a conclusion from a missing value.
export function clipTailInfo(e) {
  if (!e) return null;
  const st = e.clip_state || "";
  if (st !== "ready" && st !== "partial") return null;
  const clipTo = Number(e.clip_actual_to_ms) || 0;
  const bodyEnd = Number(e.end_ms) || 0;
  if (!clipTo || !bodyEnd) return null;
  const gapMs = bodyEnd - clipTo;
  if (gapMs <= CLIP_TAIL_TOLERANCE_MS) return null;
  const start = Number(e.start_ms) || 0;
  const jump = bodyJumpInfo(e);
  return {
    clipTo,
    bodyEnd,
    gapMs,
    gapSec: clipTailSeconds(gapMs),
    rawState: rawStateOf(e),
    complete: bodyCoverageProven(e),
    jumpAt: jump ? jump.at : 0,
    startTarget: !!jump && !!start && jump.at === start,
  };
}

export function clipTailHint(e) {
  const tail = clipTailInfo(e);
  if (!tail) return "";
  const head = `短片到 ${clockOf(tail.clipTo)}，比事件结束早 ${tail.gapSec} 秒；`;
  if (tail.complete) {
    return tail.startTarget
      ? `${head}原始录像覆盖整个事件，点「去回放此刻」查看。`
      : `${head}原始录像覆盖整个事件。`;
  }
  switch (tail.rawState) {
    case "writing": return `${head}原始录像仍在写入，是否覆盖到事件结束尚未确认。`;
    case "unknown": return `${head}原始录像状态未知，无法确认是否覆盖到事件结束。`;
    case "missing": return `${head}原始录像索引未覆盖到事件结束。`;
    case "blocked": return `${head}原始录像未保留到事件结束。`;
    case "expired": return `${head}原始录像已过期，未覆盖到事件结束。`;
    case "partial": return `${head}原始录像只覆盖了部分事件，未确认覆盖到事件结束。`;
    default: return `${head}原始录像可用区间不足以确认覆盖整个事件。`;
  }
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
