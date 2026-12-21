// Package thumbverify validates a snapshot JPEG in full before it is
// published. It carries the Go fallback implementation and a narrow,
// versioned subprocess protocol to the optional Rust media core
// (crates/kanjia-media-core). Both engines apply the same limits and return
// the same normalized reason codes.
package thumbverify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// Protocol is the stdin/stdout contract version of the media-core helper.
	Protocol = 1
	// MaxJPEGBytes is the largest snapshot JPEG we are willing to decode.
	MaxJPEGBytes = 16 << 20
	// MaxDim is the largest width or height accepted for a snapshot.
	MaxDim = 4096
	// MaxPixels caps width*height so a small file cannot declare a huge image.
	MaxPixels = 16_000_000
	// MaxResultBytes bounds what we read back from the helper.
	MaxResultBytes = 4096
	// ValidationTimeout bounds one helper invocation.
	ValidationTimeout = 2 * time.Second
)

// Normalized reason codes shared by Go and Rust.
const (
	ReasonEmptyInput        = "empty_input"
	ReasonTooLarge          = "too_large"
	ReasonInvalidDimensions = "invalid_dimensions"
	ReasonJPEGDecodeFailed  = "jpeg_decode_failed"

	// File-level reasons used by the thumbnail state machine.
	ReasonFileMissing    = "file_missing"
	ReasonFileUnreadable = "file_unreadable"

	// Infrastructure reasons: only these may fall back to Go.
	ReasonVerifierMissing  = "verifier_missing"
	ReasonVerifierProtocol = "verifier_protocol_error"
	ReasonVerifierTimeout  = "verifier_timeout"
	ReasonVerifierCrash    = "verifier_crash"
	ReasonVerifierOutput   = "verifier_output_too_large"
	ReasonDeadlineExceeded = "deadline_exceeded"
	ReasonDivergence       = "verifier_divergence"
)

// Result is the normalized outcome of one full decode validation.
type Result struct {
	OK        bool   `json:"ok"`
	Reason    string `json:"reason,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Engine    string `json:"-"`
	Fallback  string `json:"-"`
	ElapsedMS int64  `json:"-"`
}

// DecodeGo fully decodes data with image/jpeg after checking the byte,
// dimension and pixel limits. It is the reference implementation the Rust
// helper must agree with.
func DecodeGo(data []byte) Result {
	if len(data) == 0 {
		return Result{Reason: ReasonEmptyInput}
	}
	if len(data) > MaxJPEGBytes {
		return Result{Reason: ReasonTooLarge}
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Result{Reason: ReasonJPEGDecodeFailed}
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxDim || cfg.Height > MaxDim {
		return Result{Reason: ReasonInvalidDimensions}
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return Result{Reason: ReasonTooLarge}
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return Result{Reason: ReasonJPEGDecodeFailed}
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return Result{Reason: ReasonInvalidDimensions}
	}
	return Result{OK: true, Width: b.Dx(), Height: b.Dy()}
}

// CheckFileCheap is the bounded list/SSE check: regular file, size range and
// the three JPEG marker bytes. It is deliberately cheap and never claims the
// whole image decodes.
func CheckFileCheap(path string) (bool, string) {
	if path == "" {
		return false, ReasonFileMissing
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() < 3 {
		return false, ReasonFileMissing
	}
	if st.Size() > MaxJPEGBytes {
		return false, ReasonTooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return false, ReasonFileMissing
	}
	defer f.Close()
	var head [3]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return false, ReasonFileUnreadable
	}
	if head[0] != 0xFF || head[1] != 0xD8 || head[2] != 0xFF {
		return false, ReasonFileUnreadable
	}
	return true, ""
}

// CheckFileFull fully decodes the file with the Go reference decoder. Used by
// detail/manual checks; never called from list/SSE loops.
func CheckFileFull(path string) (bool, string) {
	if path == "" {
		return false, ReasonFileMissing
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false, ReasonFileMissing
	}
	if st.Size() > MaxJPEGBytes {
		return false, ReasonTooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return false, ReasonFileUnreadable
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxJPEGBytes+1))
	if err != nil {
		return false, ReasonFileUnreadable
	}
	if len(data) > MaxJPEGBytes {
		return false, ReasonTooLarge
	}
	res := DecodeGo(data)
	if res.OK {
		return true, ""
	}
	return false, res.Reason
}

// Verifier selects the decode engine and keeps bounded counters for
// diagnostics. It is safe for concurrent use.
type Verifier struct {
	engine string
	bin    string

	mu            sync.Mutex
	calls         int64
	goPrimary     int64
	rustAttempts  int64
	reference     int64
	goCalls       int64
	rustCalls     int64
	rustInvalid   int64
	fallbacks     int64
	divergences   int64
	infraErrors   int64
	timeouts      int64
	errors        int64
	lastEngine    string
	lastFallback  string
	lastReason    string
	helperVersion string
	versionRead   bool
}

// NewVerifier builds a verifier. engine is "go" (default), "rust" or "auto";
// bin is the trusted absolute path of the media-core helper.
func NewVerifier(engine, bin string) *Verifier {
	engine = strings.ToLower(strings.TrimSpace(engine))
	switch engine {
	case "go", "rust", "auto":
	default:
		engine = "go"
	}
	return &Verifier{engine: engine, bin: trustedHelperPath(bin)}
}

// trustedHelperPath accepts only an absolute, non-writable-by-others regular
// executable file whose parent directory is also not writable by group/other.
// The helper path is deployment configuration; it is never accepted from the
// settings API (KJ-R54-003/R55-006). An invalid path is returned as "" and
// treated as a missing helper (Go fallback, no execution). Symlinks are
// rejected outright so a writable link cannot redirect execution.
func trustedHelperPath(bin string) string {
	bin = strings.TrimSpace(bin)
	if bin == "" {
		bin = "/opt/kanjia/kanjia-media-core"
	}
	clean := filepath.Clean(bin)
	if !filepath.IsAbs(clean) {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil || !filepath.IsAbs(resolved) || resolved != clean {
		return ""
	}
	st, err := os.Stat(resolved)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o022 != 0 || st.Mode().Perm()&0o111 == 0 {
		return ""
	}
	pst, err := os.Stat(filepath.Dir(resolved))
	if err != nil || !pst.IsDir() || pst.Mode().Perm()&0o022 != 0 {
		return ""
	}
	return resolved
}

// Engine returns the configured engine.
func (v *Verifier) Engine() string {
	if v == nil {
		return "go"
	}
	return v.engine
}

// SetEngine changes the engine (used by tests and diagnostics only; it is not
// reachable from the settings API).
func (v *Verifier) SetEngine(engine string) {
	if v == nil {
		return
	}
	engine = strings.ToLower(strings.TrimSpace(engine))
	switch engine {
	case "go", "rust", "auto":
		v.mu.Lock()
		v.engine = engine
		v.mu.Unlock()
	}
}

type helperResult struct {
	Protocol int    `json:"protocol"`
	OK       bool   `json:"ok"`
	Reason   string `json:"reason"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		room := b.limit - b.buf.Len()
		if room > 0 {
			_, _ = b.buf.Write(p[:room])
		}
		b.overflow = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (v *Verifier) bump(fn func()) {
	v.mu.Lock()
	fn()
	v.mu.Unlock()
}

// Verify validates data in full with the configured engine. Rust may fall back
// to Go only on infrastructure errors (missing helper, protocol mismatch,
// timeout, crash); a Rust "invalid" verdict is final and never falls back. A
// disagreement between the two decoders blocks publication.
func (v *Verifier) Verify(ctx context.Context, data []byte) Result {
	if v == nil {
		res := DecodeGo(data)
		res.Engine = "go"
		return res
	}
	v.mu.Lock()
	engine := v.engine
	v.mu.Unlock()
	start := time.Now()
	if engine == "go" {
		res := DecodeGo(data)
		res.Engine = "go"
		res.ElapsedMS = time.Since(start).Milliseconds()
		v.mu.Lock()
		v.calls++
		v.goPrimary++
		v.goCalls++
		v.lastEngine = res.Engine
		v.lastFallback = ""
		v.lastReason = res.Reason
		v.mu.Unlock()
		return res
	}
	if ctx.Err() != nil {
		res := Result{Reason: ReasonDeadlineExceeded, Engine: "rust"}
		v.recordRust(res, 0, 0, false)
		return res
	}
	rr, infra := v.runRust(ctx, data)
	if infra != "" {
		if ctx.Err() != nil || infra == ReasonDeadlineExceeded {
			res := Result{Reason: ReasonDeadlineExceeded, Engine: "rust", Fallback: infra}
			v.recordRust(res, 1, 0, false)
			return res
		}
		res := DecodeGo(data)
		res.Engine = "go"
		res.Fallback = infra
		res.ElapsedMS = time.Since(start).Milliseconds()
		v.recordRust(res, 1, 0, true)
		return res
	}
	// Divergence check: the Go reference decoder must agree on validity,
	// dimensions and normalized reason. Any disagreement blocks the switch.
	goRes := DecodeGo(data)
	if rr.OK != goRes.OK || (rr.OK && (rr.Width != goRes.Width || rr.Height != goRes.Height)) ||
		(!rr.OK && !goRes.OK && rr.Reason != goRes.Reason) {
		res := Result{Reason: ReasonDivergence, Engine: "rust"}
		res.ElapsedMS = time.Since(start).Milliseconds()
		v.recordRust(res, 1, 1, false)
		return res
	}
	rr.Engine = "rust"
	rr.ElapsedMS = time.Since(start).Milliseconds()
	v.recordRust(rr, 1, 1, false)
	return rr
}

func (v *Verifier) recordRust(res Result, attempts, reference int64, fallbackGo bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.calls++
	v.rustAttempts += attempts
	v.reference += reference
	v.lastEngine = res.Engine
	v.lastFallback = res.Fallback
	v.lastReason = res.Reason
	if fallbackGo {
		v.goCalls++
		v.fallbacks++
		v.infraErrors++
	} else if res.Engine == "rust" && res.Fallback == "" {
		if res.Reason != ReasonDeadlineExceeded && res.Reason != ReasonVerifierTimeout &&
			res.Reason != ReasonVerifierCrash && res.Reason != ReasonVerifierProtocol &&
			res.Reason != ReasonVerifierMissing && res.Reason != ReasonVerifierOutput {
			v.rustCalls++
			if !res.OK {
				v.rustInvalid++
			}
		}
		if res.Fallback != "" {
			v.fallbacks++
		}
	}
	if res.Reason == ReasonDivergence {
		v.divergences++
		v.errors++
	}
	if res.Reason == ReasonDeadlineExceeded || res.Reason == ReasonVerifierTimeout {
		v.timeouts++
		v.errors++
	}
}

func (v *Verifier) runRust(ctx context.Context, data []byte) (Result, string) {
	if v.bin == "" {
		return Result{}, ReasonVerifierMissing
	}
	cctx, cancel := context.WithTimeout(ctx, ValidationTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, v.bin, "verify-jpeg")
	cmd.Env = []string{"LC_ALL=C", "LANG=C"}
	cmd.Stdin = bytes.NewReader(data)
	out := &limitedBuffer{limit: MaxResultBytes}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 200 * time.Millisecond
	err := cmd.Run()
	if cctx.Err() == context.DeadlineExceeded {
		if ctx.Err() != nil {
			return Result{}, ReasonDeadlineExceeded
		}
		return Result{}, ReasonVerifierTimeout
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return Result{}, ReasonVerifierMissing
		}
		return Result{}, ReasonVerifierCrash
	}
	if out.overflow {
		return Result{}, ReasonVerifierOutput
	}
	var hr helperResult
	dec := json.NewDecoder(bytes.NewReader(out.buf.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&hr); err != nil {
		return Result{}, ReasonVerifierProtocol
	}
	if hr.Protocol != Protocol {
		return Result{}, ReasonVerifierProtocol
	}
	if hr.OK {
		if hr.Width <= 0 || hr.Height <= 0 || hr.Width > MaxDim || hr.Height > MaxDim ||
			int64(hr.Width)*int64(hr.Height) > MaxPixels || hr.Reason != "" {
			return Result{}, ReasonVerifierProtocol
		}
		return Result{OK: true, Width: hr.Width, Height: hr.Height}, ""
	}
	switch hr.Reason {
	case ReasonEmptyInput, ReasonTooLarge, ReasonInvalidDimensions, ReasonJPEGDecodeFailed:
		return Result{OK: false, Reason: hr.Reason}, ""
	default:
		return Result{}, ReasonVerifierProtocol
	}
}

// helperVersionString runs the helper's version subcommand once and caches the
// bounded first line. An empty string means the helper could not be queried.
func (v *Verifier) helperVersionString(ctx context.Context) string {
	v.mu.Lock()
	if v.versionRead {
		out := v.helperVersion
		v.mu.Unlock()
		return out
	}
	v.mu.Unlock()
	if v.bin == "" {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, v.bin, "version")
	cmd.Env = []string{"LC_ALL=C", "LANG=C"}
	out := &limitedBuffer{limit: 128}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 100 * time.Millisecond
	ver := ""
	if err := cmd.Run(); err == nil && !out.overflow {
		line := strings.TrimSpace(out.buf.String())
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		ver = line
	}
	v.mu.Lock()
	v.helperVersion = ver
	v.versionRead = true
	v.mu.Unlock()
	return ver
}

// Stats returns bounded diagnostics for the system info endpoint and logs.
func (v *Verifier) Stats() map[string]any {
	if v == nil {
		return map[string]any{"engine": "go"}
	}
	v.mu.Lock()
	engine := v.engine
	versionRead := v.versionRead
	ver := v.helperVersion
	v.mu.Unlock()
	// In plain Go mode the configured helper is never executed: Go-only mode
	// must work even when the helper is missing or suspicious (KJ-R54-003).
	if engine != "go" && !versionRead {
		ver = v.helperVersionString(context.Background())
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return map[string]any{
		"engine":               v.engine,
		"helper_version":       ver,
		"helper_trusted":       v.bin != "",
		"protocol":             Protocol,
		"calls":                v.calls,
		"go_primary_calls":     v.goPrimary,
		"rust_attempts":        v.rustAttempts,
		"reference_calls":      v.reference,
		"go_calls":             v.goCalls,
		"rust_calls":           v.rustCalls,
		"rust_invalid":         v.rustInvalid,
		"fallbacks":            v.fallbacks,
		"divergences":          v.divergences,
		"infra_errors":         v.infraErrors,
		"timeouts":             v.timeouts,
		"errors":               v.errors,
		"last_engine":          v.lastEngine,
		"last_fallback_reason": v.lastFallback,
		"last_reason":          v.lastReason,
	}
}
