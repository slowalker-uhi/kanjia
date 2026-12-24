#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Bounded, allowlisted production housekeeping for Kanjia.

Runs on the production host (root), not inside the app container. Subcommands:

  inventory                 read-only facts (JSON to stdout)
  plan                      build an immutable, allowlisted cleanup plan (dry run)
  apply <plan_id>           re-validate the plan, then delete only listed items
  verify                    re-inventory and write the redacted UI summary
  backup                    create one consistent backup set (DB + config + manifest)
  status                    write the redacted summary from a fresh inventory
  record-deploy ...         record the verified current/rollback image pair

Safety rules (Round 63 hardening):
  * Every query (docker / statvfs / dir walk / DB) fails closed: an incomplete
    inventory never produces a cleanup plan and never reports status "ok".
  * A backup set is valid only after its real files are verified: exact file
    set, regular non-symlink files, byte sizes, SHA-256 of DB and config,
    SQLite integrity_check and a readable manifest. A manifest alone is not
    proof of a recovery point.
  * Images: only `kanjia:<tag>` images, never the running image, never the
    recorded rollback image, never images referenced by any container (running
    or stopped); when the rollback image is unknown no image is deleted.
    `docker rmi` by exact image ID without -f.
  * Backups: only manifest-backed automatic sets beyond the retention count
    (default 3), older than 30 days, or beyond the byte cap; never pinned,
    never the newest valid set, never a set matching current/rollback image,
    never legacy single-file DB backups.
  * Temp tars: only /tmp/kanjia-image-v*.tar regular files older than 24h that
    are not the running tag; symlinks and other paths are ignored.
  * apply re-validates every item against a fresh plan under an exclusive lock
    before deleting; a plan that is no longer reproducible is rejected whole.
"""
import argparse
import datetime as dt
import hashlib
import json
import os
import shutil
import sqlite3
import stat
import subprocess
import sys
import time

ROOT = os.environ.get("KANJIA_HK_ROOT", "/vol5/1000/kanjia")
DATA = os.path.join(ROOT, "data")
DB = os.path.join(DATA, "kanjia.db")
CONFIG = os.path.join(ROOT, "config.yaml")
BACKUPS = os.path.join(ROOT, "backups")
AUTOBACK = os.path.join(BACKUPS, "auto")
STATE = os.path.join(ROOT, "maintenance", "housekeeping")
SUMMARY = os.path.join(ROOT, "maintenance", "housekeeping-summary.json")
LOCK = os.path.join(STATE, "lock")
DEPLOY_STATE = os.path.join(STATE, "rollback.json")
PLAN_TTL_MS = 10 * 60 * 1000
AUTO_BACKUP_MAX = 3
AUTO_BACKUP_MAX_AGE_DAYS = 30
AUTO_BACKUP_MAX_BYTES = 6 << 30
TAR_MIN_AGE_S = 24 * 3600
SCHEMA_VERSION = 1
MANIFEST_MAX_BYTES = 1 << 20

USAGE_PARTS = [
    ("recordings", os.path.join(DATA, "recordings")),
    ("clips", os.path.join(DATA, "clips")),
    ("thumbs", os.path.join(DATA, "thumbs")),
    ("database", os.path.join(DATA, "kanjia.db")),
    ("cache", os.path.join(DATA, "cache")),
    ("backups", BACKUPS),
    ("models", os.path.join(ROOT, "models")),
    ("logs", os.path.join(ROOT, "logs")),
    ("docker", os.path.join(ROOT, "docker")),
]


class HkError(Exception):
    """A read/validation step failed; callers must fail closed."""


def now_ms():
    return int(time.time() * 1000)


def run(cmd, timeout=60):
    try:
        p = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
        return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")
    except Exception as e:  # noqa: BLE001
        return 127, "", str(e)


def run_ok(cmd, timeout=60, what=""):
    rc, out, err = run(cmd, timeout)
    if rc != 0:
        raise HkError("%s failed (rc=%d): %s" % (what or cmd[0], rc, (err or out).strip()[:200]))
    return out


def dir_size(path):
    """Returns (bytes, ok). A regular file is its size; a missing path is
    (0, True) only when the caller treats absence as normal. Any walk/stat
    error makes ok False so the caller can mark usage incomplete."""
    total = 0
    try:
        st = os.lstat(path)
        if stat.S_ISREG(st.st_mode):
            return st.st_size, True
        if stat.S_ISLNK(st.st_mode) or not stat.S_ISDIR(st.st_mode):
            return 0, True
        for base, dirs, files in os.walk(path, onerror=lambda e: (_ for _ in ()).throw(e)):
            dirs[:] = [d for d in dirs if not os.path.islink(os.path.join(base, d))]
            for f in files:
                try:
                    st = os.lstat(os.path.join(base, f))
                except OSError:
                    return total, False
                if stat.S_ISREG(st.st_mode):
                    total += st.st_size
    except FileNotFoundError:
        return 0, True
    except OSError:
        return total, False
    return total, True


def sha256_file(path, limit=None):
    h = hashlib.sha256()
    n = 0
    with open(path, "rb") as f:
        while True:
            b = f.read(1 << 20)
            if not b:
                break
            h.update(b)
            n += len(b)
            if limit and n >= limit:
                break
    return h.hexdigest()


def docker_images():
    out = run_ok(["docker", "images", "--format", "{{.Repository}}\t{{.Tag}}\t{{.ID}}\t{{.Size}}\t{{.CreatedAt}}"], 30, "docker images")
    rows = []
    for line in out.splitlines():
        parts = line.split("\t")
        if len(parts) < 5 or parts[0] != "kanjia":
            continue
        rows.append({"tag": parts[1], "id": parts[2], "size": parts[3], "created": parts[4]})
    return rows


def docker_containers():
    out = run_ok(["docker", "ps", "-a", "--format", "{{.Names}}\t{{.Image}}\t{{.Status}}"], 30, "docker ps")
    rows = []
    for line in out.splitlines():
        parts = line.split("\t")
        if len(parts) >= 3:
            rows.append({"name": parts[0], "image": parts[1], "status": parts[2]})
    return rows


def container_image():
    out = run_ok(["docker", "inspect", "kanjia", "--format", "{{.Config.Image}}\t{{.Image}}"], 30, "docker inspect kanjia")
    parts = out.strip().split("\t")
    if len(parts) < 2 or not parts[1]:
        raise HkError("kanjia container image unknown")
    return {"tag": parts[0], "image": parts[1]}


def image_identity(ref):
    rc, out, _ = run(["docker", "image", "inspect", ref, "--format", "{{.Id}}"], 30)
    if rc != 0:
        return ""
    return out.strip()


def container_refs():
    """Every image ID currently referenced by any container (running or not)."""
    out = run_ok(["docker", "ps", "-aq"], 30, "docker ps -aq")
    ids = [x for x in out.split() if x]
    if not ids:
        return set()
    out = run_ok(["docker", "inspect", "--format", "{{.Image}}", *ids], 30, "docker inspect containers")
    refs = set()
    for line in out.splitlines():
        line = line.strip()
        if line:
            refs.add(line)
    return refs


def read_deploy_state():
    try:
        st = os.lstat(DEPLOY_STATE)
    except OSError:
        return None
    if st.st_mode & stat.S_IFMT(st.st_mode) != stat.S_IFREG or st.st_size > 64 << 10:
        return None
    try:
        m = json.load(open(DEPLOY_STATE, encoding="utf-8"))
    except Exception:  # noqa: BLE001
        return None
    cur = m.get("current") or {}
    rb = m.get("rollback") or {}
    if not (isinstance(cur.get("id"), str) and cur.get("id") and isinstance(rb.get("id"), str) and rb.get("id")):
        return None
    return m


def legacy_backups():
    rows = []
    try:
        for name in sorted(os.listdir(BACKUPS)):
            p = os.path.join(BACKUPS, name)
            if not os.path.isfile(p) or os.path.islink(p):
                continue
            if not (name.startswith("kanjia-") and name.endswith(".db")):
                continue
            st = os.lstat(p)
            rows.append({"name": name, "bytes": st.st_size, "mtime_ms": int(st.st_mtime * 1000)})
    except OSError:
        pass
    return rows


def _verify_backup_set(d, name):
    """Full verification of one automatic backup set. Returns (valid, reason, manifest)."""
    mp = os.path.join(d, "manifest.json")
    try:
        st = os.lstat(mp)
    except OSError:
        return False, "manifest missing", None
    if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode) or st.st_size > MANIFEST_MAX_BYTES:
        return False, "manifest not a bounded regular file", None
    try:
        m = json.load(open(mp, encoding="utf-8"))
    except Exception:  # noqa: BLE001
        return False, "manifest invalid", None
    if not isinstance(m, dict):
        return False, "manifest invalid", None
    if m.get("schema_version") != 1:
        return False, "manifest schema", m
    if m.get("backup_id") != name:
        return False, "manifest id mismatch", m
    if not isinstance(m.get("created_at_ms"), int) or m["created_at_ms"] <= 0:
        return False, "manifest created_at", m
    if not isinstance(m.get("tag"), str) or not (m["tag"].startswith("v") or m["tag"].startswith("kanjia:v")):
        return False, "manifest tag", m
    if not isinstance(m.get("image_id"), str) or len(m["image_id"]) < 12:
        return False, "manifest image", m
    if not isinstance(m.get("pinned"), bool) or not isinstance(m.get("auto"), bool):
        return False, "manifest flags", m
    if m.get("auto") is not True:
        return False, "not an automatic set", m
    dbp = os.path.join(d, "kanjia.db")
    cfgp = os.path.join(d, "config.yaml")
    for p in (dbp, cfgp):
        try:
            s = os.lstat(p)
        except OSError:
            return False, "missing %s" % os.path.basename(p), m
        if stat.S_ISLNK(s.st_mode) or not stat.S_ISREG(s.st_mode) or s.st_size <= 0:
            return False, "bad file %s" % os.path.basename(p), m
    if not isinstance(m.get("db_bytes"), int) or m["db_bytes"] != os.path.getsize(dbp):
        return False, "db size mismatch", m
    if not isinstance(m.get("db_sha256"), str) or sha256_file(dbp) != m["db_sha256"]:
        return False, "db sha256 mismatch", m
    if not isinstance(m.get("config_sha256"), str) or len(m["config_sha256"]) != 64:
        return False, "config sha256 missing", m
    if sha256_file(cfgp) != m["config_sha256"]:
        return False, "config sha256 mismatch", m
    try:
        # immutable=1: verifying a backup set must never create -wal/-shm
        # sidecars inside the set (KJ-R63-001 follow-up).
        con = sqlite3.connect("file:%s?mode=ro&immutable=1" % dbp, uri=True, timeout=20)
        try:
            row = con.execute("PRAGMA integrity_check").fetchone()
            if not row or row[0] != "ok":
                return False, "db integrity_check failed", m
        finally:
            con.close()
    except Exception:  # noqa: BLE001
        return False, "db unreadable", m
    try:
        for f in os.listdir(d):
            if f in ("manifest.json", "kanjia.db", "config.yaml"):
                continue
            if f in ("kanjia.db-wal", "kanjia.db-shm"):
                # Empty WAL + shm are harmless SQLite sidecars; a non-empty WAL
                # means the snapshot is not self-contained.
                if f.endswith("-wal") and os.path.getsize(os.path.join(d, f)) > 0:
                    return False, "unexpected non-empty wal in set", m
                continue
            return False, "unexpected file in set", m
    except OSError:
        return False, "set unreadable", m
    return True, "", m


def backup_sets():
    rows = []
    if not os.path.isdir(AUTOBACK):
        return rows
    for name in sorted(os.listdir(AUTOBACK)):
        d = os.path.join(AUTOBACK, name)
        if os.path.islink(d) or not os.path.isdir(d):
            continue
        valid, reason, m = _verify_backup_set(d, name)
        m = m or {}
        b, _ = dir_size(d)
        rows.append({
            "id": name, "valid": valid, "reason": reason, "bytes": b,
            "created_at_ms": m.get("created_at_ms") or 0,
            "tag": m.get("tag") or "", "pinned": bool(m.get("pinned")),
            "auto": bool(m.get("auto")),
            "db_sha256": m.get("db_sha256") or "", "image_id": m.get("image_id") or "",
        })
    return rows


def temp_tars():
    rows = []
    try:
        for name in sorted(os.listdir("/tmp")):
            if not (name.startswith("kanjia-image-") and name.endswith(".tar")):
                continue
            p = os.path.join("/tmp", name)
            st = os.lstat(p)
            if not stat.S_ISREG(st.st_mode) or stat.S_ISLNK(st.st_mode):
                continue
            if st.st_uid not in (0, os.getuid()):
                continue
            rows.append({"name": name, "path": p, "bytes": st.st_size, "mtime_ms": int(st.st_mtime * 1000)})
    except OSError:
        pass
    return rows


def current_env_tag():
    envp = os.path.join(ROOT, "docker", ".env")
    try:
        for line in open(envp, encoding="utf-8"):
            if line.strip().startswith("KANJIA_TAG="):
                return line.strip().split("=", 1)[1].strip()
    except OSError:
        pass
    return ""


def inventory():
    errors = []
    try:
        st = os.statvfs(ROOT)
        total = st.f_blocks * st.f_frsize
        free = st.f_bavail * st.f_frsize
        used = total - st.f_bfree * st.f_frsize
        vol_ok = True
    except OSError as e:
        total = free = used = 0
        vol_ok = False
        errors.append("statvfs: %s" % e)
    parts = []
    known = 0
    complete = vol_ok
    for key, path in USAGE_PARTS:
        b, ok = dir_size(path)
        if not ok:
            complete = False
            errors.append("dir_size %s" % key)
        known += b
        parts.append({"key": key, "bytes": b, "ok": ok})
    # DB WAL/SHM are separate files next to the DB and must be counted.
    for extra in ("kanjia.db-wal", "kanjia.db-shm"):
        try:
            st = os.lstat(os.path.join(DATA, extra))
            if stat.S_ISREG(st.st_mode):
                known += st.st_size
                for p in parts:
                    if p["key"] == "database":
                        p["bytes"] += st.st_size
        except OSError:
            pass
    other = 0
    try:
        for name in os.listdir(DATA):
            if name in ("recordings", "clips", "thumbs", "cache", "kanjia.db", "kanjia.db-wal", "kanjia.db-shm"):
                continue
            b, ok = dir_size(os.path.join(DATA, name))
            if not ok:
                complete = False
                errors.append("dir_size other")
            other += b
    except OSError as e:
        complete = False
        errors.append("list data: %s" % e)
    parts.append({"key": "other", "bytes": other, "ok": True})
    known += other

    try:
        imgs = docker_images()
        containers = docker_containers()
        cur = container_image()
        refs = container_refs()
    except HkError as e:
        errors.append(str(e))
        return {"schema_version": SCHEMA_VERSION, "generated_at_ms": now_ms(), "root": ROOT,
                "complete": False, "errors": errors,
                "volume": {"total_bytes": 0, "used_bytes": 0, "free_bytes": 0, "mount": "unknown"},
                "project_usage": {"total_bytes": known, "complete": False, "parts": parts},
                "images": {"kanjia_count": 0, "total_bytes": 0, "current_tag": "", "current_id": "",
                           "rollback_tag": "", "rollback_id": "", "rollback_known": False, "list": []},
                "containers": [], "env_tag": "", "log_config": "",
                "backups": {"sets": [], "legacy": [], "auto_max": AUTO_BACKUP_MAX,
                            "max_age_days": AUTO_BACKUP_MAX_AGE_DAYS, "max_bytes": AUTO_BACKUP_MAX_BYTES},
                "temp_tars": [], "lock_present": os.path.exists(LOCK)}
    cur_id = cur["image"]
    cur_short = cur_id.split(":", 1)[-1][:12]
    refs_short = set(x.split(":", 1)[-1][:12] for x in refs)
    others = [i for i in imgs if i["id"][:12] != cur_short and i["id"][:12] not in refs_short]
    state = read_deploy_state()
    rb_id = ""
    rb_tag = ""
    rollback_known = False
    if state:
        sc = (state.get("current") or {}).get("id", "")
        sr = (state.get("rollback") or {}).get("id", "")
        if sc.split(":", 1)[-1][:12] == cur_short:
            for i in imgs:
                if i["id"][:12] == sr.split(":", 1)[-1][:12]:
                    rb_id = i["id"]
                    rb_tag = i["tag"]
                    rollback_known = True
                    break
    rollback = {"id": rb_id, "tag": rb_tag} if rollback_known else None

    rc, mount_out, _ = run(["findmnt", "-n", "-o", "SOURCE,FSTYPE", "-T", ROOT], 15)
    rc2, log_out, _ = run(["docker", "inspect", "kanjia", "--format", "{{.HostConfig.LogConfig.Type}} {{json .HostConfig.LogConfig.Config}}"], 15)
    if rc != 0:
        errors.append("findmnt")
    if rc2 != 0:
        errors.append("docker inspect log config")
    if errors:
        complete = False

    return {
        "schema_version": SCHEMA_VERSION,
        "generated_at_ms": now_ms(),
        "root": ROOT,
        "complete": complete,
        "errors": errors,
        "volume": {"total_bytes": total, "used_bytes": used, "free_bytes": free,
                   "mount": mount_out.strip() if rc == 0 else "unknown"},
        "project_usage": {"total_bytes": known, "complete": complete, "parts": parts},
        "images": {
            "kanjia_count": len(imgs),
            "total_bytes": sum(parse_size(i["size"]) for i in imgs),
            "current_tag": cur["tag"],
            "current_id": cur_id,
            "rollback_tag": (rollback or {}).get("tag", ""),
            "rollback_id": (rollback or {}).get("id", ""),
            "rollback_known": rollback_known,
            "list": [{"tag": i["tag"], "id": i["id"], "size": i["size"], "created": i["created"],
                      "current": i["id"][:12] == cur_short, "rollback": bool(rollback and i["id"][:12] == rollback["id"][:12]),
                      "container_ref": i["id"][:12] in refs_short} for i in imgs],
        },
        "containers": containers,
        "env_tag": current_env_tag(),
        "log_config": log_out.strip() if rc2 == 0 else "",
        "backups": {
            "sets": backup_sets(),
            "legacy": legacy_backups(),
            "auto_max": AUTO_BACKUP_MAX,
            "max_age_days": AUTO_BACKUP_MAX_AGE_DAYS,
            "max_bytes": AUTO_BACKUP_MAX_BYTES,
        },
        "temp_tars": temp_tars(),
        "lock_present": os.path.exists(LOCK),
    }


def parse_size(s):
    try:
        s = s.strip()
        mult = 1
        if s.endswith("GB"):
            mult, s = 1 << 30, s[:-2]
        elif s.endswith("MB"):
            mult, s = 1 << 20, s[:-2]
        elif s.endswith("kB"):
            mult, s = 1 << 10, s[:-2]
        elif s.endswith("B"):
            s = s[:-1]
        return int(float(s) * mult)
    except Exception:  # noqa: BLE001
        return 0


def build_plan(inv):
    if not inv.get("complete"):
        raise HkError("inventory incomplete: " + "; ".join(inv.get("errors") or []))
    items = []
    now = inv["generated_at_ms"]
    cur_id = inv["images"]["current_id"]
    rb_id = inv["images"]["rollback_id"]
    rb_known = inv["images"]["rollback_known"]
    protected = set()
    for img in inv["images"]["list"]:
        sid = img["id"][:12]
        if img["current"] or img["rollback"] or img["container_ref"]:
            protected.add(sid)
            continue
        if not rb_known:
            # Without a verified rollback record no image is provably safe.
            protected.add(sid)
            continue
        items.append({"kind": "image", "id": img["id"], "tag": img["tag"], "bytes": parse_size(img["size"]),
                      "reason": "kanjia image not current/rollback and not referenced by any container"})

    sets = [s for s in inv["backups"]["sets"] if s.get("valid") and not s.get("pinned")]
    sets.sort(key=lambda s: s.get("created_at_ms") or 0, reverse=True)
    protected_backup = set()
    for i, s in enumerate(sets):
        age_days = (now - (s.get("created_at_ms") or 0)) / 86400000.0
        img_match = s.get("image_id", "")[:12] in (cur_id[:12], rb_id[:12]) if rb_id else False
        if i == 0 or img_match or age_days <= AUTO_BACKUP_MAX_AGE_DAYS and i < AUTO_BACKUP_MAX:
            protected_backup.add(s["id"])
    kept_bytes = sum(s["bytes"] for s in sets if s["id"] in protected_backup)
    for i, s in enumerate(sets):
        if s["id"] in protected_backup:
            continue
        age_days = (now - (s.get("created_at_ms") or 0)) / 86400000.0
        over_count = i >= AUTO_BACKUP_MAX
        over_age = age_days > AUTO_BACKUP_MAX_AGE_DAYS
        over_bytes = kept_bytes + s["bytes"] > AUTO_BACKUP_MAX_BYTES
        if not (over_count or over_age or over_bytes):
            protected_backup.add(s["id"])
            kept_bytes += s["bytes"]
            continue
        items.append({"kind": "backup_set", "id": s["id"], "bytes": s["bytes"], "created_at_ms": s.get("created_at_ms") or 0,
                      "reason": "auto backup beyond retention (count=%d age=%.1fd bytes=%d)" % (AUTO_BACKUP_MAX, age_days, AUTO_BACKUP_MAX_BYTES)})

    cur_tag = inv["images"]["current_tag"].split(":", 1)[-1]
    for t in inv["temp_tars"]:
        if t["name"] == "kanjia-image-%s.tar" % cur_tag:
            continue
        if now - t["mtime_ms"] < TAR_MIN_AGE_S * 1000:
            continue
        items.append({"kind": "temp_tar", "id": t["path"], "bytes": t["bytes"], "mtime_ms": t["mtime_ms"],
                      "reason": "stale deployment tar in /tmp (>24h, not current tag)"})
    return {
        "schema_version": SCHEMA_VERSION,
        "plan_id": "hk-%d" % now,
        "created_at_ms": now,
        "expires_at_ms": now + PLAN_TTL_MS,
        "root": ROOT,
        "current_image": cur_id,
        "rollback_image": rb_id,
        "rollback_known": rb_known,
        "protected_images": sorted(protected),
        "protected_backups": sorted(protected_backup),
        "items": items,
        "totals": {"count": len(items), "bytes": sum(i["bytes"] for i in items)},
    }


def load_json(path, default=None):
    try:
        return json.load(open(path, encoding="utf-8"))
    except Exception:  # noqa: BLE001
        return default


def save_json_atomic(path, obj, mode=0o644):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = path + ".tmp.%d" % os.getpid()
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(obj, f, ensure_ascii=False, indent=1, sort_keys=True)
        f.flush()
        os.fsync(f.fileno())
    os.chmod(tmp, mode)
    os.replace(tmp, path)
    try:
        dfd = os.open(os.path.dirname(path), os.O_RDONLY)
        os.fsync(dfd)
        os.close(dfd)
    except OSError:
        pass


def write_summary(inv, last_cleanup=None, plan=None):
    sets = inv["backups"]["sets"]
    valid_sets = [s for s in sets if s.get("valid")]
    legacy = inv["backups"]["legacy"]
    status = "ok" if inv.get("complete") and inv["images"].get("rollback_known") and inv["images"].get("current_id") else "partial"
    summary = {
        "schema_version": SCHEMA_VERSION,
        "generated_at_ms": now_ms(),
        "status": status,
        "errors": inv.get("errors") or [],
        "volume": {k: inv["volume"][k] for k in ("total_bytes", "used_bytes", "free_bytes")},
        "project_usage": {"total_bytes": inv["project_usage"]["total_bytes"],
                          "complete": inv["project_usage"]["complete"],
                          "parts": inv["project_usage"]["parts"]},
        "images": {"kanjia_count": inv["images"]["kanjia_count"],
                   "total_bytes": inv["images"]["total_bytes"],
                   "current_tag": inv["images"]["current_tag"].split(":", 1)[-1],
                   "rollback_tag": inv["images"]["rollback_tag"].split(":", 1)[-1],
                   "rollback_known": inv["images"]["rollback_known"]},
        "backups": {"auto_sets": len(valid_sets), "auto_max": AUTO_BACKUP_MAX,
                    "max_age_days": AUTO_BACKUP_MAX_AGE_DAYS,
                    "total_bytes": sum(s["bytes"] for s in valid_sets) + sum(l["bytes"] for l in legacy),
                    "legacy_files": len(legacy), "legacy_bytes": sum(l["bytes"] for l in legacy),
                    "pinned": sum(1 for s in sets if s.get("pinned")),
                    "valid_bytes": sum(s["bytes"] for s in valid_sets),
                    "invalid_sets": sum(1 for s in sets if not s.get("valid"))},
        "last_cleanup": last_cleanup or {},
        "safe_cleanable_bytes": (plan or {}).get("totals", {}).get("bytes", 0) if plan else None,
    }
    save_json_atomic(SUMMARY, summary)
    return summary


def lock_owner_alive(path):
    try:
        m = json.load(open(path, encoding="utf-8"))
        pid = int(m.get("pid") or 0)
        if pid <= 0:
            return False
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except Exception:  # noqa: BLE001
        return False


def take_lock():
    os.makedirs(STATE, exist_ok=True)
    for _ in range(2):
        try:
            fd = os.open(LOCK, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        except FileExistsError:
            if lock_owner_alive(LOCK):
                return None
            try:
                os.unlink(LOCK)
            except OSError:
                return None
            continue
        os.write(fd, json.dumps({"pid": os.getpid(), "at_ms": now_ms()}).encode())
        os.fsync(fd)
        return fd
    return None


def release_lock(fd):
    try:
        os.close(fd)
    except OSError:
        pass
    try:
        os.unlink(LOCK)
    except OSError:
        pass


def cmd_inventory(args):
    inv = inventory()
    print(json.dumps(inv, ensure_ascii=False, indent=1, sort_keys=True))
    return 0 if inv.get("complete") else 10


def cmd_plan(args):
    try:
        inv = inventory()
        plan = build_plan(inv)
    except HkError as e:
        print(json.dumps({"ok": False, "error": str(e)}, ensure_ascii=False))
        return 9
    os.makedirs(STATE, exist_ok=True)
    save_json_atomic(os.path.join(STATE, "plan-%s.json" % plan["plan_id"]), plan, 0o600)
    save_json_atomic(os.path.join(STATE, "last-plan.json"), plan, 0o600)
    print(json.dumps({"ok": True, "plan": plan}, ensure_ascii=False, indent=1, sort_keys=True))
    return 0


def validate_item(item, inv, plan):
    kind = item.get("kind")
    if kind == "image":
        for img in inv["images"]["list"]:
            if img["id"] == item["id"]:
                if img["current"] or img["rollback"] or img["container_ref"]:
                    return False, "image became protected"
                if not inv["images"]["rollback_known"]:
                    return False, "rollback image unknown"
                for p in plan["items"]:
                    if p["kind"] == "image" and p["id"] == item["id"]:
                        return True, ""
                return False, "image no longer eligible"
        return False, "image no longer present"
    if kind == "backup_set":
        for s in inv["backups"]["sets"]:
            if s["id"] == item["id"]:
                if not s.get("valid") or s.get("pinned"):
                    return False, "backup set protected/invalid"
                if s["id"] in plan.get("protected_backups", []):
                    return False, "backup set now protected"
                for p in plan["items"]:
                    if p["kind"] == "backup_set" and p["id"] == item["id"]:
                        return True, ""
                return False, "backup set no longer eligible"
        return False, "backup set no longer present"
    if kind == "temp_tar":
        p = item.get("id", "")
        if not p.startswith("/tmp/kanjia-image-") or not p.endswith(".tar"):
            return False, "path outside allowlist"
        try:
            st = os.lstat(p)
        except OSError:
            return False, "missing"
        if not stat.S_ISREG(st.st_mode) or stat.S_ISLNK(st.st_mode):
            return False, "not a regular file"
        cur_tag = inv["images"]["current_tag"].split(":", 1)[-1]
        if cur_tag and p.endswith("kanjia-image-%s.tar" % cur_tag):
            return False, "current deployment tar"
        for q in plan["items"]:
            if q["kind"] == "temp_tar" and q["id"] == p:
                return True, ""
        return False, "tar no longer eligible"
    return False, "unknown kind"


def cmd_apply(args):
    fd = take_lock()
    if fd is None:
        print(json.dumps({"ok": False, "error": "lock busy"}))
        return 3
    try:
        plan = load_json(os.path.join(STATE, "plan-%s.json" % args.plan_id))
        if not plan or plan.get("schema_version") != SCHEMA_VERSION or plan.get("root") != ROOT:
            print(json.dumps({"ok": False, "error": "plan not found or invalid"}))
            return 4
        now = now_ms()
        if now > plan.get("expires_at_ms", 0):
            print(json.dumps({"ok": False, "error": "plan expired"}))
            return 5
        try:
            inv = inventory()
            fresh = build_plan(inv)
        except HkError as e:
            print(json.dumps({"ok": False, "error": str(e)}))
            return 9
        if inv["images"]["current_id"] != plan.get("current_image") or inv["images"]["rollback_id"] != plan.get("rollback_image"):
            print(json.dumps({"ok": False, "error": "current/rollback image changed since plan"}))
            return 6
        results = []
        freed = 0
        counts = {"image": 0, "backup_set": 0, "temp_tar": 0}
        for item in plan.get("items", []):
            ok, why = validate_item(item, inv, fresh)
            if not ok:
                results.append({"kind": item.get("kind"), "id": item.get("id"), "ok": False, "reason": why})
                continue
            try:
                if item["kind"] == "image":
                    rc, out, err = run(["docker", "rmi", item["id"]], 120)
                    ok = rc == 0
                    why = "" if ok else (err.strip()[:200] or "docker rmi failed")
                elif item["kind"] == "backup_set":
                    d = os.path.join(AUTOBACK, item["id"])
                    if os.path.islink(d) or not os.path.isdir(d) or os.path.dirname(os.path.realpath(d)) != os.path.realpath(AUTOBACK):
                        ok, why = False, "path check failed"
                    else:
                        shutil.rmtree(d)
                        ok, why = True, ""
                elif item["kind"] == "temp_tar":
                    os.unlink(item["id"])
                    ok, why = True, ""
                else:
                    ok, why = False, "unknown kind"
            except Exception as e:  # noqa: BLE001
                ok, why = False, str(e)[:200]
            results.append({"kind": item["kind"], "id": item["id"], "ok": ok, "reason": why,
                            "bytes": item.get("bytes", 0)})
            if ok:
                freed += item.get("bytes", 0)
                counts[item["kind"]] = counts.get(item["kind"], 0) + 1
        after = inventory()
        last_cleanup = {"at_ms": now_ms(), "result": "ok" if all(r["ok"] for r in results) else "partial",
                        "freed_bytes": freed, "removed_images": counts["image"],
                        "removed_backups": counts["backup_set"], "removed_tars": counts["temp_tar"]}
        write_summary(after, last_cleanup)
        record = {"schema_version": SCHEMA_VERSION, "plan_id": plan["plan_id"], "applied_at_ms": now_ms(),
                  "results": results, "last_cleanup": last_cleanup, "before": inv["generated_at_ms"]}
        save_json_atomic(os.path.join(STATE, "last-apply.json"), record, 0o600)
        print(json.dumps(record, ensure_ascii=False, indent=1, sort_keys=True))
        return 0 if all(r["ok"] for r in results) else 7
    finally:
        release_lock(fd)


def cmd_verify(args):
    inv = inventory()
    last = load_json(os.path.join(STATE, "last-apply.json"), {})
    summary = write_summary(inv, last.get("last_cleanup") or {})
    ok = bool(inv["images"]["current_id"]) and bool(inv["images"]["rollback_known"])
    print(json.dumps({"ok": ok, "summary": summary}, ensure_ascii=False, indent=1, sort_keys=True))
    return 0 if ok else 8


def cmd_backup(args):
    fd = take_lock()
    if fd is None:
        print(json.dumps({"ok": False, "error": "lock busy"}))
        return 3
    try:
        os.makedirs(AUTOBACK, exist_ok=True)
        cur = container_image()
        img = image_identity(cur["tag"]) or cur["image"]
        if not img:
            print(json.dumps({"ok": False, "error": "no running image"}))
            return 4
        for s in backup_sets():
            if s.get("valid") and s.get("image_id") == img:
                print(json.dumps({"ok": True, "skipped": True, "reason": "verified backup set already exists for this image", "set": s["id"]}))
                return 0
        if not os.path.isfile(DB):
            print(json.dumps({"ok": False, "error": "database missing"}))
            return 5
        ts = dt.datetime.now().strftime("%Y%m%d-%H%M%S")
        bid = "bk-%s-%s" % (ts, (cur["tag"] or "unknown").split(":")[-1].replace("/", "_"))
        d = os.path.join(AUTOBACK, bid)
        tmpd = d + ".tmp-%d" % os.getpid()
        os.makedirs(tmpd, mode=0o700)
        try:
            dbcopy = os.path.join(tmpd, "kanjia.db")
            src = sqlite3.connect("file:%s?mode=ro" % DB, uri=True, timeout=20)
            dst = sqlite3.connect(dbcopy)
            src.backup(dst)
            dst.close()
            src.close()
            chk = sqlite3.connect("file:%s?mode=ro&immutable=1" % dbcopy, uri=True)
            row = chk.execute("PRAGMA integrity_check").fetchone()
            chk.close()
            for ext in ("-wal", "-shm"):
                try:
                    os.remove(dbcopy + ext)
                except OSError:
                    pass
            if not row or row[0] != "ok":
                raise RuntimeError("integrity_check failed: %r" % (row,))
            os.chmod(dbcopy, 0o600)
            cfgcopy = os.path.join(tmpd, "config.yaml")
            if os.path.isfile(CONFIG):
                shutil.copyfile(CONFIG, cfgcopy)
                os.chmod(cfgcopy, 0o600)
            for f in (dbcopy, cfgcopy):
                if os.path.isfile(f):
                    fh = os.open(f, os.O_RDONLY)
                    os.fsync(fh)
                    os.close(fh)
            manifest = {
                "schema_version": 1,
                "backup_id": bid,
                "created_at_ms": now_ms(),
                "tag": cur["tag"],
                "image_id": img,
                "db_sha256": sha256_file(dbcopy),
                "db_bytes": os.path.getsize(dbcopy),
                "config_sha256": sha256_file(cfgcopy) if os.path.isfile(cfgcopy) else "",
                "integrity_check": "ok",
                "auto": True,
                "pinned": False,
                "restore": "stop kanjia; copy kanjia.db over data/kanjia.db (remove -wal/-shm); restore config.yaml; docker compose up -d --no-build with the matching image tag",
            }
            save_json_atomic(os.path.join(tmpd, "manifest.json"), manifest, 0o600)
            os.chmod(tmpd, 0o700)
            os.rename(tmpd, d)
            try:
                dfd = os.open(AUTOBACK, os.O_RDONLY)
                os.fsync(dfd)
                os.close(dfd)
            except OSError:
                pass
            valid, reason, _ = _verify_backup_set(d, bid)
            if not valid:
                print(json.dumps({"ok": False, "error": "backup verification failed: " + reason}))
                return 6
            print(json.dumps({"ok": True, "backup_id": bid, "manifest": manifest}, ensure_ascii=False, indent=1))
            return 0
        except Exception as e:  # noqa: BLE001
            try:
                shutil.rmtree(tmpd)
            except OSError:
                pass
            print(json.dumps({"ok": False, "error": str(e)[:300]}))
            return 6
    finally:
        release_lock(fd)


def cmd_record_deploy(args):
    cur = container_image()
    cur_id = cur["image"]
    if cur_id.split(":", 1)[-1][:12] != args.current_id.split(":", 1)[-1][:12]:
        print(json.dumps({"ok": False, "error": "current image does not match running container"}))
        return 11
    rb = image_identity(args.rollback_id)
    if not rb:
        print(json.dumps({"ok": False, "error": "rollback image not found"}))
        return 12
    if rb.split(":", 1)[-1][:12] == cur_id.split(":", 1)[-1][:12]:
        print(json.dumps({"ok": False, "error": "rollback equals current"}))
        return 13
    save_json_atomic(DEPLOY_STATE, {
        "schema_version": 1, "updated_at_ms": now_ms(),
        "current": {"id": cur_id, "tag": cur["tag"]},
        "rollback": {"id": rb, "tag": args.rollback_tag or ""},
    }, 0o600)
    print(json.dumps({"ok": True, "current": cur_id, "rollback": rb}))
    return 0


def cmd_status(args):
    inv = inventory()
    last = load_json(os.path.join(STATE, "last-apply.json"), {})
    summary = write_summary(inv, last.get("last_cleanup") or {})
    print(json.dumps({"ok": summary["status"] == "ok", "summary": summary}, ensure_ascii=False, indent=1))
    return 0


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    for name in ("inventory", "plan", "verify", "backup", "status"):
        sub.add_parser(name)
    a = sub.add_parser("apply")
    a.add_argument("plan_id")
    rd = sub.add_parser("record-deploy")
    rd.add_argument("--current-id", required=True)
    rd.add_argument("--rollback-id", required=True)
    rd.add_argument("--rollback-tag", default="")
    args = ap.parse_args()
    return {"inventory": cmd_inventory, "plan": cmd_plan, "apply": cmd_apply, "verify": cmd_verify,
            "backup": cmd_backup, "status": cmd_status, "record-deploy": cmd_record_deploy}[args.cmd](args)


if __name__ == "__main__":
    sys.exit(main())
