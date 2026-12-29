package httpapi

import (
	"net/http"

	"github.com/quests-inc/quests/go/internal/modelbox"
)

// getLocalModels reports host-managed local markup models (ADR-0007).
// Selection is changed only by the host administrator via QUESTS_MODEL_* or `quests-server models`.
func (s *Server) getLocalModels(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, modelbox.View(s.DataDir))
}
