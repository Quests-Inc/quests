package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/quests-inc/quests/go/internal/execution"
	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/kernel"
	"github.com/quests-inc/quests/go/internal/platform/apperr"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

func (s *Store) ListTemplates(ctx context.Context, enabled *bool) ([]TemplateRead, error) {
	q := `
		SELECT t.id, t.title, t.description, t.pinned, t.sort_order, t.duration_seconds, t.expire_on_deadline, t.deadline_action, t.freq, t.weekdays, t.monthdays, t.cycle_length, t.cycle_start, t.cycle_days, t.recurrence, t.recurrence_start,
			t.enabled, t.timezone, t.deadline_time, t.significance, t.emit_mode, t.emit_chance,
			t.emit_window_start, t.emit_window_end, t.emit_pool_command, t.emit_limits, t.emit_run_on,
			t.category_id, t.questline_id,
			t.created_at, t.updated_at, t.automated, t.failure_policy,
			c.slug, c.label, c.color, l.title, l.color, l.icon, l.custom_icon, l.updated_at, l.id
		FROM questtemplate t
		LEFT JOIN questcategory c ON c.id = t.category_id
		LEFT JOIN questline l ON l.id = t.questline_id
		WHERE 1=1`
	args := []any{}
	if enabled != nil {
		q += ` AND t.enabled = ?`
		if *enabled {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	q += ` ORDER BY t.sort_order, t.id`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]TemplateRead, 0)
	for rows.Next() {
		tr, err := scanTemplate(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, tr)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	_ = rows.Close()
	for i := range out {
		id := out[i].ID
		steps, err := s.loadTemplateStepsRead(ctx, id)
		if err != nil {
			return nil, err
		}
		out[i].Steps = steps
		if out[i].ScriptID, err = s.templateScript(ctx, id); err != nil {
			return nil, err
		}
		if out[i].EmitPoolCmd != nil || out[i].ScriptID != nil {
			outcome, err := s.latestEmitRollOutcome(ctx, id)
			if err != nil {
				return nil, err
			}
			if outcome != "" {
				out[i].EmitPoolLastOutcome = &outcome
			}
		}
	}
	ids := make([]int64, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	tagMap, err := s.Journal.TagsForTemplates(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		tags := tagMap[out[i].ID]
		if tags == nil {
			tags = []journal.Tag{}
		}
		out[i].Tags = tags
	}
	return out, nil
}

// latestEmitRollOutcome reports the outcome of the most recent emit_pool
// roll attempt for a template — surfaced in the UI so a command that's
// stably failing (outcome=error, retries exhausted for the period) doesn't
// go unnoticed until someone stumbles on the resulting failed quest.
func (s *Store) latestEmitRollOutcome(ctx context.Context, templateID int64) (string, error) {
	var outcome string
	err := s.DB.QueryRowContext(ctx, `
		SELECT outcome FROM templateemitroll
		WHERE template_id = ? ORDER BY id DESC LIMIT 1`, templateID).Scan(&outcome)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return outcome, nil
}

func (s *Store) GetTemplate(ctx context.Context, id int64) (TemplateRead, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT t.id, t.title, t.description, t.pinned, t.sort_order, t.duration_seconds, t.expire_on_deadline, t.deadline_action, t.freq, t.weekdays, t.monthdays, t.cycle_length, t.cycle_start, t.cycle_days, t.recurrence, t.recurrence_start,
			t.enabled, t.timezone, t.deadline_time, t.significance, t.emit_mode, t.emit_chance,
			t.emit_window_start, t.emit_window_end, t.emit_pool_command, t.emit_limits, t.emit_run_on,
			t.category_id, t.questline_id,
			t.created_at, t.updated_at, t.automated, t.failure_policy,
			c.slug, c.label, c.color, l.title, l.color, l.icon, l.custom_icon, l.updated_at, l.id
		FROM questtemplate t
		LEFT JOIN questcategory c ON c.id = t.category_id
		LEFT JOIN questline l ON l.id = t.questline_id
		WHERE t.id = ?`, id)
	tr, err := scanTemplate(row)
	if err == sql.ErrNoRows {
		return TemplateRead{}, ErrNotFound
	}
	if err != nil {
		return TemplateRead{}, err
	}
	steps, err := s.loadTemplateStepsRead(ctx, id)
	if err != nil {
		return TemplateRead{}, err
	}
	tr.Steps = steps
	if tr.ScriptID, err = s.templateScript(ctx, id); err != nil {
		return TemplateRead{}, err
	}
	if tr.EmitPoolCmd != nil || tr.ScriptID != nil {
		outcome, err := s.latestEmitRollOutcome(ctx, id)
		if err != nil {
			return TemplateRead{}, err
		}
		if outcome != "" {
			tr.EmitPoolLastOutcome = &outcome
		}
	}
	tagMap, err := s.Journal.TagsForTemplates(ctx, []int64{id})
	if err != nil {
		return TemplateRead{}, err
	}
	tags := tagMap[id]
	if tags == nil {
		tags = []journal.Tag{}
	}
	tr.Tags = tags
	return tr, nil
}

func (s *Store) CreateTemplate(ctx context.Context, body map[string]any) (TemplateRead, error) {
	if err := validateTemplateSchedule(body); err != nil {
		return TemplateRead{}, errBad(err.Error())
	}
	now := timeutil.NowUTC()
	title, _ := body["title"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return TemplateRead{}, errBad("title required")
	}
	desc, _ := asString(body["description"])
	pinned := journal.PinState(asBool(body["pinned"], false), asBool(body["overlay_hidden"], false))
	sortOrder := asInt(body["sort_order"], 0)
	freq := asStringDef(body["freq"], "daily")
	weekdays := asStringDef(body["weekdays"], "0,1,2,3,4,5,6")
	enabled := asBool(body["enabled"], true)
	tz := asStringDef(body["timezone"], "Europe/Moscow")
	sig := asStringDef(body["significance"], "common")
	if !journal.Significance(sig).Valid() {
		return TemplateRead{}, errBad(journal.InvalidSignificanceMsg(sig))
	}
	emitMode := asStringDef(body["emit_mode"], "fixed")
	emitChance := asFloat(body["emit_chance"], 1.0)
	emitLimits, err := emitLimitsColumn(body["emit_limits"])
	if err != nil {
		return TemplateRead{}, errBad(err.Error())
	}
	colorCat := nullI64(asI64Ptr(body["category_id"]))
	lineID := nullI64(asI64Ptr(body["questline_id"]))
	emitRunOn := NormalizeRunOn(asStringPtr(body["emit_run_on"]))
	if !ValidRunOn(emitRunOn) {
		return TemplateRead{}, errBad("emit_run_on: " + ErrBadRunOn.Error())
	}

	if err := s.guardCommand(ctx, asStringPtr(body["emit_pool_command"]), nil, emitRunOn); err != nil {
		return TemplateRead{}, err
	}
	if raw, ok := body["steps"]; ok {
		if steps, ok := raw.([]any); ok {
			if err := s.guardTemplateSteps(ctx, 0, steps); err != nil {
				return TemplateRead{}, err
			}
		}
	}
	deadlineAction, err := parseTemplateDeadlineAction(body, journal.DeadlineExpire)
	if err != nil {
		return TemplateRead{}, err
	}
	rec, recStart := resolveTemplateRecurrence(body)
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO questtemplate (
			title, description, pinned, sort_order, duration_seconds, expire_on_deadline, deadline_action, freq, weekdays, monthdays, cycle_length, cycle_start, cycle_days, recurrence, recurrence_start, enabled, timezone,
			deadline_time, significance, emit_mode, emit_chance, emit_window_start, emit_window_end,
			emit_pool_command, emit_limits, emit_run_on,
			category_id, questline_id, created_at, updated_at, automated, failure_policy
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		title, desc, pinned, sortOrder, nullInt(asIntPtr(body["duration_seconds"])), boolInt(deadlineAction != journal.DeadlineNone), deadlineAction, freq, weekdays, asStringDef(body["monthdays"], "1"), asInt(body["cycle_length"], 4), asStringDef(body["cycle_start"], ""), asStringDef(body["cycle_days"], "1,2"), rec, recStart, boolInt(enabled), tz,
		nullStr(asStringPtr(body["deadline_time"])), sig, emitMode, emitChance,
		nullStr(asStringPtr(body["emit_window_start"])), nullStr(asStringPtr(body["emit_window_end"])),
		nullStr(asStringPtr(body["emit_pool_command"])), emitLimits, nullStr(emitRunOn),
		colorCat, lineID,
		timeutil.ToDBUTC(now), timeutil.ToDBUTC(now), boolInt(asBool(body["automated"], false)), string(journal.NormalizeFailurePolicy(asStringDef(body["failure_policy"], ""))),
	)
	if err != nil {
		return TemplateRead{}, err
	}
	tid, _ := res.LastInsertId()
	if err := s.replaceTemplateSteps(ctx, tid, body["steps"]); err != nil {
		return TemplateRead{}, err
	}
	if err := s.applyTemplateTagIDs(ctx, tid, body); err != nil {
		return TemplateRead{}, err
	}
	return s.GetTemplate(ctx, tid)
}

func (s *Store) UpdateTemplate(ctx context.Context, id int64, body map[string]any) (TemplateRead, error) {
	if v, ok := body["significance"]; ok {
		if sg, _ := v.(string); !journal.Significance(sg).Valid() {
			return TemplateRead{}, errBad(journal.InvalidSignificanceMsg(sg))
		}
	}
	cur, err := s.GetTemplate(ctx, id)
	if err != nil {
		return TemplateRead{}, err
	}
	merged := cur.body()
	for k, v := range body {
		merged[k] = v
	}
	// If a PATCH updates legacy schedule fields without sending `recurrence`,
	// clear the merged `recurrence` so validation and recomputation use the new fields.
	if _, hasRec := body["recurrence"]; !hasRec {
		for _, k := range []string{"freq", "weekdays", "monthdays", "cycle_length", "cycle_start", "cycle_days"} {
			if _, ok := body[k]; ok {
				delete(merged, "recurrence")
				if _, hasStart := body["recurrence_start"]; !hasStart {
					delete(merged, "recurrence_start")
				}
				break
			}
		}
	}
	if err := validateTemplateSchedule(merged); err != nil {
		return TemplateRead{}, errBad(err.Error())
	}
	// pinned and overlay_hidden share a column: the one just switched on wins.
	if asBool(body["overlay_hidden"], false) {
		merged["pinned"] = false
	} else if asBool(body["pinned"], false) {
		merged["overlay_hidden"] = false
	}
	now := timeutil.NowUTC()
	emitLimits, lerr := emitLimitsColumn(merged["emit_limits"])
	if lerr != nil {
		return TemplateRead{}, errBad(lerr.Error())
	}
	emitRunOn := NormalizeRunOn(asStringPtr(merged["emit_run_on"]))
	if !ValidRunOn(emitRunOn) {
		return TemplateRead{}, errBad("emit_run_on: " + ErrBadRunOn.Error())
	}
	if err := s.guardCommandUpdate(ctx, asStringPtr(merged["emit_pool_command"]), cur.EmitPoolCmd, emitRunOn, cur.EmitRunOn); err != nil {
		return TemplateRead{}, err
	}
	fallbackAction := cur.DeadlineAction
	if fallbackAction == "" {
		if cur.ExpireOnDeadline {
			fallbackAction = journal.DeadlineExpire
		} else {
			fallbackAction = journal.DeadlineNone
		}
	}
	deadlineAction, err := parseTemplateDeadlineAction(body, fallbackAction)
	if err != nil {
		return TemplateRead{}, err
	}
	rec, recStart := resolveTemplateRecurrence(merged)
	_, err = s.DB.ExecContext(ctx, `
		UPDATE questtemplate SET
			title=?, description=?, pinned=?, sort_order=?, duration_seconds=?, expire_on_deadline=?, deadline_action=?, freq=?, weekdays=?, monthdays=?, cycle_length=?, cycle_start=?, cycle_days=?, recurrence=?, recurrence_start=?,
			enabled=?, timezone=?, deadline_time=?, significance=?, emit_mode=?, emit_chance=?,
			emit_window_start=?, emit_window_end=?, emit_pool_command=?, emit_limits=?, emit_run_on=?,
			category_id=?, questline_id=?,
			updated_at=?, automated=?, failure_policy=?
		WHERE id=?`,
		asStringDef(merged["title"], ""), asStringDef(merged["description"], ""),
		journal.PinState(asBool(merged["pinned"], false), asBool(merged["overlay_hidden"], false)), asInt(merged["sort_order"], 0),
		nullInt(asIntPtr(merged["duration_seconds"])), boolInt(deadlineAction != journal.DeadlineNone), deadlineAction, asStringDef(merged["freq"], "daily"),
		asStringDef(merged["weekdays"], "0,1,2,3,4,5,6"), asStringDef(merged["monthdays"], "1"), asInt(merged["cycle_length"], 4), asStringDef(merged["cycle_start"], ""), asStringDef(merged["cycle_days"], "1,2"), rec, recStart, boolInt(asBool(merged["enabled"], true)),
		asStringDef(merged["timezone"], "Europe/Moscow"), nullStr(asStringPtr(merged["deadline_time"])),
		asStringDef(merged["significance"], "common"), asStringDef(merged["emit_mode"], "fixed"),
		asFloat(merged["emit_chance"], 1.0), nullStr(asStringPtr(merged["emit_window_start"])),
		nullStr(asStringPtr(merged["emit_window_end"])), nullStr(asStringPtr(merged["emit_pool_command"])), emitLimits, nullStr(emitRunOn),
		nullI64(asI64Ptr(merged["category_id"])), nullI64(asI64Ptr(merged["questline_id"])),
		timeutil.ToDBUTC(now), boolInt(asBool(merged["automated"], false)), string(journal.NormalizeFailurePolicy(asStringDef(merged["failure_policy"], ""))), id,
	)
	if err != nil {
		return TemplateRead{}, err
	}
	if c := asStringPtr(merged["emit_pool_command"]); c != nil && strings.TrimSpace(*c) != "" {
		// A template makes its quest by a command or by a script, not both: a command written on top of a script replaces it.
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM script_binding WHERE subject_type = 'template' AND subject_id = ?`, id); err != nil {
			return TemplateRead{}, err
		}
	}
	if _, ok := body["steps"]; ok {
		if err := s.replaceTemplateSteps(ctx, id, body["steps"]); err != nil {
			return TemplateRead{}, err
		}
	}
	if _, ok := body["tag_ids"]; ok {
		if err := s.applyTemplateTagIDs(ctx, id, body); err != nil {
			return TemplateRead{}, err
		}
	} else if _, ok := body["tags"]; ok {
		if err := s.applyTemplateTagIDs(ctx, id, body); err != nil {
			return TemplateRead{}, err
		}
	}
	return s.GetTemplate(ctx, id)
}

func (s *Store) DeleteTemplate(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Detach, don't touch: quests this template already materialized are
	// independent records once created — quest.template_id has no ON DELETE
	// clause, so leaving it pointing at a row we're about to delete would
	// trip the FK constraint and fail the whole delete (this only started
	// showing up once emit_pool made a fresh template materialize a quest
	// immediately on create, so a same-session delete-right-after-testing
	// now always hits it).
	if err := execution.CopyTemplateSecretsToLiveQuests(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE quest SET template_id=NULL WHERE template_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM templateemitroll WHERE template_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM questtemplatestep WHERE template_id=?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM questtemplate WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) CopyTemplate(ctx context.Context, id int64) (TemplateRead, error) {
	src, err := s.GetTemplate(ctx, id)
	if err != nil {
		return TemplateRead{}, err
	}
	body := src.body()
	body["title"] = src.Title + " (копия)"
	body["enabled"] = false
	delete(body, "id")
	delete(body, "created_at")
	delete(body, "updated_at")
	// Keep tags so CreateTemplate can re-link via applyTemplateTagIDs.
	return s.CreateTemplate(ctx, body)
}

func (s *Store) applyTemplateTagIDs(ctx context.Context, templateID int64, body map[string]any) error {
	ids, ok, err := parseTagIDsFromBody(body)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	return s.Journal.SetTemplateTags(ctx, templateID, ids)
}

// guardTemplateSteps checks the commands of a template's incoming steps; tid is the
// template being edited (0 = new): commands it already has (on the same runner) stay allowed for anyone.
func (s *Store) guardTemplateSteps(ctx context.Context, tid int64, steps []any) error {
	type cmdRun struct {
		cmd   string
		runOn string
	}
	existing := map[cmdRun]bool{}
	scripts := map[int64]bool{}
	if tid > 0 {
		rows, err := s.DB.QueryContext(ctx, `SELECT COALESCE(check_command, ''), COALESCE(run_on, ''), script_id FROM questtemplatestep WHERE template_id = ?`, tid)
		if err != nil {
			return err
		}
		for rows.Next() {
			var c, r string
			var sid sql.NullInt64
			if err := rows.Scan(&c, &r, &sid); err == nil {
				if strings.TrimSpace(c) != "" {
					nr := NormalizeRunOn(&r)
					rs := ""
					if nr != nil {
						rs = *nr
					}
					existing[cmdRun{cmd: strings.TrimSpace(c), runOn: rs}] = true
				}
				if sid.Valid {
					scripts[sid.Int64] = true
				}
			}
		}
		rows.Close()
	}
	for _, item := range steps {
		m, _ := item.(map[string]any)
		if m == nil {
			b, _ := json.Marshal(item)
			_ = json.Unmarshal(b, &m)
		}
		cmd := asStringPtr(m["check_command"])
		runOn := NormalizeRunOn(asStringPtr(m["run_on"]))
		rs := ""
		if runOn != nil {
			rs = *runOn
		}
		var old, oldRunOn *string
		if cmd != nil && existing[cmdRun{cmd: strings.TrimSpace(*cmd), runOn: rs}] {
			old = cmd
			oldRunOn = runOn
		}
		if err := s.guardCommandUpdate(ctx, cmd, old, runOn, oldRunOn); err != nil {
			return err
		}
		// A script is chosen by an owner like a command; one the template already had stays allowed for anyone.
		if sid := asI64Ptr(m["script_id"]); sid != nil && !scripts[*sid] {
			if err := (kernel.Commands{Roles: s.Identity}).AuthorScript(ctx); err != nil {
				return err
			}
			var n int
			if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM script WHERE id = ? AND subjects = 'step'`, *sid).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return apperr.Bad("скрипт не найден или не читает шаги")
			}
		}
	}
	return nil
}

func (s *Store) replaceTemplateSteps(ctx context.Context, tid int64, raw any) error {
	steps, ok := raw.([]any)
	if !ok {
		// try []map from json decode into map[string]any
		b, _ := json.Marshal(raw)
		_ = json.Unmarshal(b, &steps)
	}
	// Refuse server-side commands before touching the existing steps.
	if err := s.guardTemplateSteps(ctx, tid, steps); err != nil {
		return err
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM questtemplatestep WHERE template_id=?`, tid)
	if len(steps) == 0 {
		_, err := s.DB.ExecContext(ctx, `
			INSERT INTO questtemplatestep (template_id, title, description, sort_order, progress_min, progress_max)
			VALUES (?, ?, '', 0, 1, 1)`, tid, "Шаг")
		return err
	}
	for i, item := range steps {
		m, _ := item.(map[string]any)
		if m == nil {
			b, _ := json.Marshal(item)
			_ = json.Unmarshal(b, &m)
		}
		title := strings.TrimSpace(asStringDef(m["title"], ""))
		if title == "" {
			continue
		}
		pmin := asInt(m["progress_min"], 0)
		pmax := asInt(m["progress_max"], 0)
		if pmin == 0 && pmax == 0 {
			pt := asInt(m["progress_total"], 1)
			pmin, pmax = pt, pt
		}
		if pmin < 1 {
			pmin = 1
		}
		if pmax < 1 {
			pmax = pmin
		}
		ord := asInt(m["sort_order"], i)
		_, err := s.DB.ExecContext(ctx, `
			INSERT INTO questtemplatestep (
				template_id, title, description, sort_order, progress_min, progress_max,
				check_command, check_interval_seconds, wait_previous, run_mode, run_on, script_id
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tid, title, asStringDef(m["description"], ""), ord, pmin, pmax,
			nullStr(asStringPtr(m["check_command"])), nullInt(asIntPtr(m["check_interval_seconds"])),
			boolInt(asBool(m["wait_previous"], false)), journal.NullRunMode(asStringDef(m["run_mode"], journal.RunModePoll)),
			nullStr(NormalizeRunOn(asStringPtr(m["run_on"]))), scriptIDArg(asI64Ptr(m["script_id"])),
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) loadTemplateStepsRead(ctx context.Context, tid int64) ([]TemplateStepRead, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, template_id, title, description, sort_order, progress_min, progress_max,
			check_command, check_interval_seconds, wait_previous, run_mode, run_on, script_id
		FROM questtemplatestep WHERE template_id=? ORDER BY sort_order, id`, tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TemplateStepRead, 0)
	for rows.Next() {
		var m TemplateStepRead
		var cmd sql.NullString
		var iv sql.NullInt64
		var waitPrev int
		var runMode, runOn sql.NullString
		var scriptID sql.NullInt64
		if err := rows.Scan(&m.ID, &m.TemplateID, &m.Title, &m.Description, &m.SortOrder, &m.ProgressMin, &m.ProgressMax, &cmd, &iv, &waitPrev, &runMode, &runOn, &scriptID); err != nil {
			return nil, err
		}
		if scriptID.Valid {
			v := scriptID.Int64
			m.ScriptID = &v
		}
		m.WaitPrevious = waitPrev != 0
		m.RunMode = journal.RunModePoll
		if runOn.Valid && strings.TrimSpace(runOn.String) != "" {
			v := strings.TrimSpace(runOn.String)
			m.RunOn = &v
		}
		if cmd.Valid {
			m.CheckCommand = &cmd.String
		}
		if iv.Valid {
			v := int(iv.Int64)
			m.CheckIntervalSeconds = &v
		}
		if runMode.Valid && strings.TrimSpace(runMode.String) != "" {
			m.RunMode = journal.NormalizeRunMode(runMode.String)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
