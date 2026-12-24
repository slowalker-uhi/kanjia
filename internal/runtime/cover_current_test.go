package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/decode"
	"kanjia/internal/store"
)

// KJ-R65-005: applying a cover candidate records the current cover's hash and
// evidence, and undo restores the pre-apply identity while the revision keeps
// moving forward. The trigger-frame evidence is never rewritten.
func TestCoverCandidateApplyUndoProvenance(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Storage.ThumbVerifyEngine = "go"
	r := &Runtime{cfg: cfg, st: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx := context.Background()

	pic := func(seed byte) []byte {
		buf := make([]byte, 64*48*3)
		for i := 0; i+2 < len(buf); i += 3 {
			buf[i], buf[i+1], buf[i+2] = byte(i%251)+seed, byte((i/3)%240), 60
		}
		return buf
	}
	at := time.UnixMilli(1700000000123)
	tr := r.writeThumbResult("cam#1", decode.Frame{RGB: pic(0), W: 64, H: 48, At: at}, nil)
	if tr.State != ThumbReady || tr.Hash == "" {
		t.Fatalf("trigger thumb not ready: %+v", tr)
	}
	triggerData, err := os.ReadFile(tr.Path)
	if err != nil {
		t.Fatal(err)
	}
	triggerEvidence := `{"v":1,"hash":"` + tr.Hash + `","quality":"motion_confirmed"}`
	evID, err := st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbPath: tr.Path, ThumbState: ThumbReady, ThumbUpdatedMS: 1000,
		ThumbSource: "trigger_frame", ThumbFrameMS: 1200, ThumbQuality: "motion_confirmed",
		ThumbVerifyEngine: "go", ThumbVerifyMS: 7, ThumbHash: tr.Hash, ThumbEvidence: triggerEvidence,
	})
	if err != nil {
		t.Fatal(err)
	}
	pre, err := st.GetEvent(ctx, evID)
	if err != nil {
		t.Fatal(err)
	}

	candData, err := encodeJPEG(decode.Frame{RGB: pic(40), W: 64, H: 48, At: at.Add(2 * time.Second)}, nil, 80)
	if err != nil {
		t.Fatal(err)
	}
	candPath := filepath.Join(cfg.ThumbsDir(), "cam_1", "cand-0.jpg")
	if err := os.MkdirAll(filepath.Dir(candPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(candPath, candData, 0o644); err != nil {
		t.Fatal(err)
	}
	candSum := sha256.Sum256(candData)
	candHash := "sha256:" + hex.EncodeToString(candSum[:])

	r.coverEnsureInit()
	r.coverJobs["job1"] = &coverJobEntry{
		job: CoverJob{
			JobID: "job1", EventID: evID, State: "ready", AppliedIndex: -1,
			BaseThumbUpdatedMS: pre.ThumbUpdatedMS,
			Candidates: []CoverCandidate{{
				Index: 0, SourceKind: "raw_anchor", RelativeOffsetMS: 500, EventTimeMS: 1500,
				TimeQuality: "estimated", Quality: "motion_nearby",
			}},
		},
		dir:       filepath.Dir(candPath),
		files:     []string{candPath},
		expiresAt: time.Now().Add(time.Minute),
	}
	job, err := r.ApplyCoverCandidate(ctx, evID, "job1", 0)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if job.AppliedIndex != 0 {
		t.Fatalf("applied index = %d", job.AppliedIndex)
	}
	applied, err := st.GetEvent(ctx, evID)
	if err != nil {
		t.Fatal(err)
	}
	if applied.ThumbHash != candHash {
		t.Fatalf("applied hash = %q, want %q", applied.ThumbHash, candHash)
	}
	disk, err := os.ReadFile(applied.ThumbPath)
	if err != nil {
		t.Fatal(err)
	}
	diskSum := sha256.Sum256(disk)
	if want := "sha256:" + hex.EncodeToString(diskSum[:]); applied.ThumbHash != want {
		t.Fatalf("stored cover hash = %q, bytes hash = %q", applied.ThumbHash, want)
	}
	if applied.ThumbRev != pre.ThumbRev+1 || !applied.ThumbManual {
		t.Fatalf("applied rev/manual = %d/%v", applied.ThumbRev, applied.ThumbManual)
	}
	if applied.ThumbEvidence != triggerEvidence {
		t.Fatalf("trigger evidence rewritten: %q", applied.ThumbEvidence)
	}
	var appEv map[string]any
	if err := json.Unmarshal([]byte(applied.ThumbCurEvidence), &appEv); err != nil {
		t.Fatalf("current evidence: %v (%s)", err, applied.ThumbCurEvidence)
	}
	if appEv["hash"] != candHash || appEv["source"] != "raw_anchor" || appEv["source_offset_ms"] != float64(500) ||
		appEv["frame_ms"] != float64(1500) || appEv["time_quality"] != "estimated" ||
		appEv["quality"] != "motion_nearby" || appEv["manual"] != true || appEv["rev"] != float64(applied.ThumbRev) {
		t.Fatalf("applied evidence = %v", appEv)
	}

	if _, err := r.UndoCoverCandidate(ctx, evID, "job1"); err != nil {
		t.Fatalf("undo: %v", err)
	}
	restored, err := st.GetEvent(ctx, evID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ThumbPath != pre.ThumbPath || restored.ThumbHash != pre.ThumbHash {
		t.Fatalf("undo path/hash = %q/%q, want %q/%q", restored.ThumbPath, restored.ThumbHash, pre.ThumbPath, pre.ThumbHash)
	}
	if restored.ThumbRev <= applied.ThumbRev {
		t.Fatalf("undo rev = %d, want > %d", restored.ThumbRev, applied.ThumbRev)
	}
	if !restored.ThumbManual || restored.ThumbSource != pre.ThumbSource || restored.ThumbFrameMS != pre.ThumbFrameMS ||
		restored.ThumbSourceOffsetMS != pre.ThumbSourceOffsetMS || restored.ThumbVerifyEngine != pre.ThumbVerifyEngine ||
		restored.ThumbVerifyMS != pre.ThumbVerifyMS || restored.ThumbQuality != pre.ThumbQuality ||
		restored.ThumbEvidence != pre.ThumbEvidence {
		t.Fatalf("undo identity mismatch: %+v vs pre %+v", restored, pre)
	}
	var preEv, resEv map[string]any
	if err := json.Unmarshal([]byte(pre.ThumbCurEvidence), &preEv); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(restored.ThumbCurEvidence), &resEv); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"v", "hash", "source", "source_offset_ms", "frame_ms", "time_quality", "verify_engine", "verify_ms", "quality"} {
		if resEv[k] != preEv[k] {
			t.Fatalf("undo evidence %s = %v, want %v (%s)", k, resEv[k], preEv[k], restored.ThumbCurEvidence)
		}
	}
	if resEv["manual"] != true || resEv["rev"] != float64(restored.ThumbRev) {
		t.Fatalf("undo evidence manual/rev = %v/%v", resEv["manual"], resEv["rev"])
	}
	if restored.ThumbHash != "sha256:"+strings.TrimPrefix(triggerHashOf(t, triggerData), "sha256:") {
		t.Fatalf("undo hash does not match stored trigger bytes")
	}
}

func triggerHashOf(t *testing.T, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
