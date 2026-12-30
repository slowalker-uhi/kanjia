"""Offline controls: synthetic numbers only, no Docker or FFmpeg."""
import hashlib
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import motion_diagnostic as diag


class Diagnostic(unittest.TestCase):
    def mock_run(self, idx, row):
        pub = dict(name='pub', codec=diag.lab.CODECS[idx-1], origin=0)
        with patch.object(diag.lab, 'publish', return_value=pub) as publish, \
                patch.object(diag.time, 'sleep'), patch.object(diag.time, 'time_ns', return_value=26_000_000_000), \
                patch.object(diag.lab, 'docker') as docker:
            docker.side_effect = lambda op, *a, **k: {'logs': json.dumps(row).encode(), 'wait': b'0'}.get(op, b'')
            result = {}
            diag.run('lab', Path(__file__), idx, result)
            self.assertIn(str(Path(__file__))+':/probe:ro', docker.call_args_list[0].args)
            if idx == 2:
                self.assertEqual(publish.call_args.args[2], [(-2, -1)])
            return result

    @staticmethod
    def h264():
        segments = []
        for reason, start, count in [('rotate', 12000, 120), ('reset', 20000, 90)]:
            pts = [start*1000+i*1_000_000//15 for i in range(count)]
            segments.append(dict(start_ms=start, end_ms=pts[-1]//1000, reason=reason, frames=count,
                                 writes_pts_us_wall_us_dts_ticks_dur_ticks=[[p, p+5, i*6000, 6000] for i,p in enumerate(pts)],
                                 packets=[dict(pts_time=str(i/15), duration_time='0.067') for i in range(count)]))
        reads, aus = [[0, 8, 11_900_000]], []
        for seg in segments:
            seg['write_seq'] = []
            for write in seg['writes_pts_us_wall_us_dts_ticks_dur_ticks']:
                i = len(aus)
                delivered = write[0]+1
                write[0] = reads[-1][2]
                reads.append([8*i+8, 8*i+16, delivered-3])
                aus.append([i+1, 8*i, 8*i+8, 8*i+3, 8*i+16, write[0], delivered])
                seg['write_seq'].append(i+1)
        return dict(segments=segments, reads=reads, aus=aus, trace_invalid=False,
                    reader_eof_us=26_100_000, source_return_us=26_110_000,
                    probe_sha256=hashlib.sha256(Path(__file__).read_bytes()).hexdigest())

    def test_vcl_byte_not_boundary_or_start_code_read(self):
        # Offsets for 00 00 01 65 80 | 00 00 00 01 41 80 | 00 00 01 41 80 | AUD.
        # The last two pictures are emitted by one Feed; PTS follows VCL, not delivery.
        for split, vcl_read, last_byte in [(7, 110, 110), (9, 110, 110), (10, 80, 110), (11, 80, 80)]:
            with self.subTest(split=split):
                seg = dict(write_seq=[1, 2, 3], frames=3, writes_pts_us_wall_us_dts_ticks_dur_ticks=[
                    [80, 113, 0, 1], [vcl_read, 114, 1, 1], [110, 117, 2, 1]])
                first_feed = 11 if split == 11 else 20
                result = dict(reads=[[0, 2, 70], [2, split, 80], [split, 20, 110]], reader_eof_us=120,
                              trace_invalid=False, aus=[[1, 0, 5, 3, first_feed, 80, 112], [2, 5, 11, 9, 20, vcl_read, 113],
                                   [3, 11, 16, 14, 20, 110, 116]], segments=[seg])
                diag.associate(result)
                self.assertEqual(seg['au_reads_us'], [[80, 80, 80 if split == 11 else 110],
                                                      [vcl_read, last_byte, 110], [110]*3])

    def test_incomplete_or_ambiguous_association_fails(self):
        for bad in ('invalid', 'no_reads', 'hole', 'no_vcl', 'no_au', 'no_seq', 'duplicate_seq', 'wrong_pts', 'late_read'):
            result = self.h264()
            seg = result['segments'][-1]
            if bad == 'invalid':
                result['trace_invalid'] = True
            elif bad == 'no_reads':
                del result['reads']
            elif bad == 'hole':
                result['reads'][-1][0] += 1
            elif bad == 'no_vcl':
                result['aus'][-1][3] = -1
            elif bad == 'no_au':
                result['aus'].pop()
            elif bad == 'no_seq':
                seg['write_seq'].pop()
            elif bad == 'duplicate_seq':
                seg['write_seq'][-1] -= 1
            elif bad == 'wrong_pts':
                result['aus'][-1][5] += 1
            else:
                result['reads'][-1][2] += 100
            with self.subTest(bad=bad), self.assertRaisesRegex(diag.lab.Failure, 'au_association'):
                self.mock_run(1, result)

    def test_cut_must_follow_progress_and_precede_eof(self):
        self.mock_run(1, self.h264())
        for label in ('early_eof', 'return_first', 'stalled', 'no_rotation', 'wrong_tail', 'late_stop'):
            row = self.h264()
            if label == 'early_eof':
                row['reader_eof_us'] = 25_999_999
            elif label == 'return_first':
                row['source_return_us'] = 26_010_000
            elif label == 'stalled':
                row['segments'][-1]['writes_pts_us_wall_us_dts_ticks_dur_ticks'] = [[20_000_000]*4]*90
            elif label == 'no_rotation':
                row['segments'][0]['reason'] = 'gap'
            elif label == 'wrong_tail':
                row['segments'][-1]['reason'] = 'rotate'
            else:
                row['reader_eof_us'] = row['source_return_us'] = 52_000_000
            with self.subTest(label=label), self.assertRaises(diag.lab.Failure):
                self.mock_run(1, row)

    def test_delayed_boundary_must_not_retime_the_picture(self):
        result = dict(trace_invalid=False, reads=[[0, 147, 2902], [147, 293, 10262046]],
                      reader_eof_us=10266824, aus=[[1, 0, 147, 4, 293, 10262075, 10262075]],
                      segments=[dict(write_seq=[1], frames=1,
                                     writes_pts_us_wall_us_dts_ticks_dur_ticks=[[10262075, 10262090, 0, 1]])])
        with self.assertRaisesRegex(diag.lab.Failure, 'au_association'):
            diag.associate(result)  # v6: all bytes ready, PTS taken at delivery
        result['aus'][0][5] = result['segments'][0]['writes_pts_us_wall_us_dts_ticks_dur_ticks'][0][0] = 2902
        diag.associate(result)
        self.assertEqual(result['segments'][0]['au_reads_us'], [[2902, 2902, 10262046]])

    def test_cut_progress_uses_successful_write_clock(self):
        row = dict(self.h264(), cut_request_us=26_000_000)
        writes = row['segments'][-1]['writes_pts_us_wall_us_dts_ticks_dur_ticks']
        for w in writes:
            w[0] -= 10_000_000
        diag.check_cut(row)
        for w in writes:
            w[1] = w[0]+1
        with self.assertRaisesRegex(diag.lab.Failure, 'no_progress_before_cut'):
            diag.check_cut(row)

    @staticmethod
    def hevc():
        def lane(args):
            return dict(args=[args], kept=[{}]*3, raw=[{}]*3, kept_count=3, input_match=True)
        return dict(captured=180, capture_reason='target_reaped', legacy_nobuffer=lane(['-fflags', 'nobuffer', '-i']),
                    capture_stop_us=10, capture_eof_us=20, capture_return_us=30,
                    fixed_buffered=lane(['-i']), probe_sha256=hashlib.sha256(Path(__file__).read_bytes()).hexdigest())

    def test_both_lanes_need_static_kept_samples_and_ordered_stop(self):
        self.mock_run(2, self.hevc())
        for name in ('legacy_nobuffer', 'fixed_buffered'):
            row = self.hevc()
            row[name]['kept'] = [{}]*2
            with self.assertRaises(diag.lab.Failure):
                self.mock_run(2, row)
        for reason in ('deadline', 'early_eof', 'cancelled', 'close_timeout'):
            with self.assertRaises(diag.lab.Failure):
                self.mock_run(2, dict(self.hevc(), capture_reason=reason))

    def test_probe_bytes_must_match_each_container(self):
        for idx, row in enumerate((self.h264(), self.hevc()), 1):
            with self.subTest(idx=idx), self.assertRaisesRegex(diag.lab.Failure, 'probe_identity'):
                self.mock_run(idx, dict(row, probe_sha256='0'*64))

    def test_archive_must_match_both_executables(self):
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp)/'probe'
            binary.write_bytes(b'fixture')
            sha = hashlib.sha256(binary.read_bytes()).hexdigest()
            report = dict(probe_sha256=sha, h264=dict(probe_sha256=sha), hevc=dict(probe_sha256=sha))
            diag.check_identity(binary, report)
            for codec in ('h264', 'hevc'):
                self.assertRaises(diag.lab.Failure, diag.check_identity, binary, dict(report, **{codec: {}}))
            binary.write_bytes(b'replaced')
            self.assertRaises(diag.lab.Failure, diag.check_identity, binary, report)

    def test_capture_order_and_count_are_required(self):
        for delta in (dict(captured=179), dict(capture_eof_us=1), dict(capture_eof_us=100),
                      dict(capture_return_us=3_000_000)):
            with self.subTest(delta=delta), self.assertRaises(diag.lab.Failure):
                self.mock_run(2, dict(self.hevc(), **delta))

    def test_no_prebuilt_probe_fails_before_docker(self):
        with tempfile.TemporaryDirectory() as tmp, patch.dict(diag.os.environ, dict(
                GITHUB_SHA='a'*40, EXPECTED_SHA='a'*40, LAB='kj-motion-1-1', RUNNER_ENVIRONMENT='github-hosted',
                EVIDENCE=tmp, DIAGNOSTIC_PROBE='')), patch.object(diag.lab, 'docker') as docker, \
                patch('subprocess.run', side_effect=AssertionError('must not compile')):
            self.assertEqual(diag.main(), 1)
            docker.assert_not_called()
            self.assertEqual(json.loads((Path(tmp)/'diagnostic.json').read_bytes())['error'], 'prebuilt_probe')

    def test_cancelled_reader_closes_channel_in_probe_only(self):
        path = 'internal/source/rtspsource/rtspsource.go'
        src = (Path(__file__).resolve().parents[2]/path).read_text(encoding='utf-8')
        observed = diag.instrument(src, diag.TAPS[path])
        self.assertTrue('defer close(readCh)' in observed and 'case res, ok := <-readCh:' in observed)

    def test_only_extractor_nobuffer_may_differ(self):
        legacy = ['-nostdin', '-fflags', 'nobuffer', '-err_detect', 'explode']
        fixed = ['-nostdin', '-err_detect', 'explode']
        self.assertTrue(diag.paired([legacy], [fixed]))
        for bad in [[], [legacy], [fixed, fixed], [fixed[:-1]], [fixed+['-re']]]:
            self.assertFalse(diag.paired([legacy], bad))
        self.assertFalse(diag.paired([fixed], [fixed]))
        self.assertFalse(diag.paired([legacy, legacy], [fixed]))
        self.assertFalse(diag.paired([legacy+legacy], [fixed+legacy]))

    def test_lane_labels_must_match_executed_options(self):
        row = self.hevc()
        row['legacy_nobuffer'], row['fixed_buffered'] = row['fixed_buffered'], row['legacy_nobuffer']
        with self.assertRaisesRegex(diag.lab.Failure, 'unpaired_extractors'):
            self.mock_run(2, row)

    def test_taps_match_checkout_and_refuse_drift(self):
        root = Path(__file__).resolve().parents[2]
        for path, taps in diag.TAPS.items():
            source = (root/path).read_text(encoding='utf-8')
            instrumented = diag.instrument(source, taps)
            self.assertNotEqual(source, instrumented)
            self.assertRaises(ValueError, diag.instrument, source+source, taps)
            self.assertRaises(ValueError, diag.instrument, '', taps)
            self.assertEqual(source.count('"nobuffer"'), instrumented.count('"nobuffer"'))

    def test_packet_end_is_distinct_from_last_pts(self):
        # Illustrative one-second last packet; its duration in run 52421659930 is unknown.
        rows = [dict(pts_time='0', dts_time='0', duration_time='0.067'),
                dict(pts_time='10.797500', dts_time='10.797500', duration_time='1')]
        result = diag.timeline(rows, 12445)
        self.assertEqual(result['index_minus_last_pts_us'], 1647500)
        self.assertEqual(result['index_minus_packet_end_us'], 647500)
        self.assertEqual(result['max_pts_delta_us'], 10797500)
        self.assertEqual(result['packets_us'][-1], [10797500, 10797500, 1000000])

    def test_unknown_duration_is_not_a_nominal_frame(self):
        for value in [None, 'N/A', '0']:
            row = dict(pts_time='0.067', duration_time=value)
            result = diag.timeline([row], 67)
            self.assertIsNone(result['index_minus_packet_end_us'])
            self.assertIsNone(result['packets_us'][0][1])

    def test_normal_rotation_and_reversal(self):
        rows = [dict(pts_time=p, duration_time='0.067') for p in ('0', '0.067', '0.134')]
        self.assertEqual(diag.timeline(rows, 134)['index_minus_packet_end_us'], -67000)
        self.assertEqual(diag.timeline(rows[::-1], 134)['min_pts_delta_us'], -67000)


if __name__ == '__main__':
    unittest.main()
