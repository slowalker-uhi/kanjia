package store

import (
	"context"
	"testing"
)

// KJ-R51: the snapshot lifecycle is stored on the event row and published
// under an attempt CAS so an older worker cannot overwrite a newer result.
func TestEventThumbLifecycleCAS(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	id, err := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbState: "pending", ThumbError: "no_rgb_frame", ThumbUpdatedMS: 1500,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	ev, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if ev.ThumbState != "pending" || ev.ThumbError != "no_rgb_frame" || ev.ThumbUpdatedMS != 1500 {
		t.Fatalf("thumb fields not persisted: %+v", ev)
	}

	// A stale attempt (99) must not publish over the pending row.
	ok, err := st.UpdateEventThumb(ctx, id, 99, "/thumbs/x.jpg", EventThumbMeta{
		State: "ready", FrameMS: 1100, Source: "raw_segment",
	})
	if err != nil || ok {
		t.Fatalf("stale update = %v, %v; want false, nil", ok, err)
	}

	attempt, ok, err := st.ClaimEventThumb(ctx, id)
	if err != nil || !ok || attempt != 1 {
		t.Fatalf("claim = %d, %v, %v; want 1, true, nil", attempt, ok, err)
	}
	// Claiming again while still pending bumps the attempt; the first worker's
	// attempt 1 is now stale.
	attempt2, ok, err := st.ClaimEventThumb(ctx, id)
	if err != nil || !ok || attempt2 != 2 {
		t.Fatalf("second claim = %d, %v, %v; want 2, true, nil", attempt2, ok, err)
	}
	ok, err = st.UpdateEventThumb(ctx, id, 1, "/thumbs/stale.jpg", EventThumbMeta{State: "ready"})
	if err != nil || ok {
		t.Fatalf("superseded worker published: ok=%v err=%v", ok, err)
	}
	ok, err = st.UpdateEventThumb(ctx, id, 2, "/thumbs/final.jpg", EventThumbMeta{
		State: "ready", FrameMS: 1100, Source: "raw_segment",
	})
	if err != nil || !ok {
		t.Fatalf("current worker update = %v, %v; want true, nil", ok, err)
	}
	ev, _ = st.GetEvent(ctx, id)
	if ev.ThumbPath != "/thumbs/final.jpg" || ev.ThumbState != "ready" || ev.ThumbSource != "raw_segment" ||
		ev.ThumbFrameMS != 1100 || ev.ThumbAttempt != 2 || ev.ThumbError != "" {
		t.Fatalf("ready meta not persisted: %+v", ev)
	}
	// A terminal row can no longer be claimed.
	if _, ok, _ := st.ClaimEventThumb(ctx, id); ok {
		t.Fatalf("claimed a non-pending row")
	}

	// Pending rows left by a previous process are closed at startup.
	oldID, _ := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 3000, EndMS: 4000,
		ThumbState: "pending", ThumbError: "concealment_frame", ThumbUpdatedMS: 100,
	})
	freshID, _ := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 5000, EndMS: 6000,
		ThumbState: "pending", ThumbError: "no_rgb_frame", ThumbUpdatedMS: 50000,
	})
	n, err := st.ExpirePendingThumbs(ctx, 1000)
	if err != nil || n != 1 {
		t.Fatalf("expire = %d, %v; want 1, nil", n, err)
	}
	old, _ := st.GetEvent(ctx, oldID)
	if old.ThumbState != "unavailable" || old.ThumbError != "source_frame_expired" {
		t.Fatalf("old pending not expired: %+v", old)
	}
	fresh, _ := st.GetEvent(ctx, freshID)
	if fresh.ThumbState != "pending" {
		t.Fatalf("fresh pending was expired: %+v", fresh)
	}
}

// KJ-R51: an existing database created before the snapshot columns must open
// and keep its events readable (additive migration only).
func TestEventThumbMigrationKeepsOldRows(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	id, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "person", StartMS: 10, EndMS: 20, ThumbPath: "/thumbs/old.jpg"})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	ev, err := st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if ev.ThumbPath != "/thumbs/old.jpg" || ev.ThumbState != "" || ev.ThumbAttempt != 0 {
		t.Fatalf("legacy row not readable with empty thumb state: %+v", ev)
	}
	if ev.ThumbRequestedMS != 0 {
		t.Fatalf("legacy row requested_ms = %d, want 0", ev.ThumbRequestedMS)
	}
}

// KJ-R52: an on-demand snapshot repair only moves an explicit terminal state
// (or a legacy empty row) to pending under a state+attempt CAS; ready/pending
// are answered idempotently, too-frequent requests hit the cooldown, and a
// refused enqueue can be rolled back to the original terminal state.
func TestEventThumbRepairClaimAndRevert(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	id, err := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbState: "unavailable", ThumbError: "source_frame_expired", ThumbAttempt: 2,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	claim, err := st.ClaimEventThumbRepair(ctx, id, 100_000, 3_000)
	if err != nil || !claim.Accepted || claim.State != "pending" || claim.Attempt != 3 ||
		claim.RequestedAtMS != 100_000 || claim.OrigState != "unavailable" || claim.OrigError != "source_frame_expired" {
		t.Fatalf("claim = %+v, %v; want accepted pending attempt 3", claim, err)
	}
	ev, _ := st.GetEvent(ctx, id)
	if ev.ThumbState != "pending" || ev.ThumbError != "" || ev.ThumbAttempt != 3 ||
		ev.ThumbRequestedMS != 100_000 || ev.ThumbUpdatedMS != 100_000 {
		t.Fatalf("pending row after claim = %+v", ev)
	}

	// A pending row is answered idempotently without a new claim or task.
	claim2, err := st.ClaimEventThumbRepair(ctx, id, 101_000, 3_000)
	if err != nil || claim2.Accepted || claim2.Reason != "already_pending" {
		t.Fatalf("pending claim = %+v, %v; want already_pending", claim2, err)
	}
	// Later, still pending, still idempotent.
	claim3, err := st.ClaimEventThumbRepair(ctx, id, 104_000, 3_000)
	if err != nil || claim3.Accepted || claim3.Reason != "already_pending" {
		t.Fatalf("pending claim = %+v, %v; want already_pending", claim3, err)
	}

	// A refused enqueue rolls the row back to its original terminal state.
	ok, err := st.RevertEventThumbRepair(ctx, id, 3, claim.OrigState, claim.OrigError, claim.PrevRequestedMS, claim.PrevMode)
	if err != nil || !ok {
		t.Fatalf("revert = %v, %v; want true", ok, err)
	}
	ev, _ = st.GetEvent(ctx, id)
	if ev.ThumbState != "unavailable" || ev.ThumbError != "source_frame_expired" ||
		ev.ThumbRequestedMS != 0 || ev.ThumbAttempt != 3 {
		t.Fatalf("reverted row = %+v", ev)
	}
	// A stale revert attempt cannot touch a newer claim.
	if ok, _ := st.RevertEventThumbRepair(ctx, id, 3, "unavailable", "source_frame_expired", 0, ""); ok {
		t.Fatalf("stale revert reported success")
	}

	// A terminal row whose last request was less than the cooldown ago is
	// rate limited and left untouched; once the cooldown passes it can be
	// claimed again.
	cooldownID, _ := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 2500, EndMS: 2600,
		ThumbState: "unavailable", ThumbError: "file_missing", ThumbAttempt: 7, ThumbRequestedMS: 99_000,
	})
	claimC, err := st.ClaimEventThumbRepair(ctx, cooldownID, 101_000, 3_000)
	if err != nil || claimC.Accepted || claimC.Reason != "rate_limited" || claimC.RetryAfterMS != 1_000 {
		t.Fatalf("cooldown claim = %+v, %v; want rate_limited after 1000ms", claimC, err)
	}
	evC, _ := st.GetEvent(ctx, cooldownID)
	if evC.ThumbState != "unavailable" || evC.ThumbAttempt != 7 || evC.ThumbRequestedMS != 99_000 {
		t.Fatalf("rate limited request changed row: %+v", evC)
	}
	claimC2, err := st.ClaimEventThumbRepair(ctx, cooldownID, 102_000, 3_000)
	if err != nil || !claimC2.Accepted || claimC2.Attempt != 8 || claimC2.State != "pending" {
		t.Fatalf("post-cooldown claim = %+v, %v; want accepted attempt 8", claimC2, err)
	}

	// A failed terminal state can be repaired again; the attempt keeps rising.
	failedID, _ := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "person", StartMS: 3000, EndMS: 4000,
		ThumbState: "failed", ThumbError: "jpeg_encode_failed", ThumbAttempt: 1,
	})
	claim4, err := st.ClaimEventThumbRepair(ctx, failedID, 200_000, 3_000)
	if err != nil || !claim4.Accepted || claim4.Attempt != 2 || claim4.State != "pending" {
		t.Fatalf("failed repair claim = %+v, %v", claim4, err)
	}
	// A ready row is never rewritten.
	readyID, _ := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "person", StartMS: 5000, EndMS: 6000,
		ThumbState: "ready", ThumbPath: "/thumbs/keep.jpg", ThumbAttempt: 2,
	})
	claim5, err := st.ClaimEventThumbRepair(ctx, readyID, 300_000, 3_000)
	if err != nil || claim5.Accepted || claim5.Reason != "already_ready" {
		t.Fatalf("ready repair claim = %+v, %v; want already_ready", claim5, err)
	}
	ev, _ = st.GetEvent(ctx, readyID)
	if ev.ThumbState != "ready" || ev.ThumbPath != "/thumbs/keep.jpg" || ev.ThumbAttempt != 2 {
		t.Fatalf("ready row rewritten: %+v", ev)
	}
	if c, _ := st.ClaimEventThumbRepair(ctx, 999_999, 300_000, 3_000); c.Accepted || c.Reason != "not_found" {
		t.Fatalf("missing event claim = %+v, want not_found", c)
	}
}

// KJ-R62-003/R62-001: a manual cover choice is protected from automatic
// overwrite. Publishing without the manual flag must not replace a manual
// cover, while an explicit manual publish is still allowed (undo path).
func TestPublishEventThumbManualProtection(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	id, err := st.InsertEvent(ctx, Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbState: "ready", ThumbPath: "/thumbs/base.jpg", ThumbUpdatedMS: 1000,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	ok, err := st.PublishEventThumbCandidate(ctx, id, 1000, "/thumbs/manual.jpg", EventThumbMeta{
		State: "ready", Source: "raw_anchor", Quality: "motion_nearby", Manual: true,
	})
	if err != nil || !ok {
		t.Fatalf("manual publish = %v, %v; want true, nil", ok, err)
	}
	ev, _ := st.GetEvent(ctx, id)
	if !ev.ThumbManual || ev.ThumbPath != "/thumbs/manual.jpg" {
		t.Fatalf("manual flag/path not stored: %+v", ev)
	}
	// An automatic publish with the fresh revision must still be refused.
	ok, err = st.PublishEventThumbCandidate(ctx, id, ev.ThumbUpdatedMS, "/thumbs/auto.jpg", EventThumbMeta{
		State: "ready", Source: "auto_cover", Quality: "motion_nearby",
	})
	if err != nil || ok {
		t.Fatalf("auto publish over manual = %v, %v; want false, nil", ok, err)
	}
	ev, _ = st.GetEvent(ctx, id)
	if ev.ThumbPath != "/thumbs/manual.jpg" {
		t.Fatalf("manual cover overwritten: %s", ev.ThumbPath)
	}
	// Undo restores the previous cover with the manual flag kept set.
	ok, err = st.PublishEventThumbCandidate(ctx, id, ev.ThumbUpdatedMS, "/thumbs/base.jpg", EventThumbMeta{
		State: "ready", Source: "trigger_frame", Manual: true,
	})
	if err != nil || !ok {
		t.Fatalf("manual restore = %v, %v; want true, nil", ok, err)
	}
}
