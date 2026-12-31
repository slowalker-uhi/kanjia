package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"kanjia/internal/decode"
	"kanjia/internal/motion"
	"kanjia/internal/store"
)

// lensMotion couples one decoder with one detector and the event row that is
// currently open for that lens.
type lensMotion struct {
	lens string
	ext  *decode.Extractor
	det  *motion.Detector
	ai   *lensAI
	gen  uint64 // owned by motionLoop, just like det.Update
	// motionOn is false when the lens (or its camera) opted out of motion
	// detection but still needs the decoder for AI sampling.
	motionOn atomic.Bool
	// aiOn mirrors withAI; planMotion/planAI carry the weekly schedule verdict
	// (-1 = no plan, 0 = outside the window, 1 = inside).
	aiOn       atomic.Bool
	planMotion atomic.Int32
	planAI     atomic.Int32
	// planPauseEpoch advances whenever the motion schedule closes for this
	// lens (applyPlans). The loop remembers the last epoch it handled, so a
	// pause window that passed without any decoded frame still drops the stale
	// confirmation state on the first resumed frame.
	planPauseEpoch atomic.Int64
	seenPauseEpoch atomic.Int64

	eventID     atomic.Int64
	lastFire    atomic.Int64 // unix ms
	frames      atomic.Int64
	events      atomic.Int64
	lastScore   atomic.Uint64 // math.Float64bits
	lastChanged atomic.Int64  // popcount of the last moved mask
	// Classification counters (KJ-R45): every motion event is kept, these
	// only make the "why" visible in diagnostics.
	qConfirmed  atomic.Int64
	qEnv        atomic.Int64
	qLowArea    atomic.Int64
	qStatic     atomic.Int64
	qReview     atomic.Int64
	lastHash    atomic.Uint64
	lastHashAt  atomic.Int64
	lastFrame   atomic.Pointer[frameSnap]
	lastFrameMS atomic.Int64 // wall clock of the last decoded frame (KJ-R35-003)
	startedMS   int64        // when this decode pipeline was created (startup grace)
	closed      atomic.Bool
}

// frameSnap keeps the most recent frame for previews and debugging.
type frameSnap = decode.Frame

// MotionStat is a snapshot of one lens detector.
type MotionStat struct {
	Lens       string  `json:"lens"`
	Frames     int64   `json:"frames"`
	Events     int64   `json:"events"`
	LastScore  float64 `json:"last_score"`
	LastFireMS int64   `json:"last_fire_ms"`
	// LastChanged is how many unmasked cells moved on the last sample. A score
	// of 0 with a live frame count means "nothing is moving", not "detector is
	// dead"; the two look identical in the UI otherwise.
	LastChanged int `json:"last_changed"`
	// Classification counters since the pipeline started (KJ-R45).
	Confirmed   int64 `json:"confirmed"`
	EnvChanges  int64 `json:"env_changes"`
	LowArea     int64 `json:"low_area"`
	Static      int64 `json:"static_suspect"`
	NeedsReview int64 `json:"needs_review"`
	// Effective thresholds of this lens (per-lens overrides applied).
	Threshold     float64 `json:"threshold,omitempty"`
	ConfirmFrames int     `json:"confirm_frames,omitempty"`
	CooldownSec   int     `json:"cooldown_sec,omitempty"`
	MinArea       int     `json:"min_area,omitempty"`
	EnvLuma       float64 `json:"env_luma,omitempty"`
}

// motionConfig converts the user configuration into a detector config.
func (r *Runtime) motionConfig() motion.Config {
	c := motion.Default()
	c.Threshold = r.cfg.Motion.Threshold
	c.ConfirmFrames = r.cfg.Motion.ConfirmFrames
	if r.cfg.Motion.CooldownSec > 0 {
		c.Cooldown = time.Duration(r.cfg.Motion.CooldownSec) * time.Second
	}
	return c
}

// LensOverrides is the per-lens block stored in lenses.settings_json. Pointer
// fields distinguish "not set" (inherit the global value) from an explicit
// false/zero.
type LensOverrides struct {
	Exclude [][4]float64 `json:"exclude"`
	Motion  struct {
		Enabled     *bool    `json:"enabled"`
		Threshold   *float64 `json:"threshold"`
		CooldownSec *int     `json:"cooldown_sec"`
		MinArea     *int     `json:"min_area"`
		EnvLuma     *float64 `json:"env_luma"`
	} `json:"motion"`
	AI struct {
		Enabled *bool `json:"enabled"`
	} `json:"ai"`
}

// ParseLensOverrides decodes a lens settings blob, tolerating empty/garbage.
func ParseLensOverrides(settings string) LensOverrides {
	var ov LensOverrides
	if strings.TrimSpace(settings) == "" {
		return ov
	}
	_ = json.Unmarshal([]byte(settings), &ov)
	if len(ov.Exclude) > 8 {
		ov.Exclude = ov.Exclude[:8]
	}
	return ov
}

func (o LensOverrides) MotionEnabled() bool {
	return o.Motion.Enabled == nil || *o.Motion.Enabled
}

func (o LensOverrides) AIEnabled() bool {
	return o.AI.Enabled == nil || *o.AI.Enabled
}

// DetectionSwitch is a tri-state override: nil means "inherit".
type DetectionSwitch struct {
	Motion *bool `json:"motion"`
	AI     *bool `json:"ai"`
}

// CameraDetection is the camera-level block stored in cameras.settings_json.
type CameraDetection struct {
	Detect DetectionSwitch `json:"detect"`
}

// ParseCameraDetection decodes a camera settings blob, tolerating empty input.
func ParseCameraDetection(settings string) CameraDetection {
	var cd CameraDetection
	if strings.TrimSpace(settings) == "" {
		return cd
	}
	_ = json.Unmarshal([]byte(settings), &cd)
	return cd
}

// DetectionState is the resolved answer for one lens after walking the
// lens -> camera -> global chain. Sources are "lens", "camera" or "global".
type DetectionState struct {
	Motion       bool   `json:"motion"`
	AI           bool   `json:"ai"`
	MotionSource string `json:"motion_source"`
	AISource     string `json:"ai_source"`
}

// ResolveDetection walks the override chain. The nearest explicit value wins;
// absent values fall through to the camera, then to the global config.
func ResolveDetection(globalMotion, globalAI bool, cam CameraDetection, lens LensOverrides) DetectionState {
	st := DetectionState{Motion: globalMotion, AI: globalAI, MotionSource: "global", AISource: "global"}
	if cam.Detect.Motion != nil {
		st.Motion, st.MotionSource = *cam.Detect.Motion, "camera"
	}
	if cam.Detect.AI != nil {
		st.AI, st.AISource = *cam.Detect.AI, "camera"
	}
	if lens.Motion.Enabled != nil {
		st.Motion, st.MotionSource = *lens.Motion.Enabled, "lens"
	}
	if lens.AI.Enabled != nil {
		st.AI, st.AISource = *lens.AI.Enabled, "lens"
	}
	return st
}

// motionConfigFor applies the per-lens overrides on top of the global values.
func (r *Runtime) motionConfigFor(ov LensOverrides) motion.Config {
	c := r.motionConfig()
	if ov.Motion.Threshold != nil {
		v := *ov.Motion.Threshold
		if v < 0.002 {
			v = 0.002
		}
		if v > 0.5 {
			v = 0.5
		}
		c.Threshold = v
	}
	if ov.Motion.CooldownSec != nil {
		c.Cooldown = time.Duration(*ov.Motion.CooldownSec) * time.Second
	}
	if ov.Motion.MinArea != nil {
		v := *ov.Motion.MinArea
		if v < 1 {
			v = 1
		}
		if v > 64 {
			v = 64
		}
		c.MinArea = v
	}
	if ov.Motion.EnvLuma != nil {
		v := *ov.Motion.EnvLuma
		if v < 0 {
			v = 0
		}
		if v > 128 {
			v = 128
		}
		c.EnvLuma = v
	}
	return c
}

func (r *Runtime) decodeOptions() decode.Options {
	fps := 2
	if r.cfg.Motion.IntervalMs > 0 {
		if v := 1000 / r.cfg.Motion.IntervalMs; v > 0 {
			fps = v
		}
	}
	if r.cfg.AI.Enabled && r.aiDet != nil {
		if v := int(r.cfg.AI.FPS + 0.5); v > fps {
			fps = v
		}
	}
	if fps > 10 {
		fps = 10
	}
	// 640 is plenty for motion and YOLO, but a face in a wide shot is only a
	// dozen pixels there. Face mode decodes at 960 so a person at the gate
	// still leaves ~25 px on the face after cropping.
	size := 640
	if r.cfg.Face.Enabled {
		size = 960
	}
	return decode.Options{Width: size, Height: size, FPS: fps, Logger: r.log}
}

// startMotion builds a decoder + detector for one lens. The caller owns the
// returned value and must stop it through stopMotion.
func (r *Runtime) startMotion(lens string, withAI, enableMotion bool, mask uint64, ov LensOverrides, settings string) *lensMotion {
	m := &lensMotion{
		lens:      lens,
		ext:       decode.New(r.decodeOptions()),
		det:       motion.New(r.motionConfigFor(ov)),
		startedMS: time.Now().UnixMilli(),
	}
	m.motionOn.Store(enableMotion)
	m.aiOn.Store(withAI)
	m.planMotion.Store(-1)
	m.planAI.Store(-1)
	if mask != 0 {
		m.det.SetMask(mask)
	}
	if withAI {
		m.ai = r.startAI(lens)
		// The AI gate needs the live exclusion mask, including zones saved
		// after this pipeline started.
		m.ai.maskFn = m.det.Mask
		// Region rules live in the same settings blob as the exclusion zones.
		m.ai.SetRules(settings)
	}
	m.ext.Start(r.ctx)
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.motionLoop(m)
	}()
	return m
}

// SetLensDetection starts, stops or rebuilds the decode pipeline of one lens so
// a detect toggle takes effect without touching the camera session.
//
// It must not close the camera: tearing a MIoT session down and reopening it in
// the same process has crashed the library with SIGSEGV inside kj_call_start
// (see ApplyConfig). Everything here only subscribes or unsubscribes the lens
// extractor on the already running hub.
func (r *Runtime) SetLensDetection(ctx context.Context, lensID string, motion, ai bool, settings string) {
	_ = ctx
	r.mu.Lock()
	var run *cameraRun
	for _, c := range r.cams {
		for _, id := range c.lenses {
			if id == lensID {
				run = c
				break
			}
		}
		if run != nil {
			break
		}
	}
	r.mu.Unlock()
	if run == nil {
		return
	}
	if run.rtsp {
		// A late callback must not override a newer persisted switch. Rebuild
		// the detector and decide subscription demand under the same lock.
		run.subMu.Lock()
		defer run.subMu.Unlock()
		r.reconcileRTSPRecordingLocked(run)
		return
	}
	r.setRunDetection(run, lensID, motion, ai && r.aiDet != nil, settings)
}

// For RTSP the caller holds subMu and owns activation after all lenses agree.
func (r *Runtime) setRunDetection(run *cameraRun, lensID string, motion, withAI bool, settings string) {
	r.mu.Lock()
	if r.cams[run.id] != run || r.Stopping() {
		r.mu.Unlock()
		return
	}
	old := run.motions[lensID]
	if old == nil && !motion && !withAI || old != nil && !old.closed.Load() && old.motionOn.Load() == motion && old.aiOn.Load() == withAI {
		r.mu.Unlock()
		return
	}
	if old != nil {
		delete(run.motions, lensID)
		// The detector of the replaced pipeline is stopped below; leaving it in
		// the map made /api/ai/status report a closed detector's frozen
		// counters while the live one went unlisted (round 27).
		delete(run.ais, lensID)
	}
	r.mu.Unlock()

	// Stop outside the lock: the extractor's goroutine may be inside a store
	// call and the close waits for it to drain.
	if old != nil {
		r.stopMotion(old)
	}
	if !motion && !withAI {
		r.log.Info("detection pipeline stopped", "lens", lensID)
		return
	}
	ov := ParseLensOverrides(settings)
	m := r.startMotion(lensID, withAI, motion, maskOf(ov.Exclude), ov, settings)

	r.mu.Lock()
	if r.cams[run.id] != run || r.Stopping() {
		r.mu.Unlock()
		r.stopMotion(m)
		return
	}
	if run.motions == nil {
		run.motions = make(map[string]*lensMotion, 1)
	}
	if prev := run.motions[lensID]; prev != nil {
		// A concurrent toggle won the race; keep exactly one pipeline.
		r.mu.Unlock()
		r.stopMotion(m)
		return
	}
	run.motions[lensID] = m
	if m.ai != nil {
		run.ais[lensID] = m.ai
	}
	activate := !run.rtsp && run.idle
	r.mu.Unlock()
	if activate {
		// A policy-idle camera has no upstream yet: arming a detector is the
		// user asking for the camera, so attach the record-grade subscriber
		// and let the hub dial (KJ-R69-006).
		r.activateIdleRun(run)
	}
	r.log.Info("detection pipeline rebuilt", "lens", lensID, "motion", motion, "ai", withAI)
}

// activateIdleRun turns a policy-idle camera run into a record-grade one by
// attaching the subscriber that starts the upstream (KJ-R69-006). The camera
// has no open upstream session yet, so nothing is torn down or reopened; the
// hub's Subscribe is what dials. A run that was reloaded or already activated
// meanwhile is left alone.
func (r *Runtime) activateIdleRun(run *cameraRun) {
	run.subMu.Lock()
	defer run.subMu.Unlock()
	r.activateIdleRunLocked(run)
}

// Caller holds run.subMu. Never subscribe a stale run to its replacement's hub.
func (r *Runtime) activateIdleRunLocked(run *cameraRun) {
	r.mu.Lock()
	canStart := r.cams[run.id] == run && run.idle && !r.Stopping()
	previous := run.done
	r.mu.Unlock()
	if !canStart {
		return
	}
	if previous != nil {
		select {
		case <-previous:
		default:
			r.log.Warn("camera: previous recorder pump has not stopped", "camera", run.id)
			run.retryRecording.Store(true)
			return
		}
	}
	sub, err := r.hub.Subscribe(run.id, run.lenses...)
	if err != nil {
		r.log.Warn("camera: could not start a policy-idle camera", "camera", run.id, "err", err)
		return
	}
	r.mu.Lock()
	if r.cams[run.id] != run || !run.idle || r.Stopping() {
		r.mu.Unlock()
		sub.Close()
		return
	}
	run.sub = sub
	run.done = make(chan struct{})
	run.idle = false
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		r.consume(run)
	}()
	r.log.Info("camera started", "camera", run.id, "lenses", len(run.lenses), "policy_idle", false, "on_demand", true)
}

func (r *Runtime) stopMotion(m *lensMotion) {
	if m == nil || m.ext == nil || !m.closed.CompareAndSwap(false, true) {
		return
	}
	if m.ai != nil {
		m.ai.stop()
	}
	m.ext.Close()
}

// zoneMaskOf turns the exclusion rectangles stored in a lens settings blob into
// the detector's 64-bit mask. Rectangles are [x, y, w, h] in 0..1 fractions.
func zoneMaskOf(settings string) uint64 {
	return maskOf(ParseLensOverrides(settings).Exclude)
}

// maskOf converts rectangles into the detector mask.
func maskOf(rects [][4]float64) uint64 {
	if len(rects) == 0 {
		return 0
	}
	bounds := make([][4]float64, 0, len(rects))
	for _, r := range rects {
		x0, y0 := clampF(r[0]), clampF(r[1])
		bounds = append(bounds, [4]float64{x0, y0, clampF(x0 + r[2]), clampF(y0 + r[3])})
	}
	return motion.ZoneMask(bounds)
}

// lensZones decodes the "exclude" array of a lens settings blob.
func lensZones(settings string) [][4]float64 {
	if strings.TrimSpace(settings) == "" {
		return nil
	}
	var v struct {
		Exclude [][4]float64 `json:"exclude"`
	}
	if err := json.Unmarshal([]byte(settings), &v); err != nil {
		return nil
	}
	if len(v.Exclude) > 8 {
		v.Exclude = v.Exclude[:8]
	}
	return v.Exclude
}

func clampF(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// SetLensZones applies a new exclusion mask to a running detector. The caller
// persists the rectangles; this only makes them take effect immediately.
func (r *Runtime) SetLensZones(lensID string, rects [][4]float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	mask := maskOf(rects)
	for _, c := range r.cams {
		if m, ok := c.motions[lensID]; ok {
			m.det.SetMask(mask)
			return
		}
	}
}

// LensZoneMask reports the exclusion bits currently applied to a lens
// detector. The second result is false when the lens has no running pipeline.
func (r *Runtime) LensZoneMask(lensID string) (uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.cams {
		if m, ok := c.motions[lensID]; ok {
			return m.det.Mask(), true
		}
	}
	return 0, false
}

// SetLensOverrides applies a full per-lens settings blob (exclusion zones,
// threshold, cooldown) to the running detector without a restart.
func (r *Runtime) SetLensOverrides(lensID, settings string) {
	ov := ParseLensOverrides(settings)
	cfg := r.motionConfigFor(ov)
	mask := maskOf(ov.Exclude)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.cams {
		if m, ok := c.motions[lensID]; ok {
			m.det.SetMask(mask)
			m.det.SetThreshold(cfg.Threshold)
			m.det.SetCooldown(cfg.Cooldown)
			if m.ai != nil {
				m.ai.SetRules(settings)
			}
			return
		}
	}
}

// EffectiveLens reports what a lens is actually using: the per-lens override
// where present, otherwise the global setting.
func (r *Runtime) EffectiveLens(settings string) (threshold float64, cooldownSec int, source string) {
	ov := ParseLensOverrides(settings)
	cfg := r.motionConfigFor(ov)
	threshold = cfg.Threshold
	cooldownSec = int(cfg.Cooldown / time.Second)
	source = "global"
	if ov.Motion.Threshold != nil || ov.Motion.CooldownSec != nil {
		source = "lens"
	}
	return
}

// motionLoop feeds decoded frames through the detector.
func (r *Runtime) motionLoop(m *lensMotion) {
	for f := range m.ext.Frames() {
		r.handleMotionFrame(m, f)
	}
}

// frameCurrent reads the persistent per-lens clock, including while recording
// is off. Never hold a recorder lock across inference, event I/O or preview.
func (r *Runtime) frameCurrent(lens string, gen uint64) bool {
	return r == nil || r.rec == nil || r.rec.LensGeneration(lens) == gen
}

func (r *Runtime) currentMotion(m *lensMotion, gen uint64) bool {
	return !m.closed.Load() && r.frameCurrent(m.lens, gen)
}

// handleMotionFrame runs one decoded frame through the motion detector, the
// event path and the recorder keep-alive. It is the body of motionLoop, kept
// separate so tests can drive the real per-frame path with synthetic frames.
func (r *Runtime) handleMotionFrame(m *lensMotion, f decode.Frame) {
	if !r.currentMotion(m, f.Gen) {
		return
	}
	if m.gen != f.Gen {
		// A policy change retires samples and merge state, not the
		// event cooldown of the same continuous scene.
		if r.rec != nil && m.gen < r.rec.LensStreamStart(m.lens) {
			m.det.ResetStream()
			m.lastHash.Store(0)
			m.lastHashAt.Store(0)
		} else {
			m.det.ResetConfirmation()
		}
		m.gen = f.Gen
		m.eventID.Store(0)
		m.lastFire.Store(0)
		m.lastScore.Store(0)
		m.lastChanged.Store(0)
	}
	m.frames.Add(1)
	m.lastFrameMS.Store(time.Now().UnixMilli())
	m.lastFrame.Store(&f)

	// A motion schedule that closed and reopened without the loop processing a
	// frame in between must still drop the previous sample and confirmation
	// streak on resume.
	if e := m.planPauseEpoch.Load(); e != m.seenPauseEpoch.Load() {
		m.seenPauseEpoch.Store(e)
		m.det.ResetConfirmation()
	}

	// Compute the motion grid first: the AI path needs the moved cells to
	// reject detections that sit on scenery, and the exclusion zones are
	// already subtracted here, so an excluded area never counts as movement
	// for either detector.
	var moved motion.Bits
	gated := m.motionOn.Load() && planAllows(m.planMotion.Load())
	if gated {
		gray := decode.Gray(f.RGB, f.W, f.H, 160, 90)
		if !r.currentMotion(m, f.Gen) {
			return
		}
		if len(gray) > 0 {
			cells := motion.Cells(gray, 160, 90)
			luma := motion.Luma(gray)
			fired, score := m.det.Update(cells, luma, f.At)
			m.lastScore.Store(math.Float64bits(score))
			moved = m.det.Changed()
			m.lastChanged.Store(int64(moved.Count()))
			// Keep the recorder alive while motion is confirmed on this frame,
			// independent of the event cooldown: a 30 s cooldown with a 20 s
			// recorder idle window would otherwise close the segment in the
			// middle of continuous motion and leave holes until the next event.
			if m.det.Present() {
				// f.Gen is the generation captured when the decoder sampled
				// this frame: a reset or mode switch after that makes this a
				// stale notification and the recorder ignores it.
				r.NoteMotionGen(m.lens, f.At, f.Gen)
			}
			if fired {
				m.events.Add(1)
				mm := m.det.Metrics()
				quality, reason := motion.Classify(mm, m.det.Config())
				// A scene whose 8x8 hash repeats within ten minutes is
				// likely a static object / light flicker at the same spot.
				h := motion.Hash(gray, 160, 90)
				atMS := f.At.UnixMilli()
				if h == m.lastHash.Load() && atMS-m.lastHashAt.Load() < 10*60*1000 {
					quality, reason = "static_suspect", "same_scene"
				} else {
					m.lastHash.Store(h)
					m.lastHashAt.Store(atMS)
				}
				switch quality {
				case "confirmed_motion":
					m.qConfirmed.Add(1)
				case "environment_change":
					m.qEnv.Add(1)
				case "low_area_noise":
					m.qLowArea.Add(1)
				case "static_suspect":
					m.qStatic.Add(1)
				default:
					m.qReview.Add(1)
				}
				r.recordMotionEvent(m, f, score, quality, reason, mm)
			}
		} else if n := m.frames.Load(); n%120 == 0 {
			r.log.Warn("motion: gray is empty", "lens", m.lens, "rgb", len(f.RGB), "w", f.W, "h", f.H)
		}
	} else {
		// Sampling is paused (schedule window closed or motion disabled). Drop
		// the previous frame and the confirmation streak: the first frame after
		// the pause must not confirm motion against a stale sample.
		m.det.ResetConfirmation()
	}
	if m.ai != nil && planAllows(m.planAI.Load()) && r.currentMotion(m, f.Gen) {
		m.ai.offer(f, moved, gated)
	}
	r.pipeMotion(m.lens)
}

// motionEventNow is the clock used for motion event rows and coalescing.
// Tests that drive the detector with synthetic frame timestamps replace it so
// the event path sees the same controlled time (production keeps time.Now).
var motionEventNow = time.Now

func (r *Runtime) recordMotionEvent(m *lensMotion, f decode.Frame, score float64, quality, reason string, mm motion.Metrics) {
	now := motionEventNow().UnixMilli()
	if !r.currentMotion(m, f.Gen) {
		return
	}
	// A valid visible motion event is a raw evidence obligation in AI target
	// mode too (KJ-R58-001): arm the bounded evidence window before the event
	// row is created. Motion mode already armed through NoteMotion.
	r.NoteEvidenceGen(m.lens, f.At, "motion", f.Gen)
	if !r.currentMotion(m, f.Gen) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// A burst of detections belongs to the same event: extend the open row
	// instead of inserting one row per frame.
	if id := m.eventID.Load(); id != 0 && now-m.lastFire.Load() < 15_000 {
		m.lastFire.Store(now)
		if err := r.st.ExtendEvent(ctx, id, now+8000); err != nil {
			r.log.Warn("event extend failed", "lens", m.lens, "err", err)
		}
		if !r.currentMotion(m, f.Gen) {
			return
		}
		if from, to, ok := r.evidenceWindow(m.lens, f.At, now); ok && r.currentMotion(m, f.Gen) {
			if err := r.st.ExtendEventEvidence(ctx, id, from, to); err != nil {
				r.log.Warn("event evidence extend failed", "lens", m.lens, "err", err)
			}
		}
		return
	}

	tr := r.writeThumbResult(m.lens, f, nil)
	// The trigger frame itself is the cover. When the motion classifier
	// confirmed real motion on this very frame and no AI target was detected,
	// say so at insert time instead of leaving the cover 'unverified' until a
	// background worker guesses (KJ-R64-005). The quality only claims what the
	// same-frame detector measured; the JPEG is already verified by
	// writeThumbResult (state ready).
	tr.Quality = triggerThumbQuality(tr, quality)
	ev := store.Event{
		LensID:            m.lens,
		Type:              "motion",
		StartMS:           now - 2000,
		EndMS:             now + 8000,
		Score:             score,
		ThumbPath:         tr.Path,
		ThumbState:        tr.State,
		ThumbError:        tr.Error,
		ThumbUpdatedMS:    time.Now().UnixMilli(),
		ThumbFrameMS:      tr.FrameMS,
		ThumbSource:       tr.Source,
		ThumbVerifyEngine: tr.VerifyEngine,
		ThumbVerifyMS:     tr.VerifyMS,
		ThumbQuality:      tr.Quality,
		ThumbHash:         tr.Hash,
		ThumbEvidence:     motionThumbEvidence(tr, quality, reason, mm, m.frames.Load()),
		RecordIntent:      r.eventRecordIntent(m.lens, false),
		MotionQuality:     quality,
		MotionReason:      reason,
	}
	if from, to, ok := r.evidenceWindow(m.lens, f.At, now); ok {
		ev.EvidenceFromMS, ev.EvidenceToMS = from, to
	}
	if !r.currentMotion(m, f.Gen) {
		return
	}
	id, err := r.st.InsertEvent(ctx, ev)
	if err != nil {
		r.log.Warn("event insert failed", "lens", m.lens, "err", err)
		return
	}
	if !r.currentMotion(m, f.Gen) {
		return
	}
	ev.ID = id
	r.pipeEvent(m.lens)
	if !r.currentMotion(m, f.Gen) {
		return
	}
	r.registerEventClip(ev, f.At, "motion", f.Gen)
	if !r.currentMotion(m, f.Gen) {
		return
	}
	m.eventID.Store(id)
	m.lastFire.Store(now)
	r.log.Info("motion event", "lens", m.lens, "id", id, "score", score, "quality", quality, "reason", reason)
	r.scheduleAutoCover(id)
	// The clip request is persisted by registerEventClip; re-read so the
	// pushed note carries clip_state "pending" (or "blocked") at once instead
	// of making a live card look like it has no clip until a refresh (KJ-R51).
	if fresh, ferr := r.st.GetEvent(ctx, id); ferr == nil {
		ev = fresh
	}
	if !r.currentMotion(m, f.Gen) {
		return
	}
	r.publishEvent(ev)
	if !r.currentMotion(m, f.Gen) {
		return
	}
	r.notifyEvent(ev)
	if !r.currentMotion(m, f.Gen) {
		return
	}
	r.afterEventThumb(ev, m.lens, tr, f.At)
}

// cutClip extracts the event window out of the recording that contains it. The
// cut is stream-copied, so it costs a disk read rather than a transcode. When
// the covering segment is still open the cut is deferred to persistSegment.
func (r *Runtime) cutClip(eventID int64, lens string, startMS, endMS int64) {
	// Event clips are produced by the event clip manager (KJ-R41/R42). The
	// legacy "wait for a raw segment and cut from it" path ran even when the
	// clip switch was off and raced the new pipeline for the same file name;
	// it is retired (KJ-R42-006).
}

// cutPending cuts every finished event of a lens that falls inside a segment
// which just closed.
func (r *Runtime) cutPending(lens string, startMS, endMS int64) {
	// Retired with cutClip: a closed raw segment no longer silently produces
	// clips. Missing clips are handled by the backfill candidate query, which
	// respects the clip switch and the fair cursor (KJ-R42-006).
}

func (r *Runtime) cutFromSegment(ctx context.Context, seg store.Segment, eventID, startMS, endMS int64) {
	_, _ = r.cutFromSegmentSize(ctx, seg, eventID, startMS, endMS)
}

// cutFromSegmentSize is cutFromSegment with the output size and error handed
// back, so the clip backfill can report what it actually produced.
func (r *Runtime) cutFromSegmentSize(ctx context.Context, seg store.Segment, eventID, startMS, endMS int64) (int64, error) {
	if seg.Path == "" {
		return 0, errors.New("segment has no file")
	}
	from := startMS
	if from < seg.StartMS {
		from = seg.StartMS
	}
	to := endMS
	if to > seg.EndMS {
		to = seg.EndMS
	}
	if to <= from {
		return 0, errors.New("event does not intersect the segment")
	}
	offset := float64(from-seg.StartMS) / 1000
	if offset < 0 {
		offset = 0
	}
	dur := float64(to-from) / 1000
	if dur < 4 {
		dur = 4
	}
	if dur > 60 {
		dur = 60
	}

	dir := filepath.Join(r.cfg.ClipsDir(), sanitizeLens(seg.LensID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	out := filepath.Join(dir, fmt.Sprintf("%d.mp4", eventID))
	part := out + ".part.mp4"
	cmd := exec.CommandContext(ctx, r.cfg.FFmpegPath(),
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-ss", fmt.Sprintf("%.3f", offset), "-t", fmt.Sprintf("%.3f", dur),
		"-i", seg.Path, "-c", "copy", "-movflags", "+faststart", "-f", "mp4", "-y", part)
	if b, err := cmd.CombinedOutput(); err != nil {
		os.Remove(part)
		return 0, fmt.Errorf("%v: %s", err, strings.TrimSpace(string(b)))
	}
	size := int64(0)
	if fi, err := os.Stat(part); err == nil {
		size = fi.Size()
	}
	if size <= 0 {
		os.Remove(part)
		return 0, errors.New("clip file is empty")
	}
	if err := os.Rename(part, out); err != nil {
		os.Remove(part)
		return 0, err
	}
	status := "ready"
	if from > startMS+1000 || to < endMS-1000 {
		status = "partial"
	}
	meta := store.EventClipMeta{
		Status: status, RequestedFromMS: startMS, RequestedToMS: endMS,
		ActualFromMS: from, ActualToMS: to, AnchorMS: startMS,
		DurationMS: to - from, Codec: seg.Codec, Width: seg.Width, Height: seg.Height,
		Bytes: size, Source: "segment", UpdatedMS: time.Now().UnixMilli(),
	}
	if err := r.st.UpdateEventClipMeta(ctx, eventID, out, meta); err != nil {
		return size, err
	}
	return size, nil
}

func sanitizeLens(lens string) string {
	out := make([]rune, 0, len(lens))
	for _, c := range lens {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
			out = append(out, c)
		default:
			out = append(out, '_')
		}
	}
	return string(out)
}

// ErrPreviewNotReady means the lens exists but no frame has been decoded yet.
// It is a transient state (a few hundred milliseconds after start, or while the
// upstream is reconnecting), not a missing resource — the HTTP layer answers it
// with 425 + Retry-After instead of 404 (KJ-R13-001).
var ErrPreviewNotReady = errors.New("preview: no frame yet")

// PreviewJPEG encodes the newest grayscale frame of one lens. It is used by the
// UI while a live stream is not yet available and by the diagnostics page.
func (r *Runtime) PreviewJPEG(lens string) ([]byte, error) {
	r.mu.Lock()
	var m *lensMotion
	for _, c := range r.cams {
		if mm, ok := c.motions[lens]; ok {
			m = mm
			break
		}
	}
	r.mu.Unlock()
	if m == nil {
		// Two different situations used to collapse into 404: a lens that does
		// not exist, and a lens that exists but has no motion decoder because it
		// is not recording or detecting. Production showed the second as four
		// 404s after every restart (KJ-R16-003).
		if _, err := r.st.CameraSourceOfLens(context.Background(), lens); err == nil {
			return nil, ErrPreviewNotReady
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, store.ErrNotFound
		}
		return nil, store.ErrNotFound
	}
	snap := m.lastFrame.Load()
	if snap == nil || len(snap.RGB) == 0 || !r.currentMotion(m, snap.Gen) {
		return nil, ErrPreviewNotReady
	}
	jpg, err := encodeJPEG(*snap, nil, 75)
	if !r.currentMotion(m, snap.Gen) {
		return nil, ErrPreviewNotReady
	}
	return jpg, err
}

// MotionStats reports detector progress for every running lens.
func (r *Runtime) MotionStats() []MotionStat {
	r.mu.Lock()
	runs := make([]*cameraRun, 0, len(r.cams))
	for _, c := range r.cams {
		runs = append(runs, c)
	}
	r.mu.Unlock()
	var out []MotionStat
	for _, c := range runs {
		for _, m := range c.motions {
			cfg := m.det.Config()
			out = append(out, MotionStat{
				Lens:          m.lens,
				Frames:        m.frames.Load(),
				Events:        m.events.Load(),
				LastScore:     math.Float64frombits(m.lastScore.Load()),
				LastChanged:   int(m.lastChanged.Load()),
				LastFireMS:    m.lastFire.Load(),
				Confirmed:     m.qConfirmed.Load(),
				EnvChanges:    m.qEnv.Load(),
				LowArea:       m.qLowArea.Load(),
				Static:        m.qStatic.Load(),
				NeedsReview:   m.qReview.Load(),
				Threshold:     cfg.Threshold,
				ConfirmFrames: cfg.ConfirmFrames,
				CooldownSec:   int(cfg.Cooldown / time.Second),
				MinArea:       cfg.MinArea,
				EnvLuma:       cfg.EnvLuma,
			})
		}
	}
	return out
}

// RestartCamera applies changes that only take effect when the upstream session
// is rebuilt (stream tier, lens enabled flag). It never closes and reopens the
// MIoT session in-process: the library's CS2 threads outlive miot_camera_free()
// and reopening right after closing has crashed the daemon with SIGSEGV inside
// kj_call_start. A clean exit + systemd restart costs a few seconds and cannot
// corrupt session state.
func (r *Runtime) RestartCamera(ctx context.Context, cameraID string) {
	_ = ctx
	r.log.Info("camera session needs a rebuild, restarting daemon", "camera", cameraID)
	r.restartSoon("camera session rebuild: " + cameraID)
}

// sigOf is a debug fingerprint of a frame buffer: it tells duplicated frames
// apart from slow-changing ones.
func sigOf(rgb []byte) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(rgb); i += 4096 {
		h ^= uint32(rgb[i])
		h *= 16777619
	}
	return h
}
