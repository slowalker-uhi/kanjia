package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// callListPersons invokes the handler directly with a chosen context so the
// test controls cancellation instead of racing a real socket.
func callListPersons(ctx context.Context, s *Server) (*httptest.ResponseRecorder, *statusRecorder, map[string]any) {
	req := httptest.NewRequest(http.MethodGet, "/api/persons", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	sr := &statusRecorder{ResponseWriter: rec}
	s.handleListPersons(sr, req)
	body := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, sr, body
}

// KJ-R65-011 / KJ-R68-004: a client that navigated away canceled its own read.
// That is not a server fault: 499, not 500, and the access log stays out of the
// error count because statusLevel maps 499 to debug.
func TestListPersonsCanceledRequestIsNotServerError(t *testing.T) {
	h := newHarness(t)
	s := &Server{d: Deps{Cfg: h.cfg, Store: h.st}}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec, sr, body := callListPersons(ctx, s)

	if rec.Code != statusClientClosed {
		t.Fatalf("canceled list persons status = %d, want %d (body %v)", rec.Code, statusClientClosed, body)
	}
	if body["code"] != "canceled" {
		t.Fatalf("canceled list persons code = %v, want canceled", body["code"])
	}
	if !errors.Is(sr.err, context.Canceled) {
		t.Fatalf("access log cause = %v, want context.Canceled", sr.err)
	}
	if got := statusLevel(rec.Code, "/api/persons"); got.String() != "DEBUG" {
		t.Fatalf("canceled request logged at %s, want DEBUG (not an error)", got)
	}
}

func TestListPersonsDeadlineExceededIs504(t *testing.T) {
	h := newHarness(t)
	s := &Server{d: Deps{Cfg: h.cfg, Store: h.st}}

	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	rec, _, body := callListPersons(ctx, s)

	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("deadline list persons status = %d, want 504 (body %v)", rec.Code, body)
	}
	if body["code"] != "timeout" {
		t.Fatalf("deadline list persons code = %v, want timeout", body["code"])
	}
}

// A real database failure must stay a 500 and must not echo SQL text back to
// the client (the old handler wrote err.Error() into the response body).
func TestListPersonsRealDBFailureStays500WithoutSQLText(t *testing.T) {
	h := newHarness(t)
	s := &Server{d: Deps{Cfg: h.cfg, Store: h.st}}
	if _, err := h.st.ExecWrite(context.Background(), "DROP TABLE persons"); err != nil {
		t.Fatalf("drop persons: %v", err)
	}

	rec, sr, body := callListPersons(context.Background(), s)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("db failure status = %d, want 500 (body %v)", rec.Code, body)
	}
	if body["code"] != "internal" || body["error"] != "internal error" {
		t.Fatalf("db failure body = %v, want generic internal error", body)
	}
	if strings.Contains(rec.Body.String(), "no such table") || strings.Contains(rec.Body.String(), "persons") {
		t.Fatalf("db failure body leaked SQL detail: %s", rec.Body.String())
	}
	if sr.err == nil || !strings.Contains(sr.err.Error(), "list persons") {
		t.Fatalf("access log cause = %v, want the wrapped list persons error", sr.err)
	}
}

func TestListPersonsStillReturnsEmptyListAndPersons(t *testing.T) {
	h := newHarness(t)
	s := &Server{d: Deps{Cfg: h.cfg, Store: h.st}}

	rec, _, body := callListPersons(context.Background(), s)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty list status = %d body %v", rec.Code, body)
	}
	if body["count"] != float64(0) {
		t.Fatalf("empty list count = %v, want 0", body["count"])
	}
	if list, ok := body["persons"].([]any); !ok || len(list) != 0 {
		t.Fatalf("empty list persons = %v, want []", body["persons"])
	}

	if _, err := h.st.CreatePerson(context.Background(), "张三", ""); err != nil {
		t.Fatalf("create person: %v", err)
	}
	rec, _, body = callListPersons(context.Background(), s)
	if rec.Code != http.StatusOK || body["count"] != float64(1) {
		t.Fatalf("one person: %d %v", rec.Code, body)
	}
}
