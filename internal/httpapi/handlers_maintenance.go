package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"kanjia/internal/runtime"
)

// writeStorageErr reports a maintenance job that had to wait its turn. Both the
// reconcile sweep and the clip backfill may only touch the recordings tree one
// at a time; the caller should retry, so this is 409 rather than 500.
func writeStorageErr(w http.ResponseWriter, err error) {
	if errors.Is(err, runtime.ErrStorageBusy) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok":    false,
			"error": "another storage job is running, try again in a minute",
			"code":  "storage_busy",
		})
		return
	}
	writeErr(w, err)
}

// handleReconcileRecordings adopts recording files that never made it into the
// segment index and drops rows whose file is gone.
func (s *Server) handleReconcileRecordings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DryRun *bool `json:"dry_run"`
	}
	dry := true
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			writeErr(w, err)
			return
		}
		if body.DryRun != nil {
			dry = *body.DryRun
		}
	}
	if s.d.Live == nil {
		writeErr(w, fmt.Errorf("runtime is not available"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	rep, err := s.d.Live.ReconcileRecordings(ctx, dry)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	if !dry {
		_ = s.d.Store.Audit(r.Context(), "admin", "recordings.reconcile",
			fmt.Sprintf("indexed=%d deleted_rows=%d scanned=%d bytes=%d",
				rep.Indexed, rep.DeletedRows, rep.Scanned, rep.Bytes),
			clientIP(r, s.d.Cfg.HTTP.TrustProxy))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": rep, "last": s.d.Live.LastReconcile()})
}

// handleReconcileStatus returns the most recent sweep without touching disk.
func (s *Server) handleReconcileStatus(w http.ResponseWriter, r *http.Request) {
	if s.d.Live == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "last": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "last": s.d.Live.LastReconcile()})
}

// handlePatrolStorage reports coverage and gaps for the last N days.
func (s *Server) handlePatrolStorage(w http.ResponseWriter, r *http.Request) {
	if s.d.Live == nil {
		writeErr(w, fmt.Errorf("runtime is not available"))
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	rep, err := s.d.Live.PatrolStorage(ctx, days)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": rep})
}

// handleBackfillClips drives the historical clip backfill (KJ-R42-004).
// Without a plan_id it only previews a bounded candidate range and returns a
// plan id; confirming calls it again with that plan_id, which executes exactly
// the previewed query. Nothing is written without a plan.
func (s *Server) handleBackfillClips(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DryRun     *bool    `json:"dry_run"`
		Limit      int      `json:"limit"`
		PlanID     string   `json:"plan_id"`
		Lens       string   `json:"lens"`
		Types      []string `json:"types"`
		SinceHours int      `json:"since_hours"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			writeErr(w, err)
			return
		}
	}
	if s.d.Live == nil {
		writeErr(w, fmt.Errorf("runtime is not available"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	var rep runtime.BackfillReport
	var err error
	confirm := body.PlanID != ""
	if confirm {
		rep, err = s.d.Live.RunClipPlan(ctx, body.PlanID, body.Limit)
	} else {
		sinceMS := int64(0)
		if body.SinceHours > 0 {
			sinceMS = time.Now().Add(-time.Duration(body.SinceHours) * time.Hour).UnixMilli()
		}
		rep, err = s.d.Live.CreateClipPlan(ctx, sinceMS, body.Limit, body.Lens, body.Types)
	}
	if err != nil {
		if errors.Is(err, runtime.ErrClipPlanExpired) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"ok": false, "error": "补齐计划已过期或被别的请求使用了，请重新预览", "code": "plan_expired",
			})
			return
		}
		writeStorageErr(w, err)
		return
	}
	if confirm && rep.Made+rep.Partial > 0 {
		_ = s.d.Store.Audit(r.Context(), "admin", "recordings.backfill_clips",
			fmt.Sprintf("made=%d partial=%d failed=%d unavailable=%d pending=%d bytes=%d",
				rep.Made, rep.Partial, rep.Failed, rep.Unavailable, rep.Pending, rep.Bytes),
			clientIP(r, s.d.Cfg.HTTP.TrustProxy))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": rep})
}

// handleClipInventory reports what clip files actually exist on disk, bounded
// and cached (KJ-R42-007). It is read-only.
func (s *Server) handleClipInventory(w http.ResponseWriter, r *http.Request) {
	if s.d.Live == nil {
		writeErr(w, fmt.Errorf("runtime is not available"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	inv, err := s.d.Live.ClipInventory(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": inv})
}

// handleArchive copies (or moves) segments that aged past archive_after_days to
// the archive directory. It refuses when archiving is off instead of pretending
// to have done something.
func (s *Server) handleArchive(w http.ResponseWriter, r *http.Request) {
	if s.d.Live == nil {
		writeErr(w, fmt.Errorf("runtime is not available"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	rep, err := s.d.Live.ArchiveNow(ctx)
	if err != nil {
		if errors.Is(err, runtime.ErrArchiveOff) {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":    false,
				"error": "归档没有开启：先在设置里填归档目录，并把「多少天前的录像归档」设成大于 0",
				"code":  "archive_off",
			})
			return
		}
		writeStorageErr(w, err)
		return
	}
	_ = s.d.Store.Audit(r.Context(), "admin", "recordings.archive",
		fmt.Sprintf("dir=%s candidates=%d copied=%d moved=%d present=%d failed=%d bytes=%d",
			rep.Dir, rep.Candidates, rep.Copied, rep.Moved, rep.Present, rep.Failed, rep.Bytes),
		clientIP(r, s.d.Cfg.HTTP.TrustProxy))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": rep})
}
