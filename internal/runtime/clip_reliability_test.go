package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/media"
	"kanjia/internal/store"
)

// KJ-R42-001: the post-roll wait is expressed in microseconds and must be
// converted with an explicit unit, not treated as nanoseconds.
func TestClipPostWaitUnits(t *testing.T) {
	if got := clipPostWait(10_000_000); got != 10*time.Second+clipSessionMaxWall {
		t.Fatalf("10s post wait = %v, want %v", got, 10*time.Second+clipSessionMaxWall)
	}
	if got := clipPostWait(30_000_000); got != 30*time.Second+clipSessionMaxWall {
		t.Fatalf("30s post wait = %v", got)
	}
	if got := clipPostWait(5_000_000); got != 5*time.Second+clipSessionMaxWall {
		t.Fatalf("5s post wait = %v", got)
	}
	if got := clipPostWait(0); got != clipSessionMaxWall {
		t.Fatalf("0 post wait = %v, want %v", got, clipSessionMaxWall)
	}
}

func relFrame(ptsUS int64) media.Frame {
	return media.Frame{Codec: media.CodecH264, PTS: ptsUS, Data: []byte{0, 0, 0, 1, 0x41}}
}

// KJ-R42-002: the anchor must be covered by continuous media; a gap that
// contains the anchor, or backwards timestamps, cannot produce a valid clip.
func TestClipContinuityAnchorCoverage(t *testing.T) {
	base := int64(10_000_000)
	frames := []media.Frame{relFrame(base), relFrame(base + 500_000), relFrame(base + 1_000_000)}
	if _, maxGap, ok := clipContinuity(frames, base+600_000); !ok || maxGap != 0 {
		t.Fatalf("continuous anchor: ok=%v gap=%d", ok, maxGap)
	}
	// 3 seconds gap between frame 2 and 3: anchor inside the gap is not covered.
	gapped := []media.Frame{relFrame(base), relFrame(base + 500_000), relFrame(base + 3_500_000), relFrame(base + 4_000_000)}
	if _, maxGap, ok := clipContinuity(gapped, base+2_000_000); ok || maxGap <= clipPTSGapUS {
		t.Fatalf("gap anchor: ok=%v gap=%d", ok, maxGap)
	}
	// Anchor before the gap but after another frame is covered.
	if _, _, ok := clipContinuity(gapped, base+200_000); !ok {
		t.Fatalf("anchor before gap should be covered")
	}
	// Backwards PTS invalidates coverage.
	back := []media.Frame{relFrame(base), relFrame(base + 1_000_000), relFrame(base + 500_000)}
	if _, _, ok := clipContinuity(back, base+700_000); ok {
		t.Fatalf("backwards PTS must not cover the anchor")
	}
}

func TestClipCoverageWithAnchor(t *testing.T) {
	segs := []store.Segment{{StartMS: 1000, EndMS: 5000}, {StartMS: 8000, EndMS: 12000}}
	full, anchorOK := clipCoverageWithAnchor(segs, 1000, 12000, 3000)
	if full || !anchorOK {
		t.Fatalf("gapped window: full=%v anchor=%v", full, anchorOK)
	}
	if _, ok := clipCoverageWithAnchor(segs, 1000, 12000, 6500); ok {
		t.Fatalf("anchor in gap must not be covered")
	}
	contig := []store.Segment{{StartMS: 1000, EndMS: 5000}, {StartMS: 5000, EndMS: 9000}}
	full, anchorOK = clipCoverageWithAnchor(contig, 1000, 9000, 2000)
	if !full || !anchorOK {
		t.Fatalf("contiguous window: full=%v anchor=%v", full, anchorOK)
	}
	if _, ok := clipCoverageWithAnchor(contig, 1000, 9000, 9500); ok {
		t.Fatalf("anchor after window must not be covered")
	}
}

// KJ-R42-002: a historical cut refuses a source that does not contain the
// trigger anchor — before any ffmpeg invocation or DB write.
func TestCutClipFromSegmentsRefusesAnchorOutsideSource(t *testing.T) {
	root := t.TempDir()
	rt, st := reconcileRuntime(t, root)
	rt.ctx = context.Background()
	rt.cfg.Storage.EventClipEnabled = true
	rt.clips = newClipManager(rt)
	t.Cleanup(rt.clips.close)
	lens := "cam7#1"
	dir := filepath.Join(root, "cam7", "1", "20261201")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	segPath := filepath.Join(dir, "120000.mp4")
	if err := os.WriteFile(segPath, []byte("not-a-real-video-but-non-empty"), 0o644); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	start := time.Now().Add(-30 * time.Minute).UnixMilli()
	evID, err := st.InsertEvent(context.Background(), store.Event{
		LensID: lens, Type: "motion", StartMS: start, EndMS: start + 5000,
		FirstSeenMS: start + 4500, Score: 0.5,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	ev, err := st.GetEvent(context.Background(), evID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	// The segment intersects the event window but ends before the anchor
	// (first-seen): the cut must refuse to publish a clip without the trigger.
	segs := []store.Segment{{LensID: lens, Path: segPath, StartMS: start, EndMS: start + 3000, Codec: "h264", Width: 1920, Height: 1080}}
	if _, _, cerr := rt.cutClipFromSegments(context.Background(), ev, segs); cerr == nil {
		t.Fatalf("expected anchor refusal, got success")
	}
	// The event row stays pending (no path, no generation bump).
	got, _ := st.GetEvent(context.Background(), evID)
	if got.ClipPath != "" || got.ClipTaskGen != 0 {
		t.Fatalf("refused cut wrote state: path=%q gen=%d", got.ClipPath, got.ClipTaskGen)
	}
}

// KJ-R42-004: a dry run never advances the shared backfill cursor, and a
// previewed plan is repeatable and then consumed by the confirm call.
type fixture struct {
	rt    *Runtime
	st    *store.Store
	root  string
	lens  string
	evIDs []int64
}

func makeBackfillFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	rt, st := reconcileRuntime(t, root)
	rt.ctx = context.Background()
	rt.cfg.Storage.EventClipEnabled = true
	rt.clips = newClipManager(rt)
	t.Cleanup(rt.clips.close)
	now := time.Now().UnixMilli()
	lens := "cam8#1"
	start := now - int64(40*time.Minute/time.Millisecond)
	var ids []int64
	for _, off := range []int64{0, 30000} {
		id, err := st.InsertEvent(context.Background(), store.Event{
			LensID: lens, Type: "motion", StartMS: start + off, EndMS: start + off + 5000,
			FirstSeenMS: start + off + 1000, Score: 0.5,
		})
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		ids = append(ids, id)
	}
	dir := filepath.Join(root, "cam8", "1", "20261201")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for i, name := range []string{"120000.mp4", "120030.mp4"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("synthetic-segment-0000000000"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		if _, err := st.InsertSegment(context.Background(), store.Segment{
			LensID: lens, Path: p, StartMS: start + int64(i)*30000, EndMS: start + int64(i)*30000 + 20000,
			Codec: "h264", Width: 1920, Height: 1080, Closed: true,
		}); err != nil {
			t.Fatalf("insert segment: %v", err)
		}
	}
	return fixture{rt: rt, st: st, root: root, lens: lens, evIDs: ids}
}

func TestBackfillDryRunDoesNotAdvanceCursor(t *testing.T) {
	f := makeBackfillFixture(t)
	rt, st := f.rt, f.st
	rt.clips.mu.Lock()
	rt.clips.backfillCursor = 0
	rt.clips.mu.Unlock()

	rep1, err := rt.BackfillClips(context.Background(), 10, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if rep1.Candidates != 2 || rep1.Recoverable != 2 {
		t.Fatalf("dry run report = %+v", rep1)
	}
	rt.clips.mu.Lock()
	cur := rt.clips.backfillCursor
	rt.clips.mu.Unlock()
	if cur != 0 {
		t.Fatalf("dry run advanced cursor to %d", cur)
	}
	// Repeat the dry run: identical result, still no cursor move.
	rep2, err := rt.BackfillClips(context.Background(), 10, true)
	if err != nil {
		t.Fatalf("dry run 2: %v", err)
	}
	if rep2.Candidates != 2 || rep2.Recoverable != 2 {
		t.Fatalf("second dry run changed: %+v", rep2)
	}
	rt.clips.mu.Lock()
	cur = rt.clips.backfillCursor
	rt.clips.mu.Unlock()
	if cur != 0 {
		t.Fatalf("second dry run advanced cursor to %d", cur)
	}
	// No row was touched by the previews.
	for _, id := range f.evIDs {
		ev, _ := st.GetEvent(context.Background(), id)
		if ev.ClipStatus != "" || ev.ClipPath != "" {
			t.Fatalf("dry run wrote event %d: status=%q path=%q", id, ev.ClipStatus, ev.ClipPath)
		}
	}
}

func TestClipPlanPreviewRepeatableAndConsumed(t *testing.T) {
	f := makeBackfillFixture(t)
	rt := f.rt
	rt.clips.mu.Lock()
	rt.clips.backfillCursor = 7
	rt.clips.mu.Unlock()
	ctx := context.Background()
	since := time.Now().Add(-24 * time.Hour).UnixMilli()
	p1, err := rt.CreateClipPlan(ctx, since, 10, "", nil)
	if err != nil {
		t.Fatalf("plan 1: %v", err)
	}
	p2, err := rt.CreateClipPlan(ctx, since, 10, "", nil)
	if err != nil {
		t.Fatalf("plan 2: %v", err)
	}
	if p1.PlanID == "" || p2.PlanID == "" || p1.PlanID == p2.PlanID {
		t.Fatalf("plan ids: %q %q", p1.PlanID, p2.PlanID)
	}
	if p1.Candidates != 2 || p2.Candidates != 2 || p1.Recoverable != p2.Recoverable {
		t.Fatalf("previews differ: %+v / %+v", p1, p2)
	}
	rt.clips.mu.Lock()
	cur := rt.clips.backfillCursor
	rt.clips.mu.Unlock()
	if cur != 7 {
		t.Fatalf("preview changed cursor to %d", cur)
	}
	// The confirm call consumes the plan id; a second call is refused.
	_, err = rt.RunClipPlan(ctx, p1.PlanID, 10)
	if err != nil {
		t.Fatalf("run plan: %v", err)
	}
	if _, err2 := rt.RunClipPlan(ctx, p1.PlanID, 10); err2 != ErrClipPlanExpired {
		t.Fatalf("second run of consumed plan: %v", err2)
	}
	if _, err3 := rt.RunClipPlan(ctx, "plan-nothing", 10); err3 != ErrClipPlanExpired {
		t.Fatalf("unknown plan: %v", err3)
	}
}
