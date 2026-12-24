package llmassist

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/quests-inc/quests/go/internal/modelbox"
)

// Mark is one line of a note after the local line classifier. Keep means the
// line is already markup (a fence, a table, a blank) and must be copied as-is.
type Mark struct {
	Text  string `json:"text"`
	Label string `json:"label"`
}

// RenderMarks turns classifier labels into markdown prefixes. The words stay
// the ones the caller sent back; only the marker in front of a line changes.
func RenderMarks(lines []Mark) (string, int, int) {
	var b strings.Builder
	headings, items := 0, 0
	for i, ln := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		switch ln.Label {
		case "h1":
			b.WriteString("# ")
			headings++
		case "h2":
			b.WriteString("## ")
			headings++
		case "h3":
			b.WriteString("### ")
			headings++
		case "ul":
			b.WriteString("- ")
			items++
		case "ol":
			b.WriteString("1. ")
			items++
		}
		b.WriteString(ln.Text)
	}
	return b.String(), headings, items
}

var (
	labelMu      sync.Mutex
	labelIn      io.WriteCloser
	labelScan    *bufio.Scanner
	labelDirUsed string
)

// LabelLines asks the local line classifier. A missing model or interpreter is
// an error: this call is the feature, unlike commas, which may quietly skip.
func LabelLines(text string) ([]Mark, error) {
	labelMu.Lock()
	defer labelMu.Unlock()
	if err := labelReady(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(labelIn, string(body)+"\n"); err != nil {
		labelStop()
		return nil, errors.New("разметчик строк оборвался")
	}
	if !labelScan.Scan() {
		labelStop()
		return nil, errors.New("разметчик строк оборвался")
	}
	var resp struct {
		Lines []Mark `json:"lines"`
	}
	if err := json.Unmarshal(labelScan.Bytes(), &resp); err != nil || resp.Lines == nil {
		return nil, errors.New("разметчик строк ответил неразборчиво")
	}
	return resp.Lines, nil
}

func labelStop() {
	if labelIn != nil {
		_ = labelIn.Close()
	}
	labelIn = nil
	labelScan = nil
}

func labelReady() error {
	dir := labelDir()
	if labelIn != nil && dir != "" && dir == labelDirUsed {
		return nil
	}
	if labelIn != nil {
		labelStop()
	}
	if dir == "" {
		return errors.New("разметчик строк не настроен: нужен каталог модели")
	}
	var cmd *exec.Cmd
	if bin := markupBinary(); bin != "" && hasONNX(dir) {
		cmd = exec.Command(bin, "mdlabel", "--model-dir", dir)
	} else {
		py := labelPython()
		script := labelScript()
		if py == "" || script == "" {
			return errors.New("разметчик строк не настроен: нужен quests-markup (или python + tools/mdlabel/serve.py) и каталог модели")
		}
		cmd = exec.Command(py, script)
		cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "QUESTS_MDLABEL_DIR="+dir)
	}
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 64*1024), 1024*1024)
	ready := make(chan bool, 1)
	go func() {
		ok := scan.Scan()
		var msg struct {
			Ready bool `json:"ready"`
		}
		ready <- ok && json.Unmarshal(scan.Bytes(), &msg) == nil && msg.Ready
	}()
	select {
	case ok := <-ready:
		if !ok {
			_ = cmd.Process.Kill()
			return errors.New("разметчик строк не запустился")
		}
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		return errors.New("разметчик строк не запустился")
	}
	labelIn = stdin
	labelScan = scan
	labelDirUsed = dir
	return nil
}

func labelPython() string {
	for _, key := range []string{"QUESTS_MDLABEL_PY", "QUESTS_RUPUNCT_PY"} {
		if p := strings.TrimSpace(os.Getenv(key)); p != "" {
			return p
		}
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

func labelScript() string {
	root := strings.TrimSpace(os.Getenv("QUESTS_ROOT"))
	if root == "" {
		return ""
	}
	cand := filepath.Join(root, "tools", "mdlabel", "serve.py")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

func labelDir() string {
	if p := strings.TrimSpace(os.Getenv("QUESTS_MDLABEL_DIR")); p != "" {
		return p
	}
	if dir, pinned := modelbox.Dir(os.Getenv("QUESTS_DATA_DIR"), modelbox.Lines); pinned {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	cand := filepath.Join(home, ".cache", "quests-mdlabel")
	if st, err := os.Stat(filepath.Join(cand, "config.json")); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}
