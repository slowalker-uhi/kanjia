"""Offline negative controls for the motion evidence gate (no Docker or media)."""
import unittest
from unittest.mock import patch

import motion_continuity_accept as gate


class Checks(unittest.TestCase):
    def test_system_info_grace(self):
        pub = dict(lens='L', camera='C', origin=0)
        with patch.object(gate, 'now', return_value=400):
            for incomplete in [{}, dict(recorders=None, motion=[], live=[])]:
                gate.sample(incomplete, pub, {'samples': []})
        with patch.object(gate, 'now', return_value=12001):
            self.assertRaises(gate.Failure, gate.sample, {}, pub, {'samples': []})
        with patch.object(gate, 'api', return_value={}) as get:
            gate.info(None)
            get.assert_called_once_with(None, 'system/info')

    def test_decoded_seam_in_quiet_tail(self):
        # Index seam 66ms. The actual final decoded frame can be 480ms early.
        gate.frame_check([0, 454], 2, 934, True)
        gate.continuous([[(0, -1), (454, -1)], [(950, -1)]])
        for start in [454, 400, 1000]:
            self.assertRaises(gate.Failure, gate.continuous, [[(0, -1), (454, -1)], [(start, -1)]])

    def test_wrong_frozen_and_shifted_clip(self):
        raw = [(t, (t//50) % 53) for t in range(-5000, 10000, 50)]
        gate.trajectory(raw, [(t+30, x) for t, x in raw], 0)
        for bad in [[(t, 8) for t,x in raw], [(t, (x+13) % 53) for t,x in raw],
                    [(t+1100, x) for t,x in raw], [(t, x if t <= 0 else 31) for t,x in raw],
                    [(t, x if t >= 0 else -1) for t,x in raw]]:
            self.assertRaises(gate.Failure, gate.trajectory, raw, bad, 0)

    def test_global_ids(self):
        report = {c: {'events': [(i+6*j, 1) for i in range(1, 7)]} for j,c in enumerate(gate.CODECS)}
        gate.global_ids(report)
        report['hevc']['events'][1] = (2, 1)  # suppressed event, absent from both webhook lists
        self.assertRaises(gate.Failure, gate.global_ids, report)

    def test_cooldown_requires_measured_confirmation_and_reopen(self):
        rows = [dict(ms=t, frames=t//500, score=0.1 if t >= 181500 else 0,
                     open=t >= 182200, fired=5, last_fire=156020) for t in range(179000, 184500, 200)]
        gate.cooldown(rows, 156000)
        for bad in [[dict(s, score=0) for s in rows], [dict(s, last_fire=180000) for s in rows],
                    [dict(s, open=True) for s in rows], [dict(s, frames=1) for s in rows],
                    [dict(s, open=False) for s in rows], [dict(s, fired=6) for s in rows]]:
            self.assertRaises(gate.Failure, gate.cooldown, bad, 156000)
        self.assertRaises(gate.Failure, gate.cooldown, [dict(s, last_fire=151020) for s in rows], 151000)

    def test_recovery_needs_new_generation_and_advancing_samples(self):
        pre = dict(gen=1, frames=50, source=187000, hub_frames=100)
        good = [dict(ms=t, source=t-20, gen=3, frames=t//500, hub_frames=t//67,
                     source_age=20, score=0, open=False, fired=5) for t in (312000,312800,313600)]
        self.assertTrue(gate.recovered(pre, good, 191000))
        for field, val in dict(gen=1, source=187000, frames=50, hub_frames=100, open=True, score=.3).items():
            self.assertFalse(gate.recovered(pre, [dict(s, **{field:val}) for s in good], 191000))

    def test_clip_needs_ready_and_both_sides_of_anchor(self):
        row = dict(clip_state='ready', clip_status='ready', clip_anchor_ms=20000, start_ms=18000,
                   clip_actual_from_ms=15000, clip_actual_to_ms=30100)
        gate.clip_check(row)
        for bad in [dict(clip_status='partial'), dict(clip_state='pending'),
                    dict(clip_actual_from_ms=19000), dict(clip_actual_to_ms=21000)]:
            self.assertRaises(gate.Failure, gate.clip_check, dict(row, **bad))

    def test_reconnect_and_cooldown(self):
        spans = [(14000, 73934), (74000, 133934), (134000, 140100),
                 (150000, 177700), (178000, 189000), (232000, 274000)]
        windows = [(20000, 120000), (155000, 157500), (181000, 184000), (241000, 254000)]
        frames = [(t, (t//50) % 55 if any(a <= t <= b for a, b in windows) else -1)
                  for start, end in spans for t in range(start, end, 67)]
        gate.raw_check(spans, frames, 189000, 231000)
        for bad in [spans[:-1], spans[:3]+[(150000, 189000)]+spans[-1:],
                    spans[:-1]+[(218100, 274000)], spans[:-2]+[(178000, 225000)]+spans[-1:]]:
            self.assertRaises(gate.Failure, gate.raw_check, bad, frames, 189000, 231000)
        for low, high in [(181000, 184000), (241000, 254000)]:
            missing = [(t, x) for t, x in frames if not low <= t <= high]
            self.assertRaises(gate.Failure, gate.raw_check, spans, missing, 189000, 231000)

    def test_telemetry_rejects_missing_outage_or_idle(self):
        rows = [dict(ms=t, source_age=0 if not 189000 < t < 223000 else t-189000,
                     source=t if not 189000 < t < 223000 else 189000,
                     gen=1 if t < 223000 else 3, hub_frames=min(189000,t)//67 + max(0,t-223000)//67,
                     open=any(a <= t < b for a, b in [(21000, 140000), (156000, 178000),
                                                       (182000, 189000), (237000, 269000)]),
                     fired=sum(t >= x for x in (21000, 51500, 82000, 112500, 156000, 237000)),
                     write_age=0, frames=t//500, idle=t//67, score=0)
                for t in range(12000, 282000, 650)]
        out = dict(samples=rows, pre={'gen': 1}, stop=189000, republished=191000, recovered=226000)
        gate.telemetry(out)
        for bad in [[], [dict(s, source_age=0) for s in rows], [dict(s, open=True) for s in rows],
                    [s for s in rows if not 179000 <= s['ms'] < 181000]]:
            self.assertRaises(gate.Failure, gate.telemetry, dict(out, samples=bad))

    def test_go_requires_run_pass_and_no_skip(self):
        spec = {'runtime.TestExample'}
        rows = [('runtime.TestExample', 'run'), ('runtime.TestExample', 'pass')]
        gate.go_result(spec, rows)
        for bad in [[], rows[:1], rows[1:], rows + [('runtime.TestExample/case', 'skip')],
                    rows + [('runtime.TestExample', 'fail')]]:
            self.assertRaises(gate.Failure, gate.go_result, spec, bad)
        fixed = gate.required_tests()
        self.assertEqual(len(fixed), 19)
        for case in ['runtime.TestGenerationExtractorDelayedOutput', 'recorder.TestGenerationRebuildRejectsQueuedCallbacks']:
            self.assertIn(case, fixed)
            other = fixed - {case} | {'runtime.TestOne'}
            self.assertRaises(gate.Failure, gate.go_result, fixed, [(n, a) for n in other for a in ('run', 'pass')])

    def test_packets_and_decode(self):
        pts = list(range(0, 15001, 67))
        gate.frame_check(pts, len(pts), 15000, True)
        for bad in [[], pts[:-40], pts[:50] + pts[66:], pts[::-1], [0, 0] + pts]:
            self.assertRaises(gate.Failure, gate.frame_check, bad, len(bad), 15000, True)
        self.assertRaises(gate.Failure, gate.frame_check, pts, len(pts)-1, 15000, True)
        self.assertRaises(gate.Failure, gate.frame_check, pts, len(pts), 15000, False)

    def test_actual_motion_and_seams(self):
        frames = [(t, (t // 50) % 55) for t in range(18000, 121000, 67)]
        gate.moving(frames, 22000, 118000)
        for bad in [[], frames[:800], frames[:500] + frames[535:], [(t, 10) for t, x in frames]]:
            self.assertRaises(gate.Failure, gate.moving, bad, 22000, 118000)
        rows = [(14000, 73934), (74000, 133934), (134000, 140100)]
        gate.rotation(rows)
        for bad in [[], [(14000, 140100)], rows[:1] + [(76500, 140100)], rows + [(141000, 141000)],
                    [(14000, 40000), (40050, 140100)], rows + [(145000, 152000)]]:
            self.assertRaises(gate.Failure, gate.rotation, bad)

    def test_ids_and_cooldown(self):
        stamps = [21000, 51500, 82000, 112500, 156000, 242000]
        events = list(enumerate(stamps, 1))
        posts = [(i, t + 120) for i, t in events if i in (1, 3, 5, 6)]
        gate.events_check(events, posts, 6, 231000)
        for bad in [[], events[:-1], events + [(7, 182000)], events[:1] + [(1, 51500)] + events[2:],
                    events[:1] + [(2, 50500)] + events[2:]]:
            self.assertRaises(gate.Failure, gate.events_check, bad, posts, len(bad), 231000)
        for bad in [[], posts[1:], posts + posts[:1], posts + [(2, 51550)], posts[:-1] + [(7, 242050)]]:
            self.assertRaises(gate.Failure, gate.events_check, events, bad, 6, 231000)
        self.assertRaises(gate.Failure, gate.events_check, events, posts, 7, 231000)


if __name__ == '__main__':
    result = unittest.main(exit=False).result
    raise SystemExit(int(not result.wasSuccessful() or bool(result.skipped) or result.testsRun < 13))
