package journalhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/kernel"
	"github.com/quests-inc/quests/go/internal/platform/events"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
	"github.com/quests-inc/quests/go/internal/refs"
)

func (h *Handler) listCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Store.ListCategories(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rows == nil {
		rows = []journal.Category{}
	}
	writeJSON(w, http.StatusOK, rows)
}

// parseIDList reads "1,2,3". Empty input is not an error and not a filter.
func parseIDList(raw string) ([]int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out []int64
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n <= 0 {
			return nil, errors.New("invalid id")
		}
		out = append(out, n)
	}
	if len(out) > 200 {
		return nil, errors.New("too many ids")
	}
	return out, nil
}

func (h *Handler) listQuests(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	summary := qs.Get("summary") == "1" || strings.EqualFold(qs.Get("summary"), "true")
	var f journal.ListFilter
	if st := qs.Get("status"); st != "" {
		// One status or several ("active,expired"). The filter is applied in SQL,
		// before steps are loaded, for both the full list and the summary.
		parsed, err := journal.ParseStatuses(st)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		f.Statuses = parsed
	}
	if raw := qs.Get("ids"); raw != "" {
		ids, err := parseIDList(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		f.IDs = ids
	}
	if p := qs.Get("pinned"); p != "" {
		v := p == "1" || strings.EqualFold(p, "true")
		f.Pinned = &v
	}
	if ql := qs.Get("questline_id"); ql != "" {
		if n, err := strconv.ParseInt(ql, 10, 64); err == nil {
			f.QuestlineID = &n
		}
	}
	if dk := strings.TrimSpace(qs.Get("dedupe_key")); dk != "" {
		f.DedupeKey = &dk
	}
	if qs.Get("failure_inbox") == "1" || strings.EqualFold(qs.Get("failure_inbox"), "true") {
		v := true
		f.FailureInbox = &v
	}
	if qs.Get("count") == "1" || strings.EqualFold(qs.Get("count"), "true") {
		n, err := h.Store.CountQuests(r.Context(), f)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, struct {
			Total int `json:"total"`
		}{n})
		return
	}
	quests, err := h.Store.ListQuests(r.Context(), f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if summary {
		limit, _ := strconv.Atoi(qs.Get("limit"))
		page, err := journal.SummarizeQuests(quests, journal.SummaryQuery{
			Statuses: f.Statuses, Limit: limit, Cursor: qs.Get("cursor"),
		})
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, page)
		return
	}
	now := timeutil.NowUTC()
	out := make([]journal.QuestRead, 0, len(quests))
	for _, q := range quests {
		out = append(out, journal.ToQuestRead(q, now))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getQuest(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	q, err := h.Store.GetQuest(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Quest not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := journal.ToQuestRead(q, timeutil.NowUTC())
	out.Refs = h.ResolveRefs(r, refs.Parse(q.Title+"\n"+q.Description))
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) createQuest(w http.ResponseWriter, r *http.Request) {
	var body journal.QuestCreate
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	body.Title = strings.TrimSpace(body.Title)
	if body.Title == "" {
		writeErr(w, http.StatusUnprocessableEntity, "title required")
		return
	}
	if body.Status == "" {
		body.Status = journal.StatusActive
	}
	if !body.Status.Valid() {
		writeErr(w, http.StatusUnprocessableEntity, journal.InvalidStatusMsg(string(body.Status)))
		return
	}
	if body.Significance == "" {
		body.Significance = journal.SigCommon
	}
	if !body.Significance.Valid() {
		writeErr(w, http.StatusUnprocessableEntity, journal.InvalidSignificanceMsg(string(body.Significance)))
		return
	}
	dedupeKey, err := journal.NormalizeDedupeKey(body.DedupeKey)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	now := timeutil.NowUTC()
	var deadline *time.Time
	if body.DeadlineAt != nil && strings.TrimSpace(*body.DeadlineAt) != "" {
		t, err := timeutil.ParseFlexible(*body.DeadlineAt)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, "invalid deadline_at")
			return
		}
		deadline = &t
	}
	if body.DurationSeconds != nil && *body.DurationSeconds < 0 {
		writeErr(w, 422, "duration_seconds must be nonnegative")
		return
	}
	duration := body.DurationSeconds
	if duration == nil {
		zero := 0
		duration = &zero
	}
	d, dur := timeutil.NormalizeDeadline(deadline, duration, true, now)
	if body.EventID != nil && deadline != nil {
		writeErr(w, 422, "choose event_id or a fixed deadline_at")
		return
	}
	if body.EventID != nil {
		offset := 0
		if body.EventOffsetSeconds != nil {
			offset = *body.EventOffsetSeconds
		}
		probe := journal.Quest{DeadlineAt: d, DurationSeconds: duration}
		if err := h.Store.ApplyEvent(r.Context(), &probe, body.EventID, body.EventEdge, body.EventDir, offset); err != nil {
			if errors.Is(err, journal.ErrNotFound) {
				writeErr(w, http.StatusUnprocessableEntity, "событие не найдено")
				return
			}
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		d, dur = timeutil.NormalizeDeadline(probe.DeadlineAt, duration, true, now)
		body.EventEdge, body.EventDir = probe.EventEdge, probe.EventDir
		body.EventOffsetSeconds = probe.EventOffset
	}
	catID, err := journal.ValidateCategoryID(r.Context(), h.Store, body.CategoryID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	lineID := body.QuestlineID
	if lineID != nil {
		ok, err := h.Store.QuestlineExists(r.Context(), *lineID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !ok {
			writeErr(w, http.StatusUnprocessableEntity, "questline not found")
			return
		}
		if c, err := h.Store.QuestlineCategory(r.Context(), *lineID); err == nil && c != nil {
			catID = c
		}
	}
	deadlineAction := journal.DeadlineExpire
	if body.DeadlineAction != nil {
		act, ok := journal.ParseDeadlineAction(*body.DeadlineAction)
		if !ok {
			writeErr(w, http.StatusUnprocessableEntity, "deadline_action must be one of: none, expire, fail")
			return
		}
		deadlineAction = act
	} else if body.ExpireOnDeadline != nil {
		if *body.ExpireOnDeadline {
			deadlineAction = journal.DeadlineExpire
		} else {
			deadlineAction = journal.DeadlineNone
		}
	}
	expires := deadlineAction != journal.DeadlineNone
	q := journal.Quest{
		ExpireOnDeadline: &expires,
		DeadlineAction:   deadlineAction,
		Title:            body.Title,
		Description:      body.Description,
		Status:           body.Status,
		Significance:     body.Significance,
		Pinned:           body.Pinned && !body.OverlayHidden,
		OverlayHidden:    body.OverlayHidden && !body.Pinned,
		SortOrder:        body.SortOrder,
		DeadlineAt:       d,
		DurationSeconds:  dur,
		EventID:          body.EventID,
		EventEdge:        body.EventEdge,
		EventDir:         body.EventDir,
		EventOffset:      body.EventOffsetSeconds,
		CategoryID:       catID,
		QuestlineID:      lineID,
		CreatedAt:        now,
		UpdatedAt:        now,
		Automated:        body.Automated,
		FailurePolicy:    journal.NormalizeFailurePolicy(string(body.FailurePolicy)),
		PipelineRepoID:   body.PipelineRepoID,
		PipelineRef:      strings.TrimSpace(body.PipelineRef),
		PipelineTip:      strings.TrimSpace(body.PipelineTip),
		DedupeKey:        dedupeKey,
		Source:           httpx.RequestSource(r),
	}
	if body.FailurePolicy != "" && !body.FailurePolicy.Valid() {
		writeErr(w, http.StatusUnprocessableEntity, "invalid failure_policy (expected fail_fast or continue)")
		return
	}
	if len(body.Steps) == 0 {
		q.Steps = []journal.Step{{Title: body.Title, ProgressTotal: 1, SortOrder: 0}}
	} else {
		resolvedDeps, err := journal.ResolveCreateStepDeps(body.Steps)
		if err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		for i, sc := range body.Steps {
			ord := i
			if sc.SortOrder != nil {
				ord = *sc.SortOrder
			}
			if sc.ScriptID != nil {
				if err := h.Store.GuardScript(r.Context()); err != nil {
					writeErr(w, http.StatusForbidden, err.Error())
					return
				}
			}
			cmd, iv := journal.NormalizeCheck(sc.CheckCommand, sc.CheckIntervalSeconds)
			st := journal.Step{
				Title: sc.Title, Description: sc.Description,
				ProgressCurrent: sc.ProgressCurrent, ProgressTotal: sc.ProgressTotal,
				SortOrder: ord, CheckCommand: cmd, CheckIntervalSeconds: iv,
				RunOn: kernel.NormalizeRunOn(sc.RunOn), ScriptID: sc.ScriptID,
				CreateDeps: resolvedDeps[i],
			}
			if !kernel.ValidRunOn(st.RunOn) {
				writeErr(w, http.StatusUnprocessableEntity, "run_on: "+kernel.ErrBadRunOn.Error())
				return
			}
			if sc.WaitPrevious != nil {
				st.WaitPrevious = *sc.WaitPrevious
			}
			if sc.RunMode != nil {
				st.RunMode = journal.NormalizeRunMode(*sc.RunMode)
			}
			journal.NormalizeStepCheck(&st)
			if st.ProgressTotal < 1 {
				st.ProgressTotal = 1
			}
			q.Steps = append(q.Steps, st)
		}
	}
	if q.Status == journal.StatusActive {
		journal.SyncStatusFromSteps(&q, now)
	}
	created, isNew, err := h.Store.CreateOrGetQuest(r.Context(), q)
	if errors.Is(err, journal.ErrConflict) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !isNew {
		w.Header().Set("X-Quest-Created", "false")
		writeJSON(w, http.StatusOK, journal.ToQuestRead(created, timeutil.NowUTC()))
		return
	}
	if body.TagIDs != nil {
		if err := h.Store.SetQuestTags(r.Context(), created.ID, body.TagIDs); err != nil {
			writeTagErr(w, err)
			return
		}
		created, err = h.Store.GetQuest(r.Context(), created.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	quiet, source := publishOpts(r)
	qid := created.ID
	h.Hub.Publish("quest_created", events.PublishOpts{
		Workspace: wsctx.From(r.Context()),
		QuestID:   &qid, Title: created.Title, Description: created.Description,
		Detail: "создано задание", Toast: !quiet, Source: source,
		Significance: string(created.Significance),
		Automated:    created.Automated,
	})
	writeJSON(w, http.StatusCreated, journal.ToQuestRead(created, timeutil.NowUTC()))
}

func (h *Handler) patchQuest(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if _, ok := raw["steps"]; ok {
		writeErr(w, http.StatusUnprocessableEntity, "steps replace removed; use step CRUD")
		return
	}
	q, err := h.Store.GetQuest(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Quest not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	beforeStatus := q.Status
	if v, ok := raw["title"]; ok {
		_ = json.Unmarshal(v, &q.Title)
	}
	if v, ok := raw["description"]; ok {
		_ = json.Unmarshal(v, &q.Description)
	}
	if v, ok := raw["status"]; ok {
		var st journal.QuestStatus
		_ = json.Unmarshal(v, &st)
		if !st.Valid() {
			writeErr(w, http.StatusUnprocessableEntity, journal.InvalidStatusMsg(string(st)))
			return
		}
		q.Status = st
	}
	if v, ok := raw["significance"]; ok {
		var sg journal.Significance
		_ = json.Unmarshal(v, &sg)
		if !sg.Valid() {
			writeErr(w, http.StatusUnprocessableEntity, journal.InvalidSignificanceMsg(string(sg)))
			return
		}
		q.Significance = sg
	}
	// pinned and overlay_hidden share one column, so turning one on turns the other off.
	if v, ok := raw["pinned"]; ok {
		_ = json.Unmarshal(v, &q.Pinned)
		if q.Pinned {
			q.OverlayHidden = false
		}
	}
	if v, ok := raw["overlay_hidden"]; ok {
		_ = json.Unmarshal(v, &q.OverlayHidden)
		if q.OverlayHidden {
			q.Pinned = false
		}
	}
	if v, ok := raw["sort_order"]; ok {
		_ = json.Unmarshal(v, &q.SortOrder)
	}
	if v, ok := raw["category_id"]; ok {
		var cid *int64
		_ = json.Unmarshal(v, &cid)
		cid, err = journal.ValidateCategoryID(r.Context(), h.Store, cid)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		q.CategoryID = cid
	}
	if v, ok := raw["questline_id"]; ok {
		var lid *int64
		_ = json.Unmarshal(v, &lid)
		q.QuestlineID = lid
	}
	// A quest's category always follows its questline's category when one is
	// assigned — ignore a manually supplied category_id in that case, so the
	// two can never drift apart (regardless of which field this request touched).
	if q.QuestlineID != nil {
		if c, err := h.Store.QuestlineCategory(r.Context(), *q.QuestlineID); err == nil && c != nil {
			q.CategoryID = c
		}
	}
	if v, ok := raw["automated"]; ok {
		_ = json.Unmarshal(v, &q.Automated)
	}
	if v, ok := raw["failure_policy"]; ok {
		var s string
		if err := json.Unmarshal(v, &s); err == nil {
			fp := journal.FailurePolicy(strings.ToLower(strings.TrimSpace(s)))
			if !fp.Valid() {
				writeErr(w, http.StatusUnprocessableEntity, "invalid failure_policy (expected fail_fast or continue)")
				return
			}
			q.FailurePolicy = fp
		}
	}
	if !h.applyQuestDates(w, r, raw, &q) {
		return
	}
	kind := "quest_updated"
	detail := "изменено"
	toast := false
	if q.Status != beforeStatus {
		switch q.Status {
		case journal.StatusCompleted:
			kind, detail, toast = "quest_completed", "завершено", true
		case journal.StatusFailed:
			kind, detail, toast = "quest_failed", "провалено", true
		case journal.StatusExpired:
			kind, detail, toast = "quest_expired", "просрочено", true
		default:
			kind, detail, toast = "status_changed", string(beforeStatus)+" → "+string(q.Status), true
		}
	}
	update := h.Store.UpdateQuest
	if _, explicitStatus := raw["status"]; explicitStatus {
		update = h.Store.UpdateQuestManualStatus
	}
	updated, err := update(r.Context(), q, kind, detail)
	if errors.Is(err, journal.ErrConflict) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if v, ok := raw["tag_ids"]; ok {
		var ids []int64
		if err := json.Unmarshal(v, &ids); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid tag_ids")
			return
		}
		if err := h.Store.SetQuestTags(r.Context(), updated.ID, ids); err != nil {
			writeTagErr(w, err)
			return
		}
		updated, err = h.Store.GetQuest(r.Context(), updated.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	quiet, source := publishOpts(r)
	qid := updated.ID
	h.Hub.Publish(kind, events.PublishOpts{
		Workspace: wsctx.From(r.Context()),
		QuestID:   &qid, Title: updated.Title, Description: updated.Description,
		Detail: detail, Toast: !quiet && toast, Source: source,
		Significance: string(updated.Significance),
		Automated:    updated.Automated,
	})
	writeJSON(w, http.StatusOK, journal.ToQuestRead(updated, timeutil.NowUTC()))
}

func (h *Handler) ackFailure(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := h.Store.DismissFailureInbox(r.Context(), id); err != nil {
		if errors.Is(err, journal.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Quest not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, err := h.Store.GetQuest(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, source := publishOpts(r)
	qid := updated.ID
	h.Hub.Publish("quest_updated", events.PublishOpts{
		Workspace: wsctx.From(r.Context()),
		QuestID:   &qid, Title: updated.Title, Description: updated.Description,
		Detail: "провал скрыт", Toast: false, Source: source,
		Significance: string(updated.Significance),
		Automated:    updated.Automated,
	})
	writeJSON(w, http.StatusOK, journal.ToQuestRead(updated, timeutil.NowUTC()))
}

func (h *Handler) deleteQuest(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	q, err := h.Store.GetQuest(r.Context(), id)
	if errors.Is(err, journal.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Quest not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Into the trash, not erased: attachments, steps, secrets and history stay until it is purged or restored.
	if err := h.Store.TrashQuest(r.Context(), id, q.Title); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	quiet, source := publishOpts(r)
	h.Hub.Publish("quest_deleted", events.PublishOpts{
		Workspace: wsctx.From(r.Context()),
		QuestID:   &id, Title: q.Title, Description: q.Description,
		Detail: "удалено", Toast: !quiet, Source: source,
		Automated: q.Automated,
	})
	w.WriteHeader(http.StatusNoContent)
}
