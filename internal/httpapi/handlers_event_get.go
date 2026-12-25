package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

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
		// KJ-R67-007: a 404 here was invisible in the log — the access line only
		// said status 404 for a path with the id in it. Record the request id and
		// what the two database handles could see, so the next report of
		// "this event would not open" can be diagnosed from the log alone.
		if errors.Is(err, store.ErrNotFound) {
			s.logEventDetailMiss(r, id)
		}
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

// missSampleLimiter bounds how often a detail 404 runs the database sample
// (KJ-R69-003): the log line is always written, the sample is limited so a
// 404 storm cannot turn into one transaction per request.
type missSampleLimiter struct {
	mu      sync.Mutex
	count   int
	resetMS int64
}

const (
	missSampleWindowMS = int64(60_000)
	missSampleLimit    = 30
)

func (l *missSampleLimiter) allow(nowMS int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.resetMS == 0 || nowMS >= l.resetMS {
		l.resetMS = nowMS + missSampleWindowMS
		l.count = 0
	}
	if l.count >= missSampleLimit {
		return false
	}
	l.count++
	return true
}

// logEventDetailMiss writes the one diagnostic line for a detail 404. It
// carries no credentials and no event content: the id, the request id, and
// what one short read snapshot (plus, when the write gate is free, the write
// handle) could see at that moment.
func (s *Server) logEventDetailMiss(r *http.Request, id int64) {
	rid := requestIDFrom(r.Context())
	if !s.missSample.allow(time.Now().UnixMilli()) {
		s.d.Log.Log(context.Background(), slog.LevelWarn, "event detail not found",
			"rid", rid, "event_id", id, "diag", "rate_limited")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Second)
	defer cancel()
	d := s.d.Store.DiagnoseEventLookup(ctx, id)
	s.d.Log.Log(ctx, slog.LevelWarn, "event detail not found",
		"rid", rid,
		"event_id", id,
		"max_id", d.MaxID,
		"visible_read", d.VisibleRead,
		"visible_write", d.VisibleWrite,
		"write_checked", d.WriteChecked,
		"read_tx", d.ReadTxOK,
		"read_err", d.ReadErr,
		"write_err", d.WriteErr,
	)
}
