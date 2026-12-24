package store

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"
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
