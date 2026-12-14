package runtime

// Round 26: the settings page printed 「14 张已隔离」 while store.KnownFaces was
// still matching those same 14 vectors, because the model is in the legacy
// state. The counter was right and the sentence was wrong. faceUsable is the
// number that sentence should use.

import (
	"testing"

	"kanjia/internal/store"
)

func TestFaceUsableFollowsTheMatchingRule(t *testing.T) {
	cases := []struct {
		name     string
		state    string
		total    int
		verified int
		legacy   int
		want     int
	}{
		{"legacy vectors still match", store.FaceModelLegacy, 15, 1, 14, 15},
		{"after a different file is recorded they do not", store.FaceModelChanged, 15, 1, 14, 1},
		{"everything verified", store.FaceModelOK, 15, 15, 0, 15},
		{"nothing on disk yet", store.FaceModelOK, 0, 0, 0, 0},
		{"legacy state without legacy rows", store.FaceModelLegacy, 3, 3, 0, 3},
		{"unknown state counts only verified", store.FaceModelUnknown, 5, 2, 3, 2},
		{"a legacy count larger than the table cannot inflate the answer", store.FaceModelLegacy, 2, 1, 9, 2},
	}
	for _, c := range cases {
		if got := faceUsable(c.state, c.total, c.verified, c.legacy); got != c.want {
			t.Errorf("%s: faceUsable(%q, %d, %d, %d) = %d, want %d",
				c.name, c.state, c.total, c.verified, c.legacy, got, c.want)
		}
	}
}
