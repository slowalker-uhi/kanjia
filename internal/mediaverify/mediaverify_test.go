package mediaverify

import (
	"testing"

	"kanjia/internal/covcontract"
	"kanjia/internal/covinput"
	"kanjia/internal/store"
)

func TestSummarizeStates(t *testing.T) {
	cases := []struct {
		name      string
		check     store.MediaCheck
		wantState string
		wantCode  string
	}{
		{
			name: "failed wins",
			check: store.MediaCheck{PlanCount: 2, Decoded: 1, Failed: 1, Samples: []store.MediaCheckSample{
				{ID: 1, Result: "decoded", Mapping: "estimated"},
				{ID: 2, Result: "failed", Error: "time_mismatch"},
			}},
			wantState: StateFailed, wantCode: "time_mismatch",
		},
		{
			name:      "empty plan",
			check:     store.MediaCheck{},
			wantState: StateUnavailable, wantCode: "no_eligible_segment",
		},
		{
			name: "all decoded estimated",
			check: store.MediaCheck{PlanCount: 2, Decoded: 2, Samples: []store.MediaCheckSample{
				{ID: 1, Result: "decoded", Mapping: "estimated"},
				{ID: 2, Result: "decoded", Mapping: "estimated"},
			}},
			wantState: StatePassed, wantCode: "",
		},
		{
			name: "decoded without mapping is partial",
			check: store.MediaCheck{PlanCount: 2, Decoded: 1, Unknown: 1, Samples: []store.MediaCheckSample{
				{ID: 1, Result: "decoded", Mapping: "estimated"},
				{ID: 2, Result: "unknown", Error: "pts_unverified"},
			}},
			wantState: StatePartial, wantCode: "pts_unverified",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.check
			v := &Verifier{}
			v.summarize(&c)
			if c.State != tc.wantState || c.ReasonCode != tc.wantCode {
				t.Fatalf("state=%q code=%q, want %q/%q", c.State, c.ReasonCode, tc.wantState, tc.wantCode)
			}
		})
	}
}

func TestPlanPointsStayInsidePolicyWindow(t *testing.T) {
	base := int64(1_000_000)
	e := store.Event{
		StartMS: base + 5_000, EndMS: base + 15_000,
		FirstSeenMS: base + 5_000, LastConfirmMS: base + 10_000,
		PolicyPreMS: 5_000, PolicyPostMS: 10_000,
	}
	em := covinput.EventMedia{
		HasPolicy: true, ReqFrom: base, ReqTo: base + 20_000,
		PolicyInput: &covcontract.Input{RequiredFromMS: base, RequiredToMS: base + 20_000, PreMS: 5_000},
	}
	pts := planPoints(e, em)
	if len(pts) == 0 {
		t.Fatal("no sample points")
	}
	for _, p := range pts {
		if p.at < em.ReqFrom || p.at >= em.ReqTo {
			t.Fatalf("point %s at %d outside window %d..%d", p.role, p.at, em.ReqFrom, em.ReqTo)
		}
	}
	roles := map[string]bool{}
	for _, p := range pts {
		roles[p.role] = true
	}
	if !roles["pre_start"] || !roles["event_mid"] || !roles["post_start"] {
		t.Fatalf("missing roles: %v", roles)
	}
}

func TestParseFrameIntervalMS(t *testing.T) {
	if got := parseFrameIntervalMS("15/1"); got != 67 {
		t.Fatalf("15/1 = %d, want 67", got)
	}
	if got := parseFrameIntervalMS("0/0"); got != 0 {
		t.Fatalf("0/0 = %d, want 0", got)
	}
	if got := parseFrameIntervalMS("bogus"); got != 0 {
		t.Fatalf("bogus = %d, want 0", got)
	}
}
