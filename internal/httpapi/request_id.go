package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
)

// Round 68 (KJ-R67-007): a detail request that answers 404 has to be
// correlatable with the log line that explains it. Every response carries
// X-Request-Id and the access log prints the same value, so a user report of
// "this event would not open" can be matched to one request without
// guessing from timestamps.

const requestIDHeader = "X-Request-Id"

const ctxKeyRequestID ctxKey = 2

// requestIDFrom returns the id assigned to this request, or "" outside the
// middleware (unit tests that call a handler directly).
func requestIDFrom(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID).(string); ok {
		return v
	}
	return ""
}

func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

// validRequestID accepts the ids we hand out and ids a reverse proxy chose:
// short, printable, no spaces — so the value can go into a log line and a
// response header unescaped.
func validRequestID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

// withRequestID assigns every request an id (or keeps a well-formed one a
// proxy already set), echoes it in the response, and stores it in the
// request context for the handler's own diagnostics.
func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get(requestIDHeader))
		if !validRequestID(id) {
			id = newRequestID()
		}
		if id != "" {
			w.Header().Set(requestIDHeader, id)
			r = r.WithContext(context.WithValue(r.Context(), ctxKeyRequestID, id))
		}
		next.ServeHTTP(w, r)
	})
}
