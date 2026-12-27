// Package recurrence parses and evaluates RFC 5545 RRULE strings extended with
// FREQ=CYCLE for shift schedules (e.g. 2/2). All matching uses civil dates
// represented as UTC midnight so DST transitions never shift an occurrence.
package recurrence

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

var weekdayCodes = [7]string{"MO", "TU", "WE", "TH", "FR", "SA", "SU"}

// Rule is a compiled recurrence rule anchored at a local civil start date.
type Rule struct {
	Raw     string
	DTStart time.Time

	std      *rrule.RRule
	subDaily bool
	freq     string
	interval int

	isCycle    bool
	cycleLen   int
	cycleDays  map[int]bool
	cycleUntil *time.Time
	cycleCount int
}

// CivilDate strips time-of-day and timezone into a UTC midnight date key.
func CivilDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// ParseDate parses a YYYY-MM-DD civil date into UTC midnight.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date %q: expected YYYY-MM-DD", s)
	}
	return CivilDate(t), nil
}

// Normalize trims whitespace and strips an optional leading "RRULE:" prefix.
func Normalize(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 6 && strings.EqualFold(s[:6], "RRULE:") {
		s = strings.TrimSpace(s[6:])
	}
	return s
}

// Parse compiles an RRULE or FREQ=CYCLE expression anchored at dtstart.
func Parse(raw string, dtstart time.Time) (Rule, error) {
	norm := Normalize(raw)
	if norm == "" {
		return Rule{}, fmt.Errorf("empty recurrence rule")
	}
	anchor := CivilDate(dtstart)
	parts := parseKV(norm)
	freq := strings.ToUpper(parts["FREQ"])
	if freq == "CYCLE" {
		return parseCycle(norm, parts, anchor)
	}
	if freq == "" {
		return Rule{}, fmt.Errorf("recurrence rule missing FREQ")
	}
	switch freq {
	case "DAILY", "WEEKLY", "MONTHLY", "YEARLY":
	case "HOURLY", "MINUTELY":
	default:
		return Rule{}, fmt.Errorf("unsupported recurrence FREQ=%s", freq)
	}
	opt, err := rrule.StrToROption(norm)
	if err != nil {
		return Rule{}, fmt.Errorf("invalid RRULE %q: %w", norm, err)
	}
	if opt.Interval < 1 {
		opt.Interval = 1
	}
	opt.Dtstart = anchor
	if !opt.Until.IsZero() {
		opt.Until = CivilDate(opt.Until)
	}
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return Rule{}, fmt.Errorf("invalid RRULE %q: %w", norm, err)
	}
	return Rule{
		Raw:      norm,
		DTStart:  anchor,
		std:      r,
		subDaily: freq == "HOURLY" || freq == "MINUTELY",
		freq:     freq,
		interval: opt.Interval,
	}, nil
}

// IsSubDaily reports whether the rule fires multiple times per day (HOURLY or MINUTELY).
func (r Rule) IsSubDaily() bool {
	return r.subDaily
}

// SlotKey returns the active period key for local and whether the rule is due
// right now. Calendar rules return YYYY-MM-DD; HOURLY/MINUTELY rules return
// wall-clock slot keys (YYYY-MM-DDTHH or YYYY-MM-DDTHH:MM) that never collide
// with daily keys.
func (r Rule) SlotKey(local time.Time) (string, bool) {
	if !r.subDaily {
		return local.Format("2006-01-02"), r.Matches(local)
	}
	if r.std == nil {
		return "", false
	}
	wall := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), 0, time.UTC)
	hit := r.std.Before(wall, true)
	if hit.IsZero() {
		return "", false
	}
	interval := r.interval
	if interval < 1 {
		interval = 1
	}
	var slot time.Duration
	var layout string
	if r.freq == "HOURLY" {
		slot = time.Duration(interval) * time.Hour
		layout = "2006-01-02T15"
	} else {
		slot = time.Duration(interval) * time.Minute
		layout = "2006-01-02T15:04"
	}
	if wall.Sub(hit) >= slot {
		return "", false
	}
	return hit.Format(layout), true
}

// Validate parses raw with dtstart (or today if zero) and returns any error.
func Validate(raw string, dtstart time.Time) error {
	if dtstart.IsZero() {
		dtstart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	_, err := Parse(raw, dtstart)
	return err
}

// Between returns all matching civil dates in [from, to] (inclusive).
func (r Rule) Between(from, to time.Time) []time.Time {
	start := CivilDate(from)
	end := CivilDate(to)
	if end.Before(start) {
		return nil
	}
	if !r.isCycle {
		if r.std == nil {
			return nil
		}
		hits := r.std.Between(start, end, true)
		out := make([]time.Time, len(hits))
		for i, h := range hits {
			out[i] = CivilDate(h)
		}
		return out
	}
	return r.cycleBetween(start, end)
}

// Matches reports whether date (civil year/month/day) falls on the rule.
func (r Rule) Matches(date time.Time) bool {
	d := CivilDate(date)
	return len(r.Between(d, d)) > 0
}

func (r Rule) cycleBetween(from, to time.Time) []time.Time {
	if r.cycleLen < 1 || len(r.cycleDays) == 0 {
		return nil
	}
	if to.Before(r.DTStart) {
		return nil
	}
	limit := to
	if r.cycleUntil != nil && r.cycleUntil.Before(limit) {
		limit = *r.cycleUntil
	}
	if limit.Before(from) {
		return nil
	}
	// If COUNT is set we must count from DTStart so the cap is exact.
	iterStart := from
	if r.cycleCount > 0 || iterStart.Before(r.DTStart) {
		iterStart = r.DTStart
	}
	var out []time.Time
	seen := 0
	for d := iterStart; !d.After(limit); d = d.AddDate(0, 0, 1) {
		offset := int(d.Sub(r.DTStart) / (24 * time.Hour))
		if offset < 0 {
			continue
		}
		dayInCycle := (offset % r.cycleLen) + 1
		if !r.cycleDays[dayInCycle] {
			continue
		}
		seen++
		if !d.Before(from) {
			out = append(out, d)
		}
		if r.cycleCount > 0 && seen >= r.cycleCount {
			break
		}
	}
	return out
}

func parseKV(raw string) map[string]string {
	out := map[string]string{}
	for _, item := range strings.Split(raw, ";") {
		k, v, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		out[strings.ToUpper(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	return out
}

func parseCycle(norm string, parts map[string]string, anchor time.Time) (Rule, error) {
	length := 1
	if raw := parts["INTERVAL"]; raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 366 {
			return Rule{}, fmt.Errorf("CYCLE INTERVAL must be an integer between 1 and 366")
		}
		length = n
	}
	daysRaw := parts["BYCYCLEDAY"]
	if daysRaw == "" {
		daysRaw = parts["X-DAYS"]
	}
	if daysRaw == "" {
		return Rule{}, fmt.Errorf("CYCLE requires BYCYCLEDAY (e.g. BYCYCLEDAY=1,2)")
	}
	days := map[int]bool{}
	for _, part := range strings.Split(daysRaw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > length {
			return Rule{}, fmt.Errorf("BYCYCLEDAY values must be between 1 and %d", length)
		}
		days[n] = true
	}
	var until *time.Time
	if raw := parts["UNTIL"]; raw != "" {
		u, err := parseUntil(raw)
		if err != nil {
			return Rule{}, err
		}
		until = &u
	}
	count := 0
	if raw := parts["COUNT"]; raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return Rule{}, fmt.Errorf("COUNT must be a positive integer")
		}
		count = n
	}
	return Rule{
		Raw:        norm,
		DTStart:    anchor,
		isCycle:    true,
		cycleLen:   length,
		cycleDays:  days,
		cycleUntil: until,
		cycleCount: count,
	}, nil
}

func parseUntil(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{"20060102", "20060102T150405Z", "20060102T150405", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return CivilDate(t), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid UNTIL value %q", raw)
}

// FromLegacyTemplate converts the legacy questtemplate schedule columns into
// (recurrence, startDate YYYY-MM-DD).
func FromLegacyTemplate(freq, weekdays, monthdays string, cycleLength int, cycleStart, cycleDays string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(freq)) {
	case "", "daily":
		return "FREQ=DAILY", ""
	case "weekly":
		seen := map[int]bool{}
		var codes []string
		for _, p := range strings.Split(weekdays, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err == nil && n >= 0 && n <= 6 && !seen[n] {
				seen[n] = true
				codes = append(codes, weekdayCodes[n])
			}
		}
		if len(codes) == 0 {
			return "FREQ=DAILY", ""
		}
		return "FREQ=WEEKLY;BYDAY=" + strings.Join(codes, ","), ""
	case "monthly":
		seen := map[int]bool{}
		var days []int
		for _, p := range strings.Split(monthdays, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err == nil && n >= 1 && n <= 31 && !seen[n] {
				seen[n] = true
				days = append(days, n)
			}
		}
		sort.Ints(days)
		if len(days) == 0 {
			days = []int{1}
		}
		strs := make([]string, len(days))
		for i, d := range days {
			strs[i] = strconv.Itoa(d)
		}
		return "FREQ=MONTHLY;BYMONTHDAY=" + strings.Join(strs, ","), ""
	case "cycle":
		if cycleLength < 1 || cycleLength > 366 {
			cycleLength = 4
		}
		seen := map[int]bool{}
		var days []int
		for _, p := range strings.Split(cycleDays, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err == nil && n >= 1 && n <= cycleLength && !seen[n] {
				seen[n] = true
				days = append(days, n)
			}
		}
		sort.Ints(days)
		if len(days) == 0 {
			days = []int{1}
		}
		strs := make([]string, len(days))
		for i, d := range days {
			strs[i] = strconv.Itoa(d)
		}
		return fmt.Sprintf("FREQ=CYCLE;INTERVAL=%d;BYCYCLEDAY=%s", cycleLength, strings.Join(strs, ",")), strings.TrimSpace(cycleStart)
	default:
		return "FREQ=DAILY", ""
	}
}
