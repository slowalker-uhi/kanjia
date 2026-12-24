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
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

from playwright.sync_api import sync_playwright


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
            page.wait_for_selector("[data-cover-wb] [data-cov-undo]", timeout=15000)
            page.click("[data-cover-wb] [data-cov-undo]")
            undone = None
            end = time.time() + 20
            while time.time() < end:
                undone = api(args.base, token, "/api/events/%d" % ev_id)[1]
                if undone.get("thumb_path") == pre_path and not undone.get("thumb_manual"):
                    break
                time.sleep(0.5)
            ui["pre_path"] = pre_path
            ui["undone"] = {k: undone.get(k) for k in ("thumb_path", "thumb_manual", "thumb_source", "thumb_quality")}
            # Undo restores the previous cover and keeps it as an explicit user
            # choice (KJ-R62-004), so thumb_manual stays true by design.
            check("manual undo restored the previous cover path",
                  undone.get("thumb_path") == pre_path and bool(undone.get("thumb_manual")),
                  ui["undone"])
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

    out["ok"] = all(c["ok"] for c in checks)
    if args.out:
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(out, f, indent=2, ensure_ascii=False)
    print(json.dumps({"ok": out["ok"], "event": out.get("event"),
                      "failed": [c for c in checks if not c["ok"]]}, ensure_ascii=False, indent=2))
    return 0 if out["ok"] else 1


if __name__ == "__main__":
    sys.exit(main())
