package llmassist

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	continueWordsDefault = 3
	continueWordsMax     = 8
)

// Complete asks the chat model for one short plain-text answer.
// This is the text role (continuation, summary, facts): reasoning stays off for every
// provider. A model that does not think ignores the switch; one that rejects it is asked again
// without the switch.
func Complete(ctx context.Context, settings Settings, system, user string, temperature float64, maxTokens int) (string, error) {
	if settings.APIKey == "" && !settings.Local {
		return "", llmErrf("нужен ключ LLM: задайте провайдера и ключ в «Настройки → Ассистент»")
	}
	if settings.BaseURL == "" || settings.Model == "" {
		return "", llmErrf("не задан адрес или модель провайдера")
	}
	payload := map[string]any{
		"model": settings.Model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	}
	endpoint := settings.BaseURL + "/chat/completions"
	if settings.Local {
		// Native Ollama route. Its OpenAI route would spend max_tokens on reasoning.
		endpoint = localChatURL(settings.BaseURL)
		payload["stream"] = false
		payload["think"] = false
		payload["options"] = map[string]any{"temperature": temperature, "num_predict": maxTokens}
	} else {
		payload["temperature"] = temperature
		payload["max_tokens"] = maxTokens
		// "think" is the native flag; the OpenAI route ignores it and honors reasoning_effort.
		payload["think"] = false
		payload["reasoning_effort"] = "none"
	}
	for attempt := 0; attempt < 2; attempt++ {
		raw, status, err := postChat(ctx, settings, endpoint, payload)
		if err != nil {
			return "", err
		}
		if status < 400 {
			return chatContent(raw)
		}
		if attempt == 0 && status == http.StatusBadRequest && rejectsReasoningSwitch(raw) {
			delete(payload, "think")
			delete(payload, "reasoning_effort")
			continue
		}
		detail := string(raw)
		if settings.Untrusted || settings.Local {
			detail = ""
		} else if len(detail) > 400 {
			detail = detail[:400]
		}
		return "", llmErrf("провайдер ответил HTTP %d %s", status, detail)
	}
	return "", llmErrf("пустой ответ провайдера")
}

func postChat(ctx context.Context, settings Settings, endpoint string, payload map[string]any) ([]byte, int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if settings.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+settings.APIKey)
	}
	req.Header.Set("User-Agent", "quests-bot/1.0")
	resp, err := do(settings, req)
	if err != nil {
		return nil, 0, llmErrf("не удалось связаться с провайдером: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, 0, err
	}
	return raw, resp.StatusCode, nil
}

func rejectsReasoningSwitch(raw []byte) bool {
	low := strings.ToLower(string(raw))
	return strings.Contains(low, "reasoning_effort") || strings.Contains(low, "think")
}

func chatContent(raw []byte) (string, error) {
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", llmErrf("пустой ответ провайдера")
	}
	content := strings.TrimSpace(parsed.Message.Content)
	if content == "" && len(parsed.Choices) > 0 {
		content = strings.TrimSpace(parsed.Choices[0].Message.Content)
	}
	return content, nil
}

func localChatURL(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return strings.TrimRight(base, "/") + "/api/chat"
	}
	u.Path = "/api/chat"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// FinishContinuation keeps one clause. An empty answer, a bare mark, or an echo of
// the typed ending becomes a period, unless the text already ends with one.
// A repeat of an earlier phrase, not the ending, stays empty.
func FinishContinuation(in, before string) string {
	clean := CleanContinuation(in, before)
	if clean != "" {
		return clean
	}
	tail := strings.TrimRight(before, " \t\r\n")
	if strings.HasSuffix(tail, ".") {
		return ""
	}
	lead := strings.TrimLeft(in, " \t\r\n")
	if lead != "" {
		r, _ := utf8.DecodeRuneInString(lead)
		if strings.ContainsRune(".!?…", r) {
			return "."
		}
	}
	if strings.Trim(in, " \t\r\n.…!?") == "" || echoedEnding(in, tail) {
		return "."
	}
	return ""
}

// echoedEnding reports that the model repeated the end of the typed text.
func echoedEnding(in, tail string) bool {
	s := strings.Trim(strings.TrimSpace(cutClause(strings.TrimLeft(in, " \t\r\n…"))), ".!?…")
	if utf8.RuneCountInString(s) < 8 {
		return false
	}
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(tail)), strings.ToLower(s))
}

// CleanContinuation keeps one clause and drops a repeat of the source or a bare mark.
func CleanContinuation(in, before string) string {
	s := strings.TrimLeft(in, " \t\r\n…")
	s = strings.TrimSpace(cutClause(s))
	if s == "" || strings.Trim(s, ".!?…") == "" {
		return ""
	}
	low := strings.ToLower(s)
	tail := strings.ToLower(strings.TrimSpace(before))
	if utf8.RuneCountInString(low) >= 8 && strings.Contains(tail, low) {
		return ""
	}
	return s
}

func cutClause(s string) string {
	for i, r := range s {
		if strings.ContainsRune(".!?\n", r) || r == '…' {
			return s[:i]
		}
	}
	return s
}

// ContinueWords clamps a requested continuation length. Zero means the default.
func ContinueWords(n int) int {
	if n < 1 {
		return continueWordsDefault
	}
	if n > continueWordsMax {
		return continueWordsMax
	}
	return n
}

// ContinueTokens is the generation budget for that many words.
func ContinueTokens(words int) int {
	return ContinueWords(words) * 4
}

// ContinueSystem tells the model to stop within the word budget.
func ContinueSystem(words int) string {
	n := ContinueWords(words)
	form := "слов"
	if n%10 == 1 && n%100 != 11 {
		form = "слова"
	}
	return fmt.Sprintf("Продолжи незаконченную фразу, не длиннее %d %s. Верни только продолжение, без повтора написанного и без новой фразы.", n, form)
}

// LimitWords keeps at most n words. Spacing of a short enough string stays as it was.
func LimitWords(s string, n int) string {
	if n < 1 || s == "" {
		return s
	}
	fields := strings.Fields(s)
	if len(fields) <= n {
		return s
	}
	return strings.Join(fields[:n], " ")
}
