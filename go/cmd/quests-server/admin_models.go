package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/quests-inc/quests/go/internal/modelbox"
)

// runModelsCmd manages host-level local markup model selection (ADR-0007).
// Environment variables (QUESTS_MODEL_PUNCT/LINES/EMPHASIS) override saved local-models.json.
func runModelsCmd(dataDir string, args []string) {
	if len(args) == 0 {
		fatal("usage: quests-server models status | set [--punct <name>] [--lines <name>] [--emphasis <name>] | clear")
	}
	switch args[0] {
	case "status":
		cat := modelbox.View(dataDir)
		saved := modelbox.LoadFile(dataDir)
		show := func(kind, eff, sav string) {
			src := "none"
			if strings.TrimSpace(os.Getenv(modelbox.EnvName(kind))) != "" {
				src = "env"
			} else if sav != "" {
				src = "saved"
			} else if len(cat.Installed[kind]) == 1 {
				eff = cat.Installed[kind][0]
				src = "auto"
			}
			if eff == "" {
				eff = "(none)"
			}
			inst := strings.Join(cat.Installed[kind], ", ")
			if inst == "" {
				inst = "(empty)"
			}
			fmt.Printf("%-9s %s (%s)  installed: %s\n", kind+":", eff, src, inst)
		}
		show(modelbox.Punct, cat.Selected.Punct, saved.Punct)
		show(modelbox.Lines, cat.Selected.Lines, saved.Lines)
		show(modelbox.Emphasis, cat.Selected.Emphasis, saved.Emphasis)
	case "set":
		fs := flag.NewFlagSet("models set", flag.ExitOnError)
		punct := fs.String("punct", "", "punctuation model name (empty to clear)")
		lines := fs.String("lines", "", "line-break model name (empty to clear)")
		emphasis := fs.String("emphasis", "", "emphasis model name (empty to clear)")
		_ = fs.Parse(args[1:])
		cur := modelbox.LoadFile(dataDir)
		visited := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })
		if visited["punct"] {
			cur.Punct = strings.TrimSpace(*punct)
		}
		if visited["lines"] {
			cur.Lines = strings.TrimSpace(*lines)
		}
		if visited["emphasis"] {
			cur.Emphasis = strings.TrimSpace(*emphasis)
		}
		if err := modelbox.Save(dataDir, cur); err != nil {
			fatal("models: %v", err)
		}
		fmt.Println("saved local model selection")
	case "clear":
		if err := modelbox.Clear(dataDir); err != nil {
			fatal("models: %v", err)
		}
		fmt.Println("cleared saved local model selection")
	default:
		fatal("usage: quests-server models status | set [--punct <name>] [--lines <name>] [--emphasis <name>] | clear")
	}
}
