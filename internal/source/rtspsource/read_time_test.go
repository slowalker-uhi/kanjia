package rtspsource

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/media"
)

// Exercise Run itself: the first read must precede the online callback,
// even if that callback delays delivery. The partial next AU stays at EOF.
func TestVideoPTSPrecedesDelivery(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs /bin/sh for the local pipe fixture")
	}
	for codec, stream := range map[media.Codec]string{
		media.CodecH264: `\000\000\001\145\200\000\000\001\101\200`,
		media.CodecH265: `\000\000\001\046\001\200\000\000\001\002\001\200`,
	} {
		t.Run(codec.String(), func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "ffmpeg")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '"+stream+"'\n"), 0700); err != nil {
				t.Fatal(err)
			}
			var online int64
			s := New(Config{Codec: codec, FFmpeg: bin, OnStatus: func(status int) {
				if status == 4 {
					online = time.Now().UnixMicro()
					time.Sleep(2 * time.Millisecond)
				}
			}})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for range 2 {
				start := time.Now().UnixMicro()
				var frames []media.Frame
				err := s.Run(ctx, func(f media.Frame) { frames = append(frames, f) })
				if len(frames) != 1 || frames[0].PTS < start || frames[0].PTS > online || frames[0].Seq != 1 {
					t.Fatalf("frames=%v want one PTS in [%d,%d], run=%v", frames, start, online, err)
				}
			}
		})
	}
}
