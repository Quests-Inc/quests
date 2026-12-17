package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/kernel"
	"github.com/quests-inc/quests/go/internal/llmassist"
	"github.com/quests-inc/quests/go/internal/platform/apperr"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/secretbox"
	"github.com/quests-inc/quests/go/internal/store"
)

// Handler serves the assistant endpoints: the account's own LLM settings and the free-text action batches.
type Handler struct {
	Store *store.Store
	// Secrets seals the account's key at rest; nil = nothing can be stored.
	Secrets *secretbox.Box
	// TryLLM spends one request of the caller's assistant budget (false = over the limit).
	TryLLM func(user string) bool
	// SelfBase and InternalToken let the executor call this same server over loopback.
	SelfBase      string
	InternalToken string
	// Instance is a loopback server with sign-in off. Agents then belong to the
	// machine: the request has no account to hang a key on.
	Instance bool
}

var writeJSON = httpx.WriteJSON

func writeErr(w http.ResponseWriter, status int, detail string) {
	httpx.WriteErr(w, kernel.StatusFor(status, detail), detail)
}

// maxAssistantText bounds one request to the assistant: it is sent to a third party and paid per token.
const maxAssistantText = 8000

// sharedKeyAllowed: may accounts without their own key use the server's key? Only if the host
// opted in (QUESTS_LLM_SHARED=1).
func (h *Handler) sharedKeyAllowed(*http.Request) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("QUESTS_LLM_SHARED"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

var errNoLLM = errors.New("ассистент не настроен: задайте провайдера и свой ключ в «Настройки → Ассистент»")

func (h *Handler) accountID(ctx context.Context) (int64, bool) {
	if h.Secrets == nil {
		return 0, false
	}
	if h.Instance {
		return 0, true
	}
	p, ok := identity.PrincipalFrom(ctx)
	if !ok || p.User.ID == 0 {
		return 0, false
	}
	return p.User.ID, true
}

// llmSettingsFor picks the agent of the actions role (the command field and Telegram).
func (h *Handler) llmSettingsFor(ctx context.Context, r *http.Request) (llmassist.Settings, string, error) {
	return h.llmSettingsForRole(ctx, r, roleActions)
}

// llmSettingsForRole resolves one role. A role with no agent does not borrow another
// role's model. Only the actions role may fall back to the server key.
func (h *Handler) llmSettingsForRole(ctx context.Context, r *http.Request, role string) (llmassist.Settings, string, error) {
	base := llmassist.LoadSettings()
	if uid, ok := h.accountID(ctx); ok {
		row, err := h.Store.GetUserLLMAgentByRole(ctx, uid, role)
		switch {
		case err == nil && (row.KeySealed != "" || row.Provider == "local"):
			key := ""
			if row.KeySealed != "" {
				opened, oerr := h.Secrets.OpenAAD(row.KeySealed, agentAAD(uid, row.ID))
				if oerr != nil {
					return base, "", oerr
				}
				key = opened
			}
			return base.WithUser(row.Provider, row.BaseURL, row.Model, key), "own", nil
		case err != nil && !errors.Is(err, apperr.ErrNotFound):
			return base, "", err
		}
	}
	if role == roleActions && h.sharedKeyAllowed(r) && base.APIKey != "" {
		return base, "server", nil
	}
	if role == roleText {
		return base, "", errors.New("для текста агент не назначен: «Настройки → Ассистент»")
	}
	return base, "", errNoLLM
}

func (h *Handler) LLMView(r *http.Request) (LLMView, error) {
	v := LLMView{
		Providers: llmassist.Providers, Provider: "groq", TextLimit: maxAssistantText,
		LocalAllowed: llmassist.LocalAllowed(), Agents: []AgentView{}, Roles: roleViews(nil),
	}
	if uid, ok := h.accountID(r.Context()); ok {
		v.Storage = true
		agents, err := h.Store.ListUserLLMAgents(r.Context(), uid)
		if err != nil {
			return v, err
		}
		bindings, err := h.Store.UserLLMBindings(r.Context(), uid)
		if err != nil {
			return v, err
		}
		v.Agents = agentViews(agents)
		v.Roles = roleViews(bindings)
		if row, err := h.Store.GetUserLLMAgentByRole(r.Context(), uid, roleActions); err == nil {
			v.Provider, v.BaseURL, v.Model = row.Provider, row.BaseURL, row.Model
			v.HasKey, v.KeyHint = row.KeySealed != "", row.KeyHint
		} else if err != nil && !errors.Is(err, apperr.ErrNotFound) {
			return v, err
		}
	}
	v.ServerFallback = h.sharedKeyAllowed(r) && llmassist.LoadSettings().APIKey != ""
	switch {
	case v.HasKey || (v.Provider == "local" && v.Model != ""):
		v.Source = "own"
	case v.ServerFallback:
		v.Source = "server"
	default:
		v.Source = "none"
	}
	return v, nil
}

// GetMy reports the caller's assistant settings.
func (h *Handler) GetMy(w http.ResponseWriter, r *http.Request) {
	v, err := h.LLMView(r)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// llmSessionUser is who a settings write belongs to. A token cannot change a key.
// Sign-in off has no account: the agents belong to the instance.
func (h *Handler) llmSessionUser(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if h.Secrets == nil {
		writeErr(w, http.StatusConflict, "личный ключ хранится только при PostgreSQL; на этом сервере ассистент берёт ключ из окружения")
		return 0, false
	}
	if h.Instance {
		return 0, true
	}
	p, ok := identity.PrincipalFrom(r.Context())
	if !ok || p.User.ID == 0 || p.Via != "session" {
		writeErr(w, http.StatusForbidden, "the assistant key is managed from the web interface, not with a token")
		return 0, false
	}
	return p.User.ID, true
}

type llmInput struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key"`
	AgentID  int64  `json:"agent_id"`
}

// clean validates the form; the returned base is what to store (custom and local only).
func (in *llmInput) clean() (string, error) {
	p, ok := llmassist.ProviderByID(in.Provider)
	if !ok {
		return "", errors.New("неизвестный провайдер")
	}
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > 40 {
		return "", errors.New("имя: не длиннее 40 символов")
	}
	in.Model = strings.TrimSpace(in.Model)
	if len(in.Model) > 100 {
		return "", errors.New("модель: не длиннее 100 символов")
	}
	in.APIKey = strings.TrimSpace(in.APIKey)
	if len(in.APIKey) > 512 {
		return "", errors.New("ключ слишком длинный")
	}
	for _, c := range in.APIKey {
		if unicode.IsSpace(c) || unicode.IsControl(c) {
			return "", errors.New("ключ не должен содержать пробелов и управляющих символов")
		}
	}
	if p.ID == "local" {
		if !llmassist.LocalAllowed() {
			return "", errors.New("локальная модель выключена: задайте QUESTS_LLM_LOCAL=1 на сервере")
		}
		if in.Model == "" {
			return "", errors.New("для локальной модели укажите имя модели")
		}
		return llmassist.CheckLocalURL(in.BaseURL)
	}
	if !p.EditableBase {
		return "", nil
	}
	if in.Model == "" {
		return "", errors.New("для своего адреса укажите модель")
	}
	return llmassist.CheckBaseURL(in.BaseURL)
}

// PutMy stores the form as the agent of the actions role: the command field and Telegram.
func (h *Handler) PutMy(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.llmSessionUser(w, r)
	if !ok {
		return
	}
	var in llmInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	cur, err := h.Store.GetUserLLMAgentByRole(r.Context(), uid, roleActions)
	if err != nil && !errors.Is(err, apperr.ErrNotFound) {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if errors.Is(err, apperr.ErrNotFound) {
		if in.Name == "" {
			in.Name = defaultAgentName(in.Provider)
		}
		id, err := h.createAgent(r, uid, in)
		if err != nil {
			writeAgentErr(w, err)
			return
		}
		if err := h.Store.SetUserLLMBinding(r.Context(), uid, roleActions, id); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.GetMy(w, r)
		return
	}
	if in.Name == "" {
		in.Name = cur.Name
	}
	if err := h.updateAgent(r, uid, cur, in); err != nil {
		writeAgentErr(w, err)
		return
	}
	h.GetMy(w, r)
}

func hintOf(key string) string {
	if len(key) <= 8 {
		return "…"
	}
	return "…" + key[len(key)-4:]
}

// DeleteMy removes the agent of the actions role.
func (h *Handler) DeleteMy(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.llmSessionUser(w, r)
	if !ok {
		return
	}
	cur, err := h.Store.GetUserLLMAgentByRole(r.Context(), uid, roleActions)
	if errors.Is(err, apperr.ErrNotFound) {
		h.GetMy(w, r)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.Store.DeleteUserLLMAgent(r.Context(), uid, cur.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.GetMy(w, r)
}

// testMyLLM checks a provider/key pair, the typed one (before saving) or the stored one.
// TestMy checks a provider and key without storing them.
func (h *Handler) TestMy(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.llmSessionUser(w, r)
	if !ok {
		return
	}
	if !h.TryLLM(strconv.FormatInt(uid, 10)) {
		writeErr(w, http.StatusTooManyRequests, "слишком много запросов к ассистенту, повторите позже")
		return
	}
	var in llmInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	base, err := in.clean()
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	key := in.APIKey
	if key == "" {
		var cur store.UserLLMAgent
		var gerr error
		if in.AgentID != 0 {
			cur, gerr = h.Store.GetUserLLMAgent(r.Context(), uid, in.AgentID)
		} else {
			cur, gerr = h.Store.GetUserLLMAgentByRole(r.Context(), uid, roleActions)
		}
		if gerr != nil || (cur.KeySealed == "" && in.Provider != "local") {
			writeErr(w, http.StatusUnprocessableEntity, "введите ключ")
			return
		}
		if cur.KeySealed != "" {
			if key, err = h.Secrets.OpenAAD(cur.KeySealed, agentAAD(uid, cur.ID)); err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
	}
	settings := llmassist.LoadSettings().WithUser(in.Provider, base, in.Model, key)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := llmassist.Ping(ctx, settings); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
