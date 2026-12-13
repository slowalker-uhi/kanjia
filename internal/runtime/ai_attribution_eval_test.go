package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"

	"kanjia/internal/ai"
)

// KJ-R22-002 / KJ-AI-R23-001: the event row is a claim about one sighting. Time
// alone cannot tell "the same person is still here" from "someone else walked in
// eight seconds later", so the Round 22 fix added the tracker ids to the merge
// rule. These scenarios are the smallest set that can tell the two rules apart:
// each one is a short, synthetic frame sequence with a known number of sightings.
//
// The harness runs both rules over the same input. The old rule is reconstructed
// here (shouldMergeAI alone) so the comparison is honest: the same code path, one
// decision changed.
type step struct {
	at   int64   // ms since the first frame
	kind string  // event kind: "person", "pet", ...
	ids  []int64 // tracker ids present in this frame; empty means untracked
}

type scenario struct {
	name  string
	steps []step
	want  int // sightings a human would count
}

const evalGap = 20_000 // ai_event_gap_sec default

// everyTenSeconds is a continuously present object sampled once per 10 s: close
// enough together that every frame is inside the merge gap.
func everyTenSeconds(from, to int64, id int64) []step {
	var out []step
	for t := from; t <= to; t += 10_000 {
		out = append(out, step{at: t, kind: "person", ids: []int64{id}})
	}
	return out
}

func scenarios() []scenario {
	p := func(at int64, ids ...int64) step { return step{at: at, kind: "person", ids: ids} }
	return []scenario{
		{
			name:  "single visitor walks through",
			steps: []step{p(0, 1), p(2000, 1), p(4000, 1), p(6000, 1)},
			want:  1,
		},
		{
			name:  "two people eight seconds apart",
			steps: []step{p(0, 1), p(2000, 1), p(8000, 2), p(10000, 2)},
			want:  2,
		},
		{
			name:  "second person arrives while the first is still there",
			steps: []step{p(0, 1), p(2000, 1), p(5000, 1, 2), p(7000, 1, 2), p(9000, 2)},
			want:  1,
		},
		{
			name:  "tracker drops the id in the middle",
			steps: []step{p(0, 1), p(2000, 1), p(4000), p(6000), p(8000)},
			want:  1,
		},
		{
			name:  "same person comes back after the gap",
			steps: []step{p(0, 1), p(2000, 1), p(30_000, 3), p(32_000, 3)},
			want:  2,
		},
		{
			name:  "a dog then a person",
			steps: []step{{0, "pet", []int64{7}}, {2000, "pet", []int64{7}}, {6000, "person", []int64{1}}},
			want:  2,
		},
		{
			// Continuous presence, one frame every ten seconds: the row may not be
			// stretched past aiEventMaxSpan (120 s), so this is two rows even though
			// the same person never left.
			name:  "one visitor who stays past the span cap",
			steps: everyTenSeconds(0, 130_000, 1),
			want:  2,
		},
		{
			name:  "untracked lens keeps the time-based behaviour",
			steps: []step{p(0), p(2000), p(4000), p(6000)},
			want:  1,
		},
		{
			name:  "two people crossing, both tracked throughout",
			steps: []step{p(0, 1, 2), p(2000, 1, 2), p(4000, 1, 2), p(6000, 1, 2)},
			want:  1,
		},
		{
			name:  "detection flickers on one person",
			steps: []step{p(0, 1), p(2000, 1), p(4000), p(6000, 1), p(8000, 1)},
			want:  1,
		},
		{
			name:  "one leaves, a stranger arrives five seconds later",
			steps: []step{p(0, 1), p(2000, 1), p(7000, 2), p(9000, 2)},
			want:  2,
		},
		{
			name: "busy doorway: three separate visits",
			steps: []step{
				p(0, 1), p(2000, 1),
				p(9000, 2), p(11_000, 2),
				p(25_000, 3), p(27_000, 3),
			},
			want: 3,
		},
	}
}

// runAttribution replays one scenario through the real lensAI state machine and
// returns the number of event rows it would write. When withIdentity is false the
// identity part of the rule is skipped, which is exactly the pre-Round-22 code.
func runAttribution(t *testing.T, sc scenario, withIdentity bool) int {
	t.Helper()
	var a lensAI
	events := 0
	open := false
	for _, s := range sc.steps {
		dets := make([]ai.Detection, 0, len(s.ids))
		for _, id := range s.ids {
			dets = append(dets, ai.Detection{Label: "person", TrackID: id})
		}
		cur := trackIDs(dets)
		merged := false
		if open {
			if withIdentity {
				merged = a.extendOpen(s.at, s.kind, cur, evalGap)
			} else {
				openKind, _ := a.eventKind.Load().(string)
				merged = shouldMergeAI(s.at, a.lastFire.Load(), a.eventStart.Load(), openKind, s.kind, evalGap)
			}
		}
		if merged {
			openTracks, _ := a.eventTracks.Load().(idSet)
			a.eventTracks.Store(openTracks.with(cur))
			a.lastFire.Store(s.at)
			continue
		}
		events++
		a.eventID.Store(int64(events))
		a.eventKind.Store(s.kind)
		a.eventStart.Store(s.at)
		a.lastFire.Store(s.at)
		a.eventTracks.Store(cur)
		open = true
	}
	return events
}

func TestEventAttributionScenarios(t *testing.T) {
	type row struct {
		Name      string `json:"name"`
		Want      int    `json:"want"`
		Old       int    `json:"old_rule"`
		New       int    `json:"new_rule"`
		OldVerdict string `json:"old_verdict"`
		NewVerdict string `json:"new_verdict"`
	}
	var rows []row
	oldWrong, newWrong := 0, 0
	for _, sc := range scenarios() {
		oldN := runAttribution(t, sc, false)
		newN := runAttribution(t, sc, true)
		r := row{Name: sc.name, Want: sc.want, Old: oldN, New: newN, OldVerdict: verdict(oldN, sc.want), NewVerdict: verdict(newN, sc.want)}
		if oldN != sc.want {
			oldWrong++
		}
		if newN != sc.want {
			newWrong++
		}
		rows = append(rows, r)
		if newN != sc.want {
			t.Errorf("%s: new rule wrote %d events, want %d", sc.name, newN, sc.want)
		}
	}
	if oldWrong == 0 {
		t.Fatal("the old rule matched every scenario: the set cannot tell the two rules apart")
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })

	out := map[string]any{
		"issue":      "KJ-AI-R23-001",
		"what":       "event attribution: one row per sighting, not one row per burst",
		"gap_ms":     evalGap,
		"scenarios":  len(rows),
		"old_wrong":  oldWrong,
		"new_wrong":  newWrong,
		"rows":       rows,
		"note":       "synthetic tracker ids only; no person, no image and no embedding is involved",
	}
	if path := os.Getenv("KJ_EVAL_OUT"); path != "" {
		b, _ := json.MarshalIndent(out, "", "  ")
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	t.Logf("scenarios=%d old_wrong=%d new_wrong=%d", len(rows), oldWrong, newWrong)
	fmt.Fprintf(os.Stderr, "attribution: %d scenarios, old rule wrong %d, new rule wrong %d\n", len(rows), oldWrong, newWrong)
}

func verdict(got, want int) string {
	switch {
	case got == want:
		return "match"
	case got > want:
		return "split"
	default:
		return "wrong-merge"
	}
}
