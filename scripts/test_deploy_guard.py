#!/usr/bin/env python3
"""Tests for the mode-aware recording checks in deploy_guard.py (KJ-R39-003, KJ-R40-003).

Run: py -3 scripts/test_deploy_guard.py   (or python3 -m unittest scripts.test_deploy_guard)
"""
import inspect
import io
import os
import sys
import unittest
import json

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from deploy_guard import (recording_verdicts, clip_verdicts, log_since_arg,  # noqa: E402
                          coverage_compute, coverage_rust_compare,
                          build_coverage_windows, build_coverage_cohort, coverage_compare,
                          COVERAGE_MAX_WINDOWS, COVERAGE_MAX_SEGMENTS, COVERAGE_MAX_INPUT_BYTES, COVERAGE_MAX_MISSING,
                          COVERAGE_MAX_GAP_DETAILS, coverage_api_check,
                          coverage_strict_equal, coverage_validate_input,
                          select_coverage_candidates, ONLINE_COVERAGE_FIELDS)

NOW = 1_800_000_000_000


def probe(lenses, lens_end=None, target=None, recent_targets=None, recent_segments=None):
    return {
        "should_record": lenses,
        "lens_last_end_ms": lens_end or {},
        "last_target_confirm_ms": target or {},
        "recent_targets": recent_targets or [],
        "recent_target_segments": recent_segments or [],
    }


def lens(lid="l1", record=1, enabled=1, mode=""):
    return {"lens": lid, "camera": "cam", "record": record, "enabled": enabled,
            "detect": 1, "record_mode": mode, "settings": ""}


def by_name(rows, name):
    return [r for r in rows if r[0] == name][0]


def ai_ready(**kw):
    base = {"effective": "ai_targets", "applied": "ai_targets", "ai_healthy": True,
            "fallback": False, "motion_ready": True, "policy_revision": 1,
            "applied_policy_revision": 1}
    base.update(kw)
    return base


def idle_rec(**kw):
    base = {"buf_ms": 10_500, "src_last_ms": NOW - 1_000, "armed": False}
    base.update(kw)
    return base


class ContinuousMode(unittest.TestCase):
    def test_fresh_segment_passes(self):
        rows = recording_verdicts(
            probe([lens(mode="continuous")], {"l1": NOW - 60_000}),
            {"l1": {"effective": "continuous", "applied": "continuous"}}, {}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertFalse(warn)

    def test_stale_segment_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="continuous")], {"l1": NOW - 20 * 60_000}),
            {"l1": {"effective": "continuous", "applied": "continuous"}}, {}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)

    def test_open_fresh_video_passes(self):
        rows = recording_verdicts(
            probe([lens(mode="continuous")], {"l1": NOW - 20 * 60_000}),
            {"l1": {"effective": "continuous", "applied": "continuous"}},
            {"l1": {"open": True, "last_video_ms": NOW - 1_000}}, [], "continuous", NOW, True)
        self.assertTrue(by_name(rows, "lens l1 is recording")[1])

    def test_global_mode_applies_when_lens_empty(self):
        rows = recording_verdicts(
            probe([lens(mode="")], {"l1": NOW - 60_000}),
            {}, {}, [], "continuous", NOW, False)
        self.assertTrue(by_name(rows, "lens l1 is recording")[1])

    def test_stale_fails_even_without_runtime(self):
        rows = recording_verdicts(
            probe([lens(mode="continuous")], {"l1": NOW - 30 * 60_000}),
            {}, {}, [], "continuous", NOW, False)
        self.assertFalse(by_name(rows, "lens l1 is recording")[1])


class AITargetsMode(unittest.TestCase):
    def modes(self, **kw):
        return {"l1": ai_ready(**kw)}

    def test_idle_healthy_prebuffered_passes_idle(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(), {"l1": idle_rec()}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("PASS_IDLE", value)
        self.assertFalse(warn)

    def test_idle_without_prebuffer_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(), {"l1": idle_rec(buf_ms=0)}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("pre-buffer", value)

    def test_insufficient_prebuffer_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(), {"l1": idle_rec(buf_ms=2_000)}, [], "continuous", NOW, True,
            global_pre_sec=5, uptime_s=600)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("pre-buffer", value)

    def test_warming_up_prebuffer_passes(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(), {"l1": idle_rec(buf_ms=1_000)}, [], "continuous", NOW, True,
            global_pre_sec=5, uptime_s=5)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("PASS_IDLE", value)

    def test_stale_source_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(), {"l1": idle_rec(src_last_ms=NOW - 30_000)}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("stale", value)

    def test_applied_mode_mismatch_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(applied="continuous"), {"l1": idle_rec()}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("applied", value)

    def test_policy_revision_mismatch_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(policy_revision=3, applied_policy_revision=2),
            {"l1": idle_rec()}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("policy revision", value)

    def test_unhealthy_without_fallback_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            self.modes(ai_healthy=False, ai_reason="no_frames"),
            {"l1": idle_rec()}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("no_frames", value)

    def test_fallback_reports_fallback(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            self.modes(ai_healthy=False, ai_reason="inference_error",
                       effective="motion", applied="motion", fallback=True),
            {"l1": {}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("FALLBACK", value)
        self.assertTrue(warn)

    def test_fallback_without_motion_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            self.modes(ai_healthy=False, ai_reason="inference_error",
                       effective="motion", applied="motion", fallback=True, motion_ready=False),
            {"l1": {}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("motion detection unavailable", value)

    def test_target_fail_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            self.modes(), {"l1": idle_rec(target_fail="write_error")}, [],
            "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("write_error", value)

    def test_recent_target_without_covering_segment_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 20 * 60_000},
                  recent_targets=[{"lens": "l1", "first_seen": NOW - 30_000,
                                   "last_confirm": NOW - 15_000, "pre": 5_000, "post": 10_000}]),
            self.modes(), {"l1": idle_rec()}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("not fully covered", value)

    def test_recent_target_with_covering_segment_is_fine(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 5_000},
                  recent_targets=[{"lens": "l1", "first_seen": NOW - 30_000,
                                   "last_confirm": NOW - 15_000, "pre": 5_000, "post": 10_000}],
                  recent_segments=[{"lens": "l1", "start_ms": NOW - 36_000, "end_ms": NOW - 1_000}]),
            self.modes(), {"l1": idle_rec()}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)

    def test_recent_target_window_started_before_container_is_skipped(self):
        # A deploy restart stops the old recorder mid-window; the new process
        # cannot cover frames that predate its own start.
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 20 * 60_000},
                  recent_targets=[{"lens": "l1", "first_seen": NOW - 40_000,
                                   "last_confirm": NOW - 30_000, "pre": 5_000, "post": 10_000}]),
            self.modes(), {"l1": idle_rec()}, [], "continuous", NOW, True, uptime_s=30)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("PASS_IDLE", value)

    def test_recent_target_window_after_container_start_still_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 20 * 60_000},
                  recent_targets=[{"lens": "l1", "first_seen": NOW - 30_000,
                                   "last_confirm": NOW - 15_000, "pre": 5_000, "post": 10_000}]),
            self.modes(), {"l1": idle_rec()}, [], "continuous", NOW, True, uptime_s=120)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("not fully covered", value)

    def test_open_segment_fresh_video_passes(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 20 * 60_000}),
            self.modes(),
            {"l1": {"open": True, "last_video_ms": NOW - 2_000, "buf_ms": 9_000}},
            [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("open segment", value)

    def test_open_segment_stalled_video_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 20 * 60_000}),
            self.modes(),
            {"l1": {"open": True, "last_video_ms": NOW - 120_000, "buf_ms": 9_000}},
            [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("open segment", value)

    def test_runtime_unavailable_idle_reports_unknown(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            {}, {}, [], "ai_targets", NOW, False)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertTrue(warn)
        self.assertIn("UNKNOWN", value)


class MotionMode(unittest.TestCase):
    def test_idle_motion_ready_passes_idle(self):
        rows = recording_verdicts(
            probe([lens(mode="motion")], {"l1": NOW - 30 * 60_000}),
            {"l1": {"effective": "motion", "applied": "motion", "motion_ready": True,
                    "ai_healthy": False}},
            {"l1": {}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("PASS_IDLE", value)

    def test_motion_unavailable_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="motion")], {}),
            {"l1": {"effective": "motion", "applied": "motion", "motion_ready": False}},
            {"l1": {}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)


class PolicyAndAlerts(unittest.TestCase):
    def test_schedule_paused_not_applicable(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            {"l1": {"effective": "ai_targets", "schedule_paused": True}},
            {"l1": {}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("NOT_APPLICABLE", value)

    def test_disabled_lenses_skipped(self):
        rows = recording_verdicts(
            probe([lens("l1", record=0, mode="ai_targets"),
                   lens("l2", enabled=0, mode="ai_targets")], {}),
            {}, {}, [], "ai_targets", NOW, True)
        self.assertEqual([r[0] for r in rows if r[0].startswith("lens ")], [])
        self.assertTrue(by_name(rows, "recording is advancing")[1])

    def test_open_recording_alert_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            {"l1": ai_ready()},
            {"l1": idle_rec()},
            [{"kind": "record_gap", "subject": "l1"}], "ai_targets", NOW, True)
        name, ok, value, warn = by_name(rows, "no open recording alerts")
        self.assertFalse(ok, value)
        self.assertIn("record_gap", value)

    def test_camera_offline_alert_does_not_fail_recording_check(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            {"l1": ai_ready()},
            {"l1": idle_rec()},
            [{"kind": "camera_offline", "subject": "cam"}], "ai_targets", NOW, True)
        name, ok, value, warn = by_name(rows, "no open recording alerts")
        self.assertTrue(ok, value)


class ClipChecks(unittest.TestCase):
    def test_no_clip_usage_is_unknown_warn(self):
        rows = clip_verdicts(None)
        name, ok, value, warn = by_name(rows, "event clip usage")
        self.assertIn("UNKNOWN", value)
        self.assertTrue(warn)

    def test_healthy_clip_usage_passes(self):
        rows = clip_verdicts({"total": 12, "bytes": 15728640, "pending": 2, "failed": 0,
                              "bytes_24h": 6553600})
        self.assertTrue(all(ok for _, ok, _, _ in rows))
        self.assertFalse(any(warn for *_, warn in rows))

    def test_clip_failures_warn_and_queue_warns_when_long(self):
        rows = clip_verdicts({"total": 500, "bytes": 0, "pending": 250, "failed": 3,
                              "bytes_24h": 0})
        name, ok, value, warn = by_name(rows, "event clip failures")
        self.assertFalse(ok)
        self.assertTrue(warn)
        self.assertIn("failed=3", value)
        name, ok, value, warn = by_name(rows, "event clip queue")
        self.assertFalse(ok)
        self.assertTrue(warn)

    def test_historical_recoverable_failures_are_split_from_hard(self):
        rows = clip_verdicts({"total": 20136, "bytes": 0, "pending": 0, "failed": 139,
                              "recoverable": 139, "bytes_24h": 0})
        name, ok, value, warn = by_name(rows, "event clip failures")
        self.assertTrue(ok, value)
        self.assertFalse(warn)
        self.assertIn("hard=0", value)
        self.assertIn("recoverable=139", value)
        self.assertIn("total_failed=139", value)
        name, ok, value, warn = by_name(rows, "event clip recoverable")
        self.assertFalse(ok)
        self.assertTrue(warn)
        self.assertIn("recoverable=139", value)

    def test_hard_failure_still_warns(self):
        rows = clip_verdicts({"total": 10, "bytes": 0, "pending": 0, "failed": 5,
                              "recoverable": 2, "bytes_24h": 0})
        name, ok, value, warn = by_name(rows, "event clip failures")
        self.assertFalse(ok)
        self.assertTrue(warn)
        self.assertIn("hard=3", value)


class LogSinceArg(unittest.TestCase):
    def test_container_start_time_truncated_to_seconds(self):
        self.assertEqual(log_since_arg("2026-12-20T03:06:04.610603946Z"), "2026-12-20T03:06:04Z")

    def test_empty_start_time_falls_back(self):
        self.assertEqual(log_since_arg(""), "10m")


class CoverageContract(unittest.TestCase):
    """Shared golden cases with Go covcontract and Rust timeline (KJ-R54-002)."""

    def modes(self, **kw):
        return {"l1": ai_ready(**kw)}

    def test_shared_golden_fixtures(self):
        path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..",
                            "testdata", "coverage", "cases.tsv")
        with open(path, encoding="utf-8") as fh:
            lines = fh.read().replace("\r\n", "\n").split("\n")
        checked = 0

        def parse_intervals(s):
            if s == "-" or not s:
                return []
            return [tuple(int(x) for x in part.split(":")) for part in s.split(";")]

        for line in lines[1:]:
            if line.startswith("#") or not line.strip():
                continue
            f = line.split("\t")
            self.assertEqual(len(f), 19, line)
            r = coverage_compute(
                int(f[1]), int(f[2]), parse_intervals(f[8]),
                open_start_ms=int(f[5]), open_last_video_ms=int(f[6]),
                open_fresh=f[7] == "1", now_ms=int(f[3]), pre_ms=int(f[4]))
            name = f[0]
            self.assertEqual(r["status"], f[9], name + " status")
            self.assertEqual(r["covered_ms"], int(f[10]), name + " covered")
            spans = ";".join("%d:%d" % s for s in r["spans"]) if r["spans"] else "-"
            self.assertEqual(spans, f[11], name + " spans")
            missing = ";".join("%d:%d" % s for s in r["missing"]) if r["missing"] else "-"
            self.assertEqual(missing, f[12], name + " missing")
            self.assertEqual(r["pending_tail_ms"], int(f[13]), name + " pending")
            self.assertEqual(r["unrecoverable_ms"], int(f[14]), name + " unrecoverable")
            self.assertEqual(r["pre_missing_ms"], int(f[15]), name + " preMissing")
            self.assertEqual(r["pre_pending_ms"], int(f[17]), name + " prePending")
            self.assertEqual(r["pre_state"], f[18], name + " preState")
            self.assertEqual("1" if r["pre_ok"] else "0", f[16], name + " preOK")
            checked += 1
        self.assertEqual(checked, 17)

    def test_open_writer_never_hides_unrecoverable_prefix(self):
        r = coverage_compute(0, 10000, [(6000, 8000)], open_start_ms=8000,
                             open_last_video_ms=9500, open_fresh=True, now_ms=5000)
        self.assertEqual(r["status"], "partial")
        self.assertEqual(r["unrecoverable_ms"], 6000)
        self.assertEqual(r["pending_tail_ms"], 2000)

    def test_guard_fails_prefix_gap_even_with_fresh_open_tail(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 20 * 60_000},
                  recent_targets=[{"lens": "l1", "first_seen": NOW - 30_000,
                                   "last_confirm": NOW - 10_000, "pre": 5_000, "post": 10_000}],
                  recent_segments=[{"lens": "l1", "start_ms": NOW - 24_000, "end_ms": NOW - 10_000,
                                    "closed": 1, "error": ""}]),
            self.modes(),
            {"l1": idle_rec(open=True, start_ms=NOW - 10_000, last_video_ms=NOW - 1_000)},
            [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("not fully covered", value)

    def test_guard_pending_tail_only_warns(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 20 * 60_000},
                  recent_targets=[{"lens": "l1", "first_seen": NOW - 30_000,
                                   "last_confirm": NOW - 2_000, "pre": 5_000, "post": 10_000}],
                  recent_segments=[{"lens": "l1", "start_ms": NOW - 36_000, "end_ms": NOW - 12_000,
                                    "closed": 1, "error": ""}]),
            self.modes(),
            {"l1": idle_rec(open=True, start_ms=NOW - 12_000, last_video_ms=NOW - 500)},
            [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertTrue(warn, value)
        self.assertIn("still writing", value)

    def test_unclean_closed_segment_does_not_count(self):
        cv = coverage_compute(
            0, 10000, [(0, 10000)],
            open_start_ms=0, open_last_video_ms=0, open_fresh=False, now_ms=20000)
        self.assertEqual(cv["status"], "full")
        r = coverage_compute(0, 10000, [], open_start_ms=0, open_last_video_ms=0,
                             open_fresh=False, now_ms=20000)
        self.assertEqual(r["status"], "none")

    def test_many_gaps_aggregate_totals_use_all_gaps(self):
        # KJ-R55-003: 30 covered 10ms pieces separated by 10ms gaps.
        segs = [(i * 20, i * 20 + 10) for i in range(30)]
        r = coverage_compute(0, 700, segs, now_ms=1000, pre_ms=700)
        self.assertEqual(r["required_ms"], 700)
        self.assertEqual(r["covered_ms"], 300)
        self.assertEqual(r["unrecoverable_ms"], 400)
        self.assertEqual(r["pre_missing_ms"], 400)
        self.assertEqual(r["pending_tail_ms"], 0)
        self.assertFalse(r["pre_ok"])
        self.assertEqual(r["status"], "partial")
        self.assertTrue(r["missing_truncated"])
        self.assertTrue(r["gap_details_truncated"])
        self.assertEqual(len(r["missing"]), COVERAGE_MAX_MISSING)
        self.assertEqual(len(r["gaps"]), COVERAGE_MAX_GAP_DETAILS)
        self.assertEqual(r["covered_ms"] + r["unrecoverable_ms"] + r["pending_tail_ms"],
                         r["required_ms"])

    def test_pending_tail_beyond_gap_details_is_still_counted(self):
        segs = []
        t = 0
        for _ in range(17):
            segs.append((t, t + 10))
            t += 20
        r = coverage_compute(0, 830, segs, open_start_ms=330, open_last_video_ms=400,
                             open_fresh=True, now_ms=1000, pre_ms=0)
        self.assertEqual(r["pending_tail_ms"], 500)
        self.assertEqual(r["unrecoverable_ms"], 160)
        self.assertEqual(r["covered_ms"], 170)
        self.assertEqual(r["status"], "partial")
        self.assertTrue(r["gap_details_truncated"])
        self.assertEqual(r["covered_ms"] + r["unrecoverable_ms"] + r["pending_tail_ms"],
                         r["required_ms"])

    def test_rust_compare_accepts_matching_output_and_rejects_bad_envelopes(self):
        windows = [{"event_id": 42, "input": {
            "required_from_ms": 0, "required_to_ms": 1000,
            "segments": [{"from": 0, "to": 1000}], "open_start_ms": 0,
            "open_last_video_ms": 0, "open_fresh": False, "now_ms": 5000, "pre_ms": 0}}]
        py = json.loads(json.dumps(coverage_compute(0, 1000, [(0, 1000)], now_ms=5000, pre_ms=0)))
        good = json.loads(json.dumps({"protocol": 1, "coverage_protocol": 2,
                                      "results": [dict(py, event_id=42)]}))
        self.assertIsNone(coverage_rust_compare(windows, good))
        # missing coverage_protocol
        bad = dict(good); bad.pop("coverage_protocol")
        self.assertIn("protocol", coverage_rust_compare(windows, bad))
        # extra result row
        extra = dict(good); extra["results"] = good["results"] + [dict(py, event_id=43)]
        self.assertIn("count", coverage_rust_compare(windows, extra))
        # duplicate event id (same count as two requested windows)
        windows2 = [windows[0], dict(windows[0], event_id=43)]
        dup = dict(good); dup["results"] = [dict(py, event_id=42), dict(py, event_id=42)]
        self.assertIn("duplicate", coverage_rust_compare(windows2, dup))
        # field mismatch
        wrong = dict(py, event_id=42, pre_missing_ms=1)
        self.assertIn("pre_missing_ms", coverage_rust_compare(
            windows, {"protocol": 1, "coverage_protocol": 2, "results": [wrong]}))

    def test_cohort_batches_are_fair_bounded_and_counted(self):
        # Two lenses: l1 has 60 eligible windows, l2 has 2. Round-robin packing
        # must not drop l2 behind l1 and each batch stays <= 50 windows.
        now = 10_000_000
        hist = []
        for lens, n in (("l1", 60), ("l2", 2)):
            for i in range(n):
                base = now - 1_000_000 - i * 1000
                hist.append({"id": (1000 if lens == "l1" else 2000) + i, "lens": lens,
                             "first_seen": base, "last_confirm": base + 1000,
                             "pre": 5000, "post": 5000,
                             "segments": [{"start_ms": base - 5000, "end_ms": base + 6000,
                                            "closed": 1, "error": ""}]})
        meta = build_coverage_cohort({"historical_windows": hist}, {}, None, "historical", now_ms=now)
        self.assertEqual(meta["eligible"], 62)
        self.assertEqual(meta["uncompared"], 0)
        self.assertEqual(meta["window_count"], 62)
        batches = meta["batches"]
        self.assertEqual(len(batches), 2)
        for b in batches:
            self.assertLessEqual(len(b["windows"]), COVERAGE_MAX_WINDOWS)
            self.assertLessEqual(len(b["raw"]), COVERAGE_MAX_INPUT_BYTES)
        first_ids = batches[0]["event_ids"]
        self.assertIn(2000, first_ids)
        self.assertIn(2001, first_ids)
        self.assertEqual(meta["by_lens"]["l2"]["eligible"], 2)

    def test_cohort_trimming_merges_many_tiny_segments(self):
        now = 10_000_000
        raw = [{"start_ms": now - 105_000 + i, "end_ms": now - 105_000 + i + 1,
                "closed": 1, "error": ""} for i in range(300)]
        hist2 = [{"id": 3, "lens": "l1", "first_seen": now - 100_000,
                  "last_confirm": now - 99_000, "pre": 5000, "post": 5000,
                  "segments": raw}]
        meta = build_coverage_cohort({"historical_windows": hist2}, {}, None, "historical", now_ms=now)
        self.assertEqual(meta["eligible"], 1)
        self.assertLessEqual(len(meta["batches"][0]["windows"][0]["input"]["segments"]),
                             COVERAGE_MAX_SEGMENTS)

    def test_recent_cohort_needs_instance_start_and_ended_window(self):
        now = 10_000_000
        tgt = {"id": 5, "lens": "l1", "first_seen": now - 500_000,
               "last_confirm": now - 498_000, "pre": 5000, "post": 5000}
        segs = {"recent_target_segments": [{"lens": "l1", "start_ms": now - 510_000,
                                               "end_ms": now - 480_000, "closed": 1, "error": ""}]}
        probe = dict(segs, recent_targets=[tgt])
        meta = build_coverage_cohort(probe, {}, None, "recent", now_ms=now)
        self.assertEqual(meta["eligible"], 0)
        self.assertIn("instance_start_unknown", meta["skipped"])
        meta2 = build_coverage_cohort(probe, {}, 1000.0, "recent", now_ms=now)
        self.assertEqual(meta2["eligible"], 1)
        meta3 = build_coverage_cohort(probe, {}, 100.0, "recent", now_ms=now)
        self.assertEqual(meta3["eligible"], 0)
        self.assertIn("before_instance_start", meta3["skipped"])
        tgt2 = dict(tgt, last_confirm=now + 10_000)
        meta4 = build_coverage_cohort(dict(segs, recent_targets=[tgt2]), {}, 1000.0,
                                      "recent", now_ms=now)
        self.assertEqual(meta4["eligible"], 0)
        self.assertIn("window_not_ended", meta4["skipped"])

    def test_compare_rejects_type_and_missing_field(self):
        windows = [{"event_id": 42, "input": {
            "required_from_ms": 0, "required_to_ms": 1000,
            "segments": [{"from": 0, "to": 1000}], "open_start_ms": 0,
            "open_last_video_ms": 0, "open_fresh": False, "now_ms": 5000, "pre_ms": 0}}]
        py = json.loads(json.dumps(coverage_compute(0, 1000, [(0, 1000)], now_ms=5000, pre_ms=0)))
        good = json.loads(json.dumps({"protocol": 1, "coverage_protocol": 2,
                                      "results": [dict(py, event_id=42)]}))
        self.assertIsNone(coverage_compare(windows, good))
        bad_type = json.loads(json.dumps(good))
        bad_type["results"][0]["pre_ok"] = 1
        self.assertIn("pre_ok", coverage_compare(windows, bad_type) or "")
        bad_missing = json.loads(json.dumps(good))
        bad_missing["results"][0].pop("pre_state")
        self.assertIn("field set", coverage_compare(windows, bad_missing) or "")
        bad_extra = json.loads(json.dumps(good))
        bad_extra["results"][0]["extra"] = 1
        self.assertIn("field set", coverage_compare(windows, bad_extra) or "")
        bad_proto = json.loads(json.dumps(good))
        bad_proto["coverage_protocol"] = 1
        self.assertIn("protocol", coverage_compare(windows, bad_proto) or "")
        bad_row = json.loads(json.dumps(good))
        bad_row["results"][0]["event_id"] = True
        self.assertIn("malformed", coverage_compare(windows, bad_row) or "")

    def test_historical_coverage_windows_ignore_container_start(self):
        p = {"historical_windows": [{
            "id": 7, "lens": "l1", "first_seen": 100_000, "last_confirm": 104_000,
            "pre": 5_000, "post": 10_000,
            "segments": [{"start_ms": 90_000, "end_ms": 120_000, "closed": 1, "error": ""}]}]}
        ws = build_coverage_windows(p, {}, 10.0, "historical")
        self.assertEqual(len(ws), 1)
        self.assertEqual(ws[0]["event_id"], 7)
        self.assertEqual(ws[0]["input"]["required_from_ms"], 95_000)
        self.assertEqual(ws[0]["input"]["required_to_ms"], 114_000)
        self.assertFalse(ws[0]["input"]["open_fresh"])
        self.assertEqual(ws[0]["input"]["segments"], [{"from": 95_000, "to": 114_000}])
        # recent cohort has no targets here
        self.assertEqual(build_coverage_windows(p, {}, 10.0, "recent"), [])




class CoverageParityRound57(unittest.TestCase):
    """KJ-R57-003/004: canonical-input parity, strict envelopes, candidates."""

    def _inp(self, **kw):
        d = {"required_from_ms": 0, "required_to_ms": 1000,
             "segments": [{"from": 0, "to": 1000}],
             "open_start_ms": 0, "open_last_video_ms": 0, "open_fresh": False,
             "now_ms": 5000, "pre_ms": 0}
        d.update(kw)
        return d

    def _py_row(self, eid, inp):
        r = json.loads(json.dumps(coverage_compute(
            inp["required_from_ms"], inp["required_to_ms"],
            [(s["from"], s["to"]) for s in inp["segments"]],
            open_start_ms=inp["open_start_ms"],
            open_last_video_ms=inp["open_last_video_ms"],
            open_fresh=inp["open_fresh"], now_ms=inp["now_ms"], pre_ms=inp["pre_ms"])))
        r["event_id"] = eid
        return r

    def test_strict_envelope_and_types(self):
        inp = self._inp()
        win = [{"event_id": 1, "input": inp}]
        row = self._py_row(1, inp)
        good = {"protocol": 1, "coverage_protocol": 2, "results": [row]}
        self.assertIsNone(coverage_compare(win, good))
        self.assertIsNotNone(coverage_compare(win, dict(good, extra=1)))
        self.assertIsNotNone(coverage_compare(win, dict(good, protocol=True)))
        self.assertIsNotNone(coverage_compare(win, dict(good, coverage_protocol=2.0)))
        bad = json.loads(json.dumps(good))
        bad["results"][0]["covered_ms"] = 1000.0
        self.assertIsNotNone(coverage_compare(win, bad))
        bad2 = json.loads(json.dumps(good))
        bad2["results"][0]["pre_ok"] = 0
        self.assertIsNotNone(coverage_compare(win, bad2))
        self.assertIsNotNone(coverage_strict_equal(True, 1))
        self.assertIsNone(coverage_strict_equal({"a": [1, True]}, {"a": [1, True]}))

    def test_input_validation(self):
        self.assertIsNone(coverage_validate_input(self._inp()))
        self.assertIsNotNone(coverage_validate_input(self._inp(pre_ms=True)))
        self.assertIsNotNone(coverage_validate_input(self._inp(required_to_ms=0)))
        self.assertIsNotNone(coverage_validate_input(self._inp(extra=1)))
        self.assertIsNotNone(coverage_validate_input(
            self._inp(segments=[{"from": 5, "to": 5}])))
        self.assertIsNotNone(coverage_validate_input(
            self._inp(segments=[{"from": 0, "to": 1.0}])))
        self.assertIsNotNone(coverage_validate_input(
            self._inp(segments=[{"from": 0, "to": 10, "x": 1}])))

    def test_candidates_fair_per_lens_and_recent_filter(self):
        now = NOW
        cands = []
        for i in range(4):
            cands.append({"id": 10 + i, "lens": "l1", "first_seen": now - 60_000,
                          "last_confirm": now - 40_000 - i * 100, "pre": 5000, "post": 10000})
        for i in range(2):
            cands.append({"id": 20 + i, "lens": "l2", "first_seen": now - 60_000,
                          "last_confirm": now - 40_000 - i * 100, "pre": 5000, "post": 10000})
        cands.append({"id": 30, "lens": "l3", "first_seen": now - 30_000,
                      "last_confirm": now - 20_000, "pre": 5000, "post": 10000})
        p = {"target_candidates": cands}
        sel = select_coverage_candidates(p, None, "historical", now_ms=now, per_lens_limit=2)
        self.assertEqual(sel["candidates"], 7)
        self.assertEqual(len(sel["items"]), 5)
        self.assertEqual([it["id"] for it in sel["items"]], [10, 20, 30, 11, 21])
        # uptime 30s → start = now-30s; only candidate 30 (last_confirm now-10s) qualifies.
        sel2 = select_coverage_candidates(p, 30.0, "recent", now_ms=now, per_lens_limit=2)
        self.assertEqual([it["id"] for it in sel2["items"]], [30])
        self.assertGreater(sel2["skipped"].get("before_instance_start", 0), 0)

    def test_api_check(self):
        inp = self._inp(pre_ms=400)
        row = self._py_row(7, inp)
        cov = {k: row[k] for k in ONLINE_COVERAGE_FIELDS}
        payload = {"event_id": 7, "has_policy": True, "input": inp,
                   "result": {k: v for k, v in row.items() if k != "event_id"},
                   "coverage": cov, "evidence": "index_only", "index_query_error": False}
        self.assertIsNone(coverage_api_check(7, payload))
        bad = json.loads(json.dumps(payload))
        bad["coverage"]["covered_ms"] = 999
        self.assertIsNotNone(coverage_api_check(7, bad))
        bad2 = json.loads(json.dumps(payload))
        bad2["evidence"] = "media_verified"
        self.assertIsNotNone(coverage_api_check(7, bad2))
        bad3 = json.loads(json.dumps(payload))
        bad3["event_id"] = 8
        self.assertIsNotNone(coverage_api_check(7, bad3))

    def test_clip_inventory_missing_unknown_truncated_warn(self):
        clips = {"total": 10, "bytes": 0, "pending": 0, "failed": 0, "bytes_24h": 0}
        good = {"ref_count": 5, "verified": 5, "missing": 0, "unknown": 0, "truncated": False}
        rows = clip_verdicts(clips, good)
        name, ok, value, warn = by_name(rows, "event clip files")
        self.assertTrue(ok, value)
        self.assertFalse(warn)
        for inv in (
            {"ref_count": 5, "verified": 4, "missing": 1, "unknown": 0, "truncated": False},
            {"ref_count": 5, "verified": 4, "missing": 0, "unknown": 1, "truncated": False},
            {"ref_count": 5, "verified": 5, "missing": 0, "unknown": 0, "truncated": True},
        ):
            rows = clip_verdicts(clips, inv)
            name, ok, value, warn = by_name(rows, "event clip files")
            self.assertFalse(ok, value)
            self.assertTrue(warn)




class CoverageEligibilityKeys(unittest.TestCase):
    def test_reads_online_snake_case_keys(self):
        import deploy_guard as dg
        c = dg.coverage_eligibility_counts({"segments_total": 3, "segments_readable": 2,
                                             "segments_not_closed": 1, "segments_error": 0})
        self.assertEqual(c["readable"], 2)
        self.assertEqual(c["not_closed"], 1)
        self.assertEqual(c["has_error"], 0)

    def test_accepts_short_aliases(self):
        import deploy_guard as dg
        c = dg.coverage_eligibility_counts({"readable": 1, "not_closed": 0, "has_error": 1})
        self.assertEqual(c["readable"], 1)
        self.assertEqual(c["has_error"], 1)


class GuardRCSuffix(unittest.TestCase):
    def test_glued_rc_is_split_from_json(self):
        import deploy_guard as dg
        rc, body = dg._split_guard_rc('{"protocol":1,"results":[]}RC=0\n')
        self.assertEqual(rc, 0)
        self.assertEqual(body, '{"protocol":1,"results":[]}')

    def test_timeout_rc_is_reported(self):
        import deploy_guard as dg
        rc, body = dg._split_guard_rc('RC=124')
        self.assertEqual(rc, 124)
        self.assertEqual(body, '')

    def test_plain_json_without_rc(self):
        import deploy_guard as dg
        rc, body = dg._split_guard_rc('{"a":1}')
        self.assertIsNone(rc)
        self.assertEqual(body, '{"a":1}')


class _FakeSFTPFile:
    def __init__(self, store, path):
        self.store = store
        self.path = path
        self.buf = io.BytesIO()

    def write(self, data):
        return self.buf.write(data)

    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc, tb):
        self.store[self.path] = self.buf.getvalue()


class _FakeSFTP:
    def __init__(self):
        self.files = {}
        self.modes = {}
        self.dirs = []

    def mkdir(self, path):
        self.dirs.append(path)

    def chmod(self, path, mode):
        self.modes[path] = mode

    def open(self, path, mode):
        return _FakeSFTPFile(self.files, path)

    def close(self):
        pass


class _FakeSSH:
    def __init__(self, sftp, fail=False):
        self.sftp = sftp
        self.fail = fail

    def open_sftp(self):
        if self.fail:
            raise OSError("sftp unavailable")
        return self.sftp


class _FakeGuard:
    def __init__(self, responses=(), sftp_fail=False):
        self.sftp = _FakeSFTP()
        self.ssh = _FakeSSH(self.sftp, sftp_fail)
        self.responses = list(responses)
        self.commands = []
        self.checks = []

    def sh(self, cmd, timeout=120):
        self.commands.append((cmd, timeout))
        if self.responses:
            return self.responses.pop(0)
        return 0, ""

    def check(self, name, ok, value, warn=False, tag=None):
        self.checks.append((name, ok, value, warn, tag))


class DeployGuardHousekeepingBackup(unittest.TestCase):
    def test_uploads_shared_helper_and_runs_backup(self):
        import deploy_guard as dg
        payload = {"ok": True, "backup_id": "bk-20261224-120000-v1", "db_sha256": "a" * 64,
                   "db_bytes": 1234, "image_id": "sha256:" + "c" * 64}
        g = _FakeGuard([(0, json.dumps(payload)), (0, "")])
        res = dg.pre_backup_check(g, "/vol5/1000/kanjia")
        self.assertTrue(res["ok"])
        self.assertEqual(len(g.commands), 2)
        cmd = g.commands[0][0]
        self.assertIn("KANJIA_HK_ROOT=/vol5/1000/kanjia", cmd)
        self.assertIn("production_housekeeping.py backup", cmd)
        self.assertIn("timeout 300", cmd)
        self.assertNotIn("VACUUM INTO", cmd)
        self.assertIn("rm -rf /tmp/kj_hk_", g.commands[1][0])
        uploaded = [p for p in g.sftp.files if p.endswith("/production_housekeeping.py")]
        self.assertEqual(len(uploaded), 1)
        with open(dg._housekeeping_script(), "rb") as fh:
            raw = fh.read()
        self.assertEqual(g.sftp.files[uploaded[0]], raw)
        self.assertEqual(g.sftp.modes[uploaded[0]], 0o600)
        self.assertEqual(g.sftp.modes[os.path.dirname(uploaded[0])], 0o700)
        self.assertEqual([c[0] for c in g.checks], ["backup"])
        self.assertTrue(g.checks[0][1])
        self.assertIn("bk-20261224-120000-v1", g.checks[0][2])

    def test_fresh_set_is_reported_as_skipped(self):
        import deploy_guard as dg
        g = _FakeGuard([(0, json.dumps({"ok": True, "skipped": True, "set": "bk-fresh"})), (0, "")])
        res = dg.pre_backup_check(g, "/vol5/1000/kanjia")
        self.assertTrue(res["skipped"])
        self.assertTrue(g.checks[0][1])
        self.assertIn("skipped", g.checks[0][2])
        self.assertIn("bk-fresh", g.checks[0][2])

    def test_helper_failure_fails_the_check(self):
        import deploy_guard as dg
        g = _FakeGuard([(6, json.dumps({"ok": False, "error": "database missing or empty"})), (0, "")])
        res = dg.pre_backup_check(g, "/vol5/1000/kanjia")
        self.assertFalse(res["ok"])
        self.assertIn("database missing", res["error"])
        self.assertFalse(g.checks[0][1])
        self.assertIn("database missing", g.checks[0][2])

    def test_non_json_output_fails_the_check(self):
        import deploy_guard as dg
        g = _FakeGuard([(1, "Traceback: no module named sqlite3"), (0, "")])
        res = dg.run_housekeeping_backup(g, "/vol5/1000/kanjia")
        self.assertFalse(res["ok"])
        self.assertIn("non-JSON", res["error"])
        self.assertIn("rm -rf /tmp/kj_hk_", g.commands[1][0])

    def test_upload_failure_is_reported_and_temp_cleaned(self):
        import deploy_guard as dg
        g = _FakeGuard([(0, "")], sftp_fail=True)
        res = dg.run_housekeeping_backup(g, "/vol5/1000/kanjia")
        self.assertFalse(res["ok"])
        self.assertIn("upload failed", res["error"])
        self.assertEqual(len(g.commands), 1)
        self.assertIn("rm -rf /tmp/kj_hk_", g.commands[0][0])

    def test_cleanup_failure_does_not_mask_success(self):
        import deploy_guard as dg
        g = _FakeGuard([(0, json.dumps({"ok": True, "backup_id": "bk-ok"})), (1, "rm failed")])
        res = dg.run_housekeeping_backup(g, "/vol5/1000/kanjia")
        self.assertTrue(res["ok"])
        self.assertEqual(res["backup_id"], "bk-ok")

    def test_pre_uses_shared_path_not_a_legacy_db_copy(self):
        import deploy_guard as dg
        src = inspect.getsource(dg.main)
        self.assertIn("pre_backup_check", src)
        self.assertNotIn("VACUUM INTO", src)
        self.assertNotIn("backups/kanjia-", src)

    # --- Round 65: fresh pre-deploy snapshot gate ---
    def test_default_pre_deploy_backup_window_is_30_minutes(self):
        import deploy_guard as dg
        self.assertEqual(dg.PRE_DEPLOY_BACKUP_MAX_AGE_MS, 30 * 60 * 1000)
        self.assertEqual(dg.pre_deploy_backup_max_age_ms(), 30 * 60 * 1000)
        self.assertEqual(dg.pre_deploy_backup_max_age_ms(5), 5 * 60 * 1000)
        old = os.environ.pop(dg.PRE_DEPLOY_BACKUP_MAX_AGE_ENV, None)
        try:
            os.environ[dg.PRE_DEPLOY_BACKUP_MAX_AGE_ENV] = "900000"
            self.assertEqual(dg.pre_deploy_backup_max_age_ms(), 900000)
            os.environ[dg.PRE_DEPLOY_BACKUP_MAX_AGE_ENV] = "nope"
            with self.assertRaises(ValueError):
                dg.pre_deploy_backup_max_age_ms()
            os.environ.pop(dg.PRE_DEPLOY_BACKUP_MAX_AGE_ENV, None)
            with self.assertRaises(ValueError):
                dg.pre_deploy_backup_max_age_ms(0)
        finally:
            os.environ.pop(dg.PRE_DEPLOY_BACKUP_MAX_AGE_ENV, None)
            if old is not None:
                os.environ[dg.PRE_DEPLOY_BACKUP_MAX_AGE_ENV] = old

    def test_stale_same_image_backup_is_rejected_by_pre_gate(self):
        import deploy_guard as dg
        payload = {"ok": False, "code": "PRE_BACKUP_STALE", "fresh": False,
                   "reason": "newest restorable backup is older than the pre-deploy window",
                   "set": "bk-old", "age_ms": 31 * 60 * 1000, "max_age_ms": 30 * 60 * 1000}
        g = _FakeGuard([(12, json.dumps(payload)), (0, "")])
        res = dg.pre_backup_freshness_check(g, "/vol5/1000/kanjia")
        self.assertFalse(res["ok"])
        self.assertEqual(res["code"], "PRE_BACKUP_STALE")
        self.assertEqual(len(g.commands), 2)
        cmd = g.commands[0][0]
        self.assertIn("production_housekeeping.py backup-check", cmd)
        self.assertIn("--max-age-ms 1800000", cmd)
        self.assertNotIn("VACUUM INTO", cmd)
        self.assertIn("rm -rf /tmp/kj_hk_", g.commands[1][0])
        self.assertFalse(g.checks[0][1])
        self.assertIn("PRE_BACKUP_STALE", g.checks[0][2])

    def test_restorable_fresh_backup_passes_the_readonly_gate(self):
        import deploy_guard as dg
        payload = {"ok": True, "fresh": True, "code": "OK", "set": "bk-fresh",
                   "age_ms": 120000, "max_age_ms": 1800000, "restore_ready": True,
                   "image_compatible": True, "schema_match": True, "config_match": True}
        g = _FakeGuard([(0, json.dumps(payload)), (0, "")])
        res = dg.pre_backup_freshness_check(g, "/vol5/1000/kanjia", max_age_ms=1800000)
        self.assertTrue(res["ok"])
        self.assertTrue(g.checks[0][1])
        self.assertIn("bk-fresh", g.checks[0][2])
        self.assertIn("120000", g.checks[0][2])

    def test_ok_but_stale_or_not_restorable_backup_fails_the_gate(self):
        import deploy_guard as dg
        g = _FakeGuard([(0, json.dumps({"ok": True, "backup_id": "bk-new",
                                        "age_ms": 10, "max_age_ms": 1800000,
                                        "restore_ready": False})), (0, "")])
        res = dg.pre_backup_check(g, "/vol5/1000/kanjia", max_age_ms=1800000)
        self.assertFalse(res["ok"])
        self.assertEqual(res["code"], "PRE_BACKUP_NOT_RESTORABLE")
        self.assertFalse(g.checks[0][1])
        g = _FakeGuard([(0, json.dumps({"ok": True, "skipped": True, "set": "bk-old",
                                        "age_ms": 31 * 60 * 1000, "max_age_ms": 1800000,
                                        "restore_ready": True})), (0, "")])
        res = dg.pre_backup_check(g, "/vol5/1000/kanjia", max_age_ms=1800000)
        self.assertFalse(res["ok"])
        self.assertEqual(res["code"], "PRE_BACKUP_STALE")
        self.assertFalse(g.checks[0][1])
        self.assertIn("PRE_BACKUP_STALE", g.checks[0][2])

    def test_backup_check_unverified_or_missing_codes_fail(self):
        import deploy_guard as dg
        for code, rc in (("PRE_BACKUP_MISSING", 12), ("PRE_BACKUP_UNVERIFIED", 12),
                         ("PRE_BACKUP_SCHEMA_MISMATCH", 12), ("PRE_BACKUP_CONFIG_CHANGED", 12)):
            g = _FakeGuard([(rc, json.dumps({"ok": False, "code": code,
                                            "reason": "why", "fresh": False})), (0, "")])
            res = dg.pre_backup_freshness_check(g, "/vol5/1000/kanjia", max_age_ms=1800000)
            self.assertFalse(res["ok"], code)
            self.assertEqual(res["code"], code)
            self.assertFalse(g.checks[0][1])
            self.assertIn(code, g.checks[0][2])

    def test_pre_main_wires_the_fresh_backup_gate(self):
        import deploy_guard as dg
        src = inspect.getsource(dg.main)
        self.assertIn("pre_backup_freshness_check", src)
        self.assertIn("require_fresh_backup", src)
        self.assertIn("pre_deploy_backup_max_age_ms", src)


if __name__ == "__main__":
    unittest.main(verbosity=2)
