package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// motionLensDiag is one lens in the motion governance diagnostics: the live
// detector counters (since process start) plus the event classification
// buckets for the requested window (KJ-R45 motion governance).
type motionLensDiag struct {
	runtime.MotionStat
	Counts []store.MotionQualityStat `json:"counts"`
}

// handleMotionDiagnostics answers the events page's "为什么这段没有有效移动"
// panel. It only reads: live detector counters from the runtime, and per-type
// event counts from the store. minutes defaults to 60 (30 also common), max 24h.
func (s *Server) handleMotionDiagnostics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lens := q.Get("lens")
	minutes := 60
	if v, err := strconv.Atoi(q.Get("minutes")); err == nil {
		minutes = v
	}
	if minutes < 1 {
		minutes = 1
	}
	if minutes > 24*60 {
		minutes = 24 * 60
	}
	now := time.Now().UnixMilli()
	from := now - int64(minutes)*60*1000
	var stats []runtime.MotionStat
	if s.d.Live != nil {
		stats = s.d.Live.MotionStats()
	}
	out := make([]motionLensDiag, 0, len(stats))
	for _, st := range stats {
		if lens != "" && st.Lens != lens {
			continue
		}
		cnt, err := s.d.Store.MotionQualityCounts(r.Context(), st.Lens, from)
		if err != nil {
			writeErr(w, err)
			return
		}
		out = append(out, motionLensDiag{MotionStat: st, Counts: cnt})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"minutes": minutes,
		"from_ms": from,
		"now_ms":  now,
		"lenses":  out,
	})
}
