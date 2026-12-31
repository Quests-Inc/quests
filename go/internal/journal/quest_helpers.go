package journal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

func persistQuestRow(tx *sql.Tx, ctx context.Context, q Quest) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE quest SET status=?, updated_at=?, completed_at=? WHERE id=?`,
		string(q.Status), timeutil.ToDBUTC(q.UpdatedAt), nullTime(q.CompletedAt), q.ID,
	)
	if err != nil {
		return err
	}
	// Step edits preserve acknowledgement; they do not produce a new failure.
	return nil
}

func stageChange(tx *sql.Tx, ctx context.Context, kind string, questID *int64, title, detail, significance string) error {
	return stageChangeComment(tx, ctx, kind, questID, title, detail, significance, "")
}

func stageChangeComment(tx *sql.Tx, ctx context.Context, kind string, questID *int64, title, detail, significance, comment string) error {
	skip := map[string]bool{"startup": true, "step_progress": true, "quest_started": true}
	if skip[kind] || kind == "" {
		return nil
	}
	if len(title) > 200 {
		title = title[:200]
	}
	if len(detail) > 500 {
		detail = detail[:500]
	}
	if len(kind) > 32 {
		kind = kind[:32]
	}
	if len(comment) > 2000 {
		comment = comment[:2000]
	}
	var sig any
	if significance != "" {
		if len(significance) > 16 {
			significance = significance[:16]
		}
		sig = significance
	}
	var cmt any
	if strings.TrimSpace(comment) != "" {
		cmt = comment
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO questchangelog (at, kind, quest_id, title, detail, significance, revision, comment, entity_type, entity_id)
		VALUES (?, ?, ?, ?, ?, ?, NULL, ?, 'quest', ?)`,
		timeutil.ToDBUTC(timeutil.NowUTC()), kind, nullI64(questID), title, detail, sig, cmt, nullI64(questID),
	)
	return err
}

// QuestlineCategory copies category from questline when assigned.
func (s *Store) QuestlineCategory(ctx context.Context, lineID int64) (*int64, error) {
	var cat sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT category_id FROM questline WHERE id = ?`, lineID).Scan(&cat)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !cat.Valid {
		return nil, nil
	}
	v := cat.Int64
	return &v, nil
}

func (s *Store) UpdateQuestComment(ctx context.Context, q Quest, changeKind, changeDetail, comment string) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		UPDATE quest SET
			title=?, description=?, status=?, significance=?, pinned=?, sort_order=?,
			deadline_at=?, duration_seconds=?, expire_on_deadline=?, deadline_action=?, category_id=?, questline_id=?,
			updated_at=?, completed_at=?, automated=?, failure_policy=?,
			event_id=?, event_edge=?, event_dir=?, event_offset_seconds=?
		WHERE id=?`,
		q.Title, q.Description, string(q.Status), string(q.Significance), PinState(q.Pinned, q.OverlayHidden), q.SortOrder,
		nullTime(q.DeadlineAt), nullInt(q.DurationSeconds), boolInt(ExpiresOnDeadline(q)), QuestDeadlineAction(q), nullI64(q.CategoryID), nullI64(q.QuestlineID),
		timeutil.ToDBUTC(q.UpdatedAt), nullTime(q.CompletedAt), boolInt(q.Automated), string(NormalizeFailurePolicy(string(q.FailurePolicy))),
		nullI64(q.EventID), nullStr(emptyStrPtr(q.EventEdge)), nullStr(emptyStrPtr(q.EventDir)), nullInt(q.EventOffset), q.ID,
	)
	if err != nil {
		return Quest{}, err
	}
	if changeKind != "" {
		if err := stageChangeComment(tx, ctx, changeKind, &q.ID, q.Title, changeDetail, string(q.Significance), comment); err != nil {
			return Quest{}, err
		}
	}
	if q.Status == StatusFailed && changeKind == "quest_failed" {
		if err := ensureFailureInboxTx(tx, ctx, q.ID, q.UpdatedAt); err != nil {
			return Quest{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, q.ID)
}

func ValidateCategoryID(ctx context.Context, s *Store, id *int64) (*int64, error) {
	if id == nil {
		return nil, nil
	}
	ok, err := s.CategoryExists(ctx, *id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return id, nil
}

func FmtErr(err error) string {
	return fmt.Sprintf("%v", err)
}

// QuestIDForPeriod returns the quest a template already made for a period; ok=false when there is none.
func (s *Store) QuestIDForPeriod(ctx context.Context, templateID int64, periodKey string) (id int64, ok bool, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT id FROM quest WHERE template_id = ? AND period_key = ? LIMIT 1`, templateID, periodKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}
