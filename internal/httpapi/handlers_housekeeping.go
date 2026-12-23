package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// housekeepingSummaryMaxBytes bounds how much of the host-written summary the
// app will ever read. The summary is written by
// scripts/production_housekeeping.py (read-only inventory / allowlisted plan /
// apply / verify on the host); the app never runs host commands for it.
const housekeepingSummaryMaxBytes = 64 << 10

// housekeepingSummary is the redacted, bounded schema the settings page shows.
// Every field is numeric, a short enum, or a tag string — no host paths, no
// credentials, no image IDs beyond short tags.
type housekeepingSummary struct {
	SchemaVersion int    `json:"schema_version"`
	GeneratedAtMS int64  `json:"generated_at_ms"`
	Status        string `json:"status"`
	Volume        struct {
		TotalBytes int64 `json:"total_bytes"`
		UsedBytes  int64 `json:"used_bytes"`
		FreeBytes  int64 `json:"free_bytes"`
	} `json:"volume"`
	ProjectUsage struct {
		TotalBytes int64 `json:"total_bytes"`
		Complete   bool  `json:"complete"`
		Parts      []struct {
			Key   string `json:"key"`
			Bytes int64  `json:"bytes"`
		} `json:"parts"`
	} `json:"project_usage"`
	Images struct {
		KanjiaCount int    `json:"kanjia_count"`
		TotalBytes  int64  `json:"total_bytes"`
		CurrentTag  string `json:"current_tag"`
		RollbackTag string `json:"rollback_tag"`
	} `json:"images"`
	Backups struct {
		AutoSets    int   `json:"auto_sets"`
		AutoMax     int   `json:"auto_max"`
		TotalBytes  int64 `json:"total_bytes"`
		LegacyFiles int   `json:"legacy_files"`
		LegacyBytes int64 `json:"legacy_bytes"`
		Pinned      int   `json:"pinned"`
	} `json:"backups"`
	LastCleanup struct {
		AtMS           int64  `json:"at_ms"`
		Result         string `json:"result"`
		FreedBytes     int64  `json:"freed_bytes"`
		RemovedImages  int    `json:"removed_images"`
		RemovedBackups int    `json:"removed_backups"`
		RemovedTars    int    `json:"removed_tars"`
	} `json:"last_cleanup"`
}

// readHousekeepingSummary loads the summary file with strict identity and
// size checks. A symlink, a non-regular file, an oversized file, or a
// malformed/out-of-range document all yield an error — the caller reports
// "unavailable" instead of inventing zeros.
func readHousekeepingSummary(path string, now time.Time) (*housekeepingSummary, bool, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, errors.New("尚无宿主统计")
		}
		return nil, false, errors.New("无法读取宿主统计")
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, false, errors.New("宿主统计不是普通文件")
	}
	if fi.Size() <= 0 || fi.Size() > housekeepingSummaryMaxBytes {
		return nil, false, errors.New("宿主统计大小异常")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, errors.New("无法读取宿主统计")
	}
	var s housekeepingSummary
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, false, errors.New("宿主统计格式无效")
	}
	if s.SchemaVersion != 1 || s.GeneratedAtMS <= 0 {
		return nil, false, errors.New("宿主统计版本不支持")
	}
	if s.GeneratedAtMS > now.UnixMilli()+int64(time.Hour/time.Millisecond) {
		return nil, false, errors.New("宿主统计时间异常")
	}
	if s.Status != "ok" && s.Status != "partial" && s.Status != "stale" {
		return nil, false, errors.New("宿主统计状态无效")
	}
	if s.Volume.TotalBytes < 0 || s.Volume.UsedBytes < 0 || s.Volume.FreeBytes < 0 ||
		s.ProjectUsage.TotalBytes < 0 || s.Images.TotalBytes < 0 || s.Images.KanjiaCount < 0 ||
		s.Backups.TotalBytes < 0 || s.Backups.AutoSets < 0 || s.Backups.AutoMax < 0 ||
		s.Backups.LegacyFiles < 0 || s.Backups.LegacyBytes < 0 || s.Backups.Pinned < 0 ||
		s.LastCleanup.AtMS < 0 || s.LastCleanup.FreedBytes < 0 ||
		s.LastCleanup.RemovedImages < 0 || s.LastCleanup.RemovedBackups < 0 || s.LastCleanup.RemovedTars < 0 {
		return nil, false, errors.New("宿主统计数值异常")
	}
	for _, p := range s.ProjectUsage.Parts {
		if p.Key == "" || p.Bytes < 0 {
			return nil, false, errors.New("宿主统计占用项无效")
		}
	}
	if len(s.ProjectUsage.Parts) > 16 {
		return nil, false, errors.New("宿主统计占用项过多")
	}
	stale := now.Sub(time.UnixMilli(s.GeneratedAtMS)) > time.Hour
	return &s, stale, nil
}

// handleHousekeepingSummary serves the read-only summary produced by the
// bounded host housekeeping tool. It is registered under /api/maintenance and
// requires the same login as every other admin page.
func (s *Server) handleHousekeepingSummary(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(s.d.Cfg.DataDir, "maintenance", "housekeeping-summary.json")
	sum, stale, err := readHousekeepingSummary(path, time.Now())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"reason":    err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available": true,
		"stale":     stale,
		"summary":   sum,
	})
}
