package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Lens state values persisted in lens_state_events (KJ-R65-003). The gap
// classifier and the diagnostics page both key off these exact strings.
const (
	LensStateRecording       = "recording"
	LensStateNoSourceFrames  = "no_source_frames"
	LensStateSourceReconnect = "source_reconnecting"
	LensStateKeyframeWait    = "keyframe_wait"
	LensStatePolicyIdle      = "policy_idle"
	LensStateStorageGuard    = "storage_guard"
	LensStateCapacityPaused  = "capacity_paused"
	LensStateDisabled        = "disabled"
	LensStateStreamAvailable = "stream_available"
	LensStateUnknown         = "unknown"
)

// Evidence kinds recorded next to a state transition. lens_no_frames is only
// written when the runtime itself watched the lens receive no video frame;
// camera_offline_overlap is computed by the gap API, never stored here.
const (
	LensEvidenceLensNoFrames = "lens_no_frames"
	LensEvidencePolicy       = "policy"
	LensEvidenceStorageGuard = "storage_guard"
	LensEvidenceUnknown      = "unknown"
)

// Retention bounds for lens_state_events: 30 days or the newest 10000 rows,
// whichever cuts first (KJ-R65-003).
const (
	LensStateRetentionDays = 30
	LensStateMaxRows       = 10000
	LensStateDefaultLimit  = 200
	LensStateMaxLimit      = 1000
)

// LensStateEvent is one persisted connection/recording state transition of a
// single lens. AtMS is wall clock, LastFrameMS is the last video frame the
// runtime saw for that lens before the transition, Gen is the upstream
// generation that produced it.
type LensStateEvent struct {
	ID          int64  `json:"id"`
	LensID      string `json:"lens"`
	State       string `json:"state"`
	Reason      string `json:"reason"`
	AtMS        int64  `json:"at_ms"`
	LastFrameMS int64  `json:"last_frame_ms"`
	Gen         int64  `json:"gen"`
	Evidence    string `json:"evidence"`
	Mode        string `json:"mode"`
	Detail      string `json:"detail"`
}

// clipField bounds a text field so a runaway caller cannot grow the table
// without limit. Truncation is byte-safe for the ASCII values stored here.
func clipField(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// InsertLensStateEvent appends one transition. Callers persist transitions,
// never frames: a lens that stays in the same state writes nothing.
func (s *Store) InsertLensStateEvent(ctx context.Context, e LensStateEvent) error {
	e.LensID = strings.TrimSpace(e.LensID)
	e.State = strings.TrimSpace(e.State)
	if e.LensID == "" || e.State == "" {
		return fmt.Errorf("store: lens state event needs lens and state")
	}
	if e.AtMS <= 0 {
		e.AtMS = time.Now().UnixMilli()
	}
	_, err := s.exec(ctx, `INSERT INTO lens_state_events
		(lens_id, state, reason, at_ms, last_frame_ms, gen, evidence, mode, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		clipField(e.LensID, 128), clipField(e.State, 64), clipField(e.Reason, 128),
		e.AtMS, e.LastFrameMS, e.Gen, clipField(e.Evidence, 64), clipField(e.Mode, 32), clipField(e.Detail, 512))
	if err != nil {
		return fmt.Errorf("store: insert lens state event: %w", err)
	}
	return nil
}

// ListLensStateEvents returns transitions in ascending time order. An empty
// lensID lists every lens; fromMS/toMS of zero leave that side open; limit
// defaults to 200 and is capped at 1000.
func (s *Store) ListLensStateEvents(ctx context.Context, lensID string, fromMS, toMS int64, limit int) ([]LensStateEvent, error) {
	if limit <= 0 {
		limit = LensStateDefaultLimit
	}
	if limit > LensStateMaxLimit {
		limit = LensStateMaxLimit
	}
	q := `SELECT id, lens_id, state, reason, at_ms, last_frame_ms, gen, evidence, mode, detail
		FROM lens_state_events WHERE 1=1`
	args := make([]any, 0, 4)
	if lensID != "" {
		q += ` AND lens_id = ?`
		args = append(args, lensID)
	}
	if fromMS > 0 {
		q += ` AND at_ms >= ?`
		args = append(args, fromMS)
	}
	if toMS > 0 {
		q += ` AND at_ms <= ?`
		args = append(args, toMS)
	}
	q += ` ORDER BY at_ms ASC, id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := s.query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list lens state events: %w", err)
	}
	defer rows.Close()
	out := make([]LensStateEvent, 0, 16)
	for rows.Next() {
		var e LensStateEvent
		if err := rows.Scan(&e.ID, &e.LensID, &e.State, &e.Reason, &e.AtMS, &e.LastFrameMS, &e.Gen, &e.Evidence, &e.Mode, &e.Detail); err != nil {
			return nil, fmt.Errorf("store: scan lens state event: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PruneLensStateEvents enforces the diagnostic retention bound: rows older
// than keepMS (a duration in milliseconds) and rows beyond the newest maxRows.
// A non-positive keepMS or maxRows skips that half of the bound. Both deletes
// run in one transaction so a prune can never leave the table half cut.
func (s *Store) PruneLensStateEvents(ctx context.Context, keepMS int64, maxRows int) (int64, error) {
	var total int64
	err := s.writeTx(ctx, "prune lens state events", func(tx *sql.Tx) error {
		total = 0
		if keepMS > 0 {
			res, err := tx.ExecContext(ctx, `DELETE FROM lens_state_events WHERE at_ms < ?`, time.Now().UnixMilli()-keepMS)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			total += n
		}
		if maxRows > 0 {
			res, err := tx.ExecContext(ctx, `DELETE FROM lens_state_events WHERE id NOT IN (
				SELECT id FROM lens_state_events ORDER BY at_ms DESC, id DESC LIMIT ?)`, maxRows)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			total += n
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("store: prune lens state events: %w", err)
	}
	return total, nil
}
