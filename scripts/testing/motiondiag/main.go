//go:build motiondiag

// Built once in the diagnostic job with temporary observation points.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"time"

	"kanjia/internal/decode"
	"kanjia/internal/media"
	"kanjia/internal/motion"
	"kanjia/internal/recorder"
	"kanjia/internal/source/rtspsource"
)

type row = map[string]any

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	exe, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		os.Exit(1)
	}
	out := row{"probe_sha256": fmt.Sprintf("%x", sha256.Sum256(exe))}
	if json.NewEncoder(os.Stdout).Encode(out) != nil {
		os.Exit(1)
	}
	ok := false
	switch os.Args[1] {
	case "hevc":
		ok = compare(ctx, out)
	case "h264":
		ok = record(ctx, out)
	}
	if json.NewEncoder(os.Stdout).Encode(out) != nil || !ok {
		os.Exit(1)
	}
}

// Classify's HasParams only requires one set. Require VPS, SPS and PPS
// before the first VCL NAL and an IDR first slice, never CRA or a delta.
func start(f media.Frame) bool {
	var seen [64]bool
	idr := false
	media.IterateNAL(f.Data, func(n []byte) bool {
		if len(n) < 3 {
			return false
		}
		typ := media.NALType(media.CodecH265, n[0])
		if typ < 32 {
			idr = (typ == 19 || typ == 20) && n[2]&128 != 0
			return false
		}
		seen[typ] = true
		return true
	})
	return f.Keyframe && seen[32] && seen[33] && seen[34] && idr
}

func compare(ctx context.Context, out row) bool {
	// Capture once through the actual reader and AU splitter. Replay 12 s at
	// publisher cadence, preserving every AU and every key flag from the IDR.
	read, stop := context.WithTimeout(ctx, 29*time.Second)
	defer stop()
	var frames []media.Frame
	var requested time.Time
	// Keep read alive during normal shutdown: Close kills the child, then
	// Run drains stdout and calls Wait. The diagnostic overlay also closes
	// readCh on every reader exit, including a deadline during either send.
	ended := make(chan time.Time, 1)
	src := rtspsource.New(rtspsource.Config{URL: "rtsp://kj-rtsp:8554/cam2",
		ReadEnd: func(err error, _ int64) {
			if errors.Is(err, io.EOF) {
				ended <- time.Now()
			}
		}})
	_ = src.Run(read, func(f media.Frame) {
		if read.Err() != nil || len(frames) == 180 || len(frames) == 0 && !start(f) {
			return
		}
		f.Data = slices.Clone(f.Data)
		frames = append(frames, f)
		if len(frames) == 180 {
			requested = time.Now()
			_ = src.Close()
		}
	})
	returned := time.Now()
	var eof time.Time
	select {
	case eof = <-ended:
		out["capture_eof_us"] = eof.UnixMicro()
	default:
	}
	reason := "target_reaped"
	switch {
	case read.Err() != nil:
		reason = "deadline_or_cancelled"
	case requested.IsZero() || len(frames) != 180 || eof.IsZero() || eof.Before(requested) || eof.After(returned):
		reason = "missing_or_unordered_eof"
	case returned.Sub(requested) > 2*time.Second:
		reason = "close_timeout"
	}
	out["captured"], out["capture_reason"] = len(frames), reason
	out["capture_return_us"] = returned.UnixMicro()
	if !requested.IsZero() {
		out["capture_stop_us"] = requested.UnixMicro()
	}
	if json.NewEncoder(os.Stdout).Encode(out) != nil || reason != "target_reaped" {
		return false
	}
	var inputs []row
	var expected [][32]byte
	for _, f := range frames {
		h := sha256.Sum256(f.Data)
		expected = append(expected, h)
		inputs = append(inputs, row{"seq": f.Seq, "pts_us": f.PTS, "key": f.Keyframe, "sha256": fmt.Sprintf("%x", h)})
	}
	out["input"] = inputs
	a, b := newLane(ctx, false), newLane(ctx, true)
	zero := time.Now()
	out["replay_us"] = zero.UnixMicro()
	for i, f := range frames {
		time.Sleep(time.Until(zero.Add(time.Duration(i) * time.Second / 15)))
		a.ext.WriteGen(f.Data, f.Keyframe, 1)
		b.ext.WriteGen(f.Data, f.Keyframe, 1)
	}
	time.Sleep(time.Until(zero.Add(12 * time.Second)))
	a.ext.Close()
	b.ext.Close()
	okA := a.finish(out, "current", expected)
	okB := b.finish(out, "without_nobuffer", expected)
	return okA && okB && ctx.Err() == nil
}

type lane struct {
	ext       *decode.Extractor
	done      chan struct{}
	args      [][]string
	written   [][32]byte
	writtenUS []int64
	raw, kept []decode.Frame
	stderr    string
	busy      int
}

func newLane(ctx context.Context, remove bool) *lane {
	l := &lane{done: make(chan struct{})}
	l.ext = decode.New(decode.Options{Args: func(args []string) []string {
		if remove {
			i := slices.Index(args, "-fflags")
			if i < 0 || i+1 >= len(args) || args[i+1] != "nobuffer" {
				panic("extractor args drift")
			}
			args = slices.Delete(args, i, i+2)
		}
		l.args = append(l.args, args)
		return args
	}, Trace: func(kind string, data []byte) {
		switch kind {
		case "written":
			l.writtenUS = append(l.writtenUS, time.Now().UnixMicro())
			l.written = append(l.written, sha256.Sum256(data))
		case "raw":
			l.raw = append(l.raw, decode.Frame{RGB: data, At: time.Now()})
		case "busy":
			l.busy++
		case "stderr":
			l.stderr += string(data)
			l.stderr = l.stderr[max(0, len(l.stderr)-4096):]
		}
	}})
	l.ext.Start(ctx)
	go func() {
		defer close(l.done)
		for f := range l.ext.Frames() {
			l.kept = append(l.kept, f)
		}
	}()
	return l
}

func (l *lane) finish(out row, name string, expected [][32]byte) bool {
	select {
	case <-l.done:
	case <-time.After(time.Second):
		return false
	}
	same := slices.Equal(l.written, expected)
	out[name] = row{"args": l.args, "input_match": same, "written_us": l.writtenUS,
		"raw_count": len(l.raw), "kept_count": len(l.kept), "queue_full": l.ext.GapDrops(),
		"busy": l.busy, "concealed": l.ext.Dropped(), "stderr_tail": l.stderr,
		"raw": samples(l.raw), "kept": samples(l.kept)}
	return same && len(l.args) == 1 && len(l.raw) >= 3 && len(l.kept) >= 3
}

func samples(frames []decode.Frame) []row {
	d := motion.New(motion.Default())
	var result []row
	for _, f := range frames[:min(8, len(frames))] {
		// Exclude only geometric padding. Black content is evidence.
		counts := map[[3]byte]int{}
		var mode [3]byte
		black := 0
		for i := 140 * 640 * 3; i < 500*640*3; i += 3 {
			c := [3]byte(f.RGB[i : i+3])
			counts[c]++
			if counts[c] > counts[mode] {
				mode = c
			}
			if max(c[0], c[1], c[2]) < 8 {
				black++
			}
		}
		gray := decode.Gray(f.RGB, 640, 640, 160, 90)
		_, score := d.Update(motion.Cells(gray, 160, 90), motion.Luma(gray), f.At)
		result = append(result, row{"at_us": f.At.UnixMicro(), "rgb_mode": mode,
			"black_fraction": float64(black) / (640 * 360), "concealment": decode.IsConcealment(f.RGB),
			"changed": d.Changed().Count(), "score": score, "sha256": fmt.Sprintf("%x", sha256.Sum256(f.RGB))})
	}
	return result
}

func record(ctx context.Context, out row) bool {
	// Short continuous recording: compare ordinary rotations with the last
	// segment on source termination, independently of motion or clip policy.
	var segments []recorder.SegmentInfo
	writes := map[int64][][4]int64{}
	recorder.Written = func(start, pts int64, dts uint64, dur uint32) {
		writes[start] = append(writes[start], [4]int64{pts, time.Now().UnixMicro(), int64(dts), int64(dur)})
	}
	m := recorder.NewManager(recorder.Options{Root: "/tmp/segments", Target: 8 * time.Second,
		OnSegment: func(s recorder.SegmentInfo) { segments = append(segments, s) }})
	eof := make(chan int64, 1)
	src := rtspsource.New(rtspsource.Config{URL: "rtsp://kj-rtsp:8554/cam1", Lens: "synthetic#0",
		ReadEnd: func(err error, at int64) {
			if errors.Is(err, io.EOF) {
				eof <- at
			}
		}})
	_ = src.Run(ctx, m.Write)
	out["source_return_us"] = time.Now().UnixMicro()
	m.Reset()
	m.Close()
	select {
	case out["reader_eof_us"] = <-eof:
	default:
	}
	ok := ctx.Err() == nil && out["reader_eof_us"] != nil && len(segments) >= 2
	var rows []row
	out["timescale"] = recorder.Timescale
	for _, s := range segments {
		data, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
			"-show_packets", "-show_entries", "packet=pts_time,dts_time,duration_time", "-of", "json", s.Path).Output()
		var probe struct{ Packets []row }
		if err != nil || json.Unmarshal(data, &probe) != nil || len(probe.Packets) == 0 {
			ok = false
		}
		w := writes[s.StartMS]
		rows = append(rows, row{"start_ms": s.StartMS, "end_ms": s.EndMS, "reason": s.Reason,
			"writes_pts_us_wall_us_dts_ticks_dur_ticks": w, "frames": s.Frames, "packets": probe.Packets})
		ok = ok && s.Error == "" && len(w) == s.Frames && len(probe.Packets) == s.Frames
	}
	out["segments"] = rows
	return ok
}
