package httpapi

import (
	"net/http"
	"testing"

	"kanjia/internal/config"
	"kanjia/internal/recorder"
)

// A per-lens AI target rule is stored inside the lens settings blob under
// record_policy, validated on the way in, and cleared back to the public rule
// without touching any other setting (KJ-R36).
func TestLensRecordPolicyAPI(t *testing.T) {
	h := newHarnessCfg(t, nil, func(c *config.Config) {
		c.Storage.AITargetClasses = []string{"person", "vehicle", "pet"}
		c.Storage.AITargetPreSec = 5
		c.Storage.AITargetPostSec = 10
		c.Storage.AITargetFallback = true
	})
	token := h.login(t)

	res, body := h.do(t, http.MethodPost, "/api/cameras", token, map[string]any{
		"name": "yard", "model": "isa.camera.hlmax", "did": "1066217603", "host": "192.168.50.14", "channels": 1,
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create camera: %d %v", res.StatusCode, body)
	}
	camID, _ := body["id"].(string)
	lensID := camID + "#1"
	lensURL := "/api/lenses/" + camID + "%231"

	// Before any override the lens inherits the public rule.
	res, body = h.do(t, http.MethodGet, lensURL+"/record-policy", token, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("get policy: %d %v", res.StatusCode, body)
	}
	pol, _ := body["policy"].(map[string]any)
	if pol["source"] != "global" || pol["raw"] != nil {
		t.Fatalf("initial policy = %v", body["policy"])
	}
	resolved, _ := pol["resolved"].(map[string]any)
	if resolved["pre_sec"].(float64) != 5 || resolved["post_sec"].(float64) != 10 || resolved["fallback"] != true {
		t.Fatalf("resolved public rule = %v", resolved)
	}

	// Store some unrelated settings first: the override must preserve them.
	res, body = h.do(t, http.MethodPut, lensURL+"/settings", token, map[string]any{
		"exclude": [][]float64{{0.1, 0.1, 0.2, 0.2}},
		"motion":  map[string]any{"enabled": true},
		"ai":      map[string]any{"enabled": true},
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("put lens settings: %d %v", res.StatusCode, body)
	}

	// Set a custom rule.
	custom := map[string]any{"classes": []string{"vehicle", "person"}, "pre_sec": 8, "post_sec": 15, "fallback": false}
	res, body = h.do(t, http.MethodPut, lensURL+"/record-policy", token, map[string]any{"policy": custom})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("put policy: %d %v", res.StatusCode, body)
	}
	pol, _ = body["policy"].(map[string]any)
	if pol["source"] != "lens" {
		t.Fatalf("saved policy source = %v", pol["source"])
	}
	resolved, _ = pol["resolved"].(map[string]any)
	classes, _ := resolved["classes"].([]any)
	if len(classes) != 2 || classes[0] != "person" || classes[1] != "vehicle" {
		t.Fatalf("classes not canonicalised: %v", resolved["classes"])
	}
	if resolved["pre_sec"].(float64) != 8 || resolved["post_sec"].(float64) != 15 || resolved["fallback"] != false {
		t.Fatalf("resolved custom rule = %v", resolved)
	}

	// Persisted, and the unrelated settings survive.
	lens, err := h.st.GetLens(t.Context(), lensID)
	if err != nil {
		t.Fatalf("get lens: %v", err)
	}
	got, ok, perr := recorder.ParseLensPolicy(lens.Settings)
	if perr != nil || !ok || got.PreSec != 8 || got.PostSec != 15 || got.Fallback || len(got.Classes) != 2 {
		t.Fatalf("stored policy = %+v ok=%v err=%v settings=%s", got, ok, perr, lens.Settings)
	}
	if !contains(lens.Settings, `"exclude"`) || !contains(lens.Settings, `"motion"`) || !contains(lens.Settings, `"ai"`) {
		t.Fatalf("policy save dropped other settings: %s", lens.Settings)
	}

	// Saving the lens settings form again must not wipe the record_policy key.
	res, body = h.do(t, http.MethodPut, lensURL+"/settings", token, map[string]any{
		"exclude": [][]float64{{0.1, 0.1, 0.2, 0.2}},
		"motion":  map[string]any{"enabled": true},
		"ai":      map[string]any{"enabled": true},
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("re-put lens settings: %d %v", res.StatusCode, body)
	}
	lens, _ = h.st.GetLens(t.Context(), lensID)
	if _, ok, perr := recorder.ParseLensPolicy(lens.Settings); perr != nil || !ok {
		t.Fatalf("settings form wiped record_policy: settings=%s err=%v", lens.Settings, perr)
	}

	// Invalid rules are rejected and change nothing.
	before := lens.Settings
	for _, bad := range []map[string]any{
		{"policy": map[string]any{"classes": []string{}, "pre_sec": 5, "post_sec": 10, "fallback": true}},
		{"policy": map[string]any{"classes": []string{"bicycle"}, "pre_sec": 5, "post_sec": 10, "fallback": true}},
		{"policy": map[string]any{"classes": []string{"person"}, "pre_sec": 31, "post_sec": 10, "fallback": true}},
		{"policy": map[string]any{"classes": []string{"person"}, "pre_sec": 5, "post_sec": 4, "fallback": true}},
		{"policy": map[string]any{"classes": []string{"person", "person"}, "pre_sec": 5, "post_sec": 10, "fallback": true}},
	} {
		res, body = h.do(t, http.MethodPut, lensURL+"/record-policy", token, bad)
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("invalid policy accepted (%v): %d %v", bad, res.StatusCode, body)
		}
		lens, _ = h.st.GetLens(t.Context(), lensID)
		if lens.Settings != before {
			t.Fatalf("rejected policy modified settings: %s -> %s", before, lens.Settings)
		}
	}

	// A second lens keeps inheriting the public rule.
	res, body = h.do(t, http.MethodPost, "/api/cameras", token, map[string]any{
		"name": "door", "model": "isa.camera.hlmax", "did": "1066217604", "host": "192.168.50.15", "channels": 1,
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create camera 2: %d %v", res.StatusCode, body)
	}
	cam2, _ := body["id"].(string)
	res, body = h.do(t, http.MethodGet, "/api/lenses/"+cam2+"%231/record-policy", token, nil)
	pol, _ = body["policy"].(map[string]any)
	if pol["source"] != "global" {
		t.Fatalf("second lens must inherit the public rule: %v", body["policy"])
	}

	// Clearing the override restores the public rule exactly.
	res, body = h.do(t, http.MethodPut, lensURL+"/record-policy", token, map[string]any{"policy": nil})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("clear policy: %d %v", res.StatusCode, body)
	}
	pol, _ = body["policy"].(map[string]any)
	if pol["source"] != "global" || pol["raw"] != nil {
		t.Fatalf("cleared policy = %v", body["policy"])
	}
	resolved, _ = pol["resolved"].(map[string]any)
	if resolved["pre_sec"].(float64) != 5 || resolved["post_sec"].(float64) != 10 || resolved["fallback"] != true {
		t.Fatalf("restored public rule = %v", resolved)
	}
	lens, _ = h.st.GetLens(t.Context(), lensID)
	if _, ok, perr := recorder.ParseLensPolicy(lens.Settings); perr != nil || ok {
		t.Fatalf("cleared policy still stored: settings=%s ok=%v err=%v", lens.Settings, ok, perr)
	}
	if !contains(lens.Settings, `"exclude"`) {
		t.Fatalf("clearing the policy dropped other settings: %s", lens.Settings)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
