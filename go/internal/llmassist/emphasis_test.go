package llmassist

import "testing"

func TestEmphasizeNeedsTheLocalModel(t *testing.T) {
	t.Setenv("QUESTS_EMPHASIS_PY", "")
	t.Setenv("QUESTS_RUPUNCT_PY", "")
	t.Setenv("QUESTS_ROOT", t.TempDir())
	t.Setenv("QUESTS_EMPHASIS_DIR", t.TempDir())
	if _, err := Emphasize("строка"); err == nil {
		t.Fatal("expected a missing-worker error")
	}
}
