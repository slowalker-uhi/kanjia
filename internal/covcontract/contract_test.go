package covcontract

import (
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
		if len(f) != 17 {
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
		check("spans", fmtIntervals(got.Spans), f[11])
		check("missing", fmtMissing(got.Missing), f[12])
		check("pending", strconv.FormatInt(got.PendingTailMS, 10), f[13])
		check("unrecoverable", strconv.FormatInt(got.UnrecoverableMS, 10), f[14])
		check("preMissing", strconv.FormatInt(got.PreMissingMS, 10), f[15])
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
