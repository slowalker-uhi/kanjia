package recorder

import (
	"testing"
	"time"

	"kanjia/internal/media"
)

// interFrame is a non-keyframe that the muxer can write into an open segment.
func interFrame(ptsUS int64) media.Frame {
	payload := make([]byte, 400)
	return media.Frame{
		Codec: media.CodecH264,
		PTS:   ptsUS,
		Data:  append([]byte{0, 0, 0, 1, 0x41, 0x9a}, payload...),
	}
}

func aiTargetsRecorder(t *testing.T, pre, post, target time.Duration) (*Recorder, *[]SegmentInfo) {
	t.Helper()
	closed := &[]SegmentInfo{}
	opt := Options{
		Root:         t.TempDir(),
		Target:       target,
		AITargetPre:  pre,
		AITargetPost: post,
	}
	opt.apply()
	opt.OnSegment = func(info SegmentInfo) { *closed = append(*closed, info) }
	r := NewRecorder(opt, "cam#1", "cam", "1")
	r.mode = ModeAITargets
	return r, closed
}

func TestAITargetsModeNameIsValid(t *testing.T) {
	if !ValidMode(ModeAITargets) {
		t.Fatal("ai_targets must be a valid recording mode")
	}
	if NormalizeMode(ModeAITargets) != ModeAITargets {
		t.Fatal("ai_targets must survive normalization")
	}
}

// Pixel motion must never open a segment in AI target mode: only a confirmed
// target (NoteTarget) arms the recorder.
func TestAITargetsIgnoresPixelMotion(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	for i := int64(1); i < 10; i++ {
		r.NoteMotion(time.UnixMicro(base + i*100_000))
		if err := r.Write(interFrame(base + i*100_000)); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if r.seg != nil {
		t.Fatal("pixel motion must not open a segment in AI target mode")
	}
	if len(*closed) != 0 {
		t.Fatalf("no segment may be closed, got %+v", *closed)
	}
	if r.idle != 10 {
		t.Fatalf("idle frames = %d, want 10 buffered frames", r.idle)
	}
}

// A confirmed target opens a segment that starts on the buffered keyframe,
// keeps recording for the post-roll window and then closes itself.
func TestAITargetsPreRollAndPostRoll(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	if err := r.Write(interFrame(base + 1_000_000)); err != nil {
		t.Fatalf("write pre-roll: %v", err)
	}
	if err := r.Write(interFrame(base + 2_000_000)); err != nil {
		t.Fatalf("write pre-roll: %v", err)
	}
	if r.seg != nil {
		t.Fatal("no target was seen yet, the segment must not be open")
	}
	r.NoteTarget(time.UnixMicro(base+2_000_000), time.Time{}, "person")
	if err := r.Write(interFrame(base + 3_000_000)); err != nil {
		t.Fatalf("write trigger frame: %v", err)
	}
	if r.seg == nil {
		t.Fatal("a confirmed target must open a segment")
	}
	if r.seg.frames != 4 {
		t.Fatalf("segment frames = %d, want 4 (keyframe + 2 pre-roll + trigger)", r.seg.frames)
	}
	if r.seg.startMS != base/1000 {
		t.Fatalf("segment starts at %d, want the buffered keyframe %d", r.seg.startMS, base/1000)
	}
	st := r.Stats()
	if !st.Open || !st.TargetActive {
		t.Fatalf("stats = %+v, want an open target-active segment", st)
	}
	if st.TargetKind != "person" || st.TargetMS != (base+2_000_000)/1000 {
		t.Fatalf("target kind/time = %q/%d", st.TargetKind, st.TargetMS)
	}
	// 9 seconds after the last target: still inside the 10 s post-roll.
	for i := int64(4); i <= 11; i++ {
		if err := r.Write(interFrame(base + i*1_000_000)); err != nil {
			t.Fatalf("write post-roll %d: %v", i, err)
		}
	}
	if r.seg == nil || len(*closed) != 0 {
		t.Fatalf("segment closed before the post-roll elapsed: closed=%+v", *closed)
	}
	if r.Stats().TargetActive {
		t.Fatal("after the target left, the open segment must be in its post-roll tail")
	}
	// 10.1 seconds after the last target: the post-roll expires.
	if err := r.Write(interFrame(base + 12_100_000)); err != nil {
		t.Fatalf("write expiry frame: %v", err)
	}
	if r.seg != nil {
		t.Fatal("post-roll expiry must close the segment")
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "idle" {
		t.Fatalf("closed = %+v, want one idle close", *closed)
	}
	if (*closed)[0].StartMS != base/1000 {
		t.Fatalf("closed segment start = %d, want %d", (*closed)[0].StartMS, base/1000)
	}
}

// A new target seen during the post-roll resets the timer instead of opening a
// second segment.
func TestAITargetsNewTargetResetsPostRoll(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base), time.Time{}, "person")
	if err := r.Write(interFrame(base + 100_000)); err != nil {
		t.Fatalf("open segment: %v", err)
	}
	for i := int64(2); i <= 9; i++ {
		if err := r.Write(interFrame(base + i*1_000_000)); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if r.seg == nil || len(*closed) != 0 {
		t.Fatal("segment must still be open before the original post-roll ends")
	}
	r.NoteTarget(time.UnixMicro(base+9_000_000), time.Time{}, "vehicle")
	for i := int64(10); i <= 15; i++ {
		if err := r.Write(interFrame(base + i*1_000_000)); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if r.seg == nil {
		t.Fatal("a new target must reset the post-roll timer")
	}
	if len(*closed) != 0 {
		t.Fatalf("new target must extend the same segment, closed=%+v", *closed)
	}
	if got := r.Stats().TargetKind; got != "vehicle" {
		t.Fatalf("target kind = %q, want the newest class vehicle", got)
	}
	if err := r.Write(interFrame(base + 19_100_000)); err != nil {
		t.Fatalf("write expiry frame: %v", err)
	}
	if r.seg != nil {
		t.Fatal("segment must close after the reset post-roll elapses")
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "idle" {
		t.Fatalf("closed = %+v, want exactly one idle close", *closed)
	}
}

// Long activity rotates at the segment target without losing the target
// state: the next segment keeps recording and closes on the post-roll.
func TestAITargetsRotationKeepsRecording(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 2*time.Second, 10*time.Second, 5*time.Second)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base), time.Time{}, "person")
	if err := r.Write(interFrame(base + 1_000_000)); err != nil {
		t.Fatalf("open segment: %v", err)
	}
	for i := int64(2); i <= 5; i++ {
		r.NoteTarget(time.UnixMicro(base+i*1_000_000), time.Time{}, "person")
		if err := r.Write(interFrame(base + i*1_000_000)); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if r.seg == nil || len(*closed) != 0 {
		t.Fatal("the segment must still be open before the 5 s rotation point")
	}
	r.NoteTarget(time.UnixMicro(base+6_000_000), time.Time{}, "person")
	if err := r.Write(keyframeWithParams(base + 6_000_000)); err != nil {
		t.Fatalf("write rotating keyframe: %v", err)
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "rotate" {
		t.Fatalf("closed = %+v, want one rotate close", *closed)
	}
	if r.seg == nil {
		t.Fatal("rotation must open the next segment while the target is active")
	}
	if r.seg.startMS != (base+6_000_000)/1000 {
		t.Fatalf("new segment start = %d, want %d", r.seg.startMS, (base+6_000_000)/1000)
	}
	r.NoteTarget(time.UnixMicro(base+7_000_000), time.Time{}, "person")
	if err := r.Write(interFrame(base + 7_000_000)); err != nil {
		t.Fatalf("write next segment frame: %v", err)
	}
	if r.seg.frames != 2 {
		t.Fatalf("new segment frames = %d, want 2", r.seg.frames)
	}
	if err := r.Write(interFrame(base + 17_100_000)); err != nil {
		t.Fatalf("write expiry frame: %v", err)
	}
	if r.seg != nil {
		t.Fatal("post-roll must close the rotated segment")
	}
	if len(*closed) != 2 || (*closed)[1].Reason != "idle" {
		t.Fatalf("closed = %+v, want rotate then idle", *closed)
	}
}

// Zero pre-roll is a real value: the segment starts at the newest keyframe and
// carries every frame since it (a GOP cannot be cut without breaking its
// references), never the default 5 seconds of window.
func TestAITargetsZeroPreRollKeepsKeyframe(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 0, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	for i := int64(1); i <= 5; i++ {
		if err := r.Write(interFrame(base + i*1_000_000)); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if len(r.gops) != 1 || len(r.gops[0].frames) != 6 {
		t.Fatalf("zero pre-roll ring = %d GOPs, first has %d frames, want 1 GOP of 6", len(r.gops), len(r.gops[0].frames))
	}
	if !r.gops[0].frames[0].Keyframe {
		t.Fatal("the pre-roll buffer must start on the keyframe")
	}
	r.NoteTarget(time.UnixMicro(base+5_000_000), time.Time{}, "person")
	if err := r.Write(interFrame(base + 6_000_000)); err != nil {
		t.Fatalf("write trigger frame: %v", err)
	}
	if r.seg == nil || r.seg.startMS != base/1000 {
		t.Fatalf("segment must open at the buffered keyframe %d, got %+v", base/1000, r.seg)
	}
	if r.seg.frames != 7 {
		t.Fatalf("segment frames = %d, want 6 buffered + trigger", r.seg.frames)
	}
}

// The manager creates a recorder for an AI target lens only from NoteTarget,
// never from pixel motion, and reports the trigger state in its stats.
func TestManagerRoutesAITargets(t *testing.T) {
	m := NewManager(Options{Root: t.TempDir(), AITargetPre: 2 * time.Second, AITargetPost: 8 * time.Second})
	m.SetLensMode("cam#1", ModeAITargets)
	if got := m.LensMode("cam#1"); got != ModeAITargets {
		t.Fatalf("lens mode = %q", got)
	}
	m.NoteMotion("cam#1", time.Now())
	m.mu.Lock()
	_, exists := m.recs["cam#1"]
	m.mu.Unlock()
	if exists {
		t.Fatal("pixel motion must not create a recorder for an AI target lens")
	}
	at := time.Now()
	m.NoteTarget("cam#1", at, time.Time{}, "pet")
	m.mu.Lock()
	r := m.recs["cam#1"]
	m.mu.Unlock()
	if r == nil {
		t.Fatal("NoteTarget must create the recorder for an AI target lens")
	}
	if r.mode != ModeAITargets {
		t.Fatalf("recorder mode = %q, want ai_targets", r.mode)
	}
	rows := m.Stats()
	if len(rows) != 1 {
		t.Fatalf("stats rows = %d, want 1", len(rows))
	}
	st := rows[0]
	if st.Mode != ModeAITargets || !st.Armed || st.TargetKind != "pet" || st.TargetMS != at.UnixMilli() {
		t.Fatalf("stats = %+v", st)
	}
}

// A late confirmation must not lose the pre-roll that was already buffered:
// the ring keeps enough history for the measured confirmation delay.
func TestAITargetsLongConfirmDelayKeepsPreRoll(t *testing.T) {
	closed := &[]SegmentInfo{}
	opt := Options{
		Root:            t.TempDir(),
		Target:          10 * time.Minute,
		AITargetPre:     5 * time.Second,
		AITargetPost:    2 * time.Second,
		AITargetConfirm: 12 * time.Second,
	}
	opt.apply()
	opt.OnSegment = func(info SegmentInfo) { *closed = append(*closed, info) }
	r := NewRecorder(opt, "cam#1", "cam", "1")
	r.mode = ModeAITargets
	base := time.Now().UnixMicro()
	for i := 0; i <= 24; i++ {
		pts := base + int64(i)*500_000
		if i%4 == 0 {
			if err := r.Write(keyframeWithParams(pts)); err != nil {
				t.Fatalf("write keyframe %d: %v", i, err)
			}
		} else if err := r.Write(interFrame(pts)); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	// The target was first observed 5 s into the stream; confirmation arrives
	// 7 s later. The requested 5 s pre-roll starts at the stream's first frame.
	r.NoteTarget(time.UnixMicro(base+12_000_000), time.UnixMicro(base+5_000_000), "person")
	if err := r.Write(interFrame(base + 12_100_000)); err != nil {
		t.Fatalf("write trigger frame: %v", err)
	}
	if r.seg == nil {
		t.Fatal("a confirmed target must open a segment")
	}
	if r.seg.startMS != base/1000 {
		t.Fatalf("segment start = %d, want pre-roll keyframe %d (confirm delay must not evict pre-roll)", r.seg.startMS, base/1000)
	}
	if r.lastPreMS < 5000 {
		t.Fatalf("pre-roll = %dms, want at least 5000ms", r.lastPreMS)
	}
	_ = closed
}
