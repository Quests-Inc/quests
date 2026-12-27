package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestQuestDedupeKeyIdempotencyAndConflicts(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	h := s.Handler()

	do := func(method, path string, body map[string]any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	// Empty / whitespace dedupe_key is normalized to NULL and does not dedupe.
	if w := do(http.MethodPost, "/api/quests", map[string]any{"title": "empty1", "dedupe_key": "   "}); w.Code != http.StatusCreated {
		t.Fatalf("empty dedupe_key #1: got %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPost, "/api/quests", map[string]any{"title": "empty2", "dedupe_key": ""}); w.Code != http.StatusCreated {
		t.Fatalf("empty dedupe_key #2: got %d %s", w.Code, w.Body.String())
	}

	// Overlong dedupe_key is rejected.
	if w := do(http.MethodPost, "/api/quests", map[string]any{"title": "long", "dedupe_key": strings.Repeat("a", 201)}); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("long dedupe_key: got %d want 422 (%s)", w.Code, w.Body.String())
	}

	// First create with dedupe_key -> 201 Created.
	w1 := do(http.MethodPost, "/api/quests", map[string]any{
		"title":       "Зарядить A36",
		"description": "battery 28%",
		"dedupe_key":  "  device:a36:low  ",
	})
	if w1.Code != http.StatusCreated {
		t.Fatalf("first create: got %d %s", w1.Code, w1.Body.String())
	}
	var q1 struct {
		ID        int64  `json:"id"`
		Title     string `json:"title"`
		DedupeKey string `json:"dedupe_key"`
	}
	if err := json.Unmarshal(w1.Body.Bytes(), &q1); err != nil {
		t.Fatalf("decode q1: %v", err)
	}
	if q1.DedupeKey != "device:a36:low" {
		t.Fatalf("dedupe_key not trimmed: %q", q1.DedupeKey)
	}

	// Second create with same key -> 200 OK, existing quest returned untouched.
	w2 := do(http.MethodPost, "/api/quests", map[string]any{
		"title":       "Новое название",
		"description": "battery 20%",
		"dedupe_key":  "device:a36:low",
	})
	if w2.Code != http.StatusOK {
		t.Fatalf("duplicate create: got %d want 200 (%s)", w2.Code, w2.Body.String())
	}
	if got := w2.Header().Get("X-Quest-Created"); got != "false" {
		t.Fatalf("X-Quest-Created: got %q want %q", got, "false")
	}
	var q2 struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &q2); err != nil {
		t.Fatalf("decode q2: %v", err)
	}
	if q2.ID != q1.ID || q2.Title != "Зарядить A36" {
		t.Fatalf("duplicate create mismatch: got %+v want id=%d title=%q", q2, q1.ID, q1.Title)
	}

	// GET /api/quests?dedupe_key=... filters properly.
	wl := do(http.MethodGet, "/api/quests?dedupe_key=device:a36:low", nil)
	if wl.Code != http.StatusOK {
		t.Fatalf("list by dedupe_key: got %d %s", wl.Code, wl.Body.String())
	}
	var listed []struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(wl.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != q1.ID {
		t.Fatalf("list by dedupe_key: got %+v want [%d]", listed, q1.ID)
	}

	q1URL := "/api/quests/" + strconv.FormatInt(q1.ID, 10)

	// Frozen quest still holds the key.
	if w := do(http.MethodPatch, q1URL, map[string]any{"status": "frozen"}); w.Code != http.StatusOK {
		t.Fatalf("freeze q1: got %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPost, "/api/quests", map[string]any{"title": "dup while frozen", "dedupe_key": "device:a36:low"}); w.Code != http.StatusOK {
		t.Fatalf("create while frozen: got %d want 200 (%s)", w.Code, w.Body.String())
	}

	// Completing q1 frees the key.
	if w := do(http.MethodPatch, q1URL, map[string]any{"status": "completed"}); w.Code != http.StatusOK {
		t.Fatalf("complete q1: got %d %s", w.Code, w.Body.String())
	}
	w3 := do(http.MethodPost, "/api/quests", map[string]any{"title": "Зарядить A36 снова", "dedupe_key": "device:a36:low"})
	if w3.Code != http.StatusCreated {
		t.Fatalf("create after complete: got %d want 201 (%s)", w3.Code, w3.Body.String())
	}
	var q3 struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(w3.Body.Bytes(), &q3)
	if q3.ID == q1.ID {
		t.Fatalf("expected new quest id after complete, got %d", q3.ID)
	}

	// Reactivating q1 while q3 is active -> 409 Conflict.
	if w := do(http.MethodPatch, q1URL, map[string]any{"status": "active"}); w.Code != http.StatusConflict {
		t.Fatalf("reactivate q1 while q3 active: got %d want 409 (%s)", w.Code, w.Body.String())
	}

	// Trashing q3 frees the key.
	q3URL := "/api/quests/" + strconv.FormatInt(q3.ID, 10)
	if w := do(http.MethodDelete, q3URL, nil); w.Code != http.StatusNoContent {
		t.Fatalf("trash q3: got %d %s", w.Code, w.Body.String())
	}
	w4 := do(http.MethodPost, "/api/quests", map[string]any{"title": "Зарядить A36 после корзины", "dedupe_key": "device:a36:low"})
	if w4.Code != http.StatusCreated {
		t.Fatalf("create after trash: got %d want 201 (%s)", w4.Code, w4.Body.String())
	}

	// Restoring q3 while q4 is active -> 409 Conflict.
	if w := do(http.MethodPost, "/api/trash/quests/"+strconv.FormatInt(q3.ID, 10)+"/restore", nil); w.Code != http.StatusConflict {
		t.Fatalf("restore q3 while q4 active: got %d want 409 (%s)", w.Code, w.Body.String())
	}
}
