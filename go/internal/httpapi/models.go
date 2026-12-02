package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/quests-inc/quests/go/internal/modelbox"
)

func (s *Server) getLocalModels(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, modelbox.View(s.DataDir))
}

func (s *Server) putLocalModels(w http.ResponseWriter, r *http.Request) {
	var sel modelbox.Selection
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&sel); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := modelbox.Save(s.DataDir, sel); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.getLocalModels(w, r)
}
