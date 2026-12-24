package runtime

import (
	"encoding/json"
	"errors"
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

// volumeState separates "no baseline yet" from "baseline exists but cannot be
// trusted". Only a genuinely missing file may adopt the current volume: a
// corrupt or unreadable state file used to fall into the same branch and bless
// whatever disk happened to be mounted (KJ-R64-004).
type volumeState int

const (
	volumeMissing volumeState = iota
	volumeOK
	volumeCorrupt
	volumeUnreadable
)

func (s volumeState) String() string {
	switch s {
	case volumeMissing:
		return "missing"
	case volumeOK:
		return "ok"
	case volumeCorrupt:
		return "corrupt"
	default:
		return "unreadable"
	}
}

func (r *Runtime) volumeStatePath() string {
	if r.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(r.cfg.DataDir, "data", "recording_volume.json")
}

// loadExpectedVolume returns the persisted volume identity and how trustworthy
// the state is. An unreadable or corrupt state must fail closed: the caller
// pauses recording instead of adopting the current mount.
func (r *Runtime) loadExpectedVolume() (recordingVolume, volumeState) {
	var v recordingVolume
	path := r.volumeStatePath()
	if path == "" {
		// No data directory configured (tests, dry runs): there is nothing
		// persisted to compare against, and no file may be created.
		return v, volumeMissing
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return v, volumeMissing
		}
		return v, volumeUnreadable
	}
	if json.Unmarshal(raw, &v) != nil || v.Dev == 0 || v.Mount == "" {
		return recordingVolume{}, volumeCorrupt
	}
	return v, volumeOK
}

// saveExpectedVolume writes the identity atomically (temp file + fsync +
// rename + directory fsync) and reports failure. A silent failure used to leave
// the guard without a baseline while the process carried on (KJ-R64-004).
func (r *Runtime) saveExpectedVolume(v recordingVolume) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	path := r.volumeStatePath()
	if path == "" {
		return errors.New("data dir not configured")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if d, derr := os.Open(filepath.Dir(path)); derr == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// volumeStateReason turns a non-OK state into a user-facing explanation.
func volumeStateReason(s volumeState) string {
	switch s {
	case volumeCorrupt:
		return "录像卷身份状态文件已损坏，无法确认当前磁盘是不是原来的录像卷"
	case volumeUnreadable:
		return "录像卷身份状态文件无法读取，无法确认当前磁盘是不是原来的录像卷"
	case volumeMissing:
		return "尚未记录录像卷身份"
	default:
		return ""
	}
}
