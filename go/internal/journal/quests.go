package journal

import (
	"context"
	"database/sql"
	"fmt"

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
			q.created_at, q.updated_at, q.completed_at, q.template_id, q.period_key, q.dedupe_key, q.automated, q.failure_policy, q.source,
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
		out[i].Automated = IsQuestAutomated(out[i])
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
			q.created_at, q.updated_at, q.completed_at, q.template_id, q.period_key, q.dedupe_key, q.automated, q.failure_policy, q.source,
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
	quest.Automated = IsQuestAutomated(quest)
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
	var failurePolicy sql.NullString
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
		&created, &updated, &completed, &tmplID, &period, &dedupeKey, &automated, &failurePolicy, &source,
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
	q.FailurePolicy = NormalizeFailurePolicy(failurePolicy.String)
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
			created_at, updated_at, completed_at, template_id, period_key, dedupe_key, automated, failure_policy, source,
			event_id, event_edge, event_dir, event_offset_seconds,
			pipeline_repo_id, pipeline_ref, pipeline_tip
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		q.Title, q.Description, string(q.Status), string(q.Significance), PinState(q.Pinned, q.OverlayHidden), q.SortOrder,
		nullTime(q.DeadlineAt), nullInt(q.DurationSeconds), boolInt(ExpiresOnDeadline(q)), QuestDeadlineAction(q), nullI64(q.CategoryID), nullI64(q.QuestlineID),
		timeutil.ToDBUTC(q.CreatedAt), timeutil.ToDBUTC(q.UpdatedAt), nullTime(q.CompletedAt), nullI64(q.TemplateID), nullStr(q.PeriodKey), nullStr(q.DedupeKey), boolInt(q.Automated), string(NormalizeFailurePolicy(string(q.FailurePolicy))), nullStr(q.Source),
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
	stepIDs := make([]int64, len(q.Steps))
	for i := range q.Steps {
		st := q.Steps[i]
		NormalizeStepCheck(&st)
		ClampStep(&st)
		if err := s.guardCommand(ctx, st.CheckCommand, nil, st.RunOn); err != nil {
			return Quest{}, err
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO queststep (
				quest_id, title, description, status, fail_reason, progress_current, progress_total, sort_order,
				check_command, check_interval_seconds, check_last_run_at,
				wait_previous, run_mode, run_status, run_on
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			qid, st.Title, st.Description, string(st.Status), st.FailReason, st.ProgressCurrent, st.ProgressTotal, st.SortOrder,
			nullStr(st.CheckCommand), nullInt(st.CheckIntervalSeconds), nullTime(st.CheckLastRunAt),
			boolInt(st.WaitPrevious), NullRunMode(st.RunMode), nullStr(st.RunStatus), nullStr(st.RunOn),
		)
		if err != nil {
			return Quest{}, err
		}
		stepID, err := res.LastInsertId()
		if err != nil {
			return Quest{}, err
		}
		stepIDs[i] = stepID
		if st.ScriptID != nil {
			if err := s.bindStepScript(ctx, tx, stepID, *st.ScriptID); err != nil {
				return Quest{}, err
			}
		}
	}
	// Persist intra-quest step dependency edges.
	for i, st := range q.Steps {
		var deps []int64
		if len(st.CreateDeps) > 0 {
			for _, idx := range st.CreateDeps {
				if idx >= 0 && idx < len(stepIDs) && idx != i {
					deps = append(deps, stepIDs[idx])
				}
			}
		} else if len(st.DependsOnIDs) > 0 {
			deps = st.DependsOnIDs
		} else if st.WaitPrevious && i > 0 {
			deps = []int64{stepIDs[i-1]}
		}
		if len(deps) > 0 {
			if err := replaceStepDepsTx(tx, ctx, stepIDs[i], deps); err != nil {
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
			updated_at=?, completed_at=?, automated=?, failure_policy=?,
			event_id=?, event_edge=?, event_dir=?, event_offset_seconds=?
		WHERE id=?`,
		q.Title, q.Description, string(q.Status), string(q.Significance), PinState(q.Pinned, q.OverlayHidden), q.SortOrder,
		nullTime(q.DeadlineAt), nullInt(q.DurationSeconds), boolInt(ExpiresOnDeadline(q)), QuestDeadlineAction(q), nullI64(q.CategoryID), nullI64(q.QuestlineID),
		timeutil.ToDBUTC(q.UpdatedAt), nullTime(q.CompletedAt), boolInt(q.Automated), string(NormalizeFailurePolicy(string(q.FailurePolicy))),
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
