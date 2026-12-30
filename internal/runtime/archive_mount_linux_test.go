//go:build linux

package runtime

import "testing"

func TestArchiveMountUsesOpenHandle(t *testing.T) {
	data := `41 1 8:1 /before /archive rw - ext4 /dev/fixture rw
42 1 8:1 /after /archive rw - ext4 /dev/fixture rw`
	first, root, err := archiveMountInfo(data, "/archive", 41)
	if err != nil || root != "/before" {
		t.Fatal(root, err)
	}
	next, root, err := archiveMountInfo(data, "/archive", 42)
	if err != nil || !first.sameVolume(next) || root != "/after" {
		t.Fatal(root, err)
	}
	if _, _, err := archiveMountInfo(data, "/archive", 43); err == nil {
		t.Fatal("accepted a missing handle mount ID")
	}
}
