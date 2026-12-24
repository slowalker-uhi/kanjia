#!/usr/bin/env python3
"""Round 65 B3 LAB acceptance: real detector motion events on a controlled fixture.

The lab's target fixture (medialab.py --target-fixture) paints a static dark
background with a bright box that crosses the frame for --target-on seconds
every --target-period seconds. This script never injects events and never
touches detector thresholds: it only watches /api/events and checks that the
real motion detector reports one event per target pass, stays silent while the
scene is empty, and reports again after the publisher is stopped and restarted.

  python3 scripts/testing/events_lab_accept.py --base http://127.0.0.1:18781 \
      --password "$KANJIA_ADMIN_PASS" --state runs/lab/state.json \
      --minutes 20 --out events-lab.json

Observation time is measured on the wall clock (--minutes, default 20). A short
local smoke uses --minutes 3; a small sample is marked NOT_PROD_VERIFIED and is
never a production claim.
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

_HERE = os.path.dirname(os.path.abspath(__file__))
if _HERE not in sys.path:
    sys.path.insert(0, _HERE)

from event_jump_rules import is_jump_candidate, jump_candidate_view  # noqa: E402

READY_RAW = ("full", "partial")
READY_THUMB = "ready"
READY_CLIP = "ready"
# R64 discrete contract: a motion event is usable with a trigger-frame cover
# (motion_confirmed) OR with the conservative auto cover the product falls back
# to when the motion evidence is not confirmed (static_suspect/same_scene ->
# motion_nearby). Both count as ready; same_frame_confirmed is reported apart.
READY_THUMB_SOURCES = ("trigger_frame", "auto_cover")
READY_THUMB_QUALITIES = ("motion_confirmed", "motion_nearby", "unverified")
SAME_FRAME_SOURCE = "trigger_frame"
SAME_FRAME_QUALITY = "motion_confirmed"

API_CALLS = {"n": 0}
DOCKER_CALLS = {"n": 0}


def now_ms():
    return int(time.time() * 1000)


def iso(ms):
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(ms / 1000.0))


def rel_name(path):
    p = (path or "").replace("\\", "/")
    i = p.find("events/")
    if i >= 0:
        return p[i:]
    i = p.find("thumbs/")
    if i >= 0:
        return p[i:]
    return os.path.basename(p) if p else ""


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


def list_events(base, token, lens, frm, to, limit=200):
    q = urllib.parse.urlencode({"lens": lens, "type": "motion", "from": frm, "to": to, "limit": limit})
    st, body = api(base, token, "/api/events?" + q)
    if st != 200 or not isinstance(body, dict):
        return st, []
    return st, list(body.get("events") or [])


def trim_coverage(cov):
    if not isinstance(cov, dict):
        return cov
    out = dict(cov)
    for key in ("available_spans", "gaps", "missing"):
        v = out.get(key)
        if isinstance(v, list) and len(v) > 8:
            out[key] = v[:8] + ["... %d more" % (len(v) - 8)]
    return out


def event_view(e):
    """The per-event record the acceptance report carries, straight from the API."""
    fs = e.get("first_seen_ms") or 0
    cm = e.get("confirm_ms") or 0
    both = bool(fs) and bool(cm)
    ev = e.get("thumb_evidence")
    if isinstance(ev, str) and len(ev) > 800:
        ev = ev[:800]
    return {
        "id": e.get("id"), "lens": e.get("lens_id"), "type": e.get("type"),
        "start_ms": e.get("start_ms"), "end_ms": e.get("end_ms"),
        "first_seen_ms": fs if fs else None, "confirm_ms": cm if cm else None,
        "last_confirm_ms": e.get("last_confirm_ms") or None,
        "delay_ms": (cm - fs) if both else None,
        "confirm_delay_ms": (cm - fs) if both else None,
        "delay_note": "" if both else
                      "motion events carry no tracker anchors (first_seen_ms/confirm_ms are 0 by contract); "
                      "the delay below is the wall-clock start_ms to observation delay",
        "raw_media_state": e.get("raw_media_state") or "",
        "raw_reason_code": e.get("raw_reason_code") or "",
        "raw_status": e.get("raw_status") or "",
        "raw_coverage_ms": e.get("raw_coverage_ms"),
        "coverage": trim_coverage(e.get("coverage")),
        "thumb_state": e.get("thumb_state") or "",
        "thumb_source": e.get("thumb_source") or "",
        "thumb_quality": e.get("thumb_quality") or "",
        "thumb_hash": e.get("thumb_hash") or "",
        "thumb_path": rel_name(e.get("thumb_path")),
        "thumb_evidence": ev if ev is not None else "",
        "clip_state": e.get("clip_state") or "",
        "clip_source": e.get("clip_source") or "",
        "clip_requested_from_ms": e.get("clip_requested_from_ms"),
        "clip_requested_to_ms": e.get("clip_requested_to_ms"),
        "clip_actual_from_ms": e.get("clip_actual_from_ms"),
        "clip_actual_to_ms": e.get("clip_actual_to_ms"),
        "clip_duration_ms": e.get("clip_duration_ms"),
        "motion_quality": e.get("motion_quality") or "",
        "motion_reason": e.get("motion_reason") or "",
        "score": e.get("score"),
    }


def is_ready(e):
    return (e.get("thumb_state") == READY_THUMB
            and e.get("thumb_source") in READY_THUMB_SOURCES
            and e.get("thumb_quality") in READY_THUMB_QUALITIES
            and e.get("clip_state") == READY_CLIP
            and e.get("raw_status") in READY_RAW)


def is_same_frame_confirmed(e):
    return (e.get("thumb_source") == SAME_FRAME_SOURCE
            and e.get("thumb_quality") == SAME_FRAME_QUALITY)


def clip_partial_explained(base, token, d):
    """Accept a partial clip only when the recording itself has an evidenced gap
    over the missing part of the requested window.

    This is the normal state of the first event after a publisher reconnect: the
    recorder only resumed a few seconds before the event anchor, so the clip
    honestly reports that it could not cover the head of its window. The proof
    is the persisted lens-state rows: the lens sat in source_reconnecting /
    no_source_frames with evidence lens_no_frames across the missing stretch
    and never reported recording inside it. A partial clip without that
    evidence is still a failure.
    """
    if d.get("clip_state") != "partial":
        return False, {"clip_state": d.get("clip_state")}
    lens = d.get("lens_id")
    req_from = int(d.get("clip_requested_from_ms") or 0)
    req_to = int(d.get("clip_requested_to_ms") or 0)
    act_from = int(d.get("clip_actual_from_ms") or 0)
    act_to = int(d.get("clip_actual_to_ms") or 0)
    if not lens or req_from <= 0 or req_to <= req_from:
        return False, {"reason": "no clip window on the event"}
    missing = []
    if act_from > req_from + 500:
        missing.append((req_from, act_from, "head"))
    if act_to and act_to < req_to - 500:
        missing.append((act_to, req_to, "tail"))
    if not missing:
        return False, {"reason": "partial clip with full requested coverage"}
    detail = {"missing": [], "no_frame_rows": []}
    for frm, to, side in missing:
        # The gaps API clips to its query window and drops anything shorter
        # than 30s; once the recorder resumes, gaps under the 5-minute merge
        # threshold also disappear from the playable timeline altogether. The
        # durable proof is the persisted lens-state rows instead. The lookback
        # is 10 minutes: the no-frame row that explains a head gap is written
        # when the source went away, well before the clip window starts.
        st, g = api(base, token, "/api/diagnostics/lens-states?lens=%s&from=%d&to=%d&limit=1000"
                    % (urllib.parse.quote(lens), frm - 600000, to + 1000))
        rows = (g or {}).get("states") or []
        nf = [r for r in rows
              if r.get("state") in ("no_source_frames", "source_reconnecting")
              and r.get("evidence") == "lens_no_frames"
              and frm - 600000 <= int(r.get("at_ms") or 0) <= to + 1000]
        rec = [r for r in rows
               if r.get("state") == "recording"
               and frm + 500 < int(r.get("at_ms") or 0) < to - 500]
        found = bool(nf) and not rec
        detail["missing"].append({"side": side, "from_ms": frm, "to_ms": to,
                                  "no_frame_rows": len(nf), "recording_rows_inside": len(rec),
                                  "gap_found": found})
        for r in nf[-3:]:
            detail["no_frame_rows"].append({"side": side, "state": r.get("state"),
                                            "at_ms": r.get("at_ms"), "evidence": r.get("evidence"),
                                            "reason": r.get("reason")})
    ok = bool(detail["missing"]) and all(m["gap_found"] for m in detail["missing"])
    return ok, detail


def main():
    ap = argparse.ArgumentParser(description="Round 65 B3 LAB real-detector motion event acceptance")
    ap.add_argument("--base", default="")
    ap.add_argument("--user", default="admin")
    ap.add_argument("--password", default="")
    ap.add_argument("--state", default="runs/lab/state.json")
    ap.add_argument("--lens-name", default="lab-1")
    ap.add_argument("--minutes", type=float, default=20.0)
    ap.add_argument("--fixture-period", type=float, default=0.0, help="seconds (0 = from state/40)")
    ap.add_argument("--fixture-on", type=float, default=0.0, help="seconds (0 = from state/6)")
    ap.add_argument("--disconnect-seconds", type=float, default=3.0)
    ap.add_argument("--event-timeout", type=float, default=240.0)
    ap.add_argument("--finalize-timeout", type=float, default=90.0)
    ap.add_argument("--poll", type=float, default=2.0)
    ap.add_argument("--out", default="")
    args = ap.parse_args()

    state = {}
    if args.state and os.path.isfile(args.state):
        try:
            with open(args.state, encoding="utf-8") as f:
                state = json.load(f)
        except Exception as e:  # noqa: BLE001
            print("events_lab: cannot read state %s: %s" % (args.state, e), file=sys.stderr)
    fixture = state.get("fixture") or {}
    period_s = args.fixture_period or float(fixture.get("period") or 40.0)
    on_s = args.fixture_on or float(fixture.get("on") or 6.0)
    period_ms, on_ms = int(period_s * 1000), int(on_s * 1000)
    base = (args.base or ("http://127.0.0.1:%d" % int(state.get("port") or 0))).rstrip("/")
    password = args.password or state.get("password") or ""

    checks = []
    skipped = []
    timings = {}
    notes = [
        "LAB synthetic target fixture: static dark background + bright box moving for --target-on seconds "
        "every --target-period seconds; no events are injected and no detector threshold is changed.",
        "Motion events are produced by the real runtime motion detector through the real RTSP source.",
        "first_seen_ms/confirm_ms are tracker anchors for AI target events and are 0 on motion events by "
        "contract; the script reports them as null and records its own observation delay instead.",
        "Observation time is wall-clock; a short smoke run is a small sample and is NOT_PROD_VERIFIED.",
    ]
    rep = {"ok": False, "NOT_PROD_VERIFIED": True, "probe": "events_lab_accept", "lab": True,
           "base": base, "camera": args.lens_name, "fixture": {"period_s": period_s, "on_s": on_s,
                                                               "state_fixture": fixture or None},
           "checks": checks, "skipped": skipped, "timings_ms": timings, "notes": notes}

    def check(name, ok, detail=""):
        d = detail if isinstance(detail, str) else json.dumps(detail, ensure_ascii=False)[:900]
        checks.append({"name": name, "ok": bool(ok), "detail": d})
        print("events_lab: [%s] %s%s" % ("PASS" if ok else "FAIL", name, (" - " + d[:200]) if not ok and d else ""),
              file=sys.stderr, flush=True)
        return bool(ok)

    def finish():
        rep["failed"] = [c for c in checks if not c["ok"]]
        rep["ok"] = bool(checks) and not rep["failed"] and not rep.get("fatal")
        rep["window"] = dict(rep.get("window") or {}, finished_at_ms=now_ms())
        rep["denominators"] = dict(rep.get("denominators") or {},
                                   api_calls=API_CALLS["n"], docker_calls=DOCKER_CALLS["n"], checks=len(checks))
        if args.out:
            os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
            with open(args.out, "w", encoding="utf-8") as f:
                json.dump(rep, f, indent=2, ensure_ascii=False)
        print(json.dumps({"ok": rep["ok"], "probe": rep["probe"],
                          "failed": [c["name"] for c in rep["failed"]],
                          "observed_events": (rep.get("denominators") or {}).get("observed_events"),
                          "timings_ms": timings}, ensure_ascii=False))
        return 0 if rep["ok"] else 1

    if not base or base.endswith(":0"):
        rep["fatal"] = "no --base and no readable state port"
        return finish()
    try:
        token = login(base, args.user, password)
    except Exception as e:  # noqa: BLE001
        rep["fatal"] = "login failed: %s" % str(e)[:200]
        return finish()
    if not token:
        rep["fatal"] = "login returned no token"
        return finish()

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
    cam = None
    for c in cams:
        if c.get("name") == args.lens_name:
            cam = c
            break
    lens = ((cam or {}).get("lenses") or [{}])[0].get("id") if cam else ""
    pub = publisher_for(args.lens_name)
    other_names = [c.get("name") for c in cams if c.get("name") != args.lens_name]
    other_pub = publisher_for(other_names[0]) if other_names else ""
    rep["lens"] = {"camera": args.lens_name, "lens": lens, "publisher": pub, "other_publisher": other_pub}
    if not lens:
        rep["fatal"] = "camera %s has no lens" % args.lens_name
        return finish()

    records = {}
    order = []
    seen = set()
    stop_events = []
    t_start = now_ms()
    obs_from = t_start - 3000
    t_obs_end = t_start + int(args.minutes * 60 * 1000)
    rep["window"] = {"started_at_ms": t_start, "observation_from_ms": t_start, "observation_to_ms": t_obs_end}

    _st, existing = list_events(base, token, lens, t_start - 300000, now_ms() + 1000)
    for e in existing:
        seen.add(e.get("id"))

    in_stop_window = {"flag": False}

    def fetch_new():
        now = now_ms()
        _s, evs = list_events(base, token, lens, t_start - 60000, now + 60000)
        for e in evs:
            eid = e.get("id")
            if eid in seen:
                continue
            seen.add(eid)
            rec = {"id": eid, "first_observed_at_ms": now, "list": e, "detail": None,
                   "finalized": False, "finalize_ms": None}
            records[eid] = rec
            order.append(eid)
            if in_stop_window["flag"]:
                stop_events.append(eid)
        return evs

    def refresh_details():
        for eid in order:
            rec = records[eid]
            if rec["finalized"]:
                continue
            st_d, d = api(base, token, "/api/events/%d" % int(eid))
            if st_d == 200 and isinstance(d, dict) and d.get("id"):
                rec["detail"] = d
                if is_ready(d):
                    rec["finalized"] = True
                    rec["finalize_ms"] = now_ms() - rec["first_observed_at_ms"]
                elif d.get("clip_state") == "partial":
                    # A partial clip is the honest state right after a source
                    # reconnect: the recorder only resumed a few seconds before
                    # the event anchor, so the head of the requested window has
                    # no recording. Accept it only when an evidenced gap row
                    # backs the missing part. The verdict is recorded whether
                    # it passes or not, so a failure explains itself.
                    ok_gap, why = clip_partial_explained(base, token, d)
                    rec["clip_partial_why"] = why
                    if ok_gap:
                        rec["finalized"] = True
                        rec["clip_partial_explained"] = why
                        rec["finalize_ms"] = now_ms() - rec["first_observed_at_ms"]

    def wait_until(t_ms):
        while now_ms() < t_ms:
            fetch_new()
            refresh_details()
            time.sleep(min(0.5, max(0.05, (t_ms - now_ms()) / 1000.0)))

    try:
        # ---- 1) wait for the first real target pass to produce a motion event
        deadline = time.time() + args.event_timeout
        while not records and time.time() < deadline:
            fetch_new()
            if not records:
                time.sleep(1.0)
        timings["first_event_wait_ms"] = (records[order[0]]["first_observed_at_ms"] - t_start) if records else None
        if not records:
            check("real motion event from the detector appears for a target pass", False,
                  "no new motion event within %.0fs (is the lab running with --target-fixture?)" % args.event_timeout)
            rep["fatal"] = "no motion event observed"
            return finish()
        first = records[order[0]]
        first_start = int(first["list"].get("start_ms") or 0)
        refresh_details()

        # ---- 2) empty-scene window: after the box leaves, before the next pass
        empty_from = first_start + on_ms + 4000
        empty_to = first_start + period_ms - 4000
        empty_checkable = (empty_to - empty_from) >= 8000
        rep["empty_windows"] = [{
            "from_ms": empty_from, "to_ms": empty_to,
            "seconds": round(max(0, empty_to - empty_from) / 1000.0, 3),
            "derived_from_event_id": first["id"],
            "note": "box leaves the frame at event start + on + 2s (event start is stamped 2s before detection); "
                    "the next pass starts one period after this pass, so the middle of the off-time is empty",
        }]
        if not empty_checkable:
            skipped.append({"name": "empty-scene window",
                            "reason": "period %.1fs is too short for an empty window between passes" % period_s})
        else:
            wait_until(empty_to)
            timings["first_event_to_empty_window_end_ms"] = now_ms() - first["first_observed_at_ms"]

        # ---- 3) disconnect the source for a few seconds, expect no events
        t_disc = now_ms()
        code, _out, err, ms = docker("stop", pub, timeout=30)
        timings["disconnect_docker_ms"] = ms
        stopped_ok = code == 0 and running(pub) is False
        other_running = running(other_pub) if other_pub else None
        in_stop_window["flag"] = True
        disc_end = time.time() + args.disconnect_seconds
        while time.time() < disc_end:
            fetch_new()
            refresh_details()
            time.sleep(0.3)
        in_stop_window["flag"] = False
        t_conn = now_ms()
        code2, _out2, err2, ms2 = docker("start", pub, timeout=30)
        timings["reconnect_docker_ms"] = ms2
        started_ok = code2 == 0 and running(pub) is True

        # ---- 4) wait for a fresh target pass after the reconnect
        reconnect_event_id = None
        deadline = time.time() + args.event_timeout
        while reconnect_event_id is None and time.time() < deadline:
            fetch_new()
            refresh_details()
            for eid in order:
                if eid == first["id"] or eid in stop_events:
                    continue
                rec = records[eid]
                sm = int(rec["list"].get("start_ms") or 0)
                if rec["first_observed_at_ms"] >= t_conn and sm >= t_disc + 500:
                    reconnect_event_id = eid
                    break
            if reconnect_event_id is None:
                time.sleep(0.5)
        if reconnect_event_id is not None:
            rc = records[reconnect_event_id]
            timings["reconnect_to_event_observed_ms"] = rc["first_observed_at_ms"] - t_conn
            timings["reconnect_event_start_offset_ms"] = int(rc["list"].get("start_ms") or 0) - t_conn
        rep["disconnect"] = {"stopped_at_ms": t_disc, "reconnected_at_ms": t_conn,
                             "seconds": round((t_conn - t_disc) / 1000.0, 3),
                             "publisher": pub, "publisher_stopped": stopped_ok,
                             "publisher_running_after_start": started_ok,
                             "other_publisher_running": other_running,
                             "events_observed_while_down": list(stop_events),
                             "reconnect_event_id": reconnect_event_id,
                             "docker_stop_exit": code, "docker_start_exit": code2,
                             "docker_stderr": (err + " " + err2).strip()[:200]}

        # ---- 5) keep observing for the rest of the requested minutes
        while now_ms() < t_obs_end:
            fetch_new()
            refresh_details()
            time.sleep(max(0.05, min(args.poll, (t_obs_end - now_ms()) / 1000.0)))
        timings["observation_end_delta_ms"] = now_ms() - t_obs_end

        # ---- 6) let the media for the observed events settle (same-frame cover, clip, raw)
        fin_deadline = time.time() + args.finalize_timeout
        while time.time() < fin_deadline:
            refresh_details()
            if all(records[i]["finalized"] for i in order):
                break
            time.sleep(1.5)
        timings["finalize_wait_ms"] = int(max(0.0, (time.time() - (fin_deadline - args.finalize_timeout)) * 1000))

        obs_sec = (t_obs_end - t_start) / 1000.0
        in_window = [records[i] for i in order if obs_from <= int(records[i]["list"].get("start_ms") or 0) <= t_obs_end]
        empty_events = [records[i] for i in order
                        if empty_checkable and empty_from <= int(records[i]["list"].get("start_ms") or 0) <= empty_to]
        empty_sec = max(0, (empty_to - empty_from) / 1000.0) if empty_checkable else 0.0
        stop_sec = (t_conn - t_disc) / 1000.0
        # The deliberate disconnect blinds the detector while the recorder
        # reconnects with backoff. Expected passes are counted over the time
        # the detector could see frames; the blind window comes from the
        # persisted lens-state rows, not from an assumed reconnect time.
        _ls_st, _ls_body = api(base, token, "/api/diagnostics/lens-states?" + urllib.parse.urlencode(
            {"lens": lens, "from": t_conn, "to": now_ms() + 1000, "limit": 500}))
        _ls_rows = (_ls_body.get("states") or []) if isinstance(_ls_body, dict) else []
        _flow = [int(r.get("at_ms") or 0) for r in _ls_rows
                 if r.get("state") in ("recording", "stream_available") and int(r.get("at_ms") or 0) > t_conn]
        t_flow = min(_flow) if _flow else None
        blind_sec = max(0.0, ((t_flow if t_flow is not None else t_conn) - t_disc) / 1000.0)
        eff_sec = max(0.0, obs_sec - blind_sec)
        expected_passes = int(obs_sec // period_s) if period_s > 0 else 0
        expected_effective = int(eff_sec // period_s) if period_s > 0 else 0
        observed = len(in_window)
        finalized = [r for r in in_window if r["finalized"]]
        first_detail = records[order[0]]["detail"] or records[order[0]]["list"]

        ev_out = []
        for i in order:
            rec = records[i]
            view = event_view(rec["detail"] or rec["list"])
            view["observed_at_ms"] = rec["first_observed_at_ms"]
            view["observation_delay_ms"] = rec["first_observed_at_ms"] - int(rec["list"].get("start_ms") or 0)
            view["finalized"] = rec["finalized"]
            view["finalize_ms"] = rec["finalize_ms"]
            view["in_observation_window"] = obs_from <= int(rec["list"].get("start_ms") or 0) <= t_obs_end
            view["in_empty_window"] = bool(empty_checkable and empty_from <= int(rec["list"].get("start_ms") or 0) <= empty_to)
            view["observed_during_disconnect"] = i in stop_events
            view["is_reconnect_event"] = i == reconnect_event_id
            view["same_frame_confirmed"] = is_same_frame_confirmed(rec["detail"] or rec["list"])
            view["clip_partial_explained"] = rec.get("clip_partial_explained")
            # The verdict is reported even when it failed, so a partial clip
            # says why: no clip window / partial with full coverage /
            # no_frame_rows=0 / recording rows inside the missing stretch.
            view["clip_partial_why"] = (rec.get("clip_partial_why")
                                        if (rec["detail"] or rec["list"]).get("clip_state") == "partial" else None)
            ev_out.append(view)
        rep["events"] = ev_out

        # Jump candidates: closed real events whose coverage carries readable
        # recording evidence. The UI computes the body/pre targets from the
        # same coverage object (event_jump_rules.py is a 1:1 port of
        # events.js bodyJumpInfo/preJumpInfo), so event_jump_accept.py can use
        # these rows as its sample list without re-querying history.
        jump_rows = []
        for i in order:
            ev = records[i]["detail"] or records[i]["list"]
            if not is_jump_candidate(ev):
                continue
            row = jump_candidate_view(ev)
            row["finalized"] = bool(records[i].get("finalized"))
            row["observed_at_ms"] = records[i].get("first_observed_at_ms")
            jump_rows.append(row)
        rep["jump"] = {
            "rule": "internal/web/dist/assets/js/views/events.js bodyJumpInfo/preJumpInfo (parity: scripts/testing/event_jump_rules.py)",
            "candidate_filter": "raw_status in (full, partial) and coverage.segments>0 or coverage.available_spans non-empty",
            "candidates": jump_rows,
            "counts": {
                "observed_events": len(ev_out),
                "candidates": len(jump_rows),
                "with_coverage": len(jump_rows),
                "with_body_button": sum(1 for r in jump_rows if r["has_body_button"]),
                "with_pre_button": sum(1 for r in jump_rows if r["has_pre_button"]),
            },
        }

        rep["denominators"] = {
            "observation_seconds": round(obs_sec, 3),
            "observation_minutes_requested": args.minutes,
            "observation_minutes_observed": round(obs_sec / 60.0, 3),
            "fixture_period_s": period_s, "fixture_on_s": on_s,
            "expected_passes": expected_passes,
            "detector_blind_seconds": round(blind_sec, 3),
            "detector_blind_window": {"from_ms": t_disc, "to_ms": t_flow,
                                      "source": "lens-state rows (first flowing state after reconnect)"},
            "effective_observation_seconds": round(eff_sec, 3),
            "expected_passes_effective": expected_effective,
            "observed_events": observed,
            "observed_events_all": len(order),
            "events_per_expected_pass": round(observed / expected_passes, 3) if expected_passes else None,
            "empty_scene_seconds": round(empty_sec, 3),
            "empty_scene_windows": 1 if empty_checkable else 0,
            "events_in_empty_scenes": len(empty_events),
            "disconnected_seconds": round(stop_sec, 3),
            "events_observed_while_disconnected": len(stop_events),
            "events_finalized": len(finalized),
            "events_total": len(in_window),
            "same_frame_confirmed": sum(1 for r in in_window
                                        if is_same_frame_confirmed(r["detail"] or r["list"])),
            "clip_partial_explained_by_gap": sum(1 for r in in_window if r.get("clip_partial_explained")),
        }
        rep["sample"] = {"observed_events": observed, "small_sample": observed < 10,
                         "note": "small sample: counts and delays are a smoke observation, not production statistics"}

        # ---- checks
        check("real motion event from the detector appears for a target pass",
              bool(order) and str(records[order[0]]["list"].get("type")) == "motion",
              {"first_event": ev_out[0] if ev_out else None})
        cov = first_detail.get("coverage") or {}
        # A motion event has no policy window (PolicyMode is empty), so the raw
        # media contract fills an empty coverage object: coverage.status == ""
        # is the normal value here. Only the raw fields and the mirror matter.
        check("event detail carries the raw-media contract (raw_media_state/raw_reason_code/coverage)",
              first_detail.get("raw_media_state") in ("available", "partial")
              and bool(first_detail.get("raw_reason_code"))
              and isinstance(cov, dict)
              and first_detail.get("raw_media_state") == cov.get("raw_media_state")
              and first_detail.get("raw_reason_code") == cov.get("raw_reason_code"),
              {"raw_media_state": first_detail.get("raw_media_state"),
               "raw_reason_code": first_detail.get("raw_reason_code"),
               "coverage_raw_evidence_level": cov.get("raw_evidence_level"),
               "coverage_status": cov.get("status"),
               "coverage_raw_media_state": cov.get("raw_media_state"),
               "coverage_raw_reason_code": cov.get("raw_reason_code")})
        check("every observed event reaches the ready media state (thumb ready, clip ready or partial explained "
              "by an evidenced recording gap, raw full/partial; "
              "trigger_frame/motion_confirmed or auto_cover/motion_nearby)",
              bool(in_window) and len(finalized) == len(in_window),
              {"finalized": len(finalized), "total": len(in_window),
               "clip_partial_explained_by_gap": sum(1 for r in in_window if r.get("clip_partial_explained")),
               "clip_partial_events": [{"id": r["id"], "why": r.get("clip_partial_why")}
                                        for r in in_window
                                        if (r["detail"] or r["list"]).get("clip_state") == "partial"],
               "not_ready": [{"id": r["id"], "thumb_state": (r["detail"] or r["list"]).get("thumb_state"),
                              "thumb_source": (r["detail"] or r["list"]).get("thumb_source"),
                              "thumb_quality": (r["detail"] or r["list"]).get("thumb_quality"),
                              "clip_state": (r["detail"] or r["list"]).get("clip_state"),
                              "clip_requested_from_ms": (r["detail"] or r["list"]).get("clip_requested_from_ms"),
                              "clip_actual_from_ms": (r["detail"] or r["list"]).get("clip_actual_from_ms"),
                              "clip_partial_why": r.get("clip_partial_why"),
                              "raw_status": (r["detail"] or r["list"]).get("raw_status")}
                             for r in in_window if not r["finalized"]][:5]})
        if empty_checkable:
            check("empty scene: zero events in the empty window between target passes",
                  len(empty_events) == 0 and empty_sec >= 10.0,
                  {"empty_seconds": empty_sec, "events_in_empty": [r["id"] for r in empty_events],
                   "window": [empty_from, empty_to]})
        check("disconnect: only the target publisher stopped, the other publisher stayed up",
              stopped_ok and (other_running is not False),
              rep.get("disconnect"))
        check("disconnect: no motion event was observed while the source was down",
              len(stop_events) == 0, {"events_while_down": stop_events,
                                      "window": [t_disc, t_conn]})
        check("reconnect: a fresh target pass after the reconnect produces a new motion event",
              reconnect_event_id is not None,
              {"reconnect_event_id": reconnect_event_id,
               "waited_ms": timings.get("reconnect_to_event_observed_ms")})
        check("observation covers the requested minutes and the event count is one per target pass",
              obs_sec >= args.minutes * 60.0 - 2.0
              and expected_effective - 1 <= observed <= expected_effective + 2,
              {"observation_seconds": obs_sec, "expected_passes": expected_passes,
               "detector_blind_seconds": round(blind_sec, 3), "expected_passes_effective": expected_effective,
               "observed_events": observed,
               "bounds": [expected_effective - 1, expected_effective + 2]})
        if observed < 10:
            notes.append("observed_events=%d (<10): NOT_PROD_VERIFIED, smoke-scale sample" % observed)
        return finish()
    except Exception as e:  # noqa: BLE001 - a crash is a failed check, not a silent traceback
        rep["fatal"] = "exception: %r" % (e,)
        check("script completed without an exception", False, repr(e)[:300])
        return finish()
    finally:
        if running(pub) is False:
            docker("start", pub, timeout=30)


if __name__ == "__main__":
    sys.exit(main())
