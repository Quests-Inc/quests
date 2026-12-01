package assistant

import "github.com/quests-inc/quests/go/internal/llmassist"

// AgentView is one named provider configuration. The key itself is never sent back.
type AgentView struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	HasKey   bool   `json:"has_key"`
	KeyHint  string `json:"key_hint"`
}

// RoleView is a task and the agent assigned to it. AgentID is null when the task has none.
type RoleView struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Hint    string `json:"hint"`
	AgentID *int64 `json:"agent_id"`
}

// LLMView is the account's assistant settings as the settings page shows them.
// The flat provider fields mirror the agent of the "actions" role, which is what
// the command field and Telegram call.
type LLMView struct {
	Providers      []llmassist.Provider `json:"providers"`
	Provider       string               `json:"provider"`
	BaseURL        string               `json:"base_url"`
	Model          string               `json:"model"`
	HasKey         bool                 `json:"has_key"`
	KeyHint        string               `json:"key_hint"`
	Source         string               `json:"source"` // own | server | none — the actions role
	ServerFallback bool                 `json:"server_fallback"`
	Storage        bool                 `json:"storage"` // can this instance keep a personal key at all
	TextLimit      int                  `json:"text_limit"`
	LocalAllowed   bool                 `json:"local_allowed"`
	Agents         []AgentView          `json:"agents"`
	Roles          []RoleView           `json:"roles"`
}
