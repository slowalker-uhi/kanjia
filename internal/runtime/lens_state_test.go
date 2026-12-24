package runtime

import (
	"errors"
	"testing"
	"time"

	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

var errLensStateTest = errors.New("test insert failure")

func TestComputeLensState(t *testing.T) {
	const now = int64(1_700_000_000_000)
	lens := store.Lens{ID: "cam1#1", Enabled: true, Record: true}
	recording := recorder.RecorderStats{Open: true, LastWriteMS: now - 2000, Mode: "continuous"}
	cases := []struct {
		name  string
		lens  store.Lens
		obs   lensStateObs
		stat  recorder.RecorderStats
		has   bool
		env   lensStateEnv
		state string
		ev    string
	}{
		{"disabled lens", store.Lens{ID: "cam1#1", Enabled: false, Record: true},
			lensStateObs{hasFrame: true, lastFrameMS: now}, recording, true, lensStateEnv{nowMS: now},
			store.LensStateDisabled, store.LensEvidenceUnknown},
		{"volume moved", lens, lensStateObs{hasFrame: true, lastFrameMS: now}, recording, true,
			lensStateEnv{nowMS: now, storageMoved: true}, store.LensStateStorageGuard, store.LensEvidenceStorageGuard},
		{"capacity paused", lens, lensStateObs{hasFrame: true, lastFrameMS: now}, recording, true,
			lensStateEnv{nowMS: now, capacityPaused: true}, store.LensStateCapacityPaused, store.LensEvidenceStorageGuard},
		{"policy idle", store.Lens{ID: "cam1#1", Enabled: true, Record: false},
			lensStateObs{hasFrame: true, lastFrameMS: now}, recording, true, lensStateEnv{nowMS: now},
			store.LensStatePolicyIdle, store.LensEvidencePolicy},
		{"nothing observed yet", lens, lensStateObs{}, recorder.RecorderStats{}, false, lensStateEnv{nowMS: now},
			store.LensStateUnknown, store.LensEvidenceUnknown},
		{"reset without frames", lens, lensStateObs{hasReset: true, resetAtMS: now - 5000, resetGen: 9},
			recorder.RecorderStats{}, false, lensStateEnv{nowMS: now},
			store.LensStateSourceReconnect, store.LensEvidenceUnknown},
		{"frames stopped 5s ago", lens, lensStateObs{hasFrame: true, lastFrameMS: now - 5000},
			recording, true, lensStateEnv{nowMS: now},
			store.LensStateNoSourceFrames, store.LensEvidenceLensNoFrames},
		{"reset newer than last frame", lens,
			lensStateObs{hasFrame: true, lastFrameMS: now - 5000, hasReset: true, resetAtMS: now - 2000},
			recording, true, lensStateEnv{nowMS: now},
			store.LensStateSourceReconnect, store.LensEvidenceUnknown},
		{"frames but no recorder stats", lens, lensStateObs{hasFrame: true, lastFrameMS: now - 1000},
			recorder.RecorderStats{}, false, lensStateEnv{nowMS: now},
			store.LensStateStreamAvailable, store.LensEvidenceUnknown},
		{"recording", lens, lensStateObs{hasFrame: true, lastFrameMS: now - 1000},
			recording, true, lensStateEnv{nowMS: now},
			store.LensStateRecording, store.LensEvidenceUnknown},
		{"waiting for keyframe", lens, lensStateObs{hasFrame: true, lastFrameMS: now - 1000},
			recorder.RecorderStats{Open: false, WaitingKey: true},
			true, lensStateEnv{nowMS: now},
			store.LensStateKeyframeWait, store.LensEvidenceUnknown},
		{"open segment not written recently", lens, lensStateObs{hasFrame: true, lastFrameMS: now - 1000},
			recorder.RecorderStats{Open: true, LastWriteMS: now - 60000, Mode: "motion"},
			true, lensStateEnv{nowMS: now},
			store.LensStateStreamAvailable, store.LensEvidenceUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := computeLensState(tc.lens, tc.obs, tc.stat, tc.has, tc.env)
			if snap.State != tc.state {
				t.Fatalf("state = %q, want %q (reason=%q)", snap.State, tc.state, snap.Reason)
			}
			if snap.Evidence != tc.ev {
				t.Fatalf("evidence = %q, want %q", snap.Evidence, tc.ev)
			}
		})
	}
}

// The tracker persists transitions only: identical consecutive states write
// nothing, and a failed insert is retried on the next pass.
func TestLensStateTrackerPersistsTransitionsOnly(t *testing.T) {
	now := time.Now().UnixMilli()
	tr := newLensStateTracker()
	lens := []store.Lens{{ID: "cam1#1", Enabled: true, Record: true}}
	stats := map[string]recorder.RecorderStats{
		"cam1#1": {Open: true, LastWriteMS: now, Mode: "continuous"},
	}
	var got []store.LensStateEvent
	insert := func(e store.LensStateEvent) error {
		got = append(got, e)
		return nil
	}
	env := lensStateEnv{nowMS: now}
	tr.noteFrame("cam1#1", 1, false)
	tr.advance(lens, stats, env, insert)
	tr.advance(lens, stats, env, insert)
	if len(got) != 1 || got[0].State != store.LensStateRecording {
		t.Fatalf("after two identical passes: %+v, want one recording row", got)
	}
	// Frames stop: one transition to no_source_frames with lens evidence.
	env.nowMS = now + 5000
	tr.advance(lens, stats, env, insert)
	tr.advance(lens, stats, env, insert)
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2", len(got))
	}
	if got[1].State != store.LensStateNoSourceFrames || got[1].Evidence != store.LensEvidenceLensNoFrames {
		t.Fatalf("second row = %+v", got[1])
	}
	if got[1].LastFrameMS != now {
		t.Fatalf("last_frame_ms = %d, want %d", got[1].LastFrameMS, now)
	}
}

func TestLensStateTrackerSkipsUnknownBaselineAndRetriesFailure(t *testing.T) {
	const now = int64(1_700_000_000_000)
	tr := newLensStateTracker()
	lens := []store.Lens{{ID: "cam1#1", Enabled: true, Record: true}}
	var got []store.LensStateEvent
	env := lensStateEnv{nowMS: now}
	tr.advance(lens, nil, env, func(e store.LensStateEvent) error {
		got = append(got, e)
		return nil
	})
	if len(got) != 0 {
		t.Fatalf("an unknown first observation must not be persisted: %+v", got)
	}
	// Frames flow but the insert fails: the next pass retries the transition.
	tr.noteFrame("cam1#1", 1, false)
	stats := map[string]recorder.RecorderStats{"cam1#1": {Open: true, LastWriteMS: now}}
	fail := true
	var attempts int
	insert := func(e store.LensStateEvent) error {
		attempts++
		if fail {
			return errLensStateTest
		}
		got = append(got, e)
		return nil
	}
	tr.advance(lens, stats, env, insert)
	if len(got) != 0 || attempts != 1 {
		t.Fatalf("failed insert: rows=%d attempts=%d", len(got), attempts)
	}
	fail = false
	tr.advance(lens, stats, env, insert)
	if len(got) != 1 || got[0].State != store.LensStateRecording {
		t.Fatalf("retry did not persist the transition: %+v", got)
	}
	// A lens removed from the configuration is forgotten.
	tr.advance(nil, nil, env, insert)
	if len(tr.snapshot()) != 0 {
		t.Fatalf("snapshot after removal = %+v", tr.snapshot())
	}
}
