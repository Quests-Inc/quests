package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

type Note struct {
	ID          int64
	Title       string
	Description string
	Pinned      bool
	IsReadme    bool
	IsPrivate   bool
	IsCategory  bool
	IsSample    bool
	SortOrder   int
	ParentID    *int64
	Color       string
	Icon        string
	CustomIcon  *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// NoteRead is a note as the API sends it in a list or on its own.
type NoteRead struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Pinned      bool    `json:"pinned"`
	IsReadme    bool    `json:"is_readme"`
	IsPrivate   bool    `json:"is_private"`
	IsCategory  bool    `json:"is_category"`
	IsSample    bool    `json:"is_sample"`
	SortOrder   int     `json:"sort_order"`
	ParentID    *int64  `json:"parent_id"`
	Color       string  `json:"color"`
	Icon        string  `json:"icon"`
	CustomIcon  *string `json:"custom_icon"`
	IconURL     *string `json:"icon_url"`
	CreatedAt   *string `json:"created_at"`
	UpdatedAt   *string `json:"updated_at"`
}

// NoteBriefRead is the short form of a note: a child in a tree, no text.
type NoteBriefRead struct {
	ID         int64   `json:"id"`
	Title      string  `json:"title"`
	ParentID   *int64  `json:"parent_id"`
	Pinned     bool    `json:"pinned"`
	IsReadme   bool    `json:"is_readme"`
	IsPrivate  bool    `json:"is_private"`
	IsCategory bool    `json:"is_category"`
	IsSample   bool    `json:"is_sample"`
	Color      string  `json:"color"`
	Icon       string  `json:"icon"`
	IconURL    *string `json:"icon_url,omitempty"`
}

type NoteFilter struct {
	Catalog     bool
	ParentID    *int64
	ParentUnset bool
	Pinned      *bool
	IDs         []int64
}

const noteCols = `id, title, description, pinned, is_readme, is_private, is_category, is_sample, sort_order, parent_id, color, icon, custom_icon, created_at, updated_at`

func (s *Store) ListNotes(ctx context.Context, f NoteFilter) ([]Note, error) {
	cols := noteCols
	if f.Catalog {
		cols = strings.Replace(cols, "description,", "left(description, 320) AS description,", 1)
	}
	q := `SELECT ` + cols + ` FROM note WHERE 1=1`
	args := []any{}
	if f.ParentUnset {
		q += ` AND parent_id IS NULL`
	} else if f.ParentID != nil {
		q += ` AND parent_id = ?`
		args = append(args, *f.ParentID)
	}
	if f.Pinned != nil {
		v := 0
		if *f.Pinned {
			v = 1
		}
		q += ` AND pinned = ?`
		args = append(args, v)
	}
	if len(f.IDs) > 0 {
		q += ` AND id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(f.IDs)), ",") + `)`
		for _, id := range f.IDs {
			args = append(args, id)
		}
	}
	q += ` ORDER BY pinned DESC, sort_order, id`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Note, 0)
	for rows.Next() {
		n, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		s.openPrivateNote(ctx, &n)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) GetNote(ctx context.Context, id int64) (Note, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+noteCols+` FROM note WHERE id = ?`, id)
	n, err := scanNote(row)
	if err == sql.ErrNoRows {
		return Note{}, ErrNotFound
	}
	if err == nil {
		s.openPrivateNote(ctx, &n)
	}
	return n, err
}

func (s *Store) NoteExists(ctx context.Context, id int64) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM note WHERE id = ?`, id).Scan(&n)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) CreateNote(ctx context.Context, n Note) (Note, error) {
	now := timeutil.NowUTC()
	if n.CreatedAt.IsZero() {
		n.CreatedAt = now
	}
	if n.UpdatedAt.IsZero() {
		n.UpdatedAt = now
	}
	pin, readme, private, category := 0, 0, 0, 0
	if n.Pinned {
		pin = 1
	}
	if n.IsReadme {
		readme = 1
	}
	if n.IsPrivate {
		private = 1
	}
	if n.IsCategory {
		category = 1
	}
	if n.ParentID != nil && (n.Color == "" || n.Icon == "") {
		parent, err := s.GetNote(ctx, *n.ParentID)
		if err == nil {
			if n.Color == "" {
				n.Color = parent.Color
			}
			if n.Icon == "" {
				n.Icon = parent.Icon
			}
		}
	}
	if n.Color == "" {
		n.Color = "#9a9a9a"
	}
	if n.Icon == "" {
		n.Icon = "document"
	}
	storedDesc := n.Description
	deferSeal := n.IsPrivate && storedDesc != "" && s.Keyring != nil && s.Keyring.Master() != nil
	if deferSeal {
		storedDesc = ""
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO note (title, description, pinned, is_readme, is_private, is_category, is_sample, sort_order, parent_id, color, icon, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.Title, storedDesc, pin, readme, private, category, boolInt(n.IsSample), n.SortOrder, n.ParentID, n.Color, n.Icon,
		timeutil.ToDBUTC(n.CreatedAt), timeutil.ToDBUTC(n.UpdatedAt))
	if err != nil {
		return Note{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Note{}, err
	}
	if deferSeal {
		if err := s.sealNewPrivateNote(ctx, id, n.Description); err != nil {
			return Note{}, err
		}
	}
	return s.GetNote(ctx, id)
}

// lockNoteTreeTx serializes note hierarchy mutations within the current workspace
// so concurrent moves or restores cannot introduce parent cycles.
func lockNoteTreeTx(ctx context.Context, tx *sql.Tx) error {
	lockKey := int64(0x4e4f5445) ^ wsctx.From(ctx)
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(?)`, lockKey)
	return err
}

func (s *Store) UpdateNote(ctx context.Context, id int64, patch map[string]any) (Note, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Note{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, hasParentPatch := patch["parent_id"]
	if hasParentPatch {
		if err := lockNoteTreeTx(ctx, tx); err != nil {
			return Note{}, err
		}
	}

	cur, err := scanNote(tx.QueryRowContext(ctx, `SELECT `+noteCols+` FROM note WHERE id = ? FOR UPDATE`, id))
	if err == sql.ErrNoRows {
		return Note{}, ErrNotFound
	}
	if err != nil {
		return Note{}, err
	}
	s.openPrivateNote(ctx, &cur)

	if v, ok := patch["is_sample"].(bool); ok && len(patch) == 1 {
		if _, err := tx.ExecContext(ctx, "UPDATE note SET is_sample=?, updated_at=? WHERE id=?", boolInt(v), timeutil.ToDBUTC(timeutil.NowUTC()), id); err != nil {
			return Note{}, err
		}
		if err := tx.Commit(); err != nil {
			return Note{}, err
		}
		return s.GetNote(ctx, id)
	}
	if v, ok := patch["title"].(string); ok {
		cur.Title = v
	}
	if v, ok := patch["description"].(string); ok {
		cur.Description = v
	}
	if v, ok := patch["pinned"].(bool); ok {
		cur.Pinned = v
	}
	if v, ok := patch["is_readme"].(bool); ok {
		cur.IsReadme = v
	}
	if v, ok := patch["is_private"].(bool); ok {
		cur.IsPrivate = v
	}
	if v, ok := patch["is_category"].(bool); ok {
		cur.IsCategory = v
	}
	if v, ok := patch["is_sample"].(bool); ok {
		cur.IsSample = v
	}
	if v, ok := noteAsInt(patch["sort_order"]); ok {
		cur.SortOrder = v
	}
	if hasParentPatch {
		cur.ParentID = noteAsInt64Ptr(patch["parent_id"])
	}
	if v, ok := patch["color"].(string); ok {
		cur.Color = v
	}
	if v, ok := patch["icon"].(string); ok {
		cur.Icon = v
	}
	if cur.ParentID != nil && *cur.ParentID == id {
		return Note{}, ErrNoteCycle
	}
	if cur.ParentID != nil && hasParentPatch {
		ok, err := noteWouldCycleQ(ctx, tx, id, *cur.ParentID)
		if err != nil {
			return Note{}, err
		}
		if ok {
			return Note{}, ErrNoteCycle
		}
	}
	pin, readme, private, category := 0, 0, 0, 0
	if cur.Pinned {
		pin = 1
	}
	if cur.IsReadme {
		readme = 1
	}
	if cur.IsPrivate {
		private = 1
	}
	if cur.IsCategory {
		category = 1
	}
	if cur.Color == "" {
		cur.Color = "#9a9a9a"
	}
	if cur.Icon == "" {
		cur.Icon = "document"
	}
	storedDesc := cur.Description
	if cur.IsPrivate && storedDesc != "" {
		var serr error
		storedDesc, serr = s.sealPrivateDescription(ctx, id, cur.Description)
		if serr != nil {
			return Note{}, serr
		}
	}
	now := timeutil.NowUTC()
	_, err = tx.ExecContext(ctx, `
		UPDATE note SET title=?, description=?, pinned=?, is_readme=?, is_private=?, is_category=?, is_sample=?, sort_order=?, parent_id=?, color=?, icon=?, updated_at=?
		WHERE id=?`,
		cur.Title, storedDesc, pin, readme, private, category, boolInt(cur.IsSample), cur.SortOrder, cur.ParentID, cur.Color, cur.Icon,
		timeutil.ToDBUTC(now), id)
	if err != nil {
		return Note{}, err
	}
	if err := tx.Commit(); err != nil {
		return Note{}, err
	}
	return s.GetNote(ctx, id)
}

var ErrNoteCycle = errors.New("parent would create a cycle")

type parentQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func noteWouldCycleQ(ctx context.Context, q parentQuerier, noteID, parentID int64) (bool, error) {
	cur := parentID
	for i := 0; i < 64; i++ {
		if cur == noteID {
			return true, nil
		}
		var pid sql.NullInt64
		err := q.QueryRowContext(ctx, `SELECT parent_id FROM note WHERE id = ?`, cur).Scan(&pid)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !pid.Valid {
			return false, nil
		}
		cur = pid.Int64
	}
	return true, nil
}

func (s *Store) SetNoteIcon(ctx context.Context, id int64, filename string) (Note, error) {
	now := timeutil.NowUTC()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE note SET custom_icon=?, updated_at=? WHERE id=?`, filename, timeutil.ToDBUTC(now), id)
	if err != nil {
		return Note{}, err
	}
	return s.GetNote(ctx, id)
}

func (s *Store) ClearNoteIcon(ctx context.Context, id int64, dataDir string) (Note, error) {
	cur, err := s.GetNote(ctx, id)
	if err != nil {
		return Note{}, err
	}
	now := timeutil.NowUTC()
	_, err = s.DB.ExecContext(ctx, `UPDATE note SET custom_icon=NULL, updated_at=? WHERE id=?`, timeutil.ToDBUTC(now), id)
	if err != nil {
		return Note{}, err
	}
	if cur.CustomIcon != nil && *cur.CustomIcon != "" {
		_ = os.Remove(filepath.Join(dataDir, "note-icons", *cur.CustomIcon))
	}
	return s.GetNote(ctx, id)
}

// CopyNoteCustomIcon duplicates parent's uploaded icon file under the child id.
func (s *Store) CopyNoteCustomIcon(ctx context.Context, fromID, toID int64, dataDir string) (Note, error) {
	from, err := s.GetNote(ctx, fromID)
	if err != nil {
		return Note{}, err
	}
	if from.CustomIcon == nil || *from.CustomIcon == "" || !SafeIconName(*from.CustomIcon) {
		return s.GetNote(ctx, toID)
	}
	src := filepath.Join(dataDir, "note-icons", *from.CustomIcon)
	ext := filepath.Ext(*from.CustomIcon)
	if ext == "" {
		ext = ".png"
	}
	name := fmt.Sprintf("%d%s", toID, ext)
	dst := filepath.Join(dataDir, "note-icons", name)
	raw, err := os.ReadFile(src)
	if err != nil {
		return s.GetNote(ctx, toID)
	}
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		return Note{}, err
	}
	return s.SetNoteIcon(ctx, toID, name)
}

func (s *Store) DeleteNote(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE note SET parent_id=NULL WHERE parent_id=?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM note WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func scanNote(row rowScanner) (Note, error) {
	var n Note
	var pin, readme, private, category, sample int
	var parent sql.NullInt64
	var created, updated sql.NullString
	var colorNS, iconNS, custom sql.NullString
	err := row.Scan(&n.ID, &n.Title, &n.Description, &pin, &readme, &private, &category, &sample, &n.SortOrder, &parent, &colorNS, &iconNS, &custom, &created, &updated)
	if err != nil {
		return n, err
	}
	n.Pinned = pin != 0
	n.IsReadme = readme != 0
	n.IsPrivate = private != 0
	n.IsCategory = category != 0
	n.IsSample = sample != 0
	if parent.Valid {
		v := parent.Int64
		n.ParentID = &v
	}
	if colorNS.Valid && colorNS.String != "" {
		n.Color = colorNS.String
	} else {
		n.Color = "#9a9a9a"
	}
	if iconNS.Valid && iconNS.String != "" {
		n.Icon = iconNS.String
	} else {
		n.Icon = "document"
	}
	if custom.Valid && custom.String != "" {
		s := custom.String
		n.CustomIcon = &s
	}
	if t, err := timeutil.ParseFlexible(created.String); err == nil {
		n.CreatedAt = t
	}
	if t, err := timeutil.ParseFlexible(updated.String); err == nil {
		n.UpdatedAt = t
	}
	return n, nil
}

func noteAsInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	default:
		return 0, false
	}
}

func noteAsInt64Ptr(v any) *int64 {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case float64:
		n := int64(t)
		return &n
	case int64:
		return &t
	case int:
		n := int64(t)
		return &n
	default:
		return nil
	}
}

// MarkedNote is a non-private note whose text mentions a table id, limited to an explicit set of notes.
type MarkedNote struct {
	ID          int64
	Title       string
	Description string
	ParentTitle string
	ParentSort  int
	SortOrder   int
}

// NotesMarkedIn returns notes reachable from the heads that mention table-id.
// Depth 0 is the head alone, n includes n generations below it, a negative depth includes every generation.
// An empty list reads nothing. Private notes are neither returned nor walked through.
func (s *Store) NotesMarkedIn(ctx context.Context, tableID string, ids []int64, depths []int) ([]MarkedNote, error) {
	if !tableKeyNote.MatchString(tableID) {
		return nil, fmt.Errorf("неверный table-id")
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) != len(depths) {
		return nil, fmt.Errorf("список головных расходится с глубиной")
	}
	args := make([]any, 0, len(ids)*2+1)
	var values strings.Builder
	for i, id := range ids {
		if i > 0 {
			values.WriteByte(',')
		}
		values.WriteString("(?::bigint, ?::int)")
		args = append(args, id, depths[i])
	}
	args = append(args, tableID)
	q := `
		WITH RECURSIVE reach AS (
			SELECT n.id, 0 AS gen, h.depth
			FROM note n
			JOIN (VALUES ` + values.String() + `) AS h(id, depth) ON n.id = h.id
			WHERE n.is_private = 0
			UNION ALL
			SELECT c.id, r.gen + 1, r.depth
			FROM note c
			JOIN reach r ON c.parent_id = r.id
			WHERE c.is_private = 0 AND r.gen < 32 AND (r.depth < 0 OR r.gen < r.depth)
		)
		SELECT n.id, n.title, n.description, COALESCE(p.title, ''), COALESCE(p.sort_order, 0), n.sort_order
		FROM note n
		JOIN (SELECT DISTINCT id FROM reach) r ON r.id = n.id
		LEFT JOIN note p ON p.id = n.parent_id AND p.is_private = 0
		WHERE n.description ~ ('table-id:[[:space:]]*' || ? || '[[:space:]]*-->')
		ORDER BY COALESCE(p.sort_order, 0), COALESCE(p.title, ''), n.sort_order, n.title, n.id`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MarkedNote, 0)
	for rows.Next() {
		var n MarkedNote
		if err := rows.Scan(&n.ID, &n.Title, &n.Description, &n.ParentTitle, &n.ParentSort, &n.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

var tableKeyNote = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

type LinkDoc struct {
	Kind  string
	ID    int64
	Title string
	Body  string
}

func (s *Store) ListLinkCorpus(ctx context.Context) ([]LinkDoc, error) {
	out := make([]LinkDoc, 0)
	add := func(q string) error {
		rows, err := s.DB.QueryContext(ctx, q)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d LinkDoc
			var desc string
			if err := rows.Scan(&d.Kind, &d.ID, &d.Title, &desc); err != nil {
				return err
			}
			d.Body = d.Title + "\n" + desc
			out = append(out, d)
		}
		return rows.Err()
	}
	// A private note contributes its title only. The description is not a source of reference edges or backlinks.
	if err := add(`SELECT 'note', id, title, CASE WHEN is_private = 0 THEN description ELSE '' END FROM note`); err != nil {
		return nil, err
	}
	if err := add(`SELECT 'quest', id, title, description FROM quest`); err != nil {
		return nil, err
	}
	if err := add(`SELECT 'questline', id, title, description FROM questline`); err != nil {
		return nil, err
	}
	if err := add(`SELECT 'event', id, title, description FROM event`); err != nil {
		return nil, err
	}
	if err := add(`SELECT 'step', id, title, description FROM queststep WHERE quest_id IN (SELECT id FROM quest)`); err != nil {
		return nil, err
	}
	return out, nil
}
