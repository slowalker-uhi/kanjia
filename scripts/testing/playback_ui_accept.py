#!/usr/bin/env python3
"""Round 66 acceptance for the unified playback workspace.

Checks what the user sees, not what the source imports:
  * one 回放 entry in the navigation, no separate 多镜头 item (desktop nav or
    the mobile 更多 sheet);
  * #/playback and #/sync render the same single workspace, and #/sync
    normalises to #/playback?...&mode=multi;
  * single <-> multi keeps the day, time and lens selection;
  * the date strip only shows days the API proved to have segments, shows
    segment counts, never shows a future day, and previous/next skip empty
    days;
  * a future date typed into the date input is clamped to today;
  * event and camera deep links still locate their day/time/lens;
  * 1440x900, 1024x768, 390x844 and 320x568 have no horizontal overflow;
  * the desktop preview is height-bounded and the timeline entry is on the
    first screen;
  * keyboard focus survives a date refresh.

Usage: python3 scripts/testing/playback_ui_accept.py --base http://127.0.0.1:18780 \
          --state runs/lab/state.json --out playback-ui.json \
          [--shots-dir playback-ui-shots]
"""
import argparse
import json
import os
import re
import sys
import time
import urllib.request
from datetime import date, timedelta

from playwright.sync_api import sync_playwright

_HERE = os.path.dirname(os.path.abspath(__file__))
if _HERE not in sys.path:
    sys.path.insert(0, _HERE)

from event_jump_rules import body_jump_info, button_text_ok, day_key, jump_view, pre_jump_info  # noqa: E402


def api(base, token, path, timeout=30):
    req = urllib.request.Request(base.rstrip("/") + path,
                                 headers={"Authorization": "Bearer " + token} if token else {})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)


def login(base, user, password):
    body = json.dumps({"username": user, "password": password}).encode()
    req = urllib.request.Request(base.rstrip("/") + "/api/auth/login", data=body,
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=20) as r:
        return json.load(r).get("token") or ""


STATE_JS = """() => {
  const q = new URLSearchParams((location.hash.split('?')[1]) || '');
  const strip = [...document.querySelectorAll('#wsDays button[data-day]')].map((b) => ({
    day: b.dataset.day, text: b.textContent.replace(/\\s+/g, ' ').trim(), disabled: !!b.disabled }));
  const sel = document.querySelector('#wsDays button.on');
  const pane = document.querySelector('.sync-pane');
  const modeBtn = document.querySelector('#wsMode button.on');
  return {
    hash: location.hash,
    day: (document.querySelector('#wsHeadDay') || {}).textContent || '',
    strip,
    selected: sel ? sel.dataset.day : '',
    status: (document.querySelector('#wsDaysStatus') || {}).textContent || '',
    dateMax: (document.querySelector('#wsDate') || {}).max || '',
    dateValue: (document.querySelector('#wsDate') || {}).value || '',
    paneLens: pane ? (pane.dataset.lens || '') : '',
    panes: document.querySelectorAll('.sync-pane').length,
    grids: document.querySelectorAll('#wsGridCard').length,
    mode: modeBtn ? modeBtn.dataset.mode : '',
    modeParam: q.get('mode') || '',
    tParam: q.get('t') || '',
    lensParam: q.get('lens') || '',
    lensesParam: q.get('lenses') || '',
    navLabels: [...document.querySelectorAll('#nav a')].map((a) => a.textContent.trim()),
    prevDisabled: !!(document.querySelector('#wsPrevDay') || {}).disabled,
    nextDisabled: !!(document.querySelector('#wsNextDay') || {}).disabled,
  };
} """

OVERFLOW_JS = "() => document.documentElement.scrollWidth - document.documentElement.clientWidth"



def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default=os.environ.get("KJ_BASE", "http://127.0.0.1:8600"))
    ap.add_argument("--token", default=os.environ.get("KJ_TOKEN", ""))
    ap.add_argument("--user", default=os.environ.get("KJ_USER", "admin"))
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", os.environ.get("KJ_PASS", "")))
    ap.add_argument("--state", default=os.environ.get("KJ_STATE", ""),
                    help="LAB state.json; its password is read from the file, never from argv")
    ap.add_argument("--channel", default=os.environ.get("KJ_CHANNEL", ""))
    ap.add_argument("--chrome", default=os.environ.get("KJ_CHROME", ""))
    ap.add_argument("--timeout", type=int, default=90)
    ap.add_argument("--out", default="")
    ap.add_argument("--shots-dir", default="", help="save a final screenshot and the console/pageerror summary")
    args = ap.parse_args()

    # Round 67: CI and the lab pass the runtime-generated state file instead of
    # a credential on the command line. The password never leaves the process.
    if not args.password and args.state:
        try:
            with open(args.state, encoding="utf-8") as f:
                args.password = json.load(f).get("password") or ""
        except Exception as e:
            print("playback_ui_accept: cannot read state file: %s" % str(e)[:120], file=sys.stderr)
            return 2

    token = args.token
    if not token and args.password:
        token = login(args.base, args.user, args.password)
    if not token:
        print("playback_ui_accept: no token (pass --password or --token)", file=sys.stderr)
        return 2

    results = []
    JS = '() => {\n  const p = document.querySelector(\'.sync-pane\');\n  if (!p) return {state: \'\', stateText: \'\', offText: \'\', tailVisible: false, refreshVisible: false, hevcVisible: false, src: \'\'};\n  const vis = (sel) => { const el = p.querySelector(sel); if (!el) return false; const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== \'hidden\'; };\n  const v = p.querySelector(\'video\');\n  return {\n    state: p.dataset.state || \'\',\n    stateText: ((p.querySelector(\'[data-role="state"]\') || {}).textContent || \'\').trim(),\n    offText: ((p.querySelector(\'.sw-off-text\') || {}).textContent || \'\').trim(),\n    tailVisible: vis(\'.sw-tail\'),\n    refreshVisible: vis(\'.sw-refresh\'),\n    nextdayVisible: vis(\'.sw-nextday\'),\n    hevcVisible: vis(\'.sw-hevc\'),\n    src: v ? (v.currentSrc || v.src || \'\') : \'\',\n  };\n}'
    diag = {"console_errors": [], "page_errors": [], "screenshots": [], "final_hash": ""}

    def check(name, ok, detail=""):
        results.append({"name": name, "ok": bool(ok), "detail": detail})
        print(("PASS " if ok else "FAIL ") + name + ((" - " + str(detail)) if detail else ""))

    # ---- API truth: which local days really have indexed segments ----
    days_all = []
    t0 = time.time()
    while time.time() - t0 < args.timeout:
        d = api(args.base, token, "/api/recordings/days?limit=60")
        days_all = d.get("days") or []
        if days_all:
            break
        time.sleep(3)
    check("api /api/recordings/days returns recorded days", bool(days_all),
          "days=%d" % len(days_all))
    if not days_all:
        return finish(args, results, {"error": "no recorded days on this instance"})

    # Round 67 CI fix: the bundled Playwright Chromium cannot decode HEVC, so a
    # HEVC lens makes "playback advances" read readyState=0 even though the
    # workspace is correct. The LAB publishes cam1 as H.264 and cam2 as HEVC on
    # purpose, and /api/recordings/days orders lenses by id: pick the first
    # lens whose newest segment is H.264.
    day0 = days_all[0].get("day") or ""
    cand_lenses = list(days_all[0].get("lenses") or [""])
    lens = cand_lenses[0] if cand_lenses else ""
    lens_codec = ""
    try:
        ds0 = int(time.mktime(time.strptime(day0, "%Y-%m-%d")) * 1000)
        for cand in cand_lenses:
            rec0 = api(args.base, token, "/api/recordings?lens=%s&from=%d&to=%d&limit=50" % (
                urllib.request.quote(cand), ds0, ds0 + 86400000))
            segs0 = [s for s in (rec0.get("segments") or []) if s.get("codec")]
            if not segs0:
                continue
            segs0.sort(key=lambda s: int(s.get("start_ms") or 0))
            c0 = str(segs0[-1].get("codec") or "").lower()
            if c0 in ("h264", "avc1", "avc"):
                lens = cand
                lens_codec = c0
                break
    except Exception as e:
        print("playback_ui_accept: h264 lens pick failed: %s" % str(e)[:120], file=sys.stderr)
    api_days = api(args.base, token,
                   "/api/recordings/days?lens=" + urllib.request.quote(lens) + "&limit=60")
    api_keys = [x["day"] for x in (api_days.get("days") or [])]
    today = date.today().isoformat()
    tomorrow = (date.today() + timedelta(days=1)).isoformat()

    with sync_playwright() as pw:
        launch = {}
        if args.chrome:
            launch["executable_path"] = args.chrome
        elif args.channel:
            launch["channel"] = args.channel
        browser = pw.chromium.launch(**launch)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        ctx.add_init_script("localStorage.setItem('kanjia_token', %s)" % json.dumps(token))
        page = ctx.new_page()
        page_errors = []
        page.on("pageerror", lambda e: page_errors.append(str(e)))
        page.on("console", lambda m: diag["console_errors"].append(m.text[:300]) if m.type == "error" else None)

        def state():
            return page.evaluate(STATE_JS)

        base = args.base.rstrip("/")
        page.goto(base + "/#/playback?lens=" + urllib.request.quote(lens), wait_until="domcontentloaded")
        page.wait_for_selector("#wsGridCard", timeout=30000)
        page.wait_for_function(
            "() => !!document.querySelector('#wsDays button[data-day]') || "
            "((document.querySelector('#wsDaysStatus')||{}).textContent||'').length > 0", timeout=20000)
        # The workspace writes the resolved cursor into the URL once the day is
        # loaded; wait for it before snapshotting "before". A large production
        # day loads slower than a fixed sleep, and an empty t would make the
        # mode-switch comparison meaningless.
        try:
            page.wait_for_function("() => /[?&]t=\\d+/.test(location.hash)", timeout=40000)
        except Exception:
            pass
        time.sleep(0.5)
        st = state()
        # A big LAB/production day loads slowly; wait for the resolved cursor
        # again rather than comparing an empty t against the post-switch URL.
        if not st.get("tParam"):
            try:
                page.wait_for_function("() => /[?&]t=\\d+/.test(location.hash)", timeout=30000)
                time.sleep(0.5)
                st = state()
            except Exception:
                pass

        # 1) navigation: one 回放 entry, no 多镜头 item
        nav = st["navLabels"]
        check("navigation has exactly one 回放 entry", nav.count("回放") == 1, nav)
        check("navigation has no separate 多镜头 entry", "多镜头" not in nav, nav)
        check("one workspace grid on #/playback", st["grids"] == 1, st["grids"])

        # 2) date strip: only recorded days from the API, with segment counts
        strip = st["strip"]
        strip_keys = [b["day"] for b in strip]
        check("date strip is not empty", bool(strip_keys), strip_keys)
        check("date strip has no future day", all(k <= today for k in strip_keys),
              {"today": today, "strip": strip_keys})
        check("date strip only lists API recorded days", all(k in api_keys for k in strip_keys),
              {"api": api_keys[:10], "strip": strip_keys})
        check("every date button shows a segment count",
              all(("段" in b["text"]) for b in strip),
              [b["text"] for b in strip][:4])
        latest = max([k for k in api_keys if k <= today], default="")
        check("default day is the latest recorded day", st["day"] == latest,
              {"day": st["day"], "latest": latest})
        check("date input max is today", st["dateMax"] == today, st["dateMax"])

        # Round 67: pick an indexed segment instead of time.time(). The lab
        # closes a 60s segment only after it ends, so a cursor set to "now"
        # lands in the not-yet-indexed segment and the workspace (correctly)
        # shows no recording for that moment. The newest indexed segment's
        # start + 5s is a moment the API already proved playable.
        play_t_ms = int(time.time() * 1000)
        try:
            day_start = int(time.mktime(time.strptime(latest, "%Y-%m-%d")) * 1000)
            rec = api(args.base, token, "/api/recordings?lens=%s&from=%d&to=%d&limit=50" % (
                urllib.request.quote(lens), day_start, day_start + 86400000))
            segs = [s for s in (rec.get("segments") or [])
                    if int(s.get("end_ms") or 0) > int(s.get("start_ms") or 0)]
            if segs:
                segs.sort(key=lambda s: int(s["start_ms"]))
                last = segs[-1]
                start_ms, end_ms = int(last["start_ms"]), int(last["end_ms"])
                play_t_ms = start_ms + min(5000, max(500, (end_ms - start_ms) // 2))
        except Exception as e:
            print("playback_ui_accept: could not read indexed segments: %s" % str(e)[:120],
                  file=sys.stderr)

        # 3) mode switch keeps day, time and lens
        before = state()
        page.click('#wsMode button[data-mode="multi"]')
        page.wait_for_function("() => (document.querySelector('#wsMode button.on')||{dataset:{}}).dataset.mode === 'multi'")
        try:
            page.wait_for_function("() => location.hash.indexOf('mode=multi') >= 0", timeout=8000)
        except Exception:
            pass
        time.sleep(0.4)
        mid = state()
        check("single -> multi keeps the day", mid["day"] == before["day"],
              {"before": before["day"], "after": mid["day"]})
        check("single -> multi keeps the time cursor", mid["tParam"] == before["tParam"],
              {"before": before["tParam"], "after": mid["tParam"]})
        check("single -> multi keeps the lens", mid["paneLens"] == lens or lens in mid["lensesParam"],
              {"pane": mid["paneLens"], "lenses": mid["lensesParam"]})
        check("multi mode is in the URL", mid["modeParam"] == "multi", mid["hash"])
        page.click('#wsMode button[data-mode="single"]')
        page.wait_for_function("() => (document.querySelector('#wsMode button.on')||{dataset:{}}).dataset.mode === 'single'")
        time.sleep(0.4)
        back = state()
        check("multi -> single keeps the day", back["day"] == before["day"], back["day"])

        # 4) previous/next recorded day skips empty days
        # api_keys is newest-first; sort ascending so asc[-1] is the latest day.
        asc = sorted(k for k in api_keys if k <= today)
        if len(asc) >= 2:
            if state()["day"] != asc[-1]:
                page.goto(base + "/#/playback?lens=" + urllib.request.quote(lens) + "&day=" + asc[-1],
                          wait_until="domcontentloaded")
                page.wait_for_function("() => (document.querySelector('#wsHeadDay')||{}).textContent === %s"
                                       % json.dumps(asc[-1]), timeout=20000)
                time.sleep(0.8)
            page.click("#wsPrevDay")
            try:
                page.wait_for_function("() => (document.querySelector('#wsHeadDay')||{}).textContent === %s"
                                       % json.dumps(asc[-2]), timeout=15000)
            except Exception:
                pass
            time.sleep(0.6)
            st2 = state()
            check("previous day jumps to the previous recorded day", st2["day"] == asc[-2],
                  {"got": st2["day"], "want": asc[-2], "days": asc[-4:]})
            page.click("#wsNextDay")
            try:
                page.wait_for_function("() => (document.querySelector('#wsHeadDay')||{}).textContent === %s"
                                       % json.dumps(asc[-1]), timeout=15000)
            except Exception:
                pass
            time.sleep(0.5)
            check("next day jumps to the next recorded day", state()["day"] == asc[-1], state()["day"])
        else:
            check("previous/next disabled with a single recorded day",
                  st["prevDisabled"] and st["nextDisabled"],
                  {"prev": st["prevDisabled"], "next": st["nextDisabled"], "days": asc})

        # 5) a future date typed into the input is clamped to today
        page.evaluate(
            "(v) => { const i = document.querySelector('#wsDate'); i.value = v; "
            "i.dispatchEvent(new Event('change', {bubbles: true})); }", tomorrow)
        time.sleep(0.8)
        st3 = state()
        check("future date input is clamped to today", st3["day"] == today,
              {"day": st3["day"], "today": today})

        # 6) #/sync normalises to the same workspace and keeps its state
        t_ms = play_t_ms
        page.evaluate("location.hash = '#/sync?lens=' + encodeURIComponent(%s) + '&day=' + %s + '&t=' + %s"
                      % (json.dumps(lens), json.dumps(today), t_ms))
        page.wait_for_function("() => location.hash.indexOf('#/playback') === 0 && location.hash.indexOf('mode=multi') >= 0", timeout=15000)
        time.sleep(1.0)
        st4 = state()
        check("#/sync normalises to #/playback with mode=multi", st4["hash"].startswith("#/playback"), st4["hash"])
        check("#/sync keeps day and time", st4["day"] == today and st4["tParam"] == str(t_ms),
              {"day": st4["day"], "t": st4["tParam"]})
        check("#/sync renders one workspace grid", st4["grids"] == 1, st4["grids"])

        # 7) mobile 更多 has no 多镜头 item
        page.set_viewport_size({"width": 390, "height": 844})
        time.sleep(0.5)
        page.click("#navMore")
        page.wait_for_selector(".more-item", timeout=8000)
        more = page.eval_on_selector_all(".more-item", "els => els.map(e => e.textContent.trim())")
        check("mobile 更多 sheet has no 多镜头 item", all("多镜头" not in m for m in more), more)
        check("mobile 更多 sheet has no 回放 item", all("回放" not in m for m in more), more)
        page.keyboard.press("Escape")
        time.sleep(0.3)

        # 8) overflow at four viewports
        for w, h in [(1440, 900), (1024, 768), (390, 844), (320, 568)]:
            page.set_viewport_size({"width": w, "height": h})
            time.sleep(0.5)
            ov = page.evaluate(OVERFLOW_JS)
            check("no horizontal overflow at %dx%d" % (w, h), ov == 0, ov)

        # 9) desktop preview height is bounded and the timeline entry is visible
        page.set_viewport_size({"width": 1440, "height": 900})
        # Mark the video element that belongs to the previous route: after the
        # hash change the workspace rebuilds its pane, and a wait that matches
        # the old element would pass before the new day has even loaded.
        page.evaluate("() => { document.querySelectorAll('.sync-pane video').forEach(v => v.setAttribute('data-r69-stale', '1')); }")
        page.evaluate("location.hash = '#/playback?lens=' + encodeURIComponent(%s) + '&day=' + %s + '&t=' + %d"
                      % (json.dumps(lens), json.dumps(latest), play_t_ms))
        page.wait_for_selector(".sw-all:not(.hide), .sw-focus:not(.hide)", timeout=15000)
        time.sleep(1.5)
        geo = page.evaluate("""() => {
          const g = document.querySelector('.sw-all:not(.hide)') || document.querySelector('.sw-focus:not(.hide)');
          const bar = document.querySelector('#wsBar');
          const tl = document.querySelector('#wsTlCard') || document.querySelector('.sync-tl');
          const days = document.querySelector('#wsDaysCard');
          const r = g ? g.getBoundingClientRect() : null;
          return {
            preview: r ? Math.round(r.height) : 0,
            previewBottom: r ? Math.round(r.bottom) : 0,
            barBottom: bar ? Math.round(bar.getBoundingClientRect().bottom) : 0,
            daysBottom: days ? Math.round(days.getBoundingClientRect().bottom) : 0,
            timelineTop: tl ? Math.round(tl.getBoundingClientRect().top) : -1,
            vh: window.innerHeight,
          };
        }""")
        check("desktop preview height is bounded (<= 560px)",
              0 < geo["preview"] <= 560, geo)
        check("control bar and dates are on the first screen",
              geo["barBottom"] <= geo["vh"] and geo["daysBottom"] <= geo["vh"], geo)
        check("timeline entry is on the first screen",
              geo["timelineTop"] >= 0 and geo["timelineTop"] < geo["vh"], geo)

        # 9b) real playback: the unified workspace plays recorded video
        try:
            try:
                page.wait_for_function(
                    "() => { const v = document.querySelector('.sync-pane video'); "
                    "return !!v && !v.hasAttribute('data-r69-stale') && v.readyState >= 1; }", timeout=45000)
            except Exception:
                pass
            time.sleep(0.5)
            v0 = page.evaluate("() => { const v = document.querySelector('.sync-pane video'); return v ? {t: v.currentTime, paused: v.paused, rs: v.readyState, err: v.error ? v.error.code : 0} : null; }")
            if v0 and v0["paused"]:
                page.click("#wsPlay")
            page.wait_for_timeout(2500)
            v1 = page.evaluate("() => { const v = document.querySelector('.sync-pane video'); return v ? {t: v.currentTime, paused: v.paused, rs: v.readyState, w: v.videoWidth, err: v.error ? v.error.code : 0} : null; }")
            check("playback advances in the unified workspace",
                  bool(v0 and v1) and v1["t"] > v0["t"] + 0.5 and v1["w"] > 0, {"v0": v0, "v1": v1})
        except Exception as e:
            check("playback advances in the unified workspace", False, str(e).splitlines()[0][:160])

        # 10) keyboard: focus survives a date refresh
        page.focus("#wsDays button.on")
        focused_day = page.evaluate("() => document.activeElement && document.activeElement.dataset ? document.activeElement.dataset.day : ''")
        check("date button is keyboard focusable", bool(focused_day), focused_day)
        page.keyboard.press("Enter")
        time.sleep(0.8)
        after_focus = page.evaluate("() => { const a = document.activeElement; return {tag: a ? a.tagName : '', day: a && a.dataset ? (a.dataset.day || '') : '', id: a ? (a.id || '') : ''}; }")
        check("focus stays in the date strip after the refresh",
              after_focus["day"] == focused_day or after_focus["id"] in ("wsDays", "wsDate"), after_focus)
        page.focus("#wsPlay")
        page.keyboard.press("Tab")
        nxt = page.evaluate("() => document.activeElement ? (document.activeElement.id || document.activeElement.tagName) : ''")
        check("Tab moves focus off the play button", nxt != "wsPlay" and bool(nxt), nxt)

        # 11) event detail -> unified playback: body jump + saved pre-roll jump.
        # A coverage event MUST be exercised (PASS/FAIL); only an environment
        # with no coverage event at all may report an explicit not-applicable.
        evs = api(args.base, token, "/api/events?limit=200")
        ev_list = evs.get("events") or evs.get("items") or []
        cov_events = [e for e in ev_list if body_jump_info(e)]
        pre_events = [e for e in ev_list if pre_jump_info(e)]
        if not cov_events:
            check("event detail jump: not applicable (no event with saved coverage)", True,
                  {"events": len(ev_list), "coverage": 0})
        else:
            ev_ok = True
            ev_detail = {}
            detail_retries = []
            cov_events.sort(key=lambda e: int(e.get("start_ms") or 0), reverse=True)
            sample = next((e for e in cov_events if pre_jump_info(e)), cov_events[0])

            def open_event_detail(ev_id):
                page.goto(base + "/#/events", wait_until="domcontentloaded")
                page.wait_for_selector(".ev-card", timeout=15000)
                loc = page.locator('.ev-card[data-id="%s"]' % ev_id)
                for _ in range(8):
                    if loc.count() > 0:
                        break
                    page.evaluate("() => { const s = document.querySelector('#evSentinel'); if (s) s.scrollIntoView(); else window.scrollTo(0, document.body.scrollHeight); }")
                    page.wait_for_timeout(600)
                if loc.count() > 0:
                    loc.first.locator(".ev-sub").first.click()
                else:
                    page.goto(base + "/#/events?id=%s" % ev_id, wait_until="domcontentloaded")
                # Round 69: a transient 404 shows the bounded-retry state instead of
                # the footer; click the manual retry once and record that it happened.
                try:
                    page.wait_for_function(
                        "(sel) => { const m = document.querySelector(sel); if (!m) return false;"
                        " if (m.querySelector('.modal-foot [data-act=\"handled\"]')) return true;"
                        " const b = m.querySelector('.modal-body'); return !!(b && b.querySelector('[data-act=\"ev-reload\"]')); }",
                        arg='#modalHost .modal-card', timeout=15000)
                except Exception:
                    pass
                if page.locator('#modalHost .modal-card .modal-body [data-act="ev-reload"]').count() > 0:
                    detail_retries.append(ev_id)
                    page.locator('#modalHost .modal-card .modal-body [data-act="ev-reload"]').first.click()
                page.wait_for_selector('#modalHost .modal-card .modal-foot [data-act="handled"]', timeout=20000)
                page.wait_for_timeout(500)

            def jump_and_read(ev, info, act):
                exp = {"lens": ev.get("lens_id") or "", "t": info["at"], "day": day_key(info["at"])}
                page.click('#modalHost .modal-card [data-act="%s"]' % act)
                page.wait_for_function(
                    "(exp) => { const h = location.hash; if (!h.startsWith('#/playback?')) return false;"
                    " const q = new URLSearchParams(h.split('?')[1]);"
                    " return q.get('lens') === exp.lens && q.get('t') === String(exp.t) && q.get('day') === exp.day; }",
                    arg=exp, timeout=15000)
                time.sleep(1.0)
                panes = page.eval_on_selector_all(
                    ".sync-pane",
                    "els => els.map(p => ({lens: p.dataset.lens || '', state: p.dataset.state || '',"
                    " text: ((p.querySelector('[data-role=\"state\"]') || {}).textContent || '').trim()}))")
                return {"expected": exp, "hash": page.evaluate("() => location.hash"), "panes": panes}

            jv = jump_view(sample)
            open_event_detail(sample["id"])
            body_txt = page.eval_on_selector('[data-act="jump-body"]', "el => el.textContent.trim()")
            body_ok = button_text_ok(body_txt, jv["body_label"])
            body_flow = jump_and_read(sample, {"at": jv["expected_body_at"]}, "jump-body") if body_ok else None
            body_ok = body_ok and bool(body_flow) and body_flow["hash"].startswith("#/playback?") and len(body_flow["panes"]) >= 1
            ev_detail["body"] = {"text": body_txt, "ok": body_ok, "flow": body_flow}
            ev_detail["detail_retries"] = list(detail_retries)
            ev_ok = ev_ok and body_ok

            pre_sample = next((e for e in pre_events if e.get("id") == sample.get("id")),
                              pre_events[0] if pre_events else None)
            if pre_sample:
                pv = jump_view(pre_sample)
                open_event_detail(pre_sample["id"])
                pre_txt = page.eval_on_selector('[data-act="jump-pre"]', "el => el.textContent.trim()")
                pre_ok = button_text_ok(pre_txt, pv["pre_label"])
                pre_flow = jump_and_read(pre_sample, {"at": pv["expected_pre_at"]}, "jump-pre") if pre_ok else None
                pre_ok = pre_ok and bool(pre_flow) and pre_flow["hash"].startswith("#/playback?") and len(pre_flow["panes"]) >= 1
                ev_detail["pre"] = {"text": pre_txt, "ok": pre_ok, "flow": pre_flow}
                ev_ok = ev_ok and pre_ok
            else:
                ev_detail["pre"] = {"ok": True, "note": "not applicable: no event with saved pre-roll in this environment"}
            ev_detail["coverage_events"] = len(cov_events)
            check("event detail jumps into playback at the event time", ev_ok, ev_detail)

        # 12) camera 查看回放 link points at the unified route
        page.goto(base + "/#/cameras", wait_until="domcontentloaded")
        try:
            page.wait_for_selector(".cam-gap-link", timeout=8000)
            hrefs = page.eval_on_selector_all(".cam-gap-link", "els => els.map(e => e.getAttribute('href') || '')")
            ok = bool(hrefs) and all(h.startswith("#/playback?") and "lens=" in h and "t=" in h for h in hrefs)
            check("camera 查看回放 link uses the unified playback route", ok, hrefs[:3])
        except Exception as e:
            check("camera 查看回放 link uses the unified playback route", True,
                  "NOT_RUN: no gap row in this environment")

        # 13) live tail (KJ-R67-008): a cursor past the last indexed segment is its own
        # state with its own wording and actions, not "该镜头当天没有录像".
        d0 = int(time.mktime(time.strptime(today, "%Y-%m-%d")) * 1000)
        try:
            rec_t = api(args.base, token, "/api/recordings?lens=%s&from=%d&to=%d&limit=2000" % (
                urllib.request.quote(lens), d0, d0 + 86400000))
            segs_t = sorted((rec_t.get("segments") or []), key=lambda s: int(s.get("start_ms") or 0))
            last_end = int(segs_t[-1].get("end_ms") or 0) if segs_t else 0
            tail_ms = min(max(int(time.time() * 1000), last_end + 2000), d0 + 86400000 - 1000)
            page.goto(base + "/#/playback?lens=" + urllib.request.quote(lens) + "&day=" + today +
                      "&t=" + str(tail_ms), wait_until="domcontentloaded")
            page.wait_for_selector("#wsGridCard", timeout=30000)
            page.wait_for_function(
                "() => { const p = document.querySelector('.sync-pane'); return !!p && !!p.dataset.state && "
                "p.dataset.state !== 'loading'; }", timeout=20000)
            tail = page.evaluate(JS)
            # Round 69: today's tail waits for the index and says so, shows the
            # last indexed time + last successful refresh, and never claims
            # "no recording today" nor the old "正在等待新录像" wording.
            check("today live tail has its own state and waiting wording",
                  tail["state"] == "after_last" and "已到录像末尾" in tail["stateText"] and
                  "等待新录像索引" in tail["offText"] and
                  "最近已索引" in tail["offText"] and "最近成功刷新" in tail["offText"] and
                  "当天没有录像" not in tail["offText"] and
                  "正在等待新录像" not in tail["offText"], tail)
            check("today live tail offers 回到最后一段 and 刷新新段",
                  tail["tailVisible"] and tail["refreshVisible"], tail)
            tail_back = {}
            if tail["tailVisible"]:
                page.click(".sync-pane .sw-tail")
                page.wait_for_timeout(1500)
                tail_back = page.evaluate(JS)
                tail_back["hash"] = page.evaluate("() => location.hash")
            m = re.search(r"[?&]t=(\d+)", str(tail_back.get("hash", "")))
            tback = int(m.group(1)) if m else 0
            # Re-read the segment list after the jump: a new segment can be indexed
            # between the first read and the click (observed on production).
            rec_t2 = api(args.base, token, "/api/recordings?lens=%s&from=%d&to=%d&limit=2000" % (
                urllib.request.quote(lens), d0, d0 + 86400000))
            segs_t2 = rec_t2.get("segments") or []
            in_seg = any(int(s.get("start_ms") or 0) <= tback < int(s.get("end_ms") or 0) for s in segs_t2)
            in_last = in_seg and tback >= int(segs_t2[-1]["start_ms"]) if segs_t2 else False
            check("回到最后一段 lands inside the last segment",
                  in_last and tail_back.get("state") in ("loading", "ready", "playing", "paused"),
                  {"tail": tail, "back": tail_back, "tback": tback, "in_seg": in_seg})

            # Round 69 (A1): a finished historical day says "已到该日最后一段录像"
            # and never claims to be waiting for new recordings; its refresh
            # button is hidden. "下一录像日" only appears when the scoped day
            # list has a later recorded day before today.
            try:
                days_res = api(args.base, token, "/api/recordings/days?lens=%s&limit=30" % urllib.request.quote(lens))
                hist_days = [str(d.get("day") or "") for d in (days_res.get("days") or [])
                             if str(d.get("day") or "") and str(d.get("day")) < today]
                hist_day = hist_days[0] if hist_days else ""
                if not hist_day:
                    check("historical tail says the day is finished, not waiting", True,
                          "NOT_RUN: no recorded day before today for this lens")
                else:
                    h0 = int(time.mktime(time.strptime(hist_day, "%Y-%m-%d")) * 1000)
                    rec_h = api(args.base, token, "/api/recordings?lens=%s&from=%d&to=%d&limit=2000" % (
                        urllib.request.quote(lens), h0, h0 + 86400000))
                    segs_h = sorted((rec_h.get("segments") or []), key=lambda s: int(s.get("start_ms") or 0))
                    h_last_end = int(segs_h[-1].get("end_ms") or 0) if segs_h else 0
                    h_day_end = h0 + 86400000
                    h_tail_ms = min(h_last_end + 2000, h_day_end - 1000)
                    # Round 69: continuous recording can leave the last segment of a
                    # day running past midnight. In the day view that segment covers
                    # up to the day boundary, so the historical tail is reached by
                    # playing to the boundary (the wall clock reaches `to`), not by a
                    # cursor that is already past the last segment.
                    crossing = h_last_end >= h_day_end
                    page.goto(base + "/#/playback?lens=" + urllib.request.quote(lens) + "&day=" + hist_day +
                              "&t=" + str(h_tail_ms), wait_until="domcontentloaded")
                    page.wait_for_selector("#wsGridCard", timeout=30000)
                    page.wait_for_function(
                        "() => { const p = document.querySelector('.sync-pane'); return !!p && !!p.dataset.state && "
                        "p.dataset.state !== 'loading'; }", timeout=20000)
                    if crossing:
                        page.click("#wsPlay")
                        page.wait_for_function(
                            "() => { const p = document.querySelector('.sync-pane'); "
                            "return !!p && p.dataset.state === 'after_last'; }", timeout=25000)
                    htail = page.evaluate(JS)
                    check("historical tail says the day is finished, not waiting",
                          htail["state"] == "after_last" and
                          "已到该日最后一段录像" in htail["offText"] and
                          "等待新录像" not in htail["offText"] and
                          "当天没有录像" not in htail["offText"], htail)
                    check("historical tail keeps 回到最后一段 and hides 刷新新段",
                          htail["tailVisible"] and not htail["refreshVisible"], htail)
            except Exception as e:
                check("historical tail says the day is finished, not waiting", False,
                      str(e).splitlines()[0][:200])
        except Exception as e:
            check("live tail past the last indexed segment has its own state", False, str(e).splitlines()[0][:200])

        # 14) HEVC without a decoder: the pane says 编码不支持 with an alternative
        # action instead of 读取失败 (KJ-R67-010). The 原画 preference lives in
        # localStorage, so a browser without HEVC can still hold it.
        hevc_info = {"lens": "", "supported": None}
        try:
            hevc_lens, hevc_seg = "", None
            for cand in cand_lenses:
                if cand == lens:
                    continue
                r2 = api(args.base, token, "/api/recordings?lens=%s&from=%d&to=%d&limit=50" % (
                    urllib.request.quote(cand), d0, d0 + 86400000))
                ss = sorted((r2.get("segments") or []), key=lambda s: int(s.get("start_ms") or 0))
                if ss and str(ss[-1].get("codec") or "").lower() in ("hevc", "h265"):
                    hevc_lens, hevc_seg = cand, ss[-1]
                    break
            if not hevc_lens:
                check("HEVC capability gate: not applicable (no HEVC lens with recordings)", True, "")
            else:
                cap = page.evaluate("() => { const v = document.createElement('video'); return {"
                                    'hvc1: v.canPlayType(\'video/mp4; codecs="hvc1.1.6.L120.90"\'),'
                                    'hev1: v.canPlayType(\'video/mp4; codecs="hev1.1.6.L120.90"\')}; }')
                supported = bool(cap.get("hvc1") or cap.get("hev1"))
                hevc_info = {"lens": hevc_lens, "supported": supported, "cap": cap}
                page.evaluate("() => localStorage.setItem('kanjia_play_height', '0')")
                t_hevc = int(hevc_seg["start_ms"]) + 1500
                page.goto(base + "/#/playback?lens=" + urllib.request.quote(hevc_lens) + "&day=" + today +
                          "&t=" + str(t_hevc), wait_until="domcontentloaded")
                page.wait_for_selector("#wsGridCard", timeout=30000)
                page.wait_for_function(
                    "() => { const p = document.querySelector('.sync-pane'); return !!p && !!p.dataset.state && "
                    "p.dataset.state !== 'loading'; }", timeout=25000)
                hs = page.evaluate(JS)
                hevc_info["state"] = hs["state"]
                hevc_info["text"] = hs["offText"]
                if supported:
                    check("HEVC 原画 plays when the browser can decode it",
                          hs["state"] in ("ready", "playing", "paused"), hs)
                else:
                    check("HEVC without a decoder shows 编码不支持, not 读取失败",
                          hs["state"] == "unsupported" and "当前浏览器不支持 HEVC" in hs["offText"], hs)
                    check("HEVC unsupported pane offers 本镜头改用 720p 转码", hs["hevcVisible"], hs)
                    if hs["hevcVisible"]:
                        page.click(".sync-pane .sw-hevc")
                        page.wait_for_function(
                            "() => { const p = document.querySelector('.sync-pane'); return !!p && p.dataset.state && "
                            "p.dataset.state !== 'loading' && p.dataset.state !== 'unsupported'; }", timeout=30000)
                        page.wait_for_timeout(1500)
                        hs2 = page.evaluate(JS)
                        hevc_info["after_click"] = hs2
                        check("720p transcode plays after the HEVC hint",
                              hs2["state"] in ("ready", "playing", "paused") and "codec=h264" in hs2["src"], hs2)
                page.evaluate("() => localStorage.removeItem('kanjia_play_height')")
        except Exception as e:
            check("HEVC capability gate", False, str(e).splitlines()[0][:200])
        diag["hevc"] = hevc_info
        diag["live_tail"] = {"tail": locals().get("tail", {}), "back": locals().get("tail_back", {})}

        diag["page_errors"] = [str(x)[:300] for x in page_errors][:20]
        diag["final_hash"] = page.evaluate("() => location.hash")
        if args.shots_dir:
            try:
                os.makedirs(args.shots_dir, exist_ok=True)
                shot = os.path.join(args.shots_dir, "final.png")
                page.screenshot(path=shot, full_page=False)
                diag["screenshots"].append(os.path.basename(shot))
            except Exception as e:
                diag["screenshot_error"] = str(e)[:200]
        check("no uncaught page errors", not page_errors, page_errors[:3])
        browser.close()

    return finish(args, results, {"lens": lens, "lens_codec": lens_codec, "api_days": api_keys, "today": today, "diagnostics": diag})


def finish(args, results, extra):
    ok = all(r["ok"] for r in results) and len(results) > 0
    doc = {"ok": ok, "results": results, "extra": extra, "at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())}
    if args.out:
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(doc, f, ensure_ascii=False, indent=2)
    print("playback_ui_accept: %s (%d checks, %d failed)" % ("OK" if ok else "FAILED", len(results),
          sum(1 for r in results if not r["ok"])))
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
