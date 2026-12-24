#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Regression tests for the bounded production housekeeping script (Round 63).

Covers the R62/R63 external-review counterexamples:
  * a manifest alone is not a recovery point (real DB/config/sha/integrity)
  * the newest valid backup and the newest automatic set are never eligible
  * a plan item is rejected when a fresh inventory makes it protected
  * without a verified rollback record no image is eligible
  * a rollback image referenced by the deployment state is protected
"""
import hashlib
import importlib.util
import json
import os
import shutil
import sqlite3
import sys
import tempfile
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "production_housekeeping.py")
DAY_MS = 24 * 3600 * 1000


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 16), b""):
            h.update(chunk)
    return h.hexdigest()


def make_db(path):
    con = sqlite3.connect(path)
    con.execute("CREATE TABLE IF NOT EXISTS t (id INTEGER PRIMARY KEY, v TEXT)")
    con.execute("INSERT INTO t (v) VALUES ('x')")
    con.commit()
    con.close()


class HousekeepingTests(unittest.TestCase):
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

    def make_set(self, name, created_ms, image_id="sha256:" + "a" * 64, auto=True, pinned=False):
        d = os.path.join(self.hk.AUTOBACK, name)
        os.makedirs(d, exist_ok=True)
        db = os.path.join(d, "kanjia.db")
        cfg = os.path.join(d, "config.yaml")
        make_db(db)
        with open(cfg, "w", encoding="utf-8") as f:
            f.write("storage: {}\n")
        manifest = {
            "schema_version": 1, "backup_id": name, "created_at_ms": created_ms,
            "tag": "kanjia:v0.36.86", "image_id": image_id, "pinned": pinned, "auto": auto,
            "db_bytes": os.path.getsize(db), "db_sha256": sha256(db),
            "config_sha256": sha256(cfg),
        }
        with open(os.path.join(d, "manifest.json"), "w", encoding="utf-8") as f:
            json.dump(manifest, f)
        return d

    def inv(self, sets, images=None, rollback_known=True, current_id="sha256:cur", rollback_id="sha256:rb"):
        now = int(time.time() * 1000)
        if images is None:
            images = [
                {"tag": "kanjia:v0.36.86", "id": current_id, "size": "500MB", "created": "", "current": True, "rollback": False, "container_ref": True},
                {"tag": "kanjia:v0.36.85", "id": rollback_id, "size": "500MB", "created": "", "current": False, "rollback": rollback_known, "container_ref": False},
                {"tag": "kanjia:v0.36.84", "id": "sha256:old", "size": "500MB", "created": "", "current": False, "rollback": False, "container_ref": False},
            ]
        return {
            "schema_version": 1, "generated_at_ms": now, "root": self.root, "complete": True, "errors": [],
            "volume": {"total_bytes": 0, "used_bytes": 0, "free_bytes": 0, "mount": "x"},
            "project_usage": {"total_bytes": 0, "complete": True, "parts": []},
            "images": {"kanjia_count": len(images), "total_bytes": 0, "current_tag": "kanjia:v0.36.86",
                       "current_id": current_id, "rollback_tag": "kanjia:v0.36.85", "rollback_id": rollback_id,
                       "rollback_known": rollback_known, "list": images},
            "containers": [], "env_tag": "kanjia:v0.36.86", "log_config": "",
            "backups": {"sets": sets, "legacy": [], "auto_max": 3, "max_age_days": 30, "max_bytes": 6 << 30},
            "temp_tars": [], "lock_present": False,
        }

    def set_row(self, name, created_ms, valid=True, pinned=False, image_id="sha256:old", size=1000):
        return {"id": name, "valid": valid, "reason": "", "bytes": size, "created_at_ms": created_ms,
                "tag": "kanjia:v0.36.86", "pinned": pinned, "auto": True,
                "db_sha256": "x", "image_id": image_id}

    # --- manifest alone is not a recovery point ---------------------------
    def test_manifest_alone_is_invalid(self):
        d = os.path.join(self.hk.AUTOBACK, "bk-alone")
        os.makedirs(d)
        with open(os.path.join(d, "manifest.json"), "w", encoding="utf-8") as f:
            json.dump({"schema_version": 1, "backup_id": "bk-alone", "created_at_ms": 1,
                       "tag": "kanjia:v0.36.86", "image_id": "sha256:" + "a" * 64, "pinned": False,
                       "auto": True, "db_bytes": 1, "db_sha256": "b" * 64, "config_sha256": "c" * 64}, f)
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

    def test_valid_set_passes(self):
        now = int(time.time() * 1000)
        self.make_set("bk-ok", now)
        rows = self.hk.backup_sets()
        self.assertEqual(len(rows), 1)
        self.assertTrue(rows[0]["valid"], rows[0]["reason"])

    # --- plan protects newest / revalidation --------------------------------
    def test_plan_revalidation_rejects_newly_protected_backup(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("s1", now - 1 * DAY_MS), self.set_row("s2", now - 2 * DAY_MS),
                self.set_row("s3", now - 3 * DAY_MS), self.set_row("s4", now - 4 * DAY_MS)]
        inv = self.inv(sets)
        plan = self.hk.build_plan(inv)
        ids = [i["id"] for i in plan["items"] if i["kind"] == "backup_set"]
        self.assertEqual(ids, ["s4"], "only the 4th (over count) set is eligible")
        # Newest set turns invalid: s4 is now within the protected top-3.
        sets2 = [self.set_row("s1", now - 1 * DAY_MS, valid=False), self.set_row("s2", now - 2 * DAY_MS),
                 self.set_row("s3", now - 3 * DAY_MS), self.set_row("s4", now - 4 * DAY_MS)]
        inv2 = self.inv(sets2)
        fresh = self.hk.build_plan(inv2)
        item = [i for i in plan["items"] if i["kind"] == "backup_set"][0]
        ok, why = self.hk.validate_item(item, inv2, fresh)
        self.assertFalse(ok)
        self.assertIn("protected", why)

    def test_plan_protects_newest_valid_and_pinned(self):
        now = int(time.time() * 1000)
        sets = [self.set_row("s1", now - 1 * DAY_MS), self.set_row("s2", now - 2 * DAY_MS),
                self.set_row("s3", now - 3 * DAY_MS), self.set_row("s4", now - 40 * DAY_MS),
                self.set_row("pin", now - 50 * DAY_MS, pinned=True)]
        plan = self.hk.build_plan(self.inv(sets))
        ids = [i["id"] for i in plan["items"] if i["kind"] == "backup_set"]
        self.assertEqual(ids, ["s4"])
        self.assertNotIn("pin", ids)
        self.assertNotIn("s1", ids)

    # --- images / rollback --------------------------------------------------
    def test_unknown_rollback_protects_all_images(self):
        inv = self.inv([], rollback_known=False)
        plan = self.hk.build_plan(inv)
        self.assertEqual([i for i in plan["items"] if i["kind"] == "image"], [])

    def test_rollback_image_protected(self):
        inv = self.inv([])
        plan = self.hk.build_plan(inv)
        ids = [i["id"] for i in plan["items"] if i["kind"] == "image"]
        self.assertEqual(ids, ["sha256:old"])
        self.assertIn("sha256:rb", plan["protected_images"])
        self.assertIn("sha256:cur", plan["protected_images"])


if __name__ == "__main__":
    unittest.main()
