package runtime

import "testing"

// The camera sends 20 ms Opus packets, but it also drops some of them. The
// Ogg granule has to follow the wall clock, or ffmpeg thinks the audio track
// runs slower than the video and the HLS muxer waits for it forever.
func TestOpusSamplesFollowsArrivalTime(t *testing.T) {
	cases := []struct {
		name    string
		lastPTS int64
		pts     int64
		want    int
	}{
		{"first packet", 0, 1_000_000, 960},
		{"backwards", 2_000_000, 1_000_000, 960},
		{"same stamp", 2_000_000, 2_000_000, 960},
		{"one frame", 1_000_000, 1_020_000, 960},
		{"one dropped", 1_000_000, 1_040_000, 1920},
		{"tiny gap clamps up", 1_000_000, 1_001_000, 120},
		// camera-2 pauses ~0.5 s every ~4 s and the next packet arrives
		// ~0.6 s later (Round 73 gap probe: audio_age peaks 482 ms). The
		// pause must stay on the audio timeline: cutting it to 100 ms made
		// the Ogg timeline 12% slower than the video, the muxer waited for
		// audio, stopped reading video stdin and the sink filled (KJ-R73-002).
		{"camera-2 pause 500 ms is kept", 1_000_000, 1_500_000, 24000},
		{"camera-2 pause 560 ms is kept", 1_000_000, 1_560_000, 26880},
		{"one second gap is kept", 1_000_000, 2_000_000, 48000},
		{"long pause clamps to one second", 1_000_000, 5_000_000, 48000},
		{"stall over a second is still capped", 1_000_000, 3_500_000, 48000},
	}
	for _, c := range cases {
		if got := opusSamples(c.lastPTS, c.pts); got != c.want {
			t.Errorf("%s: opusSamples(%d, %d) = %d, want %d",
				c.name, c.lastPTS, c.pts, got, c.want)
		}
	}
}

// The upper bound has to cover the camera-2 pause with margin, and still cap
// a real stall: a bound below the ~0.5-0.6 s pause reintroduces the drift, a
// bound of minutes would let one late packet claim the whole gap.
func TestOpusSamplesBoundCoversTheSourcePause(t *testing.T) {
	if opusMaxGapSamples != 48000 {
		t.Fatalf("opusMaxGapSamples = %d, want 48000 (1 s)", opusMaxGapSamples)
	}
	if opusMaxGapSamples < 24_000*2 {
		t.Fatalf("opusMaxGapSamples = %d, want at least twice the 500 ms pause", opusMaxGapSamples)
	}
}
