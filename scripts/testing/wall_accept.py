#!/usr/bin/env python3
"""Acceptance for the live wall: are the tiles actually playing, and can the page
still talk to its own API while they do?

Six `<video>` elements are not six streams. This script measures what the product
claims: per tile, the real frame counter over time (`getVideoPlaybackQuality`),
the decoded size and the honest state word; and from the same page, the latency
of `/api/health`, which is the request that used to queue behind six media
connections.

Exit code 0 only when the expected number of tiles advanced frames between the
two samples and no API probe timed out. Anything less is printed and returned as
a failure, because a wall that only looks right is the bug this exists to catch.

Usage:
  python3 scripts/testing/wall_accept.py --base http://127.0.0.1:18780 \
      --password "$KANJIA_ADMIN_PASS" --expect 6 --layout 6 --out wall.json
"""
import argparse
import json
import os
import sys
import time
import urllib.request

TILES_JS = """() => [...document.querySelectorAll('.tile')].map((t) => {
  const v = t.querySelector('video');
  const q = v && v.getVideoPlaybackQuality ? v.getVideoPlaybackQuality() : null;
  const idle = t.querySelector('[data-role="idle"]');
  const state = t.querySelector('[data-role="state"]');
  return {
    lens: t.dataset.lens || '',
    w: v ? v.videoWidth : 0,
    h: v ? v.videoHeight : 0,
    ready: v ? v.readyState : 0,
    frames: q ? q.totalVideoFrames : 0,
    idle: idle && !idle.classList.contains('hide') ? idle.textContent.trim() : '',
    state: state ? state.textContent.trim() : '',
  };
})"""

PROBE_JS = """async (n) => {
  const out = [];
  for (let i = 0; i < n; i++) {
    const t0 = performance.now();
    let status = 0, err = '';
    const ctl = new AbortController();
    const timer = setTimeout(() => ctl.abort(), 15000);
    try {
      const r = await fetch('/api/health', {cache: 'no-store', signal: ctl.signal});
      status = r.status;
      await r.text();
    } catch (e) { err = String((e && e.name) || e); }
    finally { clearTimeout(timer); }
    out.push({ms: Math.round((performance.now() - t0) * 10) / 10, status, err});
    await new Promise((r) => setTimeout(r, 250));
  }
  return out;
}"""


def login(base, password):
    body = json.dumps({"username": "admin", "password": password}).encode()
    req = urllib.request.Request(base + "/api/auth/login", data=body,
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=20) as r:
        return json.loads(r.read().decode())["token"]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="http://127.0.0.1:18780")
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", ""))
    ap.add_argument("--expect", type=int, default=6, help="tiles that must advance frames")
    ap.add_argument("--layout", default="6", help="value for #lvLayout (auto/1/2/4/6/9/16)")
    ap.add_argument("--settle", type=float, default=15.0, help="seconds before the first sample")
    ap.add_argument("--gap", type=float, default=8.0, help="seconds between the two samples")
    ap.add_argument("--api-samples", type=int, default=8)
    ap.add_argument("--out", default="wall-accept.json")
    ap.add_argument("--channel", default="", help="playwright browser channel, e.g. chrome")
    a = ap.parse_args()

    if not a.password:
        print("no admin password: pass --password or set KANJIA_ADMIN_PASS", file=sys.stderr)
        return 2

    from playwright.sync_api import sync_playwright

    token = login(a.base, a.password)
    out = {"base": a.base, "started_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
           "expect": a.expect, "layout": a.layout}

    with sync_playwright() as p:
        launch = {"headless": True}
        if a.channel:
            launch["channel"] = a.channel
        b = p.chromium.launch(**launch)
        ctx = b.new_context(viewport={"width": 1440, "height": 900})
        ctx.add_init_script("localStorage.setItem('kanjia_token', %s)" % json.dumps(token))
        page = ctx.new_page()
        page.goto(a.base + "/#/live", wait_until="commit", timeout=90000)
        page.wait_for_selector(".grid-live .tile", timeout=90000)
        page.select_option("#lvLayout", a.layout)
        page.wait_for_timeout(int(a.settle * 1000))
        first = page.evaluate(TILES_JS)
        out["api"] = page.evaluate(PROBE_JS, a.api_samples)
        page.wait_for_timeout(int(a.gap * 1000))
        second = page.evaluate(TILES_JS)
        out["first"], out["second"] = first, second
        try:
            out["count_text"] = page.evaluate("() => (document.querySelector('#lvCount')||{}).textContent || ''")
        except Exception:
            out["count_text"] = ""
        ctx.close()
        b.close()

    before = {t["lens"]: t["frames"] for t in first}
    playing = [t for t in second
               if t["w"] > 0 and t["frames"] > before.get(t["lens"], 0)]
    out["playing"] = len(playing)
    out["tiles"] = len(second)
    timeouts = [r for r in out["api"] if r["err"] or r["status"] != 200]
    out["api_timeouts"] = len(timeouts)
    out["finished_at"] = time.strftime("%Y-%m-%dT%H:%M:%S%z")

    with open(a.out, "w", encoding="utf-8") as fh:
        json.dump(out, fh, ensure_ascii=False, indent=1)

    print("tiles=%d playing=%d expect=%d api_timeouts=%d"
          % (out["tiles"], out["playing"], a.expect, len(timeouts)))
    for t in second:
        print("  %-24s %sx%s ready=%s frames=%s idle=%r state=%r"
              % (t["lens"][:24], t["w"], t["h"], t["ready"], t["frames"], t["idle"], t["state"]))
    print("api:", [(r["ms"], r["status"], r["err"]) for r in out["api"]])
    print("wrote", a.out)

    ok = out["playing"] >= a.expect and not timeouts
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
