package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/helviojunior/shadowspray/pkg/api"
)

type stubDispatcher struct{}

func (stubDispatcher) Dispatch(action string, raw []byte, c api.Caller) (any, error) {
	return map[string]any{"action": action}, nil
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	// newServer skips the embedded-asset check (API-only tests).
	return newServer(Config{
		Addr:       "127.0.0.1:0",
		SessionTTL: time.Hour,
		Dispatcher: stubDispatcher{},
	})
}

func TestAPIMethodNotAllowed(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/info", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/info = %d, want 405", rec.Code)
	}
}

func TestAPIRequiresSession(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/info", strings.NewReader("{}"))
	s.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/info without session = %d, want 401", rec.Code)
	}
}

func TestHandshakeRejectsEmptyBody(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/handshake", strings.NewReader(""))
	s.http.Handler.ServeHTTP(rec, req)
	// A malformed/empty handshake must not yield a 2xx success.
	if rec.Code >= 200 && rec.Code < 300 {
		t.Fatalf("empty handshake unexpectedly succeeded (%d)", rec.Code)
	}
}
