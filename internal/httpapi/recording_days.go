package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"kanjia/internal/store"
)

// Recording day aggregation (KJ-R66-001). GET /api/recordings/days answers
// which local calendar days contain indexed segments, newest first. Since R67
// the store reads 31-day chunks with a bounded query and falls back to the
// per-day COUNT for an overflowing chunk. It counts the segments table only:
// no events, no clips, no file scan.
const (
	recordingDaysDefaultLimit = 30
	recordingDaysMaxLimit     = 366
	recordingDaysMaxLenses    = 64
	// recordingDaysDefaultSpanMS is the default window: 366 days back from to.
	recordingDaysDefaultSpanMS = int64(366 * 24 * time.Hour / time.Millisecond)
	// recordingDaysMaxSpanMS caps the requested range without an error: an
	// older `from` is pulled forward to to-400d.
	recordingDaysMaxSpanMS = int64(400 * 24 * time.Hour / time.Millisecond)
)

// recordingDayView is one row of the days array.
type recordingDayView struct {
	Day          string   `json:"day"`
	SegmentCount int64    `json:"segment_count"`
	LensCount    int      `json:"lens_count"`
	Lenses       []string `json:"lenses"`
}

// handleRecordingDays answers GET /api/recordings/days.
func (s *Server) handleRecordingDays(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	nowT := time.Now()
	now := nowT.UnixMilli()

	scope, lenses, lerr := parseRecordingDaysScope(q.Get("lens"), q.Get("lenses"))
	if lerr != nil {
		writeErr(w, lerr)
		return
	}
	from, to, rerr := parseRecordingDaysRange(q.Get("from"), q.Get("to"), now)
	if rerr != nil {
		writeErr(w, rerr)
		return
	}
	limit, lerr := parseRecordingDaysLimit(q.Get("limit"))
	if lerr != nil {
		writeErr(w, lerr)
		return
	}
	var beforeMS int64
	beforeSet := false
	if bs := strings.TrimSpace(q.Get("before")); bs != "" {
		bt, err := time.ParseInLocation("2006-01-02", bs, time.Local)
		if err != nil {
			writeErr(w, errBadRequest("before 需为 YYYY-MM-DD"))
			return
		}
		beforeMS = bt.UnixMilli()
		beforeSet = true
	}

	res, err := s.d.Store.RecordingDays(r.Context(), store.RecordingDaysQuery{
		FromMS: from, ToMS: to, NowMS: now, Limit: limit,
		BeforeMS: beforeMS, BeforeSet: beforeSet, LensIDs: lenses, Location: time.Local,
	})
	if err != nil {
		writeErr(w, err)
		return
	}

	days := make([]recordingDayView, 0, len(res.Days))
	for _, d := range res.Days {
		ls := d.Lenses
		if ls == nil {
			ls = []string{}
		}
		days = append(days, recordingDayView{
			Day: d.Day, SegmentCount: d.SegmentCount, LensCount: d.LensCount, Lenses: ls,
		})
	}
	nextBefore := ""
	if res.HasMore && len(days) > 0 {
		nextBefore = days[len(days)-1].Day
	}
	_, offSec := nowT.Zone()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"timezone":      "local",
		"tz_offset_min": offSec / 60,
		"from_ms":       from,
		"to_ms":         to,
		"scope":         scope,
		"lenses":        lenses,
		"days":          days,
		"has_more":      res.HasMore,
		"next_before":   nextBefore,
	})
}

// parseRecordingDaysScope resolves lens/lenses. The contract (R67):
//   - neither value (empty/whitespace counts as absent) -> scope "all", []
//   - a single non-empty lens=abc -> scope "lens", ["abc"]
//   - lenses=a,b (deduped, first-seen order) -> scope "lenses"
//   - lens and a non-empty lenses -> lenses wins, scope "lenses"
//
// The returned slice is never nil so the JSON is [] rather than null.
func parseRecordingDaysScope(lensS, lensesS string) (string, []string, error) {
	lenses := []string{}
	if raw := strings.TrimSpace(lensesS); raw != "" {
		seen := make(map[string]bool)
		for _, part := range strings.Split(raw, ",") {
			id := strings.TrimSpace(part)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			lenses = append(lenses, id)
		}
		if len(lenses) > recordingDaysMaxLenses {
			return "", nil, errBadRequest("lenses 最多 64 个")
		}
	}
	if len(lenses) == 0 {
		if id := strings.TrimSpace(lensS); id != "" {
			return "lens", []string{id}, nil
		}
		return "all", []string{}, nil
	}
	return "lenses", lenses, nil
}

// parseRecordingDaysRange applies the day API's window rules: to defaults to
// now and is clipped to it; from defaults to to-366d; a span over 400 days is
// pulled forward to to-400d (not an error); from<0 or from>=to is a 400.
func parseRecordingDaysRange(fromS, toS string, now int64) (int64, int64, error) {
	to := now
	if s := strings.TrimSpace(toS); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, 0, errBadRequest("to 不是有效的时间戳")
		}
		to = v
	}
	if to > now {
		to = now
	}
	from := to - recordingDaysDefaultSpanMS
	if s := strings.TrimSpace(fromS); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, 0, errBadRequest("from 不是有效的时间戳")
		}
		from = v
	}
	if from < 0 {
		return 0, 0, errBadRequest("from 不能为负数")
	}
	if from >= to {
		return 0, 0, errBadRequest("时间范围无效：结束时间必须晚于开始时间")
	}
	if to-from > recordingDaysMaxSpanMS {
		from = to - recordingDaysMaxSpanMS
	}
	return from, to, nil
}

// parseRecordingDaysLimit reads limit: default 30, non-numeric is a 400,
// values outside 1..366 are clamped to the nearest edge.
func parseRecordingDaysLimit(s string) (int, error) {
	if strings.TrimSpace(s) == "" {
		return recordingDaysDefaultLimit, nil
	}
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, errBadRequest("limit 不是有效数字")
	}
	if v < 1 {
		v = 1
	}
	if v > recordingDaysMaxLimit {
		v = recordingDaysMaxLimit
	}
	return v, nil
}
