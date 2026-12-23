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
	Present          string  `json:"present"`
	Recommended      bool    `json:"recommended"`
	Width            int     `json:"width"`
	Height           int     `json:"height"`
	Engine           string  `json:"engine"`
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
	recommended := -1
	if state == "ready" {
		best := -1.0
		for i := range cands {
			if cands[i].ReasonCode == "localized_current" && cands[i].Present == "current" &&
				cands[i].Score >= 3.0 && cands[i].Score > best {
				best = cands[i].Score
				recommended = i
			}
		}
		if recommended >= 0 {
			cands[recommended].Recommended = true
		}
	}
	r.coverFinish(entry, cands, files, state, reason, engine, shadow)
	_ = recommended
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
		q := "unverified"
		if prev != nil {
			cr, rr, present, ok := coverEvidenceGrid(rgb, prev, w, h)
			if ok && present == "current" && cr >= 0.01 && rr >= 0.005 {
				q = "motion_nearby"
			}
			_ = present
		}
		frames = append(frames, coverFrame{
			ms: ms, rgb: rgb, w: w, h: h, prevRGB: prev,
			sourceKind: "raw_anchor", rootAlias: coverRootAlias(sg.Path, roots),
			quality: q, timeQual: "estimated", eventTime: ms, relOffMS: int64(off*1000 + 0.5),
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
	// Go reference evidence for every frame.
	rows := make([]coverEvidenceRow, len(frames))
	for i := range frames {
		cols, rowsN, curGrid, prevGrid := coverLumaGrid(frames[i].rgb, frames[i].prevRGB, frames[i].w, frames[i].h)
		rows[i].cols, rows[i].rows = cols, rowsN
		rows[i].curGrid, rows[i].prevGrid = curGrid, prevGrid
		if frames[i].prevRGB == nil {
			rows[i].present = "uncertain"
			rows[i].reason = "no_reference"
			continue
		}
		cr, rr, present, ok := coverEvidenceGrid(frames[i].rgb, frames[i].prevRGB, frames[i].w, frames[i].h)
		rows[i].ok, rows[i].changed, rows[i].region, rows[i].present = ok, cr, rr, present
		rows[i].score = coverScoreOf(cr, rr, present)
		rows[i].reason = coverReasonCode(cr, rr, present)
	}
	// Optional Rust cover-score on the same coarse grids.
	engine, shadow := "go", "unavailable"
	if batch, ok := coverScoreBatchOf(rows); ok {
		if out, rok := r.rustCoverScore(ctx, batch); rok && len(out.Results) == len(rows) {
			matched := true
			for i := range rows {
				rr := out.Results[i]
				if rr.ID != int64(i+1) || !finiteFloat(rr.ChangedRatio) || !finiteFloat(rr.RegionRatio) ||
					!finiteFloat(rr.Score) || rr.ChangedRatio < 0 || rr.ChangedRatio > 1 ||
					rr.RegionRatio < 0 || rr.RegionRatio > 1 || rr.Score < 0 || rr.Score > 200 ||
					(rr.Present != "current" && rr.Present != "previous" && rr.Present != "uncertain") ||
					rr.Reason == "" {
					matched = false
					break
				}
				if rr.OK != rows[i].ok || rr.Present != rows[i].present || rr.Reason != rows[i].reason ||
					absFloat(rr.ChangedRatio-rows[i].changed) > 0.01 ||
					absFloat(rr.RegionRatio-rows[i].region) > 0.01 ||
					absFloat(rr.Score-rows[i].score) > 0.01 {
					matched = false
					break
				}
			}
			if matched {
				// KJ-R62-003: the Rust result is the real scoring engine for
				// this batch. Every row takes the Rust values as one unit;
				// any invalid ID/value or divergence above fell back to the Go
				// reference for the whole batch instead.
				for i := range rows {
					rr := out.Results[i]
					rows[i].ok = rr.OK
					rows[i].changed = rr.ChangedRatio
					rows[i].region = rr.RegionRatio
					rows[i].present = rr.Present
					rows[i].score = rr.Score
					rows[i].reason = rr.Reason
				}
				engine, shadow = "rust", "matched"
			} else {
				// Divergence: keep the Go reference result for every row.
				shadow = "diverged"
			}
		} else {
			shadow = "fallback"
		}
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
		reason := rows[i].reason
		if reason == "" {
			reason = "uncertain"
		}
		cands = append(cands, CoverCandidate{
			Index: idx, SourceKind: f.sourceKind, RootAlias: f.rootAlias,
			RelativeOffsetMS: f.relOffMS, EventTimeMS: f.eventTime, TimeQuality: f.timeQual,
			Quality: f.quality, ReasonCode: reason, Score: rows[i].score, Present: rows[i].present,
			Width: f.w, Height: f.h, Engine: engine,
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

// coverEvidenceGrid mirrors the Rust cover_score algorithm: largest connected
// changed region on the luma grid plus a contrast asymmetry between the two
// frames to tell appearance from departure.
func coverEvidenceGrid(cur, prev []byte, w, h int) (changedRatio, regionRatio float64, present string, ok bool) {
	cols, rows, a, b := coverLumaGrid(cur, prev, w, h)
	if cols == 0 || rows == 0 || b == nil {
		return 0, 0, "uncertain", false
	}
	n := cols * rows
	changed := make([]bool, n)
	changedN := 0
	for i := 0; i < n; i++ {
		if absInt(a[i]-b[i]) >= 12 {
			changed[i] = true
			changedN++
		}
	}
	if changedN == 0 {
		return 0, 0, "uncertain", false
	}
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
		return 0, 0, "uncertain", false
	}
	total := float64(n)
	changedRatio = float64(changedN) / total
	regionRatio = float64(len(best)) / total
	if changedRatio > 0.5 {
		return changedRatio, regionRatio, "uncertain", false
	}
	inSet := make([]bool, n)
	for _, j := range best {
		inSet[j] = true
	}
	var inCur, inPrev, outCur, outPrev float64
	var nIn, nOut int
	for i := 0; i < n; i++ {
		if inSet[i] {
			inCur += float64(a[i])
			inPrev += float64(b[i])
			nIn++
		} else {
			outCur += float64(a[i])
			outPrev += float64(b[i])
			nOut++
		}
	}
	dc, dp := 0.0, 0.0
	if nIn > 0 && nOut > 0 {
		dc = absFloat(inCur/float64(nIn) - outCur/float64(nOut))
		dp = absFloat(inPrev/float64(nIn) - outPrev/float64(nOut))
	}
	switch {
	case dc > dp+2.0:
		present = "current"
	case dp > dc+2.0:
		present = "previous"
	default:
		present = "uncertain"
	}
	return changedRatio, regionRatio, present, regionRatio >= 0.005
}

func coverScoreOf(changedRatio, regionRatio float64, present string) float64 {
	if changedRatio > 0.5 || changedRatio <= 0 {
		return 0
	}
	s := 100*regionRatio + 40*changedRatio
	switch present {
	case "current":
		s += 10
	case "previous":
		s -= 15
	}
	if s < 0 {
		s = 0
	}
	return s
}

// coverReasonCode mirrors the Rust cover-score reason codes exactly: the
// rejected states no_change/global_change are distinct from uncertain, and a
// present result keeps its localized_* reason even when ok is false.
func coverReasonCode(changedRatio, regionRatio float64, present string) string {
	if changedRatio == 0 && regionRatio == 0 {
		return "no_change"
	}
	if changedRatio > 0.5 {
		return "global_change"
	}
	switch present {
	case "current":
		return "localized_current"
	case "previous":
		return "localized_previous"
	}
	return "uncertain"
}

func coverReasonOf(present string, ok bool) string {
	if !ok {
		return "uncertain"
	}
	switch present {
	case "current":
		return "localized_current"
	case "previous":
		return "localized_previous"
	default:
		return "uncertain"
	}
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

type coverScoreResult struct {
	ID           int64   `json:"id"`
	OK           bool    `json:"ok"`
	ChangedRatio float64 `json:"changed_ratio"`
	RegionRatio  float64 `json:"region_ratio"`
	Present      string  `json:"present"`
	Score        float64 `json:"score"`
	Reason       string  `json:"reason"`
}

type coverScoreOut struct {
	Protocol           int                `json:"protocol"`
	CoverScoreProtocol int                `json:"cover_score_protocol"`
	Results            []coverScoreResult `json:"results"`
	Recommended        int64              `json:"recommended"`
}

type coverEvidenceRow struct {
	ok       bool
	changed  float64
	region   float64
	present  string
	score    float64
	reason   string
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

// rustCoverScore runs the trusted Rust helper for one bounded batch.
func (r *Runtime) rustCoverScore(ctx context.Context, batch coverScoreBatch) (coverScoreOut, bool) {
	bin := trustedCoverHelper(r.cfg.Storage.MediaCoreBin)
	if bin == "" {
		return coverScoreOut{}, false
	}
	payload, err := json.Marshal(batch)
	if err != nil || len(payload) > 1<<20 {
		return coverScoreOut{}, false
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "cover-score")
	cmd.Stdin = bytes.NewReader(payload)
	var out limitedCoverBuffer
	out.limit = 64 << 10
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return coverScoreOut{}, false
	}
	if out.overflow {
		return coverScoreOut{}, false
	}
	var res coverScoreOut
	if err := json.Unmarshal(out.buf.Bytes(), &res); err != nil {
		return coverScoreOut{}, false
	}
	if res.Protocol != 1 || res.CoverScoreProtocol != 2 || len(res.Results) != len(batch.Candidates) {
		return coverScoreOut{}, false
	}
	return res, true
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
		e.prevMeta = store.EventThumbMeta{
			State: ev.ThumbState, Error: ev.ThumbError, FrameMS: ev.ThumbFrameMS, Source: ev.ThumbSource,
			SourceOffsetMS: ev.ThumbSourceOffsetMS, VerifyEngine: ev.ThumbVerifyEngine, VerifyMS: ev.ThumbVerifyMS,
			Quality: ev.ThumbQuality, Manual: ev.ThumbManual,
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
