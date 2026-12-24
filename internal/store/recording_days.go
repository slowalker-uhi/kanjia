package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"
)

// SegmentDayQuery selects the indexed segments that overlap one local calendar
// day. DayStartMS/DayEndMS are the local-day bounds [start, end); NowMS is the
// request time, so rows that start in the future never count.
type SegmentDayQuery struct {
	DayStartMS int64
	DayEndMS   int64
	NowMS      int64
	LensIDs    []string
}

// DaySegmentCount is the number of indexed segment rows of one lens inside a
// local day.
type DaySegmentCount struct {
	LensID string
	Count  int64
}

// SegmentDayCounts counts the segments whose [start_ms, end_ms) intersects
// [DayStartMS, DayEndMS) and whose start_ms is not in the future, grouped by
// lens_id. One bounded SQL query; the rows themselves are never loaded.
func (s *Store) SegmentDayCounts(ctx context.Context, q SegmentDayQuery) ([]DaySegmentCount, error) {
	query := segmentDayCountsSQL(len(q.LensIDs))
	args := []any{q.DayEndMS, q.DayStartMS, q.NowMS}
	for _, id := range q.LensIDs {
		args = append(args, id)
	}
	rows, err := s.recordingDaysReadQuery(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: segment day counts: %w", err)
	}
	defer rows.Close()
	var out []DaySegmentCount
	for rows.Next() {
		var c DaySegmentCount
		if err := rows.Scan(&c.LensID, &c.Count); err != nil {
			return nil, fmt.Errorf("store: scan segment day count: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: segment day counts: %w", err)
	}
	return out, nil
}

// segmentDayCountsSQL is the per-day COUNT statement (the R66 path and the
// chunk row-cap fallback). nLenses adds the optional lens_id IN (...) filter.
func segmentDayCountsSQL(nLenses int) string {
	query := `SELECT lens_id, COUNT(*) FROM segments WHERE start_ms < ? AND end_ms > ? AND start_ms <= ?`
	if nLenses > 0 {
		query += ` AND lens_id IN (` + placeholders(nLenses) + `)`
	}
	return query + ` GROUP BY lens_id ORDER BY lens_id`
}

// RecordingDaysQuery asks for the local calendar days that contain indexed
// segments inside [FromMS, ToMS]. When BeforeSet is true, BeforeMS is the local
// midnight of an exclusive upper date; Location is the calendar to bucket days
// in (nil = time.Local).
type RecordingDaysQuery struct {
	FromMS    int64
	ToMS      int64
	NowMS     int64
	Limit     int
	BeforeMS  int64
	BeforeSet bool
	LensIDs   []string
	Location  *time.Location
}

// RecordingDay is one local day with at least one segment.
type RecordingDay struct {
	Day          string   `json:"day"`
	SegmentCount int64    `json:"segment_count"`
	LensCount    int      `json:"lens_count"`
	Lenses       []string `json:"lenses"`
}

// RecordingDaysResult is the newest-first day page plus whether an older day
// with recordings exists below it.
type RecordingDaysResult struct {
	Days    []RecordingDay
	HasMore bool
}

// Round 67: the day walk is chunked. One bounded row query covers up to
// recordingDaysChunkDays local days, so a 366-day request costs at most 12
// queries instead of 367. A chunk that would load more than
// recordingDaysChunkRowCap rows falls back to the original per-day COUNT walk
// for that chunk (bounded memory, unchanged result).
const recordingDaysChunkDays = 31

// recordingDaysChunkRowCap is a var so tests can shrink it to exercise the
// row-cap fallback without inserting 50k rows.
var recordingDaysChunkRowCap = 50000

// recordingDaysQueryHook, when non-nil, is called for every read query the
// recording-days code issues. Tests use it to count SQL statements; production
// leaves it nil. Tests that set it must not run in parallel.
var recordingDaysQueryHook func(query string)

// recordingDaysReadQuery is s.query plus the test-only statement hook.
func (s *Store) recordingDaysReadQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if recordingDaysQueryHook != nil {
		recordingDaysQueryHook(query)
	}
	return s.query(ctx, query, args...)
}

// segmentSpanRow is the three columns the chunk scan needs to bucket a segment
// into local days in Go.
type segmentSpanRow struct {
	lensID  string
	startMS int64
	endMS   int64
}

// segmentSpansSQL is the chunk statement: one bounded row query per chunk of
// local days. nLenses adds the optional lens_id IN (...) filter.
func segmentSpansSQL(nLenses int) string {
	query := `SELECT lens_id, start_ms, end_ms FROM segments WHERE start_ms < ? AND end_ms > ? AND start_ms <= ?`
	if nLenses > 0 {
		query += ` AND lens_id IN (` + placeholders(nLenses) + `)`
	}
	return query + ` LIMIT ?`
}

// segmentSpansInRange loads the segments that overlap [chunkStartMS, chunkEndMS)
// and whose start_ms is not in the future, bounded by recordingDaysChunkRowCap
// rows. overflow reports that at least one more row exists, so the caller must
// use the per-day COUNT path for this chunk instead of the partial rows.
func (s *Store) segmentSpansInRange(ctx context.Context, chunkStartMS, chunkEndMS, nowMS int64, lensIDs []string) (rows []segmentSpanRow, overflow bool, err error) {
	query := segmentSpansSQL(len(lensIDs))
	args := []any{chunkEndMS, chunkStartMS, nowMS}
	for _, id := range lensIDs {
		args = append(args, id)
	}
	// No ORDER BY: the bucket walk only needs the full set, and dropping the
	// sort lets the lens-filtered query stay a plain idx_segments_lens_start
	// range scan. LIMIT cap+1 is only the overflow probe.
	args = append(args, recordingDaysChunkRowCap+1)
	rs, err := s.recordingDaysReadQuery(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("store: segment spans: %w", err)
	}
	defer rs.Close()
	rows = make([]segmentSpanRow, 0, 256)
	for rs.Next() {
		var r segmentSpanRow
		if err := rs.Scan(&r.lensID, &r.startMS, &r.endMS); err != nil {
			return nil, false, fmt.Errorf("store: scan segment span: %w", err)
		}
		rows = append(rows, r)
		if len(rows) > recordingDaysChunkRowCap {
			overflow = true
			break
		}
	}
	if err := rs.Err(); err != nil {
		return nil, false, fmt.Errorf("store: segment spans: %w", err)
	}
	if overflow {
		return nil, true, nil
	}
	return rows, false, nil
}

// RecordingDays returns the local calendar days that contain indexed segments
// inside the requested window, newest first. Each chunk of up to 31 local days
// is answered by one bounded row query and bucketed in Go by local midnight
// (time.Date, so DST days keep their real length); a chunk over the row cap
// falls back to one SegmentDayCounts query per day. The walk stops as soon as
// Limit days plus one older day are known.
func (s *Store) RecordingDays(ctx context.Context, q RecordingDaysQuery) (RecordingDaysResult, error) {
	res := RecordingDaysResult{Days: []RecordingDay{}}
	if q.Limit <= 0 || q.FromMS < 0 || q.ToMS <= q.FromMS {
		return res, nil
	}
	loc, nowMS, fromDay, cur, ok := recordingDaysWindow(q)
	if !ok {
		return res, nil
	}
	for cur.UnixMilli() >= fromDay.UnixMilli() {
		chunkFirst := cur
		for i := 1; i < recordingDaysChunkDays; i++ {
			prev := prevLocalDayStart(chunkFirst, loc)
			if prev.UnixMilli() < fromDay.UnixMilli() {
				break
			}
			chunkFirst = prev
		}
		chunkEnd := nextLocalDayStart(cur, loc)
		rows, overflow, err := s.segmentSpansInRange(ctx, chunkFirst.UnixMilli(), chunkEnd.UnixMilli(), nowMS, q.LensIDs)
		if err != nil {
			return RecordingDaysResult{}, err
		}
		var stop bool
		if overflow {
			stop, err = s.recordingDaysPerDay(ctx, q, nowMS, chunkFirst, cur, loc, &res)
		} else {
			stop = appendChunkDays(&res, rows, chunkFirst, cur, loc, q.Limit)
		}
		if err != nil {
			return RecordingDaysResult{}, err
		}
		if stop {
			break
		}
		if chunkFirst.UnixMilli() <= fromDay.UnixMilli() {
			break
		}
		cur = prevLocalDayStart(chunkFirst, loc)
	}
	return res, nil
}

// recordingDaysByDay is the pre-R67 whole-range per-day walk. RecordingDays
// only uses it per chunk as the row-cap fallback; the equivalence tests call
// it directly as the reference implementation.
func (s *Store) recordingDaysByDay(ctx context.Context, q RecordingDaysQuery) (RecordingDaysResult, error) {
	res := RecordingDaysResult{Days: []RecordingDay{}}
	if q.Limit <= 0 || q.FromMS < 0 || q.ToMS <= q.FromMS {
		return res, nil
	}
	loc, nowMS, fromDay, cur, ok := recordingDaysWindow(q)
	if !ok {
		return res, nil
	}
	if _, err := s.recordingDaysPerDay(ctx, q, nowMS, fromDay, cur, loc, &res); err != nil {
		return RecordingDaysResult{}, err
	}
	return res, nil
}

// recordingDaysPerDay walks the local days from last (newest) down to first
// (oldest), one SegmentDayCounts query per day. It returns true when it stopped
// because Limit days were collected and one more non-empty day exists
// (res.HasMore is then true).
func (s *Store) recordingDaysPerDay(ctx context.Context, q RecordingDaysQuery, nowMS int64, first, last time.Time, loc *time.Location, res *RecordingDaysResult) (bool, error) {
	for cur := last; cur.UnixMilli() >= first.UnixMilli(); cur = prevLocalDayStart(cur, loc) {
		next := nextLocalDayStart(cur, loc)
		counts, err := s.SegmentDayCounts(ctx, SegmentDayQuery{
			DayStartMS: cur.UnixMilli(),
			DayEndMS:   next.UnixMilli(),
			NowMS:      nowMS,
			LensIDs:    q.LensIDs,
		})
		if err != nil {
			return false, err
		}
		if len(counts) > 0 {
			if len(res.Days) >= q.Limit {
				res.HasMore = true
				return true, nil
			}
			res.Days = append(res.Days, recordingDayOf(cur, counts))
		}
	}
	return false, nil
}

// recordingDaysWindow resolves the requested window into the oldest local day
// (fromDay) and the newest local day to walk (cur). ok is false when the window
// is empty. Both bounds are local midnights; from/to only pick whole days, the
// days themselves are always counted in full.
func recordingDaysWindow(q RecordingDaysQuery) (loc *time.Location, nowMS int64, fromDay, cur time.Time, ok bool) {
	loc = q.Location
	if loc == nil {
		loc = time.Local
	}
	nowMS = q.NowMS
	if nowMS <= 0 {
		nowMS = time.Now().UnixMilli()
	}
	endMS := q.ToMS
	if endMS > nowMS {
		endMS = nowMS
	}
	if endMS < q.FromMS {
		return loc, nowMS, time.Time{}, time.Time{}, false
	}
	fromDay = localDayStart(q.FromMS, loc)
	cur = localDayStart(endMS, loc)
	if q.BeforeSet && cur.UnixMilli() >= q.BeforeMS {
		cur = prevLocalDayStart(time.UnixMilli(q.BeforeMS).In(loc), loc)
	}
	if cur.UnixMilli() < fromDay.UnixMilli() {
		return loc, nowMS, fromDay, cur, false
	}
	return loc, nowMS, fromDay, cur, true
}

// appendChunkDays buckets the loaded segment spans into local days, newest
// first, and appends them to res. A segment counts on every local day it
// overlaps, so a segment crossing midnight lands on both days; days are whole
// local days, matching the per-day COUNT query. It returns true when the limit
// was reached and HasMore was set.
func appendChunkDays(res *RecordingDaysResult, rows []segmentSpanRow, first, last time.Time, loc *time.Location, limit int) bool {
	dayStarts := make([]time.Time, 0, recordingDaysChunkDays)
	for d := first; d.UnixMilli() <= last.UnixMilli(); d = nextLocalDayStart(d, loc) {
		dayStarts = append(dayStarts, d)
	}
	if len(dayStarts) == 0 {
		return false
	}
	index := make(map[int64]int, len(dayStarts))
	for i, d := range dayStarts {
		index[d.UnixMilli()] = i
	}
	firstMS := dayStarts[0].UnixMilli()
	lastMS := dayStarts[len(dayStarts)-1].UnixMilli()
	counts := make([]map[string]int64, len(dayStarts))
	for _, r := range rows {
		startDay := localDayStart(r.startMS, loc)
		if startDay.UnixMilli() < firstMS {
			startDay = dayStarts[0]
		}
		// end_ms is exclusive: a segment ending exactly at midnight does not
		// touch the next day.
		endDay := localDayStart(r.endMS-1, loc)
		if endDay.UnixMilli() > lastMS {
			endDay = dayStarts[len(dayStarts)-1]
		}
		from, okFrom := index[startDay.UnixMilli()]
		to, okTo := index[endDay.UnixMilli()]
		if !okFrom || !okTo || from > to {
			continue
		}
		for i := from; i <= to; i++ {
			m := counts[i]
			if m == nil {
				m = make(map[string]int64)
				counts[i] = m
			}
			m[r.lensID]++
		}
	}
	for i := len(dayStarts) - 1; i >= 0; i-- {
		if len(counts[i]) == 0 {
			continue
		}
		if len(res.Days) >= limit {
			res.HasMore = true
			return true
		}
		cs := make([]DaySegmentCount, 0, len(counts[i]))
		for lens, n := range counts[i] {
			cs = append(cs, DaySegmentCount{LensID: lens, Count: n})
		}
		res.Days = append(res.Days, recordingDayOf(dayStarts[i], cs))
	}
	return false
}

// recordingDayOf folds the per-lens counts of one day into its response row.
// Lenses are sorted so repeated requests always list them in the same order.
func recordingDayOf(dayStart time.Time, counts []DaySegmentCount) RecordingDay {
	lenses := make([]string, 0, len(counts))
	var total int64
	for _, c := range counts {
		lenses = append(lenses, c.LensID)
		total += c.Count
	}
	sort.Strings(lenses)
	return RecordingDay{
		Day:          dayStart.Format("2006-01-02"),
		SegmentCount: total,
		LensCount:    len(lenses),
		Lenses:       lenses,
	}
}

// localDayStart returns the local midnight of the day containing ms. It uses
// time.Date rather than subtracting 24h so DST days keep their real length.
func localDayStart(ms int64, loc *time.Location) time.Time {
	t := time.UnixMilli(ms).In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

func prevLocalDayStart(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()-1, 0, 0, 0, 0, loc)
}

func nextLocalDayStart(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
}
