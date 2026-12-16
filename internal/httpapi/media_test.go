package httpapi

import (
	"net/http"
	"path/filepath"
	"testing"

	"kanjia/internal/store"
)

// A transcode request for a segment whose file is gone must fail with an HTTP
// error before any 200 header goes out; otherwise the browser sees a successful
// empty response and cannot tell "gone" from "still starting".
func TestTranscodeMissingFileIsNotFound(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)

	id, err := h.st.InsertSegment(t.Context(), store.Segment{
		LensID: "cam1#1", Path: filepath.Join(t.TempDir(), "gone.mp4"),
		StartMS: 1_700_000_000_000, EndMS: 1_700_000_010_000,
		Bytes: 10, Codec: "h265", Width: 2560, Height: 1440, Closed: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	res, body := h.do(t, http.MethodGet, "/media/"+itoa(id)+"?codec=h264&h=720&from=0&t="+token, "", nil)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("missing transcode source: want 404, got %d %v", res.StatusCode, body)
	}
}
