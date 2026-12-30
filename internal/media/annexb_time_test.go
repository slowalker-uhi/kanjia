package media

import (
	"bytes"
	"slices"
	"testing"
)

func TestAUSplitterVCLReadTime(t *testing.T) {
	for _, tc := range []struct {
		codec                      Codec
		prefix, key, extra, p, aud []byte
	}{
		{CodecH264, bytes.Join([][]byte{nal(9, 0xf0), nal(0x67, 1), nal(0x68, 1), nal(6, 1)}, nil),
			nal(0x65, 0x80), nal(0x41, 0x40), []byte{0, 0, 1, 0x41, 0x80}, nal(9, 0xf0)},
		{CodecH265, bytes.Join([][]byte{nal(70, 1), nal(64, 1), nal(66, 1), nal(68, 1), nal(78, 1)}, nil),
			nal(38, 1, 0x80), nal(2, 1, 0x40), []byte{0, 0, 1, 2, 1, 0x80}, nal(70, 1)},
	} {
		t.Run(tc.codec.String(), func(t *testing.T) {
			s := NewAUSplitter(tc.codec)
			var got []int64
			var data [][]byte
			emit := func(au []byte, at int64) {
				got = append(got, at)
				data = append(data, au)
			}
			s.FeedAt(tc.prefix, 1, emit)
			// Split every byte, including start codes, HEVC header and slice flag.
			for i, b := range tc.key {
				s.FeedAt([]byte{b}, 100+int64(i), emit)
			}
			s.FeedAt(tc.extra, 200, emit)
			s.FeedAt(tc.p[:2], 300, emit)
			s.FeedAt(tc.p[2:], 400, emit)
			if !slices.Equal(got, []int64{104}) || !bytes.Equal(data[0], bytes.Join([][]byte{tc.prefix, tc.key, tc.extra}, nil)) {
				t.Fatalf("first slice timestamp or payload lost: %v %x", got, data)
			}
			// The frame at 400 waits ten seconds for a boundary. The next
			// two VCLs really arrive after the gap, in the same read.
			s.FeedAt(bytes.Join([][]byte{tc.p, tc.p, tc.aud}, nil), 10_000_400, emit)
			if !slices.Equal(got, []int64{104, 400, 10_000_400, 10_000_400}) {
				t.Fatalf("delayed boundary, recovery or burst retimed: %v", got)
			}
			for _, au := range data[1:] {
				if !bytes.Equal(au, tc.p) {
					t.Fatalf("changed picture: %x", au)
				}
			}
			// A truncated tail gets no synthetic boundary on RTSP EOF. A
			// reconnect starts with a fresh splitter and an independent clock.
			s.FeedAt(tc.key[:5], 11_000_000, emit)
			s = NewAUSplitter(tc.codec)
			s.FeedAt(tc.key, 23, emit)
			s.FeedAt(tc.p, 41, emit)
			if len(got) != 5 || got[4] != 23 || !bytes.Equal(data[4], tc.key) {
				t.Fatalf("tail leaked across reconnect: %v %x", got, data)
			}
		})
	}
}
