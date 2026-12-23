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

Safety rules:
  * Never touches recordings, clips, thumbs, faces, events, labels, config.
  * Images: only `kanjia:<tag>` images, never the running image, never a
    rollback candidate, never images referenced by any container; `docker rmi`
    by exact image ID without -f.
  * Backups: only manifest-backed automatic sets beyond the retention count
    (default 3) or older than 30 days, never pinned/manual/unknown; legacy
    single-file DB backups are reported but never deleted.
  * Temp tars: only /tmp/kanjia-image-v*.tar regular files older than 24h that
    are not the running tag; symlinks and other paths are ignored.
  * apply re-validates every item under an exclusive lock before deleting.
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
PLAN_TTL_MS = 10 * 60 * 1000
AUTO_BACKUP_MAX = 3
AUTO_BACKUP_MAX_AGE_DAYS = 30
TAR_MIN_AGE_S = 24 * 3600
SCHEMA_VERSION = 1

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


def now_ms():
    return int(time.time() * 1000)


def run(cmd, timeout=60):
    try:
        p = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
        return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")
    except Exception as e:  # noqa: BLE001
        return 127, "", str(e)


def dir_size(path):
    total = 0
    try:
        st = os.lstat(path)
        if stat.S_ISREG(st.st_mode):
            return st.st_size
        if not stat.S_ISDIR(st.st_mode):
            return 0
        for base, dirs, files in os.walk(path):
            dirs[:] = [d for d in dirs if not os.path.islink(os.path.join(base, d))]
            for f in files:
                try:
                    st = os.lstat(os.path.join(base, f))
                    if stat.S_ISREG(st.st_mode):
                        total += st.st_size
                except OSError:
                    pass
    except OSError:
        return 0
    return total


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
    rc, out, _ = run(["docker", "images", "--format", "{{.Repository}}\t{{.Tag}}\t{{.ID}}\t{{.Size}}\t{{.CreatedAt}}"], 30)
    rows = []
    if rc != 0:
        return rows
    for line in out.splitlines():
        parts = line.split("\t")
        if len(parts) < 5 or parts[0] != "kanjia":
            continue
        rows.append({"tag": parts[1], "id": parts[2], "size": parts[3], "created": parts[4]})
    return rows


def docker_containers():
    rc, out, _ = run(["docker", "ps", "-a", "--format", "{{.Names}}\t{{.Image}}\t{{.Status}}"], 30)
    rows = []
    if rc != 0:
        return rows
    for line in out.splitlines():
        parts = line.split("\t")
        if len(parts) >= 3:
            rows.append({"name": parts[0], "image": parts[1], "status": parts[2]})
    return rows


def container_image():
    rc, out, _ = run(["docker", "inspect", "kanjia", "--format", "{{.Config.Image}}\t{{.Image}}"], 30)
    if rc != 0 or not out.strip():
        return {"tag": "", "image": ""}
    parts = out.strip().split("\t")
    return {"tag": parts[0] if parts else "", "image": parts[1] if len(parts) > 1 else ""}


def image_identity(ref):
    rc, out, _ = run(["docker", "image", "inspect", ref, "--format", "{{.Id}}"], 30)
    if rc != 0:
        return ""
    return out.strip()


def container_refs():
    """Every image ID currently referenced by any container (running or not)."""
    rc, out, _ = run(["docker", "ps", "-aq"], 30)
    ids = [x for x in out.split() if x]
    refs = set()
    if ids:
        rc, out, _ = run(["docker", "inspect", "--format", "{{.Image}}", *ids], 30)
        for line in out.splitlines():
            line = line.strip()
            if line:
                refs.add(line)
    return refs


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


def backup_sets():
    rows = []
    if not os.path.isdir(AUTOBACK):
        return rows
    for name in sorted(os.listdir(AUTOBACK)):
        d = os.path.join(AUTOBACK, name)
        if os.path.islink(d) or not os.path.isdir(d):
            continue
        mp = os.path.join(d, "manifest.json")
        if not os.path.isfile(mp):
            rows.append({"id": name, "valid": False, "reason": "manifest missing", "bytes": dir_size(d)})
            continue
        try:
            m = json.load(open(mp, encoding="utf-8"))
        except Exception:  # noqa: BLE001
            rows.append({"id": name, "valid": False, "reason": "manifest invalid", "bytes": dir_size(d)})
            continue
        ok = (
            m.get("schema_version") == 1
            and isinstance(m.get("created_at_ms"), int)
            and isinstance(m.get("db_sha256"), str) and len(m["db_sha256"]) == 64
            and isinstance(m.get("config_sha256"), str) and len(m["config_sha256"]) == 64
            and isinstance(m.get("tag"), str) and (m.get("tag", "").startswith("v") or m.get("tag", "").startswith("kanjia:v"))
            and isinstance(m.get("image_id"), str) and len(m["image_id"]) > 10
            and isinstance(m.get("pinned"), bool)
        )
        rows.append({
            "id": name, "valid": ok, "reason": "" if ok else "manifest fields",
            "bytes": dir_size(d), "created_at_ms": m.get("created_at_ms") or 0,
            "tag": m.get("tag") or "", "pinned": bool(m.get("pinned")),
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
    st = os.statvfs(ROOT)
    total = st.f_blocks * st.f_frsize
    free = st.f_bavail * st.f_frsize
    used = total - st.f_bfree * st.f_frsize
    parts = []
    known = 0
    for key, path in USAGE_PARTS:
        b = dir_size(path)
        known += b
        parts.append({"key": key, "bytes": b})
    # DB WAL/SHM and other top-level files counted under "other".
    other = 0
    try:
        for name in os.listdir(DATA):
            if name in ("recordings", "clips", "thumbs", "cache", "kanjia.db", "kanjia.db-wal", "kanjia.db-shm"):
                continue
            other += dir_size(os.path.join(DATA, name))
    except OSError:
        pass
    parts.append({"key": "other", "bytes": other})
    known += other

    imgs = docker_images()
    cur = container_image()
    refs = container_refs()
    cur_id = cur["image"]
    cur_short = cur_id.split(":", 1)[-1][:12]
    refs_short = set(x.split(":", 1)[-1][:12] for x in refs)
    others = [i for i in imgs if i["id"][:12] != cur_short and i["id"][:12] not in refs_short]
    rollback = max(others, key=lambda i: i["tag"]) if others else None

    rc, mount_out, _ = run(["findmnt", "-n", "-o", "SOURCE,FSTYPE", "-T", ROOT], 15)
    rc2, log_out, _ = run(["docker", "inspect", "kanjia", "--format", "{{.HostConfig.LogConfig.Type}} {{json .HostConfig.LogConfig.Config}}"], 15)

    return {
        "schema_version": SCHEMA_VERSION,
        "generated_at_ms": now_ms(),
        "root": ROOT,
        "volume": {"total_bytes": total, "used_bytes": used, "free_bytes": free,
                   "mount": mount_out.strip() if rc == 0 else "unknown"},
        "project_usage": {"total_bytes": known, "complete": True, "parts": parts},
        "images": {
            "kanjia_count": len(imgs),
            "total_bytes": sum(parse_size(i["size"]) for i in imgs),
            "current_tag": cur["tag"],
            "current_id": cur_id,
            "rollback_tag": (rollback or {}).get("tag", ""),
            "rollback_id": (rollback or {}).get("id", ""),
            "list": [{"tag": i["tag"], "id": i["id"], "size": i["size"], "created": i["created"],
                      "current": i["id"][:12] == cur_short, "rollback": bool(rollback and i["id"][:12] == rollback["id"][:12]),
                      "container_ref": i["id"][:12] in refs_short} for i in imgs],
        },
        "containers": docker_containers(),
        "env_tag": current_env_tag(),
        "log_config": log_out.strip() if rc2 == 0 else "",
        "backups": {
            "sets": backup_sets(),
            "legacy": legacy_backups(),
            "auto_max": AUTO_BACKUP_MAX,
            "max_age_days": AUTO_BACKUP_MAX_AGE_DAYS,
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
    items = []
    now = inv["generated_at_ms"]
    cur_id = inv["images"]["current_id"]
    rb_id = inv["images"]["rollback_id"]
    for img in inv["images"]["list"]:
        if img["current"] or img["rollback"] or img["container_ref"]:
            continue
        items.append({"kind": "image", "id": img["id"], "tag": img["tag"], "bytes": parse_size(img["size"]),
                      "reason": "kanjia image not current/rollback and not referenced by any container"})
    sets = [s for s in inv["backups"]["sets"] if s.get("valid") and not s.get("pinned")]
    sets.sort(key=lambda s: s.get("created_at_ms") or 0, reverse=True)
    keep = set(s["id"] for s in sets[:AUTO_BACKUP_MAX])
    for s in sets:
        if s["id"] in keep:
            continue
        age_days = (now - (s.get("created_at_ms") or 0)) / 86400000.0
        items.append({"kind": "backup_set", "id": s["id"], "bytes": s["bytes"], "created_at_ms": s.get("created_at_ms") or 0,
                      "reason": "auto backup beyond retention (%d sets, %.1fd old)" % (AUTO_BACKUP_MAX, age_days)})
    cur_tag = inv["images"]["current_tag"].split(":", 1)[-1]
    for t in inv["temp_tars"]:
        if t["name"] == "kanjia-image-%s.tar" % cur_tag:
            continue
        if now - t["mtime_ms"] < TAR_MIN_AGE_S * 1000:
            continue
        items.append({"kind": "temp_tar", "id": t["path"], "bytes": t["bytes"], "mtime_ms": t["mtime_ms"],
                      "reason": "stale deployment tar in /tmp (>24h, not current tag)"})
    plan = {
        "schema_version": SCHEMA_VERSION,
        "plan_id": "hk-%d" % now,
        "created_at_ms": now,
        "expires_at_ms": now + PLAN_TTL_MS,
        "root": ROOT,
        "current_image": cur_id,
        "rollback_image": rb_id,
        "items": items,
        "totals": {"count": len(items), "bytes": sum(i["bytes"] for i in items)},
    }
    return plan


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
    os.chmod(tmp, mode)
    os.replace(tmp, path)


def write_summary(inv, last_cleanup=None):
    sets = inv["backups"]["sets"]
    valid_sets = [s for s in sets if s.get("valid")]
    legacy = inv["backups"]["legacy"]
    summary = {
        "schema_version": SCHEMA_VERSION,
        "generated_at_ms": now_ms(),
        "status": "ok",
        "volume": {k: inv["volume"][k] for k in ("total_bytes", "used_bytes", "free_bytes")},
        "project_usage": {"total_bytes": inv["project_usage"]["total_bytes"],
                          "complete": inv["project_usage"]["complete"],
                          "parts": inv["project_usage"]["parts"]},
        "images": {"kanjia_count": inv["images"]["kanjia_count"],
                   "total_bytes": inv["images"]["total_bytes"],
                   "current_tag": inv["images"]["current_tag"].split(":", 1)[-1],
                   "rollback_tag": inv["images"]["rollback_tag"].split(":", 1)[-1]},
        "backups": {"auto_sets": len(valid_sets), "auto_max": AUTO_BACKUP_MAX,
                    "total_bytes": sum(s["bytes"] for s in valid_sets) + sum(l["bytes"] for l in legacy),
                    "legacy_files": len(legacy), "legacy_bytes": sum(l["bytes"] for l in legacy),
                    "pinned": sum(1 for s in sets if s.get("pinned"))},
        "last_cleanup": last_cleanup or {},
    }
    save_json_atomic(SUMMARY, summary)
    return summary


def take_lock():
    os.makedirs(STATE, exist_ok=True)
    try:
        fd = os.open(LOCK, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    except FileExistsError:
        # Stale lock older than 30 minutes is cleared.
        try:
            if time.time() - os.path.getmtime(LOCK) > 1800:
                os.unlink(LOCK)
                fd = os.open(LOCK, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
            else:
                return None
        except OSError:
            return None
    os.write(fd, str(os.getpid()).encode())
    return fd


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
    return 0


def cmd_plan(args):
    inv = inventory()
    plan = build_plan(inv)
    os.makedirs(STATE, exist_ok=True)
    save_json_atomic(os.path.join(STATE, "plan-%s.json" % plan["plan_id"]), plan, 0o600)
    save_json_atomic(os.path.join(STATE, "last-plan.json"), plan, 0o600)
    print(json.dumps({"plan": plan}, ensure_ascii=False, indent=1, sort_keys=True))
    return 0


def validate_item(item, inv):
    kind = item.get("kind")
    if kind == "image":
        for img in inv["images"]["list"]:
            if img["id"] == item["id"]:
                if img["current"] or img["rollback"] or img["container_ref"]:
                    return False, "image became protected"
                return True, ""
        return False, "image no longer present"
    if kind == "backup_set":
        for s in inv["backups"]["sets"]:
            if s["id"] == item["id"]:
                if not s.get("valid") or s.get("pinned"):
                    return False, "backup set protected/invalid"
                return True, ""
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
        if inv["images"]["current_tag"].split(":", 1)[-1] and p.endswith("kanjia-image-%s.tar" % inv["images"]["current_tag"].split(":", 1)[-1]):
            return False, "current deployment tar"
        return True, ""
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
        inv = inventory()
        if inv["images"]["current_id"] != plan.get("current_image") or inv["images"]["rollback_id"] != plan.get("rollback_image"):
            print(json.dumps({"ok": False, "error": "current/rollback image changed since plan"}))
            return 6
        results = []
        freed = 0
        counts = {"image": 0, "backup_set": 0, "temp_tar": 0}
        for item in plan.get("items", []):
            ok, why = validate_item(item, inv)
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
    ok = bool(inv["images"]["current_id"]) and bool(inv["images"]["rollback_id"])
    print(json.dumps({"ok": ok, "summary": summary}, ensure_ascii=False, indent=1, sort_keys=True))
    return 0 if ok else 8


def cmd_backup(args):
    os.makedirs(AUTOBACK, exist_ok=True)
    cur = container_image()
    img = image_identity(cur["tag"]) or cur["image"]
    if not img:
        print(json.dumps({"ok": False, "error": "no running image"}))
        return 4
    # One auto backup set per deployed image: skip if a valid set already exists.
    for s in backup_sets():
        if s.get("valid") and s.get("image_id") == img and not s.get("pinned"):
            print(json.dumps({"ok": True, "skipped": True, "reason": "backup set already exists for this image", "set": s["id"]}))
            return 0
    if not os.path.isfile(DB):
        print(json.dumps({"ok": False, "error": "database missing"}))
        return 5
    ts = dt.datetime.now().strftime("%Y%m%d-%H%M%S")
    bid = "bk-%s-%s" % (ts, (cur["tag"] or "unknown").split(":")[-1].replace("/", "_"))
    d = os.path.join(AUTOBACK, bid)
    os.makedirs(d, mode=0o700)
    dbcopy = os.path.join(d, "kanjia.db")
    try:
        src = sqlite3.connect("file:%s?mode=ro" % DB, uri=True, timeout=20)
        dst = sqlite3.connect(dbcopy)
        src.backup(dst)
        dst.close()
        src.close()
        chk = sqlite3.connect(dbcopy)
        row = chk.execute("PRAGMA integrity_check").fetchone()
        chk.close()
        if not row or row[0] != "ok":
            raise RuntimeError("integrity_check failed: %r" % (row,))
        os.chmod(dbcopy, 0o600)
        cfgcopy = os.path.join(d, "config.yaml")
        if os.path.isfile(CONFIG):
            shutil.copyfile(CONFIG, cfgcopy)
            os.chmod(cfgcopy, 0o600)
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
        save_json_atomic(os.path.join(d, "manifest.json"), manifest, 0o600)
        os.chmod(d, 0o700)
        print(json.dumps({"ok": True, "backup_id": bid, "manifest": manifest}, ensure_ascii=False, indent=1))
        return 0
    except Exception as e:  # noqa: BLE001
        try:
            shutil.rmtree(d)
        except OSError:
            pass
        print(json.dumps({"ok": False, "error": str(e)[:300]}))
        return 6


def cmd_status(args):
    inv = inventory()
    last = load_json(os.path.join(STATE, "last-apply.json"), {})
    summary = write_summary(inv, last.get("last_cleanup") or {})
    print(json.dumps({"ok": True, "summary": summary}, ensure_ascii=False, indent=1))
    return 0


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    for name in ("inventory", "plan", "verify", "backup", "status"):
        sub.add_parser(name)
    a = sub.add_parser("apply")
    a.add_argument("plan_id")
    args = ap.parse_args()
    return {"inventory": cmd_inventory, "plan": cmd_plan, "apply": cmd_apply, "verify": cmd_verify,
            "backup": cmd_backup, "status": cmd_status}[args.cmd](args)


if __name__ == "__main__":
    sys.exit(main())
