package adminapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quests-inc/quests/go/internal/platform/egress"
	"github.com/quests-inc/quests/go/internal/platform/health"
	"github.com/quests-inc/quests/go/internal/platform/limits"
)

func doAdmin(t *testing.T, h http.Handler, method, path, body string, headers map[string]string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAdminAuthAndCSRF(t *testing.T) {
	reg := health.New()
	reg.SetProbe("db", "ok", "pg17")
	srv := &Server{
		Version: "test-1.0",
		DataDir: t.TempDir(),
		Token:   "super-secret-admin-token",
		Health:  reg,
	}
	h := srv.Handler()

	// Unauthenticated request to protected endpoint -> 401.
	if w := doAdmin(t, h, http.MethodGet, "/admin/api/health", "", nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauth health = %d, want 401", w.Code)
	}

	// Login without X-Quests-Admin header -> 403 CSRF guard.
	if w := doAdmin(t, h, http.MethodPost, "/admin/api/login", `{"token":"super-secret-admin-token"}`, nil, nil); w.Code != http.StatusForbidden {
		t.Fatalf("login without CSRF header = %d, want 403", w.Code)
	}

	// Login with wrong token -> 401.
	if w := doAdmin(t, h, http.MethodPost, "/admin/api/login", `{"token":"wrong"}`, map[string]string{"X-Quests-Admin": "1"}, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d, want 401", w.Code)
	}

	// Login with right token -> 200 + HttpOnly SameSite=Strict cookie.
	login := doAdmin(t, h, http.MethodPost, "/admin/api/login", `{"token":"super-secret-admin-token"}`, map[string]string{"X-Quests-Admin": "1"}, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login = %d %s", login.Code, login.Body.String())
	}
	cookies := login.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != adminSessionCookie || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly session cookie, got %+v", cookies)
	}

	// Cookie authenticates GET /admin/api/health and returns full component snapshot.
	w := doAdmin(t, h, http.MethodGet, "/admin/api/health", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("health with cookie = %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"pg17"`) {
		t.Fatalf("admin health should include full db detail: %s", w.Body.String())
	}

	// Bearer token works without cookie or CSRF header.
	w2 := doAdmin(t, h, http.MethodGet, "/admin/api/health", "", map[string]string{"Authorization": "Bearer super-secret-admin-token"}, nil)
	if w2.Code != http.StatusOK {
		t.Fatalf("health with bearer = %d", w2.Code)
	}

	// Embedded UI is served at /.
	ui := doAdmin(t, h, http.MethodGet, "/", "", nil, nil)
	if ui.Code != http.StatusOK || !strings.Contains(ui.Body.String(), "Quests Admin") {
		t.Fatalf("embedded UI = %d", ui.Code)
	}
}

func TestAdminSTTModelsLimitsAndEgress(t *testing.T) {
	dir := t.TempDir()
	modelsDir := t.TempDir()
	t.Setenv("QUESTS_MODELS_DIR", modelsDir)
	if err := os.MkdirAll(filepath.Join(modelsDir, "punct", "rupunct"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelsDir, "punct", "rupunct", "config.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	limits.Configure(dir)
	t.Cleanup(func() { limits.Configure("") })

	rec := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(rec.Close)

	eg := egress.New(egress.Policy{Mode: egress.ModeAllowlist, Allow: []string{"api.github.com"}, NoProxy: []string{"localhost"}}, nil)
	srv := &Server{
		Version: "test",
		DataDir: dir,
		Health:  health.New(),
		Egress:  eg,
	}
	h := srv.Handler()
	hdr := map[string]string{"X-Quests-Admin": "1"}

	// STT save + check + clear.
	if w := doAdmin(t, h, http.MethodPut, "/admin/api/stt", `{"base_url":"`+rec.URL+`","model":"tiny","language":"ru"}`, hdr, nil); w.Code != http.StatusOK {
		t.Fatalf("put stt = %d %s", w.Code, w.Body.String())
	}
	if w := doAdmin(t, h, http.MethodPost, "/admin/api/stt/check", "", hdr, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("check stt = %d %s", w.Code, w.Body.String())
	}
	if w := doAdmin(t, h, http.MethodDelete, "/admin/api/stt", "", hdr, nil); w.Code != http.StatusOK {
		t.Fatalf("delete stt = %d", w.Code)
	}

	// Local models save + get.
	if w := doAdmin(t, h, http.MethodPut, "/admin/api/models", `{"punct":"rupunct"}`, hdr, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"rupunct"`) {
		t.Fatalf("put models = %d %s", w.Code, w.Body.String())
	}

	// Limits set + reset.
	if w := doAdmin(t, h, http.MethodPut, "/admin/api/limits/values_own", `{"value":48}`, hdr, nil); w.Code != http.StatusOK {
		t.Fatalf("put limit = %d %s", w.Code, w.Body.String())
	}
	if w := doAdmin(t, h, http.MethodDelete, "/admin/api/limits/values_own", "", hdr, nil); w.Code != http.StatusOK {
		t.Fatalf("delete limit = %d %s", w.Code, w.Body.String())
	}

	// Egress policy view.
	egRes := doAdmin(t, h, http.MethodGet, "/admin/api/egress", "", nil, nil)
	if egRes.Code != http.StatusOK {
		t.Fatalf("get egress = %d %s", egRes.Code, egRes.Body.String())
	}
	var egBody map[string]any
	if err := json.Unmarshal(egRes.Body.Bytes(), &egBody); err != nil {
		t.Fatal(err)
	}
	pol, _ := egBody["policy"].(map[string]any)
	if pol["mode"] != "allowlist" {
		t.Fatalf("egress policy = %+v", pol)
	}
}
