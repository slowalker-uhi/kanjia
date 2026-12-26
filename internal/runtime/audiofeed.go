package runtime

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/media"
)

// audioFeed turns the camera's bare Opus packets into an Ogg stream on a pipe,
// which is how ffmpeg gets a second input. Video still arrives on stdin; the
// audio pipe is handed over as fd 3 via cmd.ExtraFiles.
type audioFeed struct {
	r    *os.File // read end, owned by the ffmpeg process after Start
	w    *os.File
	ogg  *media.OggOpusWriter
	ch   chan media.Frame
	done chan struct{}
	once sync.Once

	log     *slog.Logger
	lens    string
	dropped atomic.Int64
}

func newAudioFeed(serial uint32, log *slog.Logger, lens string) (*audioFeed, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	a := &audioFeed{
		r:    pr,
		w:    pw,
		ogg:  media.NewOggOpusWriter(pw, serial, 1),
		ch:   make(chan media.Frame, 128),
		done: make(chan struct{}),
		log:  log,
		lens: lens,
	}
	go a.run()
	return a, nil
}

func (a *audioFeed) run() {
	defer close(a.done)
	if err := a.write(func() error { return a.ogg.Header() }); err != nil {
		a.logf("audiofeed: header failed", err, 0)
		return
	}
	n := 0
	var lastPTS int64
	// Round 73 (KJ-R73-002): the live loop used to stop pushing audio while it
	// sat in a sink put; ffmpeg's audio input then blocked in read(fd=3) and
	// stopped reading video stdin. This timer makes a dry audio feed visible in
	// the log ("audiofeed: idle") instead of only in /proc.
	idle := time.NewTimer(liveAudioIdleAfter)
	defer idle.Stop()
	lastPacket := time.Now()
	var lastWarn time.Time
	for {
		select {
		case f, ok := <-a.ch:
			if !ok {
				_ = a.write(func() error { return a.ogg.Close() })
				if a.log != nil {
					a.log.Info("audiofeed: closed", "lens", a.lens, "packets", n, "dropped", a.dropped.Load())
				}
				return
			}
			lastPacket = time.Now()
			resetTimer(idle, liveAudioIdleAfter)
			samples := opusSamples(lastPTS, f.PTS)
			lastPTS = f.PTS
			if err := a.write(func() error { return a.ogg.WritePacket(f.Data, samples) }); err != nil {
				a.logf("audiofeed: write failed", err, n)
				return
			}
			n++
		case <-idle.C:
			now := time.Now()
			if a.log != nil && (lastWarn.IsZero() || now.Sub(lastWarn) >= liveAudioIdleWarnEvery) {
				a.log.Warn("audiofeed: idle", "lens", a.lens,
					"since_ms", now.Sub(lastPacket).Milliseconds())
				lastWarn = now
			}
			// Rate limited: at most one line per window, even when packets
			// resume between two dry stretches.
			idle.Reset(liveAudioIdleWarnEvery)
		}
	}
}

// liveAudioIdleAfter is how long the audio feed may sit without a packet
// before it warns once: the live loop is not pushing audio any more.
//
// Two seconds, not one: the RTSP source re-encodes sound into Ogg on fd 3 and
// ffmpeg's Ogg muxer flushes a page once per second (page_duration default
// 1 s), so an RTSP camera delivers ~50 packets in a burst and then nothing for
// ~1 s (measured in the Round 73 LAB: audio_age_ms 900-1050 ms, and a 1 s
// threshold logged "audiofeed: idle" every second for every RTSP lens). The
// deadlock gap this line exists to show is 12-15 s, so 2 s still catches it.
const liveAudioIdleAfter = 2 * time.Second

// liveAudioIdleWarnEvery is the minimum interval between two "audiofeed: idle"
// warnings, so a viewer that stopped watching for a long time logs once per
// window instead of every second.
const liveAudioIdleWarnEvery = 5 * time.Second

// resetTimer re-arms t for d, discarding a tick that has already fired.
func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

// opusSamples is how far this packet advances the Ogg granule, in 48 kHz
// samples. Each camera packet is 20 ms (960 samples), but frames do get
// dropped under load; counting a fixed 960 per packet then makes the audio
// timeline run slower than the video and the muxer waits for it forever.
// Arrival time is the only clock we have, so use it.
//
// The upper bound is one second, not 100 ms (Round 73, KJ-R73-002): camera-2
// pauses for ~0.5 s every ~4 s and its next packet arrives ~0.6 s later. A
// 100 ms ceiling cut every pause to 100 ms, so the Ogg timeline ran ~12%
// slower than the wall clock (measured 0.878-0.899 of real time in the LAB
// feeder), the mp4 muxer waited for the audio that far behind, ffmpeg stopped
// reading video stdin and the 48 frame sink filled after ~15 s. A one second
// bound keeps a real pause on the timeline and still caps a stall that is not
// audio at all (the recorder's addAudio uses the same 1 s ceiling).
const opusMaxGapSamples = 48000

func opusSamples(lastPTS, pts int64) int {
	const def = 960
	if lastPTS <= 0 || pts <= lastPTS {
		return def
	}
	n := int((pts - lastPTS) * 48000 / 1_000_000)
	if n < 120 {
		n = 120
	}
	if n > opusMaxGapSamples {
		n = opusMaxGapSamples
	}
	return n
}

func (a *audioFeed) logf(msg string, err error, packets int) {
	if a.log != nil {
		a.log.Warn(msg, "lens", a.lens, "packets", packets, "err", err)
	}
}

// write bounds every write: ffmpeg may exit (or stop reading) while we still
// have packets queued, and a blocked pipe write would otherwise hang the
// session teardown forever.
func (a *audioFeed) write(fn func() error) error {
	_ = a.w.SetWriteDeadline(time.Now().Add(2 * time.Second))
	return fn()
}

// push never blocks: a viewer that cannot keep up loses audio, not video.
func (a *audioFeed) push(f media.Frame) {
	select {
	case a.ch <- f:
	default:
		a.dropped.Add(1)
	}
}

func (a *audioFeed) close() {
	a.once.Do(func() {
		close(a.ch)
		select {
		case <-a.done:
		case <-time.After(3 * time.Second):
			// A write is stuck; closing the pipe is what unblocks it.
			_ = a.w.Close()
			<-a.done
		}
		_ = a.w.Close()
	})
}

// collectAudio waits up to wait for the first audio packet, buffering the video
// that arrives meanwhile so the caller can hand both to ffmpeg in order. A lens
// with no microphone simply times out and gets a video-only stream.
func collectAudio(ctx context.Context, sub *hub.Subscriber, wait time.Duration, maxAudio int) (audio, video []media.Frame, ok bool) {
	if wait <= 0 {
		return nil, nil, false
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return audio, video, ok
		case <-timer.C:
			return audio, video, ok
		case ev, more := <-sub.Events():
			if !more {
				return audio, video, ok
			}
			if ev.Reset || len(ev.Frame.Data) == 0 {
				continue
			}
			if ev.Frame.Audio {
				ok = true
				audio = append(audio, ev.Frame)
				if maxAudio > 0 && len(audio) >= maxAudio {
					return audio, video, ok
				}
				continue
			}
			video = append(video, ev.Frame)
		}
	}
}
