package llmassist

import "testing"

func TestApplyCommas(t *testing.T) {
	words := []string{"а", "требует", "обхода", "иерархии", "чтобы", "обработать"}
	flags := []bool{true, false, false, false, true, false, false}
	got := applyCommas("плоской", words, flags)
	want := ", а требует обхода иерархии, чтобы обработать"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if again := applyCommas("плоской,", words, flags); again != "а требует обхода иерархии, чтобы обработать" {
		t.Fatalf("doubled comma: %q", again)
	}
	plain := applyCommas("масло", []string{"лежат", "на", "столе"}, []bool{false, false, false, false})
	if plain != "лежат на столе" {
		t.Fatalf("no comma: %q", plain)
	}
}

func TestPunctContextStartsAtSentence(t *testing.T) {
	got := punctContext("Первое предложение закончено. однако вдруг он исчезнет и снова появится")
	if len(got) == 0 || got[0] != "однако" {
		t.Fatalf("start: %#v", got)
	}
	kept := punctContext("Начало фразы. См. рис. и дальше сложная конструкция")
	if len(kept) == 0 || kept[0] != "См." {
		t.Fatalf("abbrev: %#v", kept)
	}
}
