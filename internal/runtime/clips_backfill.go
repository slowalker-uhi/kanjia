package runtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	Interrupted int      `json:"interrupted,omitempty"` // candidates selected from the interrupted set (KJ-R73-003)
	Scanned     int      `json:"scanned"`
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
	PlanID      string   `json:"plan_id,omitempty"`
	ExpiresMS   int64    `json:"expires_ms,omitempty"`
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

// clipPlanTTL is how long a previewed backfill plan stays confirmable
// (KJ-R42-004). A stale plan is refused and the user previews again.
const clipPlanTTL = 10 * time.Minute

// clipPlanMax bounds how many unconfirmed preview plans may exist at once.
const clipPlanMax = 8

// Round 73 (KJ-R73-003): the automatic backfill used to scan 8 candidates per
// hour behind a log line that only fired when a clip was made. A restart left
// hundreds of recoverable rows that were never reached (the generic walk
// starts with the older legacy rows that have no clip at all).
const (
	clipBackfillHourlyLimit   = 30
	clipBackfillStartupLimit  = 200
	clipBackfillStartupBudget = 10 * time.Minute
	clipBackfillStartupPasses = 10
)

// clipPlan is the server-side record of a previewed backfill batch. The
// confirm call executes exactly this query (same time boundary, cursor range,
// lens and types), after re-validating sources, permissions and disk.
type clipPlan struct {
	ID        string
	CreatedMS int64
	ExpiresMS int64
	Query     store.ClipQuery
}

// BackfillClips runs the automatic background pass (limit, dryRun). It walks
// events oldest-id-first with a persistent cursor so confirmed no-source events
// cannot starve older recoverable ones. A dry run never writes a file or a
// database row and never advances the cursor (KJ-R42-004).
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
	beforeMS := now - clipSettle.Milliseconds()

	// Round 73 (KJ-R73-003): at the start of a sweep, drain the clips a
	// restart, shutdown or stale-pending sweep left behind first. Their source
	// segments are usually still readable, while the generic oldest-first walk
	// starts with the legacy rows that never had a clip attempt. Interrupted
	// rows leave the set by changing state, so the generic cursor stays at 0
	// until none are left.
	var events []store.Event
	interrupted := 0
	if afterID == 0 {
		prio, perr := r.st.EventsClipCandidates(ctx, store.ClipQuery{
			BeforeMS: beforeMS, Limit: limit, ClipErrors: store.ClipInterruptedErrors,
		})
		if perr != nil {
			return rep, perr
		}
		interrupted = len(prio)
		events = prio
	}
	if len(events) < limit {
		more, cerr := r.st.EventsClipCandidates(ctx, store.ClipQuery{
			BeforeMS: beforeMS, AfterID: afterID, Limit: limit - len(events),
		})
		if cerr != nil {
			return rep, cerr
		}
		// The generic query has no clip_error filter, so it can return the
		// interrupted rows already picked above (they still have no clip
		// path); keep each row once so a pass never cuts the same clip twice.
		if len(events) > 0 {
			seen := make(map[int64]struct{}, len(events))
			for _, ev := range events {
				seen[ev.ID] = struct{}{}
			}
			kept := more[:0]
			for _, ev := range more {
				if _, dup := seen[ev.ID]; !dup {
					kept = append(kept, ev)
				}
			}
			more = kept
		}
		events = append(events, more...)
	}
	rep.Candidates = len(events)
	rep.Interrupted = interrupted
	lastID := afterID
	for _, ev := range events {
		if ctx.Err() != nil {
			rep.Errors = append(rep.Errors, "stopped early: "+ctx.Err().Error())
			break
		}
		lastID = ev.ID
		rep.Scanned++
		r.backfillOne(ctx, ev, now, dryRun, &rep)
	}
	// The cursor only moves for a real pass that walked the generic list to
	// its end. An interrupted-first pass (or a short pass) leaves it at the
	// start so the next pass resumes the same phase.
	if !dryRun && r.clips != nil {
		r.clips.mu.Lock()
		if interrupted > 0 || len(events) < limit {
			r.clips.backfillCursor = 0
		} else {
			r.clips.backfillCursor = lastID
		}
		r.clips.mu.Unlock()
	}
	if !dryRun {
		rep.NextAfterID = lastID
	}
	// Round 73 (KJ-R73-003): a pass that scanned anything is logged, not only
	// one that made a clip: a silent pass is how the backlog stayed invisible.
	if !dryRun && rep.Scanned > 0 {
		r.log.Info("clip backfill", "scanned", rep.Scanned, "interrupted", rep.Interrupted,
			"made", rep.Made, "partial", rep.Partial, "failed", rep.Failed,
			"unavailable", rep.Unavailable, "pending", rep.Pending,
			"bytes", rep.Bytes, "ms", rep.TookMS)
	}
	return rep, nil
}

// backfillOne evaluates (and in real mode cuts) one candidate event.
func (r *Runtime) backfillOne(ctx context.Context, ev store.Event, nowMS int64, dryRun bool, rep *BackfillReport) {
	segs, serr := r.clipSourceSegments(ctx, ev)
	if serr != nil {
		rep.Failed++
		if len(rep.Errors) < 5 {
			rep.Errors = append(rep.Errors, fmt.Sprintf("event %d: %v", ev.ID, serr))
		}
		return
	}
	if len(segs) == 0 {
		if nowMS-ev.EndMS < clipUnavailableSettle.Milliseconds() {
			rep.Pending++
			return
		}
		rep.Unavailable++
		if !dryRun {
			r.setClipStatus(ctx, ev.ID, "unavailable", "no_source")
		}
		return
	}
	full, anchorOK := clipWindowAssessment(ev, segs)
	if !anchorOK {
		// Source exists but none of it covers the event's trigger time. Never
		// publish a clip that would not contain the event (KJ-R42-002).
		rep.Failed++
		if len(rep.Errors) < 5 {
			rep.Errors = append(rep.Errors, fmt.Sprintf("event %d: source has no anchor coverage", ev.ID))
		}
		if !dryRun {
			r.setClipStatus(ctx, ev.ID, "recoverable", "no_anchor")
		}
		return
	}
	if full {
		rep.Recoverable++
	} else {
		rep.Partial++
	}
	if dryRun {
		return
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
		r.setClipStatus(ctx, ev.ID, "failed", "cut_failed")
		return
	}
	if status == "partial" {
		rep.Partial++
	} else {
		rep.Made++
	}
	rep.Bytes += size
}

// CreateClipPlan evaluates a bounded candidate range without writing anything
// and remembers the query so a confirmation executes exactly what the user saw
// (KJ-R42-004). The shared automatic backfill cursor is never touched.
func (r *Runtime) CreateClipPlan(ctx context.Context, sinceMS int64, limit int, lensID string, types []string) (rep BackfillReport, err error) {
	started := time.Now()
	defer func() { rep.TookMS = time.Since(started).Milliseconds() }()
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if sinceMS <= 0 {
		sinceMS = time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	}
	now := time.Now().UnixMilli()
	beforeMS := now - clipSettle.Milliseconds()
	q := store.ClipQuery{BeforeMS: beforeMS, SinceMS: sinceMS, Limit: limit, LensID: lensID, Types: types}
	events, err := r.st.EventsClipCandidates(ctx, q)
	if err != nil {
		return rep, err
	}
	rep.DryRun = true
	rep.Candidates = len(events)
	for _, ev := range events {
		if ctx.Err() != nil {
			rep.Errors = append(rep.Errors, "stopped early: "+ctx.Err().Error())
			break
		}
		rep.Scanned++
		r.backfillOne(ctx, ev, now, true, &rep)
	}
	id := clipPlanID()
	nowMS := time.Now().UnixMilli()
	p := &clipPlan{ID: id, CreatedMS: nowMS, ExpiresMS: nowMS + clipPlanTTL.Milliseconds(), Query: q}
	if r.clips != nil {
		r.clips.mu.Lock()
		// Evict expired plans and cap the number of open plans.
		for k, old := range r.clips.plans {
			if nowMS > old.ExpiresMS {
				delete(r.clips.plans, k)
			}
		}
		for len(r.clips.plans) >= clipPlanMax {
			var oldestKey string
			var oldestMS int64 = nowMS + 1
			for k, old := range r.clips.plans {
				if old.CreatedMS < oldestMS {
					oldestMS = old.CreatedMS
					oldestKey = k
				}
			}
			if oldestKey == "" {
				break
			}
			delete(r.clips.plans, oldestKey)
		}
		r.clips.plans[id] = p
		r.clips.mu.Unlock()
	}
	rep.PlanID = id
	rep.ExpiresMS = p.ExpiresMS
	return rep, nil
}

func clipPlanID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("plan-%d", time.Now().UnixNano())
	}
	return "plan-" + hex.EncodeToString(b[:])
}

// RunClipPlan executes a previously previewed plan. The plan is consumed on
// start; an expired or unknown plan is refused with ErrClipPlanExpired so the
// caller previews again instead of acting on a stale range.
func (r *Runtime) RunClipPlan(ctx context.Context, planID string, limit int) (rep BackfillReport, err error) {
	started := time.Now()
	defer func() { rep.TookMS = time.Since(started).Milliseconds() }()
	if r.clips == nil {
		return rep, errors.New("event clip manager is not available")
	}
	nowMS := time.Now().UnixMilli()
	r.clips.mu.Lock()
	p := r.clips.plans[planID]
	if p != nil {
		delete(r.clips.plans, planID)
	}
	r.clips.mu.Unlock()
	if p == nil {
		return rep, ErrClipPlanExpired
	}
	if nowMS > p.ExpiresMS {
		return rep, ErrClipPlanExpired
	}
	q := p.Query
	if limit > 0 && limit < q.Limit {
		q.Limit = limit
	}
	unlock, lerr := r.lockDisk()
	if lerr != nil {
		return rep, lerr
	}
	defer unlock()
	if r.cfg.Storage.EventClipEnabled == false {
		// Explicitly turned off: no historical write behind the switch.
		rep.Skipped++
		return rep, nil
	}
	events, err := r.st.EventsClipCandidates(ctx, q)
	if err != nil {
		return rep, err
	}
	rep.Candidates = len(events)
	for _, ev := range events {
		if ctx.Err() != nil {
			rep.Errors = append(rep.Errors, "stopped early: "+ctx.Err().Error())
			break
		}
		rep.Scanned++
		r.backfillOne(ctx, ev, nowMS, false, &rep)
	}
	if rep.Made+rep.Partial > 0 {
		r.log.Info("clip backfill plan", "plan", planID, "made", rep.Made, "partial", rep.Partial,
			"failed", rep.Failed, "bytes", rep.Bytes, "ms", rep.TookMS)
	}
	return rep, nil
}

// ErrClipPlanExpired is returned when a previewed backfill plan is unknown or
// older than its TTL.
var ErrClipPlanExpired = errors.New("clip backfill plan expired, preview again")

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
	fromMS, toMS := ev.StartMS, ev.EndMS
	// A historical retry must keep the window it was requested with, not the
	// current configuration (KJ-R42-003): reuse saved requested bounds when the
	// previously completed task recorded them.
	if ev.ClipRequestedFromMS > 0 && ev.ClipRequestedToMS > ev.ClipRequestedFromMS {
		fromMS, toMS = ev.ClipRequestedFromMS, ev.ClipRequestedToMS
	}
	segs, err := r.st.SegmentsBetween(ctx, fromMS, toMS)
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

// clipAnchorMS picks the trigger time the clip must contain: the tracker's
// first-seen media time when known, else the event start.
func clipAnchorMS(ev store.Event) int64 {
	if ev.FirstSeenMS > 0 {
		return ev.FirstSeenMS
	}
	return ev.StartMS
}

// clipWindowAssessment reports whether the intersecting segments cover the
// event window without a long gap, and whether they cover the event anchor.
func clipWindowAssessment(ev store.Event, segs []store.Segment) (full bool, anchorOK bool) {
	fromMS, toMS := ev.StartMS, ev.EndMS
	if ev.ClipRequestedFromMS > 0 && ev.ClipRequestedToMS > ev.ClipRequestedFromMS {
		fromMS, toMS = ev.ClipRequestedFromMS, ev.ClipRequestedToMS
	}
	anchor := clipAnchorMS(ev)
	full, anchorOK = clipCoverageWithAnchor(segs, fromMS, toMS, anchor)
	return full, anchorOK
}

// clipCoverageFull reports whether the segments cover [fromMS, toMS] with no
// gap larger than 1.5 s (the concat copy-cut cannot bridge a real gap).
func clipCoverageFull(segs []store.Segment, fromMS, toMS int64) bool {
	full, _ := clipCoverageWithAnchor(segs, fromMS, toMS, fromMS)
	return full
}

// clipCoverageWithAnchor additionally checks that the anchor is covered by a
// real segment (not inside a gap or outside every piece).
func clipCoverageWithAnchor(segs []store.Segment, fromMS, toMS, anchorMS int64) (full bool, anchorOK bool) {
	cur := fromMS
	anchorOK = false
	for _, s := range segs {
		f := max64(s.StartMS, fromMS)
		t := min64(s.EndMS, toMS)
		if t <= f {
			continue
		}
		if anchorMS >= f && anchorMS <= t {
			anchorOK = true
		}
		if f > cur+1500 {
			return false, anchorOK
		}
		if t > cur {
			cur = t
		}
		if cur >= toMS {
			full = true
		}
	}
	return full && cur >= toMS, anchorOK
}

// mp4LooksValid does a cheap structural sanity check on a freshly cut file.
// It is not a decode proof (the real decode test lives in the media suite);
// it catches empty and truncated outputs before they are published.
func mp4LooksValid(path string) (int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if fi.Size() < 32 {
		return 0, errors.New("clip file is too small")
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	buf := make([]byte, 12)
	if _, err := f.Read(buf); err != nil {
		return 0, err
	}
	if string(buf[4:8]) != "ftyp" {
		return 0, errors.New("clip file is not an MP4 container")
	}
	return fi.Size(), nil
}

// cutClipFromSegments cuts a real clip for a historical event from the
// readable segments that intersect it. One segment is a direct copy-cut; a
// contiguous run of compatible segments is cut piece by piece and joined with
// the concat demuxer (-c copy, no re-encode). Incompatible or gapped runs fall
// back to the single segment with the largest overlap and are marked partial;
// if even that does not cover the anchor the cut is refused as no_anchor.
//
// Every task bumps the event's task generation first and publishes through a
// generation-guarded DB update with unique temp file names (KJ-R42-003/005).
func (r *Runtime) cutClipFromSegments(ctx context.Context, ev store.Event, segs []store.Segment) (int64, string, error) {
	type piece struct {
		seg    store.Segment
		fromMS int64
		toMS   int64
	}
	fromMS, toMS := ev.StartMS, ev.EndMS
	if ev.ClipRequestedFromMS > 0 && ev.ClipRequestedToMS > ev.ClipRequestedFromMS {
		fromMS, toMS = ev.ClipRequestedFromMS, ev.ClipRequestedToMS
	}
	anchorMS := clipAnchorMS(ev)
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
	// Anchor check on the final piece list: never publish a clip that cannot
	// contain the event trigger (KJ-R42-002).
	anchorOK := false
	for _, p := range pieces {
		if anchorMS >= p.fromMS && anchorMS <= p.toMS {
			anchorOK = true
			break
		}
	}
	if !anchorOK {
		return 0, "", errors.New("no_anchor: selected source does not cover the event trigger")
	}
	gen, gerr := r.st.BumpEventClipGen(ctx, ev.ID)
	if gerr != nil {
		return 0, "", gerr
	}
	dir := filepath.Join(r.cfg.ClipsDir(), sanitizeLens(ev.LensID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, "", err
	}
	final := filepath.Join(dir, fmt.Sprintf("%d.mp4", ev.ID))
	// Unique temp names per generation with a real .mp4 extension and an
	// explicit -f mp4 muxer: ffmpeg cannot infer the container from ".part0"
	// (KJ-R42-003).
	cleanup := func(paths []string) {
		for _, p := range paths {
			os.Remove(p)
		}
	}
	var parts []string
	for i, p := range pieces {
		part := fmt.Sprintf("%s.g%d.p%d.mp4", final, gen, i)
		offset := float64(p.fromMS-p.seg.StartMS) / 1000
		dur := float64(p.toMS-p.fromMS) / 1000
		if dur < 1 {
			dur = 1
		}
		cmd := exec.CommandContext(ctx, r.cfg.FFmpegPath(),
			"-hide_banner", "-loglevel", "error", "-nostdin",
			"-ss", fmt.Sprintf("%.3f", offset), "-t", fmt.Sprintf("%.3f", dur),
			"-i", p.seg.Path, "-c", "copy", "-movflags", "+faststart", "-f", "mp4", "-y", part)
		if b, err := cmd.CombinedOutput(); err != nil {
			cleanup(append(parts, part))
			return 0, "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(b)))
		}
		parts = append(parts, part)
	}
	out := fmt.Sprintf("%s.g%d.part.mp4", final, gen)
	if len(parts) == 1 {
		if err := os.Rename(parts[0], out); err != nil {
			cleanup(parts)
			return 0, "", err
		}
		parts = nil
	} else {
		list := fmt.Sprintf("%s.g%d.concat.txt", final, gen)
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
			"-f", "concat", "-safe", "0", "-i", list, "-c", "copy", "-movflags", "+faststart", "-f", "mp4", "-y", out)
		b, cerr := cmd.CombinedOutput()
		os.Remove(list)
		cleanup(parts)
		if cerr != nil {
			os.Remove(out)
			return 0, "", fmt.Errorf("%v: %s", cerr, strings.TrimSpace(string(b)))
		}
	}
	size, verr := mp4LooksValid(out)
	if verr != nil {
		os.Remove(out)
		return 0, "", verr
	}
	actualFromMS := pieces[0].fromMS
	actualToMS := pieces[len(pieces)-1].toMS
	status := "ready"
	if actualFromMS > fromMS+1000 || actualToMS < toMS-1000 {
		status = "partial"
	}
	// Internal gaps > 1.5 s make the clip partial even when the outer bounds
	// match: the concat cannot bridge them and the video jumps in time.
	for i := 1; i < len(pieces); i++ {
		if pieces[i].fromMS-pieces[i-1].toMS > 1500 {
			status = "partial"
			break
		}
	}
	meta := store.EventClipMeta{
		Status: status, RequestedFromMS: fromMS, RequestedToMS: toMS,
		ActualFromMS: actualFromMS, ActualToMS: actualToMS, AnchorMS: anchorMS,
		DurationMS: actualToMS - actualFromMS, Codec: pieces[0].seg.Codec,
		Width: pieces[0].seg.Width, Height: pieces[0].seg.Height,
		Bytes: size, Source: "segment", UpdatedMS: time.Now().UnixMilli(),
	}
	if err := os.Rename(out, final); err != nil {
		os.Remove(out)
		return 0, "", err
	}
	ok, uerr := r.st.UpdateEventClipMetaGen(ctx, ev.ID, gen, final, meta)
	if uerr != nil || !ok {
		// A newer task took over or the event was deleted while we were
		// cutting: do not leave an unreferenced file behind.
		if cur, e2 := r.st.GetEvent(ctx, ev.ID); e2 != nil || cur.ClipPath != final {
			os.Remove(final)
		}
		if uerr != nil {
			return size, status, uerr
		}
		return size, status, nil
	}
	return size, status, nil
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
	if _, err := r.BackfillClips(ctx, clipBackfillHourlyLimit, false); err != nil {
		if errors.Is(err, ErrStorageBusy) {
			r.log.Info("clip backfill skipped, storage job running", "phase", "hourly")
			return
		}
		r.log.Warn("clip backfill pass failed", "err", err)
	}
}

// startupClipDrain re-cuts the clips interrupted by the previous process as
// soon as the runtime is up (KJ-R73-003). Waiting for the hourly pass left
// hundreds of recoverable rows untouched for days; this pages through the
// interrupted backlog in batches until it is empty or the 10 minute budget is
// spent. Each batch is a normal BackfillClips pass, so the disk lock, the
// generation guard and the error handling stay the same.
func (r *Runtime) startupClipDrain() {
	r.startupClipDrainWithin(clipSettle)
}

// startupClipDrainWithin is startupClipDrain with an explicit settle wait.
// A clip interrupted by the restart itself ends inside the clip settle window
// (clipSettle) and is not a backfill candidate yet, so after the first drain
// the worker waits for that window and takes one more drain. Tests pass 0.
func (r *Runtime) startupClipDrainWithin(settle time.Duration) {
	defer r.wg.Done()
	if r.st == nil || r.clips == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.ctx, clipBackfillStartupBudget)
	defer cancel()
	started := time.Now()
	passes, made, partial, failed, unavailable := 0, 0, 0, 0, 0
	drain := func(maxPasses int) {
		for passes < maxPasses && ctx.Err() == nil {
			rep, err := r.BackfillClips(ctx, clipBackfillStartupLimit, false)
			if err != nil {
				if errors.Is(err, ErrStorageBusy) {
					r.log.Info("clip backfill skipped, storage job running", "phase", "startup")
					return
				}
				r.log.Warn("clip backfill pass failed", "phase", "startup", "err", err)
				return
			}
			passes++
			made += rep.Made
			partial += rep.Partial
			failed += rep.Failed
			unavailable += rep.Unavailable
			if rep.Interrupted < clipBackfillStartupLimit {
				return
			}
		}
	}
	drain(clipBackfillStartupPasses)
	if settle > 0 {
		// Rows interrupted by this very restart end up to ~8 s after their
		// trigger (motion/AI events end 6-8 s after start), so their end_ms
		// passes the clipSettle cutoff that much later than the restart.
		// Wait for the window plus that tail, then take one more drain when
		// interrupted rows are waiting.
		if wait := settle + 20*time.Second - time.Since(started); wait > 0 {
			select {
			case <-time.After(wait):
			case <-r.ctx.Done():
			}
		}
	}
	if ctx.Err() == nil {
		// Only a remaining interrupted row is worth a second drain: an empty
		// check must not turn into a generic legacy pass.
		more, err := r.st.EventsClipCandidates(ctx, store.ClipQuery{
			BeforeMS: time.Now().UnixMilli() - clipSettle.Milliseconds(), Limit: 1, ClipErrors: store.ClipInterruptedErrors,
		})
		if err == nil && len(more) > 0 {
			drain(clipBackfillStartupPasses * 2)
		}
	}
	r.log.Info("clip startup drain", "passes", passes, "made", made, "partial", partial,
		"failed", failed, "unavailable", unavailable, "ms", time.Since(started).Milliseconds())
}

// Errors returned by RetryEventClip so the HTTP layer can answer with a
// stable reason instead of a generic 500 (KJ-R46).
var (
	ErrClipRetryInProgress = errors.New("clip retry is already in progress")
	ErrClipBlocked         = errors.New("event recording was blocked by policy")
	ErrClipNoSource        = errors.New("event has no usable source recording")
	ErrClipCutFailed       = errors.New("clip cut failed")
)

// RetryEventClip re-runs clip extraction for one event from the readable
// segments that intersect it. It is the 「补齐短片」 action in the event detail:
// a real result or an honest state back to the caller.
func (r *Runtime) RetryEventClip(ctx context.Context, eventID int64) (string, error) {
	ev, err := r.st.GetEvent(ctx, eventID)
	if err != nil {
		return "", err
	}
	switch ev.ClipStatus {
	case "blocked":
		return "blocked", ErrClipBlocked
	case "unavailable":
		return "unavailable", ErrClipNoSource
	case "pending", "collecting", "processing", "queued":
		// A clip is already being made for this event; do not start a second
		// one. The caller polls the event until the state settles.
		return "pending", nil
	}
	if (ev.ClipStatus == "ready" || ev.ClipStatus == "partial") && ev.ClipPath != "" {
		if fi, serr := os.Stat(ev.ClipPath); serr == nil && fi.Size() > 0 {
			return ev.ClipStatus, nil
		}
	}
	if !r.beginClipRetry(eventID) {
		return "", ErrClipRetryInProgress
	}
	defer r.endClipRetry(eventID)
	segs, err := r.clipSourceSegments(ctx, ev)
	if err != nil {
		return "", err
	}
	if len(segs) == 0 {
		if time.Now().UnixMilli()-ev.EndMS < clipUnavailableSettle.Milliseconds() {
			return "pending", nil
		}
		r.setClipStatus(ctx, ev.ID, "unavailable", "no_source")
		return "unavailable", ErrClipNoSource
	}
	r.setClipStatus(ctx, ev.ID, "processing", "")
	cctx, cancel := context.WithTimeout(ctx, clipCutTimeout)
	defer cancel()
	size, status, cerr := r.cutClipFromSegments(cctx, ev, segs)
	if cerr != nil {
		r.setClipStatus(ctx, ev.ID, "failed", "cut_failed")
		return "", fmt.Errorf("%w: %v", ErrClipCutFailed, cerr)
	}
	r.log.Info("event clip retry", "event", ev.ID, "status", status, "bytes", size)
	return status, nil
}

func (r *Runtime) beginClipRetry(eventID int64) bool {
	r.clipRetryMu.Lock()
	defer r.clipRetryMu.Unlock()
	if r.clipRetry == nil {
		r.clipRetry = make(map[int64]struct{})
	}
	if _, busy := r.clipRetry[eventID]; busy {
		return false
	}
	r.clipRetry[eventID] = struct{}{}
	return true
}

func (r *Runtime) endClipRetry(eventID int64) {
	r.clipRetryMu.Lock()
	delete(r.clipRetry, eventID)
	r.clipRetryMu.Unlock()
}
