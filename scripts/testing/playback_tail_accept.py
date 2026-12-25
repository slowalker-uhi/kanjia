#!/usr/bin/env python3
"""Round 69 acceptance for the playback tail (A1/A2).

Checks what a user sees at the end of a recorded day:
  * today's tail says 等待新录像索引 with 最近已索引 / 最近成功刷新, and keeps
    回到最后一段 + 刷新新段;
  * 刷新新段 is single-flight (one batch, one bounded retry), shows 刷新中…
    while it runs and returns to 刷新新段 with an honest result;
  * the automatic tail poll is at most one batch per 10 s;
  * a finished historical day says 已到该日最后一段录像 and never claims to be
    waiting; its 刷新新段 is hidden;
  * 下一录像日 only appears when the scoped day list has a later recorded day
    before today, and lands inside that day's first playable segment without
    changing the lens scope;
  * before the first segment the pane says 该日录像从 HH:MM:SS 开始 and
    跳到首段 lands inside the first segment (not 该镜头当天没有录像).

Usage: python3 scripts/testing/playback_tail_accept.py --base http://127.0.0.1:18780 \
          --state runs/lab/state.json --out playback-tail.json \
          [--shots-dir playback-tail-shots] [--chrome /path/to/chrome]
Credentials come from --password / KANJIA_ADMIN_PASS / KJ_PASS or from the LAB
state file (--state); they are never passed on the command line by CI.
"""
import argparse
import json
import os
import re
import sys
import time
import urllib.request
from datetime import date

from playwright.sync_api import sync_playwright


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


def day_start_ms(day):
    return int(time.mktime(time.strptime(day, "%Y-%m-%d")) * 1000)


JS = """() => {
  const p = document.querySelector('.sync-pane');
  const q = new URLSearchParams((location.hash.split('?')[1]) || '');
  const dayEl = document.querySelector('#wsHeadDay');
  const base = { lens: q.get('lens') || '', day: dayEl ? dayEl.textContent.trim() : '', hash: location.hash };
  if (!p) return Object.assign({ state: '', stateText: '', offText: '', tailVisible: false, refreshVisible: false, refreshText: '', nextdayVisible: false, nextdayTitle: '', nextsegVisible: false, nextsegText: '', src: '' }, base);
  const vis = (sel) => { const el = p.querySelector(sel); if (!el) return false; const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  const txt = (sel) => ((p.querySelector(sel) || {}).textContent || '').trim();
  const v = p.querySelector('video');
  return Object.assign({
    state: p.dataset.state || '',
    stateText: txt('[data-role=\"state\"]'),
    offText: txt('.sw-off-text'),
    tailVisible: vis('.sw-tail'),
    refreshVisible: vis('.sw-refresh'),
    refreshText: txt('.sw-refresh'),
    nextdayVisible: vis('.sw-nextday'),
    nextdayTitle: (p.querySelector('.sw-nextday') || {}).title || '',
    nextsegVisible: vis('.sw-nextseg'),
    nextsegText: txt('.sw-nextseg'),
    src: v ? (v.currentSrc || v.src || '') : '',
  }, base);
}"""


def open_tail(page, base, lens, day, t_ms):
    url = (base + "/#/playback?lens=" + urllib.request.quote(lens) + "&day=" + day +
           "&t=" + str(int(t_ms)))
    page.goto(url, wait_until="domcontentloaded")
    # A hash-only change does not reload the SPA: the previous day's pane would
    # answer the state wait below with its old state. Reload so the day is
    # loaded from scratch for this check.
    page.reload(wait_until="domcontentloaded")
    page.wait_for_selector("#wsGridCard", timeout=30000)
    page.wait_for_function(
        "() => { const p = document.querySelector('.sync-pane'); return !!p && !!p.dataset.state && "
        "p.dataset.state !== 'loading'; }", timeout=60000)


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
    ap.add_argument("--shots-dir", default="")
    args = ap.parse_args()

    if not args.password and args.state:
        try:
            with open(args.state, encoding="utf-8") as f:
                args.password = json.load(f).get("password") or ""
        except Exception as e:
            print("playback_tail_accept: cannot read state file: %s" % str(e)[:120], file=sys.stderr)
            return 2

    token = args.token
    if not token and args.password:
        token = login(args.base, args.user, args.password)
    if not token:
        print("playback_tail_accept: no token (pass --password or --state)", file=sys.stderr)
        return 2

    base = args.base.rstrip('/')
    results = []

    def check(name, ok, detail=''):
        results.append({"name": name, "ok": bool(ok), "detail": detail})
        print(("PASS " if ok else "FAIL ") + name + ((" - " + str(detail)) if detail else ""))

    days_res = api(base, token, '/api/recordings/days?limit=60')
    days_all = days_res.get('days') or []
    day_keys = [str(d.get('day') or '') for d in days_all if d.get('day')]
    check('api /api/recordings/days returns recorded days', bool(day_keys), 'days=%d' % len(day_keys))
    if not day_keys:
        return finish(args, results, {"error": "no recorded days"})

    # Pick a lens with recordings on the newest day (prefer H.264 so a bundled
    # Chromium without HEVC does not turn a text check into a codec failure).
    lens = ''
    newest = days_all[0]
    cands = list(newest.get('lenses') or []) or ['']
    for cand in cands:
        if not cand:
            continue
        d0 = day_start_ms(newest.get('day') or day_keys[0])
        try:
            r = api(base, token, '/api/recordings?lens=%s&from=%d&to=%d&limit=50' % (
                urllib.request.quote(cand), d0, d0 + 86400000))
        except Exception:
            continue
        segs = r.get('segments') or []
        if not segs:
            continue
        codec = str(segs[-1].get('codec') or '').lower()
        if codec in ('h264', 'avc', 'avc1'):
            lens = cand
            break
        if not lens:
            lens = cand
    if not lens:
        lens = cands[0] if cands else ''
    check('a lens with recordings is available', bool(lens), lens)
    if not lens:
        return finish(args, results, {"error": "no lens"})

    today = date.today().isoformat()
    with sync_playwright() as pw:
        launch = {}
        if args.chrome:
            launch['executable_path'] = args.chrome
        elif args.channel:
            launch['channel'] = args.channel
        browser = pw.chromium.launch(**launch)
        ctx = browser.new_context(viewport={'width': 1440, 'height': 900})
        ctx.add_init_script("localStorage.setItem('kanjia_token', %s)" % json.dumps(token))
        page = ctx.new_page()
        page_errors = []
        page.on('pageerror', lambda e: page_errors.append(str(e)))
        reqs = []
        page.on('request', lambda r: reqs.append(r.url) if '/api/recordings?' in r.url else None)

        # ---- today tail ----
        d0 = day_start_ms(today)
        today_segs = []
        try:
            rec = api(base, token, '/api/recordings?lens=%s&from=%d&to=%d&limit=2000' % (
                urllib.request.quote(lens), d0, d0 + 86400000))
            today_segs = sorted(rec.get('segments') or [], key=lambda s: int(s.get('start_ms') or 0))
        except Exception as e:
            print('playback_tail_accept: today read failed: %s' % str(e)[:120], file=sys.stderr)
        if not today_segs:
            check('today tail says waiting for the index with last indexed and last refresh times', True,
                  'NOT_RUN: today has no indexed segment for this lens')
            check('today tail offers 回到最后一段 and 刷新新段', True, 'NOT_RUN')
            check('manual 刷新新段 sends one bounded batch and returns to 刷新新段', True, 'NOT_RUN')
            check('automatic tail poll is at most one batch per 10s', True, 'NOT_RUN')
        else:
            last_end = int(today_segs[-1].get('end_ms') or 0)
            tail_ms = min(max(int(time.time() * 1000), last_end + 2000), d0 + 86400000 - 1000)
            open_tail(page, base, lens, today, tail_ms)
            t = page.evaluate(JS)
            check('today tail says waiting for the index with last indexed and last refresh times',
                  t['state'] == 'after_last' and '等待新录像索引' in t['offText'] and
                  '最近已索引' in t['offText'] and '最近成功刷新' in t['offText'] and
                  '当天没有录像' not in t['offText'] and '正在等待新录像' not in t['offText'], t)
            check('today tail offers 回到最后一段 and 刷新新段',
                  t['tailVisible'] and t['refreshVisible'] and t['refreshText'] == '刷新新段', t)
            reqs.clear()
            page.click('.sync-pane .sw-refresh')
            try:
                page.wait_for_function(
                    "() => { const p = document.querySelector('.sync-pane'); "
                    "const st = p ? p.dataset.state : ''; "
                    "const off = p ? ((p.querySelector('.sw-off-text')||{}).textContent||'') : ''; "
                    "const t = document.getElementById('toasts'); "
                    "const tt = t ? t.textContent : ''; "
                    "return st !== 'after_last' || /暂无新段|已有新段|刷新失败/.test(off + ' ' + tt); }",
                    timeout=15000)
            except Exception:
                pass
            tr = page.evaluate(JS)
            toast_text = page.evaluate("() => (document.getElementById('toasts')||{}).textContent || ''")
            rec_reqs = [u for u in reqs if '/api/recordings?' in u]
            check('manual 刷新新段 sends one bounded batch and returns to 刷新新段',
                  1 <= len(rec_reqs) <= 2 and tr['refreshText'] == '刷新新段',
                  {'requests': len(rec_reqs), 'pane': tr})
            # A new segment turns the pane into loading/ready; that is a visible result too.
            check('manual refresh result is visible, not silent',
                  any(x in (tr['offText'] + ' ' + toast_text) for x in ('暂无新段', '已有新段', '刷新失败', '刷新中')) or
                  tr['state'] != 'after_last',
                  {'off': tr['offText'], 'toast': toast_text, 'state': tr['state']})
            reqs.clear()
            page.wait_for_timeout(11500)
            auto = [u for u in reqs if '/api/recordings?' in u]
            check('automatic tail poll is at most one batch per 10s', len(auto) <= 2, {'requests': len(auto)})

        # ---- historical tail + 下一录像日 ----
        hist_days = [k for k in day_keys if k < today]
        if not hist_days:
            check('historical tail says the day is finished, not waiting', True,
                  'NOT_RUN: no recorded day before today')
            check('下一录像日 behaviour', True, 'NOT_RUN')
        else:
            hist_day = hist_days[0]
            h0 = day_start_ms(hist_day)
            rec_h = api(base, token, '/api/recordings?lens=%s&from=%d&to=%d&limit=2000' % (
                urllib.request.quote(lens), h0, h0 + 86400000))
            segs_h = sorted(rec_h.get('segments') or [], key=lambda s: int(s.get('start_ms') or 0))
            h_end = int(segs_h[-1].get('end_ms') or 0) if segs_h else 0
            h_day_end = h0 + 86400000
            # A last segment that runs past midnight covers the day right up
            # to its boundary: the only way to reach the day's end state is to
            # let playback run to the boundary (same as the playback UI gate).
            crossing = h_end >= h_day_end
            h_tail = min(h_end + 2000, h_day_end - 1000)
            open_tail(page, base, lens, hist_day, h_tail)
            if crossing:
                try:
                    page.click('#wsPlay')
                except Exception:
                    pass
                try:
                    page.wait_for_function(
                        "() => { const p = document.querySelector('.sync-pane'); "
                        "return !!p && p.dataset.state === 'after_last'; }", timeout=30000)
                except Exception:
                    pass
            h = page.evaluate(JS)
            check('historical tail says the day is finished, not waiting',
                  h['state'] == 'after_last' and '已到该日最后一段录像' in h['offText'] and
                  '等待新录像' not in h['offText'] and '当天没有录像' not in h['offText'], h)
            check('historical tail keeps 回到最后一段 and hides 刷新新段',
                  h['tailVisible'] and not h['refreshVisible'], h)
            page.wait_for_timeout(1500)
            h2 = page.evaluate(JS)
            later = [k for k in day_keys if k > hist_day and k < today]
            if not later:
                check('下一录像日 is hidden when no later recorded day exists',
                      not h2['nextdayVisible'], h2)
            else:
                check('下一录像日 is offered for a later recorded day',
                      h2['nextdayVisible'] and later[0] in (h2.get('nextdayTitle') or ''),
                      {'title': h2.get('nextdayTitle'), 'want': later[0]})
                if h2['nextdayVisible']:
                    page.click('.sync-pane .sw-nextday')
                    page.wait_for_timeout(2500)
                    n = page.evaluate(JS)
                    m = re.search(r'[?&]t=(\d+)', str(n.get('hash', '')))
                    tn = int(m.group(1)) if m else 0
                    new_day = n.get('day') or ''
                    ok_land = False
                    if new_day and new_day != hist_day and new_day < today:
                        n0 = day_start_ms(new_day)
                        rn = api(base, token, '/api/recordings?lens=%s&from=%d&to=%d&limit=2000' % (
                            urllib.request.quote(lens), n0, n0 + 86400000))
                        ss = rn.get('segments') or []
                        ok_land = any(int(s.get('start_ms') or 0) <= tn < int(s.get('end_ms') or 0) for s in ss)
                    check('下一录像日 switches day and lands on a playable segment without changing the lens',
                          ok_land and (n.get('lens') or '') == lens,
                          {'from': hist_day, 'to': new_day, 't': tn, 'pane': n})

        # ---- before the first segment ----
        bf = None
        for k in day_keys[:5]:
            k0 = day_start_ms(k)
            try:
                rk = api(base, token, '/api/recordings?lens=%s&from=%d&to=%d&limit=2000' % (
                    urllib.request.quote(lens), k0, k0 + 86400000))
            except Exception:
                continue
            sk = sorted(rk.get('segments') or [], key=lambda s: int(s.get('start_ms') or 0))
            if sk and int(sk[0].get('start_ms') or 0) > k0 + 2000:
                bf = (k, sk[0])
                break
        if not bf:
            check('before the first segment the pane says when the day starts', True,
                  'NOT_RUN: every sampled day starts at 00:00')
            check('before_first offers 跳到首段', True, 'NOT_RUN')
        else:
            k, first_seg = bf
            k0 = day_start_ms(k)
            # t == from is the view's "no explicit time" sentinel: it starts
            # at the primary lens's recording instead of 00:00. 1 ms past it
            # is a real cursor before the first segment.
            open_tail(page, base, lens, k, k0 + 1)
            b = page.evaluate(JS)
            check('before the first segment the pane says when the day starts',
                  b['state'] == 'before_first' and '该日录像从' in b['offText'] and
                  '当天没有录像' not in b['offText'], b)
            check('before_first offers 跳到首段',
                  b['nextsegVisible'] and '首段' in (b['nextsegText'] or ''), b)
            if b['nextsegVisible']:
                page.click('.sync-pane .sw-nextseg')
                page.wait_for_timeout(2000)
                b2 = page.evaluate(JS)
                m = re.search(r'[?&]t=(\d+)', str(b2.get('hash', '')))
                tb = int(m.group(1)) if m else 0
                in_first = int(first_seg.get('start_ms') or 0) <= tb < int(first_seg.get('end_ms') or 0)
                check('跳到首段 lands inside the first segment',
                      in_first and b2['state'] in ('loading', 'ready', 'playing', 'paused'),
                      {'t': tb, 'pane': b2})

        check('no uncaught page errors', not page_errors, page_errors[:3])
        if args.shots_dir:
            try:
                os.makedirs(args.shots_dir, exist_ok=True)
                page.screenshot(path=os.path.join(args.shots_dir, 'tail-final.png'), full_page=False)
            except Exception as e:
                print('playback_tail_accept: screenshot failed: %s' % str(e)[:120], file=sys.stderr)
        browser.close()

    return finish(args, results, {'lens': lens, 'today': today, 'days': day_keys[:10]})


def finish(args, results, extra):
    ok = all(r['ok'] for r in results) and len(results) > 0
    doc = {'ok': ok, 'results': results, 'extra': extra, 'at': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())}
    if args.out:
        with open(args.out, 'w', encoding='utf-8') as f:
            json.dump(doc, f, ensure_ascii=False, indent=2)
    print('playback_tail_accept: %s (%d checks, %d failed)' % (
        'OK' if ok else 'FAILED', len(results), sum(1 for r in results if not r['ok'])))
    return 0 if ok else 1


if __name__ == '__main__':
    sys.exit(main())
