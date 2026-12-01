package llmassist

import (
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
