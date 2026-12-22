use std::io::{self, Read};
use std::process::ExitCode;

use kanjia_media_core::timeline::{compute, Input, Result as TimelineResult};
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
    #[serde(default)]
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
                "kanjia-media-core {} protocol={} coverage_protocol={}",
                env!("CARGO_PKG_VERSION"),
                PROTOCOL,
                COVERAGE_PROTOCOL
            );
            ExitCode::SUCCESS
        }
        "coverage-batch" => coverage_batch(),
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
            eprintln!("usage: kanjia-media-core verify-jpeg|version");
            ExitCode::from(2)
        }
    }
}
