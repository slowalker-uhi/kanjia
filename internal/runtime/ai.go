package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/decode"
	"kanjia/internal/face"
	"kanjia/internal/motion"
	"kanjia/internal/recorder"
	"kanjia/internal/rules"
	"kanjia/internal/store"
	"kanjia/internal/track"
)

// aiInputSize is the detector's fixed input edge. The decoder can hand us larger
// frames (960 when face recognition is on), so every frame is trimmed and
// rescaled into this square before inference.
const aiInputSize = 640

// aiTransform records how a frame was fitted into the model square, so boxes
// can be mapped back afterwards.
type aiTransform struct {
	x0, y0 int     // content origin in the frame
	scale  float64 // content → model scale
	padX   int     // left padding inside the model square
	padY   int
}

// aiSquare trims the letterbox bars off a decoded frame and fits the content
// into a 640×640 grey square.
func aiSquare(rgb []byte, w, h int) ([]byte, aiTransform, error) {
	if w <= 0 || h <= 0 || len(rgb) < w*h*3 {
		return nil, aiTransform{}, errors.New("ai: bad frame")
	}
	x0, y0, cw, ch := contentRect(rgb, w, h)
	content, ccw, cch := face.CropRGB(rgb, w, h, face.Box{
		X: float64(x0), Y: float64(y0), W: float64(cw), H: float64(ch),
	})
	if len(content) == 0 || ccw < 1 || cch < 1 {
		return nil, aiTransform{}, errors.New("ai: empty content")
	}

	scale := math.Min(float64(aiInputSize)/float64(ccw), float64(aiInputSize)/float64(cch))
	dw := int(math.Round(float64(ccw) * scale))
	dh := int(math.Round(float64(cch) * scale))
	if dw < 1 || dh < 1 {
		return nil, aiTransform{}, errors.New("ai: degenerate content")
	}
	scaled := face.ResizeRGB(content, ccw, cch, dw, dh)
	if len(scaled) < dw*dh*3 {
		return nil, aiTransform{}, errors.New("ai: resize failed")
	}

	square := make([]byte, aiInputSize*aiInputSize*3)
	for i := range square {
		square[i] = 114 // grey, same as the 640 letterbox the decoder used to emit
	}
	tf := aiTransform{x0: x0, y0: y0, scale: scale, padX: (aiInputSize - dw) / 2, padY: (aiInputSize - dh) / 2}
	for y := 0; y < dh; y++ {
		src := scaled[y*dw*3 : (y+1)*dw*3]
		off := ((y+tf.padY)*aiInputSize + tf.padX) * 3
		copy(square[off:off+dw*3], src)
	}
	return square, tf, nil
}

// mapBox converts a model-space box back into frame-normalized coordinates.
func (tf aiTransform) mapBox(b ai.Box, w, h int) ai.Box {
	fx := (b.X*float64(aiInputSize) - float64(tf.padX)) / tf.scale
	fy := (b.Y*float64(aiInputSize) - float64(tf.padY)) / tf.scale
	fw := b.W * float64(aiInputSize) / tf.scale
	fh := b.H * float64(aiInputSize) / tf.scale
	return ai.Box{
		X: clamp01f((fx + float64(tf.x0)) / float64(w)),
		Y: clamp01f((fy + float64(tf.y0)) / float64(h)),
		W: clamp01f(fw / float64(w)),
		H: clamp01f(fh / float64(h)),
	}
}

// detectFrame runs the detector on one decoded frame of any square size.
//
// The detector reads exactly 640×640×3 bytes out of the buffer it is given, so
// handing it a 960×960 frame used to feed it only the top-left corner — with
// letterbox bars at the top that meant mostly black pixels, and object detection
// quietly stopped finding people. Here the letterbox bars are trimmed, the
// content is scaled to fit 640×640 and centred on grey (what YOLO's own
// letterbox does at training time), and the boxes are mapped back into frame
// coordinates so every caller keeps working in 0..1 of the full frame.
func detectFrame(det *ai.Detector, rgb []byte, w, h int) ([]ai.Detection, error) {
	if det == nil {
		return nil, errors.New("ai: no detector")
	}
	square, tf, err := aiSquare(rgb, w, h)
	if err != nil {
		return nil, err
	}
	dets, err := det.Detect(square)
	if err != nil {
		return nil, err
	}
	for i := range dets {
		dets[i].Box = tf.mapBox(dets[i].Box, w, h)
	}
	return dets, nil
}

func clamp01f(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// lensAI runs the object detector on the newest decoded frame of one lens. The
// detector itself is shared across lenses and serialised by its own mutex, so
// this type only owns the sampling loop and the open event row.
type lensAI struct {
	lens string
	det  *ai.Detector
	r    *Runtime
	gen  uint64 // sampleAI owns temporal state; offer never mutates it

	// static drops detections that keep reappearing in the same place.
	static *staticFilter

	// tracker gives each object an identity across frames. Two hits are required
	// before a detection may become an event, which is what removes the
	// single-frame false positives the score threshold cannot catch.
	tracker *track.Tracker

	// rules holds the region rules of this lens (interest area, line crossing,
	// dwell). It is replaced wholesale when the settings change.
	ruleMu sync.RWMutex
	eng    *rules.Engine
	// droppedOutside counts detections rejected by the interest area, so an
	// area drawn too small is visible instead of silently silencing the lens.
	droppedOutside atomic.Int64

	// tiles is how many motion-guided crops may be run per sampled frame (0 =
	// full frame only), and tileRuns counts the crops that actually ran, so the
	// cost of the option is visible instead of being inferred from latency.
	tiles    int
	tileRuns atomic.Int64

	// maskFn returns the lens exclusion mask, so a detection sitting in an
	// excluded zone can be dropped even when the edge of its box moved.
	maskFn func() uint64

	// supp is the supplement period (0 = off), floorAt is when the last
	// supplement pass ran and lastFloor is the frame it looked at, so the same
	// frame is never examined twice. still carries the two-pass rule across
	// supplement passes; counts holds the numbers that make the gate auditable.
	supp      time.Duration
	floorAt   time.Time
	lastFloor *aiFrame
	still     *stillTracker
	counts    supplementCounters

	// statMu guards the frame ledger so a status read sees one consistent
	// moment instead of a handful of independent atomics sampled while the loop
	// runs. Round 27's A arm showed frames=161 with offers=160 and infer_ok=34
	// with infer_start=33: not a lost frame, a torn read. Under this lock the
	// three identities hold exactly:
	//   offers == frames + replaced + pending
	//   frames == skipped_still + infer_start + processing
	//   infer_start == infer_ok + infer_fail + in_flight
	statMu     sync.Mutex
	processing int64
	inFlight   int64

	latest    atomic.Pointer[aiFrame]
	consumed  atomic.Pointer[aiFrame]
	frames    atomic.Int64
	events    atomic.Int64
	lastScore atomic.Uint64
	lastMS    atomic.Int64
	latMS     atomic.Int64
	eventID   atomic.Int64
	lastFire  atomic.Int64
	// eventStart and eventKind describe the open row, so a burst is only merged
	// into an event of the same kind and never for longer than aiEventMaxSpan.
	eventStart atomic.Int64
	eventKind  atomic.Value
	// eventTracks holds the tracker ids the open row stands for. Time alone
	// cannot tell "the same person is still here" from "someone else walked in
	// 8 s later", and the second case used to be swallowed by the open row
	// (KJ-R22-002). The ids are per-lens and die with the row; they are never
	// written to the database and never identify a real person.
	eventTracks atomic.Value
	// lastFaceMS throttles the extra recognition pass on a merged event: a person
	// standing in frame keeps extending the row, and without it the name would
	// only ever come from the first frame - if that frame happened to catch him
	// turning away, the event stays nameless for the whole visit.
	lastFaceMS atomic.Int64
	closed     atomic.Bool
	// dropped counts frames whose detections were swallowed by the two gates, so
	// "no events" can be told apart from "no detection".
	droppedStatic atomic.Int64
	droppedStill  atomic.Int64
	skippedStill  atomic.Int64
	// droppedTransient counts detections that only ever appeared in one frame:
	// a real object is still there half a second later, a glitch is not.
	droppedTransient atomic.Int64
	// failStreak counts consecutive inference failures. AI target recording
	// treats a long run of failures as an unhealthy pipeline and falls back to
	// motion recording when the user allowed it.
	failStreak atomic.Int64
	// Progress heartbeats (unix ms) for the health check: when a frame was last
	// offered to this loop, when an inference last started, and when one last
	// succeeded. A silent scene skips inference, so "offers but no starts" is
	// healthy while "starts but no success" is a stuck or failing pipeline
	// (KJ-R35-003).
	lastOfferMS atomic.Int64
	lastStartMS atomic.Int64
	lastOKMS    atomic.Int64
	// lastSkipMS is when the loop last looked at an offered frame and
	// deliberately skipped inference (still scene / supplement slot busy). It
	// is the "alive but idle" heartbeat that tells a healthy silent scene apart
	// from a dead worker after offers stop being processed (KJ-R36-003).
	lastSkipMS atomic.Int64
	// Bounded presence re-confirm (KJ-R35-004): a motion-gated lens skips
	// inference when nothing moves, so a person who stands still would stop
	// refreshing the target timer and lose their recording after post-roll.
	// While real motion was seen recently, a still frame gets an inference
	// pass every presenceEvery — including before the first target is
	// confirmed, otherwise a new stationary target waits for the next motion
	// frame and its confirmation lag can exceed the pre-roll grace
	// (KJ-R49-002). The hold cap is anchored to the last real motion so
	// parked cars and scenery still end.
	lastMoveMS   atomic.Int64
	lastTargetMS atomic.Int64
	presenceAt   time.Time
	lastPresence *aiFrame
	wake         chan struct{}
	// eventPol* snapshot the applied recording policy of the open event row.
	// When the rule or mode changes mid-event the next confirmed frame starts
	// a new row instead of extending a window that no longer matches the
	// recorder's policy (KJ-R40-002).
	eventPolHas  atomic.Bool
	eventPolRev  atomic.Int64
	eventPolPre  atomic.Int64
	eventPolPost atomic.Int64
	eventPolMode atomic.Value
}

// aiEventMaxSpan caps how long one row may be extended. Continuous presence is
// real, but it should read as "someone was here 20:31–20:33", not as a single
// event covering the whole evening.
const aiEventMaxSpan = 120 * time.Second

// aiUnhealthyFailStreak is how many consecutive inference failures mark the
// AI pipeline as unhealthy for AI target recording's fallback.
const aiUnhealthyFailStreak = 5

// presenceEvery is how often a motion-gated lens with recent real motion
// re-runs inference on a still frame; presenceHoldMax bounds how long after
// the last real motion that re-confirm may continue.
const (
	presenceEvery   = 5 * time.Second
	presenceHoldMax = 60 * time.Second
)

// shouldMergeAI decides whether the current burst extends the open event.
// Merging needs all three: the previous detection was recent, it was the same
// kind of object, and the open row has not been stretched past aiEventMaxSpan.
// faceExtendEveryMS is how often a merged event gets another recognition pass.
// Recognition costs 40-80 ms; ten seconds is well under one pass per person
// entering frame, and it is short enough that a lingering visitor is named
// while the event is still open.
const faceExtendEveryMS = 10_000

func shouldMergeAI(now, lastFire, eventStart int64, openKind, kind string, gap int64) bool {
	if openKind == "" || openKind != kind {
		return false
	}
	if now-lastFire >= gap {
		return false
	}
	return now-eventStart < aiEventMaxSpan.Milliseconds()
}

// idSet is a set of tracker ids. It exists so the merge rule can be written as a
// pure function and tested without a runtime, a store or a camera.
type idSet map[int64]bool

// trackIDs collects the identities present in this frame. A detection without a
// track (TrackID 0) contributes nothing, which is what makes the identity rule
// fall back to the old time-based behaviour instead of splitting every event.
func trackIDs(dets []ai.Detection) idSet {
	var s idSet
	for _, d := range dets {
		if d.TrackID == 0 {
			continue
		}
		if s == nil {
			s = make(idSet, len(dets))
		}
		s[d.TrackID] = true
	}
	return s
}

// sameSighting reports whether this frame still contains an object the open row
// already knows. When either side has no identity the answer is "cannot tell"
// and merging stays allowed, so a lens whose tracker dropped a track keeps the
// pre-existing behaviour rather than emitting a new row every frame.
func sameSighting(open, cur idSet) bool {
	if len(open) == 0 || len(cur) == 0 {
		return true
	}
	for id := range cur {
		if open[id] {
			return true
		}
	}
	return false
}

// with returns the union of two id sets, never sharing the underlying map: the
// open row's set is replaced wholesale by the caller.
func (s idSet) with(other idSet) idSet {
	if len(other) == 0 {
		return s
	}
	out := make(idSet, len(s)+len(other))
	for id := range s {
		out[id] = true
	}
	for id := range other {
		out[id] = true
	}
	return out
}

// extendOpen is the whole merge decision for one frame: time, kind and identity.
// It is a method on lensAI so a test can drive the real state machine without a
// database.
//
// The 20 s gap is a heuristic for "a new visit". It is wrong for a person who
// stands still: the supplement confirms them every 10 s but the static filter
// and the two-pass rule can leave a longer hole between confirmations, and the
// open event then ended and a second one started for the same presence (round
// 27 B: events 23 and 25 inside one still phase). When the frame carries an
// anonymous track id the open event already knows, the gap no longer matters —
// the same track is still being seen, so it is the same presence, up to the
// existing 120 s cap. Without an id nothing changes.
func (a *lensAI) extendOpen(now int64, kind string, cur idSet, gap int64) bool {
	openID := a.eventID.Load()
	if openID == 0 {
		return false
	}
	openKind, _ := a.eventKind.Load().(string)
	if openKind == "" || openKind != kind {
		return false
	}
	if now-a.eventStart.Load() >= aiEventMaxSpan.Milliseconds() {
		return false
	}
	openTracks, _ := a.eventTracks.Load().(idSet)
	if now-a.lastFire.Load() < gap {
		return sameSighting(openTracks, cur)
	}
	return sharesTrack(openTracks, cur)
}

// sharesTrack reports whether the frame contains an anonymous track the open
// event already stands for. Unlike sameSighting it never answers "cannot tell":
// it is only used after the time gap has passed, where merging needs a positive
// identity link rather than the absence of one.
func sharesTrack(open, cur idSet) bool {
	if len(open) == 0 || len(cur) == 0 {
		return false
	}
	for id := range cur {
		if open[id] {
			return true
		}
	}
	return false
}

// aiFrame is the newest frame plus the motion cells that moved with it, so the
// detector can insist that a detection sits on something that actually changed.
type aiFrame struct {
	f     decode.Frame
	moved motion.Bits
	// gated is true when the motion detector is running for this lens. Without
	// it, an empty moved set means "motion is off", not "nothing moved", and
	// inference must still run.
	gated bool
}

// skipInference reports whether this frame can bypass the detector. A still
// frame under a running motion detector cannot contain a new object: anything
// standing there was already reported when it arrived, and the static filter
// would drop it anyway. Skipping the forward pass is what keeps an idle lens
// (an empty room at night) from burning a core.
func skipInference(f *aiFrame) bool {
	return f != nil && f.gated && !f.moved.Any()
}

// gateMoved drops detections that have no business being reported.
//
// Two rules, in order:
//  1. A box that sits mostly inside an exclusion zone is scenery the operator
//     told us to ignore — a car parked on the masked road — even when the edge
//     of the box spills into a cell that did move.
//  2. Otherwise the box must cover at least one cell that actually changed.
//     A lantern or a parked car produces a detection every frame but no change.
//
// moved being empty is only meaningful while the motion detector is running
// (gated): then it means "every changed cell was inside an exclusion zone", and
// nothing can be reported. Without the gate it means "motion is off", so the
// filter is skipped entirely.
func gateMoved(dets []ai.Detection, moved motion.Bits, mask uint64, gated bool) []ai.Detection {
	if len(dets) == 0 || !gated {
		return dets
	}
	if !moved.Any() {
		return nil
	}
	kept := dets[:0:0]
	for _, d := range dets {
		x0 := clampIdx(int(d.Box.X * motion.GridN))
		x1 := clampIdx(int((d.Box.X + d.Box.W) * motion.GridN))
		y0 := clampIdx(int(d.Box.Y * motion.GridN))
		y1 := clampIdx(int((d.Box.Y + d.Box.H) * motion.GridN))
		cells, masked := 0, 0
		hit := false
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				i := y*motion.GridN + x
				cells++
				if motion.Masked(mask, i) {
					masked++
				}
				if moved.Test(i) {
					hit = true
				}
			}
		}
		if cells > 0 && masked*2 >= cells {
			continue
		}
		if !hit {
			continue
		}
		kept = append(kept, d)
	}
	return kept
}

func clampIdx(v int) int {
	if v < 0 {
		return 0
	}
	if v > motion.GridN-1 {
		return motion.GridN - 1
	}
	return v
}

// AIStat is a snapshot of one lens detector.
type AIStat struct {
	Lens      string  `json:"lens"`
	Frames    int64   `json:"frames"`
	Events    int64   `json:"events"`
	LastScore float64 `json:"last_score"`
	LastMS    int64   `json:"last_ms"`
	LatencyMS int64   `json:"latency_ms"`
	// DroppedStill counts detections with no motion under them (a parked car, or
	// anything inside an excluded zone); DroppedStatic counts detections that
	// keep reappearing in the same place (a lantern, a lamp).
	DroppedStill  int64 `json:"dropped_still"`
	DroppedStatic int64 `json:"dropped_static"`
	// SkippedStill counts frames that never reached the detector because the
	// motion grid saw no change. It is the cheapest kind of saving: the frame is
	// dropped before the forward pass, not after.
	SkippedStill int64 `json:"skipped_still"`
	// DroppedTransient counts detections that only lasted one frame. A real
	// object is still there 500 ms later; a shadow or a compression artefact is
	// not, and no score threshold can tell the difference.
	DroppedTransient int64 `json:"dropped_transient"`
	// DroppedOutside counts detections whose centre fell outside every interest
	// area. A non-zero value with no events means the area is drawn too small.
	DroppedOutside int64 `json:"dropped_outside"`

	// The counters below make the pipeline checkable instead of derivable. A
	// frame is offered once, then either replaced by a newer one before the
	// loop looked at it, still pending, skipped by the motion gate, or handed
	// to the detector. That is the conservation relation reported alongside
	// the totals, and every term is a real counter.
	Offers     int64 `json:"offers"`
	Replaced   int64 `json:"replaced"`
	Pending    int64 `json:"pending"`
	InferStart int64 `json:"infer_start"`
	InferOK    int64 `json:"infer_ok"`
	InferFail  int64 `json:"infer_fail"`
	// SupplementSec is the configured period of the backstop pass (0 = off).
	// FloorRuns counts passes that reached the detector, FloorBusy the ones that
	// gave up the shared slot, FloorNew the objects remembered for a second
	// look, FloorConfirmed the ones confirmed by it, FloorEvents the events they
	// produced. FloorConfirmed is what the gate alone would have missed.
	SupplementSec  int   `json:"supplement_sec"`
	FloorRuns      int64 `json:"floor_runs"`
	FloorBusy      int64 `json:"floor_busy"`
	FloorNew       int64 `json:"floor_new"`
	FloorConfirmed int64 `json:"floor_confirmed"`
	FloorEvents    int64 `json:"floor_events"`
	// PresenceRuns counts bounded still-frame re-confirm passes for AI target
	// recording (KJ-R35-004). They only run while a target was confirmed and
	// real motion was seen within presenceHoldMax.
	PresenceRuns int64 `json:"presence_runs"`
	// Processing is the frame the loop has taken but not yet classified as
	// skipped or handed to the detector; InFlight is an inference that has
	// started and not returned. Both are gauges, 0 or 1 for a single loop, and
	// they are what makes the two balance identities hold at every instant
	// instead of only between frames (round 27 A looked torn without them).
	Processing int64 `json:"processing"`
	InFlight   int64 `json:"in_flight"`
}

// AIConservation reports the pipeline balance of one lens. Offers is the
// denominator: a frame that was replaced before it was looked at still counts
// as offered, so the three terms add up to it. The second relation is inside
// the looked-at frames: every one of them either skipped the forward pass or
// started it.
type AIConservation struct {
	Lens       string `json:"lens"`
	Offers     int64  `json:"offers"`
	Frames     int64  `json:"frames"`
	Replaced   int64  `json:"replaced"`
	Pending    int64  `json:"pending"`
	Skipped    int64  `json:"skipped_still"`
	InferStart int64  `json:"infer_start"`
	Processing int64  `json:"processing"`
	InFlight   int64  `json:"in_flight"`
	InferOK    int64  `json:"infer_ok"`
	InferFail  int64  `json:"infer_fail"`
	Balanced   bool   `json:"balanced"`
	Detail     string `json:"detail,omitempty"`
}

// conservationOf turns one lens's counters into the two balance checks. It is a
// pure function so a test can pin the arithmetic without a running detector.
func conservationOf(l AIStat) AIConservation {
	c := AIConservation{Lens: l.Lens, Offers: l.Offers, Frames: l.Frames,
		Replaced: l.Replaced, Pending: l.Pending, Skipped: l.SkippedStill,
		InferStart: l.InferStart, Processing: l.Processing, InFlight: l.InFlight,
		InferOK: l.InferOK, InferFail: l.InferFail}
	offersOK := c.Frames+c.Replaced+c.Pending == c.Offers
	framesOK := c.Frames == c.Skipped+c.InferStart+c.Processing
	inferOK := c.InferStart == c.InferOK+c.InferFail+c.InFlight
	c.Balanced = offersOK && framesOK && inferOK
	switch {
	case !offersOK:
		c.Detail = "offers != frames + replaced + pending"
	case !framesOK:
		c.Detail = "frames != skipped_still + infer_start + processing"
	case !inferOK:
		c.Detail = "infer_start != infer_ok + infer_fail + in_flight"
	}
	return c
}

// AIStatus describes the shared detector.
type AIStatus struct {
	Enabled     bool     `json:"enabled"`
	Ready       bool     `json:"ready"`
	LibReady    bool     `json:"lib_ready"`
	ModelReady  bool     `json:"model_ready"`
	Runtime     string   `json:"runtime"`
	ModelPath   string   `json:"model_path"`
	MinScore    float64  `json:"min_score"`
	FPS         float64  `json:"fps"`
	EventGapSec int      `json:"event_gap_sec"`
	Provider    string   `json:"provider"`
	Threads     int      `json:"threads"`
	Tiles       int      `json:"tiles"`
	Classes     []string `json:"classes"`
	Lenses      []AIStat `json:"lenses"`
	LastInferMS int64    `json:"last_infer_ms"`
	// Conservation is the per-lens balance of offered frames. It is separate
	// from Lenses so a caller can check the pipeline without re-deriving it.
	Conservation []AIConservation `json:"conservation,omitempty"`
	Error        string           `json:"error,omitempty"`
}

func (r *Runtime) aiConfig() ai.Options {
	classes := r.cfg.AI.Classes
	if len(classes) == 0 {
		classes = ai.DefaultClasses()
	}
	return ai.Options{
		LibPath:        r.cfg.AI.RuntimeLib,
		ModelPath:      r.cfg.AI.ModelPath,
		Size:           640,
		MinScore:       r.cfg.AI.MinScore,
		PerKind:        r.cfg.AI.ClassMinScore,
		MaxItems:       32,
		Classes:        classes,
		Logger:         r.log,
		Provider:       r.cfg.AI.Provider,
		OpenVINODevice: r.cfg.AI.OpenVINODevice,
		Threads:        r.cfg.AI.Threads,
	}
}

func (r *Runtime) startAI(lens string) *lensAI {
	if r.aiDet == nil {
		return nil
	}
	tiles := r.cfg.AI.Tiles
	if tiles < 0 {
		tiles = 0
	}
	if tiles > 4 {
		tiles = 4
	}
	supp := r.cfg.AI.SupplementSec
	if supp < 0 {
		supp = 0
	}
	if supp > 300 {
		supp = 300
	}
	a := &lensAI{lens: lens, det: r.aiDet, r: r, static: &staticFilter{}, tracker: track.New(),
		tiles: tiles, wake: make(chan struct{}, 1), still: newStillTracker(),
		supp: time.Duration(supp) * time.Second}
	fps := r.cfg.AI.FPS
	if fps <= 0 || fps > 10 {
		fps = 2
	}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.seedStatic(lens, a.static)
		r.aiLoop(a, time.Duration(float64(time.Second)/fps))
	}()
	return a
}

// offer hands the newest frame to the sampling loop together with the cells
// that moved in it. gated reports whether the motion detector is actually
// running for this lens: when it is, a frame where nothing moved cannot hold a
// new object, so the loop can skip inference entirely.
func (a *lensAI) offer(f decode.Frame, moved motion.Bits, gated bool) {
	if a.closed.Load() {
		return
	}
	frame := &aiFrame{f: f, moved: moved, gated: gated}
	// The ledger is updated under statMu so a concurrent status read sees
	// either this frame as pending or as offered-and-replaced, never both and
	// never neither.
	a.statMu.Lock()
	if a.closed.Load() || !a.r.frameCurrent(a.lens, f.Gen) {
		a.statMu.Unlock()
		return
	}
	a.counts.offers.Add(1)
	prev := a.latest.Load()
	if prev != nil && prev != a.consumed.Load() {
		// The loop had not reached this frame yet and now never will: that is a
		// real drop, not a skip, and it has to be countable or the frame totals
		// cannot be reconciled.
		a.counts.replaced.Add(1)
	}
	if prev != nil && prev.f.Gen != f.Gen {
		a.lastMoveMS.Store(0)
	}
	nowMS := time.Now().UnixMilli()
	a.lastOfferMS.Store(nowMS)
	if moved.Any() {
		// Real pixel activity on this frame: the bounded presence re-confirm
		// window is anchored here, not to its own confirmations.
		a.lastMoveMS.Store(nowMS)
	}
	a.latest.Store(frame)
	a.statMu.Unlock()
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// presenceDue reports whether a motion-gated lens should look at a still
// frame to keep a recently seen target alive or to confirm a new one. It
// never fires twice for the same frame, waits presenceEvery between passes,
// and stops once presenceHoldMax has passed since the last frame with real
// motion, so a parked car or scenery cannot hold a recording forever. It is
// anchored to real motion only: requiring a confirmed target here (which is
// set only after confirmation) starved new stationary targets of still-frame
// observations and pushed the confirm lag past the pre-roll grace
// (KJ-R49-002).
func (a *lensAI) presenceDue(now time.Time, f *aiFrame) bool {
	if a == nil || f == nil || f == a.lastPresence {
		return false
	}
	if a.r == nil || !a.r.lensConfiguredAITargets(a.lens) {
		return false
	}
	nowMS := now.UnixMilli()
	moved := a.lastMoveMS.Load()
	if moved <= 0 {
		return false
	}
	if nowMS-moved > presenceHoldMax.Milliseconds() {
		return false
	}
	if !a.presenceAt.IsZero() && now.Sub(a.presenceAt) < presenceEvery {
		return false
	}
	a.presenceAt = now
	a.lastPresence = f
	return true
}

// lensConfiguredAITargets reports whether this lens is configured for AI
// target recording (before any fallback), the only case where a presence
// re-confirm is relevant.
func (r *Runtime) lensConfiguredAITargets(lensID string) bool {
	r.lensModeMu.Lock()
	mode := r.lensModes[lensID]
	r.lensModeMu.Unlock()
	if mode == "" {
		r.mu.Lock()
		mode = r.cfg.Storage.RecordMode
		r.mu.Unlock()
	}
	return recorder.NormalizeMode(mode) == recorder.ModeAITargets
}

// zoneMask returns the exclusion bits of the lens this loop belongs to. It is
// read through a callback because the mask lives in the motion detector, which
// is created before the AI loop starts.
func (a *lensAI) zoneMask() uint64 {
	if a.maskFn == nil {
		return 0
	}
	return a.maskFn()
}

func (a *lensAI) stop() {
	if !a.closed.CompareAndSwap(false, true) {
		return
	}
	// offer can still be leaving the motion loop. Signal the buffered wake
	// without closing a channel underneath a concurrent sender.
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// Only the sampling goroutine resets the tracker. A reset never waits for
// ONNX, and the old call cannot touch the new tracker when it returns.
func (a *lensAI) beginGeneration(gen uint64) {
	if a.gen == gen {
		return
	}
	a.gen = gen
	a.tracker = track.New()
	a.still = newStillTracker()
	a.static = &staticFilter{}
	a.ruleMu.Lock()
	if a.eng != nil {
		a.eng = rules.New(a.eng.Rules())
	}
	a.ruleMu.Unlock()
	a.lastFloor, a.lastPresence = nil, nil
	a.floorAt, a.presenceAt = time.Time{}, time.Time{}
	a.lastTargetMS.Store(0)
	a.lastFaceMS.Store(0)
	a.eventID.Store(0)
	a.lastFire.Store(0)
	a.eventStart.Store(0)
	a.eventTracks.Store(idSet(nil))
	a.eventPolHas.Store(false)
}

func (r *Runtime) currentAI(a *lensAI, gen uint64) bool {
	return !a.closed.Load() && r.frameCurrent(a.lens, gen)
}

func (r *Runtime) aiLoop(a *lensAI, interval time.Duration) {
	r.sampleAI(a, interval, detectFrame)
}

func (r *Runtime) sampleAI(a *lensAI, interval time.Duration, detect func(*ai.Detector, []byte, int, int) ([]ai.Detection, error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var last *aiFrame
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-a.wake:
		case <-ticker.C:
		}
		if a.closed.Load() {
			return
		}
		a.statMu.Lock()
		cur := a.latest.Load()
		if cur == nil || cur == last {
			a.statMu.Unlock()
			continue
		}
		last = cur
		a.consumed.Store(cur)
		if !r.currentAI(a, cur.f.Gen) {
			// Retired pending input counts as a replacement, not an
			// inspected picture or a still-scene skip.
			a.counts.replaced.Add(1)
			a.statMu.Unlock()
			continue
		}
		a.frames.Add(1)
		a.processing++
		a.statMu.Unlock()
		f := cur.f
		a.beginGeneration(f.Gen)
		// Nothing moved under a running motion detector: skip the forward pass,
		// unless the supplement is due. It is the one case where a still frame
		// is still worth a look, and it is bounded to one pass per period.
		now := time.Now()
		skip := skipInference(cur)
		floor := false
		presence := false
		if skip {
			floor = a.floorDue(now, cur)
			if !floor {
				presence = a.presenceDue(now, cur)
			}
		}
		if skip && !floor && !presence {
			// A skipped frame was never inspected, so it is not evidence that
			// an object left. Ageing the tracker here dropped a standing
			// person's track about 2.5 s after they stopped moving, which is
			// why a normal→supplement→normal presence could not keep one
			// anonymous id (KJ-AI-R29-001). Absences arrive as motion frames
			// with no detection, or as supplement passes that see nobody.
			a.statMu.Lock()
			a.skippedStill.Add(1)
			a.processing--
			a.statMu.Unlock()
			a.lastSkipMS.Store(time.Now().UnixMilli())
			continue
		}
		if (floor || presence) && !a.r.aiFloorSlot() {
			// Someone else's inference is running and the budget is one pass at a
			// time: the supplement is the thing that yields, never the motion path.
			a.statMu.Lock()
			a.counts.floorBusy.Add(1)
			a.skippedStill.Add(1)
			a.processing--
			a.statMu.Unlock()
			a.lastSkipMS.Store(time.Now().UnixMilli())
			continue
		}
		if floor {
			a.counts.floorRuns.Add(1)
		}
		if presence {
			a.counts.presenceRuns.Add(1)
		}
		started := time.Now()
		var dets []ai.Detection
		var err error
		a.statMu.Lock()
		a.counts.inferStart.Add(1)
		a.processing--
		a.inFlight++
		a.statMu.Unlock()
		a.lastStartMS.Store(time.Now().UnixMilli())
		if a.tiles > 0 {
			// Second look: the crops are only spent when the full frame found
			// nobody. That was measured to give the same recall as always
			// cropping, with a third fewer extra passes (round 25, 6 scenes).
			var used int
			dets, used, err = detectTiledSecondLook(a.det, f.RGB, f.W, f.H, cur.moved, a.tiles)
			if used > 0 {
				a.tileRuns.Add(int64(used))
			}
		} else {
			dets, err = detect(a.det, f.RGB, f.W, f.H)
		}
		a.latMS.Store(time.Since(started).Milliseconds())
		if floor || presence {
			// The slot only bounds the forward pass; the gates below are cheap
			// and must not hold it while another lens wants to look. Both the
			// supplement and the presence re-confirm take this slot, so both
			// have to give it back (and also when the pass failed).
			a.r.aiFloorRelease()
		}
		if err != nil {
			a.statMu.Lock()
			a.inFlight--
			a.counts.inferFail.Add(1)
			a.statMu.Unlock()
			if !r.currentAI(a, f.Gen) {
				continue
			}
			a.failStreak.Add(1)
			r.log.Warn("ai: detect failed", "lens", a.lens, "err", err)
			continue
		}
		a.statMu.Lock()
		a.inFlight--
		a.counts.inferOK.Add(1)
		a.statMu.Unlock()
		// Finish accounting and release the supplement slot even for an old
		// inference, but never use it as a hit in any temporal filter.
		if !r.currentAI(a, f.Gen) {
			continue
		}
		a.failStreak.Store(0)
		a.lastOKMS.Store(time.Now().UnixMilli())
		r.pipeAI(a.lens)
		// Two cheap gates before anything is stored: the box has to sit on
		// something that moved, and it must not be the same scenery the lens has
		// been reporting all day.
		raw := len(dets)
		if floor || presence {
			// A supplement pass runs precisely because nothing moved, so the
			// motion gate would reject every box it finds. Exclusion zones still
			// apply, and the static filter below still rejects parked scenery.
			dets = gateMoved(dets, cur.moved, a.zoneMask(), false)
		} else {
			dets = gateMoved(dets, cur.moved, a.zoneMask(), cur.gated)
		}
		if n := raw - len(dets); n > 0 {
			a.droppedStill.Add(int64(n))
		}
		before := len(dets)
		dets = a.static.observe(dets, time.Now().UnixMilli())
		if n := before - len(dets); n > 0 {
			a.droppedStatic.Add(int64(n))
		}
		// Give every surviving box an identity, and let only tracks that have
		// been seen in at least two frames through. A single-frame hit is a
		// glitch far more often than it is an object: the detector fires on a
		// shadow, the next frame has nothing there.
		now = time.Now()
		if floor {
			var remembered int
			dets, remembered = a.floorConfirm(dets, now, f.At.UnixMilli())
			// remembered: seen once, not yet an event. confirmed: the same class in
			// the same place on two passes, which is what the tracker's two-hit
			// rule would have said at 2 fps.
			a.counts.floorNew.Add(int64(remembered))
			a.counts.floorLost.Add(int64(len(dets)))
			if len(dets) == 0 {
				continue
			}
		} else {
			dets = a.attachTracks(dets, now, f.At.UnixMilli())
		}
		// An interest area narrows the lens to what matters; without one every
		// box the gates let through stays.
		dets = a.applyInclude(dets)
		if len(dets) == 0 {
			continue
		}
		// Dwell and line rules run on the surviving tracks. They are separate
		// events: an object can trigger a line crossing while the ordinary
		// detection event is still being merged.
		if trig := a.evalRules(dets, now); len(trig) > 0 {
			r.recordRuleEvents(a, f, dets, trig)
		}
		if !r.currentAI(a, f.Gen) {
			continue
		}
		best := dets[0].Score
		for _, d := range dets[1:] {
			if d.Score > best {
				best = d.Score
			}
		}
		a.lastScore.Store(math.Float64bits(best))
		a.lastMS.Store(time.Now().UnixMilli())
		a.events.Add(1)
		if floor {
			a.counts.floorEvents.Add(1)
		}
		r.recordAIEvent(a, f, dets)
	}
}

// SetRules replaces the region rules of one lens. A blob that does not parse
// keeps the previous rules: silently dropping them would turn a typo into
// "everything passes", which is the opposite of what the user asked for.
func (a *lensAI) SetRules(settings string) {
	rs, err := rules.Parse(settings)
	if err != nil {
		if a.r != nil {
			a.r.log.Warn("ai: lens rules ignored", "lens", a.lens, "err", err)
		}
		return
	}
	a.ruleMu.Lock()
	a.eng = rules.New(rs)
	a.ruleMu.Unlock()
}

func (a *lensAI) engine() *rules.Engine {
	a.ruleMu.RLock()
	defer a.ruleMu.RUnlock()
	return a.eng
}

// applyInclude drops detections whose centre falls outside every interest area.
func (a *lensAI) applyInclude(dets []ai.Detection) []ai.Detection {
	eng := a.engine()
	if eng == nil || !eng.Include() {
		return dets
	}
	kept := dets[:0]
	for _, d := range dets {
		if eng.Allows(ai.Kind(d.Class), d.Box.X+d.Box.W/2, d.Box.Y+d.Box.H/2) {
			kept = append(kept, d)
			continue
		}
		a.droppedOutside.Add(1)
	}
	return kept
}

// evalRules feeds the confirmed tracks to the rule engine.
func (a *lensAI) evalRules(dets []ai.Detection, now time.Time) []rules.Trigger {
	eng := a.engine()
	if eng == nil || eng.Len() == 0 {
		return nil
	}
	views := make([]rules.Track, len(dets))
	for i, d := range dets {
		views[i] = rules.Track{
			ID:    d.TrackID,
			Class: ai.Kind(d.Class),
			Cx:    d.Box.X + d.Box.W/2,
			Cy:    d.Box.Y + d.Box.H/2,
		}
	}
	return eng.Eval(views, now)
}

// aiTrackConfirmHits is how many frames an object has to appear in before it may
// become an event. At 2 fps this delays an event by half a second, which is
// invisible to a human and fatal to single-frame noise.
const aiTrackConfirmHits = 2

// floorConfirm is the supplement's identity step. It hands the detections to
// the ordinary tracker first, so an object that walked in (motion frame) and
// then stood still keeps the same anonymous id at both cadences; the still
// tracker's two-pass rule then decides whether the sighting is confirmed. The
// two used to live in different id spaces (1<<40 vs 1), so the open event
// could not match a supplement confirmation and a single stay was written as
// several events (KJ-AI-R29-001).
func (a *lensAI) floorConfirm(dets []ai.Detection, now time.Time, mediaMS ...int64) ([]ai.Detection, int) {
	var ms int64
	if len(mediaMS) > 0 {
		ms = mediaMS[0]
	}
	ins := make([]track.Det, len(dets))
	for i, d := range dets {
		ins[i] = track.Det{Class: d.Class, Score: d.Score,
			Box: track.Box{X: d.Box.X, Y: d.Box.Y, W: d.Box.W, H: d.Box.H}, AtMS: ms}
	}
	tracks := a.tracker.Update(ins, now)
	for i := range dets {
		if tracks[i] != nil {
			dets[i].TrackID = tracks[i].ID
			if tracks[i].FirstMediaMS > 0 {
				dets[i].TrackFirstMS = tracks[i].FirstMediaMS
			} else {
				dets[i].TrackFirstMS = tracks[i].First.UnixMilli()
			}
		}
	}
	return a.still.confirm(dets, now.UnixMilli(), a.supp.Milliseconds())
}

// attachTracks gives every detection an identity and drops the ones the tracker
// has only seen once. The returned slice keeps the order of the input.
func (a *lensAI) attachTracks(dets []ai.Detection, now time.Time, mediaMS ...int64) []ai.Detection {
	var ms int64
	if len(mediaMS) > 0 {
		ms = mediaMS[0]
	}
	if len(dets) == 0 {
		a.tracker.Update(nil, now)
		return nil
	}
	ins := make([]track.Det, len(dets))
	for i, d := range dets {
		ins[i] = track.Det{
			Class: d.Class,
			Score: d.Score,
			Box:   track.Box{X: d.Box.X, Y: d.Box.Y, W: d.Box.W, H: d.Box.H},
			AtMS:  ms,
		}
	}
	tracks := a.tracker.Update(ins, now)
	kept := dets[:0]
	for i, d := range dets {
		t := tracks[i]
		if t == nil || !t.Confirmed(aiTrackConfirmHits) {
			a.droppedTransient.Add(1)
			continue
		}
		d.TrackID = t.ID
		if t.FirstMediaMS > 0 {
			d.TrackFirstMS = t.FirstMediaMS
		} else {
			d.TrackFirstMS = t.First.UnixMilli()
		}
		kept = append(kept, d)
	}
	return kept
}

func (r *Runtime) recordAIEvent(a *lensAI, f decode.Frame, dets []ai.Detection) {
	if !r.currentAI(a, f.Gen) {
		return
	}
	// A direct callback can carry a track from a previous policy. Only a
	// tracker already initialized on this stream can attest to an earlier hit.
	foreignTrack := a.gen != f.Gen
	a.beginGeneration(f.Gen)
	now := time.Now().UnixMilli()
	// A detection is also a reason to keep recording in motion mode: a car can
	// sit still enough that the grid never fires. f.Gen is the generation
	// captured when the frame was sampled; a queued callback delivered after a
	// ResetLens or mode switch is stale and the recorder ignores it.
	r.NoteMotionGen(a.lens, f.At, f.Gen)
	// AI target recording only arms on confirmed detections of the enabled
	// classes; pixel motion alone must never open a segment in that mode.
	targetKind := r.targetKindOf(a.lens, dets)
	if !r.currentAI(a, f.Gen) {
		return
	}
	if targetKind != "" {
		a.lastTargetMS.Store(now)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	kind := "object"
	hasPerson := false
	for _, d := range dets {
		if ai.Kind(d.Class) == "person" {
			hasPerson = true
			kind = "person"
			break
		}
	}
	if kind == "object" {
		kind = ai.Kind(dets[0].Class)
	}
	if targetKind == "" {
		// A visible AI class that is not an enabled recording target is still
		// a valid visible event: give it a bounded raw evidence window in AI
		// target mode (KJ-R58-001). targetKind != "" keeps the target policy.
		r.NoteEvidenceGen(a.lens, f.At, kind, f.Gen)
	}
	score := 0.0
	for _, d := range dets {
		if d.Score > score {
			score = d.Score
		}
	}
	payload, _ := json.Marshal(dets)

	// Merge a burst into the open row: one event per sighting, not per frame.
	// Two rules keep the list readable and honest:
	//   - a different kind starts its own event, so a cat crossing the room is
	//     not swallowed by the person event that happens to be open;
	//   - a presence that never stops is cut every two minutes, otherwise an
	//     afternoon of people in the living room collapses into one giant row.
	gap := int64(r.cfg.AI.EventGapSec) * 1000
	if gap <= 0 {
		gap = 20_000
	}
	cur := trackIDs(dets)
	extend := a.extendOpen(now, kind, cur, gap)
	// Snapshot the applied policy for this frame. Only confirmed target frames
	// carry one; other frames of the same row keep the row's snapshot.
	var (
		pol     RecordPolicyView
		polMode string
		polPre  int64
		polPost int64
	)
	if targetKind != "" {
		pol = r.RecordPolicy(a.lens)
		polMode = r.RecordModeState(a.lens).Effective
		if polMode == "" {
			polMode = recorder.ModeAITargets
		}
		polPre = int64(pol.Applied.PreSec) * 1000
		polPost = int64(pol.Applied.PostSec) * 1000
	}
	if !r.currentAI(a, f.Gen) {
		return
	}
	if extend {
		polSame := true
		if targetKind != "" {
			if !a.eventPolHas.Load() {
				// The open row was created before this lens/class had a target
				// policy. Attaching a target window to it would leave the row
				// without a policy snapshot and hide the pre-roll boundary;
				// start a new row instead (KJ-R55-002).
				polSame = false
			} else {
				storedMode, _ := a.eventPolMode.Load().(string)
				polSame = a.eventPolRev.Load() == pol.AppliedRevision && storedMode == polMode &&
					a.eventPolPre.Load() == polPre && a.eventPolPost.Load() == polPost
			}
		}
		if polSame {
			if targetKind != "" {
				// Same episode and policy: the recorder already holds the
				// original first-seen anchor; this frame only moves the tail.
				r.NoteTargetGen(a.lens, f.At, f.At, targetKind, f.Gen)
			}
			if !r.currentAI(a, f.Gen) {
				return
			}
			openID := a.eventID.Load()
			openTracks, _ := a.eventTracks.Load().(idSet)
			a.eventTracks.Store(openTracks.with(cur))
			a.lastFire.Store(now)
			// Only a confirmed target frame moves the last-confirm anchor; an
			// unconfirmed frame of the same row extends the row's display end
			// but must not stretch the policy window (KJ-R40-002).
			var err error
			if targetKind != "" {
				err = r.st.ExtendEventConfirm(ctx, openID, now+8000, f.At.UnixMilli())
			} else {
				err = r.st.ExtendEvent(ctx, openID, now+8000)
				if !r.currentAI(a, f.Gen) {
					return
				}
				if from, to, ok := r.evidenceWindow(a.lens, f.At, now); ok && r.currentAI(a, f.Gen) {
					if eerr := r.st.ExtendEventEvidence(ctx, openID, from, to); eerr != nil {
						r.log.Warn("ai: event evidence extend failed", "lens", a.lens, "err", eerr)
					}
				}
			}
			if err != nil {
				r.log.Warn("ai: event extend failed", "lens", a.lens, "err", err)
			}
			if r.currentAI(a, f.Gen) && r.cfg.Face.Enabled && hasPerson && now-a.lastFaceMS.Load() >= faceExtendEveryMS {
				a.lastFaceMS.Store(now)
				fr := decode.Frame{RGB: append([]byte(nil), f.RGB...), W: f.W, H: f.H, At: f.At}
				go r.recognizeEvent(openID, a.lens, fr, dets)
			}
			return
		}
		// Policy or mode changed mid-event: fall through and start a new row
		// so each event keeps one honest snapshot.
	}
	// The pre-roll anchor is the media timestamp of the first frame on which
	// this sighting was observed (KJ-R55-002). When a policy change forces a
	// new row mid-track, the new window starts with this observation instead
	// of an unreachable old track anchor.
	var targetFirst time.Time
	if targetKind != "" {
		if extend || foreignTrack {
			targetFirst = f.At
		} else {
			targetFirst = r.targetFirstSeen(a.lens, dets, now, f.At)
		}
		r.NoteTargetGen(a.lens, f.At, targetFirst, targetKind, f.Gen)
	}

	if !r.currentAI(a, f.Gen) {
		return
	}
	tr := r.writeThumbResult(a.lens, f, dets)
	thumbAt := time.Now().UnixMilli()
	ev := store.Event{
		LensID:            a.lens,
		Type:              kind,
		Level:             1,
		StartMS:           now - 1500,
		EndMS:             now + 8000,
		Score:             score,
		HasPerson:         hasPerson,
		Detections:        string(payload),
		ThumbPath:         tr.Path,
		ThumbState:        tr.State,
		ThumbError:        tr.Error,
		ThumbUpdatedMS:    thumbAt,
		ThumbFrameMS:      tr.FrameMS,
		ThumbSource:       tr.Source,
		ThumbVerifyEngine: tr.VerifyEngine,
		ThumbVerifyMS:     tr.VerifyMS,
		ThumbQuality:      tr.Quality,
		ThumbHash:         tr.Hash,
		RecordIntent:      r.eventRecordIntent(a.lens, targetKind != ""),
	}
	if targetKind != "" {
		ev.FirstSeenMS = targetFirst.UnixMilli()
		ev.ConfirmMS = f.At.UnixMilli()
		ev.LastConfirmMS = f.At.UnixMilli()
		ev.PolicyPreMS = polPre
		ev.PolicyPostMS = polPost
		ev.PolicyMode = polMode
		ev.PolicyRev = pol.AppliedRevision
		// KJ-R56-001: the anchor is an estimate derived from the decoder's
		// wall-clock read time and the tracker lag, not a proven source-media
		// PTS. Never label it exact until a decoder-anchored mapping exists.
		ev.AnchorQuality = "estimated"
		ev.AnchorSource = "decode_output_clock"
		ev.AnchorReason = "首次有效发现来自解码输出读取时间经跟踪器滞后回推，非源媒体 PTS"
	} else if from, to, ok := r.evidenceWindow(a.lens, f.At, now); ok {
		ev.EvidenceFromMS, ev.EvidenceToMS = from, to
	}
	if !r.currentAI(a, f.Gen) {
		return
	}
	id, err := r.st.InsertEvent(ctx, ev)
	if err != nil {
		r.log.Warn("ai: event insert failed", "lens", a.lens, "err", err)
		return
	}
	if !r.currentAI(a, f.Gen) {
		return
	}
	ev.ID = id
	r.pipeEvent(a.lens)
	if !r.currentAI(a, f.Gen) {
		return
	}
	r.registerEventClip(ev, f.At, kind, f.Gen)
	if !r.currentAI(a, f.Gen) {
		return
	}
	a.eventID.Store(id)
	a.lastFire.Store(now)
	r.scheduleAutoCover(id)
	a.eventStart.Store(now)
	a.eventKind.Store(kind)
	a.eventTracks.Store(cur)
	a.eventPolHas.Store(targetKind != "")
	if targetKind != "" {
		a.eventPolRev.Store(pol.AppliedRevision)
		a.eventPolPre.Store(polPre)
		a.eventPolPost.Store(polPost)
		a.eventPolMode.Store(polMode)
	}
	r.log.Info("ai event", "lens", a.lens, "id", id, "kind", kind, "objects", len(dets), "tracks", len(cur), "score", score)
	// Re-read after the clip request is recorded so the live note carries the
	// initial clip state (KJ-R51).
	if fresh, ferr := r.st.GetEvent(ctx, id); ferr == nil {
		ev = fresh
	}
	if !r.currentAI(a, f.Gen) {
		return
	}
	r.publishEvent(ev)
	if !r.currentAI(a, f.Gen) {
		return
	}
	r.notifyEvent(ev)
	if !r.currentAI(a, f.Gen) {
		return
	}
	r.afterEventThumb(ev, a.lens, tr, f.At)
	if r.currentAI(a, f.Gen) && r.cfg.Face.Enabled && hasPerson {
		// The decoder reuses its frame buffer, so copy before leaving the loop.
		fr := decode.Frame{RGB: append([]byte(nil), f.RGB...), W: f.W, H: f.H, At: f.At}
		go r.recognizeEvent(id, a.lens, fr, dets)
	}
}

// targetKindOf returns the representative enabled AI target class present in
// dets, or "" when none of the confirmed detections is configured to trigger
// recording. Priority is fixed (person, vehicle, pet) so the reported last
// trigger is stable when several classes are in frame together.
func (r *Runtime) targetKindOf(lensID string, dets []ai.Detection) string {
	enabled := r.lensTargetClasses(lensID)
	if len(enabled) == 0 {
		return ""
	}
	var have [3]bool
	for _, d := range dets {
		switch ai.Kind(d.Class) {
		case "person":
			have[0] = true
		case "vehicle":
			have[1] = true
		case "pet":
			have[2] = true
		}
	}
	for _, cls := range enabled {
		switch cls {
		case "person":
			if have[0] {
				return "person"
			}
		case "vehicle":
			if have[1] {
				return "vehicle"
			}
		case "pet":
			if have[2] {
				return "pet"
			}
		}
	}
	return ""
}

// targetFirstSeen maps the tracker's wall-clock first hit back onto the frame
// timeline. Track.First is recorded when the tracker first matched the object
// on an inference pass; the lag between that pass and this frame is subtracted
// exactly once (KJ-R54-001). A track older than the confirmation bound belongs
// to an earlier sighting and is not used to stretch a new event window back in
// time: its anchor is the confirming frame itself.
func (r *Runtime) targetFirstSeen(lensID string, dets []ai.Detection, nowMS int64, at time.Time) time.Time {
	enabled := r.lensTargetClasses(lensID)
	allowed := make(map[string]bool, len(enabled))
	for _, c := range enabled {
		allowed[c] = true
	}
	var earliest int64
	for _, d := range dets {
		if d.TrackFirstMS <= 0 || !allowed[ai.Kind(d.Class)] {
			continue
		}
		if earliest == 0 || d.TrackFirstMS < earliest {
			earliest = d.TrackFirstMS
		}
	}
	atMS := at.UnixMilli()
	if earliest <= 0 || earliest > atMS {
		// No trustworthy media anchor: report the confirming frame rather
		// than inventing pre-roll.
		return at
	}
	// TrackFirstMS is already the media timestamp of the first candidate
	// frame; the tracker carries it from the decoded frame (KJ-R55-002).
	// A track older than the confirmation bound belongs to an earlier
	// episode and must not stretch this event's window back to it.
	if atMS-earliest > r.aiConfirmLagMaxMS() {
		return at
	}
	return time.UnixMilli(earliest)
}

// aiConfirmLagMaxMS is the longest first-hit -> confirmation lag that can
// still be one sighting: a couple of tracking samples for the ordinary path,
// or one supplement interval when the static backstop is enabled. Longer
// lags are old tracks (or an old episode) and must not pull a new event's
// first-seen anchor into the past.
func (r *Runtime) aiConfirmLagMaxMS() int64 {
	r.mu.Lock()
	fps := r.cfg.AI.FPS
	supp := r.cfg.AI.SupplementSec
	r.mu.Unlock()
	// Keep the same validity rule as aiLoop (ai.go ~645): a zero, negative,
	// out-of-range or non-finite FPS falls back to 2 fps. Fractional rates such
	// as 0.5 or 1.5 are legitimate (config allows 0.1–10) and must not be
	// truncated to an integer before dividing (KJ-R55-001).
	if fps <= 0 || fps > 10 || math.IsNaN(fps) || math.IsInf(fps, 0) {
		fps = 2
	}
	periodMS := 1000.0 / fps
	lag := int64(math.Ceil(3*periodMS)) + 2000
	if supp > 0 {
		if s := int64(supp)*1000 + int64(math.Ceil(2*periodMS)) + 2000; s > lag {
			lag = s
		}
	}
	if lag < 2000 {
		lag = 2000
	}
	return lag
}

// aiConfirmExtra is the ring retention the recorder keeps beyond its own
// confirm grace so a delayed confirmation can still reach the first observed
// frame. Start hands this value to recorder.Options.AITargetConfirm.
//
// The retention must cover the same anchor bound targetFirstSeen enforces
// (aiConfirmLagMaxMS): an event anchored at the oldest first hit the runtime
// accepts still needs the configured pre-roll in front of it. The legacy
// formula below only did that while the sampling period was short. At a low AI
// frame rate (or with a long static supplement interval) the anchor outlived
// the ring: the oldest GOP it needed had been evicted, the segment opened at
// the anchor itself and the requested pre-roll was missing (KJ-R65-004).
func (r *Runtime) aiConfirmExtra() time.Duration {
	r.mu.Lock()
	supp := r.cfg.AI.SupplementSec
	fps := r.cfg.AI.FPS
	r.mu.Unlock()
	extra := time.Duration(supp)*time.Second + time.Second
	if fps > 0 {
		extra += time.Duration(2000.0/fps) * time.Millisecond
	}
	lag := time.Duration(r.aiConfirmLagMaxMS()) * time.Millisecond
	if lag > extra {
		extra = lag
	}
	// The historical five minute ceiling stays for the legacy formula, but it
	// must not cut the retention below the anchor bound the event code may
	// actually use (300 s supplement at 0.1 fps is a 322 s bound).
	limit := 5 * time.Minute
	if lag > limit {
		limit = lag
	}
	if extra > limit {
		extra = limit
	}
	return extra
}

// recordRuleEvents stores one event per rule trigger. A dwell fires once per
// stay and a crossing once per crossing, so there is no burst to merge — unlike
// the per-frame detections, which share one open row.
func (r *Runtime) recordRuleEvents(a *lensAI, f decode.Frame, dets []ai.Detection, trig []rules.Trigger) {
	now := time.Now().UnixMilli()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, t := range trig {
		if !r.currentAI(a, f.Gen) {
			return
		}
		// A rule event is a valid visible event: in AI target mode it gets a
		// bounded raw evidence window even when no recording target matched
		// (KJ-R58-001).
		r.NoteEvidenceGen(a.lens, f.At, t.Rule.Kind, f.Gen)
		hit := make([]ai.Detection, 0, len(dets))
		for _, d := range dets {
			if d.TrackID == t.TrackID {
				hit = append(hit, d)
			}
		}
		if len(hit) == 0 {
			hit = dets
		}
		score := 0.0
		hasPerson := false
		for _, d := range hit {
			if d.Score > score {
				score = d.Score
			}
			if ai.Kind(d.Class) == "person" {
				hasPerson = true
			}
		}
		payload, _ := json.Marshal(hit)
		ruleJSON, _ := json.Marshal(map[string]any{
			"rule":     t.Rule,
			"track_id": t.TrackID,
			"detail":   t.Detail,
		})
		if !r.currentAI(a, f.Gen) {
			return
		}
		tr := r.writeThumbResult(a.lens, f, hit)
		ev := store.Event{
			LensID:            a.lens,
			Type:              t.Rule.Kind,
			Level:             1,
			StartMS:           now - 1000,
			EndMS:             now + 6000,
			Score:             score,
			HasPerson:         hasPerson,
			Zones:             string(ruleJSON),
			Detections:        string(payload),
			ThumbPath:         tr.Path,
			ThumbState:        tr.State,
			ThumbError:        tr.Error,
			ThumbUpdatedMS:    time.Now().UnixMilli(),
			ThumbFrameMS:      tr.FrameMS,
			ThumbSource:       tr.Source,
			ThumbVerifyEngine: tr.VerifyEngine,
			ThumbVerifyMS:     tr.VerifyMS,
			ThumbQuality:      tr.Quality,
			ThumbHash:         tr.Hash,
			RecordIntent:      r.eventRecordIntent(a.lens, false),
		}
		if from, to, ok := r.evidenceWindow(a.lens, f.At, now); ok {
			ev.EvidenceFromMS, ev.EvidenceToMS = from, to
		}
		if !r.currentAI(a, f.Gen) {
			return
		}
		id, err := r.st.InsertEvent(ctx, ev)
		if err != nil {
			r.log.Warn("rules: event insert failed", "lens", a.lens, "rule", t.Rule.ID, "err", err)
			continue
		}
		if !r.currentAI(a, f.Gen) {
			return
		}
		ev.ID = id
		r.pipeEvent(a.lens)
		if !r.currentAI(a, f.Gen) {
			return
		}
		r.registerEventClip(ev, f.At, t.Rule.Kind, f.Gen)
		if !r.currentAI(a, f.Gen) {
			return
		}
		r.log.Info("rule event", "lens", a.lens, "id", id, "rule", t.Rule.ID,
			"kind", t.Rule.Kind, "track", t.TrackID, "detail", t.Detail)
		r.scheduleAutoCover(id)
		if fresh, ferr := r.st.GetEvent(ctx, id); ferr == nil {
			ev = fresh
		}
		if !r.currentAI(a, f.Gen) {
			return
		}
		r.publishEvent(ev)
		if !r.currentAI(a, f.Gen) {
			return
		}
		r.notifyEvent(ev)
		if !r.currentAI(a, f.Gen) {
			return
		}
		r.afterEventThumb(ev, a.lens, tr, f.At)
	}
}

// AIStatus reports detector configuration and per-lens progress.
func (r *Runtime) AIStatus() AIStatus {
	libReady := fileExists(r.cfg.AI.RuntimeLib)
	modelReady := fileExists(r.cfg.AI.ModelPath)
	st := AIStatus{
		Enabled:     r.cfg.AI.Enabled,
		Ready:       r.cfg.AI.Enabled && r.aiDet != nil,
		LibReady:    libReady,
		ModelReady:  modelReady,
		Runtime:     ai.Version(),
		ModelPath:   r.cfg.AI.ModelPath,
		MinScore:    r.cfg.AI.MinScore,
		FPS:         r.cfg.AI.FPS,
		EventGapSec: r.cfg.AI.EventGapSec,
		Provider:    ai.NormalizeProvider(r.cfg.AI.Provider),
		Threads:     r.cfg.AI.Threads,
	}
	if r.aiDet != nil {
		// Report where inference really runs, not what the config asked for:
		// an unavailable OpenVINO provider silently lands on CPU.
		st.Provider = r.aiDet.Provider()
		st.Threads = r.aiDet.Threads()
	}
	switch {
	case !r.cfg.AI.Enabled:
		st.Error = "AI 检测在设置里是关闭的"
	case !libReady:
		st.Error = "找不到 ONNX Runtime 库：" + r.cfg.AI.RuntimeLib
	case !modelReady:
		st.Error = "找不到检测模型：" + r.cfg.AI.ModelPath
	case r.aiErr != "":
		st.Error = r.aiErr
	}
	st.Tiles = r.cfg.AI.Tiles
	for _, c := range r.aiConfig().Classes {
		st.Classes = append(st.Classes, ai.Label(c))
	}
	r.mu.Lock()
	runs := make([]*cameraRun, 0, len(r.cams))
	for _, c := range r.cams {
		runs = append(runs, c)
	}
	r.mu.Unlock()
	for _, c := range runs {
		for _, a := range c.ais {
			// One consistent read: the ledger and the frame pointers move
			// together under statMu, so the three balance identities hold for
			// this snapshot even while the loop is mid-frame.
			a.statMu.Lock()
			pending := int64(0)
			if l := a.latest.Load(); l != nil && l != a.consumed.Load() {
				pending = 1
			}
			frames := a.frames.Load()
			skipped := a.skippedStill.Load()
			offers := a.counts.offers.Load()
			replaced := a.counts.replaced.Load()
			inferStart := a.counts.inferStart.Load()
			inferOK := a.counts.inferOK.Load()
			inferFail := a.counts.inferFail.Load()
			processing := a.processing
			inFlight := a.inFlight
			a.statMu.Unlock()
			st.Lenses = append(st.Lenses, AIStat{
				Lens:             a.lens,
				Frames:           frames,
				Events:           a.events.Load(),
				LastScore:        math.Float64frombits(a.lastScore.Load()),
				LastMS:           a.lastMS.Load(),
				LatencyMS:        a.latMS.Load(),
				DroppedStill:     a.droppedStill.Load(),
				DroppedStatic:    a.droppedStatic.Load(),
				SkippedStill:     skipped,
				DroppedTransient: a.droppedTransient.Load(),
				DroppedOutside:   a.droppedOutside.Load(),
				Offers:           offers,
				Replaced:         replaced,
				InferStart:       inferStart,
				InferOK:          inferOK,
				InferFail:        inferFail,
				SupplementSec:    int(a.supp / time.Second),
				FloorRuns:        a.counts.floorRuns.Load(),
				FloorBusy:        a.counts.floorBusy.Load(),
				FloorNew:         a.counts.floorNew.Load(),
				FloorConfirmed:   a.counts.floorLost.Load(),
				FloorEvents:      a.counts.floorEvents.Load(),
				PresenceRuns:     a.counts.presenceRuns.Load(),
				Processing:       processing,
				InFlight:         inFlight,
				Pending:          pending,
			})
		}
	}
	for _, l := range st.Lenses {
		if l.LatencyMS > st.LastInferMS {
			st.LastInferMS = l.LatencyMS
		}
		// The balance is stated, not assumed: a caller that sees balanced=false
		// knows the counters are lying before it quotes any ratio from them.
		st.Conservation = append(st.Conservation, conservationOf(l))
	}
	return st
}

// ErrNoFrame means the lens has no decoded frame yet, so a one-shot detection
// has nothing to look at. It is a "wait a second" condition, not a failure.
var ErrNoFrame = errors.New("该镜头还没有解码帧，稍后再试")

// ErrAIUnavailable means the detector is configured off or failed to load.
var ErrAIUnavailable = errors.New("AI 检测未启用")

// DetectOnce runs the shared detector against the newest buffered frame of one
// lens. It is what the settings page's self-test button calls: a real inference
// with the current model and thresholds, not a simulation.
func (r *Runtime) DetectOnce(ctx context.Context, lens string) ([]ai.Detection, int64, error) {
	dets, _, ms, err := r.detectSnapshot(lens, false)
	return dets, ms, err
}

// DetectPreview annotates exactly the picture used for inference, even if a
// different one was published while the detector was running.
func (r *Runtime) DetectPreview(ctx context.Context, lens string) ([]ai.Detection, []byte, int64, error) {
	return r.detectSnapshot(lens, true)
}

func (r *Runtime) detectSnapshot(lens string, preview bool) ([]ai.Detection, []byte, int64, error) {
	if r.aiDet == nil {
		if r.aiErr != "" {
			return nil, nil, 0, errors.New(r.aiErr)
		}
		return nil, nil, 0, ErrAIUnavailable
	}
	r.mu.Lock()
	var m *lensMotion
	for _, c := range r.cams {
		if mm, ok := c.motions[lens]; ok {
			m = mm
			break
		}
	}
	r.mu.Unlock()
	if m == nil {
		return nil, nil, 0, store.ErrNotFound
	}
	snap := m.lastFrame.Load()
	if snap == nil || len(snap.RGB) == 0 || !r.currentMotion(m, snap.Gen) {
		return nil, nil, 0, ErrNoFrame
	}
	started := time.Now()
	dets, err := detectFrame(r.aiDet, snap.RGB, snap.W, snap.H)
	if err != nil {
		return nil, nil, 0, err
	}
	ms := time.Since(started).Milliseconds()
	var jpg []byte
	if preview {
		jpg, _ = encodeJPEG(*snap, dets, 82)
	}
	if !r.currentMotion(m, snap.Gen) {
		return nil, nil, 0, ErrNoFrame
	}
	return dets, jpg, ms, nil
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// encodeJPEG renders an RGB frame, optionally with detection boxes burned in.
func encodeJPEG(f decode.Frame, dets []ai.Detection, quality int) ([]byte, error) {
	// The decoder pads every frame to a square canvas so the motion grid and
	// the detector see a fixed size. A thumbnail must not inherit that: written
	// as-is it carries black bars, and every 16:9 card either shows the bars or
	// crops the picture. Trim back to the content box and move the boxes with
	// it.
	x0, y0, cw, ch := contentRect(f.RGB, f.W, f.H)
	if cw <= 0 || ch <= 0 {
		x0, y0, cw, ch = 0, 0, f.W, f.H
	}
	img := image.NewRGBA(image.Rect(0, 0, cw, ch))
	for y := 0; y < ch; y++ {
		row := f.RGB[(y+y0)*f.W*3+x0*3:]
		for x := 0; x < cw; x++ {
			i := y*img.Stride + x*4
			img.Pix[i] = row[x*3]
			img.Pix[i+1] = row[x*3+1]
			img.Pix[i+2] = row[x*3+2]
			img.Pix[i+3] = 255
		}
	}
	for _, d := range dets {
		drawBox(img, cropBox(d.Box, f.W, f.H, x0, y0, cw, ch), boxColor(d.Class))
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// cropBox maps a box given in whole-frame normalised coordinates into the
// cropped thumbnail, clipping anything that fell inside the padding.
func cropBox(b ai.Box, fw, fh, x0, y0, cw, ch int) ai.Box {
	if cw <= 0 || ch <= 0 || fw <= 0 || fh <= 0 {
		return b
	}
	px0 := b.X * float64(fw)
	py0 := b.Y * float64(fh)
	px1 := px0 + b.W*float64(fw)
	py1 := py0 + b.H*float64(fh)

	nx0 := (px0 - float64(x0)) / float64(cw)
	ny0 := (py0 - float64(y0)) / float64(ch)
	nx1 := (px1 - float64(x0)) / float64(cw)
	ny1 := (py1 - float64(y0)) / float64(ch)

	clamp := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	nx0, ny0, nx1, ny1 = clamp(nx0), clamp(ny0), clamp(nx1), clamp(ny1)
	if nx1 <= nx0 || ny1 <= ny0 {
		return ai.Box{X: 0, Y: 0, W: 0, H: 0}
	}
	return ai.Box{X: nx0, Y: ny0, W: nx1 - nx0, H: ny1 - ny0}
}

func boxColor(class int) color.RGBA {
	switch ai.Kind(class) {
	case "person":
		return color.RGBA{R: 255, G: 64, B: 64, A: 255}
	case "vehicle":
		return color.RGBA{R: 64, G: 160, B: 255, A: 255}
	case "pet":
		return color.RGBA{R: 255, G: 200, B: 64, A: 255}
	default:
		return color.RGBA{R: 200, G: 200, B: 200, A: 255}
	}
}

func drawBox(img *image.RGBA, b ai.Box, c color.RGBA) {
	x0 := int(b.X * float64(img.Bounds().Dx()))
	y0 := int(b.Y * float64(img.Bounds().Dy()))
	x1 := x0 + int(b.W*float64(img.Bounds().Dx()))
	y1 := y0 + int(b.H*float64(img.Bounds().Dy()))
	const thickness = 3
	for t := 0; t < thickness; t++ {
		for x := x0; x <= x1; x++ {
			setPix(img, x, y0+t, c)
			setPix(img, x, y1-t, c)
		}
		for y := y0; y <= y1; y++ {
			setPix(img, x0+t, y, c)
			setPix(img, x1-t, y, c)
		}
	}
}

func setPix(img *image.RGBA, x, y int, c color.RGBA) {
	if !(image.Point{X: x, Y: y}).In(img.Bounds()) {
		return
	}
	i := y*img.Stride + x*4
	img.Pix[i] = c.R
	img.Pix[i+1] = c.G
	img.Pix[i+2] = c.B
	img.Pix[i+3] = 255
}
