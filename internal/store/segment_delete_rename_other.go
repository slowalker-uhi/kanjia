//go:build !linux

package store

import (
	"errors"
	"os"
)

// renameNoReplace is the portable fallback: it refuses when the destination
// exists, then renames. Windows os.Rename already fails on an existing target;
// the Lstat check covers the race the platform does not close for us.
func renameNoReplace(old, new string) error {
	if _, err := os.Lstat(new); err == nil {
		return ErrSegmentQuarantineExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(old, new); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrSegmentQuarantineExists
		}
		return err
	}
	return nil
}
