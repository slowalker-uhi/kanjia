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

type pipelineStage uint8

const (
	stageFrame pipelineStage = iota
	stageMotion
	stageAI
	stageEvent
	stageClip
)

// Keep the live pointer and the entire counter/timestamp update under the
// same lock as snapshot copies. Motion and AI can both report an event.
func (r *Runtime) notePipeline(lens string, stage pipelineStage) {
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
	now := time.Now().UnixMilli()
	switch stage {
	case stageFrame:
		st.Frames++
		st.LastFrameMS = now
	case stageMotion:
		st.MotionRuns++
		st.LastMotionMS = now
	case stageAI:
		st.AIRuns++
		st.LastAIMS = now
	case stageEvent:
		st.Events++
		st.LastEventMS = now
	case stageClip:
		st.Clips++
		st.LastClipMS = now
	}
}

func (r *Runtime) pipeFrame(lens string)  { r.notePipeline(lens, stageFrame) }
func (r *Runtime) pipeMotion(lens string) { r.notePipeline(lens, stageMotion) }
func (r *Runtime) pipeAI(lens string)     { r.notePipeline(lens, stageAI) }
func (r *Runtime) pipeEvent(lens string)  { r.notePipeline(lens, stageEvent) }
func (r *Runtime) pipeClip(lens string)   { r.notePipeline(lens, stageClip) }

// PipelineStats returns a copy of the per-lens pipeline heartbeat sorted by
// lens id, so callers never share the live map.
func (r *Runtime) PipelineStats() []LensPipelineStats {
	r.pipeMu.Lock()
	out := make([]LensPipelineStats, 0, len(r.pipe))
	for _, st := range r.pipe {
		out = append(out, *st)
	}
	r.pipeMu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].LensID < out[j].LensID })
	return out
}
