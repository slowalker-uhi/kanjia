package recorder

import (
	"testing"
	"time"
)

// KJ-R38-006: after a target segment closes normally (post-roll expired), the
// ring keeps the tail of that segment, so a second target arriving right after
// still gets its full pre-roll from frames that were already saved once.
func TestAITargetsAdjacentTargetGetsPreRollFromClosedTail(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)

	// First target: keyframe at 0s, inter frames 1s..11s. The post-roll expires
	// at 11s (11s - 0s > 10s) and closes the segment.
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base), time.UnixMicro(base), "person")
	if err := r.Write(interFrame(base + sec)); err != nil {
		t.Fatalf("open: %v", err)
	}
	for i := int64(2); i <= 11; i++ {
		f := interFrame(base + i*sec)
		if i%2 == 0 {
			f = keyframeWithParams(base + i*sec)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if len(*closed) != 1 || (*closed)[0].Reason != "idle" {
		t.Fatalf("first segment must close by idle, closed=%+v", *closed)
	}
	if len(r.gops) == 0 {
		t.Fatal("a normal AI target close must keep the tail ring for the next target")
	}

	// Idle keyframe at 12s (still buffered), then the second target at 12s.
	if err := r.Write(keyframeWithParams(base + 12*sec)); err != nil {
		t.Fatalf("write idle keyframe: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base+12*sec), time.UnixMicro(base+12*sec), "person")
	if err := r.Write(interFrame(base + 13*sec)); err != nil {
		t.Fatalf("write second target frame: %v", err)
	}
	if r.seg == nil {
		t.Fatal("second target must open a new segment")
	}
	if len(*closed) != 1 {
		t.Fatalf("second segment must still be open, closed=%+v", *closed)
	}
	if got := r.seg.startMS; got > (base+7*sec)/1000 {
		t.Fatalf("second segment starts at %d, want pre-roll covering 5s before 12s (%d)", got, (base+7*sec)/1000)
	}
	if got := r.Stats().PreMS; got < 5000 {
		t.Fatalf("pre-roll = %d ms, want at least the configured 5000 ms", got)
	}
}

// A gap is a stream discontinuity: the old ring must not feed the next target.
func TestAITargetsGapClearsTailRing(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	sec := int64(1_000_000)
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base), time.UnixMicro(base), "person")
	if err := r.Write(interFrame(base + sec)); err != nil {
		t.Fatalf("open: %v", err)
	}
	// 20 s later (> GapLimit 15 s): the segment closes with reason gap.
	if err := r.Write(interFrame(base + 20*sec)); err != nil {
		t.Fatalf("write gap frame: %v", err)
	}
	if r.seg != nil {
		t.Fatal("gap must close the open segment")
	}
	if len(r.gops) != 0 {
		t.Fatalf("gap must clear the tail ring, got %d GOPs", len(r.gops))
	}
}

// observeSource reports the native source from the frame pipeline, even while
// the lens is idle and no segment exists.
func TestObserveSourceReportsNativeMediaWhileIdle(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	for i := int64(1); i <= 6; i++ {
		if err := r.Write(interFrame(base + i*1_000_000)); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	if len(*closed) != 0 {
		t.Fatalf("idle lens must not write a segment, closed=%+v", *closed)
	}
	st := r.Stats()
	if st.SrcCodec != "h264" || st.SrcWidth <= 0 || st.SrcHeight <= 0 {
		t.Fatalf("source observation = %+v", st)
	}
	if st.SrcLastMS == 0 || st.SrcKeyMS == 0 {
		t.Fatalf("source timestamps = %+v", st)
	}
	if st.SrcFPS <= 0 || st.SrcVideoKbps <= 0 {
		t.Fatalf("source rate = fps %.2f kbps %d", st.SrcFPS, st.SrcVideoKbps)
	}
	if st.Codec != "" || st.Open {
		t.Fatalf("idle lens must not claim saved media: %+v", st)
	}
}

// A reset (stream reconnect) clears the source observation: stale dimensions
// must not read as the current source.
func TestResetClearsSourceObservation(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	if r.Stats().SrcCodec == "" {
		t.Fatal("source must be observed before reset")
	}
	r.Reset("reconnect")
	st := r.Stats()
	if st.SrcCodec != "" || st.SrcWidth != 0 || st.SrcLastMS != 0 || st.SrcFPS != 0 {
		t.Fatalf("reset must clear source observation: %+v", st)
	}
}
