package runtime

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/decode"
	"kanjia/internal/store"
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

func newThumbRepairRuntime(t *testing.T) (*Runtime, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := config.Default()
	cfg.DataDir = dir
	cfg.Storage.RecordingsDir = filepath.Join(dir, "recordings")
	if err := os.MkdirAll(filepath.Join(cfg.Storage.RecordingsDir, "cam"), 0o755); err != nil {
		t.Fatalf("mkdir recordings: %v", err)
	}
	segPath := filepath.Join(cfg.Storage.RecordingsDir, "cam", "seg-0.mp4")
	if err := os.WriteFile(segPath, []byte("fake-segment"), 0o644); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	if _, err := st.InsertSegment(context.Background(), store.Segment{
		LensID: "cam#1", Path: segPath, StartMS: 0, EndMS: 100000,
		Bytes: 12, Codec: "h264", Width: 64, Height: 48, Closed: true,
	}); err != nil {
		t.Fatalf("insert segment: %v", err)
	}
	r := &Runtime{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil)), st: st}
	// No loop goroutine: these tests only inspect the claim/enqueue/rollback
	// contract, never the ffmpeg backfill itself.
	r.thumbs = &thumbManager{
		rt: r, ids: map[int64]bool{}, wake: make(chan struct{}, 1),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	t.Cleanup(func() { close(r.thumbs.stop); close(r.thumbs.done) })
	return r, st
}

// KJ-R52: one explicit repair request moves only a terminal snapshot to
// pending, bumps the attempt, enforces the per-event cooldown, and answers
// ready/pending rows idempotently without rewriting them.
func TestRequestThumbRepairClaimCooldownAndIdempotency(t *testing.T) {
	r, st := newThumbRepairRuntime(t)
	ctx := context.Background()
	id, err := st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbState: ThumbUnavailable, ThumbError: ThumbErrSourceExpired, ThumbAttempt: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.RequestThumbRepair(ctx, id)
	if err != nil || !res.Accepted || res.ThumbState != ThumbPending || res.ThumbAttempt != 3 || res.RequestedAtMS <= 0 {
		t.Fatalf("repair = %+v, %v; want accepted pending attempt 3", res, err)
	}
	ev, _ := st.GetEvent(ctx, id)
	if ev.ThumbState != ThumbPending || ev.ThumbAttempt != 3 || ev.ThumbRequestedMS != res.RequestedAtMS {
		t.Fatalf("pending row = %+v", ev)
	}
	// A second click while the row is pending is answered idempotently and
	// does not queue another task.
	res2, err := r.RequestThumbRepair(ctx, id)
	if err != nil || res2.Accepted || res2.Reason != "already_pending" {
		t.Fatalf("pending repeat = %+v, %v; want already_pending", res2, err)
	}
	ev, _ = st.GetEvent(ctx, id)
	if ev.ThumbAttempt != 3 || ev.ThumbState != ThumbPending {
		t.Fatalf("idempotent request changed row: %+v", ev)
	}
	// A terminal row whose last request is inside the cooldown is rate limited
	// without mutating the row.
	coolID, _ := st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", StartMS: 7000, EndMS: 8000,
		ThumbState: ThumbUnavailable, ThumbError: ThumbErrFileMissing, ThumbAttempt: 4,
		ThumbRequestedMS: time.Now().UnixMilli() - 500,
	})
	res2b, err := r.RequestThumbRepair(ctx, coolID)
	if !errors.Is(err, ErrThumbRateLimited) || res2b.Accepted || res2b.Reason != "rate_limited" || res2b.RetryAfterMS <= 0 {
		t.Fatalf("cooldown = %+v, %v; want rate limited", res2b, err)
	}
	evCool, _ := st.GetEvent(ctx, coolID)
	if evCool.ThumbState != ThumbUnavailable || evCool.ThumbAttempt != 4 {
		t.Fatalf("rate limited request changed row: %+v", evCool)
	}
	// Ready row is never rewritten or queued.
	validJPEG, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "thumbverify", "valid_640x360.jpg"))
	readyID, _ := st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "person", StartMS: 3000, EndMS: 4000,
		ThumbState: ThumbReady, ThumbPath: validJPEG, ThumbAttempt: 4,
	})
	res3, err := r.RequestThumbRepair(ctx, readyID)
	if err != nil || res3.Accepted || res3.Reason != "already_ready" || res3.ThumbAttempt != 4 {
		t.Fatalf("ready = %+v, %v; want already_ready", res3, err)
	}
	ev, _ = st.GetEvent(ctx, readyID)
	if ev.ThumbState != ThumbReady || ev.ThumbPath != validJPEG || ev.ThumbAttempt != 4 {
		t.Fatalf("ready row rewritten: %+v", ev)
	}
	// Pending row is also idempotent (no second job).
	pendingID, _ := st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "pet", StartMS: 5000, EndMS: 6000,
		ThumbState: ThumbPending, ThumbError: ThumbErrNoRGBFrame, ThumbAttempt: 1,
	})
	res4, err := r.RequestThumbRepair(ctx, pendingID)
	if err != nil || res4.Accepted || res4.Reason != "already_pending" || res4.ThumbAttempt != 1 {
		t.Fatalf("pending = %+v, %v; want already_pending", res4, err)
	}
	if _, err := r.RequestThumbRepair(ctx, 987654); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing event err = %v, want ErrNotFound", err)
	}
}

// KJ-R52: a full queue refuses the request and rolls the event back to its
// original terminal state instead of claiming the source expired.
func TestRequestThumbRepairQueueFullRollsBack(t *testing.T) {
	r, st := newThumbRepairRuntime(t)
	ctx := context.Background()
	// Fill the queue with other events.
	for i := int64(1); i <= int64(thumbQueueMax); i++ {
		if ok, why := r.thumbs.enqueueJob(thumbJob{eventID: 1000 + i, lens: "l", atMS: 1}); !ok {
			t.Fatalf("prefill %d: %q", i, why)
		}
	}
	id, _ := st.InsertEvent(ctx, store.Event{
		LensID: "cam#1", Type: "motion", StartMS: 1000, EndMS: 2000,
		ThumbState: ThumbUnavailable, ThumbError: ThumbErrFileMissing, ThumbAttempt: 5,
	})
	res, err := r.RequestThumbRepair(ctx, id)
	if !errors.Is(err, ErrThumbQueueFull) || res.Accepted || res.Reason != "queue_full" || res.RetryAfterMS <= 0 {
		t.Fatalf("queue full = %+v, %v", res, err)
	}
	ev, _ := st.GetEvent(ctx, id)
	if ev.ThumbState != ThumbUnavailable || ev.ThumbError != ThumbErrFileMissing || ev.ThumbRequestedMS != 0 {
		t.Fatalf("queue full did not roll back: %+v", ev)
	}
	if ev.ThumbAttempt != 6 {
		t.Fatalf("attempt = %d, want monotonic 6 after rollback", ev.ThumbAttempt)
	}
	r.thumbs.mu.Lock()
	queued := r.thumbs.ids[id]
	r.thumbs.mu.Unlock()
	if queued {
		t.Fatalf("refused event id was left in the dedupe set")
	}
}
