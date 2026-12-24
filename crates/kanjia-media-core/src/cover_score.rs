//! Bounded cover-candidate scoring (Round 60, KJ-R60-001).
//!
//! Pure numeric operator: the Go control plane decodes real frames and hands
//! this module coarse luma grids of a candidate frame and its previous frame.
//! It measures localized adjacent-frame change and decides which of the two
//! frames is more likely to contain the moving subject. It never accesses the
//! filesystem, network or any model and never claims a target class.
//!
//! # One discrete decision contract (Round 64, KJ-R64-006)
//!
//! Go (`internal/runtime/cover_candidates.go`, `coverDecisionOf`) and this
//! module implement the SAME decision rule. Every threshold is an integer
//! comparison on quantized values, so the two engines cannot disagree because
//! of float rounding:
//!
//! * `changed_thousandths = floor(changed_cells * 1000 / cells)`
//! * `region_thousandths  = floor(region_cells  * 1000 / cells)`
//! * `score_hundredths    = floor((10000 * region_cells + 4000 * changed_cells) / cells)`
//!   plus 1000 when `present == "current"`, minus 1500 when
//!   `present == "previous"`, clamped at 0.
//! * thresholds: `changed >= 10` thousandths (0.01), `region >= 5`
//!   thousandths (0.005), `score > 1000` hundredths (> 10.00).
//! * `eligible` is the single recommendation rule shared by the manual
//!   candidate list and the automatic cover: `present == "current"` and
//!   `changed >= 10` and `region >= 5` and `score > 1000`.
//! * `quality` is `"motion_nearby"` when eligible, `"unverified"` otherwise.
//! * `abstain` says why a candidate is not eligible: `no_reference`,
//!   `no_change`, `environment_change`, `previous_frame`,
//!   `uncertain_present`, `low_change`, `low_region`, `low_score`,
//!   `invalid_grid`.
//!
//! A frame without a reference frame never gets a fabricated one: the row is
//! `no_reference`, every quantized value is 0 and the candidate is not
//! eligible.

use serde::{Deserialize, Serialize};

/// Version of the cover-score stdin/stdout contract.
///
/// v3 adds the discrete decision fields (`changed_thousandths`,
/// `region_thousandths`, `score_hundredths`, `quality`, `eligible`,
/// `abstain`). The v2 float fields stay on the wire but are derived from the
/// quantized integers. The envelope `protocol` stays 1.
pub const COVER_SCORE_PROTOCOL: u32 = 3;
pub const MAX_CANDIDATES: usize = 8;
pub const MAX_CELLS: usize = 4096;
pub const MIN_CELLS: usize = 4;
pub const MAX_DIM_CELLS: usize = 64;

/// `|cur - prev| >= 12` luma levels marks a changed cell.
pub const CHANGE_LUMA_DELTA: i32 = 12;
/// Changed cells threshold in thousandths of the cell count (0.01).
pub const CHANGED_MIN_THOUSANDTHS: u32 = 10;
/// Largest connected region threshold in thousandths (0.005).
pub const REGION_MIN_THOUSANDTHS: u32 = 5;
/// Score threshold in hundredths of the v2 score (10.00).
pub const SCORE_MIN_HUNDREDTHS: u32 = 1000;

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Candidate {
    pub id: i64,
    pub cols: usize,
    pub rows: usize,
    pub cur: Vec<u8>,
    /// Previous frame grid. Absent means the caller has no reference frame;
    /// the helper must not invent one (KJ-R61-001).
    pub prev: Option<Vec<u8>>,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
pub struct ResultRow {
    pub id: i64,
    pub ok: bool,
    /// Derived from `changed_thousandths` (v3) so Go and Rust agree exactly.
    pub changed_ratio: f64,
    pub region_ratio: f64,
    pub present: String,
    pub score: f64,
    pub reason: String,
    /// Quantized decision fields (v3, KJ-R64-006).
    pub changed_thousandths: u32,
    pub region_thousandths: u32,
    pub score_hundredths: u32,
    pub quality: String,
    pub eligible: bool,
    pub abstain: String,
}

pub fn validate(c: &Candidate) -> Result<(), &'static str> {
    if c.id <= 0 {
        return Err("invalid_id");
    }
    if c.cols < 2 || c.rows < 2 || c.cols > MAX_DIM_CELLS || c.rows > MAX_DIM_CELLS {
        return Err("invalid_grid");
    }
    let cells = c.cols.checked_mul(c.rows).ok_or("invalid_grid")?;
    if !(MIN_CELLS..=MAX_CELLS).contains(&cells) {
        return Err("invalid_grid");
    }
    if c.cur.len() != cells {
        return Err("invalid_length");
    }
    if let Some(prev) = &c.prev {
        if prev.len() != cells {
            return Err("invalid_length");
        }
    }
    Ok(())
}

fn rejected(id: i64, reason: &'static str) -> ResultRow {
    ResultRow {
        id,
        ok: false,
        changed_ratio: 0.0,
        region_ratio: 0.0,
        present: "uncertain".to_string(),
        score: 0.0,
        reason: reason.to_string(),
        changed_thousandths: 0,
        region_thousandths: 0,
        score_hundredths: 0,
        quality: "unverified".to_string(),
        eligible: false,
        abstain: reason.to_string(),
    }
}

/// Quantized score in hundredths. Mirrored by `coverScoreHundredths` in Go.
pub fn score_hundredths(
    changed_cells: usize,
    region_cells: usize,
    cells: usize,
    present: &str,
) -> u32 {
    if cells == 0 || changed_cells == 0 || changed_cells * 2 > cells {
        return 0;
    }
    let n = cells as u64;
    let base = (10_000u64 * region_cells as u64 + 4_000u64 * changed_cells as u64) / n;
    let bonus: i64 = match present {
        "current" => 1000,
        "previous" => -1500,
        _ => 0,
    };
    let total = base as i64 + bonus;
    if total < 0 {
        0
    } else {
        total as u32
    }
}

/// Exact integer contrast comparison. Mirrored by `coverPresentOf` in Go:
/// compare the inside mean against the outside mean per frame with a margin
/// of 2 luma levels, multiplied through by `n_in * n_out` so no rounding is
/// involved.
fn present_of(
    in_cur: i64,
    in_prev: i64,
    out_cur: i64,
    out_prev: i64,
    n_in: usize,
    n_out: usize,
) -> &'static str {
    if n_in == 0 || n_out == 0 {
        return "uncertain";
    }
    let n_in = n_in as i64;
    let n_out = n_out as i64;
    let a = (in_cur * n_out - out_cur * n_in).abs();
    let b = (in_prev * n_out - out_prev * n_in).abs();
    let den = n_in * n_out;
    if a > b + 2 * den {
        "current"
    } else if b > a + 2 * den {
        "previous"
    } else {
        "uncertain"
    }
}

/// The single decision rule, shared with Go's `coverDecisionOf`. `cells`,
/// `changed_cells` and `region_cells` are cell counts; `present` is one of
/// "current" / "previous" / "uncertain"; `have_reference == false` means
/// there is no previous frame.
pub fn decide(
    id: i64,
    cells: usize,
    changed_cells: usize,
    region_cells: usize,
    present: &str,
    have_reference: bool,
) -> ResultRow {
    if cells == 0 || changed_cells > cells || region_cells > changed_cells {
        return rejected(id, "invalid_grid");
    }
    if !have_reference {
        return rejected(id, "no_reference");
    }
    let n = cells as u64;
    let changed_thousandths = (changed_cells as u64 * 1000 / n) as u32;
    let region_thousandths = (region_cells as u64 * 1000 / n) as u32;
    let changed_ratio = f64::from(changed_thousandths) / 1000.0;
    let region_ratio = f64::from(region_thousandths) / 1000.0;
    if changed_cells == 0 {
        return ResultRow {
            id,
            ok: false,
            changed_ratio,
            region_ratio,
            present: "uncertain".to_string(),
            score: 0.0,
            reason: "no_change".to_string(),
            changed_thousandths,
            region_thousandths,
            score_hundredths: 0,
            quality: "unverified".to_string(),
            eligible: false,
            abstain: "no_change".to_string(),
        };
    }
    if changed_cells * 2 > cells {
        // Most of the frame changed: exposure/night-vision/global shift, not
        // a subject. The caller labels this `environment_change`.
        return ResultRow {
            id,
            ok: false,
            changed_ratio,
            region_ratio,
            present: "uncertain".to_string(),
            score: 0.0,
            reason: "global_change".to_string(),
            changed_thousandths,
            region_thousandths,
            score_hundredths: 0,
            quality: "unverified".to_string(),
            eligible: false,
            abstain: "environment_change".to_string(),
        };
    }
    let present = match present {
        "current" | "previous" => present,
        _ => "uncertain",
    };
    let ok = region_thousandths >= REGION_MIN_THOUSANDTHS;
    let score_hundredths = score_hundredths(changed_cells, region_cells, cells, present);
    let score = f64::from(score_hundredths) / 100.0;
    let reason = match present {
        "current" => "localized_current",
        "previous" => "localized_previous",
        _ => "uncertain",
    };
    let eligible = present == "current"
        && changed_thousandths >= CHANGED_MIN_THOUSANDTHS
        && region_thousandths >= REGION_MIN_THOUSANDTHS
        && score_hundredths > SCORE_MIN_HUNDREDTHS;
    let (quality, abstain) = if eligible {
        ("motion_nearby", "")
    } else {
        let abstain = match present {
            "previous" => "previous_frame",
            "uncertain" => "uncertain_present",
            _ if changed_thousandths < CHANGED_MIN_THOUSANDTHS => "low_change",
            _ if region_thousandths < REGION_MIN_THOUSANDTHS => "low_region",
            _ => "low_score",
        };
        ("unverified", abstain)
    };
    ResultRow {
        id,
        ok,
        changed_ratio,
        region_ratio,
        present: present.to_string(),
        score,
        reason: reason.to_string(),
        changed_thousandths,
        region_thousandths,
        score_hundredths,
        quality: quality.to_string(),
        eligible,
        abstain: abstain.to_string(),
    }
}

/// Compares the two grids: a localized connected change region with a clear
/// contrast difference between the two frames decides `present`. Appearance
/// (current has the object, previous is background) yields `current`;
/// departure yields `previous`; ambiguous cases stay `uncertain`.
pub fn compute(c: &Candidate) -> ResultRow {
    if let Err(reason) = validate(c) {
        return rejected(c.id, reason);
    }
    let n = c.cols * c.rows;
    let Some(prev) = c.prev.as_deref() else {
        return decide(c.id, n, 0, 0, "uncertain", false);
    };
    let mut changed = vec![false; n];
    let mut changed_n = 0usize;
    for i in 0..n {
        if (i32::from(c.cur[i]) - i32::from(prev[i])).abs() >= CHANGE_LUMA_DELTA {
            changed[i] = true;
            changed_n += 1;
        }
    }
    if changed_n == 0 {
        return decide(c.id, n, 0, 0, "uncertain", true);
    }
    // Largest 4-connected changed component.
    let mut seen = vec![false; n];
    let mut best: Vec<usize> = Vec::new();
    let mut stack: Vec<usize> = Vec::new();
    for i in 0..n {
        if !changed[i] || seen[i] {
            continue;
        }
        seen[i] = true;
        stack.clear();
        stack.push(i);
        let mut comp: Vec<usize> = Vec::new();
        while let Some(j) = stack.pop() {
            comp.push(j);
            let cx = (j % c.cols) as isize;
            let cy = (j / c.cols) as isize;
            for (dx, dy) in [(1isize, 0isize), (-1, 0), (0, 1), (0, -1)] {
                let nx = cx + dx;
                let ny = cy + dy;
                if nx < 0 || ny < 0 || nx >= c.cols as isize || ny >= c.rows as isize {
                    continue;
                }
                let k = (ny as usize) * c.cols + (nx as usize);
                if changed[k] && !seen[k] {
                    seen[k] = true;
                    stack.push(k);
                }
            }
        }
        if comp.len() > best.len() {
            best = comp;
        }
    }
    if best.is_empty() {
        return decide(c.id, n, 0, 0, "uncertain", true);
    }
    let region_n = best.len();
    if changed_n * 2 > n {
        return decide(c.id, n, changed_n, region_n, "uncertain", true);
    }
    // Contrast of the changed region against the rest of the frame, separately
    // for the current and the previous frame.
    let mut in_set = vec![false; n];
    for &j in &best {
        in_set[j] = true;
    }
    let (mut in_cur, mut in_prev, mut out_cur, mut out_prev) = (0i64, 0i64, 0i64, 0i64);
    let (mut n_in, mut n_out) = (0usize, 0usize);
    for i in 0..n {
        if in_set[i] {
            in_cur += i64::from(c.cur[i]);
            in_prev += i64::from(prev[i]);
            n_in += 1;
        } else {
            out_cur += i64::from(c.cur[i]);
            out_prev += i64::from(prev[i]);
            n_out += 1;
        }
    }
    let present = present_of(in_cur, in_prev, out_cur, out_prev, n_in, n_out);
    decide(c.id, n, changed_n, region_n, present, true)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn cand(id: i64, cols: usize, rows: usize, cur: Vec<u8>, prev: Vec<u8>) -> Candidate {
        Candidate {
            id,
            cols,
            rows,
            cur,
            prev: Some(prev),
        }
    }

    /// 32x24 grid, background 80, object block 220 at x 10..18 / y 10..16.
    fn object_grid() -> (usize, usize, Vec<u8>, Vec<u8>) {
        let (cols, rows) = (32usize, 24usize);
        let bg = vec![80u8; cols * rows];
        let mut obj = bg.clone();
        for y in 10..16 {
            for x in 10..18 {
                obj[y * cols + x] = 220;
            }
        }
        (cols, rows, obj, bg)
    }

    #[test]
    fn missing_reference_is_not_scored() {
        let r = compute(&Candidate {
            id: 1,
            cols: 8,
            rows: 8,
            cur: vec![100u8; 64],
            prev: None,
        });
        assert!(!r.ok, "no reference must not be scored: {r:?}");
        assert_eq!(r.reason, "no_reference");
        assert_eq!(r.abstain, "no_reference");
        assert_eq!(r.present, "uncertain");
        assert_eq!(r.score, 0.0);
        assert_eq!(r.quality, "unverified");
        assert!(!r.eligible);
        assert_eq!(r.changed_thousandths, 0);
        assert_eq!(r.region_thousandths, 0);
        assert_eq!(r.score_hundredths, 0);
    }

    #[test]
    fn appearance_selects_current_and_departure_selects_previous() {
        let (cols, rows, obj, bg) = object_grid();
        let appear = cand(1, cols, rows, obj.clone(), bg.clone());
        let dep = cand(2, cols, rows, bg.clone(), obj.clone());
        let r1 = compute(&appear);
        let r2 = compute(&dep);
        assert_eq!(r1.present, "current", "r1={r1:?}");
        assert_eq!(r2.present, "previous", "r2={r2:?}");
        assert!(r1.score > r2.score);
        assert_eq!(r1.reason, "localized_current");
        assert_eq!(r2.reason, "localized_previous");
        assert_eq!(r1.abstain, "");
        assert!(r1.eligible, "appearance must be eligible: {r1:?}");
        assert_eq!(r1.quality, "motion_nearby");
        assert!(!r2.eligible, "departure must never be eligible: {r2:?}");
        assert_eq!(r2.abstain, "previous_frame");
        assert_eq!(r2.quality, "unverified");
    }

    #[test]
    fn global_change_is_rejected() {
        let cols = 16usize;
        let rows = 16usize;
        let cur = vec![200u8; cols * rows];
        let prev = vec![20u8; cols * rows];
        let r = compute(&cand(1, cols, rows, cur, prev));
        assert!(!r.ok);
        assert_eq!(r.reason, "global_change");
        assert_eq!(r.abstain, "environment_change");
        assert_eq!(r.present, "uncertain");
        assert_eq!(r.quality, "unverified");
        assert!(!r.eligible);
        assert_eq!(r.score_hundredths, 0);
        assert_eq!(r.changed_thousandths, 1000);
    }

    #[test]
    fn identical_frames_have_no_evidence() {
        let cur = vec![100u8; 64];
        let r = compute(&cand(1, 8, 8, cur.clone(), cur));
        assert!(!r.ok);
        assert_eq!(r.reason, "no_change");
        assert_eq!(r.abstain, "no_change");
        assert_eq!(r.changed_thousandths, 0);
        assert!(!r.eligible);
    }

    #[test]
    fn invalid_inputs_are_rejected() {
        assert!(!compute(&cand(0, 8, 8, vec![0; 64], vec![0; 64])).ok);
        assert!(!compute(&cand(1, 8, 8, vec![0; 63], vec![0; 64])).ok);
        assert!(!compute(&cand(1, 1, 1, vec![0], vec![0])).ok);
        assert_eq!(
            compute(&cand(0, 8, 8, vec![0; 64], vec![0; 64])).abstain,
            "invalid_id"
        );
        assert_eq!(
            compute(&cand(1, 8, 8, vec![0; 63], vec![0; 64])).abstain,
            "invalid_length"
        );
    }

    // --- Round 64 (KJ-R64-006): quantized threshold boundaries ---

    #[test]
    fn changed_threshold_is_inclusive_at_ten_thousandths() {
        // 1 changed cell out of 100 -> exactly 10 thousandths (0.01).
        let r = decide(1, 100, 1, 1, "current", true);
        assert_eq!(r.changed_thousandths, 10);
        assert_eq!(r.region_thousandths, 10);
        assert_eq!(r.score_hundredths, 1140);
        assert!(r.ok && r.eligible, "{r:?}");
        assert_eq!(r.quality, "motion_nearby");
        assert_eq!(r.abstain, "");
    }

    #[test]
    fn changed_below_threshold_abstains_even_with_high_score() {
        // 1 changed cell out of 110 -> 9 thousandths (floor), score 1127 > 1000.
        let r = decide(1, 110, 1, 1, "current", true);
        assert_eq!(r.changed_thousandths, 9);
        assert_eq!(r.score_hundredths, 1127);
        assert!(!r.eligible, "{r:?}");
        assert_eq!(r.abstain, "low_change");
        assert_eq!(r.quality, "unverified");
        assert_eq!(r.reason, "localized_current");
    }

    #[test]
    fn region_threshold_boundaries() {
        // 1 region cell out of 200 -> exactly 5 thousandths (0.005).
        let ok = decide(1, 200, 2, 1, "current", true);
        assert_eq!(ok.changed_thousandths, 10);
        assert_eq!(ok.region_thousandths, 5);
        assert!(ok.ok, "{ok:?}");
        assert_eq!(ok.score_hundredths, 1090);
        assert!(ok.eligible);
        // 1 region cell out of 250 -> 4 thousandths: below the region floor.
        let low = decide(1, 250, 3, 1, "current", true);
        assert_eq!(low.changed_thousandths, 12);
        assert_eq!(low.region_thousandths, 4);
        assert!(!low.ok, "{low:?}");
        assert!(!low.eligible);
        assert_eq!(low.abstain, "low_region");
    }

    #[test]
    fn previous_and_uncertain_are_never_eligible() {
        let prev = decide(1, 100, 10, 5, "previous", true);
        assert_eq!(prev.reason, "localized_previous");
        assert_eq!(prev.abstain, "previous_frame");
        assert!(!prev.eligible);
        // base 900, previous -1500 -> clamped at 0
        assert_eq!(prev.score_hundredths, 0);
        let unc = decide(1, 100, 10, 5, "uncertain", true);
        assert_eq!(unc.reason, "uncertain");
        assert_eq!(unc.abstain, "uncertain_present");
        assert!(!unc.eligible);
        // base 900, uncertain adds no bonus
        assert_eq!(unc.score_hundredths, 900);
    }

    #[test]
    fn previous_score_clamps_at_zero() {
        // 1 changed cell out of 1000 -> base 14, minus 1500 -> clamp 0.
        let r = decide(1, 1000, 1, 1, "previous", true);
        assert_eq!(r.score_hundredths, 0);
        assert_eq!(r.score, 0.0);
    }

    #[test]
    fn absent_reference_wins_over_every_other_signal() {
        let r = decide(1, 100, 100, 100, "current", false);
        assert_eq!(r.reason, "no_reference");
        assert_eq!(r.abstain, "no_reference");
        assert_eq!(r.changed_thousandths, 0);
        assert!(!r.eligible);
    }

    #[test]
    fn global_change_abstains_with_environment_change() {
        // 51 of 100 cells changed -> global.
        let r = decide(1, 100, 51, 10, "current", true);
        assert_eq!(r.reason, "global_change");
        assert_eq!(r.abstain, "environment_change");
        assert_eq!(r.changed_thousandths, 510);
        assert_eq!(r.region_thousandths, 100);
        assert!(!r.ok && !r.eligible);
        assert_eq!(r.score_hundredths, 0);
    }

    #[test]
    fn invalid_counts_are_rejected() {
        assert_eq!(decide(1, 0, 0, 0, "current", true).abstain, "invalid_grid");
        assert_eq!(
            decide(1, 100, 101, 1, "current", true).abstain,
            "invalid_grid"
        );
        assert_eq!(
            decide(1, 100, 10, 11, "current", true).abstain,
            "invalid_grid"
        );
    }

    #[test]
    fn largest_grid_does_not_overflow() {
        let r = decide(1, MAX_CELLS, MAX_CELLS, MAX_CELLS, "current", true);
        assert_eq!(r.changed_thousandths, 1000);
        assert_eq!(r.reason, "global_change");
        let r = decide(1, MAX_CELLS, 40, 20, "current", true);
        assert_eq!(r.changed_thousandths, 9); // 40 * 1000 / 4096 = 9
        assert!(!r.eligible);
    }

    #[test]
    fn contrast_tie_is_uncertain() {
        // A symmetric change (equal contrast in both frames) is ambiguous:
        // inside 110/50, outside 80 -> |in_cur - 80| == |in_prev - 80| = 30.
        let (cols, rows) = (8usize, 8usize);
        let mut cur = vec![80u8; cols * rows];
        let mut prev = vec![80u8; cols * rows];
        cur[27] = 110;
        cur[28] = 110;
        prev[27] = 50;
        prev[28] = 50;
        let r = compute(&cand(1, cols, rows, cur, prev));
        assert_eq!(r.present, "uncertain", "{r:?}");
        assert_eq!(r.reason, "uncertain");
        assert_eq!(r.abstain, "uncertain_present");
        assert!(!r.eligible);
    }
}
