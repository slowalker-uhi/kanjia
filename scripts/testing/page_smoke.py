"""Open every top-level page in a real browser and fail on a rendering error.

The v0.36.29 regression was a missing import in overview.js: the module threw
`lensState is not defined` and the page rendered its error banner instead of the
dashboard. Syntax checks cannot see that, so this smoke test loads each page and
requires both a clean console and a visible business anchor.

Usage: py -3 scripts/testing/page_smoke.py --base http://127.0.0.1:8600 --channel chrome
       py -3 scripts/testing/page_smoke.py --base http://127.0.0.1:8600 --user admin --password ...
"""
import argparse
import json
import os
import sys
import urllib.request

from playwright.sync_api import sync_playwright

PAGES = [
    ("#/overview", "#view .cards, #view .stat, #view .card", "概览"),
    ("#/live", "#view .grid-live, #view .tile, #view .empty", "实时"),
    ("#/playback", "#view #wsBar, #view #wsGridCard, #view .pb-side, #view .timeline, #view .empty", "回放"),
    ("#/events", "#view .ev-card, #view .ev-list, #view .empty", "事件"),
    ("#/cameras", "#view .cam-row, #view .cam, #view .empty", "相机"),
    ("#/ops", "#opsTabs, #view .seg, #view .empty", "运维"),
    ("#/settings", "#view .set-nav, #view .set, #view .empty", "设置"),
]

# Per-camera capability answers are not page failures: a camera without PTZ
# replies 4xx/5xx on /api/ptz/, and an offline camera replies 503 on
# /api/preview. Both are surfaced in the UI where they belong.
IGNORED_API = ("/api/ptz/", "/api/preview")


def login(base, user, password):
    """Ask the instance for a token.

    Without one every page renders the login form, which has no business anchor
    and made the first release-gate run report seven failures that were really
    one missing credential.
    """
    body = json.dumps({"username": user, "password": password}).encode()
    req = urllib.request.Request(base.rstrip("/") + "/api/auth/login", data=body,
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=20) as r:
        return json.load(r).get("token") or ""


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default=os.environ.get("KJ_BASE", "http://127.0.0.1:8600"))
    ap.add_argument("--token", default=os.environ.get("KJ_TOKEN", ""))
    ap.add_argument("--user", default=os.environ.get("KJ_USER", ""))
    ap.add_argument("--password", default=os.environ.get("KJ_PASS", ""))
    ap.add_argument("--channel", default=os.environ.get("KJ_CHANNEL", ""))
    ap.add_argument("--out", default="")
    args = ap.parse_args()

    token = args.token
    if not token and args.user and args.password:
        token = login(args.base, args.user, args.password)
        if not token:
            print("page_smoke: login returned no token", file=sys.stderr)
            return 2

    results = []
    with sync_playwright() as pw:
        kwargs = {"channel": args.channel} if args.channel else {}
        browser = pw.chromium.launch(**kwargs)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        if token:
            ctx.add_init_script("localStorage.setItem('kanjia_token', %s)" % json.dumps(token))
        page = ctx.new_page()
        errors = []
        bad = []

        def note_console(m):
            if m.type != "error":
                return
            # Generic "Failed to load resource" lines are judged by the response
            # listener below, where the URL is known (a camera without PTZ answers
            # 400 on the capability probe, KJ-UI-R26-002).
            if m.text.startswith("Failed to load resource"):
                return
            errors.append(m.text)

        page.on("console", note_console)
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.on("response", lambda r: bad.append("%d %s" % (r.status, r.url))
                if r.status >= 400 and "/api/" in r.url else None)
        for route, anchor, name in PAGES:
            errors.clear()
            bad.clear()
            page.goto(args.base + "/" + route, wait_until="commit", timeout=30000)
            try:
                page.wait_for_selector(anchor, timeout=15000)
                found = True
            except Exception:  # noqa: BLE001 - reported, not raised
                found = False
            banner = page.evaluate("() => { const b = document.querySelector('.render-error, .err-banner'); return b ? b.innerText.slice(0, 200) : ''; }")
            results.append({"route": route, "page": name, "anchor": found,
                            "errors": list(errors)[:5], "bad_responses": list(bad)[:5],
                            "banner": banner})
        ctx.close()
        browser.close()

    fatal = []
    for r in results:
        bad = [b for b in r["bad_responses"] if not any(k in b for k in IGNORED_API)]
        if not r["anchor"] or r["errors"] or r["banner"] or bad:
            fatal.append({"route": r["route"], "anchor": r["anchor"], "errors": r["errors"],
                          "bad_responses": bad, "banner": r["banner"]})
    ok = not fatal
    out = {"ok": ok, "fatal": fatal, "pages": results}
    if args.out:
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(out, f, indent=2, ensure_ascii=False)
    print(json.dumps(out, indent=2, ensure_ascii=False))
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
