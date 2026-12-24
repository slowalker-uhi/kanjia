#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Regression tests for the production housekeeping script (Round 64).

Covers the R64 external-review counterexamples:
  * full vs short image identity; tag strings are never identity
  * current + rollback + at least two restore points + pinned sets protected
  * three valid 3 GiB sets report over_budget, never silently delete them
  * one restore point is not enough; old rollback/current sets stay protected
  * apply re-reads inventory per item and refuses stale/expired/unsafe plans
  * a real OS lock survives half-written lock files and blocks a second process
  * backup lifecycle writes one verified atomic set (WAL-safe SQLite backup)
  * verify inspects the full inventory and never writes a backup
"""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import time
import types
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "production_housekeeping.py")
DAY_MS = 24 * 3600 * 1000
FULL_A = "sha256:" + "a" * 64
FULL_B = "sha256:" + "b" * 64
FULL_CUR = "sha256:" + "c" * 64
FULL_RB = "sha256:" + "d" * 64
FULL_OLD = "sha256:" + "e" * 64
SHORT_A = FULL_A[7:19]


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 16), b""):
            h.update(chunk)
    return h.hexdigest()


def make_db(path, wal=False, keep_open=False):
    con = sqlite3.connect(path)
    if wal:
        con.execute("PRAGMA journal_mode=WAL")
    con.execute("CREATE TABLE IF NOT EXISTS t (id INTEGER PRIMARY KEY, v TEXT)")
    con.execute("INSERT INTO t (v) VALUES ('x')")
    con.execute("CREATE TABLE IF NOT EXISTS schema_version (v INTEGER NOT NULL)")
    con.execute("DELETE FROM schema_version")
    con.execute("INSERT INTO schema_version (v) VALUES (1)")
    con.commit()
    if keep_open:
        return con
    con.close()
    return None


class HousekeepingTests(unittest.TestCase):
    maxDiff = None

    def setUp(self):
        self.root = tempfile.mkdtemp(prefix="hk-test-")
        os.environ["KANJIA_HK_ROOT"] = self.root
        spec = importlib.util.spec_from_file_location("hk_test_mod", SCRIPT)
        self.hk = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.hk)
        for d in ("data", "backups/auto", "maintenance/housekeeping", "docker"):
            os.makedirs(os.path.join(self.root, d), exist_ok=True)

    def tearDown(self):
        shutil.rmtree(self.root, ignore_errors=True)

    # --- helpers ---------------------------------------------------------
    def make_set(self, name, created_ms, image_id=FULL_A, auto=True, pinned=False,
                 tag="kanjia:v0.36.86", config_text="storage: {}\n",
                 deployment=None, compose=None):
        d = os.path.join(self.hk.AUTOBACK, name)
        os.makedirs(d, exist_ok=True)
        db = os.path.join(d, "kanjia.db")
        cfg = os.path.join(d, "config.yaml")
        make_db(db)
        with open(cfg, "w", encoding="utf-8") as f:
            f.write(config_text)
        manifest = {
            "schema_version": 1, "backup_id": name, "created_at_ms": created_ms,
            "tag": tag, "image_id": image_id, "pinned": pinned, "auto": auto,
            "db_bytes": os.path.getsize(db), "db_sha256": sha256(db),
            "config_sha256": sha256(cfg),
        }
        if deployment is not None:
            dep = os.path.join(d, "deployment.json")
            with open(dep, "w", encoding="utf-8") as f:
                json.dump(deployment, f)
            manifest["deployment_sha256"] = sha256(dep)
        if compose is not None:
            comp = os.path.join(d, "docker-compose.yml")
            with open(comp, "w", encoding="utf-8") as f:
                f.write(compose)
            manifest["compose_sha256"] = sha256(comp)
        with open(os.path.join(d, "manifest.json"), "w", encoding="utf-8") as f:
            json.dump(manifest, f)
        return d

    def set_row(self, name, created_ms, valid=True, pinned=False, image_id=FULL_A, size=1000,
                restore_ready=None, schema_match=True, config_match=True):
        return {"id": name, "valid": valid, "reason": "", "bytes": size,
                "created_at_ms": created_ms, "tag": "kanjia:v0.36.86",
                "pinned": pinned, "auto": True, "db_sha256": "x", "image_id": image_id,
                "config_sha256": "c" * 64, "schema_version": 1,
                "restore_ready": bool(valid) if restore_ready is None else restore_ready,
                "image_compatible": True, "age_ms": 0,
                "schema_match": schema_match, "config_match": config_match,
                "reasons": [] if valid else ["set_invalid"], "warnings": []}

    def image_rows(self, cur, rb, old, rb_known=True):
        rows = [
            {"tag": "kanjia:v0.36.86", "id": cur, "size": "500MB", "created": "", "current": True, "rollback": False, "container_ref": True},
            {"tag": "kanjia:v0.36.85", "id": rb, "size": "500MB", "created": "", "current": False, "rollback": rb_known, "container_ref": False},
        ]
        if old:
            rows.append({"tag": "kanjia:v0.36.84", "id": old, "size": "500MB", "created": "", "current": False, "rollback": False, "container_ref": False})
        return rows

    def inv(self, sets, images=None, rollback_known=True, current_id=FULL_CUR, rollback_id=FULL_RB):
        now = int(time.time() * 1000)
        if images is None:
            images = self.image_rows(current_id, rollback_id, FULL_OLD, rollback_known)
        return {
            "schema_version": 1, "generated_at_ms": now, "root": self.root, "complete": True, "errors": [],
            "volume": {"total_bytes": 100, "used_bytes": 50, "free_bytes": 50, "mount": "x", "known": True},
            "project_usage": {"total_bytes": 0, "complete": True, "parts": []},
            "images": {"kanjia_count": len(images), "total_bytes": 0,
                       "current_tag": "kanjia:v0.36.86", "current_id": current_id,
                       "rollback_tag": "kanjia:v0.36.85", "rollback_id": rollback_id,
                       "rollback_known": rollback_known, "list": images},
            "containers": [], "env_tag": "kanjia:v0.36.86", "log_config": "",
            "backups": {"sets": sets, "legacy": [], "auto_max": 3, "max_age_days": 30, "max_bytes": 6 << 30},
            "temp_tars": [], "lock_present": False,
        }

    def call(self, fn, args=None):
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf):
            rc = fn(args)
        text = buf.getvalue()
        try:
            return rc, json.loads(text)
        except Exception:
            self.fail("command did not print JSON: %r" % (text[:500],))

    def save_plan(self, plan):
        self.hk.save_json_atomic(os.path.join(self.hk.STATE, plan["plan_id"] + ".json"), plan, 0o600)

    def ready_sets(self):
        """Backup sets annotated against an image inventory holding all test ids."""
        return self.hk.backup_sets({"image_ids": [FULL_CUR, FULL_RB, FULL_OLD],
                                    "live_schema": 1,
                                    "live_config_sha": self.hk._current_config_sha()})

    def backup_ready(self, wal=False, keep_open=False):
        con = make_db(self.hk.DB, wal=wal, keep_open=keep_open)
        with open(self.hk.CONFIG, "w", encoding="utf-8") as f:
            f.write("storage: {}\n")
        return con

    # --- image identity --------------------------------------------------
    def test_identity_helpers(self):
        self.assertEqual(self.hk.image_hex(FULL_A), "a" * 64)
        self.assertEqual(self.hk.image_hex(SHORT_A), "a" * 12)
        self.assertEqual(self.hk.canonical_image_id(FULL_A), FULL_A)
        self.assertEqual(self.hk.canonical_image_id(SHORT_A), "")
        self.assertEqual(self.hk.canonical_image_id("kanjia:v0.36.86"), "")
        self.assertEqual(self.hk.display_image_id(FULL_A), SHORT_A)
        self.assertTrue(self.hk.same_image(FULL_A, SHORT_A))
        self.assertTrue(self.hk.same_image(SHORT_A, FULL_A))
        self.assertFalse(self.hk.same_image(FULL_A, FULL_B))
        self.assertFalse(self.hk.same_image("kanjia:v0.36.86", FULL_A))

    def test_build_plan_rejects_short_current_id(self):
        with self.assertRaises(self.hk.HkError):
            self.hk.build_plan(self.inv([], current_id=SHORT_A))

    def test_resolve_image_id_full_short_and_tag(self):
        imgs = [{"id": FULL_A, "tag": "kanjia:v0.36.86", "size": "1MB", "created": ""}]
        with mock.patch.object(self.hk, "docker_images", return_value=imgs), \
             mock.patch.object(self.hk, "run", return_value=(0, FULL_A + "\n", "")):
            self.assertEqual(self.hk.resolve_image_id(FULL_A), FULL_A)
            self.assertEqual(self.hk.resolve_image_id(SHORT_A), FULL_A)
            self.assertEqual(self.hk.resolve_image_id("kanjia:v0.36.86"), "")

    def test_current_tag_reassigned_protects_new_current(self):
        inv1 = self.inv([])
        # Same running tag, different image id: identity must still be the id.
        for img in inv1["images"]["list"]:
            if img["id"] == FULL_OLD:
                img["tag"] = "kanjia:v0.36.86"
        plan = self.hk.build_plan(inv1)
        item = next(i for i in plan["items"] if i["kind"] == "image" and i["id"] == FULL_OLD)
        inv2 = self.inv([], images=self.image_rows(FULL_OLD, FULL_RB, FULL_CUR),
                        current_id=FULL_OLD, rollback_id=FULL_RB)
        fresh = self.hk.build_plan(inv2)
        ok, why = self.hk.validate_item(item, inv2, fresh)
        self.assertFalse(ok)
        self.assertIn("current or rollback", why)

    # --- plan protection / budget ---------------------------------------
    def test_plan_protects_newest_two_and_within_retention(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("s1", now - 1 * DAY_MS), self.set_row("s2", now - 2 * DAY_MS),
                self.set_row("s3", now - 3 * DAY_MS), self.set_row("s4", now - 4 * DAY_MS),
                self.set_row("s5", now - 40 * DAY_MS)]
        plan = self.hk.build_plan(self.inv(sets))
        ids = [i["id"] for i in plan["items"] if i["kind"] == "backup_set"]
        self.assertEqual(ids, ["s4", "s5"])
        self.assertEqual(len(plan["protected_backups"]), 3)

    def test_old_current_rollback_and_pinned_sets_are_protected(self):
        now = int(time.time() * 1000)
        sets = [
            self.set_row("s1", now - 1 * DAY_MS),
            self.set_row("s2", now - 2 * DAY_MS),
            self.set_row("s3", now - 3 * DAY_MS),
            self.set_row("s4", now - 4 * DAY_MS),
            self.set_row("cur-old", now - 100 * DAY_MS, image_id=FULL_CUR),
            self.set_row("rb-old", now - 100 * DAY_MS, image_id=FULL_RB),
            self.set_row("pin-old", now - 100 * DAY_MS, pinned=True),
        ]
        plan = self.hk.build_plan(self.inv(sets))
        ids = [i["id"] for i in plan["items"] if i["kind"] == "backup_set"]
        self.assertEqual(ids, ["s4"])
        for name in ("cur-old", "rb-old", "pin-old", "s1", "s2", "s3"):
            self.assertIn(name, plan["protected_backups"])

    def test_two_old_sets_are_still_two_restore_points(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("s1", now - 40 * DAY_MS), self.set_row("s2", now - 50 * DAY_MS)]
        plan = self.hk.build_plan(self.inv(sets))
        self.assertEqual([i for i in plan["items"] if i["kind"] == "backup_set"], [])
        self.assertEqual(set(plan["protected_backups"]), {"s1", "s2"})

    def test_nine_gib_protected_over_budget_counterexample(self):
        now = int(time.time() * 1000)
        size = 3 << 30
        sets = [self.set_row("s1", now - 1 * DAY_MS, size=size),
                self.set_row("s2", now - 2 * DAY_MS, size=size),
                self.set_row("s3", now - 3 * DAY_MS, size=size)]
        inv = self.inv(sets, images=self.image_rows(FULL_CUR, FULL_RB, None))
        plan = self.hk.build_plan(inv)
        self.assertEqual([i for i in plan["items"] if i["kind"] == "backup_set"], [])
        self.assertTrue(plan["over_budget"])
        self.assertIn("AUTO_BACKUP_MAX_BYTES", plan["over_budget_reason"])
        self.assertEqual(plan["protected_backup_bytes"], 9 << 30)
        self.assertEqual(set(plan["protected_backups"]), {"s1", "s2", "s3"})
        summary = self.hk.write_summary(inv, plan=plan)
        self.assertEqual(summary["status"], "partial")
        self.assertTrue(summary["over_budget"])
        self.assertEqual(summary["invalid_sets"], 0)
        self.assertEqual(summary["valid_bytes"], 9 << 30)
        self.assertEqual(summary["safe_cleanable_bytes"], 0)
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_verify, types.SimpleNamespace())
        self.assertEqual(rc, 8)
        self.assertEqual(out["verdicts"]["auto_sets_valid"], 3)
        self.assertTrue(out["verdicts"]["minimum_restore_points"])
        self.assertTrue(out["verdicts"]["over_budget"])
        self.assertTrue(out["summary"]["backups"]["over_budget"])

    def test_age_and_count_candidates(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("s1", now - 1 * DAY_MS), self.set_row("s2", now - 2 * DAY_MS),
                self.set_row("s3", now - 3 * DAY_MS), self.set_row("s4", now - 4 * DAY_MS),
                self.set_row("s5", now - 40 * DAY_MS)]
        plan = self.hk.build_plan(self.inv(sets))
        reasons = {i["id"]: i["reason"] for i in plan["items"] if i["kind"] == "backup_set"}
        self.assertIn("beyond count", reasons["s4"])
        self.assertIn("older than 30 days", reasons["s5"])

    def test_invalid_set_is_not_a_candidate(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("bad", now - 1 * DAY_MS, valid=False),
                self.set_row("s1", now - 2 * DAY_MS), self.set_row("s2", now - 3 * DAY_MS),
                self.set_row("s3", now - 4 * DAY_MS), self.set_row("s4", now - 5 * DAY_MS),
                self.set_row("s5", now - 6 * DAY_MS)]
        inv = self.inv(sets)
        plan = self.hk.build_plan(inv)
        ids = [i["id"] for i in plan["items"] if i["kind"] == "backup_set"]
        self.assertNotIn("bad", ids)
        self.assertEqual(ids, ["s4", "s5"])
        summary = self.hk.write_summary(inv, plan=plan)
        self.assertEqual(summary["invalid_sets"], 1)
        self.assertEqual(summary["status"], "partial")
        self.assertEqual(summary["backups"]["pinned"], 0)

    # --- backup set verification ----------------------------------------
    def test_valid_set_passes(self):
        now = int(time.time() * 1000)
        self.make_set("bk-ok", now)
        rows = self.hk.backup_sets()
        self.assertEqual(len(rows), 1)
        self.assertTrue(rows[0]["valid"], rows[0]["reason"])
        self.assertEqual(rows[0]["image_id"], FULL_A)

    def test_manifest_alone_is_invalid(self):
        d = os.path.join(self.hk.AUTOBACK, "bk-alone")
        os.makedirs(d)
        with open(os.path.join(d, "manifest.json"), "w", encoding="utf-8") as f:
            json.dump({"schema_version": 1, "backup_id": "bk-alone", "created_at_ms": 1,
                       "tag": "kanjia:v0.36.86", "image_id": FULL_A, "pinned": False,
                       "auto": True, "db_bytes": 1, "db_sha256": "b" * 64,
                       "config_sha256": "c" * 64}, f)
        ok, why, _ = self.hk._verify_backup_set(d, "bk-alone")
        self.assertFalse(ok)
        self.assertIn("missing", why)

    def test_tampered_db_is_invalid(self):
        d = self.make_set("bk-tamper", int(time.time() * 1000))
        with open(os.path.join(d, "kanjia.db"), "ab") as f:
            f.write(b"tamper")
        ok, why, _ = self.hk._verify_backup_set(d, "bk-tamper")
        self.assertFalse(ok)
        self.assertIn("mismatch", why)

    def test_short_image_id_manifest_is_invalid(self):
        d = self.make_set("bk-short", int(time.time() * 1000), image_id=SHORT_A)
        ok, why, _ = self.hk._verify_backup_set(d, "bk-short")
        self.assertFalse(ok)
        self.assertIn("manifest image", why)

    def test_non_auto_set_is_invalid(self):
        d = self.make_set("bk-manual", int(time.time() * 1000), auto=False)
        ok, why, _ = self.hk._verify_backup_set(d, "bk-manual")
        self.assertFalse(ok)
        self.assertIn("not an automatic set", why)

    def test_corrupt_config_is_invalid(self):
        d = self.make_set("bk-cfg", int(time.time() * 1000), config_text="not yaml at all\n")
        ok, why, _ = self.hk._verify_backup_set(d, "bk-cfg")
        self.assertFalse(ok)
        self.assertIn("config does not parse", why)

    def test_nonempty_wal_is_invalid(self):
        d = self.make_set("bk-wal", int(time.time() * 1000))
        with open(os.path.join(d, "kanjia.db-wal"), "wb") as f:
            f.write(b"x")
        ok, why, _ = self.hk._verify_backup_set(d, "bk-wal")
        self.assertFalse(ok)
        self.assertIn("non-empty wal", why)

    def test_extra_file_is_invalid(self):
        d = self.make_set("bk-extra", int(time.time() * 1000))
        with open(os.path.join(d, "evil.txt"), "w", encoding="utf-8") as f:
            f.write("x")
        ok, why, _ = self.hk._verify_backup_set(d, "bk-extra")
        self.assertFalse(ok)
        self.assertIn("unexpected file", why)

    def test_deployment_image_mismatch_is_invalid(self):
        d = self.make_set("bk-dep", int(time.time() * 1000), deployment={"image_id": FULL_B})
        ok, why, _ = self.hk._verify_backup_set(d, "bk-dep")
        self.assertFalse(ok)
        self.assertIn("deployment image mismatch", why)

    def test_symlink_db_is_invalid(self):
        d = self.make_set("bk-sym", int(time.time() * 1000))
        outside = tempfile.mkdtemp(prefix="hk-out-")
        try:
            target = os.path.join(outside, "outside.db")
            make_db(target)
            db = os.path.join(d, "kanjia.db")
            os.unlink(db)
            try:
                os.symlink(target, db)
            except (OSError, NotImplementedError):
                self.skipTest("symlinks are not available on this platform")
            ok, why, _ = self.hk._verify_backup_set(d, "bk-sym")
            self.assertFalse(ok)
            self.assertIn("missing kanjia.db", why)
        finally:
            shutil.rmtree(outside, ignore_errors=True)

    def test_symlink_set_directory_is_ignored(self):
        outside = tempfile.mkdtemp(prefix="hk-out-")
        try:
            target = os.path.join(self.hk.AUTOBACK, "link-set")
            try:
                os.symlink(outside, target, target_is_directory=True)
            except (OSError, NotImplementedError):
                self.skipTest("symlinks are not available on this platform")
            try:
                self.assertEqual(self.hk.backup_sets(), [])
            finally:
                os.unlink(target)
        finally:
            shutil.rmtree(outside, ignore_errors=True)

    # --- apply revalidation / safety ------------------------------------
    def test_plan_revalidation_rejects_newly_protected_backup(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("s1", now - 1 * DAY_MS), self.set_row("s2", now - 2 * DAY_MS),
                self.set_row("s3", now - 3 * DAY_MS), self.set_row("s4", now - 4 * DAY_MS)]
        inv = self.inv(sets)
        plan = self.hk.build_plan(inv)
        item = [i for i in plan["items"] if i["kind"] == "backup_set"][0]
        sets2 = [self.set_row("s1", now - 1 * DAY_MS, valid=False),
                 self.set_row("s2", now - 2 * DAY_MS), self.set_row("s3", now - 3 * DAY_MS),
                 self.set_row("s4", now - 4 * DAY_MS)]
        inv2 = self.inv(sets2)
        fresh = self.hk.build_plan(inv2)
        ok, why = self.hk.validate_item(item, inv2, fresh)
        self.assertFalse(ok)
        self.assertIn("protected", why)

    def test_validate_item_rejects_unsafe_ids_and_paths(self):
        inv = self.inv([])
        plan = self.hk.build_plan(inv)
        cases = [
            ({"kind": "backup_set", "id": "../evil"}, "invalid backup set id"),
            ({"kind": "backup_set", "id": ".hidden"}, "invalid backup set id"),
            ({"kind": "image", "id": SHORT_A}, "not canonical"),
            ({"kind": "temp_tar", "id": "/etc/passwd"}, "outside the temp tar allowlist"),
            ({"kind": "temp_tar", "id": "/tmp/other.tar"}, "outside the temp tar allowlist"),
        ]
        for item, needle in cases:
            ok, why = self.hk.validate_item(item, inv, plan)
            self.assertFalse(ok, item)
            self.assertIn(needle, why)

    def test_container_reference_change_rejects_image(self):
        inv1 = self.inv([])
        plan = self.hk.build_plan(inv1)
        item = next(i for i in plan["items"] if i["kind"] == "image" and i["id"] == FULL_OLD)
        imgs2 = self.image_rows(FULL_CUR, FULL_RB, FULL_OLD)
        for img in imgs2:
            if img["id"] == FULL_OLD:
                img["container_ref"] = True
        inv2 = self.inv([], images=imgs2)
        fresh = self.hk.build_plan(inv2)
        ok, why = self.hk.validate_item(item, inv2, fresh)
        self.assertFalse(ok)
        self.assertIn("referenced or protected", why)

    def test_apply_refuses_expired_plan(self):
        inv = self.inv([])
        plan = self.hk.build_plan(inv)
        plan["expires_at_ms"] = int(time.time() * 1000) - 1000
        plan["created_at_ms"] = plan["expires_at_ms"] - self.hk.PLAN_TTL_MS
        self.save_plan(plan)
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_apply, types.SimpleNamespace(plan_id=plan["plan_id"]))
        self.assertEqual(rc, 5)
        self.assertIn("expired", out["error"])

    def test_apply_refuses_plan_for_other_root(self):
        inv = self.inv([])
        plan = self.hk.build_plan(inv)
        plan["root"] = "/somewhere/else"
        self.save_plan(plan)
        rc, out = self.call(self.hk.cmd_apply, types.SimpleNamespace(plan_id=plan["plan_id"]))
        self.assertEqual(rc, 4)
        self.assertIn("root mismatch", out["error"])

    def test_apply_refuses_stale_current_image(self):
        inv = self.inv([])
        plan = self.hk.build_plan(inv)
        self.save_plan(plan)
        inv2 = self.inv([], images=self.image_rows(FULL_B, FULL_RB, FULL_CUR),
                        current_id=FULL_B, rollback_id=FULL_RB)
        with mock.patch.object(self.hk, "inventory", return_value=inv2):
            rc, out = self.call(self.hk.cmd_apply, types.SimpleNamespace(plan_id=plan["plan_id"]))
        self.assertEqual(rc, 6)
        self.assertIn("changed since the plan", out["error"])

    def test_apply_docker_rmi_failure_is_reported(self):
        inv = self.inv([])
        plan = self.hk.build_plan(inv)
        self.save_plan(plan)
        with mock.patch.object(self.hk, "inventory", return_value=inv), \
             mock.patch.object(self.hk, "run", return_value=(1, "", "docker daemon down")):
            rc, out = self.call(self.hk.cmd_apply, types.SimpleNamespace(plan_id=plan["plan_id"]))
        self.assertEqual(rc, 7)
        self.assertFalse(out["ok"])
        self.assertIn("docker rmi failed", out["results"][0]["reason"])
        self.assertIsNone(out["freed_bytes"])
        self.assertIsNone(out["actual_physical_reclaim_bytes"])
        self.assertEqual(out["removed_item_logical_bytes"], 0)

    def test_apply_removes_candidate_and_repeat_is_refused(self):
        now = int(time.time() * 1000)
        for i, name in enumerate(("s1", "s2", "s3", "s4"), 1):
            self.make_set(name, now - i * DAY_MS)
        rows = self.hk.backup_sets()
        inv = self.inv(rows, images=self.image_rows(FULL_CUR, FULL_RB, None))
        plan = self.hk.build_plan(inv)
        self.assertEqual([i["id"] for i in plan["items"] if i["kind"] == "backup_set"], ["s4"])
        self.save_plan(plan)

        def fresh_inv():
            return self.inv(self.hk.backup_sets(), images=self.image_rows(FULL_CUR, FULL_RB, None))

        with mock.patch.object(self.hk, "inventory", side_effect=fresh_inv):
            rc, out = self.call(self.hk.cmd_apply, types.SimpleNamespace(plan_id=plan["plan_id"]))
        self.assertEqual(rc, 0, out)
        self.assertTrue(out["ok"])
        self.assertFalse(os.path.exists(os.path.join(self.hk.AUTOBACK, "s4")))
        self.assertEqual(len(self.hk.backup_sets()), 3)
        self.assertTrue(os.path.exists(self.hk.SUMMARY))
        with open(self.hk.SUMMARY, encoding="utf-8") as f:
            saved_summary = json.load(f)
        self.assertEqual(saved_summary["last_cleanup"]["freed_bytes"], out["freed_bytes"])
        self.assertIsNone(out["freed_bytes"])
        self.assertIsNone(out["actual_physical_reclaim_bytes"])
        self.assertEqual(saved_summary["last_cleanup"]["removed_item_logical_bytes"],
                         out["removed_item_logical_bytes"])
        self.assertGreater(out["removed_item_logical_bytes"], 0)
        record_path = os.path.join(self.hk.STATE, "last-apply.json")
        self.assertTrue(os.path.exists(record_path))
        with open(record_path, encoding="utf-8") as f:
            record = json.load(f)
        self.assertEqual(record["plan_id"], plan["plan_id"])
        self.assertGreaterEqual(record["before"], inv["generated_at_ms"])
        self.assertEqual(record["last_cleanup"]["freed_bytes"], out["freed_bytes"])
        self.assertEqual(record["last_cleanup"]["removed_item_logical_bytes"],
                         out["removed_item_logical_bytes"])
        with mock.patch.object(self.hk, "inventory", side_effect=fresh_inv):
            rc2, out2 = self.call(self.hk.cmd_apply, types.SimpleNamespace(plan_id=plan["plan_id"]))
        self.assertEqual(rc2, 7)
        self.assertFalse(out2["ok"])
        self.assertTrue(any("not present" in str(r.get("reason")) for r in out2["results"]))

    def test_apply_rejects_symlink_backup_path(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("s1", now - 1 * DAY_MS), self.set_row("s2", now - 2 * DAY_MS),
                self.set_row("s3", now - 3 * DAY_MS), self.set_row("s4", now - 4 * DAY_MS)]
        inv = self.inv(sets, images=self.image_rows(FULL_CUR, FULL_RB, None))
        plan = self.hk.build_plan(inv)
        self.save_plan(plan)
        outside = tempfile.mkdtemp(prefix="hk-out-")
        target = os.path.join(self.hk.AUTOBACK, "s4")
        try:
            try:
                os.symlink(outside, target, target_is_directory=True)
            except (OSError, NotImplementedError):
                self.skipTest("symlinks are not available on this platform")
            with mock.patch.object(self.hk, "inventory", return_value=inv):
                rc, out = self.call(self.hk.cmd_apply, types.SimpleNamespace(plan_id=plan["plan_id"]))
            self.assertEqual(rc, 7)
            self.assertIn("not a real directory", out["results"][0]["reason"])
        finally:
            if os.path.islink(target):
                os.unlink(target)
            shutil.rmtree(outside, ignore_errors=True)

    def test_inventory_docker_failure_and_plan(self):
        with mock.patch.object(self.hk, "run", return_value=(1, "", "docker daemon down")):
            inv = self.hk.inventory()
        self.assertFalse(inv["complete"])
        self.assertTrue(any("docker images failed" in e for e in inv["errors"]), inv["errors"])
        with self.assertRaises(self.hk.HkError):
            self.hk.build_plan(inv)
        with mock.patch.object(self.hk, "run", return_value=(1, "", "docker daemon down")):
            rc, out = self.call(self.hk.cmd_plan, types.SimpleNamespace())
        self.assertEqual(rc, 10)
        self.assertFalse(out["ok"])

    # --- locking ---------------------------------------------------------
    def test_half_written_lock_is_recovered_and_busy_is_reported(self):
        with open(self.hk.LOCK, "w", encoding="utf-8") as f:
            f.write("{\"pid\":")
        self.assertIsNone(self.hk.lock_owner_info())
        fd = self.hk.take_lock()
        self.assertIsNotNone(fd)
        try:
            self.assertTrue(self.hk.lock_is_held())
            self.assertIsNone(self.hk.take_lock())
        finally:
            self.hk.release_lock(fd)
        self.assertFalse(self.hk.lock_is_held())
        self.assertTrue(os.path.exists(self.hk.LOCK))
        with open(self.hk.LOCK, encoding="utf-8") as f:
            info = json.load(f)
        self.assertEqual(info["pid"], os.getpid())

    def test_second_process_and_commands_fail_fast_on_lock(self):
        fd = self.hk.take_lock()
        self.assertIsNotNone(fd)
        try:
            code = (
                "import importlib.util\n"
                "spec = importlib.util.spec_from_file_location('hk', " + repr(SCRIPT) + ")\n"
                "hk = importlib.util.module_from_spec(spec)\n"
                "spec.loader.exec_module(hk)\n"
                "fd = hk.take_lock()\n"
                "print('locked' if fd is not None else 'busy')\n"
                "if fd is not None:\n"
                "    hk.release_lock(fd)\n"
            )
            env = dict(os.environ)
            env["KANJIA_HK_ROOT"] = self.root
            proc = subprocess.run([sys.executable, "-c", code], env=env,
                                  capture_output=True, text=True, timeout=30)
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual(proc.stdout.strip().splitlines()[-1], "busy")
            cases = [
                (self.hk.cmd_apply, types.SimpleNamespace(plan_id="none")),
                (self.hk.cmd_backup, types.SimpleNamespace()),
                (self.hk.cmd_record_deploy, types.SimpleNamespace(
                    current_id=FULL_CUR, rollback_id=FULL_RB, rollback_tag="kanjia:v0.36.85")),
            ]
            for fn, args in cases:
                rc, out = self.call(fn, args)
                self.assertEqual(rc, 3)
                self.assertIn("lock is held", out["error"])
        finally:
            self.hk.release_lock(fd)

    # --- backup lifecycle ------------------------------------------------
    def test_backup_creates_one_verified_atomic_set(self):
        self.backup_ready()
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": FULL_CUR}):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
        self.assertEqual(rc, 0, out)
        self.assertTrue(out["ok"])
        self.assertFalse(out.get("skipped"))
        rows = self.hk.backup_sets()
        self.assertEqual(len(rows), 1)
        self.assertTrue(rows[0]["valid"], rows[0]["reason"])
        self.assertEqual(rows[0]["image_id"], FULL_CUR)
        d = os.path.join(self.hk.AUTOBACK, rows[0]["id"])
        with open(os.path.join(d, "manifest.json"), encoding="utf-8") as f:
            manifest = json.load(f)
        self.assertEqual(manifest["image_id"], FULL_CUR)
        self.assertTrue(manifest["deployment_sha256"])
        with open(os.path.join(d, "deployment.json"), encoding="utf-8") as f:
            dep = json.load(f)
        self.assertEqual(dep["image_id"], FULL_CUR)
        self.assertEqual(dep["backup_id"], rows[0]["id"])
        state = self.hk.load_backup_state()
        self.assertEqual(state["last_result"], "ok")
        self.assertEqual(state["last_backup_id"], rows[0]["id"])
        self.assertEqual([n for n in os.listdir(self.hk.AUTOBACK) if n.startswith(".tmp-")], [])
        if os.name != "nt":
            self.assertEqual(os.stat(d).st_mode & 0o777, 0o700)
            self.assertEqual(os.stat(os.path.join(d, "manifest.json")).st_mode & 0o777, 0o600)
        self.assertNotIn("storage:", out.__str__())

    def test_backup_uses_online_backup_with_live_wal(self):
        con = self.backup_ready(wal=True, keep_open=True)
        try:
            with mock.patch.object(self.hk, "container_image",
                                   return_value={"tag": "kanjia:v0.36.86", "image": FULL_CUR}):
                rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
            self.assertEqual(rc, 0, out)
            rows = self.hk.backup_sets()
            self.assertEqual(len(rows), 1)
            db = os.path.join(self.hk.AUTOBACK, rows[0]["id"], "kanjia.db")
            chk = sqlite3.connect(db)
            try:
                self.assertEqual(chk.execute("SELECT count(*) FROM t").fetchone()[0], 1)
            finally:
                chk.close()
        finally:
            con.close()

    def test_backup_skips_same_image_within_max_age(self):
        self.backup_ready()
        now = int(time.time() * 1000)
        self.make_set("bk-recent", now - 1 * DAY_MS, image_id=FULL_CUR)
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": FULL_CUR}):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
        self.assertEqual(rc, 0, out)
        self.assertTrue(out["skipped"])
        self.assertEqual(len(self.hk.backup_sets()), 1)

    def test_same_version_expired_backup_is_replaceable(self):
        self.backup_ready()
        now = int(time.time() * 1000)
        self.make_set("bk-expired", now - 40 * DAY_MS, image_id=FULL_CUR)
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": FULL_CUR}):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
        self.assertEqual(rc, 0, out)
        self.assertFalse(out.get("skipped"), out)
        self.assertEqual(len(self.hk.backup_sets()), 2)
        self.assertNotEqual(out["backup_id"], "bk-expired")

    def test_backup_does_not_trust_tag_string(self):
        self.backup_ready()
        now = int(time.time() * 1000)
        self.make_set("bk-other-image", now - 1 * DAY_MS, image_id=FULL_A,
                      tag="kanjia:v0.36.86")
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": FULL_CUR}):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
        self.assertEqual(rc, 0, out)
        self.assertFalse(out.get("skipped"), out)
        self.assertEqual(len(self.hk.backup_sets()), 2)

    def test_backup_rejects_short_container_image(self):
        self.backup_ready()
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": SHORT_A}):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
        self.assertEqual(rc, 4)
        self.assertIn("not canonical", out["error"])
        self.assertEqual(self.hk.backup_sets(), [])
        self.assertEqual(self.hk.load_backup_state()["last_result"], "error")

    def test_backup_container_failure_is_recorded(self):
        self.backup_ready()
        with mock.patch.object(self.hk, "container_image",
                               side_effect=self.hk.HkError("kanjia container missing")):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
        self.assertEqual(rc, 4)
        self.assertIn("container missing", out["error"])
        self.assertEqual(self.hk.load_backup_state()["last_result"], "error")

    def test_backup_failure_cleans_temp_dir(self):
        self.backup_ready()
        with open(self.hk.DB, "wb") as f:
            f.write(b"not a sqlite database")
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": FULL_CUR}):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
        self.assertEqual(rc, 6, out)
        self.assertFalse(out["ok"])
        self.assertEqual(self.hk.backup_sets(), [])
        self.assertEqual([n for n in os.listdir(self.hk.AUTOBACK) if n.startswith(".tmp-")], [])
        self.assertEqual(self.hk.load_backup_state()["last_result"], "error")

    def test_backup_requires_config(self):
        make_db(self.hk.DB)
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": FULL_CUR}):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace())
        self.assertEqual(rc, 6)
        self.assertIn("config", out["error"])
        self.assertEqual(self.hk.backup_sets(), [])

    # --- record-deploy / verify -----------------------------------------
    def test_record_deploy_stores_full_id_from_short_rollback(self):
        short_rb = FULL_RB[:7] + FULL_RB[7:19]
        self.assertNotEqual(short_rb, FULL_RB)

        def fake_resolve(ref):
            if ref == FULL_CUR:
                return FULL_CUR
            if self.hk.same_image(ref, FULL_RB):
                return FULL_RB
            return ""

        args = types.SimpleNamespace(current_id=FULL_CUR, rollback_id=short_rb,
                                     rollback_tag="kanjia:v0.36.85")
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": FULL_CUR}), \
             mock.patch.object(self.hk, "resolve_image_id", side_effect=fake_resolve):
            rc, out = self.call(self.hk.cmd_record_deploy, args)
        self.assertEqual(rc, 0, out)
        with open(self.hk.DEPLOY_STATE, encoding="utf-8") as f:
            state = json.load(f)
        self.assertEqual(state["current"]["id"], FULL_CUR)
        self.assertEqual(state["rollback"]["id"], FULL_RB)
        self.assertEqual(state["rollback"]["tag"], "kanjia:v0.36.85")

    def test_record_deploy_rejects_current_mismatch(self):
        args = types.SimpleNamespace(current_id=FULL_CUR, rollback_id=FULL_RB,
                                     rollback_tag="kanjia:v0.36.85")
        with mock.patch.object(self.hk, "container_image",
                               return_value={"tag": "kanjia:v0.36.86", "image": FULL_B}), \
             mock.patch.object(self.hk, "resolve_image_id", return_value=FULL_CUR):
            rc, out = self.call(self.hk.cmd_record_deploy, args)
        self.assertEqual(rc, 11)
        self.assertIn("does not match", out["error"])
        self.assertFalse(os.path.exists(self.hk.DEPLOY_STATE))

    def test_verify_full_inventory_is_readonly(self):
        now = int(time.time() * 1000)
        for i, name in enumerate(("s1", "s2", "s3"), 1):
            self.make_set(name, now - i * DAY_MS, image_id=FULL_CUR)
        bad = self.make_set("bad", now - 4 * DAY_MS)
        with open(os.path.join(bad, "kanjia.db"), "ab") as f:
            f.write(b"tamper")
        before = sorted(os.listdir(self.hk.AUTOBACK))
        rows = self.ready_sets()
        inv = self.inv(rows)
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_verify, types.SimpleNamespace())
        self.assertEqual(rc, 8)
        self.assertFalse(out["ok"])
        self.assertEqual(out["verdicts"]["auto_sets_valid"], 3)
        self.assertEqual(out["verdicts"]["auto_sets_invalid"], 1)
        self.assertTrue(out["verdicts"]["minimum_restore_points"])
        self.assertEqual(out["summary"]["invalid_sets"], 1)
        self.assertEqual(out["summary"]["status"], "partial")
        self.assertEqual(out["summary"]["valid_bytes"], sum(r["bytes"] for r in rows if r["valid"]))
        self.assertEqual(sorted(os.listdir(self.hk.AUTOBACK)), before)
        self.assertEqual([n for n in before if n.startswith(".tmp-")], [])

    def test_verify_single_restore_point_is_not_ok(self):
        self.make_set("only", int(time.time() * 1000), image_id=FULL_CUR)
        inv = self.inv(self.ready_sets())
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_verify, types.SimpleNamespace())
        self.assertEqual(rc, 8)
        self.assertFalse(out["verdicts"]["minimum_restore_points"])
        self.assertEqual(out["summary"]["status"], "partial")
        self.assertFalse(out["summary"]["minimum_restore_points"])

    def test_verify_two_restore_points_is_ok(self):
        now = int(time.time() * 1000)
        self.make_set("s1", now - 1 * DAY_MS, image_id=FULL_CUR)
        self.make_set("s2", now - 2 * DAY_MS, image_id=FULL_CUR)
        inv = self.inv(self.ready_sets())
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_verify, types.SimpleNamespace())
        self.assertEqual(rc, 0, out)
        self.assertTrue(out["ok"])
        self.assertEqual(out["summary"]["status"], "ok")
        self.assertTrue(out["summary"]["minimum_restore_points"])

    def test_summary_unknown_values_are_null(self):
        bad = self.inv([])
        bad["complete"] = False
        bad["errors"] = ["docker daemon down"]
        bad["volume"] = {"known": False}
        bad["images"] = {"current_id": "", "rollback_known": False, "list": []}
        summary = self.hk.write_summary(bad)
        self.assertEqual(summary["status"], "partial")
        self.assertEqual(summary["error"], "docker daemon down")
        self.assertIsNone(summary["rollback_known"])
        self.assertIsNone(summary["minimum_restore_points"])
        self.assertIsNone(summary["invalid_sets"])
        self.assertIsNone(summary["valid_bytes"])
        self.assertIsNone(summary["safe_cleanable_bytes"])
        self.assertIsNone(summary["over_budget"])
        self.assertIsNone(summary["last_cleanup"]["freed_bytes"])
        self.assertIsNone(summary["schedule"]["last_attempt_ms"])
        self.assertIsNone(summary["volume"]["total_bytes"])
        self.assertFalse(summary["volume"]["known"])
        self.assertEqual(summary["volume"]["alias"], "data-volume")
        self.assertIsNone(summary["backups"]["latest_valid_at_ms"])
        self.assertIsNone(summary["backups"]["latest_valid_age_ms"])
        self.assertIsNone(summary["images"]["kanjia_count"])

    def test_summary_schema_keys_and_over_budget_status(self):
        now = int(time.time() * 1000)
        inv = self.inv([self.set_row("s1", now - DAY_MS), self.set_row("s2", now - 2 * DAY_MS)])
        summary = self.hk.write_summary(inv)
        self.assertEqual(set(summary), {
            "schema_version", "generated_at_ms", "status", "error", "errors",
            "rollback_known", "minimum_restore_points", "invalid_sets", "valid_bytes",
            "max_age_days", "safe_cleanable_bytes", "over_budget", "over_budget_reason",
            "estimate_freed_bytes", "actual_freed_bytes", "freed_delta_bytes",
            "removed_item_logical_bytes", "actual_physical_reclaim_bytes",
            "space_accounting_basis",
            "freshness", "schedule", "volume", "project_usage", "temp_tars", "images",
            "backups", "last_cleanup"})
        self.assertEqual(set(summary["freshness"]), {"generated_at_ms", "age_ms", "stale"})
        self.assertEqual(set(summary["schedule"]), {
            "interval_hours", "last_attempt_ms", "last_attempt_result", "last_success_ms",
            "last_backup_id", "last_error", "next_run_ms", "scheduler_installed",
            "scheduler_kind", "scheduler_evidence", "last_scheduled_trigger_ms",
            "next_run_estimated_ms"})
        self.assertEqual(set(summary["volume"]), {
            "total_bytes", "used_bytes", "free_bytes", "known", "alias"})
        self.assertEqual(set(summary["images"]), {
            "kanjia_count", "total_bytes", "current_tag", "current_id", "rollback_tag",
            "rollback_id", "rollback_known"})
        self.assertEqual(set(summary["backups"]), {
            "auto_sets", "restorable_sets", "minimum_restore_points", "auto_max",
            "max_age_days", "max_bytes",
            "total_bytes", "legacy_files", "legacy_bytes", "pinned", "valid_bytes",
            "invalid_sets", "latest_valid_at_ms", "latest_valid_age_ms", "protected_sets",
            "protected_bytes", "over_budget", "over_budget_reason", "restore_points"})
        self.assertEqual(set(summary["last_cleanup"]), {
            "at_ms", "result", "freed_bytes", "planned_bytes", "estimate_freed_bytes",
            "removed_images", "removed_backups", "removed_tars",
            "removed_item_logical_bytes", "actual_physical_reclaim_bytes",
            "actual_freed_bytes"})
        self.assertEqual(summary["status"], "ok")
        self.assertEqual(summary["max_age_days"], self.hk.AUTO_BACKUP_MAX_AGE_DAYS)
        self.assertEqual(summary["backups"]["max_bytes"], self.hk.AUTO_BACKUP_MAX_BYTES)
        self.assertTrue(summary["volume"]["known"])
        self.assertEqual(summary["volume"]["alias"], "data-volume")
        self.assertEqual(summary["backups"]["latest_valid_at_ms"], now - DAY_MS)
        self.assertGreaterEqual(summary["backups"]["latest_valid_age_ms"], DAY_MS)
        self.assertEqual(summary["temp_tars"], {"count": 0, "bytes": 0})

        temp_inv = self.inv([self.set_row("s1", now - DAY_MS), self.set_row("s2", now - 2 * DAY_MS)])
        temp_inv["temp_tars"] = [
            {"name": "kanjia-image-a.tar", "bytes": 11},
            {"name": "kanjia-image-b.tar", "bytes": 22},
        ]
        temp_summary = self.hk.write_summary(temp_inv)
        self.assertEqual(temp_summary["temp_tars"], {"count": 2, "bytes": 33})
        mixed = self.inv([self.set_row("valid-old", now - 5 * DAY_MS),
                          self.set_row("invalid-new", now, valid=False)])
        mixed_summary = self.hk.write_summary(mixed)
        self.assertEqual(mixed_summary["backups"]["latest_valid_at_ms"], now - 5 * DAY_MS)
        self.assertGreaterEqual(mixed_summary["backups"]["latest_valid_age_ms"], 5 * DAY_MS)

        big = [self.set_row("b%d" % i, now - i * DAY_MS, size=3 << 30) for i in (1, 2, 3)]
        over = self.hk.write_summary(self.inv(big))
        self.assertEqual(over["status"], "partial")
        self.assertTrue(over["over_budget"])
        self.assertIn("AUTO_BACKUP_MAX_BYTES", over["over_budget_reason"])
        self.assertEqual(over["valid_bytes"], 9 << 30)

    def test_summary_estimate_vs_actual_and_schedule(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("s1", now - 1 * DAY_MS), self.set_row("s2", now - 2 * DAY_MS),
                self.set_row("s3", now - 3 * DAY_MS)]
        inv = self.inv(sets)
        plan = self.hk.build_plan(inv)
        bs = {"last_attempt_ms": now, "last_success_ms": now, "last_result": "ok",
              "last_backup_id": "bk-x"}
        summary = self.hk.write_summary(inv, {"at_ms": now, "result": "ok", "freed_bytes": 100,
                                               "planned_bytes": 150, "removed_images": 0,
                                               "removed_backups": 1, "removed_tars": 0}, plan, bs)
        self.assertEqual(summary["estimate_freed_bytes"], 150)
        # Legacy freed_bytes is a logical sum, never physical reclaim.
        self.assertEqual(summary["removed_item_logical_bytes"], 100)
        self.assertIsNone(summary["actual_physical_reclaim_bytes"])
        self.assertIsNone(summary["actual_freed_bytes"])
        self.assertIsNone(summary["freed_delta_bytes"])
        self.assertEqual(summary["safe_cleanable_bytes"], plan["totals"]["bytes"])
        self.assertIsNone(summary["schedule"]["next_run_ms"])
        self.assertEqual(summary["schedule"]["next_run_estimated_ms"],
                         now + self.hk.BACKUP_INTERVAL_HOURS * 3600 * 1000)
        measured = self.hk.write_summary(
            inv, {"at_ms": now, "result": "ok", "removed_item_logical_bytes": 120,
                  "actual_physical_reclaim_bytes": 100, "planned_bytes": 150},
            plan, bs)
        self.assertEqual(measured["removed_item_logical_bytes"], 120)
        self.assertEqual(measured["actual_physical_reclaim_bytes"], 100)
        self.assertEqual(measured["actual_freed_bytes"], 100)
        self.assertEqual(measured["freed_delta_bytes"], -50)
        self.assertFalse(summary["freshness"]["stale"])
        self.assertEqual(summary["images"]["current_tag"], "v0.36.86")
        self.assertEqual(summary["images"]["rollback_tag"], "v0.36.85")
        self.assertTrue(os.path.exists(self.hk.SUMMARY))
        with open(self.hk.SUMMARY, encoding="utf-8") as f:
            persisted = json.load(f)
        self.assertEqual(persisted["schema_version"], 1)
        self.assertEqual(persisted["generated_at_ms"], measured["generated_at_ms"])
        self.assertEqual(persisted["freed_delta_bytes"], -50)

    # --- Round 65: honest space accounting / scheduler / restore readiness ---
    def test_logical_bytes_are_never_reported_as_physical(self):
        now = int(time.time() * 1000)
        for i, name in enumerate(("s1", "s2", "s3", "s4"), 1):
            self.make_set(name, now - i * DAY_MS)
        imgs = self.image_rows(FULL_CUR, FULL_RB, None)
        plan = self.hk.build_plan(self.inv(self.hk.backup_sets(), images=imgs))
        self.save_plan(plan)
        fresh = lambda: self.inv(self.hk.backup_sets(), images=imgs)
        with mock.patch.object(self.hk, "inventory", side_effect=fresh):
            rc, out = self.call(self.hk.cmd_apply, types.SimpleNamespace(plan_id=plan["plan_id"]))
        self.assertEqual(rc, 0, out)
        self.assertIsNone(out["actual_freed_bytes"])
        self.assertIsNone(out["actual_physical_reclaim_bytes"])
        self.assertGreater(out["removed_item_logical_bytes"], 0)
        self.assertIn("logical", out["space_accounting_basis"])
        with open(self.hk.SUMMARY, encoding="utf-8") as f:
            saved = json.load(f)
        lc = saved["last_cleanup"]
        self.assertIsNone(lc["freed_bytes"])
        self.assertIsNone(lc["actual_freed_bytes"])
        self.assertEqual(lc["removed_item_logical_bytes"], out["removed_item_logical_bytes"])
        self.assertEqual(saved["removed_item_logical_bytes"], out["removed_item_logical_bytes"])
        self.assertIsNone(saved["actual_physical_reclaim_bytes"])

    def test_legacy_cleanup_summary_is_read_as_logical_not_physical(self):
        inv = self.inv(self.ready_sets())
        legacy_lc = {"at_ms": 1, "result": "ok", "freed_bytes": 4096, "planned_bytes": 8192}
        summary = self.hk.write_summary(inv, legacy_lc, None, {})
        self.assertEqual(summary["removed_item_logical_bytes"], 4096)
        self.assertIsNone(summary["actual_physical_reclaim_bytes"])
        self.assertIsNone(summary["actual_freed_bytes"])
        self.assertIsNone(summary["freed_delta_bytes"])
        self.assertEqual(summary["estimate_freed_bytes"], 8192)

    def test_stale_same_image_backup_is_rejected_for_pre_deploy(self):
        self.backup_ready()
        now = int(time.time() * 1000)
        self.make_set("bk-old", now - 31 * 60 * 1000, image_id=FULL_CUR)
        inv = self.inv(self.ready_sets())
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_backup_check,
                                types.SimpleNamespace(max_age_ms=30 * 60 * 1000))
        self.assertEqual(rc, 12, out)
        self.assertEqual(out["code"], "PRE_BACKUP_STALE")
        self.assertFalse(out["ok"])
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc2, out2 = self.call(self.hk.cmd_backup_check, types.SimpleNamespace(max_age_ms=None))
        self.assertEqual(rc2, 0, out2)
        self.assertEqual(out2["code"], "OK")
        self.assertEqual(out2["set"], "bk-old")

    def test_restorable_point_requires_matching_image(self):
        self.backup_ready()
        now = int(time.time() * 1000)
        self.make_set("bk-other", now - 10 * 60 * 1000, image_id=FULL_A)
        self.make_set("bk-other2", now - 20 * 60 * 1000, image_id=FULL_A)
        sets = self.hk.backup_sets({"image_ids": [FULL_CUR], "live_schema": 1,
                                    "live_config_sha": self.hk._current_config_sha()})
        self.assertEqual(len(sets), 2)
        for s in sets:
            self.assertTrue(s["valid"], s["reason"])
            self.assertFalse(s["restore_ready"])
            self.assertFalse(s["image_compatible"])
            self.assertIn("image_missing", s["reasons"])
        inv = self.inv(sets)
        summary = self.hk.write_summary(inv)
        self.assertEqual(summary["backups"]["auto_sets"], 2)
        self.assertEqual(summary["backups"]["restorable_sets"], 0)
        self.assertFalse(summary["minimum_restore_points"])
        self.assertFalse(summary["backups"]["minimum_restore_points"])
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_backup_check, types.SimpleNamespace(max_age_ms=None))
        self.assertEqual(rc, 12, out)
        self.assertEqual(out["code"], "PRE_BACKUP_MISSING")

    def test_backup_check_codes_for_schema_config_and_missing(self):
        self.backup_ready()
        now = int(time.time() * 1000)
        with mock.patch.object(self.hk, "inventory", return_value=self.inv([])):
            rc, out = self.call(self.hk.cmd_backup_check, types.SimpleNamespace(max_age_ms=None))
        self.assertEqual(rc, 12)
        self.assertEqual(out["code"], "PRE_BACKUP_MISSING")
        self.make_set("bk-fresh", now - 60 * 1000, image_id=FULL_CUR)
        with mock.patch.object(self.hk, "inventory", return_value=self.inv(self.ready_sets())):
            rc, out = self.call(self.hk.cmd_backup_check, types.SimpleNamespace(max_age_ms=None))
        self.assertEqual(rc, 0, out)
        self.assertEqual(out["code"], "OK")
        self.assertTrue(out["fresh"])
        self.assertTrue(out["restore_ready"])
        con = sqlite3.connect(self.hk.DB)
        con.execute("UPDATE schema_version SET v=2")
        con.commit()
        con.close()
        sets = self.hk.backup_sets({"image_ids": [FULL_CUR, FULL_RB, FULL_OLD],
                                    "live_schema": self.hk._live_schema_version(),
                                    "live_config_sha": self.hk._current_config_sha()})
        inv = self.inv(sets)
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_backup_check, types.SimpleNamespace(max_age_ms=None))
        self.assertEqual(rc, 12, out)
        self.assertEqual(out["code"], "PRE_BACKUP_SCHEMA_MISMATCH")
        con = sqlite3.connect(self.hk.DB)
        con.execute("UPDATE schema_version SET v=1")
        con.commit()
        con.close()
        with open(self.hk.CONFIG, "w", encoding="utf-8") as f:
            f.write("storage: {changed: true}\n")
        sets = self.hk.backup_sets({"image_ids": [FULL_CUR, FULL_RB, FULL_OLD],
                                    "live_schema": self.hk._live_schema_version(),
                                    "live_config_sha": self.hk._current_config_sha()})
        inv = self.inv(sets)
        with mock.patch.object(self.hk, "inventory", return_value=inv):
            rc, out = self.call(self.hk.cmd_backup_check, types.SimpleNamespace(max_age_ms=None))
        self.assertEqual(rc, 12, out)
        self.assertEqual(out["code"], "PRE_BACKUP_CONFIG_CHANGED")
        incomplete = self.inv([])
        incomplete["complete"] = False
        with mock.patch.object(self.hk, "inventory", return_value=incomplete):
            rc, out = self.call(self.hk.cmd_backup_check, types.SimpleNamespace(max_age_ms=None))
        self.assertEqual(rc, 12, out)
        self.assertEqual(out["code"], "PRE_BACKUP_UNVERIFIED")

    def test_backup_max_age_argument_overrides_default(self):
        self.backup_ready()
        now = int(time.time() * 1000)
        self.make_set("bk-recent", now - 31 * 60 * 1000, image_id=FULL_CUR)
        cur = {"tag": "kanjia:v0.36.86", "image": FULL_CUR}
        with mock.patch.object(self.hk, "container_image", return_value=cur):
            rc, out = self.call(self.hk.cmd_backup, types.SimpleNamespace(max_age_ms=30 * 60 * 1000))
        self.assertEqual(rc, 0, out)
        self.assertFalse(out.get("skipped"), out)
        self.assertEqual(out["code"], "BACKUP_CREATED")
        self.assertEqual(len(self.hk.backup_sets()), 2)
        with mock.patch.object(self.hk, "container_image", return_value=cur):
            rc2, out2 = self.call(self.hk.cmd_backup, types.SimpleNamespace(max_age_ms=30 * 60 * 1000))
        self.assertEqual(rc2, 0, out2)
        self.assertTrue(out2["skipped"])
        self.assertEqual(out2["code"], "BACKUP_FRESH")

    def test_unknown_scheduler_is_not_installed(self):
        self.assertEqual(self.hk.probe_scheduler(cron_dirs=[], wants_dirs=[]), (False, None, None))
        wants = os.path.join(self.root, "wants")
        os.makedirs(wants)
        self.assertEqual(self.hk.probe_scheduler(cron_dirs=[], wants_dirs=[wants]), (False, None, None))
        open(os.path.join(wants, self.hk.SCHEDULER_TIMER_UNIT), "w").close()
        installed, kind, evidence = self.hk.probe_scheduler(cron_dirs=[], wants_dirs=[wants])
        self.assertTrue(installed)
        self.assertEqual(kind, "systemd-timer")
        cron = os.path.join(self.root, "cron")
        os.makedirs(cron)
        with open(os.path.join(cron, "kanjia"), "w", encoding="utf-8") as f:
            f.write("17 3 * * * root python3 /opt/kanjia/production_housekeeping.py backup\n")
        installed, kind, evidence = self.hk.probe_scheduler(cron_dirs=[cron], wants_dirs=[])
        self.assertTrue(installed)
        self.assertEqual(kind, "cron")
        other = os.path.join(self.root, "cron2")
        os.makedirs(other)
        with open(os.path.join(other, "unrelated"), "w", encoding="utf-8") as f:
            f.write("0 1 * * * root /bin/true\n")
        self.assertEqual(self.hk.probe_scheduler(cron_dirs=[other], wants_dirs=[]), (False, None, None))

    def test_summary_scheduler_never_presents_estimate_as_installed(self):
        inv = self.inv(self.ready_sets())
        now = int(time.time() * 1000)
        bs = {"last_attempt_ms": now, "last_attempt_result": "ok",
              "last_success_ms": now - 1000, "last_backup_id": "bk"}
        with mock.patch.object(self.hk, "probe_scheduler", return_value=(False, None, None)):
            summary = self.hk.write_summary(inv, None, None, bs)
        sch = summary["schedule"]
        self.assertFalse(sch["scheduler_installed"])
        self.assertIsNone(sch["scheduler_kind"])
        self.assertIsNone(sch["last_scheduled_trigger_ms"])
        self.assertIsNone(sch["next_run_ms"])
        self.assertEqual(sch["next_run_estimated_ms"],
                         now + self.hk.BACKUP_INTERVAL_HOURS * 3600 * 1000)
        with mock.patch.object(self.hk, "probe_scheduler",
                               return_value=(True, "systemd-timer", "/etc/systemd/system/timers.target.wants/x")):
            summary2 = self.hk.write_summary(inv, None, None, bs)
        self.assertTrue(summary2["schedule"]["scheduler_installed"])
        self.assertEqual(summary2["schedule"]["scheduler_kind"], "systemd-timer")
        self.assertEqual(summary2["schedule"]["scheduler_evidence"],
                         "/etc/systemd/system/timers.target.wants/x")

    def test_ready_sets_helper_uses_live_config(self):
        self.backup_ready()
        self.make_set("bk-1", int(time.time() * 1000) - 60 * 1000, image_id=FULL_CUR)
        rows = self.ready_sets()
        self.assertEqual(len(rows), 1)
        self.assertTrue(rows[0]["restore_ready"], rows[0])
        self.assertTrue(rows[0]["schema_match"])
        self.assertTrue(rows[0]["config_match"])


if __name__ == "__main__":
    unittest.main()
