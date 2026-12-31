package runtime

import (
	"context"
	"time"

	"kanjia/internal/store"
)

// Policy-idle cameras (KJ-R69-006).
//
// A camera whose enabled lenses neither record nor run a detection pipeline is
// deliberately not connected: the hub keeps its opener registered so a viewer
// (live, HLS, RTSP, WHEP) starts the upstream on demand and the last viewer
// leaving stops it again. Without this the record-grade subscriber of every
// camera kept the dial loop alive forever, which is what made an unreachable
// policy-idle camera write "upstream ended" WARN lines every 30 s.
//
// The dialer (startCamera), the reloader (Reload), the detector toggle
// (SetLensDetection) and the offline alert (checkAlerts) all have to agree on
// what "policy idle" means, so the decision lives in one place.

// lensDetectOn reports whether a lens asks for a detection pipeline: the lens
// master switch and enabled flag come first, then the resolved motion/AI
// switches. AI only counts when a detector is actually loaded.
func lensDetectOn(l store.Lens, st DetectionState, aiReady bool) bool {
	return l.Detect && l.Enabled && (st.Motion || (st.AI && aiReady))
}

// lensActive reports whether an enabled lens needs the camera session at all:
// it records, or a detector is armed for it.
func lensActive(l store.Lens, st DetectionState, aiReady bool) bool {
	if !l.Enabled {
		return false
	}
	return l.Record || lensDetectOn(l, st, aiReady)
}

// lensActivity is the resolved per-lens answer for one camera.
type lensActivity struct {
	states map[string]DetectionState
	detect map[string]bool
	active bool
}

// resolveLensActivity resolves the detection state of every lens of one camera
// from the global switches, the camera block and the lens overrides.
func resolveLensActivity(globalMotion, globalAI bool, cam store.Camera, lenses []store.Lens, aiReady bool) lensActivity {
	camDet := ParseCameraDetection(cam.Settings)
	out := lensActivity{
		states: make(map[string]DetectionState, len(lenses)),
		detect: make(map[string]bool, len(lenses)),
	}
	for _, l := range lenses {
		st := ResolveDetection(globalMotion, globalAI, camDet, ParseLensOverrides(l.Settings))
		out.states[l.ID] = st
		if lensDetectOn(l, st, aiReady) {
			out.detect[l.ID] = true
		}
		if lensActive(l, st, aiReady) {
			out.active = true
		}
	}
	return out
}

// cameraPolicyIdle reports whether a camera is policy idle: it has lenses, and
// none of them asks for the session (no recording lens, no detection pipeline).
// A camera without any lens row is not idle — it is misconfigured, and the
// offline alert is the right place to say so.
func (r *Runtime) cameraPolicyIdle(c store.Camera, lenses []store.Lens) bool {
	if len(lenses) == 0 {
		return false
	}
	return !resolveLensActivity(r.cfg.Motion.Enabled, r.cfg.AI.Enabled, c, lenses, r.aiDet != nil).active
}

// reconcileRTSPRecordingLocked runs under run.subMu. All callers (publication,
// PATCH and retry) converge on the persisted policy, never the request order.
func (r *Runtime) reconcileRTSPRecordingLocked(run *cameraRun) {
	r.syncRTSPPolicyLocked(run, false)
}

// Only Reload replaces the session on a policy-idle transition. Even without
// a transition, an active subscription does not imply that every detector exists.
func (r *Runtime) syncRTSPPolicyLocked(run *cameraRun, reload bool) (replace bool) {
	ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
	defer cancel()
	pending := run.retryRecording.Swap(true)
	// Read after serialising: a slow earlier PATCH must not apply an obsolete
	// snapshot after a later toggle has already reconciled the same camera.
	c, err := r.st.GetCamera(ctx, run.id)
	if err != nil {
		r.log.Warn("camera: cannot reconcile RTSP camera", "camera", run.id, "err", err)
		return
	}
	lenses, err := r.st.ListLenses(ctx, c.ID)
	if err != nil {
		r.log.Warn("camera: cannot reconcile RTSP recording", "camera", c.ID, "err", err)
		return
	}
	r.mu.Lock()
	if r.cams[c.ID] != run || c.Source != store.CameraSourceRTSP || !c.Enabled || len(lenses) == 0 || r.Stopping() {
		run.retryRecording.Store(false)
		r.mu.Unlock()
		return
	}
	motion, ai, ready := r.cfg.Motion.Enabled, r.cfg.AI.Enabled, r.aiDet != nil
	sub, done := run.sub, run.done
	r.mu.Unlock()
	act := resolveLensActivity(motion, ai, c, lenses, ready)
	idle := !act.active
	if reload && !pending && idle != run.idle {
		return true
	}
	if sub == nil && done != nil {
		// A timed-out predecessor may still be inside recorder or clip I/O.
		// Keep the pending bit, including across another Reload, until it exits.
		select {
		case <-done:
			r.mu.Lock()
			run.done = nil
			r.mu.Unlock()
		default:
			return
		}
	}
	// The persisted enabled flag still gates recording if a sibling keeps
	// the upstream active. Concurrent PATCH requests can finish out of order.
	for _, lens := range lenses {
		state := act.states[lens.ID]
		detect := act.detect[lens.ID]
		r.setRunDetection(run, lens.ID, detect && state.Motion, detect && state.AI && ready, lens.Settings)
		r.qualityMu.Lock()
		info, known := r.lensQuality[lens.ID]
		if known && info.cameraID == run.id && info.rtsp {
			info.record, info.enabled = lens.Record, lens.Enabled
			r.lensQuality[lens.ID] = info
		}
		r.qualityMu.Unlock()
		on := lens.Enabled && lens.Record
		if r.rec.LensEnabled(lens.ID) != on {
			r.rec.SetLens(lens.ID, on)
			if !on && r.clips != nil {
				r.clips.dropLens(lens.ID, "record_disabled")
			}
		}
	}
	if !idle {
		r.activateIdleRunLocked(run)
		run.retryRecording.Store(run.idle)
		return
	}
	if sub == nil {
		run.retryRecording.Store(false)
		return
	}
	sub.Close()
	// consume reads run.sub and run.done until it exits. Do not reuse those
	// fields or start a replacement while the previous pump is still running.
	select {
	case <-done:
	case <-ctx.Done():
		r.log.Warn("camera: RTSP recorder pump still draining", "camera", c.ID)
	}
	r.mu.Lock()
	if r.cams[c.ID] == run && run.sub == sub {
		run.idle = true
		select {
		case <-done:
			run.sub, run.done = nil, nil
			run.retryRecording.Store(false)
		default:
			// A slow pump still owns these fields. The next activation must
			// wait for it before reusing them.
		}
	}
	r.mu.Unlock()
	return false
}

// The mode tick only dispatches. A slow store read, writer close or pump
// drain must not hold up mode reconciliation for every camera. Busy runs and
// runs beyond the concurrency limit retain their pending bit for the next tick.
func (r *Runtime) retryRTSPRecording(slots chan struct{}) {
	r.mu.Lock()
	var pending []*cameraRun
	for _, run := range r.cams {
		if run.retryRecording.Load() {
			pending = append(pending, run)
		}
	}
	r.mu.Unlock()
	for _, run := range pending {
		if !run.subMu.TryLock() {
			continue
		}
		if !run.retryRecording.Load() || r.Stopping() {
			run.subMu.Unlock()
			continue
		}
		select {
		case slots <- struct{}{}:
			r.wg.Go(func() {
				defer run.subMu.Unlock()
				defer func() { <-slots }()
				r.reconcileRTSPRecordingLocked(run)
			})
		default:
			run.subMu.Unlock()
			return
		}
	}
}
