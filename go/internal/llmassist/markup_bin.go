package llmassist

import (
	"os"
	"path/filepath"
	"strings"
)

// markupBinary locates the quests-markup ONNX worker binary.
func markupBinary() string {
	if p := strings.TrimSpace(os.Getenv("QUESTS_MARKUP_BIN")); p != "" {
		if isFile(p) {
			return p
		}
		return ""
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		cand := filepath.Join(dir, "quests-markup")
		if isFile(cand) {
			return cand
		}
	}
	if root := strings.TrimSpace(os.Getenv("QUESTS_ROOT")); root != "" {
		for _, rel := range []string{
			filepath.Join("go", "bin", "quests-markup"),
			filepath.Join("tools", "quests-markup", "target", "release", "quests-markup"),
		} {
			cand := filepath.Join(root, rel)
			if isFile(cand) {
				return cand
			}
		}
	}
	return ""
}

func hasONNX(dir string) bool {
	if dir == "" {
		return false
	}
	return isFile(filepath.Join(dir, "model.int8.onnx")) || isFile(filepath.Join(dir, "model.onnx"))
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
