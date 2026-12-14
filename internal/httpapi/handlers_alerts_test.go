package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"kanjia/internal/store"
)

// fakeAlertLive answers Alerts with fixed sets and records which set was asked
// for, so a test can tell "the history view asked twice" from "it reused the
// history length as the open count".
type fakeAlertLive struct {
	Live
	openRows []store.Alert
	allRows  []store.Alert
	asked    []bool
}

func (f *fakeAlertLive) Alerts(_ context.Context, open bool, limit int) ([]store.Alert, error) {
	f.asked = append(f.asked, open)
	rows := f.allRows
	if open {
		rows = f.openRows
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]store.Alert, len(rows))
	copy(out, rows)
	return out, nil
}

// TestHistoryViewReportsTheOpenCountNotTheHistoryLength pins the field that used
// to lie: with ?open=0 the response lists history rows, but "open" must still
// be the number of unresolved alerts.
func TestHistoryViewReportsTheOpenCountNotTheHistoryLength(t *testing.T) {
	f := &fakeAlertLive{
		openRows: []store.Alert{{ID: 7, Kind: "record_gap"}},
		allRows:  []store.Alert{{ID: 7}, {ID: 6}, {ID: 5}, {ID: 4}, {ID: 3}},
	}
	s := &Server{d: Deps{Live: f}}
	rec := httptest.NewRecorder()
	s.handleListAlerts(rec, httptest.NewRequest("GET", "/api/alerts?open=0&limit=50", nil))
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var got struct {
		Alerts []store.Alert `json:"alerts"`
		Count  int           `json:"count"`
		Open   int           `json:"open"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Count != 5 || len(got.Alerts) != 5 {
		t.Fatalf("count = %d, rows = %d, want 5 history rows", got.Count, len(got.Alerts))
	}
	if got.Open != 1 {
		t.Fatalf("open = %d, want 1 (the unresolved row, not the five history rows)", got.Open)
	}
	if len(f.asked) != 2 || f.asked[0] != false || f.asked[1] != true {
		t.Fatalf("asked = %v, want [false true]", f.asked)
	}
}

// TestOpenViewAsksOnce keeps the common path cheap: the UI polls ?open=1, and
// that must not double the query count.
func TestOpenViewAsksOnce(t *testing.T) {
	f := &fakeAlertLive{openRows: []store.Alert{{ID: 9}, {ID: 8}}, allRows: []store.Alert{{ID: 9}}}
	s := &Server{d: Deps{Live: f}}
	rec := httptest.NewRecorder()
	s.handleListAlerts(rec, httptest.NewRequest("GET", "/api/alerts?open=1", nil))
	var got struct {
		Count int `json:"count"`
		Open  int `json:"open"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Count != 2 || got.Open != 2 {
		t.Fatalf("count/open = %d/%d, want 2/2", got.Count, got.Open)
	}
	if len(f.asked) != 1 {
		t.Fatalf("asked %d times, want 1", len(f.asked))
	}
}
