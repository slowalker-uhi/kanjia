package runtime

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"kanjia/internal/store"
)

// The classifier is driven by what ffmpeg actually prints, and those strings
// change between ffmpeg releases. The first real GitHub-hosted CI run (ffmpeg 6
// on Ubuntu 24.04) failed here: a missing file was reported as
// "Error opening input: No such file or directory", which matched the generic
// "error opening input" corruption pattern and would have abandoned a recording
// that a retention sweep was halfway through deleting.
//
// These cases are the exact lines from that run plus the older wording, so the
// ordering cannot regress silently on one ffmpeg version while passing on the
// other.
func TestMissingInputIsRetryableNotCorruption(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{
			name: "ffmpeg6 error opening input",
			err:  fmt.Errorf("ffmpeg frame: exit status 254: [in#0 @ 0x5ef799b81c40] Error opening input: No such file or directory"),
		},
		{
			name: "ffmpeg5 bare no such file",
			err:  fmt.Errorf("ffmpeg frame: exit status 1: gone.mp4: No such file or directory"),
		},
		{
			name: "go os.ErrNotExist",
			err:  fmt.Errorf("ffmpeg frame: %w", os.ErrNotExist),
		},
	}
	for _, c := range cases {
		got := classifyScanFailure(c.err, scanEnv{RootOK: true})
		if got.Reason != store.ReasonIOTimeout || got.Permanent || got.Blocked {
			t.Errorf("%s: classify = %+v, want retryable io_timeout", c.name, got)
		}
	}
}

// A damaged container is still permanent damage: moving the not-found check
// earlier must not turn real corruption into an endless retry.
func TestDamagedContainerStaysPermanent(t *testing.T) {
	for _, msg := range []string{
		"ffmpeg frame: exit status 1: moov atom not found",
		"ffmpeg frame: exit status 1: Invalid data found when processing input",
		"ffmpeg frame: exit status 1: Could not find codec parameters",
	} {
		got := classifyScanFailure(errors.New(msg), scanEnv{RootOK: true})
		if got.Reason != store.ReasonCorrupt || !got.Permanent {
			t.Errorf("%q: classify = %+v, want permanent corrupt", msg, got)
		}
	}
}

// An unmounted volume outranks every string: the file is not the problem.
func TestUnreadableRootIsBlockedNotCorrupt(t *testing.T) {
	got := classifyScanFailure(errors.New("ffmpeg frame: exit status 254: Error opening input: No such file or directory"),
		scanEnv{RootOK: false})
	if got.Reason != store.ReasonMountMissing || !got.Blocked {
		t.Fatalf("classify = %+v, want blocked mount_missing", got)
	}
}
