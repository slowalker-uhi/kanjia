package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// recordingVolume is the persisted identity of the filesystem the recorder
// writes to: device id + mount point. It is recorded on first successful
// observation and compared on every capacity tick (KJ-R63-005). A cold start
// after a remount/swap is therefore detected too, not only a change while the
// process is already running.
type recordingVolume struct {
	Dev   uint64 `json:"dev"`
	Mount string `json:"mount"`
}

func (r *Runtime) volumeStatePath() string {
	return filepath.Join(r.cfg.DataDir, "data", "recording_volume.json")
}

func (r *Runtime) loadExpectedVolume() (recordingVolume, bool) {
	var v recordingVolume
	raw, err := os.ReadFile(r.volumeStatePath())
	if err != nil {
		return v, false
	}
	if json.Unmarshal(raw, &v) != nil || v.Dev == 0 || v.Mount == "" {
		return recordingVolume{}, false
	}
	return v, true
}

func (r *Runtime) saveExpectedVolume(v recordingVolume) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	tmp := r.volumeStatePath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, r.volumeStatePath())
}
