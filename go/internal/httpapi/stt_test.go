package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newSTTServer wires the attachment harness with a data dir, so the STT config
// file has somewhere to live during the test.
func newSTTServer(t *testing.T, davURL string) (*Server, http.Handler) {
	t.Helper()
	s := newAttachmentServer(t, davURL, fakeClamd(t, "stream: OK"), 0)
	s.DataDir = t.TempDir()
	return s, s.Handler()
}

// fakeRecognizer answers like an OpenAI-compatible /v1/audio/transcriptions.
func fakeRecognizer(t *testing.T, wantKey, text string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}
		if wantKey != "" && r.Header.Get("Authorization") != "Bearer "+wantKey {
			http.Error(w, "bad key", http.StatusUnauthorized)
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

func putSTT(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPut, "/api/stt", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAttachmentTranscribeSavesDraft(t *testing.T) {
	dav := newFakeDAV()
	t.Cleanup(dav.Close)
	rec := fakeRecognizer(t, "sec-rect", "расшифровано")
	t.Cleanup(rec.Close)
	s, h := newSTTServer(t, dav.URL)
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

	if cfg := putSTT(t, h, fmt.Sprintf(`{"base_url": %q, "api_key": "sec-rect", "language": "ru"}`, rec.URL)); cfg.Code != 200 {
		t.Fatalf("put stt = %d %s", cfg.Code, cfg.Body.String())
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
	dav := newFakeDAV()
	t.Cleanup(dav.Close)
	_, h := newSTTServer(t, dav.URL)
	if bad := putSTT(t, h, `{"base_url": "http://x", "language": "не язык"}`); bad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad language = %d %s", bad.Code, bad.Body.String())
	}
	auto := putSTT(t, h, `{"base_url": "http://x", "language": "auto"}`)
	if auto.Code != 200 {
		t.Fatalf("auto = %d %s", auto.Code, auto.Body.String())
	}
	var cfg map[string]any
	if err := json.Unmarshal(auto.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if lang, _ := cfg["language"].(string); lang != "" {
		t.Fatalf("auto stored as %q, want empty", lang)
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
