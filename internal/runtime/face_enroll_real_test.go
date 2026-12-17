//go:build linux

package runtime

// Real-model regression for KJ-R38-001.
//
// The face picker saves candidate crops already aligned to the 112×112
// template (saveFaceThumbGen). SCRFD can find no face in that tight crop, and
// enrolling from the candidate used to fail with "这张图里再没找到人脸，换一张吧".
// enrollVectorFromCrop must embed the aligned pixels directly with the current
// recogniser instead of failing.
//
// Gated on purpose: the repository carries no face model and no real face
// crop. The caller supplies the runtime library, both models, one aligned
// 112×112 crop and (optionally) the raw float32 little-endian vector stored in
// face_candidates.vec for the same crop.
//
//	KJ_FACE_LIB=... KJ_FACE_DET=... KJ_FACE_REC=... \
//	KJ_FACE_CROP=... KJ_FACE_VEC=... \
//	go test ./internal/runtime -run TestRealAlignedCropEnroll -v

import (
	"encoding/binary"
	"math"
	"os"
	"testing"

	"kanjia/internal/face"
)

func TestRealAlignedCropEnroll(t *testing.T) {
	lib := os.Getenv("KJ_FACE_LIB")
	det := os.Getenv("KJ_FACE_DET")
	rec := os.Getenv("KJ_FACE_REC")
	crop := os.Getenv("KJ_FACE_CROP")
	if lib == "" || det == "" || rec == "" || crop == "" {
		t.Skip("KJ_FACE_LIB / KJ_FACE_DET / KJ_FACE_REC / KJ_FACE_CROP not set: real-model face layer not run")
	}
	eng, err := face.New(face.Options{LibPath: lib, DetModel: det, RecModel: rec, MinScore: 0.6})
	if err != nil {
		t.Fatalf("face.New: %v", err)
	}
	defer eng.Close()

	data, err := os.ReadFile(crop)
	if err != nil {
		t.Fatalf("read crop: %v", err)
	}
	rgb, w, h, err := decodeImageRGB(data)
	if err != nil {
		t.Fatalf("decode crop: %v", err)
	}
	if w != face.AlignSize || h != face.AlignSize {
		t.Fatalf("crop is %dx%d, want %dx%d", w, h, face.AlignSize, face.AlignSize)
	}

	cands, _, _, _, derr := detectInCropCanvas(eng, rgb, w, h)
	t.Logf("detect on aligned crop: faces=%d err=%v", len(cands), derr)

	vec, err := enrollVectorFromCrop(eng, rgb, w, h)
	if err != nil {
		t.Fatalf("enrollVectorFromCrop: %v", err)
	}
	if len(vec) != eng.Dim() {
		t.Fatalf("vector dim = %d, want %d", len(vec), eng.Dim())
	}
	if len(cands) == 0 {
		direct, derr := eng.EmbedAligned(rgb)
		if derr != nil {
			t.Fatalf("EmbedAligned: %v", derr)
		}
		if cos := face.Cosine(vec, direct); cos < 0.9999 {
			t.Fatalf("fallback vector differs from direct embed: cosine=%.6f", cos)
		}
	}

	if vp := os.Getenv("KJ_FACE_VEC"); vp != "" {
		b, err := os.ReadFile(vp)
		if err != nil {
			t.Fatalf("read vec: %v", err)
		}
		if len(b)%4 != 0 {
			t.Fatalf("vec file size %d is not a multiple of 4", len(b))
		}
		stored := make([]float32, len(b)/4)
		for i := range stored {
			stored[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
		}
		cos := face.Cosine(vec, stored)
		t.Logf("cosine(enrolled, stored)=%.6f", cos)
		if cos < 0.99 {
			t.Fatalf("cosine(enrolled, stored) = %.6f, want >= 0.99", cos)
		}
	}
}
