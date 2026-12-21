use std::io::{self, Read};
use std::process::ExitCode;

use kanjia_media_core::{verify_jpeg, VerifyResult, MAX_JPEG_BYTES, PROTOCOL};

const MAX_OUTPUT_BYTES: usize = 4096;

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
                "kanjia-media-core {} protocol={}",
                env!("CARGO_PKG_VERSION"),
                PROTOCOL
            );
            ExitCode::SUCCESS
        }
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
