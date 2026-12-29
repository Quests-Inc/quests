package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/quests-inc/quests/go/internal/httpapi"
)

// runSTTCmd manages host-level speech-to-text settings (ADR-0007).
// Environment variables (QUESTS_STT_*) always override saved data/stt.json values.
func runSTTCmd(dataDir string, args []string) {
	if len(args) == 0 {
		fatal("usage: quests-server stt status | set [--base <url>] [--model <name>] [--lang <tag|auto>] [--key-stdin | --clear-key] | clear")
	}
	switch args[0] {
	case "status":
		cfg := httpapi.ReadSTTConfig(dataDir)
		saved, hasFile, err := httpapi.ReadSTTFile(dataDir)
		if err != nil {
			fatal("stt: %v", err)
		}
		src := func(envName, savedVal string) string {
			if strings.TrimSpace(os.Getenv(envName)) != "" {
				return "env"
			}
			if hasFile && savedVal != "" {
				return "saved"
			}
			return "default"
		}
		fmt.Printf("enabled:  %v\n", cfg.BaseURL != "")
		fmt.Printf("base_url: %s (%s)\n", cfg.BaseURL, src("QUESTS_STT_BASE", saved.BaseURL))
		fmt.Printf("model:    %s (%s)\n", cfg.Model, src("QUESTS_STT_MODEL", saved.Model))
		lang := cfg.Language
		if lang == "" {
			lang = "auto"
		}
		fmt.Printf("language: %s (%s)\n", lang, src("QUESTS_STT_LANG", saved.Language))
		fmt.Printf("has_key:  %v (%s)\n", cfg.APIKey != "", src("QUESTS_STT_KEY", saved.APIKey))
		if cfg.Proxy != "" {
			fmt.Printf("proxy:    %s\n", cfg.Proxy)
		}
		if cfg.NoProxy != "" {
			fmt.Printf("no_proxy: %s\n", cfg.NoProxy)
		}
		fmt.Printf("timeout:  %s\n", cfg.Timeout)
	case "set":
		fs := flag.NewFlagSet("stt set", flag.ExitOnError)
		base := fs.String("base", "", "recognizer base URL (http or https)")
		model := fs.String("model", "", "model name (default whisper-1)")
		lang := fs.String("lang", "", "spoken language tag (ru, en, auto)")
		keyStdin := fs.Bool("key-stdin", false, "read API key from stdin")
		clearKey := fs.Bool("clear-key", false, "clear saved API key")
		_ = fs.Parse(args[1:])
		if *keyStdin && *clearKey {
			fatal("stt set: --key-stdin and --clear-key are mutually exclusive")
		}
		cur, _, err := httpapi.ReadSTTFile(dataDir)
		if err != nil {
			fatal("stt: %v", err)
		}
		setFlags := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
		if setFlags["base"] {
			clean, err := httpapi.CheckSTTURL(*base)
			if err != nil {
				fatal("stt: %v", err)
			}
			cur.BaseURL = clean
		}
		if setFlags["model"] {
			m := strings.TrimSpace(*model)
			if len(m) > 100 {
				fatal("stt: model name must be <= 100 chars")
			}
			cur.Model = m
		}
		if setFlags["lang"] {
			l, err := httpapi.CheckSTTLanguage(*lang)
			if err != nil {
				fatal("stt: %v", err)
			}
			cur.Language = l
		}
		if *clearKey {
			cur.APIKey = ""
		} else if *keyStdin {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
			if err != nil {
				fatal("stt: reading key from stdin: %v", err)
			}
			cur.APIKey = strings.TrimSpace(string(b))
		}
		if err := httpapi.WriteSTTFile(dataDir, cur); err != nil {
			fatal("stt: %v", err)
		}
		fmt.Printf("saved %s\n", httpapi.STTFilePath(dataDir))
	case "clear":
		path := httpapi.STTFilePath(dataDir)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			fatal("stt: %v", err)
		}
		fmt.Println("cleared saved STT configuration")
	default:
		fatal("usage: quests-server stt status | set [--base <url>] [--model <name>] [--lang <tag|auto>] [--key-stdin | --clear-key] | clear")
	}
}
