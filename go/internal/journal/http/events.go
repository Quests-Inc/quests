package journalhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/kernel"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/recurrence"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

func (h *Handler) listEvents(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Store.ListEvents(r.Context())
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	tpls, err := h.Store.ListEventTemplates(r.Context())
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	now := time.Now().UTC()
	from := recurrence.CivilDate(now.AddDate(0, 0, -31))
	to := recurrence.CivilDate(now.AddDate(0, 0, 370))
	if raw := strings.TrimSpace(r.URL.Query().Get("from")); raw != "" {
		if d, err := recurrence.ParseDate(raw); err == nil {
			from = d
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("to")); raw != "" {
		if d, err := recurrence.ParseDate(raw); err == nil {
			to = d
		}
	}
	out := journal.ExpandEventsWithTemplates(rows, tpls, from, to)
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getEvent(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	o, err := h.Store.GetEvent(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, journal.EventToRead(o))
}

type eventBody struct {
	Title             string `json:"title"`
	Description       string `json:"description"`
	StartsAt          string `json:"starts_at"`
	EndsAt            string `json:"ends_at"`
	AllDay            bool   `json:"all_day"`
	Color             string `json:"color"`
	Icon              string `json:"icon"`
	CoverAttachmentID *int64 `json:"cover_attachment_id"`
	CoverFocus        *int   `json:"cover_focus"`
}

func (h *Handler) createEvent(w http.ResponseWriter, r *http.Request) {
	o, err := h.decodeEvent(r, 0)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event", err.Error())
		return
	}
	saved, err := h.Store.CreateEvent(r.Context(), o)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event", err.Error())
		return
	}
	read := journal.EventToRead(saved)
	h.publishEvent(r.Context(), "event_updated", read)
	writeJSON(w, http.StatusCreated, read)
}

func (h *Handler) patchEvent(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	o, err := h.decodeEvent(r, id)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event", err.Error())
		return
	}
	saved, linked, err := h.Store.UpdateEvent(r.Context(), o)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event", err.Error())
		return
	}
	read := journal.EventToRead(saved)
	h.publishEvent(r.Context(), "event_updated", read)
	h.publishLinkedQuests(r.Context(), linked)
	writeJSON(w, http.StatusOK, read)
}

func (h *Handler) deleteEvent(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	o, err := h.Store.GetEvent(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if err := h.Store.DeleteEvent(r.Context(), id, h.DataDir); err != nil {
		if errors.Is(err, journal.ErrNotFound) {
			httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
			return
		}
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	h.publishEvent(r.Context(), "event_deleted", journal.EventToRead(o))
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) materializeEvent(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	var body struct {
		OccurrenceDate string `json:"occurrence_date"`
		Cancelled      bool   `json:"cancelled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event", "invalid JSON")
		return
	}
	saved, err := h.Store.MaterializeEventTemplate(r.Context(), id, body.OccurrenceDate, body.Cancelled)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event", err.Error())
		return
	}
	read := journal.EventToRead(saved)
	h.publishEvent(r.Context(), "event_updated", read)
	writeJSON(w, http.StatusOK, read)
}

func (h *Handler) decodeEvent(r *http.Request, id int64) (journal.Event, error) {
	var body eventBody
	if id > 0 {
		current, err := h.Store.GetEvent(r.Context(), id)
		if err != nil {
			return journal.Event{}, err
		}
		focus := current.CoverFocus
		body = eventBody{Title: current.Title, Description: current.Description, StartsAt: current.StartsAt.Format(time.RFC3339Nano), EndsAt: current.EndsAt.Format(time.RFC3339Nano), AllDay: current.AllDay, Color: current.Color, Icon: current.Icon, CoverAttachmentID: current.CoverAttachmentID, CoverFocus: &focus}
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return journal.Event{}, errors.New("invalid JSON")
	}
	start, err := timeutil.ParseFlexible(strings.TrimSpace(body.StartsAt))
	if err != nil {
		return journal.Event{}, errors.New("не разобрать начало")
	}
	end, err := timeutil.ParseFlexible(strings.TrimSpace(body.EndsAt))
	if err != nil {
		return journal.Event{}, errors.New("не разобрать конец")
	}
	coverFocus := 50
	if body.CoverFocus != nil {
		coverFocus = journal.ClampCoverFocus(*body.CoverFocus)
	}
	return journal.Event{
		ID:                id,
		Title:             body.Title,
		Description:       body.Description,
		StartsAt:          start,
		EndsAt:            end,
		AllDay:            body.AllDay,
		Color:             body.Color,
		Icon:              body.Icon,
		CoverAttachmentID: body.CoverAttachmentID,
		CoverFocus:        coverFocus,
	}, nil
}

func (h *Handler) questToEvent(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusBadRequest, "invalid_id", "Некорректный ID")
		return
	}
	saved, err := h.Store.QuestToEvent(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "quest_not_found", "Квест не найден")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusUnprocessableEntity, "invalid_event", err.Error())
		return
	}
	read := journal.EventToRead(saved)
	h.publishEvent(r.Context(), "event_updated", read)
	writeJSON(w, http.StatusCreated, read)
}

func eventCustomIcon(o journal.Event) string {
	if o.CustomIcon != nil {
		return *o.CustomIcon
	}
	return ""
}

func (h *Handler) getEventIcon(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	o, err := h.Store.GetEvent(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
		return
	}
	custom := eventCustomIcon(o)
	if custom == "" || !kernel.SafeIconName(custom) {
		httpx.WriteErrCode(w, http.StatusNotFound, "icon_not_found", "Иконка не найдена")
		return
	}
	path := filepath.Join(h.DataDir, "event-icons", custom)
	httpx.ServeIcon(w, r, path)
}

func (h *Handler) postEventIcon(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if _, err := h.Store.GetEvent(r.Context(), id); errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
		return
	}
	raw, ext, ok := httpx.IconUpload(w, r)
	if !ok {
		return
	}
	dir := filepath.Join(h.DataDir, "event-icons")
	_ = os.MkdirAll(dir, 0o755)
	name := strconv.FormatInt(id, 10) + ext
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	saved, err := h.Store.SetEventIcon(r.Context(), id, name)
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	read := journal.EventToRead(saved)
	h.publishEvent(r.Context(), "event_updated", read)
	writeJSON(w, http.StatusOK, read)
}

func (h *Handler) deleteEventIcon(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	saved, err := h.Store.ClearEventIcon(r.Context(), id, h.DataDir)
	if errors.Is(err, journal.ErrNotFound) {
		httpx.WriteErrCode(w, http.StatusNotFound, "event_not_found", "Событие не найдено")
		return
	}
	if err != nil {
		httpx.WriteErrCode(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	read := journal.EventToRead(saved)
	h.publishEvent(r.Context(), "event_updated", read)
	writeJSON(w, http.StatusOK, read)
}

func (h *Handler) publishEvent(ctx context.Context, kind string, o journal.EventRead) {
	h.publishSilent(ctx, kind, o.Title, map[string]any{"event_id": o.ID})
}

// publishLinkedQuests wakes journal rows whose deadline was rewritten with the event.
func (h *Handler) publishLinkedQuests(ctx context.Context, ids []int64) {
	for _, id := range ids {
		qid := id
		h.publishSilent(ctx, "quest_updated", "", map[string]any{"quest_id": qid})
	}
}
