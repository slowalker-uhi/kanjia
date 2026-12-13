package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"kanjia/internal/version"
)

// A planned restart is invisible from the outside. The token refresh path exits
// the process on purpose (re-initialising the MIoT library in place segfaults),
// Docker's `unless-stopped` starts it again, and what the operator sees is a
// restart counter going up with no explanation — indistinguishable from a crash.
//
// The note below is written before the process leaves and read again on startup,
// so the next run can say "this restart was planned, for this reason, at this
// time, and the gap was this long" instead of leaving the question open. It is a
// single small JSON file: bounded, overwritten every time, never a log.
const restartNoteFile = "last-restart.json"

type restartNote struct {
	Reason  string `json:"reason"`
	AtMS    int64  `json:"at_ms"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

func restartNotePath(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, restartNoteFile)
}

// writePlannedRestart records why the process is about to exit. A failure to
// write is logged and does not block the exit: the restart is still the right
// thing to do, it just becomes unexplained again.
func (r *Runtime) writePlannedRestart(reason string) {
	path := restartNotePath(r.cfg.DataDir)
	if path == "" {
		return
	}
	info := version.Get()
	note := restartNote{
		Reason:  reason,
		AtMS:    time.Now().UnixMilli(),
		Version: info.Version,
		Commit:  info.Commit,
	}
	b, err := json.Marshal(note)
	if err != nil {
		r.log.Warn("could not encode the restart note", "err", err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		r.log.Warn("could not write the restart note", "path", tmp, "err", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		r.log.Warn("could not publish the restart note", "path", path, "err", err)
		_ = os.Remove(tmp)
	}
}

// loadRestartNote reads the note left by the previous run, if any. It is called
// once at startup; a corrupt or absent note means "unknown", which is what the
// API reports rather than guessing.
func (r *Runtime) loadRestartNote() {
	path := restartNotePath(r.cfg.DataDir)
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var note restartNote
	if err := json.Unmarshal(b, &note); err != nil {
		r.log.Warn("restart note is unreadable, the previous stop is unexplained",
			"path", path, "err", err)
		return
	}
	if note.AtMS <= 0 || note.Reason == "" {
		return
	}
	// The gap is measured once, here, and stored. Recomputing it on every API
	// call would make the reported downtime grow forever while the process keeps
	// running — the number is "how long we were away", not "how long ago".
	gap := time.Since(time.UnixMilli(note.AtMS))
	if gap < 0 {
		gap = 0
	}
	r.mu.Lock()
	r.lastRestart = note
	r.lastRestartGap = gap
	r.lastRestartKnown = true
	r.mu.Unlock()

	r.log.Info("previous stop was planned",
		"reason", note.Reason,
		"at", time.UnixMilli(note.AtMS).Format(time.RFC3339),
		"gap_s", int64(gap.Seconds()),
		"version", note.Version,
		"commit", note.Commit)
}

// LastRestart reports the previous planned stop and how long the process was
// away. `known` is false when there is no note, which means the previous stop
// was not planned by this code path — a crash, an upgrade or a host restart.
func (r *Runtime) LastRestart() (reason string, at time.Time, gap time.Duration, versionStr string, known bool) {
	r.mu.Lock()
	note, ok, gap := r.lastRestart, r.lastRestartKnown, r.lastRestartGap
	r.mu.Unlock()
	if !ok {
		return "", time.Time{}, 0, "", false
	}
	at = time.UnixMilli(note.AtMS)
	return note.Reason, at, gap, note.Version, true
}
