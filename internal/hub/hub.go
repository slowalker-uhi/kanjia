// Package hub keeps exactly one upstream session per camera and fans frames out
// to any number of consumers.
//
// Our hardware probe showed a camera accepts a single MIoT session that already
// carries every lens (CW500 delivers channel 0 and 1 in parallel from one
// start), so the hub is the only place that opens sessions: consumers never
// talk to the camera themselves, and one camera never costs more than one
// upstream slot no matter how many players, recorders or detectors are running.
package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"kanjia/internal/media"
)

// Upstream is a running camera session. Run blocks until the session ends and
// must reconnect on its own only if it can do so cheaply; returning an error
// hands control back to the hub, which applies the backoff policy.
type Upstream interface {
	Run(ctx context.Context, emit func(media.Frame)) error
	Close() error
}

// Opener creates a fresh upstream session. It is called again after every
// failure, so it must not cache session state.
type Opener func() (Upstream, error)

// Event is a frame or a reset marker. A camera reopen has an empty Frame;
// a codec switch identifies only the affected Frame.Lens and its new Codec.
type Event struct {
	Frame media.Frame
	Gen   uint64
	Reset bool
}

// Options tunes the hub. The zero value is usable.
type Options struct {
	QueueSize   int           // per-subscriber buffer, frames
	GOPMaxBytes int           // replay cache ceiling per lens
	StallAfter  time.Duration // no frame for this long → force a reconnect
	// KeyframeAfter bounds how long a consumer that fell behind may wait for
	// the next keyframe before the upstream is restarted. Cameras that only
	// emit an IDR when a session opens (Mi cameras do) never send one to a
	// consumer that dropped a frame mid-GOP, so without this bound the
	// recorder waits forever: frames keep arriving, the stall watchdog sees a
	// healthy stream, and no segment is written. Zero means 30 s.
	KeyframeAfter time.Duration
	// ViewerReseedAfter bounds how long a *viewer* that fell behind waits for a
	// keyframe. A viewer must not restart the camera, but it must not stay black
	// forever either: after this long the hub replays the cached GOP into that
	// viewer's queue, which is exactly what a reconnecting player would get.
	// Zero means 2 s; a negative value disables the reseed.
	ViewerReseedAfter time.Duration
	// ViewerKeyframeWait bounds how long a viewer may sit behind a drop waiting
	// for the keyframe that would let it rejoin. Without a bound a camera that
	// sends one IDR per session (MISS/CS2, measured in production) leaves the
	// consumer waiting for the rest of the session: no frames, no error, and an
	// HTTP response that stays open while the screen is black. Closing it turns
	// that silence into EOF, which every client reacts to - the browser player
	// by reconnecting, ffmpeg, HLS and RTSP forwarders by ending the stream.
	// Zero means 15 s; a negative value disables the bound.
	ViewerKeyframeWait time.Duration
	Backoff            []time.Duration
	// BackoffCap bounds the wait once the table above is exhausted. Without
	// it a camera that is simply unreachable (another network, powered off
	// for good) is dialled every 30 seconds forever.
	BackoffCap time.Duration
	Logger     *slog.Logger
	// Ctx is the lifetime of every upstream session. Without it the sessions
	// hang off context.Background() and only stop when their last subscriber
	// leaves; a subscriber that is never closed keeps the dial loop alive past
	// the shutdown budget. Nil means Background, which is the old behaviour.
	Ctx context.Context
}

// ErrTerminal marks an upstream error that cannot heal on its own: a camera
// that lives on another network, a URL that will never parse. The hub still
// retries, but at the cap and without repeating the same line in the log.
var ErrTerminal = errors.New("upstream cannot recover without a config change")

// ErrViewerStarved is why the hub closed a viewer: it fell behind a drop and no
// keyframe arrived within ViewerKeyframeWait, so it could never be given a
// frame again. The session treats it as a normal end - the client reconnects and
// is seeded from the cached GOP - but the reason has to be distinguishable from
// "the browser tab closed", because only one of them is a fault.
var ErrViewerStarved = errors.New("hub: viewer waited for a keyframe and got none")

// errVideoStalled is why the hub restarted a session whose audio kept arriving
// while the video stopped. Audio packets are not a picture: a camera can hold
// the stream open and send nothing decodable (KJ-R47-001).
var errVideoStalled = errors.New("hub: upstream video stalled")

// errNoFrames is why the hub restarted a session that never delivered any
// frame at all within its first-frame grace.
var errNoFrames = errors.New("hub: upstream produced no frames")

// errNoKeyframe is why the hub restarted a session whose recording consumer
// fell behind a drop and never received a keyframe.
var errNoKeyframe = errors.New("hub: no keyframe after a drop")

// lensStallError is why the hub restarted a shared multi-lens session: one
// lens stopped delivering video while the others kept going.
type lensStallError struct {
	lens    string
	attempt int
}

func (e *lensStallError) Error() string {
	return fmt.Sprintf("hub: lens video stalled: %s", e.lens)
}

// recoveryMaxAttempts bounds how many consecutive reconnects are tried before
// a stall episode is reported as recovery_failed. The hub keeps retrying at
// BackoffCap afterwards; it just stops calling it "recovering".
const recoveryMaxAttempts = 3

// backoffFor returns how long to wait before the given attempt. The table is
// used as written, then the last step is multiplied until BackoffCap: a
// transient hiccup retries in seconds, a dead camera settles into minutes.
func (o *Options) backoffFor(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	last := len(o.Backoff) - 1
	wait := o.Backoff[minInt(attempt-1, last)]
	if extra := attempt - 1 - last; extra > 0 {
		wait *= time.Duration(minInt(extra+1, 8))
		if o.BackoffCap > 0 && wait > o.BackoffCap {
			wait = o.BackoffCap
		}
	}
	return wait
}

func (o *Options) apply() {
	if o.QueueSize <= 0 {
		o.QueueSize = 256
	}
	if o.GOPMaxBytes <= 0 {
		o.GOPMaxBytes = 16 << 20
	}
	if o.StallAfter <= 0 {
		o.StallAfter = 10 * time.Second
	}
	if o.KeyframeAfter <= 0 {
		o.KeyframeAfter = 30 * time.Second
	}
	if o.ViewerReseedAfter == 0 {
		o.ViewerReseedAfter = 2 * time.Second
	}
	if o.ViewerKeyframeWait == 0 {
		o.ViewerKeyframeWait = 15 * time.Second
	}
	if len(o.Backoff) == 0 {
		o.Backoff = []time.Duration{
			200 * time.Millisecond, 500 * time.Millisecond, time.Second,
			2 * time.Second, 4 * time.Second, 8 * time.Second,
			16 * time.Second, 30 * time.Second,
		}
	}
	if o.BackoffCap <= 0 {
		o.BackoffCap = 2 * time.Minute
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
}

// Hub is the registry of camera sessions.
type Hub struct {
	opt     Options
	mu      sync.Mutex
	sources map[string]*source
	wg      sync.WaitGroup
}

// New creates a hub.
func New(opt Options) *Hub {
	opt.apply()
	return &Hub{opt: opt, sources: make(map[string]*source)}
}

type gopState struct {
	frames []media.Frame
	bytes  int
	// lastMS is when this lens last delivered a video frame in the current
	// generation. It is what lets the wall and the dashboard tell one dead
	// channel of a dual-lens camera from a dead camera (KJ-UI-R31-001).
	lastMS int64
	// codec is the codec of the cached frames. A camera asked for another
	// profile can switch from H.265 to H.264 mid-session; frames of both kinds
	// in one cache would hand a new viewer a keyframe its decoder cannot
	// continue, so the cache restarts on the next keyframe of the new codec.
	codec media.Codec
	// broken marks a codec switch without a key, or a gap at the byte ceiling.
	broken bool
}

type source struct {
	id   string
	open Opener
	hub  *Hub

	mu      sync.Mutex
	subs    map[*Subscriber]struct{}
	gops    map[string]*gopState
	gen     uint64
	running bool
	cancel  context.CancelFunc
	lastErr error

	lastFrame atomic.Int64 // unix nanos of the last dispatched frame
	// lastVideo is the last non-audio frame and lastAudio the last audio frame.
	// Video health is judged on lastVideo only: audio can keep arriving while
	// the picture is gone (KJ-R47-001).
	lastVideo      atomic.Int64
	lastAudio      atomic.Int64
	videoDelivered atomic.Bool // the current generation delivered a video frame
	// delivered says whether the current session has produced any frame at all.
	// lastFrame cannot answer that: it is seeded with the session start time so
	// the outage measurement has an origin, which made the stall watchdog treat
	// a session that was still waiting for its first keyframe as stalled. A
	// camera with a 10 s keyframe interval then reconnected forever, because the
	// watchdog fired at exactly the moment the first IDR was due.
	delivered atomic.Bool
	// prevLast is the last frame of the generation before the current one, and
	// downMS is the measured gap between it and this generation's first frame.
	// Reported once per generation; -1 means "not measured yet".
	prevLast atomic.Int64
	downMS   atomic.Int64
	lastKey  atomic.Int64 // unix nanos of the last keyframe dispatched
	genStart atomic.Int64 // unix nanos when the current upstream session opened
	firstMS  atomic.Int64 // milliseconds from genStart to the first frame
	// firstKeyMS is the same measurement for the first *keyframe*: a stream can
	// deliver frames while nothing is decodable, and only a keyframe lets a
	// consumer (or a segment) start.
	firstKeyMS atomic.Int64
	// lastReal is the last frame that was actually dispatched, never reset per
	// generation, and outageFrom is when the current outage chain began. downMS
	// only spans the last hop (from the previous generation), so an outage that
	// took six failed reconnects used to look like one that took seventy
	// seconds: every attempt reset the origin (KJ-R07-003).
	lastReal   atomic.Int64
	outageFrom atomic.Int64
	outageMS   atomic.Int64
	codec      atomic.Value // string: the codec of the frames actually arriving
	frames     atomic.Int64
	drops      atomic.Int64
	resets     atomic.Int64
	reconns    atomic.Int64
	// starved counts viewers the hub had to close because no keyframe came
	// within ViewerKeyframeWait. It is the difference between "nobody watched"
	// and "people watched and the camera sent them nothing".
	starved atomic.Int64

	// rec is the bounded recovery state shown by the health API while the hub
	// is reconnecting after a video stall. Guarded by mu.
	rec recoveryState
	// lensRecAttempts counts consecutive shared-session reconnects triggered
	// by one lens's video stall; reset when that lens delivers video again.
	lensRecAttempts map[string]int
	lensRecoverAt   map[string]int64
}

// recoveryState is the bounded, explainable recovery episode of one camera
// session: "" while healthy, "recovering" while reconnecting, "recovery_failed"
// after recoveryMaxAttempts consecutive failed attempts.
type recoveryState struct {
	stage       string // "", "recovering", "recovery_failed"
	reason      string // video_stalled, no_frames, lens_video_stalled, ...
	attempt     int
	startMS     int64
	recoveredMS int64
	shared      bool
	// lens is the single lens whose stall started this episode, or "" for a
	// camera-level episode (any video frame closes those).
	lens     string
	affected []string
}

// Register makes a camera known. Registering the same id twice replaces the
// opener, which is what a config reload needs.
func (h *Hub) Register(id string, open Opener) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.sources[id]; ok {
		s.mu.Lock()
		s.open = open
		s.mu.Unlock()
		return
	}
	h.sources[id] = &source{
		id:              id,
		open:            open,
		hub:             h,
		subs:            make(map[*Subscriber]struct{}),
		gops:            make(map[string]*gopState),
		lensRecAttempts: make(map[string]int),
		lensRecoverAt:   make(map[string]int64),
	}
}

// Unregister stops a camera session and disconnects its subscribers.
func (h *Hub) Unregister(id string) {
	h.mu.Lock()
	s, ok := h.sources[id]
	delete(h.sources, id)
	h.mu.Unlock()
	if ok {
		s.shutdown(errors.New("hub: camera unregistered"))
	}
}

// IDs returns the registered camera ids.
func (h *Hub) IDs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.sources))
	for id := range h.sources {
		out = append(out, id)
	}
	return out
}

// Kind says what a subscriber feeds, which decides who may restart the camera.
//
// A viewer is a display consumer: it is created per HTTP request, dies with it,
// and can always be recreated. A stall there is that viewer's problem, not the
// camera's. A record consumer is the recording and inference path: if it is
// starved, the camera is effectively not recording, and only a new upstream
// session can produce the keyframe it needs.
type Kind string

const (
	// KindRecord is the recording/AI path. Its starvation may restart the
	// upstream session.
	KindRecord Kind = "record"
	// KindViewer is live/HLS/RTSP/WHEP playback. Its starvation must never
	// restart the upstream: a slow phone watching the yard would otherwise
	// punch a hole in every recording of that camera.
	KindViewer Kind = "viewer"
)

// Subscribe attaches a recorder-grade consumer, starting the upstream if this
// is the first one. Pass lens ids to receive only those lenses; nil receives
// every lens of the camera. The cached GOP of each selected lens is replayed
// first, so the consumer sees a keyframe immediately instead of waiting for the
// next IDR.
//
// This is the default because the recording path must not silently lose the
// keyframe watchdog if a call site forgets to declare itself. Display consumers
// call SubscribeViewer instead.
func (h *Hub) Subscribe(id string, lenses ...string) (*Subscriber, error) {
	return h.subscribe(KindRecord, false, id, lenses...)
}

// SubscribeViewer attaches a display consumer. The difference is behavioural,
// not cosmetic: a viewer that falls behind may wait for a keyframe forever
// without the hub restarting the upstream session on its behalf.
func (h *Hub) SubscribeViewer(id string, lenses ...string) (*Subscriber, error) {
	return h.subscribe(KindViewer, false, id, lenses...)
}

// SubscribeViewerNoReseed attaches a viewer that must not be rewound. Use it
// for any consumer that hands frames to a decoder that keeps running: the hub's
// cached GOP replay restarts the stream in the past, which a stateful decoder
// cannot accept, so such a consumer waits for the next keyframe instead.
func (h *Hub) SubscribeViewerNoReseed(id string, lenses ...string) (*Subscriber, error) {
	return h.subscribe(KindViewer, true, id, lenses...)
}

func (h *Hub) subscribe(kind Kind, noReseed bool, id string, lenses ...string) (*Subscriber, error) {
	h.mu.Lock()
	s, ok := h.sources[id]
	if !ok {
		h.mu.Unlock()
		return nil, errors.New("hub: unknown camera " + id)
	}
	// Pin this source until registration; shutdown must see this subscriber.
	s.mu.Lock()
	h.mu.Unlock()

	sub := &Subscriber{
		src:      s,
		ch:       make(chan Event, h.opt.QueueSize),
		done:     make(chan struct{}),
		kind:     kind,
		noReseed: noReseed,
		allow:    make(map[string]bool, len(lenses)),
	}
	for _, l := range lenses {
		if l != "" {
			sub.allow[l] = true
		}
	}

	gen := s.gen
	for lens, st := range s.gops {
		if len(sub.allow) > 0 && !sub.allow[lens] {
			continue
		}
		for _, f := range st.frames {
			if !sub.offer(Event{Frame: f, Gen: gen}) {
				break
			}
		}
	}
	s.subs[sub] = struct{}{}
	if !s.running {
		s.startLocked()
	}
	s.mu.Unlock()
	return sub, nil
}

// Stats is a point-in-time snapshot of one camera session.
type Stats struct {
	ID         string   `json:"id"`
	Running    bool     `json:"running"`
	Subs       int      `json:"subs"`
	Generation uint64   `json:"generation"`
	GOPBytes   int      `json:"gop_bytes"`
	Lenses     []string `json:"lenses"`
	// LensLastFrameMS is the last video frame of each lens in the current
	// generation (unix ms). A camera can be running and still have one dead
	// channel; Lenses alone only says which lenses have a cached GOP.
	LensLastFrameMS map[string]int64 `json:"lens_last_frame_ms,omitempty"`
	Frames          int64            `json:"frames"`
	Drops           int64            `json:"drops"`
	Resets          int64            `json:"resets"`
	Reconnects      int64            `json:"reconnects"`
	LastError       string           `json:"last_error,omitempty"`

	// RecordSubs + Viewers split Subs by what the consumer feeds. Only a
	// record consumer may trigger an upstream reconnect, so the two numbers
	// answer different questions: "is recording attended?" and "is someone
	// watching right now?".
	RecordSubs int `json:"record_subs"`
	Viewers    int `json:"viewers"`
	// ViewersStalled counts viewers waiting for a keyframe they never get, and
	// ViewerWaitMS is how long the worst one has waited. Neither affects the
	// session; they exist so a frozen preview is not diagnosed as a camera bug.
	ViewersStalled int   `json:"viewers_stalled"`
	ViewerWaitMS   int64 `json:"viewer_wait_ms"`
	// ViewersExpired counts viewers closed by the hub because they waited for a
	// keyframe past ViewerKeyframeWait. A non-zero value with a healthy camera
	// means the stream stopped producing random access points.
	ViewersExpired int64 `json:"viewers_expired"`
	// ViewerSubDrops is the sum of Subscriber.Drops() over the viewer
	// subscribers: frames the hub discarded because a viewer queue was full.
	// The live loop absorbs back-pressure before that (sink.try + skip), so a
	// rising value points at a viewer sitting in a blocking wait or at a client
	// that stopped reading (Round 73, KJ-R73-002).
	ViewerSubDrops int64 `json:"viewer_sub_drops"`

	// Timestamps are wall clock milliseconds; FirstFrameMS is a duration.
	LastFrameMS  int64 `json:"last_frame_ms"`
	LastKeyMS    int64 `json:"last_key_ms"`
	GenStartMS   int64 `json:"gen_start_ms"`
	FirstFrameMS int64 `json:"first_frame_ms"`
	// FirstKeyMS is how long this generation took to produce a decodable
	// keyframe; -1 means none yet. A stream can deliver frames and still be
	// unusable, so this is the number that answers "is the picture back?".
	FirstKeyMS int64 `json:"first_key_ms"`
	// DownMS is the measured outage that preceded this generation: the gap
	// between the previous session's last frame and this one's first. It is -1
	// until measured, which is the case for the first generation after start.
	DownMS int64 `json:"down_ms"`
	// OutageMS is the length of the whole outage chain that ended when this
	// generation delivered its first frame. DownMS only covers the last hop, so
	// an incident that took six reconnects showed as one seventy-second gap;
	// this is the number to compare with a recording gap. -1 until measured.
	OutageMS int64  `json:"outage_ms"`
	Stalled  bool   `json:"stalled"`
	Codec    string `json:"codec,omitempty"`

	// Video and audio heartbeats are tracked apart: audio arriving is not a
	// picture, and a camera whose video encoder died can keep the session open
	// and send audio forever (KJ-R47-001). LastFrameMS/Stalled keep their
	// names for old readers but are now video-based.
	LastVideoMS  int64 `json:"last_video_ms"`
	LastAudioMS  int64 `json:"last_audio_ms"`
	VideoAgeMS   int64 `json:"video_age_ms"`
	AudioAgeMS   int64 `json:"audio_age_ms"`
	VideoStalled bool  `json:"video_stalled"`
	AudioActive  bool  `json:"audio_active"`
	// LensVideoStalled marks lenses of a shared session whose own video is
	// stale while the session still delivers video for another lens.
	LensVideoStalled map[string]bool `json:"lens_video_stalled,omitempty"`
	// Recovery fields describe the bounded reconnect episode after a stall:
	// "" while healthy, "recovering", "recovery_failed" after
	// recoveryMaxAttempts consecutive failed attempts.
	RecoveryStage          string   `json:"recovery_stage,omitempty"`
	RecoveryReason         string   `json:"recovery_reason,omitempty"`
	RecoveryAttempt        int      `json:"recovery_attempt,omitempty"`
	RecoveryStartMS        int64    `json:"recovery_start_ms,omitempty"`
	RecoveredAtMS          int64    `json:"recovered_at_ms,omitempty"`
	RecoveryShared         bool     `json:"recovery_shared,omitempty"`
	RecoveryAffectedLenses []string `json:"recovery_affected_lenses,omitempty"`
}

// Stats reports every registered camera.
func (h *Hub) Stats() []Stats {
	h.mu.Lock()
	srcs := make([]*source, 0, len(h.sources))
	for _, s := range h.sources {
		srcs = append(srcs, s)
	}
	h.mu.Unlock()

	out := make([]Stats, 0, len(srcs))
	stall := h.opt.StallAfter
	now := time.Now()
	nowMS := now.UnixMilli()
	for _, s := range srcs {
		s.mu.Lock()
		st := Stats{ID: s.id, Running: s.running, Subs: len(s.subs), Generation: s.gen}
		recordSubs := 0
		var viewerDrops int64
		for sub := range s.subs {
			if sub.kind == KindRecord {
				recordSubs++
				continue
			}
			viewerDrops += sub.Drops()
		}
		st.RecordSubs = recordSubs
		st.Viewers = len(s.subs) - recordSubs
		st.ViewerSubDrops = viewerDrops
		genMS := s.genStart.Load() / int64(time.Millisecond)
		videoDelivered := s.videoDelivered.Load()
		var lensStalled map[string]bool
		for lens, g := range s.gops {
			st.Lenses = append(st.Lenses, lens)
			st.GOPBytes += g.bytes
			if g.lastMS > 0 {
				if st.LensLastFrameMS == nil {
					st.LensLastFrameMS = make(map[string]int64, len(s.gops))
				}
				st.LensLastFrameMS[lens] = g.lastMS
				if st.Running && nowMS-g.lastMS > stall.Milliseconds() {
					if lensStalled == nil {
						lensStalled = make(map[string]bool, len(s.gops))
					}
					lensStalled[lens] = true
				}
			} else if st.Running && videoDelivered && genMS > 0 && nowMS-genMS > stall.Milliseconds() {
				if lensStalled == nil {
					lensStalled = make(map[string]bool, len(s.gops))
				}
				lensStalled[lens] = true
			}
		}
		if len(lensStalled) > 0 {
			st.LensVideoStalled = lensStalled
		}
		if s.lastErr != nil {
			st.LastError = s.lastErr.Error()
		}
		st.RecoveryStage = s.rec.stage
		st.RecoveryReason = s.rec.reason
		st.RecoveryAttempt = s.rec.attempt
		st.RecoveryStartMS = s.rec.startMS
		st.RecoveredAtMS = s.rec.recoveredMS
		st.RecoveryShared = s.rec.shared
		if len(s.rec.affected) > 0 {
			st.RecoveryAffectedLenses = append([]string(nil), s.rec.affected...)
		}
		s.mu.Unlock()
		var wait time.Duration
		st.ViewersStalled, wait = s.stalledViewers()
		st.ViewerWaitMS = int64(wait / time.Millisecond)
		st.Frames = s.frames.Load()
		st.Drops = s.drops.Load()
		st.Resets = s.resets.Load()
		st.Reconnects = s.reconns.Load()
		st.ViewersExpired = s.starved.Load()
		st.LastVideoMS = s.lastVideo.Load() / int64(time.Millisecond)
		st.LastFrameMS = st.LastVideoMS // video only: audio never refreshes the picture clock
		st.LastAudioMS = s.lastAudio.Load() / int64(time.Millisecond)
		st.LastKeyMS = s.lastKey.Load() / int64(time.Millisecond)
		st.GenStartMS = s.genStart.Load() / int64(time.Millisecond)
		st.FirstFrameMS = s.firstMS.Load()
		st.FirstKeyMS = s.firstKeyMS.Load()
		if st.FirstKeyMS == 0 {
			st.FirstKeyMS = -1
		}
		st.DownMS = s.downMS.Load()
		st.OutageMS = s.outageMS.Load()
		if st.OutageMS == 0 {
			st.OutageMS = -1
		}
		if c, ok := s.codec.Load().(string); ok {
			st.Codec = c
		}
		if st.LastVideoMS > 0 {
			st.VideoAgeMS = nowMS - st.LastVideoMS
			if st.VideoAgeMS < 0 {
				st.VideoAgeMS = 0
			}
		}
		if st.LastAudioMS > 0 {
			st.AudioAgeMS = nowMS - st.LastAudioMS
			if st.AudioAgeMS < 0 {
				st.AudioAgeMS = 0
			}
		}
		st.AudioActive = st.Running && st.LastAudioMS > 0 &&
			time.Duration(st.AudioAgeMS)*time.Millisecond <= stall
		// Video health is judged on video frames only (KJ-R47-001). A session
		// that has delivered video goes stale when that video is older than
		// StallAfter; a session that has only sent audio since it opened is
		// stalled once the first-video budget has passed.
		if st.Running {
			if videoDelivered {
				st.VideoStalled = st.LastVideoMS > 0 &&
					time.Duration(st.VideoAgeMS)*time.Millisecond > stall
			} else {
				st.VideoStalled = genMS > 0 && nowMS-genMS > stall.Milliseconds()
			}
		}
		st.Stalled = st.VideoStalled
		out = append(out, st)
	}
	return out
}

// Close stops every session.
func (h *Hub) Close() {
	h.mu.Lock()
	srcs := make([]*source, 0, len(h.sources))
	for _, s := range h.sources {
		srcs = append(srcs, s)
	}
	h.sources = make(map[string]*source)
	h.mu.Unlock()
	for _, s := range srcs {
		s.shutdown(errors.New("hub: closed"))
	}
	h.wg.Wait()
}

// ---- source internals ----

func (s *source) startLocked() {
	s.running = true
	base := s.hub.opt.Ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	s.cancel = cancel
	s.hub.wg.Add(1)
	go s.run(ctx)
}

func (s *source) shutdown(err error) {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	subs := make([]*Subscriber, 0, len(s.subs))
	for sub := range s.subs {
		subs = append(subs, sub)
	}
	s.subs = make(map[*Subscriber]struct{})
	s.gops = make(map[string]*gopState)
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	for _, sub := range subs {
		sub.closeWith(err)
	}
}

func (s *source) run(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		// The last viewer may have cancelled this session while its RTSP
		// replacement was subscribing. That subscriber saw running=true;
		// hand it a live source once the old upstream has finished closing.
		restart := s.cancel == nil && len(s.subs) > 0
		s.running = false
		s.cancel = nil
		s.rec = recoveryState{}
		if restart && (s.hub.opt.Ctx == nil || s.hub.opt.Ctx.Err() == nil) {
			s.startLocked()
		}
		s.mu.Unlock()
		s.hub.wg.Done()
	}()

	attempt := 0
	for {
		if ctx.Err() != nil {
			return
		}

		s.mu.Lock()
		open := s.open
		active := len(s.subs) > 0
		s.mu.Unlock()
		if !active || open == nil {
			return
		}

		up, err := open()
		opened := err == nil
		if err == nil {
			s.mu.Lock()
			if len(s.subs) == 0 {
				s.mu.Unlock()
				_ = up.Close()
				return
			}
			s.gen++
			gen := s.gen
			s.gops = make(map[string]*gopState)
			s.mu.Unlock()
			s.resets.Add(1)
			// Remember when the previous generation last delivered a frame
			// before overwriting it: the difference to the next first frame is
			// the real outage, measured on the monotonic side by Go's clock and
			// not inferred from a byte counter.
			if last := s.lastFrame.Load(); last > 0 {
				s.prevLast.Store(last)
			}
			// The outage chain starts at the last frame that actually reached a
			// consumer. A failed attempt must not move that origin forward, so
			// only the first generation of a chain records it.
			if lastReal := s.lastReal.Load(); lastReal > 0 && s.outageFrom.Load() == 0 {
				s.outageFrom.Store(lastReal)
			}
			s.downMS.Store(-1)
			s.lastFrame.Store(time.Now().UnixNano())
			s.delivered.Store(false)
			s.videoDelivered.Store(false)
			s.genStart.Store(time.Now().UnixNano())
			s.firstMS.Store(0)
			s.firstKeyMS.Store(0)
			s.broadcastReset(gen)

			err = s.pump(ctx, up)
			_ = up.Close()
		}

		if ctx.Err() != nil {
			return
		}

		if opened && s.videoDelivered.Load() {
			// The session delivered video: restart the escalation. A session
			// that only delivered audio does not count as healthy — audio
			// heartbeats are what kept a dead video encoder reconnecting
			// forever in the old accounting (KJ-R47-001).
			attempt = 0
		}
		attempt++
		s.reconns.Add(1)
		s.mu.Lock()
		s.lastErr = err
		s.mu.Unlock()
		s.noteRecovery(err, attempt)
		wait := s.hub.opt.backoffFor(attempt)
		if errors.Is(err, ErrTerminal) {
			// Nothing changes until the config does, so hammering it every
			// second only writes the same sentence to the log. Keep a slow
			// retry so a fixed address is picked up without a restart.
			wait = s.hub.opt.BackoffCap
			if wait < 30*time.Second {
				wait = 30 * time.Second
			}
			if attempt == 1 {
				// One line so the cause is in the log; the rest would repeat
				// the same sentence every two minutes.
				s.hub.opt.Logger.Warn("upstream needs a config change",
					"camera", s.id, "err", errString(err))
			} else {
				s.hub.opt.Logger.Debug("upstream needs a config change",
					"camera", s.id, "err", errString(err))
			}
		} else {
			if s.recoveryFailed() {
				// Bounded recovery: after recoveryMaxAttempts consecutive failed
				// attempts the episode is reported as recovery_failed and the hub
				// waits the full cap before trying again, so a dead camera does
				// not spin and the page does not keep saying "recovering".
				if wait < s.hub.opt.BackoffCap {
					wait = s.hub.opt.BackoffCap
				}
			}
			s.hub.opt.Logger.Warn("upstream ended",
				"camera", s.id, "err", errString(err), "attempt", attempt)
		}
		if !sleepCtx(ctx, wait) {
			return
		}
	}
}

// pump runs one upstream session and enforces the stall watchdog.
func (s *source) pump(ctx context.Context, up Upstream) error {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- up.Run(sctx, s.dispatch)
	}()

	stall := s.hub.opt.StallAfter
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	started := time.Now()

	for {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			cancel()
			<-done
			return ctx.Err()
		case <-tick.C:
			now := time.Now()
			if !s.delivered.Load() {
				// Nothing has arrived yet: this session may still be waiting for
				// its first keyframe, which for a long-GOP camera is longer than
				// the mid-stream stall threshold. Give the handshake its own,
				// longer budget instead of reconnecting in a loop.
				if now.Sub(started) > 3*stall {
					s.hub.opt.Logger.Warn("no frames since connect, forcing reconnect",
						"camera", s.id, "waited", now.Sub(started).String())
					cancel()
					<-done
					return errNoFrames
				}
				continue
			}
			if !s.videoDelivered.Load() {
				// Audio is arriving but this session has not delivered a video
				// frame yet. Audio is not a picture: after the stall budget this
				// is a video stall, not a healthy stream (KJ-R47-001).
				if now.Sub(started) > stall {
					s.hub.opt.Logger.Warn("audio arriving but no video since connect, forcing reconnect",
						"camera", s.id, "waited", now.Sub(started).String(),
						"audio_age_ms", ageMS(now, s.lastAudio.Load()))
					cancel()
					<-done
					return errVideoStalled
				}
			} else if last := s.lastVideo.Load(); last > 0 && now.Sub(time.Unix(0, last)) > stall {
				s.hub.opt.Logger.Warn("video stalled, forcing reconnect",
					"camera", s.id, "video_age_ms", now.Sub(time.Unix(0, last)).Milliseconds(),
					"audio_age_ms", ageMS(now, s.lastAudio.Load()), "stall", stall.String())
				cancel()
				<-done
				return errVideoStalled
			}
			// One lens of a shared multi-lens session can lose its video while
			// the others keep going. Restart the shared session only after the
			// lens has been stale for 2*stall, only when a recording consumer
			// wants that lens, and at most recoveryMaxAttempts times before a
			// cooldown (KJ-R47-001).
			if lens, age, ok := s.lensVideoStalled(now, stall); ok {
				if n := s.beginLensRecovery(lens, now); n > 0 {
					s.hub.opt.Logger.Warn("lens video stalled in a shared session, forcing reconnect",
						"camera", s.id, "lens", lens, "video_age_ms", age.Milliseconds(),
						"attempt", n, "shared", true)
					cancel()
					<-done
					return &lensStallError{lens: lens, attempt: n}
				}
			}
			// Frames are arriving, but a consumer that dropped one mid-GOP is
			// waiting for a keyframe the camera may never send on its own.
			// Restarting the session is the only way to get one.
			if wait, drops := s.starvedKeyframe(); wait > s.hub.opt.KeyframeAfter {
				s.hub.opt.Logger.Warn("no keyframe since a consumer fell behind, forcing reconnect",
					"camera", s.id, "waited", wait.String(), "drops", drops)
				cancel()
				<-done
				return errNoKeyframe
			}
			// A viewer may not restart the camera, but it must not stay black
			// either: replay the cached GOP into the ones that fell behind.
			if n, dropped, expired := s.reseedStalledViewers(s.hub.opt.ViewerReseedAfter); n > 0 || dropped > 0 {
				s.hub.opt.Logger.Info("viewer recovered from the cached GOP",
					"camera", s.id, "reseeded", n, "dropped", dropped, "expired", expired)
			}
		}
	}
}

// starvedKeyframe returns how long the worst-off recording consumer has been
// waiting for a keyframe, and how many frames it has dropped. A consumer is
// only put in that state by a drop in the middle of a GOP; the camera is not
// obliged to send another IDR, so the wait has to be bounded from this side.
//
// Viewers are deliberately excluded. They are one HTTP request each and can be
// recreated at will; letting one slow phone restart the camera would trade a
// stalled preview for a gap in the recording, which is the wrong way round.
func (s *source) starvedKeyframe() (wait time.Duration, drops int64) {
	s.mu.Lock()
	subs := make([]*Subscriber, 0, len(s.subs))
	for sub := range s.subs {
		subs = append(subs, sub)
	}
	s.mu.Unlock()

	now := time.Now()
	for _, sub := range subs {
		if sub.kind != KindRecord {
			continue
		}
		at := sub.behindSince.Load()
		if at == 0 {
			continue
		}
		if d := now.Sub(time.Unix(0, at)); d > wait {
			wait, drops = d, sub.Drops()
		}
	}
	return wait, drops
}

// stalledViewers reports how many viewers are currently waiting for a keyframe
// and how long the worst one has waited. Nothing acts on this: it exists so a
// stalled preview is visible without being mistaken for a camera fault.
func (s *source) stalledViewers() (count int, worst time.Duration) {
	s.mu.Lock()
	subs := make([]*Subscriber, 0, len(s.subs))
	for sub := range s.subs {
		subs = append(subs, sub)
	}
	s.mu.Unlock()

	now := time.Now()
	for _, sub := range subs {
		if sub.kind != KindViewer {
			continue
		}
		at := sub.behindSince.Load()
		if at == 0 {
			continue
		}
		count++
		if d := now.Sub(time.Unix(0, at)); d > worst {
			worst = d
		}
	}
	return count, worst
}

// reseedStalledViewers hands a viewer that dropped a frame the cached GOP
// instead of a keyframe the camera may not send for hours. It is the local
// equivalent of what a reconnecting player gets, and it never touches the
// camera session: a stalled preview must not cost a recording gap.
//
// Returns how many viewers were reseeded, how many had to be dropped because
// the cached GOP does not fit their queue (a partial GOP is worse than a
// reconnect, which seeds the subscriber from the same cache), and how many were
// closed because no keyframe arrived inside ViewerKeyframeWait.
func (s *source) reseedStalledViewers(after time.Duration) (int, int, int) {
	wait := s.hub.opt.ViewerKeyframeWait
	if after <= 0 && wait <= 0 {
		return 0, 0, 0
	}
	now := time.Now()
	var doomed, starved []*Subscriber
	reseeded := 0

	s.mu.Lock()
	for sub := range s.subs {
		if sub.kind != KindViewer {
			continue
		}
		at := sub.behindSince.Load()
		if at == 0 {
			continue
		}
		waited := now.Sub(time.Unix(0, at))
		// No keyframe inside the bound means this consumer is not going to get
		// anything it can decode: MISS/CS2 cameras send one IDR per session, so
		// "wait for the next keyframe" can mean "wait until the session dies".
		// Closing turns that silence into EOF, the only signal every client
		// understands - the browser player reconnects, ffmpeg and the RTSP/HLS
		// forwarders end the stream - and the reconnect is seeded from the
		// cached GOP, so the next attempt starts on a keyframe.
		if wait > 0 && waited >= wait {
			starved = append(starved, sub)
			continue
		}
		if sub.noReseed {
			// This consumer feeds a decoder that has already seen part of the
			// stream. Replaying the cached GOP would move it backwards in time,
			// which ffmpeg answers with "Duplicate POC in a sequence" and
			// "Could not find ref" - the replay cannot recover it, so it waits
			// for the next keyframe and the player reconnects.
			continue
		}
		if waited < after {
			continue
		}
		// Never read Events here: a consumer could receive the matching key
		// after we removed its reset. All producers hold s.mu, so a reader
		// can only increase the space observed before a complete replay.
		scoped := len(sub.lost) != 0
		ok := true
		keys := 0
		for lens, st := range s.gops {
			if !sub.wants(lens) || scoped && sub.lost[lens] == 0 {
				continue // do not replay or charge capacity for a healthy sibling
			}
			if st.broken || len(st.frames) == 0 || !st.frames[0].Keyframe {
				continue
			}
			if len(st.frames) > cap(sub.ch) {
				ok = false // even an empty queue cannot hold this GOP
				break
			}
			need := len(st.frames)
			if sub.hasReset("") {
				need++
			}
			if sub.hasReset(lens) {
				need++
			}
			free := cap(sub.ch) - len(sub.ch)
			if need > free {
				// If only the GOP fits (e.g. a single slot), allow the reader
				// to take the boundary first. No video until a later attempt.
				if need > cap(sub.ch) && free == cap(sub.ch) {
					sub.flushResets(lens)
				}
				continue
			}
			for _, f := range st.frames {
				if f.Keyframe {
					keys++
				}
				if !sub.offer(Event{Frame: f, Gen: s.gen}) {
					ok = false
					break
				}
			}
			if !ok {
				break
			}
		}
		// A cache that holds no keyframe is not a recovery: the ceiling can
		// reject even the keyframe itself, and a codec switch empties it. Sending
		// what is there would hand the decoder mid-GOP pictures it cannot use and
		// then clear the flag, so the viewer would be marked healthy while the
		// screen stays broken until the next IDR. Leave it waiting instead;
		// viewers_stalled is where that state is visible.
		if !ok {
			doomed = append(doomed, sub)
		} else if keys > 0 && !sub.behind.Load() {
			reseeded++
		}
	}
	s.mu.Unlock()

	// Close outside the lock: closeWith takes it again to unlink the subscriber.
	for _, sub := range doomed {
		sub.Close()
	}
	if len(starved) > 0 {
		s.starved.Add(int64(len(starved)))
		s.hub.opt.Logger.Info("viewer closed, no keyframe within the bound",
			"camera", s.id, "viewers", len(starved), "waited", wait.String())
	}
	for _, sub := range starved {
		sub.closeWith(ErrViewerStarved)
	}
	return reseeded, len(doomed), len(starved)
}

func (s *source) broadcastReset(gen uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sub := range s.subs {
		sub.offer(Event{Gen: gen, Reset: true})
	}
}

// noteRecovery records the bounded recovery episode after a session ended.
func (s *source) noteRecovery(err error, attempt int) {
	nowMS := time.Now().UnixMilli()
	stage := "recovering"
	reason := "upstream_ended"
	recAttempt := attempt
	lens := ""
	var affected []string
	var ls *lensStallError
	switch {
	case errors.As(err, &ls):
		reason = "lens_video_stalled"
		recAttempt = ls.attempt
		lens = ls.lens
		affected = []string{ls.lens}
	case errors.Is(err, errVideoStalled):
		reason = "video_stalled"
	case errors.Is(err, errNoFrames):
		reason = "no_frames"
	case errors.Is(err, errNoKeyframe):
		reason = "no_keyframe_after_drop"
	case errors.Is(err, ErrTerminal):
		reason = "terminal"
		stage = "recovery_failed"
	}
	if stage == "recovering" && recAttempt >= recoveryMaxAttempts {
		stage = "recovery_failed"
	}
	s.mu.Lock()
	if s.rec.startMS == 0 {
		s.rec.startMS = nowMS
	}
	if affected == nil {
		affected = make([]string, 0, len(s.gops))
		for lens := range s.gops {
			affected = append(affected, lens)
		}
		sort.Strings(affected)
	}
	s.rec.stage = stage
	s.rec.reason = reason
	s.rec.attempt = recAttempt
	s.rec.shared = len(s.gops) > 1
	s.rec.lens = lens
	s.rec.affected = affected
	s.mu.Unlock()
}

func (s *source) recoveryFailed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rec.stage == "recovery_failed"
}

// lensVideoStalled finds the worst record-subscribed lens whose video has
// been stale for more than 2*stall while the session itself is delivering.
func (s *source) lensVideoStalled(now time.Time, stall time.Duration) (lens string, age time.Duration, ok bool) {
	threshold := (2 * stall).Milliseconds()
	nowMS := now.UnixMilli()
	genMS := s.genStart.Load() / int64(time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.gops) < 2 {
		return "", 0, false
	}
	var worst int64
	for id, g := range s.gops {
		if !s.lensWantedLocked(id) {
			continue
		}
		last := g.lastMS
		if last == 0 {
			// The lens has not delivered video in this generation: count from
			// the session start, not from zero.
			last = genMS
		}
		if last == 0 {
			continue
		}
		if a := nowMS - last; a > threshold && a > worst {
			worst = a
			lens = id
		}
	}
	if lens == "" {
		return "", 0, false
	}
	return lens, time.Duration(worst) * time.Millisecond, true
}

func (s *source) lensWanted(lens string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lensWantedLocked(lens)
}

func (s *source) lensWantedLocked(lens string) bool {
	for sub := range s.subs {
		if sub.kind == KindRecord && sub.wants(lens) {
			return true
		}
	}
	return false
}

// beginLensRecovery counts one shared-session reconnect for a stalled lens.
// Returns 0 during cooldown or if the recording subscriber has left.
func (s *source) beginLensRecovery(lens string, now time.Time) int {
	nowMS := now.UnixMilli()
	cooldown := s.hub.opt.BackoffCap
	if cooldown <= 0 {
		cooldown = 2 * time.Minute
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The last recording consumer may have left since selection. Check
	// under the same lock that commits the recovery attempt.
	if !s.lensWantedLocked(lens) {
		return 0
	}
	if s.lensRecAttempts == nil {
		s.lensRecAttempts = make(map[string]int)
	}
	if s.lensRecoverAt == nil {
		s.lensRecoverAt = make(map[string]int64)
	}
	n := s.lensRecAttempts[lens]
	if n >= recoveryMaxAttempts {
		if nowMS-s.lensRecoverAt[lens] < cooldown.Milliseconds() {
			return 0
		}
		n = 0
	}
	n++
	s.lensRecAttempts[lens] = n
	s.lensRecoverAt[lens] = nowMS
	return n
}

func ageMS(now time.Time, ns int64) int64 {
	if ns <= 0 {
		return -1
	}
	return now.Sub(time.Unix(0, ns)).Milliseconds()
}

func (s *source) dispatch(f media.Frame) {
	s.frames.Add(1)
	now := time.Now().UnixNano()
	s.lastFrame.Store(now)
	s.delivered.Store(true)
	if f.Audio {
		s.lastAudio.Store(now)
	} else {
		s.lastVideo.Store(now)
		s.videoDelivered.Store(true)
	}
	if f.Keyframe {
		s.lastKey.Store(now)
		if start := s.genStart.Load(); start > 0 {
			ms := (now - start) / int64(time.Millisecond)
			if s.firstKeyMS.CompareAndSwap(0, ms) && s.firstMS.Load() > 0 {
				// Frames were arriving but nothing was decodable until now: that
				// gap is the difference between "the link is back" and "the
				// picture is back", so it gets its own line.
				s.hub.opt.Logger.Info("media keyframe",
					"camera", s.id, "gen", s.gen, "first_key_ms", ms)
			}
		}
	}
	if c := f.Codec.String(); c != "" {
		s.codec.Store(c)
	}
	// How long this session took to produce its first frame. Recorded once per
	// generation, which is what "first frame latency" means for an upstream.
	if start := s.genStart.Load(); start > 0 && s.firstMS.Load() == 0 {
		if s.firstMS.CompareAndSwap(0, (now-start)/int64(time.Millisecond)) {
			// The whole outage chain, not just this hop: six failed reconnects
			// still belong to one incident, and the operator needs the length of
			// the incident (KJ-R07-003).
			if from := s.outageFrom.Load(); from > 0 {
				outage := (now - from) / int64(time.Millisecond)
				s.outageMS.Store(outage)
				s.outageFrom.Store(0)
			}
			s.lastReal.Store(now)
			// One line per reconnect, with the numbers that matter and nothing
			// to infer: how long the stream was gone, how long the new session
			// took to produce its first frame.
			if prev := s.prevLast.Load(); prev > 0 {
				down := (start - prev) / int64(time.Millisecond)
				s.downMS.Store(down)
				key := s.firstKeyMS.Load()
				if key == 0 {
					key = -1 // no keyframe yet; the "media keyframe" line follows
				}
				s.hub.opt.Logger.Info("media recovered",
					"camera", s.id, "gen", s.gen,
					"down_ms", down, "outage_ms", s.outageMS.Load(),
					"first_frame_ms", (now-start)/int64(time.Millisecond),
					"first_key_ms", key)
			}
		}
	} else {
		s.lastReal.Store(now)
	}

	lensID := f.Lens
	if lensID == "" {
		lensID = s.id
		f.Lens = lensID
	}

	recovered := false
	recAttempt := 0
	var recMS int64
	s.mu.Lock()
	g := s.gops[lensID]
	if g == nil {
		g = &gopState{}
		s.gops[lensID] = g
	}
	changed := false
	if !f.Audio && f.Keyframe {
		g.frames = g.frames[:0]
		g.bytes = 0
		g.broken = false
	}
	if !f.Audio && g.codec != 0 && g.codec != f.Codec {
		// New codec, old keyframe: nothing in the cache can be continued.
		g.frames = g.frames[:0]
		g.bytes = 0
		g.broken = !f.Keyframe
		changed = true
	}
	if !f.Audio {
		g.codec = f.Codec
		g.lastMS = time.Now().UnixMilli()
		if s.lensRecAttempts[lensID] > 0 {
			s.lensRecAttempts[lensID] = 0
		}
		if s.rec.stage != "" && (s.rec.lens == "" || s.rec.lens == lensID) {
			// The picture is back for this lens: close the recovery episode and
			// remember when, so the page can say "recovered" instead of
			// "recovering" until the next poll forever.
			recovered = true
			recAttempt = s.rec.attempt
			if s.rec.startMS > 0 {
				recMS = time.Now().UnixMilli() - s.rec.startMS
			}
			s.rec.stage = ""
			s.rec.startMS = 0
			s.rec.attempt = 0
			s.rec.shared = false
			s.rec.lens = ""
			s.rec.affected = nil
			s.rec.recoveredMS = time.Now().UnixMilli()
		}
	}
	// The GOP cache exists so a subscriber that joins mid-stream can start on a
	// keyframe. Audio packets have no such role, and keeping them would push
	// video frames out of the byte budget.
	if !f.Audio && !g.broken {
		if g.bytes+len(f.Data) <= s.hub.opt.GOPMaxBytes {
			g.frames = append(g.frames, f)
			g.bytes += len(f.Data)
		} else {
			// In particular, never cache deltas after an oversized key.
			g.broken = true
		}
	}
	gen := s.gen
	// Cache update, boundary and nonblocking offers share the same lock
	// with initial replay and reseed. Neither can overtake the marker.
	if changed {
		s.resets.Add(1)
	}
	for sub := range s.subs {
		if !sub.wants(lensID) {
			continue
		}
		if changed {
			sub.offer(Event{Gen: gen, Reset: true, Frame: media.Frame{Lens: lensID, Codec: f.Codec}})
		}
		if !sub.offer(Event{Frame: f, Gen: gen}) {
			s.drops.Add(1)
		}
	}
	s.mu.Unlock()

	if recovered {
		s.hub.opt.Logger.Info("video recovered",
			"camera", s.id, "gen", gen, "lens", lensID,
			"attempts", recAttempt, "recovery_ms", recMS)
	}
}

// ---- subscriber ----

// Subscriber is a consumer's view of a camera session.
type Subscriber struct {
	src   *source
	ch    chan Event
	done  chan struct{}
	kind  Kind
	allow map[string]bool
	drops atomic.Int64
	// Delivery state is owned by source.mu. Waiting for an initial key is
	// normal; only actual queue loss may arm the starvation watchdog.
	deliveryGen uint64
	pending     map[string]media.Codec // empty lens = camera reopen
	ready       map[string]bool        // key enqueued since the last boundary
	lost        map[string]int64
	behind      atomic.Bool
	// noReseed opts this consumer out of the cached-GOP replay. It is set for
	// consumers that feed a running decoder: ffmpeg cannot rewind, so a replay
	// makes it report "Duplicate POC in a sequence" and "Could not find ref"
	// instead of recovering (measured on a 10 s open GOP). Those consumers wait
	// for the next keyframe instead, and the player reconnects. The zero value
	// keeps the replay, which is what a browser that restarts its own decoder
	// wants.
	noReseed bool
	// behindSince is when behind was set (unix nanos, 0 when not behind). It
	// is what lets the pump notice a consumer that will never be given a
	// keyframe again instead of waiting for one forever.
	behindSince atomic.Int64
	once        sync.Once
	mu          sync.Mutex
	err         error
}

// Events returns the delivery channel.
func (s *Subscriber) Events() <-chan Event { return s.ch }

// Done is closed when the subscriber is closed or the camera goes away.
func (s *Subscriber) Done() <-chan struct{} { return s.done }

// Drops reports frames discarded because this consumer was too slow.
func (s *Subscriber) Drops() int64 { return s.drops.Load() }

// Camera returns the camera id.
func (s *Subscriber) Camera() string { return s.src.id }

// Kind reports whether this subscriber feeds the recording path or a viewer.
func (s *Subscriber) Kind() Kind { return s.kind }

// Err returns why the subscriber was closed, if the hub closed it.
func (s *Subscriber) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Close detaches the consumer. The upstream is stopped when the last
// subscriber leaves, which is what frees the camera slot.
func (s *Subscriber) Close() {
	s.once.Do(func() {
		src := s.src
		src.mu.Lock()
		delete(src.subs, s)
		empty := len(src.subs) == 0
		cancel := src.cancel
		if empty {
			src.cancel = nil
		}
		src.mu.Unlock()
		if empty && cancel != nil {
			cancel()
		}
		close(s.done)
	})
}

func (s *Subscriber) wants(lens string) bool {
	if len(s.allow) == 0 {
		return true
	}
	return s.allow[lens]
}

// offer and replay run under source.mu. Never wait for a reader or
// remove another lens's queued frames to make room for a recovery key.
func (s *Subscriber) offer(ev Event) bool {
	select {
	case <-s.done:
		return true
	default:
	}
	if ev.Gen != s.deliveryGen {
		s.deliveryGen = ev.Gen
		s.pending, s.lost = nil, nil
		clear(s.ready)
		s.behind.Store(false)
		s.behindSince.Store(0)
	}
	lens := ev.Frame.Lens
	if ev.Reset {
		if lens == "" {
			clear(s.ready)
		} else {
			delete(s.ready, lens)
		}
		if (lens == "" || s.flushReset("")) && s.enqueue(ev) {
			delete(s.pending, lens)
			return true
		}
		s.rememberReset(lens, ev.Frame.Codec)
		s.drops.Add(1)
		return false
	}
	key := !ev.Frame.Audio && ev.Frame.Keyframe
	waiting := s.lost[lens] != 0 || s.behind.Load() && len(s.lost) == 0
	if !ev.Frame.Audio && !key && !s.ready[lens] && !waiting {
		// Retry even when this delta is ineligible: a single free slot can
		// carry the boundary now, leaving the next key a chance to fit.
		s.flushResets(lens)
		return true // filtered, not a queue drop
	}
	if !s.flushResets(lens) || waiting && !key || !s.enqueue(ev) {
		s.drops.Add(1)
		if !ev.Frame.Audio {
			s.markLost(lens)
		}
		return false
	}
	if key {
		if s.ready == nil {
			s.ready = make(map[string]bool)
		}
		s.ready[lens] = true
	}
	if key && waiting {
		delete(s.lost, lens)
		var oldest int64
		for _, at := range s.lost {
			if oldest == 0 || at < oldest {
				oldest = at
			}
		}
		s.behindSince.Store(oldest)
		s.behind.Store(oldest != 0)
	}
	return true
}

func (s *Subscriber) enqueue(ev Event) bool {
	select {
	case s.ch <- ev:
		return true
	default:
		return false
	}
}

func (s *Subscriber) markLost(lens string) {
	if s.lost[lens] != 0 {
		return
	}
	if s.lost == nil {
		s.lost = make(map[string]int64)
	}
	at := time.Now().UnixNano()
	s.lost[lens] = at
	s.behindSince.CompareAndSwap(0, at)
	s.behind.Store(true)
}

func (s *Subscriber) hasReset(lens string) bool {
	_, ok := s.pending[lens]
	return ok
}

func (s *Subscriber) rememberReset(lens string, codec media.Codec) {
	if s.pending == nil {
		s.pending = make(map[string]media.Codec)
	}
	s.pending[lens] = codec
}

func (s *Subscriber) flushReset(lens string) bool {
	codec, ok := s.pending[lens]
	if !ok {
		return true
	}
	if !s.enqueue(Event{Gen: s.deliveryGen, Reset: true, Frame: media.Frame{Lens: lens, Codec: codec}}) {
		return false
	}
	delete(s.pending, lens)
	return true
}

func (s *Subscriber) flushResets(lens string) bool {
	return s.flushReset("") && s.flushReset(lens)
}

func (s *Subscriber) closeWith(err error) {
	s.once.Do(func() {
		src := s.src
		src.mu.Lock()
		delete(src.subs, s)
		src.mu.Unlock()
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		close(s.done)
	})
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
