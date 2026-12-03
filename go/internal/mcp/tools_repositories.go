package mcp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// Git operations (clone/push) are deliberately not tools: the API serves ordinary
// git smart HTTP at the clone path, and the agent drives it with the git CLI. These
// tools are the catalog: what exists, how to reach it, and its metadata.
func repositoryTools(c *Client) []Tool {
	type none struct{}
	list := Typed("repo_list", "Repositories of the active workspace: id, slug, title, kind (local/github/gitlab), default branch, size, clone path, links. Catalog and metadata only — clone/push stays ordinary git (the recipe is on repo_create).",
		func(ctx context.Context, _ none) (any, error) {
			var out struct {
				Items      []map[string]any `json:"items"`
				QuotaBytes int64            `json:"quota_bytes"`
			}
			if err := c.Do(ctx, http.MethodGet, "/api/repositories", nil, nil, &out); err != nil {
				return nil, err
			}
			items := make([]map[string]any, 0, len(out.Items))
			for _, r := range out.Items {
				item := map[string]any{
					"id": r["id"], "slug": r["slug"], "title": r["title"], "kind": r["kind"], "branch": r["branch"],
					"clone_path": r["clone_url"], "bytes": r["bytes"], "has_token": r["has_token"],
				}
				if u, _ := r["url"].(string); u != "" {
					item["url"] = u
				}
				if ls, ok := r["links"].([]any); ok && len(ls) > 0 {
					item["links"] = ls
				}
				items = append(items, item)
			}
			return map[string]any{"items": items, "total": len(items), "quota_bytes": out.QuotaBytes, "workspace": c.Workspace(ctx)}, nil
		})

	type ownerArg struct {
		Kind string `json:"kind" desc:"quest | questline | note"`
		ID   int64  `json:"id"`
	}
	type createArgs struct {
		Title  string    `json:"title"`
		Kind   string    `json:"kind,omitempty" desc:"local (default) | github | gitlab"`
		Slug   string    `json:"slug,omitempty" desc:"url-safe name, the fixed part of the clone path"`
		URL    string    `json:"url,omitempty" desc:"provider URL; required for github/gitlab"`
		Branch string    `json:"branch,omitempty" desc:"default branch, main by default"`
		Token  string    `json:"token,omitempty" desc:"provider read-token for a mirror"`
		Owner  *ownerArg `json:"owner,omitempty" desc:"also link it to that quest/questline/note"`
	}
	create := Typed("repo_create", "Create a repository in the active workspace (owner-only): local — a fresh bare repo on the server, or a github/gitlab mirror with an optional read-token. The answer carries the clone path; push stays ordinary git: basic auth with your account login and a token of this workspace as the password, push is owner-only.",
		func(ctx context.Context, a createArgs) (any, error) {
			if a.Title == "" {
				return nil, &Err{422, "title required"}
			}
			kind := a.Kind
			if kind == "" {
				kind = "local"
			}
			if kind != "local" && a.URL == "" {
				return nil, &Err{422, "url required for kind " + kind}
			}
			body := map[string]any{"title": a.Title, "kind": kind}
			if a.Slug != "" {
				body["slug"] = a.Slug
			}
			if a.URL != "" {
				body["url"] = a.URL
			}
			if a.Branch != "" {
				body["branch"] = a.Branch
			}
			if a.Token != "" {
				body["token"] = a.Token
			}
			if a.Owner != nil && a.Owner.Kind != "" {
				body["owner"] = map[string]any{"kind": a.Owner.Kind, "id": a.Owner.ID}
			}
			var out struct {
				ID int64 `json:"id"`
			}
			// A taken slug answers 409 with the API's own message, readable as-is.
			if err := c.Do(ctx, http.MethodPost, "/api/repositories", nil, body, &out); err != nil {
				return nil, err
			}
			clone := c.repoClonePath(ctx, out.ID)
			res := map[string]any{"id": out.ID, "ok": true, "clone_path": clone, "workspace": c.Workspace(ctx)}
			if kind == "local" && clone != "" {
				res["push"] = fmt.Sprintf("git push to %s — basic auth: your account login, a token of this workspace as the password; push is owner-only", clone)
			}
			return res, nil
		})

	type updateArgs struct {
		ID     int64   `json:"id"`
		Title  *string `json:"title,omitempty"`
		Slug   *string `json:"slug,omitempty" desc:"the named clone path changes with it"`
		Branch *string `json:"branch,omitempty" desc:"default branch"`
		URL    *string `json:"url,omitempty" desc:"provider URL; not for local"`
		Token  *string `json:"token,omitempty" desc:"replace the provider read-token; an empty string removes it"`
	}
	update := Typed("repo_update", "Change a repository (owner-only): title, slug, default branch, the provider URL of a mirror, or replace/remove its provider read-token.",
		func(ctx context.Context, a updateArgs) (any, error) {
			body := map[string]any{}
			for k, v := range map[string]*string{"title": a.Title, "slug": a.Slug, "branch": a.Branch, "url": a.URL, "token": a.Token} {
				if v != nil {
					body[k] = *v
				}
			}
			if len(body) == 0 {
				return nil, &Err{422, "provide at least one field"}
			}
			if err := c.Do(ctx, http.MethodPatch, "/api/repositories/"+itoa(a.ID), nil, body, nil); err != nil {
				return nil, err
			}
			return map[string]any{"id": a.ID, "ok": true, "workspace": c.Workspace(ctx)}, nil
		})

	return []Tool{list, create, update}
}

// repoClonePath looks the fresh repository up by id and returns its absolute clone URL
// ("" when the listing fails — the id alone is still enough to find it later).
func (c *Client) repoClonePath(ctx context.Context, id int64) string {
	var out struct {
		Items []struct {
			ID       int64  `json:"id"`
			CloneURL string `json:"clone_url"`
		} `json:"items"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/repositories", nil, nil, &out); err != nil {
		return ""
	}
	for _, r := range out.Items {
		if r.ID == id && r.CloneURL != "" {
			if strings.HasPrefix(r.CloneURL, "/") {
				return c.base + r.CloneURL
			}
			return r.CloneURL
		}
	}
	return ""
}
