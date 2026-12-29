"""GitHub-hosted motion recording gate; only synthetic sources, one isolated run.

The same commit must contain the product, including both generation fixes,
and all directed tests. There is no run-time test selection or patch overlay.
All times in evidence are milliseconds relative to each publisher's first start.
"""
import datetime
import hashlib
import http.server
import json
import os
from pathlib import Path, PurePosixPath
import re
import secrets
import signal
import subprocess
import sys
import threading
import time
import urllib.parse
import urllib.request

import medialab as lab


PORT = 18780
# Start the second burst a second earlier so publisher startup and decoder
# phase fit before the fixed 179 s idle check, with the full 20 s recorder hold.
FIRST = [(20, 120), (154, 156.5), (181, 184)]
AGAIN = [(10, 23)]  # relative to observed recovery, never to container launch
CODECS = ('h264', 'hevc')
GAP = 500  # ms; tolerate arrival jitter, never bridge a missing GOP


class Failure(Exception):
    pass


class Interrupted(Failure):
    pass


def need(ok, code):
    if not ok:
        raise Failure(code)


def required_tests():
    return {
        'runtime.TestGenerationExtractorDelayedOutput',
        'recorder.TestGenerationRebuildRejectsQueuedCallbacks',
        'motion.TestPresentTracksMotionThroughCooldown',
        'motion.TestResetConfirmationClearsStaleStreak',
        'runtime.TestMotionRegressionContinuous90sNoGap',
        'runtime.TestMotionRegressionPlanPauseWithoutFrames',
        'runtime.TestMotionRegressionStaleDecodeNotificationAfterReset',
        'runtime.TestMotionRegressionReopenInsideCooldownAfterIdleStop',
        'runtime.TestMotionRegressionNotifyCooldownNonZero',
        'runtime.TestMotionRegressionCoalesceBoundaryAndEventIDs',
        'runtime.TestMotionRegressionWebhookRetryVsSuccess',
        'runtime.TestReserveNotifySlotCooldownBoundary',
        'runtime.TestMotionRegressionRotationKeepsRecordingAndNotifications',
        'runtime.TestMotionRegressionSegmentCapKeepsRecording',
        'recorder.TestMotionCapAndIdleSameFrameConsumesWindow',
        'recorder.TestMotionCapRepeatedKeepsRecordingUntilExpiry',
        'recorder.TestMotionModeSwitchToAITargetsAndBack',
        'recorder.TestMotionExpiredWindowNotRevivedByBackwardPTS',
        'recorder.TestAITargetsShortGapKeepsPreRollAudioAndAnchor',
    }


def go_result(required, rows):
    need(not any(action in ('fail', 'skip') for _, action in rows), 'go_failure_or_skip')
    for name in required:
        need([act for test, act in rows if test == name] == ['run', 'pass'], 'missing_run_or_pass')


def go_gate(report):
    required = required_tests()
    report['required'] = sorted(required)
    sha = report['sha']
    # Fail before compiling if a required test is only in an uncommitted tree.
    need(subprocess.check_output(['git', 'rev-parse', 'HEAD']).decode().strip() == sha, 'go_sha')
    need(not subprocess.check_output(['git', 'status', '--porcelain', '--ignored', '--', 'internal']), 'go_dirty')
    for case in sorted(required):
        package, test = case.split('.')
        found = subprocess.run(['git', 'grep', '-lE', '^func[[:space:]]+' + test + '[[:space:]]*[(]',
                                sha, '--', ':(glob)internal/' + package + '/*_test.go'], capture_output=True)
        need(found.returncode == 0 and len(found.stdout.splitlines()) == 1, 'uncommitted_or_missing_' + test)
    names = '|'.join(sorted(n.split('.')[1] for n in required))
    pkgs = sorted({'./internal/' + n.split('.')[0] for n in required})
    p = subprocess.run(['go', 'test', '-p', '2', '-json', '-count=1', '-timeout=120s',
                        '-run', '^(' + names + ')$', *pkgs], capture_output=True, timeout=320)
    rows = report['test_actions'] = []
    for line in p.stdout.splitlines():
        row = json.loads(line)
        if row['Action'] in ('run', 'pass', 'fail', 'skip'):
            rows.append((row['Package'].rsplit('/', 1)[-1] + '.' + row.get('Test', ''), row['Action']))
    need(p.returncode == 0, 'go_exit')
    go_result(required, rows)


def continuous(parts):
    # Apply the same bound at every decoded seam, including a quiet tail.
    need(parts and all(parts), 'no_decoded_interval')
    stamps = [ms for group in parts for ms, _ in group]
    need(all(0 < b-a <= GAP for a, b in zip(stamps, stamps[1:])), 'decoded_seam')


def trajectory(raw, clip, anchor):
    # Sample both sides on a common absolute time axis. At edges and wraps
    # allow two source frames of mux jitter; blank and bright never match.
    matches = []
    for offset in range(-3500, 8501, 200):
        target = anchor + offset
        ms, x = min(clip, key=lambda p: abs(p[0]-target))
        need(abs(ms-target) <= 120, 'clip_probe_gap')
        near = [(t, y) for t, y in raw if abs(t-ms) <= 145 and
                ((x < 0 and y < 0) or (min(x, y) >= 0 and abs(x-y) <= 2))]
        need(near, 'clip_wrong_trajectory')
        t, y = min(near, key=lambda p: abs(p[0]-ms))
        matches.append((offset, x, y, round(t-ms, 2)))
    for side in (-1, 1):
        xs = [x for delta, x, _, _ in matches if 0 < side*delta <= 1600 and x >= 0]
        need(len(xs) >= 2 and max(xs)-min(xs) >= 2, 'clip_frozen_or_no_target')
    return matches


def global_ids(report):
    ids = [i for c in CODECS for i, _ in report[c]['events']]
    need(len(ids) == len(set(ids)) == 12 and min(ids) > 0, 'duplicate_global_id')


def frame_check(pts, decoded, duration, key):
    need(key and len(pts) == decoded and decoded >= 2, 'decode_count_or_start_key')
    need(0 <= pts[0] <= 100 and abs(pts[-1] - duration) <= GAP, 'media_index_mismatch')
    need(all(0 < b - a <= GAP for a, b in zip(pts, pts[1:])), 'frame_gap_or_reversal')


def clip_check(ev):
    need(ev['clip_state'] == 'ready' and ev['clip_status'] == 'ready', 'clip_state')
    anchor = ev['clip_anchor_ms']
    a, b = ev['clip_actual_from_ms'], ev['clip_actual_to_ms']
    need(0 <= ev['start_ms']+2000-anchor <= 1500 and a <= anchor-4000 and b >= anchor+9000,
         'clip_window')
    return anchor, a, b


def moving(frames, start, end):
    # Require actual white-box travel in every second, including the seams.
    selected = [(t, x) for t, x in frames if start <= t < end]
    need(selected and selected[0][0]-start <= GAP and end-selected[-1][0] <= GAP, 'motion_bounds')
    need(all(0 < b[0]-a[0] <= GAP for a, b in zip(selected, selected[1:])), 'motion_gap')
    for ms in range(start, end, 1000):
        xs = [x for t, x in selected if ms <= t < ms+1000 and x >= 0]
        need(len(xs) >= 8 and max(xs)-min(xs) >= 5, 'frozen_or_absent_target')


def rotation(rows):
    need(len(rows) >= 2 and 9000 <= rows[0][0] <= 22000 and 137000 <= rows[-1][1] <= 144000,
         'rotate_or_idle_tail')
    need(all(b > a for a, b in rows), 'zero_segment')
    for (a, b), (c, _) in zip(rows, rows[1:]):
        need(0 <= c-b <= GAP and 59500 <= c-a <= 63000, 'unexpected_rotation_or_gap')


def events_check(events, posts, fired, recovered_ms):
    # Times are the decoder's clip anchors, not event.start_ms (backdated 2s).
    need(len(events) == fired == 6 and len({i for i, _ in events}) == 6, 'event_count')
    ids, times = zip(*events)
    need(min(ids) > 0 and 20000 <= times[0] <= 24000 and times[3] < 120000, 'first_burst')
    need(all(30000 <= b-a <= 33000 for a, b in zip(times[:3], times[1:4])), 'event_cooldown')
    need(155000 <= times[4] <= 159500 and 10000 <= times[5]-recovered_ms <= 14000, 'later_triggers')
    # 45s notification cooldown suppresses the second and fourth fires only.
    expected = [events[i] for i in (0, 2, 4, 5)]
    need(len(posts) == len(expected) and all(i == j and 0 <= u-t < 5000
         for (i, t), (j, u) in zip(expected, posts)), 'webhook_count_ids_or_time')


def now():
    return time.time_ns() // 1000000


def docker(*args, data=None, timeout=20):
    p = subprocess.run(['docker', *args], input=data, capture_output=True, timeout=timeout)
    need(p.returncode == 0, 'docker_' + args[0])
    return p.stdout


def inspect_media(container, path, codec, duration, out):
    # ffprobe's decoded-frame timestamps, not packet PTS or nominal FPS.
    args = ['exec', container]
    probe = json.loads(docker(*args, 'ffprobe', '-v', 'error', '-select_streams', 'v:0',
                              '-threads', '1', '-count_packets', '-show_frames', '-show_entries',
                              'stream=codec_name,width,height,nb_read_packets:frame=best_effort_timestamp_time,key_frame',
                              '-of', 'json', path))
    stream, = probe['streams']
    need(stream['codec_name'] == codec and (stream['width'], stream['height']) == (640, 360), 'wrong_media')
    decoded = probe['frames']
    pts = [round(float(f['best_effort_timestamp_time'])*1000, 3) for f in decoded]
    need(int(stream['nb_read_packets']) == len(pts), 'packet_frame_count')
    pixels = docker(*args, 'ffmpeg', '-nostdin', '-v', 'error', '-xerror', '-err_detect', 'explode',
                    '-threads', '1', '-i', path, '-map', '0:v:0', '-vf', 'scale=64:36,format=gray',
                    '-fps_mode', 'passthrough', '-threads', '1', '-f', 'rawvideo', 'pipe:1')
    size = 64*36
    out.update(codec=codec, packets=len(pts), frames=len(pixels)//size, duration_ms=duration,
               decoded_sha256=hashlib.sha256(pixels).hexdigest(), pts_ms=pts)
    need(len(pixels) % size == 0, 'short_frame')
    frame_check(pts, out['frames'], duration, decoded and decoded[0]['key_frame'] == 1)
    # The first bright pixel identifies the left edge of the moving white box.
    edge = []
    for off in range(0, len(pixels), size):
        frame = pixels[off:off+size]
        edge.append(next((i % 64 for i, v in enumerate(frame) if v >= 170), -1))
    out['target_x'] = edge
    return list(zip(pts, edge))


def api(token, path, method='GET', body=None):
    status, result = lab.api(PORT, method, '/api/' + path, token, body, timeout=6)
    need(status in (200, 201), 'api_' + str(status))
    return result


def receiver(address, hits):
    class Hook(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_POST(self):
            self.connection.settimeout(3)
            try:
                length = int(self.headers['Content-Length'])
                need(0 < length <= 65536 and self.path == '/motion', 'hook_request')
                body = json.loads(self.rfile.read(length))
                need(body['type'] == 'motion', 'hook_type')
                hits.append((body['lens'], int(body['id']), now()))
                self.send_response(204)
            except Exception:
                hits.append((None, 0, now()))
                self.send_response(400)
            self.end_headers()

    server = http.server.ThreadingHTTPServer((address, 0), Hook)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


def publish(name, idx, windows):
    pub = lab.publish(name, idx, '640x360', 15, target={'period': 600},
                      gate_network=name, windows=windows)
    stamp = docker('inspect', '-f', '{{.State.StartedAt}}', pub['name']).decode().strip()
    pub['origin'] = int(datetime.datetime.fromisoformat(stamp.replace('Z', '+00:00')).timestamp()*1000)
    return pub


def setup(name, address, report):
    nvr = name + '-nvr'
    common = ['--network', name, '--label', 'kj.motion=' + name, *lab.LOGROTATE]
    docker('run', '-d', '--name', name+'-rtsp', '--network-alias', lab.RTSP, *common,
           *lab.QUOTA['rtsp'], lab.MEDIAMTX, timeout=75)
    config = {'storage': {'record_mode': 'motion', 'segment_sec': 60, 'min_free_gb': 1,
                          'event_clip_enabled': True, 'event_clip_pre_sec': 5, 'event_clip_post_sec': 10},
              'notify': {'enabled': True, 'types': ['motion'], 'cooldown_sec': 45,
                         'webhook_url': 'http://%s:%d/motion' % address}}
    # The config is synthetic, and the password lives only in the subprocess env.
    config_file = Path(os.environ['RUNNER_TEMP']) / (name + '.yaml')
    config_file.write_text(json.dumps(config), encoding='utf-8')
    password = 'Kj1-' + secrets.token_urlsafe(16)
    lab.docker('run', '-d', '--name', nvr, *common, *lab.QUOTA['nvr'],
               '--tmpfs', '/data:size=2g', '-p', '127.0.0.1:%d:8600' % PORT,
               '-v', str(config_file) + ':/lab.yaml:ro', '-e', 'KANJIA_INITIAL_PASSWORD',
               name, '-config', '/lab.yaml', env=dict(os.environ, KANJIA_INITIAL_PASSWORD=password))
    need(lab.wait_health(PORT, seconds=35), 'health')
    expected = os.environ['EXPECTED_SHA']
    need(api(None, 'version')['commit'] == expected, 'runtime_commit')
    report['binary_sha256'] = hashlib.sha256(docker('exec', nvr, 'cat', '/usr/local/bin/kanjiad')).hexdigest()
    need(report['binary_sha256'] == hashlib.sha256((Path(os.environ['EVIDENCE'])/'kanjiad').read_bytes()).hexdigest(),
         'runtime_binary')
    token, must = lab.login(PORT, password)
    if must:
        new = 'Kj2-' + secrets.token_urlsafe(16)
        lab.set_password(PORT, token, password, new)
        token, must = lab.login(PORT, new)
    need(not must, 'login')
    settings = api(token, 'settings')
    expected_settings = dict(record_mode='motion', segment_sec=60, motion_interval_ms=500,
                             motion_enabled=True, ai_enabled=False, event_clip_enabled=True,
                             event_clip_pre_sec=5, event_clip_post_sec=10, notify_enabled=True,
                             notify_cooldown_sec=45, motion_cooldown_sec=30)
    need(all(settings.get(k) == v for k, v in expected_settings.items()), 'runtime_settings')
    report['settings'] = expected_settings
    pubs = [publish(name, idx, FIRST) for idx in (1, 2)]
    for pub in pubs:
        cam = api(token, 'cameras', 'POST', {'name': 'lab-' + pub['codec'], 'source': 'rtsp',
                  'host': 'rtsp://%s:8554/%s' % (lab.RTSP, pub['path'])})['camera']
        item, = [c for c in api(token, 'cameras')['cameras'] if c['id'] == cam['id']]
        lens, = item['lenses']
        need(lens['enabled'] and lens['detect'] and lens['record'], 'lens_disabled')
        pub.update(lens=lens['id'], camera=cam['id'])
        api(token, 'lenses/' + urllib.parse.quote(lens['id'], safe=''), 'PATCH', {'record_mode': 'motion'})
        report[pub['codec']] = {'origin_ms': pub['origin'], 'samples': [], 'segments': [], 'clips': []}
    need(len({p['lens'] for p in pubs}) == 2, 'lens_count')
    return token, pubs


def info(token):
    return api(token, 'system/info')


def sample(diag, pub, out):
    t = now()
    lens = pub['lens']
    rec = next((r for r in diag.get('recorders') or [] if r['lens'] == lens), None)
    det = next((r for r in diag.get('motion') or [] if r['lens'] == lens), None)
    hub = next((h for h in diag.get('live') or [] if h['id'] == pub['camera']), None)
    if not rec or not det or not hub:
        need(0 <= t-pub['origin'] < 12000, 'missing_telemetry')
        return
    need(rec['mode'] == 'motion' and det['cooldown_sec'] == 30 and det['confirm_frames'] == 2
         and det['threshold'] == 0.008, 'unexpected_mode_or_detector')
    need(not rec['segment_errors'] and not rec.get('last_error'), 'recording_error')
    if rec.get('src_codec'):
        need(rec['src_codec'] == pub['codec'], 'source_codec')
    out['samples'].append(dict(ms=t-pub['origin'], source_age=t-rec.get('src_last_ms', 0),
                               gen=hub['generation'], hub_frames=hub['frames'], source=rec.get('src_last_ms', 0)-pub['origin'],
                               last_fire=det['last_fire_ms']-pub['origin'],
                               write_age=t-rec['last_video_ms'], open=rec['open'], fired=det['events'],
                               frames=det['frames'], score=det['last_score'], idle=rec['idle_frames']))


class ResumeSource:
    """One uninterrupted replacement publisher. Feed static pixels until the
    NVR itself proves recovery; only then schedule a new 13-second target."""

    def __init__(self, name, pub):
        self.zero = None
        self.stop = threading.Event()
        enc = (['-c:v', 'libx264', '-tune', 'zerolatency', '-g', '30'] if pub['codec'] == 'h264'
               else ['-c:v', 'libx265', '-x265-params', 'keyint=30:open-gop=0:bframes=0:pools=1:frame-threads=1'])
        self.proc = subprocess.Popen([
            'docker', 'run', '-i', '--name', pub['name'], '--label', 'kj.motion='+name, '--network', name,
            *lab.QUOTA['pub'], *lab.LOGROTATE, '--entrypoint', 'ffmpeg', name, '-v', 'error',
            '-f', 'rawvideo', '-pixel_format', 'gray', '-video_size', '160x90', '-framerate', '15',
            '-i', 'pipe:0', '-vf', 'scale=640:360:flags=neighbor', *enc, '-preset', 'ultrafast',
            '-threads', '1', '-pix_fmt', 'yuv420p', '-f', 'rtsp', 'rtsp://%s:8554/%s' % (lab.RTSP, pub['path'])],
            stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        self.thread = threading.Thread(target=self.stream, daemon=True)
        self.thread.start()

    def stream(self):
        try:
            while not self.stop.is_set():
                tick = time.monotonic()
                elapsed = tick-self.zero if self.zero is not None else -1
                plane = bytearray([48]) * (160*90)
                if AGAIN[0][0] <= elapsed < AGAIN[0][1]:
                    x = int(elapsed*45) % 132
                    for y in range(25, 55):
                        i = y*160+x
                        plane[i:i+27] = bytes([240])*27
                self.proc.stdin.write(plane)
                self.proc.stdin.flush()
                self.stop.wait(max(0, tick+1/15-time.monotonic()))
        except (OSError, ValueError):
            return  # observe checks liveness and fails the gate

    def close(self):
        self.stop.set()
        self.thread.join(1)
        if self.proc.poll() is None:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=2)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait(timeout=2)
        self.proc.stdin.close()


def recovered(pre, recent, republished):
    if len(recent) < 3:
        return False
    first, last = recent[0], recent[-1]
    return (first['gen'] > pre['gen'] and first['source'] > republished
            and all(r['gen'] == first['gen'] and 0 <= r['source_age'] < 1000 and r['score'] == 0
                    and not r['open'] and r['fired'] == 5 for r in recent)
            and last['ms']-first['ms'] >= 1000
            and all(last[k] > first[k] for k in ('source', 'hub_frames', 'frames')))


def cooldown(rows, fifth_anchor):
    group = [s for s in rows if 179000 <= s['ms'] <= 184500]
    need(group and not group[0]['open'] and group[0]['score'] == 0, 'no_idle_before_return')
    fired = group[0]['last_fire']
    need(0 <= fired-fifth_anchor <= 1500 and all(s['fired'] == 5 and s['last_fire'] == fired for s in group),
         'unexpected_fire_during_return')
    samples = []
    for s in group:
        if not samples or s['frames'] != samples[-1]['frames']:
            samples.append(s)
    confirmed = next((b['ms'] for a, b in zip(samples, samples[1:]) if a['ms'] >= 181000
                      and a['frames']+1 == b['frames'] and min(a['score'], b['score']) >= .008), None)
    opened = next((s['ms'] for s in group if s['open']), None)
    need(confirmed and opened and confirmed-450 <= opened <= confirmed+1400
         and 20000 < min(confirmed, opened)-fifth_anchor and max(confirmed, opened)-fifth_anchor < 30000,
         'confirmation_or_open_outside_cooldown')
    return dict(anchor=fifth_anchor, last_fire=fired, confirmed_by=confirmed, reopened_by=opened)


def observe(name, token, pubs, report, sources):
    # Cut the two publishers at different times while the reopened segment is
    # active. Do not reload cameras or the NVR: exercise the actual hub reset.
    deadline = time.monotonic()+425
    while time.monotonic() < deadline:
        diag = info(token)
        fast = False
        for idx, pub in enumerate(pubs, 1):
            out = report[pub['codec']]
            sample(diag, pub, out)
            elapsed = now()-pub['origin']
            fast |= 178000 <= elapsed < 185000
            rows = out['samples']
            if 'stop' not in out and elapsed >= 189000 + 8000*(idx-1):
                need(rows[-1]['open'] and rows[-1]['source_age'] < 800, 'missing_active_source')
                out['pre'] = rows[-1]
                docker('rm', '-fv', pub['name'])
                out['stop'] = now()-pub['origin']
            if 'stop' not in out:
                continue
            if 'republished' not in out:
                fast = True
                need(elapsed-out['stop'] < 4500, 'outage_not_observed')
                if elapsed-out['stop'] >= 1300 and rows[-1]['source_age'] >= 1100:
                    out['republished'] = now()-pub['origin']
                    sources[pub['codec']] = ResumeSource(name, pub)
                continue
            source = sources[pub['codec']]
            need(source.thread.is_alive() and source.proc.poll() is None, 'publisher_stopped')
            if 'recovered' not in out:
                need(elapsed-out['republished'] <= 155000, 'recovery_timeout')
                if recovered(out['pre'], rows[-3:], out['republished']):
                    out['recovered'] = now()-pub['origin']
                    source.zero = time.monotonic()
        if all('recovered' in report[c] and now()-report[c]['origin_ms']-report[c]['recovered'] >= 56000
               for c in CODECS):
            return
        time.sleep(0.17 if fast else 0.65)
    raise Failure('observation_deadline')


def telemetry(out):
    rows, stop, restored = out['samples'], out['stop'], out['recovered']
    republished = out['republished']
    need(1300 <= republished-stop < 4500 and 1000 <= restored-republished <= 155000, 'outage_duration')

    def window(a, b, opened, count=None):
        group = [s for s in rows if a <= s['ms'] <= b]
        need(len(group) >= 2 and group[0]['ms']-a < 1400 and b-group[-1]['ms'] < 1400
             and all(y['ms']-x['ms'] < 2000 for x, y in zip(group, group[1:])), 'observation_gap_%d' % a)
        need(all(s['open'] == opened and s['source_age'] < 1700 and (not opened or s['write_age'] < 1700)
                 and (count is None or count == s['fired']) for s in group), 'unexpected_recorder_state_%d' % a)
        need(group[-1]['frames'] > group[0]['frames'], 'decoder_stalled')
        if not opened:
            need(group[-1]['idle'] > group[0]['idle'] and all(s['score'] == 0 for s in group), 'not_static')

    window(13000, 18500, False, 0)
    window(25000, 136000, True)
    window(145000, 154000, False, 4)
    window(160000, 175000, True, 5)
    window(179000, 181000, False, 5)
    window(184500, stop-1000, True, 5)
    down = [s for s in rows if stop+500 < s['ms'] <= republished]
    need(len(down) >= 2 and down[-1]['source_age'] >= 1100 and all(s['fired'] == 5 for s in down)
         and down[-1]['hub_frames'] == down[0]['hub_frames'], 'source_not_down')
    need(recovered(out['pre'], [s for s in rows if s['ms'] <= restored][-3:], republished), 'no_recovery')
    window(restored+1000, restored+9000, False, 5)
    window(restored+15000, restored+39000, True, 6)
    window(restored+48000, restored+55000, False, 6)


def raw_check(spans, frames, stop, restored):
    need(len(spans) >= 5, 'missing_segments')
    rotation(spans[:-3])
    (a, b), (c, d), (e, f) = spans[-3:]
    need(145000 < a <= 157500 and 176000 <= b < 180500 and b < c <= 183500
         and stop-1600 <= d <= stop+1500, 'reopen_in_cooldown')
    need(restored+500 <= e <= restored+13500 and restored+40000 <= f <= restored+47000,
         'stale_or_missing_restart_segment')
    moving(frames, 22000, 118000)  # 96 measured seconds, independent of the event count
    moving(frames, 156000, 157000)
    moving(frames, 182000, 183000)
    moving(frames, restored+12000, restored+21000)
    for low, high in [(123000, 136000), (161000, 174000), (restored+26000, restored+39000)]:
        quiet = [x for t, x in frames if low <= t < high]
        need(len(quiet) >= 130 and max(quiet) < 0, 'nonstatic_tail')


def recordings(nvr, segments, pub, out):
    parts, spans = [], []
    for seg in sorted(segments, key=lambda s: s['start_ms']):
        path = PurePosixPath(seg['path'])
        need(path.is_relative_to('/data') and '..' not in path.parts and path.suffix == '.mp4', 'raw_path')
        need(seg['closed'] and seg['bytes'] > 0 and not seg.get('error') and seg['keyframes']
             and seg['lens_id'] == pub['lens'] and seg['codec'] == pub['codec'], 'raw_index')
        need(int(docker('exec', nvr, 'stat', '-c', '%s', str(path))) == seg['bytes'], 'raw_size')
        start, end = (seg[k]-pub['origin'] for k in ('start_ms', 'end_ms'))
        item = dict(start=start, end=end, bytes=seg['bytes'], id=seg['id'])
        out['segments'].append(item)
        actual = inspect_media(nvr, str(path), pub['codec'], end-start, item)
        spans.append((start, end))
        parts.append([(start+t, x) for t, x in actual])
    continuous(parts[:-3])
    for part in parts[-3:]:
        continuous([part])
    frames = [p for part in parts for p in part]
    raw_check(spans, frames, out['stop'], out['recovered'])
    return frames


def clip(token, nvr, row, pub, out, raw):
    event_id = int(row['id'])
    ev = api(token, 'events/%d' % event_id)
    need(ev['id'] == event_id and ev['lens_id'] == pub['lens'] and ev['type'] == 'motion'
         and ev['clip_anchor_ms'] == row['clip_anchor_ms'], 'clip_identity')
    anchor, a, b = clip_check(ev)
    item = dict(id=event_id, anchor=anchor-pub['origin'], start=a-pub['origin'], end=b-pub['origin'])
    out['clips'].append(item)
    url = 'http://127.0.0.1:%d/api/events/%d/clip' % (PORT, event_id)
    request = urllib.request.Request(url, headers={'Authorization': 'Bearer ' + token})
    with urllib.request.urlopen(request, timeout=12) as response:
        need(response.status == 200 and response.geturl() == url, 'clip_http')
        data = response.read(32 << 20)
        need(0 < len(data) == int(response.headers['Content-Length']) < 32 << 20, 'clip_size')
    item['sha256'] = hashlib.sha256(data).hexdigest()
    docker('exec', '-i', nvr, 'sh', '-c', 'cat > /tmp/clip.mp4', data=data)
    frames = inspect_media(nvr, '/tmp/clip.mp4', pub['codec'], b-a, item)
    item['trajectory'] = trajectory(raw, [(t+item['start'], x) for t, x in frames], item['anchor'])


def error_code(exc):
    # Exceptions from Docker, HTTP and the legacy lab can include arbitrary output.
    return str(exc) if isinstance(exc, Failure) else type(exc).__name__


def verify_codec(token, nvr, pub, hits, out, result):
    origin = pub['origin']
    telemetry(out)
    result['stage'] = 'events'
    query = urllib.parse.urlencode({'lens': pub['lens'], 'from': origin, 'to': now(), 'limit': 100})
    events = api(token, 'events?' + query + '&type=motion')['events']
    events.sort(key=lambda row: row['start_ms'])
    need(all(e['lens_id'] == pub['lens'] and e['type'] == 'motion' for e in events), 'event_scope')
    out['events'] = [(e['id'], e['clip_anchor_ms']-origin) for e in events]
    out['posts'] = [(i, t-origin) for lens, i, t in hits if lens == pub['lens']]
    events_check(out['events'], out['posts'], out['samples'][-1]['fired'], out['recovered'])
    out['return_in_cooldown'] = cooldown(out['samples'], out['events'][4][1])
    result['stage'] = 'recordings'
    segments = api(token, 'recordings?' + query)['segments']
    raw = recordings(nvr, segments, pub, out)
    result['stage'] = 'clips'
    for row in events:
        clip(token, nvr, row, pub, out, raw)


def verify(token, name, pubs, hits, report):
    report['stage'] = 'codec_verification'
    failures = []
    for pub in pubs:
        codec = pub['codec']
        out = report[codec]
        result = out['verification'] = dict(passed=False, stage='telemetry')
        try:
            verify_codec(token, name+'-nvr', pub, hits, out, result)
        except Interrupted:
            raise
        except (Exception, SystemExit) as exc:
            result['error'] = error_code(exc)
            failures.append(f"{codec}:{result['stage']}:{result['error']}")
        else:
            result.update(passed=True, stage='complete')
    need(not failures, ';'.join(failures))
    report['stage'] = 'global_verification'
    need(all(lens in {p['lens'] for p in pubs} for lens, _, _ in hits), 'unexpected_post')
    global_ids(report)
    need(len(hits) == 8, 'late_or_extra_notification')


def media_gate(report):
    name = os.environ['LAB']
    need(re.fullmatch(r'kj-motion-[0-9]+-[0-9]+', name), 'lab_id')
    report.update(stage='setup', initial_windows_s=FIRST, resumed_windows_s=AGAIN)
    docker('network', 'create', '--label', 'kj.motion=' + name, name)
    gateway = docker('network', 'inspect', '-f', '{{(index .IPAM.Config 0).Gateway}}', name).decode().strip()
    hits = []
    server = receiver(gateway, hits)
    sources = {}
    try:
        token, pubs = setup(name, server.server_address, report)
        report['stage'] = 'observation'
        observe(name, token, pubs, report, sources)
        verify(token, name, pubs, hits, report)
    finally:
        for source in sources.values():
            source.close()
        server.shutdown()
        server.server_close()
        # The workflow removes only this run's labelled containers and network,
        # including on process timeout. No state or source files leave the lab.
        (Path(os.environ['RUNNER_TEMP']) / (name+'.yaml')).unlink(missing_ok=True)


def main(mode):
    sha = os.environ['EXPECTED_SHA']
    report = dict(sha=sha, stage=mode, passed=False, start_ms=now())
    evidence = Path(os.environ['EVIDENCE']) / (mode+'.json')

    def interrupted(*_):
        raise Interrupted('interrupted')

    signal.signal(signal.SIGTERM, interrupted)
    try:
        need(os.environ.get('RUNNER_ENVIRONMENT') == 'github-hosted' and os.environ['GITHUB_SHA'] == sha
             and re.fullmatch('[0-9a-f]{40}', sha), 'runner_identity')
        {'go': go_gate, 'media': media_gate}[mode](report)
        report.update(passed=True, stage='complete')
    except (Exception, SystemExit) as exc:
        report['error'] = error_code(exc)
    finally:
        report['end_ms'] = now()
        evidence.write_text(json.dumps(report, separators=(',', ':')), encoding='utf-8')
    print(mode, report['stage'], report.get('error', 'PASS'))
    return 0 if report['passed'] else 1


if __name__ == '__main__':
    sys.exit(main(sys.argv[1]))
