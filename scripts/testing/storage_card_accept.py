"""Round 64 C2 acceptance: settings storage card from real /api/maintenance/housekeeping.

Writes labeled housekeeping summary fixtures into the LAB data dir (the same
file the host script would write), then checks both the API and the rendered
settings card. Fixtures are LAB ONLY and labeled in the output artifact; the
production host writes its own summary with scripts/production_housekeeping.py.

Usage:
  python3 scripts/testing/storage_card_accept.py --base http://127.0.0.1:18780 \
      --password "$KANJIA_ADMIN_PASS" --data-dir runs/lab/data --out storage-card.json
"""
import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.request

from playwright.sync_api import sync_playwright


def login(base, user, password):
    body = json.dumps({"username": user, "password": password}).encode()
    req = urllib.request.Request(base.rstrip("/") + "/api/auth/login", data=body,
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=20) as r:
        return json.load(r).get("token") or ""


def api(base, token, path):
    req = urllib.request.Request(base.rstrip("/") + path,
                                 headers={"Authorization": "Bearer " + token})
    try:
        with urllib.request.urlopen(req, timeout=20) as r:
            return json.loads(r.read().decode() or "{}")
    except urllib.error.HTTPError as e:
        return {"status": e.code, "error": e.read().decode(errors="replace")[:300]}


def fixture_ok(now):
    return {
        "schema_version": 1, "generated_at_ms": now, "status": "ok",
        "error": None, "errors": [],
        "rollback_known": True, "minimum_restore_points": True,
        "invalid_sets": 0, "valid_bytes": 3200000000, "max_age_days": 30,
        "safe_cleanable_bytes": 5000000000,
        "over_budget": False, "over_budget_reason": None,
        "estimate_freed_bytes": 5000000000, 
        
        "freshness": {"generated_at_ms": now, "age_ms": 5000, "stale": False},
        "schedule": {"interval_hours": 24, "last_attempt_ms": now - 3600000,
                     "last_attempt_result": "ok", "last_success_ms": now - 3600000,
                     "last_backup_id": "auto-lab-001", "last_error": None,
                     "next_run_ms": now + 20 * 3600000},
        "volume": {"known": True, "alias": "data-volume", "total_bytes": 1000000000000,
                   "used_bytes": 200000000000, "free_bytes": 800000000000},
        "project_usage": {"total_bytes": 120000000000, "complete": True, "parts": [
            {"key": "recordings", "bytes": 90000000000, "ok": True},
            {"key": "backups", "bytes": 20000000000, "ok": True},
            {"key": "temp", "bytes": 3000000, "ok": True}]},
        "temp_tars": {"count": 2, "bytes": 3000000},
        "images": {"kanjia_count": 2, "total_bytes": 1500000000,
                   "current_tag": "v0.36.87", "current_id": "sha256:" + "a" * 64,
                   "rollback_tag": "v0.36.86", "rollback_id": "sha256:" + "b" * 64,
                   "rollback_known": True},
        "backups": {"auto_sets": 2, "restorable_sets": 2, "minimum_restore_points": True, "auto_max": 3,
                    "max_age_days": 30, "max_bytes": 6442450944, "total_bytes": 20000000000,
                    "legacy_files": 1, "legacy_bytes": 1000000, "pinned": 0,
                    "valid_bytes": 3200000000, "invalid_sets": 0, "protected_sets": 1,
                    "protected_bytes": 1600000000, "over_budget": False,
                    "over_budget_reason": None, "latest_valid_at_ms": now - 3600000,
                    "latest_valid_age_ms": 3600000},
        "last_cleanup": {"at_ms": now - 7200000, "result": "ok", "freed_bytes": 4500000000, "removed_item_logical_bytes": 4500000000, "actual_physical_reclaim_bytes": None,
                         "planned_bytes": 5000000000, "estimate_freed_bytes": 5000000000,
                         "removed_images": 0, "removed_backups": 0, "removed_tars": 1},
    }


def fixture_degraded(now):
    f = fixture_ok(now)
    f.update({
        "status": "partial", "error": "docker inventory incomplete",
        "errors": ["docker inventory incomplete"],
        "rollback_known": False, "minimum_restore_points": False, "invalid_sets": 2,
        "over_budget": True, "over_budget_reason": "protected backups exceed AUTO_BACKUP_MAX_BYTES",
        "safe_cleanable_bytes": None, "estimate_freed_bytes": None,
        "actual_freed_bytes": None, "freed_delta_bytes": None,
    })
    f["backups"].update({
        "auto_sets": 1, "restorable_sets": 0, "minimum_restore_points": False, "invalid_sets": 2,
        "over_budget": True, "over_budget_reason": "protected backups exceed AUTO_BACKUP_MAX_BYTES",
        "total_bytes": None, "latest_valid_at_ms": None, "latest_valid_age_ms": None,
    })
    f["images"]["rollback_known"] = False
    f["last_cleanup"] = {"at_ms": None, "result": None, "freed_bytes": None}
    return f


def fixture_stale(now):
    f = fixture_ok(now)
    f["generated_at_ms"] = now - 7200000
    f["status"] = "stale"
    f["freshness"] = {"generated_at_ms": now - 7200000, "age_ms": 7200000, "stale": True}
    return f


def fixture_old_schema(now):
    return {
        "schema_version": 1, "generated_at_ms": now, "status": "ok",
        "volume": {"total_bytes": 1000, "used_bytes": 100, "free_bytes": 900},
        "project_usage": {"total_bytes": 50, "complete": True,
                          "parts": [{"key": "recordings", "bytes": 40}]},
        "images": {"kanjia_count": 2, "total_bytes": 500, "current_tag": "v0.36.85",
                   "rollback_tag": "v0.36.84"},
        "backups": {"auto_sets": 1, "auto_max": 3, "total_bytes": 20, "legacy_files": 2,
                    "legacy_bytes": 10, "pinned": 0},
        "last_cleanup": {"at_ms": now - 60000, "result": "ok", "freed_bytes": 0,
                         "removed_images": 0, "removed_backups": 0, "removed_tars": 0},
    }


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default=os.environ.get("KJ_BASE", "http://127.0.0.1:18780"))
    ap.add_argument("--user", default=os.environ.get("KJ_USER", "admin"))
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", ""))
    ap.add_argument("--data-dir", required=True)
    ap.add_argument("--out", default="")
    ap.add_argument("--channel", default=os.environ.get("KJ_CHANNEL", ""))
    args = ap.parse_args()

    token = login(args.base, args.user, args.password)
    if not token:
        print("storage_card_accept: login failed", file=sys.stderr)
        return 2

    path = os.path.join(args.data_dir, "maintenance", "housekeeping-summary.json")
    os.makedirs(os.path.dirname(path), exist_ok=True)

    def write_fixture(obj):
        tmp = path + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(obj, f, ensure_ascii=False)
        os.replace(tmp, path)

    checks = []

    def check(case, name, ok, detail=""):
        checks.append({"case": case, "name": name, "ok": bool(ok),
                       "detail": str(detail)[:400]})
        return bool(ok)

    now = int(time.time() * 1000)
    cases = [
        ("missing", None, ["尚无宿主统计"], ["已用 0"]),
        ("ok", fixture_ok(now),
         ["回滚状态：已确认", "2 / 3 个恢复点", "计划估算可清理：", "最近已移除项目逻辑大小：", "物理回收：未知（未做同卷独占测量）"],
         ["回滚镜像未知", "保护集超出预算", "可恢复自动备份不足", "摘要错误"]),
        ("degraded", fixture_degraded(now),
         ["回滚镜像未知", "可恢复自动备份不足 2 个恢复点", "保护集超出预算",
          "无效自动备份 2 套", "摘要错误：docker inventory incomplete",
          "状态 partial", "计划估算可清理：未知", "最近已移除项目逻辑大小：未知"],
         ["回滚状态：已确认"]),
        ("stale", fixture_stale(now), ["已过期", "状态 stale"], []),
        ("old_schema", fixture_old_schema(now),
         ["回滚状态未知", "恢复点是否达标未知", "保护集预算状态未知",
          "计划估算可清理：未知", "最近有效备份：未知", "无效 未知 套"],
         ["回滚状态：已确认"]),
    ]
    out = {"ok": False, "base": args.base, "lab_fixtures": True,
           "note": "housekeeping summary fixtures written into the LAB data dir; LAB only",
           "checks": checks, "cases": {}}

    with sync_playwright() as pw:
        kwargs = {"channel": args.channel} if args.channel else {}
        browser = pw.chromium.launch(**kwargs)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        ctx.add_init_script("localStorage.setItem('kanjia_token', %s)" % json.dumps(token))
        page = ctx.new_page()
        try:
            for name, obj, must_show, must_not in cases:
                if obj is None:
                    if os.path.exists(path):
                        os.remove(path)
                else:
                    write_fixture(obj)
                api_out = api(args.base, token, "/api/maintenance/housekeeping")
                if name == "missing":
                    check(name, "API reports unavailable with reason",
                          api_out.get("available") is False and bool(api_out.get("reason")),
                          api_out.get("reason"))
                else:
                    check(name, "API reports available", api_out.get("available") is True,
                          api_out.get("reason"))
                    if name == "stale":
                        check(name, "API marks the summary stale", api_out.get("stale") is True,
                              api_out.get("stale"))
                page.goto(args.base + "/#/settings?sec=rec", wait_until="load", timeout=30000)
                page.reload(wait_until="load", timeout=30000)
                page.wait_for_selector("[data-hk-card]", timeout=30000)
                try:
                    page.wait_for_function(
                        "(m) => { const el = document.querySelector('[data-hk-card]'); return el && el.innerText.includes(m); }",
                        arg=must_show[0], timeout=20000)
                except Exception:
                    pass
                text = page.inner_text("[data-hk-card]")
                out["cases"][name] = text[:4000]
                for marker in must_show:
                    check(name, "card shows %s" % marker, marker in text, text[:200])
                for bad in must_not:
                    check(name, "card does not show %s" % bad, bad not in text, "")
        except Exception as e:  # noqa: BLE001
            out["exception"] = repr(e)[:600]
            check("flow", "UI flow completed", False, repr(e)[:400])
        finally:
            try:
                if os.path.exists(path):
                    os.remove(path)
            except OSError:
                pass
            ctx.close()
            browser.close()

    out["ok"] = all(c["ok"] for c in checks)
    if args.out:
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(out, f, indent=2, ensure_ascii=False)
    print(json.dumps({"ok": out["ok"], "failed": [c for c in checks if not c["ok"]]},
                     ensure_ascii=False, indent=2))
    return 0 if out["ok"] else 1


if __name__ == "__main__":
    sys.exit(main())
