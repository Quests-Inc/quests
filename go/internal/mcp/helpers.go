package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const defaultMaxChars = 4000

// text cuts s to max runes starting at rune offset off; the second value says how much there is in total.
func text(s string, max, off int) (out string, total int, truncated bool) {
	if max <= 0 {
		max = defaultMaxChars
	}
	r := []rune(s)
	total = len(r)
	if off < 0 {
		off = 0
	}
	if off > total {
		off = total
	}
	end := off + max
	if end >= total {
		return string(r[off:]), total, false
	}
	return string(r[off:end]), total, true
}

// withText adds the description fields of a possibly long text to out.
func withText(out map[string]any, key, s string, max, off int) {
	t, total, trunc := text(s, max, off)
	out[key] = t
	out[key+"_len"] = total
	if trunc || off > 0 {
		out[key+"_truncated"] = trunc
		if trunc {
			out[key+"_next_offset"] = off + utf8.RuneCountInString(t)
		}
	}
}

func values(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			v.Set(kv[i], kv[i+1])
		}
	}
	return v
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// quiet is the query every mutation sends: it tells the API the call came from MCP and, by default, not to toast.
func mutationQuery(quiet *bool) url.Values {
	v := url.Values{"source": {"mcp"}}
	if quiet == nil || *quiet {
		v.Set("quiet", "1")
	}
	return v
}

// ok is the shape every mutation answers with.
func ok(ctx context.Context, c *Client, id int64, extra map[string]any) map[string]any {
	out := map[string]any{"id": id, "ok": true, "workspace": c.Workspace(ctx)}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// resolveID turns "12", or a name/substring of a title/slug/label, into an id via GET path
// (the same convention as the CLI: exact match wins, otherwise a unique substring).
func resolveID(ctx context.Context, c *Client, path, raw string, fields ...string) (*int64, error) {
	t := strings.TrimSpace(raw)
	switch strings.ToLower(t) {
	case "", "none", "-", "null", "нет":
		return nil, nil
	}
	if n, err := strconv.ParseInt(t, 10, 64); err == nil {
		return &n, nil
	}
	var rows []map[string]any
	if err := c.Do(ctx, "GET", path, nil, nil, &rows); err != nil {
		return nil, err
	}
	needle := strings.ToLower(t)
	var exact, part []int64
	for _, row := range rows {
		id, _ := row["id"].(float64)
		for _, f := range fields {
			v := strings.ToLower(fmt.Sprint(row[f]))
			if v == needle {
				exact = append(exact, int64(id))
				break
			}
			if strings.Contains(v, needle) {
				part = append(part, int64(id))
				break
			}
		}
	}
	m := part
	if len(exact) > 0 {
		m = exact
	}
	switch len(m) {
	case 0:
		return nil, &Err{404, fmt.Sprintf("%q not found in %s", raw, path)}
	case 1:
		return &m[0], nil
	}
	return nil, &Err{422, fmt.Sprintf("several matches for %q in %s; pass a numeric id", raw, path)}
}

func clampLimit(n, def int) int {
	if n <= 0 {
		return def
	}
	if n > 100 {
		return 100
	}
	return n
}

// getPage fetches a compact-list endpoint. A server from before the summary API ignores the
// parameters and answers with a plain array: say so instead of failing on the shape.
func getPage(ctx context.Context, c *Client, path string, q url.Values) (map[string]any, error) {
	var raw json.RawMessage
	if err := c.Do(ctx, http.MethodGet, path, q, nil, &raw); err != nil {
		return nil, err
	}
	var page map[string]any
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, &Err{501, "the Quests server is older than this MCP (no compact lists): update the server"}
	}
	return page, nil
}

// parseCursorOffset parses a stringified non-negative offset cursor used by in-memory list pagination.
func parseCursorOffset(cursor string) (int, error) {
	if strings.TrimSpace(cursor) == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(cursor))
	if err != nil || n < 0 {
		return 0, &Err{422, "invalid cursor"}
	}
	return n, nil
}

// roundScore rounds ranking scores to 2 decimals to avoid noisy float tails.
func roundScore(v any) any {
	if f, ok := v.(float64); ok {
		return math.Round(f*100) / 100
	}
	return v
}

// setNext adds "next" only when truncated is true and next is non-empty.
func setNext(out map[string]any, truncated bool, next string) {
	if truncated && next != "" {
		out["next"] = next
	}
}

// truncateWords cuts s to at most maxRunes, preferring the last whitespace boundary, adding "…".
func truncateWords(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	cut := maxRunes
	for i := maxRunes; i > maxRunes/2; i-- {
		if r[i] == ' ' || r[i] == '\t' {
			cut = i
			break
		}
	}
	return strings.TrimRight(string(r[:cut]), " ,;:-—«(") + "…"
}
func trimTimestamp(v any) string {
	s := str(v)
	dot := strings.IndexByte(s, '.')
	if dot == -1 {
		return s
	}
	for i := dot + 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return s[:dot] + s[i:]
		}
	}
	return s[:dot]
}

// activeFlags collects names of boolean flags that are true, in order.
func activeFlags(row map[string]any, pairs ...string) []string {
	var out []string
	for i := 0; i+1 < len(pairs); i += 2 {
		if b, _ := row[pairs[i]].(bool); b {
			out = append(out, pairs[i+1])
		}
	}
	return out
}

// slimQuest keeps only key fields and active (non-default) flags for quest list rows.
func slimQuest(q map[string]any) map[string]any {
	out := map[string]any{
		"id":     q["id"],
		"title":  q["title"],
		"status": q["status"],
	}
	if sig := str(q["significance"]); sig != "" && sig != "common" {
		out["significance"] = sig
	}
	if q["questline_id"] != nil {
		out["questline_id"] = q["questline_id"]
	}
	if q["category_id"] != nil {
		out["category_id"] = q["category_id"]
	}
	if q["deadline_at"] != nil {
		out["deadline_at"] = trimTimestamp(q["deadline_at"])
	}
	if pl := str(q["progress_label"]); pl != "" {
		out["progress"] = pl
	} else if q["steps_total"] != nil {
		out["progress"] = fmt.Sprintf("%d / %d", int(num(q["steps_done"])), int(num(q["steps_total"])))
	}
	if dl := int(num(q["description_len"])); dl > 0 {
		out["description_len"] = dl
	}
	if ns, ok := q["next_step"].(map[string]any); ok {
		nt := str(ns["title"])
		if nt != "" && nt != str(q["title"]) {
			out["next_step"] = map[string]any{"id": ns["id"], "title": nt}
		} else if ns["id"] != nil && int(num(q["steps_total"])) > 1 {
			out["next_step"] = map[string]any{"id": ns["id"], "title": nt}
		}
	}
	if fp := str(q["failure_policy"]); fp != "" && fp != "fail_fast" {
		out["failure_policy"] = fp
	}
	if flags := activeFlags(q,
		"pinned", "pinned",
		"overlay_hidden", "overlay_hidden",
		"automated", "automated",
		"in_auto_progress", "in_auto_progress",
		"failure_inbox", "failure_inbox",
	); len(flags) > 0 {
		out["flags"] = flags
	}
	if u := trimTimestamp(q["updated_at"]); u != "" {
		out["updated_at"] = u
	}
	return out
}

// slimNote keeps only key fields and active (non-default) flags for note list rows and children.
func slimNote(n map[string]any) map[string]any {
	out := map[string]any{
		"id":    n["id"],
		"title": n["title"],
	}
	if n["parent_id"] != nil {
		out["parent_id"] = n["parent_id"]
	}
	if dl := int(num(n["description_len"])); dl > 0 {
		out["description_len"] = dl
	}
	if flags := activeFlags(n,
		"is_category", "category",
		"is_private", "private",
		"is_readme", "readme",
		"is_sample", "sample",
		"pinned", "pinned",
		"outdated", "outdated",
		"has_check", "check",
	); len(flags) > 0 {
		out["flags"] = flags
	}
	if outd, _ := n["outdated"].(bool); outd {
		if r := str(n["outdated_reason"]); r != "" {
			out["outdated_reason"] = r
		}
	}
	if u := trimTimestamp(n["updated_at"]); u != "" {
		out["updated_at"] = u
	}
	return out
}

func mapItems(page map[string]any, fn func(map[string]any) map[string]any) {
	rows, ok := page["items"].([]any)
	if !ok {
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if m, ok := r.(map[string]any); ok {
			out = append(out, fn(m))
		}
	}
	page["items"] = out
}
