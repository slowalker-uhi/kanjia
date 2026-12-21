use std::path::{Path, PathBuf};

use kanjia_media_core::verify_jpeg;

fn fixture(name: &str) -> Vec<u8> {
    let path: PathBuf = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../testdata/thumbverify")
        .join(name);
    std::fs::read(&path).unwrap_or_else(|e| panic!("read {}: {e}", path.display()))
}

#[test]
fn valid_jpeg_is_fully_decoded() {
    let res = verify_jpeg(&fixture("valid_640x360.jpg"));
    assert!(res.ok, "reason={}", res.reason);
    assert_eq!((res.width, res.height), (640, 360));
}

#[test]
fn reasonable_large_jpeg_is_accepted() {
    let res = verify_jpeg(&fixture("valid_large_1600x1200.jpg"));
    assert!(res.ok, "reason={}", res.reason);
    assert_eq!((res.width, res.height), (1600, 1200));
}

#[test]
fn three_byte_header_is_rejected() {
    let res = verify_jpeg(&fixture("header_only.jpg"));
    assert!(!res.ok);
    assert_eq!(res.reason, "jpeg_decode_failed");
}

#[test]
fn truncated_jpeg_is_rejected() {
    let res = verify_jpeg(&fixture("truncated.jpg"));
    assert!(!res.ok);
    assert_eq!(res.reason, "jpeg_decode_failed");
}

#[test]
fn garbage_is_rejected() {
    let res = verify_jpeg(&fixture("garbage.bin"));
    assert!(!res.ok);
    assert_eq!(res.reason, "jpeg_decode_failed");
}

#[test]
fn abnormal_dimensions_are_rejected_before_decode() {
    let res = verify_jpeg(&fixture("oversize_dims_5000x64.jpg"));
    assert!(!res.ok);
    assert_eq!(res.reason, "invalid_dimensions");
}

#[test]
fn pixel_bomb_is_rejected_before_decode() {
    let res = verify_jpeg(&fixture("pixel_bomb_4096x4096.jpg"));
    assert!(!res.ok);
    assert_eq!(res.reason, "too_large");
}
