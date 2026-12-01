package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/llmassist"
)

const (
	summarizeSystem = "Сожми выделенный текст в несколько фраз. Сохрани смысл, имена и числа. Не добавляй того, чего в тексте нет. Верни только пересказ."
	factsSystem     = "Извлеки из текста только то, что в нём прямо сказано. Верни markdown-список и только эти пункты, пропуская пустые: Кто, Когда, Решение, Возможный квест. Не добавляй пояснений и не создавай квесты."
	continueLimit   = 800
)

func (h *Handler) PostSummarize(w http.ResponseWriter, r *http.Request) {
	h.textDraft(w, r, summarizeSystem, 0.2, 400)
}

func (h *Handler) PostFacts(w http.ResponseWriter, r *http.Request) {
	h.textDraft(w, r, factsSystem, 0.2, 500)
}

func (h *Handler) textDraft(w http.ResponseWriter, r *http.Request, system string, temperature float64, maxTokens int) {
	text, _, ok := h.textInput(w, r, maxAssistantText)
	if !ok {
		return
	}
	if utf8.RuneCountInString(text) < 20 {
		writeErr(w, http.StatusBadRequest, "выделите хотя бы фразу")
		return
	}
	settings, err := h.textSettings(w, r)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	out, err := llmassist.Complete(ctx, settings, system, text, temperature, maxTokens)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if strings.TrimSpace(out) == "" {
		writeErr(w, http.StatusBadGateway, "пустой ответ провайдера")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": out})
}

func (h *Handler) PostContinue(w http.ResponseWriter, r *http.Request) {
	text, words, ok := h.textInput(w, r, continueLimit)
	if !ok {
		return
	}
	settings, err := h.textSettings(w, r)
	if err != nil {
		return
	}
	words = llmassist.ContinueWords(words)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out, err := llmassist.Complete(ctx, settings, llmassist.ContinueSystem(words), text, 0, llmassist.ContinueTokens(words))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	suggestion := llmassist.LimitWords(llmassist.FinishContinuation(out, text), words)
	writeJSON(w, http.StatusOK, map[string]string{"text": llmassist.WithCommas(text, suggestion)})
}

func (h *Handler) textInput(w http.ResponseWriter, r *http.Request, limit int) (string, int, bool) {
	var body struct {
		Text  string `json:"text"`
		Words int    `json:"words"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return "", 0, false
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeErr(w, http.StatusBadRequest, "text is required")
		return "", 0, false
	}
	if utf8.RuneCountInString(text) > limit {
		writeErr(w, http.StatusRequestEntityTooLarge, "текст длиннее "+strconv.Itoa(limit)+" символов")
		return "", 0, false
	}
	if p, ok := identity.PrincipalFrom(r.Context()); ok && h.TryLLM != nil && !h.TryLLM(strconv.FormatInt(p.User.ID, 10)) {
		writeErr(w, http.StatusTooManyRequests, "слишком много запросов к ассистенту, повторите позже")
		return "", 0, false
	}
	return text, body.Words, true
}

func (h *Handler) textSettings(w http.ResponseWriter, r *http.Request) (llmassist.Settings, error) {
	settings, _, err := h.llmSettingsForRole(r.Context(), r, roleText)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
	}
	return settings, err
}
