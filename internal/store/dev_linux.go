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

// fileIno returns the inode number of a stat result. Together with the device
// id it identifies one file across renames, so recovery can prove the file it
// is about to restore or unlink is the one the journal recorded (KJ-R64-001).
func fileIno(fi os.FileInfo) (uint64, bool) {
	if fi == nil {
		return 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Ino), true
}
