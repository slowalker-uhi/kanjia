//go:build !linux

package runtime

import "os"

// Only non-destructive copies are available without Linux mount IDs. The
// portable path still pins and compares the root and both regular files.
func openArchiveRead(path string) (*os.File, error) { return os.Open(path) }
func archiveFileMount(*os.File) (uint64, error)     { return 0, nil }
func archivePathMount(string) (uint64, error)       { return 0, nil }
func archiveMount(*os.File, string) (storageID, uint64, string, error) {
	return storageID{}, 0, "", nil
}

func publishArchiveTemp(dir *os.Root, tmp, dest string) error {
	return dir.Link(tmp, dest)
}
