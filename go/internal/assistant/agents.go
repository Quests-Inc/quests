package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/quests-inc/quests/go/internal/llmassist"
	"github.com/quests-inc/quests/go/internal/platform/apperr"
	"github.com/quests-inc/quests/go/internal/store"
)

const (
	roleActions = "actions"
	roleText    = "text"
	maxAgents   = 8
)

func roleViews(bindings map[string]int64) []RoleView {
	specs := []RoleView{
		{ID: roleActions, Label: "Команды", Hint: "Командное поле и Telegram: текст превращается в квесты и шаги."},
		{ID: roleText, Label: "Текст", Hint: "Суммаризация, факты и подсказка продолжения в тексте заметки."},
	}
	for i := range specs {
		if id, ok := bindings[specs[i].ID]; ok {
			specs[i].AgentID = &id
		}
	}
	return specs
}

func agentViews(rows []store.UserLLMAgent) []AgentView {
	out := make([]AgentView, 0, len(rows))
	for _, a := range rows {
		out = append(out, AgentView{
			ID: a.ID, Name: a.Name, Provider: a.Provider, BaseURL: a.BaseURL, Model: a.Model,
			HasKey: a.KeySealed != "", KeyHint: a.KeyHint,
		})
	}
	return out
}

func defaultAgentName(provider string) string {
	if p, ok := llmassist.ProviderByID(provider); ok && p.Label != "" {
		return p.Label
	}
	return "Агент"
}

func validRole(role string) bool {
	return role == roleActions || role == roleText
}

type agentError struct {
	status int
	detail string
}

func (e *agentError) Error() string { return e.detail }

func writeAgentErr(w http.ResponseWriter, err error) {
	var ae *agentError
	if errors.As(err, &ae) {
		writeErr(w, ae.status, ae.detail)
		return
	}
	if errors.Is(err, store.ErrLLMAgentName) {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeErr(w, http.StatusInternalServerError, err.Error())
}

func (h *Handler) sealKey(apiKey string, aad []byte) (sealed, hint string, err error) {
	if apiKey == "" {
		return "", "", nil
	}
	sealed, err = h.Secrets.SealAAD(apiKey, aad)
	if err != nil {
		return "", "", err
	}
	return sealed, hintOf(apiKey), nil
}

func agentAAD(uid, agentID int64) []byte {
	return []byte(fmt.Sprintf("user_llm_agent:%d:%d", uid, agentID))
}

func (h *Handler) createAgent(r *http.Request, uid int64, in llmInput) (int64, error) {
	base, err := in.clean()
	if err != nil {
		return 0, &agentError{http.StatusUnprocessableEntity, err.Error()}
	}
	if in.Name == "" {
		return 0, &agentError{http.StatusUnprocessableEntity, "укажите имя"}
	}
	rows, err := h.Store.ListUserLLMAgents(r.Context(), uid)
	if err != nil {
		return 0, err
	}
	if len(rows) >= maxAgents {
		return 0, &agentError{http.StatusUnprocessableEntity, "не больше 8 агентов"}
	}
	if in.APIKey == "" && in.Provider != "local" {
		return 0, &agentError{http.StatusUnprocessableEntity, "введите ключ"}
	}
	id, err := h.Store.InsertUserLLMAgent(r.Context(), uid, store.UserLLMAgent{
		Name: in.Name, Provider: in.Provider, BaseURL: base, Model: in.Model,
	})
	if err != nil {
		return 0, err
	}
	if in.APIKey != "" {
		sealed, hint, serr := h.sealKey(in.APIKey, agentAAD(uid, id))
		if serr != nil {
			_ = h.Store.DeleteUserLLMAgent(r.Context(), uid, id)
			return 0, serr
		}
		if uerr := h.Store.UpdateUserLLMAgent(r.Context(), uid, store.UserLLMAgent{
			ID: id, Name: in.Name, Provider: in.Provider, BaseURL: base, Model: in.Model, KeySealed: sealed, KeyHint: hint,
		}); uerr != nil {
			_ = h.Store.DeleteUserLLMAgent(r.Context(), uid, id)
			return 0, uerr
		}
	}
	return id, nil
}

func (h *Handler) updateAgent(r *http.Request, uid int64, cur store.UserLLMAgent, in llmInput) error {
	base, err := in.clean()
	if err != nil {
		return &agentError{http.StatusUnprocessableEntity, err.Error()}
	}
	if in.Name == "" {
		in.Name = cur.Name
	}
	if in.APIKey == "" && in.Provider != "local" && cur.KeySealed == "" {
		return &agentError{http.StatusUnprocessableEntity, "введите ключ"}
	}
	sealed, hint, err := h.sealKey(in.APIKey, agentAAD(uid, cur.ID))
	if err != nil {
		return err
	}
	return h.Store.UpdateUserLLMAgent(r.Context(), uid, store.UserLLMAgent{
		ID: cur.ID, Name: in.Name, Provider: in.Provider, BaseURL: base, Model: in.Model, KeySealed: sealed, KeyHint: hint,
	})
}

// PostAgent adds an agent. It is not assigned to a role until the caller says so.
func (h *Handler) PostAgent(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.llmSessionUser(w, r)
	if !ok {
		return
	}
	var in llmInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if _, err := h.createAgent(r, uid, in); err != nil {
		writeAgentErr(w, err)
		return
	}
	h.GetMy(w, r)
}

// PutAgent replaces one agent. An empty key keeps the stored one.
func (h *Handler) PutAgent(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.llmSessionUser(w, r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	cur, err := h.Store.GetUserLLMAgent(r.Context(), uid, id)
	if errors.Is(err, apperr.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "агент не найден")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var in llmInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.updateAgent(r, uid, cur, in); err != nil {
		writeAgentErr(w, err)
		return
	}
	h.GetMy(w, r)
}

// DeleteAgent removes one agent and any role that pointed at it.
func (h *Handler) DeleteAgent(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.llmSessionUser(w, r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := h.Store.DeleteUserLLMAgent(r.Context(), uid, id); errors.Is(err, apperr.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "агент не найден")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.GetMy(w, r)
}

type roleInput struct {
	Role    string `json:"role"`
	AgentID int64  `json:"agent_id"`
}

// PutRole assigns a role to an agent. agent_id 0 clears the role.
func (h *Handler) PutRole(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.llmSessionUser(w, r)
	if !ok {
		return
	}
	var in roleInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if !validRole(in.Role) {
		writeErr(w, http.StatusUnprocessableEntity, "неизвестная роль")
		return
	}
	if in.AgentID == 0 {
		if err := h.Store.ClearUserLLMBinding(r.Context(), uid, in.Role); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.GetMy(w, r)
		return
	}
	if _, err := h.Store.GetUserLLMAgent(r.Context(), uid, in.AgentID); errors.Is(err, apperr.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "агент не найден")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.Store.SetUserLLMBinding(r.Context(), uid, in.Role, in.AgentID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.GetMy(w, r)
}
