package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/clamav"
	"github.com/quests-inc/quests/go/internal/platform/limits"
)

// probeClamdStreamLimits fills the cache behind limits.List with probe verdicts against the live
// clamd, best effort: without QUESTS_CLAMAV_ADDR (a CLI run on another host) there is simply no warn.
// clamd 1.x does not report StreamMaxLength, so each stream-scanned limit is probed by its own value.
func probeClamdStreamLimits() {
	addr := os.Getenv("QUESTS_CLAMAV_ADDR")
	if addr == "" {
		return
	}
	rows, err := limits.List()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cl := clamav.New(addr)
	for _, key := range []string{"upload_bytes", "git_bytes"} {
		n := rows[key].Value
		if limits.StreamProbed(n) {
			continue
		}
		if over, err := cl.StreamOverLimit(ctx, n); err == nil {
			limits.SetStreamProbe(n, over)
		}
	}
}

func runLimits(args []string) {
	if len(args) == 0 || args[0] == "list" {
		probeClamdStreamLimits()
		rows, err := limits.List()
		if err != nil {
			fatal("limits: %v", err)
		}
		raw, _ := json.MarshalIndent(rows, "", "  ")
		fmt.Println(string(raw))
		return
	}
	if len(args) < 2 {
		fatal("usage: limits list | set <key> <integer> | reset <key>")
	}
	var value *int64
	switch args[0] {
	case "set":
		if len(args) != 3 {
			fatal("usage: limits set <key> <integer>")
		}
		n, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil {
			fatal("value must be an integer in the unit shown by limits list")
		}
		value = &n
	case "reset":
		if len(args) != 2 {
			fatal("usage: limits reset <key>")
		}
	default:
		fatal("unknown limits command")
	}
	if err := limits.Change(args[1], value); err != nil {
		fatal("limits: %v", err)
	}
	rows, err := limits.List()
	if err != nil {
		fatal("limits: %v", err)
	}
	fmt.Printf("%s = %d (%s)\n", args[1], rows[args[1]].Value, rows[args[1]].Source)
}
