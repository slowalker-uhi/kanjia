package rtspsource

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"kanjia/internal/decode"
	"kanjia/internal/media"
)

// TestRTSPBFrameProbe pulls a real RTSP stream (KJ_RTSP_URL) through the
// production rtspsource and feeds the access units into the real decode
// Extractor, so the first stage that stops producing can be located.
func TestRTSPBFrameProbe(t *testing.T) {
	url := os.Getenv("KJ_RTSP_URL")
	if url == "" {
		t.Skip("KJ_RTSP_URL not set")
	}
	var logs bytesBuffer
	lg := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ext := decode.New(decode.Options{FFmpeg: "ffmpeg", Width: 320, Height: 180, FPS: 2, PixFmt: "rgb24", Logger: lg})
	ext.Start(ctx)
	decoded := 0
	go func() {
		for range ext.Frames() {
			decoded++
		}
	}()
	var frames, keys, params int
	var first []string
	src := New(Config{URL: url, Lens: "probe#1", Codec: media.CodecH264, Transport: "tcp", Logger: lg})
	go func() {
		_ = src.Run(ctx, func(f media.Frame) {
			if f.Audio {
				return
			}
			frames++
			if f.Keyframe {
				keys++
			}
			if f.HasParams {
				params++
			}
			if len(first) < 8 {
				first = append(first, fmtFrame(f))
			}
			ext.Write(f.Data, f.Keyframe)
		})
	}()
	time.Sleep(15 * time.Second)
	cancel()
	time.Sleep(500 * time.Millisecond)
	t.Logf("frames=%d keyframes=%d params=%d decoded=%d dropped=%d gapDrops=%d first=%v", frames, keys, params, decoded, ext.Dropped(), ext.GapDrops(), first)
	if frames == 0 || decoded == 0 {
		t.Fatalf("pipeline stalled: frames=%d decoded=%d logs=%s", frames, decoded, logs.String())
	}
}

func fmtFrame(f media.Frame) string {
	k := "P"
	if f.Keyframe {
		k = "K"
	}
	if f.HasParams {
		k += "+params"
	}
	return k
}

type bytesBuffer struct{ b []byte }

func (w *bytesBuffer) Write(p []byte) (int, error) { w.b = append(w.b, p...); return len(p), nil }
func (w *bytesBuffer) String() string              { return string(w.b) }
