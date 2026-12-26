package runtime

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kanjia/internal/store"
)

// syncLogBuffer captures slog output written from runtime goroutines.
type syncLogBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *syncLogBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *syncLogBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Round 73 (KJ-R73-003): when a sweep starts, interrupted rows are selected
// before the older legacy rows with no clip attempt.
func TestBackfillClipsDrainsInterruptedBeforeLegacyRows(t *testing.T) {
	root := t.TempDir()
	rt, st := reconcileRuntime(t, root)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	start := now - int64(30*time.Minute/time.Millisecond)

	// Two legacy rows with no clip attempted, inserted first (lower ids).
	for i := 0; i < 2; i++ {
		seedEvent(t, st, "cam7#1", start+int64(i)*1000, start+int64(i)*1000+3000)
	}
	// Two rows interrupted by a restart, inserted later (higher ids), with a
	// readable segment covering their windows.
	lens := "cam7#2"
	segPath := filepath.Join(root, "cam7", "2", "20261201", "120000.mp4")
	if err := os.MkdirAll(filepath.Dir(segPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(segPath, []byte("synthetic-segment"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := st.InsertSegment(ctx, store.Segment{
		LensID: lens, Path: segPath, StartMS: start - 5000, EndMS: start + 60000, Closed: true,
	}); err != nil {
		t.Fatalf("segment: %v", err)
	}
	for i := 0; i < 2; i++ {
		id := seedEvent(t, st, lens, start+int64(i)*5000, start+int64(i)*5000+3000)
		if err := st.SetEventClipStatus(ctx, id, "recoverable", "restart"); err != nil {
			t.Fatalf("recoverable: %v", err)
		}
	}

	// A 2-row dry pass must pick the interrupted rows, not the older legacy ids.
	rep, err := rt.BackfillClips(ctx, 2, true)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if rep.Interrupted != 2 || rep.Candidates != 2 || rep.Recoverable != 2 || rep.Unavailable != 0 {
		t.Fatalf("report = %+v, want the two interrupted rows recoverable", rep)
	}
	// A larger pass sees interrupted first, then the generic legacy rows.
	rep, err = rt.BackfillClips(ctx, 4, true)
	if err != nil {
		t.Fatalf("backfill all: %v", err)
	}
	if rep.Interrupted != 2 || rep.Candidates != 4 || rep.Recoverable != 2 || rep.Unavailable != 2 {
		t.Fatalf("report = %+v, want 2 interrupted + 2 legacy", rep)
	}
}

// Round 73 (KJ-R73-003): the generic query has no clip_error filter, so a
// pass that starts with interrupted rows must not scan one of them twice.
func TestBackfillClipsDoesNotScanInterruptedRowTwice(t *testing.T) {
	rt, st := reconcileRuntime(t, t.TempDir())
	ctx := context.Background()
	now := time.Now().UnixMilli()
	start := now - int64(30*time.Minute/time.Millisecond)
	// The interrupted row has the lowest id, so the unfiltered generic query
	// would return it again after the interrupted-first phase picked it.
	first := seedEvent(t, st, "cam8#1", start, start+3000)
	if err := st.SetEventClipStatus(ctx, first, "recoverable", "restart"); err != nil {
		t.Fatal(err)
	}
	seedEvent(t, st, "cam8#1", start+10000, start+13000)
	rep, err := rt.BackfillClips(ctx, 10, true)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if rep.Interrupted != 1 || rep.Candidates != 2 || rep.Scanned != 2 {
		t.Fatalf("report = %+v, want 1 interrupted + 1 legacy scanned once each", rep)
	}
}

// Round 73 (KJ-R73-003): an interrupted-first pass does not advance the
// generic cursor; the next pass walks the legacy rows from the start.
func TestBackfillInterruptedPassKeepsGenericCursor(t *testing.T) {
	rt, st := reconcileRuntime(t, t.TempDir())
	ctx := context.Background()
	rt.ctx = context.Background()
	rt.clips = newClipManager(rt)
	t.Cleanup(rt.clips.close)
	now := time.Now().UnixMilli()
	start := now - int64(30*time.Minute/time.Millisecond)
	for i := 0; i < 2; i++ {
		seedEvent(t, st, "cam4#1", start+int64(i)*1000, start+int64(i)*1000+3000)
	}
	for i := 0; i < 2; i++ {
		id := seedEvent(t, st, "cam4#2", start+int64(i)*5000, start+int64(i)*5000+3000)
		if err := st.SetEventClipStatus(ctx, id, "recoverable", "shutdown"); err != nil {
			t.Fatalf("recoverable: %v", err)
		}
	}
	rep, err := rt.BackfillClips(ctx, 2, false)
	if err != nil {
		t.Fatalf("pass 1: %v", err)
	}
	if rep.Interrupted != 2 || rep.Unavailable != 2 {
		t.Fatalf("pass 1 = %+v", rep)
	}
	rt.clips.mu.Lock()
	cur := rt.clips.backfillCursor
	rt.clips.mu.Unlock()
	if cur != 0 {
		t.Fatalf("interrupted pass advanced the generic cursor to %d", cur)
	}

	// The next pass has no interrupted rows left and walks the legacy rows.
	rep, err = rt.BackfillClips(ctx, 2, false)
	if err != nil {
		t.Fatalf("pass 2: %v", err)
	}
	if rep.Interrupted != 0 || rep.Unavailable != 2 {
		t.Fatalf("pass 2 = %+v", rep)
	}
	rt.clips.mu.Lock()
	cur = rt.clips.backfillCursor
	rt.clips.mu.Unlock()
	if cur == 0 {
		t.Fatalf("generic pass did not advance the cursor")
	}
}

// Round 73 (KJ-R73-003): the startup drain pages through more than one batch
// of interrupted rows and logs the pass counts.
func TestStartupClipDrainPagesThroughInterruptedBacklog(t *testing.T) {
	rt, st := reconcileRuntime(t, t.TempDir())
	rt.ctx = context.Background()
	buf := &syncLogBuffer{}
	rt.log = slog.New(slog.NewTextHandler(buf, nil))
	rt.clips = newClipManager(rt)
	t.Cleanup(rt.clips.close)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	start := now - int64(30*time.Minute/time.Millisecond)
	total := clipBackfillStartupLimit + 5
	for i := 0; i < total; i++ {
		id := seedEvent(t, st, "cam3#1", start+int64(i)*100, start+int64(i)*100+50)
		if err := st.SetEventClipStatus(ctx, id, "recoverable", "restart"); err != nil {
			t.Fatalf("recoverable: %v", err)
		}
	}
	rt.wg.Add(1)
	rt.startupClipDrainWithin(0)

	left, err := st.EventsClipCandidates(ctx, store.ClipQuery{
		BeforeMS: time.Now().Add(time.Minute).UnixMilli(), Limit: 10, ClipErrors: store.ClipInterruptedErrors,
	})
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	if len(left) != 0 {
		t.Fatalf("%d interrupted candidates left after the startup drain", len(left))
	}
	logs := buf.String()
	if !strings.Contains(logs, "clip startup drain") || !strings.Contains(logs, "passes=2") {
		t.Fatalf("startup drain log missing passes=2: %s", logs)
	}
	if !strings.Contains(logs, "clip backfill") || !strings.Contains(logs, "scanned=200") {
		t.Fatalf("backfill log missing scanned fields: %s", logs)
	}
}

// Round 73 (KJ-R73-003): the hourly pass is bounded by the hourly limit and
// logs a pass that scanned rows even when it made no clip.
func TestBackfillRecentUsesHourlyLimitAndLogsScannedPass(t *testing.T) {
	rt, st := reconcileRuntime(t, t.TempDir())
	buf := &syncLogBuffer{}
	rt.log = slog.New(slog.NewTextHandler(buf, nil))
	ctx := context.Background()
	now := time.Now().UnixMilli()
	start := now - int64(30*time.Minute/time.Millisecond)
	total := clipBackfillHourlyLimit + 5
	for i := 0; i < total; i++ {
		seedEvent(t, st, "cam5#1", start+int64(i)*100, start+int64(i)*100+50)
	}
	rt.backfillRecent(ctx)

	left, err := st.EventsClipCandidates(ctx, store.ClipQuery{BeforeMS: time.Now().Add(time.Minute).UnixMilli(), Limit: 100})
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	if len(left) != 5 {
		t.Fatalf("candidates left = %d, want 5 (hourly limit %d); logs: %s", len(left), clipBackfillHourlyLimit, buf.String())
	}
	logs := buf.String()
	if !strings.Contains(logs, "clip backfill") || !strings.Contains(logs, "scanned=30") {
		t.Fatalf("backfill log missing scanned=30: %s", logs)
	}
}
