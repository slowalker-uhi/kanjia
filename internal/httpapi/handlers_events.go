package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"kanjia/internal/evsearch"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
	"kanjia/internal/thumb"
)

// handleListEvents returns events newest first.
func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.EventFilter{
		LensID: q.Get("lens"),
		Type:   q.Get("type"),
		Types:  parseTypesCSV(q.Get("types")),
	}
	if v := strings.TrimSpace(q.Get("motion_quality")); v != "" {
		for _, part := range strings.Split(v, ",") {
			switch p := strings.TrimSpace(part); p {
			case "":
			case "confirmed":
				f.MotionQualities = append(f.MotionQualities, "confirmed_motion")
			case "env":
				f.MotionQualities = append(f.MotionQualities, "environment_change")
			case "unclassified":
				f.MotionQualities = append(f.MotionQualities, "")
			default:
				f.MotionQualities = append(f.MotionQualities, p)
			}
		}
	}
	if v := q.Get("min_score"); v != "" {
		if fv, err := strconv.ParseFloat(v, 64); err == nil && fv > 0 {
			f.MinScore = fv
		}
	}
	f.FromMS = queryInt64(q.Get("from"))
	f.ToMS = queryInt64(q.Get("to"))
	f.Limit = int(queryInt64(q.Get("limit")))
	f.Offset = int(queryInt64(q.Get("offset")))
	if v := q.Get("handled"); v != "" {
		b := v == "1" || strings.EqualFold(v, "true")
		f.Handled = &b
	}
	if v := q.Get("clip"); v != "" {
		b := v == "1" || strings.EqualFold(v, "true")
		f.HasClip = &b
	}
	if v := strings.TrimSpace(q.Get("clip_state")); v != "" {
		switch v {
		case "playable", "generating", "recoverable", "unavailable", "none":
			f.ClipState = v
		default:
			writeErr(w, errBadRequest("clip_state 必须是 playable、generating、recoverable、unavailable 或 none"))
			return
		}
	}
	if v := q.Get("person"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
			f.PersonID = id
		}
	}
	// The `q` box takes a short phrase, not just a substring: word-like pieces
	// ("车", "昨天", "有切片") become filters, and whatever is left is matched
	// against lens, person and rule names. Explicit query parameters always win
	// over what the phrase implies.
	phrase := strings.TrimSpace(q.Get("q"))
	parsed := evsearch.Parse(phrase, time.Now())
	if f.Type == "" && len(f.Types) == 0 && len(parsed.Types) > 0 {
		f.Types = parsed.Types
	}
	if f.FromMS == 0 && parsed.FromMS > 0 {
		f.FromMS = parsed.FromMS
	}
	if f.ToMS == 0 && parsed.ToMS > 0 {
		f.ToMS = parsed.ToMS
	}
	if f.HasClip == nil && parsed.HasClip != nil {
		f.HasClip = parsed.HasClip
	}
	f.Query = parsed.Text
	if f.Query == "" && len(parsed.Types) == 0 && parsed.HasClip == nil && parsed.FromMS == 0 {
		// Nothing recognisable and no leftover text: this is not a search, so
		// do not let an empty Query drop into the name-matching SQL.
		f.Query = ""
	}
	events, err := s.d.Store.ListEvents(r.Context(), f)
	if err != nil {
		writeErr(w, err)
		return
	}
	total, err := s.d.Store.CountEvents(r.Context(), f)
	if err != nil {
		writeErr(w, err)
		return
	}
	clipSummary, err := s.d.Store.EventClipSummary(r.Context(), f)
	if err != nil {
		writeErr(w, err)
		return
	}
	if events == nil {
		events = []store.Event{}
	}
	// Attach recognised faces in one query instead of per row.
	if len(events) > 0 {
		ids := make([]int64, len(events))
		for i, ev := range events {
			ids[i] = ev.ID
		}
		if fm, err := s.d.Store.EventFacesFor(r.Context(), ids); err == nil {
			for i := range events {
				events[i].Faces = fm[events[i].ID]
			}
		}
	}
	s.annotateEventMedia(r.Context(), events)
	// Echo back how the phrase was understood so the UI can show the chips and
	// nobody has to guess why a word narrowed the list.
	types := parsed.Types
	if types == nil {
		types = []string{}
	}
	chips := parsed.Chips
	if chips == nil {
		chips = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events":       events,
		"count":        len(events),
		"total":        total,
		"clip_summary": clipSummary,
		"parsed": map[string]any{
			"types": types,
			"from":  parsed.FromMS,
			"to":    parsed.ToMS,
			"clip":  parsed.HasClip,
			"text":  parsed.Text,
			"chips": chips,
		},
	})
}

// handleEventStats aggregates the events table.
func (s *Server) handleEventStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.d.Store.EventUsage(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleEventHandled flips the handled flag.
func (s *Server) handleEventHandled(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, errBadRequest("bad event id"))
		return
	}
	var body struct {
		Handled *bool `json:"handled"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	handled := true
	if body.Handled != nil {
		handled = *body.Handled
	}
	if err := s.d.Store.SetEventHandled(r.Context(), id, handled); err != nil {
		writeErr(w, err)
		return
	}
	ev, err := s.d.Store.GetEvent(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

// handleDeleteEvent removes one event and its thumbnail.
func (s *Server) handleDeleteEvent(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, errBadRequest("bad event id"))
		return
	}
	ev, err := s.d.Store.DeleteEvent(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if ev.ThumbPath != "" {
		if err := os.Remove(ev.ThumbPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.d.Log.Warn("event thumbnail removal failed", "path", ev.ThumbPath, "err", err)
		}
	}
	if ev.ClipPath != "" {
		if err := os.Remove(ev.ClipPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.d.Log.Warn("event clip removal failed", "path", ev.ClipPath, "err", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

// handleEventClip serves the extracted clip.
func (s *Server) handleEventClip(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, errBadRequest("bad event id"))
		return
	}
	ev, err := s.d.Store.GetEvent(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if ev.ClipPath == "" {
		writeErr(w, errNotFound("event has no clip"))
		return
	}
	switch ev.ClipStatus {
	case "", "ready", "partial":
	default:
		// pending/failed/unavailable rows carry no playable clip.
		writeErr(w, errNotFound("event has no clip"))
		return
	}
	if r.URL.Query().Get("codec") == "h264" && ev.ClipCodec != "h264" {
		// Browser cannot decode the native clip (HEVC/Opus): transcode on
		// demand to a fragmented H.264 MP4, never touching the source file.
		if _, statErr := os.Stat(ev.ClipPath); statErr != nil {
			writeErr(w, errNotFound("clip is gone"))
			return
		}
		height, _ := strconv.Atoi(r.URL.Query().Get("h"))
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if err := s.d.Live.StreamClipPlayback(r.Context(), ev.ClipPath, w, runtime.PlayOptions{Height: height}); err != nil && r.Context().Err() == nil {
			s.d.Log.Warn("clip compat transcode failed", "event", ev.ID, "err", err)
		}
		return
	}
	f, err := os.Open(ev.ClipPath)
	if err != nil {
		writeErr(w, errNotFound("clip is gone"))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "clip.mp4", st.ModTime(), f)
}

// handleEventClipRetry re-cuts one event's clip from real source segments
// (the 「补齐短片」 action in the event detail, KJ-R41).
func (s *Server) handleEventClipRetry(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, errBadRequest("bad event id"))
		return
	}
	if s.d.Live == nil {
		writeErr(w, fmt.Errorf("runtime is not available"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	status, err := s.d.Live.RetryEventClip(ctx, id)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeErr(w, errNotFound("event not found"))
		case errors.Is(err, runtime.ErrClipRetryInProgress):
			writeErr(w, apiError{Status: http.StatusConflict, Code: "clip_retry_in_progress", Msg: "该事件的短片正在生成中，请稍候"})
		case errors.Is(err, runtime.ErrClipBlocked):
			writeErr(w, apiError{Status: http.StatusConflict, Code: "clip_blocked", Msg: "该事件未开启录像，无法生成短片"})
		case errors.Is(err, runtime.ErrClipNoSource):
			writeErr(w, apiError{Status: http.StatusConflict, Code: "clip_no_source", Msg: "该事件没有可用的原始录像素材，无法生成短片"})
		case errors.Is(err, runtime.ErrClipCutFailed):
			writeErr(w, apiError{Status: http.StatusBadGateway, Code: "clip_cut_failed", Msg: "短片生成失败，可再次重试"})
		default:
			writeErr(w, err)
		}
		return
	}
	_ = s.d.Store.Audit(r.Context(), "admin", "events.clip_retry",
		fmt.Sprintf("event=%d status=%s", id, status),
		clientIP(r, s.d.Cfg.HTTP.TrustProxy))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": status})
}

// thumbMaxWidth is the widest ?w= we will honour. The stored file is 960 px
// square on this hardware; asking for more than that would be an upscale.
const thumbMaxWidth = 960

// thumbWidth turns ?w= into a target width, or 0 for "serve the file". Values
// outside 64..960 are ignored rather than answered with an error, so a stale
// bookmark or a hand-typed number still gets a picture.
func thumbWidth(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil || n < 64 || n > thumbMaxWidth {
		return 0
	}
	return n
}

// handleEventThumb serves the stored JPEG, scaled down when ?w= asks for it.
func (s *Server) handleEventThumb(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, errBadRequest("bad event id"))
		return
	}
	ev, err := s.d.Store.GetEvent(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	// The snapshot endpoint tells the truth about the lifecycle instead of
	// returning an undifferentiated 404: pending is "not ready yet" (425, no
	// caching), unavailable/missing are terminal absences, failed is a real
	// failure (KJ-R51).
	state, reason := thumbStateOf(ev)
	switch state {
	case thumbStatePending:
		w.Header().Set("Cache-Control", "no-store")
		writeErr(w, apiError{Status: http.StatusTooEarly, Code: "thumbnail_pending", Msg: "快照生成中"})
		return
	case thumbStateUnavailable:
		w.Header().Set("Cache-Control", "no-store")
		writeErr(w, apiError{Status: http.StatusNotFound, Code: "thumbnail_unavailable", Msg: "没有可用画面"})
		return
	case thumbStateMissing:
		w.Header().Set("Cache-Control", "no-store")
		writeErr(w, apiError{Status: http.StatusNotFound, Code: "thumbnail_missing", Msg: "快照文件缺失"})
		return
	case thumbStateFailed:
		w.Header().Set("Cache-Control", "no-store")
		writeErr(w, apiError{Status: http.StatusInternalServerError, Code: "thumbnail_failed", Msg: "快照生成失败：" + reason})
		return
	}
	f, err := os.Open(ev.ThumbPath)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		writeErr(w, apiError{Status: http.StatusNotFound, Code: "thumbnail_missing", Msg: "快照文件缺失"})
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	width := thumbWidth(r.URL.Query().Get("w"))
	if width == 0 {
		http.ServeContent(w, r, "thumb.jpg", st.ModTime(), f)
		return
	}
	// The grid draws the cover at ~232 px; the stored file is 960. Decoding and
	// averaging per request costs about 10 ms and saves 3/4 of the bytes, which
	// on a phone scrolling a page of 60 cards is the difference between a grid
	// of pictures and a grid of grey boxes.
	img, err := jpeg.Decode(f)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		writeErr(w, apiError{Status: http.StatusInternalServerError, Code: "thumbnail_unreadable", Msg: "快照文件无法解码"})
		return
	}
	// Thumbnails written before the encoder cropped them are square with the
	// picture letterboxed. Trim first so the resized response is the picture
	// itself, not the picture plus two bars the browser has to hide.
	img = thumb.Trim(img)
	small := thumb.Downscale(img, width)
	if small == nil {
		// Asked for a size at or above the original: send the file as stored.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			writeErr(w, err)
			return
		}
		http.ServeContent(w, r, "thumb.jpg", st.ModTime(), f)
		return
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 78}); err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	if _, err := w.Write(buf.Bytes()); err != nil {
		return
	}
}

func queryInt64(v string) int64 {
	if v == "" {
		return 0
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func pathInt64(r *http.Request, name string) (int64, error) {
	return strconv.ParseInt(r.PathValue(name), 10, 64)
}
