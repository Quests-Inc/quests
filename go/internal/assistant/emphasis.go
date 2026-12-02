package assistant

import (
	"net/http"

	"github.com/quests-inc/quests/go/internal/llmassist"
)

func (h *Handler) PostEmphasis(w http.ResponseWriter, r *http.Request) {
	text, _, ok := h.textInput(w, r, maxAssistantText)
	if !ok {
		return
	}
	out, err := llmassist.Emphasize(text)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if out.Text == "" {
		writeErr(w, http.StatusBadGateway, "выделение слов ничего не вернуло")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
