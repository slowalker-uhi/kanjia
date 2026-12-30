//go:build linux

package store

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameArchiveEntry(parent *os.Root, old, new string) error {
	d, err := parent.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	fd := int(d.Fd())
	return unix.Renameat2(fd, old, fd, new, unix.RENAME_NOREPLACE)
}
