package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Event is a detected activity window on one lens.
type Event struct {
	ID         int64   `json:"id"`
	LensID     string  `json:"lens_id"`
	Type       string  `json:"type"`
	Level      int     `json:"level"`
	StartMS    int64   `json:"start_ms"`
	EndMS      int64   `json:"end_ms"`
	Score      float64 `json:"score"`
	HasPerson  bool    `json:"has_person"`
	Zones      string  `json:"zones"`
	ClipPath   string  `json:"clip_path"`
	ThumbPath  string  `json:"thumb_path"`
	Detections string  `json:"detections"`
	Handled    bool    `json:"handled"`
	HandledAt  int64   `json:"handled_at"`
	CreatedAt  int64   `json:"created_at"`
	// FaceStatus says what the recognizer made of this event: named, unknown,
	// small, night, no_face, or rejected:<why>. Empty on events recorded
	// before the column existed, and on events with no person in them.
	FaceStatus string `json:"face_status,omitempty"`
	// FaceScanMS is when the native backfill last looked at this event. Zero
	// means "never", which is how the pass knows an event recorded before the
	// rescan read the recordings is still owed one look.
	FaceScanMS int64 `json:"face_scan_ms,omitempty"`
	// Faces is filled by the HTTP layer (it is not a column).
	Faces []EventFace `json:"faces,omitempty"`
	// RawStatus / RawCoverageMS / ClipState are filled by the HTTP layer from
	// the real recording index and the files on disk, never from the event
	// clip pointer alone (KJ-R35-007). They are not columns.
	RawStatus     string `json:"raw_status,omitempty"`
	RawCoverageMS int64  `json:"raw_coverage_ms,omitempty"`
	// RawMediaState / RawReasonCode mirror coverage.raw_media_state and
	// coverage.raw_reason_code at the top level of the event (KJ-R64-007).
	// rawMediaContract fills both from one decision, so list, detail and SSE
	// carry the typed answer even when a reader cannot see the coverage object.
	RawMediaState string `json:"raw_media_state,omitempty"`
	RawReasonCode string `json:"raw_reason_code,omitempty"`
	ClipState     string `json:"clip_state,omitempty"`
	// MediaCheck is a transient in-memory original-recording verification
	// result attached by the HTTP layer (KJ-R57-001). It is never persisted.
	MediaCheck *MediaCheck `json:"media_check,omitempty"`
	// MediaFingerprint identifies the event revision + eligible segment
	// identities used by the media check cache. Not persisted, not serialized.
	MediaFingerprint string `json:"-"`
	// FirstSeenMS / ConfirmMS / LastConfirmMS are the media timeline anchors
	// of an AI target event: when the tracker first saw the object, when the
	// confirming frame was decoded and when the last confirmed detection was
	// seen. Zero on motion/rule events and on events recorded before these
	// columns existed (KJ-R38-006).
	FirstSeenMS   int64 `json:"first_seen_ms,omitempty"`
	ConfirmMS     int64 `json:"confirm_ms,omitempty"`
	LastConfirmMS int64 `json:"last_confirm_ms,omitempty"`
	// PolicyPreMS / PolicyPostMS / PolicyMode / PolicyRev record the rule that
	// was actually applied when the event was created, so a later change of
	// the lens rule cannot rewrite the history of this event.
	PolicyPreMS  int64  `json:"policy_pre_ms,omitempty"`
	PolicyPostMS int64  `json:"policy_post_ms,omitempty"`
	PolicyMode   string `json:"policy_mode,omitempty"`
	PolicyRev    int64  `json:"policy_rev,omitempty"`
	// Anchor provenance (KJ-R56-001): how trustworthy FirstSeenMS is as a
	// media-time anchor. Quality is exact | estimated | legacy | unavailable;
	// Source names where the timestamp came from (for example
	// decode_output_clock) and Reason is an operator-readable explanation.
	// Rows recorded before these columns existed have empty values and are
	// reported as legacy by the HTTP layer.
	AnchorQuality string `json:"anchor_quality,omitempty"`
	AnchorSource  string `json:"anchor_source,omitempty"`
	AnchorReason  string `json:"anchor_reason,omitempty"`
	// Event clip lifecycle (KJ-R41). ClipStatus is the persisted state of the
	// event's own short clip: '' (legacy rows), pending, ready, partial,
	// failed, recoverable, unavailable, blocked. The clip is independent of
	// raw recording: a clip can be ready while RawStatus is none.
	ClipStatus          string `json:"clip_status,omitempty"`
	ClipError           string `json:"clip_error,omitempty"`
	ClipRequestedFromMS int64  `json:"clip_requested_from_ms,omitempty"`
	ClipRequestedToMS   int64  `json:"clip_requested_to_ms,omitempty"`
	ClipActualFromMS    int64  `json:"clip_actual_from_ms,omitempty"`
	ClipActualToMS      int64  `json:"clip_actual_to_ms,omitempty"`
	ClipAnchorMS        int64  `json:"clip_anchor_ms,omitempty"`
	ClipDurationMS      int64  `json:"clip_duration_ms,omitempty"`
	ClipCodec           string `json:"clip_codec,omitempty"`
	ClipWidth           int    `json:"clip_width,omitempty"`
	ClipHeight          int    `json:"clip_height,omitempty"`
	ClipBytes           int64  `json:"clip_bytes,omitempty"`
	ClipSource          string `json:"clip_source,omitempty"`
	ClipUpdatedMS       int64  `json:"clip_updated_ms,omitempty"`
	// ClipTaskGen is the generation of the latest clip task for this event.
	// Every new task (live capture, retry, historical backfill) bumps it, and
	// a worker may only publish results while its own generation is current
	// (KJ-R42-005).
	ClipTaskGen int64 `json:"clip_task_gen,omitempty"`
	// MotionQuality / MotionReason classify motion events without removing
	// or rewriting the event itself (KJ-R45): confirmed_motion,
	// environment_change, static_suspect, low_area_noise or needs_review.
	MotionQuality string `json:"motion_quality,omitempty"`
	MotionReason  string `json:"motion_reason,omitempty"`
	// RecordIntent says what kind of raw recording obligation this event was
	// created under (KJ-R58-001): continuous | motion | target | evidence | none.
	// It is a snapshot of the effective recording mode at creation time; empty
	// on rows recorded before the column existed (reported as unknown).
	RecordIntent string `json:"record_intent,omitempty"`
	// EvidenceFromMS / EvidenceToMS are the raw-evidence window the recorder
	// actually armed for this event (KJ-R59-002): applied pre-roll before the
	// trigger frame through applied post-roll after the last trigger. Zero on
	// policy events (their window is derived from first_seen/last_confirm) and
	// on rows created before these columns existed.
	EvidenceFromMS int64 `json:"evidence_from_ms,omitempty"`
	EvidenceToMS   int64 `json:"evidence_to_ms,omitempty"`
	// ThumbQuality classifies the content of the cover image (KJ-R58-004):
	// trigger_visible | target_present | motion_nearby | representative |
	// unverified | no_target | suspect_environment. Empty on old rows.
	ThumbQuality string `json:"thumb_quality,omitempty"`
	// ThumbEvidence is the bounded provenance of the cover stored at insert
	// time (KJ-R64-005): the motion classification metrics of the very frame
	// that became the cover, its SHA-256 and the verifier outcome. Compact
	// JSON; empty on rows recorded before the column existed.
	ThumbEvidence string `json:"thumb_evidence,omitempty"`
	// ThumbHash / ThumbRev / ThumbCurEvidence describe the cover that is
	// CURRENTLY published (KJ-R65-005), unlike the immutable ThumbEvidence of
	// the trigger frame. ThumbHash is "sha256:"+hex of the stored JPEG bytes,
	// ThumbRev is monotonic per event, and ThumbCurEvidence is compact JSON
	// with the hash, source, frame time, verifier, quality, manual flag and
	// revision of that image. Empty on rows recorded before the columns.
	ThumbHash        string `json:"thumb_hash,omitempty"`
	ThumbRev         int64  `json:"thumb_rev,omitempty"`
	ThumbCurEvidence string `json:"thumb_cur_evidence,omitempty"`
	// Snapshot (thumbnail) lifecycle (KJ-R51), independent of the clip: the
	// picture of the trigger frame can be pending while the clip is ready and
	// the other way round. ThumbState is '' (legacy), pending, ready,
	// unavailable or failed; ThumbError is a stable reason code. The HTTP
	// layer may derive "missing" / "file_unreadable" from the real file.
	ThumbState     string `json:"thumb_state,omitempty"`
	ThumbError     string `json:"thumb_error,omitempty"`
	ThumbUpdatedMS int64  `json:"thumb_updated_ms,omitempty"`
	ThumbFrameMS   int64  `json:"thumb_frame_ms,omitempty"`
	ThumbSource    string `json:"thumb_source,omitempty"`
	// ThumbAttempt is the CAS counter of the snapshot task: only the worker
	// holding the current attempt may publish a result (KJ-R51).
	ThumbAttempt int `json:"thumb_attempt,omitempty"`
	// ThumbRequestedMS is when the user last asked to regenerate this
	// event's snapshot on demand (KJ-R52). It drives the per-event cooldown
	// so repeated clicks never enqueue duplicate tasks.
	ThumbRequestedMS int64 `json:"thumb_requested_ms,omitempty"`
	// ThumbRepair / ThumbRepairReason / ThumbRetryAfterMS are derived by the
	// HTTP layer: whether a single-event snapshot repair is offered for this
	// event, why not, and how long the cooldown still runs. Not columns.
	ThumbRepair       bool   `json:"thumb_repair,omitempty"`
	ThumbRepairReason string `json:"thumb_repair_reason,omitempty"`
	ThumbRetryAfterMS int64  `json:"thumb_retry_after_ms,omitempty"`
	// ThumbSourceOffsetMS is the decoded frame's offset inside the source
	// media (clip or segment), recorded so a representative cover can be
	// audited without pretending it is the trigger frame (KJ-R53).
	ThumbSourceOffsetMS int64  `json:"thumb_source_offset_ms,omitempty"`
	ThumbVerifyEngine   string `json:"thumb_verify_engine,omitempty"`
	ThumbVerifyMS       int64  `json:"thumb_verify_ms,omitempty"`
	ThumbRequestedMode  string `json:"thumb_requested_mode,omitempty"`
	// ThumbManual is set once a user explicitly chose, restored or kept a
	// cover for this event (KJ-R62-004). Automatic cover selection must never
	// overwrite a manual choice, including after an undo.
	ThumbManual bool `json:"thumb_manual,omitempty"`
	// SourceCapability / SourceReason / ThumbSourceType / FrameTimeQuality /
	// ThumbRepresentative are derived by the HTTP layer from the real source
	// material and the persisted snapshot lifecycle (KJ-R53). Not columns.
	SourceCapability    string `json:"source_capability,omitempty"`
	SourceReason        string `json:"source_reason,omitempty"`
	ThumbSourceType     string `json:"thumb_source_type,omitempty"`
	FrameTimeQuality    string `json:"frame_time_quality,omitempty"`
	ThumbRepresentative bool   `json:"thumb_representative,omitempty"`
	// ThumbRepresentativeOffered tells the detail page that an explicit
	// representative cover (not the trigger-time frame) can be generated from
	// this event's own clip (KJ-R53).
	ThumbRepresentativeOffered bool `json:"thumb_representative_offered,omitempty"`
	// Coverage is filled by the HTTP layer (not a column): how much of the
	// policy-required pre + target + post window the readable index really
	// covers (KJ-R38-006).
	Coverage *EventCoverage `json:"coverage,omitempty"`
}

// EventCoverage describes the policy window required for an AI target event
// and how much of it is actually present in readable recording segments.
type EventCoverage struct {
	Status         string     `json:"status"` // full, partial, none, pending, unknown
	RequiredFromMS int64      `json:"required_from_ms,omitempty"`
	RequiredToMS   int64      `json:"required_to_ms,omitempty"`
	CoveredMS      int64      `json:"covered_ms"`
	RequiredMS     int64      `json:"required_ms"`
	Missing        [][2]int64 `json:"missing,omitempty"`
	Segments       int        `json:"segments,omitempty"`
	PreMS          int64      `json:"policy_pre_ms,omitempty"`
	PostMS         int64      `json:"policy_post_ms,omitempty"`
	Historical     bool       `json:"historical,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	// FirstAvailableMS is the earliest readable coverage inside the required
	// window, and AvailableSpans lists the merged readable intervals there
	// (bounded). The UI uses them to decide whether there really is saved
	// pre-roll before the event start (KJ-R40-002).
	FirstAvailableMS int64      `json:"first_available_ms,omitempty"`
	AvailableSpans   [][2]int64 `json:"available_spans,omitempty"`
	MissingTruncated bool       `json:"missing_truncated"`
	// PendingUntilMS is set when the required window still extends into the
	// future (post-roll not yet elapsed) or an open segment is expected to
	// fill the remaining gaps: the status is pending until that time.
	PendingUntilMS int64 `json:"pending_until_ms,omitempty"`
	// Shared coverage contract fields (KJ-R54). Gaps are classified instead of
	// being a single pending boolean; a fresh writer can never hide a prefix or
	// middle gap that closed segments already failed to cover.
	Gaps            []CoverageGap `json:"gaps,omitempty"`
	PendingTailMS   int64         `json:"pending_tail_ms,omitempty"`
	UnrecoverableMS int64         `json:"unrecoverable_ms,omitempty"`
	PreMissingMS    int64         `json:"pre_missing_ms,omitempty"`
	PrePendingMS    int64         `json:"pre_pending_ms,omitempty"`
	PreState        string        `json:"pre_state,omitempty"`
	PreOK           bool          `json:"pre_ok,omitempty"`
	FirstSeenMS     int64         `json:"first_seen_ms,omitempty"`
	LastConfirmMS   int64         `json:"last_confirm_ms,omitempty"`
	WritingTail     bool          `json:"writing_tail,omitempty"`
	// Anchor provenance and evidence level (KJ-R56-001/002): the coverage
	// block is index evidence only ("index_only"), and PreOK is only true
	// when the pre-roll is neither missing nor still pending.
	AnchorQuality string `json:"anchor_quality,omitempty"`
	AnchorSource  string `json:"anchor_source,omitempty"`
	AnchorReason  string `json:"anchor_reason,omitempty"`
	Evidence      string `json:"evidence,omitempty"`
	// PreSaved* describe the saved readable coverage that actually intersects
	// the pre-roll window [required_from, first_seen). They are computed from
	// the full merged intervals (never from the truncated AvailableSpans), so
	// the UI can jump to real pre-roll only when it exists (KJ-R57-002).
	PreSavedFromMS int64 `json:"pre_saved_from_ms,omitempty"`
	PreSavedToMS   int64 `json:"pre_saved_to_ms,omitempty"`
	PreSavedMS     int64 `json:"pre_saved_ms,omitempty"`
	// Raw media contract (KJ-R58-003): raw_status=none is only a coverage
	// classification, not a physical cause. These fields explain why.
	RawMediaState    string `json:"raw_media_state,omitempty"`    // available | partial | writing | missing | blocked | expired | unknown
	RawReasonCode    string `json:"raw_reason_code,omitempty"`    // ok | partial | writing | not_recorded | record_disabled | policy_not_triggered | file_missing | storage_unavailable | expired | query_failed | clip_only | unknown
	RawEvidenceLevel string `json:"raw_evidence_level,omitempty"` // index_only | none
	RecordingIntent  string `json:"recording_intent,omitempty"`   // continuous | motion | target | evidence | none
	EventAnchorMS    int64  `json:"event_anchor_ms,omitempty"`
	RetainedUntilMS  int64  `json:"retained_until_ms,omitempty"`
}

// CoverageGap is one missing interval classified by the shared contract.
type CoverageGap struct {
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Kind   string `json:"kind"`   // unrecoverable | pending
	Reason string `json:"reason"` // pre_roll_missing | post_roll_missing | recording_gap | writing_tail
}

// EventFilter narrows ListEvents.
type EventFilter struct {
	LensID   string
	Type     string
	Types    []string
	MinScore float64
	FromMS   int64
	ToMS     int64
	Handled  *bool
	Limit    int
	Offset   int
	// Query is a case-insensitive substring match over the things a person can
	// actually name: the lens, a recognised face, or a region rule.
	Query string
	// HasClip narrows to events that do (true) or do not (false) have a clip.
	HasClip *bool
	// PersonID keeps only events where that person was recognised.
	PersonID int64
	// MotionQuality keeps only events whose classification is one of these
	// values (or '' = unclassified). Empty slice means no restriction.
	MotionQualities []string
	// ClipState narrows to one clip lifecycle bucket: playable, generating,
	// recoverable, unavailable or none. Empty means no restriction.
	ClipState string
}

// Clip bucket SQL fragments shared by the filter, the summary and the tests.
// Each event lands in exactly one bucket, in this order:
//
//	generating  pending/collecting/processing/queued
//	recoverable failed/recoverable
//	unavailable missing/unavailable/blocked
//	playable    clip_path <> '' AND clip_status IN ('ready','partial','')
//	none        everything else
const (
	clipGeneratingSQL  = "clip_status IN ('pending','collecting','processing','queued')"
	clipRecoverableSQL = "clip_status IN ('failed','recoverable')"
	clipUnavailableSQL = "clip_status IN ('missing','unavailable','blocked')"
	clipPlayableSQL    = "clip_path <> '' AND clip_status IN ('ready','partial','')"
)

// EventClipSummary counts events per clip lifecycle bucket for the current
// filters, so the events page can show real numbers above the list.
type EventClipSummary struct {
	Total       int `json:"total"`
	Playable    int `json:"playable"`
	Generating  int `json:"generating"`
	Recoverable int `json:"recoverable"`
	Unavailable int `json:"unavailable"`
	None        int `json:"none"`
}

// EventClipSummary counts clip buckets over the filter with the clip-state
// narrowing removed: the band must keep showing the full distribution while
// the list is narrowed to one bucket. Other filters (type, lens, window, the
// legacy has-clip switch) stay applied, so the numbers match the list.
func (s *Store) EventClipSummary(ctx context.Context, f EventFilter) (EventClipSummary, error) {
	f.ClipState = ""
	where, args := eventWhere(f)
	q := `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN ` + clipPlayableSQL + ` THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN ` + clipGeneratingSQL + ` THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN ` + clipRecoverableSQL + ` THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN ` + clipUnavailableSQL + ` THEN 1 ELSE 0 END), 0)
		FROM events`
	if where != "" {
		q += " WHERE " + where
	}
	var out EventClipSummary
	var playable, generating, recoverable, unavailable int
	if err := s.db.QueryRowContext(ctx, q, args...).Scan(&out.Total, &playable, &generating, &recoverable, &unavailable); err != nil {
		return EventClipSummary{}, fmt.Errorf("store: event clip summary: %w", err)
	}
	out.Playable = playable
	out.Generating = generating
	out.Recoverable = recoverable
	out.Unavailable = unavailable
	out.None = out.Total - playable - generating - recoverable - unavailable
	if out.None < 0 {
		out.None = 0
	}
	return out, nil
}

// InsertEvent stores an event and returns its id.
func (s *Store) InsertEvent(ctx context.Context, e Event) (int64, error) {
	// Round 65: event creation can extend a protection window, so it shares the
	// gate with DeleteSegmentSafe and recovery (KJ-R65-001).
	s.segGate.Lock()
	defer s.segGate.Unlock()
	if e.LensID == "" {
		return 0, errors.New("store: event lens is required")
	}
	if e.Type == "" {
		e.Type = "motion"
	}
	if e.CreatedAt == 0 {
		e.CreatedAt = time.Now().UnixMilli()
	}
	if e.ThumbHash != "" {
		if e.ThumbRev <= 0 {
			e.ThumbRev = 1
		}
		if e.ThumbCurEvidence == "" {
			e.ThumbCurEvidence = thumbCurEvidence(e.ThumbHash, e.ThumbSource, e.ThumbSourceOffsetMS,
				e.ThumbFrameMS, "", e.ThumbVerifyEngine, e.ThumbVerifyMS, e.ThumbQuality, e.ThumbManual, e.ThumbRev)
		}
	}
	res, err := s.exec(ctx, `
		INSERT INTO events (lens_id, type, level, start_ms, end_ms, score, has_person,
		                    zones, clip_path, thumb_path, detections, handled, handled_at, created_at, face_status,
		                    face_scan_ms, first_seen_ms, confirm_ms, last_confirm_ms, policy_pre_ms, policy_post_ms,
		                    policy_mode, policy_rev, anchor_quality, anchor_source, anchor_reason,
		                    motion_quality, motion_reason, record_intent, evidence_from_ms, evidence_to_ms,
		                    thumb_state, thumb_error, thumb_updated_ms, thumb_frame_ms, thumb_source, thumb_attempt,
		                    thumb_requested_ms, thumb_requested_mode, thumb_source_offset_ms,
		                    thumb_verify_engine, thumb_verify_ms, thumb_quality, thumb_manual,
		                    thumb_evidence, thumb_hash, thumb_rev, thumb_cur_evidence)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.LensID, e.Type, e.Level, e.StartMS, e.EndMS, e.Score, boolInt(e.HasPerson),
		e.Zones, e.ClipPath, e.ThumbPath, e.Detections, boolInt(e.Handled), e.HandledAt, e.CreatedAt, e.FaceStatus,
		e.FaceScanMS, e.FirstSeenMS, e.ConfirmMS, e.LastConfirmMS, e.PolicyPreMS, e.PolicyPostMS,
		e.PolicyMode, e.PolicyRev, e.AnchorQuality, e.AnchorSource, e.AnchorReason,
		e.MotionQuality, e.MotionReason, e.RecordIntent, e.EvidenceFromMS, e.EvidenceToMS,
		e.ThumbState, e.ThumbError, e.ThumbUpdatedMS, e.ThumbFrameMS, e.ThumbSource, e.ThumbAttempt,
		e.ThumbRequestedMS, e.ThumbRequestedMode, e.ThumbSourceOffsetMS, e.ThumbVerifyEngine, e.ThumbVerifyMS,
		e.ThumbQuality, boolInt(e.ThumbManual), e.ThumbEvidence,
		e.ThumbHash, e.ThumbRev, e.ThumbCurEvidence)
	if err != nil {
		return 0, fmt.Errorf("store: insert event: %w", err)
	}
	return res.LastInsertId()
}

// EventThumbMeta is the explainable snapshot lifecycle written after the
// trigger frame or a bounded backfill (KJ-R51).
type EventThumbMeta struct {
	State          string
	Error          string
	FrameMS        int64
	Source         string
	SourceOffsetMS int64
	VerifyEngine   string
	VerifyMS       int64
	// Manual marks a user-chosen/restored/kept cover; auto updates are
	// refused once this is set (KJ-R62-004).
	Manual bool
	// Quality classifies the cover content (KJ-R58-004): trigger_visible,
	// motion_nearby, representative, unverified ...
	Quality string
	// Hash is "sha256:"+hex of the JPEG bytes that are stored at the path
	// being published (KJ-R65-005). The runtime has the bytes, so it passes
	// the hash; store-side paths never read files.
	Hash string
	// TimeQuality says how the frame time was derived: captured_trigger_frame,
	// anchor_verified, estimated, representative_not_trigger_time or unknown.
	// Empty lets the store derive it from Source and FrameMS.
	TimeQuality string
}

// UpdateEventThumb publishes a snapshot result only while attempt is still
// the current CAS counter of the row. A late writer whose attempt was
// superseded gets ok=false and must clean up its own file (KJ-R51).
func (s *Store) UpdateEventThumb(ctx context.Context, id int64, attempt int, path string, meta EventThumbMeta) (bool, error) {
	if id <= 0 {
		return false, nil
	}
	now := time.Now().UnixMilli()
	ok := false
	err := s.writeTx(ctx, "update event thumb", func(tx *sql.Tx) error {
		ok = false
		// A writer without verification evidence must not erase the verification
		// identity of the stored image (KJ-R64-005).
		q := `UPDATE events SET thumb_path = ?, thumb_state = ?, thumb_error = ?,
			thumb_updated_ms = ?, thumb_frame_ms = ?, thumb_source = ?, thumb_source_offset_ms = ?,
			thumb_quality = ?`
		args := []any{path, meta.State, meta.Error, now, meta.FrameMS, meta.Source, meta.SourceOffsetMS, meta.Quality}
		if meta.VerifyEngine != "" {
			q += `, thumb_verify_engine = ?, thumb_verify_ms = ?`
			args = append(args, meta.VerifyEngine, meta.VerifyMS)
		}
		if path != "" {
			// A published image is a new revision of the CURRENT cover: its
			// hash and self-describing evidence travel with the row (KJ-R65-005).
			rev, rerr := thumbNextRev(ctx, tx, id)
			if rerr != nil {
				return rerr
			}
			q += `, thumb_hash = ?, thumb_rev = ?, thumb_cur_evidence = ?`
			args = append(args, meta.Hash, rev, thumbCurEvidence(meta.Hash, meta.Source, meta.SourceOffsetMS,
				meta.FrameMS, meta.TimeQuality, meta.VerifyEngine, meta.VerifyMS, meta.Quality, meta.Manual, rev))
		}
		q += ` WHERE id = ? AND thumb_attempt = ? AND thumb_state = 'pending'`
		args = append(args, id, attempt)
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		ok = n > 0
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("store: update event thumb: %w", err)
	}
	return ok, nil
}

// PublishEventThumbCandidate atomically publishes a user-selected cover
// candidate over the current ready cover (KJ-R60-002). It is a CAS on the
// event's current thumb revision: when the cover changed since the job was
// created, nothing is written and ok=false is returned.
func (s *Store) PublishEventThumbCandidate(ctx context.Context, id int64, expectUpdatedMS int64, path string, meta EventThumbMeta) (bool, error) {
	if id <= 0 || path == "" {
		return false, nil
	}
	now := time.Now().UnixMilli()
	manual := boolInt(meta.Manual)
	guard := ""
	if !meta.Manual {
		guard = " AND thumb_manual = 0"
	}
	ok := false
	err := s.writeTx(ctx, "publish event thumb candidate", func(tx *sql.Tx) error {
		ok = false
		// Publish the candidate without erasing a verification identity the caller
		// did not supply: the previous image's engine/ms stay attached (KJ-R64-005).
		// The hash, evidence and revision always describe the image being
		// published (KJ-R65-005); undo passes the pre-apply snapshot so its
		// hash/evidence come back identical, only the revision moves on.
		rev, rerr := thumbNextRev(ctx, tx, id)
		if rerr != nil {
			return rerr
		}
		q := `UPDATE events SET thumb_path = ?, thumb_state = 'ready', thumb_error = '',
			thumb_updated_ms = ?, thumb_frame_ms = ?, thumb_source = ?, thumb_source_offset_ms = ?,
			thumb_quality = ?, thumb_manual = ?, thumb_hash = ?, thumb_rev = ?, thumb_cur_evidence = ?`
		args := []any{path, now, meta.FrameMS, meta.Source, meta.SourceOffsetMS, meta.Quality, manual,
			meta.Hash, rev, thumbCurEvidence(meta.Hash, meta.Source, meta.SourceOffsetMS, meta.FrameMS,
				meta.TimeQuality, meta.VerifyEngine, meta.VerifyMS, meta.Quality, meta.Manual, rev)}
		if meta.VerifyEngine != "" {
			q += `, thumb_verify_engine = ?, thumb_verify_ms = ?`
			args = append(args, meta.VerifyEngine, meta.VerifyMS)
		}
		q += ` WHERE id = ? AND thumb_state = 'ready' AND thumb_updated_ms = ?` + guard
		args = append(args, id, expectUpdatedMS)
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		ok = n > 0
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("store: publish event thumb candidate: %w", err)
	}
	return ok, nil
}

// thumbNextRev returns the next cover revision of an event. It runs inside the
// caller's write transaction so the value and the update that stores it see
// the same row; a busy retry replays both.
func thumbNextRev(ctx context.Context, tx *sql.Tx, id int64) (int64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx, `SELECT thumb_rev FROM events WHERE id = ?`, id).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	return rev + 1, nil
}

// thumbCurEvidenceDoc is the compact JSON stored in events.thumb_cur_evidence:
// it describes the image the row currently points to (KJ-R65-005), never the
// immutable trigger-frame evidence.
type thumbCurEvidenceDoc struct {
	V              int    `json:"v"`
	Hash           string `json:"hash"`
	Source         string `json:"source"`
	SourceOffsetMS int64  `json:"source_offset_ms"`
	FrameMS        int64  `json:"frame_ms"`
	TimeQuality    string `json:"time_quality"`
	VerifyEngine   string `json:"verify_engine"`
	VerifyMS       int64  `json:"verify_ms"`
	Quality        string `json:"quality"`
	Manual         bool   `json:"manual"`
	Rev            int64  `json:"rev"`
}

// thumbTimeQuality derives the frame-time provenance from the persisted source
// and frame time when the caller does not state it explicitly.
func thumbTimeQuality(source string, frameMS int64) string {
	switch source {
	case "trigger_frame":
		if frameMS > 0 {
			return "captured_trigger_frame"
		}
	case "raw_segment", "raw_anchor", "clip_anchor":
		if frameMS > 0 {
			return "anchor_verified"
		}
	case "event_clip_representative", "clip_representative":
		return "representative_not_trigger_time"
	}
	return "unknown"
}

// ThumbTimeQuality exposes the same derivation to runtime callers that
// snapshot the current cover before replacing it.
func ThumbTimeQuality(source string, frameMS int64) string {
	return thumbTimeQuality(source, frameMS)
}

// thumbCurEvidence builds the compact provenance of the current cover. A
// cover without a verified hash has no evidence: an empty string is honest,
// a hash-less document would not be.
func thumbCurEvidence(hash, source string, offsetMS, frameMS int64, timeQuality, verifyEngine string, verifyMS int64, quality string, manual bool, rev int64) string {
	if hash == "" {
		return ""
	}
	if timeQuality == "" {
		timeQuality = thumbTimeQuality(source, frameMS)
	}
	b, err := json.Marshal(thumbCurEvidenceDoc{
		V: 1, Hash: hash, Source: source, SourceOffsetMS: offsetMS, FrameMS: frameMS,
		TimeQuality: timeQuality, VerifyEngine: verifyEngine, VerifyMS: verifyMS,
		Quality: quality, Manual: manual, Rev: rev,
	})
	if err != nil {
		return ""
	}
	return string(b)
}

// ThumbCurTimeQuality returns the time_quality recorded in a
// thumb_cur_evidence JSON string, or "" when it cannot be read.
func ThumbCurTimeQuality(raw string) string {
	if raw == "" {
		return ""
	}
	var ev thumbCurEvidenceDoc
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		return ""
	}
	return ev.TimeQuality
}

// ClaimEventThumb bumps the attempt counter of a pending snapshot task and
// returns the new attempt. It returns ok=false when the row is no longer
// pending (another worker published a terminal result first).
func (s *Store) ClaimEventThumb(ctx context.Context, id int64) (int, bool, error) {
	if id <= 0 {
		return 0, false, nil
	}
	if s.closing.Load() {
		return 0, false, ErrClosing
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var attempt int
	claimed := false
	err := s.retry(ctx, "claim thumb", func() error {
		claimed = false
		row := s.wdb.QueryRowContext(ctx, `UPDATE events SET thumb_attempt = thumb_attempt + 1, thumb_updated_ms = ?
			WHERE id = ? AND thumb_state = 'pending' RETURNING thumb_attempt`, time.Now().UnixMilli(), id)
		e := row.Scan(&attempt)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		claimed = true
		return nil
	})
	if err != nil {
		return 0, false, fmt.Errorf("store: claim event thumb: %w", err)
	}
	return attempt, claimed, nil
}

// ExpirePendingThumbs closes snapshot tasks that were still pending when the
// previous process stopped: the bounded backfill will not resume them and a
// pending state must never be permanent. Called once at startup (KJ-R51).
func (s *Store) ExpirePendingThumbs(ctx context.Context, beforeMS int64) (int64, error) {
	now := time.Now().UnixMilli()
	res, err := s.exec(ctx, `UPDATE events SET thumb_state = 'unavailable', thumb_error = 'source_frame_expired',
		thumb_updated_ms = ? WHERE thumb_state = 'pending' AND thumb_updated_ms < ?`, now, beforeMS)
	if err != nil {
		return 0, fmt.Errorf("store: expire pending thumbs: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ExpireAllPendingThumbs closes every snapshot task left pending by a previous
// process. At startup there is no live worker or queue owner, so even a row
// touched seconds ago is an orphan (KJ-R53-004). The error code is distinct
// from source_frame_expired so a restart is never reported as a missing source.
func (s *Store) ExpireAllPendingThumbs(ctx context.Context, errCode string) (int64, error) {
	if errCode == "" {
		errCode = "orphaned_restart"
	}
	now := time.Now().UnixMilli()
	res, err := s.exec(ctx, `UPDATE events SET thumb_state = 'unavailable', thumb_error = ?,
		thumb_updated_ms = ? WHERE thumb_state = 'pending'`, errCode, now)
	if err != nil {
		return 0, fmt.Errorf("store: expire all pending thumbs: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// FailPendingThumb closes one orphaned pending task that has no live queue
// owner. It only applies while the row is still pending.
func (s *Store) FailPendingThumb(ctx context.Context, id int64, errCode string) (bool, error) {
	if id <= 0 {
		return false, nil
	}
	if errCode == "" {
		errCode = "task_timeout"
	}
	res, err := s.exec(ctx, `UPDATE events SET thumb_state = 'unavailable', thumb_error = ?,
		thumb_updated_ms = ? WHERE id = ? AND thumb_state = 'pending'`, errCode, time.Now().UnixMilli(), id)
	if err != nil {
		return false, fmt.Errorf("store: fail pending thumb: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ThumbPendingRow is the bounded projection used by orphan reconciliation.
type ThumbPendingRow struct {
	ID        int64
	Attempt   int
	UpdatedMS int64
}

// PendingThumbRows lists pending snapshot rows last touched before beforeMS,
// oldest first and bounded, so reconciliation stays index friendly (KJ-R53-004).
func (s *Store) PendingThumbRows(ctx context.Context, beforeMS int64, limit int) ([]ThumbPendingRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.query(ctx, `SELECT id, thumb_attempt, thumb_updated_ms FROM events
		WHERE thumb_state = 'pending' AND thumb_updated_ms < ? ORDER BY id ASC LIMIT ?`, beforeMS, limit)
	if err != nil {
		return nil, fmt.Errorf("store: pending thumb rows: %w", err)
	}
	defer rows.Close()
	var out []ThumbPendingRow
	for rows.Next() {
		var r ThumbPendingRow
		if err := rows.Scan(&r.ID, &r.Attempt, &r.UpdatedMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ThumbRetryCooldownMS is the minimum gap between two on-demand snapshot
// repair requests for the same event (KJ-R52).
const ThumbRetryCooldownMS int64 = 3000

// ThumbRepairClaim is the outcome of asking to regenerate one event's
// snapshot on demand (KJ-R52).
type ThumbRepairClaim struct {
	State           string
	Attempt         int
	RequestedAtMS   int64
	Accepted        bool
	Reason          string
	RetryAfterMS    int64
	OrigState       string
	OrigError       string
	PrevRequestedMS int64
	PrevMode        string
}

// ClaimEventThumbRepair moves one event's snapshot from an explicit terminal
// state (or a legacy empty state) to pending under a CAS on (thumb_state,
// thumb_attempt). Ready and pending rows are answered idempotently and never
// rewritten, and an older worker's attempt can therefore never publish over
// the new task. The per-event cooldown (thumb_requested_ms) rejects a second
// request that arrives too soon (KJ-R52).
func (s *Store) ClaimEventThumbRepair(ctx context.Context, id int64, nowMS, cooldownMS int64) (ThumbRepairClaim, error) {
	return s.ClaimEventThumbRepairEx(ctx, id, nowMS, cooldownMS, false, "", "")
}

// ClaimEventThumbRepairEx is ClaimEventThumbRepair with two additions for
// KJ-R53-002: a persisted ready (or legacy) row whose file was proved invalid
// may be moved to pending only when allowInvalidReady is true and the path
// still matches expectPath. Healthy ready rows stay already_ready. mode is
// stored as thumb_requested_mode so the UI and diagnostics can tell what was
// asked for while the task is pending.
func (s *Store) ClaimEventThumbRepairEx(ctx context.Context, id int64, nowMS, cooldownMS int64, allowInvalidReady bool, expectPath, mode string) (ThumbRepairClaim, error) {
	if id <= 0 {
		return ThumbRepairClaim{Reason: "not_found"}, nil
	}
	if s.closing.Load() {
		return ThumbRepairClaim{}, ErrClosing
	}
	if nowMS <= 0 {
		nowMS = time.Now().UnixMilli()
	}
	if cooldownMS < 0 {
		cooldownMS = 0
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var claim ThumbRepairClaim
	err := s.retry(ctx, "claim thumb repair", func() error {
		var state, errText, path, prevMode string
		var attempt int
		var requested int64
		err := s.wdb.QueryRowContext(ctx, `SELECT thumb_state, thumb_error, thumb_attempt, thumb_requested_ms,
			thumb_path, thumb_requested_mode FROM events WHERE id = ?`, id).
			Scan(&state, &errText, &attempt, &requested, &path, &prevMode)
		if errors.Is(err, sql.ErrNoRows) {
			claim = ThumbRepairClaim{Reason: "not_found"}
			return nil
		}
		if err != nil {
			return err
		}
		claim = ThumbRepairClaim{
			State: state, Attempt: attempt, RequestedAtMS: requested,
			OrigState: state, OrigError: errText, PrevRequestedMS: requested, PrevMode: prevMode,
		}
		switch state {
		case "pending":
			claim.Reason = "already_pending"
			return nil
		case "ready":
			if !allowInvalidReady || (expectPath != "" && path != expectPath) {
				claim.Reason = "already_ready"
				return nil
			}
		case "", "unavailable", "missing", "failed":
		default:
			claim.Reason = "state_not_repairable"
			return nil
		}
		if requested > 0 && cooldownMS > 0 && nowMS < requested+cooldownMS {
			claim.Reason = "rate_limited"
			claim.RetryAfterMS = requested + cooldownMS - nowMS
			return nil
		}
		var newAttempt int
		e := s.wdb.QueryRowContext(ctx, `UPDATE events SET thumb_state = 'pending', thumb_error = '',
			thumb_attempt = thumb_attempt + 1, thumb_requested_ms = ?, thumb_requested_mode = ?,
			thumb_updated_ms = ?, thumb_source_offset_ms = 0, thumb_verify_engine = '', thumb_verify_ms = 0
			WHERE id = ? AND thumb_state = ? AND thumb_attempt = ? AND thumb_path = ? RETURNING thumb_attempt`,
			nowMS, mode, nowMS, id, state, attempt, path).Scan(&newAttempt)
		if errors.Is(e, sql.ErrNoRows) {
			claim.Reason = "state_changed"
			claim.State = ""
			return nil
		}
		if e != nil {
			return e
		}
		claim.Accepted = true
		claim.State = "pending"
		claim.Attempt = newAttempt
		claim.RequestedAtMS = nowMS
		claim.Reason = ""
		return nil
	})
	if err != nil {
		return ThumbRepairClaim{}, fmt.Errorf("store: claim thumb repair: %w", err)
	}
	return claim, nil
}

// RevertEventThumbRepair restores the previous terminal state when a claimed
// repair could not be queued (for example the queue was temporarily full).
// Only the attempt that claimed the row may revert it, so a late rollback
// cannot erase a newer task (KJ-R52).
func (s *Store) RevertEventThumbRepair(ctx context.Context, id int64, attempt int, origState, origError string, prevRequestedMS int64, prevMode string) (bool, error) {
	if id <= 0 {
		return false, nil
	}
	res, err := s.exec(ctx, `UPDATE events SET thumb_state = ?, thumb_error = ?, thumb_requested_ms = ?,
		thumb_requested_mode = ?, thumb_updated_ms = ?
		WHERE id = ? AND thumb_state = 'pending' AND thumb_attempt = ?`,
		origState, origError, prevRequestedMS, prevMode, time.Now().UnixMilli(), id, attempt)
	if err != nil {
		return false, fmt.Errorf("store: revert event thumb repair: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetEventFaceStatus records what the recognizer made of an event. It is
// written after the fact, once the face pass finishes, so an event shows the
// reason it has no name instead of looking like the face code never ran.
func (s *Store) SetEventFaceStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 {
		return nil
	}
	if _, err := s.exec(ctx, `UPDATE events SET face_status = ? WHERE id = ?`, status, id); err != nil {
		return fmt.Errorf("store: set event face status: %w", err)
	}
	return nil
}

// SetEventFaceScan records that the native backfill has looked at an event. It
// is the marker the pass uses to skip work: an event is owed one look with the
// current rescan, not one look per pass.
func (s *Store) SetEventFaceScan(ctx context.Context, id, ms int64) error {
	if id <= 0 {
		return nil
	}
	if ms <= 0 {
		ms = time.Now().UnixMilli()
	}
	if _, err := s.exec(ctx, `UPDATE events SET face_scan_ms = ? WHERE id = ?`, ms, id); err != nil {
		return fmt.Errorf("store: set event face scan: %w", err)
	}
	return nil
}

// CountEventFaceStatus counts the recognizer's verdicts since fromMS. It is what
// turns "recognition feels bad" into a number an operator can watch move.
func (s *Store) CountEventFaceStatus(ctx context.Context, fromMS int64) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT face_status, COUNT(*) FROM events
		  WHERE start_ms >= ? AND face_status <> ''
		  GROUP BY face_status`, fromMS)
	if err != nil {
		return nil, fmt.Errorf("store: count face status: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, fmt.Errorf("store: scan face status: %w", err)
		}
		out[k] = n
	}
	return out, rows.Err()
}

// GetEvent loads one event.
//
// The pooled read handle can, under WAL, sit on a snapshot taken before the
// row was committed (KJ-R72-002 / KJ-R73-002): a detail request then answers
// 404 for an event that exists and the clip worker drops its result as "not
// found". The write handle is a single connection that always sees its own
// commits, so a miss on the pool is re-checked there before reporting
// ErrNotFound (same pattern as FindToken, store.go:656-668).
func (s *Store) GetEvent(ctx context.Context, id int64) (Event, error) {
	e, err := scanEvent(s.db.QueryRowContext(ctx, eventColumns+` WHERE id = ?`, id))
	if errors.Is(err, ErrNotFound) {
		return scanEvent(s.wdb.QueryRowContext(ctx, eventColumns+` WHERE id = ?`, id))
	}
	return e, err
}

// ListEvents returns events newest first.
func (s *Store) ListEvents(ctx context.Context, f EventFilter) ([]Event, error) {
	where, args := eventWhere(f)
	q := eventColumns
	if where != "" {
		q += " WHERE " + where
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	q += " ORDER BY start_ms DESC, id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, maxInt(f.Offset, 0))

	rows, err := s.query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list events: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CountEvents returns how many rows match the filter, so the UI can say "312
// events" instead of "60+" and stop guessing whether scrolling is worth it.
func (s *Store) CountEvents(ctx context.Context, f EventFilter) (int, error) {
	where, args := eventWhere(f)
	q := `SELECT COUNT(*) FROM events`
	if where != "" {
		q += " WHERE " + where
	}
	var n int
	if err := s.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count events: %w", err)
	}
	return n, nil
}

// MotionQualityStat is one bucket of the motion governance diagnostics.
type MotionQualityStat struct {
	Quality string `json:"quality"`
	Events  int    `json:"events"`
	Clips   int    `json:"clips"` // events whose clip is ready or partial
}

// MotionQualityCounts buckets events since fromMS: motion rows by their
// classification (” becomes unclassified) and other event types by type, so
// the diagnostics can show the motion classifier next to AI detections.
// It only reads and never changes any row (KJ-R45).
func (s *Store) MotionQualityCounts(ctx context.Context, lensID string, fromMS int64) ([]MotionQualityStat, error) {
	q := `SELECT CASE WHEN type = 'motion' THEN COALESCE(NULLIF(motion_quality,''),'unclassified') ELSE type END AS bucket,
	             COUNT(*),
	             SUM(CASE WHEN clip_path <> '' AND clip_status IN ('ready','partial','') THEN 1 ELSE 0 END)
	      FROM events WHERE start_ms >= ?`
	args := []any{fromMS}
	if lensID != "" {
		q += " AND lens_id = ?"
		args = append(args, lensID)
	}
	q += " GROUP BY bucket ORDER BY 2 DESC, 1"
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: motion quality counts: %w", err)
	}
	defer rows.Close()
	var out []MotionQualityStat
	for rows.Next() {
		var st MotionQualityStat
		if err := rows.Scan(&st.Quality, &st.Events, &st.Clips); err != nil {
			return nil, fmt.Errorf("store: scan motion quality counts: %w", err)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// eventWhere builds the shared WHERE clause for listing and counting.
func eventWhere(f EventFilter) (string, []any) {
	var where []string
	var args []any
	if f.LensID != "" {
		where = append(where, "lens_id = ?")
		args = append(args, f.LensID)
	}
	if f.Type != "" {
		where = append(where, "type = ?")
		args = append(args, f.Type)
	}
	if len(f.Types) > 0 {
		ph := make([]string, len(f.Types))
		for i, t := range f.Types {
			ph[i] = "?"
			args = append(args, t)
		}
		where = append(where, "type IN ("+strings.Join(ph, ",")+")")
	}
	if f.MinScore > 0 {
		where = append(where, "score >= ?")
		args = append(args, f.MinScore)
	}
	if f.FromMS > 0 {
		where = append(where, "end_ms >= ?")
		args = append(args, f.FromMS)
	}
	if f.ToMS > 0 {
		where = append(where, "start_ms <= ?")
		args = append(args, f.ToMS)
	}
	if f.Handled != nil {
		where = append(where, "handled = ?")
		args = append(args, boolInt(*f.Handled))
	}
	if f.ClipState != "" {
		switch f.ClipState {
		case "playable":
			where = append(where, "("+clipPlayableSQL+")")
		case "generating":
			where = append(where, "("+clipGeneratingSQL+")")
		case "recoverable":
			where = append(where, "("+clipRecoverableSQL+")")
		case "unavailable":
			where = append(where, "("+clipUnavailableSQL+")")
		case "none":
			where = append(where, "NOT (("+clipPlayableSQL+") OR ("+clipGeneratingSQL+") OR ("+clipRecoverableSQL+") OR ("+clipUnavailableSQL+"))")
		default:
			// Unknown values are rejected by the HTTP layer; the store treats
			// them as no restriction so direct callers cannot build bad SQL.
		}
	}
	if f.HasClip != nil {
		if *f.HasClip {
			where = append(where, "clip_path <> '' AND clip_status NOT IN ('pending','collecting','processing','queued','failed','missing','unavailable','blocked','recoverable')")
		} else {
			where = append(where, "(clip_path = '' OR clip_status IN ('failed','missing','unavailable','blocked','recoverable'))")
		}
	}
	if f.PersonID > 0 {
		where = append(where, `EXISTS (SELECT 1 FROM event_faces ef WHERE ef.event_id = events.id AND ef.person_id = ?)`)
		args = append(args, f.PersonID)
	}
	if len(f.MotionQualities) > 0 {
		ph := make([]string, len(f.MotionQualities))
		for i, q := range f.MotionQualities {
			ph[i] = "?"
			args = append(args, q)
		}
		where = append(where, "motion_quality IN ("+strings.Join(ph, ",")+")")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		// One box, three things worth searching: who was recognised, which rule
		// fired, and which lens it happened on. All three are names a person
		// typed somewhere else in the product.
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(
			EXISTS (SELECT 1 FROM event_faces ef JOIN persons p ON p.id = ef.person_id
			        WHERE ef.event_id = events.id AND LOWER(p.name) LIKE ?)
			OR EXISTS (SELECT 1 FROM lenses l WHERE l.id = events.lens_id AND LOWER(l.name) LIKE ?)
			OR LOWER(zones) LIKE ?
		)`)
		args = append(args, like, like, like)
	}
	if len(where) == 0 {
		return "", nil
	}
	return strings.Join(where, " AND "), args
}

// SetEventHandled flips the handled flag.
func (s *Store) SetEventHandled(ctx context.Context, id int64, handled bool) error {
	var at int64
	if handled {
		at = time.Now().UnixMilli()
	}
	res, err := s.exec(ctx, `UPDATE events SET handled = ?, handled_at = ? WHERE id = ?`, boolInt(handled), at, id)
	if err != nil {
		return fmt.Errorf("store: update event: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ExtendEvent pushes the end of an open event forward.
func (s *Store) ExtendEvent(ctx context.Context, id, endMS int64) error {
	s.segGate.Lock()
	defer s.segGate.Unlock()
	if _, err := s.exec(ctx, `UPDATE events SET end_ms = ? WHERE id = ? AND end_ms < ?`, endMS, id, endMS); err != nil {
		return fmt.Errorf("store: extend event: %w", err)
	}
	return nil
}

// ExtendEventEvidence grows an evidence event's armed protection window to at
// least [fromMS, toMS] (the recorder extends its window on every new trigger).
func (s *Store) ExtendEventEvidence(ctx context.Context, id, fromMS, toMS int64) error {
	s.segGate.Lock()
	defer s.segGate.Unlock()
	if _, err := s.exec(ctx,
		`UPDATE events SET
		   evidence_from_ms = CASE WHEN evidence_from_ms <= 0 OR evidence_from_ms > ? THEN ? ELSE evidence_from_ms END,
		   evidence_to_ms = CASE WHEN evidence_to_ms > ? THEN evidence_to_ms ELSE ? END
		 WHERE id = ?`,
		fromMS, fromMS, toMS, toMS, id); err != nil {
		return fmt.Errorf("store: extend event evidence: %w", err)
	}
	return nil
}

// ExtendEventConfirm pushes the end of an open AI target event forward and
// records the media time of its last confirmed detection (KJ-R38-006).
func (s *Store) ExtendEventConfirm(ctx context.Context, id, endMS, lastConfirmMS int64) error {
	s.segGate.Lock()
	defer s.segGate.Unlock()
	if _, err := s.exec(ctx, `UPDATE events SET end_ms = CASE WHEN end_ms < ? THEN ? ELSE end_ms END,
		last_confirm_ms = CASE WHEN last_confirm_ms < ? THEN ? ELSE last_confirm_ms END WHERE id = ?`,
		endMS, endMS, lastConfirmMS, lastConfirmMS, id); err != nil {
		return fmt.Errorf("store: extend event confirm: %w", err)
	}
	return nil
}

// UpdateEventClip records the extracted clip path.
func (s *Store) UpdateEventClip(ctx context.Context, id int64, path string) error {
	if _, err := s.exec(ctx, `UPDATE events SET clip_path = ? WHERE id = ?`, path, id); err != nil {
		return fmt.Errorf("store: update event clip: %w", err)
	}
	return nil
}

// EventClipMeta describes a generated event clip file and its real window.
type EventClipMeta struct {
	Status          string
	Error           string
	RequestedFromMS int64
	RequestedToMS   int64
	ActualFromMS    int64
	ActualToMS      int64
	AnchorMS        int64
	DurationMS      int64
	Codec           string
	Width           int
	Height          int
	Bytes           int64
	Source          string
	UpdatedMS       int64
}

// UpdateEventClipMeta writes the clip path and lifecycle metadata in one
// statement. The caller validates the file first; this only records it.
func (s *Store) UpdateEventClipMeta(ctx context.Context, id int64, path string, m EventClipMeta) error {
	if m.UpdatedMS == 0 {
		m.UpdatedMS = time.Now().UnixMilli()
	}
	if _, err := s.exec(ctx, `UPDATE events SET clip_path = ?, clip_status = ?, clip_error = ?,
		clip_requested_from_ms = ?, clip_requested_to_ms = ?, clip_actual_from_ms = ?, clip_actual_to_ms = ?,
		clip_anchor_ms = ?, clip_duration_ms = ?, clip_codec = ?, clip_width = ?, clip_height = ?,
		clip_bytes = ?, clip_source = ?, clip_updated_ms = ? WHERE id = ?`,
		path, m.Status, m.Error, m.RequestedFromMS, m.RequestedToMS, m.ActualFromMS, m.ActualToMS,
		m.AnchorMS, m.DurationMS, m.Codec, m.Width, m.Height, m.Bytes, m.Source, m.UpdatedMS, id); err != nil {
		return fmt.Errorf("store: update event clip meta: %w", err)
	}
	return nil
}

// SetEventClipStatus updates only the lifecycle state of a clip task.
func (s *Store) SetEventClipStatus(ctx context.Context, id int64, status, errText string) error {
	if _, err := s.exec(ctx, `UPDATE events SET clip_status = ?, clip_error = ?, clip_updated_ms = ? WHERE id = ?`,
		status, errText, time.Now().UnixMilli(), id); err != nil {
		return fmt.Errorf("store: set event clip status: %w", err)
	}
	return nil
}

// BumpEventClipGen starts a new clip task generation for an event and returns
// the new generation. Every task entry (live capture, retry, historical
// backfill) calls it once; a worker may only publish results while its own
// generation is still the current one (KJ-R42-005).
func (s *Store) BumpEventClipGen(ctx context.Context, id int64) (int64, error) {
	var gen int64
	err := s.writeTx(ctx, "bump clip gen", func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE events SET clip_task_gen = clip_task_gen + 1 WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return tx.QueryRowContext(ctx, `SELECT clip_task_gen FROM events WHERE id = ?`, id).Scan(&gen)
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return 0, err
		}
		return 0, fmt.Errorf("store: bump clip task generation: %w", err)
	}
	return gen, nil
}

// UpdateEventClipMetaGen writes the clip path and lifecycle metadata only while
// generation gen is still current. It reports false when the event is gone or
// a newer task owns it, so a stale worker cannot overwrite a newer result or a
// good clip.
func (s *Store) UpdateEventClipMetaGen(ctx context.Context, id, gen int64, path string, m EventClipMeta) (bool, error) {
	if m.UpdatedMS == 0 {
		m.UpdatedMS = time.Now().UnixMilli()
	}
	res, err := s.exec(ctx, `UPDATE events SET clip_path = ?, clip_status = ?, clip_error = ?,
		clip_requested_from_ms = ?, clip_requested_to_ms = ?, clip_actual_from_ms = ?, clip_actual_to_ms = ?,
		clip_anchor_ms = ?, clip_duration_ms = ?, clip_codec = ?, clip_width = ?, clip_height = ?,
		clip_bytes = ?, clip_source = ?, clip_updated_ms = ? WHERE id = ? AND clip_task_gen = ?`,
		path, m.Status, m.Error, m.RequestedFromMS, m.RequestedToMS, m.ActualFromMS, m.ActualToMS,
		m.AnchorMS, m.DurationMS, m.Codec, m.Width, m.Height, m.Bytes, m.Source, m.UpdatedMS, id, gen)
	if err != nil {
		return false, fmt.Errorf("store: update event clip meta: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetEventClipStatusGen updates the lifecycle state only while generation gen
// is current (KJ-R42-005).
func (s *Store) SetEventClipStatusGen(ctx context.Context, id, gen int64, status, errText string) (bool, error) {
	res, err := s.exec(ctx, `UPDATE events SET clip_status = ?, clip_error = ?, clip_updated_ms = ?
		WHERE id = ? AND clip_task_gen = ?`,
		status, errText, time.Now().UnixMilli(), id, gen)
	if err != nil {
		return false, fmt.Errorf("store: set event clip status: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ClipRow is the light projection the inventory and backfill planning need:
// no detection JSON, no zones, no thumbnails.
type ClipRow struct {
	ID            int64
	LensID        string
	Type          string
	ClipPath      string
	ClipStatus    string
	ClipBytes     int64
	ClipUpdatedMS int64
	EndMS         int64
	StartMS       int64
}

// ClipRows pages through all event rows by id for the read-only inventory.
func (s *Store) ClipRows(ctx context.Context, afterID int64, limit int) ([]ClipRow, error) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 2000 {
		limit = 2000
	}
	rows, err := s.query(ctx, `SELECT id, lens_id, type, clip_path, clip_status, clip_bytes, clip_updated_ms, start_ms, end_ms
		FROM events WHERE id > ? ORDER BY id ASC LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: clip rows: %w", err)
	}
	defer rows.Close()
	var out []ClipRow
	for rows.Next() {
		var r ClipRow
		if err := rows.Scan(&r.ID, &r.LensID, &r.Type, &r.ClipPath, &r.ClipStatus, &r.ClipBytes,
			&r.ClipUpdatedMS, &r.StartMS, &r.EndMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClipQuery narrows clip candidates for the preview/confirm workflow
// (KJ-R42-004). The same query object is used for preview and execution, so a
// confirmed plan covers exactly the range the user saw.
type ClipQuery struct {
	BeforeMS   int64 // only events already ended before this time (settled)
	SinceMS    int64 // 0 = no lower bound on start_ms
	AfterID    int64 // cursor: only events with id > AfterID
	Limit      int
	LensID     string
	Types      []string
	ClipErrors []string // only candidates whose clip_error is in this list (KJ-R73-003)
}

// ClipInterruptedErrors are the clip_error values that mean the task was
// interrupted (restart, shutdown, stale pending), not that cutting failed.
// They are the rows the UI shows as 「短片生成中断」 and the backfill drains
// first (KJ-R73-001/003). Keep in sync with CLIP_INTERRUPTED_ERRORS in
// internal/web/dist/assets/js/eventclip.js.
var ClipInterruptedErrors = []string{"restart", "shutdown", "stale_pending"}

// EventsClipCandidates lists events that still need an independent clip:
// rows without a path, and rows whose previous clip failed, is recoverable or
// was marked missing while the pointer is still there. Confirmed no-source
// (unavailable) and policy-blocked rows are not automatic candidates.
func (s *Store) EventsClipCandidates(ctx context.Context, q ClipQuery) ([]Event, error) {
	where := []string{
		"end_ms < ?", "id > ?",
		`(clip_path IS NULL OR clip_path = '' OR clip_status IN ('failed','recoverable','missing'))`,
		// Round 73 (KJ-R73-003): an unavailable row has no clip path, so the
		// first clause alone kept it in the candidate set forever and every
		// sweep re-scanned the same confirmed no-source rows. Unavailable is
		// terminal for the automatic walk (manual retry has its own path).
		`clip_status NOT IN ('pending','collecting','processing','queued','blocked','unavailable')`,
	}
	args := []any{q.BeforeMS, q.AfterID}
	if q.SinceMS > 0 {
		where = append(where, "start_ms >= ?")
		args = append(args, q.SinceMS)
	}
	if q.LensID != "" {
		where = append(where, "lens_id = ?")
		args = append(args, q.LensID)
	}
	if len(q.Types) > 0 {
		where = append(where, "type IN ("+placeholders(len(q.Types))+")")
		for _, t := range q.Types {
			args = append(args, t)
		}
	}
	if len(q.ClipErrors) > 0 {
		where = append(where, "clip_error IN ("+placeholders(len(q.ClipErrors))+")")
		for _, ce := range q.ClipErrors {
			args = append(args, ce)
		}
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	args = append(args, limit)
	rows, err := s.query(ctx, eventColumns+" WHERE "+strings.Join(where, " AND ")+" ORDER BY id ASC LIMIT ?", args...)
	if err != nil {
		return nil, fmt.Errorf("store: clip candidates: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RecoverPendingClips turns clip tasks that were in flight when the process
// stopped into recoverable ones, so the backfill can retry them from real
// source material instead of leaving them pending forever.
func (s *Store) RecoverPendingClips(ctx context.Context) error {
	if _, err := s.exec(ctx, `UPDATE events SET clip_status = 'recoverable', clip_error = 'restart',
		clip_updated_ms = ? WHERE clip_status IN ('pending','collecting','processing','queued')`,
		time.Now().UnixMilli()); err != nil {
		return fmt.Errorf("store: recover pending clips: %w", err)
	}
	return nil
}

// RecoverStalePendingClips turns clip tasks that have been stuck in a
// non-terminal state since before olderThanMS into recoverable ones
// (KJ-R73-002). A row can be left pending when the worker exits without a
// terminal write or a status update is dropped; without this it would stay
// pending until the next restart. Only a state update, no schema change.
func (s *Store) RecoverStalePendingClips(ctx context.Context, olderThanMS int64) (int64, error) {
	res, err := s.exec(ctx, `UPDATE events SET clip_status = 'recoverable', clip_error = 'stale_pending',
		clip_updated_ms = ? WHERE clip_status IN ('pending','collecting','processing','queued') AND clip_updated_ms < ?`,
		time.Now().UnixMilli(), olderThanMS)
	if err != nil {
		return 0, fmt.Errorf("store: recover stale pending clips: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ClipUsage aggregates the event clip footprint. Only clips with a path and a
// usable state are counted; pending/failed rows are reported separately.
type ClipUsage struct {
	Total       int   `json:"total"`
	Bytes       int64 `json:"bytes"`
	Count24h    int   `json:"count_24h"`
	Bytes24h    int64 `json:"bytes_24h"`
	Pending     int   `json:"pending"`
	Failed      int   `json:"failed"`      // historical total: failed + recoverable
	Recoverable int   `json:"recoverable"` // retryable subset of Failed
	Unavailable int   `json:"unavailable"`
	Legacy      int   `json:"legacy"`
}

func (s *Store) ClipUsage(ctx context.Context, sinceMS int64) (ClipUsage, error) {
	var u ClipUsage
	err := s.db.QueryRowContext(ctx, `
		SELECT
		  COALESCE(SUM(CASE WHEN clip_path <> '' AND clip_status IN ('ready','partial','') THEN 1 ELSE 0 END), 0),
		  COALESCE(SUM(CASE WHEN clip_path <> '' AND clip_status IN ('ready','partial','') THEN clip_bytes ELSE 0 END), 0),
		  COALESCE(SUM(CASE WHEN clip_path <> '' AND clip_status IN ('ready','partial','') AND clip_updated_ms >= ? THEN 1 ELSE 0 END), 0),
		  COALESCE(SUM(CASE WHEN clip_path <> '' AND clip_status IN ('ready','partial','') AND clip_updated_ms >= ? THEN clip_bytes ELSE 0 END), 0),
		  COALESCE(SUM(CASE WHEN clip_status IN ('pending','collecting','processing','queued') THEN 1 ELSE 0 END), 0),
		  COALESCE(SUM(CASE WHEN clip_status IN ('failed','recoverable') THEN 1 ELSE 0 END), 0),
		  COALESCE(SUM(CASE WHEN clip_status = 'recoverable' THEN 1 ELSE 0 END), 0),
		  COALESCE(SUM(CASE WHEN clip_status = 'unavailable' THEN 1 ELSE 0 END), 0),
		  COALESCE(SUM(CASE WHEN clip_path <> '' AND clip_status IN ('ready','partial','') AND clip_bytes = 0 THEN 1 ELSE 0 END), 0)
		FROM events`, sinceMS, sinceMS).Scan(&u.Total, &u.Bytes, &u.Count24h, &u.Bytes24h, &u.Pending, &u.Failed, &u.Recoverable, &u.Unavailable, &u.Legacy)
	if err != nil {
		return ClipUsage{}, fmt.Errorf("store: clip usage: %w", err)
	}
	return u, nil
}

// SegmentAt returns the segment of a lens that contains ms.
func (s *Store) SegmentAt(ctx context.Context, lensID string, ms int64) (Segment, error) {
	seg, err := scanSegment(s.db.QueryRowContext(ctx, `SELECT `+segmentCols+`
		FROM segments WHERE lens_id = ? AND start_ms <= ? AND end_ms >= ?
		ORDER BY start_ms DESC LIMIT 1`, lensID, ms, ms))
	if errors.Is(err, sql.ErrNoRows) {
		return seg, ErrNotFound
	}
	if err != nil {
		return seg, fmt.Errorf("store: segment at: %w", err)
	}
	return seg, nil
}

// DeleteEvent removes one event and returns the removed row.
func (s *Store) DeleteEvent(ctx context.Context, id int64) (Event, error) {
	e, err := s.GetEvent(ctx, id)
	if err != nil {
		return Event{}, err
	}
	if _, err := s.exec(ctx, `DELETE FROM events WHERE id = ?`, id); err != nil {
		return Event{}, fmt.Errorf("store: delete event: %w", err)
	}
	// Face links are cheap to recreate and would otherwise pile up as orphans.
	if _, err := s.exec(ctx, `DELETE FROM event_faces WHERE event_id = ?`, id); err != nil {
		return Event{}, fmt.Errorf("store: delete event faces: %w", err)
	}
	// A queue row whose event is gone can never be claimed: claiming it would
	// fail on GetEvent and spend a retry on nothing. Dropping it here keeps the
	// "waiting" counter honest instead of leaving work nobody can do.
	if _, err := s.exec(ctx, `DELETE FROM face_scan_tasks WHERE event_id = ?`, id); err != nil {
		return Event{}, fmt.Errorf("store: delete event face scan task: %w", err)
	}
	return e, nil
}

// EventsMissingClips lists events that still need a clip, oldest id first
// after afterID so a fair cursor walks the whole backlog instead of re-picking
// the newest rows forever (KJ-R41). Events confirmed unavailable or blocked are
// skipped; events with a failed/recoverable state remain eligible.
func (s *Store) EventsMissingClips(ctx context.Context, beforeMS, afterID int64, limit int) ([]Event, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.query(ctx, eventColumns+
		` WHERE end_ms < ? AND (clip_path IS NULL OR clip_path = '') AND id > ?
		  AND clip_status NOT IN ('pending','collecting','processing','queued','unavailable','blocked')
		  ORDER BY id ASC LIMIT ?`,
		beforeMS, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: events missing clips: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EventsBefore lists events older than cut, oldest first (for retention).
func (s *Store) EventsBefore(ctx context.Context, cutMS int64, limit int) ([]Event, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.query(ctx, eventColumns+` WHERE end_ms < ? ORDER BY end_ms ASC LIMIT ?`, cutMS, limit)
	if err != nil {
		return nil, fmt.Errorf("store: events before: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EventsBeforeTypes lists events of the given types older than cut, oldest
// first (for per-type retention). An empty type list matches every event.
func (s *Store) EventsBeforeTypes(ctx context.Context, types []string, cutMS int64, limit int) ([]Event, error) {
	if limit <= 0 {
		limit = 200
	}
	q := eventColumns + ` WHERE end_ms < ?`
	args := []any{cutMS}
	if len(types) > 0 {
		q += ` AND type IN (` + placeholders(len(types)) + `)`
		for _, t := range types {
			args = append(args, t)
		}
	}
	q += ` ORDER BY end_ms ASC LIMIT ?`
	args = append(args, limit)
	rows, err := s.query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: events before types: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, 0, 2*n)
	for i := 0; i < n; i++ {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '?')
	}
	return string(b)
}

// EventStats summarises stored events.
type EventStats struct {
	Count   int64 `json:"count"`
	Unread  int64 `json:"unread"`
	Persons int64 `json:"persons"`
	Oldest  int64 `json:"oldest_ms"`
	Newest  int64 `json:"newest_ms"`
}

// EventUsage aggregates the events table.
func (s *Store) EventUsage(ctx context.Context) (EventStats, error) {
	var st EventStats
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN handled = 0 THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(has_person), 0),
		       COALESCE(MIN(start_ms), 0),
		       COALESCE(MAX(end_ms), 0)
		FROM events`).Scan(&st.Count, &st.Unread, &st.Persons, &st.Oldest, &st.Newest)
	if err != nil {
		return EventStats{}, fmt.Errorf("store: event usage: %w", err)
	}
	return st, nil
}

const eventColumns = `SELECT id, lens_id, type, level, start_ms, end_ms, score, has_person,
	zones, clip_path, thumb_path, detections, handled, handled_at, created_at, face_status, face_scan_ms,
	first_seen_ms, confirm_ms, last_confirm_ms, policy_pre_ms, policy_post_ms, policy_mode, policy_rev,
	anchor_quality, anchor_source, anchor_reason,
	clip_status, clip_error, clip_requested_from_ms, clip_requested_to_ms, clip_actual_from_ms, clip_actual_to_ms,
	clip_anchor_ms, clip_duration_ms, clip_codec, clip_width, clip_height, clip_bytes, clip_source, clip_updated_ms,
	clip_task_gen, motion_quality, motion_reason, record_intent, evidence_from_ms, evidence_to_ms,
	thumb_state, thumb_error, thumb_updated_ms, thumb_frame_ms, thumb_source, thumb_attempt,
	thumb_requested_ms, thumb_requested_mode, thumb_source_offset_ms, thumb_verify_engine, thumb_verify_ms,
	thumb_quality, thumb_manual, thumb_evidence, thumb_hash, thumb_rev, thumb_cur_evidence FROM events`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanEvent(row rowScanner) (Event, error) {
	var e Event
	var hasPerson, handled, thumbManual int
	err := row.Scan(&e.ID, &e.LensID, &e.Type, &e.Level, &e.StartMS, &e.EndMS, &e.Score, &hasPerson,
		&e.Zones, &e.ClipPath, &e.ThumbPath, &e.Detections, &handled, &e.HandledAt, &e.CreatedAt, &e.FaceStatus,
		&e.FaceScanMS, &e.FirstSeenMS, &e.ConfirmMS, &e.LastConfirmMS, &e.PolicyPreMS, &e.PolicyPostMS,
		&e.PolicyMode, &e.PolicyRev, &e.AnchorQuality, &e.AnchorSource, &e.AnchorReason,
		&e.ClipStatus, &e.ClipError, &e.ClipRequestedFromMS, &e.ClipRequestedToMS,
		&e.ClipActualFromMS, &e.ClipActualToMS, &e.ClipAnchorMS, &e.ClipDurationMS, &e.ClipCodec,
		&e.ClipWidth, &e.ClipHeight, &e.ClipBytes, &e.ClipSource, &e.ClipUpdatedMS, &e.ClipTaskGen,
		&e.MotionQuality, &e.MotionReason, &e.RecordIntent, &e.EvidenceFromMS, &e.EvidenceToMS,
		&e.ThumbState, &e.ThumbError, &e.ThumbUpdatedMS, &e.ThumbFrameMS, &e.ThumbSource, &e.ThumbAttempt,
		&e.ThumbRequestedMS, &e.ThumbRequestedMode, &e.ThumbSourceOffsetMS, &e.ThumbVerifyEngine, &e.ThumbVerifyMS,
		&e.ThumbQuality, &thumbManual, &e.ThumbEvidence, &e.ThumbHash, &e.ThumbRev, &e.ThumbCurEvidence)
	if errors.Is(err, sql.ErrNoRows) {
		return Event{}, ErrNotFound
	}
	if err != nil {
		return Event{}, fmt.Errorf("store: scan event: %w", err)
	}
	e.HasPerson = hasPerson != 0
	e.Handled = handled != 0
	e.ThumbManual = thumbManual != 0
	return e, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
