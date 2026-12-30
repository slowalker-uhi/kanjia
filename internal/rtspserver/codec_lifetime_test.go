package rtspserver

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"kanjia/internal/media"
)

func TestRTSPStreamEndClosesControlConnection(t *testing.T) {
	for _, mode := range []string{"describe", "play", "mismatch", "eof", "shutdown"} {
		t.Run(mode, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			frames := make(chan media.Frame, 1)
			ended := make(chan struct{})
			released := make(chan struct{})
			st := &Stream{Codec: media.CodecH264, Params: [][]byte{{0x67, 1}}, Frames: frames, Close: func() { close(released) }}
			if mode == "describe" || mode == "play" {
				st.Done = ended
			}
			srv := New(Options{Open: func(string) (*Stream, error) { return st, nil }})
			go srv.serve(server)
			if err := client.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			br := bufio.NewReader(client)
			request := func(method string) string {
				t.Helper()
				if _, err := fmt.Fprintf(client, "%s rtsp://local/lens/cam/0 RTSP/1.0\r\nCSeq: 1\r\nTransport: RTP/AVP/TCP\r\n\r\n", method); err != nil {
					t.Fatal(err)
				}
				r, err := readRequest(br)
				if err != nil || r.url != "200" {
					t.Fatalf("response: %+v %v", r, err)
				}
				return string(r.body)
			}
			if sdp := request("DESCRIBE"); !strings.Contains(sdp, "H264/90000") {
				t.Fatal(sdp)
			}
			if mode != "describe" {
				request("SETUP")
				request("PLAY")
				frames <- media.Frame{Codec: media.CodecH264, Data: []byte{0, 0, 0, 1, 0x41, 0x80}}
				var pkt [18]byte
				if _, err := io.ReadFull(br, pkt[:]); err != nil || pkt[0] != '$' || pkt[16] != 0x41 {
					t.Fatalf("expected H264 RTP: %x %v", pkt, err)
				}
			}
			switch mode {
			case "shutdown":
				if err := srv.Close(); err != nil {
					t.Fatal(err)
				}
			case "eof":
				close(frames)
			case "mismatch":
				// No old SPS or RTP payload may precede the EOF.
				frames <- media.Frame{Codec: media.CodecH265, Keyframe: true, Data: []byte{0, 0, 1, 0x26, 1, 0x80}}
			default:
				close(ended)
			}
			if _, err := br.ReadByte(); err != io.EOF {
				t.Fatalf("expected connection EOF, got %v", err)
			}
			select {
			case <-released:
			case <-time.After(time.Second):
				t.Fatal("stream not released")
			}
		})
	}
}
