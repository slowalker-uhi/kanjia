// coordinator.js — pure scheduling logic for the multi-camera sync wall
// (Round 45, KJ-R45).
//
// PlaybackCoordinator holds NO DOM and NO network: it is the state machine the
// sync view drives. Every jump bumps a generation; pane actions carry that
// generation so a late response for an older jump can never overwrite the
// current one. The view builds URLs from the returned plan.

export const PANE = {
  IDLE: "idle",
  LOADING: "loading",
  READY: "ready",
  PLAYING: "playing",
  PAUSED: "paused",
  GAP: "gap",
  NO_RECORDING: "no_recording",
  // Round 69 (A1): the day DOES have segments, but the cursor sits before the
  // first one. That is "the recording starts at HH:MM:SS", not an inter-segment
  // gap and not "this lens has no recording today".
  BEFORE_FIRST: "before_first",
  // Round 68 (KJ-R67-008): the cursor is past the last indexed segment of a
  // day that DOES have segments. This is the live tail while a segment is
  // still open, and it must never be reported as "no recording today".
  AFTER_LAST: "after_last",
  // Round 68 (KJ-R67-010): the segment needs HEVC, the browser cannot decode it
  // and the user pinned 原画. A capability state, not a read failure.
  UNSUPPORTED: "unsupported",
  ERROR: "error",
  STALE: "stale",
};

export const DRIFT_MS = 2000;

export class PlaybackCoordinator {
  constructor({ lenses = [], from = 0, to = 0 } = {}) {
    this.lenses = lenses.slice();
    this.from = from;
    this.to = to;
    this.clock = from;
    this.gen = 0;
    this.segments = new Map(); // lens -> sorted segments
    this.panes = new Map(); // lens -> pane state
    this.events = []; // {lens,start_ms,end_ms,type}
    for (const id of this.lenses) this.panes.set(id, this._blank(id));
  }

  _blank(lens) {
    return {
      lens, state: PANE.IDLE, gen: 0, segId: null, seg: null,
      baseMS: 0, mediaMS: 0, error: "", reason: "",
    };
  }

  setWindow(from, to) {
    this.from = from;
    this.to = to;
    this.clock = Math.min(Math.max(this.clock || from, from), to);
  }

  setLenses(lenses) {
    this.lenses = lenses.slice();
    const keep = new Set(lenses);
    for (const id of [...this.panes.keys()]) if (!keep.has(id)) this.panes.delete(id);
    for (const id of lenses) if (!this.panes.has(id)) this.panes.set(id, this._blank(id));
  }

  setSegments(lens, segments) {
    const list = (segments || []).slice().sort((a, b) => a.start_ms - b.start_ms);
    this.segments.set(lens, list);
  }

  setEvents(evs) {
    this.events = (evs || []).slice().sort((a, b) => a.start_ms - b.start_ms);
  }

  segmentsOf(lens) { return this.segments.get(lens) || []; }

  // Round 69 (A1): a segment may run past the day window (continuous
  // recording crosses midnight). Inside this day it only covers up to `to`,
  // and `to` itself is outside the day. Without this clamp the historical
  // day-end tail was unreachable (the clock stopped at to-1 inside the last
  // segment) and 回到最后一段 picked the second-to-last segment.
  _effEnd(s) { return this.to ? Math.min(s.end_ms, this.to) : s.end_ms; }

  // segAt returns the segment covering ms (half-open [start,end), end inclusive
  // only for the last one) or null.
  segAt(lens, ms) {
    if (this.to && ms >= this.to) return null;
    const list = this.segmentsOf(lens);
    for (let i = 0; i < list.length; i++) {
      const s = list[i];
      const end = this._effEnd(s);
      if (ms >= s.start_ms && (ms < end || (i === list.length - 1 && ms <= end))) return s;
    }
    return null;
  }

  nextSegment(lens, ms) {
    return this.segmentsOf(lens).find((s) => s.start_ms > ms) || null;
  }

  prevSegment(lens, ms) {
    const list = this.segmentsOf(lens);
    for (let i = list.length - 1; i >= 0; i--) if (this._effEnd(list[i]) <= ms) return list[i];
    return null;
  }

  // gapAround returns the previous/next segment and the gap length in ms.
  gapAround(lens, ms) {
    const prev = this.prevSegment(lens, ms);
    const next = this.segmentsOf(lens).find((s) => s.start_ms > ms) || null;
    const gFrom = prev ? this._effEnd(prev) : this.from;
    const gTo = next ? next.start_ms : this.to;
    return { prev, next, gapMS: Math.max(0, gTo - Math.max(ms, gFrom)) };
  }

  // plan jumps the whole wall to clockMS. It bumps the generation and returns
  // one action per lens:
  //   {lens, gen, kind:"load"|"seek"|"none", state, segment, mediaMS, baseMS,
  //    reason, gapMS, prev, next}
  // kind "seek" means the pane already plays the same segment and the media
  // must NOT be reopened — only its currentTime is corrected.
  plan(ms) {
    this.clock = ms;
    this.gen++;
    const gen = this.gen;
    const out = [];
    for (const lens of this.lenses) {
      const p = this.panes.get(lens) || this._blank(lens);
      const seg = this.segAt(lens, ms);
      if (!seg) {
        const u = this._uncovered(lens, ms);
        p.gen = gen;
        p.segId = null;
        p.seg = null;
        p.baseMS = ms;
        p.mediaMS = 0;
        p.error = "";
        p.state = u.state;
        p.reason = u.reason;
        out.push({ lens, gen, kind: "none", state: p.state, segment: null, mediaMS: 0, baseMS: ms, reason: p.reason, gapMS: u.gapMS, prev: u.prev, next: u.next });
        continue;
      }
      const mediaMS = Math.max(0, ms - seg.start_ms);
      const same = p.segId === seg.id && (p.state === PANE.READY || p.state === PANE.PLAYING || p.state === PANE.PAUSED || p.state === PANE.LOADING);
      p.gen = gen;
      p.segId = seg.id;
      p.seg = seg;
      p.baseMS = seg.start_ms;
      p.mediaMS = mediaMS;
      p.error = "";
      p.reason = same ? "seek" : "";
      p.state = PANE.LOADING;
      out.push({ lens, gen, kind: same ? "seek" : "load", state: PANE.LOADING, segment: seg, mediaMS, baseMS: seg.start_ms, reason: same ? "same_segment" : "new_segment", gapMS: 0, prev: null, next: null });
    }
    return out;
  }

  // _uncovered classifies a cursor that no segment covers. Round 69 (A1) splits
  // the old GAP bucket into three honest states:
  //   BEFORE_FIRST  day has segments, cursor before the first (next, no prev)
  //   GAP           between two known segments (prev and next)
  //   AFTER_LAST    past the last indexed segment of a day that has segments
  //   NO_RECORDING  the day has no segments at all
  _uncovered(lens, ms) {
    const list = this.segmentsOf(lens);
    const hasAny = list.length > 0;
    const g = this.gapAround(lens, ms);
    let state = PANE.NO_RECORDING;
    let reason = "no_recording";
    if (hasAny && !g.next && ms >= this._effEnd(list[list.length - 1])) {
      state = PANE.AFTER_LAST;
      reason = "after_last";
    } else if (hasAny && g.next && !g.prev) {
      state = PANE.BEFORE_FIRST;
      reason = "before_first";
    } else if (hasAny && g.next) {
      state = PANE.GAP;
      reason = "gap";
    }
    return { state, reason, gapMS: g.gapMS, prev: g.prev, next: g.next };
  }

  // planLens re-evaluates ONE pane after its segment list changed (a tail
  // refresh, a correction) without touching the other panes or their
  // generation: an unaffected pane keeps playing and is never reopened.
  planLens(lens, ms) {
    const p = this.panes.get(lens);
    if (!p) return null;
    const gen = ++this.gen;
    const seg = this.segAt(lens, ms);
    if (!seg) {
      const u = this._uncovered(lens, ms);
      p.gen = gen;
      p.segId = null;
      p.seg = null;
      p.baseMS = ms;
      p.mediaMS = 0;
      p.error = "";
      p.state = u.state;
      p.reason = u.reason;
      return { lens, gen, kind: "none", state: p.state, segment: null, mediaMS: 0, baseMS: ms, reason: p.reason, gapMS: u.gapMS, prev: u.prev, next: u.next };
    }
    const mediaMS = Math.max(0, ms - seg.start_ms);
    const same = p.segId === seg.id && (p.state === PANE.READY || p.state === PANE.PLAYING || p.state === PANE.PAUSED || p.state === PANE.LOADING);
    p.gen = gen;
    p.segId = seg.id;
    p.seg = seg;
    p.baseMS = seg.start_ms;
    p.mediaMS = mediaMS;
    p.error = "";
    p.reason = same ? "seek" : "";
    p.state = PANE.LOADING;
    return { lens, gen, kind: same ? "seek" : "load", state: PANE.LOADING, segment: seg, mediaMS, baseMS: seg.start_ms, reason: same ? "same_segment" : "new_segment", gapMS: 0, prev: null, next: null };
  }

  // planAt re-evaluates where a pane that fell behind should be without
  // touching the other panes (drift correction only relocates the drifted one).
  planDrift(lens, ms) {
    const p = this.panes.get(lens);
    if (!p || p.state === PANE.IDLE) return null;
    const seg = this.segAt(lens, ms);
    if (!seg) return null; // uncovered time: the regular tick shows gap/no_recording
    const mediaMS = Math.max(0, ms - seg.start_ms);
    if (p.segId === seg.id) {
      p.baseMS = seg.start_ms;
      p.mediaMS = mediaMS;
      return { lens, gen: p.gen, kind: "seek", segment: seg, mediaMS, baseMS: seg.start_ms };
    }
    return { lens, gen: p.gen, kind: "load", segment: seg, mediaMS, baseMS: seg.start_ms };
  }

  apply(action) {
    const p = this.panes.get(action.lens);
    if (!p || p.gen !== action.gen) return false; // stale generation
    if (action.kind === "load" || action.kind === "seek") {
      p.seg = action.segment;
      p.segId = action.segment && action.segment.id;
    }
    return true;
  }

  markLoaded(lens, gen, playing = false) {
    const p = this.panes.get(lens);
    if (!p || p.gen !== gen) return false;
    p.state = playing ? PANE.PLAYING : PANE.READY;
    p.error = "";
    return true;
  }

  markPlaying(lens, gen) {
    const p = this.panes.get(lens);
    if (!p || p.gen !== gen) return false;
    p.state = PANE.PLAYING;
    p.error = "";
    return true;
  }

  markPaused(lens, gen) {
    const p = this.panes.get(lens);
    if (!p || p.gen !== gen) return false;
    if (p.state === PANE.PLAYING) p.state = PANE.PAUSED;
    return true;
  }

  markError(lens, gen, reason = "error") {
    const p = this.panes.get(lens);
    if (!p || p.gen !== gen) return false;
    p.state = PANE.ERROR;
    p.error = reason;
    return true;
  }

  // wallMS returns the wall clock a playing pane is at, given its current
  // video.currentTime (seconds) and the baseMS that currentTime 0 maps to.
  wallMS(lens, currentTime) {
    const p = this.panes.get(lens);
    if (!p || p.segId == null) return null;
    return p.baseMS + Math.max(0, currentTime) * 1000;
  }

  // drifting returns lenses whose wall clock is more than DRIFT_MS off.
  drifting(clock, currentTimes) {
    const out = [];
    for (const lens of this.lenses) {
      const p = this.panes.get(lens);
      if (!p || p.segId == null) continue;
      if (p.state !== PANE.PLAYING) continue;
      const ct = currentTimes.get ? currentTimes.get(lens) : currentTimes[lens];
      if (ct == null) continue;
      const wall = this.wallMS(lens, ct);
      if (wall != null && Math.abs(wall - clock) > DRIFT_MS) out.push({ lens, wall, delta: wall - clock });
    }
    return out;
  }

  setClock(ms) { this.clock = ms; }

  snapshot() {
    return [...this.panes.values()].map((p) => ({ ...p }));
  }
}

// isSyncUsableState reports whether a pane counts as actually playing video
// (ready/paused after a real loadeddata, or playing after a real frame).
export function isReadyState(s) {
  return s === PANE.READY || s === PANE.PLAYING || s === PANE.PAUSED;
}
