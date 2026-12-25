# -*- coding: utf-8 -*-
"""Round 69 (KJ-R69-B): event detail coverage / raw-recording live state.

Runs against the LAB instance (or any Kanjia with an event). GET /api/events/<id>
is answered by Playwright route interception with PROD_SIMULATED snapshots:
  writing (coverage pending + raw writing) -> full (playable) -> unknown -> 500
Every simulated body is marked simulated and carries PROD_SIMULATED in its
error text; the production check is a separate run.

Checks:
  a) writing snapshot: '原始录像写入中，已保存 X / 目标窗口 Y', no 缺失, no jump
  b) same dialog: the next poll turns full -> coverage/buttons update in place,
     the modal stays open, the scroll position and a playing clip survive
  c) manual 刷新录像状态 failure keeps the last trustworthy result and shows
     '状态可能已过期（最后成功 HH:MM:SS）'; a retry recovers
  d) terminal coverage stops the detail polling (request count)
  e) unknown snapshot says 原始录像状态未知（未验证）, not 缺失, no jump
  f) closing the dialog stops further detail reads

Usage:
  py -3 -X utf8 scripts/testing/event_coverage_live_accept.py \
    --base http://127.0.0.1:18780 --state runs/lab/state.json \
    --out runs/lab/event_coverage_live_accept.json --shots-dir runs/lab/shots
"""
import argparse
import copy
import json
import os
import re
import sys
import time
import urllib.request

from playwright.sync_api import sync_playwright

SIM = 'PROD_SIMULATED'
PRE_MS = 5000
POST_MS = 5000


def api(base, token, path, timeout=30):
    req = urllib.request.Request(base + path, headers={'Authorization': 'Bearer ' + token})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.loads(r.read().decode())


def login(base, user, password):
    data = json.dumps({'username': user, 'password': password}).encode()
    req = urllib.request.Request(base + '/api/auth/login', data=data,
                                 headers={'Content-Type': 'application/json'})
    with urllib.request.urlopen(req, timeout=30) as r:
        return json.loads(r.read().decode())['token']


def fmt_dur(ms):
    """Mirror of util.js fmtDur: m:ss, or h:mm:ss."""
    s = max(0, int(round(float(ms) / 1000.0)))
    h, m, x = s // 3600, (s % 3600) // 60, s % 60
    return ('%d:%02d:%02d' % (h, m, x)) if h else ('%d:%02d' % (m, x))


def window_of(base):
    start = int(base.get('start_ms') or 0)
    end = int(base.get('end_ms') or (start + 10000))
    if end <= start:
        end = start + 10000
    r_from, r_to = start - PRE_MS, end + POST_MS
    return start, end, r_from, r_to, r_to - r_from


def fixture(base, phase, now_ms):
    """One PROD_SIMULATED GET /api/events/<id> answer for a coverage phase.

    Only media/coverage fields are rewritten; everything else (faces,
    detections, clip metadata) is copied from the real event so the dialog
    body stays the same in every phase and clipSig never changes.
    """
    e = copy.deepcopy(base)
    start, end, r_from, r_to, r_ms = window_of(base)
    e['thumb_error'] = ''
    e['clip_error'] = ''
    e['media_check'] = None
    e['thumb_retry_after_ms'] = 0
    e['clip_retry_after_ms'] = 0
    e['thumb_state'] = 'ready' if (base.get('thumb_state') == 'ready' and base.get('thumb_path')) else 'unavailable'
    e['clip_state'] = 'ready' if base.get('clip_state') in ('ready', 'partial') else 'none'

    cov = dict(base.get('coverage') or {})
    cov.update({
        'required_from_ms': r_from, 'required_to_ms': r_to, 'required_ms': r_ms,
        'evidence': 'index_only', 'anchor_quality': 'media_pts', 'anchor_reason': '',
        'first_seen_ms': start, 'last_confirm_ms': end,
        'policy_pre_ms': PRE_MS, 'policy_post_ms': POST_MS,
        'historical': False, 'reason': '', 'unrecoverable_ms': 0,
    })
    if phase == 'writing':
        cov.update({
            'status': 'pending', 'covered_ms': r_ms // 2,
            'available_spans': [], 'first_available_ms': 0,
            'pending_tail_ms': POST_MS, 'pending_until_ms': now_ms + 60000,
            'pre_state': 'pending', 'pre_saved_ms': 0, 'pre_saved_from_ms': 0,
            'pre_pending_ms': PRE_MS, 'pre_missing_ms': 0,
            'missing': [],
            'gaps': [{'reason': 'post_roll_missing', 'kind': 'pending', 'from': end, 'to': r_to}],
            'segments': 1,
        })
        e['raw_media_state'] = 'writing'
        e['raw_reason_code'] = 'writing'
        e['raw_status'] = 'partial'
        e['raw_coverage_ms'] = r_ms // 2
    elif phase == 'full':
        cov.update({
            'status': 'full', 'covered_ms': r_ms,
            'available_spans': [[r_from, r_to]], 'first_available_ms': r_from,
            'pending_tail_ms': 0, 'pending_until_ms': 0,
            'pre_state': 'satisfied', 'pre_saved_ms': PRE_MS, 'pre_saved_from_ms': r_from,
            'pre_pending_ms': 0, 'pre_missing_ms': 0,
            'missing': [], 'gaps': [], 'segments': 1,
        })
        e['raw_media_state'] = 'available'
        e['raw_reason_code'] = 'ok'
        e['raw_status'] = 'full'
        e['raw_coverage_ms'] = r_ms
    else:  # unknown
        cov.update({
            'status': 'unknown', 'covered_ms': 0,
            'available_spans': [], 'first_available_ms': 0,
            'pending_tail_ms': 0, 'pending_until_ms': 0,
            'pre_state': 'unknown', 'pre_saved_ms': 0, 'pre_saved_from_ms': 0,
            'pre_pending_ms': 0, 'pre_missing_ms': 0,
            'missing': [], 'gaps': [], 'segments': 0, 'evidence': 'unknown',
        })
        e['raw_media_state'] = 'unknown'
        e['raw_reason_code'] = 'unknown'
        e['raw_status'] = 'none'
        e['raw_coverage_ms'] = 0
    e['coverage'] = cov
    e['simulated'] = SIM
    return e


STATE_JS = r"""() => {
  const q = (s) => document.querySelector(s);
  const cov = q('[data-cov-wrap]');
  const foot = q('.modal-foot');
  const det = q('.ev-detail');
  const btn = q('[data-cov-refresh]');
  const note = q('[data-poll-note]');
  const body = q('.modal-body');
  const v = q('#evClipVideo');
  return {
    cov: cov ? cov.innerText : '',
    detail: det ? det.innerText : '',
    jump: foot ? foot.querySelectorAll('[data-act="jump"]').length : -1,
    jumpPre: foot ? foot.querySelectorAll('[data-act="jump-pre"]').length : -1,
    jumpBody: foot ? foot.querySelectorAll('[data-act="jump-body"]').length : -1,
    lastCheck: (q('[data-last-check]') || {}).innerText || '',
    rawVal: (q('[data-raw-val]') || {}).innerText || '',
    refreshBtn: btn ? btn.innerText.trim() : '',
    refreshDisabled: btn ? !!btn.disabled : null,
    note: note ? note.innerText : '',
    modal: !!q('.modal-card'),
    scrollTop: body ? body.scrollTop : 0,
    scrollMax: body ? (body.scrollHeight - body.clientHeight) : 0,
    hasVideo: !!v,
    videoTime: v ? (v.currentTime || 0) : 0,
  };
}"""


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--base', default=os.environ.get('KJ_BASE', 'http://127.0.0.1:18780'))
    ap.add_argument('--token', default=os.environ.get('KJ_TOKEN', ''))
    ap.add_argument('--user', default=os.environ.get('KJ_USER', 'admin'))
    ap.add_argument('--password', default=os.environ.get('KANJIA_ADMIN_PASS', ''))
    ap.add_argument('--state', default='')
    ap.add_argument('--chrome', default=os.environ.get('KJ_CHROME', ''))
    ap.add_argument('--timeout', type=int, default=90)
    ap.add_argument('--out', default='')
    ap.add_argument('--shots-dir', default='')
    ap.add_argument('--event-id', type=int, default=0)
    args = ap.parse_args()
    if not args.password and args.state:
        try:
            with open(args.state, encoding='utf-8') as f:
                args.password = json.load(f).get('password') or ''
        except OSError:
            pass
    base = args.base.rstrip('/')
    token = args.token or (login(base, args.user, args.password) if args.password else '')
    if not token:
        print('event_coverage_live_accept: no token', file=sys.stderr)
        return 2

    if args.event_id:
        ev_id = args.event_id
    else:
        evs = api(base, token, '/api/events?limit=30').get('events') or []
        if not evs:
            print('event_coverage_live_accept: no events to open', file=sys.stderr)
            return 2
        ev_id = int(max(evs, key=lambda e: int(e.get('id') or 0))['id'])
    detail = api(base, token, '/api/events/%d' % ev_id)
    if isinstance(detail, dict) and isinstance(detail.get('event'), dict):
        detail = detail['event']
    if not isinstance(detail, dict) or not detail.get('coverage'):
        print('event_coverage_live_accept: event %d has no coverage snapshot' % ev_id, file=sys.stderr)
        return 2

    _, _, _, _, r_ms = window_of(detail)
    expect_writing = '原始录像写入中，已保存 %s / 目标窗口 %s' % (fmt_dur(r_ms // 2), fmt_dur(r_ms))
    expect_full = '约 %s / %s' % (fmt_dur(r_ms), fmt_dur(r_ms))

    results = []

    def check(name, ok, detail=''):
        results.append({'name': name, 'ok': bool(ok), 'detail': detail})
        print(('PASS ' if ok else 'FAIL ') + name + ((' - ' + json.dumps(detail, ensure_ascii=False)[:400]) if detail else ''))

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
        ctx = browser.new_context(viewport={'width': 1280, 'height': 520})
        ctx.add_init_script('localStorage.setItem(\'kanjia_token\', %s)' % json.dumps(token))
        now_ms = int(time.time() * 1000)
        target_re = re.compile(r'/api/events/%d(\?.*)?$' % ev_id)
        list_re = re.compile(r'/api/events\?')

        def new_page(initial_phase):
            page = ctx.new_page()
            st = {'phase': initial_phase, 'fail': False, 'n': 0, 'active': 0, 'max_active': 0, 'hits': []}
            errs = []
            page.on('pageerror', lambda e: errs.append(str(e)[:200]))

            def detail_handler(route):
                if route.request.method != 'GET':
                    route.continue_()
                    return
                st['n'] += 1
                n = st['n']
                st['active'] += 1
                st['max_active'] = max(st['max_active'], st['active'])
                try:
                    if st['fail']:
                        body = {'error': SIM + ' detail 500', 'code': 'simulated'}
                        route.fulfill(status=500, content_type='application/json',
                                      headers={'X-Request-Id': 'r69cov%02d' % n},
                                      body=json.dumps(body))
                    else:
                        st['hits'].append(st['phase'])
                        body = fixture(detail, st['phase'], now_ms)
                        route.fulfill(status=200, content_type='application/json',
                                      headers={'X-Request-Id': 'r69cov%02d' % n},
                                      body=json.dumps(body, ensure_ascii=False))
                except Exception as exc:
                    try:
                        route.fulfill(status=500, content_type='application/json',
                                      body=json.dumps({'error': SIM + ' fixture error: %s' % exc}))
                    except Exception:
                        pass
                finally:
                    st['active'] -= 1

            page.route(target_re, detail_handler)

            def quiet_list(route):
                # The list pollTick also reads /api/events/<id> for pending rows
                # (THUMB_POLL_MS); make list rows terminal so the only reads of
                # the event under test are the detail reads counted above.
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

            page.route(list_re, quiet_list)
            return page, st, errs

        def open_detail(page, wait_text):
            page.goto(base + '/#/events?id=%d' % ev_id, wait_until='domcontentloaded')
            page.wait_for_selector('#modalHost .modal-card .ev-detail', timeout=args.timeout * 1000)
            page.wait_for_function(
                '(t) => { const c = document.querySelector("[data-cov-wrap]"); return !!(c && c.innerText.includes(t)); }',
                arg=wait_text, timeout=args.timeout * 1000)

        # ---- a) writing snapshot, b) same-dialog update to full -------------
        page, st, errs = new_page('writing')
        try:
            open_detail(page, '原始录像写入中')
            info = page.evaluate(STATE_JS)
            check('a1 writing snapshot shows 原始录像写入中，已保存 X / 目标窗口 Y',
                  expect_writing in info['cov'] and '原始录像写入中' in info['rawVal'],
                  {'expect': expect_writing, 'cov': info['cov'][:300], 'raw': info['rawVal']})
            check('a2 writing snapshot never says 缺失/未保留 and offers no jump button',
                  '缺失' not in info['detail'] and '未保留' not in info['detail']
                  and info['jump'] == 0 and info['jumpPre'] == 0 and info['jumpBody'] == 0,
                  {'missing_word': '缺失' in info['detail'], 'jump': info['jump'],
                   'jumpPre': info['jumpPre'], 'jumpBody': info['jumpBody']})
            check('a3 writing snapshot shows the refresh entry and the last check time',
                  info['refreshBtn'] == '刷新录像状态' and info['lastCheck'].startswith('最近检查'),
                  {'btn': info['refreshBtn'], 'lastCheck': info['lastCheck']})
            snap(page, 'coverage-writing')

            # Make sure the detail body is actually scrollable before recording
            # a scroll position (a short modal would make the check vacuous).
            metrics = page.evaluate('() => { const b = document.querySelector(".modal-body"); return b ? [b.scrollHeight, b.clientHeight] : [0, 0]; }')
            if metrics[0] - metrics[1] < 60:
                page.set_viewport_size({'width': 1280, 'height': 360})
                page.wait_for_timeout(250)

            # Remember the modal, the detail node, the clip element, a scroll
            # position and (if it plays) a running playback position.
            page.evaluate(r"""() => {
              const body = document.querySelector('.modal-body');
              const v = document.querySelector('#evClipVideo');
              window.__r69 = { modal: document.querySelector('.modal-card'),
                detail: document.querySelector('.ev-detail'), video: v || null, scroll: 0 };
              if (body) {
                body.scrollTop = Math.min(180, Math.max(0, body.scrollHeight - body.clientHeight - 2));
                window.__r69.scroll = body.scrollTop;
              }
              if (v) {
                try { v.muted = true; } catch (_) {}
                try { if (v.readyState >= 1 && isFinite(v.duration) && v.duration > 1.5) v.currentTime = 1.0; } catch (_) {}
                const p = v.play();
                if (p && p.catch) p.catch(() => {});
              }
            }""")
            page.wait_for_timeout(1200)
            before = page.evaluate(r"""() => {
              const v = document.querySelector('#evClipVideo');
              const body = document.querySelector('.modal-body');
              return { scroll: window.__r69.scroll, scrollNow: body ? body.scrollTop : 0,
                       hasVideo: !!v, playing: !!(v && !v.paused && v.currentTime > 0.05),
                       time: v ? v.currentTime : 0 };
            }""")

            st['phase'] = 'full'
            page.wait_for_function(
                '() => { const c = document.querySelector("[data-cov-wrap]"); return !!(c && c.innerText.includes("完整（可播放）")); }',
                timeout=args.timeout * 1000)
            after = page.evaluate(r"""() => {
              const q = (s) => document.querySelector(s);
              const foot = q('.modal-foot');
              const cov = q('[data-cov-wrap]');
              const body = q('.modal-body');
              const v = q('#evClipVideo');
              const jb = foot ? foot.querySelector('[data-act="jump"]') : null;
              return {
                cov: cov ? cov.innerText : '',
                rawVal: (q('[data-raw-val]') || {}).innerText || '',
                jump: foot ? foot.querySelectorAll('[data-act="jump"]').length : 0,
                jumpPre: foot ? foot.querySelectorAll('[data-act="jump-pre"]').length : 0,
                jumpBody: foot ? foot.querySelectorAll('[data-act="jump-body"]').length : 0,
                jumpLabel: jb ? jb.innerText.trim() : '',
                sameModal: !!q('.modal-card') && q('.modal-card') === window.__r69.modal,
                sameDetail: !!q('.ev-detail') && q('.ev-detail') === window.__r69.detail,
                sameVideo: !!v && v === window.__r69.video,
                scroll: body ? body.scrollTop : 0,
                time: v ? (v.currentTime || 0) : 0,
                paused: v ? v.paused : null,
              };
            }""")
            check('b1 polled full snapshot updates the coverage block in place',
                  '完整（可播放）' in after['cov'] and expect_full in after['cov']
                  and '原始录像已保存' in after['rawVal'],
                  {'expect': expect_full, 'cov': after['cov'][:300], 'raw': after['rawVal']})
            check('b2 full snapshot offers the playable jump buttons',
                  after['jump'] >= 1 and after['jumpPre'] >= 1 and after['jumpBody'] >= 1,
                  {'jump': after['jump'], 'jumpPre': after['jumpPre'],
                   'jumpBody': after['jumpBody'], 'label': after['jumpLabel']})
            check('b3 the dialog was not closed or rebuilt',
                  after['sameModal'] and after['sameDetail'],
                  {'sameModal': after['sameModal'], 'sameDetail': after['sameDetail']})
            check('b4 scroll position is preserved across the auto update',
                  before['scroll'] > 0 and abs(after['scroll'] - before['scroll']) <= 2,
                  {'before': before['scroll'], 'after': after['scroll']})
            if before['hasVideo']:
                check('b5 the playing clip is not reset by the auto update',
                      after['sameVideo'] and (not before['playing'] or after['time'] >= before['time'] - 0.2),
                      {'sameVideo': after['sameVideo'], 'playing': before['playing'],
                       'beforeTime': round(before['time'], 2), 'afterTime': round(after['time'], 2)})
            else:
                check('b5 the playing clip is not reset by the auto update', True,
                      {'skipped': 'event has no playable clip; node identity only'})
            snap(page, 'coverage-full')

            # ---- d) terminal coverage stops the detail polling --------------
            page.wait_for_timeout(600)
            n1 = st['n']
            page.wait_for_timeout(6000)
            n2 = st['n']
            check('d) terminal coverage stops detail polling', n2 == n1,
                  {'requests_before_wait': n1, 'requests_after_6s': n2, 'phases': st['hits']})

            # ---- c) manual refresh: failure keeps the old result ------------
            st['fail'] = True
            n_before = st['n']
            page.locator('[data-cov-refresh]').first.click()
            page.wait_for_function(
                '() => { const n = document.querySelector("[data-poll-note]"); return !!(n && n.innerText.includes("状态可能已过期")); }',
                timeout=args.timeout * 1000)
            stale = page.evaluate(STATE_JS)
            check('c1 failed manual refresh keeps the last trustworthy result',
                  '完整（可播放）' in stale['cov'] and '没有可用录像' not in stale['cov']
                  and '终态缺失' not in stale['cov'] and '原始录像已保存' in stale['rawVal'],
                  {'cov': stale['cov'][:300], 'raw': stale['rawVal']})
            check('c2 failed manual refresh flags the state as possibly stale',
                  '状态可能已过期（最后成功 ' in stale['note'] and '刷新失败' in stale['note'],
                  {'note': stale['note']})
            check('c3 failed manual refresh re-enables the button and costs one request',
                  stale['refreshBtn'] == '刷新录像状态' and stale['refreshDisabled'] is False
                  and st['n'] - n_before == 1,
                  {'btn': stale['refreshBtn'], 'disabled': stale['refreshDisabled'],
                   'delta': st['n'] - n_before})
            snap(page, 'coverage-stale')

            # a later manual refresh succeeds and clears the stale note
            st['fail'] = False
            n_before = st['n']
            page.locator('[data-cov-refresh]').first.click()
            page.wait_for_function('() => !document.querySelector("[data-poll-note]")',
                                   timeout=args.timeout * 1000)
            rec = page.evaluate(STATE_JS)
            check('c4 manual refresh after failure recovers and clears the stale note',
                  '完整（可播放）' in rec['cov'] and rec['note'] == '' and st['n'] - n_before == 1,
                  {'note': rec['note'], 'delta': st['n'] - n_before})

            check('detail reads are single-flight (never two concurrent reads for the event)',
                  st['max_active'] == 1, {'max_active': st['max_active']})
            check('no uncaught page errors in the writing -> full flow', not errs, errs[:2])
        except Exception as exc:
            check('writing -> full flow completed without exception', False, str(exc)[:300])
        finally:
            page.close()

        # ---- e) unknown snapshot, f) close stops the reads ------------------
        page2, st2, errs2 = new_page('unknown')
        try:
            open_detail(page2, '原始录像状态未知')
            info2 = page2.evaluate(STATE_JS)
            check('e1 unknown snapshot says 原始录像状态未知（未验证）',
                  '原始录像状态未知（未验证）' in info2['detail'] and '未知（未验证）' in info2['cov'],
                  {'cov': info2['cov'][:300], 'raw': info2['rawVal']})
            check('e2 unknown snapshot is not shown as 缺失 / no recording',
                  '缺失' not in info2['detail'] and '没有可用录像' not in info2['cov']
                  and '终态缺失' not in info2['cov'],
                  {'missing_word': '缺失' in info2['detail']})
            check('e3 unknown snapshot offers no jump button',
                  info2['jump'] == 0 and info2['jumpPre'] == 0 and info2['jumpBody'] == 0,
                  {'jump': info2['jump'], 'jumpPre': info2['jumpPre'], 'jumpBody': info2['jumpBody']})
            snap(page2, 'coverage-unknown')
            page2.wait_for_timeout(3200)
            check('e4 unknown (non-terminal) snapshot keeps polling', st2['n'] >= 2,
                  {'requests': st2['n'], 'phases': st2['hits']})
            n_before_close = st2['n']
            page2.locator('.modal-card [data-close]').first.click()
            page2.wait_for_function('() => !document.querySelector(".modal-card")',
                                    timeout=args.timeout * 1000)
            page2.wait_for_timeout(5500)
            check('f) closing the dialog stops further detail reads', st2['n'] == n_before_close,
                  {'at_close': n_before_close, 'after_5_5s': st2['n']})
            check('no uncaught page errors in the unknown flow', not errs2, errs2[:2])
        except Exception as exc:
            check('unknown flow completed without exception', False, str(exc)[:300])
        finally:
            page2.close()

        browser.close()

    ok = all(r['ok'] for r in results) and len(results) > 0
    doc = {'ok': ok, 'results': results, 'event_id': ev_id, 'shots': shots,
           'simulated': True, 'simulated_marker': SIM,
           'note': 'GET /api/events/<id> answers are PROD_SIMULATED via Playwright route interception '
                   '(writing/full/unknown/500); the production check is separate',
           'at': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())}
    if args.out:
        out_dir = os.path.dirname(os.path.abspath(args.out))
        if out_dir:
            os.makedirs(out_dir, exist_ok=True)
        with open(args.out, 'w', encoding='utf-8') as f:
            json.dump(doc, f, ensure_ascii=False, indent=2)
    print('event_coverage_live_accept: %s (%d checks, %d failed)' % (
        'OK' if ok else 'FAILED', len(results), sum(1 for r in results if not r['ok'])))
    return 0 if ok else 1


if __name__ == '__main__':
    sys.exit(main())
