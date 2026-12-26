package mcp

import (
	"context"
	"encoding/json"
	"github.com/quests-inc/quests/go/internal/refs"
)

type hintContextKey struct{}
type hintCollector struct{ hints []refs.Hint }

// Collect before tools slim or truncate the API response, including mutation
// responses that otherwise return only {id, ok, workspace}.
func collectHints(ctx context.Context, data []byte) {
	collector, _ := ctx.Value(hintContextKey{}).(*hintCollector)
	if collector == nil {
		return
	}
	var payload struct {
		Hints []refs.Hint `json:"hints"`
	}
	if json.Unmarshal(data, &payload) == nil {
		collector.hints = append(collector.hints, payload.Hints...)
	}
}

func withHints(tool Tool) Tool {
	run := tool.Run
	tool.Run = func(ctx context.Context, args json.RawMessage) (any, error) {
		collector := &hintCollector{}
		result, err := run(context.WithValue(ctx, hintContextKey{}, collector), args)
		if err != nil || len(collector.hints) == 0 {
			return result, err
		}
		if obj, ok := result.(map[string]any); ok {
			unique := []refs.Hint{}
			seen := map[refs.Hint]bool{}
			for _, hint := range collector.hints {
				if !seen[hint] {
					seen[hint] = true
					unique = append(unique, hint)
				}
			}
			obj["hints"] = unique
		}
		return result, err
	}
	return tool
}
