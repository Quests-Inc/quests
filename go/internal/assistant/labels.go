package assistant

import (
	"net/http"

	"github.com/quests-inc/quests/go/internal/llmassist"
)

func (h *Handler) PostLabels(w http.ResponseWriter, r *http.Request) {
	text, _, ok := h.textInput(w, r, maxAssistantText)
	if !ok {
		return
	}
	lines, err := llmassist.LabelLines(text)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	rendered, headings, items := llmassist.RenderMarks(lines)
	if rendered == "" {
		writeErr(w, http.StatusBadGateway, "разметчик ничего не вернул")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": rendered, "headings": headings, "items": items})
}
