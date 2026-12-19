package store

import (
	"context"
	"testing"
)

func TestEventClipMetaAndUsage(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	// ready clip inside the 24h window
	readyID, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000})
	if err != nil {
		t.Fatalf("insert ready: %v", err)
	}
	if err := st.UpdateEventClipMeta(ctx, readyID, "/clips/cam/1.mp4", EventClipMeta{
		Status: "ready", RequestedFromMS: 0, RequestedToMS: 15000, ActualFromMS: 0, ActualToMS: 15000,
		AnchorMS: 1000, DurationMS: 15000, Codec: "hevc", Width: 2560, Height: 1440, Bytes: 1500000,
		Source: "live_ring", UpdatedMS: 5000,
	}); err != nil {
		t.Fatalf("update ready: %v", err)
	}
	ev, err := st.GetEvent(ctx, readyID)
	if err != nil {
		t.Fatalf("get ready: %v", err)
	}
	if ev.ClipStatus != "ready" || ev.ClipPath != "/clips/cam/1.mp4" || ev.ClipCodec != "hevc" ||
		ev.ClipWidth != 2560 || ev.ClipHeight != 1440 || ev.ClipBytes != 1500000 ||
		ev.ClipDurationMS != 15000 || ev.ClipAnchorMS != 1000 || ev.ClipSource != "live_ring" ||
		ev.ClipRequestedToMS != 15000 || ev.ClipActualToMS != 15000 || ev.ClipUpdatedMS != 5000 {
		t.Fatalf("clip meta not persisted: %+v", ev)
	}

	// partial clip older than 24h (outside window)
	oldID, _ := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 100, EndMS: 200})
	if err := st.UpdateEventClipMeta(ctx, oldID, "/clips/cam/2.mp4", EventClipMeta{
		Status: "partial", Bytes: 500, UpdatedMS: 1000,
	}); err != nil {
		t.Fatalf("update partial: %v", err)
	}
	// pending, failed, unavailable: not counted in Total/Bytes
	pendID, _ := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 300, EndMS: 400})
	if err := st.SetEventClipStatus(ctx, pendID, "pending", ""); err != nil {
		t.Fatalf("pending: %v", err)
	}
	failID, _ := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 500, EndMS: 600})
	if err := st.SetEventClipStatus(ctx, failID, "failed", "ffmpeg"); err != nil {
		t.Fatalf("failed: %v", err)
	}
	unavailID, _ := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 700, EndMS: 800})
	if err := st.SetEventClipStatus(ctx, unavailID, "unavailable", "no_source"); err != nil {
		t.Fatalf("unavailable: %v", err)
	}
	// legacy clip from before clip_bytes existed: counted but its size is unknown
	legacyID, _ := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 900, EndMS: 950})
	if err := st.UpdateEventClipMeta(ctx, legacyID, "/clips/cam/legacy.mp4", EventClipMeta{Status: "", Bytes: 0, UpdatedMS: 1000}); err != nil {
		t.Fatalf("legacy: %v", err)
	}
	// recoverable is part of the historical failed total, but reported on its own
	recID, _ := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 960, EndMS: 980})
	if err := st.SetEventClipStatus(ctx, recID, "recoverable", "restart"); err != nil {
		t.Fatalf("recoverable: %v", err)
	}

	u, err := st.ClipUsage(ctx, 5000)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if u.Total != 3 || u.Bytes != 1500500 || u.Count24h != 1 || u.Bytes24h != 1500000 ||
		u.Pending != 1 || u.Failed != 2 || u.Recoverable != 1 || u.Unavailable != 1 || u.Legacy != 1 {
		t.Fatalf("usage = %+v", u)
	}
}

func TestEventClipSummaryAndClipStateFilter(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	insert := func(start int64) int64 {
		t.Helper()
		id, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: start, EndMS: start + 10})
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		return id
	}
	// playable
	readyID := insert(100)
	if err := st.UpdateEventClipMeta(ctx, readyID, "/clips/cam/r.mp4", EventClipMeta{Status: "ready"}); err != nil {
		t.Fatal(err)
	}
	// generating
	pendID := insert(200)
	if err := st.SetEventClipStatus(ctx, pendID, "pending", ""); err != nil {
		t.Fatal(err)
	}
	// recoverable
	recID := insert(300)
	if err := st.SetEventClipStatus(ctx, recID, "recoverable", "restart"); err != nil {
		t.Fatal(err)
	}
	// unavailable + blocked share the unavailable bucket
	unavailID := insert(400)
	if err := st.SetEventClipStatus(ctx, unavailID, "unavailable", "no_source"); err != nil {
		t.Fatal(err)
	}
	blockedID := insert(500)
	if err := st.SetEventClipStatus(ctx, blockedID, "blocked", "record_disabled"); err != nil {
		t.Fatal(err)
	}
	// none: no clip attempted
	noneID := insert(600)
	_ = noneID

	want := EventClipSummary{Total: 6, Playable: 1, Generating: 1, Recoverable: 1, Unavailable: 2, None: 1}
	sum, err := st.EventClipSummary(ctx, EventFilter{LensID: "cam#1"})
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if sum != want {
		t.Fatalf("summary = %+v, want %+v", sum, want)
	}
	// The summary ignores the clip narrowing so the band stays stable while a
	// bucket is selected.
	sum, err = st.EventClipSummary(ctx, EventFilter{LensID: "cam#1", ClipState: "playable"})
	if err != nil {
		t.Fatalf("summary narrowed: %v", err)
	}
	if sum != want {
		t.Fatalf("summary with clip_state = %+v, want %+v", sum, want)
	}
	// The list narrowing matches the bucket counts one for one.
	for state, n := range map[string]int{"playable": 1, "generating": 1, "recoverable": 1, "unavailable": 2, "none": 1} {
		got, err := st.CountEvents(ctx, EventFilter{LensID: "cam#1", ClipState: state})
		if err != nil {
			t.Fatalf("count %s: %v", state, err)
		}
		if got != n {
			t.Fatalf("count %s = %d, want %d", state, got, n)
		}
	}
	// Other filters still apply to the summary.
	sum, err = st.EventClipSummary(ctx, EventFilter{LensID: "cam#1", FromMS: 450})
	if err != nil {
		t.Fatalf("summary range: %v", err)
	}
	if sum.Total != 2 || sum.Unavailable != 1 || sum.None != 1 {
		t.Fatalf("summary range = %+v", sum)
	}
}

func TestEventsMissingClipsFairCursorAndRecovery(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	// 5 old events without clips; one recent pending task must be skipped; one blocked skipped
	var ids []int64
	for i := 0; i < 5; i++ {
		id, err := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: int64(1000 + i), EndMS: int64(1500 + i)})
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		ids = append(ids, id)
	}
	pendingID := ids[0]
	if err := st.SetEventClipStatus(ctx, pendingID, "pending", ""); err != nil {
		t.Fatalf("pending: %v", err)
	}
	blockedID := ids[1]
	if err := st.SetEventClipStatus(ctx, blockedID, "blocked", "record_disabled"); err != nil {
		t.Fatalf("blocked: %v", err)
	}
	// ready clip with path must not appear
	readyID := ids[2]
	if err := st.UpdateEventClipMeta(ctx, readyID, "/clips/cam/r.mp4", EventClipMeta{Status: "ready"}); err != nil {
		t.Fatalf("ready: %v", err)
	}

	first, err := st.EventsMissingClips(ctx, 2000, 0, 2)
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if len(first) != 2 || first[0].ID != ids[3] || first[1].ID != ids[4] {
		t.Fatalf("page1 = %+v, want ids %d,%d", first, ids[3], ids[4])
	}
	next, err := st.EventsMissingClips(ctx, 2000, first[len(first)-1].ID, 2)
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if len(next) != 0 {
		t.Fatalf("page2 = %+v, want none (pending/blocked/ready excluded)", next)
	}

	// restart: pending becomes recoverable; re-index lets it be retried
	if err := st.RecoverPendingClips(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}
	ev, _ := st.GetEvent(ctx, pendingID)
	if ev.ClipStatus != "recoverable" || ev.ClipError != "restart" {
		t.Fatalf("recover state = %q/%q", ev.ClipStatus, ev.ClipError)
	}
	again, err := st.EventsMissingClips(ctx, 2000, 0, 10)
	if err != nil {
		t.Fatalf("after recover: %v", err)
	}
	found := false
	for _, e := range again {
		if e.ID == pendingID {
			found = true
		}
	}
	if !found {
		t.Fatalf("recoverable event missing from queue: %+v", again)
	}
	// a fresh pending event is younger than the settle cutoff → excluded by beforeMS
	youngID, _ := st.InsertEvent(ctx, Event{LensID: "cam#1", Type: "motion", StartMS: 9000, EndMS: 9500})
	if err := st.SetEventClipStatus(ctx, youngID, "pending", ""); err != nil {
		t.Fatalf("young pending: %v", err)
	}
	after, _ := st.EventsMissingClips(ctx, 9000, 0, 10)
	for _, e := range after {
		if e.ID == youngID {
			t.Fatalf("young event should be excluded by settle window")
		}
	}
}
