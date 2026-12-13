//go:build linux

package runtime

// Layer B of the Round 24 detection evaluation: the real YOLO11n weights on
// real photographs, through the exact production path (aiSquare letterbox →
// Detector.Detect → mapBox back to frame coordinates).
//
// It is an integration test: it skips unless the caller provides the runtime
// library, the weights and a directory of images. That is deliberate — the
// repository must not carry a 10 MB model, and a green `go test ./...` must not
// be able to claim "detection verified".
//
//	KJ_AI_LIB=/w/runs/r24/ai/libonnxruntime.so
//	KJ_AI_MODEL=/w/runs/r24/ai/yolo11n.onnx
//	KJ_AI_IMAGES=/w/runs/r24/licenced
//	KJ_AI_OUT=/w/runs/r24/detect-real.json

import (
	"encoding/json"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"kanjia/internal/ai"
)

type imageResult struct {
	File     string         `json:"file"`
	Width    int            `json:"width"`
	Height   int            `json:"height"`
	MS       float64        `json:"infer_ms"`
	DetCount int            `json:"detections"`
	Dets     []ai.Detection `json:"dets"`
}

func TestRealModelOnLicencedImages(t *testing.T) {
	lib := os.Getenv("KJ_AI_LIB")
	model := os.Getenv("KJ_AI_MODEL")
	dir := os.Getenv("KJ_AI_IMAGES")
	out := os.Getenv("KJ_AI_OUT")
	if lib == "" || model == "" || dir == "" {
		t.Skip("KJ_AI_LIB / KJ_AI_MODEL / KJ_AI_IMAGES not set: real-model layer not run")
	}

	if err := ai.Init(lib); err != nil {
		t.Fatalf("onnxruntime: %v", err)
	}
	t.Logf("onnxruntime %s", ai.Version())

	det, err := ai.New(ai.Options{
		LibPath:   lib,
		ModelPath: model,
		Size:      640,
		MinScore:  0.20, // measure low, then apply the production thresholds
		MaxItems:  100,
		Classes:   []int{0, 1, 2, 3, 5, 7, 16},
	})
	if err != nil {
		t.Fatalf("detector: %v", err)
	}
	defer det.Close()

	files, err := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	sort.Strings(files)
	if len(files) == 0 {
		t.Fatalf("no images in %s", dir)
	}

	var results []imageResult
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
		rgb := make([]byte, b.Dx()*b.Dy()*3)
		i := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				rgb[i], rgb[i+1], rgb[i+2] = byte(r>>8), byte(g>>8), byte(bl>>8)
				i += 3
			}
		}
		start := time.Now()
		dets, err := detectFrame(det, rgb, b.Dx(), b.Dy())
		ms := float64(time.Since(start).Microseconds()) / 1000.0
		if err != nil {
			t.Fatalf("detect %s: %v", path, err)
		}
		results = append(results, imageResult{
			File:     strings.TrimSuffix(filepath.Base(path), ".jpg"),
			Width:    b.Dx(),
			Height:   b.Dy(),
			MS:       ms,
			DetCount: len(dets),
			Dets:     dets,
		})
		t.Logf("%-16s %4dx%-4d %6.1f ms  %d detections", results[len(results)-1].File, b.Dx(), b.Dy(), ms, len(dets))
	}

	if out != "" {
		blob, _ := json.MarshalIndent(map[string]any{
			"model":  "yolo11n.onnx",
			"size":   640,
			"min":    0.20,
			"images": results,
		}, "", "  ")
		if err := os.WriteFile(out, blob, 0o644); err != nil {
			t.Fatalf("write %s: %v", out, err)
		}
	}
}
