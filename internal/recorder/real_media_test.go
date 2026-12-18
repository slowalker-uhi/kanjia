package recorder

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kanjia/internal/media"
)

// Real-media tests for AI target recording (KJ-R38-006 / KJ-R39-001).
//
// The frames are decoded from an ffmpeg-generated Annex-B stream (testsrc2),
// not hand-made NAL stubs, so the muxer, the pre-roll ring and ffprobe all see
// real pictures. Targets are triggered through the same NoteTarget path the
// runtime uses; this proves recorder timing and file content, not model
// recognition accuracy. Without ffmpeg on the host the tests skip.

type realAU struct {
	data      []byte
	key       bool
	hasParams bool
}

func realFFmpeg(t *testing.T) string {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	return ff
}

func realFFprobe(t *testing.T) string {
	t.Helper()
	fp, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	return fp
}

// realStream encodes seconds of testsrc2 into Annex-B H.264 or HEVC.
func realStream(t *testing.T, codec, size string, fps, gopFrames, seconds int, extra ...string) []byte {
	t.Helper()
	ff := realFFmpeg(t)
	args := []string{"-v", "error", "-f", "lavfi", "-i",
		"testsrc2=size=" + size + ":rate=" + itoa(fps)}
	if seconds > 0 {
		args = append(args, "-t", itoa(seconds))
	}
	if codec == "hevc" {
		args = append(args, "-c:v", "libx265", "-preset", "ultrafast", "-tune", "zerolatency",
			"-pix_fmt", "yuv420p",
			"-x265-params", "keyint="+itoa(gopFrames)+":min-keyint="+itoa(gopFrames)+":scenecut=0:repeat-headers=1:bframes=0",
			"-f", "hevc")
	} else {
		args = append(args, "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency",
			"-pix_fmt", "yuv420p",
			"-g", itoa(gopFrames), "-keyint_min", itoa(gopFrames), "-sc_threshold", "0",
			"-f", "h264")
	}
	args = append(args, extra...)
	args = append(args, "-")
	cmd := exec.Command(ff, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("ffmpeg encode (%s): %v: %s", codec, err, errb.String())
	}
	if out.Len() == 0 {
		t.Fatalf("ffmpeg produced no %s stream", codec)
	}
	return out.Bytes()
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// splitRealAUs cuts an Annex-B byte stream into access units and flags the
// keyframe and parameter-set AUs from their NAL headers.
func splitRealAUs(t *testing.T, codec media.Codec, raw []byte) []realAU {
	t.Helper()
	sp := media.NewAUSplitter(codec)
	var aus [][]byte
	for off := 0; off < len(raw); off += 4096 {
		end := off + 4096
		if end > len(raw) {
			end = len(raw)
		}
		aus = append(aus, sp.Feed(raw[off:end])...)
	}
	if tail := sp.Flush(); len(tail) > 0 {
		aus = append(aus, tail)
	}
	out := make([]realAU, 0, len(aus))
	for _, au := range aus {
		key, params := nalFlags(codec, au)
		out = append(out, realAU{data: au, key: key, hasParams: params})
	}
	return out
}

func nalFlags(codec media.Codec, au []byte) (key, params bool) {
	for i := 0; i+3 < len(au); {
		if au[i] == 0 && au[i+1] == 0 && au[i+2] == 1 {
			off := i + 3
			if off < len(au) {
				typ := media.NALType(codec, au[off])
				if codec == media.CodecH264 {
					if typ == 5 {
						key = true
					}
					if typ == 7 || typ == 8 {
						params = true
					}
				} else {
					if typ >= 16 && typ <= 21 {
						key = true
					}
					if typ == 32 || typ == 33 || typ == 34 {
						params = true
					}
				}
			}
			i = off
			continue
		}
		i++
	}
	return
}

func realFrames(codec media.Codec, aus []realAU, baseUS int64, frameUS int64) []media.Frame {
	out := make([]media.Frame, 0, len(aus))
	for i, au := range aus {
		pts := baseUS + int64(i)*frameUS
		out = append(out, media.Frame{
			Codec:     codec,
			Keyframe:  au.key,
			HasParams: au.hasParams,
			PTS:       pts,
			Data:      au.data,
		})
	}
	return out
}

type probeStream struct {
	CodecName string `json:"codec_name"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	NbFrames  string `json:"nb_frames"`
	Duration  string `json:"duration"`
}

func probeFile(t *testing.T, path string) probeStream {
	t.Helper()
	fp := realFFprobe(t)
	cmd := exec.Command(fp, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_name,width,height,nb_frames,duration",
		"-of", "json", path)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	var parsed struct {
		Streams []probeStream `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed.Streams) == 0 {
		t.Fatalf("ffprobe %s: bad output %q (%v)", path, out, err)
	}
	return parsed.Streams[0]
}

func decodeCheck(t *testing.T, path string) {
	t.Helper()
	ff := realFFmpeg(t)
	// -c copy avoids the -f null timestamp rescale false alarm documented in
	// AGENTS.md (KJ-R10-003).
	cmd := exec.Command(ff, "-v", "error", "-i", path, "-c", "copy", "-f", "null", "-")
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("decode check %s: %v: %s", path, err, errb.String())
	}
	if s := strings.TrimSpace(errb.String()); s != "" {
		t.Fatalf("decode check %s: ffmpeg reported: %s", path, s)
	}
}

func mp4Files(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".mp4") {
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestRealMediaAITargetsIdleNoWrite: an idle AI-target lens receives native
// frames into the pre-roll ring but must not create any persistent file.
func TestRealMediaAITargetsIdleNoWrite(t *testing.T) {
	raw := realStream(t, "h264", "1280x720", 20, 20, 12)
	aus := splitRealAUs(t, media.CodecH264, raw)
	if len(aus) < 200 {
		t.Fatalf("expected >=200 access units, got %d", len(aus))
	}
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	root := r.opt.Root
	base := time.Now().UnixMicro()
	frames := realFrames(media.CodecH264, aus, base, 50_000)
	for _, f := range frames {
		if err := r.Write(f); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	st := r.Stats()
	if st.Open {
		t.Fatal("idle AI target lens must not open a segment")
	}
	if st.SrcCodec != "h264" || st.SrcWidth != 1280 || st.SrcHeight != 720 {
		t.Fatalf("source observation = %s %dx%d, want h264 1280x720", st.SrcCodec, st.SrcWidth, st.SrcHeight)
	}
	if st.BufMS <= 0 {
		t.Fatalf("pre-roll buffer should be populated while idle, got buf_ms=%d", st.BufMS)
	}
	if len(*closed) != 0 {
		t.Fatalf("idle must not close segments: %+v", *closed)
	}
	if files := mp4Files(t, root); len(files) != 0 {
		t.Fatalf("idle must not write files, found %v", files)
	}
	r.Close("test")
	if files := mp4Files(t, root); len(files) != 0 {
		t.Fatalf("idle close must not write files, found %v", files)
	}
}

// TestRealMediaAITargetsAdjacentTargets: a second target half a second after
// the previous segment closed must still get its full 5s pre-roll from the
// kept tail ring, and both files must decode with real pictures.
func TestRealMediaAITargetsAdjacentTargets(t *testing.T) {
	raw := realStream(t, "h264", "1280x720", 20, 20, 40)
	aus := splitRealAUs(t, media.CodecH264, raw)
	if len(aus) < 700 {
		t.Fatalf("expected >=700 access units, got %d", len(aus))
	}
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().Truncate(time.Second).UnixMicro()
	frameUS := int64(50_000)
	frames := realFrames(media.CodecH264, aus, base, frameUS)
	at := func(i int) time.Time { return time.UnixMicro(base + int64(i)*frameUS) }
	t1 := 200     // 10.0s first seen
	t1Last := 230 // 11.5s last confirm
	t2 := 440     // 22.0s first seen (0.5s after the first segment closed at 21.55s)
	t2Last := 460 // 23.0s last confirm
	for i, f := range frames {
		switch {
		case i == t1:
			r.NoteTarget(at(i), at(t1), "person")
		case i > t1 && i <= t1Last && (i-t1)%5 == 0:
			r.NoteTarget(at(i), at(t1), "person")
		case i == t2:
			r.NoteTarget(at(i), at(t2), "person")
		case i > t2 && i <= t2Last && (i-t2)%5 == 0:
			r.NoteTarget(at(i), at(t2), "person")
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	r.Close("test")
	if len(*closed) != 2 {
		t.Fatalf("closed segments = %d, want 2: %+v", len(*closed), *closed)
	}
	baseMS := base / 1000
	s1, s2 := (*closed)[0], (*closed)[1]
	// Target 1: pre-roll reaches back to firstSeen-5s (GOP boundary at 5.0s),
	// post-roll holds until lastConfirm+10s (11.5+10 = 21.5s).
	if s1.StartMS > baseMS+5000 {
		t.Fatalf("segment 1 starts at %d, want <= base+5000", s1.StartMS-baseMS)
	}
	if s1.EndMS < baseMS+21_500 {
		t.Fatalf("segment 1 ends at %d, want >= base+21500", s1.EndMS-baseMS)
	}
	// Target 2: first seen 22.0s; the tail ring kept while segment 1 was open
	// must supply at least the configured 5s, so start <= 17.0s.
	if s2.StartMS > baseMS+17_000+100 {
		t.Fatalf("segment 2 starts at %d, want <= base+17000 (5s pre-roll)", s2.StartMS-baseMS)
	}
	if s2.EndMS < baseMS+33_000-100 {
		t.Fatalf("segment 2 ends at %d, want >= base+33000 (10s post-roll)", s2.EndMS-baseMS)
	}
	// The two files overlap/abut: there is no gap in the recorded coverage.
	if s2.StartMS > s1.EndMS {
		t.Fatalf("gap between segments: s1 ends %d, s2 starts %d", s1.EndMS, s2.StartMS)
	}
	for idx, s := range *closed {
		if s.Error != "" {
			t.Fatalf("segment %d error: %s", idx+1, s.Error)
		}
		p := probeFile(t, s.Path)
		if p.CodecName != "h264" || p.Width != 1280 || p.Height != 720 {
			t.Fatalf("segment %d probe = %+v, want h264 1280x720", idx+1, p)
		}
		decodeCheck(t, s.Path)
	}
}

// TestRealMediaAITargetsHighBitrateRing: a high-bitrate stream must stay
// inside the configured ring budget, and the measured numbers are printed so
// the evidence can quote real bytes rather than a threshold alone.
func TestRealMediaAITargetsHighBitrateRing(t *testing.T) {
	raw := realStream(t, "h264", "1280x720", 20, 20, 15,
		"-b:v", "10M", "-minrate", "10M", "-maxrate", "10M", "-bufsize", "10M")
	aus := splitRealAUs(t, media.CodecH264, raw)
	if len(aus) < 200 {
		t.Fatalf("expected >=200 access units, got %d", len(aus))
	}
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	frames := realFrames(media.CodecH264, aus, base, 50_000)
	for _, f := range frames {
		if err := r.Write(f); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	st := r.Stats()
	r.mu.Lock()
	held, gops := r.holdBytes, len(r.gops)
	maxBytes := r.opt.PrerollMax
	r.mu.Unlock()
	t.Logf("high-bitrate ring: frames=%d input_bytes=%d ring_bytes=%d gops=%d preroll_max=%d buf_ms=%d src_kbps=%d",
		len(frames), rawLen(raw), held, gops, maxBytes, st.BufMS, st.SrcVideoKbps)
	if held > 2*maxBytes {
		t.Fatalf("ring holds %d bytes, above 2*PrerollMax (%d)", held, 2*maxBytes)
	}
	if len(*closed) != 0 || st.Open {
		t.Fatalf("idle high-bitrate stream must not write: closed=%d open=%v", len(*closed), st.Open)
	}
	r.Close("test")
}

func rawLen(b []byte) int { return len(b) }

// TestRealMediaAITargetsHEVCAndHighBitrateBound: HEVC source observation and a
// high-bitrate ring stays bounded (no unbounded memory growth).
func TestRealMediaAITargetsHEVCAndHighBitrateBound(t *testing.T) {
	raw := realStream(t, "hevc", "1280x720", 20, 20, 20)
	aus := splitRealAUs(t, media.CodecH265, raw)
	if len(aus) < 200 {
		t.Fatalf("expected >=200 access units, got %d", len(aus))
	}
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	for _, f := range realFrames(media.CodecH265, aus, base, 50_000) {
		if err := r.Write(f); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	st := r.Stats()
	if st.SrcCodec != "hevc" || st.SrcWidth != 1280 || st.SrcHeight != 720 {
		t.Fatalf("source observation = %s %dx%d, want hevc 1280x720", st.SrcCodec, st.SrcWidth, st.SrcHeight)
	}
	if st.BufMS <= 0 {
		t.Fatalf("buf_ms=%d, want >0", st.BufMS)
	}
	r.mu.Lock()
	held := r.holdBytes
	maxBytes := r.opt.PrerollMax
	r.mu.Unlock()
	if held > 2*maxBytes {
		t.Fatalf("ring holds %d bytes, above 2*PrerollMax (%d)", held, 2*maxBytes)
	}
	if len(*closed) != 0 {
		t.Fatalf("idle must not close segments: %+v", *closed)
	}
	r.Close("test")
}

// TestRealMediaEventClipFromRing: the event clip path (KJ-R41) takes the clip
// ring snapshot (pre-roll) plus frames collected until the post-roll deadline
// and muxes them into a standalone playable MP4 without touching the AI
// target ring or opening a raw segment.
func TestRealMediaEventClipFromRing(t *testing.T) {
	raw := realStream(t, "h264", "1280x720", 20, 20, 30)
	aus := splitRealAUs(t, media.CodecH264, raw)
	if len(aus) < 400 {
		t.Fatalf("expected >=400 access units, got %d", len(aus))
	}
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	r.opt.ClipPre = 5 * time.Second
	base := time.Now().Truncate(time.Second).UnixMicro()
	frameUS := int64(50_000)
	frames := realFrames(media.CodecH264, aus, base, frameUS)
	anchor := base + 10_000_000 // 10s
	// Feed frames up to the anchor: the clip ring fills with pre-roll.
	for i, f := range frames {
		if base+int64(i)*frameUS > anchor {
			break
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write pre: %v", err)
		}
	}
	video, audio := r.SnapshotClipRing(anchor)
	if len(video) == 0 {
		t.Fatal("clip ring snapshot is empty")
	}
	if !video[0].Keyframe {
		t.Fatal("snapshot must start on a keyframe")
	}
	if video[0].PTS > anchor-5_000_000 {
		t.Fatalf("pre-roll too short: first PTS %d, anchor %d", video[0].PTS, anchor)
	}
	// Collect post-roll frames from the stream itself (real pictures).
	postEnd := anchor + 5_000_000
	for i, f := range frames {
		pts := base + int64(i)*frameUS
		if pts <= anchor || pts > postEnd {
			continue
		}
		video = append(video, f)
	}
	out := filepath.Join(t.TempDir(), "event.mp4")
	res, err := WriteClip(out, video, audio, false)
	if err != nil {
		t.Fatalf("WriteClip: %v", err)
	}
	if res.Frames < 100 || res.Bytes <= 0 || res.DurationMS < 8_000 {
		t.Fatalf("clip result = %+v", res)
	}
	if res.StartUS > anchor-4_500_000 || res.EndUS < anchor+4_000_000 {
		t.Fatalf("clip window = %d..%d, anchor %d", res.StartUS, res.EndUS, anchor)
	}
	p := probeFile(t, out)
	if p.CodecName != "h264" || p.Width != 1280 || p.Height != 720 {
		t.Fatalf("clip probe = %+v, want h264 1280x720", p)
	}
	decodeCheck(t, out)
	// The AI target ring must still be intact and no raw segment written.
	if again, _ := r.SnapshotClipRing(anchor); len(again) == 0 {
		t.Fatal("AI target ring was emptied by the clip snapshot")
	}
	if len(*closed) != 0 || r.Stats().Open {
		t.Fatalf("clip capture must not open raw segments: closed=%d open=%v", len(*closed), r.Stats().Open)
	}
	r.Close("test")
}

// TestRealMediaEventClipHEVC: an HEVC source clip is muxed with the native
// codec (no transcoding) and decodes cleanly.
func TestRealMediaEventClipHEVC(t *testing.T) {
	raw := realStream(t, "hevc", "1280x720", 20, 20, 12)
	aus := splitRealAUs(t, media.CodecH265, raw)
	if len(aus) < 150 {
		t.Fatalf("expected >=150 access units, got %d", len(aus))
	}
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	r.opt.ClipPre = 5 * time.Second
	base := time.Now().Truncate(time.Second).UnixMicro()
	frameUS := int64(50_000)
	frames := realFrames(media.CodecH265, aus, base, frameUS)
	anchor := base + 8_000_000
	for i, f := range frames {
		if base+int64(i)*frameUS > anchor {
			break
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	video, _ := r.SnapshotClipRing(anchor)
	if len(video) == 0 {
		t.Fatal("HEVC clip ring snapshot is empty")
	}
	out := filepath.Join(t.TempDir(), "event-hevc.mp4")
	res, err := WriteClip(out, video, nil, false)
	if err != nil {
		t.Fatalf("WriteClip: %v", err)
	}
	if res.Codec != "hevc" || res.Width != 1280 || res.Height != 720 {
		t.Fatalf("clip result = %+v", res)
	}
	p := probeFile(t, out)
	if p.CodecName != "hevc" || p.Width != 1280 || p.Height != 720 {
		t.Fatalf("clip probe = %+v, want hevc 1280x720", p)
	}
	decodeCheck(t, out)
	if len(*closed) != 0 || r.Stats().Open {
		t.Fatalf("clip capture must not open raw segments: closed=%d open=%v", len(*closed), r.Stats().Open)
	}
	r.Close("test")
}
