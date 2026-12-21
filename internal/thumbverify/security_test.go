package thumbverify

import (
	"os"
	"path/filepath"
	"testing"
)

// KJ-R54-003: the helper path is executable code and only a trusted absolute
// regular, non-world-writable file may be executed. Relative paths are refused.
func TestTrustedHelperPathRejectsUntrusted(t *testing.T) {
	if got := trustedHelperPath("relative/kanjia-media-core"); got != "" {
		t.Fatalf("relative path accepted: %q", got)
	}
	dir := t.TempDir()
	open := filepath.Join(dir, "helper")
	if err := os.WriteFile(open, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if got := trustedHelperPath(open); got != "" {
		t.Fatalf("world-writable helper accepted: %q", got)
	}
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := trustedHelperPath(open); got == "" {
		t.Fatalf("trusted absolute helper rejected")
	}
	if got := trustedHelperPath(filepath.Join(dir, "missing")); got != "" {
		t.Fatalf("missing helper accepted: %q", got)
	}
}

// Go-only mode must never execute the configured helper, not even to read its
// version from Stats().
func TestGoModeStatsDoesNotExecuteHelper(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "executed")
	script := filepath.Join(dir, "helper")
	body := "#!/bin/sh\ntouch " + marker + "\necho kanjia-media-core 0.1.0 protocol=1\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	v := NewVerifier("go", script)
	stats := v.Stats()
	if stats["engine"] != "go" {
		t.Fatalf("engine = %v", stats["engine"])
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("Go-only Stats executed the helper")
	}
	if stats["calls"] != int64(0) {
		t.Fatalf("calls before Verify = %v", stats["calls"])
	}
}
