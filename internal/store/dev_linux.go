//go:build linux

package store

import (
	"os"
	"syscall"
)

// fileDev returns the filesystem device id of a stat result. Used to prove a
// segment file is still on the same filesystem as its directory before unlink.
func fileDev(fi os.FileInfo) (uint64, bool) {
	if fi == nil {
		return 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true
}
