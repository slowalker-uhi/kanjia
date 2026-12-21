package runtime

import (
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/config"
	"kanjia/internal/decode"
	"kanjia/internal/recorder"
)

func TestTargetKindOfRespectsClassesAndPriority(t *testing.T) {
	cfg := config.Default()
	r := &Runtime{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	dets := func(classes ...int) []ai.Detection {
		out := make([]ai.Detection, 0, len(classes))
		for _, c := range classes {
			out = append(out, ai.Detection{Class: c})
		}
		return out
	}
	if got := r.targetKindOf("lens1", dets(1)); got != "vehicle" {
		t.Fatalf("vehicle = %q", got)
	}
	if got := r.targetKindOf("lens1", dets(14, 0)); got != "person" {
		t.Fatalf("person+pet priority = %q, want person", got)
	}
	if got := r.targetKindOf("lens1", dets(99)); got != "" {
		t.Fatalf("unknown class = %q, want empty", got)
	}

	cfg2 := config.Default()
	cfg2.Storage.AITargetClasses = []string{"pet"}
	r2 := &Runtime{cfg: cfg2, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if got := r2.targetKindOf("lens1", dets(0)); got != "" {
		t.Fatalf("a class outside the enabled set must not trigger: %q", got)
	}
	if got := r2.targetKindOf("lens1", dets(14)); got != "pet" {
		t.Fatalf("pet = %q", got)
	}
}

func newAITargetRuntime(t *testing.T) (*Runtime, *lensMotion, *lensAI) {
	t.Helper()
	cfg := config.Default()
	cfg.AI.Enabled = true
	cfg.Storage.AITargetFallback = true
	m := &lensMotion{lens: "lens1"}
	m.motionOn.Store(true)
	m.planMotion.Store(-1)
	m.planAI.Store(-1)
	now := time.Now().UnixMilli()
	m.lastFrameMS.Store(now)
	a := &lensAI{lens: "lens1"}
	a.lastOfferMS.Store(now)
	a.lastStartMS.Store(now)
	a.lastOKMS.Store(now)
	a.lastSkipMS.Store(now)
	rec := recorder.NewManager(recorder.Options{Root: t.TempDir()})
	rec.SetLens("lens1", true)
	r := &Runtime{
		cfg:   cfg,
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		rec:   rec,
		aiDet: new(ai.Detector),
		cams: map[string]*cameraRun{
			"cam1": {id: "cam1", motions: map[string]*lensMotion{"lens1": m}, ais: map[string]*lensAI{"lens1": a}},
		},
		lensModes: map[string]string{"lens1": recorder.ModeAITargets},
	}
	return r, m, a
}

// The AI target mode falls back to motion recording while the AI pipeline is
// unhealthy (if allowed) and returns to AI target recording when it recovers.
func TestRecordModeStateFallsBackAndRecovers(t *testing.T) {
	r, m, a := newAITargetRuntime(t)
	st := r.RecordModeState("lens1")
	if st.Configured != recorder.ModeAITargets || st.Effective != recorder.ModeAITargets || st.Fallback || !st.AIHealthy {
		t.Fatalf("healthy state = %+v", st)
	}
	r.reconcileLensMode("lens1")
	if got := r.rec.LensMode("lens1"); got != recorder.ModeAITargets {
		t.Fatalf("recorder mode = %q, want ai_targets", got)
	}

	for i := int64(0); i < aiUnhealthyFailStreak; i++ {
		a.failStreak.Add(1)
	}
	st = r.RecordModeState("lens1")
	if !st.Fallback || st.Effective != recorder.ModeMotion || st.AIHealthy {
		t.Fatalf("unhealthy state = %+v, want fallback to motion", st)
	}
	r.reconcileLensMode("lens1")
	if got := r.rec.LensMode("lens1"); got != recorder.ModeMotion {
		t.Fatalf("recorder mode = %q, want motion while falling back", got)
	}

	a.failStreak.Store(0)
	// Recovery is held for at least fallbackMinHold after entering fallback;
	// simulate that hold having elapsed with a healthy pipeline.
	r.fallbackMu.Lock()
	r.fallbackSince["lens1"] = time.Now().Add(-fallbackMinHold - time.Second)
	r.fallbackMu.Unlock()
	st = r.RecordModeState("lens1")
	if st.Fallback || st.Effective != recorder.ModeAITargets || !st.AIHealthy {
		t.Fatalf("recovered state = %+v, want ai_targets", st)
	}
	r.reconcileLensMode("lens1")
	if got := r.rec.LensMode("lens1"); got != recorder.ModeAITargets {
		t.Fatalf("recorder mode = %q, want ai_targets after recovery", got)
	}

	// With no motion detector to fall back to, the effective mode stays
	// ai_targets and the state says AI is unhealthy.
	m.motionOn.Store(false)
	a.failStreak.Add(aiUnhealthyFailStreak)
	st = r.RecordModeState("lens1")
	if st.Fallback || st.Effective != recorder.ModeAITargets || st.AIHealthy {
		t.Fatalf("no-motion state = %+v", st)
	}

	// Fallback can be disabled by the operator, accepting missed recordings.
	m.motionOn.Store(true)
	r.mu.Lock()
	r.cfg.Storage.AITargetFallback = false
	r.mu.Unlock()
	st = r.RecordModeState("lens1")
	if st.Fallback || st.Effective != recorder.ModeAITargets || st.AIHealthy {
		t.Fatalf("fallback-disabled state = %+v", st)
	}

	// A lens that inherits ai_targets from the global default reports the
	// same configured/effective pair.
	r.mu.Lock()
	r.cfg.Storage.RecordMode = recorder.ModeAITargets
	r.cfg.Storage.AITargetFallback = true
	r.mu.Unlock()
	r.lensModeMu.Lock()
	r.lensModes["lens2"] = recorder.ModeAITargets
	r.lensModeMu.Unlock()
	states := r.RecordModeStates()
	if len(states) != 2 || states["lens1"].Configured != recorder.ModeAITargets {
		t.Fatalf("RecordModeStates = %+v", states)
	}
}

// Health is judged from real pipeline progress, not from event counts: a
// quiet scene is healthy, a stalled decoder, a paused schedule, a stuck
// inference or a missing detector are each reported with their own reason
// (KJ-R35-003).
func TestAIHealthReasons(t *testing.T) {
	r, m, a := newAITargetRuntime(t)
	if ok, reason := r.aiTargetsHealth("lens1"); !ok || reason != "" {
		t.Fatalf("healthy state = %v %q", ok, reason)
	}

	// Quiet scene: offers keep coming, no inference has run for a long time
	// because nothing moved. That is healthy-silent, not a fault.
	now := time.Now().UnixMilli()
	a.lastOfferMS.Store(now)
	a.lastStartMS.Store(now - 10*60_000)
	a.lastOKMS.Store(now - 10*60_000)
	a.lastSkipMS.Store(now)
	if ok, reason := r.aiTargetsHealth("lens1"); !ok || reason != "" {
		t.Fatalf("healthy-silent state = %v %q", ok, reason)
	}

	// Frames stop arriving: the decoder/input is stalled.
	m.lastFrameMS.Store(now - 60_000)
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "no_frames" {
		t.Fatalf("stalled frames = %v %q, want no_frames", ok, reason)
	}
	m.lastFrameMS.Store(now)

	// The detection schedule pauses this lens.
	m.planAI.Store(0)
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "schedule_paused" {
		t.Fatalf("paused schedule = %v %q, want schedule_paused", ok, reason)
	}
	m.planAI.Store(-1)

	// No offers reach the loop even though frames arrive (loop dead/blocked).
	a.lastOfferMS.Store(now - 60_000)
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "no_frames" {
		t.Fatalf("no offers = %v %q, want no_frames", ok, reason)
	}
	a.lastOfferMS.Store(now)

	// An inference started and never finished past the grace window.
	a.lastOKMS.Store(now - 5*60_000)
	a.lastStartMS.Store(now - 60_000)
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "inference_stuck" {
		t.Fatalf("stuck inference = %v %q, want inference_stuck", ok, reason)
	}
	a.lastStartMS.Store(now - 60_000)
	a.lastOKMS.Store(now - 60_000)
	a.lastSkipMS.Store(now)

	// Offers keep arriving, the loop neither starts nor skips anything: the
	// worker is gone even though the counters are not "in flight".
	a.lastSkipMS.Store(now - 60_000)
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "inference_stuck" {
		t.Fatalf("dead worker = %v %q, want inference_stuck", ok, reason)
	}
	a.lastSkipMS.Store(now)

	// Repeated inference failures.
	a.failStreak.Store(aiUnhealthyFailStreak)
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "inference_error" {
		t.Fatalf("inference error = %v %q, want inference_error", ok, reason)
	}
	a.failStreak.Store(0)

	// Global AI switch off.
	r.mu.Lock()
	r.cfg.AI.Enabled = false
	r.mu.Unlock()
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "ai_disabled" {
		t.Fatalf("ai disabled = %v %q, want ai_disabled", ok, reason)
	}
	r.mu.Lock()
	r.cfg.AI.Enabled = true
	r.mu.Unlock()

	// A schedule pause must not be sold as a motion fallback.
	m.planAI.Store(0)
	if st := r.RecordModeState("lens1"); st.Fallback || !st.SchedulePaused || st.Effective != recorder.ModeAITargets {
		t.Fatalf("schedule-paused state = %+v", st)
	}
	m.planAI.Store(-1)

	// A dead decoder disables the motion fallback too; with both pipelines
	// unusable the state must not claim a fallback.
	m.lastFrameMS.Store(now - 60_000)
	st := r.RecordModeState("lens1")
	if st.Fallback || st.MotionReady || st.Effective != recorder.ModeAITargets || st.AIReason != "no_frames" {
		t.Fatalf("stalled-decoder state = %+v", st)
	}
}

// NoteTarget is forwarded to the recorder and shows up in the recorder stats.
func TestRuntimeNoteTargetReachesRecorder(t *testing.T) {
	r, _, _ := newAITargetRuntime(t)
	r.reconcileLensMode("lens1")
	at := time.Now()
	r.NoteTarget("lens1", at, time.Time{}, "person")
	rows := r.rec.Stats()
	if len(rows) != 1 {
		t.Fatalf("recorder stats rows = %d, want 1", len(rows))
	}
	st := rows[0]
	if st.Mode != recorder.ModeAITargets || !st.Armed || st.TargetKind != "person" || st.TargetMS != at.UnixMilli() {
		t.Fatalf("recorder stats = %+v", st)
	}
}

// targetFirstSeen maps the tracker's wall-clock first hit back onto the frame
// timeline so the pre-roll anchor starts at first-seen, not at confirmation.
func TestTargetFirstSeenMapsTrackLag(t *testing.T) {
	cfg := config.Default()
	r := &Runtime{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	at := time.UnixMicro(1_000_000_000)
	nowMS := at.Add(2500 * time.Millisecond).UnixMilli()
	det := []ai.Detection{{Class: 0, TrackFirstMS: at.UnixMilli() - 1500}}
	// first hit is the media timestamp 1.5s before the confirming frame; the
	// tracker carries it from the decoded frame, so no wall-clock lag mapping
	// or hidden margin is involved (KJ-R55-002).
	if got, want := r.targetFirstSeen("lens1", det, nowMS, at), at.Add(-1500*time.Millisecond); !got.Equal(want) {
		t.Fatalf("first-seen anchor = %v, want %v", got, want)
	}
	// A track that is older than the confirmation bound belongs to an earlier
	// sighting; a new event must not stretch its window back to it.
	old := []ai.Detection{{Class: 0, TrackFirstMS: at.UnixMilli() - 60_000}}
	if got := r.targetFirstSeen("lens1", old, nowMS, at); !got.Equal(at) {
		t.Fatalf("old-track anchor = %v, want confirm frame %v", got, at)
	}
	// Untracked detections and classes outside the enabled set have no first
	// hit to map: the anchor is the confirming frame itself.
	untrackedWant := at
	if got := r.targetFirstSeen("lens1", []ai.Detection{{Class: 0}}, nowMS, at); !got.Equal(untrackedWant) {
		t.Fatalf("untracked anchor = %v, want %v", got, untrackedWant)
	}
	cfg2 := config.Default()
	cfg2.Storage.AITargetClasses = []string{"pet"}
	r2 := &Runtime{cfg: cfg2, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if got := r2.targetFirstSeen("lens1", []ai.Detection{{Class: 0, TrackFirstMS: at.UnixMilli() - 1500}}, nowMS, at); !got.Equal(untrackedWant) {
		t.Fatalf("disabled-class anchor = %v, want %v", got, untrackedWant)
	}
}

// A motion-gated AI target lens re-confirms a standing target on still frames
// at a bounded cadence, and only while real motion was seen recently
// (KJ-R35-004). The hold cap is anchored to the last real motion, never to the
// presence passes themselves, so a parked car cannot hold a recording forever.
func TestPresenceReconfirmIsBounded(t *testing.T) {
	r, _, a := newAITargetRuntime(t)
	a.r = r
	f := &aiFrame{f: decode.Frame{At: time.Now()}}
	now := time.Now()
	a.lastMoveMS.Store(now.UnixMilli())
	a.lastTargetMS.Store(now.UnixMilli())

	if !a.presenceDue(now, f) {
		t.Fatalf("first still frame with a recent target and motion should be re-confirmed")
	}
	if a.presenceDue(now, f) {
		t.Fatalf("the same frame must not be re-confirmed twice")
	}
	f2 := &aiFrame{f: decode.Frame{At: time.Now()}}
	if a.presenceDue(now.Add(2*time.Second), f2) {
		t.Fatalf("a pass 2s after the previous one is too early")
	}
	if !a.presenceDue(now.Add(presenceEvery), f2) {
		t.Fatalf("a pass %v after the previous one should run", presenceEvery)
	}
	f3 := &aiFrame{f: decode.Frame{At: time.Now()}}
	if a.presenceDue(now.Add(presenceHoldMax+time.Second), f3) {
		t.Fatalf("presence re-confirm must stop %v after the last real motion", presenceHoldMax)
	}

	// A lens not configured for AI target recording never runs presence passes.
	r.lensModeMu.Lock()
	r.lensModes["lens1"] = recorder.ModeMotion
	r.lensModeMu.Unlock()
	a.presenceAt = time.Time{}
	a.lastPresence = nil
	if a.presenceDue(now, &aiFrame{f: decode.Frame{At: time.Now()}}) {
		t.Fatalf("a motion-mode lens must not run presence re-confirm")
	}
}

// A new stationary target must not wait for the next motion frame to be
// confirmed: still-frame re-confirm is anchored to real motion, not to an
// already confirmed target (KJ-R49-002). Without a confirmed target the
// previous logic never ran a presence pass, so the confirm lag could exceed
// the pre-roll grace and the start of the target window was not recorded.
func TestPresenceReconfirmStartsBeforeFirstTargetConfirm(t *testing.T) {
	r, _, a := newAITargetRuntime(t)
	a.r = r
	now := time.Now()
	f := &aiFrame{f: decode.Frame{At: now}}
	if a.presenceDue(now, f) {
		t.Fatalf("no motion yet: a presence pass must not run")
	}
	a.lastMoveMS.Store(now.UnixMilli())
	if !a.presenceDue(now, f) {
		t.Fatalf("recent motion without a confirmed target should still get a presence pass")
	}
	f2 := &aiFrame{f: decode.Frame{At: now}}
	if a.presenceDue(now.Add(2*time.Second), f2) {
		t.Fatalf("a pass 2s after the previous one is too early")
	}
	if !a.presenceDue(now.Add(presenceEvery), f2) {
		t.Fatalf("a pass %v after the previous one should run", presenceEvery)
	}
	f3 := &aiFrame{f: decode.Frame{At: now}}
	if a.presenceDue(now.Add(presenceHoldMax+time.Second), f3) {
		t.Fatalf("presence re-confirm must stop %v after the last real motion", presenceHoldMax)
	}
}

// KJ-R55-001: fractional FPS values allowed by config (0.1–10) must never
// truncate to zero or compute the wrong sample period. Invalid values fall back
// to the same 2 fps default used by aiLoop.
func TestAIConfirmLagMaxMSFractionalFPS(t *testing.T) {
	cases := []struct {
		fps  float64
		want int64
	}{
		{0.1, 32000}, {0.5, 8000}, {0.99, 5031}, {1, 5000}, {1.5, 4000},
		{2, 3500}, {4, 2750}, {10, 2300},
		{0, 3500}, {-1, 3500}, {11, 3500}, {math.NaN(), 3500},
		{math.Inf(1), 3500}, {math.Inf(-1), 3500},
	}
	for _, c := range cases {
		r := &Runtime{}
		r.cfg.AI.FPS = c.fps
		r.cfg.AI.SupplementSec = 0
		if got := r.aiConfirmLagMaxMS(); got != c.want {
			t.Errorf("fps=%v: aiConfirmLagMaxMS() = %d, want %d", c.fps, got, c.want)
		}
	}
}

func TestTargetFirstSeenFractionalFPSNoPanic(t *testing.T) {
	cfg := config.Default()
	cfg.AI.FPS = 0.5
	cfg.AI.SupplementSec = 0
	r := &Runtime{cfg: cfg}
	nowMS := time.Now().UnixMilli()
	at := time.UnixMilli(nowMS)
	d := ai.Detection{Class: 0, TrackFirstMS: at.UnixMilli() - 1000}
	got := r.targetFirstSeen("lens-x", []ai.Detection{d}, nowMS, at)
	if !got.Equal(at.Add(-time.Second)) {
		t.Fatalf("targetFirstSeen = %v, want %v", got, at.Add(-time.Second))
	}
}
