package covcontract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func parseIntervals(t *testing.T, s string) []Interval {
	t.Helper()
	if s == "" || s == "-" {
		return nil
	}
	var out []Interval
	for _, part := range strings.Split(s, ";") {
		ab := strings.SplitN(part, ":", 2)
		if len(ab) != 2 {
			t.Fatalf("bad interval %q", part)
		}
		a, err1 := strconv.ParseInt(ab[0], 10, 64)
		b, err2 := strconv.ParseInt(ab[1], 10, 64)
		if err1 != nil || err2 != nil {
			t.Fatalf("bad interval bounds %q", part)
		}
		out = append(out, Interval{From: a, To: b})
	}
	return out
}

func fmtIntervals(iv []Interval) string {
	if len(iv) == 0 {
		return "-"
	}
	parts := make([]string, len(iv))
	for i, s := range iv {
		parts[i] = strconv.FormatInt(s.From, 10) + ":" + strconv.FormatInt(s.To, 10)
	}
	return strings.Join(parts, ";")
}

func fmtMissing(ms [][2]int64) string {
	if len(ms) == 0 {
		return "-"
	}
	parts := make([]string, len(ms))
	for i, s := range ms {
		parts[i] = strconv.FormatInt(s[0], 10) + ":" + strconv.FormatInt(s[1], 10)
	}
	return strings.Join(parts, ";")
}

// TestSharedGoldenFixtures runs the exact TSV cases also consumed by the Rust
// timeline module and the Python deploy guard. All three implementations must
// agree on every row; sharing one fixture file is the contract (KJ-R54-002).
func TestSharedGoldenFixtures(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "coverage", "cases.tsv")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	rows := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	if len(rows) < 2 {
		t.Fatalf("fixtures empty")
	}
	for _, line := range rows[1:] {
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 19 {
			t.Fatalf("bad fixture row (%d cols): %q", len(f), line)
		}
		name := f[0]
		num := func(i int) int64 {
			v, err := strconv.ParseInt(f[i], 10, 64)
			if err != nil {
				t.Fatalf("%s: bad number %q", name, f[i])
			}
			return v
		}
		in := Input{
			RequiredFromMS:  num(1),
			RequiredToMS:    num(2),
			NowMS:           num(3),
			PreMS:           num(4),
			OpenStartMS:     num(5),
			OpenLastVideoMS: num(6),
			OpenFresh:       f[7] == "1",
			Segments:        parseIntervals(t, f[8]),
		}
		got := Compute(in)
		check := func(label, got, want string) {
			if got != want {
				t.Errorf("%s: %s = %s, want %s", name, label, got, want)
			}
		}
		check("status", got.Status, f[9])
		check("covered", strconv.FormatInt(got.CoveredMS, 10), f[10])
		check("spans", fmtMissing(got.Spans), f[11])
		check("missing", fmtMissing(got.Missing), f[12])
		check("pending", strconv.FormatInt(got.PendingTailMS, 10), f[13])
		check("unrecoverable", strconv.FormatInt(got.UnrecoverableMS, 10), f[14])
		check("preMissing", strconv.FormatInt(got.PreMissingMS, 10), f[15])
		check("prePending", strconv.FormatInt(got.PrePendingMS, 10), f[17])
		check("preState", got.PreState, f[18])
		ok := "0"
		if got.PreOK {
			ok = "1"
		}
		check("preOK", ok, f[16])
	}
}

func TestPendingTailNeverHidesPrefixGap(t *testing.T) {
	got := Compute(Input{RequiredFromMS: 0, RequiredToMS: 10000, NowMS: 11000, PreMS: 5000,
		OpenStartMS: 6000, OpenLastVideoMS: 9500, OpenFresh: true,
		Segments: []Interval{{From: 6000, To: 8000}}})
	if got.Status != "partial" || got.PendingTailMS != 2000 || got.UnrecoverableMS != 6000 {
		t.Fatalf("result = %+v", got)
	}
	if len(got.Gaps) != 2 || got.Gaps[0].Kind != "unrecoverable" || got.Gaps[1].Kind != "pending" {
		t.Fatalf("gaps = %+v", got.Gaps)
	}
	if got.Gaps[0].Reason != "pre_roll_missing" || got.Gaps[1].Reason != "writing_tail" {
		t.Fatalf("gap reasons = %+v", got.Gaps)
	}
}

func TestDuplicateSegmentsDoNotDoubleCount(t *testing.T) {
	got := Compute(Input{RequiredFromMS: 0, RequiredToMS: 10000, PreMS: 1000,
		Segments: []Interval{{0, 6000}, {0, 6000}, {5000, 10000}}})
	if got.CoveredMS != 10000 || got.Status != "full" || len(got.Missing) != 0 {
		t.Fatalf("result = %+v", got)
	}
}

// KJ-R55-003: aggregate totals must be computed over ALL gaps, not only the
// bounded details slice. 30 covered 10ms pieces separated by 10ms gaps inside
// a 700ms required window: covered 300, unrecoverable 400, pre_missing 400.
func TestManyGapsAggregateTotals(t *testing.T) {
	var segs []Interval
	for i := 0; i < 30; i++ {
		from := int64(i * 20)
		segs = append(segs, Interval{From: from, To: from + 10})
	}
	got := Compute(Input{RequiredFromMS: 0, RequiredToMS: 700, NowMS: 1000, PreMS: 700, Segments: segs})
	if got.RequiredMS != 700 || got.CoveredMS != 300 || got.UnrecoverableMS != 400 || got.PreMissingMS != 400 {
		t.Fatalf("totals = %+v", got)
	}
	if got.PendingTailMS != 0 || got.PreOK || got.Status != "partial" {
		t.Fatalf("flags = %+v", got)
	}
	if !got.MissingTruncated || !got.GapDetailsTrunc || len(got.Gaps) != MaxGapDetails || len(got.Missing) != MaxMissing {
		t.Fatalf("detail caps = %+v", got)
	}
	if got.CoveredMS+got.UnrecoverableMS+got.PendingTailMS != got.RequiredMS {
		t.Fatalf("invariant broken: %+v", got)
	}
}

// Spans must serialize as JSON pairs [[from,to],...] to match the Rust and
// Python implementations (KJ-R56-003: Go used to emit {"from","to"} objects).
func TestSpansMarshalAsPairs(t *testing.T) {
	got := Compute(Input{RequiredFromMS: 0, RequiredToMS: 1000, PreMS: 0,
		Segments: []Interval{{From: 0, To: 400}, {From: 600, To: 1000}}})
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	spans, ok := m["spans"].([]any)
	if !ok || len(spans) != 2 {
		t.Fatalf("spans = %#v, want 2 pairs", m["spans"])
	}
	pair, ok := spans[0].([]any)
	if !ok || len(pair) != 2 {
		t.Fatalf("span[0] = %#v, want [from,to] pair", spans[0])
	}
	// Empty collections must marshal as [] rather than null so the Go output
	// matches Python/Rust exactly (KJ-R56-003).
	empty := Compute(Input{RequiredFromMS: 0, RequiredToMS: 1000, PreMS: 0,
		Segments: []Interval{{From: 0, To: 1000}}})
	rawEmpty, err := json.Marshal(empty)
	if err != nil {
		t.Fatalf("marshal empty: %v", err)
	}
	s := string(rawEmpty)
	if !strings.Contains(s, `"missing":[]`) || !strings.Contains(s, `"gaps":[]`) {
		t.Fatalf("empty collections must be []: %s", s)
	}
}

// A pending tail that is the 17th gap must still be counted in totals.
func TestPendingTailBeyondGapDetailsStillCounted(t *testing.T) {
	var segs []Interval
	t0 := int64(0)
	for i := 0; i < 17; i++ {
		segs = append(segs, Interval{From: t0, To: t0 + 10})
		t0 += 20
	}
	// Last closed segment ends at 330; tail gap [330, 830) is pending.
	got := Compute(Input{RequiredFromMS: 0, RequiredToMS: 830, NowMS: 1000, PreMS: 0,
		OpenStartMS: 330, OpenLastVideoMS: 400, OpenFresh: true, Segments: segs})
	if got.PendingTailMS != 500 || got.UnrecoverableMS != 16*10 || got.CoveredMS != 170 {
		t.Fatalf("totals = %+v", got)
	}
	if got.Status != "partial" || !got.GapDetailsTrunc {
		t.Fatalf("flags = %+v", got)
	}
	if got.CoveredMS+got.UnrecoverableMS+got.PendingTailMS != got.RequiredMS {
		t.Fatalf("invariant broken: %+v", got)
	}
}
