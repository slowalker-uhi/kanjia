package store

import (
	"context"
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
	query := `SELECT lens_id, COUNT(*) FROM segments WHERE start_ms < ? AND end_ms > ? AND start_ms <= ?`
	args := []any{q.DayEndMS, q.DayStartMS, q.NowMS}
	if len(q.LensIDs) > 0 {
		query += ` AND lens_id IN (` + placeholders(len(q.LensIDs)) + `)`
		for _, id := range q.LensIDs {
			args = append(args, id)
		}
	}
	query += ` GROUP BY lens_id ORDER BY lens_id`
	rows, err := s.query(ctx, query, args...)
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

// RecordingDays walks local days backwards from ToMS (never past now) to the
// day containing FromMS, running one SegmentDayCounts query per day. The walk
// is bounded by the caller's range (at most 400 days) and stops as soon as
// Limit days plus one older day are known.
func (s *Store) RecordingDays(ctx context.Context, q RecordingDaysQuery) (RecordingDaysResult, error) {
	res := RecordingDaysResult{Days: []RecordingDay{}}
	if q.Limit <= 0 || q.FromMS < 0 || q.ToMS <= q.FromMS {
		return res, nil
	}
	loc := q.Location
	if loc == nil {
		loc = time.Local
	}
	nowMS := q.NowMS
	if nowMS <= 0 {
		nowMS = time.Now().UnixMilli()
	}
	// A day that starts after now never appears: an open segment whose end_ms
	// runs past midnight must not create tomorrow's date.
	endMS := q.ToMS
	if endMS > nowMS {
		endMS = nowMS
	}
	if endMS < q.FromMS {
		return res, nil
	}
	fromDay := localDayStart(q.FromMS, loc).UnixMilli()
	cur := localDayStart(endMS, loc)
	if q.BeforeSet && cur.UnixMilli() >= q.BeforeMS {
		cur = prevLocalDayStart(time.UnixMilli(q.BeforeMS).In(loc), loc)
	}
	for cur.UnixMilli() >= fromDay {
		next := nextLocalDayStart(cur, loc)
		counts, err := s.SegmentDayCounts(ctx, SegmentDayQuery{
			DayStartMS: cur.UnixMilli(),
			DayEndMS:   next.UnixMilli(),
			NowMS:      nowMS,
			LensIDs:    q.LensIDs,
		})
		if err != nil {
			return RecordingDaysResult{}, err
		}
		if len(counts) > 0 {
			if len(res.Days) >= q.Limit {
				res.HasMore = true
				break
			}
			res.Days = append(res.Days, recordingDayOf(cur, counts))
		}
		cur = prevLocalDayStart(cur, loc)
	}
	return res, nil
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
