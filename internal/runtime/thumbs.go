package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/decode"
	"kanjia/internal/store"
)

// Snapshot (thumbnail) lifecycle states persisted on events.thumb_state.
// They are independent from the clip lifecycle: an event can have a ready
// snapshot and a pending clip, or a failed snapshot and a playable clip
// (KJ-R51).
const (
	ThumbPending     = "pending"
	ThumbReady       = "ready"
	ThumbUnavailable = "unavailable"
	ThumbFailed      = "failed"
)

// Reason codes stored in events.thumb_error. Stable machine codes: the UI
// maps them to readable text and logs keep them for counting.
const (
	ThumbErrNoRGBFrame     = "no_rgb_frame"
	ThumbErrInvalidDims    = "invalid_dimensions"
	ThumbErrConcealment    = "concealment_frame"
	ThumbErrJPEGEncode     = "jpeg_encode_failed"
	ThumbErrDir            = "thumb_dir_failed"
	ThumbErrWrite          = "thumb_write_failed"
	ThumbErrSourceExpired  = "source_frame_expired"
	ThumbErrFileMissing    = "file_missing"
	ThumbErrFileUnreadable = "file_unreadable"
	// On-demand single-event repair reasons (KJ-R52). The HTTP layer rejects
	// an event without raw coverage before it ever reaches the queue; these
	// codes cover the remaining outcomes of an authorized repair task.
	ThumbErrNoSource           = "no_source"
	ThumbErrSegmentOpen        = "segment_open_timeout"
	ThumbErrQueueFull          = "queue_full"
	ThumbErrRateLimited        = "rate_limited"
	ThumbSkippedAlreadyReady   = "already_ready"
	ThumbSkippedAlreadyPending = "already_pending"
)

const (
	thumbBackfillTries = 3
	thumbQueueMax      = 128
	thumbJobTimeout    = 20 * time.Second
)

// thumbOutcome is the explainable result of writing the trigger frame.
type thumbOutcome struct {
	Path    string
	State   string
	Error   string
	Source  string
	FrameMS int64
}

// writeThumbResult stores the triggering frame as a JPEG thumbnail and says
// what happened. A failure is never silent: the event row receives the state
// and a reason code so the cover can explain itself instead of just being
// blank (KJ-R51).
func (r *Runtime) writeThumbResult(lens string, f decode.Frame, dets []ai.Detection) thumbOutcome {
	if len(f.RGB) == 0 {
		return thumbOutcome{State: ThumbPending, Error: ThumbErrNoRGBFrame}
	}
	if f.W <= 0 || f.H <= 0 {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrInvalidDims}
	}
	// The decoder already drops grey concealment frames, but a grey rectangle
	// is worse than no picture at all: refuse it here too, and let the bounded
	// backfill try a real frame from the recording.
	if decode.IsConcealment(f.RGB) {
		return thumbOutcome{State: ThumbPending, Error: ThumbErrConcealment}
	}
	data, err := encodeJPEG(f, dets, 80)
	if err != nil {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrJPEGEncode}
	}
	dir := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(lens), time.Now().Format("20060102"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrDir}
	}
	path := filepath.Join(dir, fmt.Sprintf("%d.jpg", time.Now().UnixMilli()))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrWrite}
	}
	return thumbOutcome{Path: path, State: ThumbReady, Source: "trigger_frame", FrameMS: f.At.UnixMilli()}
}

// afterEventThumb records the snapshot outcome on a freshly inserted event and
// schedules the bounded backfill when the trigger frame itself was unusable.
func (r *Runtime) afterEventThumb(ev store.Event, lens string, tr thumbOutcome, at time.Time) {
	if ev.ID <= 0 {
		return
	}
	if tr.State == ThumbPending {
		if at.IsZero() {
			at = time.Now()
		}
		r.scheduleThumbBackfill(ev.ID, lens, at)
	}
	if tr.State != ThumbReady && tr.State != ThumbPending && tr.State != "" {
		r.log.Info("event snapshot", "event", ev.ID, "lens", lens, "state", tr.State, "reason", tr.Error)
	}
}

type thumbJob struct {
	eventID int64
	lens    string
	atMS    int64
	// source is "trigger_frame" for the automatic bounded backfill or
	// "manual_retry" for an explicit single-event repair (KJ-R52).
	source string
	// requestedBy is "system" or "ui". It only ever goes to structured logs.
	requestedBy string
}

// thumbManager runs the bounded snapshot backfill: when the trigger frame had
// no usable RGB (or was a decoder concealment frame), it reads one real frame
// from the saved segment near the event time instead. Work is serialised on
// one worker so a burst of events never spawns N ffmpeg processes, and every
// job is capped at thumbBackfillTries attempts (KJ-R51).
type thumbManager struct {
	rt       *Runtime
	mu       sync.Mutex
	queue    []thumbJob
	ids      map[int64]bool
	wake     chan struct{}
	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

func newThumbManager(rt *Runtime) *thumbManager {
	tm := &thumbManager{
		rt:   rt,
		ids:  map[int64]bool{},
		wake: make(chan struct{}, 1),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	go tm.loop()
	return tm
}

// enqueueJob queues one job and says why it was refused: duplicate,
// queue_full or stopped. The reason matters because a full queue must not be
// reported to the user as "the source is gone" (KJ-R52).
func (tm *thumbManager) enqueueJob(job thumbJob) (bool, string) {
	select {
	case <-tm.stop:
		return false, "stopped"
	default:
	}
	tm.mu.Lock()
	if tm.ids[job.eventID] {
		tm.mu.Unlock()
		return false, "duplicate"
	}
	if len(tm.queue) >= thumbQueueMax {
		tm.mu.Unlock()
		return false, "queue_full"
	}
	tm.ids[job.eventID] = true
	tm.queue = append(tm.queue, job)
	tm.mu.Unlock()
	if tm.wake != nil {
		select {
		case tm.wake <- struct{}{}:
		default:
		}
	}
	return true, ""
}

// enqueue keeps the simple boolean form used by tests and callers that do
// not need the refusal reason.
func (tm *thumbManager) enqueue(job thumbJob) bool {
	ok, _ := tm.enqueueJob(job)
	return ok
}

func (tm *thumbManager) forget(id int64) {
	tm.mu.Lock()
	delete(tm.ids, id)
	tm.mu.Unlock()
}

func (tm *thumbManager) pop() (thumbJob, bool) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if len(tm.queue) == 0 {
		return thumbJob{}, false
	}
	job := tm.queue[0]
	tm.queue = tm.queue[1:]
	return job, true
}

func (tm *thumbManager) loop() {
	defer close(tm.done)
	for {
		select {
		case <-tm.stop:
			return
		case <-tm.wake:
			for {
				select {
				case <-tm.stop:
					return
				default:
				}
				job, ok := tm.pop()
				if !ok {
					break
				}
				tm.rt.backfillThumb(job)
				tm.forget(job.eventID)
			}
		}
	}
}

func (tm *thumbManager) close() {
	tm.stopOnce.Do(func() { close(tm.stop) })
	select {
	case <-tm.done:
	case <-time.After(5 * time.Second):
	}
}

// scheduleThumbBackfill queues a pending snapshot for bounded recovery.
func (r *Runtime) scheduleThumbBackfill(eventID int64, lens string, at time.Time) {
	if r.thumbs == nil || eventID <= 0 || lens == "" {
		return
	}
	job := thumbJob{eventID: eventID, lens: lens, atMS: at.UnixMilli(), source: "trigger_frame", requestedBy: "system"}
	if ok, why := r.thumbs.enqueueJob(job); !ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = r.st.UpdateEventThumb(ctx, eventID, 0, "", store.EventThumbMeta{
			State: ThumbUnavailable, Error: ThumbErrQueueFull, Source: "retry",
		})
		cancel()
		r.log.Info("event snapshot", "event", eventID, "lens", lens, "state", ThumbUnavailable,
			"reason", ThumbErrQueueFull, "queue_refusal", why)
	}
}

// backfillThumb attempts the bounded recovery of one snapshot from the saved
// recording. It publishes exactly one terminal state under the CAS attempt it
// claimed, so an older or duplicate worker can never overwrite a newer result.
func (r *Runtime) backfillThumb(job thumbJob) {
	ctx, cancel := context.WithTimeout(context.Background(), thumbJobTimeout)
	defer cancel()
	if r.Stopping() {
		return
	}
	source := job.source
	if source == "" {
		source = "retry"
	}
	requestedBy := job.requestedBy
	if requestedBy == "" {
		requestedBy = "system"
	}
	started := time.Now()
	attempt, ok, err := r.st.ClaimEventThumb(ctx, job.eventID)
	if err != nil || !ok {
		return
	}
	at := job.atMS
	if at <= 0 {
		at = time.Now().UnixMilli()
	}
	lastErr := ""
	try := func() (done bool) {
		if r.Stopping() || ctx.Err() != nil {
			return true
		}
		rgb, w, h, err := r.nativeFrame(ctx, job.lens, time.UnixMilli(at))
		if err != nil || len(rgb) == 0 || w <= 0 || h <= 0 {
			switch {
			case errors.Is(err, errSegmentOpen):
				lastErr = ThumbErrSegmentOpen
			case err != nil && strings.Contains(err.Error(), "no segment covers"):
				lastErr = ThumbErrSourceExpired
			default:
				lastErr = ThumbErrSourceExpired
			}
			return false
		}
		if decode.IsConcealment(rgb) {
			lastErr = ThumbErrConcealment
			return false
		}
		f := decode.Frame{RGB: rgb, W: w, H: h, At: time.UnixMilli(at)}
		data, encErr := encodeJPEG(f, nil, 80)
		if encErr != nil {
			lastErr = ThumbErrJPEGEncode
			return true
		}
		// Never publish a file the browser cannot decode: verify the exact
		// bytes we are about to publish first (KJ-R52).
		if cfg, decErr := jpeg.DecodeConfig(bytes.NewReader(data)); decErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			lastErr = ThumbErrJPEGEncode
			return true
		}
		dir := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(job.lens), time.Now().Format("20060102"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			lastErr = ThumbErrDir
			return true
		}
		// The attempt is part of the file name and the write is exclusive, so
		// a new repair can never overwrite an older published snapshot and an
		// old worker can never clobber a newer file (KJ-R52).
		path := filepath.Join(dir, fmt.Sprintf("%d-b%d.jpg", job.eventID, attempt))
		fh, openErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if openErr != nil {
			lastErr = ThumbErrWrite
			return true
		}
		if _, werr := fh.Write(data); werr != nil {
			_ = fh.Close()
			_ = os.Remove(path)
			lastErr = ThumbErrWrite
			return true
		}
		if cerr := fh.Close(); cerr != nil {
			_ = os.Remove(path)
			lastErr = ThumbErrWrite
			return true
		}
		okp, pubErr := r.st.UpdateEventThumb(ctx, job.eventID, attempt, path, store.EventThumbMeta{
			State: ThumbReady, FrameMS: at, Source: "raw_segment",
		})
		if pubErr == nil && okp {
			r.log.Info("event snapshot", "event", job.eventID, "lens", job.lens, "state", ThumbReady,
				"source", "raw_segment", "requested_by", requestedBy, "task_source", source,
				"attempt", attempt, "duration_ms", time.Since(started).Milliseconds(),
				"terminal", "ready")
			return true
		}
		_ = os.Remove(path)
		if pubErr != nil {
			lastErr = ThumbErrWrite
		} else {
			lastErr = "attempt_superseded"
		}
		r.log.Info("event snapshot", "event", job.eventID, "lens", job.lens, "state", "discarded",
			"reason", lastErr, "requested_by", requestedBy, "task_source", source, "attempt", attempt)
		return true
	}
	for i := 1; i <= thumbBackfillTries; i++ {
		if try() {
			return
		}
		if i < thumbBackfillTries {
			select {
			case <-time.After(time.Duration(i) * 2 * time.Second):
			case <-ctx.Done():
				return
			case <-r.thumbs.stop:
				return
			}
		}
	}
	state := ThumbUnavailable
	if lastErr == ThumbErrJPEGEncode || lastErr == ThumbErrDir || lastErr == ThumbErrWrite {
		state = ThumbFailed
	}
	if lastErr == "" {
		lastErr = ThumbErrSourceExpired
	}
	// A canceled or stopped runtime leaves the row pending on purpose: the
	// startup expiry closes it after a restart instead of pretending failure.
	if r.Stopping() || ctx.Err() != nil {
		return
	}
	if _, err := r.st.UpdateEventThumb(ctx, job.eventID, attempt, "", store.EventThumbMeta{
		State: state, Error: lastErr, Source: "retry",
	}); err == nil {
		r.log.Info("event snapshot", "event", job.eventID, "lens", job.lens, "state", state,
			"reason", lastErr, "requested_by", requestedBy, "task_source", source,
			"attempt", attempt, "duration_ms", time.Since(started).Milliseconds(),
			"terminal", lastErr)
	}
}

// Errors returned by RequestThumbRepair for outcomes the HTTP layer has to
// distinguish (KJ-R52).
var (
	ErrThumbQueueFull   = errors.New("thumb repair: queue full")
	ErrThumbRateLimited = errors.New("thumb repair: rate limited")
)

// ThumbRepairResult is the outcome of one on-demand snapshot repair request.
type ThumbRepairResult struct {
	EventID       int64  `json:"event_id"`
	ThumbState    string `json:"thumb_state"`
	ThumbAttempt  int    `json:"thumb_attempt"`
	RequestedAtMS int64  `json:"requested_at_ms"`
	Accepted      bool   `json:"accepted"`
	Reason        string `json:"reason,omitempty"`
	RetryAfterMS  int64  `json:"retry_after_ms,omitempty"`
}

// RequestThumbRepair handles one explicit "重新生成快照" request for a single
// event. It never enqueues a second task for a pending event, never rewrites a
// ready snapshot, enforces a short per-event cooldown, and rolls a claimed
// pending row back to its terminal state when the queue refuses the job, so a
// full queue is never mistaken for "the source expired" (KJ-R52).
func (r *Runtime) RequestThumbRepair(ctx context.Context, id int64) (ThumbRepairResult, error) {
	if r.thumbs == nil {
		return ThumbRepairResult{}, errors.New("runtime: thumb manager is not running")
	}
	ev, err := r.st.GetEvent(ctx, id)
	if err != nil {
		return ThumbRepairResult{}, err
	}
	nowMS := time.Now().UnixMilli()
	claim, err := r.st.ClaimEventThumbRepair(ctx, id, nowMS, store.ThumbRetryCooldownMS)
	if err != nil {
		return ThumbRepairResult{}, err
	}
	res := ThumbRepairResult{
		EventID: id, ThumbState: claim.State, ThumbAttempt: claim.Attempt,
		RequestedAtMS: claim.RequestedAtMS, Accepted: claim.Accepted,
		Reason: claim.Reason, RetryAfterMS: claim.RetryAfterMS,
	}
	if !claim.Accepted {
		if claim.Reason == "rate_limited" {
			return res, ErrThumbRateLimited
		}
		return res, nil
	}
	job := thumbJob{
		eventID: id, lens: ev.LensID, atMS: ev.StartMS,
		source: "manual_retry", requestedBy: "ui",
	}
	ok, why := r.thumbs.enqueueJob(job)
	if !ok && why == "duplicate" {
		// A worker that just published this job's terminal state may not have
		// released its dedupe slot yet. Waiting briefly here keeps the newly
		// claimed pending row from being orphaned (KJ-R52).
		for i := 0; i < 50; i++ {
			select {
			case <-ctx.Done():
				i = 50
			case <-time.After(20 * time.Millisecond):
			}
			if ctx.Err() != nil {
				break
			}
			ok, why = r.thumbs.enqueueJob(job)
			if ok || why != "duplicate" {
				break
			}
		}
	}
	if !ok {
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = r.st.RevertEventThumbRepair(rctx, id, claim.Attempt, claim.OrigState, claim.OrigError, claim.PrevRequestedMS)
		cancel()
		res.Accepted = false
		res.ThumbState = claim.OrigState
		res.RequestedAtMS = claim.PrevRequestedMS
		if why == "queue_full" {
			res.Reason = "queue_full"
			res.RetryAfterMS = store.ThumbRetryCooldownMS
			r.log.Info("event snapshot repair", "event", id, "lens", ev.LensID,
				"requested_by", "ui", "source", "manual_retry", "attempt", claim.Attempt,
				"accepted", false, "reason", "queue_full")
			return res, ErrThumbQueueFull
		}
		res.Reason = why
		if res.Reason == "duplicate" {
			res.Reason = "task_busy"
		}
		if res.Reason == "" {
			res.Reason = "not_accepted"
		}
		return res, nil
	}
	r.log.Info("event snapshot repair", "event", id, "lens", ev.LensID,
		"requested_by", "ui", "source", "manual_retry", "attempt", claim.Attempt,
		"accepted", true, "state", ThumbPending, "requested_at_ms", nowMS)
	return res, nil
}
