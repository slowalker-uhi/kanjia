package runtime

import (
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
