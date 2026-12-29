package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/quests-inc/quests/go/internal/platform/egress"
)

// newSTTServer wires the attachment harness with a data dir, so the STT config
// file has somewhere to live during the test.
func newSTTServer(t *testing.T, davURL string) (*Server, http.Handler) {
	t.Helper()
	s := newAttachmentServer(t, davURL, fakeClamd(t, "stream: OK"), 0)
	s.DataDir = t.TempDir()
	return s, s.Handler()
}

// fakeRecognizer answers like an OpenAI-compatible /v1/audio/transcriptions and /v1/models.
func fakeRecognizer(t *testing.T, wantKey, text string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wantKey != "" && r.Header.Get("Authorization") != "Bearer "+wantKey {
			http.Error(w, "bad key", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		lang := r.FormValue("language")
		if lang == "klingon" {
			http.Error(w, "unknown language", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text": ` + fmt.Sprintf("%q", text+langSuffix(lang)) + `}`))
	}))
}

func langSuffix(lang string) string {
	if lang == "" {
		return ""
	}
	return " [" + lang + "]"
}

func TestAttachmentTranscribeSavesDraftAndIgnoresWorkspaceEgress(t *testing.T) {
	dav := newFakeDAV()
	t.Cleanup(dav.Close)
	rec := fakeRecognizer(t, "sec-rect", "расшифровано")
	t.Cleanup(rec.Close)
	s, h := newSTTServer(t, dav.URL)
	// Even with workspace egress completely disabled (ModeOff), host-level STT must work.
	s.Egress = egress.New(egress.Policy{Mode: egress.ModeOff}, nil)
	qid := seedQuest(t, s)

	audio := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x01"), bytes.Repeat([]byte{0}, 64)...)
	up := postFile(t, h, fmt.Sprintf("/api/quests/%d/attachments", qid), "voice.mp3", "", audio)
	if up.Code != http.StatusCreated {
		t.Fatalf("upload = %d %s", up.Code, up.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(up.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	aid := int64(created["id"].(float64))

	if err := WriteSTTFile(s.DataDir, STTConfig{BaseURL: rec.URL, APIKey: "sec-rect", Language: "ru"}); err != nil {
		t.Fatal(err)
	}

	// GET /api/stt returns host-managed metadata without exposing internal base_url.
	getRes := doJSON(t, h, http.MethodGet, "/api/stt", nil, nil)
	if getRes.Code != http.StatusOK {
		t.Fatalf("get stt = %d %s", getRes.Code, getRes.Body.String())
	}
	var sttView map[string]any
	if err := json.Unmarshal(getRes.Body.Bytes(), &sttView); err != nil {
		t.Fatal(err)
	}
	if _, leaked := sttView["base_url"]; leaked {
		t.Fatalf("base_url must not be exposed by GET /api/stt: %v", sttView)
	}
	if sttView["enabled"] != true || sttView["managed_by"] != "host" {
		t.Fatalf("unexpected GET /api/stt view: %v", sttView)
	}

	// PUT /api/stt is not allowed: STT is host-managed only (ADR-0007).
	putReq := httptest.NewRequest(http.MethodPut, "/api/stt", strings.NewReader(`{"base_url":"http://evil"}`))
	putRec := httptest.NewRecorder()
	h.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT /api/stt = %d, want 405", putRec.Code)
	}

	// POST /api/stt/check is no longer on the public user API (moved to admin plane, quest=757/758).
	chk := doJSON(t, h, http.MethodPost, "/api/stt/check", nil, nil)
	if chk.Code != http.StatusNotFound && chk.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/stt/check = %d, want 404/405", chk.Code)
	}
	if ok, detail := CheckSTT(t.Context(), ReadSTTConfig(s.DataDir)); !ok {
		t.Fatalf("CheckSTT failed: %s", detail)
	}

	tr := doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/attachments/%d/transcribe", aid), nil, nil)
	if tr.Code != http.StatusOK {
		t.Fatalf("transcribe = %d %s", tr.Code, tr.Body.String())
	}
	var out struct {
		Text       string         `json:"text"`
		Attachment map[string]any `json:"attachment"`
	}
	if err := json.Unmarshal(tr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Text != "расшифровано [ru]" {
		t.Fatalf("text = %q", out.Text)
	}
	if draft, _ := out.Attachment["transcript"].(string); draft != out.Text {
		t.Fatalf("attachment transcript = %v", out.Attachment["transcript"])
	}

	list := httptest.NewRecorder()
	h.ServeHTTP(list, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/quests/%d/attachments", qid), nil))
	var rows []map[string]any
	if err := json.Unmarshal(list.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if draft, _ := rows[0]["transcript"].(string); draft != out.Text {
		t.Fatalf("listed transcript = %v", rows[0]["transcript"])
	}

	del := httptest.NewRecorder()
	h.ServeHTTP(del, httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/attachments/%d/transcript", aid), nil))
	if del.Code != http.StatusOK {
		t.Fatalf("clear = %d %s", del.Code, del.Body.String())
	}
	var cleared struct {
		Attachment map[string]any `json:"attachment"`
	}
	if err := json.Unmarshal(del.Body.Bytes(), &cleared); err != nil {
		t.Fatal(err)
	}
	if _, present := cleared.Attachment["transcript"]; present {
		t.Fatalf("transcript still present after clear: %v", cleared.Attachment["transcript"])
	}
}

func TestSTTProxyBypassForLocalAndDockerHosts(t *testing.T) {
	for _, direct := range []string{
		"127.0.0.1", "::1", "localhost", "host.docker.internal",
		"quests-tinyasr", "whisper", "stt.local", "stt.internal",
		"192.168.1.50", "10.0.0.5", "172.18.0.4", "100.64.1.2",
	} {
		if !shouldBypassSTTProxy(direct, "") {
			t.Errorf("%q must bypass STT proxy automatically", direct)
		}
	}
	if shouldBypassSTTProxy("stt.84-38-180-123.sslip.io", "") {
		t.Errorf("public host must not bypass STT proxy by default")
	}
	if !shouldBypassSTTProxy("stt.84-38-180-123.sslip.io", "*.sslip.io") {
		t.Errorf("NO_PROXY wildcard must bypass STT proxy")
	}
}

func TestSTTConfigEnvPrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := WriteSTTFile(dir, STTConfig{BaseURL: "http://saved:8095", Model: "small", APIKey: "saved-key", Language: "en"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QUESTS_STT_BASE", "https://env.example.org")
	t.Setenv("QUESTS_STT_MODEL", "large-v3")
	t.Setenv("QUESTS_STT_LANG", "ru")
	cfg := ReadSTTConfig(dir)
	if cfg.BaseURL != "https://env.example.org" || cfg.Model != "large-v3" || cfg.Language != "ru" {
		t.Fatalf("env did not override saved file: %+v", cfg)
	}
	if cfg.APIKey != "" {
		t.Fatalf("saved API key must not be sent to a different env origin: %q", cfg.APIKey)
	}
}

func TestAttachmentTranscribeRejectsNonAudio(t *testing.T) {
	dav := newFakeDAV()
	t.Cleanup(dav.Close)
	s, h := newSTTServer(t, dav.URL)
	qid := seedQuest(t, s)
	png := postFile(t, h, fmt.Sprintf("/api/quests/%d/attachments", qid), "pic.png", "", tinyPNG)
	var pic map[string]any
	if err := json.Unmarshal(png.Body.Bytes(), &pic); err != nil {
		t.Fatal(err)
	}
	refused := doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/attachments/%d/transcribe", int64(pic["id"].(float64))), nil, nil)
	if refused.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("png transcribe = %d %s", refused.Code, refused.Body.String())
	}
}

func TestAttachmentTranscribeNeedsConfig(t *testing.T) {
	dav := newFakeDAV()
	t.Cleanup(dav.Close)
	s, h := newSTTServer(t, dav.URL)
	qid := seedQuest(t, s)
	audio := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x01"), bytes.Repeat([]byte{0}, 64)...)
	up := postFile(t, h, fmt.Sprintf("/api/quests/%d/attachments", qid), "voice.mp3", "", audio)
	var m map[string]any
	if err := json.Unmarshal(up.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if got := doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/attachments/%d/transcribe", int64(m["id"].(float64))), nil, nil); got.Code != http.StatusConflict {
		t.Fatalf("unconfigured transcribe = %d %s", got.Code, got.Body.String())
	}
}

func TestSTTLanguageValidation(t *testing.T) {
	if _, err := CheckSTTLanguage("не язык"); err == nil {
		t.Fatalf("bad language must fail")
	}
	if got, err := CheckSTTLanguage("auto"); err != nil || got != "" {
		t.Fatalf("auto = %q, %v; want empty", got, err)
	}
	if got, err := CheckSTTLanguage("RU"); err != nil || got != "ru" {
		t.Fatalf("RU = %q, %v; want ru", got, err)
	}
}

// The transcript belongs to the card and dies with the content it describes.
func TestTranscriptClearedOnNewRevision(t *testing.T) {
	dav := newFakeDAV()
	t.Cleanup(dav.Close)
	s, h := newSTTServer(t, dav.URL)
	qid := seedQuest(t, s)
	audio := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x01"), bytes.Repeat([]byte{0}, 64)...)
	up := postFile(t, h, fmt.Sprintf("/api/quests/%d/attachments", qid), "voice.mp3", "", audio)
	var m map[string]any
	if err := json.Unmarshal(up.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	aid := int64(m["id"].(float64))

	if _, err := s.knowledgeHTTP().Store.SetAttachmentTranscript(t.Context(), aid, "черновик"); err != nil {
		t.Fatal(err)
	}
	audio2 := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x02"), bytes.Repeat([]byte{1}, 64)...)
	rev := postFile(t, h, fmt.Sprintf("/api/quests/%d/attachments/%d/revisions", qid, aid), "take2.mp3", "", audio2)
	if rev.Code != http.StatusCreated {
		t.Fatalf("revision = %d %s", rev.Code, rev.Body.String())
	}
	got, err := s.knowledgeHTTP().Store.GetAttachment(t.Context(), aid)
	if err != nil {
		t.Fatal(err)
	}
	if got.Transcript != "" {
		t.Fatalf("transcript survived a new revision: %q", got.Transcript)
	}
	if got.CurrentRevision != 2 {
		t.Fatalf("revision = %d", got.CurrentRevision)
	}
}
