//go:build linux

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kanjia/internal/auth"
	"kanjia/internal/config"
	"kanjia/internal/hub"
	"kanjia/internal/logs"
	"kanjia/internal/media"
	"kanjia/internal/recorder"
	"kanjia/internal/rtspserver"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

type rtspITReport struct {
	SHA        string         `json:"sha"`
	RunID      string         `json:"run_id"`
	RunAttempt string         `json:"run_attempt"`
	Passed     bool           `json:"passed"`
	Checks     []string       `json:"checks"`
	Details    map[string]any `json:"details"`
}

type rtspIT struct {
	t            *testing.T
	cfg          config.Config
	live         *runtime.Runtime
	st           *store.Store
	srv          *httptest.Server
	token        string
	ffmpeg       string
	ffprobe      string
	rep          rtspITReport
	opensTarget  atomic.Int64
	opensSibling atomic.Int64
}

func rtspAUs(ffmpeg, dir string) ([]media.Frame, [][]byte, error) {
	raw := filepath.Join(dir, "synthetic.h264")
	args := []string{
		"-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=160x120:rate=10",
		"-t", "2", "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency",
		"-pix_fmt", "yuv420p", "-g", "5", "-keyint_min", "5", "-sc_threshold", "0",
		"-bf", "0", "-an", "-f", "h264", raw,
	}
	if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		return nil, nil, fmt.Errorf("generate synthetic h264: %w: %s", err, out)
	}
	data, err := os.ReadFile(raw)
	if err != nil {
		return nil, nil, err
	}
	sp := media.NewAUSplitter(media.CodecH264)
	aus := sp.Feed(data)
	if tail := sp.Flush(); len(tail) > 0 {
		aus = append(aus, tail)
	}
	var frames []media.Frame
	firstKey := -1
	for _, au := range aus {
		if len(au) == 0 {
			continue
		}
		key, params := media.Classify(media.CodecH264, au)
		if key && params && firstKey < 0 {
			firstKey = len(frames)
		}
		frames = append(frames, media.Frame{
			Codec: media.CodecH264, Keyframe: key, HasParams: params, Data: au,
		})
	}
	if firstKey < 0 || len(frames) < 5 {
		return nil, nil, fmt.Errorf("synthetic h264 produced %d access units, no keyframe+params", len(frames))
	}
	// Start the loop on a keyframe carrying parameter sets so the SDP always
	// has SPS/PPS and the first recorded frame can open a segment.
	frames = append(frames[firstKey:], frames[:firstKey]...)
	params := media.ParamSets(media.CodecH264, frames[0].Data)
	if len(params) == 0 {
		return nil, nil, fmt.Errorf("synthetic h264 keyframe has no parameter sets")
	}
	return frames, params, nil
}

func rtspSyntheticStream(template []media.Frame, params [][]byte) *rtspserver.Stream {
	frames := make(chan media.Frame, 32)
	done := make(chan struct{})
	closeDone := sync.OnceFunc(func() { close(done) })
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		var seq uint32
		send := func() bool {
			f := template[int(seq)%len(template)]
			seq++
			f.PTS = time.Now().UnixMicro()
			f.Seq = seq
			f.Lens = ""
			select {
			case frames <- f:
				return true
			case <-done:
				return false
			}
		}
		if !send() {
			return
		}
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if !send() {
					return
				}
			}
		}
	}()
	return &rtspserver.Stream{
		Codec: media.CodecH264, Params: params, Frames: frames, Done: done, Close: closeDone,
	}
}

func newRTSPIT(t *testing.T) *rtspIT {
	t.Helper()
	if os.Getenv("KJ_RTSP_INTEGRATION") != "1" {
		t.Skip("KJ_RTSP_INTEGRATION=1 is required")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatalf("ffmpeg not found: %v", err)
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Fatalf("ffprobe not found: %v", err)
	}
	dir := t.TempDir()
	template, params, err := rtspAUs(ffmpeg, dir)
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("data_dir: "+filepath.ToSlash(dir)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Storage.RecordingsDir = filepath.Join(dir, "recordings")
	cfg.Storage.ArchiveDir = ""
	cfg.Storage.ArchiveAfterDays = 0
	cfg.Storage.SegmentSec = 60
	cfg.Storage.MaxSegmentMB = 1024
	cfg.Storage.RecordMode = "continuous"
	cfg.Storage.Audio = false
	cfg.Storage.RetainDays = 30
	cfg.Storage.MinFreeGB = 0
	cfg.Motion.Enabled = false
	cfg.AI.Enabled = false
	cfg.MQTT.Enabled = false
	cfg.FFmpeg = ffmpeg
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	it := &rtspIT{
		t: t, cfg: cfg, ffmpeg: ffmpeg, ffprobe: ffprobe,
		rep: rtspITReport{
			SHA: os.Getenv("GITHUB_SHA"), RunID: os.Getenv("GITHUB_RUN_ID"),
			RunAttempt: os.Getenv("GITHUB_RUN_ATTEMPT"), Checks: []string{}, Details: map[string]any{},
		},
	}
	if reportPath := os.Getenv("KJ_RTSP_REPORT"); reportPath != "" {
		t.Cleanup(func() {
			it.rep.Passed = !t.Failed()
			data, err := json.MarshalIndent(it.rep, "", "  ")
			if err == nil {
				err = os.WriteFile(reportPath, append(data, '\n'), 0o644)
			}
			if err != nil {
				t.Logf("write rtsp report %s: %v", reportPath, err)
			}
		})
	}

	var rtspSrv *rtspserver.Server
	var addr string
	for attempt := 0; attempt < 5; attempt++ {
		ln, lerr := net.Listen("tcp", "127.0.0.1:0")
		if lerr != nil {
			t.Fatal(lerr)
		}
		addr = ln.Addr().String()
		_ = ln.Close()
		rtspSrv = rtspserver.New(rtspserver.Options{
			Addr: addr, Logger: log,
			Open: func(lens string) (*rtspserver.Stream, error) {
				switch lens {
				case "target":
					it.opensTarget.Add(1)
					return rtspSyntheticStream(template, params), nil
				case "sibling":
					it.opensSibling.Add(1)
					return rtspSyntheticStream(template, params), nil
				default:
					return nil, fmt.Errorf("unknown synthetic stream %q", lens)
				}
			},
		})
		if serr := rtspSrv.Start(); serr == nil {
			break
		}
		rtspSrv = nil
	}
	if rtspSrv == nil {
		t.Fatal("start synthetic RTSP server failed")
	}
	t.Cleanup(func() { _ = rtspSrv.Close() })

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	st.SetSegmentRoots([]string{cfg.Storage.RecordingsDir})
	ctx := context.Background()
	putITCamera := func(camID, host string, record bool) {
		if err := st.PutCamera(ctx, store.Camera{
			ID: camID, Name: camID, Source: store.CameraSourceRTSP, Host: host,
			Transport: store.CameraTransportAuto, Channels: 1, Enabled: true,
		}); err != nil {
			t.Fatalf("put camera %s: %v", camID, err)
		}
		if err := st.PutLens(ctx, store.Lens{
			ID: camID + "#1", CameraID: camID, Channel: 1, Role: "main", Name: camID + " lens1",
			Quality: 3, Record: record, RecordMode: recorder.ModeContinuous, Detect: false, Enabled: true,
		}); err != nil {
			t.Fatalf("put lens %s: %v", camID, err)
		}
	}
	baseURL := "rtsp://" + addr + "/lens/"
	putITCamera("targetcam", baseURL+"target", false)
	putITCamera("siblingcam", baseURL+"sibling", true)

	as := auth.New(st, log)
	t.Setenv("KANJIA_INITIAL_PASSWORD", testPassword)
	if _, _, created, err := as.Bootstrap(ctx, filepath.Join(dir, "initial-admin.txt")); err != nil || !created {
		t.Fatalf("bootstrap: created=%v err=%v", created, err)
	}
	sink, err := logs.New(logs.Options{Buffer: 200})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sink.Close() })
	live := runtime.New(cfg, st, log)
	if err := live.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	t.Cleanup(live.Stop)
	srv := httptest.NewServer(New(Deps{Cfg: cfg, Store: st, Auth: as, Log: log, Logs: sink, Live: live}))
	t.Cleanup(srv.Close)
	it.live, it.st, it.srv = live, st, srv
	it.rep.Details["synthetic_h264"] = map[string]any{
		"access_units": len(template), "param_sets": len(params), "fps": 10, "size": "160x120",
	}
	return it
}

func (it *rtspIT) doJSON(method, path string, body []byte) (*http.Response, []byte) {
	it.t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = strings.NewReader(string(body))
	}
	req, err := http.NewRequestWithContext(it.t.Context(), method, it.srv.URL+path, rdr)
	if err != nil {
		it.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if it.token != "" {
		req.Header.Set("Authorization", "Bearer "+it.token)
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

func (it *rtspIT) signIn() {
	it.t.Helper()
	login, _ := json.Marshal(map[string]string{"username": "admin", "password": testPassword})
	res, data := it.doJSON(http.MethodPost, "/api/auth/login", login)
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
	change, _ := json.Marshal(map[string]string{"old": testPassword, "new": "a-new-longer-password"})
	res, data = it.doJSON(http.MethodPost, "/api/auth/password", change)
	if res.StatusCode != http.StatusOK {
		it.t.Fatalf("change initial password: %d %s", res.StatusCode, data)
	}
}

func (it *rtspIT) check(name string, fn func() error) {
	it.t.Helper()
	if err := fn(); err != nil {
		it.t.Fatalf("%s: %v", name, err)
	}
	it.rep.Checks = append(it.rep.Checks, name)
}

func rtspWait(timeout time.Duration, fn func() (bool, string)) error {
	deadline := time.Now().Add(timeout)
	var last string
	for {
		ok, msg := fn()
		if ok {
			return nil
		}
		last = msg
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout: %s", last)
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func rtspRecStats(live *runtime.Runtime, lens string) (recorder.RecorderStats, bool) {
	for _, s := range live.RecorderStats() {
		if s.Lens == lens {
			return s, true
		}
	}
	return recorder.RecorderStats{}, false
}

func rtspHubStats(live *runtime.Runtime, camID string) (hub.Stats, bool) {
	for _, s := range live.Stats() {
		if s.ID == camID {
			return s, true
		}
	}
	return hub.Stats{}, false
}

// TestRTSPRecordOnlyPatchIntegration is the manual GitHub-hosted suite for
// ARC-01: a synthetic standby RTSP source served on loopback, two real RTSP
// cameras (one idle, one recording), the real runtime and HTTP server. An
// actual PATCH /api/lenses/{id} with only record=true must start the standby
// writer; closing it must leave a fully FFmpeg-decodable indexed segment while
// the sibling lens keeps writing.
func TestRTSPRecordOnlyPatchIntegration(t *testing.T) {
	it := newRTSPIT(t)
	it.signIn()
	ctx := t.Context()
	const targetCam, targetLens = "targetcam", "targetcam#1"
	const siblingCam, siblingLens = "siblingcam", "siblingcam#1"

	var sibBefore recorder.RecorderStats
	it.check("standby target has no upstream while sibling writes", func() error {
		if err := rtspWait(30*time.Second, func() (bool, string) {
			s, ok := rtspRecStats(it.live, siblingLens)
			if !ok {
				return false, "sibling recorder not created"
			}
			if !s.Open || s.Frames < 3 || s.LastVideoMS == 0 || s.Path == "" {
				return false, fmt.Sprintf("sibling open=%t frames=%d last_video=%d path=%q", s.Open, s.Frames, s.LastVideoMS, s.Path)
			}
			sibBefore = s
			return true, ""
		}); err != nil {
			return err
		}
		if n := it.opensTarget.Load(); n != 0 {
			return fmt.Errorf("standby target opened upstream %d times before PATCH", n)
		}
		if _, ok := rtspRecStats(it.live, targetLens); ok {
			return fmt.Errorf("standby target created a recorder before PATCH")
		}
		hs, ok := rtspHubStats(it.live, targetCam)
		if !ok || hs.Running || hs.RecordSubs != 0 || hs.Subs != 0 {
			return fmt.Errorf("target hub state running=%t subs=%d record_subs=%d", hs.Running, hs.Subs, hs.RecordSubs)
		}
		it.rep.Details["standby"] = map[string]any{
			"sibling_frames": sibBefore.Frames, "sibling_path": sibBefore.Path,
			"target_source_opens": it.opensTarget.Load(), "sibling_source_opens": it.opensSibling.Load(),
		}
		return nil
	})

	var targetOpen recorder.RecorderStats
	it.check("HTTP PATCH record=true starts standby RTSP writing", func() error {
		body := []byte(`{"record":true}`)
		res, data := it.doJSON(http.MethodPatch, "/api/lenses/"+url.PathEscape(targetLens), body)
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("status=%d body=%s", res.StatusCode, data)
		}
		var got struct {
			ID         string `json:"id"`
			Record     bool   `json:"record"`
			Detect     bool   `json:"detect"`
			Enabled    bool   `json:"enabled"`
			RecordMode string `json:"record_mode"`
		}
		if err := json.Unmarshal(data, &got); err != nil {
			return fmt.Errorf("decode response: %v %s", err, data)
		}
		if got.ID != targetLens || !got.Record || got.Detect || !got.Enabled || got.RecordMode != recorder.ModeContinuous {
			return fmt.Errorf("patch response=%+v body=%s", got, data)
		}
		saved, err := it.st.GetLens(ctx, targetLens)
		if err != nil {
			return err
		}
		if !saved.Record || saved.Detect || !saved.Enabled || saved.RecordMode != recorder.ModeContinuous {
			return fmt.Errorf("persisted lens=%+v", saved)
		}
		if err := rtspWait(30*time.Second, func() (bool, string) {
			s, ok := rtspRecStats(it.live, targetLens)
			if !ok {
				return false, "target recorder not created"
			}
			if !s.Open || s.Frames < 8 || s.LastVideoMS == 0 || s.Path == "" {
				return false, fmt.Sprintf("target open=%t frames=%d last_video=%d path=%q", s.Open, s.Frames, s.LastVideoMS, s.Path)
			}
			hs, hok := rtspHubStats(it.live, targetCam)
			if !hok || !hs.Running || hs.RecordSubs != 1 {
				return false, fmt.Sprintf("target hub running=%t record_subs=%d", hs.Running, hs.RecordSubs)
			}
			if it.opensTarget.Load() == 0 {
				return false, "target source never opened"
			}
			targetOpen = s
			return true, ""
		}); err != nil {
			return err
		}
		if err := rtspWait(15*time.Second, func() (bool, string) {
			s, ok := rtspRecStats(it.live, siblingLens)
			if !ok {
				return false, "sibling recorder missing"
			}
			if !s.Open || s.Path != sibBefore.Path || s.StartMS != sibBefore.StartMS || s.Frames <= sibBefore.Frames {
				return false, fmt.Sprintf("sibling open=%t frames=%d want>%d path_same=%t", s.Open, s.Frames, sibBefore.Frames, s.Path == sibBefore.Path)
			}
			return true, ""
		}); err != nil {
			return err
		}
		sibNow, _ := rtspRecStats(it.live, siblingLens)
		it.rep.Details["patch_on"] = map[string]any{
			"request_body": string(body), "target_frames": targetOpen.Frames, "target_path": targetOpen.Path,
			"target_source_opens": it.opensTarget.Load(), "sibling_frames": sibNow.Frames,
		}
		return nil
	})

	it.check("PATCH record=false closes decodable segment; sibling keeps writing", func() error {
		sibBeforeClose, ok := rtspRecStats(it.live, siblingLens)
		if !ok || !sibBeforeClose.Open {
			return fmt.Errorf("sibling not open before target close")
		}
		body := []byte(`{"record":false}`)
		res, data := it.doJSON(http.MethodPatch, "/api/lenses/"+url.PathEscape(targetLens), body)
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("status=%d body=%s", res.StatusCode, data)
		}
		var got struct {
			Record bool `json:"record"`
		}
		if err := json.Unmarshal(data, &got); err != nil || got.Record {
			return fmt.Errorf("patch response=%s err=%v", data, err)
		}
		saved, err := it.st.GetLens(ctx, targetLens)
		if err != nil || saved.Record {
			return fmt.Errorf("persisted record=%t err=%v", saved.Record, err)
		}
		var seg store.Segment
		if err := rtspWait(15*time.Second, func() (bool, string) {
			segs, err := it.st.ListSegments(ctx, store.SegmentRange{LensID: targetLens, Limit: 10})
			if err != nil {
				return false, err.Error()
			}
			for _, s := range segs {
				if s.Closed && s.Path != "" && s.Bytes > 0 {
					seg = s
					return true, ""
				}
			}
			return false, fmt.Sprintf("closed segments=%d", len(segs))
		}); err != nil {
			return err
		}
		if seg.LensID != targetLens || seg.Error != "" || seg.Codec != "h264" || seg.Width != 160 || seg.Height != 120 || seg.EndMS <= seg.StartMS {
			return fmt.Errorf("indexed segment=%+v", seg)
		}
		info, err := os.Stat(seg.Path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() != seg.Bytes {
			return fmt.Errorf("segment file size=%d regular=%t row bytes=%d", info.Size(), info.Mode().IsRegular(), seg.Bytes)
		}
		out, err := exec.CommandContext(ctx, it.ffprobe, "-v", "error", "-select_streams", "v:0",
			"-count_frames", "-show_entries", "stream=codec_name,width,height,nb_read_frames",
			"-of", "json", seg.Path).Output()
		if err != nil {
			return fmt.Errorf("ffprobe %s: %w", seg.Path, err)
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
			return fmt.Errorf("ffprobe parse: %v %s", err, out)
		}
		st := parsed.Streams[0]
		frames, err := strconv.Atoi(st.Frames)
		if err != nil || st.CodecName != "h264" || st.Width != 160 || st.Height != 120 || frames < 3 {
			return fmt.Errorf("ffprobe stream=%+v frames=%d err=%v", st, frames, err)
		}
		dec, err := exec.CommandContext(ctx, it.ffmpeg, "-v", "error", "-xerror", "-i", seg.Path, "-f", "null", "-").CombinedOutput()
		if err != nil {
			return fmt.Errorf("ffmpeg decode %s: %w: %s", seg.Path, err, dec)
		}
		if strings.TrimSpace(string(dec)) != "" {
			return fmt.Errorf("ffmpeg decode emitted errors: %s", dec)
		}
		if err := rtspWait(15*time.Second, func() (bool, string) {
			s, ok := rtspRecStats(it.live, siblingLens)
			if !ok {
				return false, "sibling recorder missing"
			}
			if !s.Open || s.Path != sibBeforeClose.Path || s.StartMS != sibBeforeClose.StartMS || s.Frames <= sibBeforeClose.Frames+2 {
				return false, fmt.Sprintf("sibling open=%t frames=%d want>%d path_same=%t", s.Open, s.Frames, sibBeforeClose.Frames+2, s.Path == sibBeforeClose.Path)
			}
			return true, ""
		}); err != nil {
			return err
		}
		sibAfter, _ := rtspRecStats(it.live, siblingLens)
		it.rep.Details["patch_off"] = map[string]any{
			"request_body": string(body), "segment_id": seg.ID, "segment_path": seg.Path,
			"segment_bytes": seg.Bytes, "segment_frames": frames, "segment_start_ms": seg.StartMS,
			"segment_end_ms": seg.EndMS, "decode": "clean",
			"sibling_frames_before": sibBeforeClose.Frames, "sibling_frames_after": sibAfter.Frames,
		}
		return nil
	})
}
