package runtime

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/config"
	"kanjia/internal/version"
)

func noteRuntime(dir string) *Runtime {
	return &Runtime{
		cfg: config.Config{DataDir: dir},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// A planned stop must be explainable by the next process, not left to a restart
// counter (KJ-R20-001).
func TestPlannedRestartIsVisibleToTheNextRun(t *testing.T) {
	dir := t.TempDir()
	before := time.Now()

	noteRuntime(dir).writePlannedRestart("scheduled refresh")

	next := noteRuntime(dir)
	next.loadRestartNote()
	reason, at, gap, ver, known := next.LastRestart()
	if !known {
		t.Fatal("the next run did not see the planned restart")
	}
	if reason != "scheduled refresh" {
		t.Fatalf("reason = %q, want %q", reason, "scheduled refresh")
	}
	if at.Before(before.Add(-time.Second)) || at.After(time.Now().Add(time.Second)) {
		t.Fatalf("at = %v, want a moment around %v", at, before)
	}
	if gap < 0 {
		t.Fatalf("gap = %v, want a non-negative gap", gap)
	}
	if ver != version.Get().Version {
		t.Fatalf("version = %q, want %q", ver, version.Get().Version)
	}
}

// No note means the previous stop was not this code path: a crash, an upgrade
// or a host restart. That must read as unknown, not as "planned".
func TestMissingNoteMeansAnUnexplainedStop(t *testing.T) {
	dir := t.TempDir()
	r := noteRuntime(dir)
	r.loadRestartNote()
	if _, _, _, _, known := r.LastRestart(); known {
		t.Fatal("an absent note must not be reported as a planned restart")
	}
}

// A half-written or corrupted note is not evidence of a planned stop either.
func TestCorruptNoteIsNotAPlannedStop(t *testing.T) {
	dir := t.TempDir()
	path := restartNotePath(dir)
	if path == "" {
		t.Fatal("restartNotePath returned an empty path for a data dir")
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := noteRuntime(dir)
	r.loadRestartNote()
	if _, _, _, _, known := r.LastRestart(); known {
		t.Fatal("a corrupt note must not be reported as a planned restart")
	}
}

// The gap is how long the process was away, measured once at startup. Asking
// again later must not turn it into "how long ago the restart happened" — that
// number grows forever and is what the lab first showed (KJ-R21-002).
func TestRestartGapDoesNotGrowWhileRunning(t *testing.T) {
	dir := t.TempDir()
	note := restartNote{Reason: "scheduled refresh", AtMS: time.Now().Add(-4 * time.Second).UnixMilli()}
	b, err := json.Marshal(note)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(restartNotePath(dir), b, 0o600); err != nil {
		t.Fatal(err)
	}

	r := noteRuntime(dir)
	r.loadRestartNote()
	_, _, first, _, known := r.LastRestart()
	if !known {
		t.Fatal("the note was not loaded")
	}
	if first < 3*time.Second || first > 10*time.Second {
		t.Fatalf("gap = %v, want about four seconds", first)
	}

	time.Sleep(1200 * time.Millisecond)
	_, _, later, _, _ := r.LastRestart()
	if later != first {
		t.Fatalf("gap grew from %v to %v; it must be measured once", first, later)
	}
}

// The note lives inside the data directory and is replaced, never appended.
func TestRestartNoteIsBoundedAndReplaced(t *testing.T) {
	dir := t.TempDir()
	first := noteRuntime(dir)
	first.writePlannedRestart("scheduled refresh")
	second := noteRuntime(dir)
	second.writePlannedRestart("backup restore")

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != restartNoteFile {
		t.Fatalf("data dir holds %d entries, want only %q", len(entries), restartNoteFile)
	}
	info, err := os.Stat(filepath.Join(dir, restartNoteFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 512 {
		t.Fatalf("note is %d bytes, want a small bounded file", info.Size())
	}

	third := noteRuntime(dir)
	third.loadRestartNote()
	if reason, _, _, _, _ := third.LastRestart(); reason != "backup restore" {
		t.Fatalf("reason = %q, want the newest note", reason)
	}
}
