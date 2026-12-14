//go:build linux

package runtime

// Round 26: does the motion-guided second look recover distant people on real
// photographs, through the production geometry?
//
// The chain measured here is the real one:
//
//	camera frame → decoder canvas (960×960 when face is on, letterboxed)
//	             → aiSquare (trim bars, fit to 640, grey pad)
//	             → YOLO11n 640×640
//
// On a 16:9 stream the 960 canvas keeps 960×540 of content, and aiSquare scales
// that to 640×360 — a factor of 0.667. A person 40 px tall in the 960 canvas is
// 27 px in the model. Cropping a quarter of the canvas first gives that quarter
// the whole 640 box, i.e. 2.4× the linear resolution for the same model.
//
// This test asks whether that helps on real pixels, not on synthetic sprites.
// It is an integration test: it skips unless the caller supplies the runtime
// library, the weights and a directory of licensed photographs.
//
//	KJ_AI_LIB=/w/runs/r26/ai/libonnxruntime.so
//	KJ_AI_MODEL=/w/runs/r26/ai/yolo11n.onnx
//	KJ_AI_IMAGES=/w/runs/r24/licenced
//	KJ_CANVAS_OUT=/w/runs/r26/real-canvas.json

import (
	"encoding/json"
	"image"
	_ "image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"kanjia/internal/ai"
	"kanjia/internal/face"
	"kanjia/internal/motion"
)

// productionCanvas reproduces what the decoder emits: the frame scaled to fit a
// square canvas and centred on black padding.
func productionCanvas(rgb []byte, w, h, side int) ([]byte, int, int) {
	scale := float64(side) / float64(w)
	if s := float64(side) / float64(h); s < scale {
		scale = s
	}
	dw := int(float64(w)*scale + 0.5)
	dh := int(float64(h)*scale + 0.5)
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	scaled := face.ResizeRGB(rgb, w, h, dw, dh)
	out := make([]byte, side*side*3) // black padding, like ffmpeg's pad filter
	offX, offY := (side-dw)/2, (side-dh)/2
	for y := 0; y < dh; y++ {
		copy(out[((y+offY)*side+offX)*3:], scaled[y*dw*3:(y+1)*dw*3])
	}
	return out, dw, dh
}

type canvasRow struct {
	File        string         `json:"file"`
	Width       int            `json:"width"`
	Height      int            `json:"height"`
	Canvas      int            `json:"canvas"`
	ContentW    int            `json:"content_w"`
	ContentH    int            `json:"content_h"`
	BaseCount   int            `json:"baseline_detections"`
	BasePersons int            `json:"baseline_persons"`
	BaseMS      float64        `json:"baseline_ms"`
	TileCount   int            `json:"tiles_detections"`
	TilePersons int            `json:"tiles_persons"`
	TileMS      float64        `json:"tiles_ms"`
	TilesUsed   int            `json:"tiles_used"`
	NewPersons  int            `json:"tiles_new_persons"`
	DupPersons  int            `json:"tiles_duplicate_persons"`
	Base        []ai.Detection `json:"baseline"`
	Tiles       []ai.Detection `json:"tiles"`
}

// personDelta splits the tile-mode person boxes into ones the full frame did
// not have and ones that merely repeat an existing person. Without this split a
// crop that re-detects the same walker looks like a gain.
func personDelta(base, tiled []ai.Detection) (newPersons, dupPersons int) {
	for _, t := range tiled {
		if t.Class != 0 {
			continue
		}
		dup := false
		for _, b := range base {
			if b.Class == 0 && iou(t.Box, b.Box) >= 0.3 {
				dup = true
				break
			}
		}
		if dup {
			dupPersons++
		} else {
			newPersons++
		}
	}
	return newPersons, dupPersons
}

func iou(a, b ai.Box) float64 {
	x1 := math.Max(a.X, b.X)
	y1 := math.Max(a.Y, b.Y)
	x2 := math.Min(a.X+a.W, b.X+b.W)
	y2 := math.Min(a.Y+a.H, b.Y+b.H)
	if x2 <= x1 || y2 <= y1 {
		return 0
	}
	inter := (x2 - x1) * (y2 - y1)
	union := a.W*a.H + b.W*b.H - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func TestMotionCropsOnRealPhotographs(t *testing.T) {
	lib := os.Getenv("KJ_AI_LIB")
	model := os.Getenv("KJ_AI_MODEL")
	dir := os.Getenv("KJ_AI_IMAGES")
	if lib == "" || model == "" || dir == "" {
		t.Skip("set KJ_AI_LIB, KJ_AI_MODEL and KJ_AI_IMAGES to run the real-photo comparison")
	}
	if err := ai.Init(lib); err != nil {
		t.Fatalf("onnxruntime: %v", err)
	}
	det, err := ai.New(ai.Options{
		LibPath:   lib,
		ModelPath: model,
		Size:      640,
		MinScore:  0.45, // the production floor
		MaxItems:  32,
		Classes:   ai.DefaultClasses(),
	})
	if err != nil {
		t.Fatalf("detector: %v", err)
	}
	defer det.Close()

	files, _ := filepath.Glob(filepath.Join(dir, "*.jpg"))
	sort.Strings(files)
	if len(files) == 0 {
		t.Fatalf("no images in %s", dir)
	}
	var all motion.Bits
	for i := 0; i < 16*16; i++ {
		all.Set(i)
	}

	var rows []canvasRow
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			t.Fatalf("open %s: %v", path, err)
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		rgb := make([]byte, w*h*3)
		i := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				rgb[i], rgb[i+1], rgb[i+2] = byte(r>>8), byte(g>>8), byte(bl>>8)
				i += 3
			}
		}
		canvas, cw, ch := productionCanvas(rgb, w, h, 960)

		start := time.Now()
		base, err := detectFrame(det, canvas, 960, 960)
		baseMS := float64(time.Since(start).Microseconds()) / 1000.0
		if err != nil {
			t.Fatalf("baseline %s: %v", path, err)
		}
		start = time.Now()
		tiled, used, err := detectTiled(det, canvas, 960, 960, all, 4)
		tileMS := float64(time.Since(start).Microseconds()) / 1000.0
		if err != nil {
			t.Fatalf("tiles %s: %v", path, err)
		}

		row := canvasRow{
			File:        strings.TrimSuffix(filepath.Base(path), ".jpg"),
			Width:       w,
			Height:      h,
			Canvas:      960,
			ContentW:    cw,
			ContentH:    ch,
			BaseCount:   len(base),
			BasePersons: persons(base),
			BaseMS:      baseMS,
			TileCount:   len(tiled),
			TilePersons: persons(tiled),
			TileMS:      tileMS,
			TilesUsed:   used,
			Base:        base,
			Tiles:       tiled,
		}
		row.NewPersons, row.DupPersons = personDelta(base, tiled)
		rows = append(rows, row)
		t.Logf("%-16s %4dx%-4d content %dx%d  base %d det/%d person %.1f ms  tiles %d det/%d person %.1f ms (%d crops)",
			row.File, w, h, cw, ch, row.BaseCount, row.BasePersons, baseMS, row.TileCount, row.TilePersons, tileMS, used)
	}

	if out := os.Getenv("KJ_CANVAS_OUT"); out != "" {
		blob, _ := json.MarshalIndent(map[string]any{
			"model":     "yolo11n.onnx",
			"size":      640,
			"canvas":    960,
			"min_score": 0.45,
			"tiles":     4,
			"rows":      rows,
		}, "", "  ")
		if err := os.WriteFile(out, blob, 0o644); err != nil {
			t.Fatalf("write %s: %v", out, err)
		}
	}
}

func persons(dets []ai.Detection) int {
	n := 0
	for _, d := range dets {
		if d.Class == 0 {
			n++
		}
	}
	return n
}
