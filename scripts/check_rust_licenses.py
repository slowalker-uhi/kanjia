#!/usr/bin/env python3
"""Rust dependency license gate (Cargo metadata JSON, offline).

Usage: check_rust_licenses.py <cargo-metadata.json>

Every third-party package in the resolved dependency graph must declare a
license expression built only from the allow-list below, and must be listed in
crates/kanjia-media-core/THIRD-PARTY.md with its exact version. Workspace
packages are skipped (they are our own code).
"""
import json
import pathlib
import re
import sys

ALLOWED = {
    "MIT", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC", "Zlib",
    "Unicode-3.0", "Unlicense", "0BSD", "CC0-1.0", "BSL-1.0", "MPL-2.0",
}
NOTICE = pathlib.Path(__file__).resolve().parent.parent / "crates" / "kanjia-media-core" / "THIRD-PARTY.md"


def tokens(expr: str):
    return [t for t in re.split(r"[()\s]+", expr) if t and t not in ("OR", "AND", "WITH")]


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: check_rust_licenses.py <cargo-metadata.json>", file=sys.stderr)
        return 2
    data = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
    notice = NOTICE.read_text(encoding="utf-8") if NOTICE.exists() else ""
    problems = []
    count = 0
    for pkg in data.get("packages", []):
        if not pkg.get("source"):
            continue  # workspace member
        count += 1
        name, version = pkg["name"], pkg["version"]
        expr = (pkg.get("license") or "").strip()
        if not expr:
            problems.append(f"{name} {version}: missing license expression")
            continue
        bad = [t for t in tokens(expr) if t not in ALLOWED]
        if bad:
            problems.append(f"{name} {version}: disallowed license token(s) {bad} in {expr!r}")
        row = re.search(r"\|\s*%s\s*\|\s*%s\s*\|" % (re.escape(name), re.escape(version)), notice)
        if f"{name} {version}" not in notice and not row:
            problems.append(f"{name} {version}: not listed in {NOTICE.name}")
    if count == 0:
        problems.append("no third-party Rust packages found in metadata")
    if problems:
        for p in problems:
            print("LICENSE-FAIL:", p)
        return 1
    print(f"rust licenses ok: {count} third-party package(s)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
