package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// handleListAlerts returns operational alerts, open ones first. The UI polls it
// with ?open=1; the history view passes ?open=0.
func (s *Server) handleListAlerts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	open := q.Get("open") != "0"
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := s.d.Live.Alerts(r.Context(), open, limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	if list == nil {
		list = []store.Alert{}
	}
	// "open" used to be len(list), which meant the history view reported the
	// number of history rows as if they were open alerts. Ask for the open set
	// separately when the caller asked for history, so the field always means
	// what its name says.
	openCount := len(list)
	if !open {
		if pending, perr := s.d.Live.Alerts(r.Context(), true, 0); perr == nil {
			openCount = len(pending)
		}
	}
	labels := map[string]string{
		runtime.AlertCameraOffline: runtime.AlertKindLabel(runtime.AlertCameraOffline),
		runtime.AlertDiskLow:       runtime.AlertKindLabel(runtime.AlertDiskLow),
		runtime.AlertRecordGap:     runtime.AlertKindLabel(runtime.AlertRecordGap),
		runtime.AlertTargetFail:    runtime.AlertKindLabel(runtime.AlertTargetFail),
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "alerts": list, "count": len(list), "open": openCount, "labels": labels,
	})
}

// handleAckAlert marks one alert as seen without closing it.
func (s *Server) handleAckAlert(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, errBadRequest("alert id is required"))
		return
	}
	if err := s.d.Live.AckAlert(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, errNotFound("unknown alert"))
			return
		}
		writeErr(w, err)
		return
	}
	if p, ok := principalFrom(r.Context()); ok {
		_ = s.d.Store.Audit(r.Context(), p.Username, "alert.ack", strconv.FormatInt(id, 10),
			clientIP(r, s.d.Cfg.HTTP.TrustProxy))
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
