#!/usr/bin/env python3
"""Round 67 E1: browser acceptance for the date API failure paths.

What this checks (real DOM, real network routes):
  * a 500 JSON answer on the first days request shows the error state and a
    retry button, and is never rendered as 'no recordings';
  * a failed non-append refresh keeps the previously proven date strip;
  * clicking retry (real button) lets the real 200 through, replaces the list
    and keeps keyboard focus inside the date strip;
  * a late response for an old lens/scope cannot overwrite the new strip;
  * lens A -> B -> A ends on the server's recorded days for A;
  * scope contract: lens= -> scope=lens, lenses= -> scope=lenses, no lens
    filter -> scope=all; modal labels match the scope ('当前镜头' / '已选镜头'
    / '全部可回放镜头').

Usage: py -3 -X utf8 scripts/testing/playback_fail_accept.py \
         --base http://127.0.0.1:18780 --password "$KANJIA_ADMIN_PASS" \
         --chrome "C:/Program Files/Google/Chrome/Application/chrome.exe" \
         --out runs/r67/lab-playback-fail.json
"""
import argparse
import json
import os
import sys
import time
import urllib.parse
import urllib.request

from playwright.sync_api import sync_playwright

FAIL_BODY = json.dumps({"ok": False, "error": "lab injected days failure", "code": "lab_injected"})


def api_json(base, token, path, method="GET", body=None, timeout=30):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base.rstrip("/") + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)


def login(base, user, password):
    body = json.dumps({"username": user, "password": password}).encode()
    req = urllib.request.Request(base.rstrip("/") + "/api/auth/login", data=body,
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=20) as r:
        return json.load(r).get("token") or ""


def days_for(base, token, lens=None, lenses=None):
    q = "limit=60"
    if lens:
        q += "&lens=" + urllib.parse.quote(lens)
    if lenses:
        q += "&lenses=" + urllib.parse.quote(",".join(lenses))
    return api_json(base, token, "/api/recordings/days?" + q)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default=os.environ.get("KJ_BASE", "http://127.0.0.1:18780"))
    ap.add_argument("--token", default=os.environ.get("KJ_TOKEN", ""))
    ap.add_argument("--user", default=os.environ.get("KJ_USER", "admin"))
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", os.environ.get("KJ_PASS", "")))
    ap.add_argument("--chrome", default=os.environ.get("KJ_CHROME", ""))
    ap.add_argument("--out", default="runs/r67/lab-playback-fail.json")
    ap.add_argument("--shots-dir", default="runs/r67/shots-fail")
    ap.add_argument("--timeout", type=int, default=90)
    args = ap.parse_args()

    token = args.token
    if not token and args.password:
        token = login(args.base, args.user, args.password)
    if not token:
        print("playback_fail_accept: no token (pass --password or --token)", file=sys.stderr)
        return 2

    base = args.base.rstrip("/")
    results = []
    shots = []

    def check(name, ok, detail=""):
        results.append({"name": name, "ok": bool(ok), "detail": detail})
        print(("PASS " if ok else "FAIL ") + name + ((" - " + str(detail)) if detail else ""))

    # ---- server truth ----
    all_days = days_for(base, token)
    days_all = all_days.get("days") or []
    if not days_all:
        print("playback_fail_accept: no recorded days on this instance", file=sys.stderr)
        return 2
    latest = sorted(days_all, key=lambda d: d.get("day", ""))[-1]
    lens_a = sorted(latest.get("lenses") or [])[0]
    api_a = days_for(base, token, lens=lens_a)
    keys_a = sorted(d.get("day") for d in (api_a.get("days") or []))
    stats_a = {d.get("day"): d for d in (api_a.get("days") or [])}

    cams = api_json(base, token, "/api/cameras").get("cameras") or []
    view_only = []
    for c in cams:
        for l in c.get("lenses") or []:
            if l.get("record") is False and l.get("id") not in (latest.get("lenses") or []):
                view_only.append(l.get("id"))
    if not view_only:
        print("playback_fail_accept: need a view-only lens for the stale-scope case", file=sys.stderr)
        return 2
    lens_b = view_only[0]
    api_b = days_for(base, token, lens=lens_b)
    keys_b = sorted(d.get("day") for d in (api_b.get("days") or []))

    print("lens_a=%s days=%s; lens_b=%s days=%s" % (lens_a, keys_a, lens_b, keys_b))

    state = {"fail_next": 0, "hold": None, "held": [], "requests": []}

    def handle(route, request):
        q = urllib.parse.parse_qs(urllib.parse.urlparse(request.url).query)
        flat = {k: v[0] for k, v in q.items()}
        rec = {"url": request.url, "params": flat, "at": time.time()}
        if state["fail_next"] > 0:
            state["fail_next"] -= 1
            rec["injected"] = 500
            state["requests"].append(rec)
            route.fulfill(status=500, content_type="application/json", body=FAIL_BODY)
            return
        hold = state["hold"]
        if hold and hold(q):
            rec["held"] = True
            state["requests"].append(rec)
            state["held"].append({"route": route, "rec": rec})
            return
        try:
            resp = route.fetch()
            body = resp.text()
            rec["status"] = resp.status
            try:
                data = json.loads(body)
                rec["scope"] = data.get("scope")
                rec["days"] = sorted(d.get("day") for d in (data.get("days") or []))
                rec["resp_lenses"] = data.get("lenses")
            except Exception:
                rec["body_head"] = body[:120]
            state["requests"].append(rec)
            route.fulfill(response=resp, body=body)
        except Exception as e:
            rec["error"] = str(e).splitlines()[0][:200]
            state["requests"].append(rec)
            try:
                route.abort()
            except Exception:
                pass

    with sync_playwright() as pw:
        launch = {}
        if args.chrome:
            launch["executable_path"] = args.chrome
        browser = pw.chromium.launch(**launch)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        ctx.add_init_script(
            "localStorage.setItem('kanjia_token', %s);" % json.dumps(token) +
            "localStorage.setItem('kanjia_theme','dark');" +
            "localStorage.setItem('kanjia_pb_density','screen');" +
            "localStorage.removeItem('kanjia_days_scope');")
        page = ctx.new_page()
        page_errors = []
        page.on("pageerror", lambda e: page_errors.append(str(e)))
        page.route("**/api/recordings/days*", handle)

        def reqs_from(n):
            return state["requests"][n:]

        def wait_req(pred, since, timeout=30):
            t0 = time.time()
            while time.time() - t0 < timeout:
                for r in reqs_from(since):
                    if pred(r):
                        return r
                page.wait_for_timeout(120)
            return None

        def shot(name, w, h, st):
            page.set_viewport_size({"width": w, "height": h})
            page.wait_for_timeout(450)
            os.makedirs(args.shots_dir, exist_ok=True)
            path = os.path.join(args.shots_dir, "%s-%dx%d.png" % (name, w, h))
            page.screenshot(path=path, full_page=False)
            shots.append({"path": path.replace("\\", "/"), "name": name,
                          "viewport": "%dx%d" % (w, h), "state": st})
            print("SHOT " + path)

        def strip_state():
            return page.evaluate("""() => ({
              days: [...document.querySelectorAll('#wsDays [data-day]')].map((b) => b.dataset.day),
              text: (document.querySelector('#wsDays') || {}).innerText || '',
              status: (document.querySelector('#wsDaysStatus') || {}).textContent || '',
              tag: (document.querySelector('#wsDaysScopeTag') || {}).textContent || '',
              tagHidden: !!(document.querySelector('#wsDaysScopeTag') || {}).classList && (document.querySelector('#wsDaysScopeTag') || {}).classList.contains('hide'),
              alert: !!document.querySelector('#wsDays [role=alert]'),
              retry: !!document.querySelector('#wsDaysRetry'),
              dayEmptyVisible: !!(document.querySelector('#wsDayEmpty') && !document.querySelector('#wsDayEmpty').classList.contains('hide')),
              active: (() => { const a = document.activeElement; return a ? {tag: a.tagName, id: a.id || '', day: a.dataset ? (a.dataset.day || '') : '', inStrip: !!(document.querySelector('#wsDays') && document.querySelector('#wsDays').contains(a))} : null; })(),
            })""")

        # ---- 1) first days request fails with 500 JSON ----
        state["fail_next"] = 1
        n0 = len(state["requests"])
        page.goto(base + "/#/playback?lens=" + urllib.parse.quote(lens_a), wait_until="domcontentloaded")
        page.wait_for_selector("#wsGridCard", timeout=30000)
        page.wait_for_selector("#wsDays [role=alert]", timeout=30000)
        page.wait_for_selector("#wsDaysRetry", timeout=5000)
        st = strip_state()
        first = wait_req(lambda r: r.get("injected") == 500, n0, timeout=10)
        check("first days request is the single-lens request",
              bool(first) and first["params"].get("lens") == lens_a and "lenses" not in first["params"],
              first and first["params"])
        check("500 JSON shows the date error state",
              st["alert"] and "日期列表加载失败" in st["text"] and "lab injected days failure" in st["text"],
              st["text"][:160])
        check("500 JSON shows the retry button", st["retry"], st["retry"])
        check("failure is not rendered as 'no recordings'",
              "没有录像" not in st["text"] and "没有录像" not in st["status"] and not st["dayEmptyVisible"],
              {"text": st["text"][:80], "status": st["status"], "dayEmpty": st["dayEmptyVisible"]})
        check("failure has no date buttons", not st["days"], st["days"])
        shot("days-error", 1440, 900, "error")
        shot("days-error", 390, 844, "error")
        shot("days-error", 320, 568, "error")

        # ---- 2) retry lets the real 200 through ----
        page.set_viewport_size({"width": 1440, "height": 900})
        page.wait_for_timeout(300)
        n1 = len(state["requests"])
        page.click("#wsDaysRetry")
        page.wait_for_function("() => document.querySelectorAll('#wsDays [data-day]').length > 0 && !document.querySelector('#wsDays [role=alert]')", timeout=30000)
        page.wait_for_timeout(300)
        st = strip_state()
        retry_rec = wait_req(lambda r: r.get("status") == 200 and r["params"].get("lens") == lens_a, n1, timeout=10)
        check("retry sends the same single-lens request", bool(retry_rec), retry_rec and retry_rec["params"])
        check("retry success replaces the strip with API days", sorted(st["days"]) == keys_a,
              {"dom": st["days"], "api": keys_a})
        check("retry success clears the error state", not st["alert"] and not st["retry"], st["text"][:80])
        check("retry success restores the count status", ("共 %d 个有录像日期" % len(keys_a)) in st["status"], st["status"])
        check("focus is reasonable after retry (selected day button)",
              bool(st["active"] and st["active"]["inStrip"] and st["active"]["day"]), st["active"])
        check("single lens days response scope=lens (new contract)",
              bool(retry_rec and retry_rec.get("scope") == "lens"),
              {"scope": retry_rec and retry_rec.get("scope"), "want": "lens", "params": retry_rec and retry_rec["params"]})
        # segment counts rendered by the UI match the API truth
        dom_counts = page.evaluate("""() => Object.fromEntries([...document.querySelectorAll('#wsDays [data-day]')].map((b) => [b.dataset.day, b.innerText.replace(/\\s+/g, ' ').trim()]))""")
        counts_ok = all(("%d 段" % stats_a[k]["segment_count"]) in dom_counts.get(k, "") for k in keys_a)
        check("date buttons show the API segment counts", counts_ok, dom_counts)
        shot("days-recovered", 1440, 900, "recovered")
        shot("days-recovered", 390, 844, "recovered")
        page.set_viewport_size({"width": 1440, "height": 900})
        page.wait_for_timeout(300)

        # ---- 3) failed non-append refresh keeps the old list ----
        state["fail_next"] = 1
        n2 = len(state["requests"])
        page.click('#wsMode button[data-mode="multi"]')
        page.wait_for_function("() => (document.querySelector('#wsMode button.on')||{dataset:{}}).dataset.mode === 'multi'", timeout=10000)
        page.wait_for_selector("#wsDays [role=alert]", timeout=30000)
        page.wait_for_timeout(300)
        st = strip_state()
        failed_multi = wait_req(lambda r: r.get("injected") == 500, n2, timeout=10)
        check("multi mode days request carries lenses=",
              bool(failed_multi) and "lenses" in failed_multi["params"] and "lens" not in failed_multi["params"],
              failed_multi and failed_multi["params"])
        check("failed refresh keeps the old date list", sorted(st["days"]) == keys_a,
              {"dom": st["days"], "api": keys_a})
        check("failed refresh shows error and retry next to the list",
              st["alert"] and st["retry"] and "日期列表加载失败" in st["text"], st["text"][:120])
        check("failed refresh is not 'no recordings'",
              "没有录像" not in st["text"] and not st["dayEmptyVisible"],
              {"text": st["text"][:80], "dayEmpty": st["dayEmptyVisible"]})

        n3 = len(state["requests"])
        page.click("#wsDaysRetry")
        page.wait_for_function("() => document.querySelectorAll('#wsDays [data-day]').length > 0 && !document.querySelector('#wsDays [role=alert]')", timeout=30000)
        page.wait_for_timeout(300)
        st = strip_state()
        retry_multi = wait_req(lambda r: r.get("status") == 200 and "lenses" in r["params"], n3, timeout=10)
        check("retry after failed refresh sends lenses=", bool(retry_multi), retry_multi and retry_multi["params"])
        check("multi lens days response scope=lenses (new contract)",
              bool(retry_multi and retry_multi.get("scope") == "lenses"),
              {"scope": retry_multi and retry_multi.get("scope"), "want": "lenses"})
        check("retry replaces the list and keeps focus in the strip",
              sorted(st["days"]) == keys_a and bool(st["active"] and st["active"]["inStrip"] and st["active"]["day"]),
              {"days": st["days"], "active": st["active"]})

        # ---- 4) scope=all and modal scope labels ----
        page.click("#wsDaysAll")
        page.wait_for_selector(".modal #wsDaysScope", timeout=10000)
        labels = page.evaluate("""() => ({
          ws: (document.querySelector('#wsDaysScope [data-days-scope="workspace"]') || {}).textContent || '',
          all: (document.querySelector('#wsDaysScope [data-days-scope="all"]') || {}).textContent || '',
        })""")
        check("multi mode modal calls the selection '已选镜头'",
              labels["ws"].strip() == "已选镜头" and labels["all"].strip() == "全部可回放镜头", labels)
        st = strip_state()
        check("scope tag in multi mode says 已选镜头",
              (not st["tagHidden"]) and st["tag"] == "统计范围：已选镜头", {"tag": st["tag"], "hidden": st["tagHidden"]})
        n4 = len(state["requests"])
        page.click('#wsDaysScope [data-days-scope="all"]')
        page.wait_for_selector(".modal", state="detached", timeout=10000)
        all_rec = wait_req(lambda r: r.get("status") == 200 and "lens" not in r["params"] and "lenses" not in r["params"], n4, timeout=30)
        page.wait_for_timeout(300)
        st = strip_state()
        check("all-lens days request omits lens/lenses", bool(all_rec), all_rec and all_rec["params"])
        check("all-lens days response scope=all", bool(all_rec and all_rec.get("scope") == "all"),
              all_rec and all_rec.get("scope"))
        check("scope tag says 全部可回放镜头",
              (not st["tagHidden"]) and st["tag"] == "统计范围：全部可回放镜头", st["tag"])
        check("all-lens strip matches API days", sorted(st["days"]) == sorted(d.get("day") for d in days_all),
              {"dom": st["days"], "api": sorted(d.get("day") for d in days_all)})

        page.click("#wsDaysAll")
        page.wait_for_selector(".modal #wsDaysScope", timeout=10000)
        n5 = len(state["requests"])
        page.click('#wsDaysScope [data-days-scope="workspace"]')
        page.wait_for_selector(".modal", state="detached", timeout=10000)
        ws_rec = wait_req(lambda r: r.get("status") == 200 and "lenses" in r["params"], n5, timeout=30)
        check("switching scope back sends lenses=", bool(ws_rec), ws_rec and ws_rec["params"])
        page.wait_for_timeout(300)

        # single mode: lens= request and the modal says 当前镜头
        n6 = len(state["requests"])
        page.click('#wsMode button[data-mode="single"]')
        page.wait_for_function("() => (document.querySelector('#wsMode button.on')||{dataset:{}}).dataset.mode === 'single'", timeout=10000)
        single_rec = wait_req(lambda r: r.get("status") == 200 and r["params"].get("lens") == lens_a and "lenses" not in r["params"], n6, timeout=30)
        page.wait_for_timeout(400)
        check("single mode days request carries lens=", bool(single_rec), single_rec and single_rec["params"])
        check("single lens days response scope=lens (new contract)",
              bool(single_rec and single_rec.get("scope") == "lens"),
              {"scope": single_rec and single_rec.get("scope"), "want": "lens"})
        page.click("#wsDaysAll")
        page.wait_for_selector(".modal #wsDaysScope", timeout=10000)
        single_label = page.evaluate("() => (document.querySelector('#wsDaysScope [data-days-scope=\"workspace\"]') || {}).textContent || ''")
        st = strip_state()
        check("single mode modal calls the selection '当前镜头'", single_label.strip() == "当前镜头", single_label)
        check("scope tag in single mode says 当前镜头",
              (not st["tagHidden"]) and st["tag"] == "统计范围：当前镜头", {"tag": st["tag"], "hidden": st["tagHidden"]})
        page.keyboard.press("Escape")
        page.wait_for_selector(".modal", state="detached", timeout=5000)

        # ---- 5) stale response for old lens must not overwrite new scope ----
        # Trigger a refresh for A while holding it; then switch to B (no
        # recordings) and release B immediately; finally release the old A.
        page.click('#wsMode button[data-mode="multi"]')
        page.wait_for_function("() => (document.querySelector('#wsMode button.on')||{dataset:{}}).dataset.mode === 'multi'", timeout=10000)
        page.wait_for_timeout(800)
        state["hold"] = lambda q: q.get("lens") == [lens_a] and "lenses" not in q
        state["held"] = []
        n7 = len(state["requests"])
        page.click('#wsMode button[data-mode="single"]')
        page.wait_for_function("() => (document.querySelector('#wsMode button.on')||{dataset:{}}).dataset.mode === 'single'", timeout=10000)
        t0 = time.time()
        while time.time() - t0 < 15 and not state["held"]:
            page.wait_for_timeout(120)
        check("old A days request is held in flight", len(state["held"]) >= 1, len(state["held"]))
        # switch A -> B through the real lens picker
        n8 = len(state["requests"])
        page.click("#wsLenses")
        page.wait_for_selector("#wsPickList input[data-lens]", timeout=10000)
        page.locator('#wsPickList input[data-lens=%s]' % json.dumps(lens_a)).uncheck()
        page.locator('#wsPickList input[data-lens=%s]' % json.dumps(lens_b)).check()
        page.click("#wsPickOk")
        page.wait_for_selector(".modal", state="detached", timeout=10000)
        b_rec = wait_req(lambda r: r.get("status") == 200 and r["params"].get("lens") == lens_b, n8, timeout=30)
        page.wait_for_function("() => document.querySelectorAll('#wsDays [data-day]').length === 0 && (document.querySelector('#wsDays')||{}).innerText.indexOf('没有录像日期') >= 0", timeout=30000)
        page.wait_for_timeout(300)
        st = strip_state()
        check("new lens B request/response is the empty view-only scope",
              bool(b_rec) and b_rec.get("days") == [], {"rec": b_rec and {"scope": b_rec.get("scope"), "days": b_rec.get("days"), "params": b_rec["params"]}})
        # release the held old A response now
        released = False
        rel_err = ""
        if state["held"]:
            h = state["held"][0]
            try:
                resp = h["route"].fetch()
                body = resp.text()
                h["route"].fulfill(response=resp, body=body)
                released = True
                h["rec"]["released_status"] = resp.status
            except Exception as e:
                rel_err = str(e).splitlines()[0][:200]
        page.wait_for_timeout(900)
        st2 = strip_state()
        check("late old A response cannot overwrite the B scope",
              sorted(st2["days"]) == keys_b and not st2["alert"],
              {"dom": st2["days"], "want": keys_b, "released": released, "release_err": rel_err})
        check("B scope shows its own empty state, not A days",
              ("没有录像日期" in st2["text"] or "没有录像日期" in st2["status"]),
              {"text": st2["text"][:100], "status": st2["status"]})
        state["hold"] = None  # stop holding: the B -> A switch must go through
        # B -> A: final strip equals server truth for A
        n9 = len(state["requests"])
        page.click("#wsLenses")
        page.wait_for_selector("#wsPickList input[data-lens]", timeout=10000)
        page.locator('#wsPickList input[data-lens=%s]' % json.dumps(lens_b)).uncheck()
        page.locator('#wsPickList input[data-lens=%s]' % json.dumps(lens_a)).check()
        page.click("#wsPickOk")
        page.wait_for_selector(".modal", state="detached", timeout=10000)
        a_rec = wait_req(lambda r: r.get("status") == 200 and r["params"].get("lens") == lens_a, n9, timeout=30)
        page.wait_for_function("() => document.querySelectorAll('#wsDays [data-day]').length > 0", timeout=30000)
        page.wait_for_timeout(400)
        st3 = strip_state()
        check("A -> B -> A ends with the server's days for A",
              sorted(st3["days"]) == keys_a, {"dom": st3["days"], "api": keys_a})
        check("final A response scope=lens (new contract)",
              bool(a_rec and a_rec.get("scope") == "lens"),
              {"scope": a_rec and a_rec.get("scope"), "want": "lens"})
        check("no uncaught page errors", not page_errors, page_errors[:3])
        browser.close()

    ok = all(r["ok"] for r in results) and len(results) > 0
    doc = {"ok": ok, "checks": results, "shots": shots,
           "at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
           "lens_a": lens_a, "lens_b": lens_b, "days_a": keys_a, "days_b": keys_b}
    if args.out:
        d = os.path.dirname(args.out)
        if d:
            os.makedirs(d, exist_ok=True)
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(doc, f, ensure_ascii=False, indent=2)
    print("playback_fail_accept: %s (%d checks, %d failed)" % (
        "OK" if ok else "FAILED", len(results), sum(1 for r in results if not r["ok"])))
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
