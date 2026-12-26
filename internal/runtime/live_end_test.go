package runtime

import (
	"errors"
	"testing"
)

// KJ-R71-001: when the viewer goes away the live session kills ffmpeg itself,
// so Wait returns "signal: killed" (and ffmpeg may print a decoder line while
// dying). That is the normal end of a viewer, not a fault; every other end
// reason keeps its WARN.
func TestLiveOutputWarnsExceptOnClientDisconnect(t *testing.T) {
	killed := errors.New("signal: killed")
	cases := []struct {
		name      string
		endReason string
		werr      error
		msg       string
		warn      bool
	}{
		{"client disconnect, killed", "client", killed, "", false},
		{"client disconnect with trailing decoder line", "client", killed, "Could not find ref with POC 2", false},
		{"ffmpeg ended on its own", "ffmpeg", errors.New("exit status 1"), "Invalid data found", true},
		{"hub closed the viewer", "hub", nil, "Could not find ref with POC 2", true},
		{"viewer starved", "starved", nil, "Duplicate POC in a sequence", true},
		// Round 73 (KJ-R73-002): our own skip bound cancels ffmpeg, so the
		// "signal: killed" Wait result is expected and must not become a WARN.
		{"skipped to a keyframe, killed", "skipped", killed, "", false},
		{"skipped to a keyframe with a trailing decoder line", "skipped", killed, "Could not find ref with POC 2", false},
		{"upstream reset", "reset", nil, "Could not find ref with POC 2", true},
		{"clean end without output", "ffmpeg", nil, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := liveOutputIsWarn(tc.endReason, tc.werr, tc.msg); got != tc.warn {
				t.Fatalf("liveOutputIsWarn(%q, %v, %q) = %v, want %v",
					tc.endReason, tc.werr, tc.msg, got, tc.warn)
			}
		})
	}
}
