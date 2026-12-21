# Third-party notices — kanjia-media-core

This crate is an optional, low-frequency helper for Kanjia. It is built with
`cargo build --release --locked` from the committed `Cargo.lock`; the only
third-party dependency resolved by that lock file is listed here. The license
gate (`scripts/check_rust_licenses.py`) fails if a new third-party package is
added without updating this file.

| Package | Version | License | Source |
|---|---|---|---|
| jpeg-decoder | 0.3.2 | MIT OR Apache-2.0 | https://github.com/image-rs/jpeg-decoder |

`jpeg-decoder 0.3.2` is used with default features disabled (no rayon), so the
resolved graph contains no further transitive crates. Upstream license texts:
see the crate's `LICENSE-MIT` and `LICENSE-APACHE` files in the published
package (`cargo vendor` or crates.io).

## Build environment

- Rust toolchain: pinned in `rust-toolchain.toml` (1.100.1, components
  rustfmt and clippy).
- Build flags: `--locked` only; no patched, git or path dependencies.
- No FFmpeg, ONNX Runtime, database, network or camera bindings are linked.
