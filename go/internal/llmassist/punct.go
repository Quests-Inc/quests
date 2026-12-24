package llmassist

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/quests-inc/quests/go/internal/modelbox"
)

// WithCommas asks RUPunct which words want a comma after them.
// before is the text already typed, so its last word can take the comma; suggestion is the continuation.
// A missing worker leaves the suggestion unchanged.
func WithCommas(before, suggestion string) string {
	suggestion = strings.TrimSpace(suggestion)
	if suggestion == "" || suggestion == "." {
		return suggestion
	}
	words := strings.Fields(suggestion)
	left := punctContext(before)
	ask := append(append([]string{}, left...), words...)
	flags := punctCommas(ask)
	if len(flags) != len(ask) {
		return suggestion
	}
	if n := len(left); n > 0 {
		return applyCommas(left[n-1], words, append([]bool{flags[n-1]}, flags[n:]...))
	}
	return applyCommas("", words, flags)
}

func applyCommas(prev string, words []string, flags []bool) string {
	off := 0
	lead := ""
	if prev != "" {
		off = 1
		if flags[0] && !endsWithMark(prev) {
			lead = ", "
		}
	}
	out := make([]string, len(words))
	for i, w := range words {
		if off+i < len(flags) && flags[off+i] && !endsWithMark(w) {
			w += ","
		}
		out[i] = w
	}
	return lead + strings.Join(out, " ")
}

// punctContext is the current sentence, so a comma can see the clause it belongs to.
// A sentence longer than 80 words keeps its ending.
func punctContext(before string) []string {
	left := strings.Fields(currentSentence(before))
	if len(left) == 0 {
		left = strings.Fields(before)
	}
	if len(left) > 80 {
		left = left[len(left)-80:]
	}
	return left
}

// currentSentence returns the typed text after the last real sentence boundary.
func currentSentence(before string) string {
	s := strings.TrimRight(before, " \t\r\n")
	best := 0
	for i, r := range s {
		if r != '.' && r != '!' && r != '?' && r != '…' {
			continue
		}
		rest := s[i+utf8.RuneLen(r):]
		if rest != "" && !strings.HasPrefix(rest, " ") && !strings.HasPrefix(rest, "\n") && !strings.HasPrefix(rest, "\t") {
			continue
		}
		if r == '.' && abbrev(s[:i]) {
			continue
		}
		best = i + utf8.RuneLen(r)
	}
	return strings.TrimSpace(s[best:])
}

func abbrev(prefix string) bool {
	prefix = strings.TrimRight(prefix, " \t")
	i := strings.LastIndexAny(prefix, " \t\n")
	word := prefix
	if i >= 0 {
		word = prefix[i+1:]
	}
	word = strings.Trim(word, "*_`\"'«»()[]")
	word = strings.ToLower(word)
	switch word {
	case "см", "рис", "стр", "др", "им", "ул", "г", "гг", "проф", "тов":
		return true
	}
	return strings.Contains(word, ".") || utf8.RuneCountInString(word) <= 2
}

func endsWithMark(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	switch r {
	case ',', '.', ';', ':', '!', '?', '…', '—', '-':
		return true
	default:
		return false
	}
}

var (
	punctMu      sync.Mutex
	punctIn      io.WriteCloser
	punctScan    *bufio.Scanner
	punctOff     bool
	punctDirUsed string
)

func punctCommas(words []string) []bool {
	punctMu.Lock()
	defer punctMu.Unlock()
	if punctOff || !punctReady() {
		return nil
	}
	body, err := json.Marshal(map[string]any{"words": words})
	if err != nil {
		return nil
	}
	if _, err := io.WriteString(punctIn, string(body)+"\n"); err != nil {
		punctStop()
		return nil
	}
	if !punctScan.Scan() {
		punctStop()
		return nil
	}
	var resp struct {
		Comma []bool `json:"comma"`
	}
	if err := json.Unmarshal(punctScan.Bytes(), &resp); err != nil {
		return nil
	}
	return resp.Comma
}

func punctReady() bool {
	dir, pinned := punctLocal()
	if punctIn != nil && dir == punctDirUsed {
		return true
	}
	if punctIn != nil {
		punctClose()
	}
	if pinned && dir == "" {
		return false
	}
	var cmd *exec.Cmd
	if bin := markupBinary(); bin != "" && hasONNX(dir) {
		cmd = exec.Command(bin, "rupunct", "--model-dir", dir)
	} else {
		py := punctPython()
		script := punctScript()
		if py == "" || script == "" {
			punctOff = true
			return false
		}
		cmd = exec.Command(py, script)
		cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1")
		if dir != "" {
			cmd.Env = append(cmd.Env, "QUESTS_RUPUNCT_DIR="+dir)
		}
	}
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		punctOff = true
		return false
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		punctOff = true
		return false
	}
	if err := cmd.Start(); err != nil {
		punctOff = true
		return false
	}
	go func() { _ = cmd.Wait() }()
	scan := bufio.NewScanner(stdout)
	ready := make(chan bool, 1)
	go func() {
		ok := scan.Scan()
		var msg struct {
			Ready bool `json:"ready"`
		}
		ok = ok && json.Unmarshal(scan.Bytes(), &msg) == nil && msg.Ready
		ready <- ok
	}()
	select {
	case ok := <-ready:
		if !ok {
			_ = cmd.Process.Kill()
			punctOff = true
			return false
		}
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		punctOff = true
		return false
	}
	punctIn = stdin
	punctScan = scan
	punctDirUsed = dir
	return true
}

func punctLocal() (string, bool) {
	if p := strings.TrimSpace(os.Getenv("QUESTS_RUPUNCT_DIR")); p != "" {
		return p, true
	}
	return modelbox.Dir(os.Getenv("QUESTS_DATA_DIR"), modelbox.Punct)
}

func punctClose() {
	if punctIn != nil {
		_ = punctIn.Close()
	}
	punctIn = nil
	punctScan = nil
}

func punctStop() {
	punctClose()
	punctOff = true
}

func punctPython() string {
	if p := strings.TrimSpace(os.Getenv("QUESTS_RUPUNCT_PY")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	cand := filepath.Join(home, ".cache", "rupunct-bench", "venv", "bin", "python")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

func punctScript() string {
	root := strings.TrimSpace(os.Getenv("QUESTS_ROOT"))
	if root == "" {
		return ""
	}
	cand := filepath.Join(root, "tools", "rupunct", "serve.py")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}
