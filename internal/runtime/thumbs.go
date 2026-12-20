package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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

func (tm *thumbManager) enqueue(job thumbJob) bool {
	tm.mu.Lock()
	if tm.ids[job.eventID] {
		tm.mu.Unlock()
		return false
	}
	if len(tm.queue) >= thumbQueueMax {
		tm.mu.Unlock()
		return false
	}
	tm.ids[job.eventID] = true
	tm.queue = append(tm.queue, job)
	tm.mu.Unlock()
	select {
	case tm.wake <- struct{}{}:
	default:
	}
	return true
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
	job := thumbJob{eventID: eventID, lens: lens, atMS: at.UnixMilli()}
	if !r.thumbs.enqueue(job) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = r.st.UpdateEventThumb(ctx, eventID, 0, "", store.EventThumbMeta{
			State: ThumbUnavailable, Error: ThumbErrSourceExpired, Source: "retry",
		})
		cancel()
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
			lastErr = ThumbErrSourceExpired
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
		dir := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(job.lens), time.Now().Format("20060102"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			lastErr = ThumbErrDir
			return true
		}
		path := filepath.Join(dir, fmt.Sprintf("%d-b.jpg", job.eventID))
		if err := os.WriteFile(path, data, 0o644); err != nil {
			lastErr = ThumbErrWrite
			return true
		}
		okp, pubErr := r.st.UpdateEventThumb(ctx, job.eventID, attempt, path, store.EventThumbMeta{
			State: ThumbReady, FrameMS: at, Source: "raw_segment",
		})
		if pubErr == nil && okp {
			r.log.Info("event snapshot", "event", job.eventID, "lens", job.lens, "state", ThumbReady, "source", "raw_segment")
			return true
		}
		os.Remove(path)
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
		r.log.Info("event snapshot", "event", job.eventID, "lens", job.lens, "state", state, "reason", lastErr)
	}
}
