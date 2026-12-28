package runtime

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/config"
	"kanjia/internal/decode"
	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

// A burst of confirmed target detections must keep one event only while the
// applied policy (revision, effective mode, pre/post window) stays the same.
// After a rule change the next confirmed frame opens a new row so each event
// carries the window that was actually applied to it (KJ-R40-002).
func TestRecordAIEventSplitsWhenPolicyChanges(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("data_dir: "+filepath.ToSlash(dir)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AI.Enabled = true
	cfg.AI.EventGapSec = 20
	cfg.Storage.RecordMode = recorder.ModeAITargets
	cfg.Storage.AITargetClasses = []string{"person", "vehicle", "pet"}
	cfg.Storage.AITargetPreSec = 5
	cfg.Storage.AITargetPostSec = 10
	cfg.Storage.AITargetFallback = false
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.PutCamera(ctx, store.Camera{ID: "cam1", Name: "cam", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLens(ctx, store.Lens{ID: "cam1#1", CameraID: "cam1", Channel: 1, Name: "lens", Enabled: true, Record: true, Detect: true, Quality: 3}); err != nil {
		t.Fatal(err)
	}

	m := &lensMotion{lens: "cam1#1"}
	m.motionOn.Store(true)
	m.planMotion.Store(-1)
	m.planAI.Store(-1)
	now := time.Now().UnixMilli()
	m.lastFrameMS.Store(now)
	a := &lensAI{lens: "cam1#1"}
	a.lastOfferMS.Store(now)
	a.lastStartMS.Store(now)
	a.lastOKMS.Store(now)
	a.lastSkipMS.Store(now)
	rec := recorder.NewManager(recorder.Options{Root: cfg.Storage.RecordingsDir})
	rec.SetLens("cam1#1", true)
	r := &Runtime{
		cfg:   cfg,
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		st:    st,
		rec:   rec,
		aiDet: new(ai.Detector),
		cams: map[string]*cameraRun{
			"cam1": {id: "cam1", motions: map[string]*lensMotion{"cam1#1": m}, ais: map[string]*lensAI{"cam1#1": a}},
		},
		lensModes: map[string]string{"cam1#1": recorder.ModeAITargets},
	}
	// startCamera installs the stored rule through setLensPolicyConfigured.
	r.setLensPolicyConfigured("cam1#1", nil)
	pol := r.RecordPolicy("cam1#1")
	if pol.AppliedRevision == 0 || pol.Applied.PreSec != 5 || pol.Applied.PostSec != 10 {
		t.Fatalf("initial policy not applied: %+v", pol)
	}

	frame := func(at time.Time) decode.Frame {
		return decode.Frame{At: at, Gen: rec.LensGeneration("cam1#1"), W: 2, H: 2, RGB: make([]byte, 2*2*3)}
	}
	dets := func(track int64) []ai.Detection {
		return []ai.Detection{{Class: 0, Score: 0.9, TrackID: track, TrackFirstMS: time.Now().UnixMilli() - 500}}
	}
	list := func() []store.Event {
		t.Helper()
		evs, err := st.ListEvents(ctx, store.EventFilter{LensID: "cam1#1", Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		return evs
	}
	// ListEvents orders newest first; sort by id ascending for readability.
	byID := func() []store.Event {
		evs := list()
		for i, j := 0, len(evs)-1; i < j; i, j = i+1, j-1 {
			evs[i], evs[j] = evs[j], evs[i]
		}
		return evs
	}

	t0 := time.Now()
	r.recordAIEvent(a, frame(t0), dets(7))
	evs := byID()
	if len(evs) != 1 {
		t.Fatalf("events after first confirm = %d, want 1", len(evs))
	}
	if evs[0].PolicyRev != pol.AppliedRevision || evs[0].PolicyPreMS != 5000 || evs[0].PolicyPostMS != 10000 || evs[0].PolicyMode != recorder.ModeAITargets {
		t.Fatalf("first event policy snapshot = %+v", evs[0])
	}
	if evs[0].FirstSeenMS == 0 || evs[0].ConfirmMS == 0 || evs[0].LastConfirmMS == 0 {
		t.Fatalf("first event anchors missing: %+v", evs[0])
	}

	// Same policy, same track: the open row is extended, not duplicated.
	t1 := t0.Add(2 * time.Second)
	r.recordAIEvent(a, frame(t1), dets(7))
	evs = byID()
	if len(evs) != 1 {
		t.Fatalf("events after same-policy extend = %d, want 1", len(evs))
	}
	if evs[0].LastConfirmMS != t1.UnixMilli() {
		t.Fatalf("last_confirm_ms = %d, want %d", evs[0].LastConfirmMS, t1.UnixMilli())
	}

	// Rule change: new applied revision and window (8/15). The next confirmed
	// frame must open a new event carrying the new snapshot.
	queued := frame(t1.Add(time.Second))
	if err := r.SetLensRecordPolicy("cam1#1", &recorder.TargetPolicy{Classes: []string{"person"}, PreSec: 8, PostSec: 15, Fallback: false}); err != nil {
		t.Fatal(err)
	}
	pol2 := r.RecordPolicy("cam1#1")
	if pol2.AppliedRevision == pol.AppliedRevision || pol2.Applied.PreSec != 8 || pol2.Applied.PostSec != 15 {
		t.Fatalf("new policy not applied: %+v", pol2)
	}
	t2 := t1.Add(2 * time.Second)
	if queued.Gen == frame(t2).Gen {
		t.Fatal("policy edit left queued frame current")
	}
	r.recordAIEvent(a, queued, dets(7))
	if evs := byID(); len(evs) != 1 || evs[0].LastConfirmMS != t1.UnixMilli() {
		t.Fatal("old confirmation changed the policy snapshot")
	}
	r.recordAIEvent(a, frame(t2), dets(7))
	evs = byID()
	if len(evs) != 2 {
		t.Fatalf("events after policy change = %d, want 2 (a new row with the new snapshot)", len(evs))
	}
	second := evs[1]
	if second.PolicyRev != pol2.AppliedRevision || second.PolicyPreMS != 8000 || second.PolicyPostMS != 15000 {
		t.Fatalf("second event snapshot = %+v, want rev %d pre 8000 post 15000", second, pol2.AppliedRevision)
	}
	if second.LastConfirmMS != t2.UnixMilli() {
		t.Fatalf("second event last_confirm_ms = %d, want %d", second.LastConfirmMS, t2.UnixMilli())
	}
	// The first row must keep its original snapshot.
	if evs[0].PolicyRev != pol.AppliedRevision || evs[0].PolicyPreMS != 5000 || evs[0].PolicyPostMS != 10000 {
		t.Fatalf("first event snapshot changed after policy edit: %+v", evs[0])
	}
}

// KJ-R55-002: an open row created while the class was not a target has no
// policy snapshot. When the lens later becomes an AI target for that class the
// next confirmed frame must open a new row carrying the applied policy, with
// the pre-roll anchor at this observation — not extend the old row without a
// policy and drop the pre-roll boundary.
func TestRecordAIEventStartsNewRowWhenOpenRowHasNoTargetPolicy(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("data_dir: "+filepath.ToSlash(dir)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AI.Enabled = true
	cfg.AI.EventGapSec = 20
	cfg.Storage.RecordMode = recorder.ModeAITargets
	cfg.Storage.AITargetClasses = []string{"vehicle"}
	cfg.Storage.AITargetPreSec = 5
	cfg.Storage.AITargetPostSec = 10
	cfg.Storage.AITargetFallback = false
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.PutCamera(ctx, store.Camera{ID: "cam1", Name: "cam", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLens(ctx, store.Lens{ID: "cam1#1", CameraID: "cam1", Channel: 1, Name: "lens", Enabled: true, Record: true, Detect: true, Quality: 3}); err != nil {
		t.Fatal(err)
	}
	m := &lensMotion{lens: "cam1#1"}
	m.motionOn.Store(true)
	m.planMotion.Store(-1)
	m.planAI.Store(-1)
	now := time.Now().UnixMilli()
	m.lastFrameMS.Store(now)
	a := &lensAI{lens: "cam1#1"}
	a.lastOfferMS.Store(now)
	a.lastStartMS.Store(now)
	a.lastOKMS.Store(now)
	a.lastSkipMS.Store(now)
	rec := recorder.NewManager(recorder.Options{Root: cfg.Storage.RecordingsDir})
	rec.SetLens("cam1#1", true)
	r := &Runtime{
		cfg:   cfg,
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		st:    st,
		rec:   rec,
		aiDet: new(ai.Detector),
		cams: map[string]*cameraRun{
			"cam1": {id: "cam1", motions: map[string]*lensMotion{"cam1#1": m}, ais: map[string]*lensAI{"cam1#1": a}},
		},
		lensModes: map[string]string{"cam1#1": recorder.ModeAITargets},
	}
	r.setLensPolicyConfigured("cam1#1", nil)
	t0 := time.Now()
	frame := func(at time.Time) decode.Frame {
		return decode.Frame{At: at, Gen: rec.LensGeneration("cam1#1"), W: 2, H: 2, RGB: make([]byte, 2*2*3)}
	}
	person := []ai.Detection{{Class: 0, Score: 0.9, TrackID: 7, TrackFirstMS: t0.Add(-1500 * time.Millisecond).UnixMilli()}}
	r.recordAIEvent(a, frame(t0), person)
	evs, err := st.ListEvents(ctx, store.EventFilter{LensID: "cam1#1", Limit: 10})
	if err != nil || len(evs) != 1 {
		t.Fatalf("events after non-target frame = %d err=%v, want 1", len(evs), err)
	}
	if evs[0].PolicyRev != 0 {
		t.Fatalf("non-target row must not carry a target policy: %+v", evs[0])
	}
	// Enable person as a target; same kind and track, so extendOpen is true.
	if err := r.SetLensRecordPolicy("cam1#1", &recorder.TargetPolicy{Classes: []string{"person"}, PreSec: 5, PostSec: 10, Fallback: false}); err != nil {
		t.Fatal(err)
	}
	pol := r.RecordPolicy("cam1#1")
	t1 := t0.Add(2 * time.Second)
	r.recordAIEvent(a, frame(t1), person)
	evs, err = st.ListEvents(ctx, store.EventFilter{LensID: "cam1#1", Limit: 10})
	if err != nil || len(evs) != 2 {
		t.Fatalf("events after target policy enabled = %d err=%v, want 2", len(evs), err)
	}
	// ListEvents returns newest first.
	if evs[0].PolicyRev != pol.AppliedRevision || evs[0].PolicyPreMS != 5000 {
		t.Fatalf("new row lacks applied policy snapshot: %+v", evs[0])
	}
	if evs[0].FirstSeenMS != t1.UnixMilli() {
		t.Fatalf("new row first_seen = %d, want this observation %d (old track anchor must not stretch the window)", evs[0].FirstSeenMS, t1.UnixMilli())
	}
}
