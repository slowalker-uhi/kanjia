package httpapi

import (
	"net/http"

	"kanjia/internal/store"
)

// handleGetEvent returns one event by id.
func (s *Server) handleGetEvent(w http.ResponseWriter, r *http.Request) {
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
	// The detail modal shows who was recognised; the list handler already does
	// the same batched lookup.
	if fm, err := s.d.Store.EventFacesFor(r.Context(), []int64{id}); err == nil {
		ev.Faces = fm[id]
	}
	events := []store.Event{ev}
	s.annotateEventMedia(r.Context(), events)
	ev = events[0]
	// Attach a cached original-recording verification result if one exists for
	// this exact event+segment revision. This is a map lookup only; FFmpeg is
	// never started from a detail request (KJ-R57-001).
	ev.MediaCheck = s.mediaVerifier().Get(ev.ID, ev.MediaFingerprint)
	writeJSON(w, http.StatusOK, ev)
}
