package recorder

import (
	"testing"
	"time"
)

// A valid visible motion event in AI target mode arms a bounded raw evidence
// window through NoteEvidence (KJ-R58-001) and closes after post-roll.
func TestAITargetsNoteEvidenceArmsBoundedWindow(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	if err := r.Write(interFrame(base + 1_000_000)); err != nil {
		t.Fatalf("write pre-roll: %v", err)
	}
	if r.seg != nil {
		t.Fatal("no event was seen yet, the segment must not be open")
	}
	r.NoteEvidence(time.UnixMicro(base+2_000_000), "motion")
	if err := r.Write(interFrame(base + 2_100_000)); err != nil {
		t.Fatalf("write evidence trigger: %v", err)
	}
	if r.seg == nil {
		t.Fatal("a motion evidence window must open a segment in ai_targets mode")
	}
	if r.seg.frames != 3 {
		t.Fatalf("segment frames = %d, want 3 (keyframe + pre-roll + trigger)", r.seg.frames)
	}
	for i := int64(3); i <= 13; i++ {
		if err := r.Write(interFrame(base + i*1_000_000)); err != nil {
			t.Fatalf("write post-roll %d: %v", i, err)
		}
	}
	if len(*closed) != 1 {
		t.Fatalf("evidence segment must close after post-roll, closed=%d", len(*closed))
	}
	if r.seg != nil {
		t.Fatal("segment must be closed after post-roll")
	}
}
