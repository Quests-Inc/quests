package journalhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
)

type eventTemplateBody struct {
	Title             string `json:"title"`
	Description       string `json:"description"`
	AllDay            bool   `json:"all_day"`
	StartTime         string `json:"start_time"`
	DurationSeconds   int    `json:"duration_seconds"`
	Color             string `json:"color"`
	Icon              string `json:"icon"`
	CoverAttachmentID *int64 `json:"cover_attachment_id"`
	CoverFocus        *int   `json:"cover_focus"`
	Recurrence        string `json:"recurrence"`
	RecurrenceStart   string `json:"recurrence_start"`
	Enabled           *bool  `json:"enabled"`
}

func (h *Handler) listEventTemplates(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Store.ListEventTemplates(r.Context())
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	out := make([]journal.EventTemplateRead, 0, len(rows))
	for _, t := range rows {
		out = append(out, journal.EventTemplateToRead(t))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getEventTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	t, err := h.Store.GetEventTemplate(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_template_not_found", "Шаблон события не найден")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, journal.EventTemplateToRead(t))
}

func (h *Handler) decodeEventTemplate(r *http.Request, id int64) (journal.EventTemplate, error) {
	enabled := true
	focus := 50
	body := eventTemplateBody{AllDay: true, StartTime: "00:00", CoverFocus: &focus, Enabled: &enabled}
	if id > 0 {
		cur, err := h.Store.GetEventTemplate(r.Context(), id)
		if err != nil {
			return journal.EventTemplate{}, err
		}
		f := cur.CoverFocus
		en := cur.Enabled
		body = eventTemplateBody{
			Title:             cur.Title,
			Description:       cur.Description,
			AllDay:            cur.AllDay,
			StartTime:         cur.StartTime,
			DurationSeconds:   cur.DurationSeconds,
			Color:             cur.Color,
			Icon:              cur.Icon,
			CoverAttachmentID: cur.CoverAttachmentID,
			CoverFocus:        &f,
			Recurrence:        cur.Recurrence,
			RecurrenceStart:   cur.RecurrenceStart,
			Enabled:           &en,
		}
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return journal.EventTemplate{}, errors.New("invalid JSON")
	}
	cf := 50
	if body.CoverFocus != nil {
		cf = journal.ClampCoverFocus(*body.CoverFocus)
	}
	en := true
	if body.Enabled != nil {
		en = *body.Enabled
	}
	return journal.EventTemplate{
		ID:                id,
		Title:             body.Title,
		Description:       body.Description,
		AllDay:            body.AllDay,
		StartTime:         body.StartTime,
		DurationSeconds:   body.DurationSeconds,
		Color:             body.Color,
		Icon:              body.Icon,
		CoverAttachmentID: body.CoverAttachmentID,
		CoverFocus:        cf,
		Recurrence:        body.Recurrence,
		RecurrenceStart:   body.RecurrenceStart,
		Enabled:           en,
	}, nil
}

func (h *Handler) createEventTemplate(w http.ResponseWriter, r *http.Request) {
	t, err := h.decodeEventTemplate(r, 0)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event_template", err.Error())
		return
	}
	saved, err := h.Store.CreateEventTemplate(r.Context(), t)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event_template", err.Error())
		return
	}
	read := journal.EventTemplateToRead(saved)
	h.publishEvent(r.Context(), "event_updated", journal.EventRead{Title: read.Title})
	writeJSON(w, http.StatusCreated, read)
}

func (h *Handler) patchEventTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	t, err := h.decodeEventTemplate(r, id)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_template_not_found", "Шаблон события не найден")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event_template", err.Error())
		return
	}
	saved, err := h.Store.UpdateEventTemplate(r.Context(), t)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_template_not_found", "Шаблон события не найден")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event_template", err.Error())
		return
	}
	read := journal.EventTemplateToRead(saved)
	h.publishEvent(r.Context(), "event_updated", journal.EventRead{Title: read.Title})
	writeJSON(w, http.StatusOK, read)
}

func (h *Handler) deleteEventTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	err = h.Store.DeleteEventTemplate(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_template_not_found", "Шаблон события не найден")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	h.publishEvent(r.Context(), "event_deleted", journal.EventRead{ID: id})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) listEventTemplateEvents(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	rows, err := h.Store.ListEventsForTemplate(r.Context(), id, 20)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	out := make([]journal.EventRead, 0, len(rows))
	for _, ev := range rows {
		out = append(out, journal.EventToRead(ev))
	}
	writeJSON(w, http.StatusOK, out)
}
