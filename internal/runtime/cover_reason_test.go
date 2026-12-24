package runtime

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Round 64 (KJ-R64-006): the cover decision is ONE discrete contract shared by
// the Go reference implementation and the Rust cover-score helper
// (cover_score_protocol=3). These tests pin the integer thresholds at their
// boundaries, the abstain reasons, the all-or-nothing batch adoption and the
// whole-batch fallback reasons.
func TestCoverDecisionThresholds(t *testing.T) {
	type want struct {
		ok       bool
		changed  int
		region   int
		score    int
		present  string
		reason   string
		quality  string
		eligible bool
		abstain  string
	}
	cases := []struct {
		name    string
		changed int
		region  int
		cells   int
		present string
		haveRef bool
		want    want
	}{
		{"changed exactly 10 thousandths is eligible", 1, 1, 100, "current", true,
			want{true, 10, 10, 1140, "current", "localized_current", "motion_nearby", true, ""}},
		{"changed 9 thousandths abstains even with high score", 1, 1, 110, "current", true,
			want{true, 9, 9, 1127, "current", "localized_current", "unverified", false, "low_change"}},
		{"region exactly 5 thousandths is eligible", 2, 1, 200, "current", true,
			want{true, 10, 5, 1090, "current", "localized_current", "motion_nearby", true, ""}},
		{"region 4 thousandths abstains", 3, 1, 250, "current", true,
			want{false, 12, 4, 1088, "current", "localized_current", "unverified", false, "low_region"}},
		{"previous frame is never eligible", 10, 5, 100, "previous", true,
			want{true, 100, 50, 0, "previous", "localized_previous", "unverified", false, "previous_frame"}},
		{"uncertain present is never eligible", 10, 5, 100, "uncertain", true,
			want{true, 100, 50, 900, "uncertain", "uncertain", "unverified", false, "uncertain_present"}},
		{"no reference never fabricates a score", 100, 100, 100, "current", false,
			want{false, 0, 0, 0, "uncertain", "no_reference", "unverified", false, "no_reference"}},
		{"global change is environment change", 51, 10, 100, "current", true,
			want{false, 510, 100, 0, "uncertain", "global_change", "unverified", false, "environment_change"}},
		{"no change is no evidence", 0, 0, 100, "current", true,
			want{false, 0, 0, 0, "uncertain", "no_change", "unverified", false, "no_change"}},
		{"changed beyond cells is invalid", 101, 1, 100, "current", true,
			want{false, 0, 0, 0, "uncertain", "invalid_grid", "unverified", false, "invalid_grid"}},
		{"region beyond changed is invalid", 10, 11, 100, "current", true,
			want{false, 0, 0, 0, "uncertain", "invalid_grid", "unverified", false, "invalid_grid"}},
		{"zero cells is invalid", 0, 0, 0, "current", true,
			want{false, 0, 0, 0, "uncertain", "invalid_grid", "unverified", false, "invalid_grid"}},
		{"unknown present is treated as uncertain", 10, 5, 100, "bogus", true,
			want{true, 100, 50, 900, "uncertain", "uncertain", "unverified", false, "uncertain_present"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := coverDecisionOf(tc.changed, tc.region, tc.cells, tc.present, tc.haveRef)
			if d.OK != tc.want.ok || d.ChangedThousandths != tc.want.changed ||
				d.RegionThousandths != tc.want.region || d.ScoreHundredths != tc.want.score ||
				d.Present != tc.want.present || d.Reason != tc.want.reason ||
				d.Quality != tc.want.quality || d.Eligible != tc.want.eligible ||
				d.Abstain != tc.want.abstain {
				t.Fatalf("coverDecisionOf(%d,%d,%d,%q,%v) = %+v, want %+v",
					tc.changed, tc.region, tc.cells, tc.present, tc.haveRef, d, tc.want)
			}
		})
	}
}

// coverScoreHundredths must clamp at zero for a previous-frame departure and
// must never score a global change.
func TestCoverScoreHundredthsClamps(t *testing.T) {
	if got := coverScoreHundredths(1, 1, 1000, "previous"); got != 0 {
		t.Fatalf("previous clamp = %d, want 0", got)
	}
	if got := coverScoreHundredths(51, 10, 100, "current"); got != 0 {
		t.Fatalf("global change score = %d, want 0", got)
	}
	if got := coverScoreHundredths(0, 0, 100, "current"); got != 0 {
		t.Fatalf("no change score = %d, want 0", got)
	}
	if got := coverScoreHundredths(10, 5, 100, "current"); got != 1900 {
		t.Fatalf("current score = %d, want 1900", got)
	}
}

// coverPresentOf is the exact integer contrast comparison: appearance ->
// current, departure -> previous, equal contrast -> uncertain.
func TestCoverPresentOf(t *testing.T) {
	if got := coverPresentOf(220, 80, 80*63, 80*63, 1, 63); got != "current" {
		t.Fatalf("appearance = %q, want current", got)
	}
	if got := coverPresentOf(80, 220, 80*63, 80*63, 1, 63); got != "previous" {
		t.Fatalf("departure = %q, want previous", got)
	}
	// Inside 110/50 vs outside 80: |in_cur - 80| == |in_prev - 80| = 30.
	if got := coverPresentOf(220, 100, 80*62, 80*62, 2, 62); got != "uncertain" {
		t.Fatalf("contrast tie = %q, want uncertain", got)
	}
	if got := coverPresentOf(0, 0, 0, 0, 0, 10); got != "uncertain" {
		t.Fatalf("empty region = %q, want uncertain", got)
	}
}

// coverTestGrids: 32x24 grid, background 80, object block 220 at x 10..18 /
// y 10..16 (48 of 768 cells).
func coverTestGrids() (int, int, []int, []int) {
	const cols, rows = 32, 24
	bg := make([]int, cols*rows)
	for i := range bg {
		bg[i] = 80
	}
	obj := append([]int(nil), bg...)
	for y := 10; y < 16; y++ {
		for x := 10; x < 18; x++ {
			obj[y*cols+x] = 220
		}
	}
	return cols, rows, obj, bg
}

func TestCoverDecisionForGrid(t *testing.T) {
	cols, rows, obj, bg := coverTestGrids()
	appear := coverDecisionForGrid(obj, bg, cols, rows)
	if !appear.OK || !appear.Eligible || appear.Present != "current" || appear.Reason != "localized_current" {
		t.Fatalf("appearance decision = %+v", appear)
	}
	if appear.ChangedThousandths != 62 || appear.RegionThousandths != 62 || appear.ScoreHundredths != 1875 {
		t.Fatalf("appearance quantized = %+v", appear)
	}
	if want := coverDecisionOf(48, 48, 768, "current", true); appear != want {
		t.Fatalf("grid decision %+v != rule decision %+v", appear, want)
	}
	depart := coverDecisionForGrid(bg, obj, cols, rows)
	if depart.Present != "previous" || depart.Eligible || depart.Abstain != "previous_frame" || depart.ScoreHundredths != 0 {
		t.Fatalf("departure decision = %+v", depart)
	}
	if same := coverDecisionForGrid(bg, bg, cols, rows); same.Reason != "no_change" || same.Eligible {
		t.Fatalf("static decision = %+v", same)
	}
	if noref := coverDecisionForGrid(obj, nil, cols, rows); noref.Reason != "no_reference" || noref.Eligible || noref.ScoreHundredths != 0 {
		t.Fatalf("no-reference decision = %+v", noref)
	}
	if bad := coverDecisionForGrid(obj, bg, 1, rows); bad.Reason != "invalid_grid" || bad.Eligible {
		t.Fatalf("invalid grid decision = %+v", bad)
	}
	if short := coverDecisionForGrid(obj[:10], bg, cols, rows); short.Reason != "invalid_grid" {
		t.Fatalf("short grid decision = %+v", short)
	}
}

// coverScoreOutOfRows builds the helper answer that must be adopted for a
// batch: the same decision Go computed, plus the first-best recommendation.
func coverScoreOutOfRows(rows []coverEvidenceRow) coverScoreOut {
	out := coverScoreOut{Protocol: 1, CoverScoreProtocol: coverScoreProtocol}
	for i := range rows {
		d := rows[i].decision
		out.Results = append(out.Results, coverScoreResult{
			ID: int64(i + 1), OK: d.OK,
			ChangedRatio:       float64(d.ChangedThousandths) / 1000,
			RegionRatio:        float64(d.RegionThousandths) / 1000,
			Present:            d.Present,
			Score:              float64(d.ScoreHundredths) / 100,
			Reason:             d.Reason,
			ChangedThousandths: d.ChangedThousandths,
			RegionThousandths:  d.RegionThousandths,
			ScoreHundredths:    d.ScoreHundredths,
			Quality:            d.Quality,
			Eligible:           d.Eligible,
			Abstain:            d.Abstain,
		})
	}
	if idx := coverBestRow(rows); idx >= 0 {
		out.Recommended = int64(idx + 1)
	}
	return out
}

func coverTestRows() []coverEvidenceRow {
	cols, rows, obj, bg := coverTestGrids()
	appear := coverEvidenceRow{decision: coverDecisionForGrid(obj, bg, cols, rows), cols: cols, rows: rows}
	depart := coverEvidenceRow{decision: coverDecisionForGrid(bg, obj, cols, rows), cols: cols, rows: rows}
	noref := coverEvidenceRow{decision: coverDecisionForGrid(obj, nil, cols, rows), cols: cols, rows: rows}
	return []coverEvidenceRow{appear, depart, noref}
}

func TestCoverAdoptBatch(t *testing.T) {
	rows := coverTestRows()
	good := coverScoreOutOfRows(rows)
	if good.Recommended != 1 {
		t.Fatalf("recommended = %d, want 1", good.Recommended)
	}
	if got := coverAdoptBatch(rows, good); got != "" {
		t.Fatalf("valid batch rejected: %q", got)
	}
	clone := func() coverScoreOut {
		c := good
		c.Results = append([]coverScoreResult(nil), good.Results...)
		return c
	}
	cases := []struct {
		name string
		want string
		edit func(*coverScoreOut)
	}{
		{"envelope protocol mismatch", "protocol", func(o *coverScoreOut) { o.Protocol = 2 }},
		{"cover score protocol mismatch", "protocol", func(o *coverScoreOut) { o.CoverScoreProtocol = 2 }},
		{"row count mismatch", "row_count", func(o *coverScoreOut) { o.Results = o.Results[:2] }},
		{"row id mismatch", "id", func(o *coverScoreOut) { o.Results[1].ID = 7 }},
		{"duplicate candidate id", "duplicate_id", func(o *coverScoreOut) { o.Results[1].ID = o.Results[0].ID }},
		{"decision mismatch", "decision", func(o *coverScoreOut) { o.Results[0].ScoreHundredths++ }},
		{"eligibility mismatch", "decision", func(o *coverScoreOut) { o.Results[0].Eligible = false }},
		{"abstain mismatch", "decision", func(o *coverScoreOut) { o.Results[1].Abstain = "low_score" }},
		{"quality mismatch", "decision", func(o *coverScoreOut) { o.Results[0].Quality = "unverified" }},
		{"float drifts from quantized value", "float", func(o *coverScoreOut) { o.Results[0].ChangedRatio += 0.01 }},
		{"score float drifts", "float", func(o *coverScoreOut) { o.Results[0].Score += 0.01 }},
		{"nan float", "float", func(o *coverScoreOut) { o.Results[0].RegionRatio = math.NaN() }},
		{"infinite float", "float", func(o *coverScoreOut) { o.Results[0].Score = math.Inf(1) }},
		{"recommended mismatch", "recommended", func(o *coverScoreOut) { o.Recommended = 3 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := clone()
			tc.edit(&o)
			if got := coverAdoptBatch(rows, o); got != tc.want {
				t.Fatalf("coverAdoptBatch = %q, want %q", got, tc.want)
			}
		})
	}
	// A batch with nothing eligible recommends 0 and is still adoptable.
	c3, r3, cur3, prev3 := coverTestGrids3()
	none := []coverEvidenceRow{{decision: coverDecisionForGrid(cur3, prev3, c3, r3)}}
	out := coverScoreOutOfRows(none)
	if out.Recommended != 0 {
		t.Fatalf("nothing eligible recommended = %d, want 0", out.Recommended)
	}
	if got := coverAdoptBatch(none, out); got != "" {
		t.Fatalf("non-eligible batch rejected: %q", got)
	}
}

// coverTestGrids3 is a grid whose only change is too small to be eligible.
func coverTestGrids3() (int, int, []int, []int) {
	const cols, rows = 32, 24
	prev := make([]int, cols*rows)
	for i := range prev {
		prev[i] = 80
	}
	cur := append([]int(nil), prev...)
	cur[0] = 220
	return cols, rows, cur, prev
}

func TestCoverBestCandidateTieAndEligibility(t *testing.T) {
	cands := []CoverCandidate{
		{Eligible: true, ScoreHundredths: 1500},
		{Eligible: true, ScoreHundredths: 1500},
		{Eligible: false, ScoreHundredths: 9000},
		{Eligible: true, ScoreHundredths: 1600},
	}
	if got := coverBestCandidate(cands); got != 3 {
		t.Fatalf("best = %d, want 3", got)
	}
	tie := []CoverCandidate{{Eligible: true, ScoreHundredths: 1500}, {Eligible: true, ScoreHundredths: 1500}}
	if got := coverBestCandidate(tie); got != 0 {
		t.Fatalf("tie best = %d, want 0 (first wins)", got)
	}
	if got := coverBestCandidate([]CoverCandidate{{ScoreHundredths: 9000}}); got != -1 {
		t.Fatalf("no eligible best = %d, want -1", got)
	}
	if got := coverBestCandidate(nil); got != -1 {
		t.Fatalf("empty best = %d, want -1", got)
	}
}

// coverTestHelper writes an executable fake helper script and returns its path.
func coverTestHelper(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "helper.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// Every helper failure mode is a classified whole-batch fallback, never a
// partial result and never a panic.
func TestRunCoverScoreHelperFallbackReasons(t *testing.T) {
	payload := []byte(`{"protocol":1,"candidates":[]}`)
	ok := `cat >/dev/null; printf '%s' '{"protocol":1,"cover_score_protocol":3,"results":[],"recommended":0}'`
	cases := []struct {
		name string
		body string
		want int
		why  string
	}{
		{"valid answer", ok, 0, ""},
		{"helper rejects input", "cat >/dev/null; exit 2", 0, "helper_rejected"},
		{"helper panics", "cat >/dev/null; exit 101", 0, "helper_panic"},
		{"helper fails", "cat >/dev/null; exit 1", 0, "helper_failed"},
		{"garbage output", "cat >/dev/null; echo not-json", 0, "invalid_output"},
		{"old protocol version", `cat >/dev/null; printf '%s' '{"protocol":1,"cover_score_protocol":2,"results":[],"recommended":0}'`, 0, "protocol_mismatch"},
		{"wrong envelope protocol", `cat >/dev/null; printf '%s' '{"protocol":2,"cover_score_protocol":3,"results":[],"recommended":0}'`, 0, "protocol_mismatch"},
		{"missing rows", ok, 1, "row_count"},
		{"oversized output", "cat >/dev/null; head -c 70000 /dev/zero | tr '\\0' 'x'", 0, "output_too_large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := coverTestHelper(t, tc.body)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			out, why := runCoverScoreHelper(ctx, bin, payload, tc.want)
			if why != tc.why {
				t.Fatalf("reason = %q, want %q (out=%+v)", why, tc.why, out)
			}
			if why == "" && (out.Protocol != 1 || out.CoverScoreProtocol != coverScoreProtocol) {
				t.Fatalf("accepted answer has wrong protocol: %+v", out)
			}
		})
	}
}

func TestRunCoverScoreHelperTimeoutAndCancel(t *testing.T) {
	bin := coverTestHelper(t, "cat >/dev/null; sleep 2")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, why := runCoverScoreHelper(ctx, bin, []byte(`{}`), 0); why != "timeout" {
		t.Fatalf("timeout reason = %q, want timeout", why)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, why := runCoverScoreHelper(canceled, bin, []byte(`{}`), 0); why != "canceled" {
		t.Fatalf("cancel reason = %q, want canceled", why)
	}
}

// A missing or untrusted helper path is helper_absent: the Go reference
// decision stands and the fallback is counted.
func TestRustCoverScoreHelperAbsent(t *testing.T) {
	r := &Runtime{}
	_, why := r.rustCoverScore(context.Background(), coverScoreBatch{Protocol: 1})
	if why != "helper_absent" {
		t.Fatalf("absent helper reason = %q, want helper_absent", why)
	}
	r.cfg.Storage.MediaCoreBin = "relative/kanjia-media-core"
	if _, why := r.rustCoverScore(context.Background(), coverScoreBatch{Protocol: 1}); why != "helper_absent" {
		t.Fatalf("relative helper reason = %q, want helper_absent", why)
	}
}

// The counters must show adopted / fallback / diverged, per-reason and
// per-abstain counts and helper latency.
func TestCoverScoreCountersRecord(t *testing.T) {
	before := coverScoreCounters.snapshot()
	rows := coverTestRows()
	coverScoreCounters.record(rows, "rust", "matched", "", 4*time.Millisecond)
	mid := coverScoreCounters.snapshot()
	if got, want := mid["adopted"].(int64)-before["adopted"].(int64), int64(1); got != want {
		t.Fatalf("adopted delta = %d, want %d", got, want)
	}
	if got := mid["fallback"].(int64) - before["fallback"].(int64); got != 0 {
		t.Fatalf("fallback delta = %d, want 0", got)
	}
	if got := mid["latency_samples"].(int64) - before["latency_samples"].(int64); got != 1 {
		t.Fatalf("latency samples delta = %d, want 1", got)
	}
	if got := mid["reasons"].(map[string]int64)["localized_current"] - before["reasons"].(map[string]int64)["localized_current"]; got != 1 {
		t.Fatalf("localized_current delta = %d, want 1", got)
	}
	if got := mid["abstains"].(map[string]int64)["no_reference"] - before["abstains"].(map[string]int64)["no_reference"]; got != 1 {
		t.Fatalf("no_reference abstain delta = %d, want 1", got)
	}
	coverScoreCounters.record(rows, "go", "diverged", "mismatch_decision", 0)
	after := coverScoreCounters.snapshot()
	if got := after["diverged"].(int64) - mid["diverged"].(int64); got != 1 {
		t.Fatalf("diverged delta = %d, want 1", got)
	}
	if got := after["fallback"].(int64) - mid["fallback"].(int64); got != 1 {
		t.Fatalf("fallback delta after divergence = %d, want 1", got)
	}
	if got := after["fallback_reasons"].(map[string]int64)["mismatch_decision"]; got != 1 {
		t.Fatalf("mismatch_decision count = %d, want 1", got)
	}
	if got := after["last_shadow"].(string); got != "diverged" {
		t.Fatalf("last_shadow = %q, want diverged", got)
	}
	if got := after["last_engine"].(string); got != "go" {
		t.Fatalf("last_engine = %q, want go", got)
	}
	if got := after["latency_samples"].(int64) - mid["latency_samples"].(int64); got != 0 {
		t.Fatalf("latency samples delta without helper = %d, want 0", got)
	}
	if _, ok := after["reasons"].(map[string]int64); !ok {
		t.Fatalf("reasons snapshot is not a copied map")
	}
}

// The stats snapshot must not expose the internal maps by reference.
func TestCoverScoreSnapshotIsACopy(t *testing.T) {
	snap := coverScoreCounters.snapshot()
	m := snap["reasons"].(map[string]int64)
	m["bogus"] = 1
	if _, ok := coverScoreCounters.snapshot()["reasons"].(map[string]int64)["bogus"]; ok {
		t.Fatalf("snapshot map aliases internal state")
	}
}
