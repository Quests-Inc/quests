package automation

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/recurrence"
)

func scheduleDays(raw string, max int) (map[int]bool, error) {
	out := map[int]bool{}
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > max {
			return nil, fmt.Errorf("выберите дни от 1 до %d", max)
		}
		out[n] = true
	}
	return out, nil
}

func resolveTemplateRecurrence(body map[string]any) (string, string) {
	if raw := strings.TrimSpace(asStringDef(body["recurrence"], "")); raw != "" {
		start := strings.TrimSpace(asStringDef(body["recurrence_start"], ""))
		if start == "" {
			start = strings.TrimSpace(asStringDef(body["cycle_start"], ""))
		}
		return recurrence.Normalize(raw), start
	}
	return recurrence.FromLegacyTemplate(
		asStringDef(body["freq"], "daily"),
		asStringDef(body["weekdays"], "0,1,2,3,4,5,6"),
		asStringDef(body["monthdays"], "1"),
		asInt(body["cycle_length"], 4),
		asStringDef(body["cycle_start"], ""),
		asStringDef(body["cycle_days"], "1,2"),
	)
}

func validateTemplateSchedule(body map[string]any) error {
	if raw := strings.TrimSpace(asStringDef(body["recurrence"], "")); raw != "" {
		anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		startStr := strings.TrimSpace(asStringDef(body["recurrence_start"], ""))
		if startStr == "" {
			startStr = strings.TrimSpace(asStringDef(body["cycle_start"], ""))
		}
		if startStr != "" {
			parsed, err := recurrence.ParseDate(startStr)
			if err != nil {
				return fmt.Errorf("укажите начальную дату в формате YYYY-MM-DD")
			}
			anchor = parsed
		}
		return recurrence.Validate(raw, anchor)
	}
	freq := asStringDef(body["freq"], "daily")
	switch freq {
	case "daily", "weekly": // Preserve legacy weekday defaults and interpretation.
		return nil
	case "monthly":
		_, err := scheduleDays(asStringDef(body["monthdays"], "1"), 31)
		return err
	case "cycle":
		raw := body["cycle_length"]
		if raw != nil {
			switch raw.(type) {
			case int, int64, float64:
			default:
				return fmt.Errorf("длина цикла должна быть целым числом")
			}
		}
		length := asInt(raw, 4)
		if f, ok := raw.(float64); ok && (math.IsNaN(f) || f != float64(length)) {
			return fmt.Errorf("длина цикла должна быть целым числом")
		}
		if length < 1 || length > 366 {
			return fmt.Errorf("длина цикла: от 1 до 366 дней")
		}
		if _, err := time.Parse("2006-01-02", asStringDef(body["cycle_start"], "")); err != nil {
			return fmt.Errorf("укажите начальную дату цикла в формате YYYY-MM-DD")
		}
		_, err := scheduleDays(asStringDef(body["cycle_days"], "1,2"), length)
		return err
	default:
		return fmt.Errorf("неизвестный период: %s", freq)
	}
}

// TemplateSlot returns the active period_key for local and whether the template
// is due. Sub-daily RRULEs (HOURLY/MINUTELY) emit wall-clock slot keys
// (YYYY-MM-DDTHH / YYYY-MM-DDTHH:MM) that never collide with YYYY-MM-DD.
func TemplateSlot(t TemplateRow, local time.Time) (string, bool) {
	if rec := strings.TrimSpace(t.Recurrence); rec != "" {
		anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		startStr := strings.TrimSpace(t.RecurrenceStart)
		if startStr == "" {
			startStr = strings.TrimSpace(t.CycleStart)
		}
		if startStr != "" {
			if parsed, err := recurrence.ParseDate(startStr); err == nil {
				anchor = parsed
			} else {
				return "", false
			}
		}
		rule, err := recurrence.Parse(rec, anchor)
		if err != nil {
			return "", false
		}
		if rule.IsSubDaily() {
			return rule.SlotKey(local)
		}
		return local.Format("2006-01-02"), rule.Matches(local)
	}
	return local.Format("2006-01-02"), TemplateDueOn(t, local)
}

// TemplateDueOn matches a local calendar date. UTC civil midnights are used only
// for counting dates, so DST's 23/25-hour days never move an anchored cycle.
func TemplateDueOn(t TemplateRow, local time.Time) bool {
	if rec := strings.TrimSpace(t.Recurrence); rec != "" {
		anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		startStr := strings.TrimSpace(t.RecurrenceStart)
		if startStr == "" {
			startStr = strings.TrimSpace(t.CycleStart)
		}
		if startStr != "" {
			if parsed, err := recurrence.ParseDate(startStr); err == nil {
				anchor = parsed
			} else {
				return false
			}
		}
		rule, err := recurrence.Parse(rec, anchor)
		if err != nil {
			return false
		}
		return rule.Matches(local)
	}
	switch strings.ToLower(t.Freq) {
	case "", "daily":
		return true
	case "weekly":
		day := (int(local.Weekday()) + 6) % 7
		anyValid := false
		for _, part := range strings.Split(t.Weekdays, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err == nil && n >= 0 && n <= 6 {
				anyValid = true
				if n == day {
					return true
				}
			}
		}
		return !anyValid // Existing templates with an empty weekday list ran daily.
	case "monthly":
		days, err := scheduleDays(t.Monthdays, 31)
		return err == nil && days[local.Day()]
	case "cycle":
		if t.CycleLength < 1 || t.CycleLength > 366 {
			return false
		}
		start, err := time.Parse("2006-01-02", t.CycleStart)
		if err != nil {
			return false
		}
		date := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
		if date.Before(start) {
			return false
		}
		offset := int((date.Unix() - start.Unix()) / 86400)
		days, err := scheduleDays(t.CycleDays, t.CycleLength)
		return err == nil && days[offset%t.CycleLength+1]
	default:
		return false
	}
}
