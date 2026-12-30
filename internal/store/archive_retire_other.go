//go:build !linux

package store

import (
	"errors"
	"os"
)

func renameArchiveEntry(*os.Root, string, string) error {
	return errors.New("store: safe archive retirement requires Linux renameat2")
}
