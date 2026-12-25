package httpapi

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"kanjia/internal/store"
)

// Round 68 (KJ-R67-007): every response carries a request id that the access
// log prints too, so a 404 a user reports can be matched to one log line.
func TestRequestIDMiddlewareSetsHeaderAndContext(t *testing.T) {
	var got string
	h := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = requestIDFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if len(got) != 16 {
		t.Fatalf("generated id = %q, want 16 hex chars", got)
	}
	if hdr := rec.Header().Get(requestIDHeader); hdr != got {
		t.Fatalf("header = %q, context = %q", hdr, got)
	}

	// A well-formed id from a reverse proxy is kept so two logs line up.
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(requestIDHeader, "proxy-abc_123")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if got != "proxy-abc_123" || rec2.Header().Get(requestIDHeader) != "proxy-abc_123" {
		t.Fatalf("proxy id not kept: ctx=%q header=%q", got, rec2.Header().Get(requestIDHeader))
	}

	// Anything that could break a log line is replaced, not echoed.
	req3 := httptest.NewRequest(http.MethodGet, "/x", nil)
	req3.Header.Set(requestIDHeader, "bad id\nwith newline")
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if got == "" || strings.ContainsAny(got, " \n") || rec3.Header().Get(requestIDHeader) != got {
		t.Fatalf("unsafe incoming id was not replaced: %q", got)
	}
}

// A detail 404 must leave one diagnosable line: request id, event id, and what
// the read pool and the write handle could see.
func TestEventDetailNotFoundLogsDiagnostics(t *testing.T) {
	h := newHarness(t)
	token := h.login(t)

	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	srv := httptest.NewServer(New(Deps{Cfg: h.cfg, Store: h.st, Auth: h.as, Log: log, Logs: h.logs}))
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/events/424242", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d body=%s", res.StatusCode, body)
	}
	rid := res.Header.Get(requestIDHeader)
	if rid == "" {
		t.Fatalf("404 response has no %s header", requestIDHeader)
	}
	line := buf.String()
	for _, want := range []string{"event detail not found", "event_id=424242", "rid=" + rid, "visible_read=false", "visible_write=false"} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line missing %q: %s", want, line)
		}
	}

	// A row that exists is visible on both handles and must not log a miss.
	buf.Reset()
	id, err := h.st.InsertEvent(t.Context(), store.Event{LensID: "cam1#1", Type: "motion", Level: 1, StartMS: 1000, EndMS: 2000, Detections: "[]"})
	if err != nil {
		t.Fatal(err)
	}
	req2, err := http.NewRequest(http.MethodGet, srv.URL+"/api/events/"+strconv.FormatInt(id, 10), nil)
	if err != nil {
		t.Fatal(err)
	}
	req2.Header.Set("Authorization", "Bearer "+token)
	res2, err := srv.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	_ = res2.Body.Close()
	if res2.StatusCode != http.StatusOK {
		t.Fatalf("existing event status = %d", res2.StatusCode)
	}
	if strings.Contains(buf.String(), "event detail not found") {
		t.Fatalf("existing event logged a miss: %s", buf.String())
	}
	d := h.st.DiagnoseEventLookup(t.Context(), id)
	if !d.VisibleRead || !d.VisibleWrite || d.MaxID < id {
		t.Fatalf("diag = %+v, want visible on both handles", d)
	}
}
