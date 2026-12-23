//! Bounded cover-candidate scoring (Round 60, KJ-R60-001).
//!
//! Pure numeric operator: the Go control plane decodes real frames and hands
//! this module coarse luma grids of a candidate frame and its previous frame.
//! It measures localized adjacent-frame change and decides which of the two
//! frames is more likely to contain the moving subject. It never accesses the
//! filesystem, network or any model and never claims a target class.

use serde::{Deserialize, Serialize};

/// Version of the cover-score stdin/stdout contract.
pub const COVER_SCORE_PROTOCOL: u32 = 2;
pub const MAX_CANDIDATES: usize = 8;
pub const MAX_CELLS: usize = 4096;
pub const MIN_CELLS: usize = 4;
pub const MAX_DIM_CELLS: usize = 64;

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

#[derive(Debug, Serialize)]
pub struct ResultRow {
    pub id: i64,
    pub ok: bool,
    pub changed_ratio: f64,
    pub region_ratio: f64,
    pub present: String,
    pub score: f64,
    pub reason: String,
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
    let Some(prev) = c.prev.as_deref() else {
        return rejected(c.id, "no_reference");
    };
    let n = c.cols * c.rows;
    let mut changed = vec![false; n];
    let mut changed_n = 0usize;
    for i in 0..n {
        if (i32::from(c.cur[i]) - i32::from(prev[i])).abs() >= 12 {
            changed[i] = true;
            changed_n += 1;
        }
    }
    if changed_n == 0 {
        return rejected(c.id, "no_change");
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
        return rejected(c.id, "no_change");
    }
    let total = n as f64;
    let changed_ratio = changed_n as f64 / total;
    let region_ratio = best.len() as f64 / total;
    if changed_ratio > 0.5 {
        return ResultRow {
            id: c.id,
            ok: false,
            changed_ratio,
            region_ratio,
            present: "uncertain".to_string(),
            score: 0.0,
            reason: "global_change".to_string(),
        };
    }
    // Contrast of the changed region against the rest of the frame, separately
    // for the current and the previous frame.
    let mut in_set = vec![false; n];
    for &j in &best {
        in_set[j] = true;
    }
    let (mut in_cur, mut in_prev, mut out_cur, mut out_prev) = (0f64, 0f64, 0f64, 0f64);
    let (mut n_in, mut n_out) = (0usize, 0usize);
    for i in 0..n {
        if in_set[i] {
            in_cur += f64::from(c.cur[i]);
            in_prev += f64::from(prev[i]);
            n_in += 1;
        } else {
            out_cur += f64::from(c.cur[i]);
            out_prev += f64::from(prev[i]);
            n_out += 1;
        }
    }
    let (mut dc, mut dp) = (0f64, 0f64);
    if n_in > 0 && n_out > 0 {
        // Compare the inside mean with the outside mean per frame.
        dc = (in_cur / n_in as f64 - out_cur / n_out as f64).abs();
        dp = (in_prev / n_in as f64 - out_prev / n_out as f64).abs();
    }
    let present = if dc > dp + 2.0 {
        "current"
    } else if dp > dc + 2.0 {
        "previous"
    } else {
        "uncertain"
    };
    let mut score = 100.0 * region_ratio + 40.0 * changed_ratio;
    match present {
        "current" => score += 10.0,
        "previous" => score -= 15.0,
        _ => {}
    }
    if score < 0.0 {
        score = 0.0;
    }
    ResultRow {
        id: c.id,
        ok: region_ratio >= 0.005,
        changed_ratio,
        region_ratio,
        present: present.to_string(),
        score,
        reason: if present == "current" {
            "localized_current".to_string()
        } else if present == "previous" {
            "localized_previous".to_string()
        } else {
            "uncertain".to_string()
        },
    }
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
        assert_eq!(r.present, "uncertain");
        assert_eq!(r.score, 0.0);
    }

    #[test]
    fn appearance_selects_current_and_departure_selects_previous() {
        // 32x24 grid, background 80, object block 220.
        let (cols, rows) = (32usize, 24usize);
        let bg = vec![80u8; cols * rows];
        let mut obj = bg.clone();
        for y in 10..16 {
            for x in 10..18 {
                obj[y * cols + x] = 220;
            }
        }
        let appear = cand(1, cols, rows, obj.clone(), bg.clone());
        let dep = cand(2, cols, rows, bg.clone(), obj.clone());
        let r1 = compute(&appear);
        let r2 = compute(&dep);
        assert_eq!(r1.present, "current", "r1={r1:?}");
        assert_eq!(r2.present, "previous", "r2={r2:?}");
        assert!(r1.score > r2.score);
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
    }

    #[test]
    fn identical_frames_have_no_evidence() {
        let cur = vec![100u8; 64];
        let r = compute(&cand(1, 8, 8, cur.clone(), cur));
        assert!(!r.ok);
        assert_eq!(r.reason, "no_change");
    }

    #[test]
    fn invalid_inputs_are_rejected() {
        assert!(!compute(&cand(0, 8, 8, vec![0; 64], vec![0; 64])).ok);
        assert!(!compute(&cand(1, 8, 8, vec![0; 63], vec![0; 64])).ok);
        assert!(!compute(&cand(1, 1, 1, vec![0], vec![0])).ok);
    }
}
