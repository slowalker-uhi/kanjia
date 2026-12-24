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

// KJ-R64-008: the new summary fields reach the API, and a missing or null
// value stays unknown instead of becoming 0.
func TestHousekeepingSummaryNewFieldsAndUnknown(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UnixMilli()
	body := fmt.Sprintf(`{
 "schema_version": 1,
 "generated_at_ms": %d,
 "status": "partial",
 "error": "dir_size backups",
 "rollback_known": false,
 "minimum_restore_points": true,
 "invalid_sets": 1,
 "valid_bytes": 2048,
 "max_age_days": 30,
 "safe_cleanable_bytes": 1024,
 "over_budget": true,
 "over_budget_reason": "protected_bytes_over_budget",
 "estimate_freed_bytes": 1024,
 "actual_freed_bytes": 512,
 "freed_delta_bytes": -512,
 "freshness": {"generated_at_ms": %d, "age_ms": 1000, "stale": false},
 "schedule": {"interval_hours": 24, "last_attempt_ms": %d, "last_attempt_result": "failed", "last_success_ms": %d, "last_backup_id": null, "last_error": "boom", "next_run_ms": %d},
 "volume": {"known": true, "alias": "data-volume", "total_bytes": 1000, "used_bytes": 100, "free_bytes": 900},
 "project_usage": {"total_bytes": 50, "complete": false, "parts": [{"key": "recordings", "bytes": 40, "ok": true}, {"key": "logs", "bytes": null, "ok": false}]},
 "images": {"kanjia_count": 2, "total_bytes": 500, "current_tag": "v0.36.86", "current_id": null, "rollback_tag": null, "rollback_id": null, "rollback_known": false},
 "backups": {"auto_sets": 1, "minimum_restore_points": true, "auto_max": 3, "max_age_days": 30, "max_bytes": 6442450944, "total_bytes": null, "legacy_files": 2, "legacy_bytes": 10, "pinned": 0, "valid_bytes": 2048, "invalid_sets": 1, "protected_sets": 2, "protected_bytes": 4096, "over_budget": true, "over_budget_reason": "protected_bytes_over_budget", "latest_valid_at_ms": %d, "latest_valid_age_ms": 7200000},
 "last_cleanup": {"at_ms": %d, "result": "partial", "freed_bytes": null, "planned_bytes": 1024, "estimate_freed_bytes": 1024, "removed_images": 1, "removed_backups": 0, "removed_tars": 2},
 "temp_tars": {"count": 2, "bytes": 300}
}`, now, now-2000, now-60000, now-120000, now+3600000, now-7200000, now-30000)
	writeHousekeepingSummary(t, dir, body)
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.DataDir = dir })
	token := h.login(t)
	res, out := h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
	if res.StatusCode != http.StatusOK || out["available"] != true {
		t.Fatalf("summary unavailable: %d %v", res.StatusCode, out)
	}
	sum, _ := out["summary"].(map[string]any)
	if sum["rollback_known"] != false || sum["over_budget"] != true || sum["safe_cleanable_bytes"] != float64(1024) {
		t.Fatalf("top-level fields: %v", sum)
	}
	vol, _ := sum["volume"].(map[string]any)
	if vol["alias"] != "data-volume" || vol["known"] != true {
		t.Fatalf("volume fields: %v", vol)
	}
	if v, ok := vol["total_bytes"]; !ok || v != float64(1000) {
		t.Fatalf("volume total: %v", vol)
	}
	bk, _ := sum["backups"].(map[string]any)
	if bk["invalid_sets"] != float64(1) || bk["protected_sets"] != float64(2) || bk["latest_valid_at_ms"] == nil {
		t.Fatalf("backup fields: %v", bk)
	}
	if v, ok := bk["total_bytes"]; !ok || v != nil {
		t.Fatalf("null total_bytes must stay null: %v", bk)
	}
	lc, _ := sum["last_cleanup"].(map[string]any)
	if lc["freed_bytes"] != nil || lc["planned_bytes"] != float64(1024) {
		t.Fatalf("last_cleanup fields: %v", lc)
	}
	if sum["freed_delta_bytes"] != float64(-512) {
		t.Fatalf("signed delta: %v", sum["freed_delta_bytes"])
	}
	parts, _ := sum["project_usage"].(map[string]any)["parts"].([]any)
	if len(parts) != 2 {
		t.Fatalf("parts: %v", parts)
	}
	if p1, _ := parts[1].(map[string]any); p1["ok"] != false || p1["bytes"] != nil {
		t.Fatalf("part 2: %v", p1)
	}
}

// An old-schema document (no new fields) still parses; the new fields are
// absent/null, which the UI renders as unknown, never 0.
func TestHousekeepingSummaryOldSchemaLeavesNewFieldsUnknown(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UnixMilli()
	writeHousekeepingSummary(t, dir, fmt.Sprintf(validHousekeeping, now, now-60000))
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.DataDir = dir })
	token := h.login(t)
	_, out := h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
	if out["available"] != true {
		t.Fatalf("old schema rejected: %v", out)
	}
	sum, _ := out["summary"].(map[string]any)
	for _, k := range []string{"rollback_known", "minimum_restore_points", "over_budget", "safe_cleanable_bytes", "over_budget_reason", "safe_cleanable_bytes", "freed_delta_bytes"} {
		if v, ok := sum[k]; ok && v != nil {
			t.Fatalf("%s should be absent/null for old schema: %v", k, v)
		}
	}
	vol, _ := sum["volume"].(map[string]any)
	if v, ok := vol["known"]; ok && v != nil {
		t.Fatalf("volume.known should be absent/null: %v", v)
	}
	bk, _ := sum["backups"].(map[string]any)
	if v, ok := bk["latest_valid_at_ms"]; ok && v != nil {
		t.Fatalf("backups.latest_valid_at_ms: %v", v)
	}
	lc, _ := sum["last_cleanup"].(map[string]any)
	if v, ok := lc["planned_bytes"]; ok && v != nil {
		t.Fatalf("last_cleanup.planned_bytes: %v", v)
	}
	if v := sum["freshness"].(map[string]any)["age_ms"]; v != nil {
		t.Fatalf("freshness.age_ms: %v", v)
	}
	if v := sum["schedule"].(map[string]any)["last_success_ms"]; v != nil {
		t.Fatalf("schedule.last_success_ms: %v", v)
	}
}

func TestHousekeepingSummaryRejectsBadNewFieldTypes(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UnixMilli()
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.DataDir = dir })
	token := h.login(t)
	cases := []string{
		fmt.Sprintf(`{"schema_version":1,"generated_at_ms":%d,"status":"ok","rollback_known":"yes"}`, now),
		fmt.Sprintf(`{"schema_version":1,"generated_at_ms":%d,"status":"ok","safe_cleanable_bytes":-1}`, now),
		fmt.Sprintf(`{"schema_version":1,"generated_at_ms":%d,"status":"ok","volume":{"known":true,"total_bytes":10,"used_bytes":11}}`, now),
		fmt.Sprintf(`{"schema_version":1,"generated_at_ms":%d,"status":"ok","freshness":{"age_ms":"soon"}}`, now),
		fmt.Sprintf(`{"schema_version":1,"generated_at_ms":%d,"status":"ok","project_usage":{"parts":[{"key":"","bytes":1}]}}`, now),
		fmt.Sprintf(`{"schema_version":1,"generated_at_ms":%d,"status":"ok","backups":{"latest_valid_at_ms":-5}}`, now),
	}
	for i, body := range cases {
		writeHousekeepingSummary(t, dir, body)
		_, out := h.do(t, http.MethodGet, "/api/maintenance/housekeeping", token, nil)
		if out["available"] != false {
			t.Fatalf("case %d accepted: %v", i, out)
		}
	}
}
