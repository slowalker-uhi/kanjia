package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

// cst is a fixed local calendar for the day tests so they do not depend on
// the machine's TZ.
var cst = time.FixedZone("CST", 8*3600)

const dayMS = int64(24 * 3600 * 1000)

func cstMS(y int, mo time.Month, d, hh, mm int) int64 {
	return time.Date(y, mo, d, hh, mm, 0, 0, cst).UnixMilli()
}

func insertDaySeg(t *testing.T, st *Store, lens string, start, end int64) {
	t.Helper()
	if _, err := st.InsertSegment(context.Background(), Segment{
		LensID: lens, Path: fmt.Sprintf("/tmp/%s-%s-%d-%d.mp4", t.Name(), lens, start, end),
		StartMS: start, EndMS: end, Bytes: 1024, Codec: "h265", Width: 640, Height: 360, Closed: true,
	}); err != nil {
		t.Fatalf("insert segment: %v", err)
	}
}

func queryDays(t *testing.T, st *Store, q RecordingDaysQuery) RecordingDaysResult {
	t.Helper()
	if q.Location == nil {
		q.Location = cst
	}
	res, err := st.RecordingDays(context.Background(), q)
	if err != nil {
		t.Fatalf("RecordingDays: %v", err)
	}
	return res
}

func dayNames(days []RecordingDay) []string {
	out := make([]string, 0, len(days))
	for _, d := range days {
		out = append(out, d.Day)
	}
	return out
}

func TestRecordingDaysEmpty(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	res := queryDays(t, st, RecordingDaysQuery{
		FromMS: now - 30*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if len(res.Days) != 0 || res.HasMore {
		t.Fatalf("empty db: days=%v has_more=%v", res.Days, res.HasMore)
	}
	if res.Days == nil {
		t.Fatal("days must be [] not nil")
	}
}

// Segments whose start_ms is after now are dirty future rows: they must not
// produce any date at all.
func TestRecordingDaysIgnoresFutureSegments(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	insertDaySeg(t, st, "cam1#1", now+60*1000, now+120*1000)
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 25, 1, 0), cstMS(2026, 12, 25, 2, 0))
	res := queryDays(t, st, RecordingDaysQuery{
		FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if len(res.Days) != 0 || res.HasMore {
		t.Fatalf("future rows: days=%v has_more=%v", res.Days, res.HasMore)
	}
}

// start_ms == now is still a valid (just started) segment; only start_ms > now
// is dirty.
func TestRecordingDaysStartAtNowCounts(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	insertDaySeg(t, st, "cam1#1", now, now+60*1000)
	res := queryDays(t, st, RecordingDaysQuery{
		FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if len(res.Days) != 1 || res.Days[0].Day != "2026-12-24" || res.Days[0].SegmentCount != 1 {
		t.Fatalf("start at now: %+v", res.Days)
	}
}

// An open segment whose end_ms runs past midnight must not create tomorrow's
// date; the currently writing segment can only land on the current local day.
func TestRecordingDaysOpenSegmentDoesNotCreateTomorrow(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 23, 50)
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 24, 23, 40), cstMS(2026, 12, 25, 0, 20))
	res := queryDays(t, st, RecordingDaysQuery{
		FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if got := dayNames(res.Days); !reflect.DeepEqual(got, []string{"2026-12-24"}) {
		t.Fatalf("days = %v, want only 2026-12-24", got)
	}
	if res.Days[0].SegmentCount != 1 || res.Days[0].LensCount != 1 {
		t.Fatalf("day row = %+v", res.Days[0])
	}
}

func TestRecordingDaysSingleDayMultipleLenses(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	insertDaySeg(t, st, "cam1#2", cstMS(2026, 12, 24, 1, 0), cstMS(2026, 12, 24, 1, 10))
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 24, 2, 0), cstMS(2026, 12, 24, 2, 10))
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 24, 3, 0), cstMS(2026, 12, 24, 3, 10))
	insertDaySeg(t, st, "cam1#3", cstMS(2026, 12, 24, 4, 0), cstMS(2026, 12, 24, 4, 10))
	res := queryDays(t, st, RecordingDaysQuery{
		FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if len(res.Days) != 1 {
		t.Fatalf("days = %+v, want one", res.Days)
	}
	d := res.Days[0]
	if d.Day != "2026-12-24" || d.SegmentCount != 4 || d.LensCount != 3 {
		t.Fatalf("day row = %+v", d)
	}
	want := []string{"cam1#1", "cam1#2", "cam1#3"}
	if !reflect.DeepEqual(d.Lenses, want) {
		t.Fatalf("lenses = %v, want %v (deduped, sorted)", d.Lenses, want)
	}
}

// A segment crossing local midnight counts once in each local day it covers,
// never twice in the same day.
func TestRecordingDaysCrossMidnight(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	// 12-23 23:30 -> 12-24 00:30 covers both days.
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 23, 23, 30), cstMS(2026, 12, 24, 0, 30))
	// Same-day segment: one more on 12-24, nothing else.
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 24, 1, 0), cstMS(2026, 12, 24, 1, 30))
	res := queryDays(t, st, RecordingDaysQuery{
		FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if got := dayNames(res.Days); !reflect.DeepEqual(got, []string{"2026-12-24", "2026-12-23"}) {
		t.Fatalf("days = %v", got)
	}
	if res.Days[0].SegmentCount != 2 || res.Days[1].SegmentCount != 1 {
		t.Fatalf("counts = %d, %d; want 2, 1", res.Days[0].SegmentCount, res.Days[1].SegmentCount)
	}
	if res.HasMore {
		t.Fatal("has_more must be false when the range is exhausted")
	}
}

func TestRecordingDaysLongSegmentCountsEachDayOnce(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	// 12-22 23:00 -> 12-24 01:00 covers 22, 23 and 24 exactly once each.
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 22, 23, 0), cstMS(2026, 12, 24, 1, 0))
	res := queryDays(t, st, RecordingDaysQuery{
		FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if got := dayNames(res.Days); !reflect.DeepEqual(got, []string{"2026-12-24", "2026-12-23", "2026-12-22"}) {
		t.Fatalf("days = %v", got)
	}
	for _, d := range res.Days {
		if d.SegmentCount != 1 || d.LensCount != 1 {
			t.Fatalf("day %s = %+v, want 1 segment of 1 lens", d.Day, d)
		}
	}
}

// Insertion order must not leak into the response: days are newest first and
// repeating the same query returns the same rows.
func TestRecordingDaysOrderAndStability(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 22, 10, 0), cstMS(2026, 12, 22, 10, 5))
	insertDaySeg(t, st, "cam1#2", cstMS(2026, 12, 24, 10, 0), cstMS(2026, 12, 24, 10, 5))
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 23, 10, 0), cstMS(2026, 12, 23, 10, 5))
	q := RecordingDaysQuery{FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30}
	a := queryDays(t, st, q)
	b := queryDays(t, st, q)
	if got := dayNames(a.Days); !reflect.DeepEqual(got, []string{"2026-12-24", "2026-12-23", "2026-12-22"}) {
		t.Fatalf("order = %v", got)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("repeat differs:\n%+v\n%+v", a, b)
	}
}

func TestRecordingDaysLimitAndBefore(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	from := now - 7*dayMS
	for i := 20; i <= 24; i++ {
		insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, i, 10, 0), cstMS(2026, 12, i, 10, 5))
	}
	page := func(limit int, beforeMS int64) RecordingDaysResult {
		t.Helper()
		q := RecordingDaysQuery{FromMS: from, ToMS: now, NowMS: now, Limit: limit}
		if beforeMS != 0 {
			q.BeforeMS = beforeMS
			q.BeforeSet = true
		}
		return queryDays(t, st, q)
	}
	p1 := page(2, 0)
	if got := dayNames(p1.Days); !reflect.DeepEqual(got, []string{"2026-12-24", "2026-12-23"}) || !p1.HasMore {
		t.Fatalf("page 1 = %v has_more=%v", got, p1.HasMore)
	}
	p2 := page(2, cstMS(2026, 12, 23, 0, 0))
	if got := dayNames(p2.Days); !reflect.DeepEqual(got, []string{"2026-12-22", "2026-12-21"}) || !p2.HasMore {
		t.Fatalf("page 2 = %v has_more=%v", got, p2.HasMore)
	}
	p3 := page(2, cstMS(2026, 12, 21, 0, 0))
	if got := dayNames(p3.Days); !reflect.DeepEqual(got, []string{"2026-12-20"}) || p3.HasMore {
		t.Fatalf("page 3 = %v has_more=%v", got, p3.HasMore)
	}
	// before is exclusive: the boundary day itself is not returned.
	if got := dayNames(page(2, cstMS(2026, 12, 20, 0, 0)).Days); len(got) != 0 {
		t.Fatalf("before=12-20 returned %v", got)
	}
	// limit=1 leaves more behind and points at the returned day.
	p := page(1, 0)
	if got := dayNames(p.Days); !reflect.DeepEqual(got, []string{"2026-12-24"}) || !p.HasMore {
		t.Fatalf("limit=1 = %v has_more=%v", got, p.HasMore)
	}
	// A before bound older than every row empties the page; the bound is a
	// date flag, not the zero value of BeforeMS.
	old := queryDays(t, st, RecordingDaysQuery{
		FromMS: from, ToMS: now, NowMS: now, Limit: 2,
		BeforeMS: cstMS(1970, 1, 1, 0, 0), BeforeSet: true,
	})
	if len(old.Days) != 0 || old.HasMore {
		t.Fatalf("before 1970 returned %v has_more=%v", old.Days, old.HasMore)
	}
	// Exactly enough limit: all five days, no more.
	all := page(5, 0)
	if len(all.Days) != 5 || all.HasMore {
		t.Fatalf("limit=5: %d days has_more=%v", len(all.Days), all.HasMore)
	}
}

// Local midnight is the bucket boundary: local 2026-12-24 00:30 is still
// 2026-12-23 in UTC and must land on the local 24th.
func TestRecordingDaysLocalMidnightBoundary(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	start := cstMS(2026, 12, 24, 0, 30)
	if got := time.UnixMilli(start).UTC().Format("2006-01-02"); got != "2026-12-23" {
		t.Fatalf("fixture: UTC date = %s, want 2026-12-23", got)
	}
	insertDaySeg(t, st, "cam1#1", start, start+10*60*1000)
	prev := cstMS(2026, 12, 23, 23, 30)
	insertDaySeg(t, st, "cam1#1", prev, prev+10*60*1000)
	res := queryDays(t, st, RecordingDaysQuery{
		FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if got := dayNames(res.Days); !reflect.DeepEqual(got, []string{"2026-12-24", "2026-12-23"}) {
		t.Fatalf("days = %v", got)
	}

	// Location nil must follow time.Local (what the HTTP layer relies on).
	old := time.Local
	time.Local = cst
	defer func() { time.Local = old }()
	nilLoc, err := st.RecordingDays(context.Background(), RecordingDaysQuery{
		FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30,
	})
	if err != nil {
		t.Fatalf("RecordingDays with nil location: %v", err)
	}
	if !reflect.DeepEqual(nilLoc, res) {
		t.Fatalf("time.Local result differs:\n%+v\n%+v", nilLoc, res)
	}
}

func TestRecordingDaysLensFilter(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 24, 10, 0), cstMS(2026, 12, 24, 10, 5))
	insertDaySeg(t, st, "cam1#2", cstMS(2026, 12, 24, 11, 0), cstMS(2026, 12, 24, 11, 5))
	insertDaySeg(t, st, "cam1#2", cstMS(2026, 12, 23, 10, 0), cstMS(2026, 12, 23, 10, 5))
	query := func(lenses []string) RecordingDaysResult {
		t.Helper()
		return queryDays(t, st, RecordingDaysQuery{
			FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30, LensIDs: lenses,
		})
	}

	only1 := query([]string{"cam1#1"})
	if len(only1.Days) != 1 || only1.Days[0].Day != "2026-12-24" || only1.Days[0].SegmentCount != 1 {
		t.Fatalf("lens cam1#1 = %+v", only1.Days)
	}
	if !reflect.DeepEqual(only1.Days[0].Lenses, []string{"cam1#1"}) || only1.Days[0].LensCount != 1 {
		t.Fatalf("lens cam1#1 row = %+v", only1.Days[0])
	}

	both := query([]string{"cam1#1", "cam1#2"})
	if len(both.Days) != 2 {
		t.Fatalf("both lenses: %+v", both.Days)
	}
	if both.Days[0].Day != "2026-12-24" || both.Days[0].SegmentCount != 2 || both.Days[0].LensCount != 2 {
		t.Fatalf("both lenses day 24 = %+v", both.Days[0])
	}
	if both.Days[1].Day != "2026-12-23" || both.Days[1].SegmentCount != 1 {
		t.Fatalf("both lenses day 23 = %+v", both.Days[1])
	}

	if none := query([]string{"ghost#9"}); len(none.Days) != 0 {
		t.Fatalf("unknown lens returned %+v", none.Days)
	}
}

// SegmentDayCounts is the single-day SQL building block: it groups by lens,
// honours the [start, end) day bounds and the start_ms <= now rule.
func TestSegmentDayCountsGroupsAndBounds(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	dayStart := cstMS(2026, 12, 24, 0, 0)
	dayEnd := dayStart + dayMS
	insertDaySeg(t, st, "cam1#2", cstMS(2026, 12, 24, 1, 0), cstMS(2026, 12, 24, 1, 5))
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 24, 2, 0), cstMS(2026, 12, 24, 2, 5))
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 24, 3, 0), cstMS(2026, 12, 24, 3, 5))
	// Ends exactly at the day start: no overlap with [dayStart, dayEnd).
	insertDaySeg(t, st, "cam1#1", dayStart-10*60*1000, dayStart)
	// Starts exactly at the day end: no overlap either.
	insertDaySeg(t, st, "cam1#1", dayEnd, dayEnd+10*60*1000)

	counts, err := st.SegmentDayCounts(context.Background(), SegmentDayQuery{
		DayStartMS: dayStart, DayEndMS: dayEnd, NowMS: now,
	})
	if err != nil {
		t.Fatalf("SegmentDayCounts: %v", err)
	}
	if len(counts) != 2 || counts[0].LensID != "cam1#1" || counts[0].Count != 2 ||
		counts[1].LensID != "cam1#2" || counts[1].Count != 1 {
		t.Fatalf("counts = %+v", counts)
	}

	filtered, err := st.SegmentDayCounts(context.Background(), SegmentDayQuery{
		DayStartMS: dayStart, DayEndMS: dayEnd, NowMS: now, LensIDs: []string{"cam1#2"},
	})
	if err != nil {
		t.Fatalf("SegmentDayCounts filtered: %v", err)
	}
	if len(filtered) != 1 || filtered[0].LensID != "cam1#2" || filtered[0].Count != 1 {
		t.Fatalf("filtered = %+v", filtered)
	}
}

// ===================== R67: chunked scan =====================

// countRecordingDaysQueries runs fn and returns how many read queries the
// recording-days code issued. Store tests do not use t.Parallel, so the
// package-level hook is safe to set and restore here.
func countRecordingDaysQueries(t *testing.T, fn func()) int {
	t.Helper()
	old := recordingDaysQueryHook
	n := 0
	recordingDaysQueryHook = func(string) { n++ }
	defer func() { recordingDaysQueryHook = old }()
	fn()
	return n
}

// queryDaysRef runs the pre-R67 per-day walk as the reference implementation.
func queryDaysRef(t *testing.T, st *Store, q RecordingDaysQuery) RecordingDaysResult {
	t.Helper()
	if q.Location == nil {
		q.Location = cst
	}
	res, err := st.recordingDaysByDay(context.Background(), q)
	if err != nil {
		t.Fatalf("recordingDaysByDay: %v", err)
	}
	return res
}

// queryDaysSame runs the chunked path and the per-day reference and requires
// identical results: days, counts, lens lists and has_more.
func queryDaysSame(t *testing.T, st *Store, q RecordingDaysQuery) RecordingDaysResult {
	t.Helper()
	if q.Location == nil {
		q.Location = cst
	}
	got, err := st.RecordingDays(context.Background(), q)
	if err != nil {
		t.Fatalf("RecordingDays: %v", err)
	}
	ref := queryDaysRef(t, st, q)
	if !reflect.DeepEqual(got, ref) {
		t.Fatalf("chunked result differs from per-day reference for %+v:\n got=%+v\n ref=%+v", q, got, ref)
	}
	return got
}

// The chunked scan and the original per-day walk must agree for every window,
// limit, before bound and lens filter: sparse days, cross-midnight segments,
// multi-day segments, exact-midnight boundaries and dirty future rows.
func TestRecordingDaysChunkedMatchesPerDay(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	// Newest days: several lenses, one segment crossing midnight.
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 24, 10, 0), cstMS(2026, 12, 24, 10, 5))
	insertDaySeg(t, st, "cam1#2", cstMS(2026, 12, 24, 11, 0), cstMS(2026, 12, 24, 11, 5))
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 23, 23, 30), cstMS(2026, 12, 24, 0, 30))
	// Multi-day segment over 20..22 and a segment ending exactly at midnight.
	insertDaySeg(t, st, "cam1#3", cstMS(2026, 12, 20, 23, 0), cstMS(2026, 12, 22, 1, 0))
	insertDaySeg(t, st, "cam1#1", cstMS(2026, 12, 15, 0, 0)-10*60*1000, cstMS(2026, 12, 15, 0, 0))
	insertDaySeg(t, st, "cam1#2", cstMS(2026, 12, 14, 23, 0), cstMS(2026, 12, 15, 0, 0))
	// Sparse tail: every third day, two lenses, across the 31-day chunk edge.
	for i := 30; i < 100; i += 3 {
		start := cstMS(2026, 12, 24-i, 8, 0)
		insertDaySeg(t, st, "cam1#1", start, start+60000)
		insertDaySeg(t, st, "cam1#2", start+120000, start+180000)
	}
	// Dirty future rows: never produce a day.
	insertDaySeg(t, st, "cam1#1", now+60*1000, now+120*1000)
	insertDaySeg(t, st, "cam1#2", cstMS(2026, 12, 25, 1, 0), cstMS(2026, 12, 25, 2, 0))

	queries := []RecordingDaysQuery{
		{FromMS: now - 7*dayMS, ToMS: now, NowMS: now, Limit: 30},
		{FromMS: now - 30*dayMS, ToMS: now, NowMS: now, Limit: 30},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 30},
		{FromMS: now - 366*dayMS, ToMS: now, NowMS: now, Limit: 366},
		{FromMS: now - 400*dayMS, ToMS: now, NowMS: now, Limit: 366},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 1},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 2},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 5},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 30, LensIDs: []string{"cam1#1"}},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 30, LensIDs: []string{"cam1#2", "cam1#3"}},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 30, LensIDs: []string{"ghost#9"}},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 30, BeforeMS: cstMS(2026, 12, 20, 0, 0), BeforeSet: true},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 30, BeforeMS: cstMS(2026, 11, 1, 0, 0), BeforeSet: true},
		{FromMS: now - 90*dayMS, ToMS: now, NowMS: now, Limit: 30, BeforeMS: cstMS(1970, 1, 1, 0, 0), BeforeSet: true},
		{FromMS: now - 90*dayMS, ToMS: cstMS(2026, 12, 15, 12, 0), NowMS: now, Limit: 30},
		{FromMS: cstMS(2026, 12, 24, 0, 0), ToMS: cstMS(2026, 12, 24, 23, 59), NowMS: now, Limit: 30},
	}
	for i, q := range queries {
		t.Run(fmt.Sprintf("q%02d", i), func(t *testing.T) {
			queryDaysSame(t, st, q)
		})
	}
	// Empty database and an out-of-range window: both paths agree on [].
	empty := openTemp(t)
	queryDaysSame(t, empty, RecordingDaysQuery{FromMS: now - 30*dayMS, ToMS: now, NowMS: now, Limit: 30})
	queryDaysSame(t, empty, RecordingDaysQuery{FromMS: now - 366*dayMS, ToMS: now, NowMS: now, Limit: 366})
}

// DST: local days are 23h (spring forward) or 25h (fall back), and the chunk
// bucket walk must follow time.Date midnights, not fixed 24h arithmetic.
func TestRecordingDaysChunkedDST(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load America/New_York: %v", err)
	}
	spring := time.Date(2026, 3, 8, 0, 0, 0, 0, ny)
	if got := nextLocalDayStart(spring, ny).Sub(spring); got != 23*time.Hour {
		t.Fatalf("spring-forward day length = %v, want 23h", got)
	}
	fall := time.Date(2026, 11, 1, 0, 0, 0, 0, ny)
	if got := nextLocalDayStart(fall, ny).Sub(fall); got != 25*time.Hour {
		t.Fatalf("fall-back day length = %v, want 25h", got)
	}
	st := openTemp(t)
	ms := func(y int, mo time.Month, d, hh, mm int) int64 {
		return time.Date(y, mo, d, hh, mm, 0, 0, ny).UnixMilli()
	}
	// Spring forward: a segment crossing midnight into the 23h day and one
	// crossing the skipped 02:00 hour; plus one crossing out of the day.
	insertDaySeg(t, st, "cam1#1", ms(2026, 3, 7, 23, 30), ms(2026, 3, 8, 4, 0))
	insertDaySeg(t, st, "cam1#2", ms(2026, 3, 8, 1, 30), ms(2026, 3, 8, 3, 30))
	insertDaySeg(t, st, "cam1#1", ms(2026, 3, 8, 23, 30), ms(2026, 3, 9, 0, 30))
	// Fall back: the 25h day, with a segment spanning the repeated hour and
	// segments crossing both midnights.
	insertDaySeg(t, st, "cam1#1", ms(2026, 10, 31, 23, 30), ms(2026, 11, 1, 1, 30))
	insertDaySeg(t, st, "cam1#3", ms(2026, 11, 1, 0, 30), ms(2026, 11, 1, 23, 30))
	insertDaySeg(t, st, "cam1#2", ms(2026, 11, 1, 23, 30), ms(2026, 11, 2, 0, 30))

	nowSpring := ms(2026, 3, 10, 12, 0)
	q := RecordingDaysQuery{FromMS: nowSpring - 7*dayMS, ToMS: nowSpring, NowMS: nowSpring, Limit: 30, Location: ny}
	res := queryDaysSame(t, st, q)
	wantDays := []string{"2026-03-09", "2026-03-08", "2026-03-07"}
	if got := dayNames(res.Days); !reflect.DeepEqual(got, wantDays) {
		t.Fatalf("spring days = %v, want %v", got, wantDays)
	}
	// 03-08 holds the segment crossing in from 03-07, the one crossing the
	// skipped 02:00 hour, and the one crossing out to 03-09: 3 segments, 2 lenses.
	if res.Days[0].SegmentCount != 1 || res.Days[1].SegmentCount != 3 || res.Days[2].SegmentCount != 1 {
		t.Fatalf("spring counts = %+v, want 1/3/1", res.Days)
	}
	if res.Days[1].LensCount != 2 {
		t.Fatalf("spring 03-08 lens_count = %d, want 2", res.Days[1].LensCount)
	}

	nowFall := ms(2026, 11, 3, 12, 0)
	q = RecordingDaysQuery{FromMS: nowFall - 7*dayMS, ToMS: nowFall, NowMS: nowFall, Limit: 30, Location: ny}
	res = queryDaysSame(t, st, q)
	wantDays = []string{"2026-11-02", "2026-11-01", "2026-10-31"}
	if got := dayNames(res.Days); !reflect.DeepEqual(got, wantDays) {
		t.Fatalf("fall days = %v, want %v", got, wantDays)
	}
	if res.Days[0].SegmentCount != 1 || res.Days[1].SegmentCount != 3 || res.Days[2].SegmentCount != 1 {
		t.Fatalf("fall counts = %+v, want 1/3/1", res.Days)
	}
	if res.Days[1].LensCount != 3 {
		t.Fatalf("fall 11-01 lens_count = %d, want 3", res.Days[1].LensCount)
	}
}

// One bounded SQL per 31-day chunk: 7d/30d -> 1, 90d -> 3, 366d -> 12,
// 400d -> 13. The old per-day walk is kept as the before number.
func TestRecordingDaysQueryCountsChunked(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	for i := 0; i < 20; i++ {
		start := cstMS(2026, 12, 24-i, 10, 0)
		insertDaySeg(t, st, "cam1#1", start, start+60000)
	}
	cases := []struct{ spanDays, wantNew, wantOld int }{
		{7, 1, 8},
		{30, 1, 31},
		{90, 3, 91},
		{366, 12, 367},
		{400, 13, 401},
	}
	for _, tc := range cases {
		q := RecordingDaysQuery{FromMS: now - int64(tc.spanDays)*dayMS, ToMS: now, NowMS: now, Limit: 366, Location: cst}
		var got RecordingDaysResult
		newN := countRecordingDaysQueries(t, func() {
			var err error
			got, err = st.RecordingDays(context.Background(), q)
			if err != nil {
				t.Fatalf("RecordingDays: %v", err)
			}
		})
		if newN != tc.wantNew {
			t.Errorf("span %d days: chunked queries = %d, want %d", tc.spanDays, newN, tc.wantNew)
		}
		oldN := countRecordingDaysQueries(t, func() { _ = queryDaysRef(t, st, q) })
		if oldN != tc.wantOld {
			t.Errorf("span %d days: per-day queries = %d, want %d", tc.spanDays, oldN, tc.wantOld)
		}
		if ref := queryDaysRef(t, st, q); !reflect.DeepEqual(got, ref) {
			t.Errorf("span %d days: result differs\n got=%+v\n ref=%+v", tc.spanDays, got, ref)
		}
	}
	// A lens filter still costs one chunk query for 30 days.
	q := RecordingDaysQuery{FromMS: now - 30*dayMS, ToMS: now, NowMS: now, Limit: 366, Location: cst, LensIDs: []string{"cam1#1"}}
	var filtered RecordingDaysResult
	n := countRecordingDaysQueries(t, func() {
		var err error
		filtered, err = st.RecordingDays(context.Background(), q)
		if err != nil {
			t.Fatalf("RecordingDays lens filter: %v", err)
		}
	})
	if n != 1 {
		t.Fatalf("30-day lens filter queries = %d, want 1", n)
	}
	if ref := queryDaysRef(t, st, q); !reflect.DeepEqual(filtered, ref) {
		t.Fatalf("lens filter result differs\n got=%+v\n ref=%+v", filtered, ref)
	}
}

// A chunk over the row cap falls back to the per-day COUNT walk for that chunk
// only; the result stays identical and memory stays bounded.
func TestRecordingDaysChunkRowCapFallback(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	for i := 0; i < 40; i++ {
		for j := 0; j < 8; j++ {
			start := cstMS(2026, 12, 24-i, 1+j, 0)
			insertDaySeg(t, st, "cam1#1", start, start+30000)
		}
	}
	oldCap := recordingDaysChunkRowCap
	recordingDaysChunkRowCap = 5
	defer func() { recordingDaysChunkRowCap = oldCap }()

	q := RecordingDaysQuery{FromMS: now - 40*dayMS, ToMS: now, NowMS: now, Limit: 366, Location: cst}
	var got RecordingDaysResult
	n := countRecordingDaysQueries(t, func() {
		var err error
		got, err = st.RecordingDays(context.Background(), q)
		if err != nil {
			t.Fatalf("RecordingDays fallback: %v", err)
		}
	})
	if ref := queryDaysRef(t, st, q); !reflect.DeepEqual(got, ref) {
		t.Fatalf("fallback result differs\n got=%+v\n ref=%+v", got, ref)
	}
	// 41 days = 2 chunks: each chunk costs one overflowing probe plus one
	// COUNT query per day (31 + 10).
	if n != 2+41 {
		t.Fatalf("fallback queries = %d, want %d", n, 2+41)
	}

	// A small limit stops inside the newest chunk: one probe + two day COUNTs.
	q = RecordingDaysQuery{FromMS: now - 40*dayMS, ToMS: now, NowMS: now, Limit: 1, Location: cst}
	var limited RecordingDaysResult
	n = countRecordingDaysQueries(t, func() {
		var err error
		limited, err = st.RecordingDays(context.Background(), q)
		if err != nil {
			t.Fatalf("RecordingDays limit=1: %v", err)
		}
	})
	if n != 3 {
		t.Fatalf("fallback limit=1 queries = %d, want 3", n)
	}
	if ref := queryDaysRef(t, st, q); !reflect.DeepEqual(limited, ref) {
		t.Fatalf("fallback limit=1 result differs\n got=%+v\n ref=%+v", limited, ref)
	}

	// Below the cap the chunk scan is used again (41 days = 2 chunks; each
	// chunk holds 248 rows, so a 500-row cap never overflows).
	recordingDaysChunkRowCap = 500
	q = RecordingDaysQuery{FromMS: now - 40*dayMS, ToMS: now, NowMS: now, Limit: 366, Location: cst}
	var underCap RecordingDaysResult
	n = countRecordingDaysQueries(t, func() {
		var err error
		underCap, err = st.RecordingDays(context.Background(), q)
		if err != nil {
			t.Fatalf("RecordingDays under cap: %v", err)
		}
	})
	if n != 2 {
		t.Fatalf("under-cap queries = %d, want 2", n)
	}
	if ref := queryDaysRef(t, st, q); !reflect.DeepEqual(underCap, ref) {
		t.Fatalf("under-cap result differs\n got=%+v\n ref=%+v", underCap, ref)
	}
}

// EXPLAIN QUERY PLAN for the chunk statement (all lenses / one lens / two
// lenses) and the per-day COUNT statement. Writes query_plan.json when
// KJ_R67_QUERY_PLAN_OUT is set (docker run mounts /src, so the host gets it at
// runs/r67/perf/query_plan.json).
func TestRecordingDaysQueryPlan(t *testing.T) {
	st := openTemp(t)
	now := cstMS(2026, 12, 24, 12, 0)
	for d := 0; d < 90; d++ {
		for l := 0; l < 3; l++ {
			for j := 0; j < 8; j++ {
				start := cstMS(2026, 12, 24-d, j*3, 0)
				insertDaySeg(t, st, fmt.Sprintf("cam%d#1", l+1), start, start+60000)
			}
		}
	}
	chunkStart := cstMS(2026, 11, 24, 0, 0)
	chunkEnd := cstMS(2026, 12, 24, 0, 0)
	dayStart := cstMS(2026, 12, 24, 0, 0)
	dayEnd := dayStart + dayMS
	type planCase struct {
		Name string   `json:"name"`
		SQL  string   `json:"sql"`
		Plan []string `json:"plan"`
	}
	cases := []planCase{
		{"chunk_all_lenses", segmentSpansSQL(0), nil},
		{"chunk_lens_filter", segmentSpansSQL(1), nil},
		{"chunk_two_lenses", segmentSpansSQL(2), nil},
		{"per_day_all_lenses", segmentDayCountsSQL(0), nil},
		{"per_day_lens_filter", segmentDayCountsSQL(1), nil},
	}
	argsFor := func(name string) []any {
		switch name {
		case "chunk_all_lenses":
			return []any{chunkEnd, chunkStart, now, recordingDaysChunkRowCap + 1}
		case "chunk_lens_filter":
			return []any{chunkEnd, chunkStart, now, "cam1#1", recordingDaysChunkRowCap + 1}
		case "chunk_two_lenses":
			return []any{chunkEnd, chunkStart, now, "cam1#1", "cam2#1", recordingDaysChunkRowCap + 1}
		case "per_day_all_lenses":
			return []any{dayEnd, dayStart, now}
		case "per_day_lens_filter":
			return []any{dayEnd, dayStart, now, "cam1#1"}
		}
		return nil
	}
	for i := range cases {
		rows, err := st.db.Query("EXPLAIN QUERY PLAN "+cases[i].SQL, argsFor(cases[i].Name)...)
		if err != nil {
			t.Fatalf("explain %s: %v", cases[i].Name, err)
		}
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				rows.Close()
				t.Fatalf("scan explain %s: %v", cases[i].Name, err)
			}
			cases[i].Plan = append(cases[i].Plan, detail)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatalf("explain rows %s: %v", cases[i].Name, err)
		}
		rows.Close()
		t.Logf("%s: %v", cases[i].Name, cases[i].Plan)
	}
	if out := os.Getenv("KJ_R67_QUERY_PLAN_OUT"); out != "" {
		usesIndex := map[string]bool{}
		for _, c := range cases {
			usesIndex[c.Name] = strings.Contains(strings.Join(c.Plan, "\n"), "idx_segments_lens_start")
		}
		doc := map[string]any{
			"round":        "r67",
			"generated_at": time.Now().Format(time.RFC3339),
			"fixture": map[string]any{
				"segments":      90 * 3 * 8,
				"lenses":        3,
				"days":          90,
				"chunk_days":    recordingDaysChunkDays,
				"chunk_row_cap": recordingDaysChunkRowCap,
			},
			"uses_idx_segments_lens_start": usesIndex,
			"plans":                        cases,
			"notes": []string{
				"EXPLAIN QUERY PLAN on a temp SQLite fixture (same schema.sql as production)",
				"chunk query has no ORDER BY on purpose: counting needs the full bounded set, not order",
			},
		}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			t.Fatalf("marshal query plan: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			t.Fatalf("mkdir query plan: %v", err)
		}
		if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
			t.Fatalf("write query plan: %v", err)
		}
		t.Logf("wrote %s", out)
	}
}

// percentile is the nearest-rank percentile of samples (already rounded to ms).
func percentileMS(samples []float64, p float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	s := append([]float64(nil), samples...)
	sort.Float64s(s)
	k := int(math.Ceil(p / 100 * float64(len(s))))
	if k < 1 {
		k = 1
	}
	if k > len(s) {
		k = len(s)
	}
	return math.Round(s[k-1]*100) / 100
}

// TestRecordingDaysPerfReplay replays the read-only production segment snapshot
// (runs/r67/export_prod_segments.py) through the chunked and the per-day paths
// in-process and writes runs/r67/perf_prod_after.json when KJ_R67_PERF_OUT is
// set. It is skipped unless KJ_R67_PERF_SNAPSHOT points at the snapshot.
func TestRecordingDaysPerfReplay(t *testing.T) {
	snapPath := os.Getenv("KJ_R67_PERF_SNAPSHOT")
	if snapPath == "" {
		t.Skip("KJ_R67_PERF_SNAPSHOT not set")
	}
	raw, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	var doc struct {
		ServerNowMS int64   `json:"server_now_ms"`
		Segments    [][]any `json:"segments"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse snapshot: %v", err)
	}
	if len(doc.Segments) == 0 || doc.ServerNowMS <= 0 {
		t.Fatalf("snapshot empty: segments=%d now=%d", len(doc.Segments), doc.ServerNowMS)
	}

	st := openTemp(t)
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	stmt, err := tx.Prepare(`INSERT INTO segments(lens_id, path, start_ms, end_ms, bytes, codec, width, height, closed, created_at) VALUES (?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	for i, row := range doc.Segments {
		if len(row) != 3 {
			t.Fatalf("snapshot row %d: %v", i, row)
		}
		lens, _ := row[0].(string)
		start, _ := row[1].(float64)
		end, _ := row[2].(float64)
		if _, err := stmt.Exec(lens, fmt.Sprintf("/tmp/r67-snap-%d.mp4", i), int64(start), int64(end), 1, "h265", 640, 360, 1, doc.ServerNowMS); err != nil {
			t.Fatalf("insert snapshot row %d: %v", i, err)
		}
	}
	if err := stmt.Close(); err != nil {
		t.Fatalf("close stmt: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit snapshot: %v", err)
	}

	// Production runs at tz_offset_min 480; the replay uses the same calendar.
	loc := time.FixedZone("CST", 8*3600)
	now := doc.ServerNowMS
	const reps = 4
	type scopeCase struct {
		name   string
		lenses []string
	}
	scopes := []scopeCase{
		{"all", nil},
		{"lens", []string{"lens-1"}},
		{"lenses", []string{"lens-1", "lens-2"}},
	}
	spans := []int{7, 30, 90, 366}
	combos := make([]map[string]any, 0, len(spans)*len(scopes))
	measure := func(fn func() (RecordingDaysResult, error)) ([]float64, RecordingDaysResult) {
		t.Helper()
		samples := make([]float64, 0, reps)
		var last RecordingDaysResult
		for i := 0; i < reps; i++ {
			t0 := time.Now()
			res, err := fn()
			ms := float64(time.Since(t0).Microseconds()) / 1000.0
			if err != nil {
				t.Fatalf("replay query: %v", err)
			}
			samples = append(samples, math.Round(ms*100)/100)
			last = res
		}
		return samples, last
	}
	for _, span := range spans {
		from := now - int64(span)*dayMS
		for _, sc := range scopes {
			q := RecordingDaysQuery{FromMS: from, ToMS: now, NowMS: now, Limit: 366, LensIDs: sc.lenses, Location: loc}
			_, _ = st.RecordingDays(context.Background(), q) // warm-up
			newSamples, newRes := measure(func() (RecordingDaysResult, error) { return st.RecordingDays(context.Background(), q) })
			oldSamples, oldRes := measure(func() (RecordingDaysResult, error) { return st.recordingDaysByDay(context.Background(), q) })
			var newQ, oldQ int
			newQ = countRecordingDaysQueries(t, func() {
				if _, err := st.RecordingDays(context.Background(), q); err != nil {
					t.Fatalf("count new: %v", err)
				}
			})
			oldQ = countRecordingDaysQueries(t, func() {
				if _, err := st.recordingDaysByDay(context.Background(), q); err != nil {
					t.Fatalf("count old: %v", err)
				}
			})
			equal := reflect.DeepEqual(newRes, oldRes)
			if !equal {
				t.Fatalf("span=%d scope=%s: replay results differ\n new=%+v\n old=%+v", span, sc.name, newRes, oldRes)
			}
			combos = append(combos, map[string]any{
				"span_days":     span,
				"scope_request": sc.name,
				"lens_aliases":  sc.lenses,
				"from_ms":       from,
				"to_ms":         now,
				"limit":         366,
				"new": map[string]any{
					"samples_ms":  newSamples,
					"p50_ms":      percentileMS(newSamples, 50),
					"p95_ms":      percentileMS(newSamples, 95),
					"sql_queries": newQ,
					"days_count":  len(newRes.Days),
					"has_more":    newRes.HasMore,
				},
				"old": map[string]any{
					"samples_ms":  oldSamples,
					"p50_ms":      percentileMS(oldSamples, 50),
					"p95_ms":      percentileMS(oldSamples, 95),
					"sql_queries": oldQ,
					"days_count":  len(oldRes.Days),
					"has_more":    oldRes.HasMore,
				},
				"equal": equal,
			})
		}
	}
	if out := os.Getenv("KJ_R67_PERF_OUT"); out != "" {
		docOut := map[string]any{
			"round":             "r67",
			"label":             "after-local-replay",
			"source":            "local store replay of the production segment snapshot (Go store, no HTTP)",
			"snapshot_segments": len(doc.Segments),
			"server_now_ms":     now,
			"location":          "FixedZone CST +8 (production tz_offset_min 480)",
			"reps":              reps,
			"combos":            combos,
			"notes": []string{
				"production HTTP after is NOT measured here: production was still on the pre-change build; re-run runs/r67/perf_prod.py after deploy",
				"timings are in-process store calls on a temp SQLite DB loaded with the read-only production segment snapshot",
				"sql_queries counted with the package test hook recordingDaysQueryHook",
			},
		}
		data, err := json.MarshalIndent(docOut, "", "  ")
		if err != nil {
			t.Fatalf("marshal perf replay: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			t.Fatalf("mkdir perf replay: %v", err)
		}
		if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
			t.Fatalf("write perf replay: %v", err)
		}
		t.Logf("wrote %s", out)
	}
}
