package repository

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

const maxReadmeBytes = 256 << 10

func (h *Handler) readme(w http.ResponseWriter, r *http.Request) {
	repo, err := h.get(r)
	if err != nil {
		fail(w, 404, fmt.Errorf("репозиторий не найден"))
		return
	}
	branch := r.URL.Query().Get("branch")
	if branch == "" {
		branch = repo.Branch
	}
	filePath := r.URL.Query().Get("path")
	selected := r.URL.Query().Get("commit")
	if filePath == "" || !safePath(filePath) || !safeRef(branch) {
		fail(w, 400, fmt.Errorf("некорректный путь или ветка"))
		return
	}
	if selected != "" && !validCommit(selected) {
		fail(w, 400, fmt.Errorf("некорректный коммит"))
		return
	}
	if repo.Kind == "local" {
		lock := WorkspaceLock(h.DataDir, wsctx.From(r.Context()))
		lock.RLock()
		defer lock.RUnlock()
		dir := h.directory(wsctx.From(r.Context()), repo.ID)
		recoverDirectory(dir)
		ref := "refs/heads/" + branch
		if selected != "" {
			ref = selected
		}
		raw, err := Git(r.Context(), dir, "cat-file", "-p", ref+":"+filePath)
		if err != nil {
			fail(w, 404, fmt.Errorf("файл не найден"))
			return
		}
		truncated := false
		if len(raw) > maxReadmeBytes {
			raw = raw[:maxReadmeBytes]
			truncated = true
		}
		httpx.WriteJSON(w, 200, map[string]any{
			"path":      filePath,
			"content":   string(raw),
			"truncated": truncated,
		})
		return
	}

	if err := validateRemote(repo.Kind, repo.URL); err != nil {
		fail(w, 400, err)
		return
	}
	ref := branch
	if selected != "" {
		ref = selected
	}
	u, _ := url.Parse(repo.URL)
	project := strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/")
	var endpoint string
	if repo.Kind == "github" {
		parts := strings.Split(filePath, "/")
		for i, p := range parts {
			parts[i] = url.PathEscape(p)
		}
		endpoint = "https://api.github.com/repos/" + project + "/contents/" + strings.Join(parts, "/") + "?ref=" + url.QueryEscape(ref)
	} else {
		endpoint = "https://gitlab.com/api/v4/projects/" + url.PathEscape(project) + "/repository/files/" + url.PathEscape(filePath) + "?ref=" + url.QueryEscape(ref)
	}
	var payload struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := h.remoteJSON(r, repo, endpoint, &payload); err != nil {
		fail(w, 502, err)
		return
	}
	var raw []byte
	if strings.EqualFold(payload.Encoding, "base64") {
		decoded, derr := base64.StdEncoding.DecodeString(strings.ReplaceAll(payload.Content, "\n", ""))
		if derr != nil {
			fail(w, 502, fmt.Errorf("не удалось декодировать README"))
			return
		}
		raw = decoded
	} else {
		raw = []byte(payload.Content)
	}
	truncated := false
	if len(raw) > maxReadmeBytes {
		raw = raw[:maxReadmeBytes]
		truncated = true
	}
	httpx.WriteJSON(w, 200, map[string]any{
		"path":      filePath,
		"content":   string(raw),
		"truncated": truncated,
	})
}
