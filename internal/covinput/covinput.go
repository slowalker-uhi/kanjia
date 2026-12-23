// Package covinput assembles the canonical recording-index input used by the
// online events API and the read-only coverage diagnostics (KJ-R57-003).
// There must be exactly one implementation of eligibility (closed, error-free,
// same-lens, inside the recording/archive roots, regular non-empty readable
// file) and window construction so the Go API, the Python guard reference and
// the Rust timeline core all see identical bytes.
package covinput

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kanjia/internal/covcontract"
	"kanjia/internal/store"
)

// FreshMS is how recently an open segment must have received video for
// "pending" to mean "still being written".
const FreshMS = 60 * 1000

// OpenStat is the writer state of one lens, as reported by the recorder.
type OpenStat struct {
	StartMS     int64
	LastVideoMS int64
}

// Options carries the read-only inputs for one assembly pass.
type Options struct {
	Segments func(ctx context.Context, fromMS, toMS int64) ([]store.Segment, error)
	Open     map[string]OpenStat
	Roots    []string
	NowMS    int64
}

// Eligibility records why segments were or were not counted. It is reported
// (redacted) by the diagnostics and keeps the "index coverage" definition
// auditable.
type Eligibility struct {
	Total      int `json:"segments_total"`
	NotClosed  int `json:"segments_not_closed"`
	HasError   int `json:"segments_error"`
	OutOfRoot  int `json:"segments_out_of_root"`
	Unreadable int `json:"segments_unreadable"`
	Readable   int `json:"segments_readable"`
}

// EventMedia is the full assembly result for one event.
type EventMedia struct {
	EventID      int64
	LensID       string
	LensErr      bool
	RawInput     covcontract.Input
	RawResult    covcontract.Result
	PolicyInput  *covcontract.Input
	PolicyResult *covcontract.Result
	HasPolicy    bool
	// HasEvidence / EvidenceResult cover the raw-evidence window the recorder
	// actually armed for a non-target visible event in AI target mode
	// (KJ-R59-002/R59-005). It is separate from the AI target policy window.
	HasEvidence    bool
	EvidenceInput  *covcontract.Input
	EvidenceResult *covcontract.Result
	ReqFrom        int64
	ReqTo          int64
	Segments       []store.Segment
	PolicySegCount int
	AnchorMS       int64
	AnchorReadable bool
	AnchorQuality  string
	AnchorSource   string
	AnchorReason   string
	Eligibility    Eligibility
	// Fingerprint identifies the event revision + eligible segment identities.
	// The media verification cache uses it to invalidate stale checks.
	Fingerprint string
}

// AnchorFields returns the stored anchor provenance or the legacy/unavailable
// fallback used by the API.
func AnchorFields(e store.Event) (quality, source, reason string) {
	if e.AnchorQuality != "" {
		return e.AnchorQuality, e.AnchorSource, e.AnchorReason
	}
	if e.FirstSeenMS > 0 && e.PolicyMode != "" {
		return "legacy", "legacy_unspecified", "历史事件未记录锚点来源，沿用旧版解码读取时间"
	}
	return "unavailable", "", "缺少可追溯的目标锚点"
}

// CanonicalAnchorMS is the anchor used by the snapshot/clip annotations.
func CanonicalAnchorMS(e store.Event) int64 {
	if e.ClipAnchorMS > 0 {
		return e.ClipAnchorMS
	}
	if e.FirstSeenMS > 0 {
		return e.FirstSeenMS
	}
	return e.StartMS
}

// PolicyWindow returns the media window the applied rule required for an AI
// target event: first-seen minus pre-roll through last-confirm plus post-roll.
func PolicyWindow(e store.Event) (from, to int64) {
	from = e.FirstSeenMS - e.PolicyPreMS
	if from < 0 {
		from = 0
	}
	to = e.LastConfirmMS + e.PolicyPostMS
	return from, to
}

// PathWithinRoots reports whether path is inside one of the configured roots.
// Relative roots are resolved with filepath.Abs; symlinks in the path are
// resolved with EvalSymlinks before comparison so a link cannot escape.
func PathWithinRoots(path string, roots []string) bool {
	if path == "" || len(roots) == 0 {
		return false
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return false
	}
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return false
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(abs)
		if err != nil {
			realRoot = abs
		}
		rel, err := filepath.Rel(realRoot, real)
		if err != nil {
			continue
		}
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return true
	}
	return false
}

// ReadableFile reports whether path is a regular, non-empty, openable file.
func ReadableFile(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// Build assembles raw + policy coverage inputs and results for the given
// events. It performs one SegmentsBetween query per lens for the union range.
func Build(ctx context.Context, events []store.Event, opt Options) []EventMedia {
	out := make([]EventMedia, len(events))
	if len(events) == 0 {
		return out
	}
	if opt.NowMS <= 0 {
		opt.NowMS = time.Now().UnixMilli()
	}
	type lensRange struct{ from, to int64 }
	ranges := map[string]lensRange{}
	for _, e := range events {
		from, to := e.StartMS, e.EndMS
		if e.FirstSeenMS > 0 && e.PolicyMode != "" {
			reqFrom, reqTo := PolicyWindow(e)
			if reqFrom > 0 && reqFrom < from {
				from = reqFrom
			}
			if reqTo > to {
				to = reqTo
			}
		}
		if e.EvidenceToMS > e.EvidenceFromMS && e.EvidenceFromMS > 0 {
			if e.EvidenceFromMS < from {
				from = e.EvidenceFromMS
			}
			if e.EvidenceToMS > to {
				to = e.EvidenceToMS
			}
		}
		r, ok := ranges[e.LensID]
		if !ok {
			ranges[e.LensID] = lensRange{from, to}
			continue
		}
		if from < r.from {
			r.from = from
		}
		if to > r.to {
			r.to = to
		}
		ranges[e.LensID] = r
	}
	byLens := map[string][]store.Segment{}
	lensErr := map[string]bool{}
	for lensID, r := range ranges {
		if opt.Segments == nil {
			lensErr[lensID] = true
			continue
		}
		segs, err := opt.Segments(ctx, r.from, r.to)
		if err != nil {
			lensErr[lensID] = true
			continue
		}
		for _, sg := range segs {
			if sg.LensID == lensID {
				byLens[lensID] = append(byLens[lensID], sg)
			}
		}
	}
	for i := range events {
		e := events[i]
		em := EventMedia{EventID: e.ID, LensID: e.LensID}
		em.AnchorMS = CanonicalAnchorMS(e)
		em.AnchorQuality, em.AnchorSource, em.AnchorReason = AnchorFields(e)
		reqFrom, reqTo := PolicyWindow(e)
		em.ReqFrom, em.ReqTo = reqFrom, reqTo
		em.HasPolicy = e.PolicyMode != "" && e.FirstSeenMS > 0 && e.LastConfirmMS > 0 && reqTo > reqFrom
		em.HasEvidence = e.EvidenceToMS > e.EvidenceFromMS && e.EvidenceFromMS > 0
		if lensErr[e.LensID] {
			em.LensErr = true
			em.RawResult = covcontract.Result{Status: "unknown"}
			if em.HasPolicy {
				em.PolicyResult = &covcontract.Result{Status: "unknown", RequiredFromMS: reqFrom, RequiredToMS: reqTo, RequiredMS: reqTo - reqFrom, PreState: "unknown"}
			}
			if em.HasEvidence {
				em.EvidenceResult = &covcontract.Result{Status: "unknown", RequiredFromMS: e.EvidenceFromMS, RequiredToMS: e.EvidenceToMS, RequiredMS: e.EvidenceToMS - e.EvidenceFromMS, PreState: "unknown"}
			}
			out[i] = em
			continue
		}
		// Event-scoped eligibility (KJ-R60-005): only segments intersecting the
		// event's own body/policy/evidence range count for this event. A distant
		// event on the same lens page must not change this event's eligibility
		// or fingerprint.
		evFrom, evTo := e.StartMS, e.EndMS
		if em.HasPolicy && reqFrom < evFrom {
			evFrom = reqFrom
		}
		if em.HasPolicy && reqTo > evTo {
			evTo = reqTo
		}
		if em.HasEvidence {
			if e.EvidenceFromMS < evFrom {
				evFrom = e.EvidenceFromMS
			}
			if e.EvidenceToMS > evTo {
				evTo = e.EvidenceToMS
			}
		}
		var intervals []covcontract.Interval
		for _, sg := range byLens[e.LensID] {
			if sg.EndMS <= evFrom || sg.StartMS >= evTo {
				continue
			}
			em.Eligibility.Total++
			if !sg.Closed {
				em.Eligibility.NotClosed++
				continue
			}
			if sg.Error != "" {
				em.Eligibility.HasError++
				continue
			}
			if !PathWithinRoots(sg.Path, opt.Roots) {
				em.Eligibility.OutOfRoot++
				continue
			}
			if !ReadableFile(sg.Path) {
				em.Eligibility.Unreadable++
				continue
			}
			if sg.EndMS <= sg.StartMS {
				em.Eligibility.Unreadable++
				continue
			}
			em.Eligibility.Readable++
			intervals = append(intervals, covcontract.Interval{From: sg.StartMS, To: sg.EndMS})
			em.Segments = append(em.Segments, sg)
			if sg.StartMS <= em.AnchorMS && em.AnchorMS < sg.EndMS {
				em.AnchorReadable = true
			}
			if em.HasPolicy && sg.EndMS > reqFrom && sg.StartMS < reqTo {
				em.PolicySegCount++
			}
		}
		osg, hasOpen := opt.Open[e.LensID]
		openFresh := hasOpen && osg.LastVideoMS > 0 && opt.NowMS-osg.LastVideoMS <= FreshMS
		em.RawInput = covcontract.Input{
			RequiredFromMS: e.StartMS, RequiredToMS: e.EndMS, NowMS: opt.NowMS,
			Segments: intervals, OpenStartMS: osg.StartMS, OpenLastVideoMS: osg.LastVideoMS,
			OpenFresh: openFresh,
		}
		em.RawResult = covcontract.Compute(em.RawInput)
		em.Fingerprint = fingerprintOf(e, em.Segments)
		if em.HasPolicy {
			in := covcontract.Input{
				RequiredFromMS: reqFrom, RequiredToMS: reqTo, NowMS: opt.NowMS,
				PreMS: e.PolicyPreMS, Segments: intervals,
				OpenStartMS: osg.StartMS, OpenLastVideoMS: osg.LastVideoMS, OpenFresh: openFresh,
			}
			res := covcontract.Compute(in)
			em.PolicyInput = &in
			em.PolicyResult = &res
		}
		if em.HasEvidence {
			in := covcontract.Input{
				RequiredFromMS: e.EvidenceFromMS, RequiredToMS: e.EvidenceToMS, NowMS: opt.NowMS,
				Segments:    intervals,
				OpenStartMS: osg.StartMS, OpenLastVideoMS: osg.LastVideoMS, OpenFresh: openFresh,
			}
			res := covcontract.Compute(in)
			em.EvidenceInput = &in
			em.EvidenceResult = &res
		}
		out[i] = em
	}
	return out
}

func fingerprintOf(e store.Event, segs []store.Segment) string {
	h := sha256.New()
	fmt.Fprintf(h, "e:%d:%d:%d:%d:%d:%d:%d:%s:%d:%d:%s:%d:%s:%d:%d:%d:%d:%s\n",
		e.ID, e.StartMS, e.EndMS, e.FirstSeenMS, e.ConfirmMS, e.LastConfirmMS,
		e.PolicyPreMS, e.PolicyMode, e.PolicyPostMS, e.PolicyRev,
		e.AnchorQuality, e.ClipAnchorMS, e.ClipStatus, e.ClipBytes, e.ClipUpdatedMS,
		e.EvidenceFromMS, e.EvidenceToMS, e.RecordIntent)
	for _, sg := range segs {
		stamp := ""
		if st, err := os.Stat(sg.Path); err == nil {
			stamp = fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
		}
		fmt.Fprintf(h, "s:%d:%d:%d:%d:%s\n", sg.ID, sg.StartMS, sg.EndMS, sg.Bytes, stamp)
	}
	return hex.EncodeToString(h.Sum(nil))
}
