package runtime

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/decode"
)

// KJ-R51: writeThumbResult never fails silently; every outcome has a state
// and a stable reason code the event row and API can show.
func TestWriteThumbResultOutcomes(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	r := &Runtime{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	tr := r.writeThumbResult("cam#1", decode.Frame{}, nil)
	if tr.State != ThumbPending || tr.Error != ThumbErrNoRGBFrame {
		t.Fatalf("no RGB = %+v", tr)
	}
	tr = r.writeThumbResult("cam#1", decode.Frame{RGB: make([]byte, 12), W: 0, H: 0}, nil)
	if tr.State != ThumbFailed || tr.Error != ThumbErrInvalidDims {
		t.Fatalf("bad dims = %+v", tr)
	}
	// A 64x48 mid-grey frame is a decoder concealment rectangle, not a picture:
	// pending with a reason so the bounded backfill can try a real frame.
	grey := make([]byte, 64*48*3)
	for i := range grey {
		grey[i] = 128
	}
	tr = r.writeThumbResult("cam#1", decode.Frame{RGB: grey, W: 64, H: 48}, nil)
	if tr.State != ThumbPending || tr.Error != ThumbErrConcealment {
		t.Fatalf("concealment = %+v", tr)
	}

	// A real frame is encoded and written; the outcome points at the file.
	pic := make([]byte, 64*48*3)
	for i := 0; i+2 < len(pic); i += 3 {
		pic[i], pic[i+1], pic[i+2] = byte(i%251), byte((i/3)%240), 60
	}
	at := time.UnixMilli(1700000000123)
	tr = r.writeThumbResult("cam#1", decode.Frame{RGB: pic, W: 64, H: 48, At: at}, nil)
	if tr.State != ThumbReady || tr.Error != "" || tr.Source != "trigger_frame" || tr.FrameMS != at.UnixMilli() {
		t.Fatalf("ready outcome = %+v", tr)
	}
	if !strings.HasPrefix(tr.Path, cfg.ThumbsDir()) || !strings.HasSuffix(tr.Path, ".jpg") {
		t.Fatalf("ready path = %q, want under %q", tr.Path, cfg.ThumbsDir())
	}
	data, err := os.ReadFile(tr.Path)
	if err != nil || len(data) < 3 || data[0] != 0xFF || data[1] != 0xD8 || data[2] != 0xFF {
		t.Fatalf("written file not a JPEG: err=%v len=%d", err, len(data))
	}
}

func TestThumbManagerQueueBoundsAndDedupe(t *testing.T) {
	tm := &thumbManager{
		ids:  map[int64]bool{},
		wake: make(chan struct{}, 1),
		stop: make(chan struct{}),
	}
	if !tm.enqueue(thumbJob{eventID: 1, lens: "l", atMS: 10}) {
		t.Fatal("first enqueue refused")
	}
	if tm.enqueue(thumbJob{eventID: 1, lens: "l", atMS: 10}) {
		t.Fatal("duplicate event enqueued twice")
	}
	for i := int64(2); i <= thumbQueueMax+5; i++ {
		tm.enqueue(thumbJob{eventID: i, lens: "l", atMS: 10})
	}
	tm.mu.Lock()
	n := len(tm.queue)
	tm.mu.Unlock()
	if n != thumbQueueMax {
		t.Fatalf("queue length = %d, want cap %d", n, thumbQueueMax)
	}
	job, ok := tm.pop()
	if !ok || job.eventID != 1 {
		t.Fatalf("pop = %+v, %v", job, ok)
	}
	tm.forget(1)
	if !tm.enqueue(thumbJob{eventID: 1, lens: "l", atMS: 10}) {
		t.Fatal("forgotten id should enqueue once the queue has room")
	}
}
