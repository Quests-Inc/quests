package repository

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// PipelineJob is the latest runner_job attached to a pipeline stage (step).
type PipelineJob struct {
	ID              int64   `json:"id"`
	State           string  `json:"state"`
	RunnerLabel     string  `json:"runner_label"`
	ExitCode        *int    `json:"exit_code,omitempty"`
	TimedOut        bool    `json:"timed_out,omitempty"`
	ProgressCurrent *int    `json:"progress_current,omitempty"`
	ProgressTotal   *int    `json:"progress_total,omitempty"`
	LogTail         string  `json:"log_tail,omitempty"`
	Stdout          string  `json:"stdout,omitempty"`
	Stderr          string  `json:"stderr,omitempty"`
	StartedAt       *string `json:"started_at,omitempty"`
	FinishedAt      *string `json:"finished_at,omitempty"`
}

// PipelineStep mirrors one stage (queststep) of a pipeline quest.
type PipelineStep struct {
	ID              int64        `json:"id"`
	Title           string       `json:"title"`
	Done            bool         `json:"done"`
	ProgressCurrent int          `json:"progress_current"`
	ProgressTotal   int          `json:"progress_total"`
	RunOn           *string      `json:"run_on,omitempty"`
	RunStatus       *string      `json:"run_status,omitempty"`
	Job             *PipelineJob `json:"job,omitempty"`
}

// PipelineQuest mirrors a CI pipeline quest linked to a repository via pipeline_repo_id.
type PipelineQuest struct {
	ID          int64          `json:"id"`
	Title       string         `json:"title"`
	Status      string         `json:"status"`
	PipelineRef string         `json:"pipeline_ref"`
	PipelineTip string         `json:"pipeline_tip"`
	CreatedAt   string         `json:"created_at"`
	UpdatedAt   string         `json:"updated_at"`
	CompletedAt *string        `json:"completed_at,omitempty"`
	Steps       []PipelineStep `json:"steps"`
}

func (h *Handler) pipelines(w http.ResponseWriter, r *http.Request) {
	repo, err := h.get(r)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.WriteErr(w, 404, "not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, 400, err.Error())
		return
	}
	ws := wsctx.From(r.Context())
	rows, err := h.DB.QueryContext(r.Context(), `
		SELECT id, title, status, pipeline_ref, pipeline_tip, created_at, updated_at, completed_at
		FROM quest
		WHERE pipeline_repo_id = ? AND workspace_id = ? AND deleted_at IS NULL
		ORDER BY id DESC
		LIMIT 30`, repo.ID, ws)
	if err != nil {
		httpx.WriteErr(w, 500, err.Error())
		return
	}
	defer rows.Close()

	var list []PipelineQuest
	var qids []int64
	byQID := map[int64]int{}
	for rows.Next() {
		var q PipelineQuest
		var completed sql.NullString
		if err := rows.Scan(&q.ID, &q.Title, &q.Status, &q.PipelineRef, &q.PipelineTip, &q.CreatedAt, &q.UpdatedAt, &completed); err != nil {
			httpx.WriteErr(w, 500, err.Error())
			return
		}
		if completed.Valid {
			q.CompletedAt = &completed.String
		}
		q.Steps = []PipelineStep{}
		byQID[q.ID] = len(list)
		list = append(list, q)
		qids = append(qids, q.ID)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteErr(w, 500, err.Error())
		return
	}
	if len(list) == 0 {
		httpx.WriteJSON(w, 200, map[string]any{"items": []PipelineQuest{}})
		return
	}

	stepRows, err := h.DB.QueryContext(r.Context(), `
		SELECT s.id, s.quest_id, s.title, s.done, s.progress_current, s.progress_total, s.run_on, s.run_status
		FROM queststep s
		JOIN quest q ON q.id = s.quest_id
		WHERE q.pipeline_repo_id = ? AND q.workspace_id = ? AND q.deleted_at IS NULL
		ORDER BY s.quest_id DESC, s.sort_order ASC, s.id ASC`, repo.ID, ws)
	if err != nil {
		httpx.WriteErr(w, 500, err.Error())
		return
	}
	defer stepRows.Close()

	stepLoc := map[int64][2]int{}
	for stepRows.Next() {
		var st PipelineStep
		var qid int64
		var done int
		var runOn, runStatus sql.NullString
		if err := stepRows.Scan(&st.ID, &qid, &st.Title, &done, &st.ProgressCurrent, &st.ProgressTotal, &runOn, &runStatus); err != nil {
			httpx.WriteErr(w, 500, err.Error())
			return
		}
		st.Done = done != 0
		if runOn.Valid && runOn.String != "" {
			st.RunOn = &runOn.String
		}
		if runStatus.Valid && runStatus.String != "" {
			st.RunStatus = &runStatus.String
		}
		idx, ok := byQID[qid]
		if !ok {
			continue
		}
		stepLoc[st.ID] = [2]int{idx, len(list[idx].Steps)}
		list[idx].Steps = append(list[idx].Steps, st)
	}
	if err := stepRows.Err(); err != nil {
		httpx.WriteErr(w, 500, err.Error())
		return
	}

	jobRows, err := h.DB.QueryContext(r.Context(), `
		SELECT j.id, j.step_id, j.state, j.runner_label, j.exit_code, j.timed_out,
		       j.progress_current, j.progress_total, j.log_tail, j.stdout, j.stderr,
		       j.started_at, j.finished_at
		FROM runner_job j
		JOIN queststep s ON s.id = j.step_id
		JOIN quest q ON q.id = s.quest_id
		WHERE q.pipeline_repo_id = ? AND q.workspace_id = ? AND q.deleted_at IS NULL
		ORDER BY j.id DESC`, repo.ID, ws)
	if err != nil {
		httpx.WriteErr(w, 500, err.Error())
		return
	}
	defer jobRows.Close()

	for jobRows.Next() {
		var j PipelineJob
		var sid int64
		var exitCode, pc, pt sql.NullInt64
		var timedOut int
		var startedAt, finishedAt sql.NullString
		if err := jobRows.Scan(&j.ID, &sid, &j.State, &j.RunnerLabel, &exitCode, &timedOut,
			&pc, &pt, &j.LogTail, &j.Stdout, &j.Stderr, &startedAt, &finishedAt); err != nil {
			httpx.WriteErr(w, 500, err.Error())
			return
		}
		loc, ok := stepLoc[sid]
		if !ok || list[loc[0]].Steps[loc[1]].Job != nil {
			continue
		}
		j.TimedOut = timedOut != 0
		if exitCode.Valid {
			v := int(exitCode.Int64)
			j.ExitCode = &v
		}
		if pc.Valid {
			v := int(pc.Int64)
			j.ProgressCurrent = &v
		}
		if pt.Valid {
			v := int(pt.Int64)
			j.ProgressTotal = &v
		}
		if startedAt.Valid {
			j.StartedAt = &startedAt.String
		}
		if finishedAt.Valid {
			j.FinishedAt = &finishedAt.String
		}
		list[loc[0]].Steps[loc[1]].Job = &j
	}
	if err := jobRows.Err(); err != nil {
		httpx.WriteErr(w, 500, err.Error())
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": list})
}
