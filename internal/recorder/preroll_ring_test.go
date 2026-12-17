package recorder

import (
	"testing"
	"time"
)

// A pre-roll window that spans several keyframe intervals keeps every whole
// GOP inside the window, so the segment starts decodable at the oldest kept
// keyframe instead of only at the latest one (KJ-R35-001).
func TestAITargetsPreRollSpansMultipleGops(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	// 2 s GOPs: keyframes at 0, 2, 4; 0.5 s frames up to 5.5 s.
	const step = 500_000
	for i := int64(0); i <= 11; i++ {
		pts := base + i*step
		var err error
		if i%4 == 0 {
			err = r.Write(keyframeWithParams(pts))
		} else {
			err = r.Write(interFrame(pts))
		}
		if err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if got := r.Stats().BufMS; got != 5500 {
		t.Fatalf("buffered pre-roll = %d ms, want 5500", got)
	}
	if len(r.gops) != 3 {
		t.Fatalf("ring = %d GOPs, want 3 (starts 0, 2, 4 s)", len(r.gops))
	}
	r.NoteTarget(time.UnixMicro(base+5_500_000), time.Time{}, "person")
	if err := r.Write(interFrame(base + 6_000_000)); err != nil {
		t.Fatalf("write trigger frame: %v", err)
	}
	if r.seg == nil {
		t.Fatal("a confirmed target must open a segment")
	}
	if r.seg.startMS != base/1000 {
		t.Fatalf("segment starts at %d, want oldest buffered keyframe %d", r.seg.startMS, base/1000)
	}
	if r.seg.frames != 13 {
		t.Fatalf("segment frames = %d, want 12 buffered + trigger", r.seg.frames)
	}
	st := r.Stats()
	if st.PreMS != 5500 {
		t.Fatalf("actual pre-roll = %d ms, want 5500", st.PreMS)
	}
	if !st.TargetActive {
		t.Fatalf("stats = %+v, want target active", st)
	}
}

// The pre-roll ring never keeps more whole GOPs than its byte budget allows;
// the newest GOP is never cut because it has to stay decodable.
func TestPreRollRingRespectsByteBudget(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 30*time.Second, 10*time.Second, 10*time.Minute)
	r.opt.PrerollMax = 2500
	base := time.Now().UnixMicro()
	for i := int64(0); i < 6; i++ {
		pts := base + i*2_000_000
		if err := r.Write(keyframeWithParams(pts)); err != nil {
			t.Fatalf("write keyframe %d: %v", i, err)
		}
		if err := r.Write(interFrame(pts + 500_000)); err != nil {
			t.Fatalf("write inter %d: %v", i, err)
		}
		if err := r.Write(interFrame(pts + 1_000_000)); err != nil {
			t.Fatalf("write inter %d: %v", i, err)
		}
	}
	if len(r.gops) == 0 || len(r.gops) > 2 {
		t.Fatalf("ring = %d GOPs with a 2500-byte budget, want 1-2 whole GOPs", len(r.gops))
	}
	for _, g := range r.gops {
		if !g.frames[0].Keyframe {
			t.Fatal("the ring kept a GOP that does not start on a keyframe")
		}
	}
}

// A frame without a keyframe cannot start a segment, and the confirmed target
// stays armed until a decodable keyframe arrives (KJ-R35-002).
func TestAITargetsWaitForDecodableStartFrameKeepsArmed(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(interFrame(base + 100_000)); err != nil {
		t.Fatalf("write lead-in frame: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base+100_000), time.Time{}, "person")
	if err := r.Write(interFrame(base + 200_000)); err != nil {
		t.Fatalf("write waiting frame: %v", err)
	}
	st := r.Stats()
	if st.Open {
		t.Fatal("no keyframe arrived yet; a segment cannot be open")
	}
	if !st.WaitingStart || !st.Armed {
		t.Fatalf("stats = %+v, want waiting for a decodable start frame with the target still armed", st)
	}
	if err := r.Write(keyframeWithParams(base + 300_000)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	if r.seg == nil {
		t.Fatal("the keyframe must start the segment while the pending target is armed")
	}
	if st := r.Stats(); st.WaitingStart || st.Open == false {
		t.Fatalf("stats = %+v, want an open segment and waiting_start cleared", st)
	}
}

// A motion trigger seen before the first usable keyframe must not be lost by
// the same early take-hold path (KJ-R35-002).
func TestMotionBriefTriggerBeforeKeyframeStaysArmed(t *testing.T) {
	r := motionRecorder(t)
	base := time.Now().UnixMicro()
	if err := r.Write(interFrame(base + 100_000)); err != nil {
		t.Fatalf("write lead-in: %v", err)
	}
	r.NoteMotion(time.UnixMicro(base + 100_000))
	if err := r.Write(interFrame(base + 200_000)); err != nil {
		t.Fatalf("write waiting frame: %v", err)
	}
	if r.seg != nil || !r.armed {
		t.Fatal("motion must stay armed while no decodable start frame exists")
	}
	if err := r.Write(keyframeWithParams(base + 300_000)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	if r.seg == nil {
		t.Fatal("the keyframe must open the motion segment")
	}
}

// Audio packets held while waiting for a trigger are flushed starting at the
// opened segment's video origin; older packets are counted as dropped.
func TestAITargetsPreRollAudioFollowsSegment(t *testing.T) {
	closed := &[]SegmentInfo{}
	opt := Options{
		Root:         t.TempDir(),
		Target:       10 * time.Minute,
		AITargetPre:  2 * time.Second,
		AITargetPost: 5 * time.Second,
		Audio:        true,
		OnSegment:    func(info SegmentInfo) { *closed = append(*closed, info) },
	}
	opt.apply()
	r := NewRecorder(opt, "cam#1", "cam", "1")
	r.mode = ModeAITargets
	base := time.Now().UnixMicro()
	if err := r.Write(audioFrame(base-2_400_000, 40)); err != nil {
		t.Fatalf("write old audio: %v", err)
	}
	if err := r.Write(audioFrame(base-1_900_000, 40)); err != nil {
		t.Fatalf("write audio a: %v", err)
	}
	if err := r.Write(audioFrame(base-1_000_000, 40)); err != nil {
		t.Fatalf("write audio b: %v", err)
	}
	if err := r.Write(keyframeWithParams(base - 2_000_000)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	if err := r.Write(interFrame(base - 1_000_000)); err != nil {
		t.Fatalf("write inter: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base), time.Time{}, "person")
	if err := r.Write(interFrame(base + 1_000_000)); err != nil {
		t.Fatalf("write trigger: %v", err)
	}
	if r.seg == nil {
		t.Fatal("target must open a segment")
	}
	if r.seg.aFrames != 2 {
		t.Fatalf("audio frames written = %d, want the 2 packets at/after the video origin", r.seg.aFrames)
	}
	if r.audioDropped != 1 {
		t.Fatalf("audioDropped = %d, want 1 packet older than the segment", r.audioDropped)
	}
	if len(r.audioHeld) != 0 {
		t.Fatal("the audio hold must be empty after the flush")
	}
}

// A late notification must not recreate a recorder for a disabled lens.
func TestManagerLateTargetDoesNotReviveDisabledLens(t *testing.T) {
	m := NewManager(Options{Root: t.TempDir()})
	m.SetLensMode("cam#1", ModeAITargets)
	m.SetLens("cam#1", false)
	m.NoteTarget("cam#1", time.Now(), time.Time{}, "person")
	m.mu.Lock()
	_, exists := m.recs["cam#1"]
	m.mu.Unlock()
	if exists {
		t.Fatal("NoteTarget recreated a recorder for a disabled lens")
	}
	m.SetLens("cam#1", true)
	m.NoteTarget("cam#1", time.Now(), time.Time{}, "person")
	m.mu.Lock()
	r := m.recs["cam#1"]
	m.mu.Unlock()
	if r == nil || r.mode != ModeAITargets {
		t.Fatal("NoteTarget must create the recorder again once the lens is re-enabled")
	}
}

// The pre-roll window is anchored at the track's first-seen frame, not at the
// later confirmation frame. The ring keeps a bounded confirmation grace so that
// when the confirmation arrives it can still reach back to firstSeen-pre
// (KJ-R35-001).
func TestAITargetsPreRollAnchorsAtFirstSeen(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	// 2 s GOPs from 0 to 12 s, frames every 0.5 s.
	for i := int64(0); i <= 24; i++ {
		pts := base + i*500_000
		var err error
		if i%4 == 0 {
			err = r.Write(keyframeWithParams(pts))
		} else {
			err = r.Write(interFrame(pts))
		}
		if err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	// The target was first seen at 10 s and confirmed at 12 s. Five seconds
	// before first-seen is 5 s, so the oldest decodable start at or before that
	// is the GOP at 4 s — not the 8 s one a confirm-anchored window would use.
	firstSeen := time.UnixMicro(base + 10_000_000)
	at := time.UnixMicro(base + 12_000_000)
	r.NoteTarget(at, firstSeen, "person")
	if err := r.Write(interFrame(base + 12_500_000)); err != nil {
		t.Fatalf("write trigger frame: %v", err)
	}
	if r.seg == nil {
		t.Fatal("a confirmed target must open a segment")
	}
	if r.seg.startMS != (base+4_000_000)/1000 {
		t.Fatalf("segment starts at %d, want the GOP at 4 s (%d)", r.seg.startMS, (base+4_000_000)/1000)
	}
	// GOPs at 4, 6, 8, 10 s (4 frames each) and the 12 s GOP with its trigger
	// frame; the GOP at 2 s is older than firstSeen-pre and stays out.
	if r.seg.frames != 18 {
		t.Fatalf("segment frames = %d, want 18", r.seg.frames)
	}
	if st := r.Stats(); st.PreMS != 6000 {
		t.Fatalf("actual pre-roll = %d ms, want 6000 (firstSeen 10 s - GOP start 4 s)", st.PreMS)
	}
}
