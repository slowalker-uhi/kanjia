package runtime

import (
	"testing"
	"time"
)

// Round 73 (KJ-R73-002): the live loop's back-pressure state machine. The
// production failure was a sink that filled faster than the CPU encoder could
// drain it; the loop then skipped to the next keyframe and, because the camera
// only sends one IDR per session, sat there until the client's 12 s watchdog.
// liveSkipBound ends the session after ~3 s with endReason "skipped".
func TestLiveFrameStepForSkipBound(t *testing.T) {
	cases := []struct {
		name      string
		skipping  bool
		keyframe  bool
		accepted  bool
		since     time.Duration
		want      liveFrameStep
		reasoning string
	}{
		{"accepted frame is written", false, false, true, 0, liveStepWrite, "room in the sink"},
		{"accepted keyframe is written", false, true, true, 0, liveStepWrite, "room in the sink"},
		{"rejected non-keyframe starts skipping", false, false, false, 0, liveStepSkip, "sink full, not an IDR"},
		{"rejected keyframe waits for room", false, true, false, 0, liveStepPut, "IDR is the only resync point"},
		{"skipping non-keyframe within the bound is dropped", true, false, false, 2 * time.Second, liveStepSkip, "still waiting for an IDR"},
		{"skipping non-keyframe past the bound ends the session", true, false, false, liveSkipBound + 100*time.Millisecond, liveStepEnd, "no keyframe in time"},
		{"skipping non-keyframe at the bound is still dropped", true, false, false, liveSkipBound, liveStepSkip, "bound is strict >"},
		{"skipping keyframe with room is written", true, true, true, 2 * time.Second, liveStepWrite, "the IDR ends the skip"},
		{"skipping keyframe with a full sink waits for room", true, true, false, 2 * time.Second, liveStepPut, "the IDR ends the skip via put"},
		{"skipping non-keyframe ignores a probe result", true, false, true, 100 * time.Millisecond, liveStepSkip, "the loop does not probe while skipping"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := liveFrameStepFor(c.skipping, c.keyframe, c.accepted, c.since)
			if got != c.want {
				t.Fatalf("liveFrameStepFor(%v, %v, %v, %v) = %v, want %v (%s)",
					c.skipping, c.keyframe, c.accepted, c.since, got, c.want, c.reasoning)
			}
		})
	}
}

// The skip bound has to sit well below the client watchdog (12 s) and below the
// stalled-viewer bound (15 s): the client must learn the session ended before
// it gives up by itself.
func TestLiveSkipBoundIsBelowTheClientWatchdog(t *testing.T) {
	if liveSkipBound >= liveStallBound {
		t.Fatalf("liveSkipBound %v must stay below liveStallBound %v", liveSkipBound, liveStallBound)
	}
	if liveSkipBound >= 12*time.Second {
		t.Fatalf("liveSkipBound %v must stay below the client's 12 s watchdog", liveSkipBound)
	}
}

// Round 73 (KJ-R73-002): the normal sink depth grew from 24 to 48 frames (~1.2 s
// at 40 fps) so a CPU hiccup does not immediately start the skip path; the low
// bandwidth lane keeps its 90-frame (6 s at 15 fps) buffer.
func TestVideoSinkDepth(t *testing.T) {
	w := newBlockingWriter()
	normal := newVideoSink(w, false)
	defer normal.close()
	if got := cap(normal.in); got != 48 {
		t.Fatalf("normal sink depth = %d, want 48", got)
	}
	small := newVideoSink(w, true)
	defer small.close()
	if got := cap(small.in); got != 90 {
		t.Fatalf("low-band sink depth = %d, want 90", got)
	}
}
