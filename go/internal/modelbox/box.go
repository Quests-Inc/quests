// Package modelbox is the server's local model shelf. An admin adds a model by
// putting a transformers directory under models/<type>/<name>/. Callers only
// ever pass the type and the name; a path, a symlink out of the shelf, or a
// name that is not a single safe segment is refused.
package modelbox

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	Punct    = "punct"
	Lines    = "lines"
	Emphasis = "emphasis"
	choiceFn = "local-models.json"
	marker   = "config.json"
)

// Kinds are the only shelves. The order is the order shown in settings.
var Kinds = []string{Punct, Lines, Emphasis}

var (
	nameOK  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,64}$`)
	errName = errors.New("неизвестная модель")
)

// Selection is the name chosen for each shelf. An empty name means no choice.
type Selection struct {
	Punct    string `json:"punct"`
	Lines    string `json:"lines"`
	Emphasis string `json:"emphasis"`
}

// Catalog is what settings show: names only, never a filesystem path.
type Catalog struct {
	Installed map[string][]string `json:"installed"`
	Selected  Selection           `json:"selected"`
	ManagedBy string              `json:"managed_by"`
}

// EnvName returns the environment variable overriding a shelf's selected model.
func EnvName(kind string) string {
	switch kind {
	case Punct:
		return "QUESTS_MODEL_PUNCT"
	case Lines:
		return "QUESTS_MODEL_LINES"
	case Emphasis:
		return "QUESTS_MODEL_EMPHASIS"
	default:
		return ""
	}
}

func (s Selection) name(kind string) string {
	switch kind {
	case Punct:
		return s.Punct
	case Lines:
		return s.Lines
	case Emphasis:
		return s.Emphasis
	default:
		return ""
	}
}

// Root is models/ inside the server tree, unless QUESTS_MODELS_DIR says otherwise.
func Root() string {
	if p := strings.TrimSpace(os.Getenv("QUESTS_MODELS_DIR")); p != "" {
		return filepath.Clean(p)
	}
	if p := strings.TrimSpace(os.Getenv("QUESTS_ROOT")); p != "" {
		return filepath.Join(p, "models")
	}
	return ""
}

// Ensure creates the three shelves. A missing root is not an error for callers
// that only want to list what is already there.
func Ensure() {
	root := Root()
	if root == "" {
		return
	}
	for _, kind := range Kinds {
		_ = os.MkdirAll(filepath.Join(root, kind), 0o755)
	}
}

// List returns the model names installed for one shelf.
func List(kind string) []string {
	if !known(kind) {
		return nil
	}
	root := Root()
	if root == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(root, kind))
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if _, err := Resolve(kind, name); err != nil {
			continue
		}
		names = append(names, name)
	}
	return names
}

// Resolve returns the model directory for a name. The result is inside the
// shelf even after symlinks are followed, and it contains config.json.
func Resolve(kind, name string) (string, error) {
	root := Root()
	if root == "" || !known(kind) || !safeName(name) {
		return "", errName
	}
	shelf, err := filepath.EvalSymlinks(filepath.Join(root, kind))
	if err != nil {
		return "", errName
	}
	opened, err := filepath.EvalSymlinks(filepath.Join(shelf, name))
	if err != nil {
		return "", errName
	}
	rel, err := filepath.Rel(shelf, opened)
	if err != nil || rel != name {
		return "", errName
	}
	info, err := os.Stat(opened)
	if err != nil || !info.IsDir() {
		return "", errName
	}
	markerPath := filepath.Join(opened, marker)
	target, err := filepath.EvalSymlinks(markerPath)
	if err != nil {
		return "", errName
	}
	inside, err := filepath.Rel(opened, target)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(os.PathSeparator)) || filepath.IsAbs(inside) {
		return "", errName
	}
	info, err = os.Stat(target)
	if err != nil || info.IsDir() {
		return "", errName
	}
	return opened, nil
}

// Dir is the directory a worker should load. pinned means the shelf has a
// choice or exactly one model, so an empty dir is a miss and not a cue to
// look somewhere else.
func Dir(dataDir, kind string) (string, bool) {
	if !known(kind) {
		return "", false
	}
	chosen := Load(dataDir).name(kind)
	if chosen != "" {
		dir, err := Resolve(kind, chosen)
		if err != nil {
			return "", true
		}
		return dir, true
	}
	names := List(kind)
	if len(names) == 1 {
		dir, err := Resolve(kind, names[0])
		if err != nil {
			return "", true
		}
		return dir, true
	}
	return "", false
}

// LoadFile reads only the saved choice from local-models.json (without env overrides).
func LoadFile(dataDir string) Selection {
	var sel Selection
	if dataDir == "" {
		return sel
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, choiceFn))
	if err != nil {
		return sel
	}
	_ = json.Unmarshal(raw, &sel)
	return sel
}

// Load reads the effective choice with precedence: env (QUESTS_MODEL_*) > saved file.
func Load(dataDir string) Selection {
	sel := LoadFile(dataDir)
	if v := strings.TrimSpace(os.Getenv("QUESTS_MODEL_PUNCT")); v != "" {
		sel.Punct = v
	}
	if v := strings.TrimSpace(os.Getenv("QUESTS_MODEL_LINES")); v != "" {
		sel.Lines = v
	}
	if v := strings.TrimSpace(os.Getenv("QUESTS_MODEL_EMPHASIS")); v != "" {
		sel.Emphasis = v
	}
	return sel
}

// Clear removes the saved local-models.json file.
func Clear(dataDir string) error {
	if dataDir == "" {
		return nil
	}
	err := os.Remove(filepath.Join(dataDir, choiceFn))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// Save stores the choice. Each non-empty name must already Resolve.
func Save(dataDir string, sel Selection) error {
	for _, pair := range []struct{ kind, name string }{
		{Punct, sel.Punct},
		{Lines, sel.Lines},
		{Emphasis, sel.Emphasis},
	} {
		if pair.name == "" {
			continue
		}
		if _, err := Resolve(pair.kind, pair.name); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(sel, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, choiceFn), raw, 0o600)
}

// View is the settings payload.
func View(dataDir string) Catalog {
	Ensure()
	installed := map[string][]string{}
	for _, kind := range Kinds {
		names := List(kind)
		if names == nil {
			names = []string{}
		}
		installed[kind] = names
	}
	return Catalog{Installed: installed, Selected: Load(dataDir), ManagedBy: "host"}
}

func known(kind string) bool {
	for _, item := range Kinds {
		if item == kind {
			return true
		}
	}
	return false
}

func safeName(name string) bool {
	return nameOK.MatchString(name) && !strings.Contains(name, "..")
}
