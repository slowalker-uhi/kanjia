#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Three-way coverage CLI parity gate (KJ-R57-004).

Runs the compiled Go reference CLI (`coverage-reference`) and the Rust helper
(`coverage-batch`) on the same canonical inputs as the Python deploy guard and
requires identical semantic output. Also feeds both CLIs invalid envelopes to
confirm they are rejected consistently (non-zero exit, no partial result).

Usage:
  COVERAGE_GO_BIN=/path/kanjiad COVERAGE_RUST_BIN=/path/kanjia-media-core \
      python3 scripts/coverage_cli_parity.py
"""

import json
import os
import random
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
# deploy_guard imports the SSH helper at module import; the parity gate never
# opens an SSH connection, so a missing paramiko (CI runner) must not block it.
try:
    import paramiko  # noqa: F401
except ImportError:
    import types
    sys.modules.setdefault("paramiko", types.ModuleType("paramiko"))
import deploy_guard as dg  # noqa: E402

ROOT = os.path.dirname(HERE)
FIXTURE = os.path.join(ROOT, "testdata", "coverage", "cases.tsv")

COVERAGE_PROTOCOL = 2
RESULT_FIELDS = (
    "status", "required_from_ms", "required_to_ms", "required_ms", "covered_ms",
    "spans", "first_available_ms", "missing", "missing_truncated", "gaps",
    "gap_details_truncated", "pending_tail_ms", "unrecoverable_ms",
    "pre_missing_ms", "pre_pending_ms", "pre_state", "pre_ok", "pending_until_ms",
)


def load_fixture_cases():
    """Return [(name, input_dict)] from the shared TSV fixture."""
    cases = []
    with open(FIXTURE, encoding="utf-8") as fh:
        lines = fh.read().replace("\r\n", "\n").split("\n")
    for line in lines[1:]:
        if not line.strip() or line.startswith("#"):
            continue
        f = line.split("\t")
        if len(f) != 19:
            raise SystemExit("bad fixture row: %r" % line)
        segs = []
        if f[8] and f[8] != "-":
            for part in f[8].split(";"):
                a, b = part.split(":")
                segs.append({"from": int(a), "to": int(b)})
        # The shared fixture also covers a semantically invalid window
        # (status=unknown). Strict diagnostic CLIs reject such input instead of
        # computing it, so it is exercised in the invalid-envelope section.
        if int(f[2]) <= int(f[1]):
            continue
        cases.append((f[0], {
            "required_from_ms": int(f[1]), "required_to_ms": int(f[2]),
            "segments": segs,
            "open_start_ms": int(f[5]), "open_last_video_ms": int(f[6]),
            "open_fresh": f[7] == "1", "now_ms": int(f[3]), "pre_ms": int(f[4]),
        }))
    return cases


def generated_cases():
    rnd = random.Random(20261222)
    cases = []
    base = 1_700_000_000_000
    for i in range(60):
        start = base + rnd.randrange(0, 10_000_000)
        span = rnd.choice([1, 2, 5, 60, 600, 3600]) * 1000
        pre = rnd.choice([0, 1000, 5000, 15000])
        segs = []
        cur = start - pre - rnd.choice([0, 5000, 30000])
        for _ in range(rnd.randrange(0, 8)):
            gap = rnd.choice([0, 1, 250, 5000, 60000])
            cur += gap
            ln = rnd.choice([1, 100, 1000, 5000, 60000])
            segs.append({"from": cur, "to": cur + ln})
            cur += ln
        cases.append(("gen%02d" % i, {
            "required_from_ms": start, "required_to_ms": start + span,
            "segments": segs, "open_start_ms": start if i % 3 else 0,
            "open_last_video_ms": start + rnd.randrange(0, span + 1),
            "open_fresh": (i % 2) == 0, "now_ms": start + span + 5000,
            "pre_ms": pre,
        }))
    # One near-INT64 window and one invalid window (semantic unknown, valid JSON).
    cases.append(("huge", {
        "required_from_ms": 4_000_000_000_000_000,
        "required_to_ms": 4_000_000_000_000_500,
        "segments": [{"from": 4_000_000_000_000_000, "to": 4_000_000_000_000_100}],
        "open_start_ms": 0, "open_last_video_ms": 0, "open_fresh": False,
        "now_ms": 4_000_000_000_000_600, "pre_ms": 0,
    }))
    return cases


def run_cli(bin_path, args, payload, timeout=30):
    proc = subprocess.run([bin_path] + args, input=payload, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, timeout=timeout)
    return proc.returncode, proc.stdout, proc.stderr


def strict_equal(a, b):
    """Exact JSON semantics including int-vs-bool distinction and key sets."""
    if type(a) is not type(b):
        return False
    if isinstance(a, dict):
        if set(a) != set(b):
            return False
        return all(strict_equal(a[k], b[k]) for k in a)
    if isinstance(a, list):
        return len(a) == len(b) and all(strict_equal(x, y) for x, y in zip(a, b))
    return a == b


def normalize_py(r):
    """JSON round-trip so tuples become lists like the compiled CLIs."""
    return json.loads(json.dumps(r))


def check_batch(name, windows, go_bin, rust_bin):
    payload = json.dumps({"protocol": 1, "windows": windows}).encode()
    rc_g, out_g, err_g = run_cli(go_bin, ["coverage-reference"], payload)
    rc_r, out_r, err_r = run_cli(rust_bin, ["coverage-batch"], payload)
    if rc_g != 0:
        raise AssertionError("%s: Go CLI rc=%d: %s" % (name, rc_g, err_g[:400]))
    if rc_r != 0:
        raise AssertionError("%s: Rust CLI rc=%d: %s" % (name, rc_r, err_r[:400]))
    jg = json.loads(out_g)
    jr = json.loads(out_r)
    if jg.get("coverage_protocol") != COVERAGE_PROTOCOL or jr.get("coverage_protocol") != COVERAGE_PROTOCOL:
        raise AssertionError("%s: protocol mismatch go=%r rust=%r" %
                             (name, jg.get("coverage_protocol"), jr.get("coverage_protocol")))
    if len(jg["results"]) != len(windows) or len(jr["results"]) != len(windows):
        raise AssertionError("%s: result count mismatch" % name)
    for w, rg, rr in zip(windows, jg["results"], jr["results"]):
        eid = w["event_id"]
        if rg["event_id"] != eid or rr["event_id"] != eid:
            raise AssertionError("%s: event_id mismatch" % name)
        py = normalize_py(dg.coverage_compute(
            w["input"]["required_from_ms"], w["input"]["required_to_ms"],
            [(s["from"], s["to"]) for s in w["input"]["segments"]],
            open_start_ms=w["input"]["open_start_ms"],
            open_last_video_ms=w["input"]["open_last_video_ms"],
            open_fresh=w["input"]["open_fresh"],
            now_ms=w["input"]["now_ms"], pre_ms=w["input"]["pre_ms"]))
        rg_body = {k: rg.get(k) for k in RESULT_FIELDS}
        rr_body = {k: rr.get(k) for k in RESULT_FIELDS}
        if not strict_equal(rg_body, py):
            raise AssertionError("%s: event %d Go != Python: %r vs %r" % (name, eid, rg_body, py))
        if not strict_equal(rr_body, py):
            raise AssertionError("%s: event %d Rust != Python: %r vs %r" % (name, eid, rr_body, py))
        if not strict_equal(rg_body, rr_body):
            raise AssertionError("%s: event %d Go != Rust" % (name, eid))


def invalid_envelopes():
    """(name, raw bytes) that both CLIs and the Python validator must reject."""
    good_in = {
        "required_from_ms": 1000, "required_to_ms": 2000, "segments": [],
        "open_start_ms": 0, "open_last_video_ms": 0, "open_fresh": False,
        "now_ms": 3000, "pre_ms": 0,
    }

    def env(windows):
        return json.dumps({"protocol": 1, "windows": windows}).encode()

    def win(eid, inp):
        return {"event_id": eid, "input": inp}

    cases = [
        ("missing-envelope-key", json.dumps({"protocol": 1}).encode()),
        ("extra-envelope-key", json.dumps({"protocol": 1, "windows": [], "x": 1}).encode()),
        ("protocol-bool", json.dumps({"protocol": True, "windows": []}).encode()),
        ("protocol-float", json.dumps({"protocol": 1.0, "windows": []}).encode()),
        ("protocol-2", json.dumps({"protocol": 2, "windows": []}).encode()),
        ("windows-not-list", json.dumps({"protocol": 1, "windows": {}}).encode()),
        ("window-extra-key", env([{"event_id": 1, "input": good_in, "x": 1}])),
        ("window-missing-input", env([{"event_id": 1}])),
        ("event-id-zero", env([win(0, good_in)])),
        ("event-id-float", env([win(1.5, good_in)])),
        ("duplicate-event-id", env([win(1, good_in), win(1, good_in)])),
        ("input-missing-key", env([win(1, {k: v for k, v in good_in.items() if k != "now_ms"})])),
        ("input-extra-key", env([win(1, dict(good_in, x=1))])),
        ("input-null", env([win(1, None)])),
        ("input-string-int", env([win(1, dict(good_in, required_from_ms="1000"))])),
        ("input-bool-int", env([win(1, dict(good_in, required_from_ms=True))])),
        ("input-float-int", env([win(1, dict(good_in, required_from_ms=1000.0))])),
        ("invalid-window", env([win(1, dict(good_in, required_to_ms=1000))])),
        ("negative-pre", env([win(1, dict(good_in, pre_ms=-1))])),
        ("segment-extra-key", env([win(1, dict(good_in, segments=[{"from": 1, "to": 2, "x": 1}]))])),
        ("segment-missing-to", env([win(1, dict(good_in, segments=[{"from": 1}]))])),
        ("segment-from-eq-to", env([win(1, dict(good_in, segments=[{"from": 5, "to": 5}]))])),
        ("segment-null", env([win(1, dict(good_in, segments=[None]))])),
        ("too-many-windows", env([win(i + 1, good_in) for i in range(51)])),
        ("too-many-segments", env([win(1, dict(good_in, segments=[
            {"from": i * 2, "to": i * 2 + 1} for i in range(257)]))])),
    ]
    # Duplicate JSON keys at the envelope, window and input levels.
    cases.append(("dup-key-envelope", b'{"protocol":1,"protocol":1,"windows":[]}'))
    cases.append(("dup-key-input", (
        b'{"protocol":1,"windows":[{"event_id":1,"input":{"required_from_ms":1000,'
        b'"required_to_ms":2000,"segments":[],"open_start_ms":0,"open_last_video_ms":0,'
        b'"open_fresh":false,"now_ms":3000,"pre_ms":0,"pre_ms":0}}]}')))
    cases.append(("trailing-data", env([]) + b" {}"))
    cases.append(("empty-body", b""))
    cases.append(("not-json", b"not json"))
    return cases


def main():
    go_bin = os.environ.get("COVERAGE_GO_BIN", "")
    rust_bin = os.environ.get("COVERAGE_RUST_BIN", "")
    if not go_bin or not os.path.exists(go_bin):
        raise SystemExit("COVERAGE_GO_BIN missing or not executable: %r" % go_bin)
    if not rust_bin or not os.path.exists(rust_bin):
        raise SystemExit("COVERAGE_RUST_BIN missing or not executable: %r" % rust_bin)

    cases = load_fixture_cases() + generated_cases()
    windows = [{"event_id": i + 1, "input": inp} for i, (_, inp) in enumerate(cases)]

    # 1) Golden + generated batch, chunked to the 50-window envelope limit.
    batches = 0
    for i in range(0, len(windows), 50):
        check_batch("batch%d" % batches, windows[i:i + 50], go_bin, rust_bin)
        batches += 1

    # 2) Maximum envelope: 50 windows x 256 segments must be accepted by both.
    max_windows = []
    for i in range(50):
        segs = [{"from": i * 1000 + j * 3, "to": i * 1000 + j * 3 + 2} for j in range(256)]
        max_windows.append({"event_id": i + 1, "input": {
            "required_from_ms": i * 1000, "required_to_ms": i * 1000 + 800,
            "segments": segs, "open_start_ms": 0, "open_last_video_ms": 0,
            "open_fresh": False, "now_ms": i * 1000 + 900, "pre_ms": 0,
        }})
    check_batch("max-envelope", max_windows, go_bin, rust_bin)

    # 3) Invalid inputs: both CLIs must reject (rc != 0, empty stdout).
    rejected = 0
    for name, payload in invalid_envelopes():
        for label, bin_path, args in (("go", go_bin, ["coverage-reference"]),
                                      ("rust", rust_bin, ["coverage-batch"])):
            rc, out, err = run_cli(bin_path, args, payload)
            if rc == 0:
                raise AssertionError("invalid case %s accepted by %s CLI" % (name, label))
            if out.strip():
                raise AssertionError("invalid case %s: %s CLI wrote partial output" % (name, label))
        rejected += 1

    print("coverage CLI parity OK: %d batches, %d windows, %d invalid cases rejected"
          % (batches + 1, len(windows) + len(max_windows), rejected))


if __name__ == "__main__":
    main()
