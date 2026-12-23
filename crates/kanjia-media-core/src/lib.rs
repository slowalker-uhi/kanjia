//! Kanjia optional media core.
//!
//! The first capability is a bounded, full-decode verification of snapshot
//! JPEG bytes. It is called only from the low-frequency single-event snapshot
//! repair path (never per frame, per list card or per SSE push). The crate has
//! no filesystem, network, database or process access; it only decodes the
//! bytes it is handed and reports a normalized result.

use std::io::Cursor;

pub mod cover_score;
pub mod mediaverify;
pub mod timeline;

/// Version of the stdin/stdout JSON contract.
pub const PROTOCOL: u32 = 1;
/// Largest snapshot JPEG accepted.
pub const MAX_JPEG_BYTES: usize = 16 << 20;
/// Largest accepted width or height.
pub const MAX_DIM: u32 = 4096;
/// Largest accepted pixel count (width * height).
pub const MAX_PIXELS: u64 = 16_000_000;
/// Upper bound for the decoder's output buffer (RGBA worst case).
pub const MAX_DECODE_BYTES: usize = (MAX_PIXELS as usize) * 4;

/// Normalized verification result shared with the Go reference decoder.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct VerifyResult {
    pub ok: bool,
    pub reason: &'static str,
    pub width: u32,
    pub height: u32,
}

impl VerifyResult {
    pub fn invalid(reason: &'static str) -> Self {
        Self {
            ok: false,
            reason,
            width: 0,
            height: 0,
        }
    }

    pub fn valid(width: u32, height: u32) -> Self {
        Self {
            ok: true,
            reason: "",
            width,
            height,
        }
    }
}

/// Fully decodes `data` and checks the byte, dimension and pixel limits.
///
/// The same limits and normalized reason codes are implemented by the Go
/// fallback (`internal/thumbverify`). `read_info` reads the frame header
/// without allocating the pixel buffer; the limits are enforced before the
/// full decode so a small file cannot declare a huge image.
pub fn verify_jpeg(data: &[u8]) -> VerifyResult {
    if data.is_empty() {
        return VerifyResult::invalid("empty_input");
    }
    if data.len() > MAX_JPEG_BYTES {
        return VerifyResult::invalid("too_large");
    }
    let mut decoder = jpeg_decoder::Decoder::new(Cursor::new(data));
    decoder.set_max_decoding_buffer_size(MAX_DECODE_BYTES);
    if decoder.read_info().is_err() {
        return VerifyResult::invalid("jpeg_decode_failed");
    }
    let info = match decoder.info() {
        Some(info) => info,
        None => return VerifyResult::invalid("jpeg_decode_failed"),
    };
    let width = u32::from(info.width);
    let height = u32::from(info.height);
    if width == 0 || height == 0 || width > MAX_DIM || height > MAX_DIM {
        return VerifyResult::invalid("invalid_dimensions");
    }
    if u64::from(width) * u64::from(height) > MAX_PIXELS {
        return VerifyResult::invalid("too_large");
    }
    let bytes_per_pixel = match info.pixel_format {
        jpeg_decoder::PixelFormat::L8 => 1usize,
        jpeg_decoder::PixelFormat::L16 => 2usize,
        jpeg_decoder::PixelFormat::RGB24 => 3usize,
        jpeg_decoder::PixelFormat::CMYK32 => 4usize,
    };
    let pixels = match decoder.decode() {
        Ok(pixels) => pixels,
        Err(_) => return VerifyResult::invalid("jpeg_decode_failed"),
    };
    let expected = match (width as usize)
        .checked_mul(height as usize)
        .and_then(|n| n.checked_mul(bytes_per_pixel))
    {
        Some(n) => n,
        None => return VerifyResult::invalid("too_large"),
    };
    if pixels.is_empty() || pixels.len() != expected {
        return VerifyResult::invalid("jpeg_decode_failed");
    }
    VerifyResult::valid(width, height)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn empty_and_oversized_inputs_are_rejected_before_decoding() {
        assert_eq!(verify_jpeg(&[]).reason, "empty_input");
        let huge = vec![0u8; MAX_JPEG_BYTES + 1];
        assert_eq!(verify_jpeg(&huge).reason, "too_large");
    }

    #[test]
    fn garbage_is_rejected() {
        let res = verify_jpeg(b"not a jpeg at all");
        assert!(!res.ok);
        assert_eq!(res.reason, "jpeg_decode_failed");
    }
}
