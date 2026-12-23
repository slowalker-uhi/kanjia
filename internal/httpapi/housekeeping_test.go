package httpapi

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/config"
)

func writeHousekeepingSummary(t *testing.T, dir string, body string) string {
	t.Helper()
	p := filepath.Join(dir, "maintenance", "housekeeping-summary.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const validHousekeeping = `{
 "schema_version": 1,
 "generated_at_ms": %d,
 "status": "ok",
 "volume": {"total_bytes": 1000, "used_bytes": 100, "free_bytes": 900},
 "project_usage": {"total_bytes": 50, "complete": true, "parts": [{"key": "recordings", "bytes": 40}]},
 "images": {"kanjia_count": 2, "total_bytes": 500, "current_tag": "v0.36.85", "rollback_tag": "v0.36.84"},
 "backups": {"auto_sets": 1, "auto_max": 3, "total_bytes": 20, "legacy_files": 2, "legacy_bytes": 10, "pinned": 0},
 "last_cleanup": {"at_ms": %d, "result": "ok", "freed_bytes": 0, "removed_images": 0, "removed_backups": 0, "removed_tars": 0}
}`

func TestHousekeepingSummaryUnavailableWithoutFile(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.DataDir = dir })
	token := h.login(t)
	res, body := h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: %d", res.StatusCode)
	}
	if body["available"] != false || body["reason"] == "" {
		t.Fatalf("expected unavailable with reason: %v", body)
	}
}

func TestHousekeepingSummaryValid(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UnixMilli()
	writeHousekeepingSummary(t, dir, fmt.Sprintf(validHousekeeping, now, now-60000))
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.DataDir = dir })
	token := h.login(t)
	res, body := h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
	if res.StatusCode != http.StatusOK || body["available"] != true || body["stale"] != false {
		t.Fatalf("valid summary: %d %v", res.StatusCode, body)
	}
	sum, ok := body["summary"].(map[string]any)
	if !ok || sum["schema_version"] == nil {
		t.Fatalf("summary payload: %v", body)
	}
	imgs, _ := sum["images"].(map[string]any)
	if imgs == nil || imgs["current_tag"] != "v0.36.85" {
		t.Fatalf("images fields: %v", sum["images"])
	}
}

func TestHousekeepingSummaryRejectsSymlinkAndBadShape(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UnixMilli()
	real := writeHousekeepingSummary(t, dir, fmt.Sprintf(validHousekeeping, now, now-60000))
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.DataDir = dir })
	token := h.login(t)

	// Replace the file with a symlink: it must be reported unavailable.
	linkDir := filepath.Join(dir, "maintenance")
	link := filepath.Join(linkDir, "housekeeping-summary.json")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	res, body := h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
	if res.StatusCode != http.StatusOK || body["available"] != false {
		t.Fatalf("symlink accepted: %d %v", res.StatusCode, body)
	}
	_ = os.Remove(link)

	// Wrong schema version.
	writeHousekeepingSummary(t, dir, `{"schema_version": 2, "generated_at_ms": 1, "status": "ok"}`)
	_, body = h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
	if body["available"] != false {
		t.Fatalf("bad version accepted: %v", body)
	}

	// Negative byte counts.
	writeHousekeepingSummary(t, dir, fmt.Sprintf(validHousekeeping, now, now-60000)[:0]+
		`{"schema_version":1,"generated_at_ms":`+fmt.Sprint(now)+`,"status":"ok","volume":{"total_bytes":-1,"used_bytes":0,"free_bytes":0}}`)
	_, body = h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
	if body["available"] != false {
		t.Fatalf("negative bytes accepted: %v", body)
	}
}

func TestHousekeepingSummaryRequiresAuth(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.DataDir = dir })
	res, _ := h.do(t, http.MethodGet, "/api/maintenance/housekeeping", "", nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", res.StatusCode)
	}
}

func TestHousekeepingSummaryStale(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-2 * time.Hour).UnixMilli()
	writeHousekeepingSummary(t, dir, fmt.Sprintf(validHousekeeping, old, old))
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.DataDir = dir })
	token := h.login(t)
	_, body := h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
	if body["available"] != true || body["stale"] != true {
		t.Fatalf("stale summary: %v", body)
	}
}
