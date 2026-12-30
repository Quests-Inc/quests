// Package adminapi implements the separate host-administrator HTTP plane
// served exclusively on QUESTS_ADMIN_ADDR (ADR-0008).
package adminapi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/platform/egress"
	"github.com/quests-inc/quests/go/internal/platform/health"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/store"
)

//go:embed ui/*
var uiFS embed.FS

const adminSessionCookie = "quests_admin_session"

// Server serves the host-administrator API and embedded web console.
// DB and Store MUST use the database owner pool (db.PGOptions{Owner: true}),
// never the restricted quests_app role.
type Server struct {
	Version       string
	DataDir       string
	Token         string
	SecureCookies bool
	StartedAt     time.Time

	Health *health.Registry
	Egress *egress.Client
	DB     *sql.DB
	Store  *store.Store
	Auth   *identity.Store

	cookieOnce sync.Once
	cookieKey  []byte
}

func (s *Server) sessionSecret() []byte {
	s.cookieOnce.Do(func() {
		// Derive a per-process HMAC key from the admin token + random salt so
		// the raw QUESTS_ADMIN_TOKEN is never stored in the browser cookie.
		salt := make([]byte, 32)
		_, _ = rand.Read(salt)
		mac := hmac.New(sha256.New, salt)
		mac.Write([]byte(s.Token))
		s.cookieKey = mac.Sum(nil)
	})
	return s.cookieKey
}

func (s *Server) expectedCookieValue() string {
	mac := hmac.New(sha256.New, s.sessionSecret())
	mac.Write([]byte("quests-admin-session-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) validToken(got string) bool {
	if s.Token == "" {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) == 1
}

func (s *Server) isAuthenticated(r *http.Request) bool {
	if s.Token == "" {
		return true
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		if s.validToken(strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))) {
			return true
		}
	}
	if c, err := r.Cookie(adminSessionCookie); err == nil && c.Value != "" {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.expectedCookieValue())) == 1 {
			return true
		}
	}
	return false
}

// Handler returns the complete admin HTTP handler with security headers,
// authentication, CSRF checks, API routes, and embedded SPA.
func (s *Server) Handler() http.Handler {
	if s.StartedAt.IsZero() {
		s.StartedAt = time.Now()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/api/auth", s.getAuth)
	mux.HandleFunc("POST /admin/api/login", s.postLogin)
	mux.HandleFunc("POST /admin/api/logout", s.postLogout)

	mux.HandleFunc("GET /admin/api/health", s.requireAuth(s.getHealth))

	mux.HandleFunc("GET /admin/api/stt", s.requireAuth(s.getSTT))
	mux.HandleFunc("PUT /admin/api/stt", s.requireAuth(s.putSTT))
	mux.HandleFunc("DELETE /admin/api/stt", s.requireAuth(s.deleteSTT))
	mux.HandleFunc("POST /admin/api/stt/check", s.requireAuth(s.postSTTCheck))

	mux.HandleFunc("GET /admin/api/models", s.requireAuth(s.getModels))
	mux.HandleFunc("PUT /admin/api/models", s.requireAuth(s.putModels))
	mux.HandleFunc("DELETE /admin/api/models", s.requireAuth(s.deleteModels))

	mux.HandleFunc("GET /admin/api/egress", s.requireAuth(s.getEgress))
	mux.HandleFunc("PUT /admin/api/egress/grants/{ws}", s.requireAuth(s.putEgressGrant))
	mux.HandleFunc("GET /admin/api/egress/log", s.requireAuth(s.getEgressLog))

	mux.HandleFunc("GET /admin/api/limits", s.requireAuth(s.getLimits))
	mux.HandleFunc("PUT /admin/api/limits/{key}", s.requireAuth(s.putLimit))
	mux.HandleFunc("DELETE /admin/api/limits/{key}", s.requireAuth(s.deleteLimit))

	mux.HandleFunc("GET /admin/api/users", s.requireAuth(s.getUsers))
	mux.HandleFunc("GET /admin/api/workspaces", s.requireAuth(s.getWorkspaces))
	mux.HandleFunc("GET /admin/api/backups", s.requireAuth(s.getBackups))

	sub, _ := fs.Sub(uiFS, "ui")
	fileSrv := http.FileServer(http.FS(sub))
	mux.Handle("GET /", fileSrv)

	return s.securityHeaders(mux)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		}
		// Require a custom header or Bearer token on state-changing requests (CSRF guard).
		if strings.HasPrefix(r.URL.Path, "/admin/api/") &&
			(r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete) {
			hasBearer := strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !hasBearer && r.Header.Get("X-Quests-Admin") != "1" {
				httpx.WriteErr(w, http.StatusForbidden, "missing X-Quests-Admin header")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAuthenticated(r) {
			httpx.WriteErr(w, http.StatusUnauthorized, "admin authentication required")
			return
		}
		next(w, r)
	}
}

func (s *Server) getAuth(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"auth_required": s.Token != "",
		"authenticated": s.isAuthenticated(r),
		"version":       s.Version,
	})
}

func (s *Server) postLogin(w http.ResponseWriter, r *http.Request) {
	if s.Token == "" {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "auth_required": false})
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if !s.validToken(strings.TrimSpace(in.Token)) {
		httpx.WriteErr(w, http.StatusUnauthorized, "неверный токен администратора")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookie,
		Value:    s.expectedCookieValue(),
		Path:     "/",
		HttpOnly: true,
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   12 * 3600,
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) postLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) getHealth(w http.ResponseWriter, _ *http.Request) {
	comps := map[string]any{}
	if s.Health != nil {
		comps = s.Health.Snapshot()
	}
	overall := "ok"
	for _, c := range comps {
		if m, ok := c.(map[string]any); ok {
			if st, _ := m["status"].(string); st != "ok" && st != "disabled" {
				overall = "degraded"
				break
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status":              overall,
		"version":             s.Version,
		"uptime_seconds":      int64(time.Since(s.StartedAt).Seconds()),
		"stale_after_seconds": health.StaleAfter,
		"components":          comps,
	})
}
