// Package runtime owns the live side of kanjia: it turns database rows into
// camera sessions, routes frames through the hub into the recorder and keeps the
// segment index in sync with what is on disk.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/config"
	"kanjia/internal/face"
	"kanjia/internal/hub"
	"kanjia/internal/livetx"
	"kanjia/internal/miotlib"
	"kanjia/internal/mqttbridge"
	"kanjia/internal/recorder"
	"kanjia/internal/source/misssource"
	"kanjia/internal/source/rtspsource"
	"kanjia/internal/store"
	"kanjia/internal/thumbverify"
	"kanjia/internal/whep"
	"kanjia/internal/xiaomi/miotspec"
	"kanjia/internal/xiaomi/proto"
)

// Runtime is the supervisor of every camera session.
type Runtime struct {
	cfg config.Config
	st  *store.Store
	log *slog.Logger

	hub *hub.Hub
	rec *recorder.Manager
	// lensStates is the per-lens connection/recording state evidence trail
	// (KJ-R65-003): consume() feeds it frames/resets, lensStateLoop() persists
	// transitions only. Nil-safe so tests that build a Runtime directly work.
	lensStates *lensStateTracker
	// clips captures the short independent clip of every normal video event
	// (KJ-R41). It reads the recorder's clip ring and the camera pump frames.
	clips *clipManager
	// thumbs runs the bounded snapshot backfill for events whose trigger
	// frame was unusable (KJ-R51).
	thumbs *thumbManager
	// thumbVerify selects the full-decode JPEG verifier (Go reference or the
	// optional Rust media core helper) for the low-frequency snapshot path.
	thumbVerify     *thumbverify.Verifier
	thumbVerifyOnce sync.Once
	// coverMu guards coverJobs: bounded cover-candidate workbench jobs
	// (KJ-R60-001/002/003). coverSem serializes candidate extraction so the
	// list/detail/SSE paths never run FFmpeg and at most one job decodes at a
	// time.
	coverMu   sync.Mutex
	coverJobs map[string]*coverJobEntry
	coverSem  chan struct{}
	coverInit sync.Once
	// auto cover worker (Round 61, KJ-R60-001)
	autoCoverOnce sync.Once
	autoCoverCh   chan int64
	// autoCoverMu guards autoCoverTried: bounded per-event attempts for the
	// auto cover worker (KJ-R62-001), cleared once an event is decided.
	autoCoverMu    sync.Mutex
	autoCoverTried map[int64]int
	// retMu guards the cross-tick retention cursors (KJ-R60-004): a protected
	// prefix larger than one keyset page must not restart from the beginning
	// on every tick and starve cleanup forever.
	retMu                 sync.Mutex
	retAgeStart, retAgeID int64
	retCapStart, retCapID int64
	capPaused             atomic.Bool
	// recDev is the device id of the recordings filesystem first observed by
	// the capacity safety gate (KJ-R62-005). A change pauses recording.
	recDev atomic.Uint64
	// clipRetryMu guards clipRetry: one in-flight single-event retry per
	// event, so a double click cannot cut the same clip twice (KJ-R46).
	clipRetryMu sync.Mutex
	clipRetry   map[int64]struct{}
	// pipeMu guards pipe: the cheap per-lens pipeline heartbeat (KJ-R42-009).
	pipeMu sync.Mutex
	pipe   map[string]*LensPipelineStats
	lib    *miotlib.Lib
	aiDet  *ai.Detector
	aiErr  string
	// aiFloor bounds the low-frequency supplement passes so N lenses never turn
	// into N concurrent forward passes. Motion-triggered inference does not use
	// it: the supplement is the only caller that yields.
	aiFloor chan struct{}
	mq      *mqttbridge.Bridge

	// lensModeMu guards lensModes: the recording mode each lens asked for
	// (resolved against the global default). The recorder holds the effective
	// mode, which may be motion while AI target recording falls back.
	lensModeMu sync.Mutex
	lensModes  map[string]string
	// fallbackMu guards fallbackSince: when a lens entered motion fallback.
	// A fallback is held for fallbackMinHold before recovering, so a pipeline
	// that flaps between one good and one bad sample cannot switch the
	// recorder's mode every tick.
	fallbackMu    sync.Mutex
	fallbackSince map[string]time.Time
	// policyMu guards lensPolicies: the per-lens AI target rule override and
	// the rule last applied to the recorder (KJ-R36).
	policyMu     sync.Mutex
	lensPolicies map[string]lensPolicyState
	// qualityMu guards the per-camera source quality plan and per-lens switch
	// state used to report recording quality (KJ-R37).
	qualityMu   sync.Mutex
	sourcePlans map[string]sourceQualityPlan
	lensQuality map[string]lensQualityInfo

	// Reload owns removal, unregister and replacement publication in order.
	// PATCH and frame delivery never wait on this lock.
	reloadMu sync.Mutex
	mu       sync.Mutex
	cams     map[string]*cameraRun
	// An RTSP pump that exceeded stopCamera's wait still owns recorder and
	// clip state. A replacement must wait for its exit, even after disable.
	drainingRTSP map[string]chan struct{} // guarded by mu
	token        string

	// stopping flips before teardown so background writers (clip muxing, face
	// recognition) stop touching the database while main closes it.
	stopping atomic.Bool
	stopOnce sync.Once

	// Guarded by diskMu. Advance past conflicts and wrap at the end of the
	// candidate list, so a permanently bad first batch cannot starve later rows.
	archiveStart, archiveID int64

	// WebRTC viewers are negotiated on demand, hence the lazy handle.
	wrtcOnce sync.Once
	wrtc     *whep.Sessions

	refreshToken     string
	tokenDevice      string
	passToken        string
	tokenUserID      int64
	tokenExpires     time.Time
	tokenRefreshedAt time.Time
	tokenErr         string

	// lastRestart is the note the previous process left behind: a planned stop
	// with its reason and time, so this run can explain the gap instead of
	// looking like a crash. Guarded by mu, like the token fields.
	lastRestart      restartNote
	lastRestartGap   time.Duration
	lastRestartKnown bool

	hlsMu sync.Mutex
	hls   map[string]*hlsSession

	// tx shares one H.264 encoder between viewers that ask for the same
	// picture. Nil unless stream.shared_transcode is on: the prototype has to be
	// asked for by name.
	tx *livetx.Hub

	// audioCap remembers what each lens really delivers, learned from the
	// source itself (an RTSP camera only proves it has sound by sending a
	// packet). Guarded by audioMu: sources write it from their own goroutine.
	audioMu  sync.Mutex
	audioCap map[string]bool

	ptzMu sync.Mutex
	ptz   *miotspec.Session

	// missMu guards the MISS cloud session. One session serves every camera on
	// the miss engine; it is rebuilt when the account passToken changes.
	missMu      sync.Mutex
	missSession *proto.Cloud
	missPass    string

	ptzCapsMu sync.Mutex
	ptzCaps   map[string]ptzCapsEntry

	// disksMu guards the SMART cache: the alert loop asks every 30 seconds and
	// each smartctl call is a device command, not a file read.
	disksMu sync.Mutex
	disks   []Disk
	disksAt time.Time

	notifyMu   sync.Mutex
	notifyLast map[string]time.Time

	planMu sync.RWMutex
	plans  map[string]planState

	encMu    sync.Mutex
	enc      EncoderInfo
	encReady bool

	faceMu   sync.Mutex
	faceEng  *face.Engine
	faceErr  error
	faceStat faceStats
	faceLast map[string]time.Time
	// scanMu keeps one backfill pass at a time. The queue would stop two passes
	// from claiming the same event, but the box would still get two decoders'
	// worth of ffmpeg seeks competing with live recording.
	scanMu sync.Mutex
	// scanKick wakes the background consumer when something is enqueued or a
	// pass ends. Buffered with one slot: a pending kick is as good as ten.
	scanKick chan struct{}
	// scanStat is the consumer's own state (running, paused, last error). It is
	// separate from faceStat because that one counts recogniser work, not queue
	// work, and the two answer different questions in the status endpoint.
	scanStat faceWorkerState
	// scanTestEngine and scanTestEvent let a test drive the consumer and the
	// verdict path without an ONNX model on the box. Production leaves both nil
	// and takes the real code path; the test seam is two nil checks, not a
	// strategy layer.
	scanTestEngine func() (*face.Engine, error)
	scanTestEvent  func(context.Context, *face.Engine, store.FaceScanTask) scanOutcome
	// scanTestBusy stands in for "a viewer is watching": the fairness rule is
	// about how long the worker yields, and a test needs to hold that condition
	// steady instead of opening a real WebRTC session.
	scanTestBusy func() bool

	// storage is the identity of the recordings filesystem (device + inode),
	// remembered whenever writing worked. It separates "the recording was
	// deleted" from "the volume is not attached", and it is what stops the
	// recorder from writing a day of video onto the host's system disk when the
	// mount disappears.
	storage storageGuard

	reconcileStateMu sync.Mutex
	lastReconcile    *ReconcileReport

	// diskMu serialises jobs that walk the recordings tree (reconcile sweep and
	// clip backfill); see lockDisk.
	diskMu sync.Mutex

	login loginState

	// camStatus holds the last MIoT status code per camera id. The alert loop
	// reads it to tell "offline" from "never connected".
	camStatus map[string]int
	// camLastOnline is the last time each camera was seen online (status 4).
	// The overview's offline row needs a "last online" time, which the status
	// code alone cannot give: a 0 overwrites the code it replaced (KJ-R47).
	camLastOnline map[string]int64
	alerts        alertWatch
	// alertEnds remembers the newest segment end per lens so a stale read from
	// one pooled SQLite connection cannot raise a gap alert (KJ-R07-009).
	alertEndMu sync.Mutex
	alertEnds  map[string]int64
	// recStatsOverride lets a test drive the recorder side of the alert loop
	// without an ffmpeg pipeline; production leaves it nil and reads the
	// manager. The question it answers — "is a frame going into the open
	// segment right now?" — cannot be answered by the index.
	recStatsOverride func() []recorder.RecorderStats

	// bus carries new events and alerts to the SSE endpoint.
	bus *EventBus

	// stripMu serialises preview-strip builds; the cache-hit path skips it.
	stripMu sync.Mutex

	ctx        context.Context
	httpClient *http.Client
	cancel     context.CancelFunc
	wg         sync.WaitGroup
}

type cameraRun struct {
	id string
	// subMu serialises policy changes on this run only. The frame pump never
	// takes it, so it can finish while its subscriber is being retired.
	subMu          sync.Mutex
	rtsp           bool
	retryRecording atomic.Bool
	// sub is the record-grade subscriber. It is nil for a policy-idle camera
	// (KJ-R69-006): such a camera keeps only the hub opener so viewers can
	// start the upstream on demand.
	sub     *hub.Subscriber
	lenses  []string
	motions map[string]*lensMotion
	ais     map[string]*lensAI
	// done is closed by consume when it exits. While idle it may still track
	// a draining predecessor; no successor pump starts before it closes.
	done chan struct{}
	// idle is true while the run has no record-grade subscriber. Guarded by
	// Runtime.mu.
	idle bool
}

// New creates the supervisor. Nothing is opened until Start.
func New(cfg config.Config, st *store.Store, log *slog.Logger) *Runtime {
	slots := cfg.AI.Concurrency
	if slots < 1 {
		slots = 1
	}
	return &Runtime{cfg: cfg, st: st, log: log, cams: make(map[string]*cameraRun),
		camStatus: make(map[string]int), bus: newEventBus(),
		audioCap:   make(map[string]bool),
		aiFloor:    make(chan struct{}, slots),
		httpClient: &http.Client{Timeout: 10 * time.Second}}
}

// aiFloorSlot takes the shared supplement slot without waiting. The supplement
// is the only thing that yields: a motion-triggered pass always runs, so a busy
// slot means the floor pass is skipped and counted, never queued.
func (r *Runtime) aiFloorSlot() bool {
	if r.aiFloor == nil {
		return true
	}
	select {
	case r.aiFloor <- struct{}{}:
		return true
	default:
		return false
	}
}

func (r *Runtime) aiFloorRelease() {
	if r.aiFloor == nil {
		return
	}
	select {
	case <-r.aiFloor:
	default:
	}
}

// Start opens the MIoT library, starts every enabled camera and launches the
// retention loop. A missing library is not fatal: the HTTP side keeps working so
// the operator can see why nothing is recording.
func (r *Runtime) Start(ctx context.Context) error {
	r.ctx, r.cancel = context.WithCancel(ctx)
	// The tracker must exist before Reload starts any consume() pump: those
	// pumps call noteFrame/noteReset from their own goroutines.
	r.lensStates = newLensStateTracker()
	// Read the note the previous process left before anything else logs, so a
	// planned stop can be explained in the same startup window it caused.
	r.loadRestartNote()

	libPath := filepath.Join(r.cfg.Xiaomi.LibDir, "libmiot_camera_lite.so")
	cred := r.ensureFresh(ctx, r.loadCredentials(ctx))
	r.mu.Lock()
	r.token, r.refreshToken, r.tokenExpires = cred.Token, cred.Refresh, cred.Expires
	r.tokenDevice, r.passToken, r.tokenUserID = cred.Device, cred.PassToken, cred.UserID
	token := cred.Token
	r.mu.Unlock()
	if _, err := os.Stat(libPath); err != nil {
		r.log.Warn("MIoT library not found, cameras will not start", "path", libPath, "err", err)
	} else {
		lib, err := miotlib.Open(libPath)
		if err != nil {
			r.log.Error("MIoT library failed to load", "path", libPath, "err", err)
		} else {
			lib.SetLogger(func(level int, msg string) {
				if level <= 2 {
					r.log.Debug("miotlib", "msg", msg)
				}
			})
			if v := lib.Version(); v != "" {
				r.log.Info("MIoT library loaded", "version", v, "path", libPath)
			}
			if err := lib.Init(r.cfg.Xiaomi.Host, r.cfg.Xiaomi.ClientID, token); err != nil {
				r.log.Error("MIoT library init failed", "host", r.cfg.Xiaomi.Host, "err", err)
			}
			r.lib = lib
		}
	}

	// Ctx ties the upstream sessions to the runtime: shutdown cancels them
	// instead of hoping every subscriber gets closed.
	r.hub = hub.New(hub.Options{Logger: r.log, Ctx: r.ctx})
	if r.cfg.Stream.SharedTranscode {
		// The spawn function needs the hub, so the shared encoder hub is built
		// after it. It is off by default; when off, nothing in this file runs.
		r.tx = livetx.New(livetx.Options{Spawn: r.spawnSharedEncoder, Logger: r.log})
		r.log.Info("live: shared transcode enabled", "audio", r.cfg.Storage.Audio,
			"hint", "compatible viewers of one lens share a single encoder; incompatible requests stay independent")
	}
	if r.cfg.AI.Enabled {
		opt := r.aiConfig()
		if _, err := os.Stat(opt.ModelPath); err != nil {
			r.aiErr = "model not found: " + opt.ModelPath
			r.log.Warn("ai: model missing, detection disabled", "path", opt.ModelPath, "err", err)
		} else if err := ai.Init(opt.LibPath); err != nil {
			r.aiErr = err.Error()
			r.log.Warn("ai: runtime unavailable, detection disabled", "lib", opt.LibPath, "err", err)
		} else if det, err := ai.New(opt); err != nil {
			r.aiErr = err.Error()
			r.log.Warn("ai: detector unavailable, detection disabled", "err", err)
		} else {
			r.aiDet = det
			r.log.Info("ai: detection enabled", "model", opt.ModelPath, "runtime", ai.Version())
		}
	}
	// The baseline for "is this still the recordings volume?" is loaded from the
	// database before the first segment. It has to be the stored identity, not
	// whatever is mounted now: after a reboot with the wrong disk attached, a
	// fresh baseline would adopt it and record onto it.
	r.initStorageGuard(r.ctx)
	// Round 64 (KJ-R64-004): finish or roll back any segment delete a previous
	// process left half done BEFORE the recorder, retention or reconcile can see
	// a segment whose file moved. Only a verified recordings volume is touched.
	if r.storageReadyForCleanup() {
		rctx, rcancel := context.WithTimeout(r.ctx, 30*time.Second)
		r.recoverPendingSegmentDeletes(rctx)
		rcancel()
	} else {
		r.log.Warn("segment delete recovery skipped: recordings volume not verified")
	}
	confirmExtra := r.aiConfirmExtra()
	r.rec = recorder.NewManager(recorder.Options{
		Root:   r.cfg.Storage.RecordingsDir,
		Target: time.Duration(r.cfg.Storage.SegmentSec) * time.Second,
		// A hard ceiling on one file: the time target is only honoured at a
		// keyframe, so a camera that never sends an IDR would otherwise write
		// one file until the disk is full.
		MaxSegmentBytes: int64(r.cfg.Storage.MaxSegmentMB) << 20,
		Logger:          r.log,
		Audio:           r.cfg.Storage.Audio,
		AudioFor:        r.audioForLens,
		AITargetPre:     time.Duration(r.cfg.Storage.AITargetPreSec) * time.Second,
		AITargetPost:    time.Duration(r.cfg.Storage.AITargetPostSec) * time.Second,
		AITargetConfirm: confirmExtra,
		// Refuse to create a segment on a different filesystem than the one the
		// previous segments went to. Without this an unmounted volume silently
		// redirects a day of video onto the host's system disk.
		RootCheck: r.checkStorageRoot,
		OnSegment: func(info recorder.SegmentInfo) {
			r.persistSegment(info)
		},
		ClipPre:          time.Duration(r.cfg.Storage.EventClipPreSec) * time.Second,
		ClipMax:          12 << 20,
		ClipRingDisabled: !r.cfg.Storage.EventClipEnabled,
	})
	// Clip tasks that were in flight when the process stopped become
	// recoverable so the backfill can retry them from real source material.
	_ = r.st.RecoverPendingClips(r.ctx)
	// Round 73 (KJ-R73-002): a clip task that has been pending for longer
	// than stalePendingClipAge lost its worker (silent exit or a dropped
	// status update). Turn it into recoverable so backfill or the user's
	// retry can pick it up instead of leaving it pending forever.
	if n, err := r.st.RecoverStalePendingClips(r.ctx, time.Now().Add(-stalePendingClipAge).UnixMilli()); err == nil && n > 0 {
		r.log.Info("event clips: recovered stale pending tasks", "count", n, "reason", "stale_pending")
	}
	r.clips = newClipManager(r)
	// Snapshot tasks left pending by a previous process can no longer be
	// completed by the bounded worker that owned them; close them honestly so
	// "pending" is never a permanent state (KJ-R51).
	r.thumbVerify = thumbverify.NewVerifier(r.cfg.Storage.ThumbVerifyEngine, r.cfg.Storage.MediaCoreBin)
	// Every pending snapshot task belongs to the previous process: this
	// process has no queue owner for it yet, so even a row touched seconds ago
	// is an orphan and must converge (KJ-R53-004).
	if n, err := r.st.ExpireAllPendingThumbs(r.ctx, "orphaned_restart"); err == nil && n > 0 {
		r.log.Info("event snapshot: expired orphaned pending tasks", "count", n, "reason", "orphaned_restart")
	}
	r.thumbs = newThumbManager(r)

	if err := r.Reload(ctx); err != nil {
		return err
	}
	if r.cfg.MQTT.Enabled && r.cfg.MQTT.Broker != "" {
		b := mqttbridge.New(mqttbridge.Options{
			Broker:   r.cfg.MQTT.Broker,
			ClientID: r.cfg.MQTT.ClientID,
			Username: r.cfg.MQTT.Username,
			Password: r.cfg.MQTT.Password,
			Prefix:   r.cfg.MQTT.Prefix,
			Logger:   r.log,
		})
		if err := b.Start(); err != nil {
			r.log.Warn("mqtt: connect failed, bridge disabled", "broker", r.cfg.MQTT.Broker, "err", err)
		} else {
			r.mq = b
			r.publishDiscovery()
		}
	}
	r.wg.Add(1)
	go r.retentionLoop()
	r.wg.Add(1)
	go r.lensStateLoop()
	r.wg.Add(1)
	go r.capacityLoop()
	r.wg.Add(1)
	go r.recordModeLoop()
	r.wg.Add(1)
	go r.scheduleLoop()
	r.wg.Add(1)
	go r.hlsSweeper()
	r.wg.Add(1)
	go r.tokenLoop()
	r.wg.Add(1)
	go r.alertsLoop()
	// The backfill queue drains on its own: without this, work only moved while
	// somebody held an HTTP request open, so closing the browser stopped it and a
	// retry due at 03:00 waited for the next click.
	r.startFaceWorker()
	// Round 73 (KJ-R73-003): re-cut the clips interrupted by the previous
	// process as soon as the runtime is up, instead of waiting for the hourly
	// pass (which used to scan 8 legacy candidates and log nothing).
	r.wg.Add(1)
	go r.startupClipDrain()
	return nil
}

// publishDiscovery announces every enabled camera to Home Assistant.
func (r *Runtime) publishDiscovery() {
	if r.mq == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cams, err := r.st.ListCameras(ctx)
	if err != nil {
		return
	}
	for _, c := range cams {
		if !c.Enabled {
			continue
		}
		lenses, _ := r.st.ListLenses(ctx, c.ID)
		r.mq.Discover(mqttbridge.Camera{ID: c.ID, Name: c.Name, Model: c.Model, Channels: len(lenses)})
		r.mq.PublishLenses(c.ID, len(lenses))
	}
}

// Stop tears every session down and finalises open segments. The library can
// block inside a network call while a session is being closed, so the whole
// shutdown is time-boxed: losing a clean dlclose is better than hanging
// systemd until it SIGKILLs us.
func (r *Runtime) Stop() { r.stopOnce.Do(r.stop) }

// Stopping reports whether teardown has started. Background writers check it
// before touching the database so they do not race store.Close.
func (r *Runtime) Stopping() bool { return r.stopping.Load() }

func (r *Runtime) stop() {
	r.stopping.Store(true)
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Lock()
	runs := make([]*cameraRun, 0, len(r.cams))
	for _, c := range r.cams {
		runs = append(runs, c)
	}
	r.cams = make(map[string]*cameraRun)
	r.mu.Unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		r.closeAllHLS()
		for _, c := range runs {
			// Closing the subscriber ends consume(), which closes c.done. A
			// policy-idle camera has neither a subscriber nor a pump.
			r.mu.Lock()
			sub := c.sub
			r.mu.Unlock()
			if sub != nil {
				sub.Close()
			}
		}
		if r.tx != nil {
			// Before the hub: a shared encoder holds a viewer subscription, and
			// stopping it first lets the hub see the subscriber go away.
			r.tx.Close()
		}
		if r.rec != nil {
			if r.clips != nil {
				r.clips.close()
			}
			if r.thumbs != nil {
				r.thumbs.close()
			}
			r.rec.Close()
		}
		if r.mq != nil {
			r.mq.Close()
		}
		if r.hub != nil {
			r.hub.Close()
		}
		r.wg.Wait()
		if r.aiDet != nil {
			r.aiDet.Close()
		}
	}()

	// The MIoT library joins its CS2 threads inside miot_camera_free and can
	// block for a long time when the network is unhappy. Segments are written as
	// crash-safe fMP4 fragments, so skipping the unload is safe and keeps
	// systemd restarts snappy. The writers themselves get a much longer budget:
	// cutting them off is what produced "database is closed" in the log.
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		r.log.Warn("shutdown timed out, exiting without unloading the library")
	}
}

// audioForLens answers "should this lens write an audio track". The switch in
// the config is the ceiling; what the camera really sends decides below it.
//
// RTSP used to be a flat "no" because the pull ran with -an. It now asks for the
// track, so the answer starts as "not yet" and flips to true the moment a real
// packet arrives (audioReporter). A camera that never sends sound therefore
// never gets a declared-but-empty track — the failure mode KJ-R12-003, where a
// player shows a silent audio stream for a video-only camera.
func (r *Runtime) audioForLens(lens string) bool {
	if !r.cfg.Storage.Audio {
		return false
	}
	r.audioMu.Lock()
	known, cap := r.audioCap[lens]
	r.audioMu.Unlock()
	if known {
		return cap
	}
	ctx, cancel := context.WithTimeout(r.ctx, 2*time.Second)
	defer cancel()
	// What the camera told us in an earlier run outranks the source kind: a
	// restart used to start every RTSP lens silent until the first packet
	// arrived, which left the first segment after a restart without sound.
	if v, err := r.st.CameraAudioOfLens(ctx, lens); err == nil {
		switch v {
		case store.AudioYes:
			r.rememberAudio(lens, true)
			return true
		case store.AudioNo:
			r.rememberAudio(lens, false)
			return false
		}
	}
	src, err := r.st.CameraSourceOfLens(ctx, lens)
	if err != nil {
		r.log.Warn("recorder: audio capability unknown, keeping the global switch", "lens", lens, "err", err)
		return true
	}
	// An RTSP lens is silent until proven otherwise: the recorder opens the
	// segment before the pull has had time to deliver a packet.
	if src == store.CameraSourceRTSP {
		return false
	}
	return true
}

// cameraAudio reports the learned audio capability of a camera, for the source
// that is about to be opened.
func (r *Runtime) cameraAudio(cameraID string) int {
	ctx, cancel := context.WithTimeout(r.ctx, 2*time.Second)
	defer cancel()
	rows, err := r.st.CameraAudio(ctx, cameraID)
	if err != nil {
		return store.AudioUnknown
	}
	return rows
}

// rememberAudio caches a capability for every lens of one camera.
func (r *Runtime) rememberAudio(lens string, ok bool) {
	r.audioMu.Lock()
	r.audioCap[lens] = ok
	r.audioMu.Unlock()
}

// audioReporter returns the callback an RTSP source calls once it has decoded
// its first audio packet. Every lens of that camera learns the answer, because
// the pull is per camera and the recorder decides per lens. The answer is also
// written to cameras.audio so the next start does not repeat the guess.
func (r *Runtime) audioReporter(cameraID string, lenses []string) func(bool) {
	return func(ok bool) {
		r.audioMu.Lock()
		for _, l := range lenses {
			r.audioCap[l] = ok
		}
		r.audioMu.Unlock()
		ctx, cancel := context.WithTimeout(r.ctx, 3*time.Second)
		defer cancel()
		v := store.AudioNo
		if ok {
			v = store.AudioYes
		}
		if err := r.st.SetCameraAudio(ctx, cameraID, v); err != nil {
			r.log.Warn("rtsp: could not remember the audio capability", "camera", cameraID, "err", err)
		}
		r.log.Info("rtsp: audio capability learned", "lenses", len(lenses), "audio", ok)
	}
}

// Reload reconciles the running sessions with the database.
func (r *Runtime) Reload(ctx context.Context) error {
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	if r.hub == nil || r.Stopping() {
		return nil
	}
	cams, err := r.st.ListCameras(ctx)
	if err != nil {
		return err
	}
	want := make(map[string]store.Camera, len(cams))
	for _, c := range cams {
		if c.Enabled {
			want[c.ID] = c
		}
	}

	r.mu.Lock()
	for id, run := range r.cams {
		if _, ok := want[id]; ok {
			continue
		}
		r.mu.Unlock()
		run.subMu.Lock()
		r.retireCameraLocked(run)
		run.subMu.Unlock()
		r.mu.Lock()
	}
	r.mu.Unlock()

	for id, c := range want {
		r.mu.Lock()
		run, running := r.cams[id]
		r.mu.Unlock()
		if running && !r.replaceOnReload(ctx, c, run) {
			continue
		}
		if err := r.startCamera(ctx, c); err != nil {
			r.log.Error("camera failed to start", "camera", id, "err", err)
		}
	}
	return nil
}

// Decide on retirement under the PATCH lock: a concurrent callback may have
// already reconciled the session without disrupting its viewers.
func (r *Runtime) replaceOnReload(ctx context.Context, c store.Camera, run *cameraRun) bool {
	run.subMu.Lock()
	defer run.subMu.Unlock()
	if run.rtsp {
		if !r.syncRTSPPolicyLocked(run, true) {
			return false
		}
	} else {
		lenses, err := r.st.ListLenses(ctx, c.ID)
		if err != nil {
			r.log.Warn("camera reload: list lenses failed", "camera", c.ID, "err", err)
			return false
		}
		if r.cameraPolicyIdle(c, lenses) == run.idle {
			return false
		}
	}
	return r.retireCameraLocked(run)
}

// Reload owns replacement order and the caller holds run.subMu.
func (r *Runtime) retireCameraLocked(run *cameraRun) bool {
	r.mu.Lock()
	if r.cams[run.id] != run || r.Stopping() {
		r.mu.Unlock()
		return false
	}
	delete(r.cams, run.id)
	r.mu.Unlock()
	r.stopCamera(run)
	return true
}

func (r *Runtime) startCamera(ctx context.Context, c store.Camera) error {
	// RTSP cameras bypass the MIoT library entirely; everything downstream
	// (hub, recorder, motion, AI, events) only ever sees frames.
	if c.Source != store.CameraSourceRTSP && r.lib == nil {
		return errors.New("MIoT library not loaded")
	}
	lenses, err := r.st.ListLenses(ctx, c.ID)
	if err != nil {
		return err
	}
	if len(lenses) == 0 {
		return fmt.Errorf("camera %s has no lenses", c.ID)
	}

	quality := uint8(3)
	recording := false
	audio := r.cfg.Storage.Audio
	var lensIDs []string
	overrides := make(map[string]LensOverrides, len(lenses))
	rawSettings := make(map[string]string, len(lenses))
	// The detection state and the "does any lens want the session" answer are
	// resolved once, by the same function the alert loop and Reload use
	// (KJ-R69-006).
	act := resolveLensActivity(r.cfg.Motion.Enabled, r.cfg.AI.Enabled, c, lenses, r.aiDet != nil)
	detect := act.detect
	states := act.states
	for _, l := range lenses {
		lensIDs = append(lensIDs, l.ID)
		if l.Record && l.Enabled {
			recording = true
		}
		// Preview-only lenses no longer drag the camera's requested quality
		// down: only a lens that records needs the highest tier, and the
		// per-channel plan below gives it its own slot (KJ-R37-001).
		if !(l.Record && l.Enabled) && l.Quality > 0 && uint8(l.Quality) < quality {
			quality = uint8(l.Quality)
		}
		r.setLensQuality(l.ID, lensQualityInfo{
			rtsp:     c.Source == store.CameraSourceRTSP,
			cameraID: c.ID,
			lensID:   l.ID,
			record:   l.Record,
			enabled:  l.Enabled,
			quality:  l.Quality,
		})
		// Apply the persisted switches in both directions. The recorder treats
		// every lens as enabled by default, so a lens stored with record=false
		// has to be disabled here or it silently resumes recording after a
		// daemon restart.
		if c.Source != store.CameraSourceRTSP {
			r.rec.SetLens(l.ID, l.Record && l.Enabled)
		}
		r.setLensRecordModeConfigured(l.ID, l.RecordMode)
		// The lens's own AI target rule (classes, pre/post, fallback) lives in
		// its settings JSON. Without an override it inherits the public rule;
		// a corrupt override is reported and ignored rather than silently
		// switching the lens to the public rule.
		if pol, ok, perr := recorder.ParseLensPolicy(l.Settings); perr != nil {
			r.log.Warn("lens record policy ignored: invalid settings", "lens", l.ID, "err", perr)
			r.setLensPolicyConfigured(l.ID, nil)
		} else if ok {
			p := pol
			r.setLensPolicyConfigured(l.ID, &p)
		} else {
			r.setLensPolicyConfigured(l.ID, nil)
		}
		ov := ParseLensOverrides(l.Settings)
		overrides[l.ID] = ov
		rawSettings[l.ID] = l.Settings
	}

	channels := c.Channels
	if channels <= 0 {
		channels = 1
	}
	if channels < len(lenses) {
		channels = len(lenses)
	}
	addressless := strings.TrimSpace(c.Host) == ""
	plan := cameraQualityPlan(c, c.Model, recording, quality, addressless, r.missCloud() != nil)
	r.setSourcePlan(c.ID, plan)
	r.log.Info("record quality plan", "camera", c.ID, "source", plan.Source,
		"requested", plan.Requested, "capability_known", plan.CapabilityKnown,
		"max", fmt.Sprintf("%dx%d", plan.MaxWidth, plan.MaxHeight), "recording", recording)

	// Every reconnect must build a fresh session: the hub closes the upstream it
	// got, and a Source that has been closed cannot be reused.
	newSource := func() hub.Upstream {
		if c.Source == store.CameraSourceRTSP {
			return rtspsource.New(rtspsource.Config{
				URL:      c.Host,
				Lens:     lensIDs[0],
				Logger:   r.log,
				OnStatus: r.setCameraStatus(c.ID),
				// The pull asks for sound; the callback is what turns the
				// recorder's answer from "RTSP, so probably not" into fact.
				// A camera already known to be silent is not asked again: the
				// extra output would cost a second demux for nothing.
				Audio:   audio && r.cameraAudio(c.ID) != store.AudioNo,
				OnAudio: r.audioReporter(c.ID, lensIDs),
			})
		}
		// A camera imported from the account often has no LAN address at all: the
		// cloud knows it is on another network. The library cannot dial that, but
		// the MISS client can go out through the relay, so "auto" means MISS when
		// there is no address to try.
		if plan.Source == "miss" {
			if cloud := r.missCloud(); cloud != nil {
				if addressless && c.Source != store.CameraSourceMiss {
					r.log.Info("miss: camera has no lan address, using the cloud path", "camera", c.ID)
				}
				missQuality := plan.Requested
				// The MISS client is the only one that can move the motor, and
				// the only one that works without a LAN address. For a camera we
				// can reach on the LAN it is still the newer path, so a session
				// that never produces a frame drops back to the library.
				miss := misssource.New(misssource.Config{
					Cloud:      cloud,
					Region:     r.cfg.Xiaomi.Region,
					DID:        c.DID,
					Model:      c.Model,
					IP:         c.Host,
					Channels:   channels,
					Quality:    missQuality,
					Transport:  c.Transport,
					Audio:      audio,
					LensPrefix: c.ID,
					OnStatus:   r.setCameraStatus(c.ID),
					Log:        r.log,
				})
				if addressless {
					// Falling back to the library here would only trade the
					// client's own backoff loop for a terminal "no local ip".
					return miss
				}
				return newEngineFallback(miss, r.miotSource(c, channels, quality, miotChannelQualities(lenses, channels), audio), r.log, c.ID)
			}
			r.log.Warn("miss: no account session, using the miot library", "camera", c.ID)
		}
		return r.miotSource(c, channels, quality, miotChannelQualities(lenses, channels), audio)
	}

	id := c.ID
	// Every camera keeps an opener registered: a viewer (live, HLS, RTSP,
	// WHEP) subscribes on demand and starts the upstream, and the last viewer
	// leaving stops it again.
	r.hub.Register(id, func() (hub.Upstream, error) { return newSource(), nil })

	// A policy-idle camera (no enabled lens records or detects) gets no
	// record-grade subscriber, so the hub never dials on its own (KJ-R69-006).
	// The opener above stays registered for on-demand viewers.
	idle := !act.active
	run := &cameraRun{id: id, lenses: lensIDs, motions: make(map[string]*lensMotion), ais: make(map[string]*lensAI), idle: idle, rtsp: c.Source == store.CameraSourceRTSP}
	if !idle && !run.rtsp {
		// Exclude unregistered firmware channels before queueing: a drop on
		// one would otherwise arm the shared recording watchdog.
		sub, err := r.hub.Subscribe(run.id, run.lenses...)
		if err != nil {
			r.hub.Unregister(id)
			return err
		}
		run.sub = sub
		run.done = make(chan struct{})
	}
	if !idle && !run.rtsp {
		for lensID := range detect {
			ov := overrides[lensID]
			st := states[lensID]
			withAI := r.aiDet != nil && st.AI
			m := r.startMotion(lensID, withAI, st.Motion, maskOf(ov.Exclude), ov, rawSettings[lensID])
			run.motions[lensID] = m
			if m.ai != nil {
				run.ais[lensID] = m.ai
			}
		}
	}
	// Publish RTSP without a pump. Re-read all switches after publication:
	// a PATCH in the gap has no run to update, and any later PATCH serialises
	// on this run. Never create a detector, subscriber or writer from the old snapshot.
	if run.rtsp {
		run.idle = true
		run.subMu.Lock()
		defer run.subMu.Unlock()
	}
	r.mu.Lock()
	if r.Stopping() {
		r.mu.Unlock()
		if run.sub != nil {
			run.sub.Close()
		}
		r.hub.Unregister(run.id)
		for _, m := range run.motions {
			r.stopMotion(m)
		}
		return context.Canceled
	}
	if run.rtsp {
		run.done = r.drainingRTSP[id]
	}
	r.cams[id] = run
	r.mu.Unlock()
	// Initialize modes before this run's first frame, even if reading its
	// switches needs a retry. Subsequent fallback changes belong to the mode
	// loop: SetLensMode can close a segment under the shared manager lock.
	for _, lensID := range lensIDs {
		r.reconcileLensMode(lensID)
	}
	if run.rtsp {
		r.reconcileRTSPRecordingLocked(run)
		idle = run.idle
	} else if !idle {
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			r.consume(run)
		}()
	}
	r.log.Info("camera started", "camera", id, "did", c.DID, "channels", channels, "lenses", len(lensIDs), "policy_idle", idle)
	return nil
}

// setCameraStatus returns a callback that records the connection state of one
// camera. Both sources report the same codes: 4 while frames flow, 0 when the
// session ends. Alerts treat anything but 4 as offline.
func (r *Runtime) setCameraStatus(id string) func(int) {
	return func(st int) {
		r.log.Info("camera status", "camera", id, "status", st)
		r.mu.Lock()
		if r.camStatus == nil {
			r.camStatus = make(map[string]int)
		}
		if r.camLastOnline == nil {
			r.camLastOnline = make(map[string]int64)
		}
		r.camStatus[id] = st
		if st == 4 {
			r.camLastOnline[id] = time.Now().UnixMilli()
		}
		r.mu.Unlock()
	}
}

func (r *Runtime) stopCamera(c *cameraRun) {
	r.mu.Lock()
	sub, done := c.sub, c.done
	r.mu.Unlock()
	if sub != nil {
		// Closing the subscriber ends consume(), which closes c.done.
		sub.Close()
	}
	r.hub.Unregister(c.id)
	if sub != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			r.log.Warn("camera pump did not finish in time", "camera", c.id)
			if c.rtsp {
				r.mu.Lock()
				select {
				case <-done:
				default:
					if r.drainingRTSP == nil {
						r.drainingRTSP = make(map[string]chan struct{})
					}
					r.drainingRTSP[c.id] = done
				}
				r.mu.Unlock()
			}
		}
	}
	for _, m := range c.motions {
		r.stopMotion(m)
	}
	r.log.Info("camera stopped", "camera", c.id)
}

// consume pumps hub events into the recorder until the subscriber closes.
func (r *Runtime) consume(c *cameraRun) {
	defer func(done chan struct{}) {
		close(done)
		if c.rtsp {
			r.mu.Lock()
			if r.drainingRTSP[c.id] == done {
				delete(r.drainingRTSP, c.id)
			}
			r.mu.Unlock()
		}
	}(c.done)
	known := make(map[string]bool, len(c.lenses))
	for _, id := range c.lenses {
		known[id] = true
	}
	for {
		var ev hub.Event
		select {
		case <-c.sub.Done():
			// The subscriber was closed (camera reload/stop) or the hub dropped
			// it; either way this pump is finished.
			goto done
		case ev = <-c.sub.Events():
		}
		// Done and a buffered event can be ready in the same select.
		select {
		case <-c.sub.Done():
			goto done
		default:
		}
		if ev.Reset {
			// Reopening the upstream retires every lens on this camera. A
			// codec boundary belongs only to its registered channel.
			lenses := c.lenses
			if lens := ev.Frame.Lens; lens != "" {
				if !known[lens] {
					continue
				}
				lenses = []string{lens}
			}
			r.lensStates.noteReset(lenses, ev.Gen)
			for _, lens := range lenses {
				r.rec.ResetLens(lens)
				if r.clips != nil {
					r.clips.resetLens(lens)
				}
			}
			continue
		}
		// Only lenses that exist in the database are recorded; anything else
		// (a firmware that reports extra channels) is ignored instead of
		// producing orphan segments.
		if !known[ev.Frame.Lens] {
			continue
		}
		// Bind compressed input before recorder/clip I/O. A mode change
		// while either writer is busy cannot relabel an old access unit.
		var m *lensMotion
		var gen uint64
		if !ev.Frame.Audio {
			gen = r.rec.LensGeneration(ev.Frame.Lens)
			// SetLensDetection can replace this map or retire the pipeline.
			r.mu.Lock()
			m = c.motions[ev.Frame.Lens]
			r.mu.Unlock()
		}
		r.lensStates.noteFrame(ev.Frame.Lens, ev.Gen, ev.Frame.Audio)
		r.rec.Write(ev.Frame)
		r.pipeFrame(ev.Frame.Lens)
		if r.clips != nil {
			r.clips.feed(ev.Frame)
		}
		if ev.Frame.Audio {
			// The decoder in front of motion detection only understands video.
			continue
		}
		if m != nil {
			m.ext.WriteGen(ev.Frame.Data, ev.Frame.Keyframe, gen)
		}
	}
done:
	if err := c.sub.Err(); err != nil && !errors.Is(err, context.Canceled) {
		r.log.Warn("camera subscriber ended", "camera", c.id, "err", err)
	}
}

func (r *Runtime) persistSegment(info recorder.SegmentInfo) {
	if info.Frames == 0 || info.Bytes == 0 {
		return
	}
	lensID := info.Lens
	if !strings.Contains(lensID, "#") {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seg := store.Segment{
		LensID:    lensID,
		Path:      info.Path,
		StartMS:   info.StartMS,
		EndMS:     info.EndMS,
		Keyframes: info.KeyTimes,
		Bytes:     info.Bytes,
		Codec:     info.Codec,
		Width:     info.Width,
		Height:    info.Height,
		Closed:    info.Closed,
		Error:     info.Error,
	}
	if _, err := r.st.InsertSegment(ctx, seg); err != nil {
		r.log.Warn("segment index insert failed", "path", info.Path, "err", err)
		return
	}
	if info.Error != "" {
		// The row is still inserted: the bytes on disk are playable up to the
		// point the flush failed, and dropping the index would make the file
		// look like an orphan. But the failure must be visible next to the row.
		r.log.Warn("segment stored with a write error",
			"lens", lensID, "path", info.Path, "err", info.Error)
	}
	// Events that fired while this segment was still open can be cut now.
	go r.cutPending(info.Lens, info.StartMS, info.EndMS)
}

// SetToken stores a new MIoT access token. The library only reads the token
// when a session is opened, and re-initialising it in place is unsafe (its CS2
// threads outlive the handshake), so the process restarts instead.
func (r *Runtime) SetToken(ctx context.Context, token string) error {
	if token == "" {
		return fmt.Errorf("access token is empty")
	}
	r.mu.Lock()
	cred := credentials{
		Token: token, Refresh: r.refreshToken, Device: r.tokenDevice,
		PassToken: r.passToken, UserID: r.tokenUserID, Expires: r.tokenExpires,
	}
	r.mu.Unlock()
	r.apply(ctx, cred)
	r.restartSoon("token installed")
	return nil
}

// Stats exposes hub state for /api/system/info.
func (r *Runtime) Stats() []hub.Stats {
	if r.hub == nil {
		return nil
	}
	return r.hub.Stats()
}

// RecorderStats exposes recorder state.
func (r *Runtime) RecorderStats() []recorder.RecorderStats {
	if r.rec == nil {
		return nil
	}
	return r.rec.Stats()
}

// SetLensRecording flips the recording switch at runtime. Switching a
// preview-only lens to recording may need a different upstream tier, so the
// camera's quality plan is re-evaluated (KJ-R39-001).
func (r *Runtime) SetLensRecording(lensID string, on bool) {
	r.qualityMu.Lock()
	info := r.lensQuality[lensID]
	r.qualityMu.Unlock()
	if info.rtsp {
		// The request argument can be older than another committed PATCH.
		// Apply *all* RTSP side effects from one fresh, serialised snapshot.
		r.mu.Lock()
		run := r.cams[info.cameraID]
		r.mu.Unlock()
		if run != nil && run.rtsp {
			run.subMu.Lock()
			r.reconcileRTSPRecordingLocked(run)
			run.subMu.Unlock()
		}
		return
	}
	if r.rec != nil {
		r.rec.SetLens(lensID, on)
	}
	if !on && r.clips != nil {
		r.clips.dropLens(lensID, "record_disabled")
	}
	r.refreshLensQualityPlan(lensID, on)
}

// SetLensRecordMode switches one lens between continuous, motion and AI target
// recording. The mode a lens asked for is remembered so the AI fallback can
// switch the recorder to motion and back without losing the user's choice.
func (r *Runtime) SetLensRecordMode(lensID, mode string) {
	if r.rec == nil {
		return
	}
	r.setLensRecordModeConfigured(lensID, mode)
	r.reconcileLensMode(lensID)
}

// setLensRecordModeConfigured stores the mode a lens asked for without
// touching the recorder.
func (r *Runtime) setLensRecordModeConfigured(lensID, lensMode string) {
	resolved := r.lensRecordMode(lensMode)
	r.lensModeMu.Lock()
	if r.lensModes == nil {
		r.lensModes = make(map[string]string)
	}
	r.lensModes[lensID] = resolved
	r.lensModeMu.Unlock()
}

// reconcileLensMode applies the lens's configured mode to the recorder,
// switching to motion recording while AI target recording is unhealthy and
// the fallback is enabled.
func (r *Runtime) reconcileLensMode(lensID string) {
	if r.rec == nil {
		return
	}
	state := r.RecordModeState(lensID)
	r.updateFallbackSince(lensID, state)
	state = r.RecordModeState(lensID)
	r.rec.SetLensMode(lensID, state.Effective)
}

// RecordModeState describes the configured and effective recording mode of
// one lens, and whether AI target recording is currently falling back to
// motion recording. AIReason is empty when the AI pipeline is healthy and
// otherwise says why it is not: ai_disabled, ai_unavailable, detect_off,
// schedule_paused, no_frames, inference_error or inference_stuck.
// SchedulePaused and MotionReady let pages and alerts tell a policy pause or
// an unusable fallback apart from a recording fault (KJ-R35-003/005).
type RecordModeState struct {
	Configured            string `json:"configured"`
	Effective             string `json:"effective"`
	Applied               string `json:"applied,omitempty"`
	Fallback              bool   `json:"fallback"`
	AIHealthy             bool   `json:"ai_healthy"`
	AIReason              string `json:"ai_reason,omitempty"`
	SchedulePaused        bool   `json:"schedule_paused,omitempty"`
	MotionReady           bool   `json:"motion_ready"`
	PolicySource          string `json:"policy_source,omitempty"`
	PolicyRevision        int64  `json:"policy_revision,omitempty"`
	AppliedPolicyRevision int64  `json:"applied_policy_revision,omitempty"`
	AppliedPolicyAtMS     int64  `json:"applied_policy_at_ms,omitempty"`
}

// Freshness bounds for the AI target health check. A live camera delivers
// frames several times a second; these only have to be short enough that a
// stalled decoder or a stuck inference loop is noticed, and long enough to
// ride over a normal keyframe or reconnect pause.
const (
	aiInputGrace = 15 * time.Second
	aiInferGrace = 30 * time.Second
	// fallbackMinHold is the shortest time a lens stays on motion fallback
	// before it may recover to AI target recording.
	fallbackMinHold = 15 * time.Second
)

// RecordModeState reports the configured and effective mode of one lens.
func (r *Runtime) RecordModeState(lensID string) RecordModeState {
	r.lensModeMu.Lock()
	configured := r.lensModes[lensID]
	r.lensModeMu.Unlock()
	r.mu.Lock()
	defaultMode := r.cfg.Storage.RecordMode
	r.mu.Unlock()
	if configured == "" {
		configured = recorder.NormalizeMode(defaultMode)
	}
	pol, custom := r.lensTargetPolicy(lensID)
	fallbackEnabled := pol.Fallback
	healthy, reason := r.aiTargetsHealth(lensID)
	effective := configured
	fallback := false
	motionReady := r.motionAvailable(lensID)
	// A policy pause or a dead decoder also disables the motion fallback; it
	// must not be advertised as "fallen back, motion will catch it".
	fallbackPossible := reason != "schedule_paused" && reason != "no_frames" && reason != "detect_off"
	now := time.Now()
	r.fallbackMu.Lock()
	since, held := r.fallbackSince[lensID]
	r.fallbackMu.Unlock()
	if configured == recorder.ModeAITargets && fallbackEnabled {
		if !healthy && motionReady && fallbackPossible {
			effective = recorder.ModeMotion
			fallback = true
		} else if held && healthy && motionReady && now.Sub(since) < fallbackMinHold {
			// Recovered: keep the motion fallback for at least fallbackMinHold
			// before trusting the AI pipeline again (recovery hysteresis).
			effective = recorder.ModeMotion
			fallback = true
		}
	}
	applied := ""
	if r.rec != nil {
		applied = r.rec.LensMode(lensID)
	}
	r.policyMu.Lock()
	rev := r.lensPolicies[lensID].Revision
	appliedRev := r.lensPolicies[lensID].AppliedRev
	appliedAt := r.lensPolicies[lensID].AppliedAt
	r.policyMu.Unlock()
	source := "global"
	if custom {
		source = "lens"
	}
	return RecordModeState{
		Configured:            configured,
		Effective:             effective,
		Applied:               applied,
		Fallback:              fallback,
		AIHealthy:             healthy,
		AIReason:              reason,
		SchedulePaused:        reason == "schedule_paused",
		MotionReady:           motionReady,
		PolicySource:          source,
		PolicyRevision:        rev,
		AppliedPolicyRevision: appliedRev,
		AppliedPolicyAtMS:     appliedAt,
	}
}

// updateFallbackSince records when a lens entered motion fallback and clears
// the entry once the lens is back on AI target recording (or no longer
// eligible). It is the only place that mutates fallbackSince; RecordModeState
// itself is read-only, so pages, alerts and polling cannot change behaviour by
// looking (KJ-R36-003).
func (r *Runtime) updateFallbackSince(lensID string, st RecordModeState) {
	enabled := r.lensFallbackEnabled(lensID)
	now := time.Now()
	r.fallbackMu.Lock()
	defer r.fallbackMu.Unlock()
	if st.Configured != recorder.ModeAITargets || !enabled {
		delete(r.fallbackSince, lensID)
		return
	}
	if st.Fallback {
		if r.fallbackSince == nil {
			r.fallbackSince = map[string]time.Time{}
		}
		if _, held := r.fallbackSince[lensID]; !held {
			r.fallbackSince[lensID] = now
		}
		return
	}
	if since, held := r.fallbackSince[lensID]; held {
		if !st.AIHealthy || !st.MotionReady || now.Sub(since) >= fallbackMinHold {
			delete(r.fallbackSince, lensID)
		}
	}
}

// motionAvailable reports whether the motion pipeline of this lens can
// actually open a recording right now: the detector is enabled, the schedule
// allows it and decoded frames are arriving. Fallback is only claimed when
// this is true (KJ-R35-003).
func (r *Runtime) motionAvailable(lensID string) bool {
	r.mu.Lock()
	var m *lensMotion
	for _, c := range r.cams {
		if x := c.motions[lensID]; x != nil {
			m = x
			break
		}
	}
	r.mu.Unlock()
	if m == nil || !m.motionOn.Load() || !planAllows(m.planMotion.Load()) {
		return false
	}
	last := m.lastFrameMS.Load()
	return last > 0 && time.Now().UnixMilli()-last <= aiInputGrace.Milliseconds()
}

// RecordModeStates returns the state for every lens the runtime knows about.
func (r *Runtime) RecordModeStates() map[string]RecordModeState {
	r.lensModeMu.Lock()
	ids := make([]string, 0, len(r.lensModes))
	for id := range r.lensModes {
		ids = append(ids, id)
	}
	r.lensModeMu.Unlock()
	out := make(map[string]RecordModeState, len(ids))
	for _, id := range ids {
		out[id] = r.RecordModeState(id)
	}
	return out
}

// aiTargetsHealth reports whether the AI pipeline of a lens can drive AI
// target recording, and if not, why. A healthy detector that saw nothing (a
// quiet scene, or a motion-gated frame with nothing moving) is still healthy:
// the check uses real progress heartbeats - decoded frames arriving, frames
// offered to the loop, inference starting and succeeding - not event counts
// (KJ-R35-003). Zero events is never a failure.
func (r *Runtime) aiTargetsHealth(lensID string) (bool, string) {
	r.mu.Lock()
	enabled := r.cfg.AI.Enabled
	aiDet := r.aiDet
	aiErr := r.aiErr
	var a *lensAI
	var m *lensMotion
	for _, c := range r.cams {
		if x := c.ais[lensID]; x != nil {
			a = x
		}
		if y := c.motions[lensID]; y != nil {
			m = y
		}
	}
	r.mu.Unlock()
	if !enabled {
		return false, "ai_disabled"
	}
	if aiDet == nil || aiErr != "" {
		return false, "ai_unavailable"
	}
	if a == nil || m == nil {
		return false, "detect_off"
	}
	// Only the AI detection schedule decides whether the AI pipeline is
	// allowed to run. Whether the motion detector is scheduled is a separate
	// question answered by motionAvailable for the fallback.
	if !planAllows(m.planAI.Load()) {
		return false, "schedule_paused"
	}
	now := time.Now().UnixMilli()
	// A just-(re)built decode pipeline needs a few seconds to spawn ffmpeg and
	// reach its first frame. Missing frames within the startup grace are normal
	// startup, not a decoder failure.
	inStartup := m.startedMS > 0 && now-m.startedMS < aiInputGrace.Milliseconds()
	if last := m.lastFrameMS.Load(); last == 0 {
		if inStartup {
			return false, "starting"
		}
		return false, "no_frames"
	} else if now-last > aiInputGrace.Milliseconds() {
		return false, "no_frames"
	}
	if a.failStreak.Load() >= aiUnhealthyFailStreak {
		return false, "inference_error"
	}
	if last := a.lastOfferMS.Load(); last == 0 {
		if inStartup {
			return false, "starting"
		}
		return false, "no_frames"
	} else if now-last > aiInputGrace.Milliseconds() {
		return false, "no_frames"
	}
	// An inference ask newer than the last success that has stayed unanswered
	// past the grace window means the loop is stuck.
	start, ok := a.lastStartMS.Load(), a.lastOKMS.Load()
	if start > ok && now-start > aiInferGrace.Milliseconds() {
		return false, "inference_stuck"
	}
	// Every offered frame is either inspected or deliberately skipped by the
	// loop. If the newest offer has not been followed by either for the whole
	// grace window while offers keep arriving, the worker is gone or wedged.
	progress := start
	if skip := a.lastSkipMS.Load(); skip > progress {
		progress = skip
	}
	if last := a.lastOfferMS.Load(); progress < last && now-progress > aiInferGrace.Milliseconds() {
		return false, "inference_stuck"
	}
	return true, ""
}

// aiTargetsHealthy reports only the healthy bit of aiTargetsHealth.
func (r *Runtime) aiTargetsHealthy(lensID string) bool {
	ok, _ := r.aiTargetsHealth(lensID)
	return ok
}

// recordModeLoop re-evaluates the AI target fallback so a lens switches to
// motion recording when inference keeps failing and returns to AI target
// recording once the pipeline is healthy again.
func (r *Runtime) recordModeLoop() {
	defer r.wg.Done()
	retrySlots := make(chan struct{}, 2)
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-t.C:
			r.retryRTSPRecording(retrySlots)
			r.lensModeMu.Lock()
			ids := make([]string, 0, len(r.lensModes))
			for id := range r.lensModes {
				ids = append(ids, id)
			}
			r.lensModeMu.Unlock()
			for _, id := range ids {
				r.reconcileLensMode(id)
			}
		}
	}
}

// lensRecordMode resolves the per-lens mode against the global default.
func (r *Runtime) lensRecordMode(lensMode string) string {
	if lensMode != "" {
		return recorder.NormalizeMode(lensMode)
	}
	return recorder.NormalizeMode(r.cfg.Storage.RecordMode)
}

// NoteMotion tells the recorder that something moved in front of a lens. Motion
// mode uses it to open and close segments. It is the current-generation form;
// frame callbacks use NoteMotionGen with the generation captured at sampling.
func (r *Runtime) NoteMotion(lensID string, at time.Time) {
	if r.rec != nil {
		r.rec.NoteMotion(lensID, at)
	}
}

// NoteMotionGen is NoteMotion for a notification belonging to generation gen.
func (r *Runtime) NoteMotionGen(lensID string, at time.Time, gen uint64) {
	if r.rec != nil {
		r.rec.NoteMotionGen(lensID, at, gen)
	}
}

// NoteTarget tells the recorder that a confirmed AI target of the given kind
// is active in front of a lens. Only AI target mode records on it.
func (r *Runtime) NoteTarget(lensID string, at, firstSeen time.Time, kind string) {
	if r.rec != nil {
		r.rec.NoteTarget(lensID, at, firstSeen, kind)
	}
}

// NoteTargetGen is NoteTarget for a notification belonging to generation gen.
func (r *Runtime) NoteTargetGen(lensID string, at, firstSeen time.Time, kind string, gen uint64) {
	if r.rec != nil {
		r.rec.NoteTargetGen(lensID, at, firstSeen, kind, gen)
	}
}

// NoteEvidence tells the recorder that a valid visible event which is not an
// AI target needs a bounded raw evidence window (KJ-R58-001). Only AI target
// mode acts on it; motion mode arms through NoteMotion and continuous mode
// always writes.
func (r *Runtime) NoteEvidence(lensID string, at time.Time, kind string) {
	if r.rec != nil {
		r.rec.NoteEvidence(lensID, at, kind)
	}
}

// NoteEvidenceGen is NoteEvidence for a notification belonging to generation gen.
func (r *Runtime) NoteEvidenceGen(lensID string, at time.Time, kind string, gen uint64) {
	if r.rec != nil {
		r.rec.NoteEvidenceGen(lensID, at, kind, gen)
	}
}

// evidenceWindow returns the raw-evidence window the recorder actually arms
// for a non-target visible event in AI target mode (KJ-R59-002): the resolved
// applied pre-roll before the trigger frame f.At and the applied post-roll
// after the current trigger moment. ok is false when the lens is not in AI
// target mode (continuous/motion protect through their own recording or the
// event display window).
func (r *Runtime) evidenceWindow(lensID string, at time.Time, nowMS int64) (fromMS, toMS int64, ok bool) {
	if r.rec == nil || !r.rec.LensEnabled(lensID) {
		return 0, 0, false
	}
	if r.RecordModeState(lensID).Effective != recorder.ModeAITargets {
		return 0, 0, false
	}
	// Use the policy snapshot the recorder actually applied, not the intended
	// rule: a pending/unapplied change must not widen the persisted evidence
	// window (KJ-R60-005).
	pol := r.RecordPolicy(lensID).Applied
	pre := int64(pol.PreSec) * 1000
	post := int64(pol.PostSec) * 1000
	if pre < 0 {
		pre = 0
	}
	if post < 0 {
		post = 0
	}
	_ = nowMS // kept for callers; the window uses the same frame clock as recorder.NoteEvidence
	return at.UnixMilli() - pre, at.UnixMilli() + post, true
}

// eventRecordIntent snapshots the recording obligation an event was created
// under (KJ-R58-001). A target event is recorded as "target", everything else
// follows the effective mode of the lens (evidence = ai_targets non-target,
// motion, continuous) or "none" when recording is off for the lens.
func (r *Runtime) eventRecordIntent(lensID string, target bool) string {
	if r.rec == nil || !r.rec.LensEnabled(lensID) {
		return "none"
	}
	if target {
		return "target"
	}
	switch r.RecordModeState(lensID).Effective {
	case recorder.ModeContinuous:
		return "continuous"
	case recorder.ModeMotion:
		return "motion"
	case recorder.ModeAITargets:
		return "evidence"
	}
	return "none"
}

// ApplyConfig swaps in a new configuration and restarts every camera session so
// the detectors pick up new thresholds. Segment length is fixed when the
// recorder is built, so changing it needs a daemon restart.
func (r *Runtime) ApplyConfig(ctx context.Context, cfg config.Config) error {
	r.mu.Lock()
	r.cfg = cfg
	r.mu.Unlock()
	if r.clips != nil && !cfg.Storage.EventClipEnabled {
		r.clips.dropAll("clip_disabled")
	}
	// Do not tear the camera sessions down and reopen them in the same process:
	// the MIoT library's CS2 threads outlive miot_camera_free(), and re-opening a
	// camera right after closing one has crashed the process (SIGSEGV inside the
	// library). A clean exit + systemd restart is slower by a second or two but
	// cannot corrupt the session state, and it picks up every setting at once —
	// including the ones that are read only at startup.
	r.restartSoon("settings changed")
	return nil
}

// retentionLoop deletes expired segments and keeps the volume under the water
// mark.
func (r *Runtime) retentionLoop() {
	defer r.wg.Done()
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	tick := 0
	reconciled := false
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-t.C:
			r.enforceRetention()
			// Hourly housekeeping: the segments/events tables are churned by
			// deletes, and SQLite only reuses those pages after a checkpoint.
			tick++
			// Adopt recording files the index never learned about (a failed
			// INSERT used to leave them invisible to playback and retention).
			// First sweep waits one tick so startup is not competing with it.
			if !reconciled || tick%12 == 0 {
				reconciled = true
				rctx, rcancel := context.WithTimeout(r.ctx, 3*time.Minute)
				if _, err := r.ReconcileRecordings(rctx, false); err != nil {
					r.log.Warn("recordings reconcile failed", "err", err)
				}
				rcancel()
			}
			if tick%12 == 0 {
				pctx, pcancel := context.WithTimeout(r.ctx, 30*time.Second)
				r.recoverPendingSegmentDeletes(pctx)
				pcancel()
				// Archive before retention so a segment that is about to age out
				// still gets its copy when archive_after_days < retain_days.
				r.archiveLoopTick(r.ctx)
				ctx, cancel := context.WithTimeout(r.ctx, time.Minute)
				if err := r.st.Maintain(ctx); err != nil {
					r.log.Warn("store maintenance failed", "err", err)
				}
				// Sessions pile up every time a client logs in; expired rows are
				// dead weight and show up in the "登录设备" list.
				if n, err := r.st.DeleteExpiredTokens(ctx, time.Now().UnixMilli()); err != nil {
					r.log.Warn("token prune failed", "err", err)
				} else if n > 0 {
					r.log.Info("tokens pruned", "count", n)
				}
				// Lens state evidence is bounded to 30 days / the newest 10000 rows
				// (KJ-R65-003): it is diagnostics, not a history to keep forever.
				if n, err := r.st.PruneLensStateEvents(ctx, int64(store.LensStateRetentionDays)*24*int64(time.Hour/time.Millisecond), store.LensStateMaxRows); err != nil {
					r.log.Warn("lens state prune failed", "err", err)
				} else if n > 0 {
					r.log.Info("lens state pruned", "count", n)
				}
				cancel()
				r.sweepCache(r.ctx)
				// Round 73 (KJ-R73-002): a clip task stuck in a non-terminal
				// state past the age threshold lost its worker; make it
				// recoverable so the backfill or a manual retry can finish it.
				if n, err := r.st.RecoverStalePendingClips(r.ctx, time.Now().Add(-stalePendingClipAge).UnixMilli()); err != nil {
					r.log.Warn("stale pending clip recovery failed", "err", err)
				} else if n > 0 {
					r.log.Info("event clips: recovered stale pending tasks", "count", n, "reason", "stale_pending")
				}
				// Events whose clip never got cut (restart, unindexed segment)
				// would otherwise stay without a downloadable slice forever.
				bctx, bcancel := context.WithTimeout(r.ctx, 2*time.Minute)
				r.backfillRecent(bctx)
				bcancel()
			}
		}
	}
}

// CapacityPaused reports whether recording writes are paused because the
// recordings volume is over its safety reserve (KJ-R60-004).
func (r *Runtime) CapacityPaused() bool { return r.capPaused.Load() }

func (r *Runtime) enforceRetention() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	r.enforceEventRetention(ctx)

	nowMS := time.Now().UnixMilli()
	// Raw evidence of live events is protected from ordinary retention
	// (KJ-R58-002): a segment intersecting an event's evidence window stays
	// while the event row exists. Event retention itself still runs above, so
	// protection is bounded by the event lifetime, not pinned forever.
	prot, perr := r.st.EventProtection(ctx, 0, nowMS+1)
	if perr != nil {
		// KJ-R59-001 fail-safe: without a trustworthy protection map we cannot
		// tell which segments belong to live events. Skip raw retention this
		// tick instead of deleting evidence, and leave a visible alert.
		r.log.Warn("event protection query failed; raw retention skipped", "err", perr)
		r.raiseAlert(ctx, store.Alert{Kind: AlertDiskLow, Subject: "retention",
			Detail: "事件保护窗口查询失败，本轮暂停原始录像清理以避免误删证据", LastMS: nowMS})
		r.capacitySafetyTick(ctx)
		return
	}
	protMap := map[string][][2]int64{}
	for _, p := range prot {
		protMap[p.LensID] = append(protMap[p.LensID], [2]int64{p.FromMS, p.ToMS})
	}
	overlaps := func(lens string, fromMS, toMS int64) bool {
		for _, iv := range protMap[lens] {
			if iv[0] < toMS && iv[1] > fromMS {
				return true
			}
		}
		return false
	}
	// protected re-checks the store right before a candidate is deleted, so an
	// event created after the sweep snapshot still protects its segment
	// (KJ-R59-001 TOCTOU). A failed re-check keeps the segment.
	protected := func(seg store.Segment) bool {
		if overlaps(seg.LensID, seg.StartMS, seg.EndMS) {
			return true
		}
		fresh, err := r.st.EventProtection(ctx, seg.StartMS, seg.EndMS)
		if err != nil {
			r.log.Warn("event protection re-check failed; keeping segment", "id", seg.ID, "err", err)
			return true
		}
		for _, p := range fresh {
			if p.LensID == seg.LensID && p.FromMS < seg.EndMS && p.ToMS > seg.StartMS {
				return true
			}
		}
		return false
	}
	root := filepath.Clean(r.cfg.Storage.RecordingsDir)
	onRecordingsVolume := func(path string) bool {
		if path == "" || root == "" || root == "." {
			return false
		}
		rel, err := filepath.Rel(root, filepath.Clean(path))
		if err != nil {
			return false
		}
		return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}

	// Age retention: keyset walk with a cross-tick cursor (KJ-R60-004) so a
	// protected prefix larger than one page cannot starve cleanup forever.
	if days := r.cfg.Storage.RetainDays; days > 0 {
		cut := time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
		removed := 0
		r.retMu.Lock()
		cs, ci := r.retAgeStart, r.retAgeID
		r.retMu.Unlock()
		for page := 0; page < 200; page++ {
			segs, err := r.st.SegmentsBeforeAfter(ctx, cut, 500, cs, ci)
			if err != nil {
				r.log.Warn("retention query failed", "err", err)
				break
			}
			if len(segs) == 0 {
				cs, ci = -1, 0
				break
			}
			for _, seg := range segs {
				cs, ci = seg.StartMS, seg.ID
				if !seg.Closed {
					continue
				}
				if protected(seg) {
					continue
				}
				if r.removeSegment(ctx, seg) {
					removed++
				}
			}
			if len(segs) < 500 {
				cs, ci = -1, 0
				break
			}
		}
		r.retMu.Lock()
		r.retAgeStart, r.retAgeID = cs, ci
		r.retMu.Unlock()
		if removed > 0 {
			r.log.Info("retention removed segments", "count", removed, "days", days)
		}
	}

	// capacityState reports whether the recordings volume is over its safety
	// threshold. known=false means the volume size could not be read: the
	// caller keeps the current pause state instead of guessing.
	capacityState := func() (over bool, known bool, free, total uint64) {
		free, total = diskFree(r.cfg.Storage.RecordingsDir)
		if total == 0 {
			return false, false, 0, 0
		}
		usedPct := 100 - int(free*100/total)
		minFree := uint64(r.cfg.Storage.MinFreeGB) * 1024 * 1024 * 1024
		return usedPct >= r.cfg.Storage.WaterPercent || free <= minFree, true, free, total
	}

	// Capacity reclaim: keyset walk with a cross-tick cursor, bounded per tick
	// and limited to segments on the recordings volume (deleting an archived
	// copy on another volume does not free the volume that is full).
	r.retMu.Lock()
	cs, ci := r.retCapStart, r.retCapID
	r.retMu.Unlock()
	removedTotal, protectedSkipped := 0, 0
	for page := 0; page < 200; page++ {
		over, known, _, _ := capacityState()
		if !known || !over {
			cs, ci = -1, 0
			break
		}
		segs, err := r.st.OldestSegmentsAfter(ctx, 20, cs, ci)
		if err != nil {
			r.log.Warn("retention query failed", "err", err)
			break
		}
		if len(segs) == 0 {
			cs, ci = -1, 0
			break
		}
		for _, seg := range segs {
			cs, ci = seg.StartMS, seg.ID
			if !seg.Closed {
				continue
			}
			if !onRecordingsVolume(seg.Path) {
				continue
			}
			if protected(seg) {
				protectedSkipped++
				continue
			}
			if r.removeSegment(ctx, seg) {
				removedTotal++
			}
		}
		if len(segs) < 20 {
			cs, ci = -1, 0
			break
		}
	}
	r.retMu.Lock()
	r.retCapStart, r.retCapID = cs, ci
	r.retMu.Unlock()
	if removedTotal > 0 {
		r.log.Info("retention capacity reclaim removed segments", "count", removedTotal)
	}

	_ = removedTotal
	_ = protectedSkipped
	r.capacitySafetyTick(ctx)
}

// capacityLoop runs the hard capacity safety gate independently from the
// five-minute retention cycle (KJ-R61-004): recording must stop before the
// volume is completely full even when reclaim is slow or blocked.
func (r *Runtime) capacityLoop() {
	defer r.wg.Done()
	r.capacitySafetyTick(r.ctx)
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-t.C:
			r.capacitySafetyTick(r.ctx)
		}
	}
}

// capacitySafetyTick pauses recording writes when the recordings volume is at
// or below its hard safety reserve, and resumes only after a clear recovery
// margin (hysteresis). An unknown volume state (mount/stat failure) is treated
// conservatively as unsafe and pauses recording.
func (r *Runtime) capacitySafetyTick(ctx context.Context) {
	nowMS := time.Now().UnixMilli()
	free, total := diskFree(r.cfg.Storage.RecordingsDir)
	minFree := uint64(r.cfg.Storage.MinFreeGB) * 1024 * 1024 * 1024
	if minFree == 0 {
		minFree = 1 << 30
	}
	hysteresis := total / 100
	if hysteresis < 256<<20 {
		hysteresis = 256 << 20
	}
	if total == 0 {
		if r.capPaused.CompareAndSwap(false, true) {
			if r.rec != nil {
				r.rec.SetPaused(true, "capacity")
			}
			r.log.Warn("capacity safety: recordings volume state unknown, recording paused")
		}
		r.raiseAlert(ctx, store.Alert{Kind: AlertDiskLow, Subject: "retention",
			Detail: "录像卷容量状态未知（挂载或磁盘统计失败），录制已暂停以确保安全", LastMS: nowMS})
		return
	}
	// KJ-R62-005/KJ-R63-005: the safety gate must be looking at the same
	// filesystem it measured the reserve on. The expected identity (device id
	// + mount point) is persisted on first successful observation, so a cold
	// start after a remount/swap is detected as well.
	dev, dok := diskDevice(r.cfg.Storage.RecordingsDir)
	if !dok {
		if r.capPaused.CompareAndSwap(false, true) {
			if r.rec != nil {
				r.rec.SetPaused(true, "capacity")
			}
			r.log.Warn("capacity safety: recordings volume device unavailable, recording paused")
		}
		r.raiseAlert(ctx, store.Alert{Kind: AlertDiskLow, Subject: "retention",
			Detail: "录像卷设备状态未知（挂载或磁盘统计失败），录制已暂停以确保安全", LastMS: nowMS})
		return
	}
	mount, mok := diskMount(r.cfg.Storage.RecordingsDir)
	if !mok {
		if r.capPaused.CompareAndSwap(false, true) {
			if r.rec != nil {
				r.rec.SetPaused(true, "capacity")
			}
			r.log.Warn("capacity safety: recordings volume mount point unavailable, recording paused")
		}
		r.raiseAlert(ctx, store.Alert{Kind: AlertDiskLow, Subject: "retention",
			Detail: "录像卷挂载点状态未知，录制已暂停以确保安全", LastMS: nowMS})
		return
	}
	curVol := recordingVolume{Dev: dev, Mount: mount}
	exp, vstate := r.loadExpectedVolume()
	switch vstate {
	case volumeMissing:
		if err := r.saveExpectedVolume(curVol); err != nil {
			if r.capPaused.CompareAndSwap(false, true) {
				if r.rec != nil {
					r.rec.SetPaused(true, "capacity")
				}
				r.log.Warn("capacity safety: cannot record recordings volume identity, recording paused", "err", err)
			}
			r.raiseAlert(ctx, store.Alert{Kind: AlertDiskLow, Subject: "retention",
				Detail: "无法记录录像卷身份（磁盘可能只读或权限异常），录制已暂停以确保安全", LastMS: nowMS})
			return
		}
	case volumeOK:
		if exp.Dev != dev || exp.Mount != mount {
			if r.capPaused.CompareAndSwap(false, true) {
				if r.rec != nil {
					r.rec.SetPaused(true, "capacity")
				}
				r.log.Warn("capacity safety: recordings volume identity changed, recording paused",
					"old_dev", exp.Dev, "new_dev", dev, "old_mount", exp.Mount, "new_mount", mount)
			}
			r.raiseAlert(ctx, store.Alert{Kind: AlertDiskLow, Subject: "retention",
				Detail: "录像卷设备或挂载点发生变化（可能重新挂载或更换磁盘），录制已暂停以确保安全；恢复原卷后自动继续", LastMS: nowMS})
			return
		}
	default:
		// KJ-R64-004: a corrupt or unreadable identity is not a fresh install.
		// Fail closed instead of adopting whatever disk is mounted right now.
		if r.capPaused.CompareAndSwap(false, true) {
			if r.rec != nil {
				r.rec.SetPaused(true, "capacity")
			}
			r.log.Warn("capacity safety: recordings volume identity state is unusable, recording paused",
				"state", vstate.String())
		}
		r.raiseAlert(ctx, store.Alert{Kind: AlertDiskLow, Subject: "retention",
			Detail: volumeStateReason(vstate) + "，录制已暂停以确保安全", LastMS: nowMS})
		return
	}
	usedPct := 100 - int(free*100/maxUint64(total, 1))
	if r.capPaused.Load() {
		if free >= minFree+hysteresis && usedPct < r.cfg.Storage.WaterPercent {
			if r.capPaused.Swap(false) && r.rec != nil {
				r.rec.SetPaused(false, "capacity")
				r.log.Info("capacity safety: recording resumed", "free_bytes", free)
			}
			r.resolveAlert(ctx, AlertDiskLow, "retention", nowMS)
		}
		return
	}
	if free <= minFree {
		if r.capPaused.CompareAndSwap(false, true) {
			if r.rec != nil {
				r.rec.SetPaused(true, "capacity")
			}
			r.log.Warn("capacity safety: hard reserve reached, recording paused",
				"free_bytes", free, "total", total)
		}
		r.raiseAlert(ctx, store.Alert{Kind: AlertDiskLow, Subject: "retention",
			Detail: fmt.Sprintf("容量不足，录制已暂停：可用 %.1f GB 低于安全余量 %.1f GB。释放空间后自动恢复。",
				float64(free)/1e9, float64(minFree)/1e9),
			LastMS: nowMS})
	}
}

// removeSegment deletes one closed, unprotected segment. Since Round 63 the
// store performs the protection check, the journal write, the unlink and the
// index DELETE inside one write transaction (KJ-R63-004), so the runtime no
// longer unlinks the file itself.
func (r *Runtime) removeSegment(ctx context.Context, seg store.Segment) bool {
	if _, err := r.st.DeleteSegmentSafe(ctx, seg.ID); err != nil {
		if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrSegmentProtected) && !errors.Is(err, store.ErrSegmentOpen) {
			r.log.Warn("segment removal failed", "id", seg.ID, "err", err)
		}
		return false
	}
	return true
}

// recoverPendingSegmentDeletes replays the Round 64 delete state machine for
// every journal entry left by an interrupted delete (KJ-R64-001, KJ-R64-004).
// It runs at startup before the recorder and retention, and again on the hourly
// housekeeping tick. Recovery itself decides whether an entry is safe to touch:
// legacy entries without a device/inode identity, paths outside the configured
// roots and entries whose window is protected again are left alone and reported.
func (r *Runtime) recoverPendingSegmentDeletes(ctx context.Context) {
	roots := []string{r.cfg.Storage.RecordingsDir}
	if r.cfg.Storage.ArchiveDir != "" {
		roots = append(roots, r.cfg.Storage.ArchiveDir)
	}
	// Round 65: the store only touches paths under these roots. Register them
	// before the first delete or recovery attempt.
	r.st.SetSegmentRoots(roots)
	rep, err := r.st.RecoverSegmentDeletes(ctx, roots)
	if err != nil {
		r.log.Warn("segment delete recovery failed", "err", err)
	}
	for _, note := range rep.Notes {
		r.log.Warn("segment delete recovery", "note", note)
	}
	if rep.Restored+rep.Finalized+rep.Kept > 0 {
		r.log.Info("segment delete recovery", "restored", rep.Restored, "finalized", rep.Finalized, "kept", rep.Kept)
	}
}

// storageReadyForCleanup reports whether the recordings volume is the one the
// recordings were written to. Destructive cleanup (segment delete recovery)
// must not run on an unverified volume (KJ-R64-004).
func (r *Runtime) storageReadyForCleanup() bool {
	r.storage.mu.Lock()
	defer r.storage.mu.Unlock()
	return r.storage.ready && r.storage.ok
}

// maxUint64 is a tiny helper so the capacity log can compute a percentage
// without risking a division by zero.
func maxUint64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
