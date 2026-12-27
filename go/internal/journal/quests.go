package journal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

func (s *Store) ListCategories(ctx context.Context) ([]Category, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, slug, label, sort_order, COALESCE(color, '#9a9a9a')
		FROM questcategory ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Slug, &c.Label, &c.SortOrder, &c.Color); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CategoryExists(ctx context.Context, id int64) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM questcategory WHERE id = ?`, id).Scan(&n)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) QuestlineExists(ctx context.Context, id int64) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM questline WHERE id = ?`, id).Scan(&n)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) ListQuests(ctx context.Context, f ListFilter) ([]Quest, error) {
	where, args := f.where()
	q := `
		SELECT q.id, q.title, q.description, q.status, q.significance, q.pinned, q.sort_order,
			q.deadline_at, q.duration_seconds, q.expire_on_deadline, q.deadline_action, q.category_id, q.questline_id,
			q.created_at, q.updated_at, q.completed_at, q.template_id, q.period_key, q.dedupe_key, q.automated, q.source,
			c.slug, c.label, c.color,
			l.title, l.color, l.icon, l.custom_icon, l.updated_at,
			(fi.quest_id IS NOT NULL AND fi.dismissed_at IS NULL),
			q.event_id, q.event_edge, q.event_dir, q.event_offset_seconds, oc.title
		FROM quest q
		LEFT JOIN questcategory c ON c.id = q.category_id
		LEFT JOIN questline l ON l.id = q.questline_id
		LEFT JOIN quest_failure_inbox fi ON fi.quest_id = q.id
		LEFT JOIN event oc ON oc.id = q.event_id` + where
	if f.NewestFirst {
		q += ` ORDER BY q.id DESC`
	} else {
		q += ` ORDER BY q.sort_order, q.id`
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Quest
	for rows.Next() {
		quest, err := scanQuest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, quest)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Must close before nested queries — MaxOpenConns(1).
	_ = rows.Close()
	for i := range out {
		steps, err := s.loadSteps(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Steps = steps
	}
	if err := s.attachTagsToQuests(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) GetQuest(ctx context.Context, id int64) (Quest, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT q.id, q.title, q.description, q.status, q.significance, q.pinned, q.sort_order,
			q.deadline_at, q.duration_seconds, q.expire_on_deadline, q.deadline_action, q.category_id, q.questline_id,
			q.created_at, q.updated_at, q.completed_at, q.template_id, q.period_key, q.dedupe_key, q.automated, q.source,
			c.slug, c.label, c.color,
			l.title, l.color, l.icon, l.custom_icon, l.updated_at,
			(fi.quest_id IS NOT NULL AND fi.dismissed_at IS NULL),
			q.event_id, q.event_edge, q.event_dir, q.event_offset_seconds, oc.title
		FROM quest q
		LEFT JOIN questcategory c ON c.id = q.category_id
		LEFT JOIN questline l ON l.id = q.questline_id
		LEFT JOIN quest_failure_inbox fi ON fi.quest_id = q.id
		LEFT JOIN event oc ON oc.id = q.event_id
		WHERE q.id = ?`, id)
	quest, err := scanQuest(row)
	if err == sql.ErrNoRows {
		return Quest{}, ErrNotFound
	}
	if err != nil {
		return Quest{}, err
	}
	steps, err := s.loadSteps(ctx, quest.ID)
	if err != nil {
		return Quest{}, err
	}
	quest.Steps = steps
	qs := []Quest{quest}
	if err := s.attachTagsToQuests(ctx, qs); err != nil {
		return Quest{}, err
	}
	return qs[0], nil
}

func scanQuest(row rowScanner) (Quest, error) {
	var q Quest
	var deadline, completed, created, updated sql.NullString
	var duration sql.NullInt64
	var period, dedupeKey, source sql.NullString
	var catID, lineID, tmplID sql.NullInt64
	var pinned, automated int
	var failureInbox bool
	var cSlug, cLabel, cColor sql.NullString
	var lTitle, lColor, lIcon, lCustom sql.NullString
	var lUpdated sql.NullString
	var occID sql.NullInt64
	var occEdge, occDir, occTitle sql.NullString
	var occOffset sql.NullInt64
	var expireOnDeadline int
	err := row.Scan(
		&q.ID, &q.Title, &q.Description, &q.Status, &q.Significance, &pinned, &q.SortOrder,
		&deadline, &duration, &expireOnDeadline, &q.DeadlineAction, &catID, &lineID,
		&created, &updated, &completed, &tmplID, &period, &dedupeKey, &automated, &source,
		&cSlug, &cLabel, &cColor,
		&lTitle, &lColor, &lIcon, &lCustom, &lUpdated,
		&failureInbox,
		&occID, &occEdge, &occDir, &occOffset, &occTitle,
	)
	if err != nil {
		return q, err
	}
	q.Pinned, q.OverlayHidden = SplitPinState(pinned)
	q.Automated = automated != 0
	expires := q.DeadlineAction != DeadlineNone && (q.DeadlineAction != "" || expireOnDeadline != 0)
	q.ExpireOnDeadline = &expires
	if q.DeadlineAction == "" {
		if expires {
			q.DeadlineAction = DeadlineExpire
		} else {
			q.DeadlineAction = DeadlineNone
		}
	}
	q.FailureInbox = failureInbox
	if occID.Valid {
		v := occID.Int64
		q.EventID = &v
	}
	if occEdge.Valid {
		q.EventEdge = occEdge.String
	}
	if occDir.Valid {
		q.EventDir = occDir.String
	}
	if occOffset.Valid {
		v := int(occOffset.Int64)
		q.EventOffset = &v
	}
	if occTitle.Valid {
		v := occTitle.String
		q.EventTitle = &v
	}
	if source.Valid {
		v := source.String
		q.Source = &v
	}
	if deadline.Valid {
		t, err := timeutil.ParseFlexible(deadline.String)
		if err != nil {
			return q, err
		}
		q.DeadlineAt = &t
	}
	if duration.Valid {
		v := int(duration.Int64)
		q.DurationSeconds = &v
	}
	if catID.Valid {
		v := catID.Int64
		q.CategoryID = &v
	}
	if lineID.Valid {
		v := lineID.Int64
		q.QuestlineID = &v
	}
	if tmplID.Valid {
		v := tmplID.Int64
		q.TemplateID = &v
	}
	if period.Valid {
		s := period.String
		q.PeriodKey = &s
	}
	if dedupeKey.Valid {
		s := dedupeKey.String
		q.DedupeKey = &s
	}
	if created.Valid {
		t, err := timeutil.ParseFlexible(created.String)
		if err != nil {
			return q, err
		}
		q.CreatedAt = t
	}
	if updated.Valid {
		t, err := timeutil.ParseFlexible(updated.String)
		if err != nil {
			return q, err
		}
		q.UpdatedAt = t
	}
	if completed.Valid {
		t, err := timeutil.ParseFlexible(completed.String)
		if err != nil {
			return q, err
		}
		q.CompletedAt = &t
	}
	if cSlug.Valid {
		s := cSlug.String
		q.CategorySlug = &s
	}
	if cLabel.Valid {
		s := cLabel.String
		q.CategoryLabel = &s
	}
	if cColor.Valid {
		s := cColor.String
		q.CategoryColor = &s
	}
	if lTitle.Valid {
		s := lTitle.String
		q.QuestlineTitle = &s
	}
	if lColor.Valid {
		s := lColor.String
		q.QuestlineColor = &s
	}
	if lIcon.Valid {
		s := lIcon.String
		q.QuestlineIcon = &s
	}
	if lCustom.Valid {
		s := lCustom.String
		q.CustomIcon = &s
	}
	if lUpdated.Valid {
		t, err := timeutil.ParseFlexible(lUpdated.String)
		if err != nil {
			return q, err
		}
		q.QuestlineUpdatedAt = &t
	}
	return q, nil
}

func (s *Store) CreateQuest(ctx context.Context, q Quest) (Quest, error) {
	return s.createQuest(ctx, q, "quest_created", "создано задание")
}

// CreateQuestAppeared inserts a template instance and stages quest_appeared.
// When the instance is already failed (emit_pool exhausted), stages quest_failed instead.
func (s *Store) CreateQuestAppeared(ctx context.Context, q Quest) (Quest, error) {
	if q.Status == StatusFailed {
		return s.createQuest(ctx, q, "quest_failed", "провалено")
	}
	detail := "Период"
	if q.PeriodKey != nil {
		detail = "Период " + *q.PeriodKey
	}
	return s.createQuest(ctx, q, "quest_appeared", detail)
}

func (s *Store) createQuest(ctx context.Context, q Quest, changeKind, changeDetail string) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO quest (
			title, description, status, significance, pinned, sort_order,
			deadline_at, duration_seconds, expire_on_deadline, deadline_action, category_id, questline_id,
			created_at, updated_at, completed_at, template_id, period_key, dedupe_key, automated, source,
			event_id, event_edge, event_dir, event_offset_seconds,
			pipeline_repo_id, pipeline_ref, pipeline_tip
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		q.Title, q.Description, string(q.Status), string(q.Significance), PinState(q.Pinned, q.OverlayHidden), q.SortOrder,
		nullTime(q.DeadlineAt), nullInt(q.DurationSeconds), boolInt(ExpiresOnDeadline(q)), QuestDeadlineAction(q), nullI64(q.CategoryID), nullI64(q.QuestlineID),
		timeutil.ToDBUTC(q.CreatedAt), timeutil.ToDBUTC(q.UpdatedAt), nullTime(q.CompletedAt), nullI64(q.TemplateID), nullStr(q.PeriodKey), nullStr(q.DedupeKey), boolInt(q.Automated), nullStr(q.Source),
		nullI64(q.EventID), nullStr(emptyStrPtr(q.EventEdge)), nullStr(emptyStrPtr(q.EventDir)), nullInt(q.EventOffset),
		nullI64(q.PipelineRepoID), q.PipelineRef, q.PipelineTip,
	)
	if err != nil {
		return Quest{}, err
	}
	qid, err := res.LastInsertId()
	if err != nil {
		return Quest{}, err
	}
	for i := range q.Steps {
		st := q.Steps[i]
		NormalizeStepCheck(&st)
		ClampStep(&st)
		if err := s.guardCommand(ctx, st.CheckCommand, nil, st.RunOn); err != nil {
			return Quest{}, err
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO queststep (
				quest_id, title, description, progress_current, progress_total, sort_order,
				check_command, check_interval_seconds, check_last_run_at,
				wait_previous, run_mode, run_status, run_on
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			qid, st.Title, st.Description, st.ProgressCurrent, st.ProgressTotal, st.SortOrder,
			nullStr(st.CheckCommand), nullInt(st.CheckIntervalSeconds), nullTime(st.CheckLastRunAt),
			boolInt(st.WaitPrevious), NullRunMode(st.RunMode), nullStr(st.RunStatus), nullStr(st.RunOn),
		)
		if err != nil {
			return Quest{}, err
		}
		if st.ScriptID != nil {
			stepID, err := res.LastInsertId()
			if err != nil {
				return Quest{}, err
			}
			if err := s.bindStepScript(ctx, tx, stepID, *st.ScriptID); err != nil {
				return Quest{}, err
			}
		}
	}
	if err := stageChange(tx, ctx, changeKind, &qid, q.Title, changeDetail, string(q.Significance)); err != nil {
		return Quest{}, err
	}
	if q.Status == StatusFailed {
		if err := ensureFailureInboxTx(tx, ctx, qid, q.UpdatedAt); err != nil {
			return Quest{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, qid)
}

func (s *Store) UpdateQuest(ctx context.Context, q Quest, changeKind, changeDetail string) (Quest, error) {
	return s.updateQuest(ctx, q, changeKind, changeDetail, false)
}

// UpdateQuestManualStatus records an explicit status choice as already seen.
// Automatic failures still enter the inbox through UpdateQuest.
func (s *Store) UpdateQuestManualStatus(ctx context.Context, q Quest, changeKind, changeDetail string) (Quest, error) {
	return s.updateQuest(ctx, q, changeKind, changeDetail, true)
}

func (s *Store) updateQuest(ctx context.Context, q Quest, changeKind, changeDetail string, manualStatus bool) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		UPDATE quest SET
			title=?, description=?, status=?, significance=?, pinned=?, sort_order=?,
			deadline_at=?, duration_seconds=?, expire_on_deadline=?, deadline_action=?, category_id=?, questline_id=?,
			updated_at=?, completed_at=?, automated=?,
			event_id=?, event_edge=?, event_dir=?, event_offset_seconds=?
		WHERE id=?`,
		q.Title, q.Description, string(q.Status), string(q.Significance), PinState(q.Pinned, q.OverlayHidden), q.SortOrder,
		nullTime(q.DeadlineAt), nullInt(q.DurationSeconds), boolInt(ExpiresOnDeadline(q)), QuestDeadlineAction(q), nullI64(q.CategoryID), nullI64(q.QuestlineID),
		timeutil.ToDBUTC(q.UpdatedAt), nullTime(q.CompletedAt), boolInt(q.Automated),
		nullI64(q.EventID), nullStr(emptyStrPtr(q.EventEdge)), nullStr(emptyStrPtr(q.EventDir)), nullInt(q.EventOffset), q.ID,
	)
	if err != nil {
		if isDedupeKeyConflict(err) {
			return Quest{}, fmt.Errorf("%w: active quest with this dedupe_key already exists", ErrConflict)
		}
		return Quest{}, err
	}
	if changeKind != "" {
		if err := stageChangeComment(tx, ctx, changeKind, &q.ID, q.Title, changeDetail, string(q.Significance), ""); err != nil {
			return Quest{}, err
		}
	}
	if manualStatus {
		if _, err := tx.ExecContext(ctx, `UPDATE quest_failure_inbox SET dismissed_at = ? WHERE quest_id = ? AND dismissed_at IS NULL`, timeutil.ToDBUTC(q.UpdatedAt), q.ID); err != nil {
			return Quest{}, err
		}
	} else if q.Status == StatusFailed && changeKind == "quest_failed" {
		if err := ensureFailureInboxTx(tx, ctx, q.ID, q.UpdatedAt); err != nil {
			return Quest{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, q.ID)
}

func (s *Store) DeleteQuest(ctx context.Context, id int64, title string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM queststep WHERE quest_id = ?`, id); err != nil {
		return err
	}
	if err := stageChange(tx, ctx, "quest_deleted", &id, title, "удалено", ""); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM quest WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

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

// ApplyQuestlineCategory copies category from questline when assigned.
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
			updated_at=?, completed_at=?, automated=?,
			event_id=?, event_edge=?, event_dir=?, event_offset_seconds=?
		WHERE id=?`,
		q.Title, q.Description, string(q.Status), string(q.Significance), PinState(q.Pinned, q.OverlayHidden), q.SortOrder,
		nullTime(q.DeadlineAt), nullInt(q.DurationSeconds), boolInt(ExpiresOnDeadline(q)), QuestDeadlineAction(q), nullI64(q.CategoryID), nullI64(q.QuestlineID),
		timeutil.ToDBUTC(q.UpdatedAt), nullTime(q.CompletedAt), boolInt(q.Automated),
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
		// Python soft-validates to None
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
