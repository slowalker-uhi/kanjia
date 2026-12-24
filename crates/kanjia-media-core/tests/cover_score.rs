//! End-to-end contract tests for the `cover-score` helper (Round 64,
//! KJ-R64-006). The helper is the authority for the discrete decision; Go
//! validates the whole batch and falls back when anything does not match.

use std::io::Write;
use std::process::{Command, Stdio};

use serde_json::{json, Value};

fn run(args: &[&str], input: &[u8]) -> (i32, String, String) {
    let bin = env!("CARGO_BIN_EXE_kanjia-media-core");
    let mut child = Command::new(bin)
        .args(args)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .expect("spawn helper");
    {
        let mut stdin = child.stdin.take().expect("stdin");
        // The helper may exit early (e.g. input too large); a broken pipe here
        // is expected and the exit code carries the verdict.
        let _ = stdin.write_all(input);
    }
    let out = child.wait_with_output().expect("wait helper");
    (
        out.status.code().unwrap_or(-1),
        String::from_utf8_lossy(&out.stdout).into_owned(),
        String::from_utf8_lossy(&out.stderr).into_owned(),
    )
}

fn run_cover(batch: &Value) -> (i32, String, String) {
    run(&["cover-score"], batch.to_string().as_bytes())
}

/// 32x24 grid, background 80, object block 220 at x 10..18 / y 10..16.
fn object_pair() -> (Vec<u8>, Vec<u8>) {
    let (cols, rows) = (32usize, 24usize);
    let bg = vec![80u8; cols * rows];
    let mut obj = bg.clone();
    for y in 10..16 {
        for x in 10..18 {
            obj[y * cols + x] = 220;
        }
    }
    (obj, bg)
}

#[test]
fn version_reports_the_decision_protocol() {
    let (code, out, _) = run(&["version"], b"");
    assert_eq!(code, 0);
    assert!(
        out.contains("cover_score_protocol=3"),
        "version output: {out}"
    );
    assert!(out.contains("protocol=1"), "version output: {out}");
    assert!(
        out.contains("coverage_protocol=2") && out.contains("media_verify_protocol=1"),
        "other protocols must stay untouched: {out}"
    );
}

#[test]
fn valid_batch_returns_quantized_decisions_and_one_recommendation() {
    let (obj, bg) = object_pair();
    let batch = json!({
        "protocol": 1,
        "candidates": [
            {"id": 1, "cols": 32, "rows": 24, "cur": obj, "prev": bg},
            {"id": 2, "cols": 32, "rows": 24, "cur": bg, "prev": obj},
        ],
    });
    let (code, out, err) = run_cover(&batch);
    assert_eq!(code, 0, "stderr: {err}");
    let v: Value = serde_json::from_str(&out).expect("json output");
    assert_eq!(v["protocol"], 1);
    assert_eq!(v["cover_score_protocol"], 3);
    let rows = v["results"].as_array().expect("results");
    assert_eq!(rows.len(), 2);
    // 48 changed cells out of 768 -> 62 thousandths; score 875 + 1000.
    let appear = &rows[0];
    assert_eq!(appear["id"], 1);
    assert_eq!(appear["present"], "current");
    assert_eq!(appear["reason"], "localized_current");
    assert_eq!(appear["changed_thousandths"], 62);
    assert_eq!(appear["region_thousandths"], 62);
    assert_eq!(appear["score_hundredths"], 1875);
    assert_eq!(appear["quality"], "motion_nearby");
    assert_eq!(appear["eligible"], true);
    assert_eq!(appear["abstain"], "");
    assert_eq!(appear["ok"], true);
    let dep = &rows[1];
    assert_eq!(dep["present"], "previous");
    assert_eq!(dep["reason"], "localized_previous");
    assert_eq!(dep["score_hundredths"], 0);
    assert_eq!(dep["quality"], "unverified");
    assert_eq!(dep["eligible"], false);
    assert_eq!(dep["abstain"], "previous_frame");
    // Only the eligible row can be recommended.
    assert_eq!(v["recommended"], 1);
}

#[test]
fn absent_reference_is_no_reference_and_never_recommended() {
    let (obj, _) = object_pair();
    let batch = json!({
        "protocol": 1,
        "candidates": [{"id": 4, "cols": 32, "rows": 24, "cur": obj}],
    });
    let (code, out, err) = run_cover(&batch);
    assert_eq!(code, 0, "stderr: {err}");
    let v: Value = serde_json::from_str(&out).expect("json output");
    let row = &v["results"][0];
    assert_eq!(row["id"], 4);
    assert_eq!(row["reason"], "no_reference");
    assert_eq!(row["abstain"], "no_reference");
    assert_eq!(row["present"], "uncertain");
    assert_eq!(row["quality"], "unverified");
    assert_eq!(row["eligible"], false);
    assert_eq!(row["changed_thousandths"], 0);
    assert_eq!(row["region_thousandths"], 0);
    assert_eq!(row["score_hundredths"], 0);
    assert_eq!(v["recommended"], 0);
}

#[test]
fn nothing_eligible_recommends_zero() {
    let bg = vec![80u8; 32 * 24];
    let batch = json!({
        "protocol": 1,
        "candidates": [{"id": 1, "cols": 32, "rows": 24, "cur": bg, "prev": bg}],
    });
    let (code, out, err) = run_cover(&batch);
    assert_eq!(code, 0, "stderr: {err}");
    let v: Value = serde_json::from_str(&out).expect("json output");
    assert_eq!(v["results"][0]["reason"], "no_change");
    assert_eq!(v["results"][0]["abstain"], "no_change");
    assert_eq!(v["recommended"], 0);
}

#[test]
fn duplicate_candidate_ids_are_rejected() {
    let (obj, bg) = object_pair();
    let batch = json!({
        "protocol": 1,
        "candidates": [
            {"id": 1, "cols": 32, "rows": 24, "cur": obj, "prev": bg},
            {"id": 1, "cols": 32, "rows": 24, "cur": obj, "prev": bg},
        ],
    });
    let (code, out, err) = run_cover(&batch);
    assert_eq!(code, 2, "stdout: {out} stderr: {err}");
    assert!(err.contains("duplicate candidate id"), "stderr: {err}");
    assert!(out.is_empty(), "no partial batch may be emitted: {out}");
}

#[test]
fn wrong_envelope_protocol_is_rejected() {
    let bg = vec![80u8; 32 * 24];
    let batch = json!({
        "protocol": 2,
        "candidates": [{"id": 1, "cols": 32, "rows": 24, "cur": bg, "prev": bg}],
    });
    let (code, out, err) = run_cover(&batch);
    assert_eq!(code, 2, "stdout: {out} stderr: {err}");
    assert!(err.contains("protocol mismatch"), "stderr: {err}");
    assert!(out.is_empty());
}

#[test]
fn invalid_grid_and_length_are_rejected() {
    let batch = json!({
        "protocol": 1,
        "candidates": [{"id": 1, "cols": 8, "rows": 8, "cur": vec![0u8; 63], "prev": vec![0u8; 64]}],
    });
    let (code, out, err) = run_cover(&batch);
    assert_eq!(code, 2, "stdout: {out} stderr: {err}");
    assert!(err.contains("invalid_length"), "stderr: {err}");
    assert!(out.is_empty());
    let batch = json!({
        "protocol": 1,
        "candidates": [{"id": 1, "cols": 1, "rows": 1, "cur": vec![0u8; 1]}],
    });
    let (code, _, err) = run_cover(&batch);
    assert_eq!(code, 2, "stderr: {err}");
    assert!(err.contains("invalid_grid"), "stderr: {err}");
}

#[test]
fn unknown_fields_and_empty_batches_are_rejected() {
    let bg = vec![80u8; 32 * 24];
    let batch = json!({
        "protocol": 1,
        "candidates": [{"id": 1, "cols": 32, "rows": 24, "cur": bg, "prev": bg, "extra": 1}],
    });
    let (code, _, err) = run_cover(&batch);
    assert_eq!(code, 2, "stderr: {err}");
    let batch = json!({"protocol": 1, "candidates": []});
    let (code, _, err) = run_cover(&batch);
    assert_eq!(code, 2, "stderr: {err}");
    assert!(
        err.contains("candidate count out of range"),
        "stderr: {err}"
    );
}

#[test]
fn too_many_candidates_are_rejected() {
    let bg = vec![80u8; 32 * 24];
    let cands: Vec<Value> = (0..9)
        .map(|i| json!({"id": i + 1, "cols": 32, "rows": 24, "cur": bg, "prev": bg}))
        .collect();
    let batch = json!({"protocol": 1, "candidates": cands});
    let (code, _, err) = run_cover(&batch);
    assert_eq!(code, 2, "stderr: {err}");
    assert!(
        err.contains("candidate count out of range"),
        "stderr: {err}"
    );
}

#[test]
fn overlong_input_is_rejected() {
    let big = vec![b' '; (1 << 20) + 16];
    let (code, out, err) = run(&["cover-score"], &big);
    assert_eq!(code, 2, "stdout: {out} stderr: {err}");
    assert!(err.contains("input too large"), "stderr: {err}");
    assert!(out.is_empty());
}

#[test]
fn recommendation_breaks_ties_by_first_candidate() {
    let (obj, bg) = object_pair();
    let batch = json!({
        "protocol": 1,
        "candidates": [
            {"id": 1, "cols": 32, "rows": 24, "cur": obj, "prev": bg},
            {"id": 2, "cols": 32, "rows": 24, "cur": obj, "prev": bg},
        ],
    });
    let (code, out, err) = run_cover(&batch);
    assert_eq!(code, 0, "stderr: {err}");
    let v: Value = serde_json::from_str(&out).expect("json output");
    assert_eq!(v["recommended"], 1);
}
