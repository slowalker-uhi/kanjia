#!/usr/bin/env python3
"""Tests for the mode-aware recording checks in deploy_guard.py (KJ-R39-003).

Run: py -3 scripts/test_deploy_guard.py   (or python3 -m unittest scripts.test_deploy_guard)
"""
import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from deploy_guard import recording_verdicts  # noqa: E402

NOW = 1_800_000_000_000


def probe(lenses, lens_end=None, target=None):
    return {
        "should_record": lenses,
        "lens_last_end_ms": lens_end or {},
        "last_target_confirm_ms": target or {},
    }


def lens(lid="l1", record=1, enabled=1, mode=""):
    return {"lens": lid, "camera": "cam", "record": record, "enabled": enabled,
            "detect": 1, "record_mode": mode, "settings": ""}


def by_name(rows, name):
    return [r for r in rows if r[0] == name][0]


class ContinuousMode(unittest.TestCase):
    def test_fresh_segment_passes(self):
        rows = recording_verdicts(
            probe([lens(mode="continuous")], {"l1": NOW - 60_000}),
            {"l1": {"effective": "continuous"}}, {}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertFalse(warn)

    def test_stale_segment_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="continuous")], {"l1": NOW - 20 * 60_000}),
            {"l1": {"effective": "continuous"}}, {}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)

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
        base = {"effective": "ai_targets", "ai_healthy": True, "fallback": False,
                "motion_ready": True}
        base.update(kw)
        return {"l1": base}

    def test_idle_healthy_prebuffered_passes_idle(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(), {"l1": {"buf_ms": 10_500, "armed": False}}, [],
            "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("PASS_IDLE", value)
        self.assertFalse(warn)

    def test_idle_without_prebuffer_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 30 * 60_000}),
            self.modes(), {"l1": {"buf_ms": 0}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("pre-buffer", value)

    def test_unhealthy_without_fallback_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            self.modes(ai_healthy=False, ai_reason="no_frames"),
            {"l1": {"buf_ms": 10_000}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("no_frames", value)

    def test_fallback_reports_fallback(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            self.modes(ai_healthy=False, ai_reason="inference_error",
                       effective="motion", fallback=True),
            {"l1": {}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("FALLBACK", value)
        self.assertTrue(warn)

    def test_target_fail_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            self.modes(), {"l1": {"target_fail": "write_error"}}, [],
            "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("write_error", value)

    def test_recent_target_without_segment_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 20 * 60_000},
                  {"l1": NOW - 60_000}),
            self.modes(), {"l1": {"buf_ms": 9_000}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertFalse(ok, value)
        self.assertIn("no segment covers it", value)

    def test_recent_target_with_covering_segment_is_fine(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {"l1": NOW - 5_000},
                  {"l1": NOW - 60_000}),
            self.modes(), {"l1": {"buf_ms": 9_000}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)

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
            {"l1": {"effective": "motion", "motion_ready": True, "ai_healthy": False}},
            {"l1": {}}, [], "continuous", NOW, True)
        name, ok, value, warn = by_name(rows, "lens l1 is recording")
        self.assertTrue(ok, value)
        self.assertIn("PASS_IDLE", value)

    def test_motion_unavailable_fails(self):
        rows = recording_verdicts(
            probe([lens(mode="motion")], {}),
            {"l1": {"effective": "motion", "motion_ready": False}},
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
            {"l1": {"effective": "ai_targets", "ai_healthy": True}},
            {"l1": {"buf_ms": 9_000}},
            [{"kind": "record_gap", "subject": "l1"}], "ai_targets", NOW, True)
        name, ok, value, warn = by_name(rows, "no open recording alerts")
        self.assertFalse(ok, value)
        self.assertIn("record_gap", value)

    def test_camera_offline_alert_does_not_fail_recording_check(self):
        rows = recording_verdicts(
            probe([lens(mode="ai_targets")], {}),
            {"l1": {"effective": "ai_targets", "ai_healthy": True}},
            {"l1": {"buf_ms": 9_000}},
            [{"kind": "camera_offline", "subject": "cam"}], "ai_targets", NOW, True)
        name, ok, value, warn = by_name(rows, "no open recording alerts")
        self.assertTrue(ok, value)


if __name__ == "__main__":
    unittest.main(verbosity=2)
