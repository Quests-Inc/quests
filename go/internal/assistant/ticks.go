package assistant

import (
	"net/http"

	"github.com/quests-inc/quests/go/internal/llmassist"
)

func (h *Handler) PostTicks(w http.ResponseWriter, r *http.Request) {
	text, _, ok := h.textInput(w, r, maxAssistantText)
	if !ok {
		return
	}
	out, spans := llmassist.TickCode(text)
	writeJSON(w, http.StatusOK, map[string]any{"text": out, "spans": spans})
}
