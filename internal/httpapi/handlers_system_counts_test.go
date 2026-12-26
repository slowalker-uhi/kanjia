package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func callSystemInfo(ctx context.Context, s *Server) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/system/info", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	s.handleSystemInfo(rec, req)
	return rec
}

// KJ-R71-003: a client that navigated away cancels its own /api/system/info
// read. The counts query then returns context.Canceled; that is not a server
// fault and must not be logged as a WARN. A real database error still is.
func TestSystemInfoCountsCanceledIsNotWarned(t *testing.T) {
	h := newHarness(t)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s := &Server{d: Deps{Cfg: h.cfg, Store: h.st, Log: log}}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := callSystemInfo(ctx, s)
	if rec.Code != http.StatusOK {
		t.Fatalf("canceled system info status = %d, want 200", rec.Code)
	}
	if strings.Contains(buf.String(), "level=WARN") {
		t.Fatalf("canceled counts read logged a WARN: %s", buf.String())
	}

	// A real failure of the counts query must still warn.
	if _, err := h.st.ExecWrite(context.Background(), "DROP TABLE cameras"); err != nil {
		t.Fatalf("drop cameras: %v", err)
	}
	buf.Reset()
	rec = callSystemInfo(context.Background(), s)
	if rec.Code != http.StatusOK {
		t.Fatalf("system info with broken counts status = %d", rec.Code)
	}
	if !strings.Contains(buf.String(), "level=WARN") || !strings.Contains(buf.String(), "msg=counts") {
		t.Fatalf("real counts failure was not logged as WARN: %s", buf.String())
	}
}
