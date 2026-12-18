package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"kanjia/internal/media"
	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

// Event clip capture (KJ-R41).
//
// Every normal video event gets its own short clip: the runtime snapshots the
// recorder's clip ring at the trigger (pre-roll), then collects the frames
// that follow until the post-roll deadline and muxes them into a standalone
// MP4 with the recorder's own fragment writer. It never touches the raw
// recording rules, the target pre-roll ring or the hub/camera locks.
const (
	clipWorkers        = 1
	clipQueueSize      = 32
	clipSessionMaxWall = 4 * time.Second
	clipMaxFrames      = 6000
	clipMaxAudioFrames = 4000
	clipTickInterval   = 500 * time.Millisecond
	clipWriteTimeout   = 60 * time.Second
)

type clipSession struct {
	eventID  int64
	lens     string
	kind     string
	anchorUS int64
	fromUS   int64
	toUS     int64
	postUS   int64
	preUS    int64
	frames   []media.Frame
	audio    []media.Frame
	lastPTS  int64
	done     bool
	created  time.Time
}

type clipJob struct {
	eventID   int64
	lens      string
	anchorMS  int64
	reqFromMS int64
	reqToMS   int64
	frames    []media.Frame
	audio     []media.Frame
}

type clipManager struct {
	rt       *Runtime
	mu       sync.Mutex
	sessions map[string][]*clipSession
	jobs     chan clipJob
	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
	// backfillCursor is the last event ID the historical backfill processed;
	// it walks the backlog id-ascending and wraps when a pass is short.
	backfillCursor int64
}

func newClipManager(rt *Runtime) *clipManager {
	cm := &clipManager{
		rt:       rt,
		sessions: make(map[string][]*clipSession),
		jobs:     make(chan clipJob, clipQueueSize),
		stop:     make(chan struct{}),
	}
	for i := 0; i < clipWorkers; i++ {
		cm.wg.Add(1)
		go cm.worker()
	}
	cm.wg.Add(1)
	go cm.ticker()
	return cm
}

func (cm *clipManager) ticker() {
	defer cm.wg.Done()
	t := time.NewTicker(clipTickInterval)
	defer t.Stop()
	for {
		select {
		case <-cm.stop:
			return
		case <-t.C:
			cm.expire()
		}
	}
}

func (cm *clipManager) expire() {
	now := time.Now()
	var done []*clipSession
	cm.mu.Lock()
	for lens, list := range cm.sessions {
		kept := list[:0]
		for _, s := range list {
			if !s.done && now.Sub(s.created) > time.Duration(s.postUS)+clipSessionMaxWall {
				s.done = true
			}
			if s.done {
				done = append(done, s)
			} else {
				kept = append(kept, s)
			}
		}
		if len(kept) == 0 {
			delete(cm.sessions, lens)
		} else {
			cm.sessions[lens] = kept
		}
	}
	cm.mu.Unlock()
	for _, s := range done {
		cm.submit(s)
	}
}

// feed hands a frame to every active capture session of its lens. It is a
// no-op (one lock, one map lookup) when no event is being captured.
func (cm *clipManager) feed(f media.Frame) {
	cm.mu.Lock()
	list := cm.sessions[f.Lens]
	if len(list) == 0 {
		cm.mu.Unlock()
		return
	}
	var done []*clipSession
	for _, s := range list {
		if s.done {
			continue
		}
		if f.Audio {
			if f.PTS >= s.fromUS-500_000 && f.PTS <= s.toUS+1_000_000 && len(s.audio) < clipMaxAudioFrames {
				s.audio = append(s.audio, f)
			}
			continue
		}
		if len(s.frames) == 0 {
			// A clip must start on a keyframe to be decodable. When the ring
			// was empty at the trigger the next keyframe starts the capture.
			if !f.Keyframe {
				continue
			}
			s.frames = append(s.frames, f)
			s.lastPTS = f.PTS
		} else {
			if len(s.frames) >= clipMaxFrames {
				s.done = true
				done = append(done, s)
				continue
			}
			s.frames = append(s.frames, f)
			s.lastPTS = f.PTS
		}
		if s.lastPTS >= s.toUS {
			s.done = true
			done = append(done, s)
		}
	}
	kept := list[:0]
	for _, s := range list {
		if !s.done {
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		delete(cm.sessions, f.Lens)
	} else {
		cm.sessions[f.Lens] = kept
	}
	cm.mu.Unlock()
	for _, s := range done {
		cm.submit(s)
	}
}

// resetLens finalises capture sessions of a lens whose stream reconnected:
// frames before and after a reconnect must not be spliced into one clip.
func (cm *clipManager) resetLens(lens string) {
	cm.mu.Lock()
	list := cm.sessions[lens]
	delete(cm.sessions, lens)
	for _, s := range list {
		s.done = true
	}
	cm.mu.Unlock()
	for _, s := range list {
		cm.submit(s)
	}
}

// register starts a capture session for a new event: it snapshots the clip
// ring (pre-roll) and collects frames until anchor+post.
func (cm *clipManager) register(ev store.Event, anchor time.Time, kind string) {
	rt := cm.rt
	preUS := int64(rt.cfg.Storage.EventClipPreSec) * 1_000_000
	postUS := int64(rt.cfg.Storage.EventClipPostSec) * 1_000_000
	anchorUS := anchor.UnixMicro()
	if anchorUS <= 0 {
		anchorUS = time.Now().UnixMicro()
	}
	fromUS := anchorUS - preUS
	toUS := anchorUS + postUS
	video, audio := rt.rec.SnapshotClipRing(ev.LensID, anchorUS)
	s := &clipSession{
		eventID: ev.ID, lens: ev.LensID, kind: kind, anchorUS: anchorUS,
		fromUS: fromUS, toUS: toUS, preUS: preUS, postUS: postUS, created: time.Now(),
	}
	for _, f := range video {
		if f.Audio {
			continue
		}
		if len(s.frames) == 0 && !f.Keyframe {
			continue
		}
		s.frames = append(s.frames, f)
		s.lastPTS = f.PTS
	}
	for _, a := range audio {
		if a.PTS >= fromUS-500_000 && a.PTS <= toUS+1_000_000 && len(s.audio) < clipMaxAudioFrames {
			s.audio = append(s.audio, a)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	_ = rt.st.UpdateEventClipMeta(ctx, ev.ID, "", store.EventClipMeta{
		Status: "pending", RequestedFromMS: fromUS / 1000, RequestedToMS: toUS / 1000,
		AnchorMS: anchorUS / 1000, Source: "live_ring", UpdatedMS: time.Now().UnixMilli(),
	})
	cancel()
	if len(s.frames) > 0 && s.lastPTS >= toUS {
		s.done = true
		cm.submit(s)
		return
	}
	cm.mu.Lock()
	cm.sessions[ev.LensID] = append(cm.sessions[ev.LensID], s)
	cm.mu.Unlock()
}

func (cm *clipManager) submit(s *clipSession) {
	job := clipJob{
		eventID: s.eventID, lens: s.lens, anchorMS: s.anchorUS / 1000,
		reqFromMS: s.fromUS / 1000, reqToMS: s.toUS / 1000,
		frames: s.frames, audio: s.audio,
	}
	select {
	case cm.jobs <- job:
	case <-cm.stop:
	default:
		// The queue is bounded on purpose: never block the camera pump on a
		// clip job. Mark it recoverable so the backfill can retry later.
		go func(id int64) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = cm.rt.st.SetEventClipStatus(ctx, id, "recoverable", "queue_full")
		}(job.eventID)
	}
}

func (cm *clipManager) worker() {
	defer cm.wg.Done()
	for {
		select {
		case <-cm.stop:
			return
		case job := <-cm.jobs:
			cm.process(job)
		}
	}
}

func (cm *clipManager) process(job clipJob) {
	rt := cm.rt
	if rt.Stopping() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipWriteTimeout)
	defer cancel()
	base := store.EventClipMeta{
		RequestedFromMS: job.reqFromMS, RequestedToMS: job.reqToMS,
		AnchorMS: job.anchorMS, Source: "live_ring",
	}
	fail := func(reason string) {
		base.Status = "failed"
		base.Error = reason
		base.UpdatedMS = time.Now().UnixMilli()
		_ = rt.st.UpdateEventClipMeta(ctx, job.eventID, "", base)
	}
	if len(job.frames) == 0 {
		fail("no_frames")
		return
	}
	dir := filepath.Join(rt.cfg.ClipsDir(), sanitizeLens(job.lens))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail("mkdir")
		return
	}
	final := filepath.Join(dir, fmt.Sprintf("%d.mp4", job.eventID))
	part := final + ".part"
	audioOn := rt.audioForLens(job.lens)
	res, err := recorder.WriteClip(part, job.frames, job.audio, audioOn)
	if err != nil {
		os.Remove(part)
		rt.log.Warn("event clip mux failed", "event", job.eventID, "lens", job.lens, "err", err)
		fail("mux")
		return
	}
	if res.Frames <= 0 || res.Bytes <= 0 {
		os.Remove(part)
		fail("empty")
		return
	}
	if err := os.Rename(part, final); err != nil {
		os.Remove(part)
		fail("rename")
		return
	}
	actualFromMS := res.StartUS / 1000
	actualToMS := res.EndUS / 1000
	status := "ready"
	if actualFromMS > job.reqFromMS+1000 || actualToMS < job.reqToMS-1000 ||
		job.anchorMS < actualFromMS || job.anchorMS > actualToMS {
		status = "partial"
	}
	base.Status = status
	base.Error = ""
	base.ActualFromMS = actualFromMS
	base.ActualToMS = actualToMS
	base.DurationMS = res.DurationMS
	base.Codec = res.Codec
	base.Width = res.Width
	base.Height = res.Height
	base.Bytes = res.Bytes
	base.UpdatedMS = time.Now().UnixMilli()
	if err := rt.st.UpdateEventClipMeta(ctx, job.eventID, final, base); err != nil {
		rt.log.Warn("event clip record failed", "event", job.eventID, "err", err)
		return
	}
	rt.log.Info("event clip", "event", job.eventID, "lens", job.lens, "status", status,
		"ms", res.DurationMS, "bytes", res.Bytes, "frames", res.Frames)
}

func (cm *clipManager) close() {
	cm.stopOnce.Do(func() {
		close(cm.stop)
	})
	cm.mu.Lock()
	var pending []*clipSession
	for lens, list := range cm.sessions {
		pending = append(pending, list...)
		delete(cm.sessions, lens)
	}
	cm.mu.Unlock()
	if len(pending) > 0 && cm.rt != nil && cm.rt.st != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		for _, s := range pending {
			_ = cm.rt.st.SetEventClipStatus(ctx, s.eventID, "recoverable", "shutdown")
		}
		cancel()
	}
	cm.wg.Wait()
}

// registerEventClip starts the event clip capture for a newly inserted event.
// It is called from every event creation path (motion, AI, rule, object).
func (r *Runtime) registerEventClip(ev store.Event, anchor time.Time, kind string) {
	if r.clips == nil || !r.cfg.Storage.EventClipEnabled {
		return
	}
	if ev.ID <= 0 || ev.LensID == "" {
		return
	}
	if r.rec == nil || !r.rec.LensEnabled(ev.LensID) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = r.st.UpdateEventClipMeta(ctx, ev.ID, "", store.EventClipMeta{
			Status: "blocked", Error: "record_disabled", AnchorMS: anchor.UnixMilli(),
			Source: "live_ring", UpdatedMS: time.Now().UnixMilli(),
		})
		cancel()
		return
	}
	r.clips.register(ev, anchor, kind)
}
