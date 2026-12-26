package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEntityReferenceHintsReadAndWrite(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	h := s.Handler()
	request := func(method, path, body string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	created := request(http.MethodPost, "/api/quests", `{"title":"[[broken]]","description":"note=999999 `+"`note=888888`"+`","steps":[{"title":"step","description":"[[17]]"}]}`)
	hints, ok := created["hints"].([]any)
	if !ok || len(hints) != 3 {
		t.Fatalf("create hints: %+v", created)
	}
	path := fmt.Sprintf("/api/quests/%.0f", created["id"])
	fetched := request(http.MethodGet, path, "")
	if len(fetched["hints"].([]any)) != 3 {
		t.Fatalf("read hints: %+v", fetched)
	}
	clean := request(http.MethodPatch, path, `{"title":"clean","description":"`+"`[[ok]] note=999999`"+`"}`)
	// The existing step still has its own warning, with its precise field path.
	hs := clean["hints"].([]any)
	if len(hs) != 1 || hs[0].(map[string]any)["field"] != "steps[0].description" {
		t.Fatalf("remaining step hint: %+v", hs)
	}
}

func TestReferenceTextFieldsExcludePrivateAndCodeSettings(t *testing.T) {
	fields := referenceTextFields(map[string]any{"note": map[string]any{"is_private": true, "description": "[[secret]]"}, "check_command": "[[code]]", "steps": []any{map[string]any{"description": "[[visible]]"}}}, "")
	if len(fields) != 1 || fields[0].Field != "steps[0].description" {
		t.Fatalf("fields: %+v", fields)
	}
}
