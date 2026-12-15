package runtime

import (
	"testing"

	"kanjia/internal/store"
)

// In the legacy state the empty-fingerprint vectors are still matched, so the
// explicit buckets must show legacy_usable=true and excluded=0 even though the
// old quarantine counter is non-zero. In the changed state the legacy rows are
// excluded and the incompatible count is what is left out.
func TestFaceEligibilityNamesTheBuckets(t *testing.T) {
	legacy := faceEligibility(store.FaceModelLegacy, 15, 15, 14, 14)
	if !legacy.LegacyUsable || legacy.Usable != 15 || legacy.Excluded != 0 || legacy.Legacy != 14 {
		t.Fatalf("legacy state: %+v", legacy)
	}

	changed := faceEligibility("changed", 15, 1, 14, 14)
	if changed.LegacyUsable || changed.Usable != 1 || changed.Excluded != 14 || changed.Incompatible != 14 {
		t.Fatalf("changed state: %+v", changed)
	}

	// A stale count larger than what is excluded must not produce negative
	// numbers or a mismatch with the total.
	odd := faceEligibility("changed", 3, 3, 0, 5)
	if odd.Excluded != 0 || odd.Incompatible != 0 || odd.Total != 3 {
		t.Fatalf("stale over-count: %+v", odd)
	}

	empty := faceEligibility("", 0, 0, 0, 0)
	if empty.Total != 0 || empty.Usable != 0 || empty.Excluded != 0 {
		t.Fatalf("empty: %+v", empty)
	}
}
