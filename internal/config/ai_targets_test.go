package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AI target recording ships with safe defaults and only accepts the three
// known target classes and bounded pre/post windows.
func TestAITargetsDefaultsAndValidate(t *testing.T) {
	c := Default()
	c.DataDir = t.TempDir()
	if err := c.Validate(); err != nil {
		t.Fatalf("default config should validate: %v", err)
	}
	if c.Storage.RecordMode != "continuous" {
		t.Fatalf("default record_mode = %q, want continuous", c.Storage.RecordMode)
	}
	if got := strings.Join(c.Storage.AITargetClasses, ","); got != "person,vehicle,pet" {
		t.Fatalf("default target classes = %q", got)
	}
	if c.Storage.AITargetPreSec != 5 || c.Storage.AITargetPostSec != 10 || !c.Storage.AITargetFallback {
		t.Fatalf("default AI target options = pre %d post %d fallback %v",
			c.Storage.AITargetPreSec, c.Storage.AITargetPostSec, c.Storage.AITargetFallback)
	}

	c.Storage.RecordMode = "ai_targets"
	if err := c.Validate(); err != nil {
		t.Fatalf("ai_targets should validate: %v", err)
	}
	c.Storage.AITargetClasses = []string{"person", "pet"}
	if err := c.Validate(); err != nil {
		t.Fatalf("a subset of classes should validate: %v", err)
	}
	c.Storage.AITargetClasses = []string{"car"}
	if err := c.Validate(); err == nil {
		t.Fatal("an unknown target class must not validate")
	}
	c.Storage.AITargetClasses = nil
	if err := c.Validate(); err == nil {
		t.Fatal("an empty target class list must not validate")
	}

	c.Storage.AITargetClasses = []string{"person"}
	c.Storage.AITargetPreSec = 31
	if err := c.Validate(); err == nil {
		t.Fatal("pre-roll above 30 s must not validate")
	}
	c.Storage.AITargetPreSec = 0
	if err := c.Validate(); err != nil {
		t.Fatalf("zero pre-roll is a valid value: %v", err)
	}
	c.Storage.AITargetPostSec = 4
	if err := c.Validate(); err == nil {
		t.Fatal("post-roll below 5 s must not validate")
	}
	c.Storage.AITargetPostSec = 60
	if err := c.Validate(); err != nil {
		t.Fatalf("60 s post-roll should validate: %v", err)
	}
}

// Loading a config written before these keys existed keeps the documented
// defaults; explicit values are normalized (lowercase, dedupe, unknown
// classes dropped) and clamped to their valid ranges.
func TestAITargetsLoadNormalizesAndClamps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := "data_dir: " + filepath.ToSlash(dir) + "\n" +
		"storage:\n" +
		"  record_mode: ai_targets\n" +
		"  ai_target_classes: [Person, person, \" car \", pet]\n" +
		"  ai_target_pre_sec: 99\n" +
		"  ai_target_post_sec: 1\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.Storage.RecordMode != "ai_targets" {
		t.Fatalf("record_mode = %q, want ai_targets", c.Storage.RecordMode)
	}
	if got := strings.Join(c.Storage.AITargetClasses, ","); got != "person,pet" {
		t.Fatalf("normalized target classes = %q, want person,pet", got)
	}
	if c.Storage.AITargetPreSec != 30 || c.Storage.AITargetPostSec != 5 {
		t.Fatalf("clamped pre/post = %d/%d, want 30/5", c.Storage.AITargetPreSec, c.Storage.AITargetPostSec)
	}
	if !c.Storage.AITargetFallback {
		t.Fatal("fallback default must stay enabled when the key is absent")
	}

	// A config that never mentioned AI targets gets the default trio.
	old := filepath.Join(dir, "old.yaml")
	if err := os.WriteFile(old, []byte("data_dir: "+filepath.ToSlash(dir)+"\nstorage:\n  record_mode: motion\n"), 0o600); err != nil {
		t.Fatalf("write old config: %v", err)
	}
	oc, err := Load(old)
	if err != nil {
		t.Fatalf("load old config: %v", err)
	}
	if got := strings.Join(oc.Storage.AITargetClasses, ","); got != "person,vehicle,pet" {
		t.Fatalf("old config target classes = %q", got)
	}
	if oc.Storage.AITargetPreSec != 5 || oc.Storage.AITargetPostSec != 10 {
		t.Fatalf("old config pre/post = %d/%d", oc.Storage.AITargetPreSec, oc.Storage.AITargetPostSec)
	}
}
