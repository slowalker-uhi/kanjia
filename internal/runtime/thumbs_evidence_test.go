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
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/decode"
	"kanjia/internal/motion"
	"kanjia/internal/store"
)

// KJ-R64-005: the trigger frame is the cover and its provenance is written at
// insert time: motion_confirmed only when this very frame was verified and the
// motion classifier confirmed it; the hash binds the row to the stored JPEG.
func TestTriggerCoverQualityAndEvidence(t *testing.T) {
	if got := triggerThumbQuality(thumbOutcome{State: ThumbReady, Quality: "unverified"}, "confirmed_motion"); got != "motion_confirmed" {
		t.Fatalf("confirmed motion on a ready cover = %q", got)
	}
	if got := triggerThumbQuality(thumbOutcome{State: ThumbFailed, Quality: "unverified"}, "confirmed_motion"); got != "unverified" {
		t.Fatalf("failed cover must not claim motion_confirmed: %q", got)
	}
	if got := triggerThumbQuality(thumbOutcome{State: ThumbReady, Quality: "unverified"}, "static_suspect"); got != "unverified" {
		t.Fatalf("static_suspect cover = %q", got)
	}

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	r := &Runtime{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	pic := make([]byte, 64*48*3)
	for i := 0; i+2 < len(pic); i += 3 {
		pic[i], pic[i+1], pic[i+2] = byte(i%251), byte((i/3)%240), 60
	}
	at := time.UnixMilli(1700000000123)
	tr := r.writeThumbResult("cam#1", decode.Frame{RGB: pic, W: 64, H: 48, At: at}, nil)
	if tr.State != ThumbReady || tr.Hash == "" {
		t.Fatalf("ready outcome without hash: %+v", tr)
	}
	data, err := os.ReadFile(tr.Path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if want := "sha256:" + hex.EncodeToString(sum[:]); tr.Hash != want {
		t.Fatalf("hash = %s, want %s", tr.Hash, want)
	}
	tr.Quality = triggerThumbQuality(tr, "confirmed_motion")
	ev := motionThumbEvidence(tr, "confirmed_motion", "area", motion.Metrics{Changed: 12, Connected: 5, Score: 0.25}, 77)
	var got map[string]any
	if err := json.Unmarshal([]byte(ev), &got); err != nil {
		t.Fatalf("evidence is not JSON: %v (%s)", err, ev)
	}
	if got["motion_quality"] != "confirmed_motion" || got["quality"] != "motion_confirmed" || got["grid"] != "16x16" {
		t.Fatalf("evidence fields = %v", got)
	}
	if got["hash"] != tr.Hash || got["frame_ms"] != float64(at.UnixMilli()) || got["frame_seq"] != float64(77) {
		t.Fatalf("evidence identity = %v", got)
	}
}

// KJ-R64-005: thumb_evidence survives the SQLite round trip and a cover
// publish without verification evidence keeps the previous verify identity.
func TestThumbEvidencePersistsAndVerifyIsNotErased(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	id, err := st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbState: ThumbReady, ThumbQuality: "motion_confirmed", ThumbVerifyEngine: "go", ThumbVerifyMS: 4,
		ThumbEvidence: `{"v":1,"hash":"sha256:abc"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.ThumbEvidence != `{"v":1,"hash":"sha256:abc"}` {
		t.Fatalf("thumb_evidence = %q", got.ThumbEvidence)
	}
	updated := got.ThumbUpdatedMS
	ok, err := st.PublishEventThumbCandidate(ctx, id, updated, "/tmp/candidate.jpg", store.EventThumbMeta{State: "ready", Source: "clip_anchor", Quality: "representative"})
	if err != nil || !ok {
		t.Fatalf("publish candidate: ok=%v err=%v", ok, err)
	}
	got, err = st.GetEvent(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.ThumbVerifyEngine != "go" || got.ThumbVerifyMS != 4 {
		t.Fatalf("verify identity erased by candidate publish: %q/%d", got.ThumbVerifyEngine, got.ThumbVerifyMS)
	}
	if got.ThumbPath != "/tmp/candidate.jpg" || got.ThumbQuality != "representative" {
		t.Fatalf("candidate not published: %q %q", got.ThumbPath, got.ThumbQuality)
	}
}
