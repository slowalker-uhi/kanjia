package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// housekeepingSummaryMaxBytes bounds how much of the host-written summary the
// app will ever read. The summary is written by
// scripts/production_housekeeping.py (read-only inventory / allowlisted plan /
// apply / verify on the host); the app never runs host commands for it.
const housekeepingSummaryMaxBytes = 64 << 10

// The summary schema is shared with scripts/production_housekeeping.py
// (write_summary). Every numeric/bool/string field is a pointer so a missing
// or null value stays "unknown" through the API instead of turning into 0
// (KJ-R64-008). Field types are validated by json.Unmarshal; ranges and
// enums are checked in validateHousekeepingSummary.
type hkVolume struct {
	Known      *bool   `json:"known"`
	Alias      *string `json:"alias"`
	TotalBytes *int64  `json:"total_bytes"`
	UsedBytes  *int64  `json:"used_bytes"`
	FreeBytes  *int64  `json:"free_bytes"`
}

type hkPart struct {
	Key   string `json:"key"`
	Bytes *int64 `json:"bytes"`
	OK    *bool  `json:"ok"`
}

type hkProjectUsage struct {
	TotalBytes *int64   `json:"total_bytes"`
	Complete   *bool    `json:"complete"`
	Parts      []hkPart `json:"parts"`
}

type hkImages struct {
	KanjiaCount   *int64  `json:"kanjia_count"`
	TotalBytes    *int64  `json:"total_bytes"`
	CurrentTag    *string `json:"current_tag"`
	CurrentID     *string `json:"current_id"`
	RollbackTag   *string `json:"rollback_tag"`
	RollbackID    *string `json:"rollback_id"`
	RollbackKnown *bool   `json:"rollback_known"`
}

// hkRestorePoint is one backup set's restore-readiness verdict, written by
// production_housekeeping.py annotate_restore_readiness. A set counts as a
// restore point only when restore_ready is true; valid sets that lack a
// matching image (or a verified schema/config) stay visible but do not count
// (KJ-R65-007).
type hkRestorePoint struct {
	ID              *string  `json:"id"`
	Valid           *bool    `json:"valid"`
	RestoreReady    *bool    `json:"restore_ready"`
	ImageCompatible *bool    `json:"image_compatible"`
	ImageID         *string  `json:"image_id"`
	CreatedAtMS     *int64   `json:"created_at_ms"`
	AgeMS           *int64   `json:"age_ms"`
	SchemaMatch     *bool    `json:"schema_match"`
	ConfigMatch     *bool    `json:"config_match"`
	Reasons         []string `json:"reasons"`
	Warnings        []string `json:"warnings"`
	Pinned          *bool    `json:"pinned"`
	Bytes           *int64   `json:"bytes"`
}

type hkBackups struct {
	AutoSets             *int64           `json:"auto_sets"`
	RestorableSets       *int64           `json:"restorable_sets"`
	RestorePoints        []hkRestorePoint `json:"restore_points"`
	MinimumRestorePoints *bool            `json:"minimum_restore_points"`
	AutoMax              *int64           `json:"auto_max"`
	MaxAgeDays           *int64           `json:"max_age_days"`
	MaxBytes             *int64           `json:"max_bytes"`
	TotalBytes           *int64           `json:"total_bytes"`
	LegacyFiles          *int64           `json:"legacy_files"`
	LegacyBytes          *int64           `json:"legacy_bytes"`
	Pinned               *int64           `json:"pinned"`
	ValidBytes           *int64           `json:"valid_bytes"`
	InvalidSets          *int64           `json:"invalid_sets"`
	ProtectedSets        *int64           `json:"protected_sets"`
	ProtectedBytes       *int64           `json:"protected_bytes"`
	OverBudget           *bool            `json:"over_budget"`
	OverBudgetReason     *string          `json:"over_budget_reason"`
	LatestValidAtMS      *int64           `json:"latest_valid_at_ms"`
	LatestValidAgeMS     *int64           `json:"latest_valid_age_ms"`
}

type hkTempTars struct {
	Count *int64 `json:"count"`
	Bytes *int64 `json:"bytes"`
}

type hkLastCleanup struct {
	AtMS       *int64  `json:"at_ms"`
	Result     *string `json:"result"`
	FreedBytes *int64  `json:"freed_bytes"`
	// RemovedItemLogicalBytes is the sum of the removed items' logical/apparent
	// size; ActualPhysicalReclaimBytes stays null unless a same-volume
	// exclusive measurement exists. FreedBytes/ActualFreedBytes are the legacy
	// aliases and are null unless physically measured (KJ-R65-006).
	RemovedItemLogicalBytes    *int64 `json:"removed_item_logical_bytes"`
	ActualPhysicalReclaimBytes *int64 `json:"actual_physical_reclaim_bytes"`
	ActualFreedBytes           *int64 `json:"actual_freed_bytes"`
	PlannedBytes               *int64 `json:"planned_bytes"`
	EstimateFreedBytes         *int64 `json:"estimate_freed_bytes"`
	RemovedImages              *int64 `json:"removed_images"`
	RemovedBackups             *int64 `json:"removed_backups"`
	RemovedTars                *int64 `json:"removed_tars"`
}

type hkFreshness struct {
	GeneratedAtMS *int64 `json:"generated_at_ms"`
	AgeMS         *int64 `json:"age_ms"`
	Stale         *bool  `json:"stale"`
}

type hkSchedule struct {
	IntervalHours     *int64  `json:"interval_hours"`
	LastAttemptMS     *int64  `json:"last_attempt_ms"`
	LastAttemptResult *string `json:"last_attempt_result"`
	LastSuccessMS     *int64  `json:"last_success_ms"`
	LastBackupID      *string `json:"last_backup_id"`
	LastError         *string `json:"last_error"`
	// NextRunMS is the legacy inferred field; the writer now leaves it null and
	// exposes the estimate separately. SchedulerInstalled is true only when a
	// real host scheduler entry was probed (KJ-R65-006).
	NextRunMS              *int64  `json:"next_run_ms"`
	SchedulerInstalled     *bool   `json:"scheduler_installed"`
	SchedulerKind          *string `json:"scheduler_kind"`
	SchedulerEvidence      *string `json:"scheduler_evidence"`
	LastScheduledTriggerMS *int64  `json:"last_scheduled_trigger_ms"`
	NextRunEstimatedMS     *int64  `json:"next_run_estimated_ms"`
}

type housekeepingSummary struct {
	SchemaVersion        int      `json:"schema_version"`
	GeneratedAtMS        int64    `json:"generated_at_ms"`
	Status               string   `json:"status"`
	Error                *string  `json:"error"`
	Errors               []string `json:"errors"`
	RollbackKnown        *bool    `json:"rollback_known"`
	MinimumRestorePoints *bool    `json:"minimum_restore_points"`
	InvalidSets          *int64   `json:"invalid_sets"`
	ValidBytes           *int64   `json:"valid_bytes"`
	MaxAgeDays           *int64   `json:"max_age_days"`
	SafeCleanableBytes   *int64   `json:"safe_cleanable_bytes"`
	OverBudget           *bool    `json:"over_budget"`
	OverBudgetReason     *string  `json:"over_budget_reason"`
	EstimateFreedBytes   *int64   `json:"estimate_freed_bytes"`
	ActualFreedBytes     *int64   `json:"actual_freed_bytes"`
	FreedDeltaBytes      *int64   `json:"freed_delta_bytes"`
	// KJ-R65-006: logical size and physical reclaim are separate fields.
	RemovedItemLogicalBytes    *int64         `json:"removed_item_logical_bytes"`
	ActualPhysicalReclaimBytes *int64         `json:"actual_physical_reclaim_bytes"`
	SpaceAccountingBasis       *string        `json:"space_accounting_basis"`
	Freshness                  hkFreshness    `json:"freshness"`
	Schedule                   hkSchedule     `json:"schedule"`
	Volume                     hkVolume       `json:"volume"`
	ProjectUsage               hkProjectUsage `json:"project_usage"`
	Images                     hkImages       `json:"images"`
	Backups                    hkBackups      `json:"backups"`
	LastCleanup                hkLastCleanup  `json:"last_cleanup"`
	TempTars                   hkTempTars     `json:"temp_tars"`
}

const hkMaxBytes = int64(1) << 62

func hkNonNeg(p *int64) bool {
	if p == nil {
		return true
	}
	return *p >= 0 && *p < hkMaxBytes
}

func hkShort(p *string, max int) bool {
	if p == nil {
		return true
	}
	return len(*p) <= max && !strings.ContainsAny(*p, "\x00\r\n")
}

// hkShortList bounds a short reason/warning list from the host-written summary.
func hkShortList(items []string, maxItems, maxLen int) bool {
	if len(items) > maxItems {
		return false
	}
	for _, it := range items {
		if len(it) > maxLen || strings.ContainsAny(it, "\x00\r\n") {
			return false
		}
	}
	return true
}

// validateHousekeepingSummary enforces ranges and short-string limits. A
// nil/absent field is allowed (it renders as unknown); a present value must
// be sane. It never rejects an old-schema document for lacking new fields.
func validateHousekeepingSummary(s *housekeepingSummary, now time.Time) error {
	nowMS := now.UnixMilli()
	if s.SchemaVersion != 1 || s.GeneratedAtMS <= 0 {
		return errors.New("宿主统计版本不支持")
	}
	if s.GeneratedAtMS > nowMS+int64(time.Hour/time.Millisecond) {
		return errors.New("宿主统计时间异常")
	}
	if s.Status != "ok" && s.Status != "partial" && s.Status != "stale" {
		return errors.New("宿主统计状态无效")
	}
	if !hkShort(s.Error, 600) || !hkShort(s.OverBudgetReason, 120) {
		return errors.New("宿主统计文本无效")
	}
	if len(s.Errors) > 16 {
		return errors.New("宿主统计错误项过多")
	}
	for _, e := range s.Errors {
		if len(e) > 300 || strings.ContainsAny(e, "\x00") {
			return errors.New("宿主统计错误项无效")
		}
	}
	ints := []*int64{
		s.InvalidSets, s.ValidBytes, s.MaxAgeDays, s.SafeCleanableBytes,
		s.EstimateFreedBytes, s.ActualFreedBytes,
		s.RemovedItemLogicalBytes, s.ActualPhysicalReclaimBytes,
		s.Schedule.LastScheduledTriggerMS, s.Schedule.NextRunEstimatedMS,
		s.Backups.RestorableSets,
		s.Freshness.GeneratedAtMS, s.Freshness.AgeMS,
		s.Schedule.IntervalHours, s.Schedule.LastAttemptMS, s.Schedule.LastSuccessMS, s.Schedule.NextRunMS,
		s.Volume.TotalBytes, s.Volume.UsedBytes, s.Volume.FreeBytes,
		s.ProjectUsage.TotalBytes,
		s.Images.KanjiaCount, s.Images.TotalBytes,
		s.Backups.AutoSets, s.Backups.AutoMax, s.Backups.MaxAgeDays, s.Backups.MaxBytes,
		s.Backups.TotalBytes, s.Backups.LegacyFiles, s.Backups.LegacyBytes, s.Backups.Pinned,
		s.Backups.ValidBytes, s.Backups.InvalidSets, s.Backups.ProtectedSets, s.Backups.ProtectedBytes,
		s.Backups.LatestValidAtMS, s.Backups.LatestValidAgeMS,
		s.LastCleanup.AtMS, s.LastCleanup.FreedBytes, s.LastCleanup.PlannedBytes,
		s.LastCleanup.RemovedItemLogicalBytes, s.LastCleanup.ActualPhysicalReclaimBytes, s.LastCleanup.ActualFreedBytes,
		s.LastCleanup.EstimateFreedBytes, s.LastCleanup.RemovedImages, s.LastCleanup.RemovedBackups, s.LastCleanup.RemovedTars,
		s.TempTars.Count, s.TempTars.Bytes,
	}
	for _, p := range ints {
		if !hkNonNeg(p) {
			return errors.New("宿主统计数值异常")
		}
	}
	// freed_delta_bytes is signed (actual - estimate) and bounded by the two.
	if s.FreedDeltaBytes != nil && (*s.FreedDeltaBytes > hkMaxBytes || *s.FreedDeltaBytes < -hkMaxBytes) {
		return errors.New("宿主统计数值异常")
	}
	// Timestamps other than next_run must not be in the future.
	future := []*int64{s.Freshness.GeneratedAtMS, s.Schedule.LastAttemptMS, s.Schedule.LastSuccessMS,
		s.Schedule.LastScheduledTriggerMS, s.LastCleanup.AtMS}
	for _, p := range future {
		if p != nil && *p > nowMS+int64(time.Hour/time.Millisecond) {
			return errors.New("宿主统计时间异常")
		}
	}
	maxNextRun := nowMS + int64(31*24*time.Hour/time.Millisecond)
	if s.Schedule.NextRunMS != nil && *s.Schedule.NextRunMS > maxNextRun {
		return errors.New("宿主统计计划时间异常")
	}
	if s.Schedule.NextRunEstimatedMS != nil && *s.Schedule.NextRunEstimatedMS > maxNextRun {
		return errors.New("宿主统计计划时间异常")
	}
	if !hkShort(s.Schedule.LastAttemptResult, 32) || !hkShort(s.Schedule.LastBackupID, 120) ||
		!hkShort(s.Schedule.LastError, 600) || !hkShort(s.Volume.Alias, 32) ||
		!hkShort(s.Images.CurrentTag, 64) || !hkShort(s.Images.CurrentID, 120) ||
		!hkShort(s.Images.RollbackTag, 64) || !hkShort(s.Images.RollbackID, 120) ||
		!hkShort(s.Backups.OverBudgetReason, 120) || !hkShort(s.LastCleanup.Result, 32) ||
		!hkShort(s.SpaceAccountingBasis, 120) || !hkShort(s.Schedule.SchedulerKind, 32) ||
		!hkShort(s.Schedule.SchedulerEvidence, 240) {
		return errors.New("宿主统计文本无效")
	}
	if len(s.Backups.RestorePoints) > 64 {
		return errors.New("宿主统计恢复点过多")
	}
	for _, rp := range s.Backups.RestorePoints {
		if rp.ID == nil || *rp.ID == "" || !hkShort(rp.ID, 120) || !hkShort(rp.ImageID, 120) ||
			!hkNonNeg(rp.CreatedAtMS) || !hkNonNeg(rp.AgeMS) || !hkNonNeg(rp.Bytes) {
			return errors.New("宿主统计恢复点无效")
		}
		if !hkShortList(rp.Reasons, 8, 64) || !hkShortList(rp.Warnings, 8, 64) {
			return errors.New("宿主统计恢复点无效")
		}
	}
	if len(s.ProjectUsage.Parts) > 16 {
		return errors.New("宿主统计占用项过多")
	}
	for _, p := range s.ProjectUsage.Parts {
		if p.Key == "" || len(p.Key) > 32 || !hkNonNeg(p.Bytes) {
			return errors.New("宿主统计占用项无效")
		}
	}
	if s.Volume.Known != nil && *s.Volume.Known && s.Volume.TotalBytes != nil {
		if s.Volume.UsedBytes != nil && *s.Volume.UsedBytes > *s.Volume.TotalBytes {
			return errors.New("宿主统计卷容量异常")
		}
		if s.Volume.FreeBytes != nil && *s.Volume.FreeBytes > *s.Volume.TotalBytes {
			return errors.New("宿主统计卷容量异常")
		}
	}
	return nil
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
	if err := validateHousekeepingSummary(&s, now); err != nil {
		return nil, false, err
	}
	stale := now.Sub(time.UnixMilli(s.GeneratedAtMS)) > time.Hour
	if s.Freshness.Stale != nil && *s.Freshness.Stale {
		stale = true
	}
	if s.Status == "stale" {
		stale = true
	}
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
