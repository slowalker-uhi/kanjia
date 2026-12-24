package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// testCurEvidence mirrors the compact JSON stored in thumb_cur_evidence.
type testCurEvidence struct {
	V              int    `json:"v"`
	Hash           string `json:"hash"`
	Source         string `json:"source"`
	SourceOffsetMS int64  `json:"source_offset_ms"`
	FrameMS        int64  `json:"frame_ms"`
	TimeQuality    string `json:"time_quality"`
	VerifyEngine   string `json:"verify_engine"`
	VerifyMS       int64  `json:"verify_ms"`
	Quality        string `json:"quality"`
	Manual         bool   `json:"manual"`
	Rev            int64  `json:"rev"`
}

func decodeCurEvidence(t *testing.T, raw string) testCurEvidence {
	t.Helper()
	var ev testCurEvidence
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatalf("thumb_cur_evidence is not JSON: %v (%s)", err, raw)
	}
	return ev
}

// KJ-R65-005: the current cover carries its own hash, revision and evidence;
// a candidate apply and its undo restore the pre-apply identity while the
// revision keeps moving forward. The trigger evidence stays immutable.
func TestThumbCurrentCoverProvenance(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	triggerHash := "sha256:" + strings.Repeat("a", 64)
	triggerEvidence := `{"v":1,"hash":"` + triggerHash + `"}`
	id, err := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbPath: "/thumbs/trigger.jpg", ThumbState: "ready", ThumbUpdatedMS: 1000,
		ThumbSource: "trigger_frame", ThumbFrameMS: 1200, ThumbQuality: "motion_confirmed",
		ThumbVerifyEngine: "go", ThumbVerifyMS: 7, ThumbHash: triggerHash,
		ThumbEvidence: triggerEvidence,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	pre, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if pre.ThumbRev != 1 || pre.ThumbHash != triggerHash {
		t.Fatalf("trigger cover hash/rev = %q/%d, want %q/1", pre.ThumbHash, pre.ThumbRev, triggerHash)
	}
	if pre.ThumbEvidence != triggerEvidence {
		t.Fatalf("trigger evidence rewritten: %q", pre.ThumbEvidence)
	}
	preEv := decodeCurEvidence(t, pre.ThumbCurEvidence)
	if preEv.V != 1 || preEv.Hash != triggerHash || preEv.Source != "trigger_frame" ||
		preEv.FrameMS != 1200 || preEv.TimeQuality != "captured_trigger_frame" ||
		preEv.VerifyEngine != "go" || preEv.VerifyMS != 7 || preEv.Quality != "motion_confirmed" ||
		preEv.Manual || preEv.Rev != 1 {
		t.Fatalf("trigger current evidence = %+v", preEv)
	}

	candHash := "sha256:" + strings.Repeat("b", 64)
	ok, err := st.PublishEventThumbCandidate(ctx, id, pre.ThumbUpdatedMS, "/thumbs/cand.jpg", EventThumbMeta{
		State: "ready", FrameMS: 1500, Source: "raw_anchor", SourceOffsetMS: 500, TimeQuality: "estimated",
		VerifyEngine: "rust", VerifyMS: 3, Quality: "motion_nearby", Manual: true, Hash: candHash,
	})
	if err != nil || !ok {
		t.Fatalf("publish candidate = %v, %v; want true, nil", ok, err)
	}
	applied, _ := st.GetEvent(ctx, id)
	if applied.ThumbRev != 2 || applied.ThumbHash != candHash || !applied.ThumbManual {
		t.Fatalf("candidate cover = hash %q rev %d manual %v", applied.ThumbHash, applied.ThumbRev, applied.ThumbManual)
	}
	if applied.ThumbEvidence != triggerEvidence {
		t.Fatalf("trigger evidence rewritten by candidate: %q", applied.ThumbEvidence)
	}
	appEv := decodeCurEvidence(t, applied.ThumbCurEvidence)
	if appEv.Hash != candHash || appEv.Source != "raw_anchor" || appEv.SourceOffsetMS != 500 ||
		appEv.FrameMS != 1500 || appEv.TimeQuality != "estimated" || appEv.VerifyEngine != "rust" ||
		appEv.VerifyMS != 3 || appEv.Quality != "motion_nearby" || !appEv.Manual || appEv.Rev != 2 {
		t.Fatalf("candidate current evidence = %+v", appEv)
	}

	// Undo republishes the pre-apply snapshot: the image identity fields come
	// back, manual stays true, and only the revision moves on.
	ok, err = st.PublishEventThumbCandidate(ctx, id, applied.ThumbUpdatedMS, "/thumbs/trigger.jpg", EventThumbMeta{
		State: "ready", FrameMS: 1200, Source: "trigger_frame", VerifyEngine: "go", VerifyMS: 7,
		Quality: "motion_confirmed", Manual: true, Hash: triggerHash, TimeQuality: "captured_trigger_frame",
	})
	if err != nil || !ok {
		t.Fatalf("undo publish = %v, %v; want true, nil", ok, err)
	}
	restored, _ := st.GetEvent(ctx, id)
	if restored.ThumbRev != 3 || restored.ThumbHash != triggerHash || !restored.ThumbManual {
		t.Fatalf("restored cover = hash %q rev %d manual %v", restored.ThumbHash, restored.ThumbRev, restored.ThumbManual)
	}
	resEv := decodeCurEvidence(t, restored.ThumbCurEvidence)
	if resEv.Hash != preEv.Hash || resEv.Source != preEv.Source || resEv.SourceOffsetMS != preEv.SourceOffsetMS ||
		resEv.FrameMS != preEv.FrameMS || resEv.TimeQuality != preEv.TimeQuality ||
		resEv.VerifyEngine != preEv.VerifyEngine || resEv.VerifyMS != preEv.VerifyMS ||
		resEv.Quality != preEv.Quality || !resEv.Manual || resEv.Rev != 3 {
		t.Fatalf("undo evidence = %+v, pre = %+v", resEv, preEv)
	}
}

// KJ-R65-005: a backfill publish through UpdateEventThumb records the hash and
// current evidence too, and the frame-time quality follows the real source.
func TestUpdateEventThumbRecordsCurrentCover(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	id, err := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 3000, EndMS: 4000,
		ThumbState: "pending", ThumbError: "no_rgb_frame", ThumbUpdatedMS: 3000,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	attempt, ok, err := st.ClaimEventThumb(ctx, id)
	if err != nil || !ok {
		t.Fatalf("claim = %d, %v, %v", attempt, ok, err)
	}
	hash := "sha256:" + strings.Repeat("c", 64)
	ok, err = st.UpdateEventThumb(ctx, id, attempt, "/thumbs/backfill.jpg", EventThumbMeta{
		State: "ready", FrameMS: 3500, Source: "raw_segment", VerifyEngine: "go", VerifyMS: 2,
		Quality: "motion_nearby", Hash: hash,
	})
	if err != nil || !ok {
		t.Fatalf("update = %v, %v; want true, nil", ok, err)
	}
	ev, _ := st.GetEvent(ctx, id)
	if ev.ThumbRev != 1 || ev.ThumbHash != hash {
		t.Fatalf("backfill hash/rev = %q/%d", ev.ThumbHash, ev.ThumbRev)
	}
	cur := decodeCurEvidence(t, ev.ThumbCurEvidence)
	if cur.Hash != hash || cur.Source != "raw_segment" || cur.FrameMS != 3500 ||
		cur.TimeQuality != "anchor_verified" || cur.VerifyEngine != "go" || cur.VerifyMS != 2 ||
		cur.Quality != "motion_nearby" || cur.Manual || cur.Rev != 1 {
		t.Fatalf("backfill evidence = %+v", cur)
	}
}
