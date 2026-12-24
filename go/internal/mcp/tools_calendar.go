package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/quests-inc/quests/go/internal/platform/search"
)

type calendarFields struct {
	Title             *string `json:"title,omitempty"`
	Description       *string `json:"description,omitempty" desc:"markdown"`
	StartsAt          *string `json:"starts_at,omitempty" desc:"RFC3339 with timezone, converted to UTC"`
	EndsAt            *string `json:"ends_at,omitempty" desc:"RFC3339, not before starts_at"`
	AllDay            *bool   `json:"all_day,omitempty"`
	Color             *string `json:"color,omitempty" desc:"hex colour"`
	CoverAttachmentID *int64  `json:"cover_attachment_id,omitempty" desc:"event attachment id used as poster cover"`
	CoverFocus        *int    `json:"cover_focus,omitempty" desc:"vertical crop position 0..100 for event poster cover"`
}

func calendarTools(c *Client) []Tool {
	type args struct {
		Action string `json:"action" enum:"list,get,create,update,delete,set_cover,clear_cover"`
		ID     int64  `json:"id,omitempty" desc:"get/update/delete/set_cover/clear_cover"`
		calendarFields
		FilePath string `json:"file_path,omitempty" desc:"set_cover: local path to image (png/jpg/webp/gif/svg, up to 10 MiB)"`
		Query    string `json:"q,omitempty" desc:"list: shared text/ID search, e.g. event=12 or 12"`
		Limit    int    `json:"limit,omitempty" desc:"list: default 20, max 100"`
		Cursor   string `json:"cursor,omitempty" desc:"list: next from the previous page"`
		MaxChars int    `json:"max_chars,omitempty" desc:"get: description cut, default 4000"`
		Offset   int    `json:"offset,omitempty" desc:"get: rune offset to continue description"`
	}
	event := Typed("event", "Calendar events (start/end/all-day), distinct from automation hook signals. Actions: list (compact pages; q uses shared search), get, create (title, starts_at, ends_at), update (only supplied fields), delete (permanently removes the event; linked quests keep their resolved date as a fixed deadline, urgency window and expiry policy), set_cover (upload poster cover from file_path and/or set cover_focus 0..100), clear_cover (remove poster cover). Quest bindings are live: moving an event recomputes their due dates atomically. Use create_quest/update_quest event_id, event_edge, event_dir and event_offset_seconds; duration_seconds and expire_on_deadline work with either deadline source. Colour and cover_focus go here; icons (built-in name or image) go through the icon tool.", func(ctx context.Context, a args) (any, error) {
		if a.Action != "list" && a.Action != "create" && a.ID <= 0 {
			return nil, &Err{422, "provide a positive event id"}
		}
		path := fmt.Sprintf("/api/calendar/events/%d", a.ID)
		switch a.Action {
		case "list":
			offset := 0
			if a.Cursor != "" {
				var err error
				offset, err = strconv.Atoi(a.Cursor)
				if err != nil || offset < 0 {
					return nil, &Err{422, "invalid event cursor"}
				}
			}
			limit := clampLimit(a.Limit, 20)
			if a.Query != "" {
				var page search.Page
				if err := c.Do(ctx, http.MethodPost, "/api/search", nil, search.Request{Query: a.Query, Types: []string{"event"}, Limit: limit, Offset: offset}, &page); err != nil {
					return nil, err
				}
				items := []map[string]any{}
				for _, hit := range page.Hits {
					var row map[string]any
					if err := c.Do(ctx, http.MethodGet, fmt.Sprintf("/api/calendar/events/%d", hit.ID), nil, nil, &row); err != nil {
						return nil, err
					}
					items = append(items, calendarSummary(row))
				}
				out := map[string]any{"items": items, "truncated": page.More, "workspace": c.Workspace(ctx)}
				if page.More {
					setNext(out, true, strconv.Itoa(page.Next))
				}
				return out, nil
			}
			var rows []map[string]any
			if err := c.Do(ctx, http.MethodGet, "/api/calendar/events", nil, nil, &rows); err != nil {
				return nil, err
			}
			start := min(offset, len(rows))
			end := min(start+limit, len(rows))
			items := []map[string]any{}
			for _, row := range rows[start:end] {
				items = append(items, calendarSummary(row))
			}
			out := map[string]any{"items": items, "total": len(rows), "truncated": end < len(rows), "workspace": c.Workspace(ctx)}
			if end < len(rows) {
				setNext(out, true, strconv.Itoa(end))
			}
			return out, nil
		case "get":
			var row map[string]any
			if err := c.Do(ctx, http.MethodGet, path, nil, nil, &row); err != nil {
				return nil, err
			}
			withText(row, "description", str(row["description"]), a.MaxChars, a.Offset)
			row["workspace"] = c.Workspace(ctx)
			return row, nil
		case "create", "update":
			raw, _ := json.Marshal(a.calendarFields)
			body := map[string]any{}
			_ = json.Unmarshal(raw, &body)
			if a.Action == "create" && (a.Title == nil || a.StartsAt == nil || a.EndsAt == nil) {
				return nil, &Err{422, "create needs title, starts_at and ends_at"}
			}
			if len(body) == 0 {
				return nil, &Err{422, "provide at least one field to update"}
			}
			method := http.MethodPatch
			if a.Action == "create" {
				method = http.MethodPost
				path = "/api/calendar/events"
			}
			var row map[string]any
			if err := c.Do(ctx, method, path, nil, body, &row); err != nil {
				return nil, err
			}
			return ok(ctx, c, int64(num(row["id"])), map[string]any{"title": row["title"], "starts_at": row["starts_at"], "ends_at": row["ends_at"]}), nil
		case "delete":
			if err := c.Do(ctx, http.MethodDelete, path, nil, nil, nil); err != nil {
				return nil, err
			}
			return ok(ctx, c, a.ID, map[string]any{"linked_quests": "kept their last resolved fixed deadline and options"}), nil
		case "set_cover":
			var row map[string]any
			patch := map[string]any{}
			if a.CoverFocus != nil {
				patch["cover_focus"] = *a.CoverFocus
			}
			if a.FilePath != "" {
				var att map[string]any
				if err := uploadFile(ctx, c, fmt.Sprintf("/api/events/%d/attachments", a.ID), a.FilePath, nil, &att); err != nil {
					return nil, err
				}
				patch["cover_attachment_id"] = int64(num(att["id"]))
			} else if a.CoverAttachmentID != nil {
				patch["cover_attachment_id"] = *a.CoverAttachmentID
			}
			if len(patch) == 0 {
				return nil, &Err{422, "set_cover needs file_path, cover_attachment_id and/or cover_focus"}
			}
			if err := c.Do(ctx, http.MethodPatch, path, nil, patch, &row); err != nil {
				return nil, err
			}
			return ok(ctx, c, a.ID, map[string]any{"cover_attachment_id": row["cover_attachment_id"], "cover_url": row["cover_url"], "cover_focus": row["cover_focus"]}), nil
		case "clear_cover":
			var row map[string]any
			if err := c.Do(ctx, http.MethodPatch, path, nil, map[string]any{"cover_attachment_id": nil, "cover_focus": 50}, &row); err != nil {
				return nil, err
			}
			return ok(ctx, c, a.ID, map[string]any{"cover_attachment_id": row["cover_attachment_id"], "cover_url": row["cover_url"], "cover_focus": row["cover_focus"]}), nil
		default:
			return nil, &Err{422, "unknown calendar event action"}
		}
	})
	type searchArgs struct {
		Query    string             `json:"q" desc:"query string; supports kind=ID, bare ID, text, typos, var:name"`
		Types    []string           `json:"types,omitempty" desc:"entity kinds to search, e.g. quest, note, questline, step, template, event"`
		Filters  []search.Filter    `json:"filters,omitempty" desc:"optional structured filters (key, values, not, all, kind)"`
		Allowed  map[string][]int64 `json:"allowed,omitempty" desc:"optional allowlist of entity ids keyed by kind"`
		Excluded map[string][]int64 `json:"excluded,omitempty" desc:"optional denylist of entity ids keyed by kind"`
		Limit    int                `json:"limit,omitempty" desc:"page size, default 10, max 50"`
		Offset   int                `json:"offset,omitempty" desc:"offset from previous page next"`
	}
	find := Typed("search_entities", "Shared workspace entity search: exact kind=ID or bare ID first, then title/body and title typos. Types narrow the entity kinds; filters and allowed/excluded scopes apply before pagination. Filter key var with value name or name=value matches a note's own variable (var: tokens in q do the same); -var: excludes. Returns hits {kind,id,title,where,snippet,score,parent_kind,parent_id}, more and next (offset). Private notes are excluded for MCP. This is entity discovery, not in-document text search.", func(ctx context.Context, a searchArgs) (any, error) {
		lim := a.Limit
		if lim <= 0 {
			lim = 10
		}
		if lim > 50 {
			lim = 50
		}
		req := search.Request{
			Query:    a.Query,
			Types:    a.Types,
			Filters:  a.Filters,
			Allowed:  a.Allowed,
			Excluded: a.Excluded,
			Limit:    lim,
			Offset:   a.Offset,
		}
		var page map[string]any
		if err := c.Do(ctx, http.MethodPost, "/api/search", nil, req, &page); err != nil {
			return nil, err
		}
		if hits, ok := page["hits"].([]any); ok {
			for _, r := range hits {
				if m, ok := r.(map[string]any); ok {
					m["score"] = roundScore(m["score"])
				}
			}
		}
		page["workspace"] = c.Workspace(ctx)
		return page, nil
	})
	return []Tool{event, find}
}
func calendarSummary(row map[string]any) map[string]any {
	out := map[string]any{
		"id":        row["id"],
		"title":     row["title"],
		"starts_at": trimTimestamp(row["starts_at"]),
		"ends_at":   trimTimestamp(row["ends_at"]),
	}
	if ad, _ := row["all_day"].(bool); ad {
		out["all_day"] = true
	}
	if dl := len([]rune(str(row["description"]))); dl > 0 {
		out["description_len"] = dl
	}
	return out
}
