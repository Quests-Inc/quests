package modelbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveStaysInsideTheShelf(t *testing.T) {
	root := t.TempDir()
	t.Setenv("QUESTS_MODELS_DIR", root)
	good := filepath.Join(root, Emphasis, "rubert")
	if err := os.MkdirAll(good, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(good, "config.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Resolve(Emphasis, "rubert")
	if err != nil || got != good {
		t.Fatalf("resolve %q %v", got, err)
	}
	names := List(Emphasis)
	if len(names) != 1 || names[0] != "rubert" {
		t.Fatalf("list %v", names)
	}
	for _, name := range []string{"../rubert", "..", "rubert/../../etc", "/tmp/rubert", "a/b", "foo..bar", ""} {
		if _, err := Resolve(Emphasis, name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "config.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, Emphasis, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(Emphasis, "escape"); err == nil {
		t.Fatal("symlink out of the shelf was accepted")
	}
	if err := os.Symlink(filepath.Join(outside, "config.json"), filepath.Join(good, "secret.json")); err != nil {
		t.Fatal(err)
	}
	leaked := filepath.Join(good, "config.json")
	if err := os.Remove(leaked); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "config.json"), leaked); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(Emphasis, "rubert"); err == nil {
		t.Fatal("config.json pointing outside was accepted")
	}
}

func TestSaveRejectsANameThatIsNotInstalled(t *testing.T) {
	root := t.TempDir()
	data := t.TempDir()
	t.Setenv("QUESTS_MODELS_DIR", root)
	if err := Save(data, Selection{Emphasis: "../" + filepath.Base(data)}); err == nil {
		t.Fatal("saved a path")
	}
	if err := Save(data, Selection{}); err != nil {
		t.Fatal(err)
	}
	if got := Load(data); got != (Selection{}) {
		t.Fatalf("load %+v", got)
	}
	t.Setenv("QUESTS_MODEL_PUNCT", "env-punct")
	t.Setenv("QUESTS_MODEL_LINES", "env-lines")
	if got := Load(data); got.Punct != "env-punct" || got.Lines != "env-lines" || got.Emphasis != "" {
		t.Fatalf("env override: %+v", got)
	}
}
