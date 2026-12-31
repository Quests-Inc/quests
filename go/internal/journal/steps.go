package journal

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/kernel"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

type stepQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func (s *Store) loadSteps(ctx context.Context, questID int64) ([]Step, error) {
	return loadStepsQ(s.DB, ctx, questID)
}

func loadStepsQ(q stepQuerier, ctx context.Context, questID int64) ([]Step, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, quest_id, title, description, status, fail_reason, progress_current, progress_total, sort_order,
			check_command, check_interval_seconds, check_last_run_at,
			wait_previous, run_mode, run_status, run_on,
			(SELECT script_id FROM script_binding b WHERE b.subject_type = 'step' AND b.subject_id = queststep.id)
		FROM queststep WHERE quest_id = ? ORDER BY sort_order, id`, questID)
	if err != nil {
		return nil, err
	}
	var out []Step
	for rows.Next() {
		var st Step
		var cmd sql.NullString
		var interval sql.NullInt64
		var last sql.NullString
		var qid sql.NullInt64
		var waitPrev int
		var stepStatus, failReason sql.NullString
		var runMode sql.NullString
		var runStatus, runOn sql.NullString
		var script sql.NullInt64
		if err := rows.Scan(
			&st.ID, &qid, &st.Title, &st.Description, &stepStatus, &failReason, &st.ProgressCurrent, &st.ProgressTotal, &st.SortOrder,
			&cmd, &interval, &last, &waitPrev, &runMode, &runStatus, &runOn, &script,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if qid.Valid {
			st.QuestID = qid.Int64
		}
		if stepStatus.Valid && strings.TrimSpace(stepStatus.String) != "" {
			st.Status = NormalizeStepStatus(stepStatus.String)
		}
		if failReason.Valid {
			st.FailReason = failReason.String
		}
		if script.Valid {
			v := script.Int64
			st.ScriptID = &v
		}
		if cmd.Valid {
			s := cmd.String
			st.CheckCommand = &s
		}
		if interval.Valid {
			v := int(interval.Int64)
			st.CheckIntervalSeconds = &v
		}
		if last.Valid {
			t, err := timeutil.ParseFlexible(last.String)
			if err != nil {
				_ = rows.Close()
				return nil, err
			}
			st.CheckLastRunAt = &t
		}
		st.WaitPrevious = waitPrev != 0
		st.DependsOnIDs = []int64{}
		st.RunMode = RunModePoll
		if runMode.Valid && strings.TrimSpace(runMode.String) != "" {
			st.RunMode = NormalizeRunMode(runMode.String)
		}
		if runStatus.Valid && strings.TrimSpace(runStatus.String) != "" {
			s := strings.TrimSpace(runStatus.String)
			st.RunStatus = &s
		}
		if runOn.Valid && strings.TrimSpace(runOn.String) != "" {
			s := strings.TrimSpace(runOn.String)
			st.RunOn = &s
		}
		ClampStep(&st)
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	if len(out) == 0 {
		return out, nil
	}
	byID := make(map[int64]int, len(out))
	args := make([]any, 0, len(out))
	for i, s := range out {
		byID[s.ID] = i
		args = append(args, s.ID)
	}
	depRows, err := q.QueryContext(ctx,
		`SELECT step_id, depends_on_step_id FROM queststep_dep WHERE step_id IN (`+qmarks(len(args))+`) ORDER BY depends_on_step_id`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer depRows.Close()
	for depRows.Next() {
		var sid, depID int64
		if err := depRows.Scan(&sid, &depID); err != nil {
			return nil, err
		}
		if idx, ok := byID[sid]; ok {
			out[idx].DependsOnIDs = append(out[idx].DependsOnIDs, depID)
		}
	}
	if err := depRows.Err(); err != nil {
		return nil, err
	}
	// Keep WaitPrevious in sync as a convenience indicator for single-predecessor linear edges.
	for i := range out {
		if len(out[i].DependsOnIDs) == 1 && i > 0 && out[i].DependsOnIDs[0] == out[i-1].ID {
			out[i].WaitPrevious = true
		} else if len(out[i].DependsOnIDs) > 0 {
			out[i].WaitPrevious = false
		}
	}
	return out, nil
}

func replaceStepDepsTx(tx *sql.Tx, ctx context.Context, stepID int64, depIDs []int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM queststep_dep WHERE step_id = ?`, stepID); err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, depID := range depIDs {
		if depID <= 0 || seen[depID] {
			continue
		}
		seen[depID] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO queststep_dep (step_id, depends_on_step_id) VALUES (?, ?)`, stepID, depID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) AddStep(ctx context.Context, questID int64, st Step, q Quest) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()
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
		questID, st.Title, st.Description, string(st.Status), st.FailReason, st.ProgressCurrent, st.ProgressTotal, st.SortOrder,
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
	if st.ScriptID != nil {
		if err := s.bindStepScript(ctx, tx, stepID, *st.ScriptID); err != nil {
			return Quest{}, err
		}
	}
	deps := st.DependsOnIDs
	if len(deps) == 0 && st.WaitPrevious {
		existing, err := loadStepsQ(tx, ctx, questID)
		if err != nil {
			return Quest{}, err
		}
		for i, ex := range existing {
			if ex.ID == stepID && i > 0 {
				deps = []int64{existing[i-1].ID}
				break
			}
		}
	}
	if len(deps) > 0 {
		if err := replaceStepDepsTx(tx, ctx, stepID, deps); err != nil {
			return Quest{}, err
		}
		allSteps, err := loadStepsQ(tx, ctx, questID)
		if err != nil {
			return Quest{}, err
		}
		if err := ValidateStepDAG(allSteps); err != nil {
			return Quest{}, err
		}
	}
	if err := persistQuestRow(tx, ctx, q); err != nil {
		return Quest{}, err
	}
	if err := stageChange(tx, ctx, "quest_updated", &questID, q.Title, "+шаги: 1", string(q.Significance)); err != nil {
		return Quest{}, err
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, questID)
}

func (s *Store) UpdateStep(ctx context.Context, st Step, q Quest, kind, detail string) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()
	// Lock the parent quest row so concurrent step completions recompute quest
	// status from the authoritative set of steps (R25).
	var lockedStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM quest WHERE id = ? FOR UPDATE`, st.QuestID).Scan(&lockedStatus); err != nil {
		if err == sql.ErrNoRows {
			return Quest{}, ErrNotFound
		}
		return Quest{}, err
	}
	q.Status = QuestStatus(lockedStatus)
	NormalizeStepCheck(&st)
	ClampStep(&st)
	curSteps, err := loadStepsQ(tx, ctx, q.ID)
	if err != nil {
		return Quest{}, err
	}
	var oldStep *Step
	for i := range curSteps {
		if curSteps[i].ID == st.ID {
			cp := curSteps[i]
			oldStep = &cp
			break
		}
	}
	if oldStep == nil {
		return Quest{}, ErrNotFound
	}
	// Enforce DAG invariants (ADR-0009):
	// 1. Blocked steps cannot be completed or advanced in progress.
	if (st.Status == StepDone || (st.Status == StepPending && st.ProgressCurrent > oldStep.ProgressCurrent && st.ProgressCurrent > 0)) && IsStepBlocked(curSteps, st.ID) {
		return Quest{}, fmt.Errorf("%w: step is blocked by unfinished dependencies", ErrConflict)
	}
	// 2. Resolved steps cannot be reverted while downstream dependent steps are already done.
	if oldStep.Status.IsResolved() && !st.Status.IsResolved() && len(HasCompletedDependents(curSteps, st.ID)) > 0 {
		return Quest{}, fmt.Errorf("%w: step has completed dependent steps", ErrConflict)
	}
	var oldCmd, oldRunOn sql.NullString
	var oldScriptID sql.NullInt64
	_ = tx.QueryRowContext(ctx, `SELECT check_command, run_on, (SELECT script_id FROM script_binding WHERE subject_type = 'step' AND subject_id = queststep.id LIMIT 1) FROM queststep WHERE id = ? AND quest_id = ?`, st.ID, st.QuestID).Scan(&oldCmd, &oldRunOn, &oldScriptID)
	var oldPtr, oldRunOnPtr *string
	if oldCmd.Valid {
		oldPtr = &oldCmd.String
	}
	if oldRunOn.Valid {
		oldRunOnPtr = &oldRunOn.String
	}
	if err := s.guardCommandUpdate(ctx, st.CheckCommand, oldPtr, st.RunOn, oldRunOnPtr); err != nil {
		return Quest{}, err
	}
	if oldScriptID.Valid && (st.CheckCommand == nil || strings.TrimSpace(*st.CheckCommand) == "") {
		oldRO, newRO := "", ""
		if nr := NormalizeRunOn(oldRunOnPtr); nr != nil {
			oldRO = *nr
		}
		if nr := NormalizeRunOn(st.RunOn); nr != nil {
			newRO = *nr
		}
		if oldRO != newRO {
			if err := (kernel.Commands{Roles: &identity.Store{DB: s.DB}}).AuthorScript(ctx); err != nil {
				return Quest{}, err
			}
		}
	}
	if st.CheckCommand != nil && strings.TrimSpace(*st.CheckCommand) != "" {
		// A step runs a command or a script, not both: a command written on top of a script replaces it.
		if _, err := tx.ExecContext(ctx, `DELETE FROM script_binding WHERE subject_type = 'step' AND subject_id = ?`, st.ID); err != nil {
			return Quest{}, err
		}
	}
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
	if st.DependsOnIDs != nil {
		if err := replaceStepDepsTx(tx, ctx, st.ID, st.DependsOnIDs); err != nil {
			return Quest{}, err
		}
	}
	// Re-read all steps under the quest row lock and recompute status.
	steps, err := loadStepsQ(tx, ctx, q.ID)
	if err != nil {
		return Quest{}, err
	}
	if err := ValidateStepDAG(steps); err != nil {
		return Quest{}, err
	}
	q.Steps = steps
	now := timeutil.NowUTC()
	SyncStatusFromSteps(&q, now)
	if err := persistQuestRow(tx, ctx, q); err != nil {
		return Quest{}, err
	}
	if q.Status != StatusFailed {
		if _, err := tx.ExecContext(ctx, `UPDATE quest_failure_inbox SET dismissed_at = ? WHERE quest_id = ? AND dismissed_at IS NULL`, timeutil.ToDBUTC(now), q.ID); err != nil {
			return Quest{}, err
		}
	}
	if kind == "" {
		kind = "quest_updated"
	}
	if detail == "" {
		detail = "изменено"
	}
	if err := stageChangeComment(tx, ctx, kind, &q.ID, q.Title, detail, string(q.Significance), ""); err != nil {
		return Quest{}, err
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, q.ID)
}

func (s *Store) DeleteStep(ctx context.Context, questID, stepID int64, q Quest) (Quest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Quest{}, err
	}
	defer func() { _ = tx.Rollback() }()
	// Lock the parent quest row so concurrent deletions cannot remove the last step (R24).
	var lockedStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM quest WHERE id = ? FOR UPDATE`, questID).Scan(&lockedStatus); err != nil {
		if err == sql.ErrNoRows {
			return Quest{}, ErrNotFound
		}
		return Quest{}, err
	}
	q.Status = QuestStatus(lockedStatus)
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM queststep WHERE quest_id = ?`, questID).Scan(&count); err != nil {
		return Quest{}, err
	}
	if count <= 1 {
		return Quest{}, ErrConflict
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM queststep WHERE id=? AND quest_id=?`, stepID, questID)
	if err != nil {
		return Quest{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Quest{}, ErrNotFound
	}
	steps, err := loadStepsQ(tx, ctx, questID)
	if err != nil {
		return Quest{}, err
	}
	q.Steps = steps
	SyncStatusFromSteps(&q, timeutil.NowUTC())
	if err := persistQuestRow(tx, ctx, q); err != nil {
		return Quest{}, err
	}
	if err := stageChange(tx, ctx, "quest_updated", &questID, q.Title, "−шаги: 1", string(q.Significance)); err != nil {
		return Quest{}, err
	}
	if err := tx.Commit(); err != nil {
		return Quest{}, err
	}
	return s.GetQuest(ctx, questID)
}
