package store

import (
	"strconv"

	"github.com/quests-inc/quests/go/internal/execution"
)

func secretOwnerFromMap(m map[string]any) execution.SecretOwner {
	switch {
	case asInt64(m["quest_id"]) > 0:
		return execution.SecretOwner{Kind: execution.SecretOwnerQuest, ID: asInt64(m["quest_id"])}
	case asInt64(m["step_id"]) > 0:
		return execution.SecretOwner{Kind: execution.SecretOwnerStep, ID: asInt64(m["step_id"])}
	case asInt64(m["questline_id"]) > 0:
		return execution.SecretOwner{Kind: execution.SecretOwnerQuestline, ID: asInt64(m["questline_id"])}
	case asInt64(m["note_id"]) > 0:
		return execution.SecretOwner{Kind: execution.SecretOwnerNote, ID: asInt64(m["note_id"])}
	default:
		return execution.SecretOwner{Kind: execution.SecretOwnerWorkspace}
	}
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}
