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
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// Gap is one missing interval with its classification.
type Gap struct {
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Kind   string `json:"kind"`   // unrecoverable | pending
	Reason string `json:"reason"` // pre_roll_missing | post_roll_missing | recording_gap | writing_tail
}

// Input is the contract input for one event window.
type Input struct {
	RequiredFromMS  int64      `json:"required_from_ms"`
	RequiredToMS    int64      `json:"required_to_ms"`
	Segments        []Interval `json:"segments"`
	OpenStartMS     int64      `json:"open_start_ms"`
	OpenLastVideoMS int64      `json:"open_last_video_ms"`
	OpenFresh       bool       `json:"open_fresh"`
	NowMS           int64      `json:"now_ms"`
	PreMS           int64      `json:"pre_ms"`
}

// Result is the contract output for one event window.
type Result struct {
	Status         string `json:"status"`
	RequiredFromMS int64  `json:"required_from_ms"`
	RequiredToMS   int64  `json:"required_to_ms"`
	RequiredMS     int64  `json:"required_ms"`
	CoveredMS      int64  `json:"covered_ms"`
	// Spans are emitted as JSON pairs [[from,to],...] to match the Rust
	// timeline module and the Python deploy guard (KJ-R56-003).
	Spans            [][2]int64 `json:"spans"`
	FirstAvailableMS int64      `json:"first_available_ms"`
	Missing          [][2]int64 `json:"missing"`
	MissingTruncated bool       `json:"missing_truncated"`
	Gaps             []Gap      `json:"gaps"`
	GapDetailsTrunc  bool       `json:"gap_details_truncated"`
	PendingTailMS    int64      `json:"pending_tail_ms"`
	UnrecoverableMS  int64      `json:"unrecoverable_ms"`
	PreMissingMS     int64      `json:"pre_missing_ms"`
	PrePendingMS     int64      `json:"pre_pending_ms"`
	PreState         string     `json:"pre_state"`
	PreOK            bool       `json:"pre_ok"`
	PendingUntilMS   int64      `json:"pending_until_ms"`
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
		PreState:       "unknown",
		Spans:          [][2]int64{},
		Missing:        [][2]int64{},
		Gaps:           []Gap{},
	}
	if in.RequiredToMS <= in.RequiredFromMS {
		return res
	}
	res.RequiredMS = in.RequiredToMS - in.RequiredFromMS
	spans := Normalize(in.Segments, in.RequiredFromMS, in.RequiredToMS)
	res.Spans = make([][2]int64, len(spans))
	for i, sp := range spans {
		res.Spans[i] = [2]int64{sp.From, sp.To}
	}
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
	preEnd := in.RequiredFromMS + in.PreMS
	if preEnd > in.RequiredToMS {
		preEnd = in.RequiredToMS
	}
	addMissing := func(a, b int64) {
		if b <= a {
			return
		}
		// Aggregate totals are computed over EVERY gap, not only over the
		// bounded details slice (KJ-R55-003). MaxMissing/MaxGapDetails cap
		// only the output arrays.
		g := classifyGap(in, a, b)
		if g.Kind == "pending" {
			res.PendingTailMS += b - a
			if preEnd > in.RequiredFromMS {
				pa, pb := a, b
				if pa < in.RequiredFromMS {
					pa = in.RequiredFromMS
				}
				if pb > preEnd {
					pb = preEnd
				}
				if pb > pa {
					res.PrePendingMS += pb - pa
				}
			}
		} else {
			res.UnrecoverableMS += b - a
			if preEnd > in.RequiredFromMS {
				pa, pb := a, b
				if pa < in.RequiredFromMS {
					pa = in.RequiredFromMS
				}
				if pb > preEnd {
					pb = preEnd
				}
				if pb > pa {
					res.PreMissingMS += pb - pa
				}
			}
		}
		if len(res.Missing) < MaxMissing {
			res.Missing = append(res.Missing, [2]int64{a, b})
		} else {
			res.MissingTruncated = true
		}
		if len(res.Gaps) < MaxGapDetails {
			res.Gaps = append(res.Gaps, g)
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
	// "Pre-roll satisfied" is a stronger claim than "no unrecoverable gap":
	// a still-writing pending interval overlapping the pre-roll window is
	// not yet evidence of a missing recording, but it is also not satisfied
	// (KJ-R56-002).
	res.PreState = "satisfied"
	if res.PreMissingMS > 0 {
		res.PreState = "missing"
	} else if res.PrePendingMS > 0 {
		res.PreState = "pending"
	}
	res.PreOK = res.PreState == "satisfied"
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
