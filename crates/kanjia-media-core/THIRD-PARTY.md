# Third-party notices — kanjia-media-core

This crate is an optional, low-frequency helper for Kanjia. It is built with
`cargo build --release --locked` from the committed `Cargo.lock`. Every
third-party package resolved by that lock file is listed here. The license
gate (`scripts/check_rust_licenses.py`) fails if a new third-party package is
added without updating this file.

| Package | Version | License | Used for |
|---|---|---|---|
| jpeg-decoder | 0.3.2 | MIT OR Apache-2.0 | bounded full JPEG decode (verify-jpeg) |
| itoa | 1.0.19 | MIT OR Apache-2.0 | serde_json integer formatting |
| memchr | 2.8.4 | Unlicense OR MIT | serde_json parsing |
| proc-macro2 | 1.0.107 | MIT OR Apache-2.0 | serde_derive build dependency |
| quote | 1.0.47 | MIT OR Apache-2.0 | serde_derive build dependency |
| serde | 1.0.230 | MIT OR Apache-2.0 | coverage-batch JSON structs |
| serde_core | 1.0.230 | MIT OR Apache-2.0 | serde internals |
| serde_derive | 1.0.230 | MIT OR Apache-2.0 | derive macros for serde |
| serde_json | 1.0.157 | MIT OR Apache-2.0 | coverage-batch JSON in/out |
| syn | 3.0.10 | MIT OR Apache-2.0 | serde_derive build dependency |
| unicode-ident | 1.0.27 | (MIT OR Apache-2.0) AND Unicode-3.0 | proc-macro2/syn identifier handling |
| zmij | 1.0.23 | MIT | serde_json float formatting |

`jpeg-decoder 0.3.2` is used with default features disabled (no rayon). The
serde dependencies were added in Round 54 for the read-only `coverage-batch`
diagnostic interchange; no networking or asynchronous runtime crates are in
the graph. Upstream license texts accompany each published package
(`cargo vendor` or crates.io).

## Build environment

- Rust toolchain: pinned in `rust-toolchain.toml` (1.100.1, components
  rustfmt and clippy).
- Build flags: `--locked` only; no patched, git or path dependencies.
- No FFmpeg, ONNX Runtime, database, network or camera bindings are linked.
