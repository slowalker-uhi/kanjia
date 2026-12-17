package recorder

import (
	"sync"
	"testing"
	"time"

	"kanjia/internal/media"
)

// Per-lens target windows must reach the recorder created later by the
// manager: the policy is stored on the lens, the recorder is built on its
// first frame (KJ-R36 per-lens policy).
func TestManagerTargetWindowDrivesPreAndPost(t *testing.T) {
	var mu sync.Mutex
	var closed []string
	opt := Options{Root: t.TempDir()}
	opt.apply()
	opt.OnSegment = func(info SegmentInfo) {
		mu.Lock()
		closed = append(closed, info.Reason)
		mu.Unlock()
	}
	m := NewManager(opt)
	const lens = "camA#1"
	m.SetLensMode(lens, ModeAITargets)
	m.SetLensTargetWindow(lens, 8*time.Second, 15*time.Second)

	base := time.Now().UnixMicro()
	// 2 s GOPs from 0 to 12 s, 0.5 s frames.
	for i := int64(0); i <= 24; i++ {
		f := interFrame(base + i*500_000)
		if i%4 == 0 {
			f = keyframeWithParams(base + i*500_000)
		}
		f.Lens = lens
		m.Write(f)
	}
	m.NoteTarget(lens, time.UnixMicro(base+12_000_000), time.Time{}, "person")
	m.Write(func() media.Frame {
		f := interFrame(base + 12_500_000)
		f.Lens = lens
		return f
	}())

	m.mu.Lock()
	r := m.recs[lens]
	m.mu.Unlock()
	if r == nil {
		t.Fatal("recorder was not created for the lens")
	}
	st := r.Stats()
	if !st.Open {
		t.Fatalf("stats = %+v, want open segment after trigger", st)
	}
	if st.PreMS < 7500 || st.PreMS > 8500 {
		t.Fatalf("pre-roll = %d ms, want about 8000 ms from the lens window", st.PreMS)
	}
	if st.PostRemainMS < 14_000 || st.PostRemainMS > 15_000 {
		t.Fatalf("post remain = %d ms, want about 15000 ms from the lens window", st.PostRemainMS)
	}

	// Past 15 s after the target the segment closes on its own. Feed frames
	// steadily so the gap check never fires first.
	for i := int64(1); i <= 31; i++ {
		f := interFrame(base + 12_500_000 + i*500_000)
		f.Lens = lens
		m.Write(f)
	}
	mu.Lock()
	reasons := append([]string(nil), closed...)
	mu.Unlock()
	if len(reasons) != 1 || reasons[0] != "idle" {
		t.Fatalf("closed reasons = %v, want one idle close at the 15 s post window", reasons)
	}
}

// Changing the policy closes the segment recorded under the old rule and
// drops the old trigger instead of mixing generations (KJ-R36-002).
func TestTargetWindowChangeClosesOpenSegmentAndClearsTrigger(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base+500_000), time.Time{}, "person")
	if err := r.Write(interFrame(base + 1_000_000)); err != nil {
		t.Fatalf("write trigger: %v", err)
	}
	if r.seg == nil {
		t.Fatal("target must open a segment")
	}

	r.SetTargetWindow(8*time.Second, 15*time.Second, "policy")
	if len(*closed) != 1 || (*closed)[0].Reason != "policy" {
		t.Fatalf("closed = %+v, want one policy close", *closed)
	}
	st := r.Stats()
	if st.Open || st.Armed || st.TargetMS != 0 || st.PreMS != 0 {
		t.Fatalf("stats = %+v, want open segment closed and trigger cleared", st)
	}
	// The new window applies to the next trigger, not the old one.
	r.NoteTarget(time.UnixMicro(base+2_000_000), time.Time{}, "person")
	if err := r.Write(keyframeWithParams(base + 2_500_000)); err != nil {
		t.Fatalf("write new generation keyframe: %v", err)
	}
	if r.seg == nil {
		t.Fatal("new trigger must open a new segment under the new policy")
	}
	if st := r.Stats(); st.PostRemainMS < 14_000 || st.PostRemainMS > 15_000 {
		t.Fatalf("stats = %+v, want the new 15 s post window", st)
	}
}

// A confirmed target whose trigger window expires before any decodable start
// frame arrived must be reported as failed, not silently forgotten
// (KJ-R36-002).
func TestTargetExpiresWithoutStartFrameReportsFail(t *testing.T) {
	r, closed := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	r.NoteTarget(time.UnixMicro(base), time.Time{}, "person")
	// No keyframe ever arrives; only inter frames until past the post window.
	for i := int64(1); i <= 12; i++ {
		if err := r.Write(interFrame(base + i*1_000_000)); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	st := r.Stats()
	if st.Open {
		t.Fatal("no keyframe arrived; a segment cannot be open")
	}
	if st.Armed {
		t.Fatalf("stats = %+v, target must be disarmed after the post window", st)
	}
	if st.TargetFail != "no_start_frame" {
		t.Fatalf("target_fail = %q, want no_start_frame", st.TargetFail)
	}
	if len(*closed) != 0 {
		t.Fatalf("closed = %+v, no segment should have been written", *closed)
	}
	// A late keyframe must not open a segment for the expired target.
	if err := r.Write(keyframeWithParams(base + 13_000_000)); err != nil {
		t.Fatalf("write late keyframe: %v", err)
	}
	if r.seg != nil {
		t.Fatal("an expired target must not open a segment on a late keyframe")
	}
}

// Reset drops the idle pre-roll cache, cached parameter sets and any pending
// trigger so a new media generation starts clean (KJ-R36-002).
func TestResetClearsIdleState(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	for i := int64(0); i < 6; i++ {
		f := interFrame(base + i*500_000)
		if i%4 == 0 {
			f = keyframeWithParams(base + i*500_000)
		}
		if err := r.Write(f); err != nil {
			t.Fatalf("write frame %d: %v", i, err)
		}
	}
	r.NoteTarget(time.UnixMicro(base+3_000_000), time.Time{}, "person")
	r.Reset("reset")
	if len(r.gops) != 0 || r.params != nil || r.targetArmed || r.lastPreMS != 0 {
		t.Fatalf("reset left state behind: gops=%d params=%v armed=%v pre=%d",
			len(r.gops), r.params != nil, r.targetArmed, r.lastPreMS)
	}
	st := r.Stats()
	if st.Open || st.Armed || st.WaitingStart || st.BufMS != 0 {
		t.Fatalf("stats after reset = %+v, want clean idle", st)
	}
	// The recorder stays usable for the next generation.
	r.NoteTarget(time.UnixMicro(base+20_000_000), time.Time{}, "person")
	if err := r.Write(keyframeWithParams(base + 20_500_000)); err != nil {
		t.Fatalf("write new generation: %v", err)
	}
	if r.seg == nil {
		t.Fatal("recorder must stay usable after Reset")
	}
}

// Close (lens disabled, shutdown) also drops the idle cache and rejects
// further writes instead of reviving on a late frame.
func TestCloseClearsIdleStateAndRejectsWrites(t *testing.T) {
	r, _ := aiTargetsRecorder(t, 5*time.Second, 10*time.Second, 10*time.Minute)
	base := time.Now().UnixMicro()
	if err := r.Write(keyframeWithParams(base)); err != nil {
		t.Fatalf("write keyframe: %v", err)
	}
	r.NoteTarget(time.UnixMicro(base+100_000), time.Time{}, "person")
	r.Close("disabled")
	if len(r.gops) != 0 || r.params != nil || r.targetArmed {
		t.Fatal("close left idle state behind")
	}
	if err := r.Write(keyframeWithParams(base + 1_000_000)); err != nil {
		t.Fatalf("write after close: %v", err)
	}
	if r.seg != nil {
		t.Fatal("a closed recorder must not open a segment again")
	}
}
