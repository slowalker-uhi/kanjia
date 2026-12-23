package httpapi

import (
	"net/http"
	"time"

	"kanjia/internal/store"
)

// handleEventCoverageInput is the read-only diagnostic companion to the event
// detail (KJ-R57-003): it returns the canonical coverage input assembled by
// the same covinput code the online API uses, the eligibility counters and
// both the Go contract result and the online API coverage fields. Paths and
// other local identifiers are never included.
func (s *Server) handleEventCoverageInput(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, errBadRequest("invalid event id"))
		return
	}
	ev, err := s.d.Store.GetEvent(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	events := []store.Event{ev}
	ems := s.annotateEventMedia(r.Context(), events)
	ev = events[0]
	em := ems[0]
	input := em.RawInput
	result := em.RawResult
	if em.HasPolicy && em.PolicyInput != nil && em.PolicyResult != nil {
		input = *em.PolicyInput
		result = *em.PolicyResult
	}
	resp := map[string]any{
		"event_id":          ev.ID,
		"lens_id":           ev.LensID,
		"has_policy":        em.HasPolicy,
		"required_from_ms":  input.RequiredFromMS,
		"required_to_ms":    input.RequiredToMS,
		"pre_ms":            input.PreMS,
		"input":             input,
		"result":            result,
		"raw_input":         em.RawInput,
		"raw_result":        em.RawResult,
		"has_evidence":      em.HasEvidence,
		"evidence_input":    em.EvidenceInput,
		"evidence_result":   em.EvidenceResult,
		"eligibility":       em.Eligibility,
		"anchor_quality":    em.AnchorQuality,
		"anchor_source":     em.AnchorSource,
		"anchor_reason":     em.AnchorReason,
		"coverage":          ev.Coverage,
		"raw_status":        ev.RawStatus,
		"raw_coverage_ms":   ev.RawCoverageMS,
		"evidence":          "index_only",
		"index_query_error": em.LensErr,
		"now_ms":            time.Now().UnixMilli(),
	}
	writeJSON(w, http.StatusOK, resp)
}
