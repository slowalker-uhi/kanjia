//go:build motiondiag

package main

import (
	"testing"

	"kanjia/internal/media"
)

// The actual splitter may emit several AUs per Feed. The first VCL is
// neither the SPS nor necessarily in the read that released the picture.
func TestReadTrace(t *testing.T) {
	stream := []byte{
		0, 0, 1, 0x67, 0x80, 0, 0, 1, 0x65, 0x80,
		0, 0, 0, 1, 0x41, 0x80,
		0, 0, 1, 0x41, 0x80,
		0, 0, 1, 9,
	}
	for _, split := range []int{12, 14, 15, 16} {
		var trace readTrace
		s := media.NewAUSplitter(media.CodecH264)
		for i, p := range [][]byte{stream[:2], stream[2:split], stream[split:]} {
			trace.chunk(p, int64(i+1))
			for _, au := range s.Feed(p) {
				trace.delivered(media.Frame{Codec: media.CodecH264, Data: au}, 4)
			}
		}
		if trace.invalid || len(trace.aus) != 3 || trace.aus[0][3] != 8 || trace.aus[1][3] != 14 ||
			trace.aus[2][3] != 19 || trace.aus[1][4] != 25 || trace.aus[2][4] != 25 {
			t.Fatalf("split=%d: %+v", split, trace.aus)
		}
		trace.delivered(media.Frame{Codec: media.CodecH264, Data: stream[:5]}, 5)
		if !trace.invalid {
			t.Fatal("accepted bytes outside the pending suffix")
		}
	}
}
