package journalhttp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/platform/apperr"
)

func (h *Handler) createCategory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Slug      string `json:"slug"`
		Label     string `json:"label"`
		Color     string `json:"color"`
		SortOrder *int   `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "invalid JSON")
		return
	}
	c, err := h.Store.CreateCategory(r.Context(), journal.CategoryCreate{
		Slug:      body.Slug,
		Label:     body.Label,
		Color:     body.Color,
		SortOrder: body.SortOrder,
	})
	if errors.Is(err, journal.ErrBadSlug) {
		writeErr(w, 422, "slug or label required")
		return
	}
	if errors.Is(err, apperr.ErrConflict) {
		writeJSON(w, 409, c)
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	h.publishSilent(r.Context(), "category_created", c.Label, map[string]any{"category_id": c.ID, "slug": c.Slug})
	writeJSON(w, 201, c)
}

func (h *Handler) patchCategory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	var body struct {
		Label     *string `json:"label"`
		Color     *string `json:"color"`
		SortOrder *int    `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "invalid JSON")
		return
	}
	c, err := h.Store.UpdateCategory(r.Context(), id, journal.CategoryPatch{
		Label:     body.Label,
		Color:     body.Color,
		SortOrder: body.SortOrder,
	})
	if errors.Is(err, journal.ErrNotFound) {
		writeErr(w, 404, "Category not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	h.publishSilent(r.Context(), "category_updated", c.Label, map[string]any{"category_id": c.ID, "slug": c.Slug})
	writeJSON(w, 200, c)
}

func (h *Handler) deleteCategory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	var moveTo *int64
	if raw := r.URL.Query().Get("move_to"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeErr(w, 400, "invalid move_to")
			return
		}
		moveTo = &v
	} else if r.Body != nil {
		var body struct {
			MoveTo *int64 `json:"move_to"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, 400, "invalid JSON")
			return
		}
		moveTo = body.MoveTo
	}

	c, err := h.Store.GetCategory(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		writeErr(w, 404, "Category not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	err = h.Store.DeleteCategory(r.Context(), id, moveTo)
	if errors.Is(err, journal.ErrNotFound) {
		writeErr(w, 404, "Category not found")
		return
	}
	if errors.Is(err, journal.ErrCategorySelfMove) {
		writeErr(w, 422, err.Error())
		return
	}
	if errors.Is(err, journal.ErrCategoryMoveTarget) {
		writeErr(w, 404, err.Error())
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	h.publishSilent(r.Context(), "category_deleted", c.Label, map[string]any{"category_id": id, "slug": c.Slug})
	w.WriteHeader(204)
}
