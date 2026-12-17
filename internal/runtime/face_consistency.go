package runtime

import (
	"context"
	"os"

	"kanjia/internal/face"
)

// FaceConsistencyReport is a read-only survey of whether each stored face
// vector still matches the thumbnail file stored next to it (KJ-R39-004).
//
// It never writes, deletes, re-labels or re-embeds anything: suspicious rows
// are only counted, so the owner can review them in the normal page and decide
// what to do. Historical rows whose model identity is unknown are counted
// separately instead of being declared broken.
type FaceConsistencyReport struct {
	Checked      int     `json:"checked"`
	Consistent   int     `json:"consistent"`
	Suspect      int     `json:"suspect"`
	Missing      int     `json:"missing"`
	Unsupported  int     `json:"unsupported"`
	UnknownModel int     `json:"unknown_model"`
	OtherModel   int     `json:"other_model"`
	NeedsReview  int     `json:"needs_review"`
	Threshold    float64 `json:"threshold"`
	Note         string  `json:"note,omitempty"`
}

// faceConsistencyThreshold sits between the two clusters seen on the production
// library (consistent 0.85–0.99, suspect 0.06–0.41); JPEG loss and a different
// aligner move the number a little, so anything below 0.5 is reported for
// review rather than treated as a fact.
const faceConsistencyThreshold = 0.5

// FaceConsistency re-embeds every stored face thumbnail with the loaded model
// and compares the result with the stored vector. Cosine >= threshold counts
// as consistent; lower values, missing files and thumbnails that cannot be
// re-embedded are reported as needing review. Read-only by construction.
func (r *Runtime) FaceConsistency(ctx context.Context) FaceConsistencyReport {
	rep := FaceConsistencyReport{Threshold: faceConsistencyThreshold}
	eng, err := r.faceEngine()
	if err != nil || eng == nil {
		rep.Note = "人脸模型未加载，暂时无法检查"
		if err != nil {
			rep.Note = err.Error()
		}
		return rep
	}
	persons, err := r.st.ListPersons(ctx)
	if err != nil {
		rep.Note = "读取人物库失败"
		return rep
	}
	id := eng.RecognizerIdentity().SHA256
	const limit = 500
	for _, p := range persons {
		if ctx.Err() != nil {
			rep.Note = "检查超时，已完成的部分有效"
			break
		}
		faces, err := r.st.ListFaces(ctx, p.ID)
		if err != nil {
			rep.Note = "读取人脸记录失败"
			continue
		}
		for _, f := range faces {
			if rep.Checked >= limit {
				rep.Note = "数量超过上限，仅检查了前 500 条"
				break
			}
			rep.Checked++
			if f.ModelFP == "" {
				rep.UnknownModel++
			} else if f.ModelFP != id {
				rep.OtherModel++
			}
			if f.ThumbPath == "" {
				rep.Missing++
				rep.NeedsReview++
				continue
			}
			data, err := os.ReadFile(f.ThumbPath)
			if err != nil {
				rep.Missing++
				rep.NeedsReview++
				continue
			}
			rgb, w, h, err := decodeImageRGB(data)
			if err != nil {
				rep.Missing++
				rep.NeedsReview++
				continue
			}
			vec, err := enrollVectorForCandidate(eng, f.ThumbPath, rgb, w, h)
			if err != nil || len(vec) != len(f.Vec) {
				rep.Unsupported++
				rep.NeedsReview++
				continue
			}
			if face.Cosine(vec, f.Vec) >= faceConsistencyThreshold {
				rep.Consistent++
			} else {
				rep.Suspect++
				rep.NeedsReview++
			}
		}
	}
	if rep.Note == "" && rep.NeedsReview == 0 {
		rep.Note = "全部一致"
	}
	return rep
}
