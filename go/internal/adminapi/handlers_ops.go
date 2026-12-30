package adminapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/egress"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/limits"
)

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
