# -*- coding: utf-8 -*-
"""Round 68 (KJ-R67-007): event detail 404 -> one bounded retry and a readable state.

Runs against the LAB instance (or any Kanjia with an event) using Playwright route
interception to answer the detail read with 404. This is a simulated server answer:
the production check is separate and only records what really happened there.

Usage: py -3 -X utf8 scripts/testing/event_detail_retry_accept.py --base http://127.0.0.1:18780 --state runs/lab/state.json --out retry.json
"""
import argparse
import json
import os
import re
import sys
import time
import urllib.request

from playwright.sync_api import sync_playwright


def api(base, token, path, timeout=30):
    req = urllib.request.Request(base + path, headers={'Authorization': 'Bearer ' + token})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.loads(r.read().decode())


def login(base, user, password):
    data = json.dumps({'username': user, 'password': password}).encode()
    req = urllib.request.Request(base + '/api/auth/login', data=data, headers={'Content-Type': 'application/json'})
    with urllib.request.urlopen(req, timeout=30) as r:
        return json.loads(r.read().decode())['token']


DETAIL_RE = re.compile(r'/api/events/\d+$')
# The event list polls detail rows of other events (events.js pollTick); only
# requests for the event under test belong to this counter.
TARGET_RE = None
# The list also polls the event under test while its snapshot or clip is still
# pending (THUMB_POLL_MS = 2500 in events.js). That is a second, unrelated
# reader of the same URL, so the list answers are made terminal for this run:
# no pending rows, no list poll, only the detail reads counted below.
LIST_RE = re.compile(r'/api/events\?')


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--base', default=os.environ.get('KJ_BASE', 'http://127.0.0.1:18780'))
    ap.add_argument('--token', default=os.environ.get('KJ_TOKEN', ''))
    ap.add_argument('--user', default=os.environ.get('KJ_USER', 'admin'))
    ap.add_argument('--password', default=os.environ.get('KANJIA_ADMIN_PASS', ''))
    ap.add_argument('--state', default='')
    ap.add_argument('--chrome', default=os.environ.get('KJ_CHROME', ''))
    ap.add_argument('--timeout', type=int, default=60)
    ap.add_argument('--out', default='')
    ap.add_argument('--shots-dir', default='')
    args = ap.parse_args()
    if not args.password and args.state:
        with open(args.state, encoding='utf-8') as f:
            args.password = json.load(f).get('password') or ''
    base = args.base.rstrip('/')
    token = args.token or (login(base, args.user, args.password) if args.password else '')
    if not token:
        print('event_detail_retry_accept: no token', file=sys.stderr)
        return 2

    evs = api(base, token, '/api/events?limit=30').get('events') or []
    if not evs:
        print('event_detail_retry_accept: no events to open', file=sys.stderr)
        return 2
    ev = max(evs, key=lambda e: int(e.get('id') or 0))
    ev_id = int(ev['id'])
    global TARGET_RE
    TARGET_RE = re.compile(r'/api/events/%d$' % ev_id)

    results = []

    def check(name, ok, detail=''):
        results.append({'name': name, 'ok': bool(ok), 'detail': detail})
        print(('PASS ' if ok else 'FAIL ') + name + ((' - ' + str(detail)) if detail else ''))

    shots = []

    def snap(page, name):
        if not args.shots_dir:
            return
        os.makedirs(args.shots_dir, exist_ok=True)
        p = os.path.join(args.shots_dir, name + '.png')
        page.screenshot(path=p, full_page=False)
        shots.append(name + '.png')

    with sync_playwright() as pw:
        launch = {'executable_path': args.chrome} if args.chrome else {}
        browser = pw.chromium.launch(**launch)
        ctx = browser.new_context(viewport={'width': 1440, 'height': 900})
        ctx.add_init_script('localStorage.setItem(\'kanjia_token\', %s)' % json.dumps(token))

        def run(mode, answer_404, label):
            page = ctx.new_page()
            errs = []
            page.on('pageerror', lambda e: errs.append(str(e)[:200]))
            seen = []
            state = {'n': 0}

            def handler(route):
                state['n'] += 1
                n = state['n']
                seen.append(n)
                if answer_404(n):
                    route.fulfill(status=404, content_type='application/json',
                                  headers={'X-Request-Id': 'r68sim%02d' % n},
                                  body=json.dumps({'error': 'event not found', 'code': 'not_found'}))
                else:
                    route.continue_()

            page.route(TARGET_RE, handler)

            def quiet_list(route):
                try:
                    resp = route.fetch()
                    data = json.loads(resp.text())
                    for e in data.get('events') or []:
                        if e.get('thumb_state') == 'pending':
                            e['thumb_state'] = 'unavailable'
                        if e.get('clip_state') == 'pending':
                            e['clip_state'] = 'none'
                    route.fulfill(status=resp.status, content_type='application/json',
                                  body=json.dumps(data, ensure_ascii=False))
                except Exception:
                    route.continue_()

            page.route(LIST_RE, quiet_list)
            page.goto(base + '/#/events?id=%d' % ev_id, wait_until='domcontentloaded')
            return page, errs, state, label

        # A) one 404, then the real answer: the retry recovers the detail.
        page, errs, state, _ = run('recover', lambda n: n == 1, 'recover')
        recovered = False
        try:
            page.wait_for_selector('#modalHost .modal-card .modal-foot [data-act="handled"]', timeout=args.timeout * 1000)
            recovered = True
        except Exception:
            pass
        diag = page.evaluate('() => window.__evDetailDiag || null')
        check('detail recovers after one 404 (auto retry)',
              recovered and state['n'] == 2 and (diag or {}).get('retryCount') == 1 and (diag or {}).get('finalStatus') == 200,
              {'requests': state['n'], 'diag': diag, 'errs': errs[:2]})
        check('a recovered detail keeps the request id of the failed read',
              bool(diag) and diag.get('requestId') == 'r68sim01', diag)
        snap(page, 'detail-retry-recovered')
        page.close()

        # B) 404 twice: the modal says so, offers 重试, and does not spin.
        page, errs, state, _ = run('persist', lambda n: True, 'persist')
        page.wait_for_function('() => document.body.innerText.includes("事件暂时不可用，请稍后重试")', timeout=args.timeout * 1000)
        body = page.evaluate('() => (document.querySelector("#modalHost .modal-card") || {}).innerText || ""')
        diag = page.evaluate('() => window.__evDetailDiag || null')
        check('two 404s show 事件暂时不可用，请稍后重试',
              '事件暂时不可用，请稍后重试' in body and (diag or {}).get('finalStatus') == 404, {'diag': diag, 'body': body[:200]})
        check('the failure stops after exactly one automatic retry',
              state['n'] == 2 and (diag or {}).get('retryCount') == 1, {'requests': state['n'], 'diag': diag})
        btn = page.locator('#modalHost [data-act="ev-reload"]')
        check('the failure offers a 重试 button', btn.count() == 1, btn.count())
        snap(page, 'detail-unavailable')
        if btn.count() == 1:
            before = state['n']
            btn.first.click()
            page.wait_for_timeout(2000)
            check('重试 sends the read again (2 more requests: one auto retry + one manual)',
                  state['n'] == 4 and state['n'] == before + 2,
                  {'requests': state['n'], 'before_click': before, 'after_click': state['n'] - before})
        check('no uncaught page errors in the 404 flow', not errs, errs[:2])
        page.close()

        # C) normal read: one request, no retry, no error wording.
        page = ctx.new_page()
        errs = []
        page.on('pageerror', lambda e: errs.append(str(e)[:200]))
        seen = []
        page.on('response', lambda r: seen.append(r.status) if TARGET_RE.search(r.url) else None)
        page.goto(base + '/#/events?id=%d' % ev_id, wait_until='domcontentloaded')
        page.wait_for_selector('#modalHost .modal-card .modal-foot [data-act="handled"]', timeout=args.timeout * 1000)
        diag = page.evaluate('() => window.__evDetailDiag || null')
        check('a normal detail read is one request with zero retries',
              seen == [200] and (diag or {}).get('retryCount') == 0 and (diag or {}).get('finalStatus') == 200,
              {'statuses': seen, 'diag': diag})
        snap(page, 'detail-normal')
        check('no uncaught page errors in the normal flow', not errs, errs[:2])
        page.close()
        browser.close()

    ok = all(r['ok'] for r in results) and len(results) > 0
    doc = {'ok': ok, 'results': results, 'event_id': ev_id, 'shots': shots,
           'note': '404 answers are simulated with Playwright route interception; production check is separate',
           'at': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())}
    if args.out:
        with open(args.out, 'w', encoding='utf-8') as f:
            json.dump(doc, f, ensure_ascii=False, indent=2)
    print('event_detail_retry_accept: %s (%d checks, %d failed)' % (
        'OK' if ok else 'FAILED', len(results), sum(1 for r in results if not r['ok'])))
    return 0 if ok else 1


if __name__ == '__main__':
    sys.exit(main())