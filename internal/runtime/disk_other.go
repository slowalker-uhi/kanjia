//go:build !linux

package runtime

// diskFree is a stub for non-Linux builds (development on Windows/macOS).
func diskFree(path string) (free, total uint64) { return 0, 0 }

// diskDevice is a stub for non-Linux builds; the capacity gate treats a zero
// total from diskFree as unknown and pauses recording there anyway.
func diskDevice(path string) (uint64, bool) { return 0, false }

// diskMount is a stub for non-Linux builds; volume identity is unknown there.
func diskMount(path string) (string, bool) { return "", false }
