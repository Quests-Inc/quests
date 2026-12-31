package journal

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/kernel"
	"github.com/quests-inc/quests/go/internal/platform/apperr"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

// MoveStep re-parents a step to another quest, at the end of its steps.
func (s *Store) MoveStep(ctx context.Context, stepID int64, from, to Quest, newOrder int) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE queststep SET quest_id=?, sort_order=?, wait_previous=0 WHERE id=? AND quest_id=?`,
		to.ID, newOrder, stepID, from.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM queststep_dep WHERE step_id = ? OR depends_on_step_id = ?`, stepID, stepID); err != nil {
		return err
	}
	if err := persistQuestRow(tx, ctx, from); err != nil {
		return err
	}
	if err := persistQuestRow(tx, ctx, to); err != nil {
		return err
	}
	if err := stageChange(tx, ctx, "quest_updated", &from.ID, from.Title,
		fmt.Sprintf("−шаги: 1 (в quest=%d)", to.ID), string(from.Significance)); err != nil {
		return err
	}
	if err := stageChange(tx, ctx, "quest_updated", &to.ID, to.Title,
		fmt.Sprintf("+шаги: 1 (из quest=%d)", from.ID), string(to.Significance)); err != nil {
		return err
	}
	return tx.Commit()
}

func NormalizeCheck(cmd *string, interval *int) (*string, *int) {
	if cmd == nil {
		return nil, nil
	}
	c := strings.TrimSpace(*cmd)
	if c == "" {
		return nil, nil
	}
	if interval == nil {
		return &c, nil
	}
	v := *interval
	if v < 15 {
		v = 15
	}
	return &c, &v
}

func NormalizeRunMode(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case RunModeOnce:
		return RunModeOnce
	case RunModeWatch:
		return RunModeWatch
	}
	return RunModePoll
}

func NormalizeStepCheck(st *Step) {
	if st.RunMode == "" {
		st.RunMode = RunModePoll
	} else {
		st.RunMode = NormalizeRunMode(st.RunMode)
	}
	if (st.CheckCommand == nil || strings.TrimSpace(*st.CheckCommand) == "") && st.ScriptID == nil {
		st.CheckCommand = nil
		st.CheckIntervalSeconds = nil
		st.RunMode = RunModePoll
		st.RunStatus = nil
		st.RunOn = nil
		return
	}
	st.RunOn = NormalizeRunOn(st.RunOn)
	if (st.RunMode == RunModePoll || st.RunMode == RunModeWatch) && st.CheckIntervalSeconds == nil {
		v := 15
		st.CheckIntervalSeconds = &v
	}
	if st.RunMode == RunModeOnce && (st.RunStatus == nil || strings.TrimSpace(*st.RunStatus) == "") {
		idle := RunIdle
		st.RunStatus = &idle
	}
}

func NullRunMode(s string) string {
	if strings.TrimSpace(s) == "" {
		return RunModePoll
	}
	return NormalizeRunMode(s)
}

func (s *Store) UpdateStepComment(ctx context.Context, st Step, q Quest, kind, detail, comment string) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()
	NormalizeStepCheck(&st)
	ClampStep(&st)
	_, err = tx.ExecContext(ctx, `
		UPDATE queststep SET
			title=?, description=?, status=?, fail_reason=?, progress_current=?, progress_total=?, sort_order=?,
			check_command=?, check_interval_seconds=?, check_last_run_at=?,
			wait_previous=?, run_mode=?, run_status=?, run_on=?
		WHERE id=? AND quest_id=?`,
		st.Title, st.Description, string(st.Status), st.FailReason, st.ProgressCurrent, st.ProgressTotal, st.SortOrder,
		nullStr(st.CheckCommand), nullInt(st.CheckIntervalSeconds), nullTime(st.CheckLastRunAt),
		boolInt(st.WaitPrevious), NullRunMode(st.RunMode), nullStr(st.RunStatus), nullStr(st.RunOn), st.ID, st.QuestID,
	)
	if err != nil {
		return Quest{}, err
	}
	if err := persistQuestRow(tx, ctx, q); err != nil {
		return Quest{}, err
	}
	if q.Status == StatusFailed && kind == "quest_failed" {
		if err := ensureFailureInboxTx(tx, ctx, q.ID, q.UpdatedAt); err != nil {
			return Quest{}, err
		}
	}
	if kind == "" {
		kind = "quest_updated"
	}
	if detail == "" {
		detail = "изменено"
	}
	if err := stageChangeComment(tx, ctx, kind, &q.ID, q.Title, detail, string(q.Significance), comment); err != nil {
		return Quest{}, err
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, q.ID)
}

func (s *Store) ClearStepCommand(ctx context.Context, stepID int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE queststep SET check_command = NULL WHERE id = ?`, stepID)
	return err
}

func (s *Store) RetryStep(ctx context.Context, questID, stepID int64) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var lockedStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM quest WHERE id = ? FOR UPDATE`, questID).Scan(&lockedStatus); err != nil {
		if err == sql.ErrNoRows {
			return Quest{}, ErrNotFound
		}
		return Quest{}, err
	}
	steps, err := loadStepsQ(tx, ctx, questID)
	if err != nil {
		return Quest{}, err
	}
	var target *Step
	for i := range steps {
		if steps[i].ID == stepID {
			target = &steps[i]
			break
		}
	}
	if target == nil {
		return Quest{}, ErrNotFound
	}
	if target.Status.IsResolved() && len(HasCompletedDependents(steps, stepID)) > 0 {
		return Quest{}, fmt.Errorf("%w: step has started or completed dependent steps", ErrConflict)
	}
	target.Status = StepPending
	target.FailReason = ""
	if target.RunMode == RunModeOnce && HasStepAutomation(*target) {
		idle := RunIdle
		target.RunStatus = &idle
	} else {
		target.RunStatus = nil
	}
	ClampStep(target)
	if _, err := tx.ExecContext(ctx,
		`UPDATE queststep SET status = ?, fail_reason = '', run_status = ? WHERE id = ? AND quest_id = ?`,
		string(target.Status), nullStr(target.RunStatus), stepID, questID,
	); err != nil {
		return Quest{}, err
	}
	status := QuestStatus(lockedStatus)
	if status == StatusFailed {
		status = StatusInProgress
	}
	q := Quest{ID: questID, Status: status, Steps: steps, UpdatedAt: timeutil.NowUTC()}
	SyncStatusFromSteps(&q, q.UpdatedAt)
	if err := persistQuestRow(tx, ctx, q); err != nil {
		return Quest{}, err
	}
	if q.Status != StatusFailed {
		if _, err := tx.ExecContext(ctx, `UPDATE quest_failure_inbox SET dismissed_at = ? WHERE quest_id = ? AND dismissed_at IS NULL`, timeutil.ToDBUTC(q.UpdatedAt), questID); err != nil {
			return Quest{}, err
		}
	}
	if err := stageChange(tx, ctx, "quest_updated", &questID, target.Title, "повтор шага: "+target.Title, ""); err != nil {
		return Quest{}, err
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, questID)
}

func (s *Store) SkipStep(ctx context.Context, questID, stepID int64) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var lockedStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM quest WHERE id = ? FOR UPDATE`, questID).Scan(&lockedStatus); err != nil {
		if err == sql.ErrNoRows {
			return Quest{}, ErrNotFound
		}
		return Quest{}, err
	}
	steps, err := loadStepsQ(tx, ctx, questID)
	if err != nil {
		return Quest{}, err
	}
	var target *Step
	for i := range steps {
		if steps[i].ID == stepID {
			target = &steps[i]
			break
		}
	}
	if target == nil {
		return Quest{}, ErrNotFound
	}
	target.Status = StepSkipped
	target.FailReason = ""
	ClampStep(target)
	if _, err := tx.ExecContext(ctx,
		`UPDATE queststep SET status = ?, fail_reason = '' WHERE id = ? AND quest_id = ?`,
		string(target.Status), stepID, questID,
	); err != nil {
		return Quest{}, err
	}
	status := QuestStatus(lockedStatus)
	if status == StatusFailed {
		status = StatusInProgress
	}
	q := Quest{ID: questID, Status: status, Steps: steps, UpdatedAt: timeutil.NowUTC()}
	SyncStatusFromSteps(&q, q.UpdatedAt)
	if err := persistQuestRow(tx, ctx, q); err != nil {
		return Quest{}, err
	}
	if q.Status != StatusFailed {
		if _, err := tx.ExecContext(ctx, `UPDATE quest_failure_inbox SET dismissed_at = ? WHERE quest_id = ? AND dismissed_at IS NULL`, timeutil.ToDBUTC(q.UpdatedAt), questID); err != nil {
			return Quest{}, err
		}
	}
	if err := stageChange(tx, ctx, "quest_updated", &questID, target.Title, "пропущен шаг: "+target.Title, ""); err != nil {
		return Quest{}, err
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, questID)
}

func (s *Store) GuardScript(ctx context.Context) error {
	return kernel.Commands{Roles: &identity.Store{DB: s.DB}}.AuthorScript(ctx)
}

func (s *Store) bindStepScript(ctx context.Context, tx *sql.Tx, stepID, scriptID int64) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO script_binding (subject_type, subject_id, script_id, created_at)
		SELECT 'step', ?, id, ? FROM script WHERE id = ? AND subjects = 'step'`, stepID, timeutil.ToDBUTC(timeutil.NowUTC()), scriptID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.Bad("скрипт не найден или не читает шаги")
	}
	return nil
}
