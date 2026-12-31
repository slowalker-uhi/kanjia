package runtime

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"kanjia/internal/recorder"
	"kanjia/internal/store"
	"kanjia/internal/xiaomi/proto/miss"
)

// sourceQualityPlan is what a camera's upstream was asked for and what
// capability evidence exists for that request. It is fixed when the camera
// starts and read by the quality state (KJ-R37-001).
type sourceQualityPlan struct {
	// Source is "miss", "miot" or "rtsp".
	Source string
	// Requested is the quality value sent upstream ("3", "2", "1", "sd",
	// "hd", "auto"; empty for a plain RTSP URL).
	Requested string
	// CapabilityKnown means the model's highest native tier was verified on a
	// real device.
	CapabilityKnown bool
	MaxWidth        int
	MaxHeight       int
	Note            string
}

type lensQualityInfo struct {
	rtsp     bool
	cameraID string
	lensID   string
	record   bool
	enabled  bool
	quality  int
}

// RecordQualityState is the per-lens recording quality state exposed to the
// cameras page and the storage summary. Status values:
//   - "off"                lens is not recording (record off or disabled)
//   - "starting"           no media observed yet in this generation
//   - "source_stale"       the native source stopped sending frames: the last
//     observation is older than recordQualityStaleMS (KJ-R40-003)
//   - "verified_max"       requested tier is verified highest and observed
//     media matches the model's native dimensions
//   - "not_max"            observed media is below the known native tier
//   - "native_unverified"  the received native stream is saved as-is, but
//     whether it is the device's highest tier is unknown
//     (plain RTSP URL, unverified model, no baseline)
type RecordQualityState struct {
	LensID            string  `json:"lens"`
	Source            string  `json:"source,omitempty"`
	Requested         string  `json:"requested,omitempty"`
	RequestedLabel    string  `json:"requested_label,omitempty"`
	CapabilityKnown   bool    `json:"capability_known"`
	ObservedCodec     string  `json:"observed_codec,omitempty"`
	ObservedWidth     int     `json:"observed_width,omitempty"`
	ObservedHeight    int     `json:"observed_height,omitempty"`
	ObservedFPS       float64 `json:"observed_fps,omitempty"`
	ObservedVideoKbps int64   `json:"observed_video_kbps,omitempty"`
	ObservedAtMS      int64   `json:"observed_at_ms,omitempty"`
	// The last segment that actually reached disk (open or closed): kept
	// separate from the current source observation so "AI 目标待命" can show
	// what the source is now and what was last really recorded (KJ-R39-001).
	SavedCodec     string  `json:"saved_codec,omitempty"`
	SavedWidth     int     `json:"saved_width,omitempty"`
	SavedHeight    int     `json:"saved_height,omitempty"`
	SavedFPS       float64 `json:"saved_fps,omitempty"`
	SavedVideoKbps int64   `json:"saved_video_kbps,omitempty"`
	SavedMediaMS   int64   `json:"saved_media_ms,omitempty"`
	SavedAtMS      int64   `json:"saved_at_ms,omitempty"`
	Status         string  `json:"status"`
	Reason         string  `json:"reason,omitempty"`
}

func qualityRequestedLabel(plan sourceQualityPlan) string {
	switch plan.Source {
	case "rtsp":
		return "原始源（手动 RTSP 地址）"
	case "miss":
		switch plan.Requested {
		case "3":
			return "最高原生档位（videoquality 3）"
		case "2":
			return "默认档位（videoquality 2）"
		case "1", "sd":
			return "低档位（SD）"
		case "0", "auto":
			return "自动"
		default:
			return "HD"
		}
	default: // miot
		switch plan.Requested {
		case "3":
			return "最高档位（3）"
		case "2":
			return "次高档位（2）"
		case "1":
			return "低档位（1）"
		default:
			return plan.Requested
		}
	}
}

// recordQualityStaleMS is how old the last observed native frame may be before
// the source is reported as stopped instead of healthy (KJ-R40-003).
const recordQualityStaleMS = 15 * 1000

// evaluateRecordQuality merges the request plan, the lens switch state and the
// recorder's observed media into one honest state. It is pure so the rules can
// be unit tested without a running camera. nowMS is the wall clock in epoch
// milliseconds; the source observation is only trusted while it is fresh.
func evaluateRecordQuality(info lensQualityInfo, plan sourceQualityPlan, st recorder.RecorderStats, hasStats bool, nowMS int64) RecordQualityState {
	out := RecordQualityState{
		LensID:          info.lensID,
		Source:          plan.Source,
		Requested:       plan.Requested,
		RequestedLabel:  qualityRequestedLabel(plan),
		CapabilityKnown: plan.CapabilityKnown,
	}
	if !info.enabled || !info.record {
		out.Status = "off"
		return out
	}
	// What was actually written (open segment or last closed one).
	if hasStats && st.Codec != "" && st.Width > 0 {
		out.SavedCodec = st.Codec
		out.SavedWidth = st.Width
		out.SavedHeight = st.Height
		out.SavedFPS = math.Round(st.FPS*100) / 100
		out.SavedVideoKbps = st.VideoKbps
		out.SavedMediaMS = st.MediaMS
		out.SavedAtMS = st.LastVideoMS
		if out.SavedAtMS == 0 {
			out.SavedAtMS = st.LastWriteMS
		}
	}
	// What the native source is sending right now (KJ-R39-001): observed from
	// the recorder's own frame pipeline, not from an open file. An idle AI
	// target lens still knows its source codec and dimensions.
	cur := hasStats && (st.SrcCodec != "" || st.SrcWidth > 0)
	if !cur {
		out.Status = "starting"
		out.Reason = "尚未观察到原生视频帧"
		return out
	}
	out.ObservedCodec = st.SrcCodec
	out.ObservedWidth = st.SrcWidth
	out.ObservedHeight = st.SrcHeight
	out.ObservedFPS = math.Round(st.SrcFPS*100) / 100
	out.ObservedVideoKbps = st.SrcVideoKbps
	out.ObservedAtMS = st.SrcLastMS
	// Freshness: a source that stopped sending frames must not stay green on
	// the strength of an old observation (KJ-R40-003). The last saved media
	// evidence above stays visible as history.
	if nowMS > 0 && st.SrcLastMS > 0 && nowMS-st.SrcLastMS > recordQualityStaleMS {
		out.Status = "source_stale"
		out.Reason = fmt.Sprintf("原生源已停止：最后观察到画面是 %d 秒前", (nowMS-st.SrcLastMS)/1000)
		return out
	}
	// The status judges the source against the requested tier. Saved media is
	// reported separately: a lens that never triggered has no SavedCodec.
	if plan.Source == "rtsp" {
		out.Status = "native_unverified"
		out.Reason = "手工 RTSP 地址：已录原始源，是否设备最高档未验证"
		return out
	}
	if !plan.CapabilityKnown {
		out.Status = "native_unverified"
		out.Reason = plan.Note
		if out.Reason == "" {
			out.Reason = "最高档能力未知，已请求默认档位"
		}
		return out
	}
	if plan.MaxWidth > 0 && plan.MaxHeight > 0 {
		if st.SrcWidth >= plan.MaxWidth && st.SrcHeight >= plan.MaxHeight {
			out.Status = "verified_max"
			return out
		}
		out.Status = "not_max"
		out.Reason = fmt.Sprintf("当前原生源 %d×%d 低于设备最高 %d×%d（请求档位 %s）",
			st.SrcWidth, st.SrcHeight, plan.MaxWidth, plan.MaxHeight, plan.Requested)
		return out
	}
	out.Status = "native_unverified"
	out.Reason = "已请求最高档位，但缺少该型号的分辨率基准，无法确认是否达到最高"
	return out
}

// miotChannelQualities builds the per-channel video_qualities values for the
// MIoT library: a recording channel always asks for the highest tier (3), a
// preview-only channel keeps its own lens quality, and channels without a
// configured lens keep the library default. The last slot is the library's
// terminator.
func miotChannelQualities(lenses []store.Lens, channels int) []uint8 {
	if channels < len(lenses) {
		channels = len(lenses)
	}
	if channels <= 0 {
		channels = 1
	}
	q := make([]uint8, channels+1)
	for i := 0; i < channels; i++ {
		if i < len(lenses) && lenses[i].Record && lenses[i].Enabled {
			q[i] = 3
			continue
		}
		if i < len(lenses) && lenses[i].Quality > 0 && lenses[i].Quality <= 3 {
			q[i] = uint8(lenses[i].Quality)
			continue
		}
		q[i] = 3
	}
	return q
}

// cameraQualityPlan decides which upstream is used and what quality is asked
// for. recording is true when at least one enabled lens on the camera records.
func cameraQualityPlan(c store.Camera, model string, recording bool, previewQuality uint8, addressless bool, cloudReady bool) sourceQualityPlan {
	if c.Source == store.CameraSourceRTSP {
		return sourceQualityPlan{Source: "rtsp"}
	}
	useMiss := false
	if cloudReady && (c.Source == store.CameraSourceMiss || (c.Source == store.CameraSourceAuto && addressless)) {
		useMiss = true
	}
	if useMiss {
		if recording {
			mq := miss.MaxQualityForModel(model)
			return sourceQualityPlan{
				Source:          "miss",
				Requested:       mq.Quality,
				CapabilityKnown: mq.Verified,
				MaxWidth:        mq.MaxWidth,
				MaxHeight:       mq.MaxHeight,
				Note:            mq.Note,
			}
		}
		q := "hd"
		if previewQuality <= 1 {
			q = "sd"
		}
		if c.LowBandwidth || addressless {
			q = "sd"
		}
		return sourceQualityPlan{Source: "miss", Requested: q, Note: "仅预览镜头，未请求最高原生档位"}
	}
	if recording {
		mq := miss.MaxQualityForModel(model)
		return sourceQualityPlan{
			Source:          "miot",
			Requested:       "3",
			CapabilityKnown: mq.Verified,
			MaxWidth:        mq.MaxWidth,
			MaxHeight:       mq.MaxHeight,
			Note:            mq.Note,
		}
	}
	return sourceQualityPlan{Source: "miot", Requested: fmt.Sprint(previewQuality), Note: "仅预览镜头，未请求最高原生档位"}
}

func (r *Runtime) setSourcePlan(cameraID string, plan sourceQualityPlan) {
	r.qualityMu.Lock()
	if r.sourcePlans == nil {
		r.sourcePlans = make(map[string]sourceQualityPlan)
	}
	r.sourcePlans[cameraID] = plan
	r.qualityMu.Unlock()
}

func (r *Runtime) setLensQuality(lensID string, info lensQualityInfo) {
	r.qualityMu.Lock()
	if r.lensQuality == nil {
		r.lensQuality = make(map[string]lensQualityInfo)
	}
	r.lensQuality[lensID] = info
	r.qualityMu.Unlock()
}

// RecordQualityStates reports the current recording quality state of every
// known lens. It never probes the device or opens a stream: the observed
// media comes from the recorder's own counters (KJ-R37-003).
func (r *Runtime) RecordQualityStates() map[string]RecordQualityState {
	r.qualityMu.Lock()
	infos := make(map[string]lensQualityInfo, len(r.lensQuality))
	for k, v := range r.lensQuality {
		infos[k] = v
	}
	plans := make(map[string]sourceQualityPlan, len(r.sourcePlans))
	for k, v := range r.sourcePlans {
		plans[k] = v
	}
	r.qualityMu.Unlock()

	stats := map[string]recorder.RecorderStats{}
	if r.rec != nil {
		for _, st := range r.rec.Stats() {
			stats[st.Lens] = st
		}
	}
	out := make(map[string]RecordQualityState, len(infos))
	nowMS := time.Now().UnixMilli()
	for lensID, info := range infos {
		st, ok := stats[lensID]
		out[lensID] = evaluateRecordQuality(info, plans[info.cameraID], st, ok, nowMS)
	}
	return out
}

// refreshLensQualityPlan re-evaluates the camera's source quality plan after
// the recording switch of one lens changed (KJ-R39-001). A preview-only lens
// that is switched to recording must move the camera to its native high tier;
// when the plan changes the camera session is rebuilt (clean daemon restart).
func (r *Runtime) refreshLensQualityPlan(lensID string, on bool) {
	r.qualityMu.Lock()
	info, ok := r.lensQuality[lensID]
	if ok {
		info.record = on
		r.lensQuality[lensID] = info
	}
	r.qualityMu.Unlock()
	if !ok || r.st == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := r.st.GetCamera(ctx, info.cameraID)
	if err != nil {
		return
	}
	lenses, err := r.st.ListLenses(ctx, info.cameraID)
	if err != nil {
		return
	}
	recording := false
	quality := uint8(3)
	for _, l := range lenses {
		if l.Record && l.Enabled {
			recording = true
		}
		if !(l.Record && l.Enabled) && l.Quality > 0 && uint8(l.Quality) < quality {
			quality = uint8(l.Quality)
		}
	}
	addressless := strings.TrimSpace(c.Host) == ""
	plan := cameraQualityPlan(c, c.Model, recording, quality, addressless, r.missCloud() != nil)
	r.qualityMu.Lock()
	old, hasOld := r.sourcePlans[info.cameraID]
	r.qualityMu.Unlock()
	if hasOld && old == plan {
		return
	}
	r.setSourcePlan(info.cameraID, plan)
	r.log.Info("record quality plan changed", "camera", info.cameraID, "source", plan.Source,
		"requested", plan.Requested, "recording", recording)
	r.mu.Lock()
	running := r.cams[info.cameraID] != nil
	r.mu.Unlock()
	if running {
		r.RestartCamera(ctx, info.cameraID)
	}
}

// qualitySummaryText is a short human-readable label for logs and reports.
func qualitySummaryText(st RecordQualityState) string {
	parts := []string{st.Status}
	if st.ObservedCodec != "" {
		parts = append(parts, fmt.Sprintf("%s %dx%d", st.ObservedCodec, st.ObservedWidth, st.ObservedHeight))
	}
	if st.Reason != "" {
		parts = append(parts, st.Reason)
	}
	return strings.Join(parts, " ")
}
