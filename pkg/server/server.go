// Package server is the pure-Go HTTP(S) server: encrypted /api channel plus
// the embedded front-end.
//
//	POST /api/handshake   ECDH handshake (the only plaintext endpoint)
//	POST /api/login       encrypted {username, password}
//	POST /api/logout
//	POST /api/download    encrypted {path} -> encrypted binary frames
//	POST /api/upload      encrypted chunk envelope
//	POST /api/<action>    encrypted JSON action (see package api)
//	GET  /*               embedded front-end (SPA)
package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/helviojunior/shadowspray/pkg/api"
	"github.com/helviojunior/shadowspray/pkg/assets"
	"github.com/helviojunior/shadowspray/pkg/auth"
	"github.com/helviojunior/shadowspray/pkg/crypto"
	"github.com/helviojunior/shadowspray/pkg/log"
	"github.com/helviojunior/shadowspray/pkg/session"
)

const (
	maxBody       = 96 << 20 // one JSON envelope; fits a ~50 MiB wordlist upload after AES-GCM + base64url expansion (~1.34x)
	downloadChunk = 256 << 10
)

// Config is the server configuration.
type Config struct {
	Addr string
	TLS  *tls.Certificate // nil = plain http
	// Plaintext marks a --no-tls server (plain http). It gates session
	// persistence and enables the fallback channel modes below.
	Plaintext bool
	// AllowObfuscated offers the obfuscated channel mode (keystream XOR, not
	// encryption) to clients that cannot use AES-GCM — e.g. a browser over
	// plain http. Enabled by --no-tls.
	AllowObfuscated bool
	// AllowCleartext offers the raw cleartext mode. Enabled by
	// --no-tls --allow-cleartext (explicitly confirmed by the operator).
	AllowCleartext bool
	NoAuth         bool
	ReadOnly       bool
	Title          string
	SessionTTL     time.Duration
	Sessions       session.Store // persistent session store (nil = memory only)
	// TrustedProxies whose X-Forwarded-For / X-Real-IP are honoured.
	TrustedProxies []*net.IPNet
	Users          *auth.Store
	// Dispatcher routes decrypted application actions (ShadowSpray API).
	Dispatcher api.Dispatcher
	// BrandingDir, when set, is served (read-only) at /branding/ for uploaded
	// logo/favicon files (the rest of the front-end is embedded).
	BrandingDir string
}

// Server is the web server.
type Server struct {
	cfg        Config
	sessions   *session.Manager
	dispatcher api.Dispatcher
	limiter    *loginLimiter
	http       *http.Server

	// every request context derives from base; cancelling it on shutdown
	// ends the PastePad long polls so the server stops right away
	base       context.Context
	cancelBase context.CancelFunc
}

// New builds a server.
func New(cfg Config) (*Server, error) {
	if err := assets.Load(); err != nil {
		return nil, fmt.Errorf("embedded front-end: %w", err)
	}
	return newServer(cfg), nil
}

// newServer builds the server without checking the embedded front-end
// (unit tests exercise the API only).
func newServer(cfg Config) *Server {
	s := &Server{
		cfg:        cfg,
		sessions:   session.NewManager(cfg.SessionTTL, cfg.Sessions, cfg.Plaintext),
		dispatcher: cfg.Dispatcher,
		limiter:    newLoginLimiter(),
	}
	s.base, s.cancelBase = context.WithCancel(context.Background())
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/api/", s.handleAPI)
	if cfg.BrandingDir != "" {
		mux.Handle("/branding/", http.StripPrefix("/branding/", http.FileServer(http.Dir(cfg.BrandingDir))))
	}
	mux.Handle("/", s.logAccess(assets.Handler()))
	s.http = &http.Server{
		Addr:              cfg.Addr,
		Handler:           s.traceRequests(securityHeaders(mux)),
		ReadHeaderTimeout: 15 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return s.base },
		IdleTimeout:       120 * time.Second,
		// TLS handshake errors ("bad certificate" from browsers that do not
		// trust the self-signed cert yet) and connection noise: debug only.
		ErrorLog: log.StdDebugLogger("http server"),
	}
	if cfg.TLS != nil {
		s.http.TLSConfig = &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{*cfg.TLS},
		}
	}
	return s
}

// ListenAndServe blocks until ctx is cancelled or the listener fails.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln)
}

// Serve serves on ln until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	errc := make(chan error, 1)
	go func() {
		if s.cfg.TLS != nil {
			errc <- s.http.ServeTLS(ln, "", "")
		} else {
			errc <- s.http.Serve(ln)
		}
	}()
	select {
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		// wake up long polls first, then stop accepting and drain
		s.cancelBase()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.http.Shutdown(sctx); err != nil {
			// a request still running (e.g. a large download) after the grace
			// period: close the remaining connections instead of failing
			log.Debug("forcing shutdown", "err", err)
			_ = s.http.Close()
		}
		return nil
	}
}
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; "+
			"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; "+
			"connect-src 'self'; font-src 'self' data:; object-src 'none'; "+
			// blob: frames: PDF preview of a decrypted download
			"frame-src 'self' blob:; "+
			"base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("Server", "shadowspray")
		next.ServeHTTP(w, r)
	})
}

// ---- helpers -------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, _ := json.Marshal(v)
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	w.Write(b)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func writeSealed(w http.ResponseWriter, sess *session.Session, v any) {
	codec := sess.Codec()
	if codec == nil {
		writeJSON(w, 200, v)
		return
	}
	env, err := codec.SealJSON(v)
	if err != nil {
		writeErr(w, 500, "Internal error")
		return
	}
	writeJSON(w, 200, env)
}

type httpErr struct {
	status int
	msg    string
}

func (e *httpErr) Error() string { return e.msg }

// ---- /healthz -----------------------------------------------------------

// handleHealth is a tiny unauthenticated liveness probe for the frontend's
// keepalive: it only confirms the HTTP server is up (no session, no crypto, no
// audit noise), so any network failure/timeout on the client means "backend
// down".
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// ---- /api ---------------------------------------------------------------

func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "Use POST for /api")
		return
	}
	action := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "Payload too large")
		return
	}
	defer func() {
		if rec := recover(); rec != nil {
			log.Error("panic in api handler", "action", action, "err", rec)
			writeErr(w, 500, "Internal error")
		}
	}()

	if action == "handshake" {
		s.handshake(w, body)
		return
	}
	sess := s.sessions.Get(r.Header.Get("X-Session-Id"))
	if sess == nil {
		writeErr(w, http.StatusUnauthorized, "No session")
		return
	}
	switch action {
	case "login_start", "login_mfa", "login":
		s.loginStep(w, r, sess, action, body)
		return
	case "logout":
		if ok, u, _ := sess.Auth(); ok {
			auditInfo("logout", "user", u, "ip", s.clientIP(r))
		}
		s.sessions.Destroy(sess.ID)
		writeSealed(w, sess, map[string]any{"ok": true})
		return
	}
	authed, user, ro := sess.Auth()
	if !authed {
		writeErr(w, http.StatusUnauthorized, "Not authenticated")
		return
	}
	if !s.cfg.NoAuth {
		// A persisted session outlives restarts: re-check the account.
		u, ok := s.cfg.Users.Get(user)
		if !ok {
			s.sessions.Destroy(sess.ID)
			writeErr(w, http.StatusUnauthorized, "Not authenticated")
			return
		}
		if u.ReadOnly != ro && !s.cfg.ReadOnly {
			ro = u.ReadOnly
			sess.SetReadOnly(ro)
		}
	}
	plain, err := s.open(sess, body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Decryption failed")
		return
	}
	caller := api.Caller{Username: user, ReadOnly: ro || s.cfg.ReadOnly}

	// Account / MFA actions are handled by the server (auth-adjacent).
	if strings.HasPrefix(action, "mfa_") {
		res, msg := s.accountAction(r, sess, user, action, plain)
		if msg != "" {
			writeSealed(w, sess, map[string]any{"ok": false, "error": msg})
			return
		}
		writeSealed(w, sess, map[string]any{"ok": true, "result": res})
		return
	}

	// Everything else goes to the application dispatcher (ShadowSpray API).
	if s.dispatcher == nil {
		writeSealed(w, sess, map[string]any{"ok": false, "error": "No dispatcher configured"})
		return
	}
	res, err := s.dispatcher.Dispatch(action, plain, caller)
	s.auditAction(r, user, action, plain, err)
	if err != nil {
		// Application errors travel inside the encrypted body with HTTP 200;
		// status codes are reserved for transport/auth failures.
		var ae *api.Error
		out := map[string]any{"ok": false, "error": "Operation failed"}
		if errors.As(err, &ae) {
			out["error"] = ae.Msg
			if ae.Code != "" {
				out["code"] = ae.Code
			}
		}
		writeSealed(w, sess, out)
		return
	}
	writeSealed(w, sess, map[string]any{"ok": true, "result": res})
}

func (s *Server) open(sess *session.Session, body []byte) ([]byte, error) {
	codec := sess.Codec()
	if codec == nil {
		if len(body) > 0 && !json.Valid(body) {
			return nil, errors.New("invalid json")
		}
		return body, nil
	}
	var env crypto.Envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	return codec.Open(env)
}

func (s *Server) handshake(w http.ResponseWriter, body []byte) {
	if len(body) > 4096 {
		writeErr(w, 400, "Malformed handshake")
		return
	}
	var req struct {
		ClientPub string   `json:"client_pub"`
		Accept    []string `json:"accept"` // preferred channel modes, best first
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeErr(w, 400, "Malformed handshake")
			return
		}
	}

	// The server always offers encrypted; obfuscated/cleartext only with
	// --no-tls. These capabilities are advertised so the client can choose.
	caps := map[string]bool{
		"encrypted":  true,
		"obfuscated": s.cfg.AllowObfuscated,
		"cleartext":  s.cfg.AllowCleartext,
	}

	// Back-compat: a client that sends no "accept" is a pre-negotiation one.
	// It expects encrypted when it sent a public key, else the old plaintext
	// behaviour of a --no-tls server.
	accept := req.Accept
	if len(accept) == 0 {
		if req.ClientPub != "" {
			accept = []string{"encrypted"}
		} else {
			accept = []string{"cleartext", "obfuscated"}
		}
	}

	mode := ""
	for _, m := range accept {
		if caps[m] {
			mode = m
			break
		}
	}
	if mode == "" {
		// No overlap. A browser asking only for encrypted over a secure-context
		// mismatch gets the dedicated code it already knows how to surface.
		code := "no_common_mode"
		if len(accept) == 1 && accept[0] == "encrypted" {
			code = "secure_context"
		}
		writeJSON(w, 400, map[string]any{"ok": false, "error": "No common channel mode",
			"code": code, "modes": caps})
		return
	}

	var sess *session.Session
	var err error
	resp := map[string]any{"auth_required": !s.cfg.NoAuth, "mode": mode, "modes": caps}
	switch mode {
	case "encrypted":
		if req.ClientPub == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Secure context required",
				"code": "secure_context", "modes": caps})
			return
		}
		pub, derr := crypto.B64.DecodeString(req.ClientPub)
		if derr != nil {
			writeErr(w, 400, "Malformed handshake")
			return
		}
		var serverPub []byte
		sess, serverPub, err = s.sessions.Create(pub)
		if err == nil {
			resp["server_pub"] = crypto.B64.EncodeToString(serverPub)
		}
	case "obfuscated":
		sess, err = s.sessions.CreateObf()
	default: // cleartext
		sess, err = s.sessions.CreatePlain()
	}
	if err != nil {
		writeErr(w, 500, "Handshake failed")
		return
	}
	// Legacy field for pre-negotiation clients: true only when fully encrypted.
	resp["encrypted"] = mode == "encrypted"
	if s.cfg.NoAuth {
		sess.SetAuth("anonymous", s.cfg.ReadOnly)
	}
	resp["session_id"] = sess.ID
	writeJSON(w, 200, resp)
}

// Handler exposes the HTTP handler (tests).
func (s *Server) Handler() http.Handler { return s.http.Handler }
