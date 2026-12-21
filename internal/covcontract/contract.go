// Package covcontract is the shared recording-coverage interval contract
// (KJ-R54-002). The Go event API, the Python deploy guard and the Rust
// timeline module all implement the same rules over the same golden cases.
//
// Input is always half-open [from,to) milliseconds. Only readable closed
// segments count as coverage. A fresh open writer can extend coverage only for
// a trailing gap that starts at or after the open segment's own start and at
// or before its last valid video timestamp; every other gap is unrecoverable
// even while a writer is healthy.
package covcontract

import "sort"

const (
	MaxMissing      = 8
	MaxGapDetails   = 16
	OpenTailSlackMS = 1500
)

// Interval is a half-open millisecond range.
type Interval struct {
	From int64
	To   int64
}

// Gap is one missing interval with its classification.
type Gap struct {
	From   int64
	To     int64
	Kind   string // unrecoverable | pending
	Reason string // pre_roll_missing | post_roll_missing | recording_gap | writing_tail
}

// Input is the contract input for one event window.
type Input struct {
	RequiredFromMS  int64
	RequiredToMS    int64
	Segments        []Interval
	OpenStartMS     int64
	OpenLastVideoMS int64
	OpenFresh       bool
	NowMS           int64
	PreMS           int64
}

// Result is the contract output for one event window.
type Result struct {
	Status           string // full | partial | pending | none | unknown
	RequiredFromMS   int64
	RequiredToMS     int64
	RequiredMS       int64
	CoveredMS        int64
	Spans            []Interval
	FirstAvailableMS int64
	Missing          [][2]int64
	MissingTruncated bool
	Gaps             []Gap
	GapDetailsTrunc  bool
	PendingTailMS    int64
	UnrecoverableMS  int64
	PreMissingMS     int64
	PreOK            bool
	PendingUntilMS   int64
}

// Normalize clamps intervals to [from,to), sorts them, and merges overlapping or
// touching ranges so duplicate segments are never counted twice.
func Normalize(segments []Interval, from, to int64) []Interval {
	if to <= from {
		return nil
	}
	out := make([]Interval, 0, len(segments))
	for _, s := range segments {
		if s.To <= s.From {
			continue
		}
		a, b := s.From, s.To
		if a < from {
			a = from
		}
		if b > to {
			b = to
		}
		if b > a {
			out = append(out, Interval{From: a, To: b})
		}
	}
	if len(out) == 0 {
		return nil
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	merged := out[:1]
	for _, cur := range out[1:] {
		last := &merged[len(merged)-1]
		if cur.From <= last.To {
			if cur.To > last.To {
				last.To = cur.To
			}
			continue
		}
		merged = append(merged, cur)
	}
	return merged
}

// Compute evaluates one required window against the given coverage.
func Compute(in Input) Result {
	res := Result{
		RequiredFromMS: in.RequiredFromMS,
		RequiredToMS:   in.RequiredToMS,
		Status:         "unknown",
	}
	if in.RequiredToMS <= in.RequiredFromMS {
		return res
	}
	res.RequiredMS = in.RequiredToMS - in.RequiredFromMS
	spans := Normalize(in.Segments, in.RequiredFromMS, in.RequiredToMS)
	res.Spans = spans
	for _, sp := range spans {
		res.CoveredMS += sp.To - sp.From
	}
	if res.CoveredMS > res.RequiredMS {
		res.CoveredMS = res.RequiredMS
	}
	if len(spans) > 0 {
		res.FirstAvailableMS = spans[0].From
	}

	// Missing intervals are the complement of the covered spans.
	cursor := in.RequiredFromMS
	addMissing := func(a, b int64) {
		if b <= a {
			return
		}
		if len(res.Missing) < MaxMissing {
			res.Missing = append(res.Missing, [2]int64{a, b})
		} else {
			res.MissingTruncated = true
		}
		if len(res.Gaps) < MaxGapDetails {
			res.Gaps = append(res.Gaps, classifyGap(in, a, b))
		} else {
			res.GapDetailsTrunc = true
		}
	}
	for _, sp := range spans {
		if sp.From > cursor {
			addMissing(cursor, sp.From)
		}
		if sp.To > cursor {
			cursor = sp.To
		}
	}
	if cursor < in.RequiredToMS {
		addMissing(cursor, in.RequiredToMS)
	}

	preEnd := in.RequiredFromMS + in.PreMS
	if preEnd > in.RequiredToMS {
		preEnd = in.RequiredToMS
	}
	if preEnd > in.RequiredFromMS {
		// Only definitively lost footage counts as a missing pre-roll. A
		// pending writing tail is neither covered nor proven lost; it is
		// reported separately in PendingTailMS and never hides a real gap
		// that closed segments failed to cover.
		for _, g := range res.Gaps {
			if g.Kind != "unrecoverable" {
				continue
			}
			a, b := g.From, g.To
			if a < in.RequiredFromMS {
				a = in.RequiredFromMS
			}
			if b > preEnd {
				b = preEnd
			}
			if b > a {
				res.PreMissingMS += b - a
			}
		}
	}
	res.PreOK = res.PreMissingMS == 0

	for _, g := range res.Gaps {
		if g.Kind == "pending" {
			res.PendingTailMS += g.To - g.From
		} else {
			res.UnrecoverableMS += g.To - g.From
		}
	}

	covered := res.CoveredMS
	req := res.RequiredMS
	switch {
	case covered >= req:
		res.Status = "full"
	case res.UnrecoverableMS > 0:
		if covered <= 0 {
			res.Status = "none"
		} else {
			res.Status = "partial"
		}
	default:
		// Only a fresh, plausible writing tail is missing.
		res.Status = "pending"
		if in.RequiredToMS > in.NowMS {
			res.PendingUntilMS = in.RequiredToMS
		}
	}
	return res
}

func classifyGap(in Input, from, to int64) Gap {
	g := Gap{From: from, To: to}
	pending := in.OpenFresh &&
		in.OpenLastVideoMS > 0 &&
		to == in.RequiredToMS &&
		from >= in.OpenStartMS &&
		from <= in.OpenLastVideoMS+OpenTailSlackMS
	if pending {
		g.Kind = "pending"
		g.Reason = "writing_tail"
		return g
	}
	g.Kind = "unrecoverable"
	switch {
	case from == in.RequiredFromMS:
		g.Reason = "pre_roll_missing"
	case to == in.RequiredToMS:
		g.Reason = "post_roll_missing"
	default:
		g.Reason = "recording_gap"
	}
	return g
}
