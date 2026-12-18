package journal

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

var (
	ErrCategorySelfMove   = errors.New("cannot move category into itself")
	ErrCategoryMoveTarget = errors.New("target category not found")
)

type CategoryCreate struct {
	Slug      string
	Label     string
	Color     string
	SortOrder *int
}

type CategoryPatch struct {
	Label     *string
	Color     *string
	SortOrder *int
}

func normalizeColor(raw string) string {
	c := strings.TrimSpace(raw)
	if c == "" {
		return ""
	}
	if !strings.HasPrefix(c, "#") {
		c = "#" + c
	}
	return c
}

func (s *Store) GetCategory(ctx context.Context, id int64) (Category, error) {
	var c Category
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, slug, label, sort_order, COALESCE(color, '#9a9a9a')
		FROM questcategory WHERE id = ?`, id).
		Scan(&c.ID, &c.Slug, &c.Label, &c.SortOrder, &c.Color)
	if err == sql.ErrNoRows {
		return Category{}, ErrNotFound
	}
	return c, err
}

func (s *Store) GetCategoryBySlug(ctx context.Context, slug string) (Category, error) {
	slug = NormalizeTagSlug(slug)
	var c Category
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, slug, label, sort_order, COALESCE(color, '#9a9a9a')
		FROM questcategory WHERE slug = ?`, slug).
		Scan(&c.ID, &c.Slug, &c.Label, &c.SortOrder, &c.Color)
	if err == sql.ErrNoRows {
		return Category{}, ErrNotFound
	}
	return c, err
}

func (s *Store) CreateCategory(ctx context.Context, in CategoryCreate) (Category, error) {
	slug := NormalizeTagSlug(in.Slug)
	if slug == "" {
		slug = NormalizeTagSlug(in.Label)
	}
	if slug == "" {
		return Category{}, ErrBadSlug
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = slug
	}
	color := normalizeColor(in.Color)
	if color == "" {
		color = RandomTagColor()
	}
	var sortOrder int
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	} else {
		if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(sort_order), -1) + 1 FROM questcategory`).Scan(&sortOrder); err != nil {
			return Category{}, err
		}
	}
	now := timeutil.ToDBUTC(timeutil.NowUTC())
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO questcategory (slug, label, sort_order, created_at, color)
		VALUES (?, ?, ?, ?, ?)`,
		slug, label, sortOrder, now, color)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			existing, gerr := s.GetCategoryBySlug(ctx, slug)
			if gerr == nil {
				return existing, ErrConflict
			}
			return Category{}, ErrConflict
		}
		return Category{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Category{}, err
	}
	return Category{ID: id, Slug: slug, Label: label, SortOrder: sortOrder, Color: color}, nil
}

func (s *Store) UpdateCategory(ctx context.Context, id int64, in CategoryPatch) (Category, error) {
	c, err := s.GetCategory(ctx, id)
	if err != nil {
		return Category{}, err
	}
	if in.Label != nil {
		if l := strings.TrimSpace(*in.Label); l != "" {
			c.Label = l
		}
	}
	if in.Color != nil {
		if col := normalizeColor(*in.Color); col != "" {
			c.Color = col
		}
	}
	if in.SortOrder != nil {
		c.SortOrder = *in.SortOrder
	}
	if _, err := s.DB.ExecContext(ctx, `
		UPDATE questcategory SET label = ?, color = ?, sort_order = ? WHERE id = ?`,
		c.Label, c.Color, c.SortOrder, id); err != nil {
		return Category{}, err
	}
	return c, nil
}

// DeleteCategory removes a category, reassigning quests, questlines and templates
// to moveTo (or clearing category_id to NULL when moveTo is nil).
func (s *Store) DeleteCategory(ctx context.Context, id int64, moveTo *int64) error {
	if _, err := s.GetCategory(ctx, id); err != nil {
		return err
	}
	var target any
	if moveTo != nil {
		if *moveTo == id {
			return ErrCategorySelfMove
		}
		ok, err := s.CategoryExists(ctx, *moveTo)
		if err != nil {
			return err
		}
		if !ok {
			return ErrCategoryMoveTarget
		}
		target = *moveTo
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, table := range []string{"quest", "questline", "questtemplate"} {
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET category_id = ? WHERE category_id = ?`, target, id); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM questcategory WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}
