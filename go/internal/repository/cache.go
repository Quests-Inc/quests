package repository

import (
	"context"
	"path"
	"strings"
	"time"
)

func (h *Handler) saveRepoCache(ctx context.Context, repoID int64, commit Commit, branch string, branchesCount int) {
	if h.DB == nil {
		return
	}
	var commitAt any
	if commit.Date != "" {
		if t, err := time.Parse(time.RFC3339, commit.Date); err == nil {
			commitAt = t.UTC()
		} else if t, err := time.Parse(time.RFC3339Nano, commit.Date); err == nil {
			commitAt = t.UTC()
		}
	}
	_, _ = h.DB.ExecContext(ctx, `
		UPDATE repository
		SET last_commit_sha = ?,
		    last_commit_title = ?,
		    last_commit_author = ?,
		    last_commit_at = ?,
		    active_branch = ?,
		    branches_count = ?,
		    last_synced_at = CURRENT_TIMESTAMP,
		    last_sync_error = ''
		WHERE id = ?`,
		commit.ID, commit.Title, commit.Author, commitAt, branch, branchesCount, repoID)
}

func (h *Handler) saveRepoSyncError(ctx context.Context, repoID int64, msg string) {
	if h.DB == nil {
		return
	}
	msg = strings.TrimSpace(msg)
	if len(msg) > 240 {
		msg = msg[:240]
	}
	_, _ = h.DB.ExecContext(ctx, `
		UPDATE repository
		SET last_synced_at = CURRENT_TIMESTAMP,
		    last_sync_error = ?
		WHERE id = ?`,
		msg, repoID)
}

// refreshLocalRepoCache reads refs and HEAD commit from a local bare git directory
// and persists the snapshot into repository cache columns.
func (h *Handler) refreshLocalRepoCache(ctx context.Context, wsID int64, repo *Record) {
	if h.DB == nil || repo.Kind != "local" {
		return
	}
	dir := h.directory(wsID, repo.ID)
	recoverDirectory(dir)
	raw, err := Git(ctx, dir, "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	if err != nil {
		return
	}
	var branches []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "" {
			branches = append(branches, line)
		}
	}
	if len(branches) == 0 {
		now := time.Now().UTC()
		_, _ = h.DB.ExecContext(ctx, `
			UPDATE repository
			SET last_commit_sha = '',
			    last_commit_title = '',
			    last_commit_author = '',
			    last_commit_at = NULL,
			    active_branch = ?,
			    branches_count = 0,
			    last_synced_at = ?,
			    last_sync_error = ''
			WHERE id = ?`, repo.Branch, now, repo.ID)
		repo.ActiveBranch = repo.Branch
		repo.BranchesCount = 0
		s := now.Format(time.RFC3339)
		repo.LastSyncedAt = &s
		repo.LastSyncError = ""
		return
	}
	active := repo.Branch
	hasActive := false
	for _, b := range branches {
		if b == active {
			hasActive = true
			break
		}
	}
	if !hasActive {
		active = branches[0]
	}
	logRaw, err := Git(ctx, dir, "log", "-1", "--format=%H%x00%s%x00%an%x00%aI", "refs/heads/"+active, "--")
	if err != nil {
		return
	}
	parts := strings.Split(strings.TrimSpace(string(logRaw)), "\x00")
	if len(parts) != 4 {
		return
	}
	c := Commit{ID: parts[0], Title: parts[1], Author: parts[2], Date: parts[3]}
	h.saveRepoCache(ctx, repo.ID, c, active, len(branches))
	repo.LastCommitSHA = c.ID
	repo.LastCommitTitle = c.Title
	repo.LastCommitAuthor = c.Author
	repo.LastCommitAt = &c.Date
	repo.ActiveBranch = active
	repo.BranchesCount = len(branches)
	now := time.Now().UTC().Format(time.RFC3339)
	repo.LastSyncedAt = &now
	repo.LastSyncError = ""
}

// findReadme picks the best README file in a directory listing (case-insensitive).
func findReadme(tree []Entry) *Entry {
	rank := func(name string) int {
		switch strings.ToLower(path.Base(name)) {
		case "readme.md":
			return 1
		case "readme.markdown":
			return 2
		case "readme.txt":
			return 3
		case "readme":
			return 4
		default:
			return 0
		}
	}
	var best *Entry
	bestRank := 99
	for i := range tree {
		e := &tree[i]
		if e.Kind == "directory" {
			continue
		}
		r := rank(e.Name)
		if r > 0 && r < bestRank {
			best = e
			bestRank = r
		}
	}
	return best
}
