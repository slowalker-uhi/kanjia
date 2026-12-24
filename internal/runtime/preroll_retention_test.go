package runtime

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/media"
	"kanjia/internal/recorder"
)

// h264IDRWithParams builds a minimal H.264 keyframe that carries its own
// SPS/PPS, so the recorder's pre-roll ring can start a GOP from it.
func h264IDRWithParams(lens string, ptsUS int64) media.Frame {
	nal := func(b ...byte) []byte { return append([]byte{0, 0, 0, 1}, b...) }
	data := nal(0x67, 0x42, 0x00, 0x1e, 0x95, 0xa8, 0x28, 0x0f, 0x00, 0x44, 0xfc, 0xb8, 0x08, 0x80)
	data = append(data, nal(0x68, 0xce, 0x3c, 0x80)...)
	data = append(data, nal(0x65, 0x88, 0x84, 0x00, 0x33, 0xff)...)
	return media.Frame{Lens: lens, Codec: media.CodecH264, Keyframe: true, HasParams: true, PTS: ptsUS, Data: data}
}

func h264InterFrame(lens string, ptsUS int64) media.Frame {
	payload := make([]byte, 400)
	return media.Frame{Lens: lens, Codec: media.CodecH264, PTS: ptsUS, Data: append([]byte{0, 0, 0, 1, 0x41, 0x9a}, payload...)}
}

// A target whose first hit is the oldest anchor targetFirstSeen accepts must
// still find its requested pre-roll in the recorder ring. The ring retention
// handed to the recorder (AITargetConfirm) and the anchor bound the event code
// enforces (aiConfirmLagMaxMS) have to be derived from the same rule: before
// KJ-R65-004 the retention used the legacy confirm-extra formula only, so at a
// low AI sampling rate (or a long static supplement interval) the anchor
// outlived the ring, the oldest GOP the anchor needs was already evicted and
// the segment opened at the anchor itself with the pre-roll missing.
func TestAITargetPreRollCoversAnchorBound(t *testing.T) {
	cases := []struct {
		name string
		fps  float64
		supp int
	}{
		{name: "default 2fps", fps: 2},
		{name: "half fps", fps: 0.5},
		{name: "lowest legal fps 0.1", fps: 0.1},
		{name: "lowest fps with 300s supplement", fps: 0.1, supp: 300},
		{name: "default fps with 300s supplement", fps: 2, supp: 300},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			cfg.AI.Enabled = true
			cfg.AI.FPS = tc.fps
			cfg.AI.SupplementSec = tc.supp
			cfg.Storage.AITargetPreSec = 5
			cfg.Storage.AITargetPostSec = 10
			r := &Runtime{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil))}

			pre := time.Duration(cfg.Storage.AITargetPreSec) * time.Second
			lag := time.Duration(r.aiConfirmLagMaxMS()) * time.Millisecond
			confirmExtra := r.aiConfirmExtra()
			// The retention plus the recorder's own confirm grace must reach at
			// least as far back as the oldest anchor the runtime accepts.
			if confirmExtra+5*time.Second < lag {
				t.Fatalf("retention %v < anchor bound %v: an accepted anchor can outlive the ring", confirmExtra+5*time.Second, lag)
			}
			rec := recorder.NewManager(recorder.Options{
				Root:            t.TempDir(),
				Target:          time.Duration(cfg.Storage.SegmentSec) * time.Second,
				AITargetPre:     pre,
				AITargetPost:    time.Duration(cfg.Storage.AITargetPostSec) * time.Second,
				AITargetConfirm: confirmExtra,
			})
			rec.SetLens("lens1", true)
			rec.SetLensMode("lens1", recorder.ModeAITargets)

			// 1 fps video, keyframe every 2 s. The confirming frame sits lag + 30 s
			// after the first frame, so the anchor (confirm - lag) is the oldest one
			// the runtime will accept.
			base := time.Now().UnixMicro()
			confirm := base + (lag.Milliseconds()+30_000)/2000*2000_000
			for pts := base; pts <= confirm; pts += 1_000_000 {
				if ((pts-base)/1_000_000)%2 == 0 {
					rec.Write(h264IDRWithParams("lens1", pts))
				} else {
					rec.Write(h264InterFrame("lens1", pts))
				}
			}
			anchor := confirm - lag.Microseconds()
			rec.NoteTarget("lens1", time.UnixMicro(confirm), time.UnixMicro(anchor), "person")
			rec.Write(h264InterFrame("lens1", confirm+1_000_000))

			stats := rec.Stats()
			if len(stats) != 1 || !stats[0].Open {
				t.Fatalf("stats = %+v, want one open AI target segment", stats)
			}
			wantStartMS := (anchor - pre.Microseconds()) / 1000
			if stats[0].StartMS > wantStartMS {
				t.Fatalf("segment starts at %d, want <= %d (anchor %d ms - pre %d ms): the requested pre-roll is outside the ring",
					stats[0].StartMS, wantStartMS, anchor/1000, pre.Milliseconds())
			}
		})
	}
}
