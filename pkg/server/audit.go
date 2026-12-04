package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/helviojunior/shadowspray/pkg/assets"
	"github.com/helviojunior/shadowspray/pkg/log"
)

// Console audit log: page access, authentication and file operations.

func userAgent(r *http.Request) string {
	ua := strings.TrimSpace(r.UserAgent())
	if ua == "" {
		return "-"
	}
	if len(ua) > 200 {
		ua = ua[:200] + "…"
	}
	return ua
}

// logAccess logs page loads (GET / and SPA routes), not every static asset.
func (s *Server) logAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && assets.IsPageRequest(r.URL.Path) {
			auditDebug("access", "ip", s.clientIP(r), "path", r.URL.Path, "ua", userAgent(r))
		}
		next.ServeHTTP(w, r)
	})
}

// opNames maps API actions to the verb shown in the log.
// readOnlyActions never mutate state; they are logged at debug only.
var readOnlyActions = map[string]bool{
	"info": true, "campaign_list": true, "campaign_get": true, "job_list": true,
	"cred_list": true, "tried_list": true, "tenant_list": true, "utilization": true,
	"email_status_list": true, "email_status_export": true,
	"console_tail": true, "console_global": true, "console_instances": true, "audit_list": true,
	"audit_instances": true, "host_list": true, "pool_list": true, "settings_get": true,
}

// auditAction logs an application action (ShadowSpray API). Read-only actions
// are debug-only; mutating actions are logged at info (warn on error).
func (s *Server) auditAction(r *http.Request, user, action string, plain []byte, err error) {
	kv := []any{"user", user, "ip", s.clientIP(r), "action", action}
	if readOnlyActions[action] {
		if log.Verbosity() >= 1 {
			if err != nil {
				kv = append(kv, "err", err.Error())
			}
			log.Debug("api", kv...)
		}
		return
	}
	if err != nil {
		auditWarn("api action failed", append(kv, "err", err.Error())...)
		return
	}
	// Successful mutating actions: kept in the audit file, console only at -v.
	auditDebug("api action", kv...)
}

// statusWriter captures the response status for the trace log.
type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

// traceRequests logs every HTTP request at -vv.
func (s *Server) traceRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if log.Verbosity() < 2 {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		log.Debug("http", "method", r.Method, "path", r.URL.Path, "status", sw.status,
			"bytes", sw.bytes, "ms", time.Since(start).Milliseconds(), "ip", s.clientIP(r))
	})
}

func auditInfo(msg string, kv ...any)  { log.AuditInfo(msg, kv...) }
func auditDebug(msg string, kv ...any) { log.AuditDebug(msg, kv...) }
func auditWarn(msg string, kv ...any)  { log.AuditWarn(msg, kv...) }
