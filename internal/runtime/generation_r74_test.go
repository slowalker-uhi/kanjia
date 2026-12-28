package runtime

import (
	"bytes"
	"context"
	"runtime"
	"sync"
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/config"
	"kanjia/internal/decode"
	"kanjia/internal/motion"
	"kanjia/internal/recorder"
	"kanjia/internal/rules"
)

// The real locks gate these tests. Check that the worker reached the exact
// call under test before cutting the stream, without timing guesses or
// production hooks. Never print a stack (it may include unrelated goroutines).
func runBlocked(t *testing.T, call string, release, work, cut func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); work() }()
	defer func() {
		release()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Fatal("worker stuck in " + call)
		}
	}()
	buf := make([]byte, 512<<10)
	deadline := time.Now().Add(3 * time.Second)
	for {
		if bytes.Contains(buf[:runtime.Stack(buf, true)], []byte(call+"(")) {
			break
		}
		select {
		case <-done:
			t.Fatal("worker bypassed " + call)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("did not reach " + call)
		}
		time.Sleep(time.Millisecond)
	}
	cut()
}

func clipGenerationHarness(t *testing.T, mode string) *motionRegHarness {
	t.Helper()
	h := newMotionRegHarness(t, motionRegOptions{mode: mode, cfgTweak: func(c *config.Config) {
		c.Storage.EventClipEnabled = true
		c.Storage.EventClipPreSec, c.Storage.EventClipPostSec = 5, 5
		c.Storage.AITargetFallback = false
	}, recTweak: func(o *recorder.Options) { o.ClipPre = 5 * time.Second; o.ClipMax = 12 << 20 }})
	// Keep both queues inspectable; no async worker can hide a wrong job.
	h.r.clips = &clipManager{rt: h.r, sessions: make(map[string][]*clipSession), jobs: make(chan clipJob, clipQueueSize), statusCh: make(chan clipStatusMsg, 8)}
	h.now = h.base
	h.rec.Write(h264IDRWithParams(h.lens, h.base.UnixMicro()))
	return h
}

func eventAt(h *motionRegHarness, a *lensAI, path string, at time.Time) func() {
	f := decode.Frame{RGB: motionRegRGB(1, true), W: 160, H: 90, At: at, Gen: h.rec.LensGeneration(h.lens)}
	dets := []ai.Detection{{Class: 0, Score: .92, TrackID: 7}}
	if path == "non-target" {
		dets[0].Class = 2
	}
	return func() {
		switch path {
		case "motion":
			h.r.recordMotionEvent(h.m, f, .4, "confirmed_motion", "test", motion.Metrics{})
		case "rule":
			h.r.recordRuleEvents(a, f, dets, []rules.Trigger{{Rule: rules.Rule{Kind: "dwell"}, TrackID: 7}})
		default:
			h.r.recordAIEvent(a, f, dets)
		}
	}
}

func TestGenerationClipRegistration(t *testing.T) {
	for _, path := range []string{"motion", "ai", "rule"} {
		for _, block := range []string{"after-insert", "after-pending"} {
			t.Run(path+"/"+block, func(t *testing.T) {
				h := clipGenerationHarness(t, recorder.ModeMotion)
				a := &lensAI{lens: h.lens, r: h.r}
				cm := h.r.clips
				gate, call := &h.r.pipeMu, "(*Runtime).pipeEvent"
				if block == "after-pending" {
					gate, call = &cm.mu, "(*clipManager).register"
				}
				gate.Lock()
				var oldID int64
				next := h.base.Add(time.Second)
				newKey := h264IDRWithParams(h.lens, next.UnixMicro())
				runBlocked(t, call, gate.Unlock, eventAt(h, a, path, h.base), func() {
					rows := h.eventRows()
					if len(rows) != 1 || (rows[0].ClipStatus == "pending") != (block == "after-pending") {
						t.Fatalf("wrong gate: rows=%d", len(rows))
					}
					oldID = rows[0].ID
					h.rec.ResetLens(h.lens)
					if block == "after-insert" {
						cm.resetLens(h.lens)
					}
					h.rec.Write(newKey)
					if block == "after-insert" {
						cm.feed(newKey)
					}
				})
				if block == "after-pending" {
					cm.resetLens(h.lens)
					cm.feed(newKey)
				}
				old, err := h.st.GetEvent(context.Background(), oldID)
				if err != nil {
					t.Fatal(err)
				}
				if old.ClipStatus == "pending" || old.ClipPath != "" || len(cm.sessions) != 0 || len(cm.jobs) != 0 || len(h.r.autoCoverCh) != 0 || h.m.eventID.Load() != 0 || a.eventID.Load() != 0 {
					t.Fatalf("old event %d: status=%q sessions=%d jobs=%d covers=%d motion=%d ai=%d", oldID, old.ClipStatus, len(cm.sessions), len(cm.jobs), len(h.r.autoCoverCh), h.m.eventID.Load(), a.eventID.Load())
				}
				if block == "after-insert" && old.ClipTaskGen != 0 {
					t.Fatal("started a task on a retired event")
				}
				if block == "after-pending" && (old.ClipStatus != "blocked" || old.ClipError != "stream_changed") {
					t.Fatalf("unsettled pending request: %q/%q", old.ClipStatus, old.ClipError)
				}
				if h.waitHits(0) != 0 {
					t.Fatal("retired event notified")
				}
				h.now = next
				eventAt(h, a, path, next)()
				list := cm.sessions[h.lens]
				if len(list) != 1 || list[0].eventID == oldID || len(list[0].frames) != 1 || list[0].frames[0].PTS != newKey.PTS {
					t.Fatal("fresh session missing or contaminated")
				}
				fresh, err := h.st.GetEvent(context.Background(), list[0].eventID)
				if err != nil || fresh.ClipStatus != "pending" || h.waitHits(1) != 1 || h.notifiedIDs()[0] != fresh.ID {
					t.Fatal("fresh event not registered or notified")
				}
				cm.feed(h264IDRWithParams(h.lens, next.Add(5*time.Second).UnixMicro()))
				if len(cm.jobs) != 1 || len(cm.sessions) != 0 {
					t.Fatal("fresh session did not finish")
				}
				if job := <-cm.jobs; job.eventID != fresh.ID || len(job.frames) != 2 || job.frames[0].PTS != newKey.PTS {
					t.Fatal("wrong job")
				}
			})
		}
	}
}

func TestGenerationClipResetInterleaved(t *testing.T) {
	h := clipGenerationHarness(t, recorder.ModeMotion)
	cm := h.r.clips
	a := &lensAI{lens: h.lens, r: h.r}
	eventAt(h, a, "rule", h.base)()
	old := cm.sessions[h.lens][0].eventID
	h.rec.ResetLens(h.lens)
	next := h.base.Add(time.Second)
	key := h264IDRWithParams(h.lens, next.UnixMicro())
	h.rec.Write(key)
	cm.feed(key)
	eventAt(h, a, "rule", next)()
	cm.resetLens(h.lens)
	if len(cm.jobs) != 1 || len(cm.sessions[h.lens]) != 1 {
		t.Fatalf("late reset: jobs=%d sessions=%d", len(cm.jobs), len(cm.sessions[h.lens]))
	}
	job := <-cm.jobs
	if job.eventID != old || len(job.frames) != 1 || job.frames[0].PTS != h.base.UnixMicro() {
		t.Fatal("new picture appended to old session")
	}
	fresh := cm.sessions[h.lens][0]
	if fresh.eventID == old || len(fresh.frames) != 1 || fresh.frames[0].PTS != key.PTS {
		t.Fatal("fresh session lost")
	}
}

func TestGenerationAfterPublish(t *testing.T) {
	for _, path := range []string{"motion", "ai", "rule"} {
		t.Run(path, func(t *testing.T) {
			h := clipGenerationHarness(t, recorder.ModeMotion)
			h.r.bus.mu.Lock()
			runBlocked(t, "(*EventBus).Publish", h.r.bus.mu.Unlock, eventAt(h, &lensAI{lens: h.lens, r: h.r}, path, h.base), func() {
				h.rec.ResetLens(h.lens)
				h.r.clips.resetLens(h.lens)
			})
			if h.waitHits(0) != 0 {
				t.Fatal("notification dispatched after cut")
			}
		})
	}
}

func TestGenerationMergeEvidence(t *testing.T) {
	for _, path := range []string{"motion", "non-target"} {
		for _, change := range []string{"normal", "policy", "reset"} {
			t.Run(path+"/"+change, func(t *testing.T) {
				h := clipGenerationHarness(t, recorder.ModeAITargets)
				set := func(pre, post int) {
					err := h.r.SetLensRecordPolicy(h.lens, &recorder.TargetPolicy{Classes: []string{"person"}, PreSec: pre, PostSec: post})
					if err != nil {
						t.Fatal(err)
					}
				}
				set(5, 10)
				a := &lensAI{lens: h.lens, r: h.r}
				eventAt(h, a, path, h.base)()
				rows := h.eventRows()
				if len(rows) != 1 || rows[0].EvidenceFromMS != h.base.UnixMilli()-5000 || rows[0].EvidenceToMS != h.base.UnixMilli()+10000 {
					t.Fatal("missing original 5/10 evidence")
				}
				ctx := context.Background()
				conn, err := h.st.DB().Conn(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				// Reserve the temporary fixture's write lock; the store's own
				// writer must now wait inside ExtendEvent. No rows are changed.
				if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
					t.Fatal(err)
				}
				h.now = h.base.Add(2 * time.Second)
				runBlocked(t, "(*Store).ExtendEvent", func() {
					if _, e := conn.ExecContext(ctx, "ROLLBACK"); e != nil {
						t.Error(e)
					}
				}, eventAt(h, a, path, h.now), func() {
					switch change {
					case "policy":
						set(8, 15)
					case "reset":
						h.rec.ResetLens(h.lens)
					}
				})
				got := h.eventRows()
				if len(got) != 1 || got[0].ID != rows[0].ID || h.waitHits(1) != 1 {
					t.Fatal("unexpected merge or notification")
				}
				want := rows[0].EvidenceToMS
				if change == "normal" {
					want += 2000
				}
				if got[0].EvidenceFromMS != rows[0].EvidenceFromMS || got[0].EvidenceToMS != want {
					t.Fatalf("evidence offsets %d..%d, want -5000..%d", got[0].EvidenceFromMS-h.base.UnixMilli(), got[0].EvidenceToMS-h.base.UnixMilli(), want-h.base.UnixMilli())
				}
			})
		}
	}
}

func TestGenerationMotionCooldown(t *testing.T) {
	for _, change := range []string{"toggle", "mode", "target-window", "reset", "reset-then-mode", "rollback"} {
		t.Run(change, func(t *testing.T) {
			mode := recorder.ModeMotion
			if change == "target-window" {
				mode = recorder.ModeAITargets
			}
			h := clipGenerationHarness(t, mode)
			feed := func(i int, at time.Time) {
				h.now = at
				vf := h264IDRWithParams(h.lens, at.UnixMicro())
				h.rec.Write(vf)
				h.r.clips.feed(vf)
				h.r.handleMotionFrame(h.m, decode.Frame{RGB: motionRegRGB(i, true), W: 160, H: 90, At: at, Gen: h.rec.LensGeneration(h.lens)})
			}
			for i := 0; i <= 4; i++ {
				feed(i, h.base.Add(time.Duration(i)*motionRegFrameStep))
			}
			quality := func() int64 {
				return h.m.qConfirmed.Load() + h.m.qEnv.Load() + h.m.qLowArea.Load() + h.m.qStatic.Load() + h.m.qReview.Load()
			}
			if h.m.events.Load() != 1 || quality() != 1 || len(h.eventRows()) != 1 || len(h.r.clips.sessions[h.lens]) != 1 {
				t.Fatal("initial event missing")
			}
			start := h.base.Add(3 * time.Second)
			want := int64(1)
			switch change {
			case "toggle":
				h.rec.SetLens(h.lens, false)
				h.rec.SetLens(h.lens, true)
			case "mode":
				h.rec.SetLensMode(h.lens, recorder.ModeAITargets)
				h.rec.SetLensMode(h.lens, mode)
			case "target-window":
				h.rec.SetLensTargetWindow(h.lens, 8*time.Second, 15*time.Second)
			case "reset", "reset-then-mode", "rollback":
				h.rec.ResetLens(h.lens)
				h.r.clips.resetLens(h.lens)
				want = 2
				if change == "reset-then-mode" {
					h.rec.SetLensMode(h.lens, recorder.ModeAITargets)
					h.rec.SetLensMode(h.lens, mode)
				}
				if change == "rollback" {
					start = h.base.Add(-10 * time.Second)
				}
			}
			for i := 0; i <= 3; i++ {
				feed(i+1, start.Add(time.Duration(i)*motionRegFrameStep))
				if i < 2 && (h.m.det.Present() || h.stat().Open || h.m.events.Load() != 1) {
					t.Fatalf("early confirmation at %d", i)
				}
				if i == 2 && !h.m.det.Present() {
					t.Fatal("second change did not confirm")
				}
			}
			if mode == recorder.ModeMotion && !h.stat().Open {
				t.Fatal("fresh confirmation failed to sustain recording")
			}
			if mode == recorder.ModeAITargets && h.stat().Open {
				t.Fatal("cooldown-only motion incorrectly armed AI evidence")
			}
			clips := len(h.r.clips.jobs) + len(h.r.clips.sessions[h.lens])
			hits := h.waitHits(int(want))
			if h.m.events.Load() != want || quality() != want || int64(len(h.eventRows())) != want || clips != int(want) || hits != want {
				t.Fatalf("events=%d quality=%d clips=%d webhooks=%d want %d", h.m.events.Load(), quality(), clips, hits, want)
			}
			if want == 1 {
				for i := 4; i <= 56; i++ {
					feed(i+1, start.Add(time.Duration(i)*motionRegFrameStep))
					if i < 56 && h.m.events.Load() != 1 {
						t.Fatalf("cooldown ended early at %d", i)
					}
				}
				if h.m.events.Load() != 2 || quality() != 2 || len(h.eventRows()) != 2 || h.waitHits(2) != 2 {
					t.Fatal("cooldown did not expire at 30 s")
				}
			}
		})
	}
}

// The writer is closing a real synthetic segment when recording is switched
// off and on. Both the switch and replacement must complete their manager
// work without waiting for the old OnSegment callback.
func TestGenerationReconnectDuringDisable(t *testing.T) {
	for _, mode := range []string{recorder.ModeMotion, recorder.ModeAITargets} {
		for _, change := range []string{"toggle-only", "reconnect", "rollback"} {
			t.Run(mode+"/"+change, func(t *testing.T) {
				entered, release := make(chan struct{}), make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				h := newMotionRegHarness(t, motionRegOptions{mode: mode, cfgTweak: func(c *config.Config) { c.Storage.AITargetFallback = false }, recTweak: func(o *recorder.Options) {
					o.OnSegment = func(info recorder.SegmentInfo) {
						if info.Reason == "reset" {
							close(entered)
							<-release
						}
					}
				}})
				defer unblock()
				if mode == recorder.ModeAITargets {
					if err := h.r.SetLensRecordPolicy(h.lens, &recorder.TargetPolicy{Classes: []string{"person"}, PreSec: 5, PostSec: 10}); err != nil {
						t.Fatal(err)
					}
				}
				h.run(6, motionRegSeconds(3))
				if !h.stat().Open || len(h.eventRows()) != 1 || h.waitHits(1) != 1 {
					t.Fatal("no initial recording/event")
				}
				oldID := h.m.eventID.Load()
				old := h.rec.LensGeneration(h.lens)
				start := h.base.Add(4 * time.Second)
				if change == "rollback" {
					start = h.base.Add(-8 * time.Second)
				}
				wait := func(done <-chan struct{}, op string) {
					t.Helper()
					select {
					case <-done:
					case <-time.After(3 * time.Second):
						t.Fatalf("timeout: %s", op)
					}
				}
				resetDone := make(chan struct{})
				if change != "toggle-only" {
					go func() { defer close(resetDone); h.rec.ResetLens(h.lens) }()
					wait(entered, "reset entering OnSegment")
				} else {
					close(resetDone)
				}
				beforeOff := h.rec.LensGeneration(h.lens)
				offDone := make(chan struct{})
				go func() { defer close(offDone); h.r.SetLensRecording(h.lens, false) }()
				deadline := time.Now().Add(3 * time.Second)
				for h.rec.LensGeneration(h.lens) == beforeOff {
					if time.Now().After(deadline) {
						t.Fatal("disable waited for slow segment under manager lock")
					}
					time.Sleep(time.Millisecond)
				}
				off := h.rec.LensGeneration(h.lens)
				replaced := make(chan struct{})
				go func() {
					defer close(replaced)
					h.r.SetLensRecording(h.lens, true)
					h.rec.Write(h264IDRWithParams(h.lens, start.UnixMicro()))
				}()
				wait(replaced, "replacement writer")
				fresh := h.rec.LensGeneration(h.lens)
				if fresh != off+1 {
					t.Fatalf("enable failed to advance %d -> %d", off, fresh)
				}
				cut := h.rec.LensStreamStart(h.lens)
				unblock()
				wait(resetDone, "reset completion")
				wait(offDone, "disable completion")
				if h.rec.LensGeneration(h.lens) != fresh || h.rec.LensStreamStart(h.lens) != cut {
					t.Fatal("late writer advanced replacement")
				}
				if change == "toggle-only" {
					if cut > old {
						t.Fatal("switch alone reset stream")
					}
				} else if cut <= old || cut > off {
					t.Errorf("lost stream boundary: old=%d disabled=%d fresh=%d start=%d", old, off, fresh, cut)
				}
				need := h.m.det.Config().ConfirmFrames
				for i := 0; i <= need; i++ {
					h.now = start.Add(time.Duration(i) * motionRegFrameStep)
					h.r.handleMotionFrame(h.m, decode.Frame{RGB: motionRegRGB(i+1, true), W: 160, H: 90, At: h.now, Gen: fresh})
					h.rec.Write(h264IDRWithParams(h.lens, h.now.Add(100*time.Millisecond).UnixMicro()))
					if i < need && (h.stat().Open || h.m.det.Present() || h.m.events.Load() != 1 || len(h.eventRows()) != 1) {
						t.Fatalf("confirmed early: %d", i)
					}
				}
				if !h.m.det.Present() {
					t.Fatal("new motion did not reconfirm")
				}
				rows := h.eventRows()
				if change == "toggle-only" {
					if len(rows) != 1 || h.waitHits(1) != 1 || h.m.events.Load() != 1 || h.stat().Open != (mode == recorder.ModeMotion) {
						t.Fatal("pure toggle broke cooldown or keepalive")
					}
					return
				}
				id := h.m.eventID.Load()
				hits := h.waitHits(2)
				if len(rows) != 2 || id == 0 || id == oldID || h.m.events.Load() != 2 || hits != 2 || h.notifiedIDs()[1] != id || !h.stat().Open {
					t.Fatalf("new stream events=%d id=%d previous=%d webhooks=%d open=%v", len(rows), id, oldID, hits, h.stat().Open)
				}
				ev, err := h.st.GetEvent(context.Background(), id)
				if err != nil || ev.Type != "motion" {
					t.Fatalf("fresh event missing: %v", err)
				}
				if mode == recorder.ModeAITargets && (ev.RecordIntent != "evidence" || ev.EvidenceFromMS != h.now.UnixMilli()-5000 || ev.EvidenceToMS != h.now.UnixMilli()+10000) {
					t.Fatal("new AI evidence missing 5/10 window")
				}
			})
		}
	}
}
