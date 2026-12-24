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

// Emphasis is the note text with ** wrapped around words the local classifier
// is sure about, and how many such stretches it marked.
type Emphasis struct {
	Text  string `json:"text"`
	Spans int    `json:"spans"`
}

var (
	emMu      sync.Mutex
	emIn      io.WriteCloser
	emScan    *bufio.Scanner
	emDirUsed string
)

// Emphasize asks the local keyword classifier. A missing model is an error.
func Emphasize(text string) (Emphasis, error) {
	emMu.Lock()
	defer emMu.Unlock()
	if err := emReady(); err != nil {
		return Emphasis{}, err
	}
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return Emphasis{}, err
	}
	if _, err := io.WriteString(emIn, string(body)+"\n"); err != nil {
		emStop()
		return Emphasis{}, errors.New("выделение слов оборвалось")
	}
	if !emScan.Scan() {
		emStop()
		return Emphasis{}, errors.New("выделение слов оборвалось")
	}
	var out Emphasis
	if err := json.Unmarshal(emScan.Bytes(), &out); err != nil {
		return Emphasis{}, errors.New("выделение слов ответило неразборчиво")
	}
	return out, nil
}

func emStop() {
	if emIn != nil {
		_ = emIn.Close()
	}
	emIn = nil
	emScan = nil
}

func emReady() error {
	dir := emDir()
	if emIn != nil && dir != "" && dir == emDirUsed {
		return nil
	}
	if emIn != nil {
		emStop()
	}
	if dir == "" {
		return errors.New("выделение слов не настроено: нужен каталог модели")
	}
	var cmd *exec.Cmd
	if bin := markupBinary(); bin != "" && hasONNX(dir) {
		cmd = exec.Command(bin, "emphasis", "--model-dir", dir)
	} else {
		py, script := emPython(), emScript()
		if py == "" || script == "" {
			return errors.New("выделение слов не настроено: нужен quests-markup (или python + tools/emphasis/serve.py) и каталог модели")
		}
		cmd = exec.Command(py, script)
		cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "QUESTS_EMPHASIS_DIR="+dir)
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
			return errors.New("выделение слов не запустилось")
		}
	case <-time.After(90 * time.Second):
		_ = cmd.Process.Kill()
		return errors.New("выделение слов не запустилось")
	}
	emIn = stdin
	emScan = scan
	emDirUsed = dir
	return nil
}

func emPython() string {
	for _, key := range []string{"QUESTS_EMPHASIS_PY", "QUESTS_RUPUNCT_PY"} {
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

func emScript() string {
	root := strings.TrimSpace(os.Getenv("QUESTS_ROOT"))
	if root == "" {
		return ""
	}
	cand := filepath.Join(root, "tools", "emphasis", "serve.py")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

func emDir() string {
	if p := strings.TrimSpace(os.Getenv("QUESTS_EMPHASIS_DIR")); p != "" {
		return p
	}
	if dir, pinned := modelbox.Dir(os.Getenv("QUESTS_DATA_DIR"), modelbox.Emphasis); pinned {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	cand := filepath.Join(home, ".cache", "quests-emphasis")
	if st, err := os.Stat(filepath.Join(cand, "config.json")); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}
