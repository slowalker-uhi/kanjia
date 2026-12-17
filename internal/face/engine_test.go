package face

import "testing"

func TestEmbedAlignedRejectsShortCrop(t *testing.T) {
	var e Engine
	if _, err := e.EmbedAligned(nil); err == nil {
		t.Fatal("expected an error for an empty crop")
	}
	if _, err := e.EmbedAligned(make([]byte, AlignSize*AlignSize*3-1)); err == nil {
		t.Fatal("expected an error for a crop shorter than 112x112 RGB")
	}
}
