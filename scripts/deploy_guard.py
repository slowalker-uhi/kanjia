#!/usr/bin/env python3
"""Pre- and post-deploy checks for a production Kanjia host.

Why this exists: the first v0.36.0 image started against an empty database
because `KANJIA_DATA_DIR` in the image overrode `data_dir` in config.yaml. The
container was "healthy" the whole time. `docker ps` cannot tell the difference
between "recording the yard" and "recording nothing into a fresh database", so
the check has to look at the data, not the container.

Usage (credentials come from KANJIA_HOST / KANJIA_USER / KANJIA_SSH_PASS):

    python3 scripts/deploy_guard.py pre  --config /vol5/1000/kanjia/config.yaml
    python3 scripts/deploy_guard.py post --expect-version v0.36.3 --baseline /tmp/baseline.json

`post` is recording-mode aware. A lens in continuous mode must have a fresh
closed segment; a lens in motion / ai_targets mode is *supposed* to be idle when
nothing happens, so "no segment for 15 minutes" is not a failure by itself.
Runtime state (effective mode, AI health, recorder state, open alerts) is read
through the authenticated API when `KANJIA_API_BASE` and `KANJIA_API_TOKEN` are
set (the token is uploaded over SFTP into a 0600 curl config, never passed in
argv). Without it those checks print UNKNOWN instead of a fake PASS or a false
FAIL.

`pre` writes a baseline JSON that `post` compares against. Every check prints
PASS / FAIL / WARN with the value it saw; the exit code is 1 if anything FAILed,
so a deploy script can stop instead of discovering the problem a day later.

Nothing here writes to the recording files or the database. The only write is
the optional verified auto backup set taken by `pre` through the shared
production_housekeeping lifecycle (one atomic set under backups/auto).
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import json
import re
import secrets
import shlex
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _ssh import connect, exec_sudo  # noqa: E402

CONTAINER = "kanjia"
# A pre-deploy snapshot older than this is not a snapshot of the deployment
# being attempted: a destructive/migration deploy needs a fresh, verified,
# restorable point (Round 65). Override per run with
# --pre-backup-max-age-min or KANJIA_PRE_DEPLOY_BACKUP_MAX_AGE_MS.
PRE_DEPLOY_BACKUP_MAX_AGE_MS = 30 * 60 * 1000
PRE_DEPLOY_BACKUP_MAX_AGE_ENV = "KANJIA_PRE_DEPLOY_BACKUP_MAX_AGE_MS"

# Read-only database probe. It is shipped to the host base64-encoded so quoting
# never has to survive two shells.
DB_PROBE = r'''
import json, os, sqlite3, sys, time
db = sys.argv[1]
out = {"exists": os.path.exists(db), "integrity": "", "error": ""}
if not out["exists"]:
    print(json.dumps(out)); raise SystemExit
try:
    c = sqlite3.connect("file:%s?mode=ro" % db, uri=True, timeout=10)
    tables = {r[0] for r in c.execute("SELECT name FROM sqlite_master WHERE type='table'")}
    out["tables"] = sorted(tables)
    out["integrity"] = c.execute("PRAGMA quick_check").fetchone()[0]
    for t, key in (("cameras","cameras"),("lenses","lenses"),("segments","segments"),
                   ("events","events"),("persons","persons"),("faces","faces"),
                   ("face_labels","labels")):
        if t in tables:
            out[key] = c.execute("SELECT COUNT(*) FROM %s" % t).fetchone()[0]
    if "storage_identity" in tables:
        row = c.execute("SELECT root, source, fstype FROM storage_identity LIMIT 1").fetchone()
        out["storage_identity"] = {"root": row[0], "source": row[1], "fstype": row[2]} if row else None
    if "segments" in tables:
        out["last_segment_end_ms"] = c.execute("SELECT MAX(end_ms) FROM segments").fetchone()[0] or 0
        # Per lens, not just the site maximum: one lens can stop while the newest
        # row on the box still belongs to a healthy neighbour.
        out["lens_last_end_ms"] = {
            r[0]: r[1] for r in c.execute(
                "SELECT lens_id, MAX(end_ms) FROM segments GROUP BY lens_id")}
    if "lenses" in tables:
        out["should_record"] = [
            {"lens": r[0], "camera": r[1], "record": r[2], "enabled": r[3], "detect": r[4],
             "record_mode": r[5] or "", "settings": r[6] or ""}
            for r in c.execute(
                "SELECT id, camera_id, record, enabled, detect, record_mode, settings_json FROM lenses")]
    if "events" in tables:
        cols = {r[1] for r in c.execute("PRAGMA table_info(events)")}
        if "policy_mode" in cols:
            out["last_target_confirm_ms"] = {
                r[0]: r[1] for r in c.execute(
                    "SELECT lens_id, MAX(COALESCE(NULLIF(last_confirm_ms, 0), end_ms)) FROM events "
                    "WHERE policy_mode <> '' AND type IN ('person','vehicle','pet') GROUP BY lens_id")}
        if {"first_seen_ms","last_confirm_ms","policy_pre_ms","policy_post_ms","policy_mode"} <= cols:
            since = int(time.time() * 1000) - 6 * 60 * 60 * 1000
            # Per-lens limit: a global LIMIT 50 lets one busy lens push every
            # other lens's target windows out of the sample (KJ-R54-002).
            out["recent_targets"] = [
                {"id": r[8], "lens": r[0], "first_seen": r[1], "last_confirm": r[2],
                 "pre": r[3], "post": r[4], "mode": r[5], "start_ms": r[6], "end_ms": r[7]}
                for r in c.execute(
                    "SELECT lens_id, first_seen_ms, last_confirm_ms, policy_pre_ms, policy_post_ms, "
                    "policy_mode, start_ms, end_ms, id FROM ("
                    " SELECT id, lens_id, first_seen_ms, last_confirm_ms, policy_pre_ms, policy_post_ms,"
                    " policy_mode, start_ms, end_ms,"
                    " ROW_NUMBER() OVER (PARTITION BY lens_id ORDER BY last_confirm_ms DESC, id DESC) AS rn"
                    " FROM events WHERE policy_mode = 'ai_targets'"
                    " AND type IN ('person','vehicle','pet') AND last_confirm_ms > ?"
                    ") WHERE rn <= 50 ORDER BY last_confirm_ms DESC", (since,))]
            out["recent_target_segments"] = [
                {"lens": r[0], "start_ms": r[1], "end_ms": r[2],
                 "closed": r[3], "error": r[4] or ""}
                for r in c.execute(
                    "SELECT lens_id, start_ms, end_ms, closed, error FROM segments WHERE end_ms > ?",
                    (since - 60 * 1000,))]
            # Historical closed target windows inside the current retention
            # (KJ-R55-005): read-only parity input that does not depend on the
            # container start or on new natural events. Up to 3 ended windows
            # per lens with their overlapping segment rows.
            hist = []
            lens_rows = [r[0] for r in c.execute(
                "SELECT DISTINCT lens_id FROM events WHERE policy_mode = 'ai_targets'"
                " AND last_confirm_ms > 0 AND type IN ('person','vehicle','pet')")]
            for lid in lens_rows:
                rows = c.execute(
                    "SELECT id, first_seen_ms, last_confirm_ms, policy_pre_ms, policy_post_ms,"
                    " start_ms, end_ms FROM events WHERE lens_id = ? AND policy_mode = 'ai_targets'"
                    " AND last_confirm_ms > 0 AND type IN ('person','vehicle','pet')"
                    " ORDER BY last_confirm_ms DESC, id DESC LIMIT 3", (lid,)).fetchall()
                for r in rows:
                    a = (r[1] or 0) - (r[3] or 0)
                    b = (r[2] or 0) + (r[4] or 0)
                    if b <= a:
                        continue
                    segs = c.execute(
                        "SELECT start_ms, end_ms, closed, error FROM segments"
                        " WHERE lens_id = ? AND end_ms > ? AND start_ms < ?"
                        " ORDER BY start_ms LIMIT 257", (lid, a, b)).fetchall()
                    hist.append({
                        "id": r[0], "lens": lid, "first_seen": r[1], "last_confirm": r[2],
                        "pre": r[3], "post": r[4], "start_ms": r[5], "end_ms": r[6],
                        "over_budget": len(segs) > 256,
                        "truncated": len(segs) > 256,
                        "segments": [{"start_ms": s[0], "end_ms": s[1],
                                      "closed": s[2], "error": s[3] or ""} for s in segs],
                    })
            out["historical_windows"] = hist
            # Candidate events for KJ-R57-003 canonical-input parity. The
            # online API decides eligibility (readable files, roots, closed),
            # so the probe only picks ended AI_TARGET windows fairly per lens.
            out["target_candidates"] = [
                {"id": r[0], "lens": r[1], "first_seen": r[2], "last_confirm": r[3],
                 "pre": r[4], "post": r[5], "start_ms": r[6], "end_ms": r[7]}
                for r in c.execute(
                    "SELECT id, lens_id, first_seen_ms, last_confirm_ms, policy_pre_ms,"
                    " policy_post_ms, start_ms, end_ms FROM ("
                    " SELECT id, lens_id, first_seen_ms, last_confirm_ms, policy_pre_ms,"
                    " policy_post_ms, start_ms, end_ms,"
                    " ROW_NUMBER() OVER (PARTITION BY lens_id ORDER BY last_confirm_ms DESC, id DESC) AS rn"
                    " FROM events WHERE policy_mode = 'ai_targets' AND last_confirm_ms > 0"
                    " AND type IN ('person','vehicle','pet')"
                    ") WHERE rn <= 5 ORDER BY last_confirm_ms DESC, id DESC")]
except Exception as exc:  # a probe must never mask the real state
    out["error"] = "%s: %s" % (type(exc).__name__, exc)
print(json.dumps(out))
'''


class Guard:
    def __init__(self, host: str, user: str, password: str, config: str):
        self.host = host
        self.user = user
        self.password = password
        self.config = config
        self.ssh = connect(host, user, password)
        self.failures: list[str] = []
        self.api_base = os.environ.get("KANJIA_API_BASE", "").strip().rstrip("/")
        self.api_token = os.environ.get("KANJIA_API_TOKEN", "").strip()
        self.api_cfg = "/tmp/kj_guard_curl.cfg"
        self.api_ready = False

    def sh(self, cmd: str, timeout: int = 120) -> tuple[int, str]:
        # _ssh.exec_sudo gives us streams, not an exit status; ask for it
        # explicitly so a failed check cannot look like an empty result.
        out, err = exec_sudo(self.ssh, self.password, cmd + '; echo "RC=$?"', timeout=timeout)
        text = (out or b"").decode("utf-8", "replace") + (err or b"").decode("utf-8", "replace")
        rc = None
        lines = text.strip().splitlines()
        for i, line in enumerate(lines):
            if line.startswith("RC="):
                try:
                    rc = int(line[3:].strip() or "0")
                except ValueError:
                    rc = 1
                del lines[i]
                break
        if rc is None:
            # No RC marker means the command did not finish normally. Treating
            # that as success is how a dead check looks green (KJ-R39-003).
            rc = 1
        return rc, "\n".join(lines).strip()

    def docker(self, cmd: str) -> tuple[int, str]:
        return self.sh("docker " + cmd)

    def api_install(self) -> None:
        """Upload the bearer token as a 0600 curl config on the host.

        The token is never part of a command line: curl reads the config file,
        and the file is removed by api_cleanup() when the run ends.
        """
        if not (self.api_base and self.api_token):
            return
        try:
            sftp = self.ssh.open_sftp()
            try:
                with sftp.open(self.api_cfg, "w") as fh:
                    fh.write('header = "Authorization: Bearer %s"\n' % self.api_token)
                sftp.chmod(self.api_cfg, 0o600)
            finally:
                sftp.close()
            self.api_ready = True
        except Exception as exc:  # noqa: BLE001 - report, do not fake a result
            print("WARN runtime API token upload failed: %s: %s" % (type(exc).__name__, exc))

    def api_cleanup(self) -> None:
        if self.api_ready:
            self.sh("rm -f %s" % self.api_cfg)
            self.api_ready = False

    def api_get(self, path: str) -> tuple[dict | None, str]:
        if not self.api_ready:
            return None, "runtime API not configured (KANJIA_API_BASE / KANJIA_API_TOKEN)"
        code, out = self.sh(
            "curl -fsS --max-time 15 --config %s %s%s"
            % (self.api_cfg, self.api_base, path), timeout=30)
        if code != 0 or not out.strip():
            return None, "curl failed (rc=%d)" % code
        try:
            data = json.loads(out)
        except Exception as exc:  # noqa: BLE001
            return None, "bad JSON: %s" % exc
        if not isinstance(data, dict):
            return None, "unexpected API payload"
        return data, ""

    def json_probe(self, db: str) -> dict:
        blob = base64.b64encode(DB_PROBE.encode()).decode()
        code, out = self.sh(
            "echo %s | base64 -d > /tmp/kj_guard_db.py && python3 /tmp/kj_guard_db.py %s"
            % (blob, db), timeout=120)
        line = out.splitlines()[-1] if out else ""
        try:
            return json.loads(line)
        except Exception:
            return {"error": "probe failed: code=%d out=%s" % (code, out[-200:])}

    def check(self, name: str, ok: bool, value: str, warn: bool = False,
              tag: str | None = None) -> None:
        # tag lets a check report a specific verdict (NO_SAMPLE, UNKNOWN,
        # BUDGET_EXCEEDED, ...) instead of collapsing to PASS/WARN/FAIL.
        if tag is None:
            tag = "PASS" if ok else ("WARN" if warn else "FAIL")
        print("%-4s %-38s %s" % (tag, name, value))
        if not ok and tag == "FAIL":
            self.failures.append(name)


def config_data_dir(guard: Guard) -> str:
    code, out = guard.sh("grep -E '^data_dir:' %s | head -1" % guard.config)
    if code != 0 or ":" not in out:
        return ""
    return out.split(":", 1)[1].strip()


def _housekeeping_script() -> str:
    return os.path.join(os.path.dirname(os.path.abspath(__file__)), "production_housekeeping.py")


def pre_deploy_backup_max_age_ms(cli_minutes=None) -> int:
    """Freshness window: --pre-backup-max-age-min > env ms > 30 min default."""
    if cli_minutes is not None:
        if cli_minutes <= 0:
            raise ValueError("--pre-backup-max-age-min must be positive")
        return int(cli_minutes) * 60 * 1000
    raw = os.environ.get(PRE_DEPLOY_BACKUP_MAX_AGE_ENV, "").strip()
    if raw:
        try:
            value = int(raw)
        except ValueError:
            raise ValueError("%s must be an integer number of milliseconds" % PRE_DEPLOY_BACKUP_MAX_AGE_ENV)
        if value <= 0:
            raise ValueError("%s must be positive" % PRE_DEPLOY_BACKUP_MAX_AGE_ENV)
        return value
    return PRE_DEPLOY_BACKUP_MAX_AGE_MS


def _run_housekeeping_cli(guard: Guard, data_dir: str, subcommand: str,
                          timeout: int = 300) -> dict:
    """Upload production_housekeeping.py and run one subcommand on the host.

    The helper is uploaded to a 0700 temp dir (0600 file) and executed as root
    with KANJIA_HK_ROOT=data_dir. That shares the unit lock, image identity,
    WAL-safe SQLite backup, fsync/atomic rename and verification with the
    housekeeping CLI; deploy_guard never writes a second legacy .db file.
    """
    tmpdir = "/tmp/kj_hk_" + secrets.token_hex(12)
    remote = tmpdir + "/production_housekeeping.py"
    try:
        with open(_housekeeping_script(), "rb") as fh:
            raw = fh.read()
    except OSError as exc:
        return {"ok": False, "error": "cannot read housekeeping helper: %s" % exc}
    try:
        sftp = guard.ssh.open_sftp()
        try:
            sftp.mkdir(tmpdir)
            sftp.chmod(tmpdir, 0o700)
            with sftp.open(remote, "wb") as fh:
                fh.write(raw)
            sftp.chmod(remote, 0o600)
        finally:
            sftp.close()
    except Exception as exc:  # noqa: BLE001 - report, do not fake a result
        try:
            guard.sh("rm -rf " + shlex.quote(tmpdir), timeout=10)
        except Exception:  # noqa: BLE001
            pass
        return {"ok": False, "error": "housekeeping helper upload failed: %s" % type(exc).__name__}
    try:
        cmd = ("KANJIA_HK_ROOT=%s timeout %d python3 %s %s"
               % (shlex.quote(data_dir), int(timeout), shlex.quote(remote), subcommand))
        rc, out = guard.sh(cmd, timeout=int(timeout) + 30)
    except Exception as exc:  # noqa: BLE001
        return {"ok": False, "error": "housekeeping %s failed to start: %s"
                % (subcommand.split()[0], type(exc).__name__)}
    finally:
        try:
            guard.sh("rm -rf " + shlex.quote(tmpdir), timeout=10)
        except Exception:  # noqa: BLE001
            pass
    data = None
    try:
        data = json.loads(out) if out else None
    except ValueError:
        data = None
    if not isinstance(data, dict):
        return {"ok": False, "rc": rc,
                "error": "housekeeping %s returned non-JSON (rc=%d): %s"
                % (subcommand.split()[0], rc, (out or "")[-160:])}
    if rc != 0 or not data.get("ok"):
        err = data.get("error") or data.get("reason") or (subcommand.split()[0] + " failed")
        return {"ok": False, "rc": rc, "code": data.get("code"),
                "error": str(err)[:300], "data": data}
    return data


def run_housekeeping_backup(guard: Guard, data_dir: str, timeout: int = 300,
                            max_age_ms=None) -> dict:
    """Take (or reuse) one verified auto backup set via production_housekeeping."""
    sub = "backup"
    if max_age_ms is not None:
        sub += " --max-age-ms %d" % int(max_age_ms)
    return _run_housekeeping_cli(guard, data_dir, sub, timeout)


def run_housekeeping_check(guard: Guard, data_dir: str, timeout: int = 300,
                           max_age_ms=None) -> dict:
    """Read-only check: is there a fresh, restorable backup for the running image?"""
    sub = "backup-check"
    if max_age_ms is not None:
        sub += " --max-age-ms %d" % int(max_age_ms)
    return _run_housekeeping_cli(guard, data_dir, sub, timeout)


def pre_backup_check(guard: Guard, data_dir: str, timeout: int = 300,
                     max_age_ms=None) -> dict:
    """pre gate: require a fresh, verified, restorable snapshot (take one if needed)."""
    if max_age_ms is None:
        max_age_ms = PRE_DEPLOY_BACKUP_MAX_AGE_MS
    result = run_housekeeping_backup(guard, data_dir, timeout, max_age_ms=max_age_ms)
    fresh = False
    not_restorable = False
    code = result.get("code") or ""
    if result.get("ok"):
        not_restorable = result.get("restore_ready") is False
        fresh = result.get("fresh") is not False and not not_restorable
        age = result.get("age_ms")
        if isinstance(age, int) and age > max_age_ms:
            fresh = False
            code = code or "PRE_BACKUP_STALE"
        code = code or ("BACKUP_FRESH" if result.get("skipped") else "BACKUP_CREATED")
    if result.get("ok") and fresh:
        if result.get("skipped"):
            value = "%s: skipped: verified set %s within %d ms (age %s ms)" % (
                code, result.get("set", ""), max_age_ms, result.get("age_ms"))
        else:
            value = "%s: set %s (%s, %s B)" % (
                code, result.get("backup_id", ""),
                str(result.get("db_sha256", ""))[:16], result.get("db_bytes", 0))
    elif result.get("ok") and not fresh:
        result = dict(result)
        result["ok"] = False
        if not_restorable:
            result["code"] = "PRE_BACKUP_NOT_RESTORABLE"
            result["error"] = "backup set is not restorable (missing image or unverified)"
        else:
            result["code"] = code or "PRE_BACKUP_STALE"
            result["error"] = "backup set is older than the pre-deploy window (%d ms)" % max_age_ms
        value = "%s: %s" % (result["code"], result["error"])
    else:
        code = code or "PRE_BACKUP_FAILED"
        value = "%s: %s" % (code, str(result.get("error") or "backup failed")[:200])
        result = dict(result)
        result["code"] = code
    guard.check("backup", bool(result.get("ok")) and fresh, value)
    return result


def pre_backup_freshness_check(guard: Guard, data_dir: str, timeout: int = 300,
                               max_age_ms=None) -> dict:
    """Read-only pre gate: fail when only a stale/unverified backup exists."""
    if max_age_ms is None:
        max_age_ms = PRE_DEPLOY_BACKUP_MAX_AGE_MS
    result = run_housekeeping_check(guard, data_dir, timeout, max_age_ms=max_age_ms)
    ok = bool(result.get("ok")) and result.get("fresh") is True
    code = result.get("code") or ("OK" if ok else "PRE_BACKUP_UNVERIFIED")
    reason = result.get("error") or result.get("reason") or ""
    value = "%s: set=%s age_ms=%s window_ms=%s %s" % (
        code, result.get("set"), result.get("age_ms"), max_age_ms, reason)
    guard.check("backup freshness", ok, value[:300])
    return result


def check_stray_instances(guard: Guard, managed: str) -> None:
    """Report Kanjia containers nobody is managing.

    A hand-started container outlives the reason it was started: one diagnostic
    run that forgot `--entrypoint` kept a second daemon alive for three days on
    its own network namespace. Names are not a reliable signal - that container
    was called `distracted_nobel` and used the kanjia image - so the test is the
    image name or a kanjiad command line, minus the compose-managed container.
    """
    code, out = guard.docker("ps -a --format '{{.Names}}|{{.Image}}|{{.Status}}|{{.Command}}'")
    if code != 0:
        guard.check("stray kanjia containers", True, "docker ps unavailable", warn=True)
        return
    running, stopped = [], []
    for line in out.splitlines():
        parts = line.split("|")
        if len(parts) < 4:
            continue
        name, image, status, command = parts[0], parts[1], parts[2], parts[3]
        if name == managed:
            continue
        if "kanjia" not in image.lower() and "kanjiad" not in command.lower():
            continue
        entry = "%s(%s)" % (name, image)
        if status.startswith("Up"):
            running.append(entry)
        else:
            stopped.append(entry)
    guard.check("stray kanjia containers", not running,
                "running=%s" % ",".join(running) if running else "none running")
    if stopped:
        guard.check("stopped kanjia containers", True, ",".join(stopped), warn=True)


def config_record_mode(guard: Guard) -> str:
    """The global storage.record_mode from config.yaml (default continuous)."""
    code, out = guard.sh(
        "grep -E '^[[:space:]]+record_mode:' %s | head -1 | cut -d: -f2- | tr -d '\" ' "
        % guard.config)
    mode = out.strip()
    return mode if mode in ("continuous", "motion", "ai_targets") else "continuous"


def lens_policy_pre(lens: dict, global_pre_sec: float) -> float:
    """Configured pre-roll seconds for a lens (per-lens policy or global)."""
    try:
        settings = json.loads(lens.get("settings") or "{}")
    except Exception:
        settings = {}
    pol = settings.get("record_policy") if isinstance(settings, dict) else None
    if isinstance(pol, dict):
        try:
            return float(pol.get("pre_sec", global_pre_sec))
        except (TypeError, ValueError):
            pass
    return float(global_pre_sec)


def window_gaps(intervals: list[tuple[float, float]], a: float, b: float) -> list[tuple[float, float]]:
    """Uncovered sub-intervals of [a,b] given segment intervals (sorted union)."""
    merged: list[list[float]] = []
    for x, y in sorted(intervals):
        x, y = max(a, x), min(b, y)
        if y <= x:
            continue
        if merged and x <= merged[-1][1]:
            merged[-1][1] = max(merged[-1][1], y)
        else:
            merged.append([x, y])
    gaps: list[tuple[float, float]] = []
    cur = a
    for x, y in merged:
        if x > cur:
            gaps.append((cur, x))
        cur = max(cur, y)
    if cur < b:
        gaps.append((cur, b))
    return gaps


# Shared coverage interval contract (KJ-R54-002). The same rules and golden
# fixtures (`testdata/coverage/cases.tsv`) are implemented by the Go
# `internal/covcontract` package and the Rust `timeline` module.
COVERAGE_MAX_MISSING = 8
COVERAGE_MAX_GAP_DETAILS = 16
COVERAGE_OPEN_TAIL_SLACK_MS = 1500


def coverage_normalize(segments, required_from, required_to):
    """Clamp to [required_from, required_to) and merge overlapping/touching intervals."""
    if required_to <= required_from:
        return []
    out = []
    for a, b in segments:
        a, b = max(required_from, a), min(required_to, b)
        if b > a:
            out.append((a, b))
    out.sort()
    merged = []
    for a, b in out:
        if merged and a <= merged[-1][1]:
            if b > merged[-1][1]:
                merged[-1][1] = b
        else:
            merged.append([a, b])
    return [(a, b) for a, b in merged]


def coverage_compute(required_from_ms, required_to_ms, segments,
                     open_start_ms=0, open_last_video_ms=0, open_fresh=False,
                     now_ms=0, pre_ms=0):
    """Evaluate one required window against real segment intervals.

    Status: full | partial | pending | none | unknown. A pending tail never
    hides an unrecoverable prefix/middle gap: any unrecoverable gap makes the
    result partial/none even while the writer is still closing the tail.
    """
    res = {
        "status": "unknown",
        "required_from_ms": required_from_ms, "required_to_ms": required_to_ms,
        "required_ms": 0, "covered_ms": 0, "spans": [], "first_available_ms": 0,
        "missing": [], "missing_truncated": False, "gaps": [],
        "gap_details_truncated": False, "pending_tail_ms": 0,
        "unrecoverable_ms": 0, "pre_missing_ms": 0, "pre_pending_ms": 0,
        "pre_state": "unknown", "pre_ok": False,
        "pending_until_ms": 0,
    }
    if required_to_ms <= required_from_ms:
        return res
    res["required_ms"] = required_to_ms - required_from_ms
    spans = coverage_normalize(segments, required_from_ms, required_to_ms)
    res["spans"] = spans
    res["covered_ms"] = sum(b - a for a, b in spans)
    if res["covered_ms"] > res["required_ms"]:
        res["covered_ms"] = res["required_ms"]
    if spans:
        res["first_available_ms"] = spans[0][0]

    pre_end = min(required_from_ms + pre_ms, required_to_ms)

    def add_missing(a, b):
        if b <= a:
            return
        # Totals accumulate over every gap; the bounded arrays below only cap
        # the detail output (KJ-R55-003).
        pending = (bool(open_fresh) and open_last_video_ms > 0
                   and b == required_to_ms and a >= open_start_ms
                   and a <= open_last_video_ms + COVERAGE_OPEN_TAIL_SLACK_MS)
        if pending:
            res["pending_tail_ms"] += b - a
            if pre_end > required_from_ms:
                pa, pb = max(a, required_from_ms), min(b, pre_end)
                if pb > pa:
                    res["pre_pending_ms"] += pb - pa
            gap = {"from": a, "to": b, "kind": "pending", "reason": "writing_tail"}
        else:
            res["unrecoverable_ms"] += b - a
            if pre_end > required_from_ms:
                pa, pb = max(a, required_from_ms), min(b, pre_end)
                if pb > pa:
                    res["pre_missing_ms"] += pb - pa
            if a == required_from_ms:
                reason = "pre_roll_missing"
            elif b == required_to_ms:
                reason = "post_roll_missing"
            else:
                reason = "recording_gap"
            gap = {"from": a, "to": b, "kind": "unrecoverable", "reason": reason}
        if len(res["missing"]) < COVERAGE_MAX_MISSING:
            res["missing"].append((a, b))
        else:
            res["missing_truncated"] = True
        if len(res["gaps"]) < COVERAGE_MAX_GAP_DETAILS:
            res["gaps"].append(gap)
        else:
            res["gap_details_truncated"] = True

    cur = required_from_ms
    for a, b in spans:
        if a > cur:
            add_missing(cur, a)
        if b > cur:
            cur = b
    if cur < required_to_ms:
        add_missing(cur, required_to_ms)

    if res["covered_ms"] >= res["required_ms"]:
        res["status"] = "full"
    elif res["unrecoverable_ms"] > 0:
        res["status"] = "none" if res["covered_ms"] <= 0 else "partial"
    else:
        res["status"] = "pending"
        if required_to_ms > now_ms:
            res["pending_until_ms"] = required_to_ms
    # "Pre-roll satisfied" is stronger than "no unrecoverable gap": a
    # writing tail overlapping the pre-roll window is pending, not satisfied
    # (KJ-R56-002).
    res["pre_state"] = "satisfied"
    if res["pre_missing_ms"] > 0:
        res["pre_state"] = "missing"
    elif res["pre_pending_ms"] > 0:
        res["pre_state"] = "pending"
    res["pre_ok"] = res["pre_state"] == "satisfied"
    return res


def log_since_arg(started_at: str, fallback: str = "10m") -> str:
    """Docker --since value for a container's start time (second precision).

    The startup markers (face model loaded, data dir, empty-db bootstrap) are
    written once per container, so a fixed "last 10m" window misses them as
    soon as the post-deploy check runs later than that. Read from the
    container's own start instead.
    """
    s = (started_at or "").strip()
    if len(s) >= 20 and s[10] == "T":
        return s[:19] + "Z"
    return fallback


def recording_verdicts(probe: dict, modes: dict, recorders: dict, alerts: list,
                       global_mode: str, now_ms: float,
                       runtime_ok: bool, global_pre_sec: float = 5.0,
                       uptime_s: float | None = None) -> list[tuple[str, bool, str, bool]]:
    """Pure decision table for recording health: (name, ok, value, warn).

    continuous: a fresh closed segment (or fresh open write) is expected.
    motion / ai_targets: idle without a file is normal; the failure is a target
    that should have been recorded and was not, a dead detection pipeline, a
    stalled open segment, a stale source or a recorder error. When runtime_ok
    is False the idle checks report UNKNOWN (WARN) instead of failing or
    pretending to pass (KJ-R39-003, KJ-R40-003).
    """
    out: list[tuple[str, bool, str, bool]] = []
    per_lens_end = probe.get("lens_last_end_ms") or {}
    continuous_lenses = 0
    recent_targets = probe.get("recent_targets") or []
    recent_segments = probe.get("recent_target_segments") or []
    container_start_ms = None
    if uptime_s is not None:
        container_start_ms = now_ms - uptime_s * 1000

    for lens in probe.get("should_record") or []:
        lid = lens.get("lens")
        if not lens.get("record") or not lens.get("enabled"):
            continue
        name = "lens %s is recording" % lid
        configured = lens.get("record_mode") or global_mode
        rm = modes.get(lid) or {}
        if rm.get("schedule_paused"):
            out.append((name, True, "NOT_APPLICABLE schedule paused", False))
            continue
        if runtime_ok and not rm:
            out.append((name, True, "UNKNOWN: no runtime mode state for lens", True))
            continue
        eff = (rm.get("effective") or configured) if runtime_ok else configured
        rs = recorders.get(lid) or {}

        if runtime_ok:
            applied = rm.get("applied") or ""
            if applied and applied != eff:
                out.append((name, False,
                            "effective mode %s but recorder applied %s" % (eff, applied), False))
                continue
            prev_rev = rm.get("policy_revision") or 0
            app_rev = rm.get("applied_policy_revision") or 0
            if prev_rev and app_rev != prev_rev:
                out.append((name, False,
                            "policy revision %s not applied (recorder has %s)" % (prev_rev, app_rev),
                            False))
                continue
            if rm.get("fallback") and rm.get("motion_ready") is False:
                out.append((name, False,
                            "fallback active (%s) but motion detection unavailable"
                            % (rm.get("ai_reason") or "?"), False))
                continue

        if eff == "continuous":
            continuous_lenses += 1
            lv = rs.get("last_video_ms") or 0
            if rs.get("open") and lv and (now_ms - lv) < 90_000:
                out.append((name, True, "open segment, last video %.0fs ago (continuous)"
                            % ((now_ms - lv) / 1000), False))
                continue
            end = per_lens_end.get(lid) or 0
            gap_min = (now_ms - end) / 60000 if end else 999
            out.append((name, gap_min < 15,
                        "last segment %.1f min ago (continuous)" % gap_min, False))
            continue

        # Recent target windows first: an open recording session must not hide
        # an unrecoverable gap that already happened earlier in the window.
        mine = [t for t in recent_targets if t.get("lens") == lid]
        if mine and runtime_ok:
            segs = [(s.get("start_ms") or 0, s.get("end_ms") or 0)
                    for s in recent_segments
                    if s.get("lens") == lid and s.get("closed", 1) == 1
                    and not s.get("error")]
            osg = bool(rs.get("open")) and (rs.get("last_video_ms") or 0) > 0 and \
                (now_ms - (rs.get("last_video_ms") or 0)) < 60_000
            open_start = rs.get("start_ms") or 0
            open_last = rs.get("last_video_ms") or 0
            bad = []
            pending_row = None
            for t in mine:
                a = (t.get("first_seen") or 0) - (t.get("pre") or 0)
                b = (t.get("last_confirm") or 0) + (t.get("post") or 0)
                if b <= a:
                    continue
                if container_start_ms is not None and a < container_start_ms:
                    # This window began before the current container existed:
                    # the deploy restart itself stopped the old recorder. The
                    # new process cannot cover frames from the previous one.
                    continue
                cv = coverage_compute(
                    a, b, segs, open_start_ms=open_start,
                    open_last_video_ms=open_last, open_fresh=osg,
                    now_ms=now_ms, pre_ms=(t.get("pre") or 0))
                if cv["status"] == "full":
                    continue
                if cv["status"] == "pending" and osg:
                    grace_ms = min(max(10_000, int(t.get("post") or 0) + 20_000), 60_000)
                    if b > now_ms or now_ms <= b + grace_ms:
                        pending_row = cv
                        continue
                first = next((g for g in cv["gaps"] if g["kind"] == "unrecoverable"),
                             cv["gaps"][0] if cv["gaps"] else None)
                bad.append((a, b, cv, first, t.get("last_confirm") or 0))
            if bad:
                a, b, cv, first, confirm = bad[0]
                gap_s = ((first["to"] - first["from"]) / 1000) if first else 0.0
                gap_n = len(cv["gaps"])
                out.append((name, False,
                            "target confirmed %.1f min ago: required window not fully covered "
                            "(%d gap(s), first %.1fs; unrecoverable %.1fs, pending %.1fs)"
                            % ((now_ms - (confirm or now_ms)) / 60000,
                               gap_n, gap_s, cv["unrecoverable_ms"] / 1000,
                               cv["pending_tail_ms"] / 1000), False))
                continue
            if pending_row:
                out.append((name, True,
                            "WARN: target window still writing (pending tail %.1fs)"
                            % (pending_row["pending_tail_ms"] / 1000), True))
                continue

        # Event-driven: motion / ai_targets / motion fallback.
        if rs.get("open"):
            last_video = rs.get("last_video_ms") or 0
            age_s = (now_ms - last_video) / 1000 if last_video else 999
            out.append((name, age_s < 90,
                        "open segment, last video %.0fs ago (%s)" % (age_s, eff), False))
            continue
        tf = rs.get("target_fail") or ""
        if tf:
            out.append((name, False, "target_fail=%s" % tf, False))
            continue

        if not runtime_ok:
            out.append((name, True,
                        "UNKNOWN: idle %s mode, runtime state unavailable" % configured, True))
            continue
        if rm.get("fallback"):
            out.append((name, True,
                        "FALLBACK: AI unavailable (%s), motion fallback active"
                        % (rm.get("ai_reason") or "?"), True))
            continue
        if eff == "ai_targets":
            if not rm.get("ai_healthy"):
                out.append((name, False,
                            "AI target detection unhealthy: %s" % (rm.get("ai_reason") or "unknown"),
                            False))
                continue
            src_last = rs.get("src_last_ms") or 0
            if src_last <= 0 or (now_ms - src_last) > 15_000:
                out.append((name, False,
                            "AI target ready but native source is stale (last frame %s)"
                            % ("never" if src_last <= 0 else "%.0fs ago" % ((now_ms - src_last) / 1000)),
                            False))
                continue
            pre_sec = lens_policy_pre(lens, global_pre_sec)
            buf_ms = rs.get("buf_ms") or 0
            if pre_sec > 0:
                warming = uptime_s is not None and uptime_s < (pre_sec + 15)
                if buf_ms <= 0:
                    out.append((name, False,
                                "AI target ready but pre-buffer empty (no decodable frames)", False))
                    continue
                if not warming and buf_ms < pre_sec * 1000 - 1500:
                    out.append((name, False,
                                "AI target pre-buffer %.1fs < configured %.0fs"
                                % (buf_ms / 1000, pre_sec), False))
                    continue
            out.append((name, True, "PASS_IDLE: AI target idle, pre-buffer %.1fs" % (buf_ms / 1000),
                        False))
            continue
        # motion mode
        if rm.get("motion_ready") is False:
            out.append((name, False, "motion detection unavailable", False))
            continue
        src_last = rs.get("src_last_ms") or 0
        if src_last > 0 and (now_ms - src_last) > 15_000:
            out.append((name, False,
                        "motion mode idle but native source is stale (last frame %.0fs ago)"
                        % ((now_ms - src_last) / 1000), False))
            continue
        out.append((name, True, "PASS_IDLE: motion mode idle", False))

    if continuous_lenses == 0:
        out.append(("recording is advancing", True,
                    "PASS_IDLE: no continuous lens; event-driven lenses checked individually", False))

    if runtime_ok:
        bad = [a for a in alerts if isinstance(a, dict) and (a.get("kind") or "") in
               ("record_gap", "target_fail", "disk_low", "disk_failing")]
        out.append(("no open recording alerts", not bad,
                    ", ".join("%s:%s" % (a.get("kind"), a.get("subject")) for a in bad[:4])
                    if bad else "none", False))
    return out


def check_recording(guard: Guard, probe: dict) -> None:
    """Fetch runtime state (when configured) and print the mode-aware checks."""
    now_ms = time.time() * 1000
    global_mode = config_record_mode(guard)

    runtime, runtime_err = None, ""
    if guard.api_ready:
        data, err = guard.api_get("/api/cameras")
        if data is None:
            runtime_err = err
        else:
            runtime = data
    else:
        runtime_err = "runtime API not configured (KANJIA_API_BASE / KANJIA_API_TOKEN)"

    modes = (runtime or {}).get("record_modes") or {}
    recorders = {r.get("lens"): r for r in ((runtime or {}).get("recorders") or [])
                 if isinstance(r, dict)}
    alerts: list = []
    global_pre_sec = 5.0
    uptime_s = None
    if runtime is not None:
        adata, aerr = guard.api_get("/api/alerts?open=1")
        if adata is None:
            runtime_err = runtime_err or ("alerts: " + aerr)
        else:
            alerts = adata.get("alerts") or []
        sdata, serr = guard.api_get("/api/settings")
        if sdata is not None:
            try:
                global_pre_sec = float(sdata.get("ai_target_pre_sec", 5))
            except (TypeError, ValueError):
                pass
        hdata, herr = guard.api_get("/api/health")
        if hdata is not None:
            try:
                uptime_s = float(hdata.get("uptime_s", 0))
            except (TypeError, ValueError):
                uptime_s = None
    if runtime is None:
        guard.check("runtime state", True, "UNKNOWN: " + runtime_err, warn=True)

    for name, ok, value, warn in recording_verdicts(
            probe, modes, recorders, alerts, global_mode, now_ms, runtime is not None,
            global_pre_sec=global_pre_sec, uptime_s=uptime_s):
        guard.check(name, ok, value, warn=warn)
    coverage_rust_crosscheck(guard, probe, recorders, uptime_s)

    clips = None
    inventory = None
    pipeline = None
    if runtime is not None:
        sdata, serr = guard.api_get("/api/storage")
        if sdata is not None and isinstance(sdata.get("clips"), dict):
            clips = sdata["clips"]
        elif sdata is None:
            guard.check("event clip usage", True, "UNKNOWN: storage: " + serr, warn=True)
        idata, ierr = guard.api_get("/api/maintenance/clips/inventory")
        if idata is not None and isinstance(idata.get("result"), dict):
            inventory = idata["result"]
        elif idata is None:
            guard.check("event clip inventory", True, "UNKNOWN: inventory: " + ierr, warn=True)
        sysdata, syerr = guard.api_get("/api/system/info")
        if sysdata is not None:
            pipeline = sysdata.get("pipeline")
        elif sysdata is None:
            guard.check("pipeline heartbeat", True, "UNKNOWN: system info: " + syerr, warn=True)
    for name, ok, value, warn in clip_verdicts(clips, inventory, pipeline, uptime_s):
        guard.check(name, ok, value, warn=warn)


COVERAGE_ENVELOPE_PROTOCOL = 1
COVERAGE_PROTOCOL = 2
COVERAGE_MAX_WINDOWS = 50
COVERAGE_MAX_SEGMENTS = 256
COVERAGE_MAX_INPUT_BYTES = 1 << 20
COVERAGE_MAX_OUTPUT_BYTES = 256 << 10
COVERAGE_RUST_BIN = "/opt/kanjia/kanjia-media-core"
COVERAGE_GO_BIN = "/opt/kanjia/kanjiad"

COVERAGE_RESULT_FIELDS = ("status", "required_from_ms", "required_to_ms", "required_ms",
                          "covered_ms", "spans", "first_available_ms", "missing",
                          "missing_truncated", "gaps", "gap_details_truncated",
                          "pending_tail_ms", "unrecoverable_ms", "pre_missing_ms",
                          "pre_pending_ms", "pre_state", "pre_ok", "pending_until_ms")


def coverage_trim_segments(segments, a: int, b: int) -> list:
    """Clamp closed segment intervals to the window and merge overlapping or
    touching ranges (KJ-R56-003). This is semantics-preserving pre-trimming so
    the <=256-segments-per-window helper budget does not needlessly reject a
    window: the contract normalizes the same way internally."""
    out = []
    for s in segments or []:
        try:
            if isinstance(s, dict):
                x = int(s.get("start_ms") or 0)
                y = int(s.get("end_ms") or 0)
            else:
                x = int(s[0])
                y = int(s[1])
        except (TypeError, ValueError):
            continue
        x = max(a, x)
        y = min(b, y)
        if y > x:
            out.append((x, y))
    out.sort()
    merged = []
    for x, y in out:
        if merged and x <= merged[-1][1]:
            if y > merged[-1][1]:
                merged[-1][1] = y
        else:
            merged.append([x, y])
    return [{"from": x, "to": y} for x, y in merged]


def build_coverage_cohort(probe: dict, recorders: dict, uptime_s: float | None,
                          cohort: str = "historical", now_ms: int | None = None) -> dict:
    """Eligibility + fair per-lens batching for the three-way parity check.

    Cohorts (KJ-R56-003):
      historical: ended AI_TARGET windows inside the current retention, not
                  filtered by the container start, needs >=1 closed non-error
                  segment and requires window end < now.
      recent:     natural AI_TARGET windows that were confirmed after this
                  instance started (uptime_s) and have ended.
    Returns counts and reasons so nothing is silently dropped: candidates,
    eligible, skipped by reason, per-lens counts, and batches limited to
    <=50 windows / <=256 segments / <=1MiB input.
    """
    now_ms = int(now_ms if now_ms is not None else time.time() * 1000)
    out = {"cohort": cohort, "candidates": 0, "eligible": 0, "skipped": {},
           "by_lens": {}, "batches": [], "uncompared": 0, "now_ms": now_ms,
           "window_count": 0, "batches_count": 0}

    def skip(reason: str) -> None:
        out["skipped"][reason] = out["skipped"].get(reason, 0) + 1

    raw_items = []
    if cohort == "historical":
        for t in probe.get("historical_windows") or []:
            out["candidates"] += 1
            lid = t.get("lens")
            eid = int(t.get("id") or 0)
            a = int(t.get("first_seen") or 0) - int(t.get("pre") or 0)
            b = int(t.get("last_confirm") or 0) + int(t.get("post") or 0)
            if eid <= 0 or b <= a:
                skip("invalid_window")
                continue
            if now_ms <= b:
                skip("window_not_ended")
                continue
            if t.get("truncated"):
                skip("budget_window_segments")
                continue
            closed = [{"start_ms": s.get("start_ms"), "end_ms": s.get("end_ms")}
                      for s in t.get("segments") or []
                      if s.get("closed", 1) == 1 and not s.get("error")]
            segs = coverage_trim_segments(closed, a, b)
            if not segs:
                skip("no_closed_segment")
                continue
            if len(segs) > COVERAGE_MAX_SEGMENTS:
                skip("budget_window_segments")
                continue
            raw_items.append((lid, eid, b, {"event_id": eid, "input": {
                "required_from_ms": a, "required_to_ms": b, "segments": segs,
                "open_start_ms": 0, "open_last_video_ms": 0, "open_fresh": False,
                "now_ms": now_ms, "pre_ms": int(t.get("pre") or 0)}}))
    elif cohort == "recent":
        segs_by_lens: dict = {}
        for s in probe.get("recent_target_segments") or []:
            if s.get("closed", 1) != 1 or s.get("error"):
                continue
            segs_by_lens.setdefault(s.get("lens"), []).append(s)
        start_wall = None
        if uptime_s is not None:
            try:
                if float(uptime_s) > 0:
                    start_wall = now_ms - int(float(uptime_s) * 1000)
            except (TypeError, ValueError):
                start_wall = None
        for t in probe.get("recent_targets") or []:
            out["candidates"] += 1
            lid = t.get("lens")
            eid = int(t.get("id") or 0)
            a = int(t.get("first_seen") or 0) - int(t.get("pre") or 0)
            b = int(t.get("last_confirm") or 0) + int(t.get("post") or 0)
            if start_wall is None:
                skip("instance_start_unknown")
                continue
            if eid <= 0 or b <= a:
                skip("invalid_window")
                continue
            if int(t.get("last_confirm") or 0) < start_wall:
                skip("before_instance_start")
                continue
            if now_ms <= b:
                skip("window_not_ended")
                continue
            rs = recorders.get(lid) or {}
            segs = coverage_trim_segments(segs_by_lens.get(lid, []), a, b)
            if not segs and not rs.get("open"):
                skip("no_closed_segment")
                continue
            if len(segs) > COVERAGE_MAX_SEGMENTS:
                skip("budget_window_segments")
                continue
            last_video = int(rs.get("last_video_ms") or 0)
            fresh = bool(rs.get("open")) and last_video > 0 and (now_ms - last_video) < 60_000
            raw_items.append((lid, eid, b, {"event_id": eid, "input": {
                "required_from_ms": a, "required_to_ms": b, "segments": segs,
                "open_start_ms": int(rs.get("start_ms") or 0),
                "open_last_video_ms": last_video, "open_fresh": fresh,
                "now_ms": now_ms, "pre_ms": int(t.get("pre") or 0)}}))
    else:
        raise ValueError("unknown coverage cohort: %r" % cohort)

    # Newest window wins if the probe returned the same event twice.
    raw_items.sort(key=lambda r: (-r[2], str(r[0]), r[1]))
    dedup = []
    seen = set()
    for lid, eid, b, w in raw_items:
        if eid in seen:
            skip("duplicate_event_id")
            continue
        seen.add(eid)
        dedup.append((lid, w))

    # Fair per-lens round-robin order: one busy lens cannot crowd the rest out.
    by_lens: dict = {}
    for lid, w in dedup:
        by_lens.setdefault(lid, []).append(w)
    lens_keys = sorted(by_lens, key=str)
    for lid in by_lens:
        by_lens[lid].sort(key=lambda w: (-w["input"]["required_to_ms"], w["event_id"]))
        out["by_lens"][str(lid)] = {"candidates": len(by_lens[lid]), "eligible": 0, "batches": 0}
    ordered = []
    idx = 0
    while True:
        added = False
        for lid in lens_keys:
            lst = by_lens[lid]
            if idx < len(lst):
                ordered.append((lid, lst[idx]))
                added = True
        if not added:
            break
        idx += 1

    # Pack into batches bounded by count and serialized input bytes.
    batches = []
    cur = []
    cur_bytes = 0
    for lid, w in ordered:
        wb = len(json.dumps(w, separators=(",", ":")).encode("utf-8")) + 24
        if wb > COVERAGE_MAX_INPUT_BYTES:
            skip("budget_payload")
            out["uncompared"] += 1
            continue
        if (len(cur) >= COVERAGE_MAX_WINDOWS
                or (cur and cur_bytes + wb > COVERAGE_MAX_INPUT_BYTES)):
            batches.append(cur)
            cur = []
            cur_bytes = 0
        cur.append((lid, w))
        cur_bytes += wb
    if cur:
        batches.append(cur)

    for batch in batches:
        payload = {"protocol": COVERAGE_ENVELOPE_PROTOCOL, "windows": [w for _, w in batch]}
        raw = json.dumps(payload, separators=(",", ":")).encode("utf-8")
        if len(raw) > COVERAGE_MAX_INPUT_BYTES:
            for _lid, _w in batch:
                skip("budget_payload")
                out["uncompared"] += 1
            continue
        ids = [w["event_id"] for _, w in batch]
        out["batches"].append({
            "cohort": cohort, "raw": raw,
            "input_sha256": hashlib.sha256(raw).hexdigest(),
            "input_bytes": len(raw),
            "windows": [w for _, w in batch], "event_ids": ids,
            "lenses": [lid for lid, _ in batch],
        })
        for lid, _w in batch:
            out["by_lens"][str(lid)]["eligible"] += 1
        for lid in set(str(x) for x in [lid for lid, _ in batch]):
            out["by_lens"][lid]["batches"] += 1
    out["batches_count"] = len(out["batches"])
    out["window_count"] = sum(len(b["windows"]) for b in out["batches"])
    out["eligible"] = out["window_count"]
    return out


def build_coverage_windows(probe: dict, recorders: dict, uptime_s: float | None,
                           cohort: str = "historical") -> list:
    """Compatibility helper: flattened eligible windows for the cohort."""
    meta = build_coverage_cohort(probe, recorders, uptime_s, cohort)
    return [w for b in meta["batches"] for w in b["windows"]]


def _cov_json_type(v) -> str:
    if isinstance(v, bool):
        return "bool"
    if isinstance(v, int):
        return "int"
    if isinstance(v, float):
        return "float"
    if isinstance(v, str):
        return "str"
    if isinstance(v, list):
        return "list"
    if isinstance(v, dict):
        return "dict"
    if v is None:
        return "null"
    return type(v).__name__


def coverage_strict_equal(want, got, path: str = "$") -> str | None:
    """Compare two JSON values with EXACT types (KJ-R57-004).

    bool is not an int, float is not an int, dicts must have the same key set,
    lists must have the same length and order.
    """
    tw, tg = _cov_json_type(want), _cov_json_type(got)
    if tw != tg:
        return "%s type mismatch (%s vs want %s)" % (path, tg, tw)
    if isinstance(want, dict):
        if set(want.keys()) != set(got.keys()):
            extra = sorted(set(got.keys()) - set(want.keys()))
            missing = sorted(set(want.keys()) - set(got.keys()))
            return "%s key set mismatch (extra=%s missing=%s)" % (
                path, ",".join(extra) or "-", ",".join(missing) or "-")
        for k in sorted(want.keys()):
            err = coverage_strict_equal(want[k], got[k], "%s.%s" % (path, k))
            if err:
                return err
        return None
    if isinstance(want, list):
        if len(want) != len(got):
            return "%s length %d != %d" % (path, len(got), len(want))
        for i, (a, b) in enumerate(zip(want, got)):
            err = coverage_strict_equal(a, b, "%s[%d]" % (path, i))
            if err:
                return err
        return None
    if want != got:
        return "%s=%r want %r" % (path, got, want)
    return None


def coverage_validate_input(inp) -> str | None:
    """Strict validation of one canonical coverage input (KJ-R57-004)."""
    if not isinstance(inp, dict):
        return "input is not an object"
    keys = {"required_from_ms", "required_to_ms", "segments", "open_start_ms",
            "open_last_video_ms", "open_fresh", "now_ms", "pre_ms"}
    if set(inp.keys()) != keys:
        return "input field set mismatch"
    for k in ("required_from_ms", "required_to_ms", "open_start_ms",
              "open_last_video_ms", "now_ms", "pre_ms"):
        if type(inp.get(k)) is not int:
            return "%s must be an int" % k
    if type(inp.get("open_fresh")) is not bool:
        return "open_fresh must be a bool"
    if inp["required_to_ms"] <= inp["required_from_ms"]:
        return "invalid required window"
    if inp["pre_ms"] < 0 or inp["now_ms"] < 0:
        return "negative time value"
    segs = inp.get("segments")
    if not isinstance(segs, list):
        return "segments must be a list"
    if len(segs) > COVERAGE_MAX_SEGMENTS:
        return "too many segments"
    for s in segs:
        if not isinstance(s, dict) or set(s.keys()) != {"from", "to"}:
            return "segment must be {from,to}"
        if type(s.get("from")) is not int or type(s.get("to")) is not int:
            return "segment bounds must be ints"
        if s["to"] <= s["from"]:
            return "segment must satisfy from<to"
    return None


def select_coverage_candidates(probe: dict, uptime_s: float | None, cohort: str,
                               now_ms: int | None = None, per_lens_limit: int = 5) -> dict:
    """Choose ended event windows fairly per lens for canonical-input parity.

    File eligibility is decided by the online API's covinput assembly; this
    only selects candidate events from the read-only DB probe (KJ-R57-003).
    """
    now_ms = int(now_ms if now_ms is not None else time.time() * 1000)
    out = {"cohort": cohort, "candidates": 0, "items": [], "skipped": {},
           "by_lens": {}, "now_ms": now_ms}

    def skip(reason: str) -> None:
        out["skipped"][reason] = out["skipped"].get(reason, 0) + 1

    start_wall = None
    if uptime_s is not None:
        try:
            if float(uptime_s) > 0:
                start_wall = now_ms - int(float(uptime_s) * 1000)
        except (TypeError, ValueError):
            start_wall = None
    raw = []
    for t in probe.get("target_candidates") or []:
        out["candidates"] += 1
        eid = int(t.get("id") or 0)
        lid = t.get("lens")
        a = int(t.get("first_seen") or 0) - int(t.get("pre") or 0)
        b = int(t.get("last_confirm") or 0) + int(t.get("post") or 0)
        if eid <= 0 or b <= a:
            skip("invalid_window")
            continue
        if now_ms <= b:
            skip("window_not_ended")
            continue
        if cohort == "recent":
            if start_wall is None:
                skip("instance_start_unknown")
                continue
            if int(t.get("last_confirm") or 0) < start_wall:
                skip("before_instance_start")
                continue
        raw.append((lid, eid, b, t))
    raw.sort(key=lambda r: (-r[2], str(r[0]), r[1]))
    dedup = []
    seen = set()
    for lid, eid, _b, t in raw:
        if eid in seen:
            skip("duplicate_event_id")
            continue
        seen.add(eid)
        dedup.append((lid, t))
    by_lens: dict = {}
    for lid, t in dedup:
        by_lens.setdefault(lid, []).append(t)
    lens_keys = sorted(by_lens, key=str)
    for lid in lens_keys:
        by_lens[lid].sort(key=lambda t: (-int(t.get("last_confirm") or 0),
                                         int(t.get("id") or 0)))
        out["by_lens"][str(lid)] = {"candidates": len(by_lens[lid])}
    idx = 0
    while idx < per_lens_limit:
        added = False
        for lid in lens_keys:
            lst = by_lens[lid]
            if idx < len(lst):
                out["items"].append({"id": int(lst[idx].get("id") or 0), "lens": lid})
                out["by_lens"][str(lid)]["selected"] = out["by_lens"][str(lid)].get("selected", 0) + 1
                added = True
        if not added:
            break
        idx += 1
    return out


def coverage_compare(windows: list, data: dict) -> str | None:
    """Strict full-field comparison against the Python reference (KJ-R57-004).

    Exact envelope keys, exact int/bool/float types, exact per-row key set,
    duplicate IDs rejected, values compared with exact JSON types.
    """
    if not isinstance(data, dict):
        return "output is not an object"
    if set(data.keys()) != {"protocol", "coverage_protocol", "results"}:
        extra = sorted(set(data.keys()) - {"protocol", "coverage_protocol", "results"})
        missing = sorted({"protocol", "coverage_protocol", "results"} - set(data.keys()))
        return "envelope field set mismatch (extra=%s missing=%s)" % (
            ",".join(extra) or "-", ",".join(missing) or "-")
    if type(data.get("protocol")) is not int or data["protocol"] != COVERAGE_ENVELOPE_PROTOCOL:
        return "protocol mismatch (protocol=%r)" % (data.get("protocol"),)
    if type(data.get("coverage_protocol")) is not int or data["coverage_protocol"] != COVERAGE_PROTOCOL:
        return "protocol mismatch (coverage_protocol=%r)" % (data.get("coverage_protocol"),)
    results = data.get("results")
    if not isinstance(results, list):
        return "results is not a list"
    if len(results) != len(windows):
        return "result count %d != window count %d" % (len(results), len(windows))
    rows = {}
    for r in results:
        if (not isinstance(r, dict) or type(r.get("event_id")) is not int
                or r["event_id"] <= 0):
            return "malformed result row"
        eid = r["event_id"]
        if eid in rows:
            return "duplicate event_id %d" % eid
        rows[eid] = r
    want_ids = sorted(w["event_id"] for w in windows)
    if sorted(rows) != want_ids:
        return "event ids differ (got %d, want %d)" % (len(rows), len(want_ids))
    want_keys = set(COVERAGE_RESULT_FIELDS) | {"event_id"}
    for w in windows:
        eid = w["event_id"]
        got = rows[eid]
        if set(got.keys()) != want_keys:
            extra = sorted(set(got.keys()) - want_keys)
            missing = sorted(want_keys - set(got.keys()))
            return "#%d field set mismatch (extra=%s missing=%s)" % (
                eid, ",".join(extra) or "-", ",".join(missing) or "-")
        inp = w["input"]
        err = coverage_validate_input(inp)
        if err:
            return "#%d invalid canonical input: %s" % (eid, err)
        py = json.loads(json.dumps(coverage_compute(
            inp["required_from_ms"], inp["required_to_ms"],
            [(s["from"], s["to"]) for s in inp["segments"]],
            open_start_ms=inp["open_start_ms"], open_last_video_ms=inp["open_last_video_ms"],
            open_fresh=inp["open_fresh"], now_ms=inp["now_ms"], pre_ms=inp["pre_ms"])))
        err = coverage_strict_equal(py, {k: v for k, v in got.items() if k != "event_id"},
                                    "#%d" % eid)
        if err:
            return err
    return None


ONLINE_COVERAGE_FIELDS = ("status", "required_from_ms", "required_to_ms", "required_ms",
                          "covered_ms", "first_available_ms", "pending_tail_ms",
                          "unrecoverable_ms", "pre_missing_ms", "pre_pending_ms",
                          "pre_state", "pre_ok", "pending_until_ms")


def _online_cov_default(key: str):
    if key in ("status", "pre_state"):
        return ""
    if key == "pre_ok":
        return False
    return 0


def coverage_api_check(eid: int, payload: dict) -> str | None:
    """Online Go API result vs Python reference on the API's own canonical
    input, plus online coverage fields vs the same Go result (KJ-R57-003)."""
    if payload.get("event_id") != eid:
        return "api event_id mismatch"
    inp = payload.get("input")
    if not isinstance(inp, dict):
        return "api payload missing input"
    result = payload.get("result")
    if not isinstance(result, dict):
        return "api payload missing result"
    window = {"event_id": eid, "input": inp}
    err = coverage_compare([window], {"protocol": COVERAGE_ENVELOPE_PROTOCOL,
                                      "coverage_protocol": COVERAGE_PROTOCOL,
                                      "results": [dict(result, event_id=eid)]})
    if err:
        return "online Go result vs Python: " + err
    cov = payload.get("coverage")
    if not isinstance(cov, dict):
        return "api payload missing coverage"
    for key in ONLINE_COVERAGE_FIELDS:
        if key not in result:
            return "api result missing %s" % key
        got = cov.get(key, _online_cov_default(key))
        err = coverage_strict_equal(result[key], got, "coverage.%s" % key)
        if err:
            return "online coverage vs Go result: " + err
    if payload.get("evidence") != "index_only":
        return "api evidence=%r want index_only" % payload.get("evidence")
    if payload.get("index_query_error"):
        return "api index query error"
    return None


def coverage_rust_compare(windows: list, data: dict) -> str | None:
    """Backwards-compatible name for coverage_compare (Python is the reference)."""
    return coverage_compare(windows, data)



def _split_guard_rc(text: str) -> tuple[int | None, str]:
    """Guard.sh appends `; echo RC=$?` to the remote command. The Rust helper
    prints its JSON envelope without a trailing newline, so the RC suffix can be
    glued directly to the closing brace. Split it off and return (rc, payload)."""
    s = (text or "").rstrip()
    m = re.search(r"RC=(\d+)\s*$", s)
    if not m:
        return None, s.strip()
    return int(m.group(1)), s[:m.start()].rstrip()

def _coverage_run(guard: Guard, binary: str, subcmd: str, raw: bytes) -> dict:
    """Run one trusted in-image helper on the uploaded batch (KJ-R57-004).

    Exclusive 0700 temp dir / 0600 file; a permission failure is infra, not a
    silent pass. The remote pipeline caps stdout at MAX_OUTPUT+1024 bytes,
    runs under `timeout 30` and redirects stderr so only the single JSON
    envelope is parsed. Temp dir is always removed.
    """
    tmpdir = "/tmp/kj_cov_" + secrets.token_hex(12)
    remote = tmpdir + "/batch.json"
    t0 = time.monotonic()
    try:
        sftp = guard.ssh.open_sftp()
        try:
            sftp.mkdir(tmpdir)
            sftp.chmod(tmpdir, 0o700)
            with sftp.open(remote, "wb") as fh:
                fh.write(raw)
            sftp.chmod(remote, 0o600)
        finally:
            sftp.close()
    except Exception as exc:  # noqa: BLE001
        try:
            guard.sh("rm -rf " + tmpdir, timeout=10)
        except Exception:
            pass
        return {"status": "infra", "error": "upload/chmod failed: %s" % type(exc).__name__,
                "elapsed_ms": int((time.monotonic() - t0) * 1000), "rc": None}
    try:
        cap = COVERAGE_MAX_OUTPUT_BYTES + 1024
        cmd = ("set -o pipefail; timeout 30 docker exec -i kanjia %s %s < %s 2>/dev/null | head -c %d"
               % (binary, subcmd, remote, cap))
        rc, out = guard.sh(cmd, timeout=45)
    except Exception:  # noqa: BLE001
        rc, out = 1, ""
    finally:
        try:
            guard.sh("rm -rf " + tmpdir, timeout=10)
        except Exception:
            pass
    elapsed_ms = int((time.monotonic() - t0) * 1000)
    rc_override, text = _split_guard_rc(out)
    if rc_override is not None:
        rc = rc_override
    if len(text.encode("utf-8", "replace")) > COVERAGE_MAX_OUTPUT_BYTES + 1024:
        return {"status": "infra", "rc": rc, "elapsed_ms": elapsed_ms,
                "error": "output exceeds bound"}
    if rc == 124:
        return {"status": "infra", "rc": rc, "elapsed_ms": elapsed_ms, "error": "timeout"}
    data = None
    try:
        data = json.loads(text) if text else None
    except ValueError:
        data = None
    if rc != 0 or not isinstance(data, dict):
        return {"status": "infra" if rc != 0 else "invalid", "rc": rc,
                "elapsed_ms": elapsed_ms, "data": data,
                "error": (text[-160:] if text else "")}
    return {"status": "ok", "rc": rc, "elapsed_ms": elapsed_ms, "data": data}



def coverage_eligibility_counts(elig: dict) -> dict:
    """Read the online API's eligibility counters (KJ-R57-003).

    The API serialises covinput.Eligibility with explicit snake_case keys
    (segments_total / segments_not_closed / segments_error / segments_out_of_root /
    segments_unreadable / segments_readable); accept the short aliases too so
    older fixtures and diagnostics stay readable.
    """
    def pick(long_key: str, short_key: str) -> int:
        v = elig.get(long_key)
        if v is None:
            v = elig.get(short_key)
        try:
            return int(v or 0)
        except (TypeError, ValueError):
            return 0
    return {
        "readable": pick("segments_readable", "readable"),
        "not_closed": pick("segments_not_closed", "not_closed"),
        "has_error": pick("segments_error", "has_error"),
        "total": pick("segments_total", "total"),
        "out_of_root": pick("segments_out_of_root", "out_of_root"),
        "unreadable": pick("segments_unreadable", "unreadable"),
    }

def coverage_rust_crosscheck(guard: Guard, probe: dict, recorders: dict,
                             uptime_s: float | None, now_ms: int | None = None) -> None:
    """Three-way Go/Python/Rust parity on the online API's canonical input.

    For each cohort the probe only selects candidate events; the online
    GET /api/events/{id}/coverage-input endpoint builds the canonical input
    with the same covinput code the API uses (file eligibility, roots, closed
    segments, open-tail freshness). Python, Rust coverage-batch and the Go
    coverage-reference CLI then compute on exactly that input; the Go online
    result and online coverage fields are compared against Python as well.
    Historical and recent cohorts are reported separately (KJ-R57-003/004).
    """
    report = getattr(guard, "coverage_report", None)
    if report is None:
        report = []
        guard.coverage_report = report
    for cohort in ("historical", "recent"):
        label = "coverage parity (%s)" % cohort
        sel = select_coverage_candidates(probe, uptime_s, cohort, now_ms=now_ms)
        skipped = dict(sel["skipped"])
        lenses_txt = ", ".join("%s:%d" % (lid, v.get("selected", 0))
                               for lid, v in sorted(sel["by_lens"].items()))
        windows = []
        api_payloads = {}
        for item in sel["items"]:
            eid = item["id"]
            data, err = guard.api_get("/api/events/%d/coverage-input" % eid)
            if data is None:
                skipped["api_error"] = skipped.get("api_error", 0) + 1
                continue
            if not data.get("has_policy"):
                skipped["no_policy"] = skipped.get("no_policy", 0) + 1
                continue
            inp = data.get("input")
            elig = data.get("eligibility")
            if not isinstance(inp, dict) or not isinstance(elig, dict):
                skipped["no_input"] = skipped.get("no_input", 0) + 1
                continue
            counts = coverage_eligibility_counts(elig)
            if counts["readable"] <= 0:
                skipped["no_readable_segment"] = skipped.get("no_readable_segment", 0) + 1
                continue
            if counts["not_closed"] + counts["has_error"] > 0:
                skipped["unclean_segments_excluded"] = skipped.get("unclean_segments_excluded", 0) + 1
            windows.append({"event_id": eid, "input": inp})
            api_payloads[eid] = data
        skipped_txt = ", ".join("%s=%d" % (k, v) for k, v in sorted(skipped.items())) or "-"
        if not windows:
            reasons = set(skipped.keys())
            if reasons & {"budget_window_segments", "budget_payload"}:
                tag = "BUDGET_EXCEEDED"
            elif sel["candidates"] == 0 or reasons <= {
                    "window_not_ended", "before_instance_start", "no_closed_segment",
                    "invalid_window", "duplicate_event_id", "no_policy",
                    "no_readable_segment", "instance_start_unknown", "no_input"}:
                tag = "NO_SAMPLE" if "instance_start_unknown" not in reasons else "UNKNOWN"
            else:
                tag = "UNKNOWN"
            value = ("%s: candidates=%d eligible=0 skipped={%s} (Go/Rust not called)"
                     % (tag, sel["candidates"], skipped_txt))
            guard.check(label, True, value, warn=True, tag=tag)
            report.append({"cohort": cohort, "status": tag, "candidates": sel["candidates"],
                           "eligible": 0, "skipped": skipped, "by_lens": sel["by_lens"],
                           "batches": 0, "windows": 0, "matched": 0, "diverged": 0,
                           "infra": 0, "impls": []})
            continue
        matched = diverged = infra = 0
        impl_entries = []
        # Online Go API result/coverage vs Python on the same canonical input.
        for w in windows:
            eid = w["event_id"]
            err = coverage_api_check(eid, api_payloads[eid])
            entry = {"impl": "go_api", "cohort": cohort, "windows": 1, "event_ids": [eid],
                     "protocol": COVERAGE_ENVELOPE_PROTOCOL, "coverage_protocol": COVERAGE_PROTOCOL}
            if err:
                entry["status"] = "divergence"
                entry["error"] = err
                diverged += 1
            else:
                entry["status"] = "matched"
                matched += 1
            impl_entries.append(entry)
        # Batches bounded by 50 windows / 1MiB for the CLIs.
        batches = []
        cur = []
        cur_bytes = 0
        for w in windows:
            wb = len(json.dumps(w, separators=(",", ":")).encode("utf-8")) + 24
            if wb > COVERAGE_MAX_INPUT_BYTES:
                skipped["budget_payload"] = skipped.get("budget_payload", 0) + 1
                continue
            if cur and (len(cur) >= COVERAGE_MAX_WINDOWS
                        or cur_bytes + wb > COVERAGE_MAX_INPUT_BYTES):
                batches.append(cur)
                cur = []
                cur_bytes = 0
            cur.append(w)
            cur_bytes += wb
        if cur:
            batches.append(cur)
        for bi, batch in enumerate(batches, 1):
            payload = {"protocol": COVERAGE_ENVELOPE_PROTOCOL, "windows": batch}
            raw = json.dumps(payload, separators=(",", ":")).encode("utf-8")
            ids = [w["event_id"] for w in batch]
            for impl, binary, subcmd in (
                    ("rust", COVERAGE_RUST_BIN, "coverage-batch"),
                    ("go", COVERAGE_GO_BIN, "coverage-reference")):
                r = _coverage_run(guard, binary, subcmd, raw)
                entry = {"impl": impl, "batch": bi, "cohort": cohort,
                         "status": r["status"], "rc": r.get("rc"),
                         "elapsed_ms": r.get("elapsed_ms"), "windows": len(batch),
                         "event_ids": ids,
                         "input_sha256": hashlib.sha256(raw).hexdigest(),
                         "input_bytes": len(raw),
                         "protocol": COVERAGE_ENVELOPE_PROTOCOL,
                         "coverage_protocol": COVERAGE_PROTOCOL}
                if r["status"] != "ok":
                    entry["error"] = r.get("error", "")
                    infra += 1
                else:
                    err = coverage_compare(batch, r["data"])
                    if err:
                        entry["status"] = "divergence"
                        entry["error"] = err
                        diverged += 1
                    else:
                        entry["status"] = "matched"
                        matched += 1
                impl_entries.append(entry)
        summary = ("candidates=%d eligible=%d windows=%d batches=%d matched_impl_batches=%d "
                   "diverged=%d infra=%d skipped={%s} per_lens={%s}"
                   % (sel["candidates"], len(windows), len(windows), len(batches),
                      matched, diverged, infra, skipped_txt, lenses_txt))
        for impl_entry in impl_entries:
            if impl_entry.get("status") in ("divergence", "infra", "invalid"):
                summary += " first_error=%s:%s" % (impl_entry.get("impl"),
                                                   (impl_entry.get("error") or "")[:220])
                break
        if diverged:
            guard.check(label, False, "FAIL: divergence detected; " + summary, tag="FAIL")
        elif infra:
            guard.check(label, True, "UNKNOWN: helper/reference infra failure; " + summary,
                        warn=True, tag="UNKNOWN")
        else:
            guard.check(label, True, "PASS: three-way matched (Go API/CLI + Rust helper vs Python); "
                        + summary, tag="PASS")
        report.append({"cohort": cohort, "status": "FAIL" if diverged else ("UNKNOWN" if infra else "PASS"),
                       "candidates": sel["candidates"], "eligible": len(windows),
                       "skipped": skipped, "by_lens": sel["by_lens"],
                       "batches": len(batches), "windows": len(windows),
                       "matched": matched, "diverged": diverged, "infra": infra,
                       "impls": impl_entries})


def clip_verdicts(clips: dict | None, inventory: dict | None = None,
                  pipeline: list | None = None, uptime_s: float | None = None) -> list:
    """Event-clip queue/failure/storage checks plus real file inventory and the
    per-lens pipeline heartbeat (KJ-R41, upgraded for KJ-R42-007/009)."""
    if clips is None:
        return [("event clip usage", True, "UNKNOWN: runtime does not expose clip usage", True)]
    out = []
    pending = int(clips.get("pending") or 0)
    failed = int(clips.get("failed") or 0)
    recoverable = int(clips.get("recoverable") or 0)
    # `failed` is the historical total (failed + recoverable). Keep the hard
    # failures separate from rows the user can still retry (KJ-R46).
    hard = max(failed - recoverable, 0)
    total = int(clips.get("total") or 0)
    bytes_24h = int(clips.get("bytes_24h") or 0)
    out.append(("event clip queue", pending <= 100,
                "pending=%d total=%d" % (pending, total), pending > 100))
    if failed == 0:
        out.append(("event clip failures", True, "none", False))
    else:
        out.append(("event clip failures", hard == 0,
                    "hard=%d recoverable=%d total_failed=%d" % (hard, recoverable, failed),
                    hard > 0))
        out.append(("event clip recoverable", recoverable == 0,
                    "recoverable=%d" % recoverable, recoverable > 0))
    out.append(("event clip storage", True,
                "24h %.1f MB, total %.1f MB" % (bytes_24h / 1048576.0,
                                                int(clips.get("bytes") or 0) / 1048576.0), False))
    if inventory is not None:
        inv = inventory
        truncated = bool(inv.get("truncated"))
        missing = int(inv.get("missing") or 0)
        unknown = int(inv.get("unknown") or 0)
        bad = truncated or missing > 0 or unknown > 0
        out.append(("event clip files", not bad,
                    "verified=%d of %d refs, known %.1f MB, unverified=%d, missing=%d, unknown=%d%s"
                    % (int(inv.get("verified") or 0), int(inv.get("ref_count") or 0),
                       int(inv.get("known_bytes") or 0) / 1048576.0,
                       int(inv.get("unverified") or 0), missing, unknown,
                       ", truncated" if truncated else ""), bad))
    if pipeline is not None and isinstance(pipeline, list):
        total_frames = 0
        stale = []
        now_ms = time.time() * 1000
        for st in pipeline:
            if not isinstance(st, dict):
                continue
            total_frames += int(st.get("frames") or 0)
            last = int(st.get("last_frame_ms") or 0)
            if last > 0 and now_ms - last > 30000:
                stale.append(str(st.get("lens_id") or "")[:8])
        # A lens that has never delivered a frame is only suspicious once the
        # process has been up long enough to connect (avoid startup noise).
        warn = bool(stale) or (total_frames == 0 and (uptime_s or 0) > 300)
        out.append(("pipeline heartbeat", True,
                    "lenses=%d frames=%d stale=%s" % (len(pipeline), total_frames,
                                                      ",".join(stale) or "none"), warn))
    return out


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("mode", choices=["pre", "post"])
    ap.add_argument("--host", default=os.environ.get("KANJIA_HOST", ""))
    ap.add_argument("--user", default=os.environ.get("KANJIA_USER", "nick"))
    ap.add_argument("--password", default=os.environ.get("KANJIA_SSH_PASS", ""))
    ap.add_argument("--config", default="/vol5/1000/kanjia/config.yaml")
    ap.add_argument("--container", default=CONTAINER)
    ap.add_argument("--expect-version", default="", help="post: the version string the binary must report")
    ap.add_argument("--expect-binary-sha", default="",
                    help="post: sha256 of the binary that must be running (the release asset)")
    ap.add_argument("--baseline", default="/tmp/kanjia-deploy-baseline.json")
    ap.add_argument("--backup", action="store_true",
                    help="pre: take one verified auto backup set through production_housekeeping")
    ap.add_argument("--require-fresh-backup", action="store_true",
                    help="pre: fail unless a fresh (<= window), verified, restorable backup exists")
    ap.add_argument("--pre-backup-max-age-min", type=int, default=None,
                    help="pre: freshness window in minutes (default 30, env KANJIA_PRE_DEPLOY_BACKUP_MAX_AGE_MS)")
    args = ap.parse_args()

    if not args.host or not args.password:
        print("missing KANJIA_HOST or KANJIA_SSH_PASS", file=sys.stderr)
        return 2

    g = Guard(args.host, args.user, args.password, args.config)
    g.api_install()
    data_dir = config_data_dir(g)
    if not data_dir:
        print("FAIL cannot read data_dir from %s" % args.config)
        return 1
    db = data_dir.rstrip("/") + "/data/kanjia.db"

    print("== %s ==" % args.mode)
    g.check("config data_dir", data_dir.startswith("/"), data_dir)
    check_stray_instances(g, args.container)

    if args.mode == "pre":
        code, tag = g.sh("grep -E '^KANJIA_TAG=' %s/docker/.env 2>/dev/null | cut -d= -f2" % data_dir)
        prev_tag = tag.strip() or "latest"
        code, img = g.docker("inspect -f '{{.Image}}' --type container %s 2>/dev/null" % args.container)
        g.check("previous image id", img.startswith("sha256:"), "%s (%s)" % (prev_tag, img[:19]))
        if img.startswith("sha256:"):
            # A rollback plan that names an image nobody can start is not a plan.
            code, present = g.docker("image inspect -f '{{.Id}}' %s 2>/dev/null | head -1" % img)
            g.check("rollback image present", present.strip().startswith("sha256:"),
                    present.strip()[:19] or "missing")

        probe = g.json_probe(db)
        g.check("database exists", bool(probe.get("exists")), db)
        g.check("database integrity", probe.get("integrity") == "ok", probe.get("integrity", "") or probe.get("error", ""))
        tables = set(probe.get("tables") or [])
        need = {"cameras", "lenses", "segments", "events"}
        missing = sorted(need - tables)
        g.check("business tables", not missing, "missing=%s" % missing if missing else "all present")
        g.check("cameras configured", (probe.get("cameras") or 0) > 0, str(probe.get("cameras")))
        g.check("recording index", (probe.get("segments") or 0) > 0, str(probe.get("segments")))

        ident = probe.get("storage_identity") or {}
        code, dev = g.sh("findmnt -n -o SOURCE --target %s/data/recordings 2>/dev/null | head -1" % data_dir)
        g.check("storage identity recorded", bool(ident.get("root")),
                "%s on %s" % (ident.get("root", "-"), ident.get("source", "-")))
        if dev.strip():
            g.check("recordings volume mounted", True, dev.strip(), warn=False)

        code, free = g.sh("df -BG --output=avail %s | tail -1" % data_dir)
        free_gb = int((free.strip() or "0").rstrip("G").split()[0] or 0) if free.strip() else 0
        g.check("disk free", free_gb >= 20, "%d GB" % free_gb)

        backup_result = None
        max_age_ms = None
        if args.backup or args.require_fresh_backup:
            try:
                max_age_ms = pre_deploy_backup_max_age_ms(args.pre_backup_max_age_min)
            except ValueError as exc:
                g.check("backup freshness window", False, str(exc)[:160])
        if args.backup and max_age_ms is not None:
            backup_result = pre_backup_check(g, data_dir, max_age_ms=max_age_ms)
        if args.require_fresh_backup and max_age_ms is not None:
            checked = pre_backup_freshness_check(g, data_dir, max_age_ms=max_age_ms)
            if backup_result is None:
                backup_result = checked

        # The image id cannot serve as the identity of a deployment (a save/load
        # round trip can produce a different config digest for identical layers),
        # so record the binary that is actually running.
        code, sha = g.docker("exec %s sha256sum /opt/kanjia/kanjiad" % args.container)
        prev_sha = sha.split()[0] if sha.split() else ""

        baseline = {
            "at": int(time.time()), "data_dir": data_dir, "db": db,
            "prev_tag": prev_tag, "prev_image": img, "prev_binary_sha": prev_sha,
            "backup": ({"id": backup_result.get("backup_id") or backup_result.get("set"),
                        "skipped": bool(backup_result.get("skipped")),
                        "code": backup_result.get("code"),
                        "fresh": bool(backup_result.get("fresh")),
                        "restore_ready": backup_result.get("restore_ready"),
                        "age_ms": backup_result.get("age_ms"),
                        "max_age_ms": max_age_ms}
                       if isinstance(backup_result, dict) and backup_result.get("ok") else None),
            "counts": {k: probe.get(k) for k in
                       ("cameras", "lenses", "segments", "events", "persons", "faces", "labels")},
            "storage_identity": ident,
        }
        with open(args.baseline, "w", encoding="utf-8") as fh:
            json.dump(baseline, fh, ensure_ascii=False, indent=1)
        print("baseline -> %s" % args.baseline)

    else:
        base = {}
        if os.path.exists(args.baseline):
            try:
                base = json.load(open(args.baseline, encoding="utf-8"))
            except Exception:
                base = {}
        g.check("baseline present", bool(base), args.baseline)

        code, ver = g.docker("exec %s /opt/kanjia/kanjiad -version 2>/dev/null | head -1" % args.container)
        ver = ver.strip()
        g.check("running version", (not args.expect_version) or args.expect_version in ver, ver or "(no output)")

        code, status = g.docker("inspect -f '{{.State.Status}} restarts={{.RestartCount}}' %s" % args.container)
        g.check("container up", "running" in status, status)
        code, restarts = g.docker("inspect -f '{{.RestartCount}}' %s" % args.container)
        try:
            rc = int(restarts.strip() or "0")
        except ValueError:
            rc = 0
        g.check("no unexpected restart", rc == 0, "restarts=%d" % rc, warn=rc > 0)

        code, started = g.docker("inspect -f '{{.State.StartedAt}}' %s" % args.container)
        code, logs = g.docker("logs --since %s %s 2>&1 | head -400"
                              % (log_since_arg(started), args.container))
        g.check("no empty-db bootstrap", "first administrator created" not in logs,
                "found 'first administrator created'" if "first administrator created" in logs else "clean")
        g.check("data dir as configured", data_dir in logs or code != 0, data_dir)
        g.check("face model loaded", "model loaded" in logs or "model disabled" in logs,
                "present" if "model loaded" in logs else "not in the last 10m of logs")

        probe = g.json_probe(db)
        g.check("database integrity", probe.get("integrity") == "ok", probe.get("integrity", "") or probe.get("error", ""))
        counts = {k: probe.get(k) for k in
                  ("cameras", "lenses", "segments", "events", "persons", "faces", "labels")}
        before = base.get("counts", {})
        for k in ("cameras", "persons", "faces", "labels"):
            if k in before and before[k] is not None:
                g.check("%s preserved" % k, (counts.get(k) or 0) >= before[k],
                        "%s -> %s" % (before[k], counts.get(k)))
        g.check("segments still indexed", (counts.get("segments") or 0) > 0, str(counts.get("segments")))

        check_recording(g, probe)

        if args.expect_binary_sha:
            code, sha = g.docker("exec %s sha256sum /opt/kanjia/kanjiad" % args.container)
            got = sha.split()[0] if sha.split() else ""
            g.check("running binary matches the release asset",
                    got.lower() == args.expect_binary_sha.lower(),
                    got[:16] or "(no output)")

        code, errs = g.docker("logs --since 10m %s 2>&1 | grep -c 'level=ERROR' || true" % args.container)
        g.check("no new ERROR lines", (errs.strip() or "0") == "0", "count=%s" % (errs.strip() or "0"),
                warn=errs.strip() not in ("0", ""))

    g.api_cleanup()
    print("== %s: %d failure(s) ==" % (args.mode, len(g.failures)))
    for f in g.failures:
        print("  failed:", f)
    return 1 if g.failures else 0


if __name__ == "__main__":
    raise SystemExit(main())
