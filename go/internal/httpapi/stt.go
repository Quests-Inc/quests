package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/knowledge"
	knowledgehttp "github.com/quests-inc/quests/go/internal/knowledge/http"
	"github.com/quests-inc/quests/go/internal/platform/egress"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// Speech recognition is configured once on this server and called from here.
// The browser never talks to the recognizer: a page on another origin cannot
// reach a LAN address, and the key stays on the host.

type sttFile struct {
	BaseURL       string `json:"base_url"`
	Model         string `json:"model"`
	APIKey        string `json:"api_key"`
	APIKeyCleared bool   `json:"api_key_cleared,omitempty"`
	Language      string `json:"language"`
}

func (s *Server) sttPath() string {
	return filepath.Join(s.DataDir, "stt.json")
}

func (s *Server) readSTT() sttFile {
	cfg := sttFile{}
	if raw, err := os.ReadFile(s.sttPath()); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = strings.TrimSpace(os.Getenv("QUESTS_STT_BASE"))
	}
	if cfg.Model == "" {
		if m := strings.TrimSpace(os.Getenv("QUESTS_STT_MODEL")); m != "" {
			cfg.Model = m
		} else {
			cfg.Model = "whisper-1"
		}
	}
	if cfg.APIKey == "" && !cfg.APIKeyCleared {
		cfg.APIKey = strings.TrimSpace(os.Getenv("QUESTS_STT_KEY"))
	}
	if cfg.Language == "" {
		cfg.Language = strings.TrimSpace(os.Getenv("QUESTS_STT_LANG"))
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	return cfg
}

func (s *Server) writeSTT(cfg sttFile) error {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.DataDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.sttPath(), raw, 0o600)
}

// checkSTTURL accepts http and https, including a recognizer on the LAN.
// The address is stored by the person who runs this server, then called only by it.
func checkSTTURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errSTTURL
	}
	return raw, nil
}

var errSTTURL = errString("адрес распознавания: нужен http(s) без логина в ссылке")

type errString string

func (e errString) Error() string { return string(e) }

func (s *Server) getSTT(w http.ResponseWriter, r *http.Request) {
	cfg := s.readSTT()
	writeJSON(w, http.StatusOK, map[string]any{
		"base_url": cfg.BaseURL,
		"model":    cfg.Model,
		"has_key":  cfg.APIKey != "",
		"enabled":  cfg.BaseURL != "",
		"language": cfg.Language,
	})
}

// sttOrigin returns the normalized scheme://host (including port) for an URL.
func sttOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

func (s *Server) sttHTTPClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if len(via) > 0 && sttOrigin(req.URL.String()) != sttOrigin(via[0].URL.String()) {
				return errors.New("redirect to another origin refused")
			}
			return nil
		},
	}
}

func (s *Server) requireSTTOwner(w http.ResponseWriter, r *http.Request, what string) bool {
	if wsctx.UserFrom(r.Context()) == wsctx.ActorAutomation {
		writeErr(w, http.StatusForbidden, "only an owner may "+what)
		return false
	}
	if s.AuthRequired && wsctx.From(r.Context()) != identity.DefaultWorkspaceID {
		writeErr(w, http.StatusForbidden, "server STT settings are managed by the host administrator")
		return false
	}
	return s.identityHTTP().RequireOwner(w, r, what)
}

func (s *Server) putSTT(w http.ResponseWriter, r *http.Request) {
	if !s.requireSTTOwner(w, r, "configure server STT") {
		return
	}
	var in struct {
		BaseURL  string  `json:"base_url"`
		Model    string  `json:"model"`
		APIKey   *string `json:"api_key"`
		Language string  `json:"language"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	base, err := checkSTTURL(in.BaseURL)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		model = "whisper-1"
	}
	if len(model) > 100 {
		writeErr(w, http.StatusUnprocessableEntity, "модель: не длиннее 100 символов")
		return
	}
	lang, err := checkSTTLanguage(in.Language)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	cfg := s.readSTT()
	oldOrigin := sttOrigin(cfg.BaseURL)
	newOrigin := sttOrigin(base)
	cfg.BaseURL = base
	cfg.Model = model
	cfg.Language = lang
	if in.APIKey != nil {
		cfg.APIKey = strings.TrimSpace(*in.APIKey)
		cfg.APIKeyCleared = cfg.APIKey == ""
	} else if oldOrigin != newOrigin {
		// Never carry an existing API key (including env fallback) over to a different origin.
		cfg.APIKey = ""
		cfg.APIKeyCleared = true
	}
	if err := s.writeSTT(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.getSTT(w, r)
}

// checkSTTLanguage keeps an empty value ("auto-detect") or a short spoken-language
// tag ("ru", "en"); anything else is a typo waiting to confuse the recognizer.
func checkSTTLanguage(raw string) (string, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" || raw == "auto" {
		return "", nil
	}
	if len(raw) > 20 || !langRe.MatchString(raw) {
		return "", errSTTLang
	}
	return raw, nil
}

var langRe = regexp.MustCompile(`^[a-z]{2,8}(-[a-z0-9]{2,8})*$`)

var errSTTLang = errString("язык: пусто (авто) или короткий тег вроде ru/en")

// maxTranscribeBytes caps one recognition job; a voice note beyond this is a
// recording problem, not a size the recognizer should chew on.
const maxTranscribeBytes = 32 << 20

// transcribeText forwards one audio file to the configured recognizer and
// returns just its text. The key stays here: the browser never talks to the
// recognizer, a page on another origin cannot reach a LAN address.
func (s *Server) transcribeText(ctx context.Context, cfg sttFile, audio []byte, filename, lang string) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(audio); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", cfg.Model)
	if lang != "" {
		_ = mw.WriteField("language", lang)
	}
	_ = mw.Close()

	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	targetURL := cfg.BaseURL + "/v1/audio/transcriptions"
	if s.Egress != nil {
		headers := map[string]string{"Content-Type": mw.FormDataContentType()}
		if cfg.APIKey != "" {
			headers["Authorization"] = "Bearer " + cfg.APIKey
		}
		res, err := s.Egress.Do(ctx, egress.Request{
			Workspace:    wsctx.From(ctx),
			Method:       http.MethodPost,
			URL:          targetURL,
			Body:         body.Bytes(),
			Header:       headers,
			SameHostOnly: true,
		})
		if err != nil {
			return "", fmt.Errorf("распознавание недоступно: %w", err)
		}
		if res.Status >= 300 {
			return "", fmt.Errorf("распознаватель ответил %d: %s", res.Status, strings.TrimSpace(string(res.Body)))
		}
		var parsed struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(res.Body, &parsed); err != nil {
			return "", fmt.Errorf("не понял ответ распознавателя: %w", err)
		}
		return strings.TrimSpace(parsed.Text), nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := s.sttHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("распознавание недоступно: %w", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("распознаватель ответил %d: %s", resp.StatusCode, strings.TrimSpace(string(out)))
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return "", fmt.Errorf("не понял ответ распознавателя: %w", err)
	}
	return strings.TrimSpace(parsed.Text), nil
}

// postAttachmentTranscribe recognizes an already stored audio attachment: the
// bytes go straight from WebDAV to the recognizer and the draft is kept on the
// attachment card, so the note body and the transcript never drift apart.
func (s *Server) postAttachmentTranscribe(w http.ResponseWriter, r *http.Request) {
	aid, _ := strconv.ParseInt(r.PathValue("aid"), 10, 64)
	store := s.knowledgeHTTP().Store
	a, err := store.GetAttachment(r.Context(), aid)
	if errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "attachment not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !knowledgehttp.InlineAudioTypes[a.ContentTypeDetected] {
		writeErr(w, http.StatusUnsupportedMediaType, "attachment is not a playable audio file")
		return
	}
	cfg := s.readSTT()
	if cfg.BaseURL == "" {
		writeErr(w, http.StatusConflict, "распознавание не настроено")
		return
	}
	if s.WebDAV == nil || !s.WebDAV.Configured() {
		writeErr(w, http.StatusServiceUnavailable, "attachment storage is not configured")
		return
	}
	rc, err := s.WebDAV.Get(r.Context(), a.WebDAVPath)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "файл не прочитан с файлового сервера: "+err.Error())
		return
	}
	defer rc.Close()
	audio, err := io.ReadAll(io.LimitReader(rc, maxTranscribeBytes))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "файл не прочитан с файлового сервера: "+err.Error())
		return
	}
	text, err := s.transcribeText(r.Context(), cfg, audio, a.Filename, cfg.Language)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if text == "" {
		writeErr(w, http.StatusUnprocessableEntity, "пустая расшифровка")
		return
	}
	saved, updated, err := store.SetAttachmentTranscriptForRevision(r.Context(), aid, a.CurrentRevision, text)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !updated {
		writeErr(w, http.StatusConflict, "ревизия файла изменилась во время распознавания")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"text":       text,
		"attachment": knowledge.AttachmentToRead(saved),
	})
}

// deleteAttachmentTranscript drops a draft the reader discarded. Copying the
// words into a note does not call this: the player still opens the same text.
func (s *Server) deleteAttachmentTranscript(w http.ResponseWriter, r *http.Request) {
	aid, _ := strconv.ParseInt(r.PathValue("aid"), 10, 64)
	saved, err := s.knowledgeHTTP().Store.SetAttachmentTranscript(r.Context(), aid, "")
	if errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "attachment not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attachment": knowledge.AttachmentToRead(saved)})
}

// postSTTCheck pings the recognizer the way a real call would (same base, same
// key) so "Проверить" in settings answers "works" instead of guessing.
func (s *Server) postSTTCheck(w http.ResponseWriter, r *http.Request) {
	if !s.requireSTTOwner(w, r, "check server STT") {
		return
	}
	cfg := s.readSTT()
	if cfg.BaseURL == "" {
		writeErr(w, http.StatusConflict, "распознавание не настроено")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	targetURL := cfg.BaseURL + "/v1/models"
	if s.Egress != nil {
		headers := map[string]string{}
		if cfg.APIKey != "" {
			headers["Authorization"] = "Bearer " + cfg.APIKey
		}
		res, err := s.Egress.Do(ctx, egress.Request{
			Workspace:    wsctx.From(ctx),
			Method:       http.MethodGet,
			URL:          targetURL,
			Header:       headers,
			SameHostOnly: true,
		})
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": "распознавание недоступно: " + err.Error()})
			return
		}
		if res.Status >= 300 {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": fmt.Sprintf("распознаватель ответил %d", res.Status)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "detail": "соединение есть, модель: " + cfg.Model})
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := s.sttHTTPClient().Do(req)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": "распознавание недоступно: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": fmt.Sprintf("распознаватель ответил %d", resp.StatusCode)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "detail": "соединение есть, модель: " + cfg.Model})
}
