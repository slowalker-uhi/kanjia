package runtime

import (
	"fmt"
	"time"

	"kanjia/internal/recorder"
)

// lensPolicyState is the per-lens AI target rule override and the resolved
// rule that was last handed to the recorder. Custom=false means the lens
// inherits the public (global) rule. Revision increments on every accepted
// change, so the UI can tell a saved rule from the one the recorder applied.
type lensPolicyState struct {
	Custom     bool
	Raw        recorder.TargetPolicy
	Revision   int64
	Applied    recorder.TargetPolicy
	AppliedRev int64
	AppliedAt  int64
}

// RecordPolicyView is the API-facing snapshot of one lens's AI target rule.
// Raw is nil when the lens inherits the public rule; Resolved is what will be
// used next, Applied is what the recorder is actually running.
type RecordPolicyView struct {
	LensID          string                 `json:"lens_id"`
	Source          string                 `json:"source"` // "global" or "lens"
	Raw             *recorder.TargetPolicy `json:"raw"`
	Resolved        recorder.TargetPolicy  `json:"resolved"`
	Applied         recorder.TargetPolicy  `json:"applied"`
	Revision        int64                  `json:"revision"`
	AppliedRevision int64                  `json:"applied_revision"`
	AppliedAtMS     int64                  `json:"applied_at_ms,omitempty"`
	Global          recorder.TargetPolicy  `json:"global"`
}

func clonePolicy(p recorder.TargetPolicy) recorder.TargetPolicy {
	out := p
	out.Classes = append([]string(nil), p.Classes...)
	return out
}

// globalTargetPolicyLocked returns the public AI target rule from the current
// configuration. Callers hold r.mu.
func (r *Runtime) globalTargetPolicyLocked() recorder.TargetPolicy {
	return recorder.TargetPolicy{
		Classes:  recorder.CanonicalClasses(r.cfg.Storage.AITargetClasses),
		PreSec:   r.cfg.Storage.AITargetPreSec,
		PostSec:  r.cfg.Storage.AITargetPostSec,
		Fallback: r.cfg.Storage.AITargetFallback,
	}
}

// GlobalTargetPolicy returns the public AI target rule.
func (r *Runtime) GlobalTargetPolicy() recorder.TargetPolicy {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.globalTargetPolicyLocked()
}

// lensTargetPolicy resolves the rule one lens currently uses: its own override
// when it has one, otherwise the public rule. The bool reports whether the lens
// has a custom override.
func (r *Runtime) lensTargetPolicy(lensID string) (recorder.TargetPolicy, bool) {
	r.policyMu.Lock()
	st := r.lensPolicies[lensID]
	r.policyMu.Unlock()
	if st.Custom {
		return clonePolicy(st.Raw), true
	}
	return r.GlobalTargetPolicy(), false
}

// lensTargetClasses is a convenience wrapper used by the target filter and the
// first-seen anchor.
func (r *Runtime) lensTargetClasses(lensID string) []string {
	p, _ := r.lensTargetPolicy(lensID)
	return p.Classes
}

// lensFallbackEnabled reports whether the lens's resolved rule allows falling
// back to motion recording when the AI pipeline is unhealthy.
func (r *Runtime) lensFallbackEnabled(lensID string) bool {
	p, _ := r.lensTargetPolicy(lensID)
	return p.Fallback
}

// SetLensRecordPolicy replaces (raw != nil) or clears (raw == nil) the lens's
// own AI target rule. Clearing restores the public rule. Validation happens
// before any state changes, so a rejected rule leaves everything untouched.
func (r *Runtime) SetLensRecordPolicy(lensID string, raw *recorder.TargetPolicy) error {
	if raw != nil {
		if err := recorder.ValidateTargetPolicy(*raw); err != nil {
			return err
		}
	}
	var cp recorder.TargetPolicy
	if raw != nil {
		cp = clonePolicy(*raw)
		cp.Classes = recorder.CanonicalClasses(cp.Classes)
	}
	r.policyMu.Lock()
	if r.lensPolicies == nil {
		r.lensPolicies = make(map[string]lensPolicyState)
	}
	st := r.lensPolicies[lensID]
	st.Revision++
	if raw != nil {
		st.Custom = true
		st.Raw = cp
	} else {
		st.Custom = false
		st.Raw = recorder.TargetPolicy{}
	}
	r.lensPolicies[lensID] = st
	r.policyMu.Unlock()
	r.applyLensPolicy(lensID)
	return nil
}

// setLensPolicyConfigured installs the override read from the stored lens
// settings at camera start. It does not validate again: ParseLensPolicy already
// did, and a corrupt blob was reported by the caller.
func (r *Runtime) setLensPolicyConfigured(lensID string, raw *recorder.TargetPolicy) {
	var cp recorder.TargetPolicy
	custom := raw != nil
	if custom {
		cp = clonePolicy(*raw)
		cp.Classes = recorder.CanonicalClasses(cp.Classes)
	}
	r.policyMu.Lock()
	if r.lensPolicies == nil {
		r.lensPolicies = make(map[string]lensPolicyState)
	}
	st := r.lensPolicies[lensID]
	st.Revision++
	if custom {
		st.Custom = true
		st.Raw = cp
	} else {
		st.Custom = false
		st.Raw = recorder.TargetPolicy{}
	}
	r.lensPolicies[lensID] = st
	r.policyMu.Unlock()
	r.applyLensPolicy(lensID)
}

// applyLensPolicy hands the resolved rule to the recorder and records what was
// applied. The recorder applies pre/post to new target windows; an active
// segment keeps its current rule until it closes.
func (r *Runtime) applyLensPolicy(lensID string) {
	resolved, _ := r.lensTargetPolicy(lensID)
	if r.rec != nil {
		r.rec.SetLensTargetWindow(lensID,
			time.Duration(resolved.PreSec)*time.Second,
			time.Duration(resolved.PostSec)*time.Second)
	}
	now := time.Now().UnixMilli()
	r.policyMu.Lock()
	if r.lensPolicies == nil {
		r.lensPolicies = make(map[string]lensPolicyState)
	}
	st := r.lensPolicies[lensID]
	st.Applied = clonePolicy(resolved)
	st.AppliedRev = st.Revision
	st.AppliedAt = now
	r.lensPolicies[lensID] = st
	r.policyMu.Unlock()
	if r.rec != nil {
		r.reconcileLensMode(lensID)
	}
}

// RecordPolicy returns the full policy view of one lens.
func (r *Runtime) RecordPolicy(lensID string) RecordPolicyView {
	global := r.GlobalTargetPolicy()
	r.policyMu.Lock()
	st := r.lensPolicies[lensID]
	r.policyMu.Unlock()
	resolved := global
	raw := (*recorder.TargetPolicy)(nil)
	source := "global"
	if st.Custom {
		resolved = clonePolicy(st.Raw)
		cp := clonePolicy(st.Raw)
		raw = &cp
		source = "lens"
	}
	applied := st.Applied
	if st.AppliedRev == 0 {
		applied = clonePolicy(resolved)
	}
	return RecordPolicyView{
		LensID:          lensID,
		Source:          source,
		Raw:             raw,
		Resolved:        clonePolicy(resolved),
		Applied:         clonePolicy(applied),
		Revision:        st.Revision,
		AppliedRevision: st.AppliedRev,
		AppliedAtMS:     st.AppliedAt,
		Global:          clonePolicy(global),
	}
}

// RecordPolicies returns the policy view for every lens the runtime knows.
func (r *Runtime) RecordPolicies() map[string]RecordPolicyView {
	r.lensModeMu.Lock()
	ids := make(map[string]bool, len(r.lensModes))
	for id := range r.lensModes {
		ids[id] = true
	}
	r.lensModeMu.Unlock()
	r.policyMu.Lock()
	for id := range r.lensPolicies {
		ids[id] = true
	}
	r.policyMu.Unlock()
	out := make(map[string]RecordPolicyView, len(ids))
	for id := range ids {
		out[id] = r.RecordPolicy(id)
	}
	return out
}

// policyError wraps a validation error with context for the API layer.
func policyError(lensID string, err error) error {
	return fmt.Errorf("lens %s record_policy: %w", lensID, err)
}
