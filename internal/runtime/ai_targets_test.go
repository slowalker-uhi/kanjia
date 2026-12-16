package runtime

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/config"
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
	if got := r.targetKindOf(dets(1)); got != "vehicle" {
		t.Fatalf("vehicle = %q", got)
	}
	if got := r.targetKindOf(dets(14, 0)); got != "person" {
		t.Fatalf("person+pet priority = %q, want person", got)
	}
	if got := r.targetKindOf(dets(99)); got != "" {
		t.Fatalf("unknown class = %q, want empty", got)
	}

	cfg2 := config.Default()
	cfg2.Storage.AITargetClasses = []string{"pet"}
	r2 := &Runtime{cfg: cfg2, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if got := r2.targetKindOf(dets(0)); got != "" {
		t.Fatalf("a class outside the enabled set must not trigger: %q", got)
	}
	if got := r2.targetKindOf(dets(14)); got != "pet" {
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
	a := &lensAI{lens: "lens1"}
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

// NoteTarget is forwarded to the recorder and shows up in the recorder stats.
func TestRuntimeNoteTargetReachesRecorder(t *testing.T) {
	r, _, _ := newAITargetRuntime(t)
	r.reconcileLensMode("lens1")
	at := time.Now()
	r.NoteTarget("lens1", at, "person")
	rows := r.rec.Stats()
	if len(rows) != 1 {
		t.Fatalf("recorder stats rows = %d, want 1", len(rows))
	}
	st := rows[0]
	if st.Mode != recorder.ModeAITargets || !st.Armed || st.TargetKind != "person" || st.TargetMS != at.UnixMilli() {
		t.Fatalf("recorder stats = %+v", st)
	}
}
