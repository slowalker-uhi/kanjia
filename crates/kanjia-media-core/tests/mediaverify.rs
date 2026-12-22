use kanjia_media_core::mediaverify::{compute, Request, Sample};

fn sample(id: i64, result: &str, mapping: &str, err: &str) -> Sample {
    Sample {
        id,
        role: "event_mid".into(),
        result: result.into(),
        mapping: mapping.into(),
        planned_from_ms: 1000,
        planned_to_ms: 1200,
        media_time_ms: if result == "decoded" { 1100 } else { 0 },
        error: err.into(),
    }
}

fn request(samples: Vec<Sample>) -> Request {
    Request {
        id: 7,
        required_from_ms: 0,
        required_to_ms: 10_000,
        samples,
    }
}

#[test]
fn all_decoded_estimated_is_passed() {
    let v = compute(&request(vec![
        sample(1, "decoded", "estimated", ""),
        sample(2, "decoded", "estimated", ""),
    ]));
    assert_eq!(v.state, "passed");
    assert_eq!(v.plan_count, 2);
    assert_eq!(v.decoded, 2);
    assert_eq!(v.reason_code, "");
}

#[test]
fn empty_samples_is_unavailable() {
    let v = compute(&request(vec![]));
    assert_eq!(v.state, "unavailable");
    assert_eq!(v.plan_count, 0);
    assert_eq!(v.reason_code, "no_eligible_segment");
}

#[test]
fn failed_sample_wins_even_with_decoded_ones() {
    let v = compute(&request(vec![
        sample(1, "decoded", "estimated", ""),
        sample(2, "failed", "", "time_mismatch"),
    ]));
    assert_eq!(v.state, "failed");
    assert_eq!(v.decoded, 1);
    assert_eq!(v.failed, 1);
    assert_eq!(v.reason_code, "time_mismatch");
}

#[test]
fn decoded_without_proven_mapping_is_unknown_partial() {
    let v = compute(&request(vec![
        sample(1, "decoded", "estimated", ""),
        sample(2, "decoded", "unverified", ""),
    ]));
    assert_eq!(v.state, "partial");
    assert_eq!(v.decoded, 1);
    assert_eq!(v.unknown, 1);
    assert_eq!(v.reason_code, "time_unverified");
}

#[test]
fn unknown_and_skipped_are_counted() {
    let v = compute(&request(vec![
        sample(1, "decoded", "estimated", ""),
        sample(2, "unknown", "", "timeout"),
        sample(3, "skipped", "", ""),
    ]));
    assert_eq!(v.state, "partial");
    assert_eq!(v.decoded, 1);
    assert_eq!(v.unknown, 1);
    assert_eq!(v.skipped, 1);
    assert_eq!(v.reason_code, "timeout");
}
