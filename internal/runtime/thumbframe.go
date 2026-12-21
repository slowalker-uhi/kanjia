package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"kanjia/internal/decode"
)

// Errors of the exact snapshot frame extraction path (KJ-R53).
var (
	errThumbNoFrame       = errors.New("thumb frame: no frame near target")
	errThumbAnchorGap     = errors.New("thumb frame: gap at anchor")
	errThumbUnsafePath    = errors.New("thumb frame: path outside media root")
	errThumbSourceChanged = errors.New("thumb frame: source changed")
	errThumbProbe         = errors.New("thumb frame: probe failed")
	errThumbDecode        = errors.New("thumb frame: decode failed")
)

// thumbSource is the server-side source decision for one snapshot repair.
type thumbSource struct {
	// Kind is raw_anchor, clip_anchor or clip_representative.
	Kind string
	// Reason explains why this source was chosen (or why none is available).
	Reason string
	// Path is the trusted media file (raw segment or event clip).
	Path string
	// MediaStartMS is the wall-clock time of the media's first frame.
	MediaStartMS int64
	// AnchorMS is the canonical event anchor.
	AnchorMS int64
	// ClipTaskGen is the clip generation captured at decision time.
	ClipTaskGen int64
}

// thumbFrameResult is one decoded frame with its real media offset and wall
// time (0 wall time for a representative cover, whose absolute time is unknown).
type thumbFrameResult struct {
	RGB         []byte
	W           int
	H           int
	FrameWallMS int64
	OffsetMS    int64
}

// thumbSourceType maps a source kind to the persisted thumb_source value.
func thumbSourceType(kind string) string {
	switch kind {
	case "raw_anchor":
		return "raw_segment"
	case "clip_anchor":
		return "clip_anchor"
	case "clip_representative":
		return "event_clip_representative"
	default:
		return kind
	}
}

// safeMediaFile verifies that path resolves (through symlinks) to a regular
// file inside root. It returns the resolved path and its FileInfo for a later
// identity re-check (TOCTOU guard).
func safeMediaFile(root, path string) (string, os.FileInfo, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(path) == "" {
		return "", nil, errThumbUnsafePath
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", nil, errThumbUnsafePath
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", nil, errThumbUnsafePath
	}
	pAbs, err := filepath.Abs(path)
	if err != nil {
		return "", nil, errThumbUnsafePath
	}
	pReal, err := filepath.EvalSymlinks(pAbs)
	if err != nil {
		return "", nil, errThumbUnsafePath
	}
	rel, err := filepath.Rel(rootReal, pReal)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", nil, errThumbUnsafePath
	}
	fi, err := os.Stat(pReal)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 {
		return "", nil, errThumbUnsafePath
	}
	return pReal, fi, nil
}

func sameFileIdentity(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return false
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

type ffprobeFrames struct {
	Frames []struct {
		BestEffort string `json:"best_effort_timestamp_time"`
		PTS        string `json:"pts_time"`
	} `json:"frames"`
}

type ffprobeFormat struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func (r *Runtime) ffprobeBin() string {
	return r.cfg.FFprobePath()
}

// probeFrames lists the video frame timestamps (seconds, relative to the
// file's first frame) in [fromSec, fromSec+durSec). Output is bounded.
func (r *Runtime) probeFrames(ctx context.Context, path string, fromSec, durSec float64) ([]float64, error) {
	if fromSec < 0 {
		fromSec = 0
	}
	if durSec <= 0 {
		durSec = 0.2
	}
	if durSec > 5 {
		durSec = 5
	}
	interval := fmt.Sprintf("%.3f%%+%.3f", fromSec, durSec)
	cmd := exec.CommandContext(ctx, r.ffprobeBin(),
		"-v", "error", "-select_streams", "v:0",
		"-read_intervals", interval,
		"-show_entries", "frame=best_effort_timestamp_time,pts_time",
		"-of", "json", path)
	cmd.Stderr = io.Discard
	out := &capBuffer{limit: 512 << 10}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %v", errThumbProbe, err)
	}
	if out.overflow {
		return nil, fmt.Errorf("%w: output too large", errThumbProbe)
	}
	var pf ffprobeFrames
	if err := json.Unmarshal(out.buf.Bytes(), &pf); err != nil {
		return nil, fmt.Errorf("%w: %v", errThumbProbe, err)
	}
	times := make([]float64, 0, len(pf.Frames))
	for _, f := range pf.Frames {
		s := f.BestEffort
		if s == "" || s == "N/A" {
			s = f.PTS
		}
		if s == "" || s == "N/A" {
			continue
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		times = append(times, v)
	}
	sort.Float64s(times)
	return times, nil
}

// firstFramePTS returns the timestamp of the first video frame of path.
func (r *Runtime) firstFramePTS(ctx context.Context, path string) (float64, error) {
	times, err := r.probeFrames(ctx, path, 0, 0.5)
	if err != nil {
		return 0, err
	}
	if len(times) == 0 {
		return 0, errThumbNoFrame
	}
	return times[0], nil
}

// frameOffsets returns frame offsets (seconds relative to the first frame) in
// [fromOffset, fromOffset+dur) for the file.
func (r *Runtime) frameOffsets(ctx context.Context, path string, firstPTS, fromOffset, dur float64) ([]float64, error) {
	if fromOffset < 0 {
		fromOffset = 0
	}
	times, err := r.probeFrames(ctx, path, firstPTS+fromOffset, dur)
	if err != nil {
		return nil, err
	}
	out := make([]float64, 0, len(times))
	for _, t := range times {
		off := t - firstPTS
		if off >= fromOffset-0.001 {
			out = append(out, off)
		}
	}
	return out, nil
}

func medianFrameInterval(offsets []float64) float64 {
	if len(offsets) < 2 {
		return 0.04
	}
	diffs := make([]float64, 0, len(offsets)-1)
	for i := 1; i < len(offsets); i++ {
		if d := offsets[i] - offsets[i-1]; d > 0 {
			diffs = append(diffs, d)
		}
	}
	if len(diffs) == 0 {
		return 0.04
	}
	sort.Float64s(diffs)
	return diffs[len(diffs)/2]
}

// extractFrameAt decodes the first frame at/after offSec using a fixed ffmpeg
// argument list. No shell, no URL input; output is bounded.
func (r *Runtime) extractFrameAt(ctx context.Context, path string, offSec float64) ([]byte, int, int, error) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, r.cfg.FFmpegPath(),
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-ss", fmt.Sprintf("%.3f", math.Max(0, offSec)),
		"-i", path,
		"-frames:v", "1",
		"-strict", "unofficial",
		"-f", "image2pipe", "-vcodec", "mjpeg", "-")
	cmd.Stderr = io.Discard
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, 0, 0, fmt.Errorf("%w: %v", errThumbDecode, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, 0, 0, fmt.Errorf("%w: %v", errThumbDecode, err)
	}
	data, readErr := readLimited(out, int64(maxNativeFrame))
	waitErr := cmd.Wait()
	if waitErr != nil || readErr != nil || len(data) < 512 {
		return nil, 0, 0, fmt.Errorf("%w: no picture at %.3fs", errThumbDecode, offSec)
	}
	rgb, w, h, derr := decodeImageRGB(data)
	if derr != nil {
		return nil, 0, 0, fmt.Errorf("%w: %v", errThumbDecode, derr)
	}
	return rgb, w, h, nil
}

// extractAnchorFrame extracts the frame at the canonical anchor of src and
// reports its real decoded offset and wall time. The selection error must be
// within the tolerance derived from the actual frame interval.
func (r *Runtime) extractAnchorFrame(ctx context.Context, src thumbSource, anchorMS int64) (thumbFrameResult, error) {
	var root string
	switch src.Kind {
	case "raw_anchor":
		root = r.cfg.Storage.RecordingsDir
	case "clip_anchor":
		root = r.cfg.ClipsDir()
	default:
		return thumbFrameResult{}, fmt.Errorf("%w: source kind %q", errThumbUnsafePath, src.Kind)
	}
	real, before, err := safeMediaFile(root, src.Path)
	if err != nil {
		return thumbFrameResult{}, err
	}
	firstPTS, err := r.firstFramePTS(ctx, real)
	if err != nil {
		return thumbFrameResult{}, err
	}
	target := float64(anchorMS-src.MediaStartMS) / 1000
	if target < 0 {
		return thumbFrameResult{}, fmt.Errorf("%w: anchor before media", errThumbAnchorGap)
	}
	offs, err := r.frameOffsets(ctx, real, firstPTS, target-0.05, 2.0)
	if err != nil {
		return thumbFrameResult{}, err
	}
	if len(offs) == 0 {
		return thumbFrameResult{}, errThumbNoFrame
	}
	// Pick the frame nearest to the target (prefer at/after when equally near).
	chosen := offs[0]
	best := math.Abs(chosen - target)
	for _, off := range offs[1:] {
		d := math.Abs(off - target)
		if d < best {
			chosen, best = off, d
		}
	}
	interval := medianFrameInterval(offs)
	if interval <= 0 {
		interval = 0.04
	}
	tol := math.Max(0.100, 1.5*interval)
	if best > tol {
		return thumbFrameResult{}, fmt.Errorf("%w: %.3fs off %.3fs (tol %.3fs)", errThumbAnchorGap, best, target, tol)
	}
	rgb, w, h, err := r.extractFrameAt(ctx, real, chosen)
	if err != nil {
		return thumbFrameResult{}, err
	}
	after, err := os.Stat(real)
	if err != nil || !sameFileIdentity(before, after) {
		return thumbFrameResult{}, errThumbSourceChanged
	}
	offMS := int64(math.Round(chosen * 1000))
	return thumbFrameResult{
		RGB: rgb, W: w, H: h,
		FrameWallMS: src.MediaStartMS + offMS,
		OffsetMS:    offMS,
	}, nil
}

func (r *Runtime) probeDuration(ctx context.Context, path string) (float64, error) {
	cmd := exec.CommandContext(ctx, r.ffprobeBin(),
		"-v", "error", "-show_entries", "format=duration", "-of", "json", path)
	out, err := cmd.Output()
	if err != nil || len(out) > 64<<10 {
		return 0, fmt.Errorf("%w: duration", errThumbProbe)
	}
	var pf ffprobeFormat
	if err := json.Unmarshal(out, &pf); err != nil {
		return 0, fmt.Errorf("%w: %v", errThumbProbe, err)
	}
	d, err := strconv.ParseFloat(pf.Format.Duration, 64)
	if err != nil || d <= 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return 0, fmt.Errorf("%w: bad duration", errThumbProbe)
	}
	return d, nil
}

// extractRepresentativeFrame picks a decodable, non-concealment frame from
// the same event clip. The absolute wall time is unknown for a legacy clip,
// so FrameWallMS is 0 and only the real media offset is recorded.
func (r *Runtime) extractRepresentativeFrame(ctx context.Context, src thumbSource, attempt int) (thumbFrameResult, error) {
	real, before, err := safeMediaFile(r.cfg.ClipsDir(), src.Path)
	if err != nil {
		return thumbFrameResult{}, err
	}
	firstPTS, err := r.firstFramePTS(ctx, real)
	if err != nil {
		return thumbFrameResult{}, err
	}
	dur, derr := r.probeDuration(ctx, real)
	if derr != nil || dur <= 0 {
		// Fall back to the first few seconds of probed frames.
		dur = 30
	}
	fracs := []float64{0.5, 0.25, 0.75, 0.1, 0.9}
	start := (attempt - 1) % len(fracs)
	for i := 0; i < len(fracs); i++ {
		frac := fracs[(start+i)%len(fracs)]
		target := dur * frac
		if target < 0.05 {
			target = 0.05
		}
		offs, perr := r.frameOffsets(ctx, real, firstPTS, math.Max(0, target-0.5), 1.5)
		if perr != nil || len(offs) == 0 {
			continue
		}
		chosen := offs[0]
		best := math.Abs(chosen - target)
		for _, off := range offs[1:] {
			if d := math.Abs(off - target); d < best {
				chosen, best = off, d
			}
		}
		rgb, w, h, xerr := r.extractFrameAt(ctx, real, chosen)
		if xerr != nil {
			continue
		}
		if decode.IsConcealment(rgb) {
			continue
		}
		after, serr := os.Stat(real)
		if serr != nil || !sameFileIdentity(before, after) {
			return thumbFrameResult{}, errThumbSourceChanged
		}
		return thumbFrameResult{RGB: rgb, W: w, H: h, FrameWallMS: 0, OffsetMS: int64(math.Round(chosen * 1000))}, nil
	}
	return thumbFrameResult{}, errThumbNoFrame
}

// readLimited reads at most max bytes from r. Reaching the limit is not an
// error; the caller checks the decoded content.
func readLimited(r io.Reader, max int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, max))
}

// capBuffer keeps at most limit bytes and flags overflow instead of growing
// without bound (KJ-R54-004).
type capBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *capBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		room := b.limit - b.buf.Len()
		if room > 0 {
			_, _ = b.buf.Write(p[:room])
		}
		b.overflow = true
		return len(p), nil
	}
	return b.buf.Write(p)
}
