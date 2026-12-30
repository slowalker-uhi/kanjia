//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func openArchiveRead(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
}

func archiveMountID(fd int, path string, flags int) (uint64, error) {
	var st unix.Statx_t
	if err := unix.Statx(fd, path, flags, unix.STATX_MNT_ID, &st); err != nil {
		return 0, err
	}
	if st.Mask&unix.STATX_MNT_ID == 0 {
		return 0, errors.New("archive: kernel does not report mount ID")
	}
	return st.Mnt_id, nil
}

func archivePathMount(path string) (uint64, error) {
	return archiveMountID(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW)
}

func archiveFileMount(f *os.File) (uint64, error) {
	return archiveMountID(int(f.Fd()), "", unix.AT_EMPTY_PATH)
}

// Only the mount ID of the open directory can disambiguate stacked mounts.
// Persist the bind root as well: source and mount point alone can match two
// different subdirectories of the same volume across a container restart.
func archiveMount(dir *os.File, real string) (storageID, uint64, string, error) {
	mount, err := archiveFileMount(dir)
	if err != nil {
		return storageID{}, 0, "", err
	}
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return storageID{}, 0, "", err
	}
	id, root, err := archiveMountInfo(string(data), real, mount)
	return id, mount, "archive-bind-root:" + root, err
}

func archiveMountInfo(data, real string, mount uint64) (storageID, string, error) {
	prefix := strconv.FormatUint(mount, 10) + " "
	for _, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(line, prefix) {
			if id, ok := parseMountInfo(line, real); ok {
				return id, unescapeMountInfo(strings.Fields(line)[3]), nil
			}
		}
	}
	return storageID{}, "", fmt.Errorf("archive: mount %d no longer covers archive root", mount)
}

func publishArchiveTemp(dir *os.Root, tmp, dest string) error {
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	fd := int(f.Fd())
	err = unix.Renameat2(fd, tmp, fd, dest, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EOPNOTSUPP) {
		return dir.Link(tmp, dest)
	}
	return err
}
