package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/knowledge"
	knowledgehttp "github.com/quests-inc/quests/go/internal/knowledge/http"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// Speech recognition is a host-level integration (ADR-0007): configured strictly
// by the host administrator via QUESTS_STT_* environment variables or the
// `quests-server stt` CLI, never via HTTP write endpoints. Requests use a
// dedicated client with a 3m default timeout and automatic direct connections
// for loopback/LAN/Docker targets — never the untrusted workspace platform/egress.

// DefaultSTTTimeout is the default transcription timeout when QUESTS_STT_TIMEOUT is unset.
const DefaultSTTTimeout = 3 * time.Minute

type sttFile struct {
	BaseURL       string `json:"base_url"`
	Model         string `json:"model"`
	APIKey        string `json:"api_key"`
	APIKeyCleared bool   `json:"api_key_cleared,omitempty"`
	Language      string `json:"language"`
}

// STTConfig is the effective host-level STT configuration.
type STTConfig struct {
	BaseURL  string
	Model    string
	APIKey   string
	Language string
	Proxy    string
	NoProxy  string
	Timeout  time.Duration
}

// STTFilePath returns the path to the host-owned stt.json file.
func STTFilePath(dataDir string) string {
	return filepath.Join(dataDir, "stt.json")
}

func (s *Server) sttPath() string {
	return STTFilePath(s.DataDir)
}

// ReadSTTFile loads only the persisted stt.json copy (without env overrides).
func ReadSTTFile(dataDir string) (STTConfig, bool, error) {
	if dataDir == "" {
		return STTConfig{}, false, nil
	}
	raw, err := os.ReadFile(STTFilePath(dataDir))
	if os.IsNotExist(err) {
		return STTConfig{}, false, nil
	}
	if err != nil {
		return STTConfig{}, false, err
	}
	var f sttFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return STTConfig{}, true, err
	}
	return STTConfig{
		BaseURL:  strings.TrimRight(strings.TrimSpace(f.BaseURL), "/"),
		Model:    strings.TrimSpace(f.Model),
		APIKey:   strings.TrimSpace(f.APIKey),
		Language: strings.TrimSpace(f.Language),
	}, true, nil
}

// WriteSTTFile persists host-level STT settings to data/stt.json (mode 0600).
// Intended for the host admin CLI (`quests-server stt`).
func WriteSTTFile(dataDir string, cfg STTConfig) error {
	f := sttFile{
		BaseURL:       strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		Model:         strings.TrimSpace(cfg.Model),
		APIKey:        strings.TrimSpace(cfg.APIKey),
		APIKeyCleared: strings.TrimSpace(cfg.APIKey) == "",
		Language:      strings.TrimSpace(cfg.Language),
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(STTFilePath(dataDir), raw, 0o600)
}

// ReadSTTConfig resolves the effective STT settings with precedence:
// environment variable > saved data/stt.json > built-in default (ADR-0007).
func ReadSTTConfig(dataDir string) STTConfig {
	cfg, _, _ := ReadSTTFile(dataDir)
	savedOrigin := sttOrigin(cfg.BaseURL)

	if envBase := strings.TrimRight(strings.TrimSpace(os.Getenv("QUESTS_STT_BASE")), "/"); envBase != "" {
		if savedOrigin != "" && sttOrigin(envBase) != savedOrigin {
			// Never send a key saved for a different origin to the env-configured endpoint.
			cfg.APIKey = ""
		}
		cfg.BaseURL = envBase
	}
	if envModel := strings.TrimSpace(os.Getenv("QUESTS_STT_MODEL")); envModel != "" {
		cfg.Model = envModel
	}
	if cfg.Model == "" {
		cfg.Model = "whisper-1"
	}
	if envKey := strings.TrimSpace(os.Getenv("QUESTS_STT_KEY")); envKey != "" {
		cfg.APIKey = envKey
	}
	if envLang := strings.TrimSpace(os.Getenv("QUESTS_STT_LANG")); envLang != "" {
		if strings.EqualFold(envLang, "auto") {
			cfg.Language = ""
		} else {
			cfg.Language = envLang
		}
	}
	cfg.Proxy = strings.TrimSpace(os.Getenv("QUESTS_STT_PROXY"))
	cfg.NoProxy = joinCommaNonEmpty(
		strings.TrimSpace(os.Getenv("QUESTS_STT_NO_PROXY")),
		strings.TrimSpace(os.Getenv("NO_PROXY")),
		strings.TrimSpace(os.Getenv("no_proxy")),
	)
	cfg.Timeout = DefaultSTTTimeout
	if raw := strings.TrimSpace(os.Getenv("QUESTS_STT_TIMEOUT")); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
			cfg.Timeout = time.Duration(secs) * time.Second
		}
	}
	return cfg
}

func joinCommaNonEmpty(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

func (s *Server) readSTT() STTConfig {
	return ReadSTTConfig(s.DataDir)
}

// CheckSTTURL accepts http and https, including a recognizer on the LAN or Docker network.
func CheckSTTURL(raw string) (string, error) {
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

// getSTT reports whether host-level speech recognition is enabled without exposing
// internal host/LAN URLs to workspace users (ADR-0007).
func (s *Server) getSTT(w http.ResponseWriter, r *http.Request) {
	cfg := s.readSTT()
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":    cfg.BaseURL != "",
		"model":      cfg.Model,
		"language":   cfg.Language,
		"has_key":    cfg.APIKey != "",
		"managed_by": "host",
	})
}

// sttOrigin returns the normalized scheme://host (including port) for an URL.
func sttOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

// shouldBypassSTTProxy reports whether host should connect directly without using
// QUESTS_STT_PROXY: loopback, private/LAN/CGNAT/link-local IPs, single-label Docker
// service names, localhost/host.docker.internal/*.local/*.internal, and explicit
// NO_PROXY entries.
func shouldBypassSTTProxy(host, noProxy string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return true
	}
	if a, err := netip.ParseAddr(host); err == nil {
		a = a.WithZone("").Unmap()
		if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsUnspecified() {
			return true
		}
		if netip.MustParsePrefix("100.64.0.0/10").Contains(a) {
			return true
		}
	} else {
		if host == "localhost" || host == "host.docker.internal" ||
			strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
			!strings.Contains(host, ".") {
			return true
		}
	}
	return matchNoProxyList(host, noProxy)
}

func matchNoProxyList(host, raw string) bool {
	if raw == "" {
		return false
	}
	ip, ipErr := netip.ParseAddr(host)
	if ipErr == nil {
		ip = ip.WithZone("").Unmap()
	}
	for _, item := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		entry := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(item), "."))
		if entry == "" {
			continue
		}
		if entry == "*" {
			return true
		}
		// Strip optional port from entry if it is not an IPv6 literal/CIDR.
		if !strings.Contains(entry, "/") {
			if h, _, err := net.SplitHostPort(entry); err == nil && h != "" {
				entry = h
			}
		}
		if ipErr == nil {
			if strings.Contains(entry, "/") {
				if pre, err := netip.ParsePrefix(entry); err == nil && pre.Contains(ip) {
					return true
				}
			} else if a, err := netip.ParseAddr(entry); err == nil && a.WithZone("").Unmap() == ip {
				return true
			}
			continue
		}
		if entry == host {
			return true
		}
		if suf, ok := strings.CutPrefix(entry, "*."); ok && (host == suf || strings.HasSuffix(host, "."+suf)) {
			return true
		}
		if suf, ok := strings.CutPrefix(entry, "."); ok && (host == suf || strings.HasSuffix(host, "."+suf)) {
			return true
		}
	}
	return false
}

func sttProxyFunc(proxyRaw, noProxy string) func(*http.Request) (*url.URL, error) {
	if proxyRaw == "" {
		return nil
	}
	pu, err := url.Parse(proxyRaw)
	if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Hostname() == "" {
		return nil
	}
	return func(req *http.Request) (*url.URL, error) {
		if req != nil && req.URL != nil && shouldBypassSTTProxy(req.URL.Hostname(), noProxy) {
			return nil, nil
		}
		return pu, nil
	}
}

func (s *Server) sttHTTPClient(cfg STTConfig, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = DefaultSTTTimeout
	}
	tr := &http.Transport{
		Proxy:               sttProxyFunc(cfg.Proxy, cfg.NoProxy),
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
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
	return s.identityHTTP().RequireOwner(w, r, what)
}

// CheckSTTLanguage keeps an empty value ("auto-detect") or a short spoken-language
// tag ("ru", "en"); anything else is a typo waiting to confuse the recognizer.
func CheckSTTLanguage(raw string) (string, error) {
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

// transcribeText forwards one audio file to the host-configured recognizer and
// returns just its text.
func (s *Server) transcribeText(ctx context.Context, cfg STTConfig, audio []byte, filename, lang string) (string, error) {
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

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultSTTTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	targetURL := cfg.BaseURL + "/v1/audio/transcriptions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := s.sttHTTPClient(cfg, timeout).Do(req)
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

// postSTTCheck pings the host-configured recognizer (GET /v1/models) so
// "Проверить" in settings answers whether the service is reachable.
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := s.sttHTTPClient(cfg, 10*time.Second).Do(req)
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
