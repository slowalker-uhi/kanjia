package decode

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"kanjia/internal/media"
)

// splitAnnexBAUs groups an Annex-B H.264 stream into access units: a new unit
// starts at every VCL NAL (types 1..5); parameter sets and SEI that precede it
// belong to that unit. It is a test helper, not a parser.
func splitAnnexBAUs(b []byte) [][]byte {
	type nal struct{ start, hdr, end int }
	var nals []nal
	for i := 0; i+3 < len(b); {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			nals = append(nals, nal{start: i, hdr: i + 3})
			i += 3
		} else if b[i] == 0 && b[i+1] == 0 && b[i+2] == 0 && b[i+3] == 1 {
			nals = append(nals, nal{start: i, hdr: i + 4})
			i += 4
		} else {
			i++
		}
	}
	for k := range nals {
		if k+1 < len(nals) {
			nals[k].end = nals[k+1].start
		} else {
			nals[k].end = len(b)
		}
	}
	var aus [][]byte
	curStart := -1
	curEnd := 0
	for _, n := range nals {
		if curStart < 0 {
			curStart = n.start
		}
		curEnd = n.end
		typ := b[n.hdr] & 0x1f
		if typ >= 1 && typ <= 5 {
			aus = append(aus, b[curStart:curEnd])
			curStart = -1
		}
	}
	if curStart >= 0 {
		aus = append(aus, b[curStart:curEnd])
	}
	return aus
}

// TestBFrameProbe feeds a recorded H.264 Annex-B stream through the real
// Extractor and reports whether decoded frames arrive. It runs only when
// KJ_BFRAMES_FILE points at a stream, so the normal test suite is unaffected.
func TestBFrameProbe(t *testing.T) {
	path := os.Getenv("KJ_BFRAMES_FILE")
	if path == "" {
		t.Skip("KJ_BFRAMES_FILE not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	aus := splitAnnexBAUs(data)
	keys := 0
	for _, au := range aus {
		if kf, _ := media.Classify(media.CodecH264, au); kf {
			keys++
		}
	}
	var logs bytes.Buffer
	lg := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ext := New(Options{FFmpeg: "ffmpeg", Width: 320, Height: 180, FPS: 2, PixFmt: "rgb24", Logger: lg})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ext.Start(ctx)
	go func() {
		for _, au := range aus {
			kf, _ := media.Classify(media.CodecH264, au)
			ext.Write(au, kf)
			time.Sleep(12 * time.Millisecond)
		}
	}()
	frames := 0
	deadline := time.After(12 * time.Second)
loop:
	for {
		select {
		case <-ext.Frames():
			frames++
		case <-deadline:
			break loop
		}
	}
	ext.Close()
	t.Logf("file=%s bytes=%d aus=%d keyframes=%d frames=%d dropped=%d gapDrops=%d", path, len(data), len(aus), keys, frames, ext.Dropped(), ext.GapDrops())
	if frames == 0 {
		t.Fatalf("no decoded frames; logs: %s", logs.String())
	}
}
