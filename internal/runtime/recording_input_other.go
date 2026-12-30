//go:build !linux

package runtime

import "os"

// Destructive archive moves are Linux-only. Keep the portable FFmpeg path.
func recordingInput(f *os.File, _ *[]*os.File) string { return f.Name() }

func exportFileBudget(int) error { return nil }
