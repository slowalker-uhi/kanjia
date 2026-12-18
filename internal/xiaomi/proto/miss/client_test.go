package miss

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"testing"
	"time"

	"kanjia/internal/xiaomi/proto/crypto"
)

// writeRecConn is a Conn that records encrypted command writes and serves
// canned packets to ReadPacket.
type writeRecConn struct {
	writes [][]byte
	hdr    []byte
	pay    []byte
}

func (c *writeRecConn) Protocol() string                      { return "test" }
func (c *writeRecConn) Version() string                       { return "test" }
func (c *writeRecConn) ReadCommand() (uint32, []byte, error)  { return 0, nil, nil }
func (c *writeRecConn) ReadPacket() ([]byte, []byte, error)   { return c.hdr, c.pay, nil }
func (c *writeRecConn) WritePacket(hdr, payload []byte) error { return nil }
func (c *writeRecConn) RemoteAddr() net.Addr                  { return nil }
func (c *writeRecConn) SetDeadline(t time.Time) error         { return nil }
func (c *writeRecConn) Close() error                          { return nil }
func (c *writeRecConn) WriteCommand(cmd uint32, data []byte) error {
	if cmd != cmdEncoded {
		return fmt.Errorf("unexpected command %#x", cmd)
	}
	c.writes = append(c.writes, append([]byte(nil), data...))
	return nil
}

func decodeWritten(t *testing.T, c *writeRecConn, key []byte) []byte {
	t.Helper()
	if len(c.writes) != 1 {
		t.Fatalf("writes = %d, want 1", len(c.writes))
	}
	plain, err := crypto.Decode(c.writes[0], key)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return plain
}

// A dual-lens body must request both lenses in ONE session: two sessions
// exhaust the camera's two client slots and the Mi Home app reports
// "设备超过最大同时连接数量".
func TestStartMediaBothRequestsBothLensesInOneSession(t *testing.T) {
	key := bytes.Repeat([]byte{0x11}, 32)
	conn := &writeRecConn{}
	c := &Client{Conn: conn, key: key, model: ModelIsaHlmax}
	if err := c.StartMedia("both", "3", "1"); err != nil {
		t.Fatal(err)
	}
	plain := decodeWritten(t, conn, key)
	if got := binary.BigEndian.Uint32(plain[:4]); got != cmdVideoStart {
		t.Fatalf("command = %#x, want %#x", got, cmdVideoStart)
	}
	want := `{"videoquality":3,"videoquality2":3,"enableaudio":1}`
	if got := string(plain[4:]); got != want {
		t.Errorf("payload = %s, want %s", got, want)
	}
}

// The legacy single-channel requests stay untouched: channel 0 asks for the
// main stream only, channel 1 asks for the second lens only.
func TestStartMediaSingleChannelRequestsUnchanged(t *testing.T) {
	key := bytes.Repeat([]byte{0x22}, 32)
	cases := []struct {
		channel string
		want    string
	}{
		{"0", `{"videoquality":3,"enableaudio":1}`},
		{"1", `{"videoquality":-1,"videoquality2":3,"enableaudio":1}`},
	}
	for _, tc := range cases {
		conn := &writeRecConn{}
		c := &Client{Conn: conn, key: key, model: ModelIsaHlmax}
		if err := c.StartMedia(tc.channel, "3", "1"); err != nil {
			t.Fatal(err)
		}
		plain := decodeWritten(t, conn, key)
		if got := string(plain[4:]); got != tc.want {
			t.Errorf("channel %q payload = %s, want %s", tc.channel, got, tc.want)
		}
	}
}

func TestLensOfUsesSecondLensFlag(t *testing.T) {
	if got := LensOf(&Packet{Flags: Lens2Flag}); got != 2 {
		t.Errorf("LensOf(Lens2Flag) = %d, want 2", got)
	}
	if got := LensOf(&Packet{Flags: 0x0800000}); got != 1 {
		t.Errorf("LensOf(unrelated flag) = %d, want 1", got)
	}
	if got := LensOf(&Packet{}); got != 1 {
		t.Errorf("LensOf(no flags) = %d, want 1", got)
	}
	if got := LensOf(nil); got != 1 {
		t.Errorf("LensOf(nil) = %d, want 1", got)
	}
}

// ReadPacket must surface the header flags untouched so LensOf can tell the
// second lens apart after decryption.
func TestReadPacketCarriesFlagsForLensDemux(t *testing.T) {
	key := bytes.Repeat([]byte{0x33}, 32)
	payload := []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x88, 0x84, 0x00}
	enc, err := crypto.Encode(payload, key)
	if err != nil {
		t.Fatal(err)
	}
	hdr := make([]byte, hdrSize)
	binary.LittleEndian.PutUint32(hdr[4:], codecH265)
	binary.LittleEndian.PutUint32(hdr[12:], Lens2Flag)
	conn := &writeRecConn{hdr: hdr, pay: enc}
	c := &Client{Conn: conn, key: key, model: ModelIsaHlmax}
	pkt, err := c.ReadPacket()
	if err != nil {
		t.Fatal(err)
	}
	if LensOf(pkt) != 2 {
		t.Errorf("LensOf = %d, want 2 (flags=%#x)", LensOf(pkt), pkt.Flags)
	}
	if pkt.CodecID != codecH265 {
		t.Errorf("CodecID = %d, want %d", pkt.CodecID, codecH265)
	}
}
