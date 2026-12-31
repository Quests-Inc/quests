package automation

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

// TemplateRead is a quest template as the API sends it.
type TemplateRead struct {
	ID               int64          `json:"id"`
	Title            string         `json:"title"`
	Description      string         `json:"description"`
	Pinned           bool           `json:"pinned"`
	OverlayHidden    bool           `json:"overlay_hidden"`
	SortOrder        int            `json:"sort_order"`
	Freq             string         `json:"freq"`
	Weekdays         string         `json:"weekdays"`
	Monthdays        string         `json:"monthdays"`
	CycleLength      int            `json:"cycle_length"`
	CycleStart       string         `json:"cycle_start"`
	CycleDays        string         `json:"cycle_days"`
	Recurrence       string         `json:"recurrence"`
	RecurrenceStart  string         `json:"recurrence_start"`
	Enabled          bool           `json:"enabled"`
	Timezone         string         `json:"timezone"`
	Significance     string         `json:"significance"`
	EmitMode         string         `json:"emit_mode"`
	EmitChance       float64        `json:"emit_chance"`
	EmitLimits       map[string]any `json:"emit_limits"`
	DurationSecs     *int           `json:"duration_seconds"`
	ExpireOnDeadline bool           `json:"expire_on_deadline"`
	DeadlineAction   string         `json:"deadline_action"`
	DeadlineTime     *string        `json:"deadline_time"`
	EmitWindowFrom   *string        `json:"emit_window_start"`
	EmitWindowTo     *string        `json:"emit_window_end"`
	EmitPoolCmd      *string        `json:"emit_pool_command"`
	EmitRunOn        *string        `json:"emit_run_on"`
	// ScriptID is the script that makes the quest instead of emit_pool_command (ADR-0003), read from its binding.
	ScriptID         *int64                `json:"script_id"`
	CategoryID       *int64                `json:"category_id"`
	QuestlineID      *int64                `json:"questline_id"`
	CategorySlug     *string               `json:"category_slug"`
	CategoryLabel    *string               `json:"category_label"`
	CategoryColor    *string               `json:"category_color"`
	QuestlineTitle   *string               `json:"questline_title"`
	QuestlineColor   *string               `json:"questline_color"`
	QuestlineIcon    *string               `json:"questline_icon"`
	QuestlineIconURL *string               `json:"questline_icon_url"`
	Automated        bool                  `json:"automated"`
	FailurePolicy    journal.FailurePolicy `json:"failure_policy"`
	// EmitPoolLastOutcome is the outcome of the latest emit_pool roll, once there was one.
	EmitPoolLastOutcome *string            `json:"emit_pool_last_outcome"`
	CreatedAt           *string            `json:"created_at"`
	UpdatedAt           *string            `json:"updated_at"`
	Steps               []TemplateStepRead `json:"steps"`
	Tags                []journal.Tag      `json:"tags"`
}

// TemplateStepRead is one step of a template.
type TemplateStepRead struct {
	ID                   int64   `json:"id"`
	TemplateID           int64   `json:"template_id"`
	Title                string  `json:"title"`
	Description          string  `json:"description"`
	SortOrder            int     `json:"sort_order"`
	ProgressMin          int     `json:"progress_min"`
	ProgressMax          int     `json:"progress_max"`
	CheckCommand         *string `json:"check_command"`
	CheckIntervalSeconds *int    `json:"check_interval_seconds"`
	WaitPrevious         bool    `json:"wait_previous"`
	RunMode              string  `json:"run_mode"`
	RunOn                *string `json:"run_on"`
	// ScriptID is the script the quest's step runs instead of a command (ADR-0003).
	ScriptID *int64 `json:"script_id"`
}

func parseTagIDsFromBody(body map[string]any) ([]int64, bool, error) {
	if raw, ok := body["tag_ids"]; ok {
		ids, err := coerceInt64Slice(raw)
		return ids, true, err
	}
	if raw, ok := body["tags"]; ok {
		// Accept [{id:…}, …] from GetTemplate round-trip / CopyTemplate.
		b, _ := json.Marshal(raw)
		var tags []struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(b, &tags); err != nil {
			return nil, true, err
		}
		ids := make([]int64, 0, len(tags))
		for _, t := range tags {
			if t.ID != 0 {
				ids = append(ids, t.ID)
			}
		}
		return ids, true, nil
	}
	return nil, false, nil
}

func coerceInt64Slice(raw any) ([]int64, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var ids []int64
	if err := json.Unmarshal(b, &ids); err == nil {
		return ids, nil
	}
	var floats []float64
	if err := json.Unmarshal(b, &floats); err != nil {
		return nil, fmt.Errorf("tag_ids must be an array of integers")
	}
	out := make([]int64, len(floats))
	for i, f := range floats {
		out[i] = int64(f)
	}
	return out, nil
}

func parseTemplateDeadlineAction(body map[string]any, fallback string) (string, error) {
	if rawAct, hasAct := body["deadline_action"]; hasAct && rawAct != nil {
		sAct, ok := rawAct.(string)
		if !ok {
			return "", errBad("deadline_action must be one of: none, expire, fail")
		}
		parsed, valid := journal.ParseDeadlineAction(sAct)
		if !valid {
			return "", errBad("deadline_action must be one of: none, expire, fail")
		}
		return parsed, nil
	}
	if _, hasExp := body["expire_on_deadline"]; hasExp {
		if asBool(body["expire_on_deadline"], true) {
			return journal.DeadlineExpire, nil
		}
		return journal.DeadlineNone, nil
	}
	return fallback, nil
}

func scanTemplate(row rowScanner) (TemplateRead, error) {
	var trMonthdays, trCycleStart, trCycleDays, trRecurrence, trRecurrenceStart string
	var trCycleLength int
	var id int64
	var title, desc, freq, weekdays, tz, sig, emitMode, deadlineAction, failurePolicy string
	var pinned, enabled, sortOrder, automated, expireOnDeadline int
	var dur sql.NullInt64
	var deadline, ewStart, ewEnd, emitPoolCommand, emitLimits, emitRunOn sql.NullString
	var emitChance float64
	var catID, lineID sql.NullInt64
	var created, updated sql.NullString
	var cSlug, cLabel, cColor sql.NullString
	var lTitle, lColor, lIcon, lCustom, lUpdated sql.NullString
	var lID sql.NullInt64
	err := row.Scan(
		&id, &title, &desc, &pinned, &sortOrder, &dur, &expireOnDeadline, &deadlineAction, &freq, &weekdays, &trMonthdays, &trCycleLength, &trCycleStart, &trCycleDays, &trRecurrence, &trRecurrenceStart,
		&enabled, &tz, &deadline, &sig, &emitMode, &emitChance,
		&ewStart, &ewEnd, &emitPoolCommand, &emitLimits, &emitRunOn,
		&catID, &lineID,
		&created, &updated, &automated, &failurePolicy,
		&cSlug, &cLabel, &cColor, &lTitle, &lColor, &lIcon, &lCustom, &lUpdated, &lID,
	)
	if err != nil {
		return TemplateRead{}, err
	}
	tr := TemplateRead{
		ExpireOnDeadline: deadlineAction != "none" && (deadlineAction != "" || expireOnDeadline != 0),
		DeadlineAction:   deadlineAction,
		ID:               id, Title: title, Description: desc, Pinned: pinned > 0, OverlayHidden: pinned < 0, SortOrder: sortOrder,
		Monthdays: trMonthdays, CycleLength: trCycleLength, CycleStart: trCycleStart, CycleDays: trCycleDays,
		Recurrence: trRecurrence, RecurrenceStart: trRecurrenceStart,
		Freq: freq, Weekdays: weekdays, Enabled: enabled != 0, Timezone: tz,
		Significance: sig, EmitMode: emitMode, EmitChance: emitChance, Automated: automated != 0, FailurePolicy: journal.NormalizeFailurePolicy(failurePolicy),
	}
	if emitLimits.Valid && strings.TrimSpace(emitLimits.String) != "" {
		var lim map[string]any
		if json.Unmarshal([]byte(emitLimits.String), &lim) == nil {
			tr.EmitLimits = lim
		}
	}
	if dur.Valid {
		v := int(dur.Int64)
		tr.DurationSecs = &v
	}
	if deadline.Valid {
		tr.DeadlineTime = &deadline.String
	}
	if ewStart.Valid {
		tr.EmitWindowFrom = &ewStart.String
	}
	if ewEnd.Valid {
		tr.EmitWindowTo = &ewEnd.String
	}
	if emitPoolCommand.Valid {
		tr.EmitPoolCmd = &emitPoolCommand.String
	}
	if emitRunOn.Valid && strings.TrimSpace(emitRunOn.String) != "" {
		v := strings.TrimSpace(emitRunOn.String)
		tr.EmitRunOn = &v
	}
	if catID.Valid {
		tr.CategoryID = &catID.Int64
	}
	if lineID.Valid {
		tr.QuestlineID = &lineID.Int64
	}
	if created.Valid {
		if t, e := timeutil.ParseFlexible(created.String); e == nil {
			tr.CreatedAt = timeutil.ToUTCISO(&t)
		}
	}
	if updated.Valid {
		if t, e := timeutil.ParseFlexible(updated.String); e == nil {
			tr.UpdatedAt = timeutil.ToUTCISO(&t)
		}
	}
	if cSlug.Valid {
		tr.CategorySlug = &cSlug.String
	}
	if cLabel.Valid {
		tr.CategoryLabel = &cLabel.String
	}
	if cColor.Valid {
		tr.CategoryColor = &cColor.String
	}
	if lTitle.Valid {
		tr.QuestlineTitle = &lTitle.String
	}
	if lColor.Valid {
		tr.QuestlineColor = &lColor.String
	}
	if lIcon.Valid {
		tr.QuestlineIcon = &lIcon.String
	}
	if lCustom.Valid && lCustom.String != "" && lID.Valid {
		u := "/api/questlines/" + itoa64(lID.Int64) + "/icon"
		if lUpdated.Valid {
			if t, e := timeutil.ParseFlexible(lUpdated.String); e == nil {
				if iso := timeutil.ToUTCISO(&t); iso != nil {
					u += "?v=" + *iso
				}
			}
		}
		tr.QuestlineIconURL = &u
	}
	return tr, nil
}

func asString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func asStringDef(v any, def string) string {
	if s, ok := v.(string); ok {
		return s
	}
	return def
}

func asStringPtr(v any) *string {
	if v == nil {
		return nil
	}
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

func asBool(v any, def bool) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	default:
		return def
	}
}

func asInt(v any, def int) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case int64:
		return int(t)
	default:
		return def
	}
}

func asIntPtr(v any) *int {
	if v == nil {
		return nil
	}
	n := asInt(v, 0)
	return &n
}

func asI64Ptr(v any) *int64 {
	if v == nil {
		return nil
	}
	n := int64(asInt(v, 0))
	return &n
}

func asFloat(v any, def float64) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	default:
		return def
	}
}

func itoa64(n int64) string {
	return strconv.FormatInt(n, 10)
}

// emitLimitsColumn turns the emit_limits value of a create/update body (a JSON
// object, or the same as a string) into the column value: validated, NULL when
// empty. Updates merge over the stored object, so it may come back as a map.
func emitLimitsColumn(v any) (any, error) {
	var raw string
	switch t := v.(type) {
	case nil:
		return nil, nil
	case string:
		raw = t
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return nil, fmt.Errorf("emit_limits: %v", err)
		}
		raw = string(b)
	}
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" || strings.TrimSpace(raw) == "{}" {
		return nil, nil
	}
	if _, err := ParseEmitLimits(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// body is the template in the shape a create/update request has, so that a read can be merged with
// a patch or copied.
func (t TemplateRead) body() map[string]any {
	raw, _ := json.Marshal(t)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}
