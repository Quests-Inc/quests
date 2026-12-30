package adminapi

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/httpapi"
	"github.com/quests-inc/quests/go/internal/modelbox"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
)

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
