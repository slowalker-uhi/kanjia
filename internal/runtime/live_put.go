package runtime

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/media"
)

// audioFeeder is the part of audioFeed the live loop uses: push never blocks.
type audioFeeder interface {
	push(media.Frame)
}

// viewerEvents is the subscription the live loop reads; *hub.Subscriber
// satisfies it.
type viewerEvents interface {
	Events() <-chan hub.Event
	Err() error
}

// livePutWaitResult says how a bounded keyframe wait ended. Each value maps to
// the endReason the live loop used before the wait learned to keep reading the
// subscription (Round 73, KJ-R73-002).
type livePutWaitResult int

const (
	livePutDone       livePutWaitResult = iota // the keyframe reached the sink
	livePutTimeout                             // livePutBound passed: endReason "starved"
	livePutClient                              // ctx canceled or the encoder stopped: "client"
	livePutReset                               // upstream reset during the wait: "reset"
	livePutHub                                 // hub closed the subscription: "hub"
	livePutHubStarved                          // hub closed it as starved: "starved"
)

// livePutQueueFrames bounds the video events kept while a keyframe waits for
// room in the sink: 120 frames is about 3 s at the 40 fps a dual-lens camera
// delivers, comfortably more than livePutBound's 2 s.
const livePutQueueFrames = 120

// livePutQueueStep is what happens to one non-audio video event that arrives
// while the keyframe put waits for room in the sink.
type livePutQueueStep int

const (
	liveQueueKeep    livePutQueueStep = iota // append it to the queue, in order
	liveQueueDrop                            // drop it: the queue is full or we are skipping
	liveQueueRestart                         // a keyframe ends the skip: drop the queue, start here
)

// livePutQueueStepFor is the pure part of the bounded wait's queue policy. It
// is the "skip to the next keyframe" rule of liveFrameStepFor applied to the
// pending queue instead of the sink: while there is room the frames are kept
// in order; once the queue is full the frames after the gap are useless to
// the decoder, so the queue is dropped and only a keyframe may restart it.
func livePutQueueStepFor(queued, max int, skipping, keyframe bool) livePutQueueStep {
	if keyframe {
		if skipping || queued >= max {
			return liveQueueRestart
		}
		return liveQueueKeep
	}
	if skipping || queued >= max {
		return liveQueueDrop
	}
	return liveQueueKeep
}

// livePutBuffer is the ordered queue of video events collected while the live
// loop is blocked in a keyframe put. The live loop owns it, but the methods
// lock: a test reads len() while the wait goroutine fills it, and the race
// detector rightly cares.
type livePutBuffer struct {
	mu       sync.Mutex
	events   []hub.Event
	max      int
	skipping bool
	dropped  int
}

func newLivePutBuffer(max int) *livePutBuffer {
	if max <= 0 {
		max = livePutQueueFrames
	}
	return &livePutBuffer{max: max}
}

func (b *livePutBuffer) len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.events)
}

func (b *livePutBuffer) pop() hub.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	ev := b.events[0]
	b.events = b.events[1:]
	return ev
}

// skippingNow reports whether the queue is waiting for a keyframe after an
// overflow: the main loop must keep dropping non-keyframes until then.
func (b *livePutBuffer) skippingNow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.skipping
}

func (b *livePutBuffer) capacity() int { return b.max }

// push adds one non-audio video event. It reports whether this was the first
// drop of an overflow episode (so the caller can log it once) and whether a
// keyframe restarted the queue after a skip.
func (b *livePutBuffer) push(ev hub.Event) (overflow, restart bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch livePutQueueStepFor(len(b.events), b.max, b.skipping, ev.Frame.Keyframe) {
	case liveQueueKeep:
		b.events = append(b.events, ev)
	case liveQueueDrop:
		if !b.skipping {
			b.skipping = true
			overflow = true
			// The buffered prefix cannot be decoded once the gap exists, so
			// it goes with the frame that started the skip.
			b.dropped += len(b.events)
			b.events = b.events[:0]
		}
		b.dropped++
	case liveQueueRestart:
		b.dropped += len(b.events)
		b.events = append(b.events[:0], ev)
		b.skipping = false
		restart = true
	}
	return overflow, restart
}

// takeDropped returns the frames the buffer dropped since the last call and
// resets the count, so the loop can fold them into its skipped total.
func (b *livePutBuffer) takeDropped() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.dropped
	b.dropped = 0
	return n
}

// livePutWait waits up to bound for room in the sink for one keyframe.
//
// Round 73 (KJ-R73-002) second root cause: the old put blocked the whole loop,
// so while it waited the loop stopped reading the subscription and stopped
// pushing audio. The audio feed ran dry, ffmpeg's audio input blocked in
// read(fd=3), ffmpeg stopped reading video stdin and the sink never drained -
// a deadlock until the client watchdog fired. Here the wait keeps reading:
// audio goes straight to the feed (push never blocks), video is kept in order
// in the bounded pending queue for the main loop to replay, and reset / close /
// cancel end the wait with the same endReason the main loop would have used.
//
// warnAfter > 0 logs one Info line ("live: sink full, waiting for room") when
// the wait crosses it; the line is emitted at most once per wait.
func livePutWait(ctx context.Context, sink *videoSink, sub viewerEvents, feed audioFeeder,
	log *slog.Logger, lens string, data []byte, bound, warnAfter time.Duration,
	pending *livePutBuffer) livePutWaitResult {
	putCtx, putCancel := context.WithTimeout(ctx, bound)
	defer putCancel()

	waitStart := time.Now()
	var warnC <-chan time.Time
	if warnAfter > 0 && warnAfter < bound {
		warn := time.NewTimer(warnAfter)
		defer warn.Stop()
		warnC = warn.C
	}
	for {
		select {
		case sink.in <- data:
			return livePutDone
		case <-putCtx.Done():
			if ctx.Err() != nil {
				return livePutClient
			}
			return livePutTimeout
		case <-sink.done:
			// The encoder stopped: the old put reported this as a client end.
			return livePutClient
		case <-warnC:
			warnC = nil
			if log != nil {
				log.Info("live: sink full, waiting for room", "lens", lens,
					"wait_ms", time.Since(waitStart).Milliseconds())
			}
		case ev, ok := <-sub.Events():
			if !ok {
				if errors.Is(sub.Err(), hub.ErrViewerStarved) {
					return livePutHubStarved
				}
				return livePutHub
			}
			if ev.Frame.Audio {
				if feed != nil {
					feed.push(ev.Frame)
				}
				continue
			}
			if ev.Reset {
				return livePutReset
			}
			if len(ev.Frame.Data) == 0 {
				continue
			}
			overflow, restart := pending.push(ev)
			if log != nil {
				if overflow {
					log.Info("live: keyframe wait buffer full, skipping to the next keyframe",
						"lens", lens, "queued", pending.capacity())
				}
				if restart {
					log.Info("live: keyframe wait restarted at a keyframe",
						"lens", lens, "queued", pending.len())
				}
			}
		}
	}
}
