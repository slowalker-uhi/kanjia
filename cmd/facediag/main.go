// Command facediag runs the face pipeline on one image, optionally cropping a
// region first, so the person-box path can be checked outside the daemon.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"

	"kanjia/internal/face"
)

func loadVec(path string) ([]float32, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b)%4 != 0 {
		return nil, fmt.Errorf("size %d not a multiple of 4", len(b))
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v, nil
}

func main() {
	img := flag.String("img", "", "image path")
	lib := flag.String("lib", "/vol5/1000/kanjia/lib/libonnxruntime.so", "onnxruntime library")
	det := flag.String("det", "/vol5/1000/kanjia/models/yunet.onnx", "detector model")
	rec := flag.String("rec", "/vol5/1000/kanjia/models/sface.onnx", "recognizer model")
	x := flag.Float64("x", -1, "crop x (pixels, -1 = whole image)")
	y := flag.Float64("y", 0, "crop y")
	w := flag.Float64("w", 0, "crop width")
	h := flag.Float64("h", 0, "crop height")
	minSide := flag.Float64("min-side", 320, "upscale the crop until its short side reaches this")
	minScore := flag.Float64("min-score", 0.6, "detector score threshold")
	aligned := flag.Bool("aligned", false, "treat the image as an already aligned 112x112 crop and embed it directly")
	cropDetect := flag.Bool("crop-detect", false, "replicate runtime.detectInCropCanvas (direct, padded 0.35/0.9, padded 1.0 + 2x upscale)")
	vecPath := flag.String("vec", "", "optional stored vector (raw float32 LE) to compare against with cosine")
	flag.Parse()

	fh, err := os.Open(*img)
	if err != nil {
		fmt.Println("open:", err)
		os.Exit(1)
	}
	src, _, err := image.Decode(fh)
	fh.Close()
	if err != nil {
		fmt.Println("decode:", err)
		os.Exit(1)
	}
	b := src.Bounds()
	W, H := b.Dx(), b.Dy()
	rgb := make([]byte, W*H*3)
	for yy := 0; yy < H; yy++ {
		for xx := 0; xx < W; xx++ {
			r, g, bl, _ := src.At(b.Min.X+xx, b.Min.Y+yy).RGBA()
			o := (yy*W + xx) * 3
			rgb[o], rgb[o+1], rgb[o+2] = byte(r>>8), byte(g>>8), byte(bl>>8)
		}
	}
	fmt.Printf("image %dx%d\n", W, H)

	if *x >= 0 {
		box := face.Box{X: *x, Y: *y, W: *w, H: *h}
		crop, cw, ch := face.CropRGB(rgb, W, H, box)
		if crop == nil {
			fmt.Println("crop failed")
			os.Exit(1)
		}
		scale := 1.0
		if short := float64(min(cw, ch)); short < *minSide {
			scale = *minSide / short
			if scale > 4 {
				scale = 4
			}
		}
		if scale > 1.01 {
			nw, nh := int(float64(cw)*scale), int(float64(ch)*scale)
			if up := face.ResizeRGB(crop, cw, ch, nw, nh); up != nil {
				crop, cw, ch = up, nw, nh
			}
		}
		fmt.Printf("crop %dx%d scale %.2f\n", cw, ch, scale)
		rgb, W, H = crop, cw, ch
	}

	eng, err := face.New(face.Options{LibPath: *lib, DetModel: *det, RecModel: *rec, MinScore: *minScore})
	if err != nil {
		fmt.Println("engine:", err)
		os.Exit(1)
	}
	defer eng.Close()

	var stored []float32
	if *vecPath != "" {
		stored, err = loadVec(*vecPath)
		if err != nil {
			fmt.Println("vec:", err)
			os.Exit(1)
		}
	}

	if *aligned {
		v, err := eng.EmbedAligned(rgb)
		if err != nil {
			fmt.Println("aligned:", err)
			os.Exit(1)
		}
		fmt.Printf("aligned vec %d\n", len(v))
		if stored != nil {
			fmt.Printf("cosine(aligned, stored) %.6f\n", face.Cosine(v, stored))
		}
		return
	}

	if *cropDetect {
		report := func(step string, got []face.Candidate) {
			fmt.Printf("crop-detect: step=%s faces=%d\n", step, len(got))
			for _, c := range got {
				fmt.Printf("  score %.3f box %.0f,%.0f %.0fx%.0f vec %d\n",
					c.Face.Score, c.Face.Box.X, c.Face.Box.Y, c.Face.Box.W, c.Face.Box.H, len(c.Vec))
				if stored != nil {
					fmt.Printf("  cosine(detected, stored) %.6f\n", face.Cosine(c.Vec, stored))
				}
			}
		}
		if got, err := eng.DetectAndEmbed(rgb, W, H); err == nil && len(got) > 0 {
			report("direct", got)
			return
		}
		for _, frac := range []float64{0.35, 0.9} {
			prgb, pw, ph := face.PadRGB(rgb, W, H, frac)
			if got, err := eng.DetectAndEmbed(prgb, pw, ph); err == nil && len(got) > 0 {
				report(fmt.Sprintf("pad %.2f", frac), got)
				return
			}
		}
		if W < 160 && H < 160 {
			prgb, pw, ph := face.PadRGB(rgb, W, H, 1.0)
			big := face.ResizeRGB(prgb, pw, ph, pw*2, ph*2)
			if got, err := eng.DetectAndEmbed(big, pw*2, ph*2); err == nil && len(got) > 0 {
				report("pad 1.0 + 2x", got)
				return
			}
		}
		fmt.Println("crop-detect: step=all faces=0")
		return
	}

	got, err := eng.DetectAndEmbed(rgb, W, H)
	if err != nil {
		fmt.Println("detect:", err)
		os.Exit(1)
	}
	fmt.Printf("faces %d\n", len(got))
	for _, c := range got {
		fmt.Printf("  score %.3f box %.0f,%.0f %.0fx%.0f vec %d\n",
			c.Face.Score, c.Face.Box.X, c.Face.Box.Y, c.Face.Box.W, c.Face.Box.H, len(c.Vec))
		if stored != nil {
			fmt.Printf("  cosine(detected, stored) %.6f\n", face.Cosine(c.Vec, stored))
		}
	}
}
