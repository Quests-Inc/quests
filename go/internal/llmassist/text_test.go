package llmassist

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCleanContinuation(t *testing.T) {
	before := "Специи масштабируются вместе с мукой, потому что"
	if got := CleanContinuation("…так как их концентрация должна оставаться постоянной.", before); got != "так как их концентрация должна оставаться постоянной" {
		t.Fatalf("ellipsis: %q", got)
	}
	if got := CleanContinuation(".", before); got != "" {
		t.Fatalf("bare dot: %q", got)
	}
	if got := CleanContinuation("вместе с мукой", before); got != "" {
		t.Fatalf("repeat: %q", got)
	}
	if got := CleanContinuation("\nчтобы она не потекла", "Глазурь наносят только после остывания —"); got != "чтобы она не потекла" {
		t.Fatalf("newline: %q", got)
	}
}

func TestFinishContinuation(t *testing.T) {
	before := "Специи масштабируются вместе с мукой, потому что"
	if got := FinishContinuation("", before); got != "." {
		t.Fatalf("empty: %q", got)
	}
	if got := FinishContinuation(" . ", before); got != "." {
		t.Fatalf("bare dot: %q", got)
	}
	if got := FinishContinuation("вместе с мукой", before); got != "" {
		t.Fatalf("repeat of an earlier phrase: %q", got)
	}
	if got := FinishContinuation("и снова появится", "и вернется к источнику энергии и снова появится"); got != "." {
		t.Fatalf("echo of the ending: %q", got)
	}
	if got := FinishContinuation(".\nи ещё слова", before); got != "." {
		t.Fatalf("period then more: %q", got)
	}
	if got := FinishContinuation("", "Фраза уже закрыта."); got != "" {
		t.Fatalf("already closed: %q", got)
	}
	if got := FinishContinuation("так как концентрация постоянна", before); got != "так как концентрация постоянна" {
		t.Fatalf("kept: %q", got)
	}
}

func TestLimitWords(t *testing.T) {
	if got := LimitWords("что они сами придут", 3); got != "что они сами" {
		t.Fatalf("cut: %q", got)
	}
	if got := LimitWords("что  они", 3); got != "что  они" {
		t.Fatalf("short keeps spacing: %q", got)
	}
	if got := LimitWords(".", 3); got != "." {
		t.Fatalf("period: %q", got)
	}
	if ContinueWords(0) != 3 || ContinueWords(2) != 2 || ContinueWords(9) != 8 {
		t.Fatalf("clamp: %d %d %d", ContinueWords(0), ContinueWords(2), ContinueWords(9))
	}
	if ContinueTokens(3) != 12 {
		t.Fatalf("tokens: %d", ContinueTokens(3))
	}
	if !strings.Contains(ContinueSystem(3), "3 слов") || !strings.Contains(ContinueSystem(1), "1 слова") {
		t.Fatalf("prompt: %q %q", ContinueSystem(3), ContinueSystem(1))
	}
}

func TestCompleteSkipsReasoningForEveryProvider(t *testing.T) {
	old := httpDo
	var got map[string]any
	httpDo = func(_ *http.Client, r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("body: %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"мукой"}}]}`)),
			Header:     make(http.Header),
		}, nil
	}
	t.Cleanup(func() { httpDo = old })

	for _, provider := range []string{"custom", "groq", "openai"} {
		got = nil
		out, err := Complete(context.Background(), Settings{
			Provider: provider, APIKey: "k", BaseURL: "https://example.com/v1", Model: "m",
		}, "sys", "Тесто замешивают вместе с", 0, 12)
		if err != nil || out != "мукой" {
			t.Fatalf("%s: %v %q", provider, err, out)
		}
		if got["reasoning_effort"] != "none" || got["think"] != false {
			t.Fatalf("%s payload: effort=%#v think=%#v", provider, got["reasoning_effort"], got["think"])
		}
	}
}

func TestCompleteDropsReasoningSwitchWhenProviderRejectsIt(t *testing.T) {
	old := httpDo
	var calls []map[string]any
	httpDo = func(_ *http.Client, r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("body: %v", err)
		}
		calls = append(calls, body)
		if len(calls) == 1 {
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"unsupported parameter: reasoning_effort"}}`)),
				Header:     make(http.Header),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"мукой"}}]}`)),
			Header:     make(http.Header),
		}, nil
	}
	t.Cleanup(func() { httpDo = old })

	out, err := Complete(context.Background(), Settings{
		Provider: "groq", APIKey: "k", BaseURL: "https://example.com/v1", Model: "m",
	}, "sys", "text", 0, 12)
	if err != nil || out != "мукой" {
		t.Fatalf("complete: %v %q", err, out)
	}
	if len(calls) != 2 {
		t.Fatalf("calls: %d", len(calls))
	}
	if _, ok := calls[1]["reasoning_effort"]; ok {
		t.Fatalf("retry still sets reasoning_effort")
	}
	if _, ok := calls[1]["think"]; ok {
		t.Fatalf("retry still sets think")
	}
}
