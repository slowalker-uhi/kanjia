//go:build linux

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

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

// diskMount returns the mount point of the filesystem holding path, taken
// from /proc/self/mountinfo (longest matching mount point). The capacity gate
// persists this together with the device id so a remount of the same device
// at a different path is also detected (KJ-R63-005).
func diskMount(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return "", false
	}
	best := ""
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		mp := unescapeMount(fields[4])
		if mp == "/" {
			if best == "" {
				best = mp
			}
			continue
		}
		if abs == mp || strings.HasPrefix(abs, mp+"/") {
			if len(mp) > len(best) {
				best = mp
			}
		}
	}
	if best == "" {
		return "", false
	}
	return best, true
}

func unescapeMount(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}
