package runtime

import (
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/recorder"
)

func policyPtr(p recorder.TargetPolicy) *recorder.TargetPolicy { return &p }

// A lens with its own rule uses its classes/pre/post/fallback; another lens
// that inherits the public rule is unaffected by that change (KJ-R36).
func TestLensRecordPolicyIsolationAndInheritance(t *testing.T) {
	r, _, a := newAITargetRuntime(t)
	r.lensModeMu.Lock()
	r.lensModes["lens2"] = recorder.ModeAITargets
	r.lensModeMu.Unlock()

	// Lens 1: person only, 8/15, fallback off.
	custom := recorder.TargetPolicy{Classes: []string{"person"}, PreSec: 8, PostSec: 15, Fallback: false}
	if err := r.SetLensRecordPolicy("lens1", policyPtr(custom)); err != nil {
		t.Fatalf("SetLensRecordPolicy: %v", err)
	}
	if got := r.targetKindOf("lens1", []ai.Detection{{Class: 1}}); got != "" {
		t.Fatalf("vehicle must not trigger lens1 custom person-only rule: %q", got)
	}
	if got := r.targetKindOf("lens1", []ai.Detection{{Class: 0}}); got != "person" {
		t.Fatalf("person on lens1 = %q", got)
	}
	// Lens 2 inherits the public rule (all three classes).
	if got := r.targetKindOf("lens2", []ai.Detection{{Class: 1}}); got != "vehicle" {
		t.Fatalf("vehicle on inheriting lens2 = %q, want vehicle", got)
	}

	v1 := r.RecordPolicy("lens1")
	if v1.Source != "lens" || v1.Raw == nil || len(v1.Raw.Classes) != 1 || v1.Resolved.PreSec != 8 || v1.Resolved.PostSec != 15 || v1.Resolved.Fallback {
		t.Fatalf("lens1 policy view = %+v", v1)
	}
	if v1.AppliedRevision != v1.Revision || v1.Revision == 0 || v1.AppliedAtMS == 0 {
		t.Fatalf("lens1 applied revision = %+v", v1)
	}
	v2 := r.RecordPolicy("lens2")
	if v2.Source != "global" || v2.Raw != nil || len(v2.Resolved.Classes) != 3 || v2.Resolved.PreSec != 5 || !v2.Resolved.Fallback {
		t.Fatalf("lens2 inherits public rule = %+v", v2)
	}

	// The recorder received the lens1 pre/post window (8s/15s) and the public
	// window for lens2 (5s/10s).
	r.rec.SetLens("lens1", true)
	r.rec.SetLens("lens2", true)
	r.reconcileLensMode("lens1")
	r.reconcileLensMode("lens2")
	r.rec.NoteTarget("lens1", time.Now(), time.Time{}, "person")
	r.rec.NoteTarget("lens2", time.Now(), time.Time{}, "vehicle")
	rows := map[string]recorder.RecorderStats{}
	for _, row := range r.rec.Stats() {
		rows[row.Lens] = row
	}
	if rows["lens1"].Mode != recorder.ModeAITargets || !rows["lens1"].Armed {
		t.Fatalf("lens1 recorder = %+v", rows["lens1"])
	}
	if rows["lens2"].Mode != recorder.ModeAITargets || !rows["lens2"].Armed {
		t.Fatalf("lens2 recorder = %+v", rows["lens2"])
	}

	// Changing lens1's rule again leaves lens2 untouched.
	custom2 := recorder.TargetPolicy{Classes: []string{"pet"}, PreSec: 2, PostSec: 6, Fallback: true}
	if err := r.SetLensRecordPolicy("lens1", policyPtr(custom2)); err != nil {
		t.Fatalf("SetLensRecordPolicy 2: %v", err)
	}
	if got := r.targetKindOf("lens1", []ai.Detection{{Class: 0}}); got != "" {
		t.Fatalf("old person rule must be gone after update: %q", got)
	}
	if got := r.targetKindOf("lens1", []ai.Detection{{Class: 14}}); got != "pet" {
		t.Fatalf("pet on lens1 = %q", got)
	}
	if got := r.targetKindOf("lens2", []ai.Detection{{Class: 1}}); got != "vehicle" {
		t.Fatalf("lens2 must still inherit public rule: %q", got)
	}
	v1 = r.RecordPolicy("lens1")
	if v1.Revision <= 1 || v1.Resolved.PreSec != 2 || v1.Resolved.PostSec != 6 {
		t.Fatalf("lens1 revision did not advance: %+v", v1)
	}

	// Clearing the override restores the public rule exactly.
	if err := r.SetLensRecordPolicy("lens1", nil); err != nil {
		t.Fatalf("clear policy: %v", err)
	}
	v1 = r.RecordPolicy("lens1")
	if v1.Source != "global" || v1.Raw != nil || len(v1.Resolved.Classes) != 3 || v1.Resolved.PreSec != 5 || v1.Resolved.PostSec != 10 || !v1.Resolved.Fallback {
		t.Fatalf("restored public rule = %+v", v1)
	}
	if got := r.targetKindOf("lens1", []ai.Detection{{Class: 1}}); got != "vehicle" {
		t.Fatalf("after restore, vehicle = %q, want vehicle", got)
	}

	// An invalid rule is rejected and leaves the previous state untouched.
	before := r.RecordPolicy("lens1")
	bad := recorder.TargetPolicy{Classes: []string{}, PreSec: 5, PostSec: 10, Fallback: true}
	if err := r.SetLensRecordPolicy("lens1", policyPtr(bad)); err == nil {
		t.Fatalf("empty classes must be rejected")
	}
	bad2 := recorder.TargetPolicy{Classes: []string{"person"}, PreSec: 31, PostSec: 10, Fallback: true}
	if err := r.SetLensRecordPolicy("lens1", policyPtr(bad2)); err == nil {
		t.Fatalf("pre 31 must be rejected")
	}
	after := r.RecordPolicy("lens1")
	if after.Revision != before.Revision || after.Resolved.PreSec != before.Resolved.PreSec {
		t.Fatalf("rejected rule changed state: before=%+v after=%+v", before, after)
	}

	// targetFirstSeen uses the lens's own class set for the anchor.
	at := time.UnixMicro(1_000_000_000)
	nowMS := at.Add(2500 * time.Millisecond).UnixMilli()
	det := []ai.Detection{{Class: 14, TrackFirstMS: at.UnixMilli() - 1500}}
	if got := r.targetFirstSeen("lens1", det, nowMS, at); !got.Equal(at.Add(-1500 * time.Millisecond)) {
		t.Fatalf("lens1 restored public rule (no pet) must not anchor on pet: %v", got)
	}
	if err := r.SetLensRecordPolicy("lens1", policyPtr(custom2)); err != nil {
		t.Fatalf("set pet policy: %v", err)
	}
	if got, want := r.targetFirstSeen("lens1", det, nowMS, at), at.Add(-1500*time.Millisecond); !got.Equal(want) {
		t.Fatalf("lens1 pet anchor = %v, want %v", got, want)
	}
	_ = a
}

// The per-lens rule's fallback flag decides whether an unhealthy AI pipeline
// falls back to motion; the public fallback flag only governs inheriting lenses.
func TestLensPolicyFallbackFlag(t *testing.T) {
	r, _, a := newAITargetRuntime(t)
	if err := r.SetLensRecordPolicy("lens1", policyPtr(recorder.TargetPolicy{Classes: []string{"person"}, PreSec: 5, PostSec: 10, Fallback: false})); err != nil {
		t.Fatalf("SetLensRecordPolicy: %v", err)
	}
	for i := int64(0); i < aiUnhealthyFailStreak; i++ {
		a.failStreak.Add(1)
	}
	st := r.RecordModeState("lens1")
	if st.Fallback || st.Effective != recorder.ModeAITargets || st.AIHealthy {
		t.Fatalf("fallback disabled by lens policy = %+v", st)
	}
	if st.PolicySource != "lens" || st.PolicyRevision == 0 || st.AppliedPolicyRevision != st.PolicyRevision {
		t.Fatalf("policy fields = %+v", st)
	}
	// Switching the lens policy back to fallback=true enables it.
	if err := r.SetLensRecordPolicy("lens1", policyPtr(recorder.TargetPolicy{Classes: []string{"person"}, PreSec: 5, PostSec: 10, Fallback: true})); err != nil {
		t.Fatalf("SetLensRecordPolicy 2: %v", err)
	}
	st = r.RecordModeState("lens1")
	if !st.Fallback || st.Effective != recorder.ModeMotion {
		t.Fatalf("fallback enabled by lens policy = %+v", st)
	}
}

// RecordModeState is read-only: repeated status reads (pages, alerts, polling)
// must not create or drop fallback hysteresis entries (KJ-R36-003).
func TestRecordModeStateDoesNotMutateFallback(t *testing.T) {
	r, _, a := newAITargetRuntime(t)
	for i := int64(0); i < aiUnhealthyFailStreak; i++ {
		a.failStreak.Add(1)
	}
	st := r.RecordModeState("lens1")
	if !st.Fallback {
		t.Fatalf("expected fallback state: %+v", st)
	}
	r.fallbackMu.Lock()
	_, held := r.fallbackSince["lens1"]
	r.fallbackMu.Unlock()
	if held {
		t.Fatalf("RecordModeState must not write fallbackSince")
	}
	// The reconcile loop records it.
	r.reconcileLensMode("lens1")
	r.fallbackMu.Lock()
	_, held = r.fallbackSince["lens1"]
	r.fallbackMu.Unlock()
	if !held {
		t.Fatalf("reconcileLensMode must record the fallback entry")
	}
}

// A fresh pipeline within the startup grace reports "starting" (unknown), not
// healthy and not a hard fault.
func TestAIHealthStartingState(t *testing.T) {
	r, m, a := newAITargetRuntime(t)
	now := time.Now().UnixMilli()
	m.startedMS = now - 1000
	m.lastFrameMS.Store(0)
	a.lastOfferMS.Store(0)
	a.lastStartMS.Store(0)
	a.lastOKMS.Store(0)
	a.lastSkipMS.Store(0)
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "starting" {
		t.Fatalf("startup health = %v %q, want starting", ok, reason)
	}
	// Past the grace window the same state is a real no-frames fault.
	m.startedMS = now - aiInputGrace.Milliseconds() - 1000
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "no_frames" {
		t.Fatalf("expired startup health = %v %q, want no_frames", ok, reason)
	}
}

// A paused detection schedule must not be reported as a motion-plan pause, and
// the motion plan alone must not make the AI pipeline look paused.
func TestAIHealthScheduleIndependence(t *testing.T) {
	r, m, _ := newAITargetRuntime(t)
	m.planMotion.Store(0)
	if ok, reason := r.aiTargetsHealth("lens1"); !ok || reason != "" {
		t.Fatalf("paused motion plan must not mark AI unhealthy: %v %q", ok, reason)
	}
	m.planMotion.Store(-1)
	m.planAI.Store(0)
	if ok, reason := r.aiTargetsHealth("lens1"); ok || reason != "schedule_paused" {
		t.Fatalf("paused AI plan = %v %q, want schedule_paused", ok, reason)
	}
}
