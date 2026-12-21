package journal

import (
	"testing"
	"time"
)

func TestExpandEventsWithTemplates(t *testing.T) {
	tpl := EventTemplate{
		ID:              10,
		Title:           "Weekly sync",
		AllDay:          false,
		StartTime:       "10:00",
		DurationSeconds: 1800,
		Color:           defaultEventColor,
		Icon:            defaultEventIcon,
		Recurrence:      "FREQ=WEEKLY;BYDAY=TH",
		RecurrenceStart: "2026-01-01",
		Enabled:         true,
	}
	tid := int64(10)
	occMat := "2026-01-08"
	occCancel := "2026-01-15"
	real := Event{
		ID:             2,
		Title:          "Moved sync",
		StartsAt:       time.Date(2026, time.January, 8, 12, 0, 0, 0, time.UTC),
		EndsAt:         time.Date(2026, time.January, 8, 13, 0, 0, 0, time.UTC),
		Color:          defaultEventColor,
		Icon:           defaultEventIcon,
		TemplateID:     &tid,
		OccurrenceDate: &occMat,
	}
	cancelled := Event{
		ID:             3,
		Title:          "Cancelled sync",
		StartsAt:       time.Date(2026, time.January, 15, 10, 0, 0, 0, time.UTC),
		EndsAt:         time.Date(2026, time.January, 15, 10, 30, 0, 0, time.UTC),
		Color:          defaultEventColor,
		Icon:           defaultEventIcon,
		TemplateID:     &tid,
		OccurrenceDate: &occCancel,
		Cancelled:      true,
	}

	got := ExpandEventsWithTemplates([]Event{real, cancelled}, []EventTemplate{tpl},
		time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.January, 22, 0, 0, 0, 0, time.UTC),
	)
	// Expected: Jan 1 (virtual), Jan 8 (materialized), Jan 22 (virtual). Jan 15 cancelled.
	if len(got) != 3 {
		t.Fatalf("expected 3 events, got %d: %+v", len(got), got)
	}
	if !got[0].Virtual || got[0].ID != 0 || got[0].TemplateID == nil || *got[0].TemplateID != 10 {
		t.Fatalf("expected virtual preview on Jan 1, got %+v", got[0])
	}
	if got[1].Virtual || got[1].ID != 2 || got[1].Title != "Moved sync" {
		t.Fatalf("expected materialized event on Jan 8, got %+v", got[1])
	}
	if !got[2].Virtual || got[2].OccurrenceDate == nil || *got[2].OccurrenceDate != "2026-01-22" {
		t.Fatalf("expected virtual preview on Jan 22, got %+v", got[2])
	}
}
