#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Shared event -> playback jump rules.

Ports bodyJumpInfo / preJumpInfo from internal/web/dist/assets/js/views/events.js
1:1 so acceptance scripts compute the exact target the UI would use. If the UI
rules change, change this file in the same edit; the tests assert parity.
"""

import time

BODY_LABEL = "从事件本体播放"
PRE_LABEL_FULL = "从已保存的前录播放"
PRE_LABEL_PARTIAL = "从已保存的前录播放（前录不完整）"
PRE_LABEL_UNKNOWN = "从已保存的前录播放（按可用区间）"
PRE_LABEL_PREFIX = "从已保存的前录播放"


def day_key(ms):
    """Same key as workspace.js dayKeyOf: local YYYY-MM-DD."""
    return time.strftime("%Y-%m-%d", time.localtime(float(ms) / 1000.0))


def num(v):
    """JS (Number(v) || 0) for the JSON shapes the API returns."""
    try:
        if v is None or v is False:
            return 0
        if isinstance(v, str):
            s = v.strip()
            if not s:
                return 0
            f = float(s)
        else:
            f = float(v)
        return int(f) if f == int(f) else f
    except (TypeError, ValueError):
        return 0


def coverage_of(e):
    """coverage only when present and not historical (events.js gate)."""
    cov = (e or {}).get("coverage")
    if isinstance(cov, dict) and not cov.get("historical"):
        return cov
    return None


def body_jump_info(e):
    cov = coverage_of(e)
    start = num((e or {}).get("start_ms"))
    if not cov or not start:
        return None
    end = max(start, num(e.get("end_ms")) or start)
    spans = cov.get("available_spans")
    at = 0
    if isinstance(spans, list):
        for sp in spans:
            try:
                a = num(sp[0]) if len(sp) >= 1 else 0
                b = num(sp[1]) if len(sp) >= 2 else 0
            except Exception:
                continue
            if start == end:
                # Zero-length event body (start_ms == end_ms): a point event.
                # A saved half-open span [a, b) covers the point when a <= start < b.
                if a <= start < b:
                    at = start
                    break
                continue
            x = max(a, start)
            y = min(b, end)
            if y > x and (not at or x < at):
                at = x
    elif cov.get("status") == "full":
        at = start
    if not at:
        return None
    return {"at": at, "label": BODY_LABEL}


def pre_jump_info(e):
    cov = coverage_of(e)
    if not cov:
        return None
    if not (num(cov.get("policy_pre_ms")) > 0):
        return None
    first_seen = num(cov.get("first_seen_ms")) or num((e or {}).get("first_seen_ms"))
    req_from = num(cov.get("required_from_ms"))
    frm = num(cov.get("pre_saved_from_ms"))
    total = num(cov.get("pre_saved_ms"))
    spans = cov.get("available_spans")
    if not frm and first_seen and req_from and isinstance(spans, list):
        for sp in spans:
            try:
                a = num(sp[0])
                b = num(sp[1])
            except Exception:
                continue
            x = max(a, req_from)
            y = min(b, first_seen)
            if y > x:
                if not frm or x < frm:
                    frm = x
                total += y - x
    if not frm or frm <= 0 or not total:
        return None
    if cov.get("anchor_quality") == "unavailable" or cov.get("pre_state") == "unknown":
        return {"at": frm, "label": PRE_LABEL_UNKNOWN, "mode": "partial",
                "why": "前录状态/锚点未知，只按已保存的可用区间跳转"}
    estimated = cov.get("anchor_quality") in ("estimated", "legacy")
    if cov.get("pre_state") == "satisfied" and frm <= req_from + 500:
        return {"at": frm, "label": PRE_LABEL_FULL, "mode": "full",
                "why": "跳到已保存的前录起点（按推算时间定位）" if estimated else "跳到已保存的前录起点"}
    return {"at": frm, "label": PRE_LABEL_PARTIAL, "mode": "partial",
            "why": "只跳到已保存的部分，前录不完整"}


def coverage_summary(e):
    raw = (e or {}).get("coverage")
    cov = raw if isinstance(raw, dict) else {}
    spans = cov.get("available_spans") if isinstance(cov.get("available_spans"), list) else []
    segs = cov.get("segments") if isinstance(cov.get("segments"), list) else []
    return {
        "status": cov.get("status") or "",
        "historical": bool(cov.get("historical")),
        "segments": len(segs),
        "available_spans": len(spans),
        "policy_pre_ms": num(cov.get("policy_pre_ms")),
        "policy_post_ms": num(cov.get("policy_post_ms")),
        "pre_saved_ms": num(cov.get("pre_saved_ms")),
        "pre_saved_from_ms": num(cov.get("pre_saved_from_ms")),
        "required_from_ms": num(cov.get("required_from_ms")),
        "required_to_ms": num(cov.get("required_to_ms")),
        "first_seen_ms": num(cov.get("first_seen_ms")),
        "pre_state": cov.get("pre_state") or "",
        "anchor_quality": cov.get("anchor_quality") or "",
        "recording_intent": cov.get("recording_intent") or "",
        "raw_media_state": cov.get("raw_media_state") or "",
        "raw_reason_code": cov.get("raw_reason_code") or "",
    }


def default_replay_info(e):
    """Same as events.js defaultReplayInfo (KJ-R74-007): the first saved moment
    inside the event body, else a confirmed pre-roll (shown explicitly), else None."""
    b = body_jump_info(e)
    if b:
        return {"kind": "body", "at": b["at"], "label": "回放", "detail_label": "去回放此刻", "why": "", "mode": ""}
    p = pre_jump_info(e)
    if p:
        return {"kind": "pre", "at": p["at"], "label": "前录回放", "detail_label": p["label"],
                "why": p.get("why", ""), "mode": p.get("mode", "")}
    return None


def card_replay_action(e):
    """Same as events.js cardReplayAction (KJ-R74-007)."""
    info = default_replay_info(e)
    if info:
        return {
            "act": "jump", "kind": info["kind"], "at": info["at"], "label": info["label"],
            "title": "从已保存的前录播放（事件本体没有已保存录像）" if info["kind"] == "pre"
            else "去回放此刻（事件本体内首个已保存时刻）",
        }
    clip = (e or {}).get("clip_state") in ("ready", "partial")
    return {
        "act": "play" if clip else "detail", "kind": "none", "at": 0,
        "label": "播放" if clip else "详情",
        "title": "打开详情播放短片" if clip else "打开事件详情",
    }


def jump_view(e):
    """What the detail footer would render, plus the expected target ms."""
    b = body_jump_info(e)
    p = pre_jump_info(e)
    d = default_replay_info(e)
    return {
        "has_body_button": bool(b),
        "has_pre_button": bool(p),
        "expected_body_at": b["at"] if b else 0,
        "expected_pre_at": p["at"] if p else 0,
        "body_label": b["label"] if b else "",
        "pre_label": p["label"] if p else "",
        "pre_mode": p.get("mode", "") if p else "",
        "default_kind": d["kind"] if d else "",
        "default_at": d["at"] if d else 0,
        "default_detail_label": d["detail_label"] if d else "",
        "card_action": card_replay_action(e),
    }


def is_jump_candidate(e):
    """Closed real event whose coverage carries readable recording evidence."""
    if (e or {}).get("raw_status") not in ("full", "partial"):
        return False
    cov = coverage_of(e)
    if not cov:
        return False
    spans = cov.get("available_spans") if isinstance(cov.get("available_spans"), list) else []
    segs = cov.get("segments") if isinstance(cov.get("segments"), list) else []
    return len(segs) > 0 or len(spans) > 0


GROUP_GAP_MS = 120000


def group_reps(events):
    """Events that own a card in the list (events.js group(), 1:1).

    events.js collapses consecutive same-lens / same-type / same-motion-quality
    events within 120 s into the first one; only that representative has a
    .ev-card[data-id], and clicking it opens the representative's detail.
    """
    out = []
    for e in events:
        prev = out[-1] if out else None
        if (prev and prev.get("lens_id") == e.get("lens_id")
                and (prev.get("type") or "") == (e.get("type") or "")
                and (prev.get("motion_quality") or "") == (e.get("motion_quality") or "")
                and abs(num(prev.get("start_ms")) - num(e.get("start_ms"))) <= GROUP_GAP_MS):
            continue
        out.append(e)
    return out


def button_text_ok(text, expected_label):
    """Accept the exact label or a suffixed variant (e.g. '从事件本体播放…')."""
    t = (text or "").strip()
    if not t:
        return False
    if expected_label == BODY_LABEL:
        return t.startswith(BODY_LABEL)
    if expected_label == PRE_LABEL_FULL or expected_label.startswith(PRE_LABEL_PREFIX):
        return t.startswith(PRE_LABEL_PREFIX)
    return t == expected_label


def jump_candidate_view(e):
    """Compact jump candidate row for events_lab_accept.py."""
    jv = jump_view(e)
    cs = coverage_summary(e)
    return {
        "id": e.get("id"),
        "lens": e.get("lens_id") or e.get("lens") or "",
        "type": e.get("type") or "",
        "start_ms": e.get("start_ms"),
        "end_ms": e.get("end_ms"),
        "raw_status": e.get("raw_status") or "",
        "raw_reason_code": e.get("raw_reason_code") or "",
        "coverage_status": cs["status"],
        "segments": cs["segments"],
        "has_body_button": jv["has_body_button"],
        "has_pre_button": jv["has_pre_button"],
        "expected_body_at": jv["expected_body_at"],
        "expected_pre_at": jv["expected_pre_at"],
        "body_label": jv["body_label"],
        "pre_label": jv["pre_label"],
        "coverage": cs,
    }
