//go:build linux

package runtime

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// ExtraFiles are mapped to child descriptors starting at 3. Unlike pipe:N,
// procfs lets FFmpeg seek in MP4 files and reopen later concat entries.
func recordingInput(f *os.File, inputs *[]*os.File) string {
	fd := 3 + len(*inputs)
	*inputs = append(*inputs, f)
	return "/proc/self/fd/" + strconv.Itoa(fd)
}

// exportFdBudget keeps descriptor headroom for exec pipes, descriptor
// remapping, recording and SQLite. Counts are unsigned so a large segment count
// can never wrap past the limit.
func exportFdBudget(open, n int, limit uint64) error {
	if open < 0 || n < 0 {
		return unix.EINVAL
	}
	if uint64(open)+uint64(n)+64 > limit {
		return unix.EMFILE
	}
	return nil
}

func exportFileBudget(n int) error {
	var lim unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &lim); err != nil {
		return err
	}
	open, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return err
	}
	return exportFdBudget(len(open), n, lim.Cur)
}
