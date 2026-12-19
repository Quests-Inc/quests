package identityhttp

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
)

// Self-service API tokens: the signed-in user mints tokens for their own integrations
// (HUD, MCP, Android, CLI, bot). Only a browser session may do it — a leaked token
// must not be able to mint more of itself.

func (h *Handler) RegisterTokens(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tokens", h.listMyTokens)
	mux.HandleFunc("POST /api/tokens", h.createMyToken)
	mux.HandleFunc("DELETE /api/tokens/expired", h.revokeExpiredMyTokens)
	mux.HandleFunc("DELETE /api/tokens/{id}", h.revokeMyToken)
}

func (h *Handler) SessionUser(w http.ResponseWriter, r *http.Request) (userID, workspaceID int64, ok bool) {
	p, has := identity.PrincipalFrom(r.Context())
	if !has || p.User.ID == 0 {
		httpx.WriteErr(w, http.StatusBadRequest, "tokens need an account")
		return 0, 0, false
	}
	if p.Via != "session" {
		httpx.WriteErr(w, http.StatusForbidden, "tokens are managed from the web interface, not with a token")
		return 0, 0, false
	}
	return p.User.ID, p.User.WorkspaceID, true
}

func (h *Handler) listMyTokens(w http.ResponseWriter, r *http.Request) {
	uid, ws, ok := h.SessionUser(w, r)
	if !ok {
		return
	}
	tokens, err := h.Auth.ListUserTokens(uid, ws)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (h *Handler) createMyToken(w http.ResponseWriter, r *http.Request) {
	uid, ws, ok := h.SessionUser(w, r)
	if !ok {
		return
	}
	if ws <= 0 {
		httpx.WriteErr(w, http.StatusConflict, "no workspace to pin the token to")
		return
	}
	var body struct {
		Name        string `json:"name"`
		Kind        string `json:"kind"`
		Description string `json:"description"`
		DeviceID    string `json:"device_id"`
		TTLDays     *int   `json:"ttl_days"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len([]rune(name)) > 64 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, "название токена: 1–64 символа")
		return
	}
	kind := strings.TrimSpace(strings.ToLower(body.Kind))
	if len([]rune(kind)) > 24 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, "категория токена: до 24 символов")
		return
	}
	desc := strings.TrimSpace(body.Description)
	if len([]rune(desc)) > 200 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, "описание токена: до 200 символов")
		return
	}
	deviceID := strings.TrimSpace(body.DeviceID)
	if len([]rune(deviceID)) > 128 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, "device_id: до 128 символов")
		return
	}
	ttl := identity.DefaultTokenTTLDays
	if body.TTLDays != nil {
		ttl = *body.TTLDays
	}
	if ttl < 0 || ttl > 3650 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, "ttl_days: 0 (бессрочно) или 1–3650")
		return
	}

	rotating := false
	if deviceID != "" {
		var err error
		if rotating, err = h.Auth.HasActiveDeviceToken(uid, deviceID); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if !rotating {
		if n, err := h.Auth.CountUserTokens(uid); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
			return
		} else if n >= identity.MaxUserTokens {
			httpx.WriteErr(w, http.StatusConflict, "слишком много токенов — отзовите ненужные")
			return
		}
	}
	secret, expiresAt, rotated, err := h.Auth.CreateOrRotateAPIToken(uid, name, ws, identity.TokenMeta{
		Kind:        kind,
		Description: desc,
		DeviceID:    deviceID,
		TTLDays:     ttl,
	})
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// The secret is shown exactly once: only its hash is stored.
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"token":       secret,
		"name":        name,
		"kind":        kind,
		"description": desc,
		"device_id":   deviceID,
		"expires_at":  expiresAt,
		"rotated":     rotated,
	})
}

func (h *Handler) revokeExpiredMyTokens(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := h.SessionUser(w, r)
	if !ok {
		return
	}
	removed, err := h.Auth.RevokeExpiredUserTokens(uid)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

func (h *Handler) revokeMyToken(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := h.SessionUser(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid token id")
		return
	}
	if err := h.Auth.RevokeUserToken(uid, id); err != nil {
		httpx.WriteErr(w, http.StatusNotFound, "token not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
