package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/covinput"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// Raw recording coverage and the event clip are separate resources: an event
// with no clip can still sit inside a saved raw segment, a stale clip pointer
// must read as missing, and a gap must read as "no recording" instead of
// pretending (KJ-R35-007).
func TestEventMediaCoverage(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.Storage.RecordingsDir = dir })
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()

	writeFile := func(name string, size int) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rawA := writeFile("raw-a.mp4", 100)
	clipA := writeFile("clip-a.mp4", 50)

	base := time.Now().UnixMilli() - 20_000
	mustSeg := func(path string, from, to int64) {
		t.Helper()
		if _, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: path, StartMS: from, EndMS: to,
			Bytes: 1 << 20, Codec: "h264", Width: 1280, Height: 720, Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// One segment covers base+0..base+20s; the partial event extends past it
	// into an empty gap.
	mustSeg(rawA, base, base+20_000)

	mk := func(typ string, from, to int64, clip string) string {
		t.Helper()
		id, err := h.st.InsertEvent(ctx, store.Event{
			LensID: "cam1#1", Type: typ, StartMS: from, EndMS: to,
			Detections: "[]", ClipPath: clip,
		})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%d", id)
	}
	fullID := mk("person", base+5_000, base+10_000, clipA)
	partialID := mk("vehicle", base+15_000, base+35_000, filepath.Join(dir, "missing.mp4"))
	noneID := mk("pet", base+100_000, base+105_000, "")

	res, body := h.do(t, http.MethodGet, fmt.Sprintf("/api/events?from=%d&to=%d&limit=50", base-1000, base+200_000), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("list events: %d %v", res.StatusCode, body)
	}
	got := map[string]map[string]any{}
	for _, raw := range body["events"].([]any) {
		ev := raw.(map[string]any)
		got[fmt.Sprintf("%.0f", ev["id"].(float64))] = ev
	}
	check := func(id, wantStatus string, wantCovered float64, wantClip string) {
		t.Helper()
		ev, ok := got[id]
		if !ok {
			t.Fatalf("event %s missing from response: %v", id, got)
		}
		if ev["raw_status"] != wantStatus {
			t.Fatalf("event %s raw_status = %v, want %s (%v)", id, ev["raw_status"], wantStatus, ev)
		}
		if covered, _ := ev["raw_coverage_ms"].(float64); covered != wantCovered {
			t.Fatalf("event %s raw_coverage_ms = %v, want %v", id, ev["raw_coverage_ms"], wantCovered)
		}
		if ev["clip_state"] != wantClip {
			t.Fatalf("event %s clip_state = %v, want %s", id, ev["clip_state"], wantClip)
		}
	}
	check(fullID, "full", 5000, "ready")
	check(partialID, "partial", 5000, "missing")
	check(noneID, "none", 0, "none")

	// Single-event detail annotates the same way (detail is not a second source
	// of truth that could disagree with the list).
	res, detail := h.do(t, http.MethodGet, "/api/events/"+fullID, token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("event detail: %d %v", res.StatusCode, detail)
	}
	if detail["raw_status"] != "full" || detail["clip_state"] != "ready" {
		t.Fatalf("detail media fields disagree: %v", detail)
	}
}

// A target event carries the media window its applied policy required:
// first-seen minus pre-roll through last-confirm plus post-roll. Coverage is
// judged against that window, and the gaps are reported (KJ-R38-006).
func TestEventPolicyWindowCoverage(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.Storage.RecordingsDir = dir })
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()

	writeFile := func(name string, size int) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	segA := writeFile("seg-a.mp4", 100)
	segB := writeFile("seg-b.mp4", 100)
	base := time.Now().UnixMilli() - 60_000
	for _, s := range []struct {
		path     string
		from, to int64
	}{
		{segA, base, base + 10_000},
		{segB, base + 12_000, base + 20_000},
	} {
		if _, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: s.path, StartMS: s.from, EndMS: s.to,
			Bytes: 1 << 20, Codec: "h264", Width: 1280, Height: 720, Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Required window: firstSeen-5s = base-2s .. lastConfirm+10s = base+18s.
	// Segments cover base..base+10s and base+12s..base+20s: one 2s gap.
	gapID, err := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "person",
		StartMS: base - 2_000, EndMS: base + 16_000,
		FirstSeenMS: base + 3_000, ConfirmMS: base + 4_000, LastConfirmMS: base + 8_000,
		PolicyPreMS: 5_000, PolicyPostMS: 10_000, PolicyMode: "ai_targets", PolicyRev: 1,
		Detections: "[]",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Required window base+1s..base+9s sits fully inside segment A.
	fullID, err := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "vehicle",
		StartMS: base + 2_000, EndMS: base + 8_000,
		FirstSeenMS: base + 6_000, ConfirmMS: base + 6_500, LastConfirmMS: base + 7_000,
		PolicyPreMS: 5_000, PolicyPostMS: 2_000, PolicyMode: "ai_targets", PolicyRev: 1,
		Detections: "[]",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Historical AI event: no policy metadata → unknown window, not a guess.
	histID, err := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "person",
		StartMS: base + 5_000, EndMS: base + 9_000, Detections: "[]",
	})
	if err != nil {
		t.Fatal(err)
	}

	res, body := h.do(t, http.MethodGet,
		fmt.Sprintf("/api/events?from=%d&to=%d&limit=50", base-10_000, base+60_000), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("list events: %d %v", res.StatusCode, body)
	}
	got := map[string]map[string]any{}
	for _, raw := range body["events"].([]any) {
		ev := raw.(map[string]any)
		got[fmt.Sprintf("%.0f", ev["id"].(float64))] = ev
	}

	gap := got[fmt.Sprintf("%d", gapID)]
	cov, _ := gap["coverage"].(map[string]any)
	if cov == nil {
		t.Fatalf("gap event has no coverage: %v", gap)
	}
	if cov["status"] != "partial" {
		t.Fatalf("gap coverage status = %v, want partial", cov["status"])
	}
	if cov["required_from_ms"].(float64) != float64(base-2_000) ||
		cov["required_to_ms"].(float64) != float64(base+18_000) {
		t.Fatalf("required window = %v..%v", cov["required_from_ms"], cov["required_to_ms"])
	}
	if cov["covered_ms"].(float64) != 16_000 || cov["required_ms"].(float64) != 20_000 {
		t.Fatalf("covered/required = %v/%v, want 16000/20000", cov["covered_ms"], cov["required_ms"])
	}
	if cov["policy_pre_ms"].(float64) != 5_000 || cov["policy_post_ms"].(float64) != 10_000 {
		t.Fatalf("policy pre/post = %v/%v", cov["policy_pre_ms"], cov["policy_post_ms"])
	}
	if cov["segments"].(float64) != 2 {
		t.Fatalf("segments = %v, want 2", cov["segments"])
	}
	missing, _ := cov["missing"].([]any)
	// Two gaps: the head before segment A starts and the hole between A and B.
	if len(missing) != 2 {
		t.Fatalf("missing = %v, want two gaps", cov["missing"])
	}
	g0 := missing[0].([]any)
	if g0[0].(float64) != float64(base-2_000) || g0[1].(float64) != float64(base) {
		t.Fatalf("head gap = %v..%v, want base-2s..base", g0[0], g0[1])
	}
	g1 := missing[1].([]any)
	if g1[0].(float64) != float64(base+10_000) || g1[1].(float64) != float64(base+12_000) {
		t.Fatalf("gap = %v..%v, want base+10s..base+12s", g1[0], g1[1])
	}

	full := got[fmt.Sprintf("%d", fullID)]
	fcov, _ := full["coverage"].(map[string]any)
	if fcov == nil || fcov["status"] != "full" {
		t.Fatalf("full coverage = %v", full["coverage"])
	}
	if ms, _ := fcov["missing"].([]any); len(ms) != 0 {
		t.Fatalf("full event has gaps: %v", ms)
	}
	if fcov["covered_ms"].(float64) != fcov["required_ms"].(float64) {
		t.Fatalf("full coverage numbers disagree: %v", fcov)
	}

	hist := got[fmt.Sprintf("%d", histID)]
	hcov, _ := hist["coverage"].(map[string]any)
	if hcov == nil || hcov["status"] != "unknown" || hcov["historical"] != true {
		t.Fatalf("historical coverage = %v", hist["coverage"])
	}
}

// The coverage payload must expose where the earliest saved pre-roll actually
// starts (available_spans / first_available_ms), truncate long gap lists
// explicitly, and never call a gap "pending" when the open segment started
// after the gap already ended (KJ-R40-002).
func TestEventCoverageSpansAndTruncation(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.Storage.RecordingsDir = dir })
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	writeFile := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, 64), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := time.Now().UnixMilli() - 10*60_000
	mustSeg := func(name string, from, to int64) {
		t.Helper()
		if _, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: writeFile(name), StartMS: from, EndMS: to,
			Bytes: 1 << 20, Codec: "h264", Width: 1280, Height: 720, Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	mustSeg("a.mp4", base, base+10_000)
	mustSeg("b.mp4", base+12_000, base+20_000)

	// Required window base-2s..base+18s → spans base..base+10s, base+12s..base+18s.
	id, err := h.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "person",
		StartMS: base - 2_000, EndMS: base + 16_000,
		FirstSeenMS: base + 3_000, ConfirmMS: base + 4_000, LastConfirmMS: base + 8_000,
		PolicyPreMS: 5_000, PolicyPostMS: 10_000, PolicyMode: "ai_targets", PolicyRev: 1,
		Detections: "[]",
	})
	if err != nil {
		t.Fatal(err)
	}
	res, body := h.do(t, http.MethodGet,
		fmt.Sprintf("/api/events?from=%d&to=%d&limit=20", base-10_000, base+60_000), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("list events: %d %v", res.StatusCode, body)
	}
	var cov map[string]any
	for _, raw := range body["events"].([]any) {
		ev := raw.(map[string]any)
		if fmt.Sprintf("%.0f", ev["id"].(float64)) == fmt.Sprintf("%d", id) {
			cov, _ = ev["coverage"].(map[string]any)
		}
	}
	if cov == nil {
		t.Fatal("event has no coverage")
	}
	if cov["first_available_ms"].(float64) != float64(base) {
		t.Fatalf("first_available_ms = %v, want base (%d)", cov["first_available_ms"], base)
	}
	spans, _ := cov["available_spans"].([]any)
	if len(spans) != 2 {
		t.Fatalf("available_spans = %v, want 2 spans", cov["available_spans"])
	}
	s0 := spans[0].([]any)
	s1 := spans[1].([]any)
	if s0[0].(float64) != float64(base) || s0[1].(float64) != float64(base+10_000) ||
		s1[0].(float64) != float64(base+12_000) || s1[1].(float64) != float64(base+18_000) {
		t.Fatalf("spans = %v", cov["available_spans"])
	}
	if cov["missing_truncated"] != false {
		t.Fatalf("missing_truncated = %v, want false", cov["missing_truncated"])
	}
	if cov["status"] != "partial" {
		t.Fatalf("status = %v, want partial", cov["status"])
	}

	// Many holes: 10 disjoint 1s segments → 11 gaps, reported as truncated.
	h2 := newHarnessCfg(t, nil, func(c *config.Config) { c.Storage.RecordingsDir = dir })
	seedLens(t, h2)
	token2 := h2.login(t)
	b2 := time.Now().UnixMilli() - 5*60_000
	for i := 0; i < 10; i++ {
		from := b2 + int64(i)*4_000
		if _, err := h2.st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: writeFile(fmt.Sprintf("c%d.mp4", i)), StartMS: from, EndMS: from + 1_000,
			Bytes: 1 << 20, Codec: "h264", Width: 1280, Height: 720, Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	id2, err := h2.st.InsertEvent(ctx, store.Event{
		LensID: "cam1#1", Type: "person",
		StartMS: b2 - 2_000, EndMS: b2 + 45_000,
		FirstSeenMS: b2 + 3_000, ConfirmMS: b2 + 3_500, LastConfirmMS: b2 + 35_000,
		PolicyPreMS: 5_000, PolicyPostMS: 10_000, PolicyMode: "ai_targets", PolicyRev: 1,
		Detections: "[]",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, body2 := h2.do(t, http.MethodGet,
		fmt.Sprintf("/api/events?from=%d&to=%d&limit=20", b2-10_000, b2+80_000), token2, nil)
	var cov2 map[string]any
	for _, raw := range body2["events"].([]any) {
		ev := raw.(map[string]any)
		if fmt.Sprintf("%.0f", ev["id"].(float64)) == fmt.Sprintf("%d", id2) {
			cov2, _ = ev["coverage"].(map[string]any)
		}
	}
	if cov2 == nil {
		t.Fatal("second event has no coverage")
	}
	ms, _ := cov2["missing"].([]any)
	if len(ms) != 8 || cov2["missing_truncated"] != true {
		t.Fatalf("missing len=%d truncated=%v, want 8/true", len(ms), cov2["missing_truncated"])
	}
}

func TestClipStateLifecycleMapping(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.mp4")
	if err := os.WriteFile(good, []byte("clip-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		ev   store.Event
		want string
	}{
		{"ready file exists", store.Event{ClipStatus: "ready", ClipPath: good}, "ready"},
		{"ready file missing", store.Event{ClipStatus: "ready", ClipPath: filepath.Join(dir, "gone.mp4")}, "missing"},
		{"ready empty path", store.Event{ClipStatus: "ready"}, "missing"},
		{"partial file exists", store.Event{ClipStatus: "partial", ClipPath: good}, "partial"},
		{"pending", store.Event{ClipStatus: "pending"}, "pending"},
		{"processing", store.Event{ClipStatus: "processing"}, "pending"},
		{"failed", store.Event{ClipStatus: "failed"}, "failed"},
		{"recoverable", store.Event{ClipStatus: "recoverable"}, "failed"},
		{"unavailable", store.Event{ClipStatus: "unavailable"}, "unavailable"},
		{"blocked", store.Event{ClipStatus: "blocked"}, "blocked"},
		{"legacy no clip", store.Event{}, "none"},
		{"legacy good file", store.Event{ClipPath: good}, "ready"},
		{"legacy bad file", store.Event{ClipPath: filepath.Join(dir, "gone2.mp4")}, "missing"},
	}
	for _, c := range cases {
		if got := clipStateOf(c.ev); got != c.want {
			t.Errorf("%s: clipStateOf = %q, want %q", c.name, got, c.want)
		}
	}
}

// One list page can span several segments over hours. The per-lens query range
// must union every event on the page (KJ-R54 regression): previously the last
// event's window overwrote the map entry and every other event read as "none".
func TestEventListCoverageRangeUnionsAllEvents(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.Storage.RecordingsDir = dir })
	seedLens(t, h)
	token := h.login(t)
	ctx := context.Background()
	write := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, 64), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := time.Now().UnixMilli() - 10*60_000
	for _, seg := range []struct {
		name     string
		from, to int64
	}{{"a.mp4", base, base + 60_000}, {"b.mp4", base + 120_000, base + 180_000}} {
		if _, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: "cam1#1", Path: write(seg.name), StartMS: seg.from, EndMS: seg.to,
			Bytes: 1 << 20, Codec: "h264", Width: 1280, Height: 720, Closed: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	oldID, err := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", StartMS: base + 10_000, EndMS: base + 20_000})
	if err != nil {
		t.Fatal(err)
	}
	newID, err := h.st.InsertEvent(ctx, store.Event{LensID: "cam1#1", Type: "motion", StartMS: base + 130_000, EndMS: base + 140_000})
	if err != nil {
		t.Fatal(err)
	}
	res, body := h.do(t, http.MethodGet, fmt.Sprintf("/api/events?from=%d&to=%d&limit=50", base-1000, base+200_000), token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("list events: %d %v", res.StatusCode, body)
	}
	got := map[int64]string{}
	for _, raw := range body["events"].([]any) {
		ev := raw.(map[string]any)
		got[int64(ev["id"].(float64))] = ev["raw_status"].(string)
	}
	if got[oldID] != "full" || got[newID] != "full" {
		t.Fatalf("raw_status = %v, want both full (old=%d new=%d)", got, oldID, newID)
	}
}

// KJ-R64-007: raw_media_state/raw_reason_code are a typed decision written by
// rawMediaContract to both the coverage block and the event top level, so a
// reader that only sees the list row still gets a real answer.
func TestRawMediaContractMirrorsTopLevel(t *testing.T) {
	now := time.Now().UnixMilli()
	cases := []struct {
		name       string
		ev         store.Event
		em         covinput.EventMedia
		wantState  string
		wantReason string
	}{
		{"full", store.Event{RawStatus: "full", RecordIntent: "target", EndMS: now}, covinput.EventMedia{}, "available", "ok"},
		{"partial", store.Event{RawStatus: "partial", RecordIntent: "target", EndMS: now}, covinput.EventMedia{}, "partial", "partial"},
		{"pending", store.Event{RawStatus: "pending", RecordIntent: "target", EndMS: now}, covinput.EventMedia{}, "writing", "writing"},
		{"blocked", store.Event{RawStatus: "none", RecordIntent: "none", EndMS: now}, covinput.EventMedia{}, "blocked", "record_disabled"},
		{"legacy unknown", store.Event{RawStatus: "none", EndMS: now}, covinput.EventMedia{}, "unknown", "unknown"},
		{"file missing", store.Event{RawStatus: "none", RecordIntent: "target", EndMS: now}, covinput.EventMedia{Eligibility: covinput.Eligibility{Total: 2, Readable: 0}}, "missing", "file_missing"},
		{"no overlap", store.Event{RawStatus: "none", RecordIntent: "target", EndMS: now}, covinput.EventMedia{Eligibility: covinput.Eligibility{Total: 2, Readable: 1}}, "missing", "no_overlap"},
		{"not recorded", store.Event{RawStatus: "none", RecordIntent: "target", EndMS: now}, covinput.EventMedia{}, "missing", "not_recorded"},
		{"query failed", store.Event{RawStatus: "unknown", RecordIntent: "target", EndMS: now}, covinput.EventMedia{LensErr: true}, "unknown", "query_failed"},
	}
	for _, tc := range cases {
		e := tc.ev
		rawMediaContract(&e, tc.em, now, 30)
		if e.RawMediaState != tc.wantState || e.RawReasonCode != tc.wantReason {
			t.Fatalf("%s: top level state=%q reason=%q, want %q/%q", tc.name, e.RawMediaState, e.RawReasonCode, tc.wantState, tc.wantReason)
		}
		if e.Coverage == nil || e.Coverage.RawMediaState != tc.wantState || e.Coverage.RawReasonCode != tc.wantReason {
			t.Fatalf("%s: coverage state=%+v, want %q/%q", tc.name, e.Coverage, tc.wantState, tc.wantReason)
		}
	}
}

// A coverage gap that overlaps a recorded camera_offline alert window is
// explained as an outage instead of an unexplained pre-roll loss. Gaps outside
// the window and other cameras' gaps keep their original reason.
func TestOutageGapExplainsCameraOffline(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	first := now - 3600_000
	last := now - 60_000
	if _, _, err := h.st.RaiseAlert(ctx, store.Alert{Kind: runtime.AlertCameraOffline, Subject: "cam1", Detail: "offline", FirstMS: first, LastMS: last, Count: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.st.ResolveAlert(ctx, runtime.AlertCameraOffline, "cam1", last+3000); err != nil {
		t.Fatal(err)
	}
	events := []store.Event{
		{LensID: "cam1#1", Coverage: &store.EventCoverage{Gaps: []store.CoverageGap{
			{From: first + 1000, To: first + 5000, Kind: "unrecoverable", Reason: "pre_roll_missing"},
			{From: last + 600_000, To: last + 605_000, Kind: "unrecoverable", Reason: "pre_roll_missing"},
		}}},
		{LensID: "cam2#1", Coverage: &store.EventCoverage{Gaps: []store.CoverageGap{
			{From: first + 1000, To: first + 5000, Kind: "unrecoverable", Reason: "pre_roll_missing"},
		}}},
	}
	s := &Server{d: Deps{Store: h.st}}
	s.annotateOutageGaps(ctx, events)
	if g := events[0].Coverage.Gaps[0]; g.Reason != "camera_offline" {
		t.Fatalf("gap inside outage = %q, want camera_offline", g.Reason)
	}
	if g := events[0].Coverage.Gaps[1]; g.Reason != "pre_roll_missing" {
		t.Fatalf("gap after outage = %q, want pre_roll_missing", g.Reason)
	}
	if g := events[1].Coverage.Gaps[0]; g.Reason != "pre_roll_missing" {
		t.Fatalf("other camera gap = %q, want pre_roll_missing", g.Reason)
	}
}
