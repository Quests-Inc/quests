package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

func doCatReq(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestCategoriesCRUDAndReassign(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	h := s.Handler()

	// Create two categories.
	w1 := doCatReq(t, h, http.MethodPost, "/api/categories", map[string]any{
		"label": "Расколотая Луна",
		"color": "#5a8a9a",
	})
	if w1.Code != http.StatusCreated {
		t.Fatalf("create 1: status %d: %s", w1.Code, w1.Body.String())
	}
	var c1 journal.Category
	if err := json.Unmarshal(w1.Body.Bytes(), &c1); err != nil {
		t.Fatalf("decode c1: %v", err)
	}
	if c1.Slug == "" || c1.Label != "Расколотая Луна" {
		t.Fatalf("unexpected c1: %+v", c1)
	}

	// Duplicate slug returns 409 with existing category.
	wDup := doCatReq(t, h, http.MethodPost, "/api/categories", map[string]any{
		"label": "Расколотая Луна",
	})
	if wDup.Code != http.StatusConflict {
		t.Fatalf("duplicate: status %d, want 409: %s", wDup.Code, wDup.Body.String())
	}

	w2 := doCatReq(t, h, http.MethodPost, "/api/categories", map[string]any{
		"label": "Новозёмск",
		"color": "c9a227",
	})
	if w2.Code != http.StatusCreated {
		t.Fatalf("create 2: status %d: %s", w2.Code, w2.Body.String())
	}
	var c2 journal.Category
	if err := json.Unmarshal(w2.Body.Bytes(), &c2); err != nil {
		t.Fatalf("decode c2: %v", err)
	}
	if c2.Color != "#c9a227" {
		t.Fatalf("color not normalized: %+v", c2)
	}

	// Patch label, color, sort_order.
	wPatch := doCatReq(t, h, http.MethodPatch, fmt.Sprintf("/api/categories/%d", c1.ID), map[string]any{
		"label":      "Расколотая Луна 2",
		"sort_order": 10,
	})
	if wPatch.Code != http.StatusOK {
		t.Fatalf("patch: status %d: %s", wPatch.Code, wPatch.Body.String())
	}
	var c1p journal.Category
	_ = json.Unmarshal(wPatch.Body.Bytes(), &c1p)
	if c1p.Label != "Расколотая Луна 2" || c1p.SortOrder != 10 {
		t.Fatalf("patched = %+v", c1p)
	}

	// Attach a questline and a quest to c1.
	ql, err := s.Store.Journal.CreateQuestline(t.Context(), "Кампания", "", &c1.ID, "#5a8a9a", "flag")
	if err != nil {
		t.Fatalf("create questline: %v", err)
	}
	now := timeutil.NowUTC()
	q, err := s.Store.Journal.CreateQuest(t.Context(), journal.Quest{
		Title:        "Сессия 1",
		Status:       journal.StatusActive,
		Significance: journal.SigCommon,
		CategoryID:   &c1.ID,
		QuestlineID:  &ql.ID,
		CreatedAt:    now,
		UpdatedAt:    now,
		Steps:        []journal.Step{{Title: "Подготовка", ProgressTotal: 1}},
	})
	if err != nil {
		t.Fatalf("create quest: %v", err)
	}

	// Self-move is rejected.
	if w := doCatReq(t, h, http.MethodDelete, fmt.Sprintf("/api/categories/%d?move_to=%d", c1.ID, c1.ID), nil); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("self move: status %d, want 422", w.Code)
	}

	// Delete c1 moving items to c2.
	if w := doCatReq(t, h, http.MethodDelete, fmt.Sprintf("/api/categories/%d?move_to=%d", c1.ID, c2.ID), nil); w.Code != http.StatusNoContent {
		t.Fatalf("delete with move_to: status %d: %s", w.Code, w.Body.String())
	}
	if got := questCategory(t, h, q.ID); got != c2.ID {
		t.Fatalf("quest category after move = %d, want %d", got, c2.ID)
	}
	qlAfter, err := s.Store.Journal.GetQuestline(t.Context(), ql.ID)
	if err != nil || qlAfter.CategoryID == nil || *qlAfter.CategoryID != c2.ID {
		t.Fatalf("questline category after move = %+v, want %d (err=%v)", qlAfter.CategoryID, c2.ID, err)
	}

	// Delete c2 without move_to clears category_id to NULL.
	if w := doCatReq(t, h, http.MethodDelete, fmt.Sprintf("/api/categories/%d", c2.ID), nil); w.Code != http.StatusNoContent {
		t.Fatalf("delete without move_to: status %d: %s", w.Code, w.Body.String())
	}
	qAfter, err := s.Store.Journal.GetQuest(t.Context(), q.ID)
	if err != nil || qAfter.CategoryID != nil {
		t.Fatalf("quest category after delete = %+v, want nil (err=%v)", qAfter.CategoryID, err)
	}
}
