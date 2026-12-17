package recorder

import (
	"testing"
	"time"

	"kanjia/internal/media"
)

// frame builds a synthetic frame. Nothing here ever reaches the muxer, so the
// payload only has to carry a size.
func frame(ptsUS int64, key bool, size int) media.Frame {
	return media.Frame{
		Codec:     media.CodecH264,
		Keyframe:  key,
		HasParams: key,
		PTS:       ptsUS,
		Data:      make([]byte, size),
	}
}

func motionRecorder(t *testing.T) *Recorder {
	t.Helper()
	opt := Options{Root: t.TempDir()}
	opt.apply()
	r := NewRecorder(opt, "cam#1", "cam", "1")
	r.mode = ModeMotion
	return r
}

func TestModeNames(t *testing.T) {
	for _, m := range []string{"", ModeContinuous, ModeMotion} {
		if !ValidMode(m) {
			t.Fatalf("%q should be valid", m)
		}
	}
	if ValidMode("always") {
		t.Fatal("always should not be a valid mode")
	}
	if NormalizeMode("") != ModeContinuous || NormalizeMode("nonsense") != ModeContinuous {
		t.Fatal("unknown modes must fall back to continuous")
	}
	if NormalizeMode(ModeMotion) != ModeMotion {
		t.Fatal("motion must survive normalization")
	}
}

// Nothing moves: frames only feed the pre-roll buffer and never open a segment.
func TestMotionModeWaitsForMotion(t *testing.T) {
	r := motionRecorder(t)
	base := time.Now().UnixMicro()
	for i := int64(0); i < 5; i++ {
		if err := r.Write(frame(base+i*100_000, i == 0, 4000)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if r.seg != nil {
		t.Fatal("a segment must not open without motion")
	}
	if r.idle != 5 {
		t.Fatalf("idle frames = %d, want 5", r.idle)
	}
	held := r.flattenGOPs(0)
	if len(held) != 5 {
		t.Fatalf("held frames = %d, want 5", len(held))
	}
	if !held[0].Keyframe {
		t.Fatal("the buffer must start on a keyframe so a segment opens decodable")
	}
}

// A new keyframe starts a new GOP and the old one stays buffered until the
// pre-roll window no longer needs it: multi-GOP pre-roll needs whole chains.
func TestBufferRestartsOnKeyframe(t *testing.T) {
	r := motionRecorder(t)
	base := time.Now().UnixMicro()
	_ = r.Write(frame(base, true, 1000))
	_ = r.Write(frame(base+100_000, false, 1000))
	_ = r.Write(frame(base+200_000, true, 2000))
	if len(r.gops) != 2 {
		t.Fatalf("gops = %d, want 2 (old GOP kept for pre-roll)", len(r.gops))
	}
	if r.holdFrames != 3 || r.holdBytes != 4000 {
		t.Fatalf("held %d frames / %d bytes, want 3 / 4000", r.holdFrames, r.holdBytes)
	}
	if r.gops[1].startPTS != base+200_000 || !r.gops[1].frames[0].Keyframe {
		t.Fatalf("new GOP starts at %d keyframe=%v, want %d keyframe", r.gops[1].startPTS, r.gops[1].frames[0].Keyframe, base+200_000)
	}
}

// Trimming evicts whole oldest GOPs, never frames inside one: every kept GOP
// still starts on its keyframe and decodes on its own.
func TestBufferTrimsOldFrames(t *testing.T) {
	r := motionRecorder(t)
	r.opt.Preroll = time.Second
	base := time.Now().UnixMicro()
	_ = r.Write(frame(base, true, 500))
	_ = r.Write(frame(base+100_000, false, 500))
	_ = r.Write(frame(base+1_000_000, true, 500))
	_ = r.Write(frame(base+1_100_000, false, 500))
	_ = r.Write(frame(base+2_000_000, true, 500))
	if len(r.gops) != 2 || r.gops[0].startPTS != base+1_000_000 {
		t.Fatalf("gops = %d, first start = %d, want 2 GOPs starting at %d",
			len(r.gops), r.gops[0].startPTS, base+1_000_000)
	}
	if r.holdFrames != 3 {
		t.Fatalf("held frames = %d, want 3 (GOP1 keyframe+inter, GOP2 keyframe)", r.holdFrames)
	}
	for i, g := range r.gops {
		if !g.frames[0].Keyframe {
			t.Fatalf("GOP %d does not start on a keyframe", i)
		}
	}
}

// Motion arms the recorder; the next frame takes the buffer and clears it.
func TestMotionArmsAndTakesTheBuffer(t *testing.T) {
	r := motionRecorder(t)
	base := time.Now().UnixMicro()
	_ = r.Write(frame(base, true, 800))
	_ = r.Write(frame(base+100_000, false, 800))
	r.NoteMotion(time.UnixMicro(base + 150_000))
	if !r.armed {
		t.Fatal("motion must arm the recorder")
	}
	held := r.takeHold()
	if len(held) != 2 {
		t.Fatalf("took %d frames, want 2", len(held))
	}
	if r.armed || r.gops != nil || r.holdBytes != 0 {
		t.Fatal("taking the pre-roll must disarm and empty the buffer")
	}
}

func TestMotionExpiry(t *testing.T) {
	r := motionRecorder(t)
	base := time.Now().UnixMicro()
	r.NoteMotion(time.UnixMicro(base))
	if r.motionExpired(base + 1000) {
		t.Fatal("one millisecond of silence is not an expiry")
	}
	if !r.motionExpired(base + r.opt.MotionIdle.Microseconds() + 1) {
		t.Fatal("silence past MotionIdle must expire")
	}
}

// Switching modes must not leave a half-written segment behind.
func TestSetModeClearsTheBuffer(t *testing.T) {
	r := motionRecorder(t)
	base := time.Now().UnixMicro()
	_ = r.Write(frame(base, true, 700))
	r.SetMode(ModeContinuous)
	if r.gops != nil || r.holdBytes != 0 || r.mode != ModeContinuous {
		t.Fatalf("mode %q gops %d bytes %d", r.mode, len(r.gops), r.holdBytes)
	}
	r.SetMode(ModeMotion)
	if r.mode != ModeMotion {
		t.Fatal("mode did not switch back")
	}
}

// The manager routes the mode and the motion signal to the right recorder.
func TestManagerRoutesModeAndMotion(t *testing.T) {
	m := NewManager(Options{Root: t.TempDir()})
	m.SetLensMode("cam#1", ModeMotion)
	if got := m.LensMode("cam#1"); got != ModeMotion {
		t.Fatalf("mode = %q", got)
	}
	// Continuous by default for a lens nobody configured.
	if got := m.LensMode("cam#2"); got != ModeContinuous {
		t.Fatalf("default mode = %q", got)
	}
	m.NoteMotion("cam#1", time.Now())
	m.mu.Lock()
	r := m.recs["cam#1"]
	m.mu.Unlock()
	if r == nil {
		t.Fatal("motion on a motion-mode lens must create its recorder")
	}
	if !r.armed {
		t.Fatal("the recorder was not armed")
	}
	// A continuous lens must not get a recorder from a stray motion signal.
	m.NoteMotion("cam#2", time.Now())
	m.mu.Lock()
	_, exists := m.recs["cam#2"]
	m.mu.Unlock()
	if exists {
		t.Fatal("continuous lenses have nothing to arm")
	}
}
