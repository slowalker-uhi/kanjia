package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"kanjia/internal/covinput"
	"kanjia/internal/decode"
	"kanjia/internal/store"
)

// Cover candidate workbench (Round 60, KJ-R60-001/002/003).
//
// The event detail page can ask for a bounded set of candidate frames from
// the event's own readable raw recording (recordings or archive root) or, when
// no raw covers the window, from its verified clip. Candidates are extracted
// on demand, compared with their previous frame (localized change, contrast
// asymmetry) and scored by the Rust cover-score helper when available with a
// Go fallback. The current cover stays untouched until the user explicitly
// applies a candidate; the applied candidate is published with a CAS on the
// event's thumb revision and can be undone for a short TTL.

var (
	// ErrCoverStale means the event cover changed after the job was created or
	// after it was applied, so the candidate cannot be published/undone.
	ErrCoverStale = errors.New("cover job is stale")
	// ErrCoverUndoUnavailable means the previous cover is no longer available.
	ErrCoverUndoUnavailable = errors.New("cover undo is not available")
	// ErrCoverBusy means the bounded candidate queue is full.
	ErrCoverBusy = errors.New("cover candidate queue is busy")
)

const (
	coverJobTTL        = 10 * time.Minute
	coverUndoTTL       = 10 * time.Minute
	coverMaxCandidates = 6
	coverJobTimeout    = 25 * time.Second
)

// CoverCandidate describes one previewable frame of a cover job.
type CoverCandidate struct {
	Index            int     `json:"index"`
	SourceKind       string  `json:"source_kind"`
	RootAlias        string  `json:"root_alias"`
	RelativeOffsetMS int64   `json:"relative_offset_ms"`
	EventTimeMS      int64   `json:"event_time_ms"`
	TimeQuality      string  `json:"time_quality"`
	Quality          string  `json:"quality"`
	ReasonCode       string  `json:"reason_code"`
	Score            float64 `json:"score"`
	// ScoreHundredths is the quantized decision value (score*100); the manual
	// recommendation and the automatic cover both use the same discrete
	// eligibility fields below (Round 64, KJ-R64-006).
	ScoreHundredths int    `json:"score_hundredths"`
	Eligible        bool   `json:"eligible"`
	Abstain         string `json:"abstain,omitempty"`
	Present         string `json:"present"`
	Recommended     bool   `json:"recommended"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	Engine          string `json:"engine"`
}

// CoverJob is the externally visible state of one bounded candidate task.
type CoverJob struct {
	JobID              string           `json:"job_id"`
	EventID            int64            `json:"event_id"`
	State              string           `json:"state"`
	ReasonCode         string           `json:"reason_code,omitempty"`
	Candidates         []CoverCandidate `json:"candidates,omitempty"`
	Recommended        int              `json:"recommended"`
	AppliedIndex       int              `json:"applied_index"`
	AppliedAtMS        int64            `json:"applied_at_ms,omitempty"`
	UndoUntilMS        int64            `json:"undo_until_ms,omitempty"`
	BaseThumbUpdatedMS int64            `json:"base_thumb_updated_ms"`
	Engine             string           `json:"engine,omitempty"`
	Shadow             string           `json:"shadow,omitempty"`
	Reused             bool             `json:"reused,omitempty"`
	CreatedAtMS        int64            `json:"created_at_ms"`
	UpdatedAtMS        int64            `json:"updated_at_ms"`
	ExpiresAtMS        int64            `json:"expires_at_ms"`
}

type coverJobEntry struct {
	job              CoverJob
	dir              string
	files            []string
	prevPath         string
	prevMeta         store.EventThumbMeta
	prevUpdatedMS    int64
	appliedPath      string
	appliedUpdatedMS int64
	expiresAt        time.Time
}

func (r *Runtime) coverEnsureInit() {
	r.coverInit.Do(func() {
		r.coverJobs = map[string]*coverJobEntry{}
		r.coverSem = make(chan struct{}, 1)
	})
}

func (r *Runtime) coverSweepLocked(now time.Time) {
	for id, e := range r.coverJobs {
		if e.expiresAt.After(now) {
			continue
		}
		for _, f := range e.files {
			_ = os.Remove(f)
		}
		_ = os.RemoveAll(e.dir)
		delete(r.coverJobs, id)
	}
}

// coverEventWindow returns the event's display window extended by its applied
// policy/evidence window.
func coverEventWindow(ev store.Event) (int64, int64) {
	from, to := ev.StartMS, ev.EndMS
	if ev.FirstSeenMS > 0 && ev.PolicyMode != "" {
		pf, pt := covinput.PolicyWindow(ev)
		if pf > 0 && pf < from {
			from = pf
		}
		if pt > to {
			to = pt
		}
	}
	if ev.EvidenceFromMS > 0 && ev.EvidenceToMS > ev.EvidenceFromMS {
		if ev.EvidenceFromMS < from {
			from = ev.EvidenceFromMS
		}
		if ev.EvidenceToMS > to {
			to = ev.EvidenceToMS
		}
	}
	if from < 0 {
		from = 0
	}
	return from, to
}

// RequestCoverCandidates starts (or reuses) a bounded candidate job for one
// event. It returns the job immediately; the job runs in the background with
// at most one worker.
func (r *Runtime) RequestCoverCandidates(ctx context.Context, eventID int64) (CoverJob, error) {
	r.coverEnsureInit()
	ev, err := r.st.GetEvent(ctx, eventID)
	if err != nil {
		return CoverJob{}, err
	}
	now := time.Now()
	r.coverMu.Lock()
	r.coverSweepLocked(now)
	active := 0
	for _, e := range r.coverJobs {
		if e.job.State == "queued" || e.job.State == "running" {
			active++
		}
		if e.job.EventID == eventID && (e.job.State == "queued" || e.job.State == "running" || e.job.State == "ready") {
			j := e.job
			j.Reused = true
			r.coverMu.Unlock()
			return j, nil
		}
	}
	if active >= 2 {
		r.coverMu.Unlock()
		return CoverJob{}, ErrCoverBusy
	}
	jobID := fmt.Sprintf("%d-%d", eventID, now.UnixMilli())
	dir := filepath.Join(r.cfg.ThumbsDir(), "candidates", fmt.Sprintf("%d", eventID), jobID)
	_ = os.MkdirAll(dir, 0o755)
	job := CoverJob{
		JobID: jobID, EventID: eventID, State: "queued",
		Recommended: -1, AppliedIndex: -1,
		BaseThumbUpdatedMS: ev.ThumbUpdatedMS,
		CreatedAtMS:        now.UnixMilli(), UpdatedAtMS: now.UnixMilli(),
		ExpiresAtMS: now.Add(coverJobTTL).UnixMilli(),
	}
	entry := &coverJobEntry{job: job, dir: dir, expiresAt: now.Add(coverJobTTL)}
	r.coverJobs[jobID] = entry
	r.coverMu.Unlock()
	go r.runCoverJob(entry, eventID, ev.LensID)
	return job, nil
}

func (r *Runtime) runCoverJob(entry *coverJobEntry, eventID int64, lensID string) {
	r.coverSem <- struct{}{}
	defer func() { <-r.coverSem }()
	ctx, cancel := context.WithTimeout(context.Background(), coverJobTimeout)
	defer cancel()
	now := time.Now().UnixMilli()
	r.coverMu.Lock()
	entry.job.State = "running"
	entry.job.UpdatedAtMS = now
	jobID := entry.job.JobID
	dir := entry.dir
	r.coverMu.Unlock()

	ev, err := r.st.GetEvent(ctx, eventID)
	if err != nil {
		r.coverFinish(entry, nil, nil, "failed", "event_unavailable", "", "")
		return
	}
	cands, files, state, reason, engine, shadow := r.buildCoverCandidates(ctx, ev, dir, jobID)
	if state == "ready" && len(cands) == 0 {
		state = "no_source"
	}
	// The recommendation is the same discrete rule the Rust helper returns as
	// "recommended": the first eligible candidate with the highest score
	// (Round 64, KJ-R64-006).
	if state == "ready" {
		if recommended := coverBestCandidate(cands); recommended >= 0 {
			cands[recommended].Recommended = true
		}
	}
	r.coverFinish(entry, cands, files, state, reason, engine, shadow)
}

func (r *Runtime) coverFinish(entry *coverJobEntry, cands []CoverCandidate, files []string, state, reason, engine, shadow string) {
	r.coverMu.Lock()
	defer r.coverMu.Unlock()
	entry.job.Candidates = cands
	entry.job.State = state
	entry.job.ReasonCode = reason
	entry.job.Engine = engine
	entry.job.Shadow = shadow
	entry.job.Recommended = -1
	for i := range cands {
		if cands[i].Recommended {
			entry.job.Recommended = i
		}
	}
	entry.files = files
	entry.job.UpdatedAtMS = time.Now().UnixMilli()
}

// GetCoverJob returns a snapshot of one job.
func (r *Runtime) GetCoverJob(eventID int64, jobID string) (CoverJob, bool) {
	r.coverEnsureInit()
	r.coverMu.Lock()
	defer r.coverMu.Unlock()
	r.coverSweepLocked(time.Now())
	e, ok := r.coverJobs[jobID]
	if !ok || e.job.EventID != eventID {
		return CoverJob{}, false
	}
	return e.job, true
}

// CoverCandidateFile returns the on-disk candidate image path for serving.
func (r *Runtime) CoverCandidateFile(eventID int64, jobID string, idx int) (string, bool) {
	r.coverEnsureInit()
	r.coverMu.Lock()
	defer r.coverMu.Unlock()
	e, ok := r.coverJobs[jobID]
	if !ok || e.job.EventID != eventID || idx < 0 || idx >= len(e.files) {
		return "", false
	}
	return e.files[idx], true
}

type coverFrame struct {
	ms         int64
	rgb        []byte
	w, h       int
	prevRGB    []byte
	sourceKind string
	rootAlias  string
	quality    string
	timeQual   string
	eventTime  int64
	relOffMS   int64
}

// buildCoverCandidates extracts bounded candidate frames and scores them.
func (r *Runtime) buildCoverCandidates(ctx context.Context, ev store.Event, dir, jobID string) ([]CoverCandidate, []string, string, string, string, string) {
	roots := []string{r.cfg.Storage.RecordingsDir}
	if r.cfg.Storage.ArchiveDir != "" {
		roots = append(roots, r.cfg.Storage.ArchiveDir)
	}
	from, to := coverEventWindow(ev)
	if to <= from {
		to = from + 1000
	}
	// Sampling looks a little before/after the display window: the trigger
	// frame is the first motion/detection frame, and the best "subject" frame
	// is often 0.5-2s around it (KJ-R62-002). Coverage semantics are untouched;
	// this only widens the bounded set of frames considered for the cover.
	sampleFrom, sampleTo := from-2000, to+2000
	if sampleFrom < 0 {
		sampleFrom = 0
	}
	anchor := eventAnchorMS(ev)
	segs, err := r.st.SegmentsBetween(ctx, sampleFrom-1, sampleTo+1)
	if err != nil {
		return nil, nil, "failed", "index_query_failed", "", ""
	}
	var raw []store.Segment
	for _, sg := range segs {
		if sg.LensID != ev.LensID || !sg.Closed || sg.Error != "" || sg.EndMS <= sg.StartMS {
			continue
		}
		if !covinput.PathWithinRoots(sg.Path, roots) || !covinput.ReadableFile(sg.Path) {
			continue
		}
		raw = append(raw, sg)
	}
	sort.SliceStable(raw, func(i, j int) bool {
		ai := raw[i].StartMS <= anchor && anchor < raw[i].EndMS
		aj := raw[j].StartMS <= anchor && anchor < raw[j].EndMS
		if ai != aj {
			return ai
		}
		return raw[i].StartMS < raw[j].StartMS
	})
	var frames []coverFrame
	seenMS := map[int64]bool{}
	addRaw := func(sg store.Segment, ms int64) {
		if len(frames) >= coverMaxCandidates || seenMS[ms] || ms < sg.StartMS || ms >= sg.EndMS {
			return
		}
		seenMS[ms] = true
		off := float64(ms-sg.StartMS) / 1000.0
		if off < 0 {
			return
		}
		rgb, w, h, ferr := r.extractFrameAt(ctx, sg.Path, off)
		if ferr != nil || w < 16 || h < 16 || decode.IsConcealment(rgb) {
			return
		}
		var prev []byte
		if off >= 0.5 {
			if p, pw, ph, perr := r.extractFrameAt(ctx, sg.Path, off-0.5); perr == nil && pw == w && ph == h && !decode.IsConcealment(p) {
				prev = p
			}
		}
		// The quality is decided once, by coverDecisionForGrid below, from the
		// quantized decision contract shared with Rust (KJ-R64-006).
		frames = append(frames, coverFrame{
			ms: ms, rgb: rgb, w: w, h: h, prevRGB: prev,
			sourceKind: "raw_anchor", rootAlias: coverRootAlias(sg.Path, roots),
			quality: "", timeQual: "estimated", eventTime: ms, relOffMS: int64(off*1000 + 0.5),
		})
	}
	for si, sg := range raw {
		if si >= 2 || len(frames) >= coverMaxCandidates {
			break
		}
		a := anchor
		if a < sg.StartMS {
			a = sg.StartMS
		}
		if a >= sg.EndMS {
			a = sg.EndMS - 500
		}
		pts := []int64{a, a - 500, a + 500, a - 1000, a + 1000, (sg.StartMS + sg.EndMS) / 2}
		for _, ms := range pts {
			if ms < sampleFrom || ms > sampleTo {
				continue
			}
			addRaw(sg, ms)
		}
	}
	// Clip fallback when no readable raw segment covers the event window.
	if len(frames) == 0 {
		clipRoots := []string{r.cfg.ClipsDir()}
		if (ev.ClipStatus == "ready" || ev.ClipStatus == "partial") && ev.ClipPath != "" &&
			covinput.PathWithinRoots(ev.ClipPath, clipRoots) && covinput.ReadableFile(ev.ClipPath) {
			base := ev.ClipActualFromMS
			tq := "estimated"
			if base <= 0 {
				base = ev.StartMS
				tq = "unknown"
			}
			for _, off := range []float64{0.2, 0.7, 1.2, 1.7, 2.2, 3.0} {
				if len(frames) >= coverMaxCandidates {
					break
				}
				rgb, w, h, ferr := r.extractFrameAt(ctx, ev.ClipPath, off)
				if ferr != nil || w < 16 || h < 16 || decode.IsConcealment(rgb) {
					continue
				}
				et := int64(0)
				if tq == "estimated" {
					et = base + int64(off*1000)
				}
				frames = append(frames, coverFrame{
					ms: et, rgb: rgb, w: w, h: h, sourceKind: "clip_representative", rootAlias: "clip",
					quality: "representative", timeQual: tq, eventTime: et, relOffMS: int64(off*1000 + 0.5),
				})
			}
		}
	}
	if len(frames) == 0 {
		return nil, nil, "no_source", "no_readable_segment", "", ""
	}
	// Go reference decision for every frame (KJ-R64-006): one discrete
	// contract, integer thresholds, shared with the Rust cover-score helper.
	rows := make([]coverEvidenceRow, len(frames))
	for i := range frames {
		cols, rowsN, curGrid, prevGrid := coverLumaGrid(frames[i].rgb, frames[i].prevRGB, frames[i].w, frames[i].h)
		rows[i].cols, rows[i].rows = cols, rowsN
		rows[i].curGrid, rows[i].prevGrid = curGrid, prevGrid
		rows[i].decision = coverDecisionForGrid(curGrid, prevGrid, cols, rowsN)
	}
	// Optional Rust cover-score on the same coarse grids. The helper returns
	// the whole decision for the batch; Go adopts it only when every row is
	// valid and equals its own reference decision. Otherwise the Go reference
	// stands for the whole batch and the fallback is counted.
	engine, shadow, fallbackReason := "go", "unavailable", ""
	if batch, ok := coverScoreBatchOf(rows); ok {
		started := time.Now()
		out, why := r.rustCoverScore(ctx, batch)
		latency := time.Since(started)
		diverged := false
		if why == "" {
			if mismatch := coverAdoptBatch(rows, out); mismatch == "" {
				for i := range rows {
					rows[i].decision = coverDecisionFromRow(out.Results[i])
				}
				engine, shadow = "rust", "matched"
			} else {
				diverged = true
				why = "mismatch_" + mismatch
			}
		}
		if engine != "rust" {
			fallbackReason = why
			switch {
			case diverged:
				shadow = "diverged"
			case why == "helper_absent":
				shadow = "unavailable"
			default:
				shadow = "fallback"
			}
		}
		coverScoreCounters.record(rows, engine, shadow, fallbackReason, latency)
	} else {
		coverScoreCounters.record(rows, engine, shadow, "invalid_input", 0)
	}
	var cands []CoverCandidate
	var files []string
	for i := range frames {
		f := frames[i]
		frame := decode.Frame{RGB: f.rgb, W: f.w, H: f.h, At: time.UnixMilli(f.ms)}
		data, encErr := encodeJPEG(frame, nil, 80)
		if encErr != nil {
			continue
		}
		if vr := r.verifier().Verify(ctx, data); !vr.OK {
			continue
		}
		idx := len(cands)
		path := filepath.Join(dir, fmt.Sprintf("%s-%d.jpg", jobID, idx))
		if werr := os.WriteFile(path, data, 0o644); werr != nil {
			continue
		}
		files = append(files, path)
		d := rows[i].decision
		quality := f.quality
		if quality == "" {
			quality = d.Quality
		}
		reason := d.Reason
		if reason == "" {
			reason = "uncertain"
		}
		cands = append(cands, CoverCandidate{
			Index: idx, SourceKind: f.sourceKind, RootAlias: f.rootAlias,
			RelativeOffsetMS: f.relOffMS, EventTimeMS: f.eventTime, TimeQuality: f.timeQual,
			Quality: quality, ReasonCode: reason, Score: float64(d.ScoreHundredths) / 100,
			ScoreHundredths: d.ScoreHundredths, Eligible: d.Eligible, Abstain: d.Abstain,
			Present: d.Present, Width: f.w, Height: f.h, Engine: engine,
		})
	}
	if len(cands) == 0 {
		return nil, nil, "no_source", "no_encodable_frame", engine, shadow
	}
	return cands, files, "ready", "", engine, shadow
}

func coverRootAlias(path string, roots []string) string {
	if len(roots) > 0 && covinput.PathWithinRoots(path, roots[:1]) {
		return "recordings"
	}
	if len(roots) > 1 && covinput.PathWithinRoots(path, roots[1:2]) {
		return "archive"
	}
	return "unknown"
}

// coverLumaGrid builds the coarse luma grids (cell 8px) shared with the Rust
// cover-score helper.
func coverLumaGrid(cur, prev []byte, w, h int) (int, int, []int, []int) {
	// The Rust cover-score contract bounds grids to 64x64 cells; scale the
	// cell size for high-resolution frames so both engines see the same grid.
	cell := 8
	if c := (w + 63) / 64; c > cell {
		cell = c
	}
	if c := (h + 63) / 64; c > cell {
		cell = c
	}
	cols, rows := w/cell, h/cell
	if cols < 2 || rows < 2 || len(cur) < w*h*3 {
		return 0, 0, nil, nil
	}
	lmat := func(rgb []byte) []int {
		out := make([]int, cols*rows)
		if len(rgb) < w*h*3 {
			return out
		}
		for cy := 0; cy < rows; cy++ {
			for cx := 0; cx < cols; cx++ {
				sum := 0
				for y := cy * cell; y < (cy+1)*cell; y++ {
					for x := cx * cell; x < (cx+1)*cell; x++ {
						i := (y*w + x) * 3
						sum += (int(rgb[i])*299 + int(rgb[i+1])*587 + int(rgb[i+2])*114) / 1000
					}
				}
				out[cy*cols+cx] = sum / (cell * cell)
			}
		}
		return out
	}
	curG := lmat(cur)
	if len(prev) < w*h*3 {
		return cols, rows, curG, nil
	}
	return cols, rows, curG, lmat(prev)
}

// coverDecision is the single discrete cover decision contract shared by the
// Go reference implementation and the Rust cover-score helper
// (cover_score_protocol=3, Round 64 KJ-R64-006). Every threshold is an
// integer comparison on quantized values, so the two engines cannot disagree
// because of float rounding:
//
//	changed_thousandths = floor(changedN * 1000 / cells)
//	region_thousandths  = floor(regionN  * 1000 / cells)
//	score_hundredths    = floor((10000*regionN + 4000*changedN) / cells)
//	                      +1000 when present == "current",
//	                      -1500 when present == "previous", clamped at 0
//	thresholds: changed >= 10 thousandths (0.01), region >= 5 thousandths
//	(0.005), score > 1000 hundredths (> 10.00)
//	eligible = present == "current" && changed >= 10 && region >= 5 && score > 1000
//	quality  = "motion_nearby" when eligible, "unverified" otherwise
//	abstain  = why the candidate is not eligible: no_reference, no_change,
//	           environment_change, previous_frame, uncertain_present,
//	           low_change, low_region, low_score, invalid_grid
//
// A frame without a reference frame never gets a fabricated one: the
// decision is no_reference with every quantized value 0. The manual
// recommendation (coverBestCandidate) and the automatic cover both use
// Eligible/ScoreHundredths; there is no second rule.
type coverDecision struct {
	OK                 bool
	ChangedThousandths int
	RegionThousandths  int
	ScoreHundredths    int
	Present            string
	Reason             string
	Quality            string
	Eligible           bool
	Abstain            string
}

const (
	coverChangeLumaDelta       = 12
	coverChangedMinThousandths = 10
	coverRegionMinThousandths  = 5
	coverScoreMinHundredths    = 1000
)

// coverDecisionOf mirrors Rust cover_score::decide exactly: same order, same
// branches, same integer arithmetic. cells/changedN/regionN are cell counts;
// present is "current" / "previous" / "uncertain"; haveReference=false
// means the frame has no previous frame to compare with.
func coverDecisionOf(changedN, regionN, cells int, present string, haveReference bool) coverDecision {
	d := coverDecision{Present: "uncertain", Quality: "unverified"}
	if cells <= 0 || changedN < 0 || changedN > cells || regionN < 0 || regionN > changedN {
		d.Reason, d.Abstain = "invalid_grid", "invalid_grid"
		return d
	}
	if !haveReference {
		d.Reason, d.Abstain = "no_reference", "no_reference"
		return d
	}
	d.ChangedThousandths = changedN * 1000 / cells
	d.RegionThousandths = regionN * 1000 / cells
	if changedN == 0 {
		d.Reason, d.Abstain = "no_change", "no_change"
		return d
	}
	if changedN*2 > cells {
		// Most of the frame changed: exposure/night-vision/global shift, not
		// a subject. The caller labels this environment_change.
		d.Reason, d.Abstain = "global_change", "environment_change"
		return d
	}
	switch present {
	case "current", "previous":
		d.Present = present
	default:
		d.Present = "uncertain"
	}
	d.OK = d.RegionThousandths >= coverRegionMinThousandths
	d.ScoreHundredths = coverScoreHundredths(changedN, regionN, cells, d.Present)
	switch d.Present {
	case "current":
		d.Reason = "localized_current"
	case "previous":
		d.Reason = "localized_previous"
	default:
		d.Reason = "uncertain"
	}
	d.Eligible = d.Present == "current" &&
		d.ChangedThousandths >= coverChangedMinThousandths &&
		d.RegionThousandths >= coverRegionMinThousandths &&
		d.ScoreHundredths > coverScoreMinHundredths
	if d.Eligible {
		d.Quality = "motion_nearby"
		return d
	}
	switch {
	case d.Present == "previous":
		d.Abstain = "previous_frame"
	case d.Present == "uncertain":
		d.Abstain = "uncertain_present"
	case d.ChangedThousandths < coverChangedMinThousandths:
		d.Abstain = "low_change"
	case d.RegionThousandths < coverRegionMinThousandths:
		d.Abstain = "low_region"
	default:
		d.Abstain = "low_score"
	}
	return d
}

// coverScoreHundredths mirrors Rust cover_score::score_hundredths.
func coverScoreHundredths(changedN, regionN, cells int, present string) int {
	if cells <= 0 || changedN <= 0 || changedN*2 > cells {
		return 0
	}
	s := (10000*regionN + 4000*changedN) / cells
	switch present {
	case "current":
		s += 1000
	case "previous":
		s -= 1500
	}
	if s < 0 {
		return 0
	}
	return s
}

// coverPresentOf mirrors Rust cover_score::present_of: compare the inside
// mean against the outside mean per frame with a margin of 2 luma levels,
// multiplied through by nIn*nOut so no rounding is involved.
func coverPresentOf(inCur, inPrev, outCur, outPrev int64, nIn, nOut int) string {
	if nIn <= 0 || nOut <= 0 {
		return "uncertain"
	}
	ni, no := int64(nIn), int64(nOut)
	den := ni * no
	a := coverAbs64(inCur*no - outCur*ni)
	b := coverAbs64(inPrev*no - outPrev*ni)
	switch {
	case a > b+2*den:
		return "current"
	case b > a+2*den:
		return "previous"
	}
	return "uncertain"
}

func coverAbs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func coverAbsInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// coverDecisionForGrid computes the Go reference decision for one candidate
// grid pair. prev == nil (or a grid of the wrong length) means the frame has
// no reference frame.
func coverDecisionForGrid(cur, prev []int, cols, rows int) coverDecision {
	if cols < 2 || rows < 2 || cols > 64 || rows > 64 {
		return coverDecisionOf(0, 0, 0, "uncertain", true)
	}
	n := cols * rows
	if len(cur) != n {
		return coverDecisionOf(0, 0, 0, "uncertain", true)
	}
	if len(prev) != n {
		return coverDecisionOf(0, 0, n, "uncertain", false)
	}
	changed := make([]bool, n)
	changedN := 0
	for i := 0; i < n; i++ {
		if coverAbsInt(cur[i]-prev[i]) >= coverChangeLumaDelta {
			changed[i] = true
			changedN++
		}
	}
	if changedN == 0 {
		return coverDecisionOf(0, 0, n, "uncertain", true)
	}
	// Largest 4-connected changed component.
	seen := make([]bool, n)
	var best []int
	stack := make([]int, 0, 64)
	for i := 0; i < n; i++ {
		if !changed[i] || seen[i] {
			continue
		}
		seen[i] = true
		stack = append(stack[:0], i)
		var comp []int
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			comp = append(comp, j)
			cx, cy := j%cols, j/cols
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nx, ny := cx+d[0], cy+d[1]
				if nx < 0 || ny < 0 || nx >= cols || ny >= rows {
					continue
				}
				k := ny*cols + nx
				if changed[k] && !seen[k] {
					seen[k] = true
					stack = append(stack, k)
				}
			}
		}
		if len(comp) > len(best) {
			best = comp
		}
	}
	if len(best) == 0 {
		return coverDecisionOf(0, 0, n, "uncertain", true)
	}
	regionN := len(best)
	if changedN*2 > n {
		return coverDecisionOf(changedN, regionN, n, "uncertain", true)
	}
	inSet := make([]bool, n)
	for _, j := range best {
		inSet[j] = true
	}
	var inCur, inPrev, outCur, outPrev int64
	var nIn, nOut int
	for i := 0; i < n; i++ {
		if inSet[i] {
			inCur += int64(cur[i])
			inPrev += int64(prev[i])
			nIn++
		} else {
			outCur += int64(cur[i])
			outPrev += int64(prev[i])
			nOut++
		}
	}
	present := coverPresentOf(inCur, inPrev, outCur, outPrev, nIn, nOut)
	return coverDecisionOf(changedN, regionN, n, present, true)
}

// coverDecisionFromRow turns one validated helper row into a decision. The
// caller has already checked the row equals the Go reference decision.
func coverDecisionFromRow(rr coverScoreResult) coverDecision {
	return coverDecision{
		OK:                 rr.OK,
		ChangedThousandths: rr.ChangedThousandths,
		RegionThousandths:  rr.RegionThousandths,
		ScoreHundredths:    rr.ScoreHundredths,
		Present:            rr.Present,
		Reason:             rr.Reason,
		Quality:            rr.Quality,
		Eligible:           rr.Eligible,
		Abstain:            rr.Abstain,
	}
}

// coverAdoptBatch checks the helper's whole batch against the Go reference
// decision. It returns "" when the batch can be adopted as one unit, or the
// first mismatch kind: protocol, row_count, id, duplicate_id, decision,
// float, recommended. Any mismatch makes Go keep its own reference decision
// for the whole batch (all-or-nothing).
func coverAdoptBatch(rows []coverEvidenceRow, out coverScoreOut) string {
	if out.Protocol != 1 || out.CoverScoreProtocol != coverScoreProtocol {
		return "protocol"
	}
	if len(out.Results) != len(rows) {
		return "row_count"
	}
	// Duplicate IDs are rejected before the ordering check so a repeated row
	// is reported as such instead of as a plain id mismatch.
	seen := make(map[int64]bool, len(rows))
	for i := range out.Results {
		if seen[out.Results[i].ID] {
			return "duplicate_id"
		}
		seen[out.Results[i].ID] = true
	}
	for i := range rows {
		rr := out.Results[i]
		if rr.ID != int64(i+1) {
			return "id"
		}
		ref := rows[i].decision
		if rr.OK != ref.OK || rr.Present != ref.Present || rr.Reason != ref.Reason ||
			rr.Quality != ref.Quality || rr.Eligible != ref.Eligible || rr.Abstain != ref.Abstain ||
			rr.ChangedThousandths != ref.ChangedThousandths ||
			rr.RegionThousandths != ref.RegionThousandths ||
			rr.ScoreHundredths != ref.ScoreHundredths {
			return "decision"
		}
		if !finiteFloat(rr.ChangedRatio) || !finiteFloat(rr.RegionRatio) || !finiteFloat(rr.Score) ||
			absFloat(rr.ChangedRatio-float64(ref.ChangedThousandths)/1000) > 1e-9 ||
			absFloat(rr.RegionRatio-float64(ref.RegionThousandths)/1000) > 1e-9 ||
			absFloat(rr.Score-float64(ref.ScoreHundredths)/100) > 1e-9 {
			return "float"
		}
	}
	want := int64(0)
	if idx := coverBestRow(rows); idx >= 0 {
		want = int64(idx + 1)
	}
	if out.Recommended != want {
		return "recommended"
	}
	return ""
}

// coverBestRow returns the index of the recommended row: the first eligible
// row with the highest ScoreHundredths, or -1 when nothing is eligible.
func coverBestRow(rows []coverEvidenceRow) int {
	best, bestScore := -1, 0
	for i := range rows {
		d := rows[i].decision
		if !d.Eligible || d.ScoreHundredths <= bestScore {
			continue
		}
		best, bestScore = i, d.ScoreHundredths
	}
	return best
}

// coverBestCandidate is the same rule over the candidate list, so the manual
// recommendation and the automatic cover share one eligibility contract.
func coverBestCandidate(cands []CoverCandidate) int {
	best, bestScore := -1, 0
	for i := range cands {
		if !cands[i].Eligible || cands[i].ScoreHundredths <= bestScore {
			continue
		}
		best, bestScore = i, cands[i].ScoreHundredths
	}
	return best
}

type coverScoreCandidate struct {
	ID   int64  `json:"id"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
	Cur  []int  `json:"cur"`
	Prev *[]int `json:"prev,omitempty"`
}

type coverScoreBatch struct {
	Protocol   int                   `json:"protocol"`
	Candidates []coverScoreCandidate `json:"candidates"`
}

// coverScoreProtocol is the cover-score decision protocol this Go side
// speaks (v3: quantized integer decision fields). The envelope protocol stays
// 1; an older helper answering with v2 is rejected and the whole batch falls
// back to the Go reference decision.
const coverScoreProtocol = 3

type coverScoreResult struct {
	ID                 int64   `json:"id"`
	OK                 bool    `json:"ok"`
	ChangedRatio       float64 `json:"changed_ratio"`
	RegionRatio        float64 `json:"region_ratio"`
	Present            string  `json:"present"`
	Score              float64 `json:"score"`
	Reason             string  `json:"reason"`
	ChangedThousandths int     `json:"changed_thousandths"`
	RegionThousandths  int     `json:"region_thousandths"`
	ScoreHundredths    int     `json:"score_hundredths"`
	Quality            string  `json:"quality"`
	Eligible           bool    `json:"eligible"`
	Abstain            string  `json:"abstain"`
}

type coverScoreOut struct {
	Protocol           int                `json:"protocol"`
	CoverScoreProtocol int                `json:"cover_score_protocol"`
	Results            []coverScoreResult `json:"results"`
	Recommended        int64              `json:"recommended"`
}

type coverEvidenceRow struct {
	decision coverDecision
	cols     int
	rows     int
	curGrid  []int
	prevGrid []int
}

func coverScoreBatchOf(rows []coverEvidenceRow) (coverScoreBatch, bool) {
	if len(rows) == 0 {
		return coverScoreBatch{}, false
	}
	b := coverScoreBatch{Protocol: 1}
	for i, r := range rows {
		if r.cols < 2 || r.rows < 2 || len(r.curGrid) != r.cols*r.rows {
			return coverScoreBatch{}, false
		}
		cand := coverScoreCandidate{
			ID: int64(i + 1), Cols: r.cols, Rows: r.rows, Cur: r.curGrid,
		}
		if len(r.prevGrid) == len(r.curGrid) {
			prev := r.prevGrid
			cand.Prev = &prev
		}
		b.Candidates = append(b.Candidates, cand)
	}
	return b, true
}

func finiteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// trustedCoverHelper validates the configured media-core helper path.
func trustedCoverHelper(bin string) string {
	if bin == "" || !filepath.IsAbs(bin) {
		return ""
	}
	clean := filepath.Clean(bin)
	real, err := filepath.EvalSymlinks(clean)
	if err != nil || real != clean {
		return ""
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() || st.Mode()&0o022 != 0 || st.Mode()&0o111 == 0 {
		return ""
	}
	for dir := filepath.Dir(real); ; dir = filepath.Dir(dir) {
		dst, derr := os.Stat(dir)
		if derr != nil || !dst.IsDir() || dst.Mode()&0o022 != 0 {
			return ""
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	return real
}

// rustCoverScore runs the trusted Rust helper for one bounded batch. The
// second result is "" on a usable answer, otherwise a classified reason why
// the whole batch must fall back to the Go reference decision: helper_absent,
// input_too_large, encode_failed, timeout, canceled, helper_rejected (exit 2),
// helper_panic (exit 101), helper_failed, output_too_large, invalid_output,
// protocol_mismatch, row_count.
func (r *Runtime) rustCoverScore(ctx context.Context, batch coverScoreBatch) (coverScoreOut, string) {
	bin := trustedCoverHelper(r.cfg.Storage.MediaCoreBin)
	if bin == "" {
		return coverScoreOut{}, "helper_absent"
	}
	payload, err := json.Marshal(batch)
	if err != nil {
		return coverScoreOut{}, "encode_failed"
	}
	if len(payload) > 1<<20 {
		return coverScoreOut{}, "input_too_large"
	}
	return runCoverScoreHelper(ctx, bin, payload, len(batch.Candidates))
}

// runCoverScoreHelper executes an already-trusted helper binary and classifies
// every failure mode as a whole-batch fallback reason instead of a partial
// result.
func runCoverScoreHelper(ctx context.Context, bin string, payload []byte, want int) (coverScoreOut, string) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "cover-score")
	cmd.Stdin = bytes.NewReader(payload)
	var out limitedCoverBuffer
	out.limit = 64 << 10
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if err != nil {
		if cctx.Err() == context.DeadlineExceeded {
			return coverScoreOut{}, "timeout"
		}
		if ctx.Err() != nil {
			return coverScoreOut{}, "canceled"
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			switch ee.ExitCode() {
			case 2:
				return coverScoreOut{}, "helper_rejected"
			case 101:
				return coverScoreOut{}, "helper_panic"
			}
		}
		return coverScoreOut{}, "helper_failed"
	}
	if out.overflow {
		return coverScoreOut{}, "output_too_large"
	}
	var res coverScoreOut
	if err := json.Unmarshal(out.buf.Bytes(), &res); err != nil {
		return coverScoreOut{}, "invalid_output"
	}
	if res.Protocol != 1 || res.CoverScoreProtocol != coverScoreProtocol {
		return coverScoreOut{}, "protocol_mismatch"
	}
	if len(res.Results) != want {
		return coverScoreOut{}, "row_count"
	}
	return res, ""
}

type limitedCoverBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *limitedCoverBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		b.overflow = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

// coverScoreCounters records how the Rust cover-score decision was adopted
// (Round 64, KJ-R64-006): batches, rows, adopted / fallback / diverged,
// per-reason and per-abstain counts, helper latency and the last outcome.
// Process-wide like the verifier stats; CoverScoreStats exposes a snapshot.
type coverScoreStats struct {
	mu              sync.Mutex
	batches         int64
	rows            int64
	adopted         int64
	fallback        int64
	diverged        int64
	eligible        int64
	reasons         map[string]int64
	abstains        map[string]int64
	fallbackReasons map[string]int64
	latencyUS       int64
	latencyMaxUS    int64
	latencySamples  int64
	lastEngine      string
	lastShadow      string
	lastFallback    string
}

var coverScoreCounters = &coverScoreStats{}

// record books one finished batch. shadow is matched (Rust adopted),
// diverged (Rust answered but disagreed with the Go reference) or the
// fallback label; fallbackReason is empty only when the batch was adopted.
func (s *coverScoreStats) record(rows []coverEvidenceRow, engine, shadow, fallbackReason string, latency time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reasons == nil {
		s.reasons = map[string]int64{}
		s.abstains = map[string]int64{}
		s.fallbackReasons = map[string]int64{}
	}
	s.batches++
	s.rows += int64(len(rows))
	for i := range rows {
		d := rows[i].decision
		s.reasons[d.Reason]++
		if d.Abstain != "" {
			s.abstains[d.Abstain]++
		}
		if d.Eligible {
			s.eligible++
		}
	}
	switch shadow {
	case "matched":
		s.adopted++
	case "diverged":
		s.diverged++
		s.fallback++
	default:
		s.fallback++
	}
	if fallbackReason != "" {
		s.fallbackReasons[fallbackReason]++
		s.lastFallback = fallbackReason
	}
	if latency > 0 {
		us := latency.Microseconds()
		s.latencyUS += us
		s.latencySamples++
		if us > s.latencyMaxUS {
			s.latencyMaxUS = us
		}
	}
	s.lastEngine = engine
	s.lastShadow = shadow
}

func copyCoverCounts(src map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (s *coverScoreStats) snapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	avg := int64(0)
	if s.latencySamples > 0 {
		avg = s.latencyUS / s.latencySamples
	}
	return map[string]any{
		"protocol":         coverScoreProtocol,
		"batches":          s.batches,
		"rows":             s.rows,
		"adopted":          s.adopted,
		"fallback":         s.fallback,
		"diverged":         s.diverged,
		"eligible":         s.eligible,
		"reasons":          copyCoverCounts(s.reasons),
		"abstains":         copyCoverCounts(s.abstains),
		"fallback_reasons": copyCoverCounts(s.fallbackReasons),
		"latency_samples":  s.latencySamples,
		"latency_total_us": s.latencyUS,
		"latency_max_us":   s.latencyMaxUS,
		"latency_avg_us":   avg,
		"last_engine":      s.lastEngine,
		"last_shadow":      s.lastShadow,
		"last_fallback":    s.lastFallback,
	}
}

// CoverScoreStats exposes the cover-score decision counters for the system
// info endpoint (adopted, fallback, diverged, decision reasons, latency).
func (r *Runtime) CoverScoreStats() map[string]any {
	return coverScoreCounters.snapshot()
}

// ApplyCoverCandidate publishes candidate idx of jobID as the event's cover.
// The previous cover stays on disk and can be restored until UndoUntilMS.
func (r *Runtime) ApplyCoverCandidate(ctx context.Context, eventID int64, jobID string, idx int) (CoverJob, error) {
	r.coverEnsureInit()
	now := time.Now()
	r.coverMu.Lock()
	r.coverSweepLocked(now)
	e, ok := r.coverJobs[jobID]
	if !ok || e.job.EventID != eventID || e.job.State != "ready" || idx < 0 || idx >= len(e.job.Candidates) || idx >= len(e.files) {
		r.coverMu.Unlock()
		return CoverJob{}, ErrCoverStale
	}
	cand := e.job.Candidates[idx]
	srcPath := e.files[idx]
	baseUpdated := e.job.BaseThumbUpdatedMS
	jobSnap := e.job
	r.coverMu.Unlock()

	ev, err := r.st.GetEvent(ctx, eventID)
	if err != nil {
		return jobSnap, err
	}
	if ev.ThumbState != "ready" || ev.ThumbUpdatedMS != baseUpdated {
		return jobSnap, ErrCoverStale
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return jobSnap, ErrCoverStale
	}
	vr := r.verifier().Verify(ctx, data)
	if !vr.OK {
		return jobSnap, fmt.Errorf("cover candidate rejected: %s", vr.Reason)
	}
	sub := filepath.Join(r.cfg.ThumbsDir(), sanitizeLens(ev.LensID), time.Now().Format("20060102"))
	if err := os.MkdirAll(sub, 0o755); err != nil {
		return jobSnap, err
	}
	dst := filepath.Join(sub, fmt.Sprintf("%d-c%s-%d.jpg", eventID, jobID, idx))
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return jobSnap, err
	}
	if _, werr := f.Write(data); werr != nil {
		f.Close()
		os.Remove(dst)
		return jobSnap, werr
	}
	f.Close()
	frameMS := int64(0)
	if cand.TimeQuality == "estimated" {
		frameMS = cand.EventTimeMS
	}
	meta := store.EventThumbMeta{
		State: "ready", FrameMS: frameMS, Source: cand.SourceKind, SourceOffsetMS: cand.RelativeOffsetMS,
		VerifyEngine: vr.Engine, VerifyMS: vr.ElapsedMS, Quality: cand.Quality, Manual: true,
		Hash: thumbHashOf(data), TimeQuality: cand.TimeQuality,
	}
	okPub, perr := r.st.PublishEventThumbCandidate(ctx, eventID, baseUpdated, dst, meta)
	if perr != nil || !okPub {
		os.Remove(dst)
		if perr != nil {
			return jobSnap, perr
		}
		return jobSnap, ErrCoverStale
	}
	ev2, gerr := r.st.GetEvent(ctx, eventID)
	r.coverMu.Lock()
	if cur, ok2 := r.coverJobs[jobID]; ok2 && cur == e {
		e.prevPath = ev.ThumbPath
		prevTQ := store.ThumbCurTimeQuality(ev.ThumbCurEvidence)
		if prevTQ == "" {
			prevTQ = store.ThumbTimeQuality(ev.ThumbSource, ev.ThumbFrameMS)
		}
		e.prevMeta = store.EventThumbMeta{
			State: ev.ThumbState, Error: ev.ThumbError, FrameMS: ev.ThumbFrameMS, Source: ev.ThumbSource,
			SourceOffsetMS: ev.ThumbSourceOffsetMS, VerifyEngine: ev.ThumbVerifyEngine, VerifyMS: ev.ThumbVerifyMS,
			Quality: ev.ThumbQuality, Manual: ev.ThumbManual, Hash: ev.ThumbHash, TimeQuality: prevTQ,
		}
		e.prevUpdatedMS = ev.ThumbUpdatedMS
		e.appliedPath = dst
		if gerr == nil {
			e.appliedUpdatedMS = ev2.ThumbUpdatedMS
		}
		e.job.AppliedIndex = idx
		e.job.AppliedAtMS = time.Now().UnixMilli()
		e.job.UndoUntilMS = time.Now().Add(coverUndoTTL).UnixMilli()
		e.job.UpdatedAtMS = time.Now().UnixMilli()
		jobSnap = e.job
	}
	r.coverMu.Unlock()
	return jobSnap, nil
}

// UndoCoverCandidate restores the cover that was current before the last
// applied candidate, while the undo TTL holds and the cover still points to
// the applied candidate.
func (r *Runtime) UndoCoverCandidate(ctx context.Context, eventID int64, jobID string) (CoverJob, error) {
	r.coverEnsureInit()
	now := time.Now()
	r.coverMu.Lock()
	r.coverSweepLocked(now)
	e, ok := r.coverJobs[jobID]
	if !ok || e.job.EventID != eventID {
		r.coverMu.Unlock()
		return CoverJob{}, ErrCoverStale
	}
	if e.job.AppliedIndex < 0 || e.job.UndoUntilMS <= 0 || now.UnixMilli() > e.job.UndoUntilMS || e.prevPath == "" {
		r.coverMu.Unlock()
		return e.job, ErrCoverUndoUnavailable
	}
	prevPath := e.prevPath
	prevMeta := e.prevMeta
	// Restoring the previous cover is also an explicit user choice: the cover
	// must not be silently replaced by the next automatic pass (KJ-R62-004).
	prevMeta.Manual = true
	appliedPath := e.appliedPath
	appliedUpdated := e.appliedUpdatedMS
	jobSnap := e.job
	r.coverMu.Unlock()

	ev, err := r.st.GetEvent(ctx, eventID)
	if err != nil {
		return jobSnap, err
	}
	if ev.ThumbState != "ready" || ev.ThumbUpdatedMS != appliedUpdated || ev.ThumbPath != appliedPath {
		return jobSnap, ErrCoverStale
	}
	resolved, _, ferr := safeMediaFile(r.cfg.ThumbsDir(), prevPath)
	if ferr != nil {
		return jobSnap, ErrCoverUndoUnavailable
	}
	okPub, perr := r.st.PublishEventThumbCandidate(ctx, eventID, appliedUpdated, resolved, prevMeta)
	if perr != nil || !okPub {
		if perr != nil {
			return jobSnap, perr
		}
		return jobSnap, ErrCoverStale
	}
	if appliedPath != "" && appliedPath != resolved {
		if safe, _, serr := safeMediaFile(r.cfg.ThumbsDir(), appliedPath); serr == nil {
			_ = os.Remove(safe)
		}
	}
	ev2, gerr := r.st.GetEvent(ctx, eventID)
	r.coverMu.Lock()
	if cur, ok2 := r.coverJobs[jobID]; ok2 && cur == e {
		e.job.AppliedIndex = -1
		e.job.AppliedAtMS = 0
		e.job.UndoUntilMS = 0
		e.appliedPath = ""
		e.appliedUpdatedMS = 0
		if gerr == nil {
			e.job.BaseThumbUpdatedMS = ev2.ThumbUpdatedMS
		}
		e.job.UpdatedAtMS = time.Now().UnixMilli()
		jobSnap = e.job
	}
	r.coverMu.Unlock()
	return jobSnap, nil
}
