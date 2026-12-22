//! Shared recording-coverage interval contract (KJ-R54-002).
//!
//! Pure time-window computation over half-open `[from, to)` millisecond
//! intervals. The Go implementation (`internal/covcontract`) and the Python
//! deploy guard implement the same rules and share `testdata/coverage/cases.tsv`.
//! This module never touches files, the database, the network or the clock: it
//! only computes over validated metadata handed in by the caller.

use serde::{Deserialize, Serialize};

pub const MAX_MISSING: usize = 8;
pub const MAX_GAP_DETAILS: usize = 16;
pub const OPEN_TAIL_SLACK_MS: i64 = 1500;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Interval {
    pub from: i64,
    pub to: i64,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Gap {
    pub from: i64,
    pub to: i64,
    pub kind: String,
    pub reason: String,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Input {
    pub required_from_ms: i64,
    pub required_to_ms: i64,
    pub segments: Vec<Interval>,
    pub open_start_ms: i64,
    pub open_last_video_ms: i64,
    pub open_fresh: bool,
    pub now_ms: i64,
    pub pre_ms: i64,
}

/// Maximum number of segments accepted in one canonical window (KJ-R57-004).
pub const MAX_INPUT_SEGMENTS: usize = 256;

/// Domain validation shared with the Go reference CLI and the Python guard
/// (strict protocol v2). Semantic computation itself still reports `unknown`
/// for an invalid window; the diagnostic CLIs reject such input outright.
pub fn validate_input(input: &Input) -> std::result::Result<(), &'static str> {
    if input.required_to_ms <= input.required_from_ms {
        return Err("invalid required window");
    }
    if input.pre_ms < 0 || input.now_ms < 0 {
        return Err("negative time value");
    }
    if input.segments.len() > MAX_INPUT_SEGMENTS {
        return Err("too many segments in window");
    }
    for s in &input.segments {
        if s.to <= s.from {
            return Err("segment must satisfy from<to");
        }
    }
    Ok(())
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Result {
    pub status: String,
    pub required_from_ms: i64,
    pub required_to_ms: i64,
    pub required_ms: i64,
    pub covered_ms: i64,
    pub spans: Vec<[i64; 2]>,
    pub first_available_ms: i64,
    pub missing: Vec<[i64; 2]>,
    pub missing_truncated: bool,
    pub gaps: Vec<Gap>,
    pub gap_details_truncated: bool,
    pub pending_tail_ms: i64,
    pub unrecoverable_ms: i64,
    pub pre_missing_ms: i64,
    pub pre_pending_ms: i64,
    pub pre_state: String,
    pub pre_ok: bool,
    pub pending_until_ms: i64,
}

/// Clamp intervals to `[from, to)`, sort and merge overlapping/touching ranges.
pub fn normalize(segments: &[Interval], from: i64, to: i64) -> Vec<Interval> {
    if to <= from {
        return Vec::new();
    }
    let mut out: Vec<Interval> = Vec::new();
    for s in segments {
        if s.to <= s.from {
            continue;
        }
        let a = s.from.max(from);
        let b = s.to.min(to);
        if b > a {
            out.push(Interval { from: a, to: b });
        }
    }
    if out.is_empty() {
        return out;
    }
    out.sort_by(|a, b| a.from.cmp(&b.from).then(a.to.cmp(&b.to)));
    let mut merged: Vec<Interval> = vec![out[0]];
    for cur in out.iter().skip(1) {
        let last = merged.last_mut().expect("non-empty");
        if cur.from <= last.to {
            if cur.to > last.to {
                last.to = cur.to;
            }
        } else {
            merged.push(*cur);
        }
    }
    merged
}

fn classify_gap(input: &Input, from: i64, to: i64) -> Gap {
    let pending = input.open_fresh
        && input.open_last_video_ms > 0
        && to == input.required_to_ms
        && from >= input.open_start_ms
        && from <= input.open_last_video_ms.saturating_add(OPEN_TAIL_SLACK_MS);
    if pending {
        return Gap {
            from,
            to,
            kind: "pending".to_string(),
            reason: "writing_tail".to_string(),
        };
    }
    let reason = if from == input.required_from_ms {
        "pre_roll_missing"
    } else if to == input.required_to_ms {
        "post_roll_missing"
    } else {
        "recording_gap"
    };
    Gap {
        from,
        to,
        kind: "unrecoverable".to_string(),
        reason: reason.to_string(),
    }
}

/// Evaluate one required window against the given coverage.
pub fn compute(input: &Input) -> Result {
    let mut res = Result {
        status: "unknown".to_string(),
        required_from_ms: input.required_from_ms,
        required_to_ms: input.required_to_ms,
        required_ms: 0,
        covered_ms: 0,
        spans: Vec::new(),
        first_available_ms: 0,
        missing: Vec::new(),
        missing_truncated: false,
        gaps: Vec::new(),
        gap_details_truncated: false,
        pending_tail_ms: 0,
        unrecoverable_ms: 0,
        pre_missing_ms: 0,
        pre_pending_ms: 0,
        pre_state: "unknown".to_string(),
        pre_ok: false,
        pending_until_ms: 0,
    };
    if input.required_to_ms <= input.required_from_ms {
        return res;
    }
    res.required_ms = input.required_to_ms - input.required_from_ms;
    let spans = normalize(
        &input.segments,
        input.required_from_ms,
        input.required_to_ms,
    );
    res.spans = spans.iter().map(|s| [s.from, s.to]).collect();
    for sp in &spans {
        res.covered_ms = res.covered_ms.saturating_add(sp.to - sp.from);
    }
    if res.covered_ms > res.required_ms {
        res.covered_ms = res.required_ms;
    }
    if let Some(first) = spans.first() {
        res.first_available_ms = first.from;
    }

    let pre_end = input
        .required_from_ms
        .saturating_add(input.pre_ms)
        .min(input.required_to_ms);
    let add_missing = |a: i64, b: i64, res: &mut Result| {
        if b <= a {
            return;
        }
        // Totals accumulate over every gap; the bounded arrays below only cap
        // the detail output (KJ-R55-003).
        let g = classify_gap(input, a, b);
        if g.kind == "pending" {
            res.pending_tail_ms = res.pending_tail_ms.saturating_add(b - a);
            if pre_end > input.required_from_ms {
                let pa = a.max(input.required_from_ms);
                let pb = b.min(pre_end);
                if pb > pa {
                    res.pre_pending_ms = res.pre_pending_ms.saturating_add(pb - pa);
                }
            }
        } else {
            res.unrecoverable_ms = res.unrecoverable_ms.saturating_add(b - a);
            if pre_end > input.required_from_ms {
                let pa = a.max(input.required_from_ms);
                let pb = b.min(pre_end);
                if pb > pa {
                    res.pre_missing_ms = res.pre_missing_ms.saturating_add(pb - pa);
                }
            }
        }
        if res.missing.len() < MAX_MISSING {
            res.missing.push([a, b]);
        } else {
            res.missing_truncated = true;
        }
        if res.gaps.len() < MAX_GAP_DETAILS {
            res.gaps.push(g);
        } else {
            res.gap_details_truncated = true;
        }
    };
    let mut cursor = input.required_from_ms;
    for sp in &spans {
        if sp.from > cursor {
            add_missing(cursor, sp.from, &mut res);
        }
        if sp.to > cursor {
            cursor = sp.to;
        }
    }
    if cursor < input.required_to_ms {
        add_missing(cursor, input.required_to_ms, &mut res);
    }

    if res.covered_ms >= res.required_ms {
        res.status = "full".to_string();
    } else if res.unrecoverable_ms > 0 {
        res.status = if res.covered_ms <= 0 {
            "none".to_string()
        } else {
            "partial".to_string()
        };
    } else {
        res.status = "pending".to_string();
        if input.required_to_ms > input.now_ms {
            res.pending_until_ms = input.required_to_ms;
        }
    }
    // "Pre-roll satisfied" is stronger than "no unrecoverable gap": a writing
    // tail overlapping the pre-roll window is pending, not satisfied
    // (KJ-R56-002).
    res.pre_state = if res.pre_missing_ms > 0 {
        "missing"
    } else if res.pre_pending_ms > 0 {
        "pending"
    } else {
        "satisfied"
    }
    .to_string();
    res.pre_ok = res.pre_state == "satisfied";
    res
}
