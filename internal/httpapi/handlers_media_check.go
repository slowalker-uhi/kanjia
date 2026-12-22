package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"kanjia/internal/mediaverify"
	"kanjia/internal/store"
)

// mediaVerifier lazily builds the process-wide original-recording verifier.
// The verifier owns all FFmpeg/FFprobe/file access; the HTTP layer only passes
// an event and the authenticated user's identity for cooldown accounting.
func (s *Server) mediaVerifier() *mediaverify.Verifier {
	s.mediaOnce.Do(func() {
		s.mediaV = mediaverify.New(mediaverify.Options{
			FFmpeg:   s.d.Cfg.FFmpegPath(),
			FFprobe:  s.d.Cfg.FFprobePath(),
			Roots:    s.recordingRoots(),
			Segments: s.d.Store.SegmentsBetween,
			Open:     s.openLensStats,
			Helper:   s.d.Cfg.Storage.MediaCoreBin,
			Now:      time.Now,
		})
	})
	return s.mediaV
}

// handleEventMediaCheck runs one bounded read-only verification of the
// original recording segments that back an event (KJ-R57-001). It never
// transcodes, never writes, never exposes host paths, and its result is kept
// in memory only: a restart returns the event to "unverified".
func (s *Server) handleEventMediaCheck(w http.ResponseWriter, r *http.Request) {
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
	s.annotateEventMedia(r.Context(), events)
	ev = events[0]
	user := "anonymous"
	if p, ok := principalFrom(r.Context()); ok {
		user = p.Username + "|" + p.TokenID
	}
	check, err := s.mediaVerifier().Verify(r.Context(), user, ev, ev.MediaFingerprint)
	if err != nil {
		switch {
		case errors.Is(err, mediaverify.ErrBusy):
			writeErr(w, apiError{Status: http.StatusServiceUnavailable, Code: "media_check_busy",
				Msg: "已有录像核验正在进行，请稍后再试"})
		case errors.Is(err, mediaverify.ErrCooldown):
			var ce *mediaverify.CooldownError
			if errors.As(err, &ce) {
				secs := int((ce.Left + time.Second - 1) / time.Second)
				if secs < 1 {
					secs = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(secs))
				writeErr(w, apiError{Status: http.StatusTooManyRequests, Code: "media_check_cooldown",
					Msg: "刚核验过，请 " + strconv.Itoa(secs) + " 秒后再试"})
				return
			}
			writeErr(w, apiError{Status: http.StatusTooManyRequests, Code: "media_check_cooldown",
				Msg: "刚核验过，请稍后再试"})
		default:
			writeErr(w, err)
		}
		return
	}
	ev.MediaCheck = check
	writeJSON(w, http.StatusOK, ev)
}
