package httpapi

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"kanjia/internal/runtime"
)

// Cover candidate workbench endpoints (Round 60, KJ-R60-001/002/003).
//
// The user picks from a bounded set of candidate frames extracted from the
// event's own readable raw recording (or verified clip). The current cover
// stays untouched until POST .../apply; publishing is a CAS on the event's
// thumb revision and can be undone for a short TTL. No endpoint accepts a
// path or a shell argument from the client.

func (s *Server) handleCoverCandidates(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil || id <= 0 {
		writeErr(w, errBadRequest("invalid event id"))
		return
	}
	if _, err := s.d.Store.GetEvent(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	job, err := s.d.Live.RequestCoverCandidates(r.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, runtime.ErrCoverBusy):
			writeErr(w, apiError{Status: http.StatusTooManyRequests, Code: "cover_busy",
				Msg: "已有封面候选任务在排队，请稍后再试"})
		default:
			writeErr(w, err)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleCoverJob(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil || id <= 0 {
		writeErr(w, errBadRequest("invalid event id"))
		return
	}
	jobID := r.PathValue("job")
	job, ok := s.d.Live.GetCoverJob(id, jobID)
	if !ok {
		writeErr(w, apiError{Status: http.StatusNotFound, Code: "cover_job_not_found", Msg: "封面候选任务不存在或已过期"})
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCoverFrame(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil || id <= 0 {
		writeErr(w, errBadRequest("invalid event id"))
		return
	}
	jobID := r.PathValue("job")
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if err != nil || idx < 0 {
		writeErr(w, errBadRequest("invalid candidate index"))
		return
	}
	path, ok := s.d.Live.CoverCandidateFile(id, jobID, idx)
	if !ok {
		writeErr(w, apiError{Status: http.StatusNotFound, Code: "cover_candidate_not_found", Msg: "候选帧不存在或已过期"})
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, apiError{Status: http.StatusNotFound, Code: "cover_candidate_not_found", Msg: "候选帧不存在或已过期"})
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 {
		writeErr(w, apiError{Status: http.StatusNotFound, Code: "cover_candidate_not_found", Msg: "候选帧不存在或已过期"})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Disposition", `inline; filename="`+filepath.Base(path)+`"`)
	http.ServeContent(w, r, filepath.Base(path), time.Now(), f)
}

func (s *Server) handleCoverApply(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil || id <= 0 {
		writeErr(w, errBadRequest("invalid event id"))
		return
	}
	jobID := r.PathValue("job")
	var body struct {
		Index *int `json:"index"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	if body.Index == nil || *body.Index < 0 {
		writeErr(w, errBadRequest("index is required"))
		return
	}
	job, err := s.d.Live.ApplyCoverCandidate(r.Context(), id, jobID, *body.Index)
	if err != nil {
		switch {
		case errors.Is(err, runtime.ErrCoverStale):
			writeErr(w, apiError{Status: http.StatusConflict, Code: "cover_stale",
				Msg: "封面已被其他操作修改，请重新寻找运动画面"})
		default:
			writeErr(w, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCoverUndo(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil || id <= 0 {
		writeErr(w, errBadRequest("invalid event id"))
		return
	}
	jobID := r.PathValue("job")
	job, err := s.d.Live.UndoCoverCandidate(r.Context(), id, jobID)
	if err != nil {
		switch {
		case errors.Is(err, runtime.ErrCoverUndoUnavailable):
			writeErr(w, apiError{Status: http.StatusConflict, Code: "cover_undo_unavailable",
				Msg: "原封面已不可恢复"})
		case errors.Is(err, runtime.ErrCoverStale):
			writeErr(w, apiError{Status: http.StatusConflict, Code: "cover_stale",
				Msg: "封面已被其他操作修改"})
		default:
			writeErr(w, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, job)
}
