//go:build linux

package runtime

import "syscall"

// diskFree returns free and total bytes of the filesystem holding path.
func diskFree(path string) (free, total uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	return st.Bavail * uint64(st.Bsize), st.Blocks * uint64(st.Bsize)
}

// diskDevice returns the device id of the filesystem holding path. The capacity
// safety gate records it once and pauses recording when it changes, so a
// silently remounted or swapped volume is not mistaken for the recordings disk.
func diskDevice(path string) (uint64, bool) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, false
	}
	return uint64(st.Dev), true
}
