#!/usr/bin/env python3
"""Round 65 A4 LAB acceptance: continuity through a real source loss and an app restart.

The lab has two real RTSP publishers (lab-1 h264, lab-2 hevc). This script stops
only lab-1's publisher container, proves lab-2 keeps recording and that lab-1
shows up as lens_no_frames (never as an offline-alert guess); it then restarts
the publisher and proves the new codec session is recorded, decodable and
playable in the real UI; finally it restarts the NVR container and proves the
state, the events and the recording survive SQLite and resume.

  python3 scripts/testing/continuity_accept.py --base http://127.0.0.1:18781 \
      --password "$KANJIA_ADMIN_PASS" --state runs/lab/state.json --out continuity.json

Nothing here is a production claim: the streams are synthetic and every delay
is measured from the docker action to the evidence (a row's at_ms, a frame's
last_frame_ms, an HTTP 206, a video.currentTime step). There is no fixed SLA
and no sleep-as-latency; a timeout is reported as a failed check.
"""
import argparse
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

NVR = "kj-nvr"
DEFAULT_CHROME = "C:/Program Files/Google/Chrome/Application/chrome.exe"
FLOWING = ("recording", "stream_available")
NO_FRAME_STATES = ("no_source_frames", "source_reconnecting")
NO_FRAME_LABELS = ("无源帧", "源重连中")

API_CALLS = {"n": 0}
DOCKER_CALLS = {"n": 0}


def now_ms():
    return int(time.time() * 1000)


def iso(ms):
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(ms / 1000.0))


def rel_name(path):
    p = (path or "").replace("\\", "/")
    i = p.find("recordings/")
    if i >= 0:
        return p[i:]
    return os.path.basename(p)


def hdrs(obj):
    for name in ("all_headers", "headers"):
        try:
            h = getattr(obj, name)
            h = h() if callable(h) else h
            if isinstance(h, dict) and h:
                return {str(k).lower(): v for k, v in h.items()}
        except Exception:
            continue
    return {}


def api(base, token, path, method="GET", body=None, timeout=30):
    API_CALLS["n"] += 1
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
        return e.code, {"error": e.read().decode(errors="replace")[:400]}
    except Exception as e:  # noqa: BLE001 - an unreachable API is reported, not raised
        return 0, {"error": str(e)[:300]}
    try:
        return 200, json.loads(raw.decode("utf-8") or "{}")
    except ValueError:
        return 200, {"raw": raw[:200].decode(errors="replace")}


def login(base, user, password):
    body = json.dumps({"username": user, "password": password}).encode("utf-8")
    req = urllib.request.Request(base.rstrip("/") + "/api/auth/login", data=body,
                                 headers={"Content-Type": "application/json"}, method="POST")
    with urllib.request.urlopen(req, timeout=20) as r:
        return (json.loads(r.read().decode("utf-8") or "{}")).get("token") or ""


def docker(*args, timeout=90):
    DOCKER_CALLS["n"] += 1
    t0 = time.time()
    try:
        p = subprocess.run(["docker", *args], capture_output=True, text=True, timeout=timeout)
        code, out, err = p.returncode, p.stdout.strip(), p.stderr.strip()
    except subprocess.TimeoutExpired:
        code, out, err = 124, "", "docker timeout after %ss" % timeout
    except Exception as e:  # noqa: BLE001
        code, out, err = 125, "", str(e)[:300]
    return code, out, err, int((time.time() - t0) * 1000)


def running(name):
    code, out, _err, _ms = docker("inspect", "-f", "{{.State.Running}}", name, timeout=20)
    if code != 0:
        return None
    return out.strip() == "true"


def lens_states(base, token, lens, frm, to, limit=1000):
    q = urllib.parse.urlencode({"lens": lens, "from": frm, "to": to, "limit": limit})
    st, body = api(base, token, "/api/diagnostics/lens-states?" + q)
    if st != 200 or not isinstance(body, dict):
        return st, []
    return st, list(body.get("states") or [])


def lens_gaps(base, token, lens, frm, to):
    q = urllib.parse.urlencode({"lens": lens, "from": frm, "to": to})
    st, body = api(base, token, "/api/recordings/gaps?" + q)
    if st != 200 or not isinstance(body, dict):
        return st, []
    return st, list(body.get("spans") or [])


def segments(base, token, lens, frm, to, limit=200):
    q = urllib.parse.urlencode({"lens": lens, "from": frm, "to": to, "limit": limit})
    st, body = api(base, token, "/api/recordings?" + q)
    if st != 200 or not isinstance(body, dict):
        return st, []
    return st, sorted(body.get("segments") or [], key=lambda s: int(s.get("start_ms") or 0))


def timeline(base, token, lens, frm, to):
    q = urllib.parse.urlencode({"lens": lens, "from": frm, "to": to, "limit": 50})
    st, body = api(base, token, "/api/timeline?" + q)
    if st != 200 or not isinstance(body, dict):
        # /api/timeline is the real route (handleTimeline). If it fails, the
        # last frame time still exists in the persisted lens-state rows.
        _st2, rows = lens_states(base, token, lens, frm, to)
        lf = [int(r.get("last_frame_ms") or 0) for r in rows if r.get("last_frame_ms")]
        if rows:
            return 200, {"last_frame_ms": max(lf) if lf else None, "source": "lens-states"}
        return st, {}
    return st, body


def events(base, token, lens, frm, to, limit=200):
    q = urllib.parse.urlencode({"lens": lens, "type": "motion", "from": frm, "to": to, "limit": limit})
    st, body = api(base, token, "/api/events?" + q)
    if st != 200 or not isinstance(body, dict):
        return st, []
    return st, list(body.get("events") or [])


def slim_state(r):
    return {"at_ms": r.get("at_ms"), "state": r.get("state"), "reason": r.get("reason"),
            "evidence": r.get("evidence"), "last_frame_ms": r.get("last_frame_ms"),
            "gen": r.get("gen"), "detail": r.get("detail")}


def slim_gap(s):
    keys = ("start_ms", "end_ms", "gap_ms", "kind", "label", "evidence", "confidence",
            "detail", "prev_playable_ms", "next_playable_ms")
    return {k: (s or {}).get(k) for k in keys}


def seg_brief(s):
    return {"id": s.get("id"), "start_ms": s.get("start_ms"), "end_ms": s.get("end_ms"),
            "bytes": s.get("bytes"), "codec": s.get("codec"), "width": s.get("width"),
            "height": s.get("height"), "closed": s.get("closed"),
            "path": rel_name(s.get("path")), "error": s.get("error") or ""}


def container_path(path, data_dir):
    """The index stores the path the recorder wrote. The lab's recorder root is /data."""
    p = path or ""
    if p and not p.startswith("/data") and data_dir:
        try:
            hp = os.path.abspath(p)
            dd = os.path.abspath(data_dir)
            if hp.startswith(dd):
                return "/data" + hp[len(dd):].replace("\\", "/")
        except Exception:
            pass
    return p


def range_probe(base, token, seg_id, first=0, last=131071):
    url = base.rstrip("/") + "/media/%s?t=%s" % (seg_id, urllib.parse.quote(token or ""))
    req = urllib.request.Request(url, headers={"Range": "bytes=%d-%d" % (first, last)})
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            data = r.read(131072)
            return {"status": r.status, "content_range": r.headers.get("Content-Range"),
                    "content_length": r.headers.get("Content-Length"),
                    "content_type": r.headers.get("Content-Type"),
                    "accept_ranges": r.headers.get("Accept-Ranges"), "bytes": len(data),
                    "request_range": "bytes=%d-%d" % (first, last)}
    except urllib.error.HTTPError as e:
        return {"status": e.code, "error": e.read().decode(errors="replace")[:200], "bytes": 0}
    except Exception as e:  # noqa: BLE001
        return {"status": 0, "error": str(e)[:200], "bytes": 0}


def probe_segment(seg, data_dir):
    cpath = container_path(seg.get("path") or "", data_dir)
    out = {"container_path": rel_name(cpath), "ffprobe": {}, "decode": {}}
    code, stdout, stderr, ms = docker("exec", NVR, "ffprobe", "-v", "error", "-show_entries",
                                      "stream=codec_name,width,height:format=duration", "-of", "json",
                                      cpath, timeout=60)
    out["ffprobe"]["exit"] = code
    out["ffprobe"]["ms"] = ms
    out["ffprobe"]["stderr"] = stderr[:300]
    if code == 0:
        try:
            body = json.loads(stdout or "{}")
            streams = body.get("streams") or []
            first = streams[0] if streams else {}
            out["ffprobe"]["codec_name"] = first.get("codec_name")
            out["ffprobe"]["width"] = first.get("width")
            out["ffprobe"]["height"] = first.get("height")
            out["ffprobe"]["duration"] = (body.get("format") or {}).get("duration")
        except ValueError:
            out["ffprobe"]["stderr"] = (out["ffprobe"]["stderr"] + " (unparsable ffprobe json)")[:300]
    code2, stdout2, stderr2, ms2 = docker("exec", NVR, "ffmpeg", "-v", "error", "-i", cpath,
                                         "-frames:v", "1", "-f", "null", "-", timeout=60)
    out["decode"] = {"exit": code2, "ms": ms2, "stderr": stderr2[:300]}
    out["ok"] = code == 0 and code2 == 0
    return out


def ui_play(base, token, seg, channel="", timeout=60, shot="", chrome=DEFAULT_CHROME):
    """Open the real playback page at a playable point of seg and prove playback."""
    from playwright.sync_api import sync_playwright

    info = {"ok": False, "segment_id": seg.get("id"), "range_206": False,
            "range_requested": False, "media_responses": [], "request_failures": [],
            "page_errors": [], "video": {}, "first_current_time": None,
            "last_current_time": None, "delta_s": None, "wall_ms": None,
            "first_ready_wall_ms": None}
    start_ms = int(seg.get("start_ms") or 0)
    end_ms = int(seg.get("end_ms") or 0)
    t_target = start_ms + 2000
    if t_target > end_ms - 2000:
        t_target = (start_ms + end_ms) // 2
    info["target_t_ms"] = t_target
    day = time.strftime("%Y-%m-%d", time.gmtime(t_target / 1000.0))
    q = urllib.parse.urlencode({"lens": seg.get("lens_id") or "", "day": day, "t": str(t_target)})
    url = base.rstrip("/") + "/#/playback?" + q
    info["url"] = url
    media = []
    page_errors = info["page_errors"]
    failures = info["request_failures"]
    with sync_playwright() as pw:
        launch = {}
        if chrome and os.path.exists(chrome):
            launch["executable_path"] = chrome
        elif channel:
            launch["channel"] = channel
        browser = pw.chromium.launch(**launch)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        ctx.add_init_script("localStorage.setItem('kanjia_token', %s)" % json.dumps(token))
        page = ctx.new_page()
        page.on("pageerror", lambda e: page_errors.append(str(e)[:200]))

        def on_response(resp):
            try:
                u = resp.url
            except Exception:
                return
            if "/media/" not in u:
                return
            req_h = hdrs(resp.request)
            res_h = hdrs(resp)
            media.append({
                "path": u.split("?")[0], "status": resp.status,
                "request_range": req_h.get("range"),
                "content_range": res_h.get("content-range"),
                "content_length": res_h.get("content-length"),
                "content_type": res_h.get("content-type"),
            })

        def on_fail(r):
            try:
                if "/media/" in r.url:
                    failures.append({"path": r.url.split("?")[0], "failure": r.failure})
            except Exception:
                pass

        page.on("response", on_response)
        page.on("requestfailed", on_fail)
        try:
            page.goto(url, wait_until="commit", timeout=30000)
            page.wait_for_selector(".sync-pane video", timeout=30000)
            # Ask the player to actually play, muted so the autoplay policy cannot hold it.
            page.evaluate("() => { const v = document.querySelector('.sync-pane video'); if (v) { v.muted = true; const p = v.play(); if (p && p.catch) p.catch(() => {}); } }")
            deadline = time.time() + timeout
            t_first = None
            snap = {}
            nudges = 0
            while time.time() < deadline:
                snap = page.evaluate("() => { const v = document.querySelector('.sync-pane video'); const s = document.querySelector('.sync-pane [data-role=\"state\"]'); return {have: !!v, t: v ? v.currentTime : null, rs: v ? v.readyState : 0, w: v ? v.videoWidth : 0, h: v ? v.videoHeight : 0, paused: v ? v.paused : null, err: v && v.error ? v.error.code : 0, state: s ? s.textContent : '', src: v && v.currentSrc ? v.currentSrc.split('?')[0] : ''}; }")
                if snap.get("rs", 0) >= 2 and snap.get("w", 0) > 0:
                    if t_first is None:
                        t_first = float(snap.get("t") or 0.0)
                        info["first_ready_wall_ms"] = now_ms()
                    elif float(snap.get("t") or 0.0) >= t_first + 1.0:
                        info["ok"] = True
                        break
                if nudges < 3 and time.time() > deadline - timeout + 5 + nudges * 5:
                    nudges += 1
                    page.evaluate("() => { const v = document.querySelector('.sync-pane video'); if (v) { v.muted = true; const p = v.play(); if (p && p.catch) p.catch(() => {}); } }")
                    try:
                        page.locator(".sync-pane video").click(timeout=2000)
                    except Exception:
                        pass
                time.sleep(0.25)
            info["video"] = snap
            info["first_current_time"] = t_first
            info["last_current_time"] = snap.get("t")
            if t_first is not None and snap.get("t") is not None:
                info["delta_s"] = round(float(snap.get("t")) - t_first, 3)
            info["wall_ms"] = now_ms()
            if shot:
                try:
                    os.makedirs(os.path.dirname(os.path.abspath(shot)), exist_ok=True)
                    page.screenshot(path=shot)
                    info["screenshot"] = shot
                except Exception as e:  # noqa: BLE001
                    info["screenshot_error"] = str(e)[:200]
        except Exception as e:  # noqa: BLE001 - reported as a failed check
            info["exception"] = repr(e)[:400]
        finally:
            try:
                ctx.close()
                browser.close()
            except Exception:
                pass
    info["media_responses"] = media[:25]
    info["range_206"] = any(m.get("status") == 206 and m.get("content_range") for m in media)
    info["range_requested"] = any(bool(m.get("request_range")) for m in media)
    return info


def main():
    ap = argparse.ArgumentParser(description="Round 65 A4 LAB continuity acceptance")
    ap.add_argument("--base", default="")
    ap.add_argument("--user", default="admin")
    ap.add_argument("--password", default="")
    ap.add_argument("--state", default="runs/lab/state.json")
    ap.add_argument("--stop-camera", default="lab-1")
    ap.add_argument("--other-camera", default="lab-2")
    ap.add_argument("--out", default="")
    ap.add_argument("--shots", default="")
    ap.add_argument("--channel", default="")
    ap.add_argument("--chrome", default=DEFAULT_CHROME,
                    help="browser binary for UI playback (default: system Chrome)")
    ap.add_argument("--baseline-timeout", type=float, default=240)
    ap.add_argument("--stop-timeout", type=float, default=240)
    ap.add_argument("--start-timeout", type=float, default=300)
    ap.add_argument("--restart-timeout", type=float, default=300)
    ap.add_argument("--ui-timeout", type=float, default=60)
    args = ap.parse_args()

    state = {}
    if args.state and os.path.isfile(args.state):
        try:
            with open(args.state, encoding="utf-8") as f:
                state = json.load(f)
        except Exception as e:  # noqa: BLE001
            print("continuity: cannot read state %s: %s" % (args.state, e), file=sys.stderr)
    base = (args.base or ("http://127.0.0.1:%d" % int(state.get("port") or 0))).rstrip("/")
    password = args.password or state.get("password") or ""
    checks = []
    skipped = []
    timings = {}
    rep = {"ok": False, "NOT_PROD_VERIFIED": True, "probe": "continuity_accept", "lab": True,
           "base": base, "stop_camera": args.stop_camera, "other_camera": args.other_camera,
           "fixture": state.get("fixture"), "checks": checks, "timings_ms": timings,
           "skipped": skipped, "notes": [
               "LAB synthetic sources (ffmpeg lavfi RTSP publishers); no production host or claim.",
               "at_ms values are stamped by the runtime state tick; observed_* values are wall-clock "
               "poll detections from this script.",
               "Timeouts are failures, not waits: no fixed SLA is assumed anywhere."]}

    def check(name, ok, detail=""):
        checks.append({"name": name, "ok": bool(ok), "detail": detail if isinstance(detail, str) else json.dumps(detail, ensure_ascii=False)[:900]})
        print("continuity: [%s] %s%s" % ("PASS" if ok else "FAIL", name, (" - " + str(detail)[:200]) if not ok and detail else ""), file=sys.stderr, flush=True)
        return bool(ok)

    def finish(code=None):
        rep["failed"] = [c for c in checks if not c["ok"]]
        rep["ok"] = bool(checks) and not rep["failed"] and not rep.get("fatal")
        rep["window"] = dict(rep.get("window") or {}, finished_at_ms=now_ms())
        rep["denominators"] = {"api_calls": API_CALLS["n"], "docker_calls": DOCKER_CALLS["n"],
                               "checks": len(checks), "skipped": len(skipped)}
        if args.out:
            os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
            with open(args.out, "w", encoding="utf-8") as f:
                json.dump(rep, f, indent=2, ensure_ascii=False)
        print(json.dumps({"ok": rep["ok"], "probe": rep["probe"],
                          "failed": [c["name"] for c in rep["failed"]],
                          "timings_ms": timings}, ensure_ascii=False))
        return 0 if rep["ok"] else 1

    if not base or base.endswith(":0"):
        rep["fatal"] = "no --base and no readable state port"
        return finish(1)
    try:
        token = login(base, args.user, password)
    except Exception as e:  # noqa: BLE001
        rep["fatal"] = "login failed: %s" % str(e)[:200]
        return finish(1)
    if not token:
        rep["fatal"] = "login returned no token"
        return finish(1)

    def state_cam(name):
        for c in state.get("cameras") or []:
            if c.get("name") == name:
                return c
        return {}

    def publisher_for(cam_name):
        sc = state_cam(cam_name)
        if sc.get("name"):
            return sc["name"].replace("lab-", "kj-pub")
        return cam_name.replace("lab-", "kj-pub")

    st, cams_body = api(base, token, "/api/cameras")
    cams = (cams_body.get("cameras") or []) if st == 200 and isinstance(cams_body, dict) else []

    def find_cam(name):
        for c in cams:
            if c.get("name") == name:
                return c
        return None

    cam_a, cam_b = find_cam(args.stop_camera), find_cam(args.other_camera)

    def lens_of(cam):
        ls = (cam or {}).get("lenses") or []
        return ls[0].get("id") if ls else ""

    lens_a, lens_b = lens_of(cam_a), lens_of(cam_b)
    pub_a, pub_b = publisher_for(args.stop_camera), publisher_for(args.other_camera)
    codec_a = state_cam(args.stop_camera).get("codec") or ""
    codec_b = state_cam(args.other_camera).get("codec") or ""
    rep["lenses"] = {"a": {"camera": args.stop_camera, "lens": lens_a, "publisher": pub_a, "codec": codec_a},
                     "b": {"camera": args.other_camera, "lens": lens_b, "publisher": pub_b, "codec": codec_b}}
    if not check("both lab cameras resolve to a lens", bool(lens_a and lens_b), rep["lenses"]):
        rep["fatal"] = "camera/lens resolution failed"
        return finish(1)

    t0 = now_ms()
    win_from = t0 - 3 * 3600 * 1000
    rep["window"] = {"script_started_at_ms": t0, "from_ms": win_from}
    stopped_by_us = False
    try:
        # ---------------- baseline: both lenses have indexed at least one closed segment
        deadline = time.time() + args.baseline_timeout
        base_a, base_b = [], []
        while time.time() < deadline:
            _st, base_a = segments(base, token, lens_a, win_from, now_ms() + 60000)
            _st, base_b = segments(base, token, lens_b, win_from, now_ms() + 60000)
            if base_a and base_b:
                break
            time.sleep(1.0)
        timings["baseline_wait_ms"] = now_ms() - t0
        base_a_max = max((int(s.get("start_ms") or 0) for s in base_a), default=0)
        base_b_max = max((int(s.get("start_ms") or 0) for s in base_b), default=0)
        base_b_ids = {s.get("id") for s in base_b}
        check("baseline: both lenses indexed a closed segment", bool(base_a) and bool(base_b),
              {"a": len(base_a), "b": len(base_b), "waited_ms": timings["baseline_wait_ms"]})
        if not (base_a and base_b):
            rep["fatal"] = "no baseline segment for both lenses"
            return finish(1)

        # ---------------- stop ONLY publisher A
        t_stop = now_ms()
        rep["window"]["stopped_at_ms"] = t_stop
        code, _out, err, ms = docker("stop", pub_a, timeout=30)
        timings["stop_docker_ms"] = ms
        stopped_by_us = True
        pub_a_running = running(pub_a)
        pub_b_running = running(pub_b)
        check("stop: only the lab-1 publisher stopped, lab-2 still running",
              code == 0 and pub_a_running is False and pub_b_running is True,
              {"docker_exit": code, "stderr": err[:200], "pub_a_running": pub_a_running, "pub_b_running": pub_b_running})

        obs = {}
        snapshots = []
        seen_gap_keys = set()
        gap_final = None
        gap_confused = False
        first_flow = None
        nofr_row = None
        intr_row = None
        reconn_row = None
        new_b = None
        a_new_while_stopped = []
        last_states_a = []
        deadline = time.time() + args.stop_timeout
        while time.time() < deadline:
            now = now_ms()
            _st, rows_a = lens_states(base, token, lens_a, t_stop - 15000, now + 1000)
            last_states_a = rows_a
            after = [r for r in rows_a if int(r.get("at_ms") or 0) >= t_stop - 1000]
            if intr_row is None:
                cand = [r for r in after if r.get("state") in NO_FRAME_STATES]
                if cand:
                    intr_row = cand[0]
                    obs.setdefault("interruption", now)
            if reconn_row is None:
                cand = [r for r in after if r.get("state") == "source_reconnecting"]
                if cand:
                    reconn_row = cand[0]
                    obs.setdefault("reconnecting", now)
            if nofr_row is None:
                cand = [r for r in after if r.get("state") == "no_source_frames" and r.get("evidence") == "lens_no_frames"]
                if cand:
                    nofr_row = cand[0]
                    obs.setdefault("no_source_frames", now)
            _gst, spans = lens_gaps(base, token, lens_a, t_stop - 180000, now + 1)
            overlapping = [s for s in spans
                           if int(s.get("end_ms") or 0) >= t_stop + 30000 and int(s.get("start_ms") or 0) <= t_stop + 8000]
            for s in overlapping:
                key = (s.get("start_ms"), s.get("end_ms"), s.get("kind"), s.get("evidence"))
                if key not in seen_gap_keys:
                    seen_gap_keys.add(key)
                    snapshots.append({"wall_ms": now, **slim_gap(s)})
                if s.get("kind") == "camera_offline_overlap":
                    gap_confused = True
            cands = [s for s in overlapping
                     if s.get("evidence") == "lens_no_frames" and s.get("confidence") == "confirmed"
                     and s.get("kind") in NO_FRAME_STATES and s.get("label") in NO_FRAME_LABELS]
            if cands:
                gap_final = cands[-1]
                obs.setdefault("gap_report", now)
            _sst, segs_b = segments(base, token, lens_b, win_from, now + 60000)
            new_bs = [s for s in segs_b if int(s.get("start_ms") or 0) > base_b_max and s.get("id") not in base_b_ids]
            if new_bs and new_b is None:
                new_b = new_bs[0]
                obs.setdefault("other_segment", now)
            _ast, segs_a = segments(base, token, lens_a, win_from, now + 60000)
            a_new_while_stopped = [s for s in segs_a if int(s.get("start_ms") or 0) >= t_stop + 1000]
            if (nofr_row is not None and gap_final is not None
                    and gap_final.get("kind") == "no_source_frames" and new_b is not None):
                break
            time.sleep(1.0)
        obs["stop_phase_done"] = now_ms()
        timings["stop_phase_total_ms"] = now_ms() - t_stop
        if intr_row is not None:
            timings["stop_to_interruption_state_ms"] = int(intr_row.get("at_ms") or 0) - t_stop
            timings["stop_to_interruption_state_observed_ms"] = obs.get("interruption", 0) - t_stop
        if reconn_row is not None:
            timings["stop_to_source_reconnecting_state_ms"] = int(reconn_row.get("at_ms") or 0) - t_stop
        if nofr_row is not None:
            timings["stop_to_no_source_frames_state_ms"] = int(nofr_row.get("at_ms") or 0) - t_stop
            timings["stop_to_no_source_frames_observed_ms"] = obs.get("no_source_frames", 0) - t_stop
        if gap_final is not None:
            timings["stop_to_gap_report_observed_ms"] = obs.get("gap_report", 0) - t_stop
            timings["stop_gap_start_offset_ms"] = int(gap_final.get("start_ms") or 0) - t_stop
            timings["stop_gap_end_offset_ms"] = int(gap_final.get("end_ms") or 0) - t_stop
        if new_b is not None:
            timings["stop_to_other_lens_segment_observed_ms"] = obs.get("other_segment", 0) - t_stop
            timings["other_lens_segment_start_offset_ms"] = int(new_b.get("start_ms") or 0) - t_stop
            timings["other_lens_segment_end_offset_ms"] = int(new_b.get("end_ms") or 0) - t_stop

        check("stop: stopped lens reaches a no-frame state with evidence lens_no_frames",
              intr_row is not None and nofr_row is not None and nofr_row.get("evidence") == "lens_no_frames",
              {"interruption_row": slim_state(intr_row) if intr_row else None,
               "no_frame_row": slim_state(nofr_row) if nofr_row else None})
        check("stop: gap report classifies the stop window as lens no-frames, confirmed, with an honest label",
              gap_final is not None and gap_final.get("kind") == "no_source_frames"
              and gap_final.get("evidence") == "lens_no_frames"
              and gap_final.get("confidence") == "confirmed"
              and gap_final.get("label") in NO_FRAME_LABELS,
              slim_gap(gap_final or {}))
        check("stop: no gap span in the stop window is attributed to camera_offline_overlap",
              gap_final is not None and not gap_confused,
              {"gap_final": slim_gap(gap_final or {}), "confused_snapshot": gap_confused})
        check("stop: the other lens keeps indexing new segments",
              new_b is not None, {"new_segment": seg_brief(new_b) if new_b else None,
                                  "baseline_max_start_ms": base_b_max})

        stopped_snapshot = {
            "at_ms": now_ms(),
            "lens_a_states": [slim_state(r) for r in last_states_a if int(r.get("at_ms") or 0) >= t_stop - 15000],
            "lens_a_gap": slim_gap(gap_final or {}),
            "gap_snapshots": snapshots[-20:],
            "lens_b_new_segment": seg_brief(new_b) if new_b else None,
            "lens_a_new_segments_while_stopped": [seg_brief(s) for s in a_new_while_stopped],
        }
        rep["stopped"] = stopped_snapshot

        # verify the other lens' new segment is real media of the expected codec
        if new_b is not None:
            rng_b = range_probe(base, token, new_b.get("id"))
            pr_b = probe_segment(new_b, state.get("data"))
            check("stop: the other lens new segment is readable and probes as its own codec",
                  rng_b.get("status") == 206 and pr_b["ok"]
                  and (not codec_b or str(pr_b["ffprobe"].get("codec_name") or "").lower() == codec_b.lower()),
                  {"range": rng_b, "probe": pr_b, "expected_codec": codec_b})

        # ---------------- restart publisher A and prove a new codec session
        prestart_ids = {s.get("id") for s in segments(base, token, lens_a, win_from, now_ms() + 60000)[1]}
        t_start = now_ms()
        rep["window"]["publisher_restarted_at_ms"] = t_start
        code, _out, err, ms = docker("start", pub_a, timeout=30)
        timings["start_docker_ms"] = ms
        check("start: publisher container started again", code == 0 and running(pub_a) is True,
              {"docker_exit": code, "stderr": err[:200], "running": running(pub_a)})
        run_after = []
        first_frame = None
        new_a = None
        first_rec = None
        deadline = time.time() + args.start_timeout
        while time.time() < deadline:
            now = now_ms()
            _st, rows = lens_states(base, token, lens_a, t_stop - 2000, now + 1000)
            run_after = [r for r in rows if int(r.get("at_ms") or 0) >= t_start]
            if first_rec is None:
                cand = [r for r in run_after if r.get("state") == "recording"]
                if cand:
                    first_rec = cand[0]
                    obs.setdefault("recording", now)
            _tst, tl = timeline(base, token, lens_a, t0 - 3600000, now + 60000)
            lf = tl.get("last_frame_ms") if isinstance(tl, dict) else None
            if first_frame is None and lf is not None and int(lf) >= t_start:
                first_frame = int(lf)
                obs.setdefault("first_frame", now)
            _sst, segs_a = segments(base, token, lens_a, win_from, now + 60000)
            cands = [s for s in segs_a if s.get("id") not in prestart_ids and int(s.get("start_ms") or 0) >= t_start - 2000]
            if cands and new_a is None:
                new_a = cands[0]
                obs.setdefault("new_segment", now)
            if first_rec is not None and first_frame is not None and new_a is not None:
                break
            time.sleep(1.0)
        if run_after:
            timings["start_to_first_flowing_state_ms"] = int(run_after[0].get("at_ms") or 0) - t_start
            timings["start_to_first_flowing_state_observed_ms"] = obs.get("flowing_state", obs.get("recording", 0)) - t_start
        if first_rec is not None:
            timings["start_to_recording_state_ms"] = int(first_rec.get("at_ms") or 0) - t_start
            timings["start_to_recording_state_observed_ms"] = obs.get("recording", 0) - t_start
        if first_frame is not None:
            timings["start_to_first_frame_ms"] = first_frame - t_start
            timings["start_to_first_frame_observed_ms"] = obs.get("first_frame", 0) - t_start
        if new_a is not None:
            timings["start_to_new_segment_indexed_observed_ms"] = obs.get("new_segment", 0) - t_start
            timings["start_new_segment_start_offset_ms"] = int(new_a.get("start_ms") or 0) - t_start
            timings["start_new_segment_end_offset_ms"] = int(new_a.get("end_ms") or 0) - t_start

        check("start: restarted lens returns to a flowing state (stream_available/recording)",
              first_rec is not None and any(r.get("state") in FLOWING for r in run_after),
              {"rows_after_start": [slim_state(r) for r in run_after[:6]]})
        check("start: real frames flow again after the restart (timeline last_frame_ms past start)",
              first_frame is not None and first_frame >= t_start, {"last_frame_ms": first_frame, "t_start": t_start})
        check("start: a new closed segment is indexed for the restarted lens",
              new_a is not None and int(new_a.get("bytes") or 0) > 0,
              seg_brief(new_a) if new_a else "no new segment before timeout")

        # media + ffprobe + UI playback for the new segment
        start_media = {}
        if new_a is not None:
            rng = range_probe(base, token, new_a.get("id"))
            pr = probe_segment(new_a, state.get("data"))
            check("start: /media/{id} answers the Range request with 206 and bytes",
                  rng.get("status") == 206 and bool(rng.get("content_range")) and int(rng.get("bytes") or 0) > 0,
                  rng)
            check("start: ffprobe decodes the new segment as the lens codec and ffmpeg decodes a frame",
                  pr["ok"] and (not codec_a or str(pr["ffprobe"].get("codec_name") or "").lower() == codec_a.lower())
                  and int(pr["ffprobe"].get("width") or 0) > 0,
                  {"probe": pr, "expected_codec": codec_a})
            shot = os.path.join(args.shots, "continuity-start-%s.png" % new_a.get("id")) if args.shots else ""
            ui_a = ui_play(base, token, new_a, channel=args.channel, timeout=args.ui_timeout, shot=shot, chrome=args.chrome)
            timings["start_to_ui_ready_ms"] = (ui_a["first_ready_wall_ms"] - t_start) if ui_a.get("first_ready_wall_ms") else None
            timings["start_to_ui_playable_ms"] = (ui_a.get("wall_ms") - t_start) if ui_a.get("wall_ms") else None
            check("start: UI playback of the new segment is ready and currentTime advances by at least 1s",
                  bool(ui_a.get("ok")) and (ui_a.get("delta_s") or 0) >= 1.0,
                  {k: ui_a.get(k) for k in ("ok", "video", "first_current_time", "last_current_time", "delta_s", "exception")})
            check("start: UI playback fetched media with a real HTTP Range (206 + Content-Range)",
                  bool(ui_a.get("range_206")) and bool(ui_a.get("range_requested")),
                  {"media_responses": ui_a.get("media_responses"), "request_failures": ui_a.get("request_failures")})
            start_media = {"segment": seg_brief(new_a), "range": rng, "probe": pr, "ui": ui_a}
        rep["after_publisher_start"] = start_media

        # ---------------- app restart: persistence + resume
        pre_t = now_ms()
        pre_seg_ids = {s.get("id") for s in segments(base, token, lens_a, win_from, pre_t + 60000)[1]}
        _est, pre_events = events(base, token, lens_a, t0 - 600000, pre_t + 60000)
        pre_event_ids = {e.get("id") for e in pre_events}
        _pst, pre_states = lens_states(base, token, lens_a, t0 - 600000, pre_t + 1000)
        pre_state_keys = {(int(r.get("at_ms") or 0), r.get("state"), r.get("reason"), r.get("evidence")) for r in pre_states}
        has_fixture = bool(state.get("fixture"))
        if not pre_events:
            if has_fixture:
                check("app restart: target-fixture motion events exist before the restart", False, "0 events before restart")
            else:
                skipped.append({"name": "event persistence across app restart",
                                "reason": "lab was started without --target-fixture; no motion events are expected"})

        t_restart = now_ms()
        rep["window"]["app_restarted_at_ms"] = t_restart
        code, _out, err, ms = docker("restart", NVR, timeout=120)
        timings["restart_docker_ms"] = ms
        health_ms = None
        deadline = time.time() + args.restart_timeout
        while time.time() < deadline:
            hst, hb = api(base, "", "/api/health", timeout=3)
            if hst == 200 and isinstance(hb, dict) and hb.get("ok"):
                health_ms = now_ms() - t_restart
                break
            time.sleep(0.3)
        timings["restart_to_health_ms"] = health_ms
        check("app restart: NVR container restarts and becomes healthy", code == 0 and health_ms is not None,
              {"docker_exit": code, "stderr": err[:200], "health_ms": health_ms})
        if health_ms is None:
            rep["fatal"] = "NVR never became healthy after restart"
            return finish(1)
        token = login(base, args.user, password)

        # persistence: same rows/events/segments read back from SQLite
        _post_est, post_events = events(base, token, lens_a, t0 - 600000, t_restart + 60000)
        post_event_map = {e.get("id"): e for e in post_events}
        events_ok = all(i in post_event_map and post_event_map[i].get("start_ms") == e.get("start_ms")
                        for e in pre_events for i in [e.get("id")])
        if pre_events:
            check("app restart: all pre-restart motion events persist with the same start_ms",
                  events_ok, {"pre": len(pre_events), "post": len(post_events),
                              "missing": [i for i in pre_event_ids if i not in post_event_map][:5]})
        _post_pst, post_states = lens_states(base, token, lens_a, t0 - 600000, t_restart + 1000)
        post_keys = {(int(r.get("at_ms") or 0), r.get("state"), r.get("reason"), r.get("evidence")) for r in post_states
                     if int(r.get("at_ms") or 0) <= t_restart - 1000}
        missing_states = sorted(k for k in pre_state_keys if k not in post_keys)
        check("app restart: lens-state rows before the restart persist (SQLite)", not missing_states,
              {"pre_rows": len(pre_state_keys), "post_rows": len(post_keys), "missing": missing_states[:5]})
        _post_sst, post_segs = segments(base, token, lens_a, win_from, t_restart + 60000)
        post_seg_ids = {s.get("id") for s in post_segs}
        check("app restart: all pre-restart segments persist (SQLite)", pre_seg_ids.issubset(post_seg_ids),
              {"pre": len(pre_seg_ids), "post": len(post_seg_ids), "missing": list(pre_seg_ids - post_seg_ids)[:5]})
        # After recovery the stop gap is shorter than the 5 min merge window, so
        # the gaps API folds it into a covered span. What must survive an app
        # restart is the persisted lens-state row that carried the no-frame
        # evidence, and the gap query must not blame camera_offline_overlap.
        _pst2, stop_rows_after = lens_states(base, token, lens_a, t_stop - 5000, t_stop + 180000)
        persisted_nf = [r for r in stop_rows_after if r.get("state") == "no_source_frames"
                        and r.get("evidence") == "lens_no_frames"
                        and int(r.get("at_ms") or 0) >= t_stop]
        _gst, regap = lens_gaps(base, token, lens_a, t_stop - 180000, t_stop + 180000)
        overlap_after = [s for s in regap if s.get("kind") == "camera_offline_overlap"
                         and int(s.get("end_ms") or 0) >= t_stop and int(s.get("start_ms") or 0) <= t_stop + 180000]
        merged = not any(int(s.get("end_ms") or 0) >= t_stop + 30000
                         and int(s.get("start_ms") or 0) <= t_stop + 8000 for s in regap)
        check("app restart: the stop-window lens_no_frames state row persists (SQLite)",
              bool(persisted_nf), {"rows": [slim_state(r) for r in persisted_nf[:3]]})
        check("app restart: the gaps API does not attribute the stop window to camera_offline_overlap",
              not overlap_after, {"spans": [slim_gap(s) for s in regap], "merged": merged})
        rep["app_restart"] = {"before": {"at_ms": pre_t, "events": len(pre_events), "lens_a_state_rows": len(pre_state_keys),
                                         "lens_a_segments": len(pre_seg_ids)},
                              "memory_before": {"event_ids": sorted(pre_event_ids)[:40] if len(pre_event_ids) <= 40 else "see lens"},
                              "after": {"events": len(post_events), "lens_a_segments": len(post_segs)},
                              "gap_after_restart": {"persisted_no_source_frames_rows": [slim_state(r) for r in persisted_nf[:3]],
                                                    "gap_spans": [slim_gap(s) for s in regap],
                                                    "stop_gap_merged_after_recovery": merged}}

        # resume after the restart
        first_rec2 = None
        first_frame2 = None
        new_a2 = None
        run_after2 = []
        deadline = time.time() + args.restart_timeout
        while time.time() < deadline:
            now = now_ms()
            _st, rows = lens_states(base, token, lens_a, t_restart - 2000, now + 1000)
            run_after2 = [r for r in rows if int(r.get("at_ms") or 0) > t_restart]
            if first_rec2 is None:
                cand = [r for r in run_after2 if r.get("state") == "recording"]
                if cand:
                    first_rec2 = cand[0]
                    obs.setdefault("recording_after_restart", now)
            _tst, tl = timeline(base, token, lens_a, t0 - 3600000, now + 60000)
            lf = tl.get("last_frame_ms") if isinstance(tl, dict) else None
            if first_frame2 is None and lf is not None and int(lf) >= t_restart:
                first_frame2 = int(lf)
                obs.setdefault("first_frame_after_restart", now)
            _sst, segs_a = segments(base, token, lens_a, win_from, now + 60000)
            cands = [s for s in segs_a if s.get("id") not in pre_seg_ids and int(s.get("start_ms") or 0) >= t_restart - 2000]
            if cands and new_a2 is None:
                new_a2 = cands[0]
                obs.setdefault("new_segment_after_restart", now)
            if first_rec2 is not None and first_frame2 is not None and new_a2 is not None:
                break
            time.sleep(1.0)
        if run_after2:
            timings["restart_to_first_flowing_state_ms"] = int(run_after2[0].get("at_ms") or 0) - t_restart
        if first_rec2 is not None:
            timings["restart_to_recording_state_ms"] = int(first_rec2.get("at_ms") or 0) - t_restart
            timings["restart_to_recording_state_observed_ms"] = obs.get("recording_after_restart", 0) - t_restart
        if first_frame2 is not None:
            timings["restart_to_first_frame_ms"] = first_frame2 - t_restart
            timings["restart_to_first_frame_observed_ms"] = obs.get("first_frame_after_restart", 0) - t_restart
        if new_a2 is not None:
            timings["restart_to_new_segment_indexed_observed_ms"] = obs.get("new_segment_after_restart", 0) - t_restart
            timings["restart_new_segment_start_offset_ms"] = int(new_a2.get("start_ms") or 0) - t_restart
            timings["restart_new_segment_end_offset_ms"] = int(new_a2.get("end_ms") or 0) - t_restart

        check("app restart: recording resumes (recording state + frames past the restart)",
              first_rec2 is not None and first_frame2 is not None and first_frame2 >= t_restart,
              {"rows_after_restart": [slim_state(r) for r in run_after2[:6]], "last_frame_ms": first_frame2})
        check("app restart: a new closed segment is indexed after the restart",
              new_a2 is not None and int(new_a2.get("bytes") or 0) > 0,
              seg_brief(new_a2) if new_a2 else "no new segment after restart before timeout")
        restart_media = {}
        if new_a2 is not None:
            rng2 = range_probe(base, token, new_a2.get("id"))
            pr2 = probe_segment(new_a2, state.get("data"))
            check("app restart: new segment /media is readable and decodable (ffprobe, ffmpeg)",
                  rng2.get("status") == 206 and bool(rng2.get("content_range")) and pr2["ok"]
                  and (not codec_a or str(pr2["ffprobe"].get("codec_name") or "").lower() == codec_a.lower()),
                  {"range": rng2, "probe": pr2})
            shot2 = os.path.join(args.shots, "continuity-restart-%s.png" % new_a2.get("id")) if args.shots else ""
            ui_a2 = ui_play(base, token, new_a2, channel=args.channel, timeout=args.ui_timeout, shot=shot2, chrome=args.chrome)
            timings["restart_to_ui_ready_ms"] = (ui_a2["first_ready_wall_ms"] - t_restart) if ui_a2.get("first_ready_wall_ms") else None
            timings["restart_to_ui_playable_ms"] = (ui_a2.get("wall_ms") - t_restart) if ui_a2.get("wall_ms") else None
            check("app restart: UI playback resumes on the post-restart segment (currentTime advances >=1s)",
                  bool(ui_a2.get("ok")) and (ui_a2.get("delta_s") or 0) >= 1.0,
                  {k: ui_a2.get(k) for k in ("ok", "video", "first_current_time", "last_current_time", "delta_s", "exception")})
            check("app restart: UI playback media requests are real HTTP Range 206",
                  bool(ui_a2.get("range_206")) and bool(ui_a2.get("range_requested")),
                  {"media_responses": ui_a2.get("media_responses"), "request_failures": ui_a2.get("request_failures")})
            restart_media = {"segment": seg_brief(new_a2), "range": rng2, "probe": pr2, "ui": ui_a2}
        rep["after_app_restart"] = restart_media

        # ---------------- final state sequence and gap spans for the report
        end = now_ms()
        seq = {}
        spans_out = {}
        for tag, lens in (("a", lens_a), ("b", lens_b)):
            _st, rows = lens_states(base, token, lens, t0 - 60000, end + 1000, limit=1000)
            seq[tag] = [slim_state(r) for r in rows]
            _gst, gsp = lens_gaps(base, token, lens, t0 - 600000, end + 1)
            spans_out[tag] = [slim_gap(s) for s in gsp]
        rep["state_sequence"] = seq
        rep["gap_spans"] = spans_out
        rep["window"]["finished_at_ms"] = end
        rep.setdefault("denominators", {}).update({
            "state_rows_a": len(seq.get("a") or []), "state_rows_b": len(seq.get("b") or []),
            "gap_spans_a": len(spans_out.get("a") or []), "gap_spans_b": len(spans_out.get("b") or []),
            "segments_baseline_a": len(base_a), "segments_baseline_b": len(base_b),
            "events_before_restart": len(pre_events), "events_after_restart": len(post_events),
            "ui_media_requests_after_publisher_start": len((start_media.get("ui") or {}).get("media_responses") or []),
            "ui_media_requests_after_app_restart": len((restart_media.get("ui") or {}).get("media_responses") or []),
        })
        return finish()
    except Exception as e:  # noqa: BLE001 - a crash is a failed check, not a silent traceback
        rep["fatal"] = "exception: %r" % (e,)
        check("script completed without an exception", False, repr(e)[:300])
        return finish(1)
    finally:
        # Leave the lab as we found it: a publisher we stopped must be running again.
        if stopped_by_us and running(pub_a) is not True:
            docker("start", pub_a, timeout=30)


if __name__ == "__main__":
    sys.exit(main())
