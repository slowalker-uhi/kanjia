package httpapi

import (
	"net/http"

	"kanjia/internal/recorder"
	"kanjia/internal/runtime"
)

// lensRecordPolicyPayload is the PUT body of /api/lenses/{id}/record-policy.
// A null policy restores the public rule; any other value is a complete
// per-lens override (classes, pre/post seconds, fallback).
type lensRecordPolicyPayload struct {
	Policy *recorder.TargetPolicy `json:"policy"`
}

// globalPolicyFromConfig mirrors runtime.GlobalTargetPolicy for the no-live
// path (tests, read-only tooling).
func (s *Server) globalPolicyFromConfig() recorder.TargetPolicy {
	return recorder.TargetPolicy{
		Classes:  recorder.CanonicalClasses(s.d.Cfg.Storage.AITargetClasses),
		PreSec:   s.d.Cfg.Storage.AITargetPreSec,
		PostSec:  s.d.Cfg.Storage.AITargetPostSec,
		Fallback: s.d.Cfg.Storage.AITargetFallback,
	}
}

// recordPolicyView resolves a lens policy without a running runtime.
func (s *Server) recordPolicyView(lensID, settings string) runtime.RecordPolicyView {
	global := s.globalPolicyFromConfig()
	resolved := global
	var raw *recorder.TargetPolicy
	source := "global"
	if p, ok, err := recorder.ParseLensPolicy(settings); err == nil && ok {
		resolved = p
		cp := p
		raw = &cp
		source = "lens"
	}
	return runtime.RecordPolicyView{
		LensID:   lensID,
		Source:   source,
		Raw:      raw,
		Resolved: resolved,
		Applied:  resolved,
		Global:   global,
	}
}

func (s *Server) handleGetLensRecordPolicy(w http.ResponseWriter, r *http.Request) {
	lens, err := s.d.Store.GetLens(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	resp := map[string]any{"ok": true, "lens_id": lens.ID}
	if s.d.Live != nil {
		policies := s.d.Live.RecordPolicies()
		if v, ok := policies[lens.ID]; ok {
			resp["policy"] = v
		} else {
			resp["policy"] = s.recordPolicyView(lens.ID, lens.Settings)
		}
		resp["mode"] = s.d.Live.RecordModeStates()[lens.ID]
	} else {
		resp["policy"] = s.recordPolicyView(lens.ID, lens.Settings)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePutLensRecordPolicy(w http.ResponseWriter, r *http.Request) {
	lens, err := s.d.Store.GetLens(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	var p lensRecordPolicyPayload
	if err := decodeJSON(w, r, &p); err != nil {
		writeErr(w, err)
		return
	}
	if p.Policy != nil {
		if err := recorder.ValidateTargetPolicy(*p.Policy); err != nil {
			writeErr(w, apiError{Status: http.StatusBadRequest, Code: "invalid_setting", Msg: err.Error()})
			return
		}
		cp := *p.Policy
		cp.Classes = recorder.CanonicalClasses(cp.Classes)
		p.Policy = &cp
	}
	merged, err := recorder.WithLensPolicy(lens.Settings, p.Policy)
	if err != nil {
		writeErr(w, apiError{Status: http.StatusBadRequest, Code: "invalid_setting", Msg: err.Error()})
		return
	}
	if err := s.d.Store.UpdateLensSettings(r.Context(), lens.ID, merged); err != nil {
		writeErr(w, err)
		return
	}
	if s.d.Live != nil {
		if err := s.d.Live.SetLensRecordPolicy(lens.ID, p.Policy); err != nil {
			writeErr(w, apiError{Status: http.StatusBadRequest, Code: "invalid_setting", Msg: err.Error()})
			return
		}
	}
	_ = s.d.Store.Audit(r.Context(), "admin", "lens.record_policy", lens.ID, clientIP(r, s.d.Cfg.HTTP.TrustProxy))
	resp := map[string]any{"ok": true, "lens_id": lens.ID}
	if s.d.Live != nil {
		resp["policy"] = s.d.Live.RecordPolicies()[lens.ID]
		resp["mode"] = s.d.Live.RecordModeStates()[lens.ID]
	} else {
		resp["policy"] = s.recordPolicyView(lens.ID, merged)
	}
	writeJSON(w, http.StatusOK, resp)
}
