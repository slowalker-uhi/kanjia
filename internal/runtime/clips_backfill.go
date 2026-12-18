package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kanjia/internal/store"
)

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// BackfillReport summarises one clip backfill pass.
type BackfillReport struct {
	Candidates  int      `json:"candidates"`
	Made        int      `json:"made"`
	Partial     int      `json:"partial"`
	Skipped     int      `json:"skipped"`
	Failed      int      `json:"failed"`
	Recoverable int      `json:"recoverable"`
	Unavailable int      `json:"unavailable"`
	Pending     int      `json:"pending"`
	Unknown     int      `json:"unknown"`
	Bytes       int64    `json:"bytes"`
	DryRun      bool     `json:"dry_run"`
	TookMS      int64    `json:"took_ms"`
	NextAfterID int64    `json:"next_after_id,omitempty"`
	Errors      []string `json:"errors,omitempty"`
}

// clipSettle is how long an event must be over before its clip is cut: the
// covering segment has to be closed, otherwise ffmpeg reads a file that is
// still being written.
const clipSettle = 90 * time.Second

// clipUnavailableSettle is how old an event must be before "no intersecting
// segment" is treated as a confirmed no-source result. A raw segment can stay
// open for up to segment_sec (300 s by default) after the event ends, so an
// event younger than this is still pending, not unrecoverable.
const clipUnavailableSettle = 15 * time.Minute

// clipCutTimeout is per clip, not per batch. A 12-second copy-cut takes well
// under a second on an idle box, but the NAS also feeds three recorders and the
// decoders; 45 seconds was tight enough that one pass lost a clip to SIGKILL.
const clipCutTimeout = 120 * time.Second

// BackfillClips cuts clips for events that never got one. Extraction is
// best-effort at event time (the process may restart, or the segment may not
// have been indexed yet), so a gap in coverage is normal after a busy hour.
//
// The pass walks events oldest-id-first with a persistent cursor so confirmed
// no-source events cannot starve older recoverable ones, and a dry run never
// writes a file or a database row.
func (r *Runtime) BackfillClips(ctx context.Context, limit int, dryRun bool) (rep BackfillReport, err error) {
	started := time.Now()
	defer func() { rep.TookMS = time.Since(started).Milliseconds() }()
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rep.DryRun = dryRun

	if !dryRun {
		unlock, lerr := r.lockDisk()
		if lerr != nil {
			return rep, lerr
		}
		defer unlock()
	}

	afterID := int64(0)
	if r.clips != nil {
		r.clips.mu.Lock()
		afterID = r.clips.backfillCursor
		r.clips.mu.Unlock()
	}
	now := time.Now().UnixMilli()
	events, err := r.st.EventsMissingClips(ctx, now-clipSettle.Milliseconds(), afterID, limit)
	if err != nil {
		return rep, err
	}
	rep.Candidates = len(events)
	lastID := afterID
	for _, ev := range events {
		lastID = ev.ID
		if ctx.Err() != nil {
			rep.Errors = append(rep.Errors, "stopped early: "+ctx.Err().Error())
			break
		}
		segs, serr := r.clipSourceSegments(ctx, ev)
		if serr != nil {
			rep.Failed++
			if len(rep.Errors) < 5 {
				rep.Errors = append(rep.Errors, fmt.Sprintf("event %d: %v", ev.ID, serr))
			}
			continue
		}
		if len(segs) == 0 {
			if now-ev.EndMS < clipUnavailableSettle.Milliseconds() {
				rep.Pending++
				continue
			}
			rep.Unavailable++
			if !dryRun {
				r.setClipStatus(ctx, ev.ID, "unavailable", "no_source")
			}
			continue
		}
		full := clipCoverageFull(segs, ev.StartMS, ev.EndMS)
		if dryRun {
			if full {
				rep.Recoverable++
			} else {
				rep.Partial++
			}
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, clipCutTimeout)
		size, status, cerr := r.cutClipFromSegments(cctx, ev, segs)
		cancel()
		if cerr != nil {
			rep.Failed++
			if len(rep.Errors) < 5 {
				rep.Errors = append(rep.Errors, fmt.Sprintf("event %d: %v", ev.ID, cerr))
			}
			r.log.Warn("clip backfill failed", "event", ev.ID, "lens", ev.LensID, "err", cerr)
			continue
		}
		if status == "partial" {
			rep.Partial++
		} else {
			rep.Made++
		}
		rep.Bytes += size
	}
	if r.clips != nil {
		r.clips.mu.Lock()
		if len(events) < limit {
			r.clips.backfillCursor = 0
		} else {
			r.clips.backfillCursor = lastID
		}
		r.clips.mu.Unlock()
	}
	rep.NextAfterID = lastID
	if !dryRun && rep.Made+rep.Partial > 0 {
		r.log.Info("clip backfill", "made", rep.Made, "partial", rep.Partial, "failed", rep.Failed,
			"unavailable", rep.Unavailable, "bytes", rep.Bytes, "ms", rep.TookMS)
	}
	return rep, nil
}

func (r *Runtime) setClipStatus(ctx context.Context, id int64, status, errText string) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := r.st.SetEventClipStatus(cctx, id, status, errText); err != nil {
		r.log.Warn("clip status update failed", "event", id, "err", err)
	}
}

// clipSourceSegments returns the readable, same-lens segments that truly
// intersect the event window, ordered by time.
func (r *Runtime) clipSourceSegments(ctx context.Context, ev store.Event) ([]store.Segment, error) {
	segs, err := r.st.SegmentsBetween(ctx, ev.StartMS, ev.EndMS)
	if err != nil {
		return nil, err
	}
	out := make([]store.Segment, 0, len(segs))
	for _, s := range segs {
		if s.LensID != ev.LensID || s.Path == "" {
			continue
		}
		if fi, serr := os.Stat(s.Path); serr != nil || fi.Size() <= 0 {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartMS < out[j].StartMS })
	return out, nil
}

// clipCoverageFull reports whether the segments cover [fromMS, toMS] with no
// gap larger than 1.5 s (the concat copy-cut cannot bridge a real gap).
func clipCoverageFull(segs []store.Segment, fromMS, toMS int64) bool {
	cur := fromMS
	for _, s := range segs {
		f := max64(s.StartMS, fromMS)
		t := min64(s.EndMS, toMS)
		if t <= f {
			continue
		}
		if f > cur+1500 {
			return false
		}
		if t > cur {
			cur = t
		}
		if cur >= toMS {
			return true
		}
	}
	return cur >= toMS
}

// cutClipFromSegments cuts a real clip for a historical event from the
// readable segments that intersect it. One segment is a direct copy-cut; a
// contiguous run of compatible segments is cut piece by piece and joined with
// the concat demuxer (-c copy, no re-encode). Incompatible or gapped runs fall
// back to the single segment with the largest overlap and are marked partial.
func (r *Runtime) cutClipFromSegments(ctx context.Context, ev store.Event, segs []store.Segment) (int64, string, error) {
	type piece struct {
		seg    store.Segment
		fromMS int64
		toMS   int64
	}
	fromMS, toMS := ev.StartMS, ev.EndMS
	var pieces []piece
	for _, s := range segs {
		f := max64(s.StartMS, fromMS)
		t := min64(s.EndMS, toMS)
		if t > f {
			pieces = append(pieces, piece{s, f, t})
		}
	}
	if len(pieces) == 0 {
		return 0, "", errors.New("no usable segment intersects the event")
	}
	compatible := true
	for i := 1; i < len(pieces); i++ {
		a, b := pieces[i-1], pieces[i]
		if a.seg.Codec != b.seg.Codec ||
			(a.seg.Width != 0 && b.seg.Width != 0 && a.seg.Width != b.seg.Width) ||
			(a.seg.Height != 0 && b.seg.Height != 0 && a.seg.Height != b.seg.Height) ||
			b.fromMS-a.toMS > 1500 {
			compatible = false
			break
		}
	}
	if !compatible {
		best := pieces[0]
		for _, p := range pieces[1:] {
			if p.toMS-p.fromMS > best.toMS-best.fromMS {
				best = p
			}
		}
		pieces = []piece{best}
	}
	dir := filepath.Join(r.cfg.ClipsDir(), sanitizeLens(ev.LensID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, "", err
	}
	final := filepath.Join(dir, fmt.Sprintf("%d.mp4", ev.ID))
	cleanup := func(paths []string) {
		for _, p := range paths {
			os.Remove(p)
		}
	}
	var parts []string
	for i, p := range pieces {
		part := fmt.Sprintf("%s.part%d", final, i)
		offset := float64(p.fromMS-p.seg.StartMS) / 1000
		dur := float64(p.toMS-p.fromMS) / 1000
		if dur < 1 {
			dur = 1
		}
		cmd := exec.CommandContext(ctx, r.cfg.FFmpegPath(),
			"-hide_banner", "-loglevel", "error", "-nostdin",
			"-ss", fmt.Sprintf("%.3f", offset), "-t", fmt.Sprintf("%.3f", dur),
			"-i", p.seg.Path, "-c", "copy", "-movflags", "+faststart", "-y", part)
		if b, err := cmd.CombinedOutput(); err != nil {
			cleanup(append(parts, part))
			return 0, "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(b)))
		}
		parts = append(parts, part)
	}
	out := final + ".part"
	if len(parts) == 1 {
		if err := os.Rename(parts[0], out); err != nil {
			cleanup(parts)
			return 0, "", err
		}
	} else {
		list := final + ".concat.txt"
		var sb strings.Builder
		for _, p := range parts {
			sb.WriteString("file '" + strings.ReplaceAll(p, "'", `'\''`) + "'\n")
		}
		if err := os.WriteFile(list, []byte(sb.String()), 0o600); err != nil {
			cleanup(parts)
			return 0, "", err
		}
		cmd := exec.CommandContext(ctx, r.cfg.FFmpegPath(),
			"-hide_banner", "-loglevel", "error", "-nostdin",
			"-f", "concat", "-safe", "0", "-i", list, "-c", "copy", "-movflags", "+faststart", "-y", out)
		b, cerr := cmd.CombinedOutput()
		os.Remove(list)
		cleanup(parts)
		if cerr != nil {
			os.Remove(out)
			return 0, "", fmt.Errorf("%v: %s", cerr, strings.TrimSpace(string(b)))
		}
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() <= 0 {
		os.Remove(out)
		return 0, "", errors.New("clip file is empty")
	}
	if err := os.Rename(out, final); err != nil {
		os.Remove(out)
		return 0, "", err
	}
	actualFromMS := pieces[0].fromMS
	actualToMS := pieces[len(pieces)-1].toMS
	status := "ready"
	if actualFromMS > fromMS+1000 || actualToMS < toMS-1000 {
		status = "partial"
	}
	anchorMS := ev.StartMS
	if ev.FirstSeenMS > 0 {
		anchorMS = ev.FirstSeenMS
	}
	meta := store.EventClipMeta{
		Status: status, RequestedFromMS: fromMS, RequestedToMS: toMS,
		ActualFromMS: actualFromMS, ActualToMS: actualToMS, AnchorMS: anchorMS,
		DurationMS: actualToMS - actualFromMS, Codec: pieces[0].seg.Codec,
		Width: pieces[0].seg.Width, Height: pieces[0].seg.Height,
		Bytes: fi.Size(), Source: "segment", UpdatedMS: time.Now().UnixMilli(),
	}
	if err := r.st.UpdateEventClipMeta(ctx, ev.ID, final, meta); err != nil {
		return fi.Size(), status, err
	}
	return fi.Size(), status, nil
}

// backfillRecent is the background variant: a small batch, errors only logged.
// It yields to the reconcile sweep instead of queueing behind it — both walk
// the same tree, and only one of them may do so at a time.
func (r *Runtime) backfillRecent(ctx context.Context) {
	if r.st == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if _, err := r.BackfillClips(ctx, 8, false); err != nil {
		if errors.Is(err, ErrStorageBusy) {
			r.log.Debug("clip backfill skipped, storage job running")
			return
		}
		r.log.Warn("clip backfill pass failed", "err", err)
	}
}

// RetryEventClip re-runs clip extraction for one event from the readable
// segments that intersect it. It is the 「补齐短片」 action in the event detail:
// no queue round-trip, a real result or an honest state back to the caller.
func (r *Runtime) RetryEventClip(ctx context.Context, eventID int64) (string, error) {
	ev, err := r.st.GetEvent(ctx, eventID)
	if err != nil {
		return "", err
	}
	if (ev.ClipStatus == "ready" || ev.ClipStatus == "partial") && ev.ClipPath != "" {
		if fi, serr := os.Stat(ev.ClipPath); serr == nil && fi.Size() > 0 {
			return ev.ClipStatus, nil
		}
	}
	segs, err := r.clipSourceSegments(ctx, ev)
	if err != nil {
		return "", err
	}
	if len(segs) == 0 {
		if time.Now().UnixMilli()-ev.EndMS < clipUnavailableSettle.Milliseconds() {
			return "pending", nil
		}
		r.setClipStatus(ctx, ev.ID, "unavailable", "no_source")
		return "unavailable", nil
	}
	cctx, cancel := context.WithTimeout(ctx, clipCutTimeout)
	defer cancel()
	size, status, cerr := r.cutClipFromSegments(cctx, ev, segs)
	if cerr != nil {
		r.setClipStatus(ctx, ev.ID, "failed", "cut_failed")
		return "", cerr
	}
	r.log.Info("event clip retry", "event", ev.ID, "status", status, "bytes", size)
	return status, nil
}
