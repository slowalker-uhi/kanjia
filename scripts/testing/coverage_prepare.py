#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Prepare a real coverage event on an H.264 lab lens, then restore the lab.

The continuity job runs the media lab in its default continuous record mode:
its motion events carry no saved coverage window (coverage.status == ""), so
event_jump_accept.py --require-coverage has nothing to jump from. This helper
switches one recorded H.264 lens (the Playwright chromium in CI has no HEVC
decoder) to ai_targets with an explicit target policy, waits until the real
detector has produced an event with saved coverage, and records what it changed
so --restore can put the lab back.

Usage:
  coverage_prepare.py --base http://127.0.0.1:18780 --state runs/lab/state.json \
      --out coverage-prep.json
  coverage_prepare.py --base http://127.0.0.1:18780 --state runs/lab/state.json \
      --restore coverage-prep.json
"""
import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

POLICY = {"classes": ["person", "vehicle", "pet"], "pre_sec": 5, "post_sec": 10, "fallback": False}


def api(base, token, path, method="GET", body=None, timeout=30):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            raw = r.read().decode()
            return r.status, (json.loads(raw) if raw.strip()[:1] in ("{", "[") else raw)
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()[:400]
    except urllib.error.URLError as e:
        return 0, str(e)


def password_from_state(path):
    with open(path, "r", encoding="utf-8") as fh:
        d = json.load(fh)
    return str(d.get("password") or d.get("admin_password") or "")


def login(base, user, password):
    st, body = api(base, "", "/api/auth/login", method="POST",
                   body={"username": user, "password": password})
    if st != 200:
        return "", st
    return (body or {}).get("token") or "", st


def recorded_h264_lens(base, token):
    now = int(time.time() * 1000)
    frm = now - 6 * 3600 * 1000
    st, body = api(base, token, "/api/cameras")
    cams = (body or {}).get("cameras") or []
    seen = []
    for c in cams:
        for l in (c.get("lenses") or []):
            lid = str(l.get("id") or "")
            if not lid or not l.get("enabled") or not l.get("record"):
                continue
            qs = urllib.parse.urlencode({"lens": lid, "from": frm, "to": now, "limit": 200})
            st, seg = api(base, token, "/api/recordings?" + qs)
            segs = [s for s in ((seg or {}).get("segments") or []) if s.get("codec")]
            if not segs:
                seen.append({"lens": lid, "codec": "", "segments": 0})
                continue
            newest = max(segs, key=lambda s: int(s.get("start_ms") or 0))
            codec = str(newest.get("codec") or "").lower()
            seen.append({"lens": lid, "codec": codec, "segments": len(segs)})
            if codec in ("h264", "avc", "avc1"):
                return lid, seen
    return "", seen


def has_coverage(e):
    cov = e.get("coverage") or {}
    if cov.get("historical"):
        return False
    spans = cov.get("available_spans")
    if isinstance(spans, list) and spans:
        return True
    return cov.get("status") in ("full", "partial")


def wait_coverage_event(base, token, lens, seconds):
    deadline = time.time() + seconds
    polls = 0
    last_n = 0
    while time.time() < deadline:
        polls += 1
        to_ms = int(time.time() * 1000)
        frm = to_ms - 3600 * 1000
        q = urllib.parse.urlencode({"limit": 100, "lens": lens, "from": frm, "to": to_ms})
        st, body = api(base, token, "/api/events?" + q)
        evs = [e for e in ((body or {}).get("events") or [])
               if str(e.get("lens_id") or "") == lens]
        last_n = len(evs)
        cov = [e for e in evs if has_coverage(e)]
        if cov:
            cov.sort(key=lambda e: int(e.get("start_ms") or 0), reverse=True)
            e = cov[0]
            c = e.get("coverage") or {}
            return {"id": e.get("id"), "type": e.get("type"), "start_ms": e.get("start_ms"),
                    "end_ms": e.get("end_ms"), "coverage_status": c.get("status"),
                    "spans": len(c.get("available_spans") or []),
                    "raw_media_state": e.get("raw_media_state")}, polls, last_n
        time.sleep(5)
    return None, polls, last_n


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="http://127.0.0.1:18780")
    ap.add_argument("--state", default="", help="LAB state.json with the admin password")
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", ""))
    ap.add_argument("--user", default="admin")
    ap.add_argument("--wait", type=int, default=300)
    ap.add_argument("--out", default="")
    ap.add_argument("--restore", default="", help="coverage-prep.json written by a previous run")
    a = ap.parse_args()

    password = a.password
    if not password and a.state:
        password = password_from_state(a.state)
    if not password:
        print("coverage_prepare: no admin password", file=sys.stderr)
        return 2
    token, st = login(a.base, a.user, password)
    if not token:
        print("coverage_prepare: login failed (%s)" % st, file=sys.stderr)
        return 1

    if a.restore:
        prep = json.load(open(a.restore, "r", encoding="utf-8"))
        lens = prep.get("lens") or ""
        q = urllib.parse.quote(lens, safe="")
        out = {"restore": True, "lens": lens, "steps": {}}
        st, body = api(a.base, token, "/api/lenses/" + q, "PATCH",
                       {"record_mode": prep.get("prev_record_mode") or ""})
        out["steps"]["record_mode"] = {"status": st}
        st2, body2 = api(a.base, token, "/api/lenses/" + q + "/record-policy", "PUT",
                         {"policy": prep.get("prev_policy_raw")})
        out["steps"]["record_policy"] = {"status": st2}
        st3, pol = api(a.base, token, "/api/lenses/" + q + "/record-policy")
        out["after"] = {"mode": (pol or {}).get("mode") if isinstance(pol, dict) else None}
        out["ok"] = st in (200, 204) and st2 in (200, 204)
        if a.out:
            json.dump(out, open(a.out, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
        print(json.dumps({"restore": True, "lens": lens, "ok": out["ok"], "steps": out["steps"]},
                         ensure_ascii=False))
        return 0 if out["ok"] else 1

    lens, seen = recorded_h264_lens(a.base, token)
    if not lens:
        print(json.dumps({"ok": False, "error": "no recorded H.264 lens", "lenses": seen},
                         ensure_ascii=False))
        return 1
    q = urllib.parse.quote(lens, safe="")
    st, lens_body = api(a.base, token, "/api/lenses/" + q)
    prev_mode = ""
    if isinstance(lens_body, dict):
        prev_mode = str(lens_body.get("record_mode") or "")
        if not prev_mode and isinstance(lens_body.get("lens"), dict):
            prev_mode = str(lens_body["lens"].get("record_mode") or "")
    stp, pol = api(a.base, token, "/api/lenses/" + q + "/record-policy")
    prev_raw = None
    if isinstance(pol, dict) and (pol.get("policy") or {}).get("source") == "lens":
        prev_raw = (pol.get("policy") or {}).get("raw")
    prep = {"lens": lens, "prev_record_mode": prev_mode, "prev_policy_raw": prev_raw,
            "at": int(time.time() * 1000)}
    st1, b1 = api(a.base, token, "/api/lenses/" + q + "/record-policy", "PUT", {"policy": POLICY})
    st2, b2 = api(a.base, token, "/api/lenses/" + q, "PATCH", {"record_mode": "ai_targets"})
    prep["steps"] = {"record_policy": {"status": st1}, "record_mode": {"status": st2}}
    ev, polls, last_n = wait_coverage_event(a.base, token, lens, a.wait)
    prep["polls"] = polls
    prep["events_seen_last_poll"] = last_n
    prep["coverage_event"] = ev
    prep["ok"] = bool(ev) and st1 in (200, 204) and st2 in (200, 204)
    if a.out:
        json.dump(prep, open(a.out, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    print(json.dumps({"ok": prep["ok"], "lens": lens, "prev_record_mode": prev_mode,
                      "polls": polls, "coverage_event": ev},
                     ensure_ascii=False))
    return 0 if prep["ok"] else 1


if __name__ == "__main__":
    sys.exit(main())
