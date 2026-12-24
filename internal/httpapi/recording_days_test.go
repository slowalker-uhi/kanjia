package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"kanjia/internal/store"
)

const rdDayMS = int64(24 * 3600 * 1000)

// rdLocalDay is 10:00 local time on the day offset days from today (negative
// = past). 10:00 keeps the fixture inside one local day and safely before now.
func rdLocalDay(offset int) time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d+offset, 10, 0, 0, 0, time.Local)
}

func rdDayName(offset int) string {
	return rdLocalDay(offset).Format("2006-01-02")
}

func rdInsert(t *testing.T, h *harness, lens string, start, end int64) {
	t.Helper()
	if _, err := h.st.InsertSegment(context.Background(), store.Segment{
		LensID: lens, Path: fmt.Sprintf("/tmp/%s-%s-%d-%d.mp4", t.Name(), lens, start, end),
		StartMS: start, EndMS: end, Bytes: 1024, Codec: "h265", Width: 640, Height: 360, Closed: true,
	}); err != nil {
		t.Fatalf("insert segment: %v", err)
	}
}

func rdGet(t *testing.T, h *harness, token, query string) (int, map[string]any) {
	t.Helper()
	res, body := h.do(t, http.MethodGet, "/api/recordings/days"+query, token, nil)
	return res.StatusCode, body
}

func rdDays(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, ok := body["days"].([]any)
	if !ok {
		t.Fatalf("days is not an array: %v", body["days"])
	}
	out := make([]map[string]any, 0, len(raw))
	for _, v := range raw {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("day row is not an object: %v", v)
		}
		out = append(out, m)
	}
	return out
}

func rdNames(t *testing.T, body map[string]any) []string {
	t.Helper()
	days := rdDays(t, body)
	out := make([]string, 0, len(days))
	for _, d := range days {
		s, _ := d["day"].(string)
		out = append(out, s)
	}
	return out
}

func rdSegmentTotal(t *testing.T, body map[string]any) int64 {
	t.Helper()
	var total int64
	for _, d := range rdDays(t, body) {
		v, _ := d["segment_count"].(float64)
		total += int64(v)
	}
	return total
}

func rdStrings(t *testing.T, v any) []string {
	t.Helper()
	raw, ok := v.([]any)
	if !ok {
		t.Fatalf("not an array: %v", v)
	}
	out := make([]string, 0, len(raw))
	for _, it := range raw {
		s, _ := it.(string)
		out = append(out, s)
	}
	return out
}

// 1) Empty database: 200 with days [], has_more false, next_before "".
func TestRecordingDaysAPIEmpty(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	before := time.Now().UnixMilli()
	st, body := rdGet(t, h, token, "")
	if st != http.StatusOK {
		t.Fatalf("status = %d body=%v", st, body)
	}
	if body["ok"] != true || body["timezone"] != "local" {
		t.Fatalf("ok/timezone = %v/%v", body["ok"], body["timezone"])
	}
	if body["scope"] != "all" {
		t.Fatalf("scope = %v, want all", body["scope"])
	}
	if ls, ok := body["lenses"].([]any); !ok || len(ls) != 0 {
		t.Fatalf("lenses = %v, want []", body["lenses"])
	}
	if d, ok := body["days"].([]any); !ok || len(d) != 0 {
		t.Fatalf("days = %v, want []", body["days"])
	}
	if body["has_more"] != false || body["next_before"] != "" {
		t.Fatalf("has_more/next_before = %v/%v", body["has_more"], body["next_before"])
	}
	to := int64(body["to_ms"].(float64))
	from := int64(body["from_ms"].(float64))
	if to < before || to > time.Now().UnixMilli() {
		t.Fatalf("to_ms = %d, want within [%d, now]", to, before)
	}
	if from != to-366*rdDayMS {
		t.Fatalf("from_ms = %d, want to-366d = %d", from, to-366*rdDayMS)
	}
	_, off := time.Now().Zone()
	if got := int64(body["tz_offset_min"].(float64)); got != int64(off/60) {
		t.Fatalf("tz_offset_min = %d, want %d", got, off/60)
	}
}

// 2) Segments whose start_ms is after now are dirty future rows: no date.
func TestRecordingDaysAPIIgnoresFutureSegments(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	now := time.Now().UnixMilli()
	rdInsert(t, h, "cam1#1", now+60*1000, now+120*1000)
	rdInsert(t, h, "cam1#1", now+rdDayMS, now+rdDayMS+60000)
	st, body := rdGet(t, h, token, "")
	if st != http.StatusOK {
		t.Fatalf("status = %d body=%v", st, body)
	}
	if len(rdDays(t, body)) != 0 || body["has_more"] != false || body["next_before"] != "" {
		t.Fatalf("future rows produced days: %v", body)
	}
}

func TestRecordingDaysAPIRequiresAuth(t *testing.T) {
	h := newHarness(t)
	res, _ := h.do(t, http.MethodGet, "/api/recordings/days", "", nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", res.StatusCode)
	}
}

// 3+8) scope/lens/lenses: lenses wins over lens, scope echoes the request.
func TestRecordingDaysAPIScopeAndLensFilter(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	base := rdLocalDay(-1).UnixMilli()
	for i := 0; i < 3; i++ {
		rdInsert(t, h, "cam1#1", base+int64(i)*120000, base+int64(i)*120000+60000)
	}
	for i := 0; i < 2; i++ {
		rdInsert(t, h, "cam1#2", base+int64(i+3)*120000, base+int64(i+3)*120000+60000)
	}

	st, body := rdGet(t, h, token, "?lens="+url.QueryEscape("cam1#1"))
	if st != http.StatusOK {
		t.Fatalf("lens: status = %d body=%v", st, body)
	}
	if body["scope"] != "lens" {
		t.Fatalf("lens scope = %v, want lens", body["scope"])
	}
	if got := rdStrings(t, body["lenses"]); !reflect.DeepEqual(got, []string{"cam1#1"}) {
		t.Fatalf("lenses = %v", got)
	}
	if got := rdSegmentTotal(t, body); got != 3 {
		t.Fatalf("lens cam1#1 count = %d, want 3", got)
	}

	st, body = rdGet(t, h, token, "")
	if st != http.StatusOK || body["scope"] != "all" || rdSegmentTotal(t, body) != 5 {
		t.Fatalf("all: status=%d body=%v", st, body)
	}
	allDays := rdDays(t, body)
	if len(allDays) != 1 || allDays[0]["segment_count"] != float64(5) || allDays[0]["lens_count"] != float64(2) {
		t.Fatalf("all days = %v, want one day with 5 segments of 2 lenses", allDays)
	}
	if got := rdStrings(t, allDays[0]["lenses"]); !reflect.DeepEqual(got, []string{"cam1#1", "cam1#2"}) {
		t.Fatalf("all day lenses = %v", got)
	}

	st, body = rdGet(t, h, token, "?lenses="+url.QueryEscape("cam1#1,cam1#2"))
	if st != http.StatusOK || body["scope"] != "lenses" {
		t.Fatalf("lenses: status=%d body=%v", st, body)
	}
	if got := rdStrings(t, body["lenses"]); !reflect.DeepEqual(got, []string{"cam1#1", "cam1#2"}) {
		t.Fatalf("lenses = %v", got)
	}
	if got := rdSegmentTotal(t, body); got != 5 {
		t.Fatalf("lenses count = %d, want 5", got)
	}

	// Both lens and lenses: lenses wins.
	st, body = rdGet(t, h, token, "?lens="+url.QueryEscape("cam1#2")+"&lenses="+url.QueryEscape("cam1#1"))
	if st != http.StatusOK {
		t.Fatalf("lens+lenses: status=%d body=%v", st, body)
	}
	if got := rdStrings(t, body["lenses"]); !reflect.DeepEqual(got, []string{"cam1#1"}) {
		t.Fatalf("lens+lenses lenses = %v", got)
	}
	if got := rdSegmentTotal(t, body); got != 3 {
		t.Fatalf("lens+lenses count = %d, want 3 (lenses wins)", got)
	}

	// A lens with no rows yields an empty page, not an error.
	st, body = rdGet(t, h, token, "?lens=ghost%239")
	if st != http.StatusOK || len(rdDays(t, body)) != 0 || body["has_more"] != false {
		t.Fatalf("ghost lens: status=%d body=%v", st, body)
	}
}

// 4) A segment crossing local midnight is counted on both days, once each.
func TestRecordingDaysAPICrossMidnight(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	y, m, d := time.Now().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	rdInsert(t, h, "cam1#1", today.UnixMilli()-10*60*1000, today.UnixMilli()+10*60*1000)
	st, body := rdGet(t, h, token, "")
	if st != http.StatusOK {
		t.Fatalf("status = %d body=%v", st, body)
	}
	want := []string{today.Format("2006-01-02"), today.AddDate(0, 0, -1).Format("2006-01-02")}
	if got := rdNames(t, body); !reflect.DeepEqual(got, want) {
		t.Fatalf("days = %v, want %v", got, want)
	}
	for _, row := range rdDays(t, body) {
		if row["segment_count"] != float64(1) || row["lens_count"] != float64(1) {
			t.Fatalf("day row = %v, want one segment of one lens", row)
		}
	}
}

// 6) limit=1 gives has_more=true and next_before=the returned day; before pages
// without repeating or skipping a day.
func TestRecordingDaysAPIPagination(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	for i := 1; i <= 3; i++ {
		start := rdLocalDay(-i).UnixMilli()
		rdInsert(t, h, "cam1#1", start, start+60000)
	}
	want := []string{rdDayName(-1), rdDayName(-2), rdDayName(-3)}

	st, body := rdGet(t, h, token, "?limit=1")
	if st != http.StatusOK {
		t.Fatalf("page 1: status=%d body=%v", st, body)
	}
	if got := rdNames(t, body); !reflect.DeepEqual(got, want[:1]) {
		t.Fatalf("page 1 days = %v", got)
	}
	if body["has_more"] != true || body["next_before"] != want[0] {
		t.Fatalf("page 1 has_more/next_before = %v/%v", body["has_more"], body["next_before"])
	}

	st, body = rdGet(t, h, token, "?limit=1&before="+want[0])
	if st != http.StatusOK {
		t.Fatalf("page 2: status=%d body=%v", st, body)
	}
	if got := rdNames(t, body); !reflect.DeepEqual(got, want[1:2]) {
		t.Fatalf("page 2 days = %v", got)
	}
	if body["has_more"] != true || body["next_before"] != want[1] {
		t.Fatalf("page 2 has_more/next_before = %v/%v", body["has_more"], body["next_before"])
	}

	st, body = rdGet(t, h, token, "?limit=1&before="+want[1])
	if st != http.StatusOK {
		t.Fatalf("page 3: status=%d body=%v", st, body)
	}
	if got := rdNames(t, body); !reflect.DeepEqual(got, want[2:3]) {
		t.Fatalf("page 3 days = %v", got)
	}
	if body["has_more"] != false || body["next_before"] != "" {
		t.Fatalf("page 3 has_more/next_before = %v/%v", body["has_more"], body["next_before"])
	}

	// One page past the end: empty, no more.
	st, body = rdGet(t, h, token, "?limit=1&before="+want[2])
	if st != http.StatusOK || len(rdDays(t, body)) != 0 || body["has_more"] != false || body["next_before"] != "" {
		t.Fatalf("past the end: status=%d body=%v", st, body)
	}

	// A valid date older than every row is an empty page, not an error.
	st, body = rdGet(t, h, token, "?before=1970-01-01")
	if st != http.StatusOK || len(rdDays(t, body)) != 0 || body["has_more"] != false || body["next_before"] != "" {
		t.Fatalf("before 1970: status=%d body=%v", st, body)
	}

	// limit=2: two days, more behind, next_before = the older returned day.
	st, body = rdGet(t, h, token, "?limit=2")
	if st != http.StatusOK {
		t.Fatalf("limit=2: status=%d body=%v", st, body)
	}
	if got := rdNames(t, body); !reflect.DeepEqual(got, want[:2]) {
		t.Fatalf("limit=2 days = %v", got)
	}
	if body["has_more"] != true || body["next_before"] != want[1] {
		t.Fatalf("limit=2 has_more/next_before = %v/%v", body["has_more"], body["next_before"])
	}

	// Same request twice: identical rows and order.
	_, a := rdGet(t, h, token, "?limit=2")
	_, b := rdGet(t, h, token, "?limit=2")
	if !reflect.DeepEqual(a["days"], b["days"]) {
		t.Fatalf("repeat differs:\n%v\n%v", a["days"], b["days"])
	}
}

// 9) Parameter errors are 400 bad_request, never a silent empty list.
func TestRecordingDaysAPIBadParams(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	ids := make([]string, 0, 65)
	for i := 0; i < 65; i++ {
		ids = append(ids, fmt.Sprintf("lens%d", i))
	}
	cases := []struct{ name, query string }{
		{"from not a number", "?from=abc"},
		{"to not a number", "?to=abc"},
		{"from negative", "?from=-1"},
		{"from equals to", "?from=1000&to=1000"},
		{"from after to", "?from=2000&to=1000"},
		{"limit not a number", "?limit=abc"},
		{"limit not an integer", "?limit=1.5"},
		{"before wrong separator", "?before=2026/12/24"},
		{"before bad month", "?before=2026-13-01"},
		{"before with time", "?before=2026-12-24T00:00:00Z"},
		{"too many lenses", "?lenses=" + strings.Join(ids, ",")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, body := rdGet(t, h, token, tc.query)
			if st != http.StatusBadRequest {
				t.Fatalf("status = %d body=%v, want 400", st, body)
			}
			if body["code"] != "bad_request" {
				t.Fatalf("code = %v, want bad_request", body["code"])
			}
		})
	}
}

// 9) A failing query is a 500, not an empty day list.
func TestRecordingDaysAPIQueryFailure(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	if _, err := h.st.ExecWrite(context.Background(), "DROP TABLE segments"); err != nil {
		t.Fatalf("drop segments: %v", err)
	}
	st, body := rdGet(t, h, token, "")
	if st != http.StatusInternalServerError {
		t.Fatalf("status = %d body=%v, want 500", st, body)
	}
	if body["code"] != "internal" {
		t.Fatalf("code = %v, want internal", body["code"])
	}
}

// to is clipped to now; a range over 400 days is pulled to 400 days without an
// error; limit outside 1..366 is clamped.
func TestRecordingDaysAPIRangeClippingAndLimitClamp(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	now := time.Now().UnixMilli()

	st, body := rdGet(t, h, token, "?to="+strconv.FormatInt(now+rdDayMS, 10))
	if st != http.StatusOK {
		t.Fatalf("future to: status=%d body=%v", st, body)
	}
	to := int64(body["to_ms"].(float64))
	if to > time.Now().UnixMilli() || to < now {
		t.Fatalf("to_ms = %d, want clipped to now (>= %d)", to, now)
	}

	st, body = rdGet(t, h, token, "?from=0&to="+strconv.FormatInt(now, 10))
	if st != http.StatusOK {
		t.Fatalf("huge range: status=%d body=%v", st, body)
	}
	from := int64(body["from_ms"].(float64))
	to = int64(body["to_ms"].(float64))
	if to-from != 400*rdDayMS {
		t.Fatalf("from_ms = %d, to_ms = %d, want a 400-day span", from, to)
	}

	for i := 1; i <= 2; i++ {
		start := rdLocalDay(-i).UnixMilli()
		rdInsert(t, h, "cam1#1", start, start+60000)
	}
	// limit=0 clamps to 1: only the newest day comes back, and more exist.
	st, body = rdGet(t, h, token, "?limit=0")
	if st != http.StatusOK {
		t.Fatalf("limit=0: status=%d body=%v", st, body)
	}
	if got := rdNames(t, body); !reflect.DeepEqual(got, []string{rdDayName(-1)}) {
		t.Fatalf("limit=0 days = %v", got)
	}
	if body["has_more"] != true {
		t.Fatalf("limit=0 has_more = %v, want true", body["has_more"])
	}

	// A limit above 366 is accepted and clamped, not rejected.
	st, body = rdGet(t, h, token, "?limit=100000")
	if st != http.StatusOK {
		t.Fatalf("limit=100000: status=%d body=%v", st, body)
	}
}

// The cap is 366 days: 370 days of data with limit=100000 returns 366 rows and
// reports no more, because the default 366-day window ends at day-366.
func TestRecordingDaysAPILimitCap(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	for i := 1; i <= 370; i++ {
		start := rdLocalDay(-i).UnixMilli()
		rdInsert(t, h, "cam1#1", start, start+60000)
	}
	st, body := rdGet(t, h, token, "?limit=100000")
	if st != http.StatusOK {
		t.Fatalf("status = %d body=%v", st, body)
	}
	days := rdDays(t, body)
	if len(days) != 366 {
		t.Fatalf("limit cap returned %d days, want 366", len(days))
	}
	if body["has_more"] != false || body["next_before"] != "" {
		t.Fatalf("has_more/next_before = %v/%v, want false/\"\"", body["has_more"], body["next_before"])
	}
	if days[0]["day"] != rdDayName(-1) || days[365]["day"] != rdDayName(-366) {
		t.Fatalf("range = %v .. %v", days[0]["day"], days[365]["day"])
	}

	// One fewer: the 366th day is left for the next page.
	st, body = rdGet(t, h, token, "?limit=365")
	if st != http.StatusOK {
		t.Fatalf("limit=365: status=%d body=%v", st, body)
	}
	if len(rdDays(t, body)) != 365 || body["has_more"] != true || body["next_before"] != rdDayName(-365) {
		t.Fatalf("limit=365: days=%d has_more=%v next_before=%v", len(rdDays(t, body)), body["has_more"], body["next_before"])
	}
}

// 7) Local midnight, not UTC midnight, is the bucket boundary. Local 00:30 is
// 16:30 UTC of the previous day and must be counted on the local date.
//
// The zone is set through TZ in a child process: assigning time.Local inside
// the test races with time.Now() in the HTTP server goroutines (the Round 66 CI
// race job caught that), and Go caches time.Local after the first use, so the
// zone has to be in place before the process starts. time/tzdata is imported so
// the zone name resolves even where the image ships no zoneinfo files.
func TestRecordingDaysAPILocalTimezone(t *testing.T) {
	if os.Getenv("KJ_R66_TZ_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRecordingDaysAPILocalTimezone$", "-test.v", "-test.count=1")
		cmd.Env = append(os.Environ(), "KJ_R66_TZ_CHILD=1", "TZ=Asia/Shanghai")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("child TZ test failed: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "--- PASS: TestRecordingDaysAPILocalTimezone") {
			t.Fatalf("child did not report PASS:\n%s", out)
		}
		return
	}
	if _, off := time.Now().Zone(); off != 8*3600 {
		t.Fatalf("child timezone offset = %d, want 28800 (TZ=Asia/Shanghai)", off)
	}
	h := newHarness(t)
	token := h.login(t)

	y, m, d := time.Now().Date()
	start := time.Date(y, m, d-1, 0, 30, 0, 0, time.Local)
	if start.UTC().Format("2006-01-02") == start.Format("2006-01-02") {
		t.Fatalf("fixture does not cross the UTC date: %s", start.UTC().Format(time.RFC3339))
	}
	rdInsert(t, h, "cam1#1", start.UnixMilli(), start.UnixMilli()+10*60*1000)
	prev := time.Date(y, m, d-2, 23, 30, 0, 0, time.Local)
	rdInsert(t, h, "cam1#1", prev.UnixMilli(), prev.UnixMilli()+10*60*1000)

	st, body := rdGet(t, h, token, "")
	if st != http.StatusOK {
		t.Fatalf("status = %d body=%v", st, body)
	}
	want := []string{start.Format("2006-01-02"), prev.Format("2006-01-02")}
	if got := rdNames(t, body); !reflect.DeepEqual(got, want) {
		t.Fatalf("days = %v, want %v", got, want)
	}
	if got := int64(body["tz_offset_min"].(float64)); got != 480 {
		t.Fatalf("tz_offset_min = %d, want 480", got)
	}
}

// 10) R67 scope contract: no filter -> all; lens=abc -> lens; lenses=a,b ->
// lenses (deduped, first-seen order); lens + non-empty lenses -> lenses wins;
// empty/whitespace values count as absent.
func TestRecordingDaysAPIScopeContract(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)
	base := rdLocalDay(-1).UnixMilli()
	rdInsert(t, h, "cam1#1", base, base+60000)
	rdInsert(t, h, "cam1#2", base+120000, base+180000)
	day := rdDayName(-1)

	cases := []struct {
		name    string
		query   string
		scope   string
		lenses  []string
		segment int64
	}{
		{"no filter", "", "all", []string{}, 2},
		{"empty lens and lenses", "?lens=&lenses=", "all", []string{}, 2},
		{"whitespace lens", "?lens=%20%20", "all", []string{}, 2},
		{"single lens", "?lens=cam1%231", "lens", []string{"cam1#1"}, 1},
		{"single lens padded", "?lens=%20cam1%232%20", "lens", []string{"cam1#2"}, 1},
		{"lenses list", "?lenses=cam1%231,cam1%232", "lenses", []string{"cam1#1", "cam1#2"}, 2},
		{"lenses dedupe keeps order", "?lenses=cam1%232,cam1%231,cam1%232", "lenses", []string{"cam1#2", "cam1#1"}, 2},
		{"lenses skips empty items", "?lenses=,,cam1%231,,cam1%232,", "lenses", []string{"cam1#1", "cam1#2"}, 2},
		{"lenses wins over lens", "?lens=cam1%232&lenses=cam1%231", "lenses", []string{"cam1#1"}, 1},
		{"empty lenses falls back to lens", "?lens=cam1%232&lenses=", "lens", []string{"cam1#2"}, 1},
		{"comma-only lenses falls back to lens", "?lens=cam1%232&lenses=,,,", "lens", []string{"cam1#2"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, body := rdGet(t, h, token, tc.query)
			if st != http.StatusOK {
				t.Fatalf("status = %d body=%v", st, body)
			}
			if body["scope"] != tc.scope {
				t.Fatalf("scope = %v, want %v", body["scope"], tc.scope)
			}
			if got := rdStrings(t, body["lenses"]); !reflect.DeepEqual(got, tc.lenses) {
				t.Fatalf("lenses = %v, want %v", got, tc.lenses)
			}
			if got := rdSegmentTotal(t, body); got != tc.segment {
				t.Fatalf("segment total = %d, want %d", got, tc.segment)
			}
			if names := rdNames(t, body); !reflect.DeepEqual(names, []string{day}) {
				t.Fatalf("days = %v, want [%s]", names, day)
			}
		})
	}
}

// parseRecordingDaysScope is the contract unit: lens -> lens, lenses -> lenses,
// lenses beats lens, empty strings are absent, dedupe preserves first order.
func TestParseRecordingDaysScopeContract(t *testing.T) {
	cases := []struct {
		name    string
		lens    string
		lenses  string
		scope   string
		want    []string
		wantErr bool
	}{
		{"neither", "", "", "all", []string{}, false},
		{"blank both", "  ", " \t ", "all", []string{}, false},
		{"lens only", "abc", "", "lens", []string{"abc"}, false},
		{"lens padded", " abc ", "", "lens", []string{"abc"}, false},
		{"lens with comma stays one id", "a,b", "", "lens", []string{"a,b"}, false},
		{"lenses only", "", "a,b", "lenses", []string{"a", "b"}, false},
		{"lenses dedupe order", "", "b,a,b,c,a", "lenses", []string{"b", "a", "c"}, false},
		{"lenses blanks", "", " ,a, ,b, ", "lenses", []string{"a", "b"}, false},
		{"lenses wins", "x", "a,b", "lenses", []string{"a", "b"}, false},
		{"empty lenses falls back", "x", " , ", "lens", []string{"x"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scope, got, err := parseRecordingDaysScope(tc.lens, tc.lenses)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if scope != tc.scope {
				t.Fatalf("scope = %q, want %q", scope, tc.scope)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("lenses = %v, want %v", got, tc.want)
			}
			if got == nil {
				t.Fatal("lenses must never be nil")
			}
		})
	}
	ids := make([]string, 0, 65)
	for i := 0; i < 65; i++ {
		ids = append(ids, fmt.Sprintf("lens%d", i))
	}
	if _, _, err := parseRecordingDaysScope("", strings.Join(ids, ",")); err == nil {
		t.Fatal("65 lenses must be rejected")
	}
}
