#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Round 67 B: event detail -> unified playback real closure acceptance.

What the user sees:
  * open #/events, click the real event card, read the detail footer;
  * a coverage event shows the jump-body button ('从事件本体播放') and, when
    the coverage carries a saved pre-roll, the jump-pre button;
  * clicking jump-body lands on #/playback?...&lens=<event lens>&t=<target>
    &day=<dayKey(target)>, the .sync-pane exists and its state is recorded;
  * jumping back to the event and clicking jump-pre lands on the pre-roll
    start;
  * an event without coverage shows neither button;
  * B3: the event source context (sessionStorage kanjia.evsource) follows the
    clicked event only - a quick detail open/close, browser back, or a direct
    playback URL must not reuse a stale event context.

The body/pre targets are computed by scripts/testing/event_jump_rules.py, a
1:1 port of events.js bodyJumpInfo/preJumpInfo. No event is injected and no
database is written: this script only logs in (POST /api/auth/login), reads
GET /api/events, and clicks the jump buttons in a browser.

Usage:
  python3 scripts/testing/event_jump_accept.py --base http://127.0.0.1:18780 \
      --state runs/lab/state.json --out runs/r67/lab-event-jump.json \
      --shots-dir runs/r67/shots-event/lab --require-coverage
"""
import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

from playwright.sync_api import sync_playwright

_HERE = os.path.dirname(os.path.abspath(__file__))
if _HERE not in sys.path:
    sys.path.insert(0, _HERE)

from event_jump_rules import (  # noqa: E402
    BODY_LABEL,
    PRE_LABEL_PREFIX,
    body_jump_info,
    button_text_ok,
    coverage_summary,
    day_key,
    group_reps,
    jump_view,
    pre_jump_info,
)


def now_ms():
    return int(time.time() * 1000)


def iso(ms):
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(ms / 1000.0))


def api(base, token, path, method="GET", body=None, timeout=30):
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {}
    if token:
        headers["Authorization"] = "Bearer " + token
    if data is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base.rstrip("/") + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            raw = r.read()
    except urllib.error.HTTPError as e:
        return e.code, {"error": e.read().decode(errors="replace")[:300]}
    except Exception as e:  # noqa: BLE001 - unreachable API is reported, not raised
        return 0, {"error": str(e)[:300]}
    try:
        return 200, json.loads(raw.decode("utf-8") or "{}")
    except ValueError:
        return 200, {"raw": raw[:200].decode(errors="replace")}


def login(base, user, password):
    st, body = api(base, "", "/api/auth/login", method="POST", body={"username": user, "password": password})
    if st != 200:
        return "", st
    return (body or {}).get("token") or "", st


def password_from_state(path):
    with open(path, "r", encoding="utf-8") as f:
        d = json.load(f)
    return str(d.get("password") or d.get("admin_password") or "")


def fetch_events(base, token, days, pages, limit):
    to_ms = now_ms()
    frm_ms = to_ms - int(days * 86400 * 1000)
    out, seen = [], set()
    offset, used = 0, 0
    while used < pages:
        q = urllib.parse.urlencode({"limit": limit, "offset": offset, "from": frm_ms, "to": to_ms})
        st, body = api(base, token, "/api/events?" + q)
        if st != 200:
            return out, {"pages": used, "error": "HTTP %s %s" % (st, str(body)[:200]),
                          "from_ms": frm_ms, "to_ms": to_ms}
        evs = (body or {}).get("events") or []
        used += 1
        for e in evs:
            eid = e.get("id")
            if eid in seen:
                continue
            seen.add(eid)
            out.append(e)
        if len(evs) < limit:
            break
        offset += limit
    return out, {"pages": used, "from_ms": frm_ms, "to_ms": to_ms, "count": len(out)}


# ---------------------------------------------------------------- browser JS
FOOTER_JS = """() => {
  const card = document.querySelector('#modalHost .modal-card');
  if (!card) return { open: false };
  const foot = card.querySelector('.modal-foot');
  const btn = (sel) => (foot ? foot.querySelector(sel) : null);
  const txt = (b) => (b ? (b.textContent || '').trim() : '');
  const all = foot ? [...foot.querySelectorAll('button')].map((b) => ({
    act: b.dataset.act || b.dataset.cardAct || '', text: (b.textContent || '').trim() })) : [];
  return { open: true, buttons: all,
    hasBody: !!btn('[data-act="jump-body"]'), bodyText: txt(btn('[data-act="jump-body"]')),
    hasPre: !!btn('[data-act="jump-pre"]'), preText: txt(btn('[data-act="jump-pre"]')),
    title: ((card.querySelector('.modal-head') || {}).textContent || '').trim() };
} """

PANE_JS = """() => {
  const q = new URLSearchParams((location.hash.split('?')[1]) || '');
  const panes = [...document.querySelectorAll('.sync-pane')].map((p) => {
    const badge = p.querySelector('[data-role="state"]');
    return { lens: p.dataset.lens || '', state: p.dataset.state || '',
      text: badge ? (badge.textContent || '').trim() : '' };
  });
  const src = document.querySelector('#wsSource');
  let evsource = null;
  try { evsource = JSON.parse(sessionStorage.getItem('kanjia.evsource') || 'null'); } catch (e) { evsource = null; }
  return { hash: location.hash, panes, panesCount: panes.length,
    settled: panes.length > 0 && panes.every((p) => p.state && p.state !== 'idle' && p.state !== 'loading'),
    sourceVisible: !!src && !src.classList.contains('hide'),
    sourceText: ((document.querySelector('#wsSourceText') || {}).textContent || '').trim(),
    jumpState: ((document.querySelector('#wsJumpState') || {}).textContent || '').trim(),
    evsource, dayParam: q.get('day') || '', tParam: q.get('t') || '', lensParam: q.get('lens') || '' };
} """

BLUR_CSS = ("#modalHost .modal-body img, #modalHost .modal-body video, .sync-pane video, "
            ".sync-pane img { filter: blur(16px) !important; }")


def parse_hash(h):
    if not h.startswith("#/playback?"):
        return None
    q = urllib.parse.parse_qs(h.split("?", 1)[1])
    return {k: (v[0] if v else "") for k, v in q.items()}


def wait_playback(page, exp, timeout_ms):
    """Wait for #/playback? with lens/t/day == expected; return (ok, hash)."""
    expr = ("(exp) => { const h = location.hash; if (!h.startsWith('#/playback?')) return false;"
            " const q = new URLSearchParams(h.split('?')[1]);"
            " return q.get('lens') === exp.lens && q.get('t') === String(exp.t) && q.get('day') === exp.day; }")
    try:
        page.wait_for_function(expr, arg=exp, timeout=timeout_ms)
        return True, page.evaluate("() => location.hash")
    except Exception:
        return False, page.evaluate("() => location.hash")


def wait_pane(page, timeout_s):
    deadline = time.time() + timeout_s
    st = None
    while True:
        st = page.evaluate(PANE_JS)
        if st and st["panesCount"] > 0 and st["settled"]:
            break
        if time.time() >= deadline:
            break
        page.wait_for_timeout(500)
    return st


def read_footer(page):
    a = page.evaluate(FOOTER_JS)
    page.wait_for_timeout(400)
    b = page.evaluate(FOOTER_JS)
    return b if b == a else b


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", required=True)
    ap.add_argument("--state", default="", help="LAB state.json with the admin password")
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", ""))
    ap.add_argument("--user", default=os.environ.get("KANJIA_USER", "admin"))
    ap.add_argument("--out", required=True)
    ap.add_argument("--chrome", default=os.environ.get("KJ_CHROME", ""))
    ap.add_argument("--shots-dir", default="runs/r67/shots-event/")
    ap.add_argument("--require-coverage", action="store_true")
    ap.add_argument("--days", type=float, default=7.0, help="event window fetched from the API")
    ap.add_argument("--pages", type=int, default=10)
    ap.add_argument("--limit", type=int, default=200)
    ap.add_argument("--timeout", type=int, default=90)
    ap.add_argument("--no-blur-media", action="store_true")
    ap.add_argument("--label", default="")
    ap.add_argument("--serve-events-js", default="", metavar="PATH",
                    help="preview only: fulfil /assets/js/views/events.js from this local file "
                         "(prod data + an unreleased events.js, no server change)")
    args = ap.parse_args()

    base = args.base.rstrip("/")
    password = args.password
    if not password and args.state:
        password = password_from_state(args.state)
    token, lst = login(base, args.user, password) if password else ("", 0)
    if not token:
        print("event_jump_accept: login failed (state=%s, status=%s)" % (bool(password), lst), file=sys.stderr)
        return 2

    checks = []

    def check(name, ok, detail=None):
        checks.append({"name": name, "ok": bool(ok), "detail": detail})
        print(("PASS " if ok else "FAIL ") + name)

    shots = []

    def shot(page, name, viewport, state, ev_id):
        if not args.shots_dir:
            return
        os.makedirs(args.shots_dir, exist_ok=True)
        path = os.path.join(args.shots_dir, name)
        if not args.no_blur_media:
            page.evaluate("() => { if (!document.getElementById('kj-accept-blur')) { const s = document.createElement('style');"
                          " s.id = 'kj-accept-blur'; s.textContent = %s; document.head.appendChild(s); } }" % json.dumps(BLUR_CSS))
            page.wait_for_timeout(200)
        page.screenshot(path=path)
        if not args.no_blur_media:
            page.evaluate("() => { const s = document.getElementById('kj-accept-blur'); if (s) s.remove(); }")
        shots.append({"path": os.path.abspath(path), "viewport": viewport, "state": state,
                      "event_id": mask_id(ev_id), "media_blurred": not args.no_blur_media})

    def mask_id(ev_id):
        s = str(ev_id)
        return "ev-***" + s[-3:] if len(s) > 3 else "ev-***"

    events, api_meta = fetch_events(base, token, args.days, args.pages, args.limit)
    check("api: GET /api/events returns events in the window", bool(events), api_meta)

    recent_cut = now_ms() - 6 * 86400 * 1000
    recent = [e for e in events if int(e.get("start_ms") or 0) >= recent_cut]
    # Only a group representative owns a .ev-card[data-id] in the list
    # (events.js group(), 120 s window); a group member's detail is unreachable
    # from the list, so every sample below must be a representative.
    reps = group_reps(recent)
    # The lens-filtered list (the fallback used to reach an old event) groups
    # per lens, so a sample must also be a representative in that sequence.
    by_lens = {}
    for e in recent:
        by_lens.setdefault(e.get("lens_id") or "", []).append(e)
    lens_rep_ids = set()
    for es in by_lens.values():
        lens_rep_ids.update(x.get("id") for x in group_reps(es))
    cov_events = [e for e in reps if e.get("id") in lens_rep_ids and jump_view(e)["has_body_button"]]
    pre_events = [e for e in reps if e.get("id") in lens_rep_ids and jump_view(e)["has_pre_button"]]
    no_cov = [e for e in reps if e.get("id") in lens_rep_ids
              and not jump_view(e)["has_body_button"] and not jump_view(e)["has_pre_button"]]
    cov_events.sort(key=lambda e: int(e.get("start_ms") or 0), reverse=True)
    pre_events.sort(key=lambda e: int(e.get("start_ms") or 0), reverse=True)
    # Prefer a finalized event for the no-coverage sample: a pending one has no
    # detail footer yet and would read as "the card did not open".
    no_cov.sort(key=lambda e: (0 if str(e.get("raw_status") or "") in ("full", "partial") else 1,
                               -int(e.get("start_ms") or 0)))

    both = [e for e in cov_events if jump_view(e)["has_pre_button"]]
    sample = (both or cov_events or [None])[0]
    pre_sample = (pre_events or [None])[0]
    no_cov_sample = (no_cov or [None])[0]

    samples = {
        "events": len(events),
        "recent_events": len(recent),
        "coverage": len(cov_events),
        "coverage_with_pre": len(pre_events),
        "no_coverage": len(no_cov),
        "group_reps": len(reps),
        "coverage_ungrouped": sum(1 for e in recent if jump_view(e)["has_body_button"]),
        "api": api_meta,
        "picked": {
            "coverage": ({"id": sample.get("id"), "lens": sample.get("lens_id"), "start_ms": sample.get("start_ms"),
                          "end_ms": sample.get("end_ms"), **jump_view(sample), "coverage": coverage_summary(sample)}
                         if sample else None),
            "pre": ({"id": pre_sample.get("id"), "lens": pre_sample.get("lens_id"),
                      "start_ms": pre_sample.get("start_ms"), **jump_view(pre_sample)}
                    if pre_sample else None),
            "no_coverage": ({"id": no_cov_sample.get("id"), "lens": no_cov_sample.get("lens_id"),
                              "start_ms": no_cov_sample.get("start_ms"), "raw_status": no_cov_sample.get("raw_status"),
                              "coverage_status": (no_cov_sample.get("coverage") or {}).get("status") or "",
                              "historical": bool((no_cov_sample.get("coverage") or {}).get("historical"))}
                             if no_cov_sample else None),
        },
    }

    if not cov_events:
        check("event detail jump: a coverage event exists in the window", False if args.require_coverage else True,
              {"require_coverage": bool(args.require_coverage), "coverage": 0, "events": len(events),
               "note": ("required but no event with saved coverage" if args.require_coverage
                        else "explicit not_applicable: no event with saved coverage in the window")})
        if args.require_coverage:
            return finish(args, checks, samples, shots, {}, base)
    else:
        check("event detail jump: a coverage event exists in the window", True,
              {"coverage": len(cov_events), "coverage_with_pre": len(pre_events)})

    flows = {}
    page_errors = []

    with sync_playwright() as pw:
        launch = {}
        if args.chrome:
            launch["executable_path"] = args.chrome
        browser = pw.chromium.launch(**launch)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        ctx.add_init_script("localStorage.setItem('kanjia_token', %s)" % json.dumps(token))
        page = ctx.new_page()
        page.set_default_timeout(args.timeout * 1000)
        page.on("pageerror", lambda e: page_errors.append(str(e)[:200]))
        if args.serve_events_js:
            # Preview an unreleased events.js against real data without
            # touching the server: every other request still goes to --base.
            with open(args.serve_events_js, encoding="utf-8") as fh:
                js_body = fh.read()
            page.route("**/views/events.js*", lambda route: route.fulfill(
                status=200, content_type="text/javascript; charset=utf-8", body=js_body))

        def goto_events():
            # range=7d forces a fresh, unfiltered list (a bare #/events would
            # restore the last list state, possibly lens-filtered by a fallback).
            page.goto(base + "/#/events?range=7d", wait_until="domcontentloaded")
            page.wait_for_selector(".ev-card", timeout=args.timeout * 1000)

        def open_card(ev_id, lens=None):
            # A history back from the playback page can restore the previous
            # detail dialog on top of the list; close it before touching cards.
            if page.query_selector('#modalHost .modal-card'):
                page.evaluate("() => { const b = document.querySelector('#modalHost .modal-card [data-close]'); if (b) b.click(); }")
                try:
                    page.wait_for_function("() => !document.querySelector('#modalHost .modal-card')", timeout=5000)
                except Exception:
                    page.keyboard.press("Escape")
                    page.wait_for_timeout(300)
            loc = page.locator('.ev-card[data-id="%s"]' % ev_id)
            for _ in range(10):
                if loc.count() > 0:
                    break
                page.evaluate("() => { const s = document.querySelector('#evSentinel'); if (s) s.scrollIntoView(); else window.scrollTo(0, document.body.scrollHeight); }")
                page.wait_for_timeout(700)
            if loc.count() == 0 and lens:
                # An old event sits deep in the paginated list: narrow the list
                # to its lens (the events view accepts ?lens= / ?range= in the hash).
                page.goto(base + "/#/events?lens=" + urllib.parse.quote(lens, safe="") + "&range=7d",
                          wait_until="domcontentloaded")
                page.wait_for_selector(".ev-card", timeout=args.timeout * 1000)
                for _ in range(20):
                    if loc.count() > 0:
                        break
                    page.evaluate("() => { const s = document.querySelector('#evSentinel'); if (s) s.scrollIntoView(); else window.scrollTo(0, document.body.scrollHeight); }")
                    page.wait_for_timeout(600)
            if loc.count() == 0:
                # Last resort: the events view accepts ?id= and opens the same
                # detail dialog (events.js render() calls openDetail(query.id)).
                # A live fixture can re-group the card away between the API
                # read and the render, so the deep link is the stable path.
                page.goto(base + "/#/events?id=%d&range=7d" % int(ev_id), wait_until="domcontentloaded")
                try:
                    page.wait_for_selector('#modalHost .modal-card .modal-foot [data-act="handled"]',
                                         timeout=args.timeout * 1000)
                except Exception:
                    return {"opened": False, "reason": "event card not found and the detail deep link did not render"}
                page.wait_for_timeout(500)
                return {"opened": True, "via": "detail-deeplink"}
            loc.first.locator(".ev-sub").first.click()
            try:
                page.wait_for_selector('#modalHost .modal-card .modal-foot [data-act="handled"]',
                                     timeout=args.timeout * 1000)
            except Exception:
                return {"opened": False, "reason": "detail footer did not render"}
            page.wait_for_timeout(500)
            return {"opened": True, "via": "card"}

        def close_detail():
            page.evaluate("() => { const b = document.querySelector('#modalHost .modal-card [data-close]'); if (b) b.click(); }")
            try:
                page.wait_for_function("() => !document.querySelector('#modalHost .modal-card')", timeout=5000)
            except Exception:
                pass

        def footer_detail():
            f = page.evaluate(FOOTER_JS)
            return f

        # ---------------------------------------------------------- coverage sample
        goto_events()
        flows["events_list"] = {"cards": page.locator(".ev-card").count()}

        if sample:
            ev_id = sample.get("id")
            jv = jump_view(sample)
            exp = {"lens": sample.get("lens_id") or "", "t": jv["expected_body_at"],
                   "day": day_key(jv["expected_body_at"])}
            r = open_card(ev_id)
            check("coverage event: the card opens the detail dialog", r.get("opened"),
                  {"event_id": mask_id(ev_id), "reason": r.get("reason", ""), "lens": exp["lens"]})
            foot = footer_detail() if r.get("opened") else {"open": False}
            flows["coverage_detail"] = foot
            check("coverage event: detail shows the body jump button with the expected text",
                  bool(foot.get("hasBody")) and button_text_ok(foot.get("bodyText"), jv["body_label"]),
                  {"expected": jv["body_label"], "actual": foot.get("bodyText"),
                   "buttons": [b["text"] for b in foot.get("buttons", [])]})
            if jv["has_pre_button"]:
                check("coverage event: detail shows the pre-roll jump button with a legal label",
                      bool(foot.get("hasPre")) and button_text_ok(foot.get("preText"), jv["pre_label"]),
                      {"expected": jv["pre_label"], "actual": foot.get("preText")})
            if args.shots_dir:
                shot(page, "01-detail-coverage-1440x900.png", "1440x900",
                     "event detail: body=%s pre=%s" % (foot.get("bodyText") or "-", foot.get("preText") or "-"), ev_id)

            # ---- jump-body
            page.click('#modalHost .modal-card [data-act="jump-body"]')
            ok_url, h = wait_playback(page, exp, 20000)
            check("jump-body: URL is #/playback? with lens, t and day from the rule", ok_url,
                  {"expected": exp, "hash": h})
            st = wait_pane(page, 25)
            flows["body"] = st
            check("jump-body: .sync-pane appears and its state is recorded",
                  bool(st) and st["panesCount"] >= 1 and all(p["state"] for p in st["panes"]),
                  {"panes": st["panes"] if st else [], "settled": st.get("settled") if st else None})
            check("jump-body: the pane reaches a playable state (ready/playing/paused)",
                  bool(st) and any(p["state"] in ("ready", "playing", "paused") for p in st["panes"]),
                  {"panes": st["panes"] if st else []})
            check("jump-body: the event source bar shows the event context",
                  bool(st) and st["sourceVisible"] and st["sourceText"].startswith("来自事件："),
                  {"sourceVisible": st.get("sourceVisible") if st else None,
                   "sourceText": st.get("sourceText") if st else "",
                   "jumpState": st.get("jumpState") if st else ""})
            src = (st or {}).get("evsource") or {}
            check("b3: the saved event source is bound to the clicked event",
                  src.get("id") == ev_id and src.get("lens") == sample.get("lens_id"),
                  {"evsource_id": mask_id(src.get("id")) if src.get("id") else None,
                   "evsource_lens": src.get("lens"), "expected_lens": sample.get("lens_id")})
            if args.shots_dir:
                shot(page, "02-playback-body-1440x900.png", "1440x900",
                     "playback after jump-body: panes=%s" % ",".join("%s:%s" % (p["lens"], p["state"]) for p in (st or {}).get("panes", [])), ev_id)
                page.set_viewport_size({"width": 390, "height": 844})
                page.wait_for_timeout(900)
                shot(page, "03-playback-body-390x844.png", "390x844",
                     "playback after jump-body (mobile): panes=%s" % ",".join("%s:%s" % (p["lens"], p["state"]) for p in (st or {}).get("panes", [])), ev_id)
                page.set_viewport_size({"width": 1440, "height": 900})
                page.wait_for_timeout(500)

            # ---- jump-pre (from the pre sample, same event when it has a pre-roll)
            if pre_sample:
                pv = jump_view(pre_sample)
                pid = pre_sample.get("id")
                pexp = {"lens": pre_sample.get("lens_id") or "", "t": pv["expected_pre_at"],
                        "day": day_key(pv["expected_pre_at"])}
                page.go_back()
                page.wait_for_selector(".ev-card", timeout=args.timeout * 1000)
                r2 = open_card(pid)
                foot2 = footer_detail() if r2.get("opened") else {"open": False}
                check("pre-roll event: detail shows the pre jump button with the expected text",
                      bool(foot2.get("hasPre")) and button_text_ok(foot2.get("preText"), pv["pre_label"]),
                      {"expected": pv["pre_label"], "actual": foot2.get("preText"), "opened": r2.get("opened")})
                if args.shots_dir and foot2.get("hasPre"):
                    shot(page, "04-detail-pre-1440x900.png", "1440x900",
                         "event detail: pre=%s" % (foot2.get("preText") or "-"), pid)
                if foot2.get("hasPre"):
                    page.click('#modalHost .modal-card [data-act="jump-pre"]')
                    ok_pre, h2 = wait_playback(page, pexp, 20000)
                    check("jump-pre: URL is #/playback? with lens, t and day from the rule", ok_pre,
                          {"expected": pexp, "hash": h2})
                    st2 = wait_pane(page, 25)
                    flows["pre"] = st2
                    check("jump-pre: .sync-pane appears and its state is recorded",
                          bool(st2) and st2["panesCount"] >= 1 and all(p["state"] for p in st2["panes"]),
                          {"panes": st2["panes"] if st2 else [], "settled": st2.get("settled") if st2 else None})
                    check("jump-pre: the pane reaches a playable state (ready/playing/paused)",
                          bool(st2) and any(p["state"] in ("ready", "playing", "paused") for p in st2["panes"]),
                          {"panes": st2["panes"] if st2 else []})
                    src2 = (st2 or {}).get("evsource") or {}
                    check("jump-pre: the event source bar still shows the event context",
                          bool(st2) and st2["sourceVisible"] and st2["sourceText"].startswith("来自事件：")
                          and src2.get("id") == pid,
                          {"sourceVisible": st2.get("sourceVisible") if st2 else None,
                           "sourceText": st2.get("sourceText") if st2 else "",
                           "evsource_id": mask_id(src2.get("id")) if src2.get("id") else None,
                           "expected_id": mask_id(pid)})
                    page.go_back()
                    page.wait_for_selector(".ev-card", timeout=args.timeout * 1000)
            else:
                check("pre-roll jump: not applicable (no event with saved pre-roll in the window)", True,
                      {"coverage_with_pre": 0,
                       "note": "explicit not_applicable: coverage.policy_pre_ms is 0 for every coverage event here"})

            # ------------------------------------------------------ no-coverage event
            if no_cov_sample:
                nid = no_cov_sample.get("id")
                r3 = open_card(nid, lens=no_cov_sample.get("lens_id"))
                foot3 = footer_detail() if r3.get("opened") else {"open": False}
                flows["no_coverage_detail"] = foot3
                check("no-coverage event: the detail shows neither jump-body nor jump-pre",
                      r3.get("opened") and not foot3.get("hasBody") and not foot3.get("hasPre"),
                      {"opened": r3.get("opened"), "via": r3.get("via"), "reason": r3.get("reason"),
                       "hasBody": foot3.get("hasBody"), "hasPre": foot3.get("hasPre"),
                       "buttons": [b["text"] for b in foot3.get("buttons", [])]})
                close_detail()
            else:
                check("no-coverage event: not applicable (every event in the window has a jump button)", True,
                      {"no_coverage": 0, "note": "explicit not_applicable"})

            # ------------------------------------------------------------- B3 context
            # 1) quick open/close of the detail must not create or drop context
            goto_events()
            src_before = (page.evaluate(PANE_JS) or {}).get("evsource") or {}
            if not src_before.get("id"):
                # A build that drops the context on a pre-roll jump leaves no
                # context to preserve; re-establish one from the coverage event
                # so this check tests open/close itself, not the previous flow.
                goto_events()
                r0 = open_card(ev_id, lens=sample.get("lens_id"))
                if r0.get("opened"):
                    page.click('#modalHost .modal-card [data-act="jump-body"]')
                    wait_playback(page, {"lens": sample.get("lens_id") or "",
                                         "t": jump_view(sample)["expected_body_at"],
                                         "day": day_key(jump_view(sample)["expected_body_at"])}, 20000)
                    wait_pane(page, 25)
                    goto_events()
                    src_before = (page.evaluate(PANE_JS) or {}).get("evsource") or {}
            r4 = open_card(ev_id, lens=sample.get("lens_id"))
            close_detail()
            after_close = page.evaluate(PANE_JS)
            src_after = after_close.get("evsource") or {}
            check("b3: quick detail open/close does not navigate or change the saved context",
                  r4.get("opened") and not page.evaluate("() => location.hash").startswith("#/playback")
                  and (src_after.get("id") or 0) == (src_before.get("id") or 0) and (src_after.get("id") or 0) > 0,
                  {"hash": after_close.get("hash"),
                   "before_id": mask_id(src_before.get("id")) if src_before.get("id") else None,
                   "after_id": mask_id(src_after.get("id")) if src_after.get("id") else None})

            # 2) a direct playback URL that does not match the saved source must drop it
            other_lens = ""
            for e in events:
                if e.get("lens_id") and e.get("lens_id") != sample.get("lens_id"):
                    other_lens = e.get("lens_id")
                    break
            if other_lens:
                mism = {"day": day_key(sample.get("start_ms")), "lens": other_lens, "t": str(sample.get("start_ms"))}
            else:
                mism = {"day": day_key(sample.get("start_ms") - 86400 * 1000),
                        "lens": sample.get("lens_id"), "t": str(sample.get("start_ms"))}
            page.goto(base + "/#/playback?" + urllib.parse.urlencode(mism), wait_until="domcontentloaded")
            page.wait_for_selector(".sync-pane", timeout=args.timeout * 1000)
            page.wait_for_timeout(1200)
            st3 = page.evaluate(PANE_JS)
            src3 = st3.get("evsource") or {}
            flows["mismatch_playback"] = st3
            check("b3: a direct playback URL drops the stale event context (source bar hidden, sessionStorage cleared)",
                  (not st3.get("sourceVisible")) and not src3.get("id"),
                  {"hash": st3.get("hash"), "sourceVisible": st3.get("sourceVisible"),
                   "sourceText": st3.get("sourceText"),
                   "evsource_id": mask_id(src3.get("id")) if src3.get("id") else None,
                   "mismatch": mism})

            # 3) jumping from a second coverage event replaces the source context
            second = next((e for e in cov_events if e.get("id") != ev_id), None)
            if second:
                sid = second.get("id")
                sjv = jump_view(second)
                sexp = {"lens": second.get("lens_id") or "", "t": sjv["expected_body_at"],
                        "day": day_key(sjv["expected_body_at"])}
                goto_events()
                r5 = open_card(sid)
                foot5 = footer_detail() if r5.get("opened") else {}
                if foot5.get("hasBody"):
                    page.click('#modalHost .modal-card [data-act="jump-body"]')
                    ok2, h3 = wait_playback(page, sexp, 20000)
                    st4 = wait_pane(page, 25)
                    src4 = (st4 or {}).get("evsource") or {}
                    flows["second_event"] = {"hash": h3, "panes": (st4 or {}).get("panes"),
                                            "sourceText": (st4 or {}).get("sourceText")}
                    check("b3: jumping from a second event replaces the event context (no stale id)",
                          ok2 and src4.get("id") == sid and src4.get("id") != ev_id,
                          {"expected_id": mask_id(sid), "via": r5.get("via"), "reason": r5.get("reason"),
                           "evsource_id": mask_id(src4.get("id")) if src4.get("id") else None,
                           "sourceText": (st4 or {}).get("sourceText")})
                else:
                    check("b3: jumping from a second event replaces the event context (no stale id)", False,
                          {"opened": r5.get("opened"), "via": r5.get("via"), "reason": r5.get("reason"),
                           "hasBody": foot5.get("hasBody"), "second_id": mask_id(sid)})
            else:
                check("b3: second coverage event available for context replacement", True,
                      {"coverage_events": len(cov_events), "note": "explicit not_applicable: only one coverage event in the window"})

        check("no uncaught page errors", not page_errors, page_errors[:5])
        browser.close()

    return finish(args, checks, samples, shots, flows, base)


def finish(args, checks, samples, shots, flows, base):
    failed = [c for c in checks if not c["ok"]]
    ok = not failed
    rep = {
        "ok": ok,
        "base": base,
        "label": args.label,
        "checks": checks,
        "failed": len(failed),
        "samples": samples,
        "shots": shots,
        "flows": flows,
        "require_coverage": bool(args.require_coverage),
        "at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
    }
    if args.out:
        d = os.path.dirname(os.path.abspath(args.out))
        if d:
            os.makedirs(d, exist_ok=True)
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(rep, f, ensure_ascii=False, indent=2)
    print("RESULT %s (%d checks, %d failed)" % ("PASS" if ok else "FAIL", len(checks), len(failed)))
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
