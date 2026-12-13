#!/usr/bin/env python3
"""Give a lab instance enough logical lenses to test the wall.

The media lab runs a small number of real publishers (cam1 H.264, cam2 HEVC). A
wall with six tiles does not need six physical cameras: it needs six *logical*
lenses, and that is what this script adds. The extra cameras point at the same
two RTSP paths, which is stated in every report so nobody reads six tiles as six
independent media sources.

Two of the added lenses are left with recording off on purpose: a `record=false`
lens must be watchable without ever starting the recorder, and that is cheapest
to prove in the same run.

Usage:
  python3 scripts/testing/lab_lenses.py --base http://127.0.0.1:18780 \
      --password "$KANJIA_ADMIN_PASS" --count 6 --view-only 2
"""
import argparse
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

PATHS = ("cam1", "cam2")


def api(base, path, method="GET", body=None, token=None, timeout=30):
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


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="http://127.0.0.1:18780")
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", ""))
    ap.add_argument("--count", type=int, default=6, help="total logical lenses wanted")
    ap.add_argument("--view-only", type=int, default=2, help="of the added ones, how many keep record=false")
    ap.add_argument("--rtsp-host", default="kj-rtsp")
    ap.add_argument("--out", default="")
    a = ap.parse_args()

    if not a.password:
        print("no admin password: pass --password or set KANJIA_ADMIN_PASS", file=sys.stderr)
        return 2

    st, tok = api(a.base, "/api/auth/login", "POST",
                  {"username": "admin", "password": a.password})
    token = tok.get("token") if isinstance(tok, dict) else None
    if not token:
        print("login failed: %s %s" % (st, tok), file=sys.stderr)
        return 1

    st, cams = api(a.base, "/api/cameras", token=token)
    cams = (cams or {}).get("cameras") or []
    existing = sum(len(c.get("lenses") or []) for c in cams)
    need = max(0, a.count - existing)
    have = {c.get("name") for c in cams}

    added = []
    for i in range(need):
        name = "lab-%d" % (len(cams) + i + 1)
        if name in have:
            continue
        path = PATHS[i % len(PATHS)]
        st, body = api(a.base, "/api/cameras", "POST", {
            "name": name,
            "source": "rtsp",
            "host": "rtsp://%s:8554/%s" % (a.rtsp_host, path),
        }, token=token)
        added.append({"name": name, "path": path, "status": st,
                      "ok": st in (200, 201)})

    # Recording off for the tail of the added lenses: a view-only lens that must
    # never start the recorder.
    st, cams = api(a.base, "/api/cameras", token=token)
    cams = (cams or {}).get("cameras") or []
    lenses = [l for c in cams for l in (c.get("lenses") or [])]
    turned_off = []
    for l in lenses[-a.view_only:] if a.view_only else []:
        lid = urllib.parse.quote(str(l.get("id")), safe="")
        st, body = api(a.base, "/api/lenses/" + lid, "PATCH",
                       {"record": False}, token=token)
        turned_off.append({"lens": l.get("id"), "status": st, "ok": st in (200, 204)})

    st, cams = api(a.base, "/api/cameras", token=token)
    cams = (cams or {}).get("cameras") or []
    lenses = [l for c in cams for l in (c.get("lenses") or [])]
    out = {
        "base": a.base,
        "cameras": len(cams),
        "lenses": len(lenses),
        "record_on": sum(1 for l in lenses if l.get("record")),
        "added": added,
        "view_only": turned_off,
        "note": "logical lenses over %d real synthetic publisher(s)" % len(PATHS),
    }
    if a.out:
        with open(a.out, "w", encoding="utf-8") as fh:
            json.dump(out, fh, ensure_ascii=False, indent=1)
    print(json.dumps({k: out[k] for k in ("cameras", "lenses", "record_on")}))
    bad = [x for x in added if not x["ok"]] + [x for x in turned_off if not x["ok"]]
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
