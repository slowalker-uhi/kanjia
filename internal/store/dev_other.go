//go:build !linux

package store

import "os"

// fileDev is only meaningful on Linux; other platforms cannot prove the
// filesystem identity, so the caller treats it as unknown and refuses unlink.
func fileDev(fi os.FileInfo) (uint64, bool) {
	return 0, false
}

// fileIno is Linux-only for the same reason as fileDev: without a proven file
// identity the delete/restore path refuses to touch the file.
func fileIno(fi os.FileInfo) (uint64, bool) {
	return 0, false
}
