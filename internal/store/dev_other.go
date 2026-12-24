//go:build !linux

package store

import "os"

// fileDev is only meaningful on Linux; other platforms cannot prove the
// filesystem identity, so the caller treats it as unknown and refuses unlink.
func fileDev(fi os.FileInfo) (uint64, bool) {
	return 0, false
}
