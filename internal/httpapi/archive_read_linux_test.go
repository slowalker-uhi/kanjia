//go:build linux

package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

func archiveHTTP(t *testing.T, h *harness) (*runtime.Runtime, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	live := runtime.New(h.cfg, h.st, log)
	h.srv.Close()
	h.srv = httptest.NewServer(New(Deps{Cfg: h.cfg, Store: h.st, Auth: h.as, Log: log, Logs: h.logs, Live: live}))
	t.Cleanup(h.srv.Close)
	return live, h.login(t)
}

func archiveGet(t *testing.T, h *harness, token, path, byteRange string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if token == "" {
		req.Header.Del("Authorization")
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	res, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, data
}

// Cause a real journal entry: displace the target at the final check and
// occupy the original name, preventing the no-replace rollback.
func interruptArchive(t *testing.T, st *store.Store, seg store.Segment, dest string, replacement []byte) {
	t.Helper()
	err := st.CommitSegmentArchive(t.Context(), seg, dest, 1234, true, func(staged bool) error {
		if !staged {
			return nil
		}
		if err := os.Rename(dest, dest+".original"); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{seg.Path, dest} {
			if err := os.WriteFile(p, replacement, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return store.ErrSegmentIdentityChanged
	})
	if !errors.Is(err, store.ErrSegmentIdentityChanged) {
		t.Fatalf("expected failed move: %v", err)
	}
}

func checkArchiveRefusal(t *testing.T, h *harness, token string, id int64, window string) {
	t.Helper()
	media := "/media/" + itoa(id)
	for _, path := range []string{media, media + "?codec=h264", "/api/export/plan" + window, "/api/export" + window} {
		res, body := h.do(t, http.MethodGet, path, token, nil)
		if res.StatusCode != http.StatusConflict || body["error"] != "archive_recovery_pending" || res.Header.Get("Content-Disposition") != "" {
			t.Errorf("%s: status=%d code=%v; want 409 archive_recovery_pending before media headers", path, res.StatusCode, body["error"])
		}
	}
}

func TestArchivePendingRead(t *testing.T) {
	h := newHarness(t)
	h.cfg.Storage.ArchiveDir = t.TempDir()
	h.cfg.FFmpeg = filepath.Join(t.TempDir(), "unavailable")
	h.st.SetSegmentRoots([]string{h.cfg.Storage.RecordingsDir, h.cfg.Storage.ArchiveDir})
	live, token := archiveHTTP(t, h)
	ctx := t.Context()
	add := func(name string, start int64) store.Segment {
		path := filepath.Join(h.cfg.Storage.RecordingsDir, name)
		if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		id, err := h.st.InsertSegment(ctx, store.Segment{LensID: "cam#1", Path: path, Codec: "h265", StartMS: start, EndMS: start + 1000, Closed: true, Bytes: 8})
		if err != nil {
			t.Fatal(err)
		}
		seg, err := h.st.GetSegment(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return seg
	}
	first := add("a.mp4", 1000)
	second := add("b.mp4", 2000)
	dest := filepath.Join(h.cfg.Storage.ArchiveDir, "b.mp4")
	if err := os.WriteFile(dest, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	interruptArchive(t, h.st, second, dest, []byte("stranger"))
	window := "?lens=cam%231&from=1000&to=3000"
	checkArchiveRefusal(t, h, token, second.ID, window)
	if res, body := h.do(t, http.MethodGet, "/api/export/plan?lens=cam%231&from=1000&to=2000", token, nil); res.StatusCode != 200 || body["segments"] != float64(1) {
		t.Fatalf("plan excluding pending segment: %d %v", res.StatusCode, body)
	}
	if seg, err := h.st.GetSegment(ctx, second.ID); err != nil || seg.Path != dest {
		t.Fatalf("recovery must still see original ID: %v", err)
	}
	assertReadable := func(id int64) {
		t.Helper()
		res, data := archiveGet(t, h, token, "/media/"+itoa(id), "bytes=1-4")
		if res.StatusCode != 206 || string(data) != "rigi" {
			t.Fatalf("wrong Range response: %d %q", res.StatusCode, data)
		}
	}
	assertReadable(first.ID)
	if _, err := live.ReconcileRecordings(ctx, false); err != nil {
		t.Fatal(err)
	}
	checkArchiveRefusal(t, h, token, second.ID, window)
	if err := os.Rename(second.Path, second.Path+".occupied"); err != nil {
		t.Fatal(err)
	}
	if _, err := live.ReconcileRecordings(ctx, false); err != nil {
		t.Fatal(err)
	}
	assertReadable(second.ID)
	if res, body := h.do(t, http.MethodGet, "/api/export/plan"+window, token, nil); res.StatusCode != 200 || body["segments"] != float64(2) {
		t.Fatalf("plan after recovery: %d %v", res.StatusCode, body)
	}
}

func TestArchivePendingKeyScopedAndReadFailures(t *testing.T) {
	h := newHarness(t)
	h.cfg.Storage.ArchiveDir = t.TempDir()
	script := filepath.Join(t.TempDir(), "fake-ffmpeg")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf ok\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.cfg.FFmpeg = script
	h.st.SetSegmentRoots([]string{h.cfg.Storage.RecordingsDir, h.cfg.Storage.ArchiveDir})
	_, token := archiveHTTP(t, h)
	ctx := t.Context()
	add := func(lens, name string, start int64, create bool) store.Segment {
		t.Helper()
		path := filepath.Join(h.cfg.Storage.RecordingsDir, name)
		var body string
		if create {
			body = "original-" + name
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		id, err := h.st.InsertSegment(ctx, store.Segment{
			LensID: lens, Path: path, Codec: "h265", StartMS: start, EndMS: start + 1000,
			Closed: true, Bytes: int64(len(body)),
		})
		if err != nil {
			t.Fatal(err)
		}
		seg, err := h.st.GetSegment(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return seg
	}
	first := add("cam#1", "a.mp4", 1000, true)
	second := add("cam#1", "b.mp4", 3000, true)
	other := add("cam#2", "c.mp4", 1000, true)
	missing := add("cam#3", "gone.mp4", 1000, false)

	for _, path := range []string{
		"/media/" + itoa(first.ID),
		"/media/" + itoa(first.ID) + "?codec=h264",
		"/api/export/plan?lens=cam%231&from=1000&to=4000",
		"/api/export?lens=cam%231&from=1000&to=4000",
	} {
		res, _ := archiveGet(t, h, "", path, "")
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without auth: status=%d, want 401", path, res.StatusCode)
		}
	}

	// Unreadable journal payload for one ID still rejects only that ID/window.
	if err := h.st.SetSetting(ctx, "archive.move.v1."+itoa(second.ID), "{broken"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/media/" + itoa(second.ID),
		"/media/" + itoa(second.ID) + "?codec=h264",
		"/api/export/plan?lens=cam%231&from=3000&to=4000",
		"/api/export?lens=cam%231&from=3000&to=4000",
		"/api/export/plan?lens=cam%231&from=1000&to=4000",
		"/api/export?lens=cam%231&from=1000&to=4000",
	} {
		res, data := archiveGet(t, h, token, path, "")
		if res.StatusCode != http.StatusConflict || !strings.Contains(string(data), "archive_recovery_pending") ||
			res.Header.Get("Content-Disposition") != "" || strings.HasPrefix(res.Header.Get("Content-Type"), "video/") {
			t.Errorf("%s: status=%d type=%q disp=%q body=%s", path, res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"), data)
		}
	}

	for _, seg := range []store.Segment{first, other} {
		res, data := archiveGet(t, h, token, "/media/"+itoa(seg.ID), "bytes=0-3")
		if res.StatusCode != http.StatusPartialContent || string(data) != "orig" {
			t.Errorf("healthy read %d: status=%d body=%q", seg.ID, res.StatusCode, data)
		}
		res, data = archiveGet(t, h, token, "/media/"+itoa(seg.ID)+"?codec=h264", "")
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "video/mp4" || string(data) != "ok" {
			t.Errorf("healthy transcode %d: status=%d type=%q body=%q", seg.ID, res.StatusCode, res.Header.Get("Content-Type"), data)
		}
	}
	if res, data := archiveGet(t, h, token, "/api/export/plan?lens=cam%231&from=1000&to=2000", ""); res.StatusCode != http.StatusOK || !strings.Contains(string(data), `"segments":1`) {
		t.Errorf("healthy plan: status=%d body=%s", res.StatusCode, data)
	}
	if res, data := archiveGet(t, h, token, "/api/export?lens=cam%231&from=1000&to=2000", ""); res.StatusCode != http.StatusOK ||
		string(data) != "ok" || res.Header.Get("X-Kanjia-Segments") != "1" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") {
		t.Errorf("healthy export: status=%d headers=%v body=%q", res.StatusCode, res.Header, data)
	}
	if res, data := archiveGet(t, h, token, "/api/export/plan?lens=cam%232&from=1000&to=2000", ""); res.StatusCode != http.StatusOK {
		t.Errorf("other lens plan: status=%d body=%s", res.StatusCode, data)
	}
	if res, data := archiveGet(t, h, token, "/api/export?lens=cam%232&from=1000&to=2000", ""); res.StatusCode != http.StatusOK || string(data) != "ok" {
		t.Errorf("other lens export: status=%d body=%q", res.StatusCode, data)
	}

	// A missing media file fails before any success header; the metadata-only
	// plan still answers because it does not touch media files.
	if res, data := archiveGet(t, h, token, "/api/export/plan?lens=cam%233&from=1000&to=2000", ""); res.StatusCode != http.StatusOK || !strings.Contains(string(data), `"segments":1`) {
		t.Errorf("missing file plan: status=%d body=%s", res.StatusCode, data)
	}
	for _, path := range []string{
		"/media/" + itoa(missing.ID),
		"/media/" + itoa(missing.ID) + "?codec=h264",
		"/api/export?lens=cam%233&from=1000&to=2000",
	} {
		res, data := archiveGet(t, h, token, path, "")
		if res.StatusCode != http.StatusNotFound || res.Header.Get("Content-Disposition") != "" || strings.HasPrefix(res.Header.Get("Content-Type"), "video/") {
			t.Errorf("%s: status=%d type=%q disp=%q body=%s", path, res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"), data)
		}
	}
}

// After a successful archive move, every media entry point must keep serving
// the same segment by ID from its canonical archived path.
func TestArchiveCompletedMoveReadableHTTP(t *testing.T) {
	h := newHarness(t)
	h.cfg.Storage.ArchiveDir = t.TempDir()
	script := filepath.Join(t.TempDir(), "fake-ffmpeg")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf ok\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.cfg.FFmpeg = script
	h.st.SetSegmentRoots([]string{h.cfg.Storage.RecordingsDir, h.cfg.Storage.ArchiveDir})
	_, token := archiveHTTP(t, h)
	ctx := t.Context()
	src := filepath.Join(h.cfg.Storage.RecordingsDir, "move.mp4")
	if err := os.WriteFile(src, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := h.st.InsertSegment(ctx, store.Segment{LensID: "cam#1", Path: src, Codec: "h265", StartMS: 1000, EndMS: 2000, Closed: true, Bytes: 8})
	if err != nil {
		t.Fatal(err)
	}
	old, err := h.st.GetSegment(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(h.cfg.Storage.ArchiveDir, "move.mp4")
	if err := os.WriteFile(dest, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.st.CommitSegmentArchive(ctx, old, dest, 1234, true, func(bool) error { return nil }); err != nil {
		t.Fatalf("commit archive move: %v", err)
	}
	if cur, err := h.st.GetSegment(ctx, id); err != nil || cur.Path != dest {
		t.Fatalf("row after move = %+v, %v; want %s", cur, err, dest)
	}
	if res, data := archiveGet(t, h, token, "/media/"+itoa(id), ""); res.StatusCode != http.StatusOK || string(data) != "original" {
		t.Errorf("media after archive: status=%d body=%q", res.StatusCode, data)
	}
	if res, data := archiveGet(t, h, token, "/media/"+itoa(id)+"?codec=h264", ""); res.StatusCode != http.StatusOK || string(data) != "ok" || res.Header.Get("Content-Type") != "video/mp4" {
		t.Errorf("transcode after archive: status=%d type=%q body=%q", res.StatusCode, res.Header.Get("Content-Type"), data)
	}
	if res, data := archiveGet(t, h, token, "/api/export/plan?lens=cam%231&from=1000&to=2000", ""); res.StatusCode != http.StatusOK || !strings.Contains(string(data), `"segments":1`) {
		t.Errorf("plan after archive: status=%d body=%s", res.StatusCode, data)
	}
	if res, data := archiveGet(t, h, token, "/api/export?lens=cam%231&from=1000&to=2000", ""); res.StatusCode != http.StatusOK || string(data) != "ok" ||
		res.Header.Get("X-Kanjia-Segments") != "1" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") {
		t.Errorf("export after archive: status=%d headers=%v body=%q", res.StatusCode, res.Header, data)
	}
}

// A real immutable-identity mismatch is a defined conflict, not an opaque 500.
func TestMediaIdentityErrorMapping(t *testing.T) {
	rec := httptest.NewRecorder()
	writeMediaError(rec, store.ErrSegmentIdentityChanged)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "segment_identity_changed") {
		t.Fatalf("identity error response = %d %s; want 409 segment_identity_changed", rec.Code, rec.Body.String())
	}
}
