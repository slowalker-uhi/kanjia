package runtime

import (
	"sort"
	"time"
)

// LensPipelineStats is a cheap heartbeat of the per-lens media pipeline
// (KJ-R42-009): last native frame, motion analysis, AI inference, event write
// and clip registration. It carries no device identifiers or personal data;
// the lens id is the same logical id the rest of the API already uses.
type LensPipelineStats struct {
	LensID       string `json:"lens_id"`
	Frames       int64  `json:"frames"`
	LastFrameMS  int64  `json:"last_frame_ms,omitempty"`
	MotionRuns   int64  `json:"motion_runs"`
	LastMotionMS int64  `json:"last_motion_ms,omitempty"`
	AIRuns       int64  `json:"ai_runs"`
	LastAIMS     int64  `json:"last_ai_ms,omitempty"`
	Events       int64  `json:"events"`
	LastEventMS  int64  `json:"last_event_ms,omitempty"`
	Clips        int64  `json:"clips"`
	LastClipMS   int64  `json:"last_clip_ms,omitempty"`
}

func (r *Runtime) pipeFor(lens string) *LensPipelineStats {
	r.pipeMu.Lock()
	defer r.pipeMu.Unlock()
	if r.pipe == nil {
		r.pipe = make(map[string]*LensPipelineStats)
	}
	st := r.pipe[lens]
	if st == nil {
		st = &LensPipelineStats{LensID: lens}
		r.pipe[lens] = st
	}
	return st
}

func (r *Runtime) pipeFrame(lens string) {
	st := r.pipeFor(lens)
	st.Frames++
	st.LastFrameMS = time.Now().UnixMilli()
}

func (r *Runtime) pipeMotion(lens string) {
	st := r.pipeFor(lens)
	st.MotionRuns++
	st.LastMotionMS = time.Now().UnixMilli()
}

func (r *Runtime) pipeAI(lens string) {
	st := r.pipeFor(lens)
	st.AIRuns++
	st.LastAIMS = time.Now().UnixMilli()
}

func (r *Runtime) pipeEvent(lens string) {
	st := r.pipeFor(lens)
	st.Events++
	st.LastEventMS = time.Now().UnixMilli()
}

func (r *Runtime) pipeClip(lens string) {
	st := r.pipeFor(lens)
	st.Clips++
	st.LastClipMS = time.Now().UnixMilli()
}

// PipelineStats returns a copy of the per-lens pipeline heartbeat sorted by
// lens id, so callers never share the live map.
func (r *Runtime) PipelineStats() []LensPipelineStats {
	r.pipeMu.Lock()
	defer r.pipeMu.Unlock()
	out := make([]LensPipelineStats, 0, len(r.pipe))
	for _, st := range r.pipe {
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LensID < out[j].LensID })
	return out
}
