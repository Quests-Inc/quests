package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/apperr"
	platformdb "github.com/quests-inc/quests/go/internal/platform/db"
	"github.com/quests-inc/quests/go/internal/platform/slugs"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// ErrNotFound is the shared "no such thing" error (platform/apperr), so handlers recognise it from any context.
var ErrNotFound = apperr.ErrNotFound

var ErrWorkspaceName = errors.New("workspace name must not be empty")

var ErrWorkspaceSlug = errors.New("slug: до 63 символов, строчные латинские буквы, цифры и одиночные дефисы между ними")
var ErrWorkspaceSlugTaken = errors.New("slug пространства уже занят")

type Workspace struct {
	Slug       string    `json:"slug"`
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Color      string    `json:"color"`
	Icon       string    `json:"icon"`
	CustomIcon *string   `json:"custom_icon,omitempty"`
	IconURL    *string   `json:"icon_url,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	Role       string    `json:"role,omitempty"`
}

// withIconURL fills the view fields of a workspace row read from the database.
// The icon URL is versioned by the file name: every upload writes a new
// name, so the week of icon caching in httpx.ServeIcon costs no freshness.
func (w *Workspace) withIconURL() {
	if w.CustomIcon != nil && *w.CustomIcon != "" {
		u := fmt.Sprintf("/api/workspaces/%d/icon?v=%s", w.ID, url.PathEscape(*w.CustomIcon))
		w.IconURL = &u
	}
}

// WorkspaceIDs lists every workspace; background loops iterate it.
func (s *Store) WorkspaceIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM workspace WHERE deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ForEachWorkspace runs fn once per workspace with that workspace on the context.
func (s *Store) ForEachWorkspace(ctx context.Context, fn func(ctx context.Context, id int64)) error {
	ids, err := s.WorkspaceIDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fn(wsctx.With(ctx, id), id)
	}
	return nil
}

// UserWorkspaces lists the workspaces a user belongs to.
func (s *Store) UserWorkspaces(ctx context.Context, userID int64) ([]Workspace, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT w.id, w.name, w.created_at, m.role, w.color, w.icon, w.slug, w.custom_icon
		FROM workspace w JOIN workspace_member m ON m.workspace_id = w.id
		WHERE m.user_id = ? AND w.deleted_at IS NULL ORDER BY w.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Workspace
	for rows.Next() {
		var w Workspace
		var created string
		var custom sql.NullString
		if err := rows.Scan(&w.ID, &w.Name, &created, &w.Role, &w.Color, &w.Icon, &w.Slug, &custom); err != nil {
			return nil, err
		}
		w.CreatedAt, _ = timeutil.ParseFlexible(created)
		if custom.Valid {
			w.CustomIcon = &custom.String
		}
		w.withIconURL()
		out = append(out, w)
	}
	return out, rows.Err()
}

// AddWorkspaceMember adds (or updates the role of) a user in a workspace.
func (s *Store) AddWorkspaceMember(ctx context.Context, workspaceID, userID int64, role string) error {
	if role == "" {
		role = "owner"
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO workspace_member (workspace_id, user_id, role) VALUES (?, ?, ?)
		ON CONFLICT (workspace_id, user_id) DO UPDATE SET role = excluded.role`,
		workspaceID, userID, role)
	return err
}

// MaxOwnedWorkspaces bounds how many live workspaces one account may own, so an account
// (invited ones included) cannot fill the database with workspaces and imports.
const MaxOwnedWorkspaces = 10

var ErrWorkspaceLimit = errors.New("достигнут предел числа пространств у одного аккаунта")

// CreateWorkspace makes a new, empty workspace owned by userID. Seeding it with data (the category set,
// say) belongs to the contexts that own that data; the caller composes the steps.
func (s *Store) CreateWorkspace(ctx context.Context, userID int64, name string) (Workspace, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Workspace{}, ErrWorkspaceName
	}
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Workspace{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(75702, ?)`, userID); err != nil {
		return Workspace{}, err
	}
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_member m JOIN workspace w ON w.id = m.workspace_id
		 WHERE m.user_id = ? AND m.role = 'owner' AND w.deleted_at IS NULL`, userID).Scan(&owned); err != nil {
		return Workspace{}, err
	}
	if owned >= MaxOwnedWorkspaces {
		return Workspace{}, ErrWorkspaceLimit
	}
	now := timeutil.NowUTC()
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO workspace (name, created_at) VALUES (?, ?) RETURNING id`, name, timeutil.ToDBUTC(now)).Scan(&id); err != nil {
		return Workspace{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO workspace_member (workspace_id, user_id, role) VALUES (?, ?, 'owner')
		ON CONFLICT (workspace_id, user_id) DO UPDATE SET role = excluded.role`, id, userID); err != nil {
		return Workspace{}, err
	}
	if err := tx.Commit(); err != nil {
		return Workspace{}, err
	}
	return Workspace{ID: id, Slug: "workspace-" + fmt.Sprint(id), Name: name, CreatedAt: now, Role: "owner", Color: "#9a9a9a", Icon: "layers"}, nil
}

// EnsureUserWorkspace gives a user without any workspace one: the seeded
// workspace 1 if nobody owns it yet (the first account of an instance), else a
// fresh personal workspace (fresh = true: the caller seeds it, the default categories for one).
func (s *Store) EnsureUserWorkspace(ctx context.Context, userID int64, username string) (ws Workspace, fresh bool, err error) {
	have, err := s.UserWorkspaces(ctx, userID)
	if err != nil {
		return Workspace{}, false, err
	}
	if len(have) > 0 {
		return have[0], false, nil
	}
	var n int
	err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_member WHERE workspace_id = ?`, DefaultWorkspaceID).Scan(&n)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, false, err
	}
	if n == 0 {
		if err := s.AddWorkspaceMember(ctx, DefaultWorkspaceID, userID, "owner"); err != nil {
			return Workspace{}, false, err
		}
		return Workspace{ID: DefaultWorkspaceID, Name: "Основное", Role: "owner", Color: "#9a9a9a", Icon: "layers"}, false, nil
	}
	ws, err = s.CreateWorkspace(ctx, userID, username)
	return ws, err == nil, err
}

// AllWorkspaces lists every workspace (for callers with no account).
func (s *Store) AllWorkspaces(ctx context.Context) ([]Workspace, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, created_at, color, icon, slug, custom_icon FROM workspace WHERE deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Workspace
	for rows.Next() {
		var w Workspace
		var created string
		var custom sql.NullString
		if err := rows.Scan(&w.ID, &w.Name, &created, &w.Color, &w.Icon, &w.Slug, &custom); err != nil {
			return nil, err
		}
		w.CreatedAt, _ = timeutil.ParseFlexible(created)
		if custom.Valid {
			w.CustomIcon = &custom.String
		}
		w.withIconURL()
		out = append(out, w)
	}
	return out, rows.Err()
}

// GetWorkspace returns one live workspace.
func (s *Store) GetWorkspace(ctx context.Context, id int64) (Workspace, error) {
	var w Workspace
	var created, custom sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, name, created_at, color, icon, slug, custom_icon FROM workspace WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&w.ID, &w.Name, &created, &w.Color, &w.Icon, &w.Slug, &custom)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	if err != nil {
		return Workspace{}, err
	}
	w.CreatedAt, _ = timeutil.ParseFlexible(created.String)
	if custom.Valid {
		w.CustomIcon = &custom.String
	}
	w.withIconURL()
	return w, nil
}

// SetWorkspaceIcon records a custom icon file name and returns the name it replaces
// ("" when there was none), so the caller can remove the replaced file.
func (s *Store) SetWorkspaceIcon(ctx context.Context, id int64, filename string) (string, error) {
	old, err := s.GetWorkspace(ctx, id)
	if err != nil {
		return "", err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE workspace SET custom_icon=? WHERE id=? AND deleted_at IS NULL`, filename, id); err != nil {
		return "", err
	}
	if old.CustomIcon == nil {
		return "", nil
	}
	return *old.CustomIcon, nil
}

// ClearWorkspaceIcon drops the custom icon; the caller removes the file (dataDir != "").
func (s *Store) ClearWorkspaceIcon(ctx context.Context, id int64, dataDir string) (Workspace, error) {
	w, err := s.GetWorkspace(ctx, id)
	if err != nil {
		return Workspace{}, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE workspace SET custom_icon=NULL WHERE id=? AND deleted_at IS NULL`, id); err != nil {
		return Workspace{}, err
	}
	if w.CustomIcon != nil && *w.CustomIcon != "" && dataDir != "" {
		_ = os.Remove(filepath.Join(dataDir, "workspace-icons", *w.CustomIcon))
	}
	w.CustomIcon, w.IconURL = nil, nil
	return w, nil
}

var ErrMainWorkspace = errors.New("основное пространство нельзя удалить из интерфейса")

// RenameWorkspace changes the display name.
func (s *Store) RenameWorkspace(ctx context.Context, id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrWorkspaceName
	}
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE workspace SET name = ? WHERE id = ? AND deleted_at IS NULL`, name, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// WorkspaceName returns the name of a live workspace.
func (s *Store) WorkspaceName(ctx context.Context, id int64) (string, error) {
	var name string
	err := s.DB.QueryRowContext(ctx, `SELECT name FROM workspace WHERE id = ? AND deleted_at IS NULL`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return name, err
}

// DeleteWorkspace hides a workspace at once (its tokens, runners and sessions stop
// working) and schedules the purge. The main workspace (the one the instance started with) is
// refused: it is never one click away from gone.
func (s *Store) DeleteWorkspace(ctx context.Context, id int64) (purgeAt time.Time, err error) {
	var live int
	if err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM workspace WHERE id = ? AND deleted_at IS NULL`, id).Scan(&live); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, ErrNotFound
		}
		return time.Time{}, err
	}
	if id == DefaultWorkspaceID {
		return time.Time{}, ErrMainWorkspace
	}
	now := timeutil.NowUTC()
	if _, err := s.DB.ExecContext(ctx, `UPDATE workspace SET deleted_at = ? WHERE id = ?`, timeutil.ToDBUTC(now), id); err != nil {
		return time.Time{}, err
	}
	return now.Add(WorkspacePurgeAfter), nil
}

// RestoreWorkspace undoes a deletion that has not been purged yet (host CLI).
func (s *Store) RestoreWorkspace(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var locked bool
	if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(75703, ?)`, id).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return errors.New("workspace purge is already in progress")
	}
	res, err := tx.ExecContext(ctx, `UPDATE workspace SET deleted_at = NULL WHERE id = ? AND deleted_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

type DeletedWorkspace struct {
	ID      int64
	Name    string
	PurgeAt time.Time
}

// DeletedWorkspaces lists workspaces awaiting their purge.
func (s *Store) DeletedWorkspaces(ctx context.Context) ([]DeletedWorkspace, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, deleted_at FROM workspace WHERE deleted_at IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeletedWorkspace
	for rows.Next() {
		var d DeletedWorkspace
		var at string
		if err := rows.Scan(&d.ID, &d.Name, &at); err != nil {
			return nil, err
		}
		t, _ := timeutil.ParseFlexible(at)
		d.PurgeAt = t.Add(WorkspacePurgeAfter)
		out = append(out, d)
	}
	return out, rows.Err()
}

// PurgeAfter returns the grace period before a deleted workspace is purged.
func (s *Store) PurgeAfter() time.Duration { return WorkspacePurgeAfter }

// DueForPurge returns deleted workspaces whose grace period is over.
func (s *Store) DueForPurge(ctx context.Context) ([]int64, error) {
	cutoff := timeutil.NowUTC().Add(-WorkspacePurgeAfter)
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM workspace WHERE deleted_at IS NOT NULL AND deleted_at < ? ORDER BY id`, timeutil.ToDBUTC(cutoff))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// PurgeWorkspace removes the workspace row; every table's workspace_id cascades.
func (s *Store) PurgeWorkspace(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM workspace WHERE id = ? AND deleted_at IS NOT NULL`, id)
	return err
}

// AbortWorkspace hard-deletes a workspace that was just created for an import that failed.
func (s *Store) AbortWorkspace(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM workspace WHERE id = ?`, id)
	return err
}

var ErrWorkspaceAppearance = errors.New("цвет: #RRGGBB; иконка: document, flag, map, layers, target или scroll")
var workspaceColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// UpdateWorkspace changes only supplied fields; validation precedes the single write.
func (s *Store) UpdateWorkspace(ctx context.Context, id int64, name, color, icon, slug *string) error {
	if name != nil {
		n := strings.TrimSpace(*name)
		if n == "" {
			return ErrWorkspaceName
		}
		if len([]rune(n)) > 80 {
			n = string([]rune(n)[:80])
		}
		name = &n
	}
	if err := CheckWorkspaceAppearance(color, icon); err != nil {
		return err
	}
	if slug != nil && !slugs.Valid(*slug) {
		return ErrWorkspaceSlug
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE workspace SET slug=COALESCE(?,slug), name=COALESCE(?,name), color=COALESCE(?,color), icon=COALESCE(?,icon) WHERE id=? AND deleted_at IS NULL`, slug, name, color, icon, id)
	if platformdb.IsUniqueViolation(err) {
		return ErrWorkspaceSlugTaken
	}
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func CheckWorkspaceAppearance(color, icon *string) error {
	if color != nil && !workspaceColor.MatchString(*color) {
		return ErrWorkspaceAppearance
	}
	if icon != nil {
		switch *icon {
		case "document", "flag", "map", "layers", "target", "scroll":
		default:
			return ErrWorkspaceAppearance
		}
	}
	return nil
}
