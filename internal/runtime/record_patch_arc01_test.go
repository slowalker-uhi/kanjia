package runtime

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

type reloadSnapshotBarrier struct {
	slog.Handler
	taken, resume  chan struct{}
	armed          atomic.Bool
	decoderStarted atomic.Bool
}

func (b *reloadSnapshotBarrier) Handle(ctx context.Context, rec slog.Record) error {
	if rec.Message == "decode: ffmpeg exited, restarting" {
		b.decoderStarted.Store(true)
	}
	if rec.Message == "record quality plan" && b.armed.Swap(false) {
		close(b.taken)
		<-b.resume
	}
	return b.Handler.Handle(ctx, rec)
}

func TestRecordOnlyPatchDetectionDuringRTSPReplacement(t *testing.T) {
	for _, final := range []bool{true, false} {
		name := "disable"
		if final {
			name = "enable"
		}
		t.Run(name, func(t *testing.T) {
			// The extractor only launches FFmpeg after consuming a keyframe.
			// A missing executable makes that input observable without a decoder.
			t.Setenv("PATH", t.TempDir())
			r, st := policyIdleTestRuntime(t)
			r.cfg.Motion.Enabled = true
			b := &reloadSnapshotBarrier{Handler: r.log.Handler(), taken: make(chan struct{}), resume: make(chan struct{})}
			r.log = slog.New(b)
			ctx := t.Context()
			l := putIdleCamera(t, st, "cam")
			if err := st.SetLensFlags(ctx, l.ID, &final, nil); err != nil {
				t.Fatal(err)
			}
			if err := r.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			old := r.cams[l.CameraID]
			off, prior := false, !final
			if err := st.SetLensFlags(ctx, l.ID, &off, &prior); err != nil {
				t.Fatal(err)
			}
			b.armed.Store(true)
			release := sync.OnceFunc(func() { close(b.resume) })
			defer release()
			done := make(chan error, 1)
			go func() { done <- r.Reload(ctx) }()
			select {
			case <-b.taken:
			case <-time.After(3 * time.Second):
				t.Fatal("did not enter replacement window")
			}
			input := make(codecTestUpstream, 4)
			r.hub.Register(l.CameraID, func() (hub.Upstream, error) { return input, nil })
			view, err := r.hub.SubscribeViewer(l.CameraID, l.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer view.Close()
			select {
			case <-view.Events():
			case <-time.After(2 * time.Second):
				t.Fatal("synthetic opener did not start")
			}
			if err := st.SetLensFlags(ctx, l.ID, nil, &final); err != nil {
				t.Fatal(err)
			}
			r.SetLensDetection(ctx, l.ID, final, false, l.Settings)
			release()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			run := r.cams[l.CameraID]
			if run == nil || run == old {
				t.Fatal("expected a genuine replacement")
			}
			m := run.motions[l.ID]
			if (m != nil) != final {
				t.Errorf("at publication detect=%t, pipeline=%t", final, m != nil)
			}
			// The detect PATCH also reloads after SetLensDetection.
			if err := r.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			stats := hubStat(t, r, l.CameraID)
			want := 0
			if final {
				want = 1
			}
			if r.cams[l.CameraID] != run || run.motions[l.ID] != m || (m != nil) != final || len(run.ais) != 0 || run.idle == final || stats.RecordSubs != want {
				t.Fatalf("after Reload detect=%t, pipeline=%t, idle=%t, record_subs=%d", final, run.motions[l.ID] != nil, run.idle, stats.RecordSubs)
			}
			if final {
				if !m.motionOn.Load() || m.aiOn.Load() || m.closed.Load() || b.decoderStarted.Load() {
					t.Fatal("expected live motion-only pipeline waiting for input")
				}
				input <- clipKey(time.Now().UnixMicro())
				waitUntil(t, "detector to consume the keyframe", b.decoderStarted.Load)
			} else {
				on := true
				if err := st.SetLensFlags(ctx, l.ID, &on, nil); err != nil {
					t.Fatal(err)
				}
				r.SetLensRecording(l.ID, true)
				if run.motions[l.ID] != nil || run.ais[l.ID] != nil || hubStat(t, r, l.CameraID).RecordSubs != 1 {
					t.Fatal("record-only activation retained a disabled detector")
				}
			}
		})
	}
}

func TestRecordOnlyPatchDetectionReloadWhileActive(t *testing.T) {
	r, st := policyIdleTestRuntime(t)
	r.cfg.Motion.Enabled = true
	ctx := t.Context()
	l := putIdleCamera(t, st, "cam")
	on := true
	if err := st.SetLensFlags(ctx, l.ID, &on, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	run := r.cams[l.CameraID]
	sub := run.sub
	var prev *lensMotion
	for _, detect := range []bool{true, true, false} {
		if err := st.SetLensFlags(ctx, l.ID, nil, &detect); err != nil {
			t.Fatal(err)
		}
		if err := r.Reload(ctx); err != nil {
			t.Fatal(err)
		}
		m := run.motions[l.ID]
		if r.cams[l.CameraID] != run || sub == nil || run.sub != sub || (m != nil) != detect || len(run.ais) != 0 {
			t.Fatalf("active reload detect=%t, pipeline=%t, same subscription=%t", detect, m != nil, run.sub == sub)
		}
		if prev != nil && ((detect && m != prev) || (!detect && !prev.closed.Load())) {
			t.Fatal("unchanged detector restarted or retired detector left running")
		}
		prev = m
	}
}

func TestRecordOnlyPatchDuringRTSPReplacement(t *testing.T) {
	for _, final := range []bool{true, false} {
		name := "disable"
		if final {
			name = "enable"
		}
		t.Run(name, func(t *testing.T) {
			r, st := policyIdleTestRuntime(t)
			barrier := &reloadSnapshotBarrier{Handler: r.log.Handler(), taken: make(chan struct{}), resume: make(chan struct{})}
			r.log = slog.New(barrier)
			ctx := t.Context()
			lens := putIdleCamera(t, st, "cam")
			lens.RecordMode, lens.Record = recorder.ModeContinuous, final
			if err := st.PutLens(ctx, lens); err != nil {
				t.Fatal(err)
			}
			if err := r.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			old := r.cams[lens.CameraID]
			other := !final
			if err := st.SetLensFlags(ctx, lens.ID, &other, nil); err != nil {
				t.Fatal(err)
			}
			// startCamera logs the quality plan after taking the old lens
			// snapshot and before registering/publishing the replacement.
			barrier.armed.Store(true)
			release := sync.OnceFunc(func() { close(barrier.resume) })
			defer release()
			done := make(chan error, 1)
			go func() { done <- r.Reload(ctx) }()
			select {
			case <-barrier.taken:
			case <-time.After(3 * time.Second):
				t.Fatal("reload did not replace the old run")
			}
			input := make(codecTestUpstream, 4)
			r.hub.Register(lens.CameraID, func() (hub.Upstream, error) { return input, nil })
			view, err := r.hub.SubscribeViewer(lens.CameraID, lens.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer view.Close()
			select {
			case <-view.Events():
			case <-time.After(2 * time.Second):
				t.Fatal("synthetic opener did not start")
			}
			if err := st.SetLensFlags(ctx, lens.ID, &final, nil); err != nil {
				t.Fatal(err)
			}
			r.SetLensRecording(lens.ID, final)
			release()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			run := r.cams[lens.CameraID]
			if run == nil || run == old {
				t.Fatal("expected a genuine replacement")
			}
			stats := hubStat(t, r, lens.CameraID)
			want := 0
			if final {
				want = 1
			}
			if stats.RecordSubs != want || r.rec.LensEnabled(lens.ID) != final || run.idle == final {
				t.Fatalf("after replacement record=%t, record_subs=%d, enabled=%t, idle=%t", final, stats.RecordSubs, r.rec.LensEnabled(lens.ID), run.idle)
			}
			if final {
				input <- clipKey(time.Now().UnixMicro())
				waitUntil(t, "replacement to record video", func() bool {
					s := r.rec.Stats()
					return len(s) == 1 && s[0].LastVideoMS > 0
				})
			}
		})
	}
}

func TestRecordOnlyPatchLateDisableCannotInterruptNewerEnable(t *testing.T) {
	r, st := policyIdleTestRuntime(t)
	ctx := t.Context()
	lens := putIdleCamera(t, st, "cam")
	lens.RecordMode = recorder.ModeContinuous
	if err := st.PutLens(ctx, lens); err != nil {
		t.Fatal(err)
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	input := make(codecTestUpstream, 4)
	r.hub.Register(lens.CameraID, func() (hub.Upstream, error) { return input, nil })
	for _, on := range []bool{false, true} {
		if err := st.SetLensFlags(ctx, lens.ID, &on, nil); err != nil {
			t.Fatal(err)
		}
	}
	r.clips = &clipManager{rt: r, sessions: make(map[string][]*clipSession), statusCh: make(chan clipStatusMsg, 1)}
	r.SetLensRecording(lens.ID, true)
	input <- clipKey(time.Now().UnixMicro())
	waitUntil(t, "open recording", func() bool { s := r.rec.Stats(); return len(s) == 1 && s[0].Open })
	gen := r.rec.LensGeneration(lens.ID)
	r.clips.mu.Lock()
	r.clips.sessions[lens.ID] = []*clipSession{{eventID: 1, lens: lens.ID}}
	r.clips.mu.Unlock()
	r.SetLensRecording(lens.ID, false) // delayed completion of the first PATCH
	r.clips.mu.Lock()
	n := len(r.clips.sessions[lens.ID])
	r.clips.mu.Unlock()
	quality := r.RecordQualityStates()[lens.ID].Status
	if n != 1 || r.rec.LensGeneration(lens.ID) != gen || quality == "off" {
		t.Fatalf("stale disable interrupted recording: clips=%d generation_changed=%t quality=%s", n, r.rec.LensGeneration(lens.ID) != gen, quality)
	}
}

// Match the store and runtime calls in the record-only PATCH handler. The
// synthetic opener isolates subscription startup from RTSP and FFmpeg.
func TestRecordOnlyPatchStartsIdleRTSPSubscription(t *testing.T) {
	r, st := policyIdleTestRuntime(t)
	ctx := t.Context()
	lens := putIdleCamera(t, st, "cam")
	lens.RecordMode = recorder.ModeContinuous
	if err := st.PutLens(ctx, lens); err != nil {
		t.Fatal(err)
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if stats := hubStat(t, r, lens.CameraID); stats.Running || stats.RecordSubs != 0 {
		t.Fatalf("fixture must begin idle: running=%t record_subs=%d", stats.Running, stats.RecordSubs)
	}
	input := make(codecTestUpstream, 4)
	r.hub.Register(lens.CameraID, func() (hub.Upstream, error) { return input, nil })

	on := true
	if err := st.SetLensFlags(ctx, lens.ID, &on, nil); err != nil {
		t.Fatal(err)
	}
	r.SetLensRecording(lens.ID, on)
	updated, err := st.GetLens(ctx, lens.ID)
	if err != nil || !updated.Record {
		t.Fatalf("record flag was not saved: record=%t err=%v", updated.Record, err)
	}
	if stats := hubStat(t, r, lens.CameraID); !stats.Running || stats.RecordSubs != 1 {
		t.Fatalf("record=true saved without a recorder subscription: running=%t record_subs=%d; want true, 1", stats.Running, stats.RecordSubs)
	}
	sub := r.cams[lens.CameraID].sub
	r.SetLensRecording(lens.ID, true)
	if r.cams[lens.CameraID].sub != sub || hubStat(t, r, lens.CameraID).RecordSubs != 1 {
		t.Fatal("repeat PATCH replaced or duplicated the recorder subscription")
	}
	input <- clipKey(time.Now().UnixMicro())
	waitUntil(t, "first video frame from activated run", func() bool {
		stats := r.rec.Stats()
		return len(stats) == 1 && stats[0].Open && stats[0].Frames == 1 && stats[0].LastVideoMS > 0
	})
}

func TestRecordOnlyPatchReleasesLastRTSPSubscription(t *testing.T) {
	r, st := policyIdleTestRuntime(t)
	ctx := t.Context()
	lens := putIdleCamera(t, st, "cam")
	lens.Record = true
	if err := st.PutLens(ctx, lens); err != nil {
		t.Fatal(err)
	}
	sibling := store.Lens{ID: "cam#2", CameraID: "cam", Channel: 2, Enabled: true, Record: true}
	if err := st.PutLens(ctx, sibling); err != nil {
		t.Fatal(err)
	}
	input := make(codecTestUpstream, 4)
	r.hub.Register(lens.CameraID, func() (hub.Upstream, error) { return input, nil })
	view, err := r.hub.SubscribeViewer(lens.CameraID, lens.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	select {
	case <-view.Events():
	case <-time.After(2 * time.Second):
		t.Fatal("viewer did not start synthetic upstream")
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	run := r.cams[lens.CameraID]
	sub := run.sub
	patch := func(id string, on bool) {
		t.Helper()
		if err := st.SetLensFlags(ctx, id, &on, nil); err != nil {
			t.Fatal(err)
		}
		r.SetLensRecording(id, on)
	}
	patch(lens.ID, false)
	if run.sub != sub || hubStat(t, r, lens.CameraID).RecordSubs != 1 {
		t.Fatal("turning off the first lens interrupted its sibling")
	}
	patch(sibling.ID, false)
	if stats := hubStat(t, r, lens.CameraID); stats.RecordSubs != 0 || stats.Subs != 1 || !stats.Running {
		t.Fatalf("last record=false must leave only the viewer: running=%t record_subs=%d subs=%d", stats.Running, stats.RecordSubs, stats.Subs)
	}
	patch(sibling.ID, false)
	patch(lens.ID, true)
	if stats := hubStat(t, r, lens.CameraID); stats.RecordSubs != 1 || stats.Subs != 2 || !stats.Running {
		t.Fatalf("reactivation should share the viewer's upstream: %+v", stats)
	}
	patch(lens.ID, false)
	view.Close()
	waitUntil(t, "last active demand to release the upstream", func() bool { return !hubStat(t, r, lens.CameraID).Running })
}

func TestRecordOnlyPatchRespectsDetectionAndDisabledSibling(t *testing.T) {
	r, st := policyIdleTestRuntime(t)
	ctx := t.Context()
	r.cfg.Motion.Enabled = true
	lens := putIdleCamera(t, st, "cam")
	disabled := store.Lens{ID: "cam#2", CameraID: "cam", Channel: 2, Enabled: false, Record: true}
	if err := st.PutLens(ctx, disabled); err != nil {
		t.Fatal(err)
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	input := make(codecTestUpstream, 4)
	r.hub.Register(lens.CameraID, func() (hub.Upstream, error) { return input, nil })
	r.SetLensRecording(disabled.ID, true)
	if r.rec.LensEnabled(disabled.ID) || hubStat(t, r, lens.CameraID).RecordSubs != 0 {
		t.Fatal("a disabled lens requested recording")
	}
	on := true
	if err := st.SetLensFlags(ctx, lens.ID, nil, &on); err != nil {
		t.Fatal(err)
	}
	r.SetLensDetection(ctx, lens.ID, true, false, lens.Settings)
	sub := r.cams[lens.CameraID].sub
	r.SetLensRecording(lens.ID, false)
	if sub == nil || r.cams[lens.CameraID].sub != sub || hubStat(t, r, lens.CameraID).RecordSubs != 1 {
		t.Fatal("a record-only PATCH interrupted detection")
	}
}

func TestRecordOnlyPatchConcurrentRTSPActivation(t *testing.T) {
	r, st := policyIdleTestRuntime(t)
	ctx := t.Context()
	lens := putIdleCamera(t, st, "cam")
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	input := make(codecTestUpstream, 4)
	r.hub.Register(lens.CameraID, func() (hub.Upstream, error) { return input, nil })
	for _, on := range []bool{true, false, true, false} {
		if err := st.SetLensFlags(ctx, lens.ID, &on, nil); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() { r.SetLensRecording(lens.ID, on) })
		}
		wg.Wait()
		want := 0
		if on {
			want = 1
		}
		if got := hubStat(t, r, lens.CameraID).RecordSubs; got != want {
			t.Fatalf("concurrent record=%t: got %d subscriptions, want %d", on, got, want)
		}
		// A concurrent reload of the same persisted policy must neither
		// replace this run nor start a second pump on a repeated PATCH.
		run := r.cams[lens.CameraID]
		sub := run.sub
		wg.Go(func() {
			if err := r.Reload(ctx); err != nil {
				t.Errorf("reload: %v", err)
			}
		})
		wg.Go(func() { r.SetLensRecording(lens.ID, on) })
		wg.Wait()
		if r.cams[lens.CameraID] != run || run.sub != sub || hubStat(t, r, lens.CameraID).RecordSubs != want {
			t.Fatalf("reload and repeat record=%t changed the shared subscription", on)
		}
	}
	// A stale caller must not start the replacement's opener, even briefly.
	old := r.cams[lens.CameraID]
	r.mu.Lock()
	r.cams[lens.CameraID] = &cameraRun{id: lens.CameraID, lenses: old.lenses, idle: true, rtsp: true}
	r.mu.Unlock()
	r.activateIdleRun(old)
	if old.sub != nil || hubStat(t, r, lens.CameraID).RecordSubs != 0 {
		t.Fatal("stale run attached to its replacement")
	}
}

func TestRecordOnlyPatchRetryAfterReadFailureAndSlowPump(t *testing.T) {
	r, st := policyIdleTestRuntime(t)
	ctx := t.Context()
	lens := putIdleCamera(t, st, "cam")
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	run := r.cams[lens.CameraID]
	input := make(codecTestUpstream, 4)
	r.hub.Register(lens.CameraID, func() (hub.Upstream, error) { return input, nil })
	on := true
	if err := st.SetLensFlags(ctx, lens.ID, &on, nil); err != nil {
		t.Fatal(err)
	}
	// Simulate a failed read using a closed temporary store, then restore the
	// real fixture before invoking the same compensator as the mode loop.
	_, broken := alertTestRuntime(t)
	if err := broken.Close(); err != nil {
		t.Fatal(err)
	}
	r.st = broken
	r.SetLensRecording(lens.ID, true)
	r.st = st
	if !run.retryRecording.Load() || run.sub != nil {
		t.Fatal("failed read was not queued for retry")
	}
	// A retiring pump still owns its fields. Bound the wait and remember
	// demand even when the previous consumer is slower than this attempt.
	run.done = make(chan struct{})
	slots := make(chan struct{}, 2)
	r.retryRTSPRecording(slots)
	run.subMu.Lock() // wait for this attempt, not the long-lived camera pump
	run.subMu.Unlock()
	if !run.retryRecording.Load() || run.sub != nil {
		t.Fatal("overlapped a draining pump")
	}
	close(run.done)
	r.retryRTSPRecording(slots)
	run.subMu.Lock()
	run.subMu.Unlock()
	if run.retryRecording.Load() || run.sub == nil || hubStat(t, r, lens.CameraID).RecordSubs != 1 {
		t.Fatal("retry did not converge on the saved switch")
	}
}

// A change in effective mode can be pending between ticks. A switch-only
// request must not close the writer via SetLensMode under the manager lock.
func TestRecordOnlyPatchBlockedSegmentClose(t *testing.T) {
	for _, action := range []string{"patch", "retry", "active-reload"} {
		t.Run(action, func(t *testing.T) {
			r, st := policyIdleTestRuntime(t)
			ctx := t.Context()
			slow := putIdleCamera(t, st, "cam")
			fast := putIdleCamera(t, st, "healthy")
			entered := make(chan recorder.SegmentInfo, 1)
			resume := make(chan struct{})
			release := sync.OnceFunc(func() { close(resume) })
			defer release()
			r.rec.Close()
			r.rec = recorder.NewManager(recorder.Options{Root: t.TempDir(), OnSegment: func(info recorder.SegmentInfo) {
				if info.Lens == slow.ID {
					entered <- info
					<-resume
				}
			}})
			for _, l := range []store.Lens{slow, fast} {
				l.RecordMode = recorder.ModeContinuous
				if err := st.PutLens(ctx, l); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			base := time.Now().UnixMicro()
			inputs := map[string]codecTestUpstream{}
			for _, l := range []store.Lens{slow, fast} {
				input := make(codecTestUpstream, 4)
				inputs[l.ID] = input
				r.hub.Register(l.CameraID, func() (hub.Upstream, error) { return input, nil })
				on := true
				if err := st.SetLensFlags(ctx, l.ID, &on, nil); err != nil {
					t.Fatal(err)
				}
				r.SetLensRecording(l.ID, true)
				f := clipKey(base)
				f.Lens = l.ID
				input <- f
			}
			waitUntil(t, "both real writers to open", func() bool {
				s := r.rec.Stats()
				return len(s) == 2 && s[0].Open && s[1].Open && s[0].Frames == 1 && s[1].Frames == 1
			})
			// Simulate a pending effective-mode change, without asking the mode
			// loop to apply it. Detection keeps the reload on the same run.
			r.setLensRecordModeConfigured(slow.ID, recorder.ModeMotion)
			off, detect := false, action == "active-reload"
			if err := st.SetLensFlags(ctx, slow.ID, &off, &detect); err != nil {
				t.Fatal(err)
			}
			run := r.cams[slow.CameraID]
			var wg sync.WaitGroup
			wg.Go(func() {
				switch action {
				case "patch":
					r.SetLensRecording(slow.ID, false)
				case "retry":
					run.retryRecording.Store(true)
					r.retryRTSPRecording(make(chan struct{}, 2))
					run.subMu.Lock()
					run.subMu.Unlock()
				case "active-reload":
					if err := r.Reload(ctx); err != nil {
						t.Errorf("reload: %v", err)
					}
				}
			})
			defer func() { release(); wg.Wait() }()
			var info recorder.SegmentInfo
			select {
			case info = <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("slow writer never closed")
			}
			if info.Error != "" || info.Frames != 1 {
				t.Fatalf("bad synthetic segment: %+v", info)
			}
			f := clipInter(base + 100_000)
			f.Lens = fast.ID
			inputs[fast.ID] <- f
			// pipeFrame is reached only after Manager.Write returns. Avoid
			// reading the shared manager itself until that progress is visible.
			deadline := time.After(2 * time.Second)
			for {
				for _, p := range r.PipelineStats() {
					if p.LensID == fast.ID && p.Frames >= 2 {
						if info.Reason != "disabled" {
							t.Fatalf("unexpected close reason: %s", info.Reason)
						}
						for _, s := range r.rec.Stats() {
							if s.Lens == fast.ID && s.Open && s.Frames == 2 {
								return
							}
						}
						t.Fatal("healthy writer did not persist its second frame")
					}
				}
				select {
				case <-deadline:
					t.Fatalf("healthy writer blocked during slow OnSegment (reason=%s)", info.Reason)
				case <-time.After(10 * time.Millisecond):
				}
			}
		})
	}
}

func TestRecordOnlyPatchBlockedPump(t *testing.T) {
	for _, tc := range []string{"replacement", "independent-retry"} {
		t.Run(tc, func(t *testing.T) {
			r, st := policyIdleTestRuntime(t)
			ctx := t.Context()
			l := putIdleCamera(t, st, "cam")
			l.RecordMode = recorder.ModeContinuous
			if err := st.PutLens(ctx, l); err != nil {
				t.Fatal(err)
			}
			healthy := putIdleCamera(t, st, "healthy")
			if err := r.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			set := func(id string, on bool) {
				t.Helper()
				if err := st.SetLensFlags(ctx, id, &on, nil); err != nil {
					t.Fatal(err)
				}
			}
			input := make(codecTestUpstream, 4)
			r.hub.Register(l.CameraID, func() (hub.Upstream, error) { return input, nil })
			set(l.ID, true)
			r.SetLensRecording(l.ID, true)
			old := r.cams[l.CameraID]
			done, sub := old.done, old.sub
			// Park the actual pump just after rec.Write, before clip/decoder I/O.
			r.pipeMu.Lock()
			release := sync.OnceFunc(r.pipeMu.Unlock)
			defer release()
			input <- clipKey(time.Now().UnixMicro())
			waitUntil(t, "old pump to write", func() bool {
				s := r.rec.Stats()
				return len(s) == 1 && s[0].Frames == 1
			})
			set(l.ID, false)
			slots := make(chan struct{}, 2)
			if tc == "replacement" {
				if err := r.Reload(ctx); err != nil {
					t.Fatal(err)
				}
				next := r.cams[l.CameraID]
				set(l.ID, true)
				r.SetLensRecording(l.ID, true)
				if err := r.Reload(ctx); err != nil {
					t.Fatal(err)
				}
				if next == old || r.cams[l.CameraID] != next || next.sub != nil || !next.retryRecording.Load() || hubStat(t, r, l.CameraID).RecordSubs != 0 {
					t.Fatal("replacement overlapped the old pump")
				}
				release()
				select {
				case <-done:
				case <-time.After(2 * time.Second):
					t.Fatal("old pump did not drain")
				}
				r.hub.Register(l.CameraID, func() (hub.Upstream, error) { return input, nil })
				r.retryRTSPRecording(slots)
				next.subMu.Lock()
				defer next.subMu.Unlock()
				if next.retryRecording.Load() || next.sub == nil || hubStat(t, r, l.CameraID).RecordSubs != 1 {
					t.Fatal("replacement did not activate after drain")
				}
				return
			}
			other := r.cams[healthy.CameraID]
			set(healthy.ID, true)
			r.hub.Register(healthy.CameraID, func() (hub.Upstream, error) { return make(codecTestUpstream, 1), nil })
			old.retryRecording.Store(true)
			other.retryRecording.Store(true)
			defer func() {
				release()
				old.subMu.Lock()
				old.subMu.Unlock()
				other.subMu.Lock()
				other.subMu.Unlock()
			}()
			r.retryRTSPRecording(slots)
			select {
			case <-sub.Done():
			case <-time.After(2 * time.Second):
				t.Fatal("slow retry never reached drain")
			}
			r.setLensRecordModeConfigured(healthy.ID, recorder.ModeMotion)
			r.reconcileLensMode(healthy.ID)
			waitUntil(t, "healthy subscription while the first pump is blocked", func() bool {
				return hubStat(t, r, healthy.CameraID).RecordSubs == 1
			})
			if r.rec.LensMode(healthy.ID) != recorder.ModeMotion || len(slots) == 0 {
				t.Fatal("healthy mode did not converge while slow retry was in flight")
			}
		})
	}
}
