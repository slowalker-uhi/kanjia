package runtime

import (
	"strings"
	"testing"
)

// The two ffmpeg tails that send people to the wrong conclusion deserve a hint.
func TestVAAPIHintNamesTheMissingPiece(t *testing.T) {
	cases := []struct {
		name string
		msg  string
		want string
	}{
		{
			name: "no vendor driver",
			msg: "[AVHWDeviceContext @ 0x5] Failed to initialise VAAPI connection: -1 (unknown libva error).\n" +
				"Device creation failed: -5.",
			want: "intel-media-va-driver",
		},
		{
			name: "render node not readable",
			msg:  "Cannot open /dev/dri/renderD128: Permission denied",
			want: "video/render",
		},
		{
			name: "something else entirely",
			msg:  "Unknown encoder 'h264_vaapi'",
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := vaapiHint(c.msg)
			if c.want == "" {
				if got != "" {
					t.Fatalf("expected no hint, got %q", got)
				}
				return
			}
			if !strings.Contains(got, c.want) {
				t.Fatalf("hint %q does not mention %q", got, c.want)
			}
		})
	}
}

func argValue(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

// Round 73 (KJ-R73-002): the live lane alone asks libx264 for ultrafast. The
// shared h264Args (replay/export, WebRTC) must keep its veryfast preset byte for
// byte, and the VAAPI branch has no preset to change.
func TestLiveH264ArgsUseUltrafastWithoutTouchingOtherCallers(t *testing.T) {
	cpu := &Runtime{encReady: true, enc: EncoderInfo{AVC: "libx264"}}
	base := cpu.h264Args(720, "1200k", 0)
	live := cpu.h264LiveArgs(720, "1200k", 0)
	if got := argValue(base, "-preset"); got != "veryfast" {
		t.Fatalf("h264Args preset = %q, want veryfast (replay/WebRTC keep their quality)", got)
	}
	if got := argValue(live, "-preset"); got != "ultrafast" {
		t.Fatalf("h264LiveArgs preset = %q, want ultrafast", got)
	}
	if len(base) != len(live) {
		t.Fatalf("live args length %d != base %d", len(live), len(base))
	}
	for i := range base {
		if base[i] == "-preset" || (i > 0 && base[i-1] == "-preset") {
			continue // the one value that is supposed to differ
		}
		if base[i] != live[i] {
			t.Fatalf("arg %d differs: base %q vs live %q", i, base[i], live[i])
		}
	}

	vaapi := &Runtime{encReady: true, enc: EncoderInfo{AVC: "h264_vaapi", VAAPI: true}}
	vbase := vaapi.h264Args(720, "1200k", 0)
	vlive := vaapi.h264LiveArgs(720, "1200k", 0)
	if argValue(vlive, "-preset") != "" {
		t.Fatalf("VAAPI live args gained a preset: %v", vlive)
	}
	if strings.Join(vbase, "\x00") != strings.Join(vlive, "\x00") {
		t.Fatalf("VAAPI live args changed:\n base %v\n live %v", vbase, vlive)
	}
}
