package httpapi

import (
	"strings"
	"testing"

	"kanjia/internal/config"
)

// The multiplexed WebSocket transport shipped in v0.36.36 as the Round 29
// prototype, but nothing gated it: the route answered upgrades and the LAB page
// was served by the embedded tree, so a normal deployment could open media
// consumers on a path whose permission, lease and back-pressure gates were not
// verified yet. stream.live_ws now defaults off: the route refuses before the
// upgrade and the LAB page/script answer 404 (KJ-UI-R29-003).
func TestLiveWSPrototypeIsOffByDefault(t *testing.T) {
	h := newHarness(t)
	res, body := h.do(t, "GET", "/api/live/ws", "", nil)
	if res.StatusCode != 404 {
		t.Fatalf("GET /api/live/ws with the flag off = %d, want 404", res.StatusCode)
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, "live ws is disabled") {
		t.Fatalf("error = %v, want the disabled message", body["error"])
	}
	for _, p := range []string{"/muxlab.html", "/assets/js/livews.js"} {
		res, _ := h.do(t, "GET", p, "", nil)
		if res.StatusCode != 404 {
			t.Errorf("GET %s with the flag off = %d, want 404", p, res.StatusCode)
		}
	}
}

func TestLiveWSFlagOpensThePrototype(t *testing.T) {
	h := newHarnessCfg(t, nil, func(c *config.Config) { c.Stream.LiveWS = true })
	res, _ := h.do(t, "GET", "/muxlab.html", "", nil)
	if res.StatusCode != 200 {
		t.Fatalf("GET /muxlab.html with the flag on = %d, want 200", res.StatusCode)
	}
	res, body := h.do(t, "GET", "/assets/js/livews.js", "", nil)
	if res.StatusCode != 200 {
		t.Fatalf("GET livews.js with the flag on = %d, want 200", res.StatusCode)
	}
	res, body = h.do(t, "GET", "/api/live/ws", "", nil)
	if res.StatusCode == 404 {
		if msg, _ := body["error"].(string); strings.Contains(msg, "disabled") {
			t.Fatalf("with the flag on the handler must pass the gate, got %v", body["error"])
		}
	}
}
