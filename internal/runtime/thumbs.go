package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/decode"
	"kanjia/internal/motion"
	"kanjia/internal/store"
	"kanjia/internal/thumbverify"
)

// Snapshot (thumbnail) lifecycle states persisted on events.thumb_state.
// They are independent from the clip lifecycle: an event can have a ready
// snapshot and a pending clip, or a failed snapshot and a playable clip
// (KJ-R51).
const (
	ThumbErrNoBetterFrame = "no_better_frame"
)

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
	// On-demand single-event repair reasons (KJ-R52).
	ThumbErrNoSource           = "no_source"
	ThumbErrSegmentOpen        = "segment_open_timeout"
	ThumbErrQueueFull          = "queue_full"
	ThumbErrRateLimited        = "rate_limited"
	ThumbSkippedAlreadyReady   = "already_ready"
	ThumbSkippedAlreadyPending = "already_pending"
	// Dual-source / Rust verification reasons (KJ-R53).
	ThumbErrSourcePending          = "source_pending"
	ThumbErrCoverageUnknown        = "coverage_unknown"
	ThumbErrRepresentativeRequired = "representative_required"
	ThumbErrNoClipSource           = "no_clip_source"
	ThumbErrClipPending            = "clip_pending"
	ThumbErrTaskTimeout            = "task_timeout"
	ThumbErrTaskCancelled          = "task_cancelled"
	ThumbErrOrphanedTask           = "orphaned_task"
	ThumbErrAnchorGap              = "anchor_frame_gap"
	ThumbErrNoFrameAtAnchor        = "no_frame_at_anchor"
	ThumbErrSourceChanged          = "source_changed"
	ThumbErrClipDecode             = "clip_decode_failed"
	ThumbErrJPEGVerify             = "jpeg_verify_failed"
	ThumbErrVerifierDivergence     = "verifier_divergence"
	ThumbErrUnsafeSourcePath       = "unsafe_source_path"
)

// Snapshot source values persisted on events.thumb_source.
const (
	ThumbSourceTrigger        = "trigger_frame"
	ThumbSourceRawSegment     = "raw_segment"
	ThumbSourceClipAnchor     = "clip_anchor"
	ThumbSourceRepresentative = "event_clip_representative"
)

const (
	thumbBackfillTries = 3
	thumbQueueMax      = 128
	thumbJobTimeout    = 20 * time.Second
	thumbFinalizeGrace = 3 * time.Second
	thumbOrphanAfter   = 45 * time.Second
)

// thumbOutcome is the explainable result of writing the trigger frame.
type thumbOutcome struct {
	Path           string
	State          string
	Error          string
	Source         string
	FrameMS        int64
	SourceOffsetMS int64
	VerifyEngine   string
	VerifyMS       int64
	// Quality classifies the content of the cover image (KJ-R58-004).
	Quality string
	// Hash is the SHA-256 of the JPEG bytes that were stored (empty when no
	// image was written). It binds the cover row to the exact file (KJ-R64-005).
	Hash string
}

// thumbFileSeq makes trigger-frame file names unique even when several events
// (for example several rules on one frame) are written in the same millisecond
// (KJ-R58-004).
var thumbFileSeq atomic.Int64

// eventAnchorMS is the canonical event anchor: the persisted clip trigger
// anchor when known, else the tracker's first-seen media time, else the event
// start. It mirrors clipAnchorMS() used by the clip backfill (KJ-R53).
func eventAnchorMS(ev store.Event) int64 {
	if ev.ClipAnchorMS > 0 {
		return ev.ClipAnchorMS
	}
	if ev.FirstSeenMS > 0 {
		return ev.FirstSeenMS
	}
	return ev.StartMS
}

// verifier returns the process-wide snapshot verifier (Go fallback or the
// optional Rust media core), configured from storage settings.
func (r *Runtime) verifier() *thumbverify.Verifier {
	r.thumbVerifyOnce.Do(func() {
		if r.thumbVerify == nil {
			r.thumbVerify = thumbverify.NewVerifier(r.cfg.Storage.ThumbVerifyEngine, r.cfg.Storage.MediaCoreBin)
		}
	})
	return r.thumbVerify
}

// ThumbVerifyStats exposes the bounded snapshot verifier counters for the
// system info endpoint (engine, helper version, calls, fallbacks, divergences).
func (r *Runtime) ThumbVerifyStats() map[string]any {
	v := r.verifier()
	if v == nil {
		return map[string]any{"engine": "go", "protocol": thumbverify.Protocol}
	}
	return v.Stats()
}

// writeThumbResult stores the triggering frame as a JPEG thumbnail and says
// what happened. A failure is never silent: the event row receives the state
// and a reason code so the cover can explain itself instead of just being
// blank (KJ-R51). The trigger frame is validated with the in-process Go full
// decode only; the Rust helper never runs on the realtime event path (KJ-R53).
func (r *Runtime) writeThumbResult(lens string, f decode.Frame, dets []ai.Detection) thumbOutcome {
	if len(f.RGB) == 0 {
		return thumbOutcome{State: ThumbPending, Error: ThumbErrNoRGBFrame}
	}
	if f.W <= 0 || f.H <= 0 {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrInvalidDims}
	}
	if decode.IsConcealment(f.RGB) {
		return thumbOutcome{State: ThumbPending, Error: ThumbErrConcealment}
	}
	data, err := encodeJPEG(f, dets, 80)
	if err != nil {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrJPEGEncode}
	}
	v := thumbverify.DecodeGo(data)
	if !v.OK {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrJPEGVerify, VerifyEngine: "go", VerifyMS: v.ElapsedMS}
	}
	dir := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(lens), time.Now().Format("20060102"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrDir, VerifyEngine: "go", VerifyMS: v.ElapsedMS}
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-%d.jpg", time.Now().UnixMilli(), thumbFileSeq.Add(1)))
	fh, oerr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if oerr != nil {
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrWrite, VerifyEngine: "go", VerifyMS: v.ElapsedMS}
	}
	if _, werr := fh.Write(data); werr != nil {
		_ = fh.Close()
		_ = os.Remove(path)
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrWrite, VerifyEngine: "go", VerifyMS: v.ElapsedMS}
	}
	if cerr := fh.Close(); cerr != nil {
		_ = os.Remove(path)
		return thumbOutcome{State: ThumbFailed, Error: ThumbErrWrite, VerifyEngine: "go", VerifyMS: v.ElapsedMS}
	}
	quality := "unverified"
	if len(dets) > 0 {
		quality = "target_present"
	}
	return thumbOutcome{
		Path: path, State: ThumbReady, Source: ThumbSourceTrigger, FrameMS: f.At.UnixMilli(),
		VerifyEngine: "go", VerifyMS: v.ElapsedMS, Quality: quality, Hash: thumbHashOf(data),
	}
}

// thumbHashOf binds a stored JPEG to its bytes (KJ-R65-005).
func thumbHashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// triggerThumbQuality decides the cover quality of a trigger-frame snapshot:
// a verified JPEG written on the very frame the motion classifier confirmed
// is motion_confirmed (KJ-R64-005); anything else keeps the writer's label.
func triggerThumbQuality(tr thumbOutcome, motionQuality string) string {
	if tr.State == ThumbReady && motionQuality == "confirmed_motion" {
		return "motion_confirmed"
	}
	return tr.Quality
}

// thumbEvidence is the bounded provenance stored with an automatically written
// cover (KJ-R64-005): the motion classification of the very frame that became
// the cover, the detector grid metrics, the frame identity and the hash of the
// stored JPEG. It never carries pixels.
type thumbEvidence struct {
	V             int     `json:"v"`
	Quality       string  `json:"quality,omitempty"`
	MotionQuality string  `json:"motion_quality,omitempty"`
	MotionReason  string  `json:"motion_reason,omitempty"`
	Changed       int     `json:"changed"`
	Connected     int     `json:"connected"`
	Score         float64 `json:"score"`
	Grid          string  `json:"grid,omitempty"`
	FrameMS       int64   `json:"frame_ms"`
	FrameSeq      int64   `json:"frame_seq,omitempty"`
	Hash          string  `json:"hash,omitempty"`
	VerifyEngine  string  `json:"verify_engine,omitempty"`
	VerifyMS      int64   `json:"verify_ms,omitempty"`
	State         string  `json:"state,omitempty"`
	Error         string  `json:"error,omitempty"`
}

// motionThumbEvidence builds the compact JSON provenance for a motion-triggered
// cover. Unmarshal errors are impossible for this fixed struct; a marshal error
// yields an empty string rather than failing the event.
func motionThumbEvidence(tr thumbOutcome, motionQuality, motionReason string, mm motion.Metrics, frameSeq int64) string {
	b, err := json.Marshal(thumbEvidence{
		V: 1, Quality: tr.Quality, MotionQuality: motionQuality, MotionReason: motionReason,
		Changed: mm.Changed, Connected: mm.Connected, Score: mm.Score,
		Grid:    fmt.Sprintf("%dx%d", motion.GridN, motion.GridN),
		FrameMS: tr.FrameMS, FrameSeq: frameSeq, Hash: tr.Hash,
		VerifyEngine: tr.VerifyEngine, VerifyMS: tr.VerifyMS, State: tr.State, Error: tr.Error,
	})
	if err != nil {
		return ""
	}
	return string(b)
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
	// mode is "anchor" (default) or "representative" (KJ-R53).
	mode string
	// token is the CAS attempt already claimed by the requester. Zero means
	// the worker claims it itself (automatic bounded backfill).
	token int
	// reselect keeps the previous snapshot on failure (KJ-R58-004).
	origState       string
	origError       string
	prevRequestedMS int64
	prevMode        string
}

// thumbManager runs the bounded snapshot recovery: one serialised worker so a
// burst of events never spawns N ffmpeg processes, bounded attempts, and a
// periodic orphan reconciliation that closes pending rows whose owner is gone.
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

func (tm *thumbManager) enqueue(job thumbJob) bool {
	ok, _ := tm.enqueueJob(job)
	return ok
}

func (tm *thumbManager) forget(id int64) {
	tm.mu.Lock()
	delete(tm.ids, id)
	tm.mu.Unlock()
}

func (tm *thumbManager) active(id int64) bool {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.ids[id]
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
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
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
		case <-ticker.C:
			tm.rt.reconcileOrphanThumbs()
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

// reconcileOrphanThumbs closes pending snapshot rows that no live worker owns
// (timeout, crash, or a late finalize that could not run). Active and queued
// jobs keep their dedupe slot and are skipped; the reconciliation is bounded
// and idempotent and never touches ready snapshots (KJ-R53).
func (r *Runtime) reconcileOrphanThumbs() {
	if r.thumbs == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, err := r.st.PendingThumbRows(ctx, time.Now().Add(-thumbOrphanAfter).UnixMilli(), 100)
	if err != nil {
		return
	}
	for _, row := range rows {
		if r.thumbs.active(row.ID) {
			continue
		}
		ok, ferr := r.st.FailPendingThumb(ctx, row.ID, ThumbErrTaskTimeout)
		if ferr == nil && ok {
			r.log.Info("event snapshot", "event", row.ID, "state", ThumbUnavailable,
				"reason", ThumbErrTaskTimeout, "terminal", ThumbErrOrphanedTask)
		}
	}
}

// scheduleThumbBackfill queues a pending snapshot for bounded recovery.
func (r *Runtime) scheduleThumbBackfill(eventID int64, lens string, at time.Time) {
	if r.thumbs == nil || eventID <= 0 || lens == "" {
		return
	}
	job := thumbJob{eventID: eventID, lens: lens, atMS: at.UnixMilli(), source: "trigger_frame", requestedBy: "system", mode: "anchor"}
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

// rawSegmentForAnchor finds a saved raw segment of lens whose index interval
// strictly covers anchorMS. The file must resolve inside the recordings root.
func (r *Runtime) rawSegmentForAnchor(ctx context.Context, lens string, anchorMS int64) (store.Segment, bool) {
	if lens == "" || anchorMS <= 0 {
		return store.Segment{}, false
	}
	segs, err := r.st.SegmentsBetween(ctx, anchorMS-1, anchorMS+1)
	if err != nil {
		return store.Segment{}, false
	}
	roots := []string{r.cfg.Storage.RecordingsDir, r.cfg.Storage.ArchiveDir}
	for _, sg := range segs {
		if sg.LensID != lens || sg.Path == "" || !sg.Closed || sg.Error != "" {
			continue
		}
		if !(sg.StartMS <= anchorMS && anchorMS < sg.EndMS) {
			continue
		}
		for _, root := range roots {
			if root == "" {
				continue
			}
			if _, _, serr := safeMediaFile(root, sg.Path); serr == nil {
				return sg, true
			}
		}
	}
	return store.Segment{}, false
}

// resolveThumbSource decides, on the server, which source can provide a frame
// for this event. It never invents coverage and never downgrades a default
// anchor request to a representative cover (KJ-R53).
func (r *Runtime) resolveThumbSource(ctx context.Context, ev store.Event, mode string) thumbSource {
	anchor := eventAnchorMS(ev)
	clipPlayable := ev.ClipPath != "" && (ev.ClipStatus == "ready" || ev.ClipStatus == "partial" || ev.ClipStatus == "")
	if clipPlayable {
		if _, _, err := safeMediaFile(r.cfg.ClipsDir(), ev.ClipPath); err != nil {
			clipPlayable = false
		}
	}
	clipPending := ev.ClipStatus == "pending" || ev.ClipStatus == "collecting" || ev.ClipStatus == "processing" || ev.ClipStatus == "queued"
	if mode == "representative" {
		if clipPlayable {
			return thumbSource{Kind: "clip_representative", Path: ev.ClipPath, AnchorMS: anchor, ClipTaskGen: ev.ClipTaskGen}
		}
		if clipPending {
			return thumbSource{Kind: "none", Reason: ThumbErrClipPending}
		}
		return thumbSource{Kind: "none", Reason: ThumbErrNoClipSource}
	}
	if raw, ok := r.rawSegmentForAnchor(ctx, ev.LensID, anchor); ok {
		return thumbSource{Kind: "raw_anchor", Path: raw.Path, MediaStartMS: raw.StartMS, AnchorMS: anchor}
	}
	if clipPlayable {
		verified := ev.ClipStatus == "ready" &&
			ev.ClipActualFromMS > 0 && ev.ClipActualToMS > ev.ClipActualFromMS &&
			ev.ClipAnchorMS >= ev.ClipActualFromMS && ev.ClipAnchorMS < ev.ClipActualToMS &&
			ev.ClipAnchorMS == anchor &&
			ev.ClipDurationMS > 0 &&
			abs64((ev.ClipActualToMS-ev.ClipActualFromMS)-ev.ClipDurationMS) <= 1500 &&
			ev.ClipSource != ""
		if verified {
			return thumbSource{Kind: "clip_anchor", Path: ev.ClipPath, MediaStartMS: ev.ClipActualFromMS, AnchorMS: anchor, ClipTaskGen: ev.ClipTaskGen}
		}
		return thumbSource{Kind: "clip_representative", Reason: ThumbErrRepresentativeRequired, Path: ev.ClipPath, AnchorMS: anchor, ClipTaskGen: ev.ClipTaskGen}
	}
	if clipPending {
		return thumbSource{Kind: "none", Reason: ThumbErrSourcePending}
	}
	if ev.RawStatus == "pending" {
		return thumbSource{Kind: "none", Reason: ThumbErrSourcePending}
	}
	if ev.RawStatus == "unknown" || ev.RawStatus == "" {
		return thumbSource{Kind: "none", Reason: ThumbErrCoverageUnknown}
	}
	return thumbSource{Kind: "none", Reason: ThumbErrNoSource}
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// thumbErrFromFrameErr maps an extraction error to a stable reason code.
func thumbErrFromFrameErr(err error, kind string) string {
	switch {
	case errors.Is(err, errThumbAnchorGap):
		return ThumbErrAnchorGap
	case errors.Is(err, errThumbNoFrame):
		if kind == "clip_representative" {
			return ThumbErrClipDecode
		}
		return ThumbErrNoFrameAtAnchor
	case errors.Is(err, errThumbSourceChanged):
		return ThumbErrSourceChanged
	case errors.Is(err, errThumbUnsafePath):
		return ThumbErrUnsafeSourcePath
	case errors.Is(err, errThumbProbe), errors.Is(err, errThumbDecode):
		if kind == "clip_anchor" || kind == "clip_representative" {
			return ThumbErrClipDecode
		}
		return ThumbErrSourceExpired
	default:
		if kind == "clip_anchor" || kind == "clip_representative" {
			return ThumbErrClipDecode
		}
		return ThumbErrSourceExpired
	}
}

func thumbErrIsFailed(code string) bool {
	switch code {
	case ThumbErrJPEGEncode, ThumbErrDir, ThumbErrWrite, ThumbErrJPEGVerify, ThumbErrVerifierDivergence, ThumbErrClipDecode, ThumbErrUnsafeSourcePath:
		return true
	}
	return false
}

// backfillThumb attempts the bounded recovery of one snapshot from the raw
// anchor, a trustworthy clip anchor, or (explicit mode only) a representative
// cover from the event clip. It publishes exactly one terminal state under the
// CAS attempt it owns, so an older or duplicate worker can never overwrite a
// newer result (KJ-R52/KJ-R53).
func (r *Runtime) backfillThumb(job thumbJob) {
	ctx, cancel := context.WithTimeout(context.Background(), thumbJobTimeout)
	defer cancel()
	sourceName := job.source
	if sourceName == "" {
		sourceName = "retry"
	}
	requestedBy := job.requestedBy
	if requestedBy == "" {
		requestedBy = "system"
	}
	mode := job.mode
	if mode == "" {
		mode = "anchor"
	}
	if mode == "reselect" {
		r.reselectThumb(job)
		return
	}
	started := time.Now()
	attempt := job.token
	if attempt <= 0 {
		a, ok, err := r.st.ClaimEventThumb(ctx, job.eventID)
		if err != nil || !ok {
			return
		}
		attempt = a
	}
	finalize := func(state, code string) {
		fctx, fcancel := context.WithTimeout(context.Background(), thumbFinalizeGrace)
		defer fcancel()
		_, uerr := r.st.UpdateEventThumb(fctx, job.eventID, attempt, "", store.EventThumbMeta{
			State: state, Error: code, Source: sourceName,
		})
		if uerr == nil {
			r.log.Info("event snapshot", "event", job.eventID, "lens", job.lens, "state", state,
				"reason", code, "requested_by", requestedBy, "task_source", sourceName,
				"attempt", attempt, "duration_ms", time.Since(started).Milliseconds(), "terminal", code)
		}
	}
	if r.Stopping() {
		finalize(ThumbUnavailable, ThumbErrTaskCancelled)
		return
	}
	ev, err := r.st.GetEvent(ctx, job.eventID)
	if err != nil {
		finalize(ThumbUnavailable, ThumbErrNoSource)
		return
	}
	src := r.resolveThumbSource(ctx, ev, mode)
	if mode == "anchor" && src.Kind != "raw_anchor" && src.Kind != "clip_anchor" {
		code := src.Reason
		if code == "" {
			code = ThumbErrNoSource
		}
		finalize(ThumbUnavailable, code)
		return
	}
	if mode == "representative" && src.Kind != "clip_representative" {
		code := src.Reason
		if code == "" {
			code = ThumbErrNoClipSource
		}
		finalize(ThumbUnavailable, code)
		return
	}
	lastErr := ""
	deadlineHit := false
	for i := 1; i <= thumbBackfillTries; i++ {
		if r.Stopping() {
			finalize(ThumbUnavailable, ThumbErrTaskCancelled)
			return
		}
		if ctx.Err() != nil {
			deadlineHit = true
			break
		}
		var fr thumbFrameResult
		var ferr error
		if mode == "representative" {
			fr, ferr = r.extractRepresentativeFrame(ctx, src, i)
		} else {
			fr, ferr = r.extractAnchorFrame(ctx, src, src.AnchorMS)
		}
		if ferr != nil {
			lastErr = thumbErrFromFrameErr(ferr, src.Kind)
			if ctx.Err() != nil {
				deadlineHit = true
				break
			}
			if i < thumbBackfillTries {
				select {
				case <-time.After(time.Duration(i) * time.Second):
				case <-ctx.Done():
					deadlineHit = true
				case <-r.thumbs.stop:
					finalize(ThumbUnavailable, ThumbErrTaskCancelled)
					return
				}
			}
			continue
		}
		if decode.IsConcealment(fr.RGB) {
			lastErr = ThumbErrConcealment
			continue
		}
		f := decode.Frame{RGB: fr.RGB, W: fr.W, H: fr.H, At: time.UnixMilli(fr.FrameWallMS)}
		data, encErr := encodeJPEG(f, nil, 80)
		if encErr != nil {
			finalize(ThumbFailed, ThumbErrJPEGEncode)
			return
		}
		vres := r.verifier().Verify(ctx, data)
		if !vres.OK {
			code := ThumbErrJPEGVerify
			if vres.Reason == thumbverify.ReasonDivergence {
				code = ThumbErrVerifierDivergence
			}
			r.log.Info("event snapshot verify", "event", job.eventID, "engine", vres.Engine,
				"protocol", thumbverify.Protocol, "validation_result", "invalid", "reason", vres.Reason,
				"elapsed_ms", vres.ElapsedMS, "fallback_reason", vres.Fallback)
			finalize(ThumbFailed, code)
			return
		}
		r.log.Info("event snapshot verify", "event", job.eventID, "engine", vres.Engine,
			"protocol", thumbverify.Protocol, "validation_result", "ok", "elapsed_ms", vres.ElapsedMS,
			"fallback_reason", vres.Fallback)
		// Re-check source identity before publishing (clip regeneration race).
		if src.Kind == "clip_anchor" || src.Kind == "clip_representative" {
			ev2, gerr := r.st.GetEvent(ctx, job.eventID)
			if gerr != nil || ev2.ClipPath != src.Path || ev2.ClipTaskGen != src.ClipTaskGen {
				finalize(ThumbUnavailable, ThumbErrSourceChanged)
				return
			}
		}
		dir := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(job.lens), time.Now().Format("20060102"))
		if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
			finalize(ThumbFailed, ThumbErrDir)
			return
		}
		path := filepath.Join(dir, fmt.Sprintf("%d-b%d.jpg", job.eventID, attempt))
		fh, openErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if openErr != nil {
			finalize(ThumbFailed, ThumbErrWrite)
			return
		}
		if _, werr := fh.Write(data); werr != nil {
			_ = fh.Close()
			_ = os.Remove(path)
			finalize(ThumbFailed, ThumbErrWrite)
			return
		}
		if cerr := fh.Close(); cerr != nil {
			_ = os.Remove(path)
			finalize(ThumbFailed, ThumbErrWrite)
			return
		}
		frameMS := fr.FrameWallMS
		if mode == "representative" {
			frameMS = 0
		}
		meta := store.EventThumbMeta{
			State: ThumbReady, Error: "", FrameMS: frameMS, Source: thumbSourceType(src.Kind),
			SourceOffsetMS: fr.OffsetMS, VerifyEngine: vres.Engine, VerifyMS: vres.ElapsedMS,
			Quality: qualityOfEvent(ev, mode), Hash: thumbHashOf(data),
		}
		okp, pubErr := r.st.UpdateEventThumb(ctx, job.eventID, attempt, path, meta)
		if pubErr == nil && okp {
			r.log.Info("event snapshot", "event", job.eventID, "lens", job.lens, "state", ThumbReady,
				"source", meta.Source, "requested_by", requestedBy, "task_source", sourceName,
				"attempt", attempt, "duration_ms", time.Since(started).Milliseconds(),
				"terminal", "ready", "frame_ms", frameMS, "offset_ms", fr.OffsetMS,
				"verify_engine", vres.Engine)
			return
		}
		_ = os.Remove(path)
		if pubErr != nil {
			finalize(ThumbFailed, ThumbErrWrite)
			return
		}
		r.log.Info("event snapshot", "event", job.eventID, "lens", job.lens, "state", "discarded",
			"reason", "attempt_superseded", "requested_by", requestedBy, "task_source", sourceName, "attempt", attempt)
		return
	}
	if deadlineHit || ctx.Err() != nil {
		finalize(ThumbUnavailable, ThumbErrTaskTimeout)
		return
	}
	if r.Stopping() {
		finalize(ThumbUnavailable, ThumbErrTaskCancelled)
		return
	}
	if lastErr == "" {
		lastErr = ThumbErrSourceExpired
	}
	state := ThumbUnavailable
	if thumbErrIsFailed(lastErr) {
		state = ThumbFailed
	}
	finalize(state, lastErr)
}

func qualityOfEvent(ev store.Event, mode string) string {
	if mode == "representative" {
		return "representative"
	}
	if ev.Type == "motion" {
		return "motion_nearby"
	}
	return "unverified"
}

// coverEvidence is the bounded, explainable result of comparing a candidate
// frame with a nearby previous frame. A real moving object changes one
// localized connected region; a global exposure/shadow change or a static
// textured background does not produce the same evidence (KJ-R59-003).
type coverEvidence struct {
	ChangedRatio float64
	RegionRatio  float64
	Luma         float64
	Score        float64
	OK           bool
}

// coverEvidenceOf compares cur with the previous frame prev on a coarse luma
// grid and measures the largest 4-connected changed region. This is a
// heuristic for picking a candidate with localized motion; it never claims a
// target class was recognised.
func coverEvidenceOf(cur, prev []byte, w, h int) coverEvidence {
	const cell = 8
	if w < 16 || h < 16 || len(cur) < w*h*3 || len(prev) < w*h*3 {
		return coverEvidence{}
	}
	cols, rows := w/cell, h/cell
	if cols < 2 || rows < 2 {
		return coverEvidence{}
	}
	lmat := func(rgb []byte) []int {
		out := make([]int, cols*rows)
		for cy := 0; cy < rows; cy++ {
			for cx := 0; cx < cols; cx++ {
				sum := 0
				for y := cy * cell; y < (cy+1)*cell; y++ {
					for x := cx * cell; x < (cx+1)*cell; x++ {
						i := (y*w + x) * 3
						sum += (int(rgb[i])*299 + int(rgb[i+1])*587 + int(rgb[i+2])*114) / 1000
					}
				}
				out[cy*cols+cx] = sum / (cell * cell)
			}
		}
		return out
	}
	a, b := lmat(cur), lmat(prev)
	changed := make([]bool, cols*rows)
	changedN := 0
	sumL := 0
	for i := range a {
		sumL += a[i]
		if absInt(a[i]-b[i]) >= 12 {
			changed[i] = true
			changedN++
		}
	}
	if changedN == 0 {
		return coverEvidence{}
	}
	seen := make([]bool, cols*rows)
	best := 0
	stack := make([]int, 0, 64)
	for i := range changed {
		if !changed[i] || seen[i] {
			continue
		}
		seen[i] = true
		stack = append(stack[:0], i)
		size := 0
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			size++
			cx, cy := j%cols, j/cols
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nx, ny := cx+d[0], cy+d[1]
				if nx < 0 || ny < 0 || nx >= cols || ny >= rows {
					continue
				}
				k := ny*cols + nx
				if changed[k] && !seen[k] {
					seen[k] = true
					stack = append(stack, k)
				}
			}
		}
		if size > best {
			best = size
		}
	}
	total := float64(cols * rows)
	ev := coverEvidence{
		ChangedRatio: float64(changedN) / total,
		RegionRatio:  float64(best) / total,
		Luma:         float64(sumL) / total,
		OK:           true,
	}
	// Down-weight global exposure/shadow changes that touch most of the
	// frame; localized motion keeps a small connected region.
	localized := ev.ChangedRatio <= 0.5
	ev.Score = 100*ev.RegionRatio + 40*ev.ChangedRatio
	if !localized {
		// A change touching most of the frame is more likely exposure, shadow
		// or lighting than a moving object: it yields no motion evidence.
		ev.Score = 0
	}
	return ev
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// reselectThumb picks the busiest decodable frame inside the event window and
// atomically replaces the cover; on any failure the previous cover and state
// are restored (KJ-R58-004).
func (r *Runtime) reselectThumb(job thumbJob) {
	ctx, cancel := context.WithTimeout(context.Background(), thumbJobTimeout)
	defer cancel()
	started := time.Now()
	revert := func(reason string) {
		fctx, fcancel := context.WithTimeout(context.Background(), thumbFinalizeGrace)
		defer fcancel()
		_, _ = r.st.RevertEventThumbRepair(fctx, job.eventID, job.token, job.origState, job.origError, job.prevRequestedMS, job.prevMode)
		r.log.Info("event snapshot reselect", "event", job.eventID, "lens", job.lens,
			"state", job.origState, "reason", reason, "duration_ms", time.Since(started).Milliseconds())
	}
	if r.Stopping() {
		revert(ThumbErrTaskCancelled)
		return
	}
	ev, err := r.st.GetEvent(ctx, job.eventID)
	if err != nil {
		revert(ThumbErrNoSource)
		return
	}
	// A cover already classified as real trigger content is not replaced by an
	// automatic reselect (KJ-R59-003): keep the better old cover.
	if ev.ThumbQuality == "trigger_visible" || ev.ThumbQuality == "target_present" {
		revert(ThumbErrNoBetterFrame)
		return
	}
	src := r.resolveThumbSource(ctx, ev, "anchor")
	if src.Kind != "raw_anchor" && src.Kind != "clip_anchor" && src.Kind != "clip_representative" {
		revert(ThumbErrNoSource)
		return
	}
	var root string
	switch src.Kind {
	case "raw_anchor":
		root = r.cfg.Storage.RecordingsDir
	default:
		root = r.cfg.ClipsDir()
	}
	real, before, err := safeMediaFile(root, src.Path)
	if err != nil {
		revert(ThumbErrNoSource)
		return
	}
	from := ev.StartMS
	to := ev.EndMS
	if to <= from {
		to = from + 1000
	}
	if from < src.MediaStartMS {
		from = src.MediaStartMS
	}
	if to <= from {
		revert(ThumbErrNoBetterFrame)
		return
	}
	const candidates = 5
	bestScore := -1.0
	var bestRGB []byte
	var bestW, bestH int
	var bestOff float64
	for i := 0; i < candidates; i++ {
		tms := from + (to-from)*int64(i)/(candidates-1)
		off := float64(tms-src.MediaStartMS) / 1000
		if off < 0 {
			continue
		}
		rgb, w, h, ferr := r.extractFrameAt(ctx, real, off)
		if ferr != nil || decode.IsConcealment(rgb) {
			continue
		}
		// Compare against a nearby previous frame to find localized change.
		prevOff := off - 1.0
		if prevOff < 0 {
			prevOff = 0
		}
		if prevOff == off {
			continue
		}
		prevRGB, pw, ph, perr := r.extractFrameAt(ctx, real, prevOff)
		if perr != nil || pw != w || ph != h || decode.IsConcealment(prevRGB) {
			continue
		}
		evd := coverEvidenceOf(rgb, prevRGB, w, h)
		if !evd.OK || evd.ChangedRatio < 0.01 || evd.RegionRatio < 0.02 || evd.ChangedRatio > 0.5 {
			continue
		}
		if evd.Luma < 12 || evd.Luma > 248 {
			continue
		}
		// Slight preference for candidates close to the event anchor, but
		// localized motion evidence dominates.
		anchorOff := float64(eventAnchorMS(ev)-src.MediaStartMS) / 1000
		dist := off - anchorOff
		if dist < 0 {
			dist = -dist
		}
		sc := evd.Score + 2.0/(1.0+dist)
		if sc > bestScore {
			bestScore, bestRGB, bestW, bestH, bestOff = sc, rgb, w, h, off
		}
	}
	if bestRGB == nil || bestScore < 3.0 {
		revert(ThumbErrNoBetterFrame)
		return
	}
	f := decode.Frame{RGB: bestRGB, W: bestW, H: bestH, At: time.Now()}
	data, encErr := encodeJPEG(f, nil, 80)
	if encErr != nil {
		revert(ThumbErrJPEGEncode)
		return
	}
	vres := r.verifier().Verify(ctx, data)
	if !vres.OK {
		revert(ThumbErrJPEGVerify)
		return
	}
	after, serr := os.Stat(real)
	if serr != nil || !sameFileIdentity(before, after) {
		revert(ThumbErrSourceExpired)
		return
	}
	dir := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(job.lens), time.Now().Format("20060102"))
	if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
		revert(ThumbErrDir)
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-r%d.jpg", job.eventID, job.token))
	fh, openErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if openErr != nil {
		revert(ThumbErrWrite)
		return
	}
	if _, werr := fh.Write(data); werr != nil {
		_ = fh.Close()
		_ = os.Remove(path)
		revert(ThumbErrWrite)
		return
	}
	if cerr := fh.Close(); cerr != nil {
		_ = os.Remove(path)
		revert(ThumbErrWrite)
		return
	}
	// The selection is based on localized adjacent-frame change, not on a
	// target-class detection: report motion_nearby for motion events and keep
	// target events honest as unverified unless a same-frame detection exists.
	quality := "unverified"
	if ev.Type == "motion" {
		quality = "motion_nearby"
	}
	meta := store.EventThumbMeta{
		State: ThumbReady, Error: "", FrameMS: 0, Source: thumbSourceType(src.Kind),
		SourceOffsetMS: int64(bestOff*1000 + 0.5), VerifyEngine: vres.Engine, VerifyMS: vres.ElapsedMS,
		Quality: quality, Hash: thumbHashOf(data),
	}
	okp, pubErr := r.st.UpdateEventThumb(ctx, job.eventID, job.token, path, meta)
	if pubErr != nil || !okp {
		_ = os.Remove(path)
		revert(ThumbErrWrite)
		return
	}
	if ev.ThumbPath != "" && ev.ThumbPath != path {
		if _, _, perr := safeMediaFile(r.cfg.ThumbsDir(), ev.ThumbPath); perr == nil {
			_ = os.Remove(ev.ThumbPath)
		}
	}
	r.log.Info("event snapshot reselect", "event", job.eventID, "lens", job.lens, "state", ThumbReady,
		"source", meta.Source, "offset_ms", meta.SourceOffsetMS, "quality", quality,
		"score", bestScore, "duration_ms", time.Since(started).Milliseconds())
}

// RequestThumbReselect asks for a new cover for an event whose cover is
// already ready (for example a decodable but empty frame). The old cover is
// preserved unless a new candidate passes validation and CAS publication.
func (r *Runtime) RequestThumbReselect(ctx context.Context, id int64) (ThumbRepairResult, error) {
	if r.thumbs == nil {
		return ThumbRepairResult{}, errors.New("runtime: thumb manager is not running")
	}
	ev, err := r.st.GetEvent(ctx, id)
	if err != nil {
		return ThumbRepairResult{}, err
	}
	if ev.ThumbState != ThumbReady || ev.ThumbPath == "" {
		return ThumbRepairResult{EventID: id, ThumbState: ev.ThumbState, ThumbAttempt: ev.ThumbAttempt,
			RequestedAtMS: ev.ThumbRequestedMS, Accepted: false, Reason: "not_ready"}, nil
	}
	src := r.resolveThumbSource(ctx, ev, "anchor")
	if src.Kind == "none" {
		reason := src.Reason
		if reason == "" {
			reason = ThumbErrNoSource
		}
		return ThumbRepairResult{EventID: id, ThumbState: ev.ThumbState, ThumbAttempt: ev.ThumbAttempt,
			RequestedAtMS: ev.ThumbRequestedMS, Accepted: false, Reason: reason}, nil
	}
	nowMS := time.Now().UnixMilli()
	claim, err := r.st.ClaimEventThumbRepairEx(ctx, id, nowMS, store.ThumbRetryCooldownMS, true, ev.ThumbPath, "reselect")
	if err != nil {
		return ThumbRepairResult{}, err
	}
	res := ThumbRepairResult{
		EventID: id, ThumbState: claim.State, ThumbAttempt: claim.Attempt,
		RequestedAtMS: claim.RequestedAtMS, Accepted: claim.Accepted, Reason: claim.Reason,
		RetryAfterMS: claim.RetryAfterMS,
	}
	if !claim.Accepted {
		if claim.Reason == "rate_limited" {
			return res, ErrThumbRateLimited
		}
		return res, nil
	}
	job := thumbJob{
		eventID: id, lens: ev.LensID, atMS: eventAnchorMS(ev),
		source: "manual_reselect", requestedBy: "ui", mode: "reselect", token: claim.Attempt,
		origState: claim.OrigState, origError: claim.OrigError,
		prevRequestedMS: claim.PrevRequestedMS, prevMode: claim.PrevMode,
	}
	ok, why := r.thumbs.enqueueJob(job)
	if !ok {
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = r.st.RevertEventThumbRepair(rctx, id, claim.Attempt, claim.OrigState, claim.OrigError, claim.PrevRequestedMS, claim.PrevMode)
		cancel()
		res.Accepted = false
		res.ThumbState = claim.OrigState
		res.RequestedAtMS = claim.PrevRequestedMS
		if why == "queue_full" {
			res.Reason = "queue_full"
			res.RetryAfterMS = store.ThumbRetryCooldownMS
			return res, ErrThumbQueueFull
		}
		if why == "" {
			why = "not_accepted"
		}
		res.Reason = why
		return res, nil
	}
	r.log.Info("event snapshot reselect", "event", id, "lens", ev.LensID, "requested_by", "ui",
		"attempt", claim.Attempt, "accepted", true)
	return res, nil
}

// Errors returned by RequestThumbRepair for outcomes the HTTP layer has to
// distinguish (KJ-R52/KJ-R53).
var (
	ErrThumbQueueFull   = errors.New("thumb repair: queue full")
	ErrThumbRateLimited = errors.New("thumb repair: rate limited")
	ErrThumbBadMode     = errors.New("thumb repair: unsupported mode")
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

// RequestThumbRepair handles the default (anchor) single-event repair request.
func (r *Runtime) RequestThumbRepair(ctx context.Context, id int64) (ThumbRepairResult, error) {
	return r.RequestThumbRepairMode(ctx, id, "anchor")
}

// RequestThumbRepairMode handles one explicit snapshot repair request for a
// single event. mode is "anchor" (default: raw anchor or trustworthy clip
// anchor only, never silently downgraded) or "representative" (explicit cover
// from the event clip, labelled as not the trigger-time frame).
func (r *Runtime) RequestThumbRepairMode(ctx context.Context, id int64, mode string) (ThumbRepairResult, error) {
	if mode == "" {
		mode = "anchor"
	}
	if mode != "anchor" && mode != "representative" {
		return ThumbRepairResult{}, ErrThumbBadMode
	}
	if r.thumbs == nil {
		return ThumbRepairResult{}, errors.New("runtime: thumb manager is not running")
	}
	ev, err := r.st.GetEvent(ctx, id)
	if err != nil {
		return ThumbRepairResult{}, err
	}
	allowInvalidReady := false
	if ev.ThumbState == ThumbReady || ev.ThumbState == "" {
		if ev.ThumbPath != "" {
			if ok, _ := thumbverify.CheckFileFull(ev.ThumbPath); ok {
				return ThumbRepairResult{
					EventID: id, ThumbState: ThumbReady, ThumbAttempt: ev.ThumbAttempt,
					RequestedAtMS: ev.ThumbRequestedMS, Accepted: false, Reason: ThumbSkippedAlreadyReady,
				}, nil
			}
			// Persisted ready but the file is missing or not a decodable JPEG:
			// allow the controlled CAS back to pending (KJ-R53-002).
			allowInvalidReady = true
		}
	}
	src := r.resolveThumbSource(ctx, ev, mode)
	if mode == "anchor" && src.Kind != "raw_anchor" && src.Kind != "clip_anchor" {
		reason := src.Reason
		if reason == "" {
			reason = ThumbErrNoSource
		}
		return ThumbRepairResult{EventID: id, ThumbState: ev.ThumbState, RequestedAtMS: ev.ThumbRequestedMS, Accepted: false, Reason: reason}, nil
	}
	if mode == "representative" && src.Kind != "clip_representative" {
		reason := src.Reason
		if reason == "" {
			reason = ThumbErrNoClipSource
		}
		return ThumbRepairResult{EventID: id, ThumbState: ev.ThumbState, RequestedAtMS: ev.ThumbRequestedMS, Accepted: false, Reason: reason}, nil
	}
	nowMS := time.Now().UnixMilli()
	claim, err := r.st.ClaimEventThumbRepairEx(ctx, id, nowMS, store.ThumbRetryCooldownMS, allowInvalidReady, ev.ThumbPath, mode)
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
		eventID: id, lens: ev.LensID, atMS: eventAnchorMS(ev),
		source: "manual_retry", requestedBy: "ui", mode: mode, token: claim.Attempt,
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
		_, _ = r.st.RevertEventThumbRepair(rctx, id, claim.Attempt, claim.OrigState, claim.OrigError, claim.PrevRequestedMS, claim.PrevMode)
		cancel()
		res.Accepted = false
		res.ThumbState = claim.OrigState
		res.RequestedAtMS = claim.PrevRequestedMS
		if why == "queue_full" {
			res.Reason = "queue_full"
			res.RetryAfterMS = store.ThumbRetryCooldownMS
			r.log.Info("event snapshot repair", "event", id, "lens", ev.LensID,
				"requested_by", "ui", "source", "manual_retry", "mode", mode, "attempt", claim.Attempt,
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
		"requested_by", "ui", "source", "manual_retry", "mode", mode, "source_kind", src.Kind,
		"attempt", claim.Attempt, "accepted", true, "state", ThumbPending, "requested_at_ms", nowMS)
	return res, nil
}
