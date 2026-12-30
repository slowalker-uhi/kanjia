"""Separate GitHub-hosted synthetic probe. Never writes an acceptance report.

Use the motion job's pinned image, environment and always-run labelled cleanup
in a separate job, in place of the media step. Run from the repository root.
"""
from bisect import bisect_right
import hashlib
import json
import os
from pathlib import Path
import re
import time

import medialab
import motion_continuity_accept as lab


# Compile only /probe with these observation points. No source edits, product
# binary substitution, gate overlay or RTSP argument changes. Fail on drift.
TAPS = {
    'internal/decode/decode.go': [
        ('type Options struct {', '''type Options struct {
        Args func([]string) []string
        Trace func(string, []byte)'''),
        ('e.opt.FFmpeg, args...)', 'e.opt.FFmpeg, e.opt.Args(args)...)'),
        ('writeDone := make(chan struct{})', '''defer func() { e.opt.Trace("stderr", []byte(tw.Tail())) }()
        writeDone := make(chan struct{})'''),
        ('\n\t\tfor {\n\t\t\tselect {\n\t\t\tcase <-ctx.Done():',
         '\n\t\te.opt.Trace("written", first)\n\t\tfor {\n\t\t\tselect {\n\t\t\tcase <-ctx.Done():'),
        ('stdin.Write(buf.data); err != nil {\n\t\t\t\t\treturn\n\t\t\t\t}',
         'stdin.Write(buf.data); err != nil { return }; e.opt.Trace("written", buf.data)'),
        ('copy(rgb, buf)', 'copy(rgb, buf); e.opt.Trace("raw", rgb)'),
        ('default: // consumer busy: drop', 'default: e.opt.Trace("busy", nil)'),
    ],
    'internal/source/rtspsource/rtspsource.go': [
        ('type Config struct {', 'type Config struct {\nReadEnd func(error, int64)\nReadChunk func([]byte, int64)'),
        # Share the actual stdout read clock, but locate VCL bytes independently
        # in the probe FIFO, without consulting the splitter timestamp state.
        ('splitter.FeedAt(res.buf, res.readUS,', '''if s.cfg.ReadChunk != nil { s.cfg.ReadChunk(res.buf, res.readUS) }
        splitter.FeedAt(res.buf, res.readUS,'''),
        # The reader can leave either send on ctx.Done. Wake the receiver
        # even when it never got a terminal result, then let Run reap FFmpeg.
        ('rd := make([]byte, 64<<10)', 'defer close(readCh)\nrd := make([]byte, 64<<10)'),
        ('case res := <-readCh:', '''case res, ok := <-readCh:
        if !ok { readErr = context.Canceled; continue }'''),
        ('n, err := stdout.Read(rd)', '''n, err := stdout.Read(rd)
        if err != nil && s.cfg.ReadEnd != nil { s.cfg.ReadEnd(err, time.Now().UnixMicro()) }'''),
    ],
    'internal/recorder/recorder.go': [
        ('type segment struct {', 'var Written func(int64, int64, uint64, uint32, uint32)\ntype segment struct {'),
        ('s.dts += uint64(dur)', 'Written(s.startMS, f.PTS, s.dts, dur, f.Seq); s.dts += uint64(dur)'),
    ],
}


def instrument(source, taps):
    for old, new in taps:
        if source.count(old) != 1:
            raise ValueError('diagnostic tap drift')
        source = source.replace(old, new)
    return source


def overlay(tmp):
    files = {}
    for path, taps in TAPS.items():
        source = Path(path).resolve()
        target = tmp/source.name
        target.write_text(instrument(source.read_text(encoding='utf-8'), taps), encoding='utf-8')
        files[str(source)] = str(target)
    manifest = tmp/'overlay.json'
    manifest.write_text(json.dumps({'Replace': files}), encoding='utf-8')
    return str(manifest)


def timeline(rows, index_ms):
    def us(value):
        return None if value in (None, 'N/A') else round(float(value)*1_000_000)

    packets = [[us(p.get(k)) for k in ('pts_time', 'dts_time', 'duration_time')] for p in rows]
    pts = [p for p, _, _ in packets]
    deltas = [b-a for a, b in zip(pts, pts[1:]) if a is not None and b is not None]
    last, _, duration = packets[-1]
    diff = None if last is None else index_ms*1000-last
    return dict(packets_us=packets, index_minus_last_pts_us=diff,
                index_minus_packet_end_us=diff-duration if diff is not None and duration and duration > 0 else None,
                min_pts_delta_us=min(deltas, default=None), max_pts_delta_us=max(deltas, default=None))


def paired(legacy, fixed):
    if not legacy or len(legacy) != 1 or legacy[0].count('-fflags') != 1:
        return False
    args = legacy[0]
    i = args.index('-fflags')
    return args[i:i+2] == ['-fflags', 'nobuffer'] and fixed == [args[:i]+args[i+2:]]


def check_identity(binary, report):
    digest = hashlib.sha256(binary.read_bytes()).hexdigest()
    lab.need(report.get('probe_sha256') == digest and all(
        report.get(codec, {}).get('probe_sha256') == digest for codec in lab.CODECS), 'probe_identity')


def associate(result):
    """Join H.264 stdout reads to source AUs and successful writes by sequence, never PTS alone."""
    def need(ok):
        lab.need(ok, 'au_association')

    reads, aus = result.get('reads'), result.get('aus')
    need(result.get('trace_invalid') is False and reads and aus and len(reads) <= 8192 and len(aus) <= 1024)
    ends, times = [], []
    for start, end, at in reads:
        need(start == (ends[-1] if ends else 0) and start < end)
        need((times[-1] if times else 1) <= at <= result['reader_eof_us'])
        ends.append(end)
        times.append(at)

    # [start,end) excludes the next start code. Feed can release several AUs
    # from one read. Its triggering read need not contain any of this AU.
    offsets = []
    prev_end = prev_feed = 0
    for seq, start, end, vcl, feed_end, pts, delivered in aus:
        need(seq == len(offsets)+1 and start == prev_end and start < end < feed_end)
        feed = bisect_right(ends, feed_end-1)
        need(prev_feed <= feed_end and feed < len(ends) and ends[feed] == feed_end)
        need(times[feed] <= delivered)
        need(vcl == -1 or start+3 <= vcl < end)
        if vcl != -1:
            need(pts == times[bisect_right(ends, vcl)])
        offsets.append([times[bisect_right(ends, vcl)], times[bisect_right(ends, end-1)], times[feed]]
                       if vcl != -1 else None)
        prev_end, prev_feed = end, feed_end

    last = 0
    for seg in result['segments']:
        seqs, writes = seg.get('write_seq'), seg['writes_pts_us_wall_us_dts_ticks_dur_ticks']
        need(seqs and len(seqs) == len(writes) == seg['frames'])
        seg['au_reads_us'] = []  # first VCL header, last AU byte, Feed-triggering read
        for seq, (pts, written, _, _) in zip(seqs, writes):
            need(last < seq <= len(aus) and offsets[seq-1] is not None)
            need(aus[seq-1][5] == pts and aus[seq-1][6] <= written)
            seg['au_reads_us'].append(offsets[seq-1])
            last = seq


def check_cut(result):
    # Host and containers share CLOCK_REALTIME; all four marks are Unix us.
    cut, eof, returned = (result[k] for k in ('cut_request_us', 'reader_eof_us', 'source_return_us'))
    lab.need(cut <= eof <= returned <= cut+15_000_000, 'cut_order_or_timeout')
    segments = result['segments']
    lab.need(len(segments) >= 2 and segments[-1]['reason'] == 'reset'
             and all(s['reason'] == 'rotate' for s in segments[:-1]), 'rotation_or_reset')
    key = 'writes_pts_us_wall_us_dts_ticks_dur_ticks'
    for a, b in zip(segments, segments[1:]):
        lab.need(7900 <= b['start_ms']-a['start_ms'] <= 10500 and 0 <= b['start_ms']-a['end_ms'] <= 500,
                 'rotation_timing')
    # A successful write can release an older picture. Use the actual write
    # clock for liveness; associate() checks its source PTS independently.
    writes = [w for w in segments[-1][key] if w[0] <= w[1] and cut-1_000_000 <= w[1] <= cut]
    lab.need(len(writes) >= 2 and writes[-1][0] > writes[0][0] and writes[-1][1] > writes[0][1]
             and cut-writes[-1][1] <= 500_000, 'no_progress_before_cut')


def run(name, binary, idx, result, save=lambda: None):
    # A nonempty negative-time window keeps the same overlay and closed-GOP
    # encoder flags while disabling the box for every lavfi frame (t >= 0).
    windows = [(-2, -1)] if idx == 2 else lab.FIRST
    result.update(stage='publisher', windows_s=windows)
    save()
    pub = lab.publish(name, idx, windows)
    probe = name+'-probe-'+pub['codec']
    result.update(origin_ms=pub['origin'], stage='start_probe')
    save()
    time.sleep(1)  # allow the RTSP publisher to register before the source probe
    lab.docker('run', '-d', '--name', probe, '--network', name, '--label', 'kj.motion='+name,
               *medialab.QUOTA['nvr'], *medialab.LOGROTATE, '--no-healthcheck', '--tmpfs', '/tmp:size=256m',
               '-v', str(binary)+':/probe:ro', '--entrypoint', '/probe', name, pub['codec'])
    result['stage'] = 'capture' if idx == 2 else 'before_cut'
    save()
    if idx == 1:
        time.sleep(max(0, (pub['origin']+26000-lab.now())/1000))
        result['cut_request_us'] = time.time_ns()//1000
        lab.docker('rm', '-fv', pub['name'])
        result['cut_return_us'] = time.time_ns()//1000
        result['stage'] = 'wait_for_eof'
        save()
    status = lab.docker('wait', probe, timeout=60).strip()
    for line in lab.docker('logs', probe).splitlines():
        result.update(json.loads(line))
    result['stage'] = 'verify'
    save()
    lab.need(result.get('probe_sha256') == hashlib.sha256(binary.read_bytes()).hexdigest(), 'probe_identity')
    for seg in result.get('segments', []):
        if seg.get('packets'):
            seg.update(timeline(seg.pop('packets'), seg['end_ms']-seg['start_ms']))
    lab.need(status == b'0', 'incomplete_probe')
    if idx == 2:
        lab.need(result.get('captured') == 180 and result.get('capture_reason') == 'target_reaped', 'capture_stop')
        stop, eof, returned = (result[k] for k in ('capture_stop_us', 'capture_eof_us', 'capture_return_us'))
        lab.need(stop <= eof <= returned <= stop+2_000_000, 'capture_order')
        lab.need(paired(result['legacy_nobuffer']['args'], result['fixed_buffered']['args']), 'unpaired_extractors')
        for lane in ('legacy_nobuffer', 'fixed_buffered'):
            obs = result[lane]
            lab.need(obs['input_match'] and obs['kept_count'] >= 3 and len(obs['kept']) >= 3
                     and len(obs['raw']) >= 3, 'insufficient_samples')
    else:
        check_cut(result)
        associate(result)
    result['stage'] = 'complete'


def main():
    sha, name = os.environ['EXPECTED_SHA'], os.environ['LAB']
    lab.need(os.getenv('RUNNER_ENVIRONMENT') == 'github-hosted' and os.getenv('GITHUB_SHA') == sha
             and re.fullmatch('[0-9a-f]{40}', sha) and re.fullmatch('kj-motion-[0-9]+-[0-9]+', name), 'runner')
    report = dict(sha=sha, diagnostic_only=True, stage='prebuilt')
    evidence = Path(os.environ['EVIDENCE'])/'diagnostic.json'

    def save():
        tmp = evidence.with_suffix('.tmp')
        tmp.write_text(json.dumps(report, indent=2), encoding='utf-8')
        tmp.replace(evidence)

    save()
    try:
        binary = Path(os.getenv('DIAGNOSTIC_PROBE', ''))
        lab.need(binary == evidence.parent/'probe' and binary.is_absolute() and not binary.is_symlink()
                 and binary.is_file() and os.access(binary, os.X_OK), 'prebuilt_probe')
        report.update(probe_sha256=hashlib.sha256(binary.read_bytes()).hexdigest(), stage='network')
        save()
        lab.docker('network', 'create', '--internal', '--label', 'kj.motion='+name, name)
        lab.docker('run', '-d', '--name', name+'-rtsp', '--network', name, '--network-alias', medialab.RTSP,
                   '--label', 'kj.motion='+name, *medialab.QUOTA['rtsp'], *medialab.LOGROTATE,
                   medialab.MEDIAMTX, timeout=75)
        for idx in (2, 1):
            codec = lab.CODECS[idx-1]
            report['stage'] = codec
            result = report[codec] = {}
            try:
                run(name, binary, idx, result, save)
                lab.need(result['probe_sha256'] == report['probe_sha256'], 'probe_identity')
            except (Exception, SystemExit) as exc:
                result['error'] = lab.error_code(exc)
            finally:
                save()
        lab.need(not any('error' in report[c] for c in lab.CODECS), 'incomplete_diagnostic')
        check_identity(binary, report)
        report['stage'] = 'complete'
    except (Exception, SystemExit) as exc:
        report['error'] = lab.error_code(exc)
    finally:
        save()
    return int('error' in report)


if __name__ == '__main__':
    raise SystemExit(main())
