package runtime

import (
	"context"
	"time"

	"kanjia/internal/recorder"
)

// MediaHealth is what the operator page needs to answer one question per camera:
// is this camera actually delivering video, and if not, at which stage did it
// stop? The old status was a single int that said "online" as soon as a session
// existed, which is exactly the case where the picture is black.
type MediaHealth struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Source    string `json:"source"`
	Transport string `json:"transport"`
	Enabled   bool   `json:"enabled"`
	Online    bool   `json:"online"`
	// PolicyIdle is true when the camera has lenses but none of them asks for
	// the session (no recording lens, no detection pipeline). The runtime does
	// not dial such a camera (KJ-R69-006), so Online=false is by policy and
	// the overview must show it as standby instead of an offline fault.
	PolicyIdle bool `json:"policy_idle"`
	// LastOnlineMS is the last time this camera was seen online (status 4).
	// The overview shows it on an offline row as 「最后在线时间」; 0 means the
	// process has not seen the camera online since it started.
	LastOnlineMS int64 `json:"last_online_ms,omitempty"`

	Codec        string `json:"codec,omitempty"`
	Running      bool   `json:"running"`
	Stalled      bool   `json:"stalled"`
	Subs         int    `json:"subs"`
	Frames       int64  `json:"frames"`
	Resets       int64  `json:"resets"`
	Reconnects   int64  `json:"reconnects"`
	Drops        int64  `json:"drops"`
	LastFrameMS  int64  `json:"last_frame_ms"`
	LastKeyMS    int64  `json:"last_key_ms"`
	FirstFrameMS int64  `json:"first_frame_ms"`
	// FirstKeyMS is how long the current session took to deliver its first
	// keyframe. Frames arriving without one means the link is back but the
	// picture is not: recording and viewers still wait. -1 when not yet seen.
	FirstKeyMS int64  `json:"first_key_ms"`
	LastError  string `json:"last_error,omitempty"`

	// RecordSubs is 1 while the recording/AI consumer is attached; Viewers is
	// the number of display consumers. They are reported apart because only a
	// starved record consumer can restart the camera.
	RecordSubs     int   `json:"record_subs"`
	Viewers        int   `json:"viewers"`
	ViewersStalled int   `json:"viewers_stalled"`
	ViewerWaitMS   int64 `json:"viewer_wait_ms"`
	// ViewersExpired counts viewers the hub closed because no keyframe arrived
	// inside its bound. It is the honest answer to "did anyone watch and get
	// nothing?" - a viewer that reconnects on its own leaves no other trace.
	ViewersExpired int64 `json:"viewers_expired"`
	// KeyframeAgeMS answers "frames arrive, but is an IDR among them?". A
	// camera that stops sending IDRs looks healthy on every frame counter and
	// silently starves any consumer that missed one.
	KeyframeAgeMS int64 `json:"keyframe_age_ms"`
	// DownMS is the measured outage before the current session: previous
	// session's last frame to this one's first. -1 when never measured. It
	// replaces guessing an interruption from a byte counter.
	DownMS int64 `json:"down_ms"`
	// OutageMS is the whole outage chain that ended when this session produced
	// its first frame, so it can be compared with a recording gap. DownMS only
	// covers the last hop of a chain that may have taken six attempts.
	OutageMS int64 `json:"outage_ms"`

	// Video and audio heartbeats are separate: audio arriving is not a picture
	// (KJ-R47-001). LastFrameMS/Stalled keep their names but are video-based.
	LastVideoMS  int64 `json:"last_video_ms"`
	LastAudioMS  int64 `json:"last_audio_ms"`
	VideoAgeMS   int64 `json:"video_age_ms"`
	AudioAgeMS   int64 `json:"audio_age_ms"`
	VideoStalled bool  `json:"video_stalled"`
	AudioActive  bool  `json:"audio_active"`
	// LensVideoStalled marks lenses of a shared session whose own video is
	// stale while the session still delivers video for another lens.
	LensVideoStalled map[string]bool `json:"lens_video_stalled,omitempty"`
	// Bounded recovery episode after a video stall: "" healthy, "recovering",
	// "recovery_failed" after recoveryMaxAttempts consecutive failed attempts.
	RecoveryStage          string   `json:"recovery_stage,omitempty"`
	RecoveryReason         string   `json:"recovery_reason,omitempty"`
	RecoveryAttempt        int      `json:"recovery_attempt,omitempty"`
	RecoveryStartMS        int64    `json:"recovery_start_ms,omitempty"`
	RecoveredAtMS          int64    `json:"recovered_at_ms,omitempty"`
	RecoveryShared         bool     `json:"recovery_shared,omitempty"`
	RecoveryAffectedLenses []string `json:"recovery_affected_lenses,omitempty"`

	Lenses []LensHealth `json:"lenses"`
}

// LensHealth is the recording side of one lens. A camera can be perfectly online
// and still record nothing, which is what KJ-R04-001 looked like from outside.
type LensHealth struct {
	Lens string `json:"lens"`
	// Record is the configured switch, not the activity. Without it a consumer
	// that only has this report (the ops tab) cannot tell "not asked to record"
	// from "asked but writing nothing", and reports a false fault for every
	// lens the owner deliberately keeps out of the recorder (KJ-UI-R26-001).
	Record    bool  `json:"record"`
	Recording bool  `json:"recording"`
	Open      bool  `json:"open"`
	Bytes     int64 `json:"bytes"`
	Segments  int64 `json:"segments"`
	// SegErrors counts segments the muxer gave up on, Dropped counts frames the
	// recorder refused (a full queue, a broken encoder). Both are cumulative.
	SegErrors int64 `json:"segment_errors"`
	Dropped   int64 `json:"dropped"`
	LastEndMS int64 `json:"last_end_ms"`
	// LastWriteMS is when a frame last reached the open segment. It is the only
	// field that says "recording right now" while the index still points at the
	// previous, closed segment.
	LastWriteMS int64 `json:"last_write_ms"`
	// LastVideoMS is when a *picture* last reached the open segment. Audio keeps
	// arriving after a camera loses its video, so LastWriteMS alone can call a
	// blind camera "recording" - the UI must read this one (KJ-R12-003).
	LastVideoMS int64 `json:"last_video_ms"`
	// LastFrameMS is the last video frame the hub delivered for this lens in
	// its current generation (the same field the live wall reads from
	// /api/system/info .live[].lens_last_frame_ms). The overview needs a
	// per-lens "how long since the last picture" answer from the same health
	// snapshot the rest of the row uses (KJ-UI-R33-006).
	LastFrameMS int64 `json:"last_frame_ms,omitempty"`
	// VideoStalled marks a lens whose own video is stale while the camera
	// session still delivers video for another lens (shared multi-lens camera,
	// KJ-R47-001). VideoAgeMS is how long since this lens's last video frame.
	VideoStalled bool   `json:"video_stalled,omitempty"`
	VideoAgeMS   int64  `json:"video_age_ms,omitempty"`
	WaitingKey   bool   `json:"waiting_keyframe"`
	Mode         string `json:"mode"`
	LastError    string `json:"last_error,omitempty"`
	// AI target recording state (KJ-R35-005): the same vocabulary the camera
	// page uses, so overview/ops/alerts never call a healthy idle pre-buffer
	// "waiting for keyframe".
	WaitingStart bool   `json:"waiting_start,omitempty"`
	TargetActive bool   `json:"target_active,omitempty"`
	TargetKind   string `json:"target_kind,omitempty"`
	BufMS        int64  `json:"buf_ms,omitempty"`
	PreMS        int64  `json:"pre_ms,omitempty"`
	PostRemainMS int64  `json:"post_remain_ms,omitempty"`
	TargetMS     int64  `json:"target_ms,omitempty"`
	// The effective recording policy and mode state (KJ-R36-004). Pages read
	// these instead of computing their own idea of "what should be recording".
	Configured     string `json:"configured,omitempty"`
	Effective      string `json:"effective,omitempty"`
	Applied        string `json:"applied,omitempty"`
	Fallback       bool   `json:"fallback,omitempty"`
	AIHealthy      bool   `json:"ai_healthy"`
	AIReason       string `json:"ai_reason,omitempty"`
	SchedulePaused bool   `json:"schedule_paused,omitempty"`
	MotionReady    bool   `json:"motion_ready"`
	PolicySource   string `json:"policy_source,omitempty"`
	PolicyRevision int64  `json:"policy_revision,omitempty"`
	TargetFail     string `json:"target_fail,omitempty"`
}

// StorageHealth says whether the recordings volume is still the one the previous
// segments went to.
type StorageHealth struct {
	Root   string `json:"root"`
	Volume string `json:"volume,omitempty"`
	OK     bool   `json:"ok"`
	Why    string `json:"why,omitempty"`
}

// MediaHealthReport is the whole picture, one snapshot.
type MediaHealthReport struct {
	AtMS    int64         `json:"at_ms"`
	Storage StorageHealth `json:"storage"`
	Cameras []MediaHealth `json:"cameras"`
}

// MediaHealth gathers the live view of every camera. It is read-only and cheap:
// one hub snapshot, one recorder snapshot, the camera table.
func (r *Runtime) MediaHealth(ctx context.Context) MediaHealthReport {
	rep := MediaHealthReport{AtMS: time.Now().UnixMilli()}
	root, vol, why, ok := r.storageStatus()
	rep.Storage = StorageHealth{Root: root, Volume: vol, OK: ok, Why: why}

	cams, err := r.st.ListCameras(ctx)
	if err != nil {
		r.log.Warn("media health: cannot list cameras", "err", err)
		return rep
	}

	byID := make(map[string]mediaHubStats, 8)
	if r.hub != nil {
		for _, st := range r.hub.Stats() {
			byID[st.ID] = mediaHubStats{
				codec: st.Codec, running: st.Running, stalled: st.Stalled, subs: st.Subs,
				frames: st.Frames, resets: st.Resets, reconnects: st.Reconnects, drops: st.Drops,
				lastFrameMS: st.LastFrameMS, lastKeyMS: st.LastKeyMS,
				firstFrameMS: st.FirstFrameMS, lastError: st.LastError,
				firstKeyMS:      st.FirstKeyMS,
				lensLastFrameMS: st.LensLastFrameMS,
				recordSubs:      st.RecordSubs, viewers: st.Viewers,
				viewersStalled: st.ViewersStalled, viewerWaitMS: st.ViewerWaitMS,
				viewersExpired: st.ViewersExpired,
				downMS:         st.DownMS, outageMS: st.OutageMS,
				lastVideoMS: st.LastVideoMS, lastAudioMS: st.LastAudioMS,
				videoAgeMS: st.VideoAgeMS, audioAgeMS: st.AudioAgeMS,
				videoStalled: st.VideoStalled, audioActive: st.AudioActive,
				lensVideoStalled: st.LensVideoStalled,
				recoveryStage:    st.RecoveryStage, recoveryReason: st.RecoveryReason,
				recoveryAttempt: st.RecoveryAttempt, recoveryStartMS: st.RecoveryStartMS,
				recoveredAtMS: st.RecoveredAtMS, recoveryShared: st.RecoveryShared,
				recoveryAffected: st.RecoveryAffectedLenses,
			}
		}
	}

	recs := make(map[string]recorder.RecorderStats, 8)
	if r.rec != nil {
		for _, st := range r.rec.Stats() {
			recs[st.Lens] = st
		}
	}

	for _, c := range cams {
		h := MediaHealth{
			ID: c.ID, Name: c.Name, Source: c.Source, Transport: c.Transport, Enabled: c.Enabled,
		}
		r.mu.Lock()
		h.Online = r.camStatus[c.ID] == 4
		h.LastOnlineMS = r.camLastOnline[c.ID]
		r.mu.Unlock()

		if hs, ok := byID[c.ID]; ok {
			h.Codec = hs.codec
			h.Running = hs.running
			h.Stalled = hs.stalled
			h.Subs = hs.subs
			h.Frames = hs.frames
			h.Resets = hs.resets
			h.Reconnects = hs.reconnects
			h.Drops = hs.drops
			h.LastFrameMS = hs.lastFrameMS
			h.LastKeyMS = hs.lastKeyMS
			h.FirstFrameMS = hs.firstFrameMS
			h.FirstKeyMS = hs.firstKeyMS
			h.LastError = hs.lastError
			h.RecordSubs = hs.recordSubs
			h.Viewers = hs.viewers
			h.ViewersStalled = hs.viewersStalled
			h.ViewerWaitMS = hs.viewerWaitMS
			h.ViewersExpired = hs.viewersExpired
			if hs.lastKeyMS > 0 {
				h.KeyframeAgeMS = rep.AtMS - hs.lastKeyMS
			}
			h.DownMS = hs.downMS
			h.OutageMS = hs.outageMS
			h.LastVideoMS = hs.lastVideoMS
			h.LastAudioMS = hs.lastAudioMS
			h.VideoAgeMS = hs.videoAgeMS
			h.AudioAgeMS = hs.audioAgeMS
			h.VideoStalled = hs.videoStalled
			h.AudioActive = hs.audioActive
			h.LensVideoStalled = hs.lensVideoStalled
			h.RecoveryStage = hs.recoveryStage
			h.RecoveryReason = hs.recoveryReason
			h.RecoveryAttempt = hs.recoveryAttempt
			h.RecoveryStartMS = hs.recoveryStartMS
			h.RecoveredAtMS = hs.recoveredAtMS
			h.RecoveryShared = hs.recoveryShared
			h.RecoveryAffectedLenses = hs.recoveryAffected
		}

		lenses, err := r.st.ListLenses(ctx, c.ID)
		if err == nil {
			// Policy idle is by configuration, not a fault: the runtime keeps
			// the opener but does not dial until a viewer asks for a stream
			// (KJ-R69-006). A failed lens read leaves the flag false.
			h.PolicyIdle = r.cameraPolicyIdle(c, lenses)
			for _, l := range lenses {
				lh := LensHealth{Lens: l.ID, Record: l.Record}
				mode := r.RecordModeState(l.ID)
				lh.Configured = mode.Configured
				lh.Effective = mode.Effective
				lh.Applied = mode.Applied
				lh.Fallback = mode.Fallback
				lh.AIHealthy = mode.AIHealthy
				lh.AIReason = mode.AIReason
				lh.SchedulePaused = mode.SchedulePaused
				lh.MotionReady = mode.MotionReady
				lh.PolicySource = mode.PolicySource
				lh.PolicyRevision = mode.PolicyRevision
				if hs, ok := byID[c.ID]; ok {
					lh.LastFrameMS = hs.lensLastFrameMS[l.ID]
					lh.VideoStalled = hs.lensVideoStalled[l.ID]
					if lh.LastFrameMS > 0 {
						lh.VideoAgeMS = rep.AtMS - lh.LastFrameMS
						if lh.VideoAgeMS < 0 {
							lh.VideoAgeMS = 0
						}
					}
				}
				if st, ok := recs[l.ID]; ok {
					lh.Recording = true
					lh.Open = st.Open
					lh.Bytes = st.Bytes
					lh.Segments = st.Segments
					lh.SegErrors = st.SegErrors
					lh.Dropped = st.Dropped
					lh.LastEndMS = st.LastEndMS
					lh.LastWriteMS = st.LastWriteMS
					lh.LastVideoMS = st.LastVideoMS
					lh.WaitingKey = st.WaitingKey
					lh.Mode = st.Mode
					lh.LastError = st.LastError
					lh.WaitingStart = st.WaitingStart
					lh.TargetActive = st.TargetActive
					lh.TargetKind = st.TargetKind
					lh.BufMS = st.BufMS
					lh.PreMS = st.PreMS
					lh.PostRemainMS = st.PostRemainMS
					lh.TargetMS = st.TargetMS
					lh.TargetFail = st.TargetFail
				}
				h.Lenses = append(h.Lenses, lh)
			}
		}
		rep.Cameras = append(rep.Cameras, h)
	}
	return rep
}

type mediaHubStats struct {
	codec           string
	running         bool
	stalled         bool
	subs            int
	frames          int64
	resets          int64
	reconnects      int64
	drops           int64
	lastFrameMS     int64
	lastKeyMS       int64
	firstFrameMS    int64
	firstKeyMS      int64
	lastError       string
	lensLastFrameMS map[string]int64

	recordSubs       int
	viewers          int
	viewersStalled   int
	viewersExpired   int64
	outageMS         int64
	viewerWaitMS     int64
	downMS           int64
	lastVideoMS      int64
	lastAudioMS      int64
	videoAgeMS       int64
	audioAgeMS       int64
	videoStalled     bool
	audioActive      bool
	lensVideoStalled map[string]bool
	recoveryStage    string
	recoveryReason   string
	recoveryAttempt  int
	recoveryStartMS  int64
	recoveredAtMS    int64
	recoveryShared   bool
	recoveryAffected []string
}
