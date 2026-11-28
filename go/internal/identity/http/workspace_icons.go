package identityhttp

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
)

// The custom icon of a workspace, the same idea as questline/note/event icons:
// POST stores an upload, GET serves the file, DELETE drops it. The file name
// carries a random suffix, so a new upload is a new URL (?v=<name>) and the
// week of icon caching in httpx.ServeIcon costs no freshness.

func (h *Handler) RegisterWorkspaceIcons(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/workspaces/{id}/icon", h.getWorkspaceIcon)
	mux.HandleFunc("POST /api/workspaces/{id}/icon", h.postWorkspaceIcon)
	mux.HandleFunc("DELETE /api/workspaces/{id}/icon", h.deleteWorkspaceIcon)
}

// workspaceIconDir is where this workspace's icon files live.
func (h *Handler) workspaceIconDir() string {
	return filepath.Join(h.DataDir, "workspace-icons")
}

// iconMember lets a member read a workspace's icon. Unlike MemberOf, a caller
// without an account (auth off, the in-process token) passes: icons must load
// on instances that run without accounts.
func (h *Handler) iconMember(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteErr(w, http.StatusBadRequest, "invalid workspace id")
		return 0, false
	}
	if p, ok := identity.PrincipalFrom(r.Context()); ok && p.User.ID != 0 {
		role, err := h.Auth.MemberRole(r.Context(), id, p.User.ID)
		if err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
			return 0, false
		}
		if role == "" {
			// Do not reveal whether the workspace exists.
			httpx.WriteErr(w, http.StatusNotFound, "workspace not found")
			return 0, false
		}
	}
	return id, true
}

func (h *Handler) getWorkspaceIcon(w http.ResponseWriter, r *http.Request) {
	id, ok := h.iconMember(w, r)
	if !ok {
		return
	}
	row, err := h.Auth.GetWorkspace(r.Context(), id)
	if errors.Is(err, identity.ErrNotFound) {
		httpx.WriteErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if row.CustomIcon == nil || !httpx.SafeIconName(*row.CustomIcon) {
		httpx.WriteErr(w, http.StatusNotFound, "Icon not found")
		return
	}
	httpx.ServeIcon(w, r, filepath.Join(h.workspaceIconDir(), *row.CustomIcon))
}

// iconOwner lets an owner (or an account-less caller: auth off) change a workspace's icon.
func (h *Handler) iconOwner(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := h.iconMember(w, r)
	if !ok {
		return 0, false
	}
	if p, ok := identity.PrincipalFrom(r.Context()); ok && p.User.ID != 0 {
		role, err := h.Auth.MemberRole(r.Context(), id, p.User.ID)
		if err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
			return 0, false
		}
		if role != identity.RoleOwner {
			httpx.WriteErr(w, http.StatusForbidden, "only an owner can change the icon")
			return 0, false
		}
	}
	return id, true
}

func (h *Handler) postWorkspaceIcon(w http.ResponseWriter, r *http.Request) {
	id, ok := h.iconOwner(w, r)
	if !ok {
		return
	}
	if _, err := h.Auth.GetWorkspace(r.Context(), id); errors.Is(err, identity.ErrNotFound) {
		httpx.WriteErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	raw, ext, ok := httpx.IconUpload(w, r)
	if !ok {
		return
	}
	name := strconv.FormatInt(id, 10) + "-" + randSuffix() + ext
	dir := h.workspaceIconDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	replaced, err := h.Auth.SetWorkspaceIcon(r.Context(), id, name)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if replaced != "" && httpx.SafeIconName(replaced) {
		_ = os.Remove(filepath.Join(dir, replaced))
	}
	row, err := h.Auth.GetWorkspace(r.Context(), id)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.publishSilent(r.Context(), id, row.Name)
	httpx.WriteJSON(w, http.StatusOK, row)
}

func (h *Handler) deleteWorkspaceIcon(w http.ResponseWriter, r *http.Request) {
	id, ok := h.iconOwner(w, r)
	if !ok {
		return
	}
	row, err := h.Auth.ClearWorkspaceIcon(r.Context(), id, h.DataDir)
	if errors.Is(err, identity.ErrNotFound) {
		httpx.WriteErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.publishSilent(r.Context(), id, row.Name)
	httpx.WriteJSON(w, http.StatusOK, row)
}

// randSuffix is a short random name part: an upload never reuses a URL.
func randSuffix() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0"
	}
	return hex.EncodeToString(b[:])
}
