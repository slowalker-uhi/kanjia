#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Round 67 E2 - browser acceptance for the 4/6-lens playback wall (LAB).

Covers 6 logical LAB lenses (4 recorded + 2 view-only): pane counts, per-pane
title/state, honest view-only state, grid geometry, four viewports with zero
overflow, real focus/density/mode/layout controls, hash preservation
(day/time/lens/lenses), dark/light themes and screenshots.

Run:
  py -3 -X utf8 scripts/testing/playback_multi_accept.py --base http://127.0.0.1:18780
      --password <admin> --chrome "C:/Program Files/Google/Chrome/Application/chrome.exe"
"""
import argparse
import datetime
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

from playwright.sync_api import sync_playwright

STATE_WORDS = [
    "未加载", "加载中…", "已就绪", "播放中", "已暂停",
    "该时刻没有此镜头录像", "该镜头当天没有录像", "读取失败", "状态过期",
    # Round 68: live tail and the HEVC capability gate are their own states.
    "已到录像末尾", "编码不支持",
]
VIEW_ONLY_TEXT = "该镜头当天没有录像"
REQUIRED_SHOTS = [
    "4-1440-dark", "4-1440-light", "4-390-dark", "4-320-dark",
    "6-1440-dark", "6-1440-light", "6-1024-dark", "6-390-dark", "6-320-dark",
]

JS_STATE = '() => (window.__wsState ? window.__wsState() : null)'

JS_GEOM = """() => {
  const round = (v) => Math.round(v);
  const vis = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
  const allEl = document.querySelector('#wsAll');
  const panes = [...document.querySelectorAll('#wsAll .sync-pane')].filter(vis);
  const rects = panes.map((p) => {
    const r = p.getBoundingClientRect();
    const st = p.querySelector('[data-role=state]');
    const cap = p.querySelector('figcaption b');
    return {lens: p.dataset.lens || '', left: r.left, top: r.top, width: r.width, height: r.height,
            state: p.dataset.state || '', text: st ? st.textContent.trim() : '',
            title: cap ? cap.textContent.trim() : ''};
  });
  const xs = [...new Set(rects.map((r) => round(r.left)))].sort((a, b) => a - b);
  const ys = [...new Set(rects.map((r) => round(r.top)))].sort((a, b) => a - b);
  const de = document.documentElement, body = document.body;
  const tlEl = document.querySelector('#wsTlCard');
  const gridEl = document.querySelector('#wsGridCard');
  const tl = tlEl ? tlEl.getBoundingClientRect() : {top: 0};
  const grid = gridEl ? gridEl.getBoundingClientRect() : {height: 0};
  const all = allEl ? allEl.getBoundingClientRect() : {height: 0, width: 0};
  const visible = [...document.querySelectorAll('.sync-pane')].filter(vis);
  const focusBox = [...document.querySelectorAll('#wsFocusBox .sync-pane')].filter(vis);
  return {panes: rects, cols: xs.length, rows: ys.length, xs: xs, ys: ys,
          previewH: round(all.height), previewW: round(all.width), gridH: round(grid.height),
          timelineTop: round(tl.top), paneW: rects.length ? round(rects[0].width) : 0,
          paneH: rects.length ? round(rects[0].height) : 0,
          visiblePanes: visible.length, focusBoxPanes: focusBox.length,
          stripButtons: document.querySelectorAll('#wsStrip .sw-strip-btn').length,
          overflow: Math.max(0, de.scrollWidth - de.clientWidth),
          bodyOverflow: Math.max(0, body.scrollWidth - body.clientWidth),
          viewportW: window.innerWidth, viewportH: window.innerHeight};
}"""

JS_COUNTS = """() => {
  const vis = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
  const q = (s) => [...document.querySelectorAll(s)].filter(vis).length;
  return {allVis: q('#wsAll .sync-pane'), focusBoxVis: q('#wsFocusBox .sync-pane'),
          strip: document.querySelectorAll('#wsStrip .sw-strip-btn').length,
          allClass: (document.querySelector('#wsAll') || {}).className || '',
          theme: document.documentElement.getAttribute('data-theme') || '',
          layoutDisabled: !!(document.querySelector('#wsLayout') || {}).disabled};
}"""

JS_CONTRAST = """() => {
  const nums = (s) => (String(s).match(/[0-9.]+/g) || []).map(Number);
  const lum = (c) => {
    const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
    return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b);
  };
  const ratio = (a, b) => { const l1 = lum(a), l2 = lum(b); const hi = Math.max(l1, l2), lo = Math.min(l1, l2); return (hi + 0.05) / (lo + 0.05); };
  const cap = document.querySelector('.sync-pane figcaption');
  const title = document.querySelector('.sync-pane figcaption b');
  if (!cap || !title) return {ok: false, reason: 'missing caption'};
  const cs = getComputedStyle(cap), ts = getComputedStyle(title);
  let bg = nums(cs.backgroundColor);
  if (bg.length < 3 || (bg.length > 3 && bg[3] === 0)) {
    bg = nums(getComputedStyle(cap.closest('.sync-pane')).backgroundColor);
  }
  const fg = nums(ts.color);
  return {ok: true, ratio: Math.round(ratio({r: fg[0], g: fg[1], b: fg[2]}, {r: bg[0], g: bg[1], b: bg[2]}) * 100) / 100, fg: ts.color, bg: cs.backgroundColor, title: title.textContent.trim()};
}
"""

def api_json(base, token, path, method="GET", body=None, timeout=30):
    data = json.dumps(body).encode("utf-8") if body is not None else None
    req = urllib.request.Request(base.rstrip("/") + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return json.load(resp)
    except urllib.error.HTTPError as exc:
        detail = exc.read().decode("utf-8", "replace")[:300]
        raise RuntimeError("HTTP %s %s: %s" % (exc.code, path.split("?")[0], detail))

def login(base, user, password):
    body = json.dumps({"username": user, "password": password}).encode("utf-8")
    req = urllib.request.Request(base.rstrip("/") + "/api/auth/login", data=body,
                                 headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            return json.load(resp).get("token") or ""
    except urllib.error.HTTPError as exc:
        raise RuntimeError("login HTTP %s" % exc.code)

def natural_key(s):
    return [int(t) if t.isdigit() else t for t in re.split("([0-9]+)", str(s))]

def pick_six(cams, state_cams):
    groups = {}
    for c in cams:
        groups.setdefault(c.get("name") or "", []).append(c)
    state_ids = {}
    for sc in state_cams or []:
        if sc.get("name"):
            state_ids[sc["name"]] = sc.get("id")
    picked = []
    used = set()
    for name in sorted(groups, key=natural_key):
        cands = groups[name]
        cid = state_ids.get(name)
        cam = next((c for c in cands if cid and c.get("id") == cid), cands[0])
        lenses = cam.get("lenses") or []
        if not lenses:
            continue
        picked.append({"camera": name, "camera_id": cam.get("id"), "lens": lenses[0]})
        used.add(cam.get("id"))
    rec = [x for x in picked if x["lens"].get("record") is True]
    vo = [x for x in picked if x["lens"].get("record") is False]
    if len(rec) < 4 or len(vo) < 2:
        for c in cams:
            if c.get("id") in used:
                continue
            for l in c.get("lenses") or []:
                if l.get("record") is True and len(rec) < 4:
                    rec.append({"camera": c.get("name"), "camera_id": c.get("id"), "lens": l})
                elif l.get("record") is False and len(vo) < 2:
                    vo.append({"camera": c.get("name"), "camera_id": c.get("id"), "lens": l})
            used.add(c.get("id"))
    return rec[:4] + vo[:2]

def ensure_six(base, token, password, state_cams):
    cams = api_json(base, token, "/api/cameras").get("cameras") or []
    rec = [l for c in cams for l in (c.get("lenses") or []) if l.get("record") is True]
    vo = [l for c in cams for l in (c.get("lenses") or []) if l.get("record") is False]
    if len(rec) < 4 or len(vo) < 2:
        script = os.path.join("scripts", "testing", "lab_lenses.py")
        env = dict(os.environ)
        env["KANJIA_ADMIN_PASS"] = password
        cmd = [sys.executable, "-X", "utf8", script, "--base", base, "--count", "6", "--view-only", "2"]
        print("lab_lenses: need more lenses (record=%d view_only=%d), running fixture script" % (len(rec), len(vo)))
        proc = subprocess.run(cmd, env=env, capture_output=True, text=True, timeout=180)
        print("lab_lenses exit=%s out=%s" % (proc.returncode, (proc.stdout or "").strip()[:300]))
        if proc.returncode != 0:
            print("lab_lenses stderr: " + (proc.stderr or "").strip()[:300], file=sys.stderr)
        cams = api_json(base, token, "/api/cameras").get("cameras") or []
    return pick_six(cams, state_cams)

def day_bounds_ms(day):
    tz = datetime.datetime.now().astimezone().tzinfo
    d = datetime.datetime.strptime(day, "%Y-%m-%d").replace(tzinfo=tz)
    start = int(d.timestamp() * 1000)
    return start, start + 86400000

def lens_segments(base, token, lid, frm, to):
    qs = urllib.parse.urlencode({"lens": lid, "from": frm, "to": to, "limit": 2000})
    return api_json(base, token, "/api/recordings?" + qs).get("segments") or []

def lens_codecs(base, token, day, ids):
    # Newest segment codec per lens. A browser without an HEVC decoder (the CI
    # Playwright chromium) cannot play HEVC panes: they must show the error
    # state while the H.264 panes still play. Never hide that behind a pass.
    frm, to = day_bounds_ms(day)
    out = {}
    for lid in ids:
        segs = [s for s in lens_segments(base, token, lid, frm, to) if s.get("codec")]
        if segs:
            newest = max(segs, key=lambda s: int(s.get("start_ms") or 0))
            out[lid] = str(newest.get("codec") or "").lower()
        else:
            out[lid] = ""
    return out

def find_time(base, token, day, rec_ids):
    frm, to = day_bounds_ms(day)
    segs = {lid: lens_segments(base, token, lid, frm, to) for lid in rec_ids}
    cands = []
    first = segs.get(rec_ids[0]) or []
    for s in first:
        t = int(s.get("start_ms") or 0) + 3000
        if t <= 0:
            continue
        if all(any(int(x.get("start_ms") or 0) <= t < int(x.get("end_ms") or 0) for x in (segs.get(i) or [])) for i in rec_ids):
            cands.append(t)
    if cands:
        cands.sort()
        return cands[len(cands) // 2], "common", segs
    for s in sorted(first, key=lambda x: int(x.get("start_ms") or 0), reverse=True):
        return int(s.get("start_ms") or 0) + 3000, "fallback_first_lens", segs
    return 0, "none", segs

def build_url(base, day, lens_ids, layout, t):
    qs = urllib.parse.urlencode({
        "day": day, "mode": "multi", "lenses": ",".join(lens_ids),
        "layout": str(layout), "t": str(int(t)),
    })
    return base.rstrip("/") + "/#/playback?" + qs

def get_state(page):
    try:
        return page.evaluate(JS_STATE)
    except Exception:
        return None

def wait_until(page, fn, timeout=10, interval=0.3):
    end = time.time() + timeout
    while time.time() < end:
        try:
            if fn():
                return True
        except Exception:
            pass
        page.wait_for_timeout(int(interval * 1000))
    try:
        return bool(fn())
    except Exception:
        return False

def open_playback(page, url, timeout=90):
    try:
        page.goto(url, wait_until="domcontentloaded", timeout=30000)
    except Exception as exc:
        return None, "goto: %s" % exc
    ok = wait_until(page, lambda: page.evaluate("() => !!window.__wsState && document.querySelectorAll('.sync-pane').length > 0"), timeout, 0.5)
    if not ok:
        return None, "workspace did not initialise"
    end = time.time() + timeout
    while time.time() < end:
        st = get_state(page) or {}
        states = [p.get("state") for p in st.get("panes") or []]
        if states and "loading" not in states and "idle" not in states:
            break
        page.wait_for_timeout(500)
    page.wait_for_timeout(1500)
    return get_state(page), ""

def hash_params(page):
    try:
        h = page.evaluate("() => location.hash || ''")
    except Exception:
        return {}
    if "?" not in h:
        return {}
    qs = h.split("?", 1)[1]
    return {k: v[0] for k, v in urllib.parse.parse_qs(qs, keep_blank_values=True).items()}

def wait_hash(page, pred, timeout=8):
    end = time.time() + timeout
    last = {}
    while time.time() < end:
        last = hash_params(page)
        try:
            if pred(last):
                return last
        except Exception:
            pass
        page.wait_for_timeout(200)
    return last

def same_core(a, b):
    return all(a.get(k) == b.get(k) for k in ("day", "t", "lens", "lenses"))

def ensure_density(page, density):
    st = get_state(page) or {}
    if st.get("density") == density:
        return True
    try:
        page.locator('#wsDensity button[data-density="%s"]' % density).first.click()
    except Exception:
        return False
    return bool(wait_until(page, lambda: (get_state(page) or {}).get("density") == density, 6, 0.2))

def click_density(page, density):
    try:
        page.locator('#wsDensity button[data-density="%s"]' % density).first.click()
    except Exception as exc:
        print("density click failed: %s" % exc)
        return False
    return bool(wait_until(page, lambda: (get_state(page) or {}).get("density") == density, 6, 0.2))

def ensure_theme(page, theme):
    cur = page.evaluate("() => document.documentElement.getAttribute('data-theme') || ''")
    if cur == theme:
        return True
    try:
        page.locator("#themeBtn").first.click()
    except Exception:
        return False
    ok = bool(wait_until(page, lambda: page.evaluate("() => document.documentElement.getAttribute('data-theme') || ''") == theme, 5, 0.2))
    if ok:
        page.wait_for_timeout(400)
    return ok

def set_viewport(page, w, h):
    page.set_viewport_size({"width": w, "height": h})
    page.wait_for_timeout(600)

def take_shot(page, shots_dir, name, viewport, theme, note=""):
    os.makedirs(shots_dir, exist_ok=True)
    path = os.path.join(shots_dir, name + ".png")
    g = page.evaluate(JS_GEOM)
    page.screenshot(path=path, full_page=False)
    return {
        "path": path.replace(os.sep, "/"), "name": name,
        "viewport": "%dx%d" % (viewport[0], viewport[1]), "theme": theme, "note": note,
        "overflow": g.get("overflow"), "bodyOverflow": g.get("bodyOverflow"),
        "panes": len(g.get("panes") or []), "visiblePanes": g.get("visiblePanes"),
        "focusBoxPanes": g.get("focusBoxPanes"), "stripButtons": g.get("stripButtons"),
        "cols": g.get("cols"), "rows": g.get("rows"),
        "previewH": g.get("previewH"), "previewW": g.get("previewW"),
        "gridH": g.get("gridH"), "timelineTop": g.get("timelineTop"),
        "paneW": g.get("paneW"), "paneH": g.get("paneH"),
        "paneStates": [{"lens": p["lens"], "title": p["title"], "state": p["state"], "text": p["text"]}
                       for p in g.get("panes") or []],
    }

def parse_args():
    ap = argparse.ArgumentParser(description="Round 67 E2: 4/6-lens playback wall browser acceptance (LAB)")
    ap.add_argument("--base", default=os.environ.get("KJ_BASE", "http://127.0.0.1:18780"))
    ap.add_argument("--token", default=os.environ.get("KJ_TOKEN", ""))
    ap.add_argument("--user", default=os.environ.get("KJ_USER", "admin"))
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", os.environ.get("KJ_PASS", "")))
    ap.add_argument("--chrome", default=os.environ.get("KJ_CHROME", ""))
    ap.add_argument("--out", default="runs/r67/lab-playback-multi.json")
    ap.add_argument("--shots-dir", default="runs/r67/shots-lab")
    ap.add_argument("--state", default="runs/lab/state.json")
    ap.add_argument("--timeout", type=int, default=90)
    return ap.parse_args()

def main():
    args = parse_args()
    os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
    os.makedirs(args.shots_dir, exist_ok=True)
    checks = []
    shots = []
    page_errors = []

    def check(name, ok, detail=""):
        checks.append({"name": name, "ok": bool(ok), "detail": str(detail)})
        print(("PASS " if ok else "FAIL ") + name + ((" | " + str(detail)) if detail else ""))

    def write_result(extra=None):
        result = {
            "ok": all(c["ok"] for c in checks),
            "checks": checks,
            "shots": shots,
            "at": datetime.datetime.now().astimezone().isoformat(timespec="seconds"),
            "base": args.base,
            "page_errors": page_errors,
        }
        if extra:
            result.update(extra)
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(result, f, ensure_ascii=False, indent=2)
        print("wrote %s ok=%s checks=%d failed=%d" % (args.out, result["ok"], len(checks), sum(1 for c in checks if not c["ok"])))
        return result

    state_cams = []
    state_password = ""
    if os.path.exists(args.state):
        try:
            with open(args.state, encoding="utf-8") as f:
                stj = json.load(f)
            state_cams = stj.get("cameras") or []
            state_password = stj.get("password") or ""
        except Exception as exc:
            print("state file unreadable: %s" % exc)
    host = urllib.parse.urlparse(args.base).hostname or ""
    password = args.password or (state_password if host in ("127.0.0.1", "localhost", "::1") else "")
    if not args.token and not password:
        print("no token and no password (use --password or KANJIA_ADMIN_PASS)", file=sys.stderr)
        return 2
    token = args.token or login(args.base, args.user, password)
    if not token:
        print("login failed: empty token", file=sys.stderr)
        return 2

    selected = ensure_six(args.base, token, password, state_cams)
    rec_rows = [x for x in selected if x["lens"].get("record") is True]
    vo_rows = [x for x in selected if x["lens"].get("record") is False]
    if len(rec_rows) != 4 or len(vo_rows) != 2:
        check("fixture: 4 recorded + 2 view-only lenses available", False, "record=%d view_only=%d" % (len(rec_rows), len(vo_rows)))
        write_result()
        return 2
    selected = rec_rows + vo_rows
    lens_ids = [x["lens"]["id"] for x in selected]
    rec_ids = [x["lens"]["id"] for x in rec_rows]
    vo_ids = [x["lens"]["id"] for x in vo_rows]

    q = urllib.parse.urlencode({"lenses": ",".join(rec_ids), "limit": 60})
    days_resp = api_json(args.base, token, "/api/recordings/days?" + q)
    day_list = sorted(days_resp.get("days") or [], key=lambda d: d.get("day") or "")
    if not day_list:
        check("fixture: recorded lenses have a recording day", False, "no days for %s" % rec_ids)
        write_result()
        return 2
    day = day_list[-1]["day"]
    t, t_source, segs = find_time(args.base, token, day, rec_ids)
    if not t:
        check("fixture: recorded lenses have segments on %s" % day, False, "no common time")
        write_result()
        return 2
    codecs = lens_codecs(args.base, token, day, rec_ids)
    print("fixture codecs: %s" % codecs)
    frm, to = day_bounds_ms(day)
    vo_segments = {lid: len(lens_segments(args.base, token, lid, frm, to)) for lid in vo_ids}
    rec_counts = {lid: len(segs.get(lid) or []) for lid in rec_ids}
    print("fixture: day=%s t=%s (%s) record=%s view_only=%s" % (day, t, t_source, rec_counts, vo_segments))
    check("fixture: 6 lenses = 4 recorded + 2 view-only", len(selected) == 6, "ids=%s" % lens_ids)
    check("fixture: recorded lenses have segments on day", all(rec_counts[k] > 0 for k in rec_ids), str(rec_counts))
    check("fixture: view-only lenses have no segments (LAB truth)", all(v == 0 for v in vo_segments.values()), str(vo_segments))

    with sync_playwright() as pw:
        launch = {"headless": True}
        if args.chrome:
            launch["executable_path"] = args.chrome
        browser = pw.chromium.launch(**launch)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        hevc_supported = None
        undecodable = []
        ctx.add_init_script(
            "localStorage.setItem('kanjia_token', %s);" % json.dumps(token)
            + "localStorage.setItem('kanjia_theme','dark');"
            + "localStorage.setItem('kanjia_pb_density','screen');"
            + "localStorage.removeItem('kanjia_days_scope');"
        )
        probe = ctx.new_page()
        hevc_supported = bool(probe.evaluate(
            "() => { const v = document.createElement('video');"
            " return !!(v.canPlayType('video/mp4; codecs=\"hvc1.1.6.L120.90\"')"
            " || v.canPlayType('video/mp4; codecs=\"hev1.1.6.L153.90\"')); }"))
        probe.close()
        undecodable = [lid for lid in rec_ids if codecs.get(lid) in ("hevc", "h265") and not hevc_supported]
        print("browser hevc_supported=%s undecodable=%s" % (hevc_supported, undecodable))

        errs4 = []
        ids4 = rec_ids[:]
        page4 = ctx.new_page()
        page4.on("pageerror", lambda e: errs4.append(str(e)))
        st4, err4 = open_playback(page4, build_url(args.base, day, ids4, 4, t), args.timeout)
        check("4-way: workspace loaded", st4 is not None, err4 or ("panes=%d" % len(st4.get("panes") or [])))
        if st4 is not None:
            ensure_density(page4, "screen")
            page4.wait_for_timeout(400)
            g = page4.evaluate(JS_GEOM)
            check("4-way: 4 panes", len(g["panes"]) == 4, "visible=%d" % len(g["panes"]))
            check("4-way: grid 2 cols x 2 rows at 1440x900", g["cols"] == 2 and g["rows"] == 2,
                  "cols=%d rows=%d pane=%dx%d previewH=%d timelineTop=%d" % (g["cols"], g["rows"], g["paneW"], g["paneH"], g["previewH"], g["timelineTop"]))
            check("4-way: overflow 0 at 1440x900", g["overflow"] == 0 and g["bodyOverflow"] == 0,
                  "overflow=%d bodyOverflow=%d" % (g["overflow"], g["bodyOverflow"]))
            check("4-way: every pane has title and known state word",
                  all(p["title"] for p in g["panes"]) and all(p["text"] in STATE_WORDS for p in g["panes"]),
                  "titles=%s states=%s" % ([p["title"] for p in g["panes"]], [p["text"] for p in g["panes"]]))
            rec_states = [p["state"] for p in g["panes"]]
            ready_ok = all(p["state"] in ("ready", "playing", "paused")
                           for p in g["panes"] if p["lens"] not in undecodable)
            # Round 68: without an HEVC decoder the pane is transcoded (ready) or
            # says 编码不支持 when the user pinned 原画. An error state for it is a
            # real failure now, not the expected outcome.
            undec_ok = all(p["state"] in ("ready", "playing", "paused", "unsupported")
                           for p in g["panes"] if p["lens"] in undecodable)
            check("4-way: recorded panes ready (HEVC panes transcoded or marked unsupported)",
                  len(g["panes"]) == 4 and ready_ok and undec_ok,
                  "states=%s codecs=%s hevc_supported=%s" % (rec_states, codecs, hevc_supported))
            h4 = wait_hash(page4, lambda q: q.get("day") == day and q.get("lenses") == ",".join(ids4) and q.get("lens") == ids4[0] and q.get("mode") == "multi", 8)
            check("4-way: hash carries day/mode/lenses/lens/t/layout",
                  h4.get("day") == day and h4.get("mode") == "multi" and h4.get("lenses") == ",".join(ids4)
                  and h4.get("lens") == ids4[0] and h4.get("t") == str(t) and h4.get("layout") == "4", str(h4))
            shots.append(take_shot(page4, args.shots_dir, "4-1440-dark", (1440, 900), "dark", "4-way screen"))
            ok_light = ensure_theme(page4, "light")
            check("4-way: light theme via #themeBtn", ok_light and page4.evaluate("() => document.documentElement.getAttribute('data-theme')") == "light", "")
            ctr = page4.evaluate(JS_CONTRAST)
            check("4-way: light theme pane title contrast >= 3", ctr.get("ok") and ctr.get("ratio", 0) >= 3, str(ctr))
            shots.append(take_shot(page4, args.shots_dir, "4-1440-light", (1440, 900), "light", "4-way screen light"))
            ensure_theme(page4, "dark")
            set_viewport(page4, 1024, 768)
            g = page4.evaluate(JS_GEOM)
            check("4-way: overflow 0 at 1024x768", g["overflow"] == 0 and g["bodyOverflow"] == 0,
                  "overflow=%d cols=%d rows=%d" % (g["overflow"], g["cols"], g["rows"]))
            shots.append(take_shot(page4, args.shots_dir, "4-1024-dark", (1024, 768), "dark", "4-way screen"))
            set_viewport(page4, 390, 844)
            g = page4.evaluate(JS_GEOM)
            check("4-way: overflow 0 at 390x844", g["overflow"] == 0 and g["bodyOverflow"] == 0,
                  "overflow=%d bodyOverflow=%d" % (g["overflow"], g["bodyOverflow"]))
            check("4-way: grid 2 cols x 2 rows at 390x844", g["cols"] == 2 and g["rows"] == 2,
                  "cols=%d rows=%d pane=%dx%d" % (g["cols"], g["rows"], g["paneW"], g["paneH"]))
            shots.append(take_shot(page4, args.shots_dir, "4-390-dark", (390, 844), "dark", "4-way screen"))
            set_viewport(page4, 320, 568)
            g = page4.evaluate(JS_GEOM)
            check("4-way: overflow 0 at 320x568", g["overflow"] == 0 and g["bodyOverflow"] == 0,
                  "overflow=%d bodyOverflow=%d" % (g["overflow"], g["bodyOverflow"]))
            check("4-way: grid 2 cols x 2 rows at 320x568", g["cols"] == 2 and g["rows"] == 2,
                  "cols=%d rows=%d pane=%dx%d" % (g["cols"], g["rows"], g["paneW"], g["paneH"]))
            shots.append(take_shot(page4, args.shots_dir, "4-320-dark", (320, 568), "dark", "4-way screen"))
        page4.close()

        errs6 = []
        page6 = ctx.new_page()
        page6.on("pageerror", lambda e: errs6.append(str(e)))
        st6, err6 = open_playback(page6, build_url(args.base, day, lens_ids, 6, t), args.timeout)
        check("6-way: workspace loaded", st6 is not None, err6 or ("panes=%d" % len(st6.get("panes") or [])))
        if st6 is not None:
            ensure_density(page6, "screen")
            page6.wait_for_timeout(400)
            g = page6.evaluate(JS_GEOM)
            check("6-way: 6 panes", len(g["panes"]) == 6, "visible=%d" % len(g["panes"]))
            check("6-way: grid 3 cols x 2 rows at 1440x900", g["cols"] == 3 and g["rows"] == 2,
                  "cols=%d rows=%d pane=%dx%d previewH=%d gridH=%d timelineTop=%d" % (g["cols"], g["rows"], g["paneW"], g["paneH"], g["previewH"], g["gridH"], g["timelineTop"]))
            check("6-way: overflow 0 at 1440x900", g["overflow"] == 0 and g["bodyOverflow"] == 0,
                  "overflow=%d bodyOverflow=%d" % (g["overflow"], g["bodyOverflow"]))
            check("6-way: every pane has title and known state word",
                  all(p["title"] for p in g["panes"]) and all(p["text"] in STATE_WORDS for p in g["panes"]),
                  "titles=%s states=%s" % ([p["title"] for p in g["panes"]], [p["text"] for p in g["panes"]]))
            vo_panes = [p for p in g["panes"] if p["lens"] in vo_ids]
            check("6-way: 2 view-only panes show no_recording honestly",
                  len(vo_panes) == 2 and all(p["state"] == "no_recording" and p["text"] == VIEW_ONLY_TEXT for p in vo_panes),
                  "vo=%s" % [(p["lens"], p["state"], p["text"]) for p in vo_panes])
            rec_panes = [p for p in g["panes"] if p["lens"] in rec_ids]
            rec_ready = [p for p in rec_panes if p["state"] in ("ready", "playing", "paused")]
            failed = [p for p in rec_panes if p["state"] == "error"]
            undec_bad = [p for p in rec_panes if p["lens"] in undecodable and p["state"] not in ("ready", "playing", "paused", "unsupported")]
            check("6-way: recorded panes ready (>=2 real streams), none failed",
                  len(rec_panes) == 4 and len(rec_ready) >= 2 and not failed and not undec_bad
                  and all(p["state"] not in ("loading", "idle") for p in rec_panes),
                  "states=%s undecodable=%s" % ([(p["lens"], p["state"], p["text"]) for p in rec_panes], undecodable))
            check("6-way: no pane left loading after settle",
                  all(p["state"] not in ("loading", "idle") for p in g["panes"]),
                  "states=%s" % [p["state"] for p in g["panes"]])
            h6 = wait_hash(page6, lambda q: q.get("day") == day and q.get("lenses") == ",".join(lens_ids)
                           and q.get("lens") == lens_ids[0] and q.get("mode") == "multi"
                           and q.get("layout") == "6" and q.get("t") == str(t), 8)
            check("6-way: hash carries day/mode/lenses/lens/t/layout",
                  h6.get("day") == day and h6.get("mode") == "multi" and h6.get("lenses") == ",".join(lens_ids)
                  and h6.get("lens") == lens_ids[0] and h6.get("t") == str(t) and h6.get("layout") == "6", str(h6))
            base_hash = dict(h6)
            shots.append(take_shot(page6, args.shots_dir, "6-1440-dark", (1440, 900), "dark", "6-way screen"))
            ok_light = ensure_theme(page6, "light")
            check("6-way: light theme via #themeBtn", ok_light and page6.evaluate("() => document.documentElement.getAttribute('data-theme')") == "light", "")
            ctr = page6.evaluate(JS_CONTRAST)
            check("6-way: light theme pane title contrast >= 3", ctr.get("ok") and ctr.get("ratio", 0) >= 3, str(ctr))
            shots.append(take_shot(page6, args.shots_dir, "6-1440-light", (1440, 900), "light", "6-way screen light"))
            ensure_theme(page6, "dark")
            set_viewport(page6, 1024, 768)
            g = page6.evaluate(JS_GEOM)
            check("6-way: overflow 0 at 1024x768", g["overflow"] == 0 and g["bodyOverflow"] == 0,
                  "overflow=%d bodyOverflow=%d" % (g["overflow"], g["bodyOverflow"]))
            check("6-way: grid 3 cols x 2 rows at 1024x768", g["cols"] == 3 and g["rows"] == 2,
                  "cols=%d rows=%d pane=%dx%d" % (g["cols"], g["rows"], g["paneW"], g["paneH"]))
            shots.append(take_shot(page6, args.shots_dir, "6-1024-dark", (1024, 768), "dark", "6-way screen"))
            set_viewport(page6, 390, 844)
            g = page6.evaluate(JS_GEOM)
            check("6-way: overflow 0 at 390x844", g["overflow"] == 0 and g["bodyOverflow"] == 0,
                  "overflow=%d bodyOverflow=%d" % (g["overflow"], g["bodyOverflow"]))
            check("6-way: grid 2 cols x 3 rows at 390x844", g["cols"] == 2 and g["rows"] == 3,
                  "cols=%d rows=%d pane=%dx%d" % (g["cols"], g["rows"], g["paneW"], g["paneH"]))
            shots.append(take_shot(page6, args.shots_dir, "6-390-dark", (390, 844), "dark", "6-way screen"))
            set_viewport(page6, 320, 568)
            g = page6.evaluate(JS_GEOM)
            check("6-way: overflow 0 at 320x568", g["overflow"] == 0 and g["bodyOverflow"] == 0,
                  "overflow=%d bodyOverflow=%d" % (g["overflow"], g["bodyOverflow"]))
            check("6-way: grid 2 cols x 3 rows at 320x568", g["cols"] == 2 and g["rows"] == 3,
                  "cols=%d rows=%d pane=%dx%d" % (g["cols"], g["rows"], g["paneW"], g["paneH"]))
            shots.append(take_shot(page6, args.shots_dir, "6-320-dark", (320, 568), "dark", "6-way screen"))
            set_viewport(page6, 1440, 900)
            ensure_density(page6, "screen")
            page6.wait_for_timeout(500)

            ok = click_density(page6, "focus")
            c = page6.evaluate(JS_COUNTS)
            check("density focus: 1 main pane + 5 strip buttons", ok and c["focusBoxVis"] == 1 and c["strip"] == 5 and c["allVis"] == 0, str(c))
            h = wait_hash(page6, lambda q: same_core(q, base_hash), 4)
            check("density focus: hash day/t/lens/lenses preserved", same_core(h, base_hash), "hash=%s" % str(h))
            shots.append(take_shot(page6, args.shots_dir, "6-focus-1440-dark", (1440, 900), "dark", "6-way focus density"))
            ok = click_density(page6, "timeline")
            c = page6.evaluate(JS_COUNTS)
            st = get_state(page6) or {}
            check("density timeline: 6 grid panes, timeline density", ok and st.get("density") == "timeline" and c["allVis"] == 6 and c["focusBoxVis"] == 0, str(c))
            h = wait_hash(page6, lambda q: same_core(q, base_hash), 4)
            check("density timeline: hash day/t/lens/lenses preserved", same_core(h, base_hash), "hash=%s" % str(h))
            shots.append(take_shot(page6, args.shots_dir, "6-timeline-1440-dark", (1440, 900), "dark", "6-way timeline density"))
            ok = click_density(page6, "screen")
            c = page6.evaluate(JS_COUNTS)
            check("density screen: 6 grid panes restored", ok and c["allVis"] == 6 and c["focusBoxVis"] == 0, str(c))
            h = wait_hash(page6, lambda q: same_core(q, base_hash), 4)
            check("density screen: hash day/t/lens/lenses preserved", same_core(h, base_hash), "hash=%s" % str(h))

            target = lens_ids[2]
            page6.locator('#wsAll .sync-pane[data-lens="%s"] .sw-zoom' % target).first.click()
            ok = wait_until(page6, lambda: ((get_state(page6) or {}).get("density") == "focus"
                                            and (get_state(page6) or {}).get("focused") == target), 6, 0.2)
            main_lens = page6.evaluate("() => { const p = document.querySelector('#wsFocusBox .sync-pane'); return p ? p.dataset.lens : ''; }")
            c = page6.evaluate(JS_COUNTS)
            check("focus via pane .sw-zoom: target becomes main pane", ok and main_lens == target and c["focusBoxVis"] == 1 and c["strip"] == 5, "main=%s counts=%s" % (main_lens, c))
            h = wait_hash(page6, lambda q: q.get("lens") == target and q.get("day") == day
                          and q.get("lenses") == ",".join(lens_ids) and q.get("t") == str(t), 6)
            check("focus via pane: hash keeps day/t/lenses and lens becomes the focused pane",
                  h.get("day") == base_hash.get("day") and h.get("t") == base_hash.get("t")
                  and h.get("lenses") == base_hash.get("lenses") and h.get("lens") == target,
                  "hash=%s base=%s" % (str(h), str(base_hash)))
            other = lens_ids[1]
            page6.locator('#wsStrip .sw-strip-btn[data-lens="%s"]' % other).first.click()
            ok = wait_until(page6, lambda: (get_state(page6) or {}).get("focused") == other, 6, 0.2)
            main_lens = page6.evaluate("() => { const p = document.querySelector('#wsFocusBox .sync-pane'); return p ? p.dataset.lens : ''; }")
            check("focus via strip button: switches main pane", ok and main_lens == other, "main=%s" % main_lens)
            page6.locator('#wsFocus').click()
            ok = wait_until(page6, lambda: (get_state(page6) or {}).get("density") == "screen", 6, 0.2)
            c = page6.evaluate(JS_COUNTS)
            check("#wsFocus toggle: back to 6-pane screen", ok and c["allVis"] == 6 and c["focusBoxVis"] == 0, str(c))

            h_before = wait_hash(page6, lambda q: q.get("mode") == "multi" and q.get("lens") == other
                                 and q.get("day") == day and q.get("lenses") == ",".join(lens_ids)
                                 and q.get("t") == str(t) and q.get("layout") == "6", 6)
            page6.locator('#wsMode button[data-mode="single"]').first.click()
            ok = wait_until(page6, lambda: (get_state(page6) or {}).get("mode") == "single", 8, 0.2)
            st = get_state(page6) or {}
            c = page6.evaluate(JS_COUNTS)
            h_single = wait_hash(page6, lambda q: q.get("mode") == "single", 6)
            check("mode single: 1 visible pane, others parked", ok and c["focusBoxVis"] == 1 and c["allVis"] == 0 and len(st.get("panes") or []) == 1, "counts=%s panes=%d" % (str(c), len(st.get("panes") or [])))
            check("mode single: hash preserves day/t/lens/lenses", same_core(h_single, h_before) and h_single.get("lens") == h_before.get("lens"), "before=%s after=%s" % (str(h_before), str(h_single)))
            shots.append(take_shot(page6, args.shots_dir, "6-single-1440-dark", (1440, 900), "dark", "6-way single mode"))
            page6.locator('#wsMode button[data-mode="multi"]').first.click()
            ok = wait_until(page6, lambda: (get_state(page6) or {}).get("mode") == "multi", 8, 0.2)
            c = page6.evaluate(JS_COUNTS)
            h_multi = wait_hash(page6, lambda q: q.get("mode") == "multi", 6)
            check("mode multi: 6 visible panes restored", ok and c["allVis"] == 6, str(c))
            check("mode multi: hash preserves day/t/lens/lenses", same_core(h_multi, h_before), "before=%s after=%s" % (str(h_before), str(h_multi)))

            page6.select_option("#wsLayout", "4")
            ok = wait_until(page6, lambda: (get_state(page6) or {}).get("layout") == 4, 6, 0.2)
            page6.wait_for_timeout(350)
            g = page6.evaluate(JS_GEOM)
            cls = page6.evaluate("() => document.querySelector('#wsAll').className")
            h4b = wait_hash(page6, lambda q: q.get("layout") == "4", 4)
            check("layout 4: #wsAll sw-n4, 6 panes become 2 cols x 3 rows", ok and "sw-n4" in cls and g["cols"] == 2 and g["rows"] == 3, "class=%s cols=%d rows=%d" % (cls, g["cols"], g["rows"]))
            check("layout 4: hash layout=4", h4b.get("layout") == "4", str(h4b))
            page6.select_option("#wsLayout", "6")
            ok = wait_until(page6, lambda: (get_state(page6) or {}).get("layout") == 6, 6, 0.2)
            page6.wait_for_timeout(350)
            g = page6.evaluate(JS_GEOM)
            cls = page6.evaluate("() => document.querySelector('#wsAll').className")
            h6b = wait_hash(page6, lambda q: q.get("layout") == "6", 4)
            check("layout 6: #wsAll sw-n6, 6 panes become 3 cols x 2 rows", ok and "sw-n6" in cls and g["cols"] == 3 and g["rows"] == 2, "class=%s cols=%d rows=%d" % (cls, g["cols"], g["rows"]))
            check("layout 6: hash layout=6", h6b.get("layout") == "6", str(h6b))
            check("layout: hash day/t/lens/lenses still preserved", same_core(h6b, h_before), "before=%s after=%s" % (str(h_before), str(h6b)))
        page6.close()
        check("page errors: none in 4-way/6-way", len(errs4) == 0 and len(errs6) == 0,
              "4-way=%s 6-way=%s" % (errs4[:3], errs6[:3]))
        page_errors.extend(errs4 + errs6)
        browser.close()

    names = [s["name"] for s in shots]
    missing_required = [n for n in REQUIRED_SHOTS if n not in names]
    missing_files = [s["path"] for s in shots if not os.path.isfile(s["path"]) or os.path.getsize(s["path"]) == 0]
    check("screenshots: required set present and files non-empty", not missing_required and not missing_files,
          "count=%d missing_required=%s missing_files=%s" % (len(shots), missing_required, missing_files))
    at = datetime.datetime.now().astimezone().isoformat(timespec="seconds")
    index_path = os.path.join(args.shots_dir, "index.json")
    with open(index_path, "w", encoding="utf-8") as f:
        json.dump({"at": at, "base": args.base, "items": shots}, f, ensure_ascii=False, indent=2)
    result = write_result({
        "day": day, "t": t, "t_source": t_source,
        "lenses": [{"camera": x["camera"], "id": x["lens"]["id"], "name": x["lens"].get("name"),
                    "record": x["lens"].get("record")} for x in selected],
        "recorded_segments": rec_counts, "view_only_segments": vo_segments,
        "codecs": codecs, "hevc_supported": hevc_supported, "undecodable_hevc": undecodable,
        "shots_index": index_path.replace(os.sep, "/"),
    })
    return 0 if result["ok"] else 1

if __name__ == "__main__":
    sys.exit(main())
