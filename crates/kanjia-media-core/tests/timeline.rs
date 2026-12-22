//! Shared golden-fixture parity and property tests for the coverage interval
//! contract (KJ-R54-002). The same `testdata/coverage/cases.tsv` is consumed by
//! the Go implementation and the Python deploy guard.

use kanjia_media_core::timeline::{
    compute, normalize, Input, Interval, MAX_GAP_DETAILS, MAX_MISSING,
};
use std::fs;
use std::path::PathBuf;

fn cases_path() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("..")
        .join("..")
        .join("testdata")
        .join("coverage")
        .join("cases.tsv")
}

fn parse_intervals(s: &str) -> Vec<Interval> {
    if s.is_empty() || s == "-" {
        return Vec::new();
    }
    s.split(';')
        .map(|part| {
            let (a, b) = part.split_once(':').expect("interval a:b");
            Interval {
                from: a.parse().expect("from"),
                to: b.parse().expect("to"),
            }
        })
        .collect()
}

fn fmt_intervals(v: &[[i64; 2]]) -> String {
    if v.is_empty() {
        return "-".to_string();
    }
    v.iter()
        .map(|s| format!("{}:{}", s[0], s[1]))
        .collect::<Vec<_>>()
        .join(";")
}

#[test]
fn shared_golden_fixtures() {
    let raw = fs::read_to_string(cases_path()).expect("read cases.tsv");
    let mut checked = 0;
    for line in raw.lines() {
        if line.starts_with('#') || line.trim().is_empty() {
            continue;
        }
        let f: Vec<&str> = line.split('\t').collect();
        assert_eq!(f.len(), 19, "bad fixture row: {line}");
        let num = |i: usize| -> i64 { f[i].parse().expect("number") };
        let input = Input {
            required_from_ms: num(1),
            required_to_ms: num(2),
            now_ms: num(3),
            pre_ms: num(4),
            open_start_ms: num(5),
            open_last_video_ms: num(6),
            open_fresh: f[7] == "1",
            segments: parse_intervals(f[8]),
        };
        let got = compute(&input);
        let name = f[0];
        assert_eq!(got.status, f[9], "{name}: status");
        assert_eq!(got.covered_ms.to_string(), f[10], "{name}: covered");
        assert_eq!(fmt_intervals(&got.spans), f[11], "{name}: spans");
        let missing = if got.missing.is_empty() {
            "-".to_string()
        } else {
            got.missing
                .iter()
                .map(|m| format!("{}:{}", m[0], m[1]))
                .collect::<Vec<_>>()
                .join(";")
        };
        assert_eq!(missing, f[12], "{name}: missing");
        assert_eq!(got.pending_tail_ms.to_string(), f[13], "{name}: pending");
        assert_eq!(
            got.unrecoverable_ms.to_string(),
            f[14],
            "{name}: unrecoverable"
        );
        assert_eq!(got.pre_missing_ms.to_string(), f[15], "{name}: preMissing");
        assert_eq!(got.pre_pending_ms.to_string(), f[17], "{name}: prePending");
        assert_eq!(got.pre_state, f[18], "{name}: preState");
        assert_eq!(if got.pre_ok { "1" } else { "0" }, f[16], "{name}: preOK");
        checked += 1;
    }
    assert_eq!(checked, 17, "expected 17 golden cases");
}

fn lcg(state: &mut u64) -> u64 {
    *state = state
        .wrapping_mul(6364136223846793005)
        .wrapping_add(1442695040888963407);
    *state >> 16
}

#[test]
fn property_permutation_invariance_and_partition() {
    let mut seed = 0x9E3779B97F4A7C15u64;
    for _ in 0..200 {
        let from = 1000 + (lcg(&mut seed) % 5000) as i64;
        let to = from + 100 + (lcg(&mut seed) % 20000) as i64;
        let mut segs = Vec::new();
        let n = (lcg(&mut seed) % 8) as usize;
        for _ in 0..n {
            let a = from - 2000 + (lcg(&mut seed) % 24000) as i64;
            let len = 1 + (lcg(&mut seed) % 4000) as i64;
            segs.push(Interval {
                from: a,
                to: a + len,
            });
        }
        let input = Input {
            required_from_ms: from,
            required_to_ms: to,
            now_ms: to + 5000,
            pre_ms: 1500,
            open_start_ms: 0,
            open_last_video_ms: 0,
            open_fresh: false,
            segments: segs.clone(),
        };
        let base = compute(&input);
        // Permutation invariance.
        let mut rev = segs.clone();
        rev.reverse();
        let mut perm = Input {
            segments: rev,
            ..input.clone()
        };
        let got = compute(&perm);
        assert_eq!(got, base, "permutation changed result");
        // Duplicated segments never double count and covered + missing = required.
        let mut dup = segs.clone();
        dup.extend_from_slice(&segs);
        perm = Input {
            segments: dup,
            ..input.clone()
        };
        assert_eq!(
            compute(&perm).covered_ms,
            base.covered_ms,
            "duplicates double counted"
        );
        assert_eq!(
            base.covered_ms + base.unrecoverable_ms + base.pending_tail_ms,
            base.required_ms,
            "covered + missing != required"
        );
        // Spans sorted, non-overlapping and inside the required window.
        for w in base.spans.windows(2) {
            assert!(w[0][1] < w[1][0], "spans overlap or unsorted");
        }
        for s in &base.spans {
            assert!(s[0] >= from && s[1] <= to && s[0] < s[1]);
        }
        // Missing never overlaps spans; gaps sorted.
        for g in base.gaps.windows(2) {
            assert!(g[0].to < g[1].from, "gaps overlap or unsorted");
        }
    }
}

#[test]
fn property_duplicates_and_boundaries() {
    // Overlapping, touching and duplicate intervals produce the same merge.
    let segs = vec![
        Interval { from: 0, to: 3000 },
        Interval {
            from: 2000,
            to: 7000,
        },
        Interval {
            from: 7000,
            to: 12000,
        },
        Interval { from: 0, to: 3000 },
    ];
    let merged = normalize(&segs, 0, 10000);
    assert_eq!(merged, vec![Interval { from: 0, to: 10000 }]);
    // Invalid window is unknown, not a crash or fake full.
    let bad = compute(&Input {
        required_from_ms: 100,
        required_to_ms: 100,
        now_ms: 200,
        pre_ms: 0,
        segments: vec![Interval { from: 0, to: 200 }],
        open_start_ms: 0,
        open_last_video_ms: 0,
        open_fresh: false,
    });
    assert_eq!(bad.status, "unknown");
    assert_eq!(bad.required_ms, 0);
    assert!(!bad.pre_ok);
    // Saturating arithmetic near i64::MAX must not panic.
    let big = i64::MAX - 5000;
    let near = compute(&Input {
        required_from_ms: big,
        required_to_ms: i64::MAX,
        now_ms: i64::MAX,
        pre_ms: 1000,
        segments: vec![Interval {
            from: big,
            to: big + 2000,
        }],
        open_start_ms: 0,
        open_last_video_ms: 0,
        open_fresh: false,
    });
    assert_eq!(near.status, "partial");
    assert_eq!(near.covered_ms, 2000);
}

#[test]
fn truncation_flags_stay_bounded() {
    // Force more gaps than the detail caps.
    let mut segs = Vec::new();
    let mut t = 0i64;
    for _ in 0..30 {
        segs.push(Interval {
            from: t,
            to: t + 10,
        });
        t += 20;
    }
    let input = Input {
        required_from_ms: 0,
        required_to_ms: t + 10,
        now_ms: t + 1000,
        pre_ms: 100,
        open_start_ms: 0,
        open_last_video_ms: 0,
        open_fresh: false,
        segments: segs,
    };
    let got = compute(&input);
    assert_eq!(got.missing.len(), MAX_MISSING);
    assert!(got.missing_truncated);
    assert_eq!(got.gaps.len(), MAX_GAP_DETAILS);
    assert!(got.gap_details_truncated);
}

#[test]
fn many_gaps_aggregate_totals_use_all_gaps() {
    let mut segs = Vec::new();
    for i in 0..30i64 {
        let from = i * 20;
        segs.push(Interval {
            from,
            to: from + 10,
        });
    }
    let input = Input {
        required_from_ms: 0,
        required_to_ms: 700,
        now_ms: 1000,
        pre_ms: 700,
        open_start_ms: 0,
        open_last_video_ms: 0,
        open_fresh: false,
        segments: segs,
    };
    let got = compute(&input);
    assert_eq!(got.required_ms, 700);
    assert_eq!(got.covered_ms, 300);
    assert_eq!(got.unrecoverable_ms, 400);
    assert_eq!(got.pre_missing_ms, 400);
    assert_eq!(got.pending_tail_ms, 0);
    assert!(!got.pre_ok);
    assert_eq!(got.status, "partial");
    assert!(got.missing_truncated && got.gap_details_truncated);
    assert_eq!(got.missing.len(), MAX_MISSING);
    assert_eq!(got.gaps.len(), MAX_GAP_DETAILS);
    assert_eq!(
        got.covered_ms + got.unrecoverable_ms + got.pending_tail_ms,
        got.required_ms
    );
}

#[test]
fn pending_tail_beyond_gap_details_is_still_counted() {
    let mut segs = Vec::new();
    let mut t = 0i64;
    for _ in 0..17 {
        segs.push(Interval {
            from: t,
            to: t + 10,
        });
        t += 20;
    }
    let input = Input {
        required_from_ms: 0,
        required_to_ms: 830,
        now_ms: 1000,
        pre_ms: 0,
        open_start_ms: 330,
        open_last_video_ms: 400,
        open_fresh: true,
        segments: segs,
    };
    let got = compute(&input);
    assert_eq!(got.pending_tail_ms, 500);
    assert_eq!(got.unrecoverable_ms, 160);
    assert_eq!(got.covered_ms, 170);
    assert_eq!(got.status, "partial");
    assert!(got.gap_details_truncated);
    assert_eq!(
        got.covered_ms + got.unrecoverable_ms + got.pending_tail_ms,
        got.required_ms
    );
}
