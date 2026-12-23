// Package mediaverify implements the controlled, read-only original-recording
// sample verification behind the event detail "录像抽查" entry (KJ-R57-001).
//
// The Go code owns every fact about real files: eligibility (shared with the
// online coverage API via internal/covinput), fixed trusted FFmpeg/FFprobe
// invocations, budgets, file identity checks and the user-visible verdict.
// A small Rust module computes the same summary from the redacted sample
// evidence and is compared as a shadow; Go remains authoritative.
package mediaverify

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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"kanjia/internal/covinput"
	"kanjia/internal/store"
)

const (
	StatePassed      = "passed"
	StatePartial     = "partial"
	StateFailed      = "failed"
	StateUnavailable = "unavailable"
	StateStale       = "stale"
	StateVerifying   = "verifying"

	cooldownDefault = 30 * time.Second
	cacheTTL        = 5 * time.Minute
	maxPoints       = 6
	maxSegments     = 3
	subprocessLimit = 5 * time.Second
	outputLimit     = 128 << 10
	hardToleranceMS = 1500
)

// Options configures one Verifier.
type Options struct {
	FFmpeg  string
	FFprobe string
	Roots   []string
	// Segments queries the recording index; the same function the online API
	// uses. Open is the recorder writer state snapshot.
	Segments func(ctx context.Context, fromMS, toMS int64) ([]store.Segment, error)
	Open     func() map[string]covinput.OpenStat
	Helper   string
	Now      func() time.Time
}

type cacheEntry struct {
	check       *store.MediaCheck
	fingerprint string
	expires     time.Time
}

// Verifier runs at most one media check at a time and caches results by the
// event+segment fingerprint. Everything is in memory: a restart returns to
// "unverified", which is the honest state.
type Verifier struct {
	opt Options

	sem      chan struct{}
	mu       sync.Mutex
	cooldown map[string]time.Time
	cache    map[int64]cacheEntry
	inflight map[int64]chan struct{}
}

// New creates a Verifier.
func New(opt Options) *Verifier {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.FFprobe == "" && opt.FFmpeg != "" {
		opt.FFprobe = filepath.Join(filepath.Dir(opt.FFmpeg), "ffprobe")
	}
	return &Verifier{
		opt:      opt,
		sem:      make(chan struct{}, 1),
		cooldown: map[string]time.Time{},
		cache:    map[int64]cacheEntry{},
		inflight: map[int64]chan struct{}{},
	}
}

// Get returns the cached check for an event if the fingerprint still matches.
// A mismatch or expiry returns a stale marker (never a fresh-looking pass).
func (v *Verifier) Get(eventID int64, fingerprint string) *store.MediaCheck {
	v.mu.Lock()
	defer v.mu.Unlock()
	ce, ok := v.cache[eventID]
	if !ok {
		return nil
	}
	now := v.opt.Now()
	if ce.fingerprint != fingerprint || now.After(ce.expires) {
		c := *ce.check
		c.State = StateStale
		c.Stale = true
		c.ReasonCode = "invalidated"
		return &c
	}
	c := *ce.check
	return &c
}

// ErrBusy is returned when another verification owns the single slot or the
// same event is already being verified.
var ErrBusy = errors.New("media check busy")

// CooldownError reports how long the caller must wait before another check
// for the same user+event is accepted.
type CooldownError struct{ Left time.Duration }

func (e *CooldownError) Error() string { return "media check cooldown" }

func (e *CooldownError) Unwrap() error { return ErrCooldown }

// ErrCooldown is the sentinel matched through errors.Is.
var ErrCooldown = errors.New("media check cooldown")

// RetryAfter returns the remaining cooldown for a user+event key.
func (v *Verifier) RetryAfter(key string) time.Duration {
	v.mu.Lock()
	defer v.mu.Unlock()
	last, ok := v.cooldown[key]
	if !ok {
		return 0
	}
	left := cooldownDefault - v.opt.Now().Sub(last)
	if left < 0 {
		return 0
	}
	return left
}

// Verify runs (or joins) the bounded verification for one event.
func (v *Verifier) Verify(ctx context.Context, userKey string, e store.Event, fingerprint string) (*store.MediaCheck, error) {
	if c := v.Get(e.ID, fingerprint); c != nil && c.State != StateStale {
		return c, nil
	}
	key := userKey + "|" + strconv.FormatInt(e.ID, 10)
	v.mu.Lock()
	if ch, ok := v.inflight[e.ID]; ok {
		v.mu.Unlock()
		select {
		case <-ch:
			if c := v.Get(e.ID, fingerprint); c != nil {
				return c, nil
			}
			return nil, ErrBusy
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if left := v.retryAfterLocked(key); left > 0 {
		v.mu.Unlock()
		return nil, &CooldownError{Left: left}
	}
	select {
	case v.sem <- struct{}{}:
	default:
		v.mu.Unlock()
		return nil, ErrBusy
	}
	ch := make(chan struct{})
	v.inflight[e.ID] = ch
	v.mu.Unlock()
	defer func() {
		v.mu.Lock()
		delete(v.inflight, e.ID)
		v.cooldown[key] = v.opt.Now()
		v.mu.Unlock()
		<-v.sem
		close(ch)
	}()
	check := v.run(ctx, e, fingerprint)
	if check == nil {
		return nil, ErrBusy
	}
	v.mu.Lock()
	v.cache[e.ID] = cacheEntry{check: check, fingerprint: fingerprint, expires: v.opt.Now().Add(cacheTTL)}
	v.mu.Unlock()
	return check, nil
}

func (v *Verifier) retryAfterLocked(key string) time.Duration {
	last, ok := v.cooldown[key]
	if !ok {
		return 0
	}
	left := cooldownDefault - v.opt.Now().Sub(last)
	if left < 0 {
		return 0
	}
	return left
}

type point struct {
	role string
	at   int64
}

type planSample struct {
	id       int
	role     string
	segIdx   int
	seg      store.Segment
	offsetMS int64
	fromMS   int64
	toMS     int64
}

func (v *Verifier) run(parent context.Context, e store.Event, fingerprint string) *store.MediaCheck {
	now := v.opt.Now()
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	check := &store.MediaCheck{SchemaVersion: 1, State: StateUnavailable, IndexRevision: fingerprint}

	var open map[string]covinput.OpenStat
	if v.opt.Open != nil {
		open = v.opt.Open()
	}
	ems := covinput.Build(ctx, []store.Event{e}, covinput.Options{
		Segments: v.opt.Segments, Open: open, Roots: v.opt.Roots, NowMS: now.UnixMilli(),
	})
	em := ems[0]
	// Prefer the newest fingerprint (eligible segments after roots/readable
	// filtering) when the caller's fingerprint came from a list pass.
	if em.Fingerprint != "" {
		check.IndexRevision = em.Fingerprint
	}
	scopeFrom, scopeTo := e.StartMS, e.EndMS
	check.Scope = "event_body"
	if em.HasPolicy && em.PolicyInput != nil {
		scopeFrom, scopeTo = em.ReqFrom, em.ReqTo
		check.Scope = "policy"
	}
	if em.HasEvidence && em.EvidenceInput != nil {
		scopeFrom, scopeTo = e.EvidenceFromMS, e.EvidenceToMS
		check.Scope = "evidence"
	}
	check.RequiredFromMS, check.RequiredToMS = scopeFrom, scopeTo
	if em.LensErr {
		check.ReasonCode = "index_query_failed"
		check.CheckedAtMS = now.UnixMilli()
		return check
	}
	pts := planPoints(e, em)
	used := map[int64]bool{}
	var samples []planSample
	for _, p := range pts {
		if p.at < scopeFrom || p.at >= scopeTo {
			continue
		}
		var found *store.Segment
		for i := range em.Segments {
			sg := &em.Segments[i]
			if sg.StartMS <= p.at && p.at < sg.EndMS {
				found = sg
				break
			}
		}
		if found == nil {
			continue
		}
		if !used[found.ID] && len(used) >= maxSegments {
			check.Skipped++
			continue
		}
		if len(samples) >= maxPoints {
			check.Skipped++
			continue
		}
		if !used[found.ID] {
			used[found.ID] = true
		}
		segIdx := 0
		for i := range em.Segments {
			if em.Segments[i].ID == found.ID {
				segIdx = i + 1
				break
			}
		}
		samples = append(samples, planSample{
			id: len(samples) + 1, role: p.role, segIdx: segIdx, seg: *found,
			offsetMS: p.at - found.StartMS, fromMS: p.at - 100, toMS: p.at + 100,
		})
	}
	check.PlanCount = len(samples)
	if len(samples) == 0 {
		check.ReasonCode = "no_eligible_segment"
		check.CheckedAtMS = now.UnixMilli()
		return check
	}
	check.CheckedAtMS = now.UnixMilli()
	check.Samples = make([]store.MediaCheckSample, len(samples))
	for i, s := range samples {
		check.Samples[i] = store.MediaCheckSample{
			ID: s.id, Role: s.role, Segment: s.segIdx,
			PlannedFromMS: s.fromMS, PlannedToMS: s.toMS, Result: "skipped",
		}
	}
	// Identity before/after for every selected segment.
	before := map[int64]os.FileInfo{}
	after := map[int64]os.FileInfo{}
	for _, s := range samples {
		if _, ok := before[s.seg.ID]; !ok {
			st, err := os.Stat(s.seg.Path)
			if err != nil {
				before[s.seg.ID] = nil
			} else {
				before[s.seg.ID] = st
			}
		}
	}
	probed := map[int64]*probeInfo{}
	for i, s := range samples {
		check.Attempted++
		if ctx.Err() != nil {
			check.Samples[i].Result = "unknown"
			check.Samples[i].Error = "timeout"
			check.Unknown++
			continue
		}
		pi, ok := probed[s.seg.ID]
		if !ok {
			pi = v.probe(ctx, s.seg.Path)
			probed[s.seg.ID] = pi
		}
		if pi.err != "" {
			check.Samples[i].Result = "unknown"
			check.Samples[i].Error = pi.err
			check.Unknown++
			continue
		}
		if pi.intervalMS <= 0 {
			check.Samples[i].Result = "failed"
			check.Samples[i].Error = "no_video_stream"
			check.Failed++
			continue
		}
		seek := float64(s.offsetMS) / 1000
		ptsTime, errCode, errText := v.decodeAt(ctx, s.seg.Path, seek)
		if errCode != "" {
			if errCode == "timeout" || errCode == "ffmpeg_unavailable" || errCode == "canceled" {
				check.Samples[i].Result = "unknown"
				check.Samples[i].Error = errCode
				check.Unknown++
			} else {
				check.Samples[i].Result = "failed"
				check.Samples[i].Error = errCode
				check.Failed++
			}
			_ = errText
			continue
		}
		if ptsTime < -1e9 || ptsTime > 1e9 || math.IsNaN(ptsTime) {
			check.Samples[i].Result = "unknown"
			check.Samples[i].Error = "pts_invalid"
			check.Unknown++
			continue
		}
		mediaMS := s.seg.StartMS + s.offsetMS + int64(math.Round(ptsTime*1000))
		tol := int64(math.Max(float64(2*pi.intervalMS), 300))
		if tol > hardToleranceMS {
			tol = hardToleranceMS
		}
		delta := mediaMS - s.toMS
		_ = delta
		planned := s.fromMS + 100
		if d := mediaMS - planned; d > tol || d < -tol {
			check.Samples[i].Result = "failed"
			check.Samples[i].Error = "time_mismatch"
			check.Failed++
			continue
		}
		check.Samples[i].Result = "decoded"
		check.Samples[i].MediaTimeMS = mediaMS
		check.Samples[i].Mapping = "estimated"
		check.Decoded++
	}
	for _, s := range samples {
		if _, ok := after[s.seg.ID]; !ok {
			st, err := os.Stat(s.seg.Path)
			if err != nil {
				after[s.seg.ID] = nil
			} else {
				after[s.seg.ID] = st
			}
		}
	}
	for i, s := range samples {
		b, a := before[s.seg.ID], after[s.seg.ID]
		if b == nil || a == nil || !os.SameFile(b, a) || b.Size() != a.Size() || !b.ModTime().Equal(a.ModTime()) {
			if check.Samples[i].Result == "decoded" || check.Samples[i].Result == "failed" {
				if check.Samples[i].Result == "decoded" {
					check.Decoded--
				} else if check.Samples[i].Result == "failed" {
					check.Failed--
				}
			}
			check.Samples[i].Result = "unknown"
			check.Samples[i].Error = "file_changed"
			check.Samples[i].Mapping = ""
			check.Samples[i].MediaTimeMS = 0
			check.Unknown++
		}
	}
	v.summarize(check)
	check.Shadow = v.shadow(ctx, check)
	return check
}

func planPoints(e store.Event, em covinput.EventMedia) []point {
	var pts []point
	min64 := func(a, b int64) int64 {
		if a < b {
			return a
		}
		return b
	}
	if em.HasEvidence {
		from, to := e.EvidenceFromMS, e.EvidenceToMS
		if to > from {
			pts = append(pts, point{"evidence_start", from + min64(200, (to-from)/4)})
			pts = append(pts, point{"evidence_mid", from + (to-from)/2})
			if to-from > 1200 {
				pts = append(pts, point{"evidence_end", to - 300})
			}
		}
		return pts
	}
	if em.HasPolicy && em.PolicyInput != nil {
		if e.PolicyPreMS > 0 {
			start := em.ReqFrom + 200
			if start >= e.FirstSeenMS {
				start = em.ReqFrom
			}
			end := e.FirstSeenMS - 300
			if end > start {
				pts = append(pts, point{"pre_start", start})
			}
			if end > start+200 {
				pts = append(pts, point{"pre_end", end})
			}
		}
		bodyFrom, bodyTo := e.StartMS, e.EndMS
		if bodyFrom < em.ReqFrom {
			bodyFrom = em.ReqFrom
		}
		if bodyTo > em.ReqTo {
			bodyTo = em.ReqTo
		}
		if bodyTo > bodyFrom {
			pts = append(pts, point{"event_start", bodyFrom + min64(200, (bodyTo-bodyFrom)/4)})
			pts = append(pts, point{"event_mid", bodyFrom + (bodyTo-bodyFrom)/2})
		}
		if e.PolicyPostMS > 0 {
			p1 := e.LastConfirmMS + 300
			if p1 < em.ReqTo {
				pts = append(pts, point{"post_start", p1})
			}
			p2 := em.ReqTo - 300
			if p2 > p1+200 && p2 > e.LastConfirmMS {
				pts = append(pts, point{"post_end", p2})
			}
		}
		return pts
	}
	from, to := e.StartMS, e.EndMS
	if to > from {
		pts = append(pts, point{"event_start", from + min64(200, (to-from)/4)})
		pts = append(pts, point{"event_mid", from + (to-from)/2})
		if to-from > 1200 {
			pts = append(pts, point{"event_end", to - 300})
		}
	}
	return pts
}

func (v *Verifier) summarize(check *store.MediaCheck) {
	if check.Failed > 0 {
		check.State = StateFailed
		for _, s := range check.Samples {
			if s.Result == "failed" && s.Error != "" {
				check.ReasonCode = s.Error
				break
			}
		}
		return
	}
	verified := 0
	for _, s := range check.Samples {
		if s.Result == "decoded" && s.Mapping == "estimated" {
			verified++
		}
	}
	if check.PlanCount == 0 {
		check.State = StateUnavailable
		if check.ReasonCode == "" {
			check.ReasonCode = "no_eligible_segment"
		}
		return
	}
	if verified == check.PlanCount {
		check.State = StatePassed
		check.ReasonCode = ""
		return
	}
	check.State = StatePartial
	if check.ReasonCode == "" {
		check.ReasonCode = "time_unverified"
		for _, s := range check.Samples {
			if s.Error != "" {
				check.ReasonCode = s.Error
				break
			}
		}
	}
}

type probeInfo struct {
	intervalMS int64
	err        string
}

func (v *Verifier) probe(ctx context.Context, path string) *probeInfo {
	cctx, cancel := context.WithTimeout(ctx, subprocessLimit)
	defer cancel()
	cmd := exec.CommandContext(cctx, v.opt.FFprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_type,avg_frame_rate,r_frame_rate,time_base,start_time:format=duration",
		"-of", "json", path)
	var out limitedBuffer
	out.limit = outputLimit
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if err != nil {
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return &probeInfo{err: "timeout"}
		}
		var ee *exec.Error
		if errors.As(err, &ee) {
			return &probeInfo{err: "ffprobe_unavailable"}
		}
		return &probeInfo{err: "probe_failed"}
	}
	var parsed struct {
		Streams []struct {
			CodecType    string `json:"codec_type"`
			AvgFrameRate string `json:"avg_frame_rate"`
			RFrameRate   string `json:"r_frame_rate"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		return &probeInfo{err: "probe_invalid"}
	}
	if len(parsed.Streams) == 0 || parsed.Streams[0].CodecType != "video" {
		return &probeInfo{intervalMS: 0}
	}
	iv := parseFrameIntervalMS(parsed.Streams[0].AvgFrameRate)
	if iv <= 0 {
		iv = parseFrameIntervalMS(parsed.Streams[0].RFrameRate)
	}
	if iv <= 0 {
		iv = 40
	}
	return &probeInfo{intervalMS: iv}
}

func parseFrameIntervalMS(rate string) int64 {
	parts := strings.Split(strings.TrimSpace(rate), "/")
	if len(parts) != 2 {
		return 0
	}
	num, err1 := strconv.ParseFloat(parts[0], 64)
	den, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || num <= 0 || den <= 0 {
		return 0
	}
	iv := 1000.0 * den / num
	if iv < 1 || iv > 10000 {
		return 0
	}
	return int64(math.Round(iv))
}

var ptsTimeRe = regexp.MustCompile(`pts_time:\s*(-?[0-9]+(?:\.[0-9]+)?)`)

// decodeAt decodes one video frame at the seek offset and returns the output
// frame's pts_time (seconds, relative to the seek). Error codes:
// timeout | canceled | ffmpeg_unavailable | decode_failed | no_frame.
func (v *Verifier) decodeAt(ctx context.Context, path string, seekSec float64) (float64, string, string) {
	cctx, cancel := context.WithTimeout(ctx, subprocessLimit)
	defer cancel()
	cmd := exec.CommandContext(cctx, v.opt.FFmpeg,
		"-hide_banner", "-nostdin", "-v", "info",
		"-ss", fmt.Sprintf("%.3f", math.Max(0, seekSec)),
		"-i", path,
		"-map", "0:v:0", "-frames:v", "1",
		"-vf", "showinfo", "-f", "null", "-")
	var errBuf limitedBuffer
	errBuf.limit = outputLimit
	cmd.Stdout = io.Discard
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return 0, "timeout", ""
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return 0, "canceled", ""
		}
		var ee *exec.Error
		if errors.As(err, &ee) {
			return 0, "ffmpeg_unavailable", ""
		}
		msg := tailText(errBuf.Bytes())
		if strings.Contains(strings.ToLower(msg), "no such file") {
			return 0, "file_missing", msg
		}
		return 0, "decode_failed", msg
	}
	m := ptsTimeRe.FindSubmatch(errBuf.Bytes())
	if len(m) != 2 {
		// A decoded frame exists (ffmpeg succeeded and wrote a frame line),
		// but its absolute media time is not provable.
		if bytes.Contains(errBuf.Bytes(), []byte("frame=")) {
			return 0, "pts_unverified", ""
		}
		return 0, "no_frame", tailText(errBuf.Bytes())
	}
	val, perr := strconv.ParseFloat(string(m[1]), 64)
	if perr != nil {
		return 0, "pts_unverified", ""
	}
	return val, "", ""
}

func tailText(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[len(s)-300:]
	}
	return s
}

type limitedBuffer struct {
	buf     bytes.Buffer
	limit   int
	overrun bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.limit {
		room := l.limit - l.buf.Len()
		if room > 0 {
			l.buf.Write(p[:room])
		}
		l.overrun = true
		return len(p), nil
	}
	return l.buf.Write(p)
}

func (l *limitedBuffer) Bytes() []byte { return l.buf.Bytes() }

// shadow asks the trusted Rust helper to classify the same redacted sample
// evidence. Failures degrade to "unavailable"; they never change the Go
// verdict or fail the request.
func (v *Verifier) shadow(ctx context.Context, check *store.MediaCheck) *store.MediaCheckShadow {
	out := &store.MediaCheckShadow{Engine: "rust", Status: "unavailable"}
	if v.opt.Helper == "" {
		out.Detail = "helper_not_configured"
		return out
	}
	type shadowSample struct {
		ID            int    `json:"id"`
		Role          string `json:"role"`
		Result        string `json:"result"`
		Mapping       string `json:"mapping,omitempty"`
		PlannedFromMS int64  `json:"planned_from_ms"`
		PlannedToMS   int64  `json:"planned_to_ms"`
		MediaTimeMS   int64  `json:"media_time_ms,omitempty"`
		Error         string `json:"error,omitempty"`
	}
	type shadowReq struct {
		ID             int            `json:"id"`
		RequiredFromMS int64          `json:"required_from_ms"`
		RequiredToMS   int64          `json:"required_to_ms"`
		Samples        []shadowSample `json:"samples"`
	}
	req := shadowReq{ID: 1, RequiredFromMS: check.RequiredFromMS, RequiredToMS: check.RequiredToMS}
	for _, s := range check.Samples {
		req.Samples = append(req.Samples, shadowSample{
			ID: s.ID, Role: s.Role, Result: s.Result, Mapping: s.Mapping,
			PlannedFromMS: s.PlannedFromMS, PlannedToMS: s.PlannedToMS,
			MediaTimeMS: s.MediaTimeMS, Error: s.Error,
		})
	}
	payload := map[string]any{"protocol": 1, "requests": []shadowReq{req}}
	raw, err := json.Marshal(payload)
	if err != nil {
		out.Detail = "marshal_failed"
		return out
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, v.opt.Helper, "media-verify")
	cmd.Stdin = bytes.NewReader(raw)
	var stdout limitedBuffer
	stdout.limit = 64 << 10
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		out.Detail = "helper_error"
		return out
	}
	var resp struct {
		Protocol            int `json:"protocol"`
		MediaVerifyProtocol int `json:"media_verify_protocol"`
		Results             []struct {
			ID         int    `json:"id"`
			State      string `json:"state"`
			PlanCount  int    `json:"plan_count"`
			Decoded    int    `json:"decoded"`
			Failed     int    `json:"failed"`
			Unknown    int    `json:"unknown"`
			Skipped    int    `json:"skipped"`
			ReasonCode string `json:"reason_code"`
		} `json:"results"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil || resp.Protocol != 1 || resp.MediaVerifyProtocol != 1 {
		out.Detail = "helper_protocol"
		return out
	}
	if len(resp.Results) != 1 {
		out.Detail = "helper_count"
		return out
	}
	r := resp.Results[0]
	if r.ID != 1 {
		out.Detail = "helper_id"
		return out
	}
	if r.State == check.State && r.PlanCount == check.PlanCount && r.Decoded == check.Decoded &&
		r.Failed == check.Failed && r.Unknown == check.Unknown && r.Skipped == check.Skipped {
		out.Status = "matched"
	} else {
		out.Status = "diverged"
		out.Detail = fmt.Sprintf("go=%s/%d/%d/%d/%d rust=%s/%d/%d/%d/%d", check.State, check.PlanCount,
			check.Decoded, check.Failed, check.Unknown, r.State, r.PlanCount, r.Decoded, r.Failed, r.Unknown)
	}
	return out
}
