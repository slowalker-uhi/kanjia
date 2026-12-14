//go:build linux

package runtime

// This harness answers one question with the real model: does a person that is
// small in the frame get detected, and does a motion-guided crop find them?
//
// It is a normal Go test so the numbers are recomputable by anyone with the same
// weights (recorded by SHA in the round report) and the same scenes, which
// runs/r25/make_scenes25.py regenerates from licensed stills. It never touches
// production data.
//
//	KJ_AI_LIB=/w/runs/r25/ai/libonnxruntime.so \
//	KJ_AI_MODEL=/w/runs/r25/ai/yolo11n.onnx \
//	KJ_SCENES=/w/runs/r25/eval/scenes \
//	KJ_EVAL_OUT=/w/runs/r25/eval/scene-eval.json \
//	go test -count=1 -run TestSceneDetection -timeout 30m ./internal/runtime
//
// Every run does the baseline (one full-frame pass) and the candidate (full
// frame plus at most two motion-guided crops) on the same bytes.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/motion"
)

// rawScene is the on-disk shape written by make_scenes25.py.
type rawScene struct {
	Name   string      `json:"name"`
	Width  int         `json:"width"`
	Height int         `json:"height"`
	FPS    int         `json:"fps"`
	Frames [][]gtBoxJS `json:"frames"`
}

type gtBoxJS struct {
	Cls int    `json:"cls"`
	Box [4]int `json:"box"`
}

type sceneMetrics struct {
	Scene      string  `json:"scene"`
	Frames     int     `json:"frames"`
	GT         int     `json:"gt_boxes"`
	TP         int     `json:"tp"`
	FP         int     `json:"fp"`
	FN         int     `json:"fn"`
	Dup        int     `json:"duplicate_boxes"`
	Precision  float64 `json:"precision"`
	Recall     float64 `json:"recall"`
	P50MS      float64 `json:"p50_ms"`
	P95MS      float64 `json:"p95_ms"`
	TilesUsed  int     `json:"tiles_used"`
	SmallestTP int     `json:"smallest_tp_px"`
	Buckets    map[string]struct {
		GT  int     `json:"gt"`
		TP  int     `json:"tp"`
		Rec float64 `json:"recall"`
	} `json:"recall_by_height_px"`
}

func motionBits(prev, cur []byte, w, h int) motion.Bits {
	const cells = 16
	var b motion.Bits
	if prev == nil {
		return b
	}
	cw, ch := w/cells, h/cells
	if cw < 1 || ch < 1 {
		return b
	}
	for cy := 0; cy < cells; cy++ {
		for cx := 0; cx < cells; cx++ {
			var sum, n int
			for y := cy * ch; y < (cy+1)*ch && y < h; y += 2 {
				for x := cx * cw; x < (cx+1)*cw && x < w; x += 2 {
					i := (y*w + x) * 3
					d := int(cur[i]) - int(prev[i])
					if d < 0 {
						d = -d
					}
					sum += d
					n++
				}
			}
			if n > 0 && float64(sum)/float64(n) > 8 {
				b.Set(cy*cells + cx)
			}
		}
	}
	return b
}

func percentile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	idx := int(math.Ceil(p/100*float64(len(s)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(s) {
		idx = len(s) - 1
	}
	return s[idx]
}

func bucketOf(h int) string {
	switch {
	case h < 40:
		return "<40"
	case h < 80:
		return "40-79"
	case h < 160:
		return "80-159"
	default:
		return ">=160"
	}
}

func TestSceneDetection(t *testing.T) {
	lib := os.Getenv("KJ_AI_LIB")
	model := os.Getenv("KJ_AI_MODEL")
	dir := os.Getenv("KJ_SCENES")
	if lib == "" || model == "" || dir == "" {
		t.Skip("KJ_AI_LIB/KJ_AI_MODEL/KJ_SCENES not set")
	}
	if err := ai.Init(lib); err != nil {
		t.Fatalf("ai.Init: %v", err)
	}
	det, err := ai.New(ai.Options{
		LibPath: lib, ModelPath: model, Size: 640, MinScore: 0.45, MaxItems: 32,
		Classes: ai.DefaultClasses(),
		PerKind: map[string]float64{"person": 0.45, "vehicle": 0.5, "pet": 0.35},
		Threads: 2,
	})
	if err != nil {
		t.Fatalf("ai.New: %v", err)
	}
	defer det.Close()

	files, err := filepath.Glob(filepath.Join(dir, "*.truth.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no scenes in %s: %v", dir, err)
	}
	type runResult struct {
		Metrics []sceneMetrics `json:"scenes"`
		Totals  map[string]sceneMetrics
	}
	baseline := map[string]sceneMetrics{}
	candidate := map[string]sceneMetrics{}
	second := map[string]sceneMetrics{}

	for _, tf := range files {
		raw := []byte(nil)
		var sc rawScene
		b, err := os.ReadFile(tf)
		if err != nil {
			t.Fatalf("read %s: %v", tf, err)
		}
		if err := json.Unmarshal(b, &sc); err != nil {
			t.Fatalf("parse %s: %v", tf, err)
		}
		name := sc.Name
		if raw, err = os.ReadFile(filepath.Join(dir, name+".raw")); err != nil {
			t.Fatalf("read raw for %s: %v", name, err)
		}
		frameBytes := sc.Width * sc.Height * 3
		if len(raw) < frameBytes*len(sc.Frames) {
			t.Fatalf("%s: raw is %d bytes for %d frames", name, len(raw), len(sc.Frames))
		}

		measure := func(mode int) sceneMetrics {
			m := sceneMetrics{Scene: name, Frames: len(sc.Frames),
				Buckets: map[string]struct {
					GT  int     `json:"gt"`
					TP  int     `json:"tp"`
					Rec float64 `json:"recall"`
				}{}}
			var lat []float64
			var prev []byte
			smallest := math.MaxInt32
			bucketGT := map[string]int{}
			bucketTP := map[string]int{}
			for fi := range sc.Frames {
				frame := raw[fi*frameBytes : (fi+1)*frameBytes]
				moved := motionBits(prev, frame, sc.Width, sc.Height)
				prev = frame
				started := time.Now()
				var dets []ai.Detection
				switch mode {
				case 1: // full frame plus crops, always
					var used int
					dets, used, err = detectTiled(det, frame, sc.Width, sc.Height, moved, 2)
					m.TilesUsed += used
				case 2: // full frame, then crops only when it found nobody
					var used int
					dets, used, err = detectTiledSecondLook(det, frame, sc.Width, sc.Height, moved, 2)
					m.TilesUsed += used
				default:
					dets, err = detectFrame(det, frame, sc.Width, sc.Height)
				}
				lat = append(lat, float64(time.Since(started).Microseconds())/1000)
				if err != nil {
					t.Fatalf("%s frame %d: %v", name, fi, err)
				}
				// Ground truth clipped to the frame: a person half out of
				// shot must not count as a miss, and must not produce a
				// negative box that no detection can ever match.
				type gt struct {
					box [4]float64
					h   int
				}
				var gts []gt
				for _, g := range sc.Frames[fi] {
					if g.Cls != 0 {
						continue
					}
					x1, y1 := float64(g.Box[0]), float64(g.Box[1])
					x2, y2 := float64(g.Box[2]), float64(g.Box[3])
					area := (x2 - x1) * (y2 - y1)
					cx1, cy1 := math.Max(0, x1), math.Max(0, y1)
					cx2, cy2 := math.Min(float64(sc.Width), x2), math.Min(float64(sc.Height), y2)
					if cx2 <= cx1 || cy2 <= cy1 || area <= 0 {
						continue
					}
					if (cx2-cx1)*(cy2-cy1)/area < 0.6 {
						continue // less than 60 % of the person is in frame
					}
					gts = append(gts, gt{box: [4]float64{cx1 / float64(sc.Width), cy1 / float64(sc.Height),
						cx2 / float64(sc.Width), cy2 / float64(sc.Height)}, h: g.Box[3] - g.Box[1]})
					bucketGT[bucketOf(g.Box[3]-g.Box[1])]++
				}
				iouOf := func(d ai.Detection, g gt) float64 {
					ax1, ay1 := d.Box.X, d.Box.Y
					ax2, ay2 := d.Box.X+d.Box.W, d.Box.Y+d.Box.H
					bx1, by1, bx2, by2 := g.box[0], g.box[1], g.box[2], g.box[3]
					ix1, iy1 := math.Max(ax1, bx1), math.Max(ay1, by1)
					ix2, iy2 := math.Min(ax2, bx2), math.Min(ay2, by2)
					iw, ih := ix2-ix1, iy2-iy1
					if iw <= 0 || ih <= 0 {
						return 0
					}
					inter := iw * ih
					union := d.Box.W*d.Box.H + (bx2-bx1)*(by2-by1) - inter
					if union <= 0 {
						return 0
					}
					return inter / union
				}
				used := make([]bool, len(gts))
				for _, d := range dets {
					if d.Class != 0 {
						continue
					}
					best, bestIoU := -1, 0.5
					for gi, g := range gts {
						if used[gi] {
							continue
						}
						if v := iouOf(d, g); v > bestIoU {
							best, bestIoU = gi, v
						}
					}
					if best >= 0 {
						used[best] = true
						m.TP++
						bucketTP[bucketOf(gts[best].h)]++
						if gts[best].h < smallest {
							smallest = gts[best].h
						}
						continue
					}
					// A second box on an object already matched is a duplicate,
					// not a false alarm on empty scenery. Both matter, so they
					// are counted apart.
					dup := false
					for gi, g := range gts {
						if used[gi] && iouOf(d, g) >= 0.1 {
							dup = true
							break
						}
					}
					if dup {
						m.Dup++
					} else {
						m.FP++
					}
				}
				for gi := range gts {
					if !used[gi] {
						m.FN++
					}
				}
				m.GT += len(gts)
			}
			if m.TP > 0 {
				m.Precision = float64(m.TP) / float64(m.TP+m.FP)
			}
			if m.GT > 0 {
				m.Recall = float64(m.TP) / float64(m.GT)
			}
			m.P50MS = percentile(lat, 50)
			m.P95MS = percentile(lat, 95)
			if smallest != math.MaxInt32 {
				m.SmallestTP = smallest
			}
			for k, n := range bucketGT {
				v := struct {
					GT  int     `json:"gt"`
					TP  int     `json:"tp"`
					Rec float64 `json:"recall"`
				}{GT: n, TP: bucketTP[k]}
				if n > 0 {
					v.Rec = float64(v.TP) / float64(n)
				}
				m.Buckets[k] = v
			}
			return m
		}
		baseline[name] = measure(0)
		candidate[name] = measure(1)
		second[name] = measure(2)
		t.Logf("%-20s base %d/%d fp=%d dup=%d p95=%.0fms | tiles %d/%d fp=%d dup=%d p95=%.0fms n=%d | second-look %d/%d p95=%.0fms n=%d",
			name, baseline[name].TP, baseline[name].GT, baseline[name].FP, baseline[name].Dup, baseline[name].P95MS,
			candidate[name].TP, candidate[name].GT, candidate[name].FP, candidate[name].Dup, candidate[name].P95MS, candidate[name].TilesUsed,
			second[name].TP, second[name].GT, second[name].P95MS, second[name].TilesUsed)
	}

	sum := func(m map[string]sceneMetrics) sceneMetrics {
		var t sceneMetrics
		var lat []float64
		for _, v := range m {
			t.GT += v.GT
			t.TP += v.TP
			t.FP += v.FP
			t.FN += v.FN
			t.Dup += v.Dup
			t.TilesUsed += v.TilesUsed
			t.Frames += v.Frames
			lat = append(lat, v.P50MS)
		}
		if t.TP > 0 {
			t.Precision = float64(t.TP) / float64(t.TP+t.FP)
		}
		if t.GT > 0 {
			t.Recall = float64(t.TP) / float64(t.GT)
		}
		t.P50MS = percentile(lat, 50)
		return t
	}
	out := map[string]any{
		"model":     map[string]any{"path": model, "size": 640, "provider": det.Provider(), "threads": det.Threads()},
		"rules": map[string]any{"iou": 0.5, "person_min": 0.45, "tile_budget": 2,
			"variants": "baseline=full frame; candidate=full frame+crops; second_look=crops only when the full frame found no person"},
		"baseline":  map[string]any{"scenes": baseline, "total": sum(baseline)},
		"candidate":   map[string]any{"scenes": candidate, "total": sum(candidate)},
		"second_look": map[string]any{"scenes": second, "total": sum(second)},
	}
	if dest := os.Getenv("KJ_EVAL_OUT"); dest != "" {
		b, _ := json.MarshalIndent(out, "", " ")
		if err := os.WriteFile(dest, b, 0o644); err != nil {
			t.Fatalf("write %s: %v", dest, err)
		}
		t.Logf("wrote %s (%d bytes)", dest, len(b))
	}
}
