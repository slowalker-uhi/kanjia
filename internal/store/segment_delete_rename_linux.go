//go:build linux

package store

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// renameNoReplace moves old to new only when new does not exist. It uses
// renameat2(RENAME_NOREPLACE) so an existing quarantine file can never be
// overwritten (KJ-R65-001).
func renameNoReplace(old, new string) error {
	err := unix.Renameat2(unix.AT_FDCWD, old, unix.AT_FDCWD, new, unix.RENAME_NOREPLACE)
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.EEXIST) {
		return ErrSegmentQuarantineExists
	}
	if errors.Is(err, syscall.ENOENT) {
		return os.ErrNotExist
	}
	return err
}
