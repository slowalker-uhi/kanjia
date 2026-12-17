package recorder

import (
	"encoding/json"
	"fmt"
	"strings"
)

// TargetPolicy is the AI target recording rule of one lens: which target
// classes trigger retention, how many seconds of pre-roll and post-roll are
// kept, and whether an unhealthy AI pipeline may fall back to motion
// recording. A lens either inherits the public (global) rule or stores its
// own complete override in its settings blob under "record_policy"
// (KJ-R36 per-lens recording policy).
type TargetPolicy struct {
	Classes  []string `json:"classes"`
	PreSec   int      `json:"pre_sec"`
	PostSec  int      `json:"post_sec"`
	Fallback bool     `json:"fallback"`
}

// TargetClasses is the canonical class order shown in the UI.
var TargetClasses = []string{"person", "vehicle", "pet"}

// ValidTargetClass reports whether c is a class AI target recording knows.
func ValidTargetClass(c string) bool {
	switch c {
	case "person", "vehicle", "pet":
		return true
	}
	return false
}

// CanonicalClasses lowercases, de-duplicates and orders classes in the
// canonical person, vehicle, pet order.
func CanonicalClasses(classes []string) []string {
	seen := make(map[string]bool, len(classes))
	for _, c := range classes {
		c = strings.ToLower(strings.TrimSpace(c))
		if ValidTargetClass(c) {
			seen[c] = true
		}
	}
	out := make([]string, 0, len(seen))
	for _, c := range TargetClasses {
		if seen[c] {
			out = append(out, c)
		}
	}
	return out
}

// ValidateTargetPolicy checks a complete target policy. It is used for both
// the global rule and per-lens overrides so the two can never drift apart.
func ValidateTargetPolicy(p TargetPolicy) error {
	if len(p.Classes) == 0 {
		return fmt.Errorf("至少选择一种目标类别：person、vehicle、pet")
	}
	seen := make(map[string]bool, len(p.Classes))
	for _, raw := range p.Classes {
		c := strings.ToLower(strings.TrimSpace(raw))
		if !ValidTargetClass(c) {
			return fmt.Errorf("只支持 person、vehicle、pet：%s", raw)
		}
		if seen[c] {
			return fmt.Errorf("目标类别重复：%s", c)
		}
		seen[c] = true
	}
	if p.PreSec < 0 || p.PreSec > 30 {
		return fmt.Errorf("前录秒数必须在 0 到 30 之间")
	}
	if p.PostSec < 5 || p.PostSec > 60 {
		return fmt.Errorf("后录秒数必须在 5 到 60 之间")
	}
	return nil
}

// LensPolicyKey is the key inside Lens.Settings that holds the optional
// per-lens AI target policy override.
const LensPolicyKey = "record_policy"

// ParseLensPolicy extracts the optional per-lens AI target policy override
// from a lens settings blob. ok is false when the lens inherits the public
// rule (no key, or an explicit null). An invalid stored override is reported
// as an error so the caller can keep the previous rule instead of silently
// falling back to the public one.
func ParseLensPolicy(settings string) (policy TargetPolicy, ok bool, err error) {
	if strings.TrimSpace(settings) == "" {
		return TargetPolicy{}, false, nil
	}
	var blob map[string]json.RawMessage
	if err := json.Unmarshal([]byte(settings), &blob); err != nil {
		return TargetPolicy{}, false, err
	}
	raw, present := blob[LensPolicyKey]
	if !present || len(raw) == 0 || string(raw) == "null" {
		return TargetPolicy{}, false, nil
	}
	var p TargetPolicy
	if err := json.Unmarshal(raw, &p); err != nil {
		return TargetPolicy{}, false, fmt.Errorf("record_policy 格式错误: %w", err)
	}
	if err := ValidateTargetPolicy(p); err != nil {
		return TargetPolicy{}, false, err
	}
	p.Classes = CanonicalClasses(p.Classes)
	return p, true, nil
}

// WithLensPolicy returns the settings blob with the record_policy key set to
// the given override, or removed when raw is nil. Every other key, including
// keys this version does not know about, is preserved verbatim.
func WithLensPolicy(settings string, raw *TargetPolicy) (string, error) {
	blob := map[string]json.RawMessage{}
	if strings.TrimSpace(settings) != "" {
		if err := json.Unmarshal([]byte(settings), &blob); err != nil {
			return "", err
		}
	}
	if raw == nil {
		delete(blob, LensPolicyKey)
	} else {
		if err := ValidateTargetPolicy(*raw); err != nil {
			return "", err
		}
		p := *raw
		p.Classes = CanonicalClasses(p.Classes)
		b, err := json.Marshal(p)
		if err != nil {
			return "", err
		}
		blob[LensPolicyKey] = b
	}
	merged, err := json.Marshal(blob)
	if err != nil {
		return "", err
	}
	return string(merged), nil
}
