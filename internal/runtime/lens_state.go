package runtime

import (
	"context"
	"sync"
	"time"

	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

// Per-lens state evidence (KJ-R65-003). The tracker only ever records what the
// runtime itself observed: a lens that never received a video frame is
// no_source_frames with evidence lens_no_frames, a lens switched off by policy
// is policy_idle with evidence policy, and everything the runtime cannot see
// stays unknown. It never guesses decode readiness or writes per frame.
const (
	lensStateTick         = 5 * time.Second
	lensStateNoFramesMS   = int64(3000)
	lensStateReconnectMS  = int64(30000)
	lensStateWriteWindow  = 10000
	lensStatePersistTO    = 5 * time.Second
	lensStateErrLogEvery  = 60 * time.Second
	lensStateNoFramesNote = "no_video_frame_3s"
)

// lensStateObs is what consume() has told the tracker about one lens: the wall
// clock of the last video frame, its upstream generation, and the last hub
// reset (which carries no lens, so it is applied to every lens of the camera).
type lensStateObs struct {
	hasFrame     bool
	lastFrameMS  int64
	lastFrameGen uint64
	hasReset     bool
	resetAtMS    int64
	resetGen     uint64
}

// lensStateTrack pairs the observation with the last state written to the
// database so an unchanged lens produces no row at all.
type lensStateTrack struct {
	obs        lensStateObs
	lastState  string
	lastReason string
}

// lensStateEnv is the non-per-lens input of one evaluation pass.
type lensStateEnv struct {
	nowMS          int64
	paused         bool // recorder paused (capacity safety gate)
	capacityPaused bool // capacity loop's own flag
	storageMoved   bool // recordings volume identity no longer matches
}

// lensStateSnapshot is one evaluated state, also returned to the diagnostics
// layer so a caller can read the live picture without waiting for a DB round
// trip.
type lensStateSnapshot struct {
	Lens        string `json:"lens"`
	State       string `json:"state"`
	Reason      string `json:"reason"`
	AtMS        int64  `json:"at_ms"`
	LastFrameMS int64  `json:"last_frame_ms"`
	Gen         int64  `json:"gen"`
	Evidence    string `json:"evidence"`
	Mode        string `json:"mode"`
	Detail      string `json:"detail"`
}

// lensStateTracker is shared by the consume() pumps (noteReset/noteFrame) and
// the 5s loop that evaluates and persists transitions.
type lensStateTracker struct {
	mu      sync.Mutex
	lenses  map[string]*lensStateTrack
	current map[string]lensStateSnapshot
	// lastErrMS throttles the persistence-failure log so a broken database
	// cannot turn the 5s loop into a log flood.
	lastErrMS int64
	// onErr is the runtime logger, called under mu at most once per minute.
	onErr func(error)
}

func newLensStateTracker() *lensStateTracker {
	return &lensStateTracker{
		lenses:  make(map[string]*lensStateTrack),
		current: make(map[string]lensStateSnapshot),
	}
}

func (t *lensStateTracker) track(lens string) *lensStateTrack {
	tr := t.lenses[lens]
	if tr == nil {
		tr = &lensStateTrack{}
		t.lenses[lens] = tr
	}
	return tr
}

// noteReset records that the hub dropped/reopened the upstream of the camera
// these lenses belong to. It is camera-wide evidence, applied to each lens of
// that camera only: a reconnect on one camera never marks another camera's
// lenses.
func (t *lensStateTracker) noteReset(lenses []string, gen uint64) {
	if t == nil {
		return
	}
	now := time.Now().UnixMilli()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, lens := range lenses {
		tr := t.track(lens)
		tr.obs.hasReset = true
		tr.obs.resetAtMS = now
		tr.obs.resetGen = gen
	}
}

// noteFrame records one video frame. Audio packets are ignored on purpose:
// sound keeps arriving from a camera that lost its picture, and a lens with
// audio only is exactly the no_source_frames case this trail exists for.
func (t *lensStateTracker) noteFrame(lens string, gen uint64, audio bool) {
	if t == nil || lens == "" || audio {
		return
	}
	now := time.Now().UnixMilli()
	t.mu.Lock()
	defer t.mu.Unlock()
	tr := t.track(lens)
	// A new generation without an explicit Reset still means the upstream was
	// re-opened; keep that as the reconnect timestamp until frames continue.
	if tr.obs.hasFrame && gen != tr.obs.lastFrameGen {
		tr.obs.hasReset = true
		tr.obs.resetAtMS = now
		tr.obs.resetGen = gen
	}
	tr.obs.hasFrame = true
	tr.obs.lastFrameMS = now
	tr.obs.lastFrameGen = gen
}

// computeLensState turns the observations into the state word of the contract.
// It is pure so the rules can be tested without a database or a camera.
func computeLensState(lens store.Lens, obs lensStateObs, stat recorder.RecorderStats, hasStat bool, env lensStateEnv) lensStateSnapshot {
	snap := lensStateSnapshot{
		Lens:        lens.ID,
		AtMS:        env.nowMS,
		LastFrameMS: obs.lastFrameMS,
		Gen:         int64(obs.lastFrameGen),
		Evidence:    store.LensEvidenceUnknown,
		Mode:        stat.Mode,
	}
	if !lens.Enabled {
		snap.State = store.LensStateDisabled
		snap.Reason = "lens_disabled"
		return snap
	}
	// Storage safety comes before the frame path: with the volume moved or the
	// capacity reserve reached, frames can flow while nothing is written, and
	// calling that recording would be a lie.
	if env.storageMoved {
		snap.State = store.LensStateStorageGuard
		snap.Reason = "recordings_volume_moved"
		snap.Evidence = store.LensEvidenceStorageGuard
		return snap
	}
	if env.paused || env.capacityPaused {
		snap.State = store.LensStateCapacityPaused
		snap.Reason = "capacity_reserve"
		snap.Evidence = store.LensEvidenceStorageGuard
		return snap
	}
	if !lens.Record {
		snap.State = store.LensStatePolicyIdle
		snap.Reason = "record_off"
		snap.Evidence = store.LensEvidencePolicy
		return snap
	}
	// Nothing observed yet: report unknown instead of inventing a state. A
	// restart must not manufacture an offline (or online) transition.
	if !obs.hasFrame {
		if obs.hasReset && env.nowMS-obs.resetAtMS < lensStateReconnectMS {
			snap.State = store.LensStateSourceReconnect
			snap.Reason = "reset_no_frames_yet"
			return snap
		}
		snap.State = store.LensStateUnknown
		snap.Reason = "no_frame_observed"
		return snap
	}
	if env.nowMS-obs.lastFrameMS >= lensStateNoFramesMS {
		// A reset newer than the last frame is the reconnect window: the source
		// is being re-opened, not yet declared dead. Once that window closes the
		// lens is no_source_frames on the runtime's own evidence.
		if obs.hasReset && obs.resetAtMS > obs.lastFrameMS && env.nowMS-obs.resetAtMS < lensStateReconnectMS {
			snap.State = store.LensStateSourceReconnect
			snap.Reason = "reconnect_no_frames"
			return snap
		}
		snap.State = store.LensStateNoSourceFrames
		snap.Reason = lensStateNoFramesNote
		snap.Evidence = store.LensEvidenceLensNoFrames
		return snap
	}
	// Frames are flowing. What the recorder does with them decides the rest.
	if !hasStat {
		snap.State = store.LensStateStreamAvailable
		snap.Reason = "recorder_not_ready"
		return snap
	}
	// WaitingKey means the recorder has no open segment and is waiting for a
	// keyframe to start one: frames arrive but nothing is written yet.
	if stat.WaitingKey {
		snap.State = store.LensStateKeyframeWait
		snap.Reason = "waiting_keyframe"
		return snap
	}
	if stat.Open && (stat.LastWriteMS == 0 || env.nowMS-stat.LastWriteMS <= lensStateWriteWindow) {
		snap.State = store.LensStateRecording
		snap.Reason = "frames_flowing"
		return snap
	}
	// Motion / AI-target modes record only on a trigger; frames arriving while
	// the recorder is idle by design is a stream that is available, not a gap.
	snap.State = store.LensStateStreamAvailable
	snap.Reason = "idle_by_mode"
	return snap
}

// advance evaluates every configured lens and persists only transitions. A
// lens that keeps the same state writes nothing, so a 5s tick over 10 lenses
// costs zero rows unless something actually changed.
func (t *lensStateTracker) advance(lenses []store.Lens, stats map[string]recorder.RecorderStats, env lensStateEnv, insert func(store.LensStateEvent) error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	seen := make(map[string]bool, len(lenses))
	for _, l := range lenses {
		seen[l.ID] = true
		tr := t.track(l.ID)
		stat, hasStat := stats[l.ID]
		snap := computeLensState(l, tr.obs, stat, hasStat, env)
		t.current[l.ID] = snap
		if snap.State == tr.lastState {
			continue
		}
		// The first observation of a lens is the baseline: an unknown start is
		// not an event, so it is not persisted and stays eligible for the first
		// real state.
		if tr.lastState == "" && snap.State == store.LensStateUnknown {
			continue
		}
		if insert == nil {
			continue
		}
		e := store.LensStateEvent{
			LensID:      snap.Lens,
			State:       snap.State,
			Reason:      snap.Reason,
			AtMS:        snap.AtMS,
			LastFrameMS: snap.LastFrameMS,
			Gen:         snap.Gen,
			Evidence:    snap.Evidence,
			Mode:        snap.Mode,
			Detail:      snap.Detail,
		}
		if err := insert(e); err != nil {
			// Keep lastState unchanged so the transition is retried next tick;
			// the log is throttled by the caller's clock via lastErrMS.
			if env.nowMS-t.lastErrMS >= lensStateErrLogEvery.Milliseconds() {
				t.lastErrMS = env.nowMS
				if t.onErr != nil {
					t.onErr(err)
				}
			}
			continue
		}
		tr.lastState = snap.State
		tr.lastReason = snap.Reason
	}
	// Forget lenses that left the configuration so a re-created lens starts
	// from a fresh baseline instead of inheriting a stale state.
	for id := range t.lenses {
		if !seen[id] {
			delete(t.lenses, id)
			delete(t.current, id)
		}
	}
}

// snapshot returns the last evaluated state per lens (cheap, no DB read).
func (t *lensStateTracker) snapshot() map[string]lensStateSnapshot {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]lensStateSnapshot, len(t.current))
	for k, v := range t.current {
		out[k] = v
	}
	return out
}

// lensStateLoop evaluates the per-lens states every 5s until the runtime stops.
func (r *Runtime) lensStateLoop() {
	defer r.wg.Done()
	r.lensStates.onErr = func(err error) {
		r.log.Warn("lens state: persist failed", "err", err)
	}
	tk := time.NewTicker(lensStateTick)
	defer tk.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-tk.C:
			r.lensStateTick()
		}
	}
}

// lensStateTick is one evaluation pass: read the configured lenses, the
// recorder stats and the storage gates, then persist only what changed.
func (r *Runtime) lensStateTick() {
	if r.lensStates == nil || r.st == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.ctx, 2*lensStatePersistTO)
	defer cancel()
	lenses, err := r.st.ListLenses(ctx, "")
	if err != nil {
		r.log.Warn("lens state: list lenses failed", "err", err)
		return
	}
	stats := make(map[string]recorder.RecorderStats)
	if r.rec != nil {
		for _, s := range r.rec.Stats() {
			stats[s.Lens] = s
		}
	}
	env := lensStateEnv{
		nowMS:          time.Now().UnixMilli(),
		paused:         r.rec != nil && r.rec.Paused(),
		capacityPaused: r.CapacityPaused(),
		storageMoved:   r.storageRootMoved(),
	}
	r.lensStates.advance(lenses, stats, env, func(e store.LensStateEvent) error {
		pctx, pcancel := context.WithTimeout(ctx, lensStatePersistTO)
		defer pcancel()
		return r.st.InsertLensStateEvent(pctx, e)
	})
}
