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
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quests-inc/quests/go/internal/httpapi"
	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/modelbox"
	"github.com/quests-inc/quests/go/internal/platform/egress"
	"github.com/quests-inc/quests/go/internal/platform/health"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/limits"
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

func (s *Server) getSTT(w http.ResponseWriter, _ *http.Request) {
	cfg := httpapi.ReadSTTConfig(s.DataDir)
	saved, hasFile, _ := httpapi.ReadSTTFile(s.DataDir)
	src := func(envName, savedVal string) string {
		if strings.TrimSpace(os.Getenv(envName)) != "" {
			return "env"
		}
		if hasFile && savedVal != "" {
			return "saved"
		}
		return "default"
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"enabled":         cfg.BaseURL != "",
		"base_url":        cfg.BaseURL,
		"model":           cfg.Model,
		"language":        cfg.Language,
		"has_key":         cfg.APIKey != "",
		"proxy":           cfg.Proxy,
		"no_proxy":        cfg.NoProxy,
		"timeout_seconds": int(cfg.Timeout / time.Second),
		"sources": map[string]string{
			"base_url": src("QUESTS_STT_BASE", saved.BaseURL),
			"model":    src("QUESTS_STT_MODEL", saved.Model),
			"language": src("QUESTS_STT_LANG", saved.Language),
			"api_key":  src("QUESTS_STT_KEY", saved.APIKey),
		},
	})
}

func (s *Server) putSTT(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseURL  string  `json:"base_url"`
		Model    string  `json:"model"`
		Language string  `json:"language"`
		APIKey   *string `json:"api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	base, err := httpapi.CheckSTTURL(in.BaseURL)
	if err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	model := strings.TrimSpace(in.Model)
	if len(model) > 100 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, "модель: не длиннее 100 символов")
		return
	}
	lang, err := httpapi.CheckSTTLanguage(in.Language)
	if err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	cur, _, _ := httpapi.ReadSTTFile(s.DataDir)
	cur.BaseURL = base
	cur.Model = model
	cur.Language = lang
	if in.APIKey != nil {
		cur.APIKey = strings.TrimSpace(*in.APIKey)
	}
	if err := httpapi.WriteSTTFile(s.DataDir, cur); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.getSTT(w, r)
}

func (s *Server) deleteSTT(w http.ResponseWriter, r *http.Request) {
	if err := os.Remove(httpapi.STTFilePath(s.DataDir)); err != nil && !os.IsNotExist(err) {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.getSTT(w, r)
}

func (s *Server) postSTTCheck(w http.ResponseWriter, r *http.Request) {
	cfg := httpapi.ReadSTTConfig(s.DataDir)
	ok, detail := httpapi.CheckSTT(r.Context(), cfg)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": ok, "detail": detail})
}

func (s *Server) getModels(w http.ResponseWriter, _ *http.Request) {
	cat := modelbox.View(s.DataDir)
	saved := modelbox.LoadFile(s.DataDir)
	src := func(kind, sav string) string {
		if strings.TrimSpace(os.Getenv(modelbox.EnvName(kind))) != "" {
			return "env"
		}
		if sav != "" {
			return "saved"
		}
		if len(cat.Installed[kind]) == 1 {
			return "auto"
		}
		return "default"
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"installed": cat.Installed,
		"selected":  cat.Selected,
		"sources": map[string]string{
			modelbox.Punct:    src(modelbox.Punct, saved.Punct),
			modelbox.Lines:    src(modelbox.Lines, saved.Lines),
			modelbox.Emphasis: src(modelbox.Emphasis, saved.Emphasis),
		},
	})
}

func (s *Server) putModels(w http.ResponseWriter, r *http.Request) {
	var sel modelbox.Selection
	if err := json.NewDecoder(r.Body).Decode(&sel); err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := modelbox.Save(s.DataDir, sel); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.getModels(w, r)
}

func (s *Server) deleteModels(w http.ResponseWriter, r *http.Request) {
	if err := modelbox.Clear(s.DataDir); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.getModels(w, r)
}

func (s *Server) getEgress(w http.ResponseWriter, r *http.Request) {
	var p egress.Policy
	if s.Egress != nil {
		p = s.Egress.Policy()
	} else {
		p, _ = egress.PolicyFromEnv(limits.EgressEnv)
	}
	nets := make([]string, 0, len(p.AllowNets))
	for _, n := range p.AllowNets {
		nets = append(nets, n.String())
	}
	ports := make([]int, 0, len(p.Ports))
	for port := range p.Ports {
		ports = append(ports, port)
	}
	proxyStr := ""
	if p.Proxy != nil {
		proxyStr = p.Proxy.Redacted()
	}
	grants := map[int64]bool{}
	if s.Store != nil {
		if g, err := s.Store.Execution.EgressGrants(r.Context()); err == nil {
			grants = g
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"policy": map[string]any{
			"mode":                 p.Mode,
			"allow":                p.Allow,
			"allow_nets":           nets,
			"ports":                ports,
			"proxy":                proxyStr,
			"no_proxy":             p.NoProxy,
			"max_body":             p.MaxBody,
			"timeout_seconds":      int(p.Timeout / time.Second),
			"rate_per_hour":        p.RatePerHour,
			"repository_rate_hour": p.RepositoryRatePerHour,
			"concurrency":          p.Concurrency,
		},
		"grants": grants,
	})
}

func (s *Server) putEgressGrant(w http.ResponseWriter, r *http.Request) {
	if s.Store == nil {
		httpx.WriteErr(w, http.StatusServiceUnavailable, "store unavailable")
		return
	}
	wsID, err := strconv.ParseInt(r.PathValue("ws"), 10, 64)
	if err != nil || wsID <= 0 {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid workspace id")
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.Store.Execution.SetEgressGrant(r.Context(), wsID, in.Enabled); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"workspace_id": wsID, "enabled": in.Enabled})
}

func (s *Server) getEgressLog(w http.ResponseWriter, r *http.Request) {
	if s.Store == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	wsID, _ := strconv.ParseInt(r.URL.Query().Get("ws"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	lines, err := s.Store.Execution.RecentEgress(r.Context(), wsID, limit)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": lines})
}

func (s *Server) getLimits(w http.ResponseWriter, _ *http.Request) {
	rows, err := limits.List()
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"limits": rows})
}

func (s *Server) putLimit(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	var in struct {
		Value int64 `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	v := in.Value
	if err := limits.Change(key, &v); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.getLimits(w, r)
}

func (s *Server) deleteLimit(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if err := limits.Change(key, nil); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.getLimits(w, r)
}

func (s *Server) getUsers(w http.ResponseWriter, _ *http.Request) {
	if s.Auth == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": []any{}})
		return
	}
	users, err := s.Auth.ListUsers()
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	type userRow struct {
		ID          int64  `json:"id"`
		Username    string `json:"username"`
		Active      bool   `json:"active"`
		TOTPEnabled bool   `json:"totp_enabled"`
		LastLoginAt string `json:"last_login_at,omitempty"`
	}
	lastLogins := map[int64]string{}
	if s.DB != nil {
		if lrows, lerr := s.DB.Query(`SELECT id, last_login_at FROM appuser WHERE last_login_at IS NOT NULL`); lerr == nil {
			defer lrows.Close()
			for lrows.Next() {
				var id int64
				var at sql.NullString
				if lrows.Scan(&id, &at) == nil && at.Valid {
					lastLogins[id] = at.String
				}
			}
		}
	}
	out := make([]userRow, 0, len(users))
	for _, u := range users {
		totp, _ := s.Auth.HasMFA(u.ID)
		out = append(out, userRow{
			ID:          u.ID,
			Username:    u.Username,
			Active:      u.IsActive,
			TOTPEnabled: totp,
			LastLoginAt: lastLogins[u.ID],
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": out})
}

func (s *Server) getWorkspaces(w http.ResponseWriter, r *http.Request) {
	if s.DB == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"workspaces": []any{}})
		return
	}
	rows, err := s.DB.QueryContext(r.Context(), `
		SELECT w.id, w.name, w.deleted_at, COALESCE(g.enabled, 0),
		       (SELECT COUNT(*) FROM workspace_member m WHERE m.workspace_id = w.id)
		FROM workspace w
		LEFT JOIN egress_grant g ON g.workspace_id = w.id
		ORDER BY w.id`)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	type wsRow struct {
		ID            int64  `json:"id"`
		Name          string `json:"name"`
		DeletedAt     string `json:"deleted_at,omitempty"`
		EgressEnabled bool   `json:"egress_enabled"`
		Members       int    `json:"members"`
	}
	out := []wsRow{}
	for rows.Next() {
		var row wsRow
		var delAt sql.NullString
		var eg int
		if err := rows.Scan(&row.ID, &row.Name, &delAt, &eg, &row.Members); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if delAt.Valid {
			row.DeletedAt = delAt.String
		}
		row.EgressEnabled = eg != 0
		out = append(out, row)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"workspaces": out})
}

func (s *Server) getBackups(w http.ResponseWriter, r *http.Request) {
	if s.Store == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"backups": []any{}})
		return
	}
	rows, err := s.Store.ListBackupLogs(r.Context())
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	type backupItem struct {
		ID             int64  `json:"id"`
		CreatedAt      string `json:"created_at"`
		Filename       string `json:"filename"`
		SizeBytes      int64  `json:"size_bytes"`
		WebdavUploaded bool   `json:"webdav_uploaded"`
		RemoteUploaded bool   `json:"remote_uploaded"`
		Error          string `json:"error,omitempty"`
	}
	out := make([]backupItem, 0, len(rows))
	for _, b := range rows {
		out = append(out, backupItem{
			ID:             b.ID,
			CreatedAt:      b.CreatedAt,
			Filename:       b.Filename,
			SizeBytes:      b.SizeBytes,
			WebdavUploaded: b.WebdavUploaded,
			RemoteUploaded: b.RemoteUploaded,
			Error:          b.Error,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"backups": out})
}
