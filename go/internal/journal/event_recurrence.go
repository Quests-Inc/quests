package journal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/recurrence"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

// EventTemplate is a recurring rule that generates calendar event occurrences.
// It is never a calendar event itself; materializing an occurrence creates an
// independent Event row linked via template_id + occurrence_date.
type EventTemplate struct {
	ID                int64
	Title             string
	Description       string
	AllDay            bool
	StartTime         string // HH:MM
	DurationSeconds   int
	Color             string
	Icon              string
	CustomIcon        *string
	CoverAttachmentID *int64
	CoverFocus        int
	Recurrence        string
	RecurrenceStart   string // YYYY-MM-DD
	Enabled           bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// EventTemplateRead is an event template as sent by the API.
type EventTemplateRead struct {
	ID                int64   `json:"id"`
	Title             string  `json:"title"`
	Description       string  `json:"description"`
	AllDay            bool    `json:"all_day"`
	StartTime         string  `json:"start_time"`
	DurationSeconds   int     `json:"duration_seconds"`
	Color             string  `json:"color"`
	Icon              string  `json:"icon"`
	CustomIcon        *string `json:"custom_icon,omitempty"`
	CoverAttachmentID *int64  `json:"cover_attachment_id,omitempty"`
	CoverFocus        int     `json:"cover_focus"`
	CoverURL          *string `json:"cover_url,omitempty"`
	Recurrence        string  `json:"recurrence"`
	RecurrenceStart   string  `json:"recurrence_start"`
	Enabled           bool    `json:"enabled"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
}

func EventTemplateToRead(t EventTemplate) EventTemplateRead {
	r := EventTemplateRead{
		ID:                t.ID,
		Title:             t.Title,
		Description:       t.Description,
		AllDay:            t.AllDay,
		StartTime:         t.StartTime,
		DurationSeconds:   t.DurationSeconds,
		Color:             t.Color,
		Icon:              t.Icon,
		CustomIcon:        t.CustomIcon,
		CoverAttachmentID: t.CoverAttachmentID,
		CoverFocus:        ClampCoverFocus(t.CoverFocus),
		Recurrence:        t.Recurrence,
		RecurrenceStart:   t.RecurrenceStart,
		Enabled:           t.Enabled,
		CreatedAt:         isoString(t.CreatedAt),
		UpdatedAt:         isoString(t.UpdatedAt),
	}
	if t.CoverAttachmentID != nil && *t.CoverAttachmentID > 0 {
		u := fmt.Sprintf("/api/attachments/%d/image", *t.CoverAttachmentID)
		if iso := timeutil.ToUTCISO(&t.UpdatedAt); iso != nil {
			u += "?v=" + *iso
		}
		r.CoverURL = &u
	}
	return r
}

const eventTemplateCols = `id, title, description, all_day, start_time, duration_seconds, color, icon, custom_icon, cover_attachment_id, cover_focus, recurrence, recurrence_start, enabled, created_at, updated_at`

func validEventTemplate(t *EventTemplate) error {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return errors.New("нужно название")
	}
	if !eventColorRe.MatchString(t.Color) {
		t.Color = defaultEventColor
	}
	if !eventIcons[t.Icon] {
		t.Icon = defaultEventIcon
	}
	t.StartTime = strings.TrimSpace(t.StartTime)
	if t.StartTime == "" {
		t.StartTime = "00:00"
	}
	if _, _, err := parseHHMM(t.StartTime); err != nil {
		return errors.New("время начала: ожидается HH:MM")
	}
	if t.DurationSeconds < 0 {
		t.DurationSeconds = 0
	}
	t.CoverFocus = ClampCoverFocus(t.CoverFocus)
	t.Recurrence = recurrence.Normalize(t.Recurrence)
	if t.Recurrence == "" {
		return errors.New("нужно правило повтора")
	}
	t.RecurrenceStart = strings.TrimSpace(t.RecurrenceStart)
	anchor := recurrence.CivilDate(time.Now().UTC())
	if t.RecurrenceStart != "" {
		d, err := recurrence.ParseDate(t.RecurrenceStart)
		if err != nil {
			return err
		}
		anchor = d
		t.RecurrenceStart = d.Format("2006-01-02")
	} else {
		t.RecurrenceStart = anchor.Format("2006-01-02")
	}
	rule, err := recurrence.Parse(t.Recurrence, anchor)
	if err != nil {
		return err
	}
	if rule.IsSubDaily() {
		return errors.New("повторяющиеся события поддерживают только дневные и более редкие правила")
	}
	return nil
}

func parseHHMM(raw string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) < 2 {
		return 0, 0, errors.New("invalid time")
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, errors.New("invalid time")
	}
	return h, m, nil
}

func scanEventTemplate(row rowScanner) (EventTemplate, error) {
	var t EventTemplate
	var allDay, enabled int
	var custom sql.NullString
	var coverAttID sql.NullInt64
	var created, updated string
	if err := row.Scan(
		&t.ID, &t.Title, &t.Description, &allDay, &t.StartTime, &t.DurationSeconds,
		&t.Color, &t.Icon, &custom, &coverAttID, &t.CoverFocus,
		&t.Recurrence, &t.RecurrenceStart, &enabled, &created, &updated,
	); err != nil {
		return t, err
	}
	t.AllDay = allDay != 0
	t.Enabled = enabled != 0
	if custom.Valid && custom.String != "" {
		s := custom.String
		t.CustomIcon = &s
	}
	if coverAttID.Valid && coverAttID.Int64 > 0 {
		v := coverAttID.Int64
		t.CoverAttachmentID = &v
	}
	t.CoverFocus = ClampCoverFocus(t.CoverFocus)
	var perr error
	if t.CreatedAt, perr = timeutil.ParseFlexible(created); perr != nil {
		return t, perr
	}
	if t.UpdatedAt, perr = timeutil.ParseFlexible(updated); perr != nil {
		return t, perr
	}
	return t, nil
}

func (s *Store) ListEventTemplates(ctx context.Context) ([]EventTemplate, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+eventTemplateCols+` FROM eventtemplate ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventTemplate{}
	for rows.Next() {
		t, err := scanEventTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetEventTemplate(ctx context.Context, id int64) (EventTemplate, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+eventTemplateCols+` FROM eventtemplate WHERE id = ?`, id)
	t, err := scanEventTemplate(row)
	if err == sql.ErrNoRows {
		return EventTemplate{}, ErrNotFound
	}
	return t, err
}

func (s *Store) CreateEventTemplate(ctx context.Context, t EventTemplate) (EventTemplate, error) {
	if err := validEventTemplate(&t); err != nil {
		return EventTemplate{}, err
	}
	now := timeutil.NowUTC()
	t.CreatedAt, t.UpdatedAt = now, now
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO eventtemplate (title, description, all_day, start_time, duration_seconds, color, icon, cover_attachment_id, cover_focus, recurrence, recurrence_start, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.Title, t.Description, boolInt(t.AllDay), t.StartTime, t.DurationSeconds,
		t.Color, t.Icon, nullableInt64(t.CoverAttachmentID), t.CoverFocus,
		t.Recurrence, t.RecurrenceStart, boolInt(t.Enabled),
		timeutil.ToDBUTC(t.CreatedAt), timeutil.ToDBUTC(t.UpdatedAt),
	)
	if err != nil {
		return EventTemplate{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return EventTemplate{}, err
	}
	return s.GetEventTemplate(ctx, id)
}

func (s *Store) UpdateEventTemplate(ctx context.Context, t EventTemplate) (EventTemplate, error) {
	if err := validEventTemplate(&t); err != nil {
		return EventTemplate{}, err
	}
	t.UpdatedAt = timeutil.NowUTC()
	res, err := s.DB.ExecContext(ctx, `
		UPDATE eventtemplate SET title=?, description=?, all_day=?, start_time=?, duration_seconds=?, color=?, icon=?, cover_attachment_id=?, cover_focus=?, recurrence=?, recurrence_start=?, enabled=?, updated_at=?
		WHERE id=?`,
		t.Title, t.Description, boolInt(t.AllDay), t.StartTime, t.DurationSeconds,
		t.Color, t.Icon, nullableInt64(t.CoverAttachmentID), t.CoverFocus,
		t.Recurrence, t.RecurrenceStart, boolInt(t.Enabled),
		timeutil.ToDBUTC(t.UpdatedAt), t.ID,
	)
	if err != nil {
		return EventTemplate{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return EventTemplate{}, ErrNotFound
	}
	return s.GetEventTemplate(ctx, t.ID)
}

func (s *Store) DeleteEventTemplate(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM eventtemplate WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListEventsForTemplate(ctx context.Context, templateID int64, limit int) ([]Event, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+eventCols+`
		FROM event
		WHERE template_id = ? AND cancelled = 0
		ORDER BY starts_at DESC, id DESC
		LIMIT ?`, templateID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func templateOccurrenceBounds(t EventTemplate, day time.Time) (time.Time, time.Time) {
	h, m, err := parseHHMM(t.StartTime)
	if err != nil || t.AllDay {
		start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		dur := t.DurationSeconds
		if dur <= 0 {
			dur = 86400
		}
		return start, start.Add(time.Duration(dur) * time.Second)
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, time.UTC)
	return start, start.Add(time.Duration(t.DurationSeconds) * time.Second)
}

// ExpandEventsWithTemplates returns all non-cancelled real events plus virtual
// preview occurrences generated from enabled EventTemplates in [from, to].
func ExpandEventsWithTemplates(events []Event, templates []EventTemplate, from, to time.Time) []EventRead {
	type occKey struct {
		templateID int64
		date       string
	}
	taken := map[occKey]bool{}
	tplRec := map[int64]string{}
	for _, t := range templates {
		tplRec[t.ID] = t.Recurrence
	}

	out := make([]EventRead, 0, len(events))
	for _, ev := range events {
		if ev.TemplateID != nil && ev.OccurrenceDate != nil && *ev.OccurrenceDate != "" {
			taken[occKey{templateID: *ev.TemplateID, date: *ev.OccurrenceDate}] = true
		}
		if ev.Cancelled {
			continue
		}
		read := EventToRead(ev)
		if ev.TemplateID != nil {
			read.Recurrence = tplRec[*ev.TemplateID]
		}
		out = append(out, read)
	}

	for _, t := range templates {
		if !t.Enabled || strings.TrimSpace(t.Recurrence) == "" {
			continue
		}
		anchor := recurrence.CivilDate(t.CreatedAt)
		if strings.TrimSpace(t.RecurrenceStart) != "" {
			if d, err := recurrence.ParseDate(t.RecurrenceStart); err == nil {
				anchor = d
			}
		}
		rule, err := recurrence.Parse(t.Recurrence, anchor)
		if err != nil {
			continue
		}
		for _, day := range rule.Between(from, to) {
			key := day.Format("2006-01-02")
			if taken[occKey{templateID: t.ID, date: key}] {
				continue
			}
			vStart, vEnd := templateOccurrenceBounds(t, day)
			tid := t.ID
			occ := key
			read := EventRead{
				ID:                0,
				Title:             t.Title,
				Description:       t.Description,
				StartsAt:          isoString(vStart),
				EndsAt:            isoString(vEnd),
				AllDay:            t.AllDay,
				Color:             t.Color,
				Icon:              t.Icon,
				CoverAttachmentID: t.CoverAttachmentID,
				CoverFocus:        ClampCoverFocus(t.CoverFocus),
				TemplateID:        &tid,
				OccurrenceDate:    &occ,
				Virtual:           true,
				Recurrence:        t.Recurrence,
				CreatedAt:         isoString(t.CreatedAt),
				UpdatedAt:         isoString(t.UpdatedAt),
			}
			if t.CoverAttachmentID != nil && *t.CoverAttachmentID > 0 {
				u := fmt.Sprintf("/api/attachments/%d/image", *t.CoverAttachmentID)
				if iso := timeutil.ToUTCISO(&t.UpdatedAt); iso != nil {
					u += "?v=" + *iso
				}
				read.CoverURL = &u
			}
			out = append(out, read)
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].StartsAt != out[j].StartsAt {
			return out[i].StartsAt < out[j].StartsAt
		}
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// MaterializeEventTemplate creates (or returns) an independent Event row for
// (templateID, occDate). When cancelled is true it suppresses that date.
func (s *Store) MaterializeEventTemplate(ctx context.Context, templateID int64, occDate string, cancelled bool) (Event, error) {
	day, err := recurrence.ParseDate(occDate)
	if err != nil {
		return Event{}, err
	}
	normDate := day.Format("2006-01-02")

	row := s.DB.QueryRowContext(ctx, `
		SELECT `+eventCols+`
		FROM event
		WHERE template_id = ? AND occurrence_date = ?`, templateID, normDate)
	existing, err := scanEvent(row)
	if err == nil {
		if cancelled && !existing.Cancelled {
			existing.Cancelled = true
			saved, _, uerr := s.UpdateEvent(ctx, existing)
			return saved, uerr
		}
		return existing, nil
	}
	if err != sql.ErrNoRows {
		return Event{}, err
	}

	tpl, err := s.GetEventTemplate(ctx, templateID)
	if err != nil {
		return Event{}, err
	}
	start, end := templateOccurrenceBounds(tpl, day)
	tid := tpl.ID
	ev := Event{
		Title:             tpl.Title,
		Description:       tpl.Description,
		StartsAt:          start,
		EndsAt:            end,
		AllDay:            tpl.AllDay,
		Color:             tpl.Color,
		Icon:              tpl.Icon,
		CoverAttachmentID: tpl.CoverAttachmentID,
		CoverFocus:        tpl.CoverFocus,
		TemplateID:        &tid,
		OccurrenceDate:    &normDate,
		Cancelled:         cancelled,
	}
	return s.CreateEvent(ctx, ev)
}
