package llmassist

import "testing"

func TestRenderMarksPrefixesOnlyTheLabeledLines(t *testing.T) {
	text, headings, items := RenderMarks([]Mark{
		{Text: "Глава", Label: "h2"},
		{Text: "как было", Label: "plain"},
		{Text: "шаг", Label: "ol"},
		{Text: "```", Label: "keep"},
		{Text: "пункт", Label: "ul"},
		{Text: "Мелочь", Label: "h3"},
		{Text: "Имя", Label: "h1"},
	})
	want := "## Глава\nкак было\n1. шаг\n```\n- пункт\n### Мелочь\n# Имя"
	if text != want || headings != 3 || items != 2 {
		t.Fatalf("got %q headings=%d items=%d", text, headings, items)
	}
}

func TestLabelLinesNeedsTheLocalModel(t *testing.T) {
	t.Setenv("QUESTS_MDLABEL_PY", "")
	t.Setenv("QUESTS_RUPUNCT_PY", "")
	t.Setenv("QUESTS_ROOT", t.TempDir())
	t.Setenv("QUESTS_MDLABEL_DIR", t.TempDir())
	if _, err := LabelLines("строка"); err == nil {
		t.Fatal("expected a missing-worker error")
	}
}
