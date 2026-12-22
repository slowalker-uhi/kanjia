//! Pure classification of redacted original-recording sample evidence
//! (KJ-R57-001).
//!
//! The Go verifier owns files, FFmpeg/FFprobe invocations, time mapping and
//! the user-visible verdict. This module classifies the same bounded sample
//! evidence so the Go authority and the Rust shadow can be compared on real
//! production data. It performs no I/O, no file access and no time-source
//! inference: it only aggregates the per-sample facts it is handed.

use serde::{Deserialize, Serialize};

/// Version of the media-verify JSON contract (independent from the JPEG
/// `PROTOCOL` and the coverage `coverage_protocol`).
pub const MEDIA_VERIFY_PROTOCOL: u32 = 1;
/// Upper bounds shared with the Go caller.
pub const MAX_MEDIA_REQUESTS: usize = 8;
pub const MAX_MEDIA_SAMPLES: usize = 16;

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Sample {
    pub id: i64,
    #[serde(default)]
    pub role: String,
    pub result: String,
    #[serde(default)]
    pub mapping: String,
    #[serde(default)]
    pub planned_from_ms: i64,
    #[serde(default)]
    pub planned_to_ms: i64,
    #[serde(default)]
    pub media_time_ms: i64,
    #[serde(default)]
    pub error: String,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Request {
    pub id: i64,
    pub required_from_ms: i64,
    pub required_to_ms: i64,
    #[serde(default)]
    pub samples: Vec<Sample>,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct Verdict {
    pub id: i64,
    pub state: String,
    pub plan_count: usize,
    pub decoded: usize,
    pub failed: usize,
    pub unknown: usize,
    pub skipped: usize,
    pub reason_code: String,
}

/// Classifies one request's sample evidence with the same rules as the Go
/// authority (`internal/mediaverify`):
/// - any failed sample → failed (first failed error becomes the reason);
/// - no planned samples → unavailable / no_eligible_segment;
/// - every sample decoded with an estimated (proven) media mapping → passed;
/// - otherwise partial, carrying the first error or time_unverified.
pub fn compute(req: &Request) -> Verdict {
    let mut decoded = 0usize;
    let mut failed = 0usize;
    let mut unknown = 0usize;
    let mut skipped = 0usize;
    let mut first_failed_error = String::new();
    let mut first_error = String::new();
    for s in &req.samples {
        match s.result.as_str() {
            "decoded" => {
                if s.mapping == "estimated" {
                    decoded += 1;
                } else {
                    unknown += 1;
                }
            }
            "failed" => {
                failed += 1;
                if first_failed_error.is_empty() && !s.error.is_empty() {
                    first_failed_error = s.error.clone();
                }
            }
            "unknown" => unknown += 1,
            "skipped" => skipped += 1,
            _ => unknown += 1,
        }
        if first_error.is_empty() && !s.error.is_empty() {
            first_error = s.error.clone();
        }
    }
    let plan_count = req.samples.len();
    if failed > 0 {
        return Verdict {
            id: req.id,
            state: "failed".into(),
            plan_count,
            decoded,
            failed,
            unknown,
            skipped,
            reason_code: first_failed_error,
        };
    }
    if plan_count == 0 {
        return Verdict {
            id: req.id,
            state: "unavailable".into(),
            plan_count,
            decoded,
            failed,
            unknown,
            skipped,
            reason_code: "no_eligible_segment".into(),
        };
    }
    if decoded == plan_count {
        return Verdict {
            id: req.id,
            state: "passed".into(),
            plan_count,
            decoded,
            failed,
            unknown,
            skipped,
            reason_code: String::new(),
        };
    }
    let reason = if first_error.is_empty() {
        "time_unverified".to_string()
    } else {
        first_error
    };
    Verdict {
        id: req.id,
        state: "partial".into(),
        plan_count,
        decoded,
        failed,
        unknown,
        skipped,
        reason_code: reason,
    }
}
