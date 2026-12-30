//go:build linux

package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"kanjia/internal/auth"
	"kanjia/internal/config"
	"kanjia/internal/logs"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

type archiveITReport struct {
	SHA        string           `json:"sha"`
	RunID      string           `json:"run_id"`
	RunAttempt string           `json:"run_attempt"`
	Passed     bool             `json:"passed"`
	Checks     []string         `json:"checks"`
	Mounts     map[string]any   `json:"mounts"`
	Segments   []map[string]any `json:"segments"`
	Details    map[string]any   `json:"details"`
}

type archiveIT struct {
	t        *testing.T
	cfg      config.Config
	dir      string
	recRoot  string
	archRoot string
	ffmpeg   string
	ffprobe  string
	st       *store.Store
	live     *runtime.Runtime
	srv      *httptest.Server
	as       *auth.Service
	log      *slog.Logger
	sink     *logs.Sink
	token    string
	rep      archiveITReport
}

func archiveMountIdentity(t *testing.T, path string) (uint64, uint64) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat mount %s: %v", path, err)
	}
	if !info.IsDir() {
		t.Fatalf("mount %s is not a directory", path)
	}
	sys, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("mount %s has no device identity", path)
	}
	var stx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_MNT_ID, &stx); err != nil {
		t.Fatalf("statx mount %s: %v", path, err)
	}
	if stx.Mask&unix.STATX_MNT_ID == 0 {
		t.Fatalf("mount %s has no mount ID", path)
	}
	return uint64(sys.Dev), stx.Mnt_id
}

func newArchiveIT(t *testing.T) *archiveIT {
	t.Helper()
	rec := os.Getenv("KJ_ARCHIVE_RECORDINGS")
	arch := os.Getenv("KJ_ARCHIVE_ARCHIVE")
	if rec == "" || arch == "" {
		t.Skip("KJ_ARCHIVE_RECORDINGS and KJ_ARCHIVE_ARCHIVE are required")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatalf("ffmpeg not found: %v", err)
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Fatalf("ffprobe not found: %v", err)
	}
	recDev, recMount := archiveMountIdentity(t, rec)
	archDev, archMount := archiveMountIdentity(t, arch)
	if recDev == archDev || recMount == archMount {
		t.Fatalf("recordings and archive must be different devices/mounts: rec dev=%d mnt=%d arch dev=%d mnt=%d",
			recDev, recMount, archDev, archMount)
	}

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("data_dir: "+filepath.ToSlash(dir)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Storage.RecordingsDir = rec
	cfg.Storage.ArchiveDir = arch
	cfg.Storage.ArchiveAfterDays = 7
	cfg.Storage.ArchiveMove = true
	cfg.Storage.RetainDays = 30
	cfg.Storage.MinFreeGB = 0
	cfg.FFmpeg = ffmpeg
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	it := &archiveIT{
		t: t, cfg: cfg, dir: dir, recRoot: rec, archRoot: arch,
		ffmpeg: ffmpeg, ffprobe: ffprobe,
		rep: archiveITReport{
			SHA:        os.Getenv("GITHUB_SHA"),
			RunID:      os.Getenv("GITHUB_RUN_ID"),
			RunAttempt: os.Getenv("GITHUB_RUN_ATTEMPT"),
			Checks:     []string{},
			Mounts: map[string]any{
				"recordings": map[string]any{"path": rec, "dev": recDev, "mount_id": recMount},
				"archive":    map[string]any{"path": arch, "dev": archDev, "mount_id": archMount},
			},
			Segments: []map[string]any{},
			Details:  map[string]any{},
		},
	}
	if reportPath := os.Getenv("KJ_ARCHIVE_REPORT"); reportPath != "" {
		t.Cleanup(func() {
			it.rep.Passed = !t.Failed()
			data, err := json.MarshalIndent(it.rep, "", "  ")
			if err == nil {
				err = os.WriteFile(reportPath, append(data, '\n'), 0o644)
			}
			if err != nil {
				t.Logf("write archive report %s: %v", reportPath, err)
			}
		})
	}
	it.open(true)
	t.Cleanup(func() { it.close() })
	return it
}

func (it *archiveIT) open(bootstrap bool) {
	it.t.Helper()
	st, err := store.Open(it.cfg.DBPath())
	if err != nil {
		it.t.Fatal(err)
	}
	st.SetSegmentRoots([]string{it.recRoot, it.archRoot})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	as := auth.New(st, log)
	if bootstrap {
		it.t.Setenv("KANJIA_INITIAL_PASSWORD", testPassword)
		if _, _, created, err := as.Bootstrap(it.t.Context(), filepath.Join(it.dir, "initial-admin.txt")); err != nil || !created {
			st.Close()
			it.t.Fatalf("bootstrap: created=%v err=%v", created, err)
		}
	}
	sink, err := logs.New(logs.Options{Buffer: 200})
	if err != nil {
		st.Close()
		it.t.Fatal(err)
	}
	live := runtime.New(it.cfg, st, log)
	srv := httptest.NewServer(New(Deps{Cfg: it.cfg, Store: st, Auth: as, Log: log, Logs: sink, Live: live}))
	it.st, it.live, it.srv, it.as, it.log, it.sink = st, live, srv, as, log, sink
}

func (it *archiveIT) close() {
	if it.srv != nil {
		it.srv.Close()
		it.srv = nil
	}
	if it.sink != nil {
		_ = it.sink.Close()
		it.sink = nil
	}
	if it.st != nil {
		_ = it.st.Close()
		it.st = nil
	}
}

func (it *archiveIT) reopen() {
	it.t.Helper()
	if it.srv != nil {
		it.srv.Close()
		it.srv = nil
	}
	if it.sink != nil {
		_ = it.sink.Close()
		it.sink = nil
	}
	if it.st != nil {
		if err := it.st.Close(); err != nil {
			it.t.Fatal(err)
		}
		it.st = nil
	}
	it.open(false)
}

func (it *archiveIT) request(method, path, token, byteRange string) (*http.Response, []byte) {
	it.t.Helper()
	req, err := http.NewRequestWithContext(it.t.Context(), method, it.srv.URL+path, nil)
	if err != nil {
		it.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	res, err := it.srv.Client().Do(req)
	if err != nil {
		it.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		it.t.Fatal(err)
	}
	return res, data
}

func (it *archiveIT) postJSON(path, token string, body any) (*http.Response, []byte) {
	it.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			it.t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(it.t.Context(), http.MethodPost, it.srv.URL+path, &buf)
	if err != nil {
		it.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := it.srv.Client().Do(req)
	if err != nil {
		it.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		it.t.Fatal(err)
	}
	return res, data
}

func (it *archiveIT) signIn() {
	it.t.Helper()
	res, data := it.postJSON("/api/auth/login", "", map[string]string{"username": "admin", "password": testPassword})
	if res.StatusCode != http.StatusOK {
		it.t.Fatalf("login: %d %s", res.StatusCode, data)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
		it.t.Fatalf("login token: %v %s", err, data)
	}
	it.token = out.Token
	res, data = it.postJSON("/api/auth/password", it.token, map[string]string{"old": testPassword, "new": "a-new-longer-password"})
	if res.StatusCode != http.StatusOK {
		it.t.Fatalf("change initial password: %d %s", res.StatusCode, data)
	}
}

func (it *archiveIT) check(name string, fn func() error) {
	it.t.Helper()
	if err := fn(); err != nil {
		it.t.Fatalf("%s: %v", name, err)
	}
	it.rep.Checks = append(it.rep.Checks, name)
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func (it *archiveIT) probe(path string) (codec string, width, height, frames int, err error) {
	out, err := exec.CommandContext(it.t.Context(), it.ffprobe, "-v", "error", "-select_streams", "v:0",
		"-count_frames", "-show_entries", "stream=codec_name,width,height,nb_read_frames",
		"-of", "json", path).Output()
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("ffprobe %s: %w", path, err)
	}
	var parsed struct {
		Streams []struct {
			CodecName string `json:"codec_name"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			Frames    string `json:"nb_read_frames"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed.Streams) != 1 {
		return "", 0, 0, 0, fmt.Errorf("ffprobe parse %s: %v %s", path, err, out)
	}
	frames, err = strconv.Atoi(parsed.Streams[0].Frames)
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("ffprobe frames %s: %v", path, err)
	}
	return parsed.Streams[0].CodecName, parsed.Streams[0].Width, parsed.Streams[0].Height, frames, nil
}

func (it *archiveIT) decode(path string) error {
	out, err := exec.CommandContext(it.t.Context(), it.ffmpeg, "-v", "error", "-xerror", "-i", path, "-f", "null", "-").CombinedOutput()
	if err != nil {
		return fmt.Errorf("decode %s: %w: %s", path, err, out)
	}
	if strings.TrimSpace(string(out)) != "" {
		return fmt.Errorf("decode %s emitted errors: %s", path, out)
	}
	return nil
}

type archiveMedia struct {
	seg          store.Segment
	path         string
	dest         string
	digest       string
	size         int64
	codec        string // ffprobe codec name: h264 / hevc
	segmentCodec string // store codec: h264 / h265
}

func (it *archiveIT) makeSegment(lens, segmentCodec, source string, start time.Time) archiveMedia {
	it.t.Helper()
	cam, lensPart, ok := strings.Cut(lens, "#")
	if !ok || cam == "" || lensPart == "" {
		it.t.Fatalf("bad lens %q", lens)
	}
	path := filepath.Join(it.recRoot, cam, lensPart, start.Format("20060102"), start.Format("150405")+".mp4")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		it.t.Fatal(err)
	}
	args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", source, "-t", "2"}
	switch segmentCodec {
	case "h264":
		args = append(args, "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency",
			"-pix_fmt", "yuv420p", "-g", "10", "-keyint_min", "10", "-sc_threshold", "0")
	case "h265":
		args = append(args, "-c:v", "libx265", "-preset", "ultrafast", "-tune", "zerolatency",
			"-pix_fmt", "yuv420p", "-x265-params", "keyint=10:min-keyint=10:scenecut=0:repeat-headers=1:bframes=0",
			"-tag:v", "hvc1")
	default:
		it.t.Fatalf("bad codec %q", segmentCodec)
	}
	args = append(args, "-an", "-movflags", "+faststart", path)
	if out, err := exec.CommandContext(it.t.Context(), it.ffmpeg, args...).CombinedOutput(); err != nil {
		it.t.Fatalf("ffmpeg generate %s: %v: %s", path, err, out)
	}
	digest, size, err := sha256File(path)
	if err != nil {
		it.t.Fatal(err)
	}
	id, err := it.st.InsertSegment(it.t.Context(), store.Segment{
		LensID: lens, Path: path, StartMS: start.UnixMilli(), EndMS: start.Add(2 * time.Second).UnixMilli(),
		Bytes: size, Codec: segmentCodec, Width: 160, Height: 120, Closed: true,
	})
	if err != nil {
		it.t.Fatal(err)
	}
	seg, err := it.st.GetSegment(it.t.Context(), id)
	if err != nil {
		it.t.Fatal(err)
	}
	rel, err := filepath.Rel(it.recRoot, path)
	if err != nil {
		it.t.Fatal(err)
	}
	ffCodec := "h264"
	if segmentCodec == "h265" {
		ffCodec = "hevc"
	}
	m := archiveMedia{
		seg: seg, path: path, dest: filepath.Join(it.archRoot, rel), digest: digest, size: size,
		codec: ffCodec, segmentCodec: segmentCodec,
	}
	it.rep.Segments = append(it.rep.Segments, map[string]any{
		"id": seg.ID, "lens": lens, "codec": segmentCodec, "bytes": size, "sha256": digest,
		"original_path": path, "planned_archive_path": m.dest,
	})
	return m
}

func (it *archiveIT) makeMissingSegment(lens string, start time.Time) store.Segment {
	it.t.Helper()
	cam, lensPart, _ := strings.Cut(lens, "#")
	path := filepath.Join(it.recRoot, cam, lensPart, start.Format("20060102"), start.Format("150405")+".mp4")
	id, err := it.st.InsertSegment(it.t.Context(), store.Segment{
		LensID: lens, Path: path, StartMS: start.UnixMilli(), EndMS: start.Add(2 * time.Second).UnixMilli(),
		Bytes: 1, Codec: "h265", Width: 160, Height: 120, Closed: true,
	})
	if err != nil {
		it.t.Fatal(err)
	}
	seg, err := it.st.GetSegment(it.t.Context(), id)
	if err != nil {
		it.t.Fatal(err)
	}
	return seg
}

func (it *archiveIT) archiveReport() runtime.ArchiveReport {
	it.t.Helper()
	res, data := it.request(http.MethodPost, "/api/maintenance/archive", it.token, "")
	if res.StatusCode != http.StatusOK {
		it.t.Fatalf("archive status=%d body=%s", res.StatusCode, data)
	}
	var body struct {
		OK     bool                  `json:"ok"`
		Result runtime.ArchiveReport `json:"result"`
		Code   string                `json:"code"`
		Error  string                `json:"error"`
	}
	if err := json.Unmarshal(data, &body); err != nil || !body.OK {
		it.t.Fatalf("archive response: err=%v ok=%v code=%s error=%s body=%s", err, body.OK, body.Code, body.Error, data)
	}
	return body.Result
}

func (it *archiveIT) row(id int64) (path string, archivedAt int64, err error) {
	err = it.st.DB().QueryRow(`SELECT path, archived_at FROM segments WHERE id = ?`, id).Scan(&path, &archivedAt)
	return
}

func (it *archiveIT) pendingCount() (int, error) {
	var n int
	err := it.st.DB().QueryRow(`SELECT COUNT(*) FROM settings WHERE key GLOB 'archive.move.v1.*'`).Scan(&n)
	return n, err
}

func (it *archiveIT) exportPlan(lens string, from, to int64) (int, runtime.ExportPlan, []byte) {
	it.t.Helper()
	q := fmt.Sprintf("/api/export/plan?lens=%s&from=%d&to=%d", url.QueryEscape(lens), from, to)
	res, data := it.request(http.MethodGet, q, it.token, "")
	var plan runtime.ExportPlan
	if res.StatusCode == http.StatusOK {
		if err := json.Unmarshal(data, &plan); err != nil {
			it.t.Fatalf("plan decode: %v %s", err, data)
		}
	}
	return res.StatusCode, plan, data
}

func (it *archiveIT) exportMedia(lens string, from, to int64) (*http.Response, []byte) {
	it.t.Helper()
	q := fmt.Sprintf("/api/export?lens=%s&from=%d&to=%d", url.QueryEscape(lens), from, to)
	return it.request(http.MethodGet, q, it.token, "")
}

func (it *archiveIT) expectPending(path string) error {
	res, data := it.request(http.MethodGet, path, it.token, "")
	if res.StatusCode != http.StatusConflict {
		return fmt.Errorf("status=%d body=%s, want 409", res.StatusCode, data)
	}
	if !strings.Contains(string(data), "archive_recovery_pending") {
		return fmt.Errorf("body=%s missing archive_recovery_pending", data)
	}
	if res.Header.Get("Content-Disposition") != "" || strings.HasPrefix(res.Header.Get("Content-Type"), "video/") {
		return fmt.Errorf("media headers present: type=%q disp=%q", res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"))
	}
	return nil
}

func (it *archiveIT) verifyArchived(m archiveMedia) {
	it.t.Helper()
	it.check(fmt.Sprintf("segment %d original ID/index/digest/decodable", m.seg.ID), func() error {
		got, err := it.st.GetSegment(it.t.Context(), m.seg.ID)
		if err != nil {
			return err
		}
		rowPath, archivedAt, err := it.row(m.seg.ID)
		if err != nil {
			return err
		}
		if got.ID != m.seg.ID || got.LensID != m.seg.LensID || got.StartMS != m.seg.StartMS || got.EndMS != m.seg.EndMS ||
			got.Bytes != m.seg.Bytes || got.CreatedAt != m.seg.CreatedAt || rowPath != m.dest || rowPath != got.Path || archivedAt <= 0 {
			return fmt.Errorf("identity/index changed: got=%+v rowPath=%s archivedAt=%d want=%s", got, rowPath, archivedAt, m.dest)
		}
		if _, err := os.Lstat(m.path); !os.IsNotExist(err) {
			return fmt.Errorf("source still exists or unexpected error: %v", err)
		}
		digest, size, err := sha256File(m.dest)
		if err != nil {
			return err
		}
		if digest != m.digest || size != m.size {
			return fmt.Errorf("dest digest/size=%s/%d want=%s/%d", digest, size, m.digest, m.size)
		}
		rootInfo, err := os.Stat(it.archRoot)
		if err != nil {
			return err
		}
		dst, err := os.Stat(m.dest)
		if err != nil {
			return err
		}
		rootSys, rok := rootInfo.Sys().(*syscall.Stat_t)
		dstSys, dok := dst.Sys().(*syscall.Stat_t)
		if !rok || !dok || rootSys.Dev != dstSys.Dev || dst.Size() != size {
			return fmt.Errorf("archive device/stat mismatch")
		}
		codec, width, height, frames, err := it.probe(m.dest)
		if err != nil {
			return err
		}
		if codec != m.codec || width != 160 || height != 120 || frames <= 0 {
			return fmt.Errorf("probe=%s %dx%d frames=%d want %s 160x120", codec, width, height, frames, m.codec)
		}
		return it.decode(m.dest)
	})
}

func (it *archiveIT) verifyDirectRange(m archiveMedia) {
	it.t.Helper()
	it.check(fmt.Sprintf("segment %d auth Range 206/full digest", m.seg.ID), func() error {
		res, data := it.request(http.MethodGet, "/media/"+strconv.FormatInt(m.seg.ID, 10), it.token, "bytes=0-63")
		if res.StatusCode != http.StatusPartialContent || len(data) != 64 {
			return fmt.Errorf("range status=%d len=%d", res.StatusCode, len(data))
		}
		wantRange := fmt.Sprintf("bytes 0-63/%d", m.size)
		if res.Header.Get("Content-Range") != wantRange {
			return fmt.Errorf("Content-Range=%q want %q", res.Header.Get("Content-Range"), wantRange)
		}
		full, err := os.ReadFile(m.dest)
		if err != nil {
			return err
		}
		if !bytes.Equal(data, full[:64]) {
			return fmt.Errorf("range bytes differ from archive")
		}
		res, data = it.request(http.MethodGet, "/media/"+strconv.FormatInt(m.seg.ID, 10), it.token, "")
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("full status=%d body=%s", res.StatusCode, data)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != m.digest {
			return fmt.Errorf("full body digest mismatch")
		}
		return nil
	})
}

// TestArchiveMediaIntegration is the manual integration suite: it requires two
// mounted temporary filesystems with distinct device/mount IDs and real
// ffmpeg/ffprobe. Without those mounts it skips, so ordinary go test runs do
// not touch host filesystems or synthesize media.
func TestArchiveMediaIntegration(t *testing.T) {
	it := newArchiveIT(t)
	it.signIn()
	ctx := t.Context()
	base := time.Now().Add(-30 * 24 * time.Hour).Truncate(time.Second)

	a := it.makeSegment("cam#1", "h264", "testsrc2=size=160x120:rate=10", base)
	b := it.makeSegment("cam#2", "h265", "smptebars=size=160x120:rate=10", base.Add(10*time.Second))
	c := it.makeSegment("cam#1", "h264", "testsrc=size=160x120:rate=10", base.Add(20*time.Second))
	d := it.makeSegment("cam#3", "h264", "color=c=blue:size=160x120:rate=10", base.Add(30*time.Second))

	// Conflict: a different existing file at D's archive destination.
	if err := os.MkdirAll(filepath.Dir(d.dest), 0o755); err != nil {
		t.Fatal(err)
	}
	conflictBody := []byte("conflicting-destination-bytes")
	if err := os.WriteFile(d.dest, conflictBody, 0o600); err != nil {
		t.Fatal(err)
	}

	first := it.archiveReport()
	it.check("archive HTTP entry moves old media and refuses conflict", func() error {
		if first.Candidates != 4 || first.Copied != 3 || first.Moved != 3 || first.Present != 0 || first.Failed != 1 ||
			first.Bytes != a.size+b.size+c.size {
			return fmt.Errorf("report=%+v want 4 candidates, 3 copied/moved, 1 failed, bytes=%d", first, a.size+b.size+c.size)
		}
		for _, m := range []archiveMedia{a, b, c} {
			it.verifyArchived(m)
		}
		rowPath, archivedAt, err := it.row(d.seg.ID)
		if err != nil {
			return err
		}
		if rowPath != d.path || archivedAt != 0 {
			return fmt.Errorf("conflict changed index: path=%s archived=%d", rowPath, archivedAt)
		}
		if got, _, err := sha256File(d.path); err != nil || got != d.digest {
			return fmt.Errorf("conflict source digest changed: %s %v", got, err)
		}
		if got, err := os.ReadFile(d.dest); err != nil || !bytes.Equal(got, conflictBody) {
			return fmt.Errorf("conflict destination overwritten: %q %v", got, err)
		}
		n, err := it.pendingCount()
		if err != nil || n != 0 {
			return fmt.Errorf("pending=%d err=%v after refused conflict", n, err)
		}
		it.rep.Details["conflict"] = map[string]any{
			"candidates": first.Candidates, "failed": first.Failed, "dest_sha256": sha256Bytes(conflictBody),
		}
		return nil
	})

	// Retry after removing the conflicting destination must archive D cleanly.
	if err := os.Remove(d.dest); err != nil {
		t.Fatal(err)
	}
	second := it.archiveReport()
	it.check("archive retry after conflict moves segment", func() error {
		if second.Candidates != 1 || second.Copied != 1 || second.Moved != 1 || second.Present != 0 || second.Failed != 0 || second.Bytes != d.size {
			return fmt.Errorf("report=%+v", second)
		}
		it.verifyArchived(d)
		return nil
	})

	it.check("archive volume identity persisted", func() error {
		id, known, err := it.st.GetStorageIdentity(ctx, it.archRoot)
		if err != nil || !known {
			return fmt.Errorf("known=%v err=%v", known, err)
		}
		if id.Source == "" || id.FSType == "" || !strings.HasPrefix(id.Note, "archive-bind-root:") {
			return fmt.Errorf("identity=%+v", id)
		}
		it.rep.Details["storage_identity"] = id
		return nil
	})

	// Reopen the database and run the real reconcile sweep on the same rows.
	it.reopen()
	it.check("reopen database and reconcile preserve archived rows", func() error {
		rep, err := it.live.ReconcileRecordings(ctx, false)
		if err != nil {
			return err
		}
		if rep.Indexed != 0 || rep.DeletedRows != 0 || len(rep.Errors) != 0 {
			return fmt.Errorf("reconcile=%+v", rep)
		}
		for _, m := range []archiveMedia{a, b, c, d} {
			got, err := it.st.GetSegment(ctx, m.seg.ID)
			if err != nil {
				return err
			}
			rowPath, archivedAt, err := it.row(m.seg.ID)
			if err != nil {
				return err
			}
			if got.ID != m.seg.ID || got.CreatedAt != m.seg.CreatedAt || got.Path != m.dest || rowPath != m.dest || archivedAt <= 0 {
				return fmt.Errorf("row changed after reopen/reconcile: %+v rowPath=%s archived=%d", got, rowPath, archivedAt)
			}
		}
		n, err := it.pendingCount()
		if err != nil || n != 0 {
			return fmt.Errorf("pending=%d err=%v", n, err)
		}
		return nil
	})
	it.check("auth still required after reopen", func() error {
		for _, path := range []string{
			"/media/" + strconv.FormatInt(a.seg.ID, 10),
			"/media/" + strconv.FormatInt(b.seg.ID, 10) + "?codec=h264",
			fmt.Sprintf("/api/export/plan?lens=%s&from=%d&to=%d", url.QueryEscape("cam#1"), a.seg.StartMS, c.seg.EndMS),
			fmt.Sprintf("/api/export?lens=%s&from=%d&to=%d", url.QueryEscape("cam#1"), a.seg.StartMS, c.seg.EndMS),
		} {
			res, _ := it.request(http.MethodGet, path, "", "")
			if res.StatusCode != http.StatusUnauthorized {
				return fmt.Errorf("%s status=%d want 401", path, res.StatusCode)
			}
		}
		return nil
	})

	it.verifyDirectRange(a)
	it.verifyDirectRange(b)

	it.check("H.264 transcode of HEVC is decoded", func() error {
		res, data := it.request(http.MethodGet, "/media/"+strconv.FormatInt(b.seg.ID, 10)+"?codec=h264&h=240", it.token, "")
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "video/mp4" || len(data) == 0 {
			return fmt.Errorf("status=%d type=%q len=%d body=%s", res.StatusCode, res.Header.Get("Content-Type"), len(data), data)
		}
		out := filepath.Join(t.TempDir(), "transcode.mp4")
		if err := os.WriteFile(out, data, 0o600); err != nil {
			return err
		}
		codec, _, _, frames, err := it.probe(out)
		if err != nil {
			return err
		}
		if codec != "h264" || frames <= 0 {
			return fmt.Errorf("transcode probe codec=%s frames=%d", codec, frames)
		}
		if err := it.decode(out); err != nil {
			return err
		}
		it.rep.Details["transcode"] = map[string]any{"bytes": len(data), "sha256": sha256Bytes(data), "frames": frames}
		return nil
	})

	it.check("export plan and multi-segment H.264 export", func() error {
		status, plan, data := it.exportPlan("cam#1", a.seg.StartMS, c.seg.EndMS)
		if status != http.StatusOK || plan.Segments != 2 || plan.Bytes != a.size+c.size {
			return fmt.Errorf("plan status=%d plan=%+v body=%s", status, plan, data)
		}
		res, data := it.exportMedia("cam#1", a.seg.StartMS, c.seg.EndMS)
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "video/mp4" ||
			res.Header.Get("X-Kanjia-Segments") != "2" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") {
			return fmt.Errorf("export status=%d headers=%v body=%s", res.StatusCode, res.Header, data)
		}
		out := filepath.Join(t.TempDir(), "export-h264.mp4")
		if err := os.WriteFile(out, data, 0o600); err != nil {
			return err
		}
		codec, _, _, frames, err := it.probe(out)
		if err != nil {
			return err
		}
		if codec != "h264" || frames <= 20 {
			return fmt.Errorf("export probe codec=%s frames=%d", codec, frames)
		}
		if err := it.decode(out); err != nil {
			return err
		}
		it.rep.Details["export_h264"] = map[string]any{"bytes": len(data), "sha256": sha256Bytes(data), "frames": frames, "segments": plan.Segments}
		return nil
	})

	it.check("HEVC export and decode", func() error {
		status, plan, data := it.exportPlan("cam#2", b.seg.StartMS, b.seg.EndMS)
		if status != http.StatusOK || plan.Segments != 1 || plan.Bytes != b.size {
			return fmt.Errorf("plan status=%d plan=%+v body=%s", status, plan, data)
		}
		res, data := it.exportMedia("cam#2", b.seg.StartMS, b.seg.EndMS)
		if res.StatusCode != http.StatusOK || res.Header.Get("X-Kanjia-Segments") != "1" {
			return fmt.Errorf("export status=%d headers=%v body=%s", res.StatusCode, res.Header, data)
		}
		out := filepath.Join(t.TempDir(), "export-hevc.mp4")
		if err := os.WriteFile(out, data, 0o600); err != nil {
			return err
		}
		codec, _, _, frames, err := it.probe(out)
		if err != nil {
			return err
		}
		if codec != "hevc" || frames <= 0 {
			return fmt.Errorf("export probe codec=%s frames=%d", codec, frames)
		}
		if err := it.decode(out); err != nil {
			return err
		}
		it.rep.Details["export_hevc"] = map[string]any{"bytes": len(data), "sha256": sha256Bytes(data), "frames": frames, "segments": plan.Segments}
		return nil
	})

	// Pending move: use the real journaled commit entry and interrupt it after
	// the source is isolated but before retirement completes.
	e := it.makeSegment("cam#2", "h265", "color=c=green:size=160x120:rate=10", base.Add(40*time.Second))
	if err := os.MkdirAll(filepath.Dir(e.dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.dest, mustReadFile(t, e.path), 0o600); err != nil {
		t.Fatal(err)
	}
	interruptArchive(t, it.st, e.seg, e.dest, []byte("replacement-not-original"))

	it.check("pending move rejects its ID and window while other media stays readable", func() error {
		n, err := it.pendingCount()
		if err != nil || n != 1 {
			return fmt.Errorf("pending=%d err=%v", n, err)
		}
		for _, path := range []string{
			"/media/" + strconv.FormatInt(e.seg.ID, 10),
			"/media/" + strconv.FormatInt(e.seg.ID, 10) + "?codec=h264",
			fmt.Sprintf("/api/export/plan?lens=%s&from=%d&to=%d", url.QueryEscape("cam#2"), e.seg.StartMS, e.seg.EndMS),
			fmt.Sprintf("/api/export?lens=%s&from=%d&to=%d", url.QueryEscape("cam#2"), e.seg.StartMS, e.seg.EndMS),
			fmt.Sprintf("/api/export/plan?lens=%s&from=%d&to=%d", url.QueryEscape("cam#2"), b.seg.StartMS, e.seg.EndMS),
			fmt.Sprintf("/api/export?lens=%s&from=%d&to=%d", url.QueryEscape("cam#2"), b.seg.StartMS, e.seg.EndMS),
		} {
			if err := it.expectPending(path); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
		if status, plan, data := it.exportPlan("cam#2", b.seg.StartMS, b.seg.EndMS); status != http.StatusOK || plan.Segments != 1 {
			return fmt.Errorf("healthy window blocked: status=%d plan=%+v body=%s", status, plan, data)
		}
		it.verifyDirectRange(b)
		if status, plan, data := it.exportPlan("cam#1", a.seg.StartMS, c.seg.EndMS); status != http.StatusOK || plan.Segments != 2 {
			return fmt.Errorf("other lens blocked: status=%d plan=%+v body=%s", status, plan, data)
		}
		return nil
	})

	it.check("pending move recovery restores original ID and readable media", func() error {
		// First reconcile moves the ID to the verified isolated original while the
		// original name is occupied; it must remain pending and unreadable.
		rec1, err := it.live.ReconcileRecordings(ctx, false)
		if err != nil {
			return err
		}
		_ = rec1
		n, err := it.pendingCount()
		if err != nil || n != 1 {
			return fmt.Errorf("pending after first reconcile=%d err=%v", n, err)
		}
		got, err := it.st.GetSegment(ctx, e.seg.ID)
		if err != nil {
			return err
		}
		if got.Path == e.path || got.Path == e.dest || !strings.HasPrefix(filepath.Base(got.Path), fmt.Sprintf(".kanjia-archive-%d-", e.seg.ID)) {
			return fmt.Errorf("first reconcile path=%s", got.Path)
		}
		if err := it.expectPending("/media/" + strconv.FormatInt(e.seg.ID, 10)); err != nil {
			return err
		}
		// Free the original name; the second reconcile restores the source and
		// clears the exact journal row.
		if err := os.Rename(e.path, e.path+".placeholder"); err != nil {
			return err
		}
		rec2, err := it.live.ReconcileRecordings(ctx, false)
		if err != nil {
			return err
		}
		n, err = it.pendingCount()
		if err != nil || n != 0 {
			return fmt.Errorf("pending after recovery=%d err=%v", n, err)
		}
		rowPath, archivedAt, err := it.row(e.seg.ID)
		if err != nil {
			return err
		}
		if rowPath != e.path || archivedAt != 0 {
			return fmt.Errorf("recovered path=%s archived=%d want=%s", rowPath, archivedAt, e.path)
		}
		digest, size, err := sha256File(e.path)
		if err != nil || digest != e.digest || size != e.size {
			return fmt.Errorf("recovered source digest=%s size=%d err=%v", digest, size, err)
		}
		if data, err := os.ReadFile(e.dest); err != nil || string(data) != "replacement-not-original" {
			return fmt.Errorf("unrelated destination changed: %q %v", data, err)
		}
		res, data := it.request(http.MethodGet, "/media/"+strconv.FormatInt(e.seg.ID, 10), it.token, "bytes=0-63")
		if res.StatusCode != http.StatusPartialContent || len(data) != 64 {
			return fmt.Errorf("recovered range status=%d len=%d", res.StatusCode, len(data))
		}
		want := mustReadFile(t, e.path)[:64]
		if !bytes.Equal(data, want) {
			return fmt.Errorf("recovered bytes differ")
		}
		res, data = it.request(http.MethodGet, "/media/"+strconv.FormatInt(e.seg.ID, 10)+"?codec=h264&h=240", it.token, "")
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "video/mp4" || len(data) == 0 {
			return fmt.Errorf("recovered transcode status=%d type=%q len=%d", res.StatusCode, res.Header.Get("Content-Type"), len(data))
		}
		out := filepath.Join(t.TempDir(), "recovered.mp4")
		if err := os.WriteFile(out, data, 0o600); err != nil {
			return err
		}
		codec, _, _, frames, err := it.probe(out)
		if err != nil || codec != "h264" || frames <= 0 || it.decode(out) != nil {
			return fmt.Errorf("recovered transcode probe=%s frames=%d err=%v", codec, frames, err)
		}
		status, plan, body := it.exportPlan("cam#2", e.seg.StartMS, e.seg.EndMS)
		if status != http.StatusOK || plan.Segments != 1 {
			return fmt.Errorf("recovered plan status=%d plan=%+v body=%s", status, plan, body)
		}
		res, data = it.exportMedia("cam#2", e.seg.StartMS, e.seg.EndMS)
		if res.StatusCode != http.StatusOK || res.Header.Get("X-Kanjia-Segments") != "1" || len(data) == 0 {
			return fmt.Errorf("recovered export status=%d headers=%v len=%d", res.StatusCode, res.Header, len(data))
		}
		it.rep.Details["recovery"] = map[string]any{
			"first_reconcile_indexed": rec1.Indexed, "first_reconcile_errors": len(rec1.Errors),
			"second_reconcile_indexed": rec2.Indexed, "second_reconcile_errors": len(rec2.Errors),
			"restored_sha256": e.digest,
		}
		return nil
	})

	// Missing file: every media endpoint rejects before success headers, while
	// the metadata-only export plan still describes the row.
	f := it.makeMissingSegment("cam#4", base.Add(50*time.Second))
	it.check("missing media fails before media headers", func() error {
		if status, plan, data := it.exportPlan("cam#3", d.seg.StartMS, d.seg.EndMS); status != http.StatusOK || plan.Segments != 1 {
			return fmt.Errorf("archived export plan status=%d plan=%+v body=%s", status, plan, data)
		}
		if status, plan, data := it.exportPlan("cam#4", f.StartMS, f.EndMS); status != http.StatusOK || plan.Segments != 1 {
			return fmt.Errorf("missing plan status=%d plan=%+v body=%s", status, plan, data)
		}
		for _, path := range []string{
			"/media/" + strconv.FormatInt(f.ID, 10),
			"/media/" + strconv.FormatInt(f.ID, 10) + "?codec=h264",
			fmt.Sprintf("/api/export?lens=%s&from=%d&to=%d", url.QueryEscape("cam#4"), f.StartMS, f.EndMS),
		} {
			res, data := it.request(http.MethodGet, path, it.token, "")
			if res.StatusCode != http.StatusNotFound || res.Header.Get("Content-Disposition") != "" || strings.HasPrefix(res.Header.Get("Content-Type"), "video/") {
				return fmt.Errorf("%s status=%d type=%q disp=%q body=%s", path, res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"), data)
			}
		}
		return nil
	})
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sha256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
