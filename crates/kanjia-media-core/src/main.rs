use std::io::{self, Read};
use std::process::ExitCode;

use kanjia_media_core::cover_score::{
    self, Candidate as CoverCandidate, ResultRow as CoverRow, COVER_SCORE_PROTOCOL,
};
use kanjia_media_core::mediaverify::{self, Request as MediaVerifyRequest, MEDIA_VERIFY_PROTOCOL};
use kanjia_media_core::timeline::{compute, validate_input, Input, Result as TimelineResult};
use kanjia_media_core::{verify_jpeg, VerifyResult, MAX_JPEG_BYTES, PROTOCOL};
use serde::{Deserialize, Serialize};

const MAX_OUTPUT_BYTES: usize = 4096;
/// Coverage batch limits shared with the Go caller: at most 50 windows, at
/// most 256 segments per window and a bounded stdin/stdout envelope.
const MAX_COVERAGE_WINDOWS: usize = 50;
const MAX_COVERAGE_SEGMENTS: usize = 256;
const MAX_COVERAGE_INPUT_BYTES: usize = 1 << 20;
const MAX_COVERAGE_OUTPUT_BYTES: usize = 256 << 10;
// v2 adds pre_pending_ms / pre_state and changes pending-tail/pre semantics
// (KJ-R56-002/003); v1 callers are rejected by protocol mismatch.
const COVERAGE_ENVELOPE_PROTOCOL: u32 = 1;
const COVERAGE_PROTOCOL: u32 = 2;

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct CoverageWindow {
    event_id: i64,
    input: Input,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct CoverageBatch {
    protocol: u32,
    windows: Vec<CoverageWindow>,
}

#[derive(Debug, Serialize)]
struct CoverageRow {
    event_id: i64,
    #[serde(flatten)]
    result: TimelineResult,
}

#[derive(Debug, Serialize)]
struct CoverageBatchOut {
    protocol: u32,
    #[serde(rename = "coverage_protocol")]
    coverage_protocol: u32,
    results: Vec<CoverageRow>,
}

fn coverage_batch() -> ExitCode {
    let mut data = Vec::new();
    let stdin = io::stdin();
    let mut handle = stdin.lock().take((MAX_COVERAGE_INPUT_BYTES + 1) as u64);
    if handle.read_to_end(&mut data).is_err() || data.len() > MAX_COVERAGE_INPUT_BYTES {
        eprintln!("coverage-batch: input too large or unreadable");
        return ExitCode::from(2);
    }
    let batch: CoverageBatch = match serde_json::from_slice(&data) {
        Ok(b) => b,
        Err(e) => {
            eprintln!("coverage-batch: invalid json: {e}");
            return ExitCode::from(2);
        }
    };
    if batch.protocol != COVERAGE_ENVELOPE_PROTOCOL {
        eprintln!("coverage-batch: protocol mismatch");
        return ExitCode::from(2);
    }
    if batch.windows.len() > MAX_COVERAGE_WINDOWS {
        eprintln!("coverage-batch: too many windows");
        return ExitCode::from(2);
    }
    let mut results = Vec::with_capacity(batch.windows.len());
    let mut seen: std::collections::HashSet<i64> = std::collections::HashSet::new();
    for w in &batch.windows {
        if w.event_id <= 0 {
            eprintln!("coverage-batch: invalid event_id {}", w.event_id);
            return ExitCode::from(2);
        }
        if !seen.insert(w.event_id) {
            eprintln!("coverage-batch: duplicate event_id {}", w.event_id);
            return ExitCode::from(2);
        }
        if w.input.segments.len() > MAX_COVERAGE_SEGMENTS {
            eprintln!("coverage-batch: too many segments in window {}", w.event_id);
            return ExitCode::from(2);
        }
        if let Err(reason) = validate_input(&w.input) {
            eprintln!("coverage-batch: window {}: {}", w.event_id, reason);
            return ExitCode::from(2);
        }
        results.push(CoverageRow {
            event_id: w.event_id,
            result: compute(&w.input),
        });
    }
    let out = CoverageBatchOut {
        protocol: COVERAGE_ENVELOPE_PROTOCOL,
        coverage_protocol: COVERAGE_PROTOCOL,
        results,
    };
    let bytes = match serde_json::to_vec(&out) {
        Ok(b) => b,
        Err(e) => {
            eprintln!("coverage-batch: encode failed: {e}");
            return ExitCode::from(2);
        }
    };
    if bytes.len() > MAX_COVERAGE_OUTPUT_BYTES {
        eprintln!("coverage-batch: output too large");
        return ExitCode::from(2);
    }
    match io::Write::write_all(&mut io::stdout().lock(), &bytes) {
        Ok(()) => ExitCode::SUCCESS,
        Err(_) => ExitCode::from(2),
    }
}

const MAX_MEDIA_REQUESTS: usize = 8;
const MAX_MEDIA_SAMPLES: usize = 16;
const MAX_MEDIA_INPUT_BYTES: usize = 64 << 10;
const MAX_MEDIA_OUTPUT_BYTES: usize = 64 << 10;
const MEDIA_VERIFY_ENVELOPE_PROTOCOL: u32 = 1;

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct MediaVerifyBatch {
    protocol: u32,
    requests: Vec<MediaVerifyRequest>,
}

#[derive(Debug, Serialize)]
struct MediaVerifyOut {
    protocol: u32,
    media_verify_protocol: u32,
    results: Vec<mediaverify::Verdict>,
}

fn media_verify() -> ExitCode {
    let mut data = Vec::new();
    let stdin = io::stdin();
    let mut handle = stdin.lock().take((MAX_MEDIA_INPUT_BYTES + 1) as u64);
    if handle.read_to_end(&mut data).is_err() || data.len() > MAX_MEDIA_INPUT_BYTES {
        eprintln!("media-verify: input too large or unreadable");
        return ExitCode::from(2);
    }
    let batch: MediaVerifyBatch = match serde_json::from_slice(&data) {
        Ok(b) => b,
        Err(e) => {
            eprintln!("media-verify: invalid json: {e}");
            return ExitCode::from(2);
        }
    };
    if batch.protocol != MEDIA_VERIFY_ENVELOPE_PROTOCOL {
        eprintln!("media-verify: protocol mismatch");
        return ExitCode::from(2);
    }
    if batch.requests.is_empty() || batch.requests.len() > MAX_MEDIA_REQUESTS {
        eprintln!("media-verify: request count out of range");
        return ExitCode::from(2);
    }
    let mut seen: std::collections::HashSet<i64> = std::collections::HashSet::new();
    let mut results = Vec::with_capacity(batch.requests.len());
    for req in &batch.requests {
        if req.id <= 0 {
            eprintln!("media-verify: invalid request id {}", req.id);
            return ExitCode::from(2);
        }
        if !seen.insert(req.id) {
            eprintln!("media-verify: duplicate request id {}", req.id);
            return ExitCode::from(2);
        }
        if req.required_to_ms <= req.required_from_ms {
            eprintln!("media-verify: invalid required window {}", req.id);
            return ExitCode::from(2);
        }
        if req.samples.len() > MAX_MEDIA_SAMPLES {
            eprintln!("media-verify: too many samples in request {}", req.id);
            return ExitCode::from(2);
        }
        let mut sample_ids: std::collections::HashSet<i64> = std::collections::HashSet::new();
        for s in &req.samples {
            if s.id <= 0 || !sample_ids.insert(s.id) {
                eprintln!(
                    "media-verify: invalid or duplicate sample id in request {}",
                    req.id
                );
                return ExitCode::from(2);
            }
            if s.planned_to_ms < s.planned_from_ms {
                eprintln!("media-verify: invalid sample window in request {}", req.id);
                return ExitCode::from(2);
            }
        }
        results.push(mediaverify::compute(req));
    }
    let out = MediaVerifyOut {
        protocol: MEDIA_VERIFY_ENVELOPE_PROTOCOL,
        media_verify_protocol: MEDIA_VERIFY_PROTOCOL,
        results,
    };
    let bytes = match serde_json::to_vec(&out) {
        Ok(b) => b,
        Err(e) => {
            eprintln!("media-verify: encode failed: {e}");
            return ExitCode::from(2);
        }
    };
    if bytes.len() > MAX_MEDIA_OUTPUT_BYTES {
        eprintln!("media-verify: output too large");
        return ExitCode::from(2);
    }
    match io::Write::write_all(&mut io::stdout().lock(), &bytes) {
        Ok(()) => ExitCode::SUCCESS,
        Err(_) => ExitCode::from(2),
    }
}

const MAX_COVER_CANDIDATES: usize = 8;
const MAX_COVER_INPUT_BYTES: usize = 1 << 20;
const MAX_COVER_OUTPUT_BYTES: usize = 64 << 10;
/// Envelope protocol stays 1; `cover_score_protocol=3` (Round 64, KJ-R64-006)
/// carries the quantized discrete decision fields.
const COVER_ENVELOPE_PROTOCOL: u32 = 1;

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct CoverBatch {
    protocol: u32,
    candidates: Vec<CoverCandidate>,
}

#[derive(Debug, Serialize)]
struct CoverBatchOut {
    protocol: u32,
    cover_score_protocol: u32,
    results: Vec<CoverRow>,
    recommended: i64,
}

fn cover_score_batch() -> ExitCode {
    let mut data = Vec::new();
    let stdin = io::stdin();
    let mut handle = stdin.lock().take((MAX_COVER_INPUT_BYTES + 1) as u64);
    if handle.read_to_end(&mut data).is_err() || data.len() > MAX_COVER_INPUT_BYTES {
        eprintln!("cover-score: input too large or unreadable");
        return ExitCode::from(2);
    }
    let batch: CoverBatch = match serde_json::from_slice(&data) {
        Ok(b) => b,
        Err(e) => {
            eprintln!("cover-score: invalid json: {e}");
            return ExitCode::from(2);
        }
    };
    if batch.protocol != COVER_ENVELOPE_PROTOCOL {
        eprintln!("cover-score: protocol mismatch");
        return ExitCode::from(2);
    }
    if batch.candidates.is_empty() || batch.candidates.len() > MAX_COVER_CANDIDATES {
        eprintln!("cover-score: candidate count out of range");
        return ExitCode::from(2);
    }
    let mut seen: std::collections::HashSet<i64> = std::collections::HashSet::new();
    let mut results = Vec::with_capacity(batch.candidates.len());
    // The single recommendation rule (shared with Go's `coverBestCandidate`):
    // the eligible row with the highest quantized score, first one wins a tie.
    let mut recommended = 0i64;
    let mut best_score = 0u32;
    for c in &batch.candidates {
        if let Err(reason) = cover_score::validate(c) {
            eprintln!("cover-score: candidate {}: {}", c.id, reason);
            return ExitCode::from(2);
        }
        if !seen.insert(c.id) {
            eprintln!("cover-score: duplicate candidate id {}", c.id);
            return ExitCode::from(2);
        }
        let row = cover_score::compute(c);
        if row.eligible && row.score_hundredths > best_score {
            best_score = row.score_hundredths;
            recommended = row.id;
        }
        results.push(row);
    }
    let out = CoverBatchOut {
        protocol: COVER_ENVELOPE_PROTOCOL,
        cover_score_protocol: COVER_SCORE_PROTOCOL,
        results,
        recommended,
    };
    let bytes = match serde_json::to_vec(&out) {
        Ok(b) => b,
        Err(e) => {
            eprintln!("cover-score: encode failed: {e}");
            return ExitCode::from(2);
        }
    };
    if bytes.len() > MAX_COVER_OUTPUT_BYTES {
        eprintln!("cover-score: output too large");
        return ExitCode::from(2);
    }
    match io::Write::write_all(&mut io::stdout().lock(), &bytes) {
        Ok(()) => ExitCode::SUCCESS,
        Err(_) => ExitCode::from(2),
    }
}

fn json_line(res: &VerifyResult) -> String {
    format!(
        "{{\"protocol\":{},\"ok\":{},\"reason\":\"{}\",\"width\":{},\"height\":{}}}",
        PROTOCOL, res.ok, res.reason, res.width, res.height
    )
}

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().collect();
    let cmd = args.get(1).map(String::as_str).unwrap_or("verify-jpeg");
    match cmd {
        "version" | "--version" | "-V" => {
            println!(
                "kanjia-media-core {} protocol={} coverage_protocol={} media_verify_protocol={} cover_score_protocol={}",
                env!("CARGO_PKG_VERSION"),
                PROTOCOL,
                COVERAGE_PROTOCOL,
                MEDIA_VERIFY_PROTOCOL,
                COVER_SCORE_PROTOCOL
            );
            ExitCode::SUCCESS
        }
        "coverage-batch" => coverage_batch(),
        "media-verify" => media_verify(),
        "cover-score" => cover_score_batch(),
        "verify-jpeg" => {
            let stdin = io::stdin();
            let mut data = Vec::new();
            let mut handle = stdin.lock().take((MAX_JPEG_BYTES + 1) as u64);
            if handle.read_to_end(&mut data).is_err() {
                // I/O failure is an infrastructure error; the caller falls back.
                return ExitCode::from(2);
            }
            let res = if data.len() > MAX_JPEG_BYTES {
                VerifyResult::invalid("too_large")
            } else {
                verify_jpeg(&data)
            };
            let line = json_line(&res);
            if line.len() > MAX_OUTPUT_BYTES {
                return ExitCode::from(2);
            }
            println!("{line}");
            ExitCode::SUCCESS
        }
        _ => {
            eprintln!("usage: kanjia-media-core verify-jpeg|coverage-batch|media-verify|cover-score|version");
            ExitCode::from(2)
        }
    }
}
