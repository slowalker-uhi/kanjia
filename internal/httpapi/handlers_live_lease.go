package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// leaseIDMaxLen keeps the map key bounded: a client chooses it, so it must not
// be able to grow the registry with a megabyte-long id.
const leaseIDMaxLen = 64

type leaseRequest struct {
	ID string `json:"id"`
}

// handleLiveLease renews (POST) the caller's viewing lease. The page calls it
// while it is on #/live; the reply carries the lifetime so the client does not
// have to know the server's policy.
func (s *Server) handleLiveLease(w http.ResponseWriter, r *http.Request) {
	var req leaseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&req); err != nil || req.ID == "" || len(req.ID) > leaseIDMaxLen {
		writeErr(w, errBadRequest("id is required"))
		return
	}
	ttl := s.lease.touch(req.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"ttl_s": int(ttl / time.Second),
	})
}

// handleLiveLeaseRelease ends the lease now. The page calls it when it leaves
// #/live with nothing parked, or when it stops the streams by hand.
func (s *Server) handleLiveLeaseRelease(w http.ResponseWriter, r *http.Request) {
	var req leaseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&req); err != nil || req.ID == "" || len(req.ID) > leaseIDMaxLen {
		writeErr(w, errBadRequest("id is required"))
		return
	}
	ended := s.lease.release(req.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ended": ended})
}

// leaseContext attaches a lease to a live stream: cancelling the lease cancels
// this stream's context, which the runtime already treats as "the viewer left".
// A request without a lease keeps the old behaviour (the socket and the client's
// own stop are the only bounds).
func (s *Server) leaseContext(r *http.Request) (context.Context, func()) {
	id := r.URL.Query().Get("lease")
	if id == "" || len(id) > leaseIDMaxLen {
		return r.Context(), func() {}
	}
	ctx, cancel := context.WithCancel(r.Context())
	unregister := s.lease.register(id, cancel)
	return ctx, func() {
		unregister()
		cancel()
	}
}

// sweepLeases runs until the process ends. It is the only timer in the lease
// path: renewal is driven by requests, expiry by this tick.
func (s *Server) sweepLeases() {
	t := time.NewTicker(liveLeaseTick)
	defer t.Stop()
	for range t.C {
		if n := s.lease.sweep(); n > 0 {
			s.d.Log.Info("live lease expired", "streams", n)
		}
	}
}
