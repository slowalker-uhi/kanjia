// Package recorder writes fragmented MP4 segments straight from the camera
// bitstream.
//
// Nothing is re-encoded: every frame goes into the file as it arrives, and a
// segment is only cut at a keyframe, so each file starts decodable. The layout
// is fragmented MP4 (ftyp+moov, then one moof+mdat per frame), which survives a
// power cut: everything written before the crash still plays up to the last
// complete fragment.
package recorder

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/h264"
	"github.com/AlexxIT/go2rtc/pkg/h265"
	"github.com/AlexxIT/go2rtc/pkg/iso"

	"kanjia/internal/media"
)

// Timescale is the media timescale used for the video track (90 kHz, the RTP
// clock for video, so durations computed from microsecond arrival times stay
// exact enough). Audio gets its own timescale: the sample rate.
const Timescale = 90000

// defaultAudioRate is the sample rate written into a new audio track. The
// Xiaomi cameras send Opus at 48 kHz; an RTSP camera with another rate would
// need the track opened with that rate, which is a change for when RTSP audio
// is wired up.
const defaultAudioRate = 48000

// Recording modes. Continuous writes every frame that arrives; motion keeps
// only the stretches around detected movement, taking its pre-roll from a
// buffer that never touches the disk. AI target mode keeps only the stretches
// around confirmed AI targets (person / vehicle / pet) and never opens a
// segment for pixel motion alone.
const (
	ModeContinuous = "continuous"
	ModeMotion     = "motion"
	ModeAITargets  = "ai_targets"
)

// aiTargetActiveWindow is how recently a confirmed target must have been seen
// for an open AI target segment to still count as "target triggered" rather
// than its post-roll tail.
const aiTargetActiveWindow = 2 * time.Second

// aiConfirmGrace is extra ring retention on top of the pre-roll window while
// an AI target mode lens waits for a confirmation (KJ-R35-001). The trigger is
// reported at the confirming frame, which trails the track's first-seen frame
// by the sampling and queue latency; without this grace the oldest part of the
// requested pre-roll would already have been evicted when the trigger arrives.
const aiConfirmGrace = 5 * time.Second

// ValidMode reports whether mode names a known recording mode. The empty
// string is valid and means "inherit".
func ValidMode(mode string) bool {
	switch mode {
	case "", ModeContinuous, ModeMotion, ModeAITargets:
		return true
	}
	return false
}

// NormalizeMode maps anything unknown onto continuous recording.
func NormalizeMode(mode string) string {
	if mode == ModeAITargets {
		return ModeAITargets
	}
	if mode == ModeMotion {
		return ModeMotion
	}
	return ModeContinuous
}

// SegmentInfo describes a finished segment.
type SegmentInfo struct {
	Lens      string  `json:"lens"`
	Path      string  `json:"path"`
	StartMS   int64   `json:"start_ms"`
	EndMS     int64   `json:"end_ms"`
	Frames    int     `json:"frames"`
	Bytes     int64   `json:"bytes"`      // file size on disk
	DataBytes int64   `json:"data_bytes"` // sum of sample sizes
	Codec     string  `json:"codec"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	Keyframes []int64 `json:"keyframes"` // byte offset of every keyframe sample
	KeyTimes  []int64 `json:"key_times"` // keyframe position in ms from segment start
	Closed    bool    `json:"closed"`
	Reason    string  `json:"reason,omitempty"`

	// Error is set when the file could not be flushed or closed. The segment is
	// still reported, because the bytes that did reach the disk are playable up
	// to that point, but a caller that only looks at Reason would record a disk
	// write failure as a normal segment.
	Error string `json:"error,omitempty"`

	// Audio track, when one was written.
	AudioCodec  string `json:"audio_codec,omitempty"`
	AudioRate   int    `json:"audio_rate,omitempty"`
	AudioFrames int    `json:"audio_frames,omitempty"`
	AudioBytes  int64  `json:"audio_bytes,omitempty"`
}

// Options configures the manager.
type Options struct {
	Root      string        // recordings root
	Target    time.Duration // target segment length, cut at the next keyframe
	GapLimit  time.Duration // close the segment when no frame arrives for this long
	Logger    *slog.Logger
	Now       func() time.Time
	OnSegment func(SegmentInfo)

	// Motion mode: how long the picture must stay quiet before the segment is
	// closed, how much video is kept for pre-roll, and how many bytes that
	// pre-roll buffer may hold. The keyframe that starts the buffer is always
	// kept, so the pre-roll can be longer than Preroll.
	MotionIdle time.Duration
	Preroll    time.Duration
	PrerollMax int64

	// AI target mode: how much video is kept before the first confirmed target
	// and how long recording continues after the last target was seen. The
	// pre-roll is bounded by PrerollMax bytes exactly like motion mode. A
	// negative AITargetPre means "use the 5 s default"; zero is a real value
	// (no pre-roll) and the runtime passes it explicitly.
	AITargetPre  time.Duration
	AITargetPost time.Duration
	// AITargetConfirm is additional ring retention beyond aiConfirmGrace so a
	// delayed confirmation (for example the static supplement's two-pass rule)
	// can still reach the first observed frame. It is bounded by PrerollMax
	// like all other pre-roll retention (KJ-R54-002).
	AITargetConfirm time.Duration

	// Event clip ring (KJ-R41): the compressed frames kept for the pre-roll
	// of an event clip. It is a separate rolling ring so taking the target
	// pre-roll never empties the clip's source. ClipPre is how many seconds
	// before a trigger the ring should cover (a negative value means the 5 s
	// default; zero is a real value), ClipMax is its hard byte ceiling.
	ClipPre time.Duration
	ClipMax int64
	// ClipRingDisabled stops the event clip ring from buffering when the event
	// clip feature is turned off (KJ-R42-006): no frames are kept for clips and
	// no snapshots are served. Zero value keeps the ring on.
	ClipRingDisabled bool

	// Audio asks for a second track in every segment. The track is written
	// even before the first audio packet arrives: an empty audio track is
	// valid, and deciding at open time keeps the header simple.
	Audio bool

	// AudioFor decides per lens whether a segment declares an audio track. It
	// exists because Audio is a global switch while the capability is per
	// camera: an RTSP camera is pulled with -an and never sends audio, so a
	// global "on" wrote an Opus track with zero packets into every one of its
	// segments (KJ-R12-003). Nil means "use Audio for every lens".
	AudioFor func(lens string) bool

	// MaxSegmentBytes is a hard ceiling on one file. Target is only checked at
	// a keyframe, so a camera that stops emitting IDRs never rotates and one
	// file grows until the disk is full; when the bytes pass this ceiling the
	// segment is closed anyway and the next keyframe starts a new one.
	MaxSegmentBytes int64

	// RootCheck runs before a new segment directory is created. The runtime
	// uses it to refuse writing when the recordings volume is no longer the
	// filesystem it was: without it, an unmounted volume turns every segment
	// into a file on the host's system disk, and the recording that was
	// supposed to be protected is what fills it.
	RootCheck func(root string) error
}

func (o *Options) apply() {
	if o.Target <= 0 {
		o.Target = 10 * time.Minute
	}
	if o.GapLimit <= 0 {
		o.GapLimit = 15 * time.Second
	}
	if o.MotionIdle <= 0 {
		o.MotionIdle = 20 * time.Second
	}
	if o.Preroll <= 0 {
		o.Preroll = 6 * time.Second
	}
	if o.PrerollMax <= 0 {
		o.PrerollMax = 16 << 20
	}
	if o.AITargetPre < 0 {
		o.AITargetPre = 5 * time.Second
	}
	if o.AITargetPost <= 0 {
		o.AITargetPost = 10 * time.Second
	}
	if o.ClipPre < 0 {
		o.ClipPre = 5 * time.Second
	}
	if o.ClipMax <= 0 {
		o.ClipMax = 12 << 20
	}
	if o.MaxSegmentBytes <= 0 {
		o.MaxSegmentBytes = 1 << 30
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
}

// Manager owns one recorder per lens and routes frames to them.
type Manager struct {
	opt Options

	mu      sync.Mutex
	recs    map[string]*Recorder
	enabled map[string]bool
	modes   map[string]string
	windows map[string]targetWindow
	// The lens clock outlives the file writer, including while recording is
	// disabled. Sampling it must never wait on segment I/O under a recorder lock.
	clocks sync.Map // lens -> *lensClock
	closed bool
	// paused stops all recording writes while the recordings volume is over
	// its safety reserve (KJ-R60-004). It is a runtime gate only: the persisted
	// recording settings are never changed, and writes resume after the volume
	// recovers.
	paused atomic.Bool
	// writeMu is the pause barrier (KJ-R64-004): Write holds it shared for the
	// whole recorder call, SetPaused takes it exclusively before resetting the
	// recorders. A writer that already passed the paused check therefore cannot
	// open a new segment after the pause ran.
	writeMu sync.RWMutex
}

// SetPaused stops or resumes recording writes. Pausing closes open segments
// cleanly and drops buffered frames so nothing half-written stays behind; it
// never deletes existing files and never changes the persisted settings.
func (m *Manager) SetPaused(paused bool, reason string) {
	if m.paused.Swap(paused) == paused {
		return
	}
	if !paused {
		return
	}
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	m.mu.Lock()
	recs := make([]*Recorder, 0, len(m.recs))
	for _, r := range m.recs {
		recs = append(recs, r)
	}
	m.mu.Unlock()
	for _, r := range recs {
		r.reset(reason, false)
	}
}

// Paused reports whether recording writes are currently paused.
func (m *Manager) Paused() bool { return m.paused.Load() }

// targetWindow is the per-lens AI target pre-roll / post-roll window set by
// the lens recording policy (KJ-R36).
type targetWindow struct {
	pre  time.Duration
	post time.Duration
}

// NewManager creates a manager. Recording is on for every lens unless a lens is
// explicitly disabled.
func NewManager(opt Options) *Manager {
	opt.apply()
	return &Manager{
		opt:     opt,
		recs:    make(map[string]*Recorder),
		enabled: make(map[string]bool),
		modes:   make(map[string]string),
		windows: make(map[string]targetWindow),
	}
}

// SetLensMode switches a lens between continuous and motion recording. The open
// segment is closed so the new mode starts on a clean boundary.
func (m *Manager) SetLensMode(lens, mode string) {
	mode = NormalizeMode(mode)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.modes[lens] == mode {
		return
	}
	m.modes[lens] = mode
	if r := m.recs[lens]; r != nil {
		r.SetMode(mode)
	} else if clock, ok := m.clocks.Load(lens); ok {
		// Even before the first recorded key, detection may already be active.
		clock.(*lensClock).bump(false)
	}
}

// SetLensTargetWindow applies the per-lens AI target pre-roll / post-roll
// window. It only affects a lens in AI target mode: a running AI target
// segment is closed so the new rule starts on a clean boundary, and a
// recorder created later inherits the window. Other lenses are untouched.
func (m *Manager) SetLensTargetWindow(lens string, pre, post time.Duration) {
	if pre < 0 {
		pre = 0
	}
	if post <= 0 {
		post = 10 * time.Second
	}
	m.mu.Lock()
	m.windows[lens] = targetWindow{pre: pre, post: post}
	r := m.recs[lens]
	if r == nil && m.modes[lens] == ModeAITargets {
		if clock, ok := m.clocks.Load(lens); ok {
			clock.(*lensClock).bump(false)
		}
	}
	m.mu.Unlock()
	if r != nil {
		r.SetTargetWindow(pre, post, "policy")
	}
}

func (m *Manager) windowForLocked(lens string) targetWindow {
	if w, ok := m.windows[lens]; ok {
		return w
	}
	return targetWindow{pre: m.opt.AITargetPre, post: m.opt.AITargetPost}
}

func (m *Manager) newRecorderLocked(lens string) *Recorder {
	cam, idx := splitLens(lens)
	r := NewRecorder(m.opt, lens, cam, idx)
	r.clock = m.lensClock(lens)
	r.motionGen = r.clock.Load().gen
	w := m.windowForLocked(lens)
	r.aiPreUS = w.pre.Microseconds()
	r.aiPostUS = w.post.Microseconds()
	return r
}

// OpenSegment reports the segment a lens is writing right now. Face work uses
// it to pull a full-resolution frame out of a file the recorder is still
// appending to: the 960 px decode has already thrown away the pixels a face
// needs, while the segment keeps the stream as the camera sent it.
func (m *Manager) OpenSegment(lens string) (path string, startMS int64, ok bool) {
	m.mu.Lock()
	r := m.recs[lens]
	m.mu.Unlock()
	if r == nil {
		return "", 0, false
	}
	// The segment pointer belongs to the recorder, so read it under its own
	// lock: the pump may be rotating it right now.
	return r.Segment()
}

// Segment reports the open segment of this lens.
func (r *Recorder) Segment() (path string, startMS int64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seg == nil || r.seg.path == "" {
		return "", 0, false
	}
	return r.seg.path, r.seg.startMS, true
}

// LensMode reports the configured mode of a lens.
func (m *Manager) LensMode(lens string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return NormalizeMode(m.modes[lens])
}

// Publish these together: a recording policy change invalidates pending
// frames but does not replace the source. streamStart survives further edits
// even when no picture was sampled between the reset and the edit.
type lensEpoch struct {
	gen, streamStart uint64
	pendingResets    uint64
}
type lensClock struct{ atomic.Pointer[lensEpoch] }

// Register the reconnect while m.mu still protects the selected writer. Keep
// its old generation visible until the writer resets or is detached.
func (c *lensClock) queueReset() {
	for {
		old := c.Load()
		next := *old
		next.pendingResets++
		if c.CompareAndSwap(old, &next) {
			return
		}
	}
}

// Manager only: no writer survives this transition. A disable racing a
// queued or closing reset must carry its boundary into the replacement.
func (c *lensClock) bump(stream bool) {
	for {
		old := c.Load()
		next := lensEpoch{gen: old.gen + 1, streamStart: old.streamStart}
		if stream || old.pendingResets != 0 {
			next.streamStart = next.gen
		}
		if c.CompareAndSwap(old, &next) {
			return
		}
	}
}

func (m *Manager) lensClock(lens string) *lensClock {
	if c, ok := m.clocks.Load(lens); ok {
		return c.(*lensClock)
	}
	fresh := new(lensClock)
	fresh.Store(&lensEpoch{})
	c, _ := m.clocks.LoadOrStore(lens, fresh)
	return c.(*lensClock)
}

// LensGeneration identifies the stream even without a writer. Capture it at
// ingress, before queuing compressed video or doing any slow work.
func (m *Manager) LensGeneration(lens string) uint64 {
	return m.lensClock(lens).Load().gen
}

// LensStreamStart returns the first recording generation of this continuous
// source. A smaller generation belongs to a previous upstream connection.
func (m *Manager) LensStreamStart(lens string) uint64 {
	return m.lensClock(lens).Load().streamStart
}

// NoteMotion tells the recorder of a lens that something moved. Motion mode
// uses it to decide when a segment starts and when it may be closed. This
// unversioned form cannot prove which generation the notification belongs to,
// so the recorder rejects a timestamp at or before the last reset/mode-switch
// high-water. Frame callbacks use NoteMotionGen with the generation captured
// when the frame was sampled, which also allows a rolled-back clock.
func (m *Manager) NoteMotion(lens string, at time.Time) {
	m.mu.Lock()
	r := m.recs[lens]
	if r == nil && !m.closed && !m.enabled[lens] && NormalizeMode(m.modes[lens]) == ModeMotion {
		r = m.newRecorderLocked(lens)
		r.mode = ModeMotion
		m.recs[lens] = r
	}
	m.mu.Unlock()
	if r != nil {
		r.NoteMotion(at)
	}
}

// NoteMotionGen is NoteMotion for a notification that belongs to generation
// gen (captured at the sampling boundary).
func (m *Manager) NoteMotionGen(lens string, at time.Time, gen uint64) {
	m.mu.Lock()
	r := m.recs[lens]
	if r == nil && !m.closed && !m.enabled[lens] && NormalizeMode(m.modes[lens]) == ModeMotion {
		r = m.newRecorderLocked(lens)
		r.mode = ModeMotion
		m.recs[lens] = r
	}
	m.mu.Unlock()
	if r != nil {
		r.NoteMotionGen(at, gen)
	}
}

// NoteTarget tells the recorder of a lens that a confirmed AI target is
// active. Only AI target mode arms on it; a lens in motion mode ignores it.
func (m *Manager) NoteTarget(lens string, at, firstSeen time.Time, kind string) {
	m.NoteTargetGen(lens, at, firstSeen, kind, m.LensGeneration(lens))
}

// NoteTargetGen is NoteTarget for a notification that belongs to generation
// gen (captured when the frame was sampled).
func (m *Manager) NoteTargetGen(lens string, at, firstSeen time.Time, kind string, gen uint64) {
	m.mu.Lock()
	r := m.recs[lens]
	// A stopped or disabled lens must not come back to life because a detection
	// worker that was still in flight delivered one more notification
	// (KJ-R35-002). The owner's switch is the only thing that recreates it.
	if r == nil && !m.closed && !m.enabled[lens] && NormalizeMode(m.modes[lens]) == ModeAITargets {
		r = m.newRecorderLocked(lens)
		r.mode = ModeAITargets
		m.recs[lens] = r
	}
	m.mu.Unlock()
	if r != nil {
		r.NoteTargetGen(at, firstSeen, kind, gen)
	}
}

// NoteEvidence tells the recorder that a valid visible event which is not an
// AI target (motion-only or rule event) needs a bounded raw evidence window.
// Only AI target mode needs it: motion mode already arms through NoteMotion
// and continuous mode always writes. The window uses the lens's applied
// target pre/post, so it stays bounded and matches the event promise
// (KJ-R58-001).
func (m *Manager) NoteEvidence(lens string, at time.Time, kind string) {
	m.NoteEvidenceGen(lens, at, kind, m.LensGeneration(lens))
}

// NoteEvidenceGen is NoteEvidence for a notification that belongs to
// generation gen (captured when the frame was sampled).
func (m *Manager) NoteEvidenceGen(lens string, at time.Time, kind string, gen uint64) {
	m.mu.Lock()
	r := m.recs[lens]
	if r == nil && !m.closed && !m.enabled[lens] && NormalizeMode(m.modes[lens]) == ModeAITargets {
		r = m.newRecorderLocked(lens)
		r.mode = ModeAITargets
		m.recs[lens] = r
	}
	m.mu.Unlock()
	if r != nil {
		r.NoteEvidenceGen(at, kind, gen)
	}
}

// SetLens enables or disables recording for a lens.
func (m *Manager) SetLens(lens string, on bool) {
	m.mu.Lock()
	if m.enabled[lens] == on {
		// Both edges matter: an AI pass sampled while recording was off must
		// not arm a replacement writer when the owner enables it again.
		m.lensClock(lens).bump(false)
	}
	if on {
		delete(m.enabled, lens)
		m.mu.Unlock()
		return
	}
	m.enabled[lens] = true
	r := m.recs[lens]
	delete(m.recs, lens)
	m.mu.Unlock()
	// Close outside the manager lock: the recorder takes its own lock and the
	// pump may be inside Write right now.
	if r != nil {
		r.Close("disabled")
	}
}

// LensEnabled reports whether a lens is recorded.
func (m *Manager) LensEnabled(lens string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.enabled[lens]
}

// Write feeds one frame. Frames of disabled lenses are dropped here.
func (m *Manager) Write(f media.Frame) {
	// KJ-R64-004: the paused check and the recorder call are one critical
	// section against SetPaused, so a frame that passed the check can never open
	// a segment after the pause barrier ran.
	m.writeMu.RLock()
	defer m.writeMu.RUnlock()
	m.mu.Lock()
	if m.closed || m.paused.Load() || m.enabled[f.Lens] {
		m.mu.Unlock()
		return
	}
	r := m.recs[f.Lens]
	if r == nil {
		r = m.newRecorderLocked(f.Lens)
		r.mode = NormalizeMode(m.modes[f.Lens])
		m.recs[f.Lens] = r
	}
	m.mu.Unlock()

	if err := r.Write(f); err != nil {
		m.opt.Logger.Warn("recorder write failed", "lens", f.Lens, "err", err)
	}
}

// Reset tells every recorder that its upstream reconnected: the current
// segment is closed and the next keyframe opens a new one.
func (m *Manager) Reset() {
	m.mu.Lock()
	m.clocks.Range(func(key, value any) bool {
		if m.recs[key.(string)] == nil {
			value.(*lensClock).bump(true)
		} else {
			value.(*lensClock).queueReset()
		}
		return true
	})
	recs := make([]*Recorder, 0, len(m.recs))
	for _, r := range m.recs {
		recs = append(recs, r)
	}
	m.mu.Unlock()
	for _, r := range recs {
		r.Reset("reset")
	}
}

// ResetLens closes the open segment of one lens after its own upstream
// reconnected.
//
// Reset() closes every lens in the manager, and the camera pump used to call it
// on any camera's reconnect: one flaky camera cut the segments of every other
// camera on the box, which shows up as a gap in recordings that had nothing
// wrong with them. A reconnect is per camera, so the close has to be too.
func (m *Manager) ResetLens(lens string) {
	m.mu.Lock()
	r := m.recs[lens]
	if r == nil {
		m.lensClock(lens).bump(true)
	} else {
		m.lensClock(lens).queueReset()
	}
	m.mu.Unlock()
	if r != nil {
		r.Reset("reset")
	}
}

// Close finalises every open segment.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.clocks.Range(func(_, value any) bool { value.(*lensClock).bump(false); return true })
	recs := make([]*Recorder, 0, len(m.recs))
	for _, r := range m.recs {
		recs = append(recs, r)
	}
	m.recs = make(map[string]*Recorder)
	m.mu.Unlock()
	for _, r := range recs {
		r.Close("shutdown")
	}
}

// Stats reports the open segment of every lens.
func (m *Manager) Stats() []RecorderStats {
	m.mu.Lock()
	recs := make([]*Recorder, 0, len(m.recs))
	for _, r := range m.recs {
		recs = append(recs, r)
	}
	m.mu.Unlock()
	out := make([]RecorderStats, 0, len(recs))
	for _, r := range recs {
		out = append(out, r.Stats())
	}
	return out
}

// RecorderStats is a snapshot of one lens recorder.
type RecorderStats struct {
	Lens      string `json:"lens"`
	Path      string `json:"path,omitempty"`
	Open      bool   `json:"open"`
	StartMS   int64  `json:"start_ms"`
	Frames    int    `json:"frames"`
	Bytes     int64  `json:"bytes"`
	Segments  int64  `json:"segments"`
	SegErrors int64  `json:"segment_errors"`
	LastEndMS int64  `json:"last_end_ms"`
	// LastWriteMS is the wall clock of the last frame that reached the open
	// segment. The index only learns about a segment when it closes, so without
	// this field a lens that is writing perfectly looks silent for the whole
	// segment length, and a lens that stopped writing looks fine until the
	// segment closes (KJ-R07-009).
	LastWriteMS int64 `json:"last_write_ms"`
	// LastVideoMS is the same stamp for video frames only: a camera that keeps
	// sending audio while its picture is gone would otherwise look healthy.
	LastVideoMS int64  `json:"last_video_ms"`
	Dropped     int64  `json:"dropped"`
	LastError   string `json:"last_error,omitempty"`
	WaitingKey  bool   `json:"waiting_keyframe"`
	Mode        string `json:"mode"`
	Idle        int64  `json:"idle_frames"`
	// Armed is the current mode's trigger state: motion seen (motion mode) or
	// a confirmed target seen (AI target mode).
	Armed bool `json:"armed"`
	// TargetMS is the wall clock of the last confirmed AI target (0 if none).
	TargetMS int64 `json:"target_ms,omitempty"`
	// TargetKind is the category of the last confirmed AI target.
	TargetKind string `json:"target_kind,omitempty"`
	// TargetActive is true while a segment is open and the last confirmed
	// target is recent enough to still be driving AI target recording, as
	// opposed to the post-roll tail after the target left.
	TargetActive bool `json:"target_active,omitempty"`
	// BufMS is how much video the pre-roll buffer currently covers, from the
	// oldest buffered keyframe to the newest buffered frame. It is the real
	// answer to "how much pre-roll is available right now".
	BufMS int64 `json:"buf_ms,omitempty"`
	// PreMS is the pre-roll (before the confirmed target) that actually made
	// it into the segment opened for the most recent target trigger. It can
	// be shorter than AITargetPre when the cache budget or the stream's
	// keyframe spacing did not allow more.
	PreMS int64 `json:"pre_ms,omitempty"`
	// PostRemainMS is how long the open AI target segment will keep recording
	// after the last confirmed target if nothing else happens.
	PostRemainMS int64 `json:"post_remain_ms,omitempty"`
	// WaitingStart is true in AI target mode when a confirmed target is
	// waiting for a decodable start frame: the target is recorded as seen but
	// no buffered keyframe can open a segment yet (KJ-R35-002).
	WaitingStart bool `json:"waiting_start,omitempty"`
	// TargetFail explains why a confirmed target did not turn into a
	// segment: "no_start_frame" (no decodable keyframe before the trigger
	// expired) or "write_error" (opening or writing the file failed). It
	// clears when a later target is recorded successfully (KJ-R36-002).
	TargetFail string `json:"target_fail,omitempty"`
	// Observed media of the open segment, or of the most recently closed
	// segment when nothing is open. Codec / Width / Height come from the
	// segment's own SPS/PPS; VideoBytes is the compressed payload written
	// (no container overhead) and MediaMS is the video timeline span, so
	// VideoKbps and FPS are measured from what was actually written
	// (KJ-R37-003).
	Codec      string  `json:"codec,omitempty"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	VideoBytes int64   `json:"video_bytes,omitempty"`
	AudioBytes int64   `json:"audio_bytes,omitempty"`
	MediaMS    int64   `json:"media_ms,omitempty"`
	FPS        float64 `json:"fps,omitempty"`
	VideoKbps  int64   `json:"video_kbps,omitempty"`

	// Current native source observation (KJ-R39-001): what the upstream is
	// sending right now, independent of whether a segment is being written.
	SrcCodec     string  `json:"src_codec,omitempty"`
	SrcWidth     int     `json:"src_width,omitempty"`
	SrcHeight    int     `json:"src_height,omitempty"`
	SrcFPS       float64 `json:"src_fps,omitempty"`
	SrcVideoKbps int64   `json:"src_video_kbps,omitempty"`
	SrcLastMS    int64   `json:"src_last_ms,omitempty"`
	SrcKeyMS     int64   `json:"src_key_ms,omitempty"`
}

// Recorder writes the segments of a single lens.
//
// Frames arrive serially from one camera pump, but Reset, SetLens and
// OpenSegment are called from HTTP handlers and from the backfill worker, so
// the segment state is guarded. Without the lock a disabled lens could have
// its file closed while a frame was being written into it, and a status
// request could read a half-updated segment header.
type Recorder struct {
	mu          sync.Mutex
	opt         Options
	lens        string
	cam         string
	lensIdx     string
	seg         *segment
	segments    int64
	segErrs     int64
	lastEndMS   int64
	lastWriteMS int64
	// lastVideoMS is the last frame that carried video. Audio keeps arriving
	// when a camera loses its picture, and a segment full of sound is a frozen
	// image with a healthy size.
	lastVideoMS int64
	frames      int64
	dropped     int64
	lastErr     error
	lastPTS     int64
	// last-closed segment media summary, kept so the quality state still
	// reports the last real recording while no segment is open.
	lastCodec      string
	lastWidth      int
	lastHeight     int
	lastFrames     int64
	lastVideoBytes int64
	lastAudioBytes int64
	lastMediaMS    int64

	// Current native source observation (KJ-R39-001): the codec and SPS
	// dimensions of the frames arriving right now, plus fps/kbps over a short
	// sliding window. It comes from the same frames the recorder consumes, so
	// it needs no extra connection, no transcode and no ffprobe.
	srcCodec     string
	srcWidth     int
	srcHeight    int
	srcLastMS    int64
	srcKeyMS     int64
	srcWinStart  int64
	srcWinFrames int64
	srcWinBytes  int64
	srcFPS       float64
	srcKbps      int64

	// audio packets that arrived while no segment was open, or with sound
	// switched off; reported so a silent recording is explainable
	audioDropped int64

	// motion mode state
	mode     string
	armed    bool  // motion seen, waiting for the next frame to open
	motionUS int64 // last motion, microseconds
	idle     int64 // frames skipped while the current policy had no trigger
	// ptsHighUS is the highest video PTS observed, microseconds. Expiry is
	// judged against it so an out-of-order frame cannot make an already
	// expired motion window look fresh again.
	ptsHighUS int64
	// motionDoneUS is the high-water time up to which the motion window has
	// been consumed (expired or left with the mode). A late NoteMotion at or
	// before it belongs to a finished window and must not revive it, and a
	// backward keyframe after the consumption must not reopen a segment. It is
	// cleared on Reset and mode switch so a new generation with a rolled-back
	// clock is not blocked by the old one.
	motionDoneUS int64
	// motionFloorUS is the high-water timestamp of the generation that ended
	// at the last Reset/ResetLens/mode switch. The unversioned NoteMotion has
	// no generation to prove it was sampled afterwards, so it rejects a
	// timestamp at or before this floor; NoteMotionGen (which carries the
	// sampling generation) ignores it so a new generation with a rolled-back
	// clock can still arm the window.
	motionFloorUS int64
	// motionGen is the recording generation of this recorder: it advances on
	// Reset/ResetLens, mode switches and target-policy changes. A notification
	// carries the generation captured when its frame was sampled; one from an
	// older generation is ignored even when its timestamp is newer than the old
	// video PTS (decode latency) or the clock rolled back with a new stream.
	motionGen uint64
	clock     *lensClock // nil for stand-alone or detached recorders

	// Pre-roll ring. Both motion and AI target modes buffer complete GOPs
	// (from a keyframe that can open a decodable segment through the newest
	// frame) so a trigger can reach back over several keyframe intervals
	// instead of only the most recent one. Whole GOPs are evicted; frames
	// inside one GOP are never dropped because that would leave the decoder
	// without reference frames (KJ-R35-001).
	gops       []gop
	holdFrames int
	holdBytes  int64
	holdPTS    int64 // newest video PTS offered to the buffer

	// audioHeld keeps the audio packets that arrived while no segment was
	// open in AI target mode, so a trigger that opens a segment in the past
	// does not write video with a silent lead-in (pre-roll audio).
	audioHeld      []media.Frame
	audioHeldBytes int64

	// params caches the most recent in-band parameter sets so a keyframe that
	// does not repeat them can still start a decodable segment.
	params      [][]byte
	paramsCodec media.Codec

	// Event clip ring (KJ-R41): complete GOPs and audio for the clip pre-roll.
	// It is fed for every video frame while the lens is enabled and is never
	// consumed by the motion/AI target pre-roll path.
	clipGOPs       []gop
	clipBytes      int64
	clipAudio      []media.Frame
	clipAudioBytes int64
	clipPTS        int64

	// AI target mode state: confirmed targets arm the recorder; pixel motion
	// (NoteMotion) never does.
	targetArmed   bool
	targetUS      int64 // last confirmed target, microseconds
	targetFirstUS int64 // earliest first-seen frame of the active target (pre-roll anchor)
	targetKind    string
	lastPreMS     int64 // actual pre-roll written for the last trigger-opened segment
	targetFail    string

	// Per-lens AI target window (KJ-R36 policy); defaults come from Options.
	aiPreUS  int64
	aiPostUS int64
	// aiConfirmExtraUS extends the pre-roll ring retention when confirmation
	// takes longer than the fixed grace (supplement two-pass confirmation).
	aiConfirmExtraUS int64
	// closed is set by Close (lens disabled or manager shutdown): a late
	// frame or notification must not write into or revive this recorder.
	closed bool
}

// gop is a contiguous decodable group: its first frame is a keyframe (with
// parameter sets either in-band or cached) and the rest depend on it.
type gop struct {
	frames   []media.Frame
	bytes    int64
	startPTS int64
}

// NewRecorder creates a recorder for one lens.
func NewRecorder(opt Options, lens, cam, lensIdx string) *Recorder {
	return &Recorder{
		opt: opt, lens: lens, cam: cam, lensIdx: lensIdx,
		aiPreUS:          opt.AITargetPre.Microseconds(),
		aiPostUS:         opt.AITargetPost.Microseconds(),
		aiConfirmExtraUS: opt.AITargetConfirm.Microseconds(),
	}
}

// Caller holds r.mu. A reset finishing after disable must never advance the
// replacement's clock. Once detached, the old writer cannot publish again.
func (r *Recorder) advanceGeneration(stream bool) {
	for r.clock != nil {
		old := r.clock.Load()
		if old.gen != r.motionGen {
			r.clock = nil
			break
		}
		next := *old
		next.gen++
		if stream {
			next.streamStart = next.gen
			if next.pendingResets != 0 {
				next.pendingResets--
			}
		}
		// A concurrent queueReset changes the pointer but not the generation.
		if r.clock.CompareAndSwap(old, &next) {
			break
		}
	}
	r.motionGen++
}

// SetTargetWindow applies a per-lens AI target window at runtime. In AI target
// mode every buffered frame, pending trigger and open segment belongs to the
// old rule, so they are dropped and the next target starts cleanly.
func (r *Recorder) SetTargetWindow(pre, post time.Duration, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if pre < 0 {
		pre = 0
	}
	if post <= 0 {
		post = 10 * time.Second
	}
	r.aiPreUS = pre.Microseconds()
	r.aiPostUS = post.Microseconds()
	if r.mode == ModeAITargets {
		// A target-policy change starts a new generation: a callback sampled
		// under the old window must not arm or extend the new one.
		r.advanceGeneration(false)
		r.clearBuffer()
		r.targetArmed = false
		r.targetUS = 0
		r.targetKind = ""
		r.lastPreMS = 0
		r.targetFail = ""
		if r.seg != nil {
			r.closeLocked(reason)
		}
	}
}

// Lens returns the lens id.
func (r *Recorder) Lens() string { return r.lens }

// Write appends a frame, opening or rotating the segment as needed. In motion
// and AI target modes frames that arrive while there is no trigger only feed
// the pre-roll ring.
func (r *Recorder) Write(f media.Frame) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	if f.Audio {
		return r.writeAudio(f)
	}
	if f.PTS > r.ptsHighUS {
		r.ptsHighUS = f.PTS
	}
	r.observeSource(f)
	r.feedClipRing(f)
	if r.seg != nil {
		if gap := f.PTS - r.lastPTS; gap > r.opt.GapLimit.Microseconds() {
			r.closeLocked("gap")
		}
	}
	if r.seg == nil && r.mode == ModeMotion {
		// The motion window stays live while the last motion is younger than
		// MotionIdle, even after takeHold cleared armed when a segment opened
		// and that segment was later closed by cap or rotate. Keep recording
		// (or resume at the next decodable keyframe) until the quiet window
		// really expires, the mode changes or the recorder is reset.
		fresh := r.motionLive()
		if !fresh {
			// The window is spent: consume it at the high-water PTS so a
			// backward keyframe or a late notification cannot revive it.
			if r.motionUS > 0 {
				r.consumeMotionWindow(f.PTS)
			} else if r.armed {
				r.armed = false
			}
		}
		if !r.armed && !fresh {
			r.buffer(f)
			r.idle++
			return nil
		}
		// Buffer this frame first: a keyframe that arrives right now can be the
		// decodable start the trigger has been waiting for.
		r.buffer(f)
		if len(r.gops) == 0 {
			// Motion stays armed until a keyframe makes a segment possible
			// (KJ-R35-002); losing the trigger here silently dropped the event.
			r.idle++
			return nil
		}
		held := r.takeHold()
		for _, held := range held {
			if err := r.writeFrame(held); err != nil {
				return err
			}
		}
		return r.afterWrite(f.PTS)
	}
	if r.seg == nil && r.mode == ModeAITargets {
		// A confirmed target that is already older than the post-roll window
		// when the next frame arrives must not open a segment later: the target
		// is gone by then and the file would be unrelated to it (KJ-R36-002).
		if r.targetArmed && r.targetExpired(f.PTS) {
			if len(r.gops) == 0 {
				// The target was confirmed but no decodable start frame arrived
				// before the trigger window closed: record the failure so the
				// page can say "target confirmed but not recorded".
				r.targetFail = "no_start_frame"
			}
			r.targetArmed = false
			r.targetFirstUS = 0
		}
		if !r.targetArmed {
			r.buffer(f)
			r.idle++
			return nil
		}
		r.buffer(f)
		if len(r.gops) == 0 {
			// The target is confirmed but there is no decodable start frame yet.
			// Keep the arming; the next keyframe will open the segment.
			r.idle++
			return nil
		}
		held, preMS := r.takeForTarget()
		for _, held := range held {
			if err := r.writeFrame(held); err != nil {
				r.targetArmed = false
				r.targetFail = "write_error"
				return err
			}
		}
		if r.seg == nil {
			// writeFrame accepted nothing (should not happen: the ring starts
			// with a keyframe); report instead of claiming a pre-roll.
			r.targetArmed = false
			r.targetFail = "write_error"
			return nil
		}
		// The pre-roll is reported only after the frames actually reached a
		// segment (KJ-R36-002): takeForTarget no longer writes it in advance.
		r.lastPreMS = preMS
		r.targetFail = ""
		return r.afterWrite(f.PTS)
	}
	// KJ-R38-006: while an AI target segment is open, keep feeding the ring
	// with the newest GOPs. A normal close (post-roll expired, rotate, cap)
	// keeps the ring so the next target can still get its full pre-roll from
	// the tail of the previous segment instead of starting from the confirm.
	if r.seg != nil && r.mode == ModeAITargets {
		r.buffer(f)
	}
	if err := r.writeFrame(f); err != nil {
		return err
	}
	return r.afterWrite(f.PTS)
}

// observeSource records what the native source is sending right now
// (KJ-R39-001). It runs for every video frame, before any mode branch, so an
// idle AI target lens still reports its real source codec/dimensions instead
// of looking like "no media".
func (r *Recorder) observeSource(f media.Frame) {
	now := time.Now().UnixMilli()
	r.srcLastMS = now
	if f.Codec != 0 {
		r.srcCodec = f.Codec.String()
	}
	if f.Keyframe {
		r.srcKeyMS = now
		if params := media.ParamSets(f.Codec, f.Data); len(params) > 0 {
			if w, h, _, ok := buildConfig(f.Codec, params); ok {
				r.srcWidth, r.srcHeight = w, h
			}
		}
	}
	if r.srcWinStart == 0 || f.PTS < r.srcWinStart {
		r.srcWinStart = f.PTS
		r.srcWinFrames = 0
		r.srcWinBytes = 0
	}
	r.srcWinFrames++
	r.srcWinBytes += int64(len(f.Data))
	if span := f.PTS - r.srcWinStart; span >= 5_000_000 {
		r.srcFPS = float64(r.srcWinFrames) * 1e6 / float64(span)
		r.srcKbps = r.srcWinBytes * 8 / (span / 1000)
		r.srcWinStart = f.PTS
		r.srcWinFrames = 0
		r.srcWinBytes = 0
	}
}

// afterWrite applies the active mode's closing rule to the frame that was just
// accepted (the newest frame of the write, which is f.PTS in every path).
func (r *Recorder) afterWrite(pts int64) error {
	if r.mode == ModeMotion && r.motionExpired(pts) {
		// Quiet long enough. Retire the window first: this also runs when
		// writeFrame closed the segment on this same frame by cap, so the
		// recorder ends idle (not waiting for a keyframe) and no later
		// keyframe, backward PTS or late notification can revive the window.
		if r.motionUS > 0 {
			r.consumeMotionWindow(pts)
		}
		if r.seg != nil {
			r.closeLocked("idle")
		}
		return nil
	}
	if r.seg != nil {
		switch r.mode {
		case ModeAITargets:
			if r.targetExpired(pts) {
				r.targetArmed = false
				r.targetFirstUS = 0
				r.closeLocked("idle")
			}
		}
	}
	return nil
}

// audioWanted reports whether the next segment should declare an audio track.
func (r *Recorder) audioWanted() bool {
	if r.opt.AudioFor != nil {
		return r.opt.AudioFor(r.lens)
	}
	return r.opt.Audio
}

// writeAudio appends one audio packet to the open segment. Audio never opens,
// rotates or closes a segment: the video track decides where a file starts and
// ends. In AI target mode the packets that arrive while waiting for a trigger
// are kept in a bounded hold so the pre-roll has sound when the segment opens
// in the past; in the other modes they are dropped as before.
func (r *Recorder) writeAudio(f media.Frame) error {
	if r.audioWanted() {
		r.feedClipAudio(f)
	}
	if r.mode == ModeAITargets && r.audioWanted() {
		// KJ-R38-006: keep a bounded audio tail while a segment is open too,
		// so the next target's pre-roll has sound when it starts in the past.
		r.holdAudio(f)
	}
	if r.seg == nil {
		if r.mode == ModeAITargets && r.audioWanted() {
			return nil
		}
		r.audioDropped++
		return nil
	}
	if !r.seg.audioOn {
		r.audioDropped++
		return nil
	}
	if err := r.seg.addAudio(f); err != nil {
		r.lastErr = err
		return err
	}
	return nil
}

// holdAudio appends one pre-trigger audio packet to the bounded AI target hold.
func (r *Recorder) holdAudio(f media.Frame) {
	r.audioHeld = append(r.audioHeld, f)
	r.audioHeldBytes += int64(len(f.Data))
	// Keep a window at least as long as the video pre-roll (plus one GOP of
	// slack) and never more than 4 MiB of Opus.
	cutoff := f.PTS - (r.aiPreUS + aiConfirmGrace.Microseconds() + r.aiConfirmExtraUS)
	drop := 0
	for drop < len(r.audioHeld) &&
		(r.audioHeld[drop].PTS < cutoff || r.audioHeldBytes > 4<<20) {
		r.audioHeldBytes -= int64(len(r.audioHeld[drop].Data))
		drop++
	}
	if drop > 0 {
		r.audioHeld = append(r.audioHeld[:0], r.audioHeld[drop:]...)
	}
}

// flushAudioHold writes the held packets that belong to a segment starting at
// startUS and clears the hold. Packets older than the segment are dropped:
// they belong to the time before the file exists.
func (r *Recorder) flushAudioHold(startUS int64) error {
	held := r.audioHeld
	r.audioHeld = nil
	r.audioHeldBytes = 0
	if r.seg == nil || !r.seg.audioOn {
		r.audioDropped += int64(len(held))
		return nil
	}
	for _, af := range held {
		if af.PTS < startUS {
			r.audioDropped++
			continue
		}
		if err := r.seg.addAudio(af); err != nil {
			r.lastErr = err
			return err
		}
	}
	return nil
}

// writeFrame is the continuous path: open on a keyframe, rotate on the target.
// stallHook lets a test build stop video from reaching the file while the rest
// of the pipeline keeps running. It is nil in every release binary: the only
// assignment lives behind the teststall build tag, so a shipped daemon has no
// code path that can stop recording on command (KJ-R07-009 acceptance).
var stallHook func(lens string, audio bool) bool

func (r *Recorder) writeFrame(f media.Frame) error {
	if stallHook != nil && stallHook(r.lens, f.Audio) {
		// Deliberately not counted as dropped: a dropped frame waits for an
		// IDR, a stalled one is a failure the alert path must see as silence.
		return nil
	}
	// No gap check here: Write closes a gap before calling writeFrame, and the
	// held-frame path of motion mode only runs while no segment is open. The
	// duplicate that used to live here called the public Close, which takes
	// r.mu again, so if it ever did become reachable it would deadlock the
	// camera's whole pipeline instead of closing the file.
	if r.seg == nil {
		if !f.Keyframe {
			r.dropped++
			return nil // wait for an IDR: a segment must start decodable
		}
		if err := r.open(f); err != nil {
			r.lastErr = err
			return err
		}
		if r.mode == ModeAITargets {
			if err := r.flushAudioHold(f.PTS); err != nil {
				return err
			}
		}
	} else if f.Keyframe && r.seg.elapsed(f.PTS) >= r.opt.Target.Microseconds() &&
		!(r.mode == ModeMotion && r.motionExpired(f.PTS)) {
		// A motion window that already expired is closed as idle by afterWrite;
		// rotating first would open a segment that is closed on the same frame
		// (a one-frame zero-length segment). Let the frame land in the current
		// segment and the idle close end it.
		r.closeLocked("rotate")
		if err := r.open(f); err != nil {
			r.lastErr = err
			return err
		}
	}

	r.lastPTS = f.PTS
	r.frames++
	if err := r.seg.add(f); err != nil {
		r.lastErr = err
		return err
	}
	// Recorded after the bytes are in the file: this is the only signal that
	// distinguishes "the index has not caught up" from "nothing is being
	// written", and the alert loop reads it (KJ-R07-009).
	r.lastWriteMS = time.Now().UnixMilli()
	if !f.Audio {
		// Video separately: a segment that keeps receiving only sound is a
		// frozen picture in a file that looks healthy, and "last write" alone
		// would call that recording.
		r.lastVideoMS = r.lastWriteMS
	}
	if r.seg.offset >= r.opt.MaxSegmentBytes {
		// Target is only checked at a keyframe. A camera that stops sending
		// IDRs would otherwise keep one file open forever, so the byte ceiling
		// closes it here; the next keyframe opens the next segment.
		r.closeLocked("cap")
	}
	return nil
}

// SetMode switches the recorder between continuous and motion recording. An
// open segment is closed so the next one starts under the new rules.
func (r *Recorder) SetMode(mode string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	mode = NormalizeMode(mode)
	if r.mode == mode {
		return
	}
	r.mode = mode
	r.clearBuffer()
	// A mode switch starts a new recording generation: notifications sampled
	// under the previous mode (or before it) are ignored, and the motion
	// window is cleared so switching back cannot reopen a segment for old
	// motion. The consumed-window floor is reset too, so a rolled-back clock of
	// the new generation is not blocked by the old one; the unversioned
	// NoteMotion path keeps the old high-water as its timestamp floor.
	r.advanceGeneration(false)
	if r.ptsHighUS > r.motionFloorUS {
		r.motionFloorUS = r.ptsHighUS
	}
	if r.motionDoneUS > r.motionFloorUS {
		r.motionFloorUS = r.motionDoneUS
	}
	r.motionUS = 0
	r.armed = false
	r.motionDoneUS = 0
	r.ptsHighUS = 0
	r.targetArmed = false
	r.targetUS = 0
	r.targetKind = ""
	r.lastPreMS = 0
	r.targetFail = ""
	// The idle counter describes the current mode's waiting state; carrying a
	// motion-mode count into continuous mode reads as "still buffering".
	r.idle = 0
	if r.seg != nil {
		r.closeLocked("mode")
	}
}

// Generation returns the recorder's current recording generation.
func (r *Recorder) Generation() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.motionGen
}

// NoteMotion records that something moved at the given instant. Motion mode
// only: a lens recording AI targets must not arm its motion window from pixel
// motion (the AI target path has its own trigger and its own evidence window).
//
// This unversioned form has no generation to prove it was sampled after the
// last Reset/ResetLens/mode switch, so it also rejects a timestamp at or
// before that switch's high-water (motionFloorUS). Callers that know the
// generation (the runtime decode/AI path) use NoteMotionGen, which accepts a
// new-generation notification even when the stream clock rolled back.
func (r *Recorder) NoteMotion(at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if at.UnixMicro() <= r.motionFloorUS {
		return
	}
	r.noteMotionLocked(at, r.motionGen)
}

// NoteMotionGen records a motion notification that belongs to generation gen:
// the generation captured when the frame was sampled (decode output / offer),
// not when the notification is delivered. A notification from before the last
// Reset/ResetLens/mode switch is ignored even when its timestamp is later than
// the old video PTS.
func (r *Recorder) NoteMotionGen(at time.Time, gen uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.noteMotionLocked(at, gen)
}

func (r *Recorder) noteMotionLocked(at time.Time, gen uint64) {
	if r.closed || r.mode != ModeMotion || gen != r.motionGen {
		return
	}
	us := at.UnixMicro()
	// A notification at or before the high-water of a consumed window belongs
	// to that finished window: it must not revive it.
	if us <= r.motionDoneUS {
		return
	}
	if us > r.motionUS {
		r.motionUS = us
	}
	r.armed = true
}

// motionExpired reports whether the picture has been quiet for too long. The
// newest video PTS (high-water) decides, so an out-of-order frame cannot make
// an expired window look fresh again.
func (r *Recorder) motionExpired(pts int64) bool {
	if r.motionUS <= 0 {
		return true
	}
	if r.ptsHighUS > pts {
		pts = r.ptsHighUS
	}
	return pts-r.motionUS > r.opt.MotionIdle.Microseconds()
}

// motionLive reports whether confirmed motion is still inside the idle window
// at the newest video PTS observed.
func (r *Recorder) motionLive() bool {
	return r.motionUS > 0 && !r.motionExpired(r.ptsHighUS)
}

// consumeMotionWindow retires the current motion window up to the newest video
// PTS observed. The trigger is spent: a later keyframe, a backward PTS or a
// late notification from the old window must not reopen a segment.
func (r *Recorder) consumeMotionWindow(pts int64) {
	if r.ptsHighUS > pts {
		pts = r.ptsHighUS
	}
	if pts > r.motionDoneUS {
		r.motionDoneUS = pts
	}
	r.motionUS = 0
	r.armed = false
}

// NoteTarget records that a confirmed AI target was active at the given
// instant. While a segment is open this extends the post-roll window;
// firstSeen is the earliest frame the track was seen on, used as the anchor
// for the pre-roll window (KJ-R35-001) so the confirmation latency does not
// shorten the footage before the target appeared.
func (r *Recorder) NoteTarget(at, firstSeen time.Time, kind string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.noteTargetLocked(at, firstSeen, kind, r.motionGen)
}

// NoteTargetGen is NoteTarget for a notification that belongs to generation
// gen (captured when the frame was sampled). A stale generation is ignored.
func (r *Recorder) NoteTargetGen(at, firstSeen time.Time, kind string, gen uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.noteTargetLocked(at, firstSeen, kind, gen)
}

func (r *Recorder) noteTargetLocked(at, firstSeen time.Time, kind string, gen uint64) {
	if r.closed || gen != r.motionGen {
		return
	}
	if us := at.UnixMicro(); us > r.targetUS {
		r.targetUS = us
	}
	if us := firstSeen.UnixMicro(); us > 0 && (r.targetFirstUS == 0 || us < r.targetFirstUS) {
		r.targetFirstUS = us
	}
	if kind != "" {
		r.targetKind = kind
	}
	r.targetArmed = true
	r.targetFail = ""
}

// NoteEvidence arms a bounded raw evidence window for a non-target event
// (motion-only, rule, or a visible AI class that is not an enabled target)
// while the lens is in AI target mode (KJ-R58-001). It shares the target
// anchor/window state so a motion and a target event close to each other use
// one segment instead of opening a second recording pipeline.
func (r *Recorder) NoteEvidence(at time.Time, kind string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.noteEvidenceLocked(at, kind, r.motionGen)
}

// NoteEvidenceGen is NoteEvidence for a notification that belongs to
// generation gen (captured when the frame was sampled). A stale generation is
// ignored so an old AI/motion callback cannot arm the new evidence window.
func (r *Recorder) NoteEvidenceGen(at time.Time, kind string, gen uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.noteEvidenceLocked(at, kind, gen)
}

func (r *Recorder) noteEvidenceLocked(at time.Time, kind string, gen uint64) {
	if r.closed || r.mode != ModeAITargets || gen != r.motionGen {
		return
	}
	if us := at.UnixMicro(); us > 0 {
		if us > r.targetUS {
			r.targetUS = us
		}
		if r.targetFirstUS == 0 || us < r.targetFirstUS {
			r.targetFirstUS = us
		}
	}
	if kind != "" && r.targetKind == "" {
		r.targetKind = kind
	}
	r.targetArmed = true
	r.targetFail = ""
}

// targetExpired reports whether the last confirmed target is older than the
// configured post-roll window.
func (r *Recorder) targetExpired(pts int64) bool {
	return pts-r.targetUS > r.aiPostUS
}

// clearBuffer drops the pre-roll ring and any held audio.
func (r *Recorder) clearBuffer() {
	r.gops = nil
	r.holdFrames = 0
	r.holdBytes = 0
	r.holdPTS = 0
	r.audioHeld = nil
	r.audioHeldBytes = 0
	r.targetFirstUS = 0
}

// buffer adds one frame to the pre-roll ring. The ring keeps complete GOPs from
// a decodable keyframe to the newest frame, trimming whole old GOPs to cover
// the configured pre-roll window and the byte budget. Frames inside a GOP are
// never dropped: each complete GOP starts decodable, so any contiguous suffix
// of GOPs is a valid segment lead-in (KJ-R35-001).
func (r *Recorder) buffer(f media.Frame) {
	// In motion mode a jump larger than the pre-roll window means frames were
	// lost: keep the new GOPs only. Otherwise the ring would splice a GOP from
	// before the gap into the next segment (for example a 30 s hole inside a
	// 6 s pre-roll). AI target mode has its own, longer retention window
	// (aiPre + aiConfirmGrace) and must keep GOPs, held audio and the
	// first-seen anchor across gaps below GapLimit.
	if r.mode == ModeMotion && r.holdPTS > 0 && f.PTS-r.holdPTS > r.opt.Preroll.Microseconds() {
		r.clearBuffer()
	}
	r.holdPTS = f.PTS
	startable := false
	if f.Keyframe {
		if params := media.ParamSets(f.Codec, f.Data); len(params) > 0 {
			// Keep the parameter sets even if the GOP is later evicted: a
			// following in-band-free keyframe can reuse them.
			r.params = append(r.params[:0], params...)
			r.paramsCodec = f.Codec
			startable = true
		} else if r.paramsCodec == f.Codec && len(r.params) > 0 {
			startable = true
		} else if f.HasParams {
			// The demuxer said the parameter sets are in-band even if this
			// parser could not extract them; let open() decide.
			startable = true
		}
	}
	if f.Keyframe && startable {
		r.gops = append(r.gops, gop{
			frames:   []media.Frame{f},
			bytes:    int64(len(f.Data)),
			startPTS: f.PTS,
		})
		r.holdFrames++
		r.holdBytes += int64(len(f.Data))
	} else if len(r.gops) > 0 {
		// A keyframe without usable parameter sets still sits inside the
		// current GOP: it decodes with the leading keyframe's parameter sets,
		// so it is appended like any other frame rather than dropped.
		g := &r.gops[len(r.gops)-1]
		g.frames = append(g.frames, f)
		g.bytes += int64(len(f.Data))
		r.holdFrames++
		r.holdBytes += int64(len(f.Data))
	} else {
		return // nothing decodable to pre-roll with until a keyframe shows up
	}
	r.trimHold()
}

// trimHold evicts whole oldest GOPs until the ring just covers the pre-roll
// window and stays inside the byte budget.
func (r *Recorder) trimHold() {
	pre := r.opt.Preroll
	if r.mode == ModeAITargets {
		// The trigger arrives at confirmation, which is one or more sampling
		// periods after the track was first seen. Retaining that bounded grace
		// on top of the pre-roll lets takeForTarget keep the footage from
		// firstSeen-pre instead of confirm-pre (KJ-R35-001).
		pre = time.Duration(r.aiPreUS)*time.Microsecond + aiConfirmGrace +
			time.Duration(r.aiConfirmExtraUS)*time.Microsecond
	}
	cutoff := r.holdPTS - pre.Microseconds()
	for len(r.gops) > 1 && r.gops[1].startPTS <= cutoff {
		r.dropOldestGOP()
	}
	for len(r.gops) > 1 && r.holdBytes > r.opt.PrerollMax {
		r.dropOldestGOP()
	}
	// A single GOP with no keyframe in sight could grow without bound. Keeping
	// it would trade the whole process's memory for footage we cannot start
	// from anyway, so the ring is dropped and waits for the next keyframe.
	if len(r.gops) == 1 && r.holdBytes > 2*r.opt.PrerollMax {
		r.clearBuffer()
	}
}

func (r *Recorder) dropOldestGOP() {
	if len(r.gops) == 0 {
		return
	}
	g := r.gops[0]
	r.gops = r.gops[1:]
	r.holdFrames -= len(g.frames)
	r.holdBytes -= g.bytes
	if r.holdBytes < 0 {
		r.holdBytes = 0
	}
}

// bufMS is the time the pre-roll ring currently covers.
func (r *Recorder) bufMS() int64 {
	if len(r.gops) == 0 || r.holdPTS <= r.gops[0].startPTS {
		return 0
	}
	return (r.holdPTS - r.gops[0].startPTS) / 1000
}

// takeHold hands the whole ring to a motion trigger and disarms the recorder.
func (r *Recorder) takeHold() []media.Frame {
	held := r.flattenGOPs(0)
	r.gops = nil
	r.holdFrames = 0
	r.holdBytes = 0
	r.armed = false
	r.targetArmed = false
	return held
}

// takeForTarget hands the whole ring to the confirmed target: it has already
// been trimmed to the pre-roll window at whole-GOP boundaries, so its oldest
// GOP is the earliest decodable lead-in that can cover the window. The target
// stays armed: it is still the active trigger while the segment is open and
// the post-roll runs.
func (r *Recorder) takeForTarget() ([]media.Frame, int64) {
	if len(r.gops) == 0 {
		return nil, 0
	}
	anchorUS := r.targetFirstUS
	if anchorUS <= 0 || anchorUS > r.targetUS {
		anchorUS = r.targetUS
	}
	cutoff := anchorUS - r.aiPreUS
	from := 0
	for from+1 < len(r.gops) && r.gops[from+1].startPTS <= cutoff {
		from++
	}
	startPTS := r.gops[from].startPTS
	held := r.flattenGOPs(from)
	r.gops = nil
	r.holdFrames = 0
	r.holdBytes = 0
	var preMS int64
	if anchorUS > startPTS {
		preMS = (anchorUS - startPTS) / 1000
	}
	r.targetFirstUS = 0
	return held, preMS
}

func (r *Recorder) flattenGOPs(from int) []media.Frame {
	if from >= len(r.gops) {
		return nil
	}
	n := 0
	for _, g := range r.gops[from:] {
		n += len(g.frames)
	}
	out := make([]media.Frame, 0, n)
	for _, g := range r.gops[from:] {
		out = append(out, g.frames...)
	}
	return out
}

func (r *Recorder) open(f media.Frame) error {
	params := media.ParamSets(f.Codec, f.Data)
	if len(params) == 0 && r.paramsCodec == f.Codec {
		params = r.params
	}
	width, height, conf, ok := buildConfig(f.Codec, params)
	if !ok {
		return fmt.Errorf("recorder: no parameter sets in keyframe (lens %s)", r.lens)
	}

	dir := filepath.Join(r.opt.Root, r.cam, r.lensIdx, time.UnixMicro(f.PTS).Format("20060102"))
	if r.opt.RootCheck != nil {
		if err := r.opt.RootCheck(r.opt.Root); err != nil {
			return fmt.Errorf("recorder: refusing to open a segment: %w", err)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("recorder: create %s: %w", dir, err)
	}

	base := time.UnixMicro(f.PTS).Format("150405")
	path := filepath.Join(dir, base+".mp4")
	for i := 1; ; i++ {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.mp4", base, i))
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("recorder: open %s: %w", path, err)
	}

	init := buildInit(f.Codec, width, height, conf, audioSpec{
		On:       r.audioWanted(),
		Codec:    media.AudioOpus,
		Rate:     defaultAudioRate,
		Channels: 1,
	})
	if _, err := file.Write(init); err != nil {
		file.Close()
		os.Remove(path)
		return fmt.Errorf("recorder: write init: %w", err)
	}

	r.seg = &segment{
		file:      file,
		path:      path,
		codec:     f.Codec,
		width:     width,
		height:    height,
		startUS:   f.PTS,
		startMS:   f.PTS / 1000,
		lastPTS:   f.PTS,
		offset:    int64(len(init)),
		audioOn:   r.audioWanted(),
		audioRate: defaultAudioRate,
		vStartPTS: f.PTS,
	}
	return nil
}

// clockWindowUS is how far apart the first audio and video timestamps of a
// segment may be and still count as one clock.
//
// media.Frame.PTS is arrival time on the host clock for both tracks, so a shared
// clock is the normal case and the window only has to reject a *foreign* origin
// (a source that numbers audio from zero). It used to be 5 s, which was a guess
// about pipeline delay rather than a statement about clock domains: a queue or a
// decoder that hands audio over more than 5 s late would have been misread as a
// different clock, and the whole track would silently restart at zero. The
// observed offset is now reported per segment instead of being hidden by the
// window (KJ-R16-001).
const clockWindowUS = int64(30 * time.Second / time.Microsecond)

// Close finalises the open segment, if any, and marks the recorder closed so
// a late frame or notification cannot write into or revive it. It is used
// when a lens is disabled or the manager shuts down. Safe to call from any
// goroutine: the camera pump, a disable request and a reconnect all reach this.
func (r *Recorder) Close(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	r.closeLocked(reason)
	r.resetStateLocked(false)
}

// Reset drops the current media generation after an upstream reconnect or a
// lens reset: the open segment is closed and every buffered frame, held audio
// packet, cached parameter set and pending trigger is discarded. The recorder
// stays usable for the next generation (KJ-R36-002).
func (r *Recorder) Reset(reason string) {
	r.reset(reason, true)
}

func (r *Recorder) reset(reason string, stream bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closeLocked(reason)
	r.resetStateLocked(stream)
}

// resetStateLocked clears everything that belongs to a media generation.
// Counters (segments, errors, last end) are kept: they describe the lens, not
// the generation. The caller holds r.mu.
func (r *Recorder) resetStateLocked(stream bool) {
	// A reset starts a new recording generation: notifications sampled before
	// it are ignored by generation, and the consumed-window floor is cleared
	// so a rolled-back clock of the new stream is not blocked by the old one.
	// The unversioned NoteMotion path still needs a timestamp floor: it has no
	// generation to prove it is new, so remember the old high-water for it.
	r.advanceGeneration(stream)
	if r.ptsHighUS > r.motionFloorUS {
		r.motionFloorUS = r.ptsHighUS
	}
	if r.motionDoneUS > r.motionFloorUS {
		r.motionFloorUS = r.motionDoneUS
	}
	r.motionDoneUS = 0
	r.clearBuffer()
	// The clip ring is a media-generation buffer too: frames from before a
	// reconnect must not be spliced into a clip with the new stream.
	r.clipGOPs = nil
	r.clipBytes = 0
	r.clipAudio = nil
	r.clipAudioBytes = 0
	r.clipPTS = 0
	r.params = nil
	r.paramsCodec = 0
	r.armed = false
	r.motionUS = 0
	r.ptsHighUS = 0
	r.targetArmed = false
	r.targetUS = 0
	r.targetKind = ""
	r.lastPreMS = 0
	r.targetFail = ""
	r.idle = 0
	r.lastPTS = 0
	// Observed media belongs to the generation that just ended; the quality
	// state must not present it as current after a reconnect (KJ-R37-001).
	r.lastCodec = ""
	r.lastWidth = 0
	r.lastHeight = 0
	r.lastFrames = 0
	r.lastVideoBytes = 0
	r.lastAudioBytes = 0
	r.lastMediaMS = 0
	// Source observation belongs to the media generation as well: a stale
	// width/fps from before a reconnect must not read as the current source.
	r.srcCodec = ""
	r.srcWidth = 0
	r.srcHeight = 0
	r.srcLastMS = 0
	r.srcKeyMS = 0
	r.srcWinStart = 0
	r.srcWinFrames = 0
	r.srcWinBytes = 0
	r.srcFPS = 0
	r.srcKbps = 0
}

// closeLocked finalises the segment. The caller holds r.mu.
//
// OnSegment runs under the lock. It writes one row to SQLite, so the pump
// waits a few milliseconds while the file is being closed anyway; keeping it
// here is what makes "file closed" and "row written" the same step for every
// caller instead of only for the pump.
func (r *Recorder) closeLocked(reason string) {
	if r.seg == nil {
		return
	}
	seg := r.seg
	r.seg = nil
	// Buffered frames and audio belong to the segment that is ending; a new
	// segment must never mix them in. In AI target mode the normal closes
	// (post-roll expired, rotate, cap) keep the ring: the next target starts
	// with the tail of the previous segment as its pre-roll (KJ-R38-006).
	// A gap, a mode/policy change or a reset still discards it.
	keepRing := r.mode == ModeAITargets && (reason == "idle" || reason == "rotate" || reason == "cap")
	if !keepRing {
		r.clearBuffer()
	}
	info := seg.finish(r.lens, reason)
	r.segments++
	if info.EndMS > 0 {
		r.lastEndMS = info.EndMS
	}
	r.lastCodec = info.Codec
	r.lastWidth = info.Width
	r.lastHeight = info.Height
	r.lastFrames = int64(info.Frames)
	r.lastVideoBytes = info.DataBytes
	r.lastAudioBytes = info.AudioBytes
	if info.EndMS > info.StartMS {
		r.lastMediaMS = info.EndMS - info.StartMS
	}
	if info.Error != "" {
		r.segErrs++
		// A failed flush means the tail of this file is missing. Say so at the
		// moment it happens: the index row alone cannot tell anyone later.
		r.opt.Logger.Warn("recorder segment closed with an error",
			"lens", r.lens, "path", info.Path, "reason", reason, "err", info.Error)
	}
	// KJ-R16-001: the residual A/V offset is a property of the pipeline, not of
	// one bad segment. Report it per segment when it is large enough to matter,
	// so "the sound starts late" becomes a number instead of a guess. Nothing is
	// corrected here: rewriting the anchor would hide the delay.
	if seg.audioOn && seg.aFrames > 0 {
		switch {
		case !seg.aAnchorKnown:
			r.opt.Logger.Warn("recorder audio has its own clock origin, A/V offset unknown",
				"lens", r.lens, "path", info.Path, "video_pts_us", seg.vStartPTS)
		case seg.aAnchorUS > 250_000 || seg.aAnchorUS < -250_000:
			r.opt.Logger.Info("recorder audio anchored off the video origin",
				"lens", r.lens, "path", info.Path,
				"offset_ms", seg.aAnchorUS/1000, "audio_packets", seg.aFrames)
		}
	}
	if r.opt.OnSegment != nil {
		r.opt.OnSegment(info)
	}
}

// Stats snapshots the recorder state.
func (r *Recorder) Stats() RecorderStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := RecorderStats{
		Lens:        r.lens,
		Segments:    r.segments,
		SegErrors:   r.segErrs,
		LastEndMS:   r.lastEndMS,
		LastWriteMS: r.lastWriteMS,
		LastVideoMS: r.lastVideoMS,
		Dropped:     r.dropped,
		// WaitingKey means "a segment is due to start and its decodable start
		// frame has not arrived". For motion / AI target modes that is a
		// triggered wait, not the normal idle state (KJ-R35-005).
		WaitingKey:   r.seg == nil && NormalizeMode(r.mode) == ModeContinuous,
		Mode:         NormalizeMode(r.mode),
		Idle:         r.idle,
		Armed:        r.armed,
		TargetMS:     r.targetUS / 1000,
		TargetKind:   r.targetKind,
		SrcCodec:     r.srcCodec,
		SrcWidth:     r.srcWidth,
		SrcHeight:    r.srcHeight,
		SrcFPS:       math.Round(r.srcFPS*100) / 100,
		SrcVideoKbps: r.srcKbps,
		SrcLastMS:    r.srcLastMS,
		SrcKeyMS:     r.srcKeyMS,
	}
	if st.Mode == ModeAITargets {
		st.Armed = r.targetArmed
		if r.seg != nil && r.targetUS > 0 && r.lastPTS-r.targetUS <= aiTargetActiveWindow.Microseconds() {
			st.TargetActive = true
		}
		st.BufMS = r.bufMS()
		st.PreMS = r.lastPreMS
		st.WaitingStart = r.seg == nil && r.targetArmed && len(r.gops) == 0
		st.WaitingKey = st.WaitingStart
		if r.seg != nil && r.targetUS > 0 {
			if rem := (r.targetUS + r.aiPostUS - r.lastPTS) / 1000; rem > 0 {
				st.PostRemainMS = rem
			}
		}
		st.TargetFail = r.targetFail
	}
	if st.Mode == ModeMotion {
		// A live motion window waiting for its decodable keyframe is a triggered
		// wait, not the normal idle state (idle_by_mode).
		st.WaitingKey = r.seg == nil && (r.armed || r.motionLive()) && len(r.gops) == 0
	}
	if r.seg != nil {
		st.Open = true
		st.Path = r.seg.path
		st.StartMS = r.seg.startMS
		st.Frames = r.seg.frames
		st.Bytes = r.seg.offset
		st.Codec = r.seg.codec.String()
		st.Width = r.seg.width
		st.Height = r.seg.height
		st.VideoBytes = r.seg.data
		st.AudioBytes = r.seg.aBytes
		if ms := (r.seg.lastPTS - r.seg.startUS) / 1000; ms > 0 {
			st.MediaMS = ms
		}
		if st.MediaMS > 0 && st.Frames > 0 {
			st.FPS = float64(st.Frames) * 1000 / float64(st.MediaMS)
			st.VideoKbps = st.VideoBytes * 8 / st.MediaMS
		}
	} else {
		st.Codec = r.lastCodec
		st.Width = r.lastWidth
		st.Height = r.lastHeight
		st.VideoBytes = r.lastVideoBytes
		st.AudioBytes = r.lastAudioBytes
		st.MediaMS = r.lastMediaMS
		if st.MediaMS > 0 && r.lastFrames > 0 {
			st.FPS = float64(r.lastFrames) * 1000 / float64(st.MediaMS)
			st.VideoKbps = r.lastVideoBytes * 8 / st.MediaMS
		}
	}
	if r.lastErr != nil {
		st.LastError = r.lastErr.Error()
	}
	return st
}

// ---- segment ----

type segment struct {
	file    *os.File
	path    string
	codec   media.Codec
	width   int
	height  int
	startUS int64
	startMS int64
	lastPTS int64
	lastDur uint32
	seq     uint32
	dts     uint64
	offset  int64
	frames  int
	data    int64
	keys    []int64
	keyMs   []int64
	broken  error

	// audio track (track 2), written only when the manager asked for sound
	audioOn    bool
	audioRate  int
	audioCodec media.AudioCodec
	aDTS       uint64
	aLastPTS   int64
	aFrames    int
	aBytes     int64

	// vStartPTS is the source PTS of the segment's first video frame. Audio is
	// placed on the video timeline relative to it; without that, each track was
	// rebased to zero independently and whatever the audio queue held at the
	// segment boundary became a permanent offset for the whole segment
	// (measured 1.3-2.5 s, different every segment, KJ-R16-001).
	vStartPTS int64
	// aSharesClock is decided by the segment's first audio packet: true when the
	// audio timestamps live on the same clock as the video ones. aPlaced records
	// that the track's origin has been set. aAnchorUS keeps the measured offset
	// between the first audio packet and the video origin (negative: audio
	// arrived before the first video frame), and aAnchorKnown says whether the
	// two tracks were on one clock at all.
	aSharesClock bool
	aPlaced      bool
	aAnchorUS    int64
	aAnchorKnown bool

	// temporary measurement fields (KJ-R14-002); removed before release
}

func (s *segment) elapsed(nowUS int64) int64 { return nowUS - s.startUS }

func (s *segment) add(f media.Frame) error {
	if err := s.appendFrame(f); err != nil {
		s.broken = err
		return err
	}
	return nil
}

func (s *segment) appendFrame(f media.Frame) error {
	// The duration of a sample is the time between this frame and the previous
	// one, measured on the source's arrival clock. It must be used as measured:
	// an earlier version replaced every delta below 10 ms with the 66.7 ms
	// nominal frame time, which turned a burst of frames (a TCP camera hands
	// over three or four at once) into 66.7 ms each and stretched a 61 s
	// segment to 107 s while the audio track stayed 52 s (KJ-R14-002).
	dur := uint32(6000) // only for the first frame, whose delta does not exist
	if s.lastPTS > 0 {
		delta := f.PTS - s.lastPTS
		if delta > 0 {
			d := uint32(delta * int64(Timescale) / 1_000_000)
			if d < 1 {
				d = 1
			}
			if d > Timescale {
				d = Timescale
			}
			dur = d
		} else {
			// Equal or backwards: one tick keeps the timeline monotonic without
			// inventing time. Backwards means the clock moved, not that the
			// camera produced a second of video.
			dur = 1
		}
	}

	s.seq++
	flags := uint32(iso.SampleVideoNonIFrame)
	if f.Keyframe {
		flags = iso.SampleVideoIFrame
		s.keys = append(s.keys, s.offset)
		s.keyMs = append(s.keyMs, int64(s.dts)*1000/Timescale)
	}

	payload := f.Data
	if media.IsAnnexB(payload) {
		payload = media.ToAVCC(payload)
	}

	mv := iso.NewMovie(1024 + len(payload))
	mv.WriteMovieFragment(s.seq, 1, dur, uint32(len(payload)), flags, s.dts, 0)
	mv.WriteData(payload)
	buf := mv.Bytes()

	if _, err := s.file.Write(buf); err != nil {
		return err
	}
	s.offset += int64(len(buf))
	s.dts += uint64(dur)
	s.lastDur = dur
	s.lastPTS = f.PTS
	s.frames++
	s.data += int64(len(payload))
	return nil
}

// addAudio writes one audio packet as its own moof+mdat on track 2.
//
// Duration: an RTSP pull reads it from the Opus TOC (f.Samples), which is
// exact. The Xiaomi path has no such field — those packets carry neither a
// timestamp nor a sample count — so the arrival gap is used with a 20 ms
// default, clamped so one late packet cannot claim a second of sound.
func (s *segment) addAudio(f media.Frame) error {
	if !s.audioOn {
		return nil
	}
	rate := s.audioRate
	if rate <= 0 {
		rate = defaultAudioRate
	}
	dur := uint32(rate / 50) // 20 ms
	switch {
	case f.Samples > 0:
		d := uint32(f.Samples)
		if d >= uint32(rate/200) && d <= uint32(rate) {
			dur = d
		}
	case s.aLastPTS > 0:
		if delta := f.PTS - s.aLastPTS; delta > 0 {
			d := uint32(delta * int64(rate) / 1_000_000)
			if d >= uint32(rate/200) && d <= uint32(rate) {
				dur = d
			}
		}
	}
	if s.audioCodec == media.AudioUnknown {
		s.audioCodec = f.ACodec
	}

	// Place the track on the video timeline once, then advance by packet
	// duration. Using the source PTS for every packet is not possible: the RTSP
	// puller hands several packets the same timestamp (measured: 3004 packets,
	// first three all at 0.553438 s), and mapping each one independently put
	// them on top of each other, which decodes as silence.
	//
	// The first packet decides whether the two tracks share a clock. Some
	// sources give audio its own origin (PTS from zero while video carries
	// wall-clock microseconds); comparing those would drop the whole track.
	lead := int64(dur) * 1_000_000 / int64(rate)
	if !s.aPlaced {
		s.aSharesClock = s.vStartPTS > 0 && f.PTS > 0 &&
			f.PTS > s.vStartPTS-clockWindowUS && f.PTS < s.vStartPTS+clockWindowUS
		if s.aSharesClock && f.PTS+lead <= s.vStartPTS {
			// Still the previous segment's sound: the audio queue can hold
			// seconds of it at a boundary.
			return nil
		}
		s.aPlaced = true
		s.aAnchorKnown = s.aSharesClock
		if s.aSharesClock {
			s.aAnchorUS = f.PTS - s.vStartPTS
		}
		if s.aSharesClock && f.PTS > s.vStartPTS {
			s.aDTS = uint64(f.PTS-s.vStartPTS) * uint64(rate) / 1_000_000
		}
	}
	dts := s.aDTS

	s.seq++
	mv := iso.NewMovie(1024 + len(f.Data))
	mv.WriteMovieFragment(s.seq, 2, dur, uint32(len(f.Data)), iso.SampleAudio, dts, 0)
	mv.WriteData(f.Data)
	buf := mv.Bytes()

	if _, err := s.file.Write(buf); err != nil {
		return err
	}
	s.offset += int64(len(buf))
	s.aDTS = dts + uint64(dur)
	s.aLastPTS = f.PTS
	s.aFrames++
	s.aBytes += int64(len(f.Data))
	return nil
}

func (s *segment) finish(lens, reason string) SegmentInfo {
	info := SegmentInfo{
		Lens:      lens,
		Path:      s.path,
		StartMS:   s.startMS,
		Frames:    s.frames,
		Bytes:     s.offset,
		DataBytes: s.data,
		Codec:     s.codec.String(),
		Width:     s.width,
		Height:    s.height,
		Keyframes: s.keys,
		KeyTimes:  s.keyMs,
		Closed:    true,
		Reason:    reason,
	}
	if s.aFrames > 0 {
		info.AudioCodec = s.audioCodec.String()
		info.AudioRate = s.audioRate
		info.AudioFrames = s.aFrames
		info.AudioBytes = s.aBytes
	}
	end := s.lastPTS
	if end == 0 {
		end = s.startMS * 1000
	}
	info.EndMS = end / 1000

	// Sync and Close are where a full disk or a dead volume finally surfaces.
	// Reason stays the plain close reason so callers can keep matching on it;
	// the failure travels in Error, where it cannot be mistaken for "rotated".
	if err := s.file.Sync(); err != nil {
		info.Error = "sync: " + err.Error()
	}
	if err := s.file.Close(); err != nil && info.Error == "" {
		info.Error = "close: " + err.Error()
	}
	return info
}

// ---- helpers ----

func buildConfig(codec media.Codec, params [][]byte) (width, height int, conf []byte, ok bool) {
	var vps, sps, pps []byte
	for _, p := range params {
		if len(p) == 0 {
			continue
		}
		switch codec {
		case media.CodecH265:
			switch media.NALType(codec, p[0]) {
			case 32:
				vps = p
			case 33:
				sps = p
			case 34:
				pps = p
			}
		case media.CodecH264:
			switch media.NALType(codec, p[0]) {
			case 7:
				sps = p
			case 8:
				pps = p
			}
		}
	}
	if len(sps) == 0 || len(pps) == 0 {
		return 0, 0, nil, false
	}

	switch codec {
	case media.CodecH265:
		if len(vps) == 0 {
			return 0, 0, nil, false
		}
		var w, h uint16
		if s := h265.DecodeSPS(sps); s != nil {
			w, h = s.Width(), s.Height()
		}
		if w == 0 || h == 0 {
			return 0, 0, nil, false
		}
		return int(w), int(h), h265.EncodeConfig(vps, sps, pps), true
	case media.CodecH264:
		var w, h uint16
		if s := h264.DecodeSPS(sps); s != nil {
			w, h = s.Width(), s.Height()
		}
		if w == 0 || h == 0 {
			return 0, 0, nil, false
		}
		return int(w), int(h), h264.EncodeConfig(sps, pps), true
	default:
		return 0, 0, nil, false
	}
}

// audioSpec says what the second track should be. On is false when the
// recorder was not asked for sound, in which case the segment stays video-only
// and looks exactly like the files v0.26 wrote.
type audioSpec struct {
	On       bool
	Codec    media.AudioCodec
	Rate     int
	Channels int
}

// isoOpus is the four-character code go2rtc's iso package expects for an Opus
// sample entry (it is core.CodecOpus, spelled out to keep this file free of
// the RTP packages).
const isoOpus = "OPUS"

func buildInit(codec media.Codec, width, height int, conf []byte, audio audioSpec) []byte {
	name := "H265"
	if codec == media.CodecH264 {
		name = "H264"
	}
	mv := iso.NewMovie(1024)
	mv.WriteFileType()
	mv.StartAtom(iso.Moov)
	mv.WriteMovieHeader()
	mv.WriteVideoTrack(1, name, Timescale, uint16(width), uint16(height), conf)
	audioOn := audio.On && audio.Rate > 0
	if audioOn {
		mv.WriteAudioTrack(2, isoOpus, uint32(audio.Rate), uint16(audio.Channels), nil)
	}
	mv.StartAtom(iso.MoovMvex)
	mv.WriteTrackExtend(1)
	if audioOn {
		mv.WriteTrackExtend(2)
	}
	mv.EndAtom()
	mv.EndAtom()
	out := mv.Bytes()

	// go2rtc writes the HEVC sample entry as hev1; iPhone and QuickTime only
	// accept hvc1. The two boxes are identical when hvcC is present, so the
	// four-character code is the whole difference.
	if codec == media.CodecH265 {
		out = bytes.Replace(out, []byte("hev1"), []byte("hvc1"), 1)
	}
	return out
}

func splitLens(lens string) (cam, idx string) {
	if i := strings.LastIndex(lens, "#"); i >= 0 {
		return lens[:i], lens[i+1:]
	}
	return lens, "0"
}
