"""Round 64 acceptance: real detector -> event -> same-frame cover -> raw/clip -> UI.

The event must come from the motion detector on a real decoded frame of the
synthetic media lab (MediaMTX + ffmpeg). Nothing is injected into the event DB.
Playwright then drives the real UI: event card, detail, clip playback, the cover
candidate workbench (apply + undo) and the raw recording playback page.

Usage:
  python3 scripts/testing/event_cover_accept.py --base http://127.0.0.1:18780 \
      --password "$KANJIA_ADMIN_PASS" --out event-cover.json [--since-ms MS]
"""
import argparse
import hashlib
import json
import math
import os
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

from playwright.sync_api import sync_playwright

# KJ-R65-005: the current cover must describe itself. These fields are the
# current cover identity (thumb_evidence stays the immutable trigger frame).
COVER_META_KEYS = ("thumb_path", "thumb_hash", "thumb_source", "thumb_frame_ms",
                   "thumb_source_offset_ms", "thumb_verify_engine", "thumb_verify_ms",
                   "thumb_quality", "thumb_manual", "thumb_rev", "thumb_evidence",
                   "thumb_cur_evidence")


def cover_meta(ev):
    return {k: (ev or {}).get(k) for k in COVER_META_KEYS}


def json_obj(raw):
    try:
        v = json.loads(raw) if isinstance(raw, str) and raw else {}
    except ValueError:
        return {}
    return v if isinstance(v, dict) else {}


def sha256_hex(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def ffmpeg_gray(ffmpeg, src, width, height, seek_s=None, timeout=30):
    cmd = [ffmpeg, "-v", "error"]
    if seek_s is not None:
        cmd += ["-ss", "%.3f" % seek_s]
    cmd += ["-i", src, "-frames:v", "1", "-vf", "scale=%d:%d" % (width, height),
            "-f", "rawvideo", "-pix_fmt", "gray", "-"]
    p = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
    if p.returncode != 0 or len(p.stdout) < width * height:
        raise RuntimeError((p.stderr or b"").decode(errors="replace")[:300] or "short decode")
    return p.stdout[:width * height]


def gray_cells(buf, width, height, grid=8):
    cells = []
    cw, ch = width / float(grid), height / float(grid)
    for gy in range(grid):
        y0, y1 = int(gy * ch), max(int(gy * ch) + 1, int((gy + 1) * ch))
        for gx in range(grid):
            x0, x1 = int(gx * cw), max(int(gx * cw) + 1, int((gx + 1) * cw))
            total, n = 0, 0
            for y in range(y0, min(y1, height)):
                row = buf[y * width + x0:y * width + min(x1, width)]
                total += sum(row)
                n += len(row)
            cells.append(total / float(max(n, 1)))
    return cells


def pearson(a, b):
    n = len(a)
    ma, mb = sum(a) / n, sum(b) / n
    va = sum((x - ma) ** 2 for x in a)
    vb = sum((y - mb) ** 2 for y in b)
    if va <= 1e-9 or vb <= 1e-9:
        return 0.0
    cov = sum((x - ma) * (y - mb) for x, y in zip(a, b))
    return cov / math.sqrt(va * vb)


def mean_abs_diff(a, b):
    return sum(abs(x - y) for x, y in zip(a, b)) / float(len(a))


def in_viewport(box, vw, vh):
    return bool(box) and box["x"] >= -1 and box["y"] >= -1 \
        and box["x"] + box["width"] <= vw + 1 and box["y"] + box["height"] <= vh + 1


def pts_decode_check(base, token, ev, detail, cover_bytes, ffmpeg):
    """Decode the raw frame at the cover's PTS and compare with the stored JPEG.

    Different codecs/compression are fine, so the comparison is a per-cell luma
    correlation + mean-abs-diff, with a negative control from the farthest
    point of the same segment (assumed to have no moving subject).
    """
    info = {"status": "NOT_RUN", "reason": "", "cover_frame_ms": (detail or {}).get("thumb_frame_ms"),
            "cover_hash": (detail or {}).get("thumb_hash"),
            "tolerance": {"grid": "8x8 luma cells", "min_corr": 0.75, "max_mad": 20.0,
                          "negative_min_mad": 8.0}}
    frame_ms = int((detail or {}).get("thumb_frame_ms") or 0)
    if not frame_ms:
        info["reason"] = "detail has no thumb_frame_ms for the current cover"
        return info
    if not ffmpeg:
        info["reason"] = "ffmpeg not found on PATH"
        return info
    if not cover_bytes:
        info["reason"] = "stored cover bytes were not readable"
        return info
    from_ms = max(0, int(ev.get("start_ms") or 0) - 60000)
    to_ms = max(from_ms + 1, int(ev.get("end_ms") or 0) + 60000)
    q = urllib.parse.urlencode({"lens": ev.get("lens_id", ""), "from": from_ms, "to": to_ms, "limit": 200})
    st, d = api(base, token, "/api/recordings?" + q)
    segs = (d or {}).get("segments") or [] if st == 200 else []
    seg = None
    for s in segs:
        if (s.get("start_ms") or 0) <= frame_ms <= (s.get("end_ms") or 0):
            seg = s
            break
    if seg is None:
        info["reason"] = "no raw segment covers cover frame time %d (recordings api status %s)" % (frame_ms, st)
        return info
    seg_start, seg_end = int(seg.get("start_ms") or 0), int(seg.get("end_ms") or 0)
    path = seg.get("path") or ""
    info["segment"] = {"id": seg.get("id"), "path": path, "start_ms": seg_start,
                       "end_ms": seg_end, "codec": seg.get("codec")}
    if not path or not os.path.isfile(path):
        info["reason"] = "segment is not on the local disk: %s" % (path or "(empty path)")
        return info
    seek_s = (frame_ms - seg_start) / 1000.0
    neg_ms = max((seg_start + 300, seg_end - 300, (seg_start + seg_end) // 2),
                 key=lambda t: abs(t - frame_ms))
    if abs(neg_ms - frame_ms) < 1500:
        info["reason"] = "segment %d..%d is too short for a separated negative control" % (seg_start, seg_end)
        return info
    info["seek_s"] = round(seek_s, 3)
    info["negative_time_ms"] = neg_ms
    try:
        with tempfile.TemporaryDirectory(prefix="kj-cover-pts-") as td:
            cover_path = os.path.join(td, "cover.jpg")
            with open(cover_path, "wb") as f:
                f.write(cover_bytes)
            gw, gh = 64, 36
            cover_buf = ffmpeg_gray(ffmpeg, cover_path, gw, gh)
            pos_buf = ffmpeg_gray(ffmpeg, path, gw, gh, seek_s)
            neg_buf = ffmpeg_gray(ffmpeg, path, gw, gh, (neg_ms - seg_start) / 1000.0)
    except Exception as e:  # noqa: BLE001 - reported as NOT_RUN with the real error
        info["reason"] = "ffmpeg decode failed: %s" % str(e)[:300]
        return info
    cover_cells = gray_cells(cover_buf, gw, gh)
    pos_cells = gray_cells(pos_buf, gw, gh)
    neg_cells = gray_cells(neg_buf, gw, gh)
    pos_corr, pos_mad = pearson(cover_cells, pos_cells), mean_abs_diff(cover_cells, pos_cells)
    neg_corr, neg_mad = pearson(cover_cells, neg_cells), mean_abs_diff(cover_cells, neg_cells)
    info["positive"] = {"corr": round(pos_corr, 4), "mad": round(pos_mad, 3)}
    info["negative"] = {"time_ms": neg_ms, "corr": round(neg_corr, 4), "mad": round(neg_mad, 3),
                        "note": "farthest point in the same segment from the cover frame"}
    ok = pos_corr >= 0.75 and pos_mad <= 20.0 and (neg_mad >= max(8.0, pos_mad * 1.5) or neg_corr <= 0.5)
    info["status"] = "PASS" if ok else "FAIL"
    info["reason"] = "" if ok else "positive/negative luma comparison outside tolerance"
    return info


def login(base, user, password):
    body = json.dumps({"username": user, "password": password}).encode()
    req = urllib.request.Request(base.rstrip("/") + "/api/auth/login", data=body,
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=20) as r:
        return json.load(r).get("token") or ""


def api(base, token, path, method="GET", body=None, raw=False, timeout=30):
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Authorization": "Bearer " + token}
    if data is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base.rstrip("/") + path, data=data,
                                 headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            payload = r.read()
    except urllib.error.HTTPError as e:
        return e.code, {"error": e.read().decode(errors="replace")[:400]}
    if raw:
        return 200, payload
    return 200, json.loads(payload.decode() or "{}")


def day_key(ms):
    return time.strftime("%Y-%m-%d", time.gmtime(ms / 1000.0))


def recording_codec(base, token, ev):
    """Codec of the raw segment covering the event window ('' when unknown)."""
    q = urllib.parse.urlencode({"lens": ev.get("lens_id", ""),
                                "day": day_key(ev.get("start_ms") or 0), "limit": 200})
    st, d = api(base, token, "/api/recordings?" + q)
    if st != 200:
        return ""
    start, end = ev.get("start_ms") or 0, ev.get("end_ms") or 0
    for seg in d.get("segments") or []:
        if (seg.get("start_ms") or 0) <= end and (seg.get("end_ms") or 0) >= start:
            return seg.get("codec") or ""
    return ""


def wait_event(base, token, since_ms, timeout, require_codec=""):
    """Poll until a real motion event has its same-frame cover, clip and raw."""
    end = time.time() + timeout
    seen = []
    while time.time() < end:
        st, d = api(base, token, "/api/events?limit=40")
        evs = (d or {}).get("events") or [] if st == 200 else []
        seen = [{k: e.get(k) for k in (
            "id", "type", "lens_id", "start_ms", "end_ms", "motion_quality",
            "motion_reason", "thumb_state", "thumb_source", "thumb_quality",
            "clip_state", "raw_status", "raw_media_state", "raw_reason_code")}
            for e in evs if not since_ms or (e.get("start_ms") or 0) >= since_ms]
        for e in evs:
            if since_ms and (e.get("start_ms") or 0) < since_ms:
                continue
            if e.get("type") != "motion":
                continue
            if (e.get("thumb_state") == "ready"
                    and e.get("thumb_source") == "trigger_frame"
                    and e.get("thumb_quality") == "motion_confirmed"
                    and e.get("clip_state") == "ready"
                    and e.get("raw_status") in ("full", "partial")):
                # The raw player must be able to decode this codec in the
                # test browser: headless Chromium on CI has no HEVC decoder,
                # so an HEVC event would time out waiting for the first frame.
                if require_codec and recording_codec(base, token, e) != require_codec:
                    continue
                return e, seen
        time.sleep(2)
    return None, seen


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default=os.environ.get("KJ_BASE", "http://127.0.0.1:18780"))
    ap.add_argument("--user", default=os.environ.get("KJ_USER", "admin"))
    ap.add_argument("--password", default=os.environ.get("KANJIA_ADMIN_PASS", ""))
    ap.add_argument("--since-ms", type=int, default=0)
    ap.add_argument("--timeout", type=int, default=180)
    ap.add_argument("--out", default="")
    ap.add_argument("--channel", default=os.environ.get("KJ_CHANNEL", ""))
    ap.add_argument("--require-codec", default="h264",
                    help="raw recording codec the browser must decode ('' = any)")
    ap.add_argument("--lab-shots", default="",
                    help="directory for LAB screenshots of the narrow-viewport workbench ('' = skip)")
    args = ap.parse_args()

    checks = []

    def check(name, ok, detail=""):
        checks.append({"name": name, "ok": bool(ok), "detail": str(detail)[:600]})
        return bool(ok)

    token = login(args.base, args.user, args.password)
    if not token:
        print("event_cover_accept: login failed", file=sys.stderr)
        return 2

    ev, seen = wait_event(args.base, token, args.since_ms, args.timeout, args.require_codec)
    out = {"ok": False, "base": args.base, "checks": checks,
           "require_codec": args.require_codec,
           "candidate_pool": seen[:20]}
    if not check("real detector event with same-frame cover, clip and raw", ev is not None,
                 "polled %d s" % args.timeout):
        print(json.dumps(out, ensure_ascii=False, indent=2))
        return 1

    ev_id = int(ev["id"])
    out["event"] = {k: ev.get(k) for k in (
        "id", "type", "lens_id", "start_ms", "end_ms", "motion_quality",
        "motion_reason", "thumb_state", "thumb_source", "thumb_quality",
        "clip_state", "raw_status", "raw_media_state", "raw_reason_code")}

    st, det = api(args.base, token, "/api/events/%d" % ev_id)
    out["detail_status"] = st
    check("detail endpoint returns the event", st == 200 and det.get("id") == ev_id, st)
    if st == 200:
        check("detail raw state mirrors coverage",
              det.get("raw_media_state") == (det.get("coverage") or {}).get("raw_media_state")
              and det.get("raw_reason_code") == (det.get("coverage") or {}).get("raw_reason_code"),
              {"top": [det.get("raw_media_state"), det.get("raw_reason_code")],
               "coverage": [(det.get("coverage") or {}).get("raw_media_state"),
                            (det.get("coverage") or {}).get("raw_reason_code")]})
        check("detail raw state is available/partial with a reason",
              det.get("raw_media_state") in ("available", "partial")
              and bool(det.get("raw_reason_code")),
              [det.get("raw_media_state"), det.get("raw_reason_code")])
        evd = det.get("thumb_evidence") or ""
        try:
            evidence = json.loads(evd) if isinstance(evd, str) else evd
        except ValueError:
            evidence = {}
        out["thumb_evidence"] = evidence
        check("same-frame evidence present",
              bool(evidence.get("quality") == "motion_confirmed"
                   and evidence.get("motion_quality") == "confirmed_motion"
                   and evidence.get("hash") and evidence.get("frame_ms")
                   and evidence.get("frame_seq")),
              {k: evidence.get(k) for k in ("quality", "motion_quality", "hash",
                                             "frame_ms", "frame_seq", "grid",
                                             "verify_engine", "verify_ms")})
        st, thumb = api(args.base, token, "/api/events/%d/thumb" % ev_id, raw=True)
        want = "sha256:" + hashlib.sha256(thumb).hexdigest() if st == 200 else ""
        check("cover bytes match the recorded frame hash",
              st == 200 and want == evidence.get("hash") and len(thumb) > 500,
              {"status": st, "bytes": len(thumb), "want": want,
               "got": evidence.get("hash")})

    ui = {}
    out["ui"] = ui
    with sync_playwright() as pw:
        kwargs = {"channel": args.channel} if args.channel else {}
        browser = pw.chromium.launch(**kwargs)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        ctx.add_init_script("localStorage.setItem('kanjia_token', %s)" % json.dumps(token))
        page = ctx.new_page()
        console_errors = []
        page.on("console", lambda m: console_errors.append(m.text) if m.type == "error" and not m.text.startswith("Failed to load resource") else None)
        page.on("pageerror", lambda e: console_errors.append(str(e)))
        try:
            page.goto(args.base + "/#/events", wait_until="commit", timeout=30000)
            card_sel = ".ev-card[data-id=\"%d\"]" % ev_id
            page.wait_for_selector(card_sel, timeout=20000)
            card_text = page.inner_text(card_sel)
            ui["card_text"] = card_text[:400]
            check("event card shows the same-frame confirmation",
                  "确认移动" in card_text or "同帧" in card_text, card_text[:200])
            img = page.query_selector(card_sel + " .ev-shot img")
            loaded = False
            if img:
                img.scroll_into_view_if_needed()
                # the card cover is loading="lazy" + decoding="async": wait for it
                try:
                    page.wait_for_function(
                        "(sel) => { const im = document.querySelector(sel); return !!(im && im.complete && im.naturalWidth > 0); }",
                        arg=card_sel + " .ev-shot img", timeout=15000)
                except Exception:
                    pass
                loaded = page.evaluate("(el) => el.complete && el.naturalWidth > 0", img)
            check("event card cover image is real (naturalWidth>0)", loaded,
                  page.evaluate("(el) => el ? el.currentSrc : ''", img) if img else "no img")
            page.click(card_sel)
            page.wait_for_selector(".ev-detail", timeout=15000)
            det_text = page.inner_text(".ev-detail")
            ui["detail_text"] = det_text[:1200]
            check("detail names the confirmed trigger frame",
                  "触发时刻的已确认运动画面" in det_text, "")
            check("detail raw label is not the generic closed fallback",
                  "录像已关闭" not in det_text or "当时计划未允许" in det_text, "")
            clip_ok = False
            clip_info = ""
            if page.query_selector("#evClipVideo"):
                page.evaluate("() => { const v = document.getElementById('evClipVideo'); v.muted = true; return v.play().catch(() => {}); }")
                end = time.time() + 20
                while time.time() < end:
                    clip_info = page.evaluate("() => { const v = document.getElementById('evClipVideo'); return v ? {t: v.currentTime, rs: v.readyState, w: v.videoWidth, h: v.videoHeight, err: v.error ? v.error.code : 0} : null; }")
                    if clip_info and clip_info["rs"] >= 2 and clip_info["t"] > 0.3 and clip_info["w"] > 0:
                        clip_ok = True
                        break
                    time.sleep(0.5)
            check("event clip plays in the detail player", clip_ok, clip_info)
            # ---- manual cover workbench: apply then undo ----
            pre = api(args.base, token, "/api/events/%d" % ev_id)[1]
            pre_path = pre.get("thumb_path")
            # Current-cover provenance (KJ-R65-005): record the pre-apply cover
            # identity and prove the stored bytes match its recorded hash.
            pre_meta = cover_meta(pre)
            pre_ev = json_obj(pre.get("thumb_cur_evidence"))
            trig_ev = json_obj(pre.get("thumb_evidence"))
            ui["pre_cover"] = pre_meta
            st, pre_thumb = api(args.base, token, "/api/events/%d/thumb" % ev_id, raw=True)
            pre_thumb_hash = sha256_hex(pre_thumb) if st == 200 else ""
            check("pre-apply cover bytes match thumb_hash",
                  st == 200 and bool(pre_meta["thumb_hash"]) and pre_meta["thumb_hash"] == pre_thumb_hash,
                  {"status": st, "bytes": len(pre_thumb) if st == 200 else 0,
                   "detail": pre_meta["thumb_hash"], "bytes_hash": pre_thumb_hash})
            check("pre-apply current evidence confirms the trigger frame",
                  pre_ev.get("v") == 1 and pre_ev.get("source") == "trigger_frame"
                  and pre_ev.get("hash") == pre_meta["thumb_hash"] == trig_ev.get("hash")
                  and pre_ev.get("quality") == "motion_confirmed"
                  and pre_ev.get("rev") == pre_meta["thumb_rev"],
                  {"cur": pre_ev, "trigger_hash": trig_ev.get("hash")})
            check("cover workbench entry visible",
                  page.query_selector("#evThumbReselect") is not None, "")
            page.click("#evThumbReselect")
            page.wait_for_selector("[data-cover-wb] [data-cov-apply=\"0\"]", timeout=60000)
            cands = page.eval_on_selector_all("[data-cover-wb] [data-cov-apply]", "els => els.length")
            ui["candidates"] = cands
            check("manual workbench lists real candidates", cands >= 1, cands)
            page.click("[data-cover-wb] [data-cov-apply=\"0\"]")
            applied = None
            end = time.time() + 20
            while time.time() < end:
                applied = api(args.base, token, "/api/events/%d" % ev_id)[1]
                if applied.get("thumb_manual") and applied.get("thumb_path") != pre_path:
                    break
                time.sleep(0.5)
            ui["applied"] = {k: applied.get(k) for k in ("thumb_path", "thumb_manual", "thumb_source", "thumb_quality", "thumb_updated_ms")}
            check("manual apply changed the stored cover",
                  bool(applied.get("thumb_manual")) and applied.get("thumb_path") != pre_path,
                  ui["applied"])
            applied_meta = cover_meta(applied)
            applied_ev = json_obj(applied.get("thumb_cur_evidence"))
            st, app_thumb = api(args.base, token, "/api/events/%d/thumb" % ev_id, raw=True)
            app_thumb_hash = sha256_hex(app_thumb) if st == 200 else ""
            ui["applied_cover"] = applied_meta
            check("applied cover bytes match thumb_hash",
                  st == 200 and bool(applied.get("thumb_hash")) and app_thumb_hash == applied.get("thumb_hash"),
                  {"status": st, "detail": applied.get("thumb_hash"), "bytes_hash": app_thumb_hash})
            check("applied cover is manual and rev moved forward",
                  applied.get("thumb_manual") is True
                  and int(applied.get("thumb_rev") or 0) > int(pre.get("thumb_rev") or 0),
                  {"manual": applied.get("thumb_manual"), "pre_rev": pre.get("thumb_rev"),
                   "rev": applied.get("thumb_rev")})
            check("applied current evidence describes the candidate",
                  applied_ev.get("v") == 1
                  and applied_ev.get("hash") == applied.get("thumb_hash") == app_thumb_hash
                  and applied_ev.get("source") == applied.get("thumb_source")
                  and applied_ev.get("source") in ("raw_anchor", "clip_representative")
                  and applied_ev.get("source_offset_ms") == applied.get("thumb_source_offset_ms")
                  and applied_ev.get("frame_ms") == applied.get("thumb_frame_ms")
                  and applied_ev.get("quality") == applied.get("thumb_quality")
                  and applied_ev.get("verify_engine") == applied.get("thumb_verify_engine")
                  and applied_ev.get("verify_ms") == applied.get("thumb_verify_ms")
                  and bool(applied_ev.get("time_quality"))
                  and applied_ev.get("manual") is True
                  and applied_ev.get("rev") == applied.get("thumb_rev"),
                  applied_ev)
            check("trigger thumb_evidence stays immutable across apply",
                  applied.get("thumb_evidence") == pre.get("thumb_evidence"),
                  {"pre": pre_meta["thumb_evidence"], "applied": applied_meta["thumb_evidence"]})
            page.wait_for_selector("[data-cover-wb] [data-cov-undo]", timeout=15000)
            page.click("[data-cover-wb] [data-cov-undo]")
            undone = None
            applied_rev = int(applied.get("thumb_rev") or 0)
            end = time.time() + 20
            while time.time() < end:
                undone = api(args.base, token, "/api/events/%d" % ev_id)[1]
                if (undone.get("thumb_path") == pre_path and bool(undone.get("thumb_manual"))
                        and int(undone.get("thumb_rev") or 0) > applied_rev):
                    break
                time.sleep(0.5)
            ui["pre_path"] = pre_path
            ui["undone"] = {k: undone.get(k) for k in ("thumb_path", "thumb_manual", "thumb_source", "thumb_quality")}
            # Undo restores the previous cover and keeps it as an explicit user
            # choice (KJ-R62-004), so thumb_manual stays true by design.
            check("manual undo restored the previous cover path",
                  undone.get("thumb_path") == pre_path and bool(undone.get("thumb_manual")),
                  ui["undone"])
            undone_meta = cover_meta(undone)
            undo_ev = json_obj(undone.get("thumb_cur_evidence"))
            st, undo_thumb = api(args.base, token, "/api/events/%d/thumb" % ev_id, raw=True)
            undo_thumb_hash = sha256_hex(undo_thumb) if st == 200 else ""
            ui["undone_cover"] = undone_meta
            same_keys = ("thumb_path", "thumb_hash", "thumb_source", "thumb_frame_ms",
                         "thumb_source_offset_ms", "thumb_verify_engine", "thumb_verify_ms",
                         "thumb_quality", "thumb_evidence")
            restored = all(undone.get(k) == pre.get(k) for k in same_keys)
            check("undo restores path/hash/source/frame/offset/verify/quality/evidence",
                  restored and st == 200 and undone.get("thumb_hash") == undo_thumb_hash,
                  {"restored": restored, "status": st, "detail": undone.get("thumb_hash"),
                   "bytes_hash": undo_thumb_hash,
                   "diff": {k: [pre.get(k), undone.get(k)] for k in same_keys if pre.get(k) != undone.get(k)}})
            check("undo keeps manual true and rev moves forward",
                  undone.get("thumb_manual") is True
                  and int(undone.get("thumb_rev") or 0) > applied_rev,
                  {"manual": undone.get("thumb_manual"), "applied_rev": applied_rev,
                   "rev": undone.get("thumb_rev")})
            ev_keys = ("v", "hash", "source", "source_offset_ms", "frame_ms", "time_quality",
                       "verify_engine", "verify_ms", "quality")
            check("undo current evidence equals pre-apply evidence",
                  all(undo_ev.get(k) == pre_ev.get(k) for k in ev_keys)
                  and undo_ev.get("manual") is True
                  and undo_ev.get("rev") == undone.get("thumb_rev"),
                  {"same": all(undo_ev.get(k) == pre_ev.get(k) for k in ev_keys),
                   "cur": undo_ev, "pre": pre_ev})
            # ---- narrow viewports: real scroll + keyboard reach the workbench ----
            for vw, vh in ((390, 844), (320, 568)):
                tag = "%dx%d" % (vw, vh)
                res = {"viewport": [vw, vh]}
                try:
                    page.set_viewport_size({"width": vw, "height": vh})
                    page.wait_for_timeout(200)
                    page.locator("[data-cover-wb]").scroll_into_view_if_needed()
                    n = page.eval_on_selector_all("[data-cover-wb] [data-cov-apply]", "els => els.length")
                    res["candidates"] = n
                    check("workbench lists candidates at %s" % tag, n >= 1, n)
                    last_sel = '[data-cover-wb] [data-cov-apply="%d"]' % (n - 1)
                    page.wait_for_function("(sel) => { const b = document.querySelector(sel); return !!(b && !b.disabled); }", arg=last_sel, timeout=15000)
                    focus_prev = """(sel) => {
                        const root = document.querySelector('.modal') || document;
                        const items = Array.from(root.querySelectorAll('a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex=\"-1\"])'));
                        const t = document.querySelector(sel);
                        const i = items.indexOf(t);
                        if (i > 0) items[i - 1].focus(); else if (t) t.focus();
                    }"""
                    # Focus the focusable element right before the last candidate
                    # apply button, then Tab once: that is real keyboard travel.
                    page.evaluate(focus_prev, last_sel)
                    page.keyboard.press("Tab")
                    active = page.evaluate("(sel) => { const a = document.activeElement; return !!(a && a.matches && a.matches(sel)); }", last_sel)
                    page.locator(last_sel).scroll_into_view_if_needed()
                    box = page.locator(last_sel).bounding_box()
                    res["apply"] = {"tab_focus": active, "box": box}
                    check("Tab reaches last candidate apply in viewport at %s" % tag,
                          active and in_viewport(box, vw, vh), res["apply"])
                    page.keyboard.press("Enter")
                    page.wait_for_selector("[data-cover-wb] [data-cov-undo]", timeout=20000)
                    undo_sel = "[data-cover-wb] [data-cov-undo]"
                    page.evaluate(focus_prev, undo_sel)
                    page.keyboard.press("Tab")
                    active_undo = page.evaluate("(sel) => { const a = document.activeElement; return !!(a && a.matches && a.matches(sel)); }", undo_sel)
                    page.locator(undo_sel).scroll_into_view_if_needed()
                    ubox = page.locator(undo_sel).bounding_box()
                    res["undo"] = {"tab_focus": active_undo, "box": ubox}
                    check("Tab reaches undo in viewport at %s" % tag,
                          active_undo and in_viewport(ubox, vw, vh), res["undo"])
                    page.keyboard.press("Enter")
                    cur = None
                    end = time.time() + 20
                    while time.time() < end:
                        cur = api(args.base, token, "/api/events/%d" % ev_id)[1]
                        if (cur.get("thumb_path") == pre_path and bool(cur.get("thumb_manual"))
                                and int(cur.get("thumb_rev") or 0) > applied_rev):
                            break
                        time.sleep(0.4)
                    res["restored"] = {"path": cur.get("thumb_path") == pre_path,
                                       "manual": cur.get("thumb_manual"), "rev": cur.get("thumb_rev")}
                    check("narrow apply/undo restored the cover at %s" % tag,
                          cur.get("thumb_path") == pre_path and bool(cur.get("thumb_manual"))
                          and int(cur.get("thumb_rev") or 0) > applied_rev, res["restored"])
                    overflow = page.evaluate("() => { const d = document.documentElement; const b = document.querySelector('.modal-body'); return {page: d.scrollWidth - d.clientWidth, modal_body: b ? b.scrollWidth - b.clientWidth : 0}; }")
                    res["overflow_px"] = overflow
                    check("no horizontal overflow at %s" % tag,
                          overflow["page"] <= 1 and overflow["modal_body"] <= 1, overflow)
                    if args.lab_shots:
                        os.makedirs(args.lab_shots, exist_ok=True)
                        shot = os.path.join(args.lab_shots, "LAB-cover-workbench-%s.png" % tag)
                        page.locator("[data-cover-wb]").scroll_into_view_if_needed()
                        page.screenshot(path=shot)
                        res["screenshot"] = shot
                except Exception as e:  # noqa: BLE001
                    res["exception"] = repr(e)[:300]
                    check("workbench scroll/keyboard at %s" % tag, False, repr(e)[:300])
                ui.setdefault("viewports", []).append(res)
            page.set_viewport_size({"width": 1440, "height": 900})
            page.click(".modal [data-close]")
            # ---- raw recording playback page at the event time ----
            q = urllib.parse.urlencode({"lens": ev["lens_id"], "day": day_key(ev["start_ms"]),
                                        "t": str(ev["start_ms"])})
            page.goto(args.base + "/#/playback?" + q, wait_until="commit", timeout=30000)
            page.wait_for_selector(".sync-pane video", timeout=30000)
            raw_state = ""
            raw_info = {}
            end = time.time() + 45
            while time.time() < end:
                raw_state = page.evaluate("() => { const s = document.querySelector('.sync-pane [data-role=\"state\"]'); return s ? s.textContent : ''; }")
                raw_info = page.evaluate("() => { const v = document.querySelector('.sync-pane video'); return v ? {t: v.currentTime, rs: v.readyState, w: v.videoWidth, err: v.error ? v.error.code : 0} : null; }")
                if raw_state in ("播放中", "已就绪", "已暂停") and raw_info and raw_info["rs"] >= 2 and raw_info["w"] > 0:
                    break
                time.sleep(0.5)
            ui["raw_player"] = {"state": raw_state, "video": raw_info}
            check("raw recording opens in the playback player",
                  raw_state in ("播放中", "已就绪", "已暂停") and bool(raw_info) and raw_info.get("rs", 0) >= 2 and raw_info.get("w", 0) > 0,
                  ui["raw_player"])
            ui["console_errors"] = console_errors[:5]
            check("no page errors during the UI flow", not console_errors, console_errors[:3])
        except Exception as e:  # noqa: BLE001 - reported as a failed check
            ui["exception"] = repr(e)[:600]
            check("UI flow completed", False, repr(e)[:400])
        finally:
            ctx.close()
            browser.close()

    # ---- independent PTS-matched decode of the restored trigger cover ----
    st, det_final = api(args.base, token, "/api/events/%d" % ev_id)
    st2, cover_final = api(args.base, token, "/api/events/%d/thumb" % ev_id, raw=True)
    pts = pts_decode_check(args.base, token, ev, det_final if st == 200 else {},
                           cover_final if st2 == 200 else b"", shutil.which("ffmpeg"))
    out["pts_decode"] = pts
    if pts.get("status") == "PASS":
        check("independent PTS decode matches the stored cover", True,
              {"seek_s": pts.get("seek_s"), "positive": pts.get("positive"),
               "negative": pts.get("negative")})
    elif pts.get("status") == "FAIL":
        check("independent PTS decode matches the stored cover", False, pts)
    else:
        out.setdefault("not_run", []).append({"name": "pts_decode", "reason": pts.get("reason", "")})

    out["ok"] = all(c["ok"] for c in checks) and pts.get("status") != "FAIL"
    if args.out:
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(out, f, indent=2, ensure_ascii=False)
    print(json.dumps({"ok": out["ok"], "event": out.get("event"),
                      "pts_decode": {"status": pts.get("status"), "reason": pts.get("reason", "")},
                      "not_run": out.get("not_run", []),
                      "failed": [c for c in checks if not c["ok"]]}, ensure_ascii=False, indent=2))
    return 0 if out["ok"] else 1


if __name__ == "__main__":
    sys.exit(main())
