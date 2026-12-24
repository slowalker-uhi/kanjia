package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Round 65 (KJ-R65-001, KJ-R65-002): the delete journal is only trusted when
// the paths it names live under a configured recording root, every component
// below that root is a real directory (no symlink swap) and the file identity
// (device + inode) is complete. Anything else is kept for a human instead of
// being unlinked.
var (
	ErrSegmentRootsUnknown     = errors.New("segment delete refused: recording roots are not configured")
	ErrSegmentUnsafePath       = errors.New("segment delete refused: path is outside the trusted recording roots")
	ErrSegmentQuarantineExists = errors.New("segment delete refused: quarantine target already exists")
	ErrSegmentIdentityChanged  = errors.New("segment delete refused: file identity changed")
)

// segmentDeleteMeta is the complete index row kept in the journal so a restore
// after a late event recreates the original metadata, not a stripped row.
type segmentDeleteMeta struct {
	Keyframes string `json:"keyframes"`
	Bytes     int64  `json:"bytes"`
	Codec     string `json:"codec"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	CreatedAt int64  `json:"created_at"`
	Error     string `json:"error"`
}

func encodeSegmentDeleteMeta(seg Segment) string {
	keys, _ := json.Marshal(seg.Keyframes)
	m := segmentDeleteMeta{Keyframes: string(keys), Bytes: seg.Bytes, Codec: seg.Codec,
		Width: seg.Width, Height: seg.Height, CreatedAt: seg.CreatedAt, Error: seg.Error}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

func decodeSegmentDeleteMeta(raw string) (segmentDeleteMeta, bool) {
	var m segmentDeleteMeta
	if strings.TrimSpace(raw) == "" {
		return m, false
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return m, false
	}
	return m, true
}

// SetSegmentRoots registers the only directories a segment delete or recovery
// may touch. Callers pass the configured recordings/archive roots at startup.
func (s *Store) SetSegmentRoots(roots []string) {
	clean := make([]string, 0, len(roots))
	for _, r := range roots {
		if r == "" {
			continue
		}
		if abs, err := filepath.Abs(r); err == nil {
			r = abs
		}
		clean = append(clean, filepath.Clean(r))
	}
	s.segRootsMu.Lock()
	s.segRoots = clean
	s.segRootsMu.Unlock()
}

func (s *Store) segmentRoots() []string {
	s.segRootsMu.RLock()
	defer s.segRootsMu.RUnlock()
	out := make([]string, len(s.segRoots))
	copy(out, s.segRoots)
	return out
}

// verifySegmentPath proves p is a regular-looking path strictly inside one of
// the trusted roots and that no component between the root and its parent is a
// symlink. Lexical prefix alone is not enough: a swapped parent directory
// would redirect the unlink somewhere else.
func verifySegmentPath(p string, roots []string) error {
	if len(roots) == 0 {
		return ErrSegmentRootsUnknown
	}
	if !filepath.IsAbs(p) {
		return fmt.Errorf("%w: path is not absolute", ErrSegmentUnsafePath)
	}
	clean := filepath.Clean(p)
	matched := ""
	for _, r := range roots {
		r = filepath.Clean(r)
		if clean == r || strings.HasPrefix(clean, r+string(filepath.Separator)) {
			matched = r
			break
		}
	}
	if matched == "" || clean == matched {
		return fmt.Errorf("%w: %s", ErrSegmentUnsafePath, filepath.Base(clean))
	}
	rst, err := os.Lstat(matched)
	if err != nil || rst.Mode()&os.ModeSymlink != 0 || !rst.IsDir() {
		return fmt.Errorf("%w: recording root is not a directory", ErrSegmentUnsafePath)
	}
	rel, err := filepath.Rel(matched, filepath.Dir(clean))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%w: parent escapes the recording root", ErrSegmentUnsafePath)
	}
	if rel == "." {
		return nil
	}
	cur := matched
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		st, serr := os.Lstat(cur)
		if serr != nil {
			return fmt.Errorf("%w: parent directory unavailable", ErrSegmentUnsafePath)
		}
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			return fmt.Errorf("%w: parent directory is a symlink or not a directory", ErrSegmentUnsafePath)
		}
	}
	return nil
}

// segmentFileIdentity checks a path is a regular file and returns its dev/ino.
func segmentFileIdentity(path string) (dev, ino uint64, exists bool, err error) {
	st, serr := os.Lstat(path)
	if serr != nil {
		if errors.Is(serr, os.ErrNotExist) {
			return 0, 0, false, nil
		}
		return 0, 0, false, serr
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return 0, 0, false, fmt.Errorf("%w: not a regular file", ErrSegmentIdentityChanged)
	}
	d, dok := fileDev(st)
	i, iok := fileIno(st)
	if !dok || !iok || i == 0 {
		return 0, 0, false, fmt.Errorf("%w: file has no device/inode identity", ErrSegmentIdentityChanged)
	}
	return d, i, true, nil
}
