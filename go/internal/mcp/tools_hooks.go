package mcp

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
)

// hookTools is one multi-action tool for workspace event hooks (quest=438): an event trigger plus a library script that a
// runner (or the server's own HTTP/socket nodes) carries out. Owner-only to change.
func hookTools(c *Client) []Tool {
	type args struct {
		Action         string   `json:"action" enum:"list,get,create,update,delete,signals"`
		ID             int64    `json:"id,omitempty" desc:"hook id (get/update/delete)"`
		Name           *string  `json:"name,omitempty" desc:"create/update"`
		Enabled        *bool    `json:"enabled,omitempty" desc:"create (default true) / update"`
		Events         []string `json:"signals,omitempty" desc:"create (required) / update: aliases or kinds from action=signals, e.g. complete, step, fail, quest_started"`
		ScriptID       int64    `json:"script_id,omitempty" desc:"create (required) / update: a library script (see the script tool)"`
		QuestID        *int64   `json:"quest_id,omitempty" desc:"create/update: limit the hook to one quest; 0 on update detaches it (whole journal)"`
		RunOn          *string  `json:"run_on,omitempty" desc:"create/update: runner label for the script's code, or '' when it has none"`
		TimeoutSec     *int     `json:"timeout_sec,omitempty" desc:"create/update: 1..600, default 30"`
		ScopeKind      *string  `json:"scope_kind,omitempty" desc:"create/update: the area of the hook: workspace (default) | quest | step | note | note_tree (a note and everything under it)"`
		ScopeID        *int64   `json:"scope_id,omitempty" desc:"create/update: the id of the quest, step or note of the area (not for workspace)"`
		CooldownSec    *int     `json:"cooldown_sec,omitempty" desc:"create/update: least seconds between two runs for the same event and entity (default 5; note_updated is never faster than 30)"`
		MaxPerHour     *int     `json:"max_per_hour,omitempty" desc:"create/update: cap on runs per hour (default 120); a hook that goes over is switched off with a reason"`
		IncludePrivate *bool    `json:"include_private,omitempty" desc:"create/update: let the events of private notes in (default false)"`
		Limit          int      `json:"limit,omitempty" desc:"list: default 30, max 100"`
		Cursor         string   `json:"cursor,omitempty" desc:"list: next from the previous page"`
	}
	s := Typed("hook", "For step/шаг mirror (следить за квестом, зависимость, make a quest a step of another), use follow_quest({step_id:1778,quest_id:188}); it manages the hook and script. Workspace hooks: a signal (a quest, a step, a note, a variable, an attachment changed) runs a library script. Actions: list, get, create (signals + script_id), update (any field; quest_id=0 detaches from the quest), delete (to the trash for 30 days; stops firing; restore with trash), signals (the catalog: aliases, kinds, the fields each signal carries). The area (scope_kind/scope_id) and the limits keep a hook from storms. Owner-only for create/update/delete.",
		func(ctx context.Context, a args) (any, error) {
			extra := map[string]any{}
			if a.ScopeKind != nil {
				extra["scope_kind"] = *a.ScopeKind
				if a.ScopeID != nil {
					extra["scope_id"] = *a.ScopeID
				}
			}
			if a.CooldownSec != nil {
				extra["cooldown_sec"] = *a.CooldownSec
			}
			if a.MaxPerHour != nil {
				extra["max_per_hour"] = *a.MaxPerHour
			}
			if a.IncludePrivate != nil {
				extra["include_private"] = *a.IncludePrivate
			}
			return hookAction(ctx, c, "hook_"+a.Action, hookArgs{ID: a.ID, Name: a.Name, Enabled: a.Enabled, Events: a.Events, ScriptID: a.ScriptID,
				QuestID: a.QuestID, RunOn: a.RunOn, TimeoutSec: a.TimeoutSec, Limit: a.Limit, Cursor: a.Cursor, Extra: extra})
		})
	return []Tool{s}
}

type hookArgs struct {
	ID         int64
	Name       *string
	Enabled    *bool
	Events     []string
	ScriptID   int64
	QuestID    *int64
	RunOn      *string
	TimeoutSec *int
	Limit      int
	Cursor     string
	// Extra are the fields of hooks 2.0 that were given (area, limits), sent as they are.
	Extra map[string]any
}

func hookAction(ctx context.Context, c *Client, action string, a hookArgs) (any, error) {
	switch action {
	case "hook_list":
		var rows []map[string]any
		if err := c.Do(ctx, http.MethodGet, "/api/hooks", nil, nil, &rows); err != nil {
			return nil, err
		}
		limit := a.Limit
		if limit < 1 {
			limit = 30
		}
		if limit > 100 {
			limit = 100
		}
		offset, err := parseCursorOffset(a.Cursor)
		if err != nil {
			return nil, err
		}
		total := len(rows)
		start := min(offset, total)
		end := min(start+limit, total)
		items := make([]map[string]any, 0, end-start)
		for _, h := range rows[start:end] {
			it := map[string]any{}
			for k, v := range h {
				if k == "signals_raw" {
					continue
				}
				if k == "created_at" || k == "updated_at" {
					if s := trimTimestamp(v); s != "" {
						it[k] = s
					}
					continue
				}
				it[k] = v
			}
			items = append(items, it)
		}
		out := map[string]any{"items": items, "total": total, "truncated": end < total, "workspace": c.Workspace(ctx)}
		if end < total {
			setNext(out, true, strconv.Itoa(end))
		}
		return out, nil
	case "hook_get":
		if a.ID < 1 {
			return nil, &Err{422, "get needs id"}
		}
		var h map[string]any
		if err := c.Do(ctx, http.MethodGet, fmt.Sprintf("/api/hooks/%d", a.ID), nil, nil, &h); err != nil {
			return nil, err
		}
		return h, nil
	case "hook_signals":
		var cat map[string]any
		if err := c.Do(ctx, http.MethodGet, "/api/hook-signals", nil, nil, &cat); err != nil {
			return nil, err
		}
		return cat, nil
	case "hook_create":
		if len(a.Events) == 0 || a.ScriptID < 1 {
			return nil, &Err{422, "create needs signals and script_id"}
		}
		var h map[string]any
		if err := c.Do(ctx, http.MethodPost, "/api/hooks", nil, hookBody(a.Name, a.Enabled, a.Events, a.ScriptID, a.QuestID, a.RunOn, a.TimeoutSec, a.Extra), &h); err != nil {
			return nil, err
		}
		return h, nil
	case "hook_update":
		if a.ID < 1 {
			return nil, &Err{422, "update needs id"}
		}
		body := hookBody(a.Name, a.Enabled, a.Events, a.ScriptID, a.QuestID, a.RunOn, a.TimeoutSec, a.Extra)
		if len(body) == 0 {
			return nil, &Err{422, "provide at least one field to change"}
		}
		var h map[string]any
		if err := c.Do(ctx, http.MethodPatch, fmt.Sprintf("/api/hooks/%d", a.ID), nil, body, &h); err != nil {
			return nil, err
		}
		return h, nil
	case "hook_delete":
		if a.ID < 1 {
			return nil, &Err{422, "delete needs id"}
		}
		if err := c.Do(ctx, http.MethodDelete, fmt.Sprintf("/api/hooks/%d", a.ID), nil, nil, nil); err != nil {
			return nil, err
		}
		return ok(ctx, c, a.ID, map[string]any{"deleted": true, "trashed": true}), nil
	}
	return nil, &Err{422, "action: list, get, create, update, delete or signals"}
}

// hookBody is the request body from the fields that were given; quest_id 0 is sent as null (detach).
func hookBody(name *string, enabled *bool, events []string, scriptID int64, questID *int64, runOn *string, timeout *int, extra map[string]any) map[string]any {
	body := map[string]any{}
	if name != nil {
		body["name"] = *name
	}
	if enabled != nil {
		body["enabled"] = *enabled
	}
	if len(events) > 0 {
		body["signals"] = events
	}
	if scriptID > 0 {
		body["script_id"] = scriptID
	}
	if questID != nil {
		if *questID == 0 {
			body["quest_id"] = nil
		} else {
			body["quest_id"] = *questID
		}
	}
	if runOn != nil {
		body["run_on"] = *runOn
	}
	if timeout != nil {
		body["timeout_sec"] = *timeout
	}
	for k, v := range extra {
		body[k] = v
	}
	return body
}
