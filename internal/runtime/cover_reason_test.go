package runtime

import "testing"

// The Go reference reason codes must match the Rust cover-score contract
// exactly, including the rejected states and the ok=false localized case.
func TestCoverReasonCodeMirrorsRust(t *testing.T) {
	cases := []struct {
		changed, region float64
		present         string
		want            string
	}{
		{0, 0, "uncertain", "no_change"},
		{0.6, 0.2, "uncertain", "global_change"},
		{0.1, 0.05, "current", "localized_current"},
		{0.1, 0.05, "previous", "localized_previous"},
		{0.1, 0.001, "current", "localized_current"}, // ok=false keeps the localized reason
		{0.1, 0.05, "uncertain", "uncertain"},
	}
	for _, c := range cases {
		if got := coverReasonCode(c.changed, c.region, c.present); got != c.want {
			t.Errorf("coverReasonCode(%v,%v,%q)=%q want %q", c.changed, c.region, c.present, got, c.want)
		}
	}
}
