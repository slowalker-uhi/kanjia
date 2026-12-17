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
	Bytes24h    int64          `json:"bytes_24h"`
	Count24h    int64          `json:"count_24h"`
	Bytes24hEst int64          `json:"bytes_24h_estimate"`
	StatsError  string         `json:"stats_error,omitempty"`
	Lenses      []lensUsageRow `json:"lenses"`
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
			if ms, ok := modeStates[l.ID]; ok {
				row.Mode = ms.Effective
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
			if st, ok := recStats[l.ID]; ok && st.Open {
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
			if q, ok := qualityStates[l.ID]; ok {
				qq := q
				row.Quality = &qq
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
