package hub

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"kanjia/internal/media"
)

// audioOnlyUpstream keeps the session open and sends audio packets only: the
// shape of a camera whose video encoder died while its audio path still runs.
type audioOnlyUpstream struct {
	interval time.Duration
}

func (u *audioOnlyUpstream) Run(ctx context.Context, emit func(media.Frame)) error {
	iv := u.interval
	if iv <= 0 {
		iv = 20 * time.Millisecond
	}
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(iv):
		}
		emit(media.Frame{
			Codec: media.CodecH265,
			Audio: true,
			PTS:   int64(i) * 1000,
			Seq:   uint32(i),
			Data:  []byte{byte(i), 0x0a, 0x0b},
		})
	}
}

func (u *audioOnlyUpstream) Close() error { return nil }

// videoThenAudioUpstream sends video for a while, then keeps sending audio
// forever while the picture is gone.
type videoThenAudioUpstream struct {
	videoFor time.Duration
	lens     string
}

func (u *videoThenAudioUpstream) Run(ctx context.Context, emit func(media.Frame)) error {
	lens := u.lens
	if lens == "" {
		lens = "cam#0"
	}
	start := time.Now()
	i := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
		i++
		if time.Since(start) < u.videoFor {
			emit(media.Frame{
				Codec:    media.CodecH265,
				Keyframe: i%5 == 0,
				PTS:      int64(i) * 1000,
				Seq:      uint32(i),
				Lens:     lens,
				Data:     []byte{byte(i), 0x01, 0x02},
			})
			continue
		}
		emit(media.Frame{
			Codec: media.CodecH265,
			Audio: true,
			PTS:   int64(i) * 1000,
			Seq:   uint32(i),
			Data:  []byte{byte(i), 0x0a, 0x0b},
		})
	}
}

func (u *videoThenAudioUpstream) Close() error { return nil }

// sharedLensUpstream emits video for both lenses of a shared session for a
// while, then only lens B keeps its video while lens A sends audio only.
type sharedLensUpstream struct {
	videoFor time.Duration
	lensA    string
	lensB    string
}

func (u *sharedLensUpstream) Run(ctx context.Context, emit func(media.Frame)) error {
	a, b := u.lensA, u.lensB
	if a == "" {
		a = "cam#0"
	}
	if b == "" {
		b = "cam#1"
	}
	start := time.Now()
	i := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
		i++
		video := time.Since(start) < u.videoFor
		for _, lens := range []string{a, b} {
			if lens == a && !video {
				emit(media.Frame{
					Codec: media.CodecH265,
					Audio: true,
					PTS:   int64(i) * 1000,
					Seq:   uint32(i),
					Lens:  lens,
					Data:  []byte{byte(i), 0x0a},
				})
				continue
			}
			emit(media.Frame{
				Codec:    media.CodecH265,
				Keyframe: i%5 == 0,
				PTS:      int64(i) * 1000,
				Seq:      uint32(i),
				Lens:     lens,
				Data:     []byte{byte(i), 0x01, 0x02},
			})
		}
	}
}

func (u *sharedLensUpstream) Close() error { return nil }

func statFor(t *testing.T, h *Hub, id string) Stats {
	t.Helper()
	for _, st := range h.Stats() {
		if st.ID == id {
			return st
		}
	}
	t.Fatalf("no stats for camera %q", id)
	return Stats{}
}

// KJ-R47-001: a camera that keeps the session open and sends audio only must
// not be reported as healthy. Audio is not a picture: the watchdog restarts
// the session, and the stats say video stalled while audio is active.
func TestAudioOnlySessionIsAStalledVideo(t *testing.T) {
	var opens atomic.Int64
	h := New(Options{
		Logger:     quiet,
		QueueSize:  64,
		StallAfter: 120 * time.Millisecond,
		Backoff:    []time.Duration{20 * time.Millisecond},
		BackoffCap: 20 * time.Millisecond,
	})
	h.Register("cam", func() (Upstream, error) {
		opens.Add(1)
		return &audioOnlyUpstream{interval: 15 * time.Millisecond}, nil
	})
	t.Cleanup(h.Close)

	sub, err := h.Subscribe("cam", "cam#0")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	waitFor(t, "audio-only session reported as video stalled", func() bool {
		st := statFor(t, h, "cam")
		return st.AudioActive && st.VideoStalled && st.Stalled
	}, 5*time.Second)

	st := statFor(t, h, "cam")
	if st.LastVideoMS != 0 || st.LastFrameMS != 0 {
		t.Fatalf("last_video_ms=%d last_frame_ms=%d, want 0: audio must never refresh the picture clock",
			st.LastVideoMS, st.LastFrameMS)
	}
	if st.LastAudioMS == 0 {
		t.Fatal("last_audio_ms = 0, want the audio heartbeat to be recorded")
	}

	waitFor(t, "the audio-only session to be replaced", func() bool {
		return opens.Load() >= 2
	}, 5*time.Second)
}

// Video that stops while audio continues must restart the session even though
// the session itself never ends.
func TestVideoStallWhileAudioContinuesForcesReconnect(t *testing.T) {
	var opens atomic.Int64
	h := New(Options{
		Logger:     quiet,
		QueueSize:  64,
		StallAfter: 150 * time.Millisecond,
		Backoff:    []time.Duration{20 * time.Millisecond},
		BackoffCap: 20 * time.Millisecond,
	})
	h.Register("cam", func() (Upstream, error) {
		opens.Add(1)
		return &videoThenAudioUpstream{videoFor: 80 * time.Millisecond}, nil
	})
	t.Cleanup(h.Close)

	sub, err := h.Subscribe("cam", "cam#0")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	waitFor(t, "reconnect after video stopped while audio continued", func() bool {
		return opens.Load() >= 2
	}, 6*time.Second)
}

// One lens of a shared dual-lens session going blind is reported per lens, and
// the shared session is restarted only because a recording consumer wants that
// lens.
func TestSharedSessionLensStallIsDetectedAndRecovered(t *testing.T) {
	var opens atomic.Int64
	h := New(Options{
		Logger:     quiet,
		QueueSize:  128,
		StallAfter: 150 * time.Millisecond,
		Backoff:    []time.Duration{20 * time.Millisecond},
		BackoffCap: 20 * time.Millisecond,
	})
	h.Register("cam", func() (Upstream, error) {
		opens.Add(1)
		return &sharedLensUpstream{videoFor: 80 * time.Millisecond, lensA: "cam#0", lensB: "cam#1"}, nil
	})
	t.Cleanup(h.Close)

	sub, err := h.Subscribe("cam")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	waitFor(t, "the stalled lens reported while the other still has video", func() bool {
		st := statFor(t, h, "cam")
		return st.Running && st.LensVideoStalled["cam#0"] && !st.LensVideoStalled["cam#1"] && !st.VideoStalled
	}, 4*time.Second)

	waitFor(t, "shared session restarted for the stalled lens", func() bool {
		return opens.Load() >= 2
	}, 6*time.Second)
}

// A viewer alone must never restart the camera because one lens went blind:
// the recording consumer is what decides whether the lens matters.
func TestSharedSessionLensStallDoesNotRestartForViewersOnly(t *testing.T) {
	var opens atomic.Int64
	h := New(Options{
		Logger:     quiet,
		QueueSize:  1024,
		StallAfter: 120 * time.Millisecond,
		Backoff:    []time.Duration{20 * time.Millisecond},
		BackoffCap: 20 * time.Millisecond,
	})
	h.Register("cam", func() (Upstream, error) {
		opens.Add(1)
		return &sharedLensUpstream{videoFor: 60 * time.Millisecond, lensA: "cam#0", lensB: "cam#1"}, nil
	})
	t.Cleanup(h.Close)

	sub, err := h.SubscribeViewer("cam")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	go func() {
		for {
			select {
			case <-sub.Events():
			case <-sub.Done():
				return
			}
		}
	}()

	waitFor(t, "the stalled lens to be visible in stats", func() bool {
		st := statFor(t, h, "cam")
		return st.Running && st.LensVideoStalled["cam#0"]
	}, 4*time.Second)
	time.Sleep(1500 * time.Millisecond)
	if n := opens.Load(); n != 1 {
		t.Fatalf("upstream opened %d times, want 1: a viewer must not restart the camera", n)
	}
}

// The recovery episode is bounded: after recoveryMaxAttempts failed attempts it
// is reported as recovery_failed, and the first video frame closes it.
func TestRecoveryEpisodeIsBoundedAndClearedByVideo(t *testing.T) {
	var opens atomic.Int64
	h := New(Options{
		Logger:     quiet,
		QueueSize:  64,
		StallAfter: 100 * time.Millisecond,
		Backoff:    []time.Duration{20 * time.Millisecond},
		BackoffCap: 40 * time.Millisecond,
	})
	h.Register("cam", func() (Upstream, error) {
		n := opens.Add(1)
		if n <= recoveryMaxAttempts {
			return &audioOnlyUpstream{interval: 15 * time.Millisecond}, nil
		}
		return &lateUpstream{delay: 500 * time.Millisecond}, nil
	})
	t.Cleanup(h.Close)

	sub, err := h.Subscribe("cam", "cam#0")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	waitFor(t, "recovery_failed after the bounded attempts", func() bool {
		st := statFor(t, h, "cam")
		return st.RecoveryStage == "recovery_failed" &&
			st.RecoveryAttempt >= recoveryMaxAttempts &&
			st.RecoveryReason == "video_stalled" &&
			st.RecoveryStartMS > 0
	}, 10*time.Second)

	waitFor(t, "recovery episode closed by the first video frame", func() bool {
		st := statFor(t, h, "cam")
		return st.RecoveryStage == "" && st.RecoveredAtMS > 0 &&
			st.RecoveryReason == "video_stalled" && st.LastVideoMS > 0
	}, 10*time.Second)

	st := statFor(t, h, "cam")
	if st.RecoveryAttempt != 0 {
		t.Fatalf("recovery_attempt = %d after recovery, want 0", st.RecoveryAttempt)
	}
}
