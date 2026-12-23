package httpapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"kanjia/internal/recorder"
	"kanjia/internal/runtime"
	"kanjia/internal/store"
)

// storageTarget is one directory the UI cares about: where recordings go, where
// the transcode cache goes, and where the database lives.
type storageTarget struct {
	Path      string `json:"path"`
	Exists    bool   `json:"exists"`
	Writable  bool   `json:"writable"`
	TotalByte uint64 `json:"total_bytes"`
	FreeByte  uint64 `json:"free_bytes"`
	UsedByte  uint64 `json:"used_bytes"`
	Message   string `json:"message,omitempty"`
}

// inspectStorage gathers everything the storage panel and the path checker need.
func inspectStorage(path string) storageTarget {
	out := storageTarget{Path: path}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		out.Message = "目录不存在"
		if err == nil {
			out.Message = "不是一个目录"
		}
		return out
	}
	out.Exists = true
	if err := probeWritable(path); err != nil {
		out.Message = "目录不可写：" + err.Error()
		return out
	}
	out.Writable = true
	total, free, err := dirUsage(path)
	if err != nil {
		out.Message = "读取磁盘信息失败：" + err.Error()
		return out
	}
	out.TotalByte, out.FreeByte = total, free
	if total > free {
		out.UsedByte = total - free
	}
	return out
}

// probeWritable actually creates and removes a file. Permission bits lie on the
// fnOS fuse mounts (directories show d--------- while root can write), so the
// only trustworthy answer is a real write.
func probeWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".kanjia-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if _, err := f.Write([]byte("ok")); err != nil {
		f.Close()
		os.Remove(name)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Remove(name)
}

// ensureDir makes sure a directory exists before probing it.
func ensureDir(path string) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return err
	}
	return nil
}

// storageSummary is the aggregate view: totals, growth and per-lens usage.
type storageSummary struct {
	Recordings storageTarget `json:"recordings"`
	Cache      storageTarget `json:"cache"`
	Data       storageTarget `json:"data"`
	Count      int64         `json:"segments"`
	Bytes      int64         `json:"bytes"`
	OldestMS   int64         `json:"oldest_ms"`
	NewestMS   int64         `json:"newest_ms"`
	PerDay     int64         `json:"bytes_per_day"`
	DaysLeft   float64       `json:"days_left"`
	// Bytes24h and Count24h come from the segments actually retained in the
	// last 24 hours: the full file size of every segment that intersects the
	// window. Bytes24hEst apportions boundary-crossing segments to the part of
	// the window they actually cover and is labelled as an estimate (KJ-R37-004).
	Bytes24h    int64  `json:"bytes_24h"`
	Count24h    int64  `json:"count_24h"`
	Bytes24hEst int64  `json:"bytes_24h_estimate"`
	StatsError  string `json:"stats_error,omitempty"`
	// RecordingEnabled counts lenses that are enabled and have recording on;
	// EstimateContinuous24hBytes is a hypothetical (not measured) continuous
	// 24h size at the currently observed native video bitrate (KJ-R40-004).
	RecordingEnabled           int   `json:"recording_enabled"`
	EstimateContinuous24hBytes int64 `json:"estimate_continuous_24h_bytes,omitempty"`
	// Clips is the independent event-clip footprint (KJ-R41): it is kept
	// apart from the raw recording numbers above so the two never mix.
	// CapacityPaused is true when the recordings volume is over its safety
	// reserve and recording writes are paused at runtime (KJ-R60-004).
	CapacityPaused bool             `json:"capacity_paused"`
	Clips          *store.ClipUsage `json:"clips,omitempty"`
	Lenses         []lensUsageRow   `json:"lenses"`
}

type lensUsageRow struct {
	Lens     string `json:"lens"`
	Count    int64  `json:"count"`
	Bytes    int64  `json:"bytes"`
	OldestMS int64  `json:"oldest_ms"`
	NewestMS int64  `json:"newest_ms"`
	Bytes24h int64  `json:"bytes_24h"`
	Count24h int64  `json:"count_24h"`
	// Coverage24hMS is the union of playable index intervals clipped to the
	// 24h window: overlaps are counted once and gaps are not hidden.
	Coverage24hMS int64 `json:"coverage_ms_24h"`
	Gap24hMS      int64 `json:"gap_ms_24h"`
	// BitrateKbps is derived from the 24h saved bytes and real coverage, not
	// from a container header or a nominal quality tier.
	BitrateKbps int64  `json:"bitrate_kbps"`
	Mode        string `json:"mode,omitempty"`
	Recording   bool   `json:"recording"`
	Unknown     bool   `json:"unknown,omitempty"`
	// Open is the recorder's current (not yet indexed) segment. It is reported
	// separately and never added to the closed 24h totals.
	Open *openSegmentRow `json:"open,omitempty"`
	// Quality is the same per-lens recording quality state the cameras page
	// shows; Distribution is the real mix of media found in the 24h window.
	Quality      *runtime.RecordQualityState `json:"quality,omitempty"`
	Distribution []qualityBucket             `json:"distribution,omitempty"`
	// ModeState and Health carry the effective mode/fallback/AI state and the
	// recorder's own health counters so the storage panel can tell "正常待命"
	// apart from "写段停滞" or "检测不可用" (KJ-R40-004).
	ModeState *runtime.RecordModeState `json:"mode_state,omitempty"`
	Health    *recorderHealthRow       `json:"health,omitempty"`
	// Latest is the newest retained segment in the index (any age): the
	// storage panel links to it and shows it when this session saved nothing.
	Latest *segmentBrief `json:"latest,omitempty"`
}

type recorderHealthRow struct {
	Open          bool   `json:"open"`
	Armed         bool   `json:"armed"`
	TargetActive  bool   `json:"target_active"`
	WaitingStart  bool   `json:"waiting_start"`
	BufMS         int64  `json:"buf_ms"`
	PreMS         int64  `json:"pre_ms"`
	PostRemainMS  int64  `json:"post_remain_ms"`
	TargetFail    string `json:"target_fail,omitempty"`
	TargetKind    string `json:"target_kind,omitempty"`
	IdleFrames    int64  `json:"idle_frames"`
	LastWriteMS   int64  `json:"last_write_ms"`
	LastVideoMS   int64  `json:"last_video_ms"`
	SrcLastMS     int64  `json:"src_last_ms"`
	SrcKeyMS      int64  `json:"src_key_ms"`
	Dropped       int64  `json:"dropped"`
	SegmentErrors int64  `json:"segment_errors"`
}

type segmentBrief struct {
	ID      int64  `json:"id"`
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Bytes   int64  `json:"bytes"`
	Codec   string `json:"codec"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

type openSegmentRow struct {
	Path        string  `json:"path"`
	StartMS     int64   `json:"start_ms"`
	Bytes       int64   `json:"bytes"`
	Frames      int     `json:"frames"`
	LastWriteMS int64   `json:"last_write_ms"`
	LastVideoMS int64   `json:"last_video_ms"`
	VideoKbps   int64   `json:"video_kbps,omitempty"`
	FPS         float64 `json:"fps,omitempty"`
	Codec       string  `json:"codec,omitempty"`
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
}

type qualityBucket struct {
	Codec      string `json:"codec"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Count      int64  `json:"count"`
	Bytes      int64  `json:"bytes"`
	CoverageMS int64  `json:"coverage_ms"`
}

type interval struct{ from, to int64 }

// unionIntervals merges overlapping or adjacent intervals and returns the
// merged list in ascending order.
func unionIntervals(iv []interval) []interval {
	if len(iv) == 0 {
		return nil
	}
	sort.Slice(iv, func(i, j int) bool {
		if iv[i].from != iv[j].from {
			return iv[i].from < iv[j].from
		}
		return iv[i].to < iv[j].to
	})
	out := make([]interval, 0, len(iv))
	cur := iv[0]
	for _, x := range iv[1:] {
		if x.from <= cur.to {
			if x.to > cur.to {
				cur.to = x.to
			}
			continue
		}
		out = append(out, cur)
		cur = x
	}
	out = append(out, cur)
	return out
}

// unionMS returns the total covered milliseconds of merged intervals.
func unionMS(iv []interval) int64 {
	var total int64
	for _, x := range unionIntervals(iv) {
		if x.to > x.from {
			total += x.to - x.from
		}
	}
	return total
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// buildStorageSummary fills the numbers the dashboard and settings page show.
func (s *Server) buildStorageSummary(ctx context.Context) storageSummary {
	cfg := s.d.Cfg
	out := storageSummary{
		Recordings: inspectStorage(cfg.Storage.RecordingsDir),
		Cache:      inspectStorage(cfg.Storage.CacheDir),
		Data:       inspectStorage(cfg.DataDir),
	}
	agg, err := s.d.Store.SegmentUsage(ctx, "")
	if err == nil {
		out.Count = agg.Count
		out.Bytes = agg.Bytes
		out.OldestMS = agg.Oldest
		out.NewestMS = agg.Newest
	}
	if out.Bytes > 0 && out.NewestMS > out.OldestMS {
		span := out.NewestMS - out.OldestMS
		if span >= int64(time.Hour/time.Millisecond) {
			out.PerDay = int64(float64(out.Bytes) * float64(24*time.Hour/time.Millisecond) / float64(span))
		}
	}
	if out.PerDay > 0 && out.Recordings.FreeByte > 0 {
		out.DaysLeft = float64(out.Recordings.FreeByte) / float64(out.PerDay)
	}
	if cu, cerr := s.d.Store.ClipUsage(ctx, time.Now().Add(-24*time.Hour).UnixMilli()); cerr == nil {
		out.Clips = &cu
	}
	if cp, ok := s.d.Live.(interface{ CapacityPaused() bool }); ok {
		out.CapacityPaused = cp.CapacityPaused()
	}

	nowMS := time.Now().UnixMilli()
	const windowMS = int64(24 * time.Hour / time.Millisecond)
	fromMS := nowMS - windowMS

	recentBytes := map[string]int64{}
	recentCount := map[string]int64{}
	lensIntervals := map[string][]interval{}
	bucketIntervals := map[string]map[string][]interval{}
	buckets := map[string]map[string]*qualityBucket{}
	segErr := ""
	if segs, err := s.d.Store.SegmentsBetween(ctx, fromMS, nowMS); err == nil {
		for _, seg := range segs {
			recentBytes[seg.LensID] += seg.Bytes
			recentCount[seg.LensID]++
			out.Bytes24h += seg.Bytes
			out.Count24h++
			// Apportion boundary-crossing segments to the window (estimate).
			if seg.EndMS > seg.StartMS {
				ov := min64(seg.EndMS, nowMS) - max64(seg.StartMS, fromMS)
				if ov > 0 {
					out.Bytes24hEst += seg.Bytes * ov / (seg.EndMS - seg.StartMS)
				}
			}
			// Real coverage: clip to the window, merge overlaps per lens.
			f, t := max64(seg.StartMS, fromMS), min64(seg.EndMS, nowMS)
			if t > f {
				lensIntervals[seg.LensID] = append(lensIntervals[seg.LensID], interval{f, t})
				key := seg.Codec + "|" + strconv.Itoa(seg.Width) + "x" + strconv.Itoa(seg.Height)
				if buckets[seg.LensID] == nil {
					buckets[seg.LensID] = map[string]*qualityBucket{}
					bucketIntervals[seg.LensID] = map[string][]interval{}
				}
				b := buckets[seg.LensID][key]
				if b == nil {
					b = &qualityBucket{Codec: seg.Codec, Width: seg.Width, Height: seg.Height}
					buckets[seg.LensID][key] = b
				}
				b.Count++
				b.Bytes += seg.Bytes
				bucketIntervals[seg.LensID][key] = append(bucketIntervals[seg.LensID][key], interval{f, t})
			}
		}
	} else {
		segErr = err.Error()
		out.StatsError = segErr
	}

	var recStats map[string]recorder.RecorderStats
	var qualityStates map[string]runtime.RecordQualityState
	var modeStates map[string]runtime.RecordModeState
	if s.d.Live != nil {
		recStats = make(map[string]recorder.RecorderStats)
		for _, st := range s.d.Live.RecorderStats() {
			recStats[st.Lens] = st
		}
		qualityStates = s.d.Live.RecordQualityStates()
		modeStates = s.d.Live.RecordModeStates()
	}

	if lenses, err := s.d.Store.ListLenses(ctx, ""); err == nil {
		for _, l := range lenses {
			u, uerr := s.d.Store.SegmentUsage(ctx, l.ID)
			row := lensUsageRow{
				Lens:          l.ID,
				Count:         u.Count,
				Bytes:         u.Bytes,
				OldestMS:      u.Oldest,
				NewestMS:      u.Newest,
				Bytes24h:      recentBytes[l.ID],
				Count24h:      recentCount[l.ID],
				Recording:     l.Record && l.Enabled,
				Coverage24hMS: unionMS(lensIntervals[l.ID]),
				Unknown:       uerr != nil || segErr != "",
			}
			if row.Unknown {
				row.Unknown = true
			}
			if uerr != nil {
				out.StatsError = uerr.Error()
			}
			if l.Record && l.Enabled {
				out.RecordingEnabled++
			}
			if ms, ok := modeStates[l.ID]; ok {
				row.Mode = ms.Effective
				mm := ms
				row.ModeState = &mm
			}
			row.Gap24hMS = windowMS - row.Coverage24hMS
			if row.Coverage24hMS > 0 {
				row.BitrateKbps = row.Bytes24h * 8 / row.Coverage24hMS
			}
			// KJ-R39-002: a recorder exists for every lens in the manager, and
			// its stats carry the last closed segment even while no file is
			// open. Open means a segment is being written right now, nothing
			// else: a truthy pointer here made an idle AI-target lens show
			// "正在写入 0 B · 0 帧 · 最近视频 —".
			if st, ok := recStats[l.ID]; ok {
				if st.Open {
					row.Open = &openSegmentRow{
						Path:        st.Path,
						StartMS:     st.StartMS,
						Bytes:       st.Bytes,
						Frames:      st.Frames,
						LastWriteMS: st.LastWriteMS,
						LastVideoMS: st.LastVideoMS,
						VideoKbps:   st.VideoKbps,
						FPS:         st.FPS,
						Codec:       st.Codec,
						Width:       st.Width,
						Height:      st.Height,
					}
				}
				row.Health = &recorderHealthRow{
					Open: st.Open, Armed: st.Armed, TargetActive: st.TargetActive,
					WaitingStart: st.WaitingStart, BufMS: st.BufMS, PreMS: st.PreMS,
					PostRemainMS: st.PostRemainMS, TargetFail: st.TargetFail,
					TargetKind: st.TargetKind, IdleFrames: st.Idle,
					LastWriteMS: st.LastWriteMS, LastVideoMS: st.LastVideoMS,
					SrcLastMS: st.SrcLastMS, SrcKeyMS: st.SrcKeyMS,
					Dropped: st.Dropped, SegmentErrors: st.SegErrors,
				}
				// Hypothetical continuous size at the current native bitrate.
				if l.Record && l.Enabled {
					kbps := st.SrcVideoKbps
					if kbps <= 0 {
						kbps = st.VideoKbps
					}
					if kbps > 0 {
						out.EstimateContinuous24hBytes += kbps * 1000 / 8 * 86400
					}
				}
			}
			if q, ok := qualityStates[l.ID]; ok {
				qq := q
				row.Quality = &qq
			}
			if segs, lerr := s.d.Store.ListSegments(ctx, store.SegmentRange{LensID: l.ID, Limit: 1}); lerr == nil && len(segs) > 0 {
				sg := segs[0]
				row.Latest = &segmentBrief{
					ID: sg.ID, StartMS: sg.StartMS, EndMS: sg.EndMS,
					Bytes: sg.Bytes, Codec: sg.Codec, Width: sg.Width, Height: sg.Height,
				}
			}
			for key, b := range buckets[l.ID] {
				cp := *b
				cp.CoverageMS = unionMS(bucketIntervals[l.ID][key])
				row.Distribution = append(row.Distribution, cp)
			}
			sort.Slice(row.Distribution, func(i, j int) bool {
				if row.Distribution[i].Width != row.Distribution[j].Width {
					return row.Distribution[i].Width > row.Distribution[j].Width
				}
				return row.Distribution[i].Height > row.Distribution[j].Height
			})
			out.Lenses = append(out.Lenses, row)
		}
	}
	return out
}

// cleanPath normalises user input and refuses relative paths or the root.
func cleanPath(p string) (string, bool) {
	p = filepath.Clean(p)
	if p == "." || p == "/" {
		return p, false
	}
	if !filepath.IsAbs(p) {
		return p, false
	}
	return p, true
}

// statDir reports whether path is an existing directory.
func statDir(p string) (string, error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", errors.New("不是目录")
	}
	return p, nil
}
