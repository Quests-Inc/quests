package recurrence

import (
	"testing"
	"time"
)

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func TestStandardRRULE(t *testing.T) {
	anchor := d(2026, time.January, 1)

	r, err := Parse("FREQ=WEEKLY;BYDAY=MO,WE,FR", anchor)
	if err != nil {
		t.Fatalf("weekly parse: %v", err)
	}
	if !r.Matches(d(2026, time.January, 2)) { // Friday
		t.Fatal("expected Fri 2026-01-02 to match")
	}
	if r.Matches(d(2026, time.January, 3)) { // Saturday
		t.Fatal("expected Sat 2026-01-03 not to match")
	}

	// Last day of month (-1) handles Feb (28/29) and 30/31-day months.
	ml, err := Parse("RRULE:FREQ=MONTHLY;BYMONTHDAY=-1", anchor)
	if err != nil {
		t.Fatalf("monthly -1 parse: %v", err)
	}
	if !ml.Matches(d(2026, time.February, 28)) {
		t.Fatal("expected 2026-02-28 to match")
	}
	if !ml.Matches(d(2028, time.February, 29)) {
		t.Fatal("expected leap 2028-02-29 to match")
	}
	if !ml.Matches(d(2026, time.April, 30)) {
		t.Fatal("expected 2026-04-30 to match")
	}

	// Yearly with UNTIL.
	yr, err := Parse("FREQ=YEARLY;BYMONTH=12;BYMONTHDAY=31;UNTIL=20271231", anchor)
	if err != nil {
		t.Fatalf("yearly parse: %v", err)
	}
	hits := yr.Between(d(2026, time.January, 1), d(2029, time.December, 31))
	if len(hits) != 2 {
		t.Fatalf("expected 2 yearly hits, got %d: %v", len(hits), hits)
	}

	// COUNT cap.
	cnt, err := Parse("FREQ=DAILY;COUNT=3", anchor)
	if err != nil {
		t.Fatalf("count parse: %v", err)
	}
	hits = cnt.Between(d(2026, time.January, 1), d(2026, time.January, 10))
	if len(hits) != 3 {
		t.Fatalf("expected 3 hits, got %d", len(hits))
	}
}

func TestCycleSchedule(t *testing.T) {
	anchor := d(2026, time.January, 1)
	r, err := Parse("FREQ=CYCLE;INTERVAL=4;BYCYCLEDAY=1,2", anchor)
	if err != nil {
		t.Fatalf("cycle parse: %v", err)
	}
	want := []bool{true, true, false, false, true, true, false, false}
	for i, w := range want {
		cur := anchor.AddDate(0, 0, i)
		if got := r.Matches(cur); got != w {
			t.Fatalf("day %d (%s): got %v want %v", i+1, cur.Format("2006-01-02"), got, w)
		}
	}

	// Before anchor never matches.
	if r.Matches(d(2025, time.December, 31)) {
		t.Fatal("expected date before anchor not to match")
	}

	// COUNT and UNTIL caps work for cycle.
	rCnt, err := Parse("FREQ=CYCLE;INTERVAL=4;BYCYCLEDAY=1,2;COUNT=3", anchor)
	if err != nil {
		t.Fatalf("cycle count parse: %v", err)
	}
	hits := rCnt.Between(anchor, d(2026, time.January, 20))
	if len(hits) != 3 {
		t.Fatalf("expected 3 cycle hits with COUNT=3, got %d", len(hits))
	}

	rUntil, err := Parse("FREQ=CYCLE;INTERVAL=4;BYCYCLEDAY=1,2;UNTIL=20260105", anchor)
	if err != nil {
		t.Fatalf("cycle until parse: %v", err)
	}
	hits = rUntil.Between(anchor, d(2026, time.January, 20))
	if len(hits) != 3 {
		t.Fatalf("expected 3 cycle hits with UNTIL=20260105, got %d", len(hits))
	}
}

func TestFromLegacyTemplate(t *testing.T) {
	rule, start := FromLegacyTemplate("daily", "", "", 0, "", "")
	if rule != "FREQ=DAILY" || start != "" {
		t.Fatalf("daily: %q %q", rule, start)
	}
	rule, _ = FromLegacyTemplate("weekly", "0,2,4", "", 0, "", "")
	if rule != "FREQ=WEEKLY;BYDAY=MO,WE,FR" {
		t.Fatalf("weekly: %q", rule)
	}
	rule, _ = FromLegacyTemplate("weekly", "", "", 0, "", "")
	if rule != "FREQ=DAILY" {
		t.Fatalf("weekly empty fallback: %q", rule)
	}
	rule, _ = FromLegacyTemplate("monthly", "", "15,1", 0, "", "")
	if rule != "FREQ=MONTHLY;BYMONTHDAY=1,15" {
		t.Fatalf("monthly: %q", rule)
	}
	rule, start = FromLegacyTemplate("cycle", "", "", 4, "2026-01-10", "2,1")
	if rule != "FREQ=CYCLE;INTERVAL=4;BYCYCLEDAY=1,2" || start != "2026-01-10" {
		t.Fatalf("cycle: %q %q", rule, start)
	}
}

func TestInvalidRules(t *testing.T) {
	anchor := d(2026, time.January, 1)
	for _, bad := range []string{
		"",
		"BYDAY=MO",
		"FREQ=BOGUS",
		"FREQ=CYCLE;INTERVAL=0;BYCYCLEDAY=1",
		"FREQ=CYCLE;INTERVAL=4",
		"FREQ=CYCLE;INTERVAL=4;BYCYCLEDAY=5",
	} {
		if err := Validate(bad, anchor); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestSubDailySlotKeys(t *testing.T) {
	anchor := d(2026, time.January, 1)

	minRule, err := Parse("FREQ=MINUTELY;INTERVAL=5;BYHOUR=9,10", anchor)
	if err != nil {
		t.Fatalf("parse minutely: %v", err)
	}
	if !minRule.IsSubDaily() {
		t.Fatalf("expected IsSubDaily() for MINUTELY")
	}
	if key, due := minRule.SlotKey(time.Date(2026, 12, 27, 9, 23, 40, 0, time.UTC)); !due || key != "2026-12-27T09:20" {
		t.Fatalf("09:23 -> (%q, %v), want (2026-12-27T09:20, true)", key, due)
	}
	if key, due := minRule.SlotKey(time.Date(2026, 12, 27, 11, 5, 0, 0, time.UTC)); due {
		t.Fatalf("11:05 outside BYHOUR=9,10 should not be due, got (%q, %v)", key, due)
	}

	hrRule, err := Parse("FREQ=HOURLY;INTERVAL=2", anchor)
	if err != nil {
		t.Fatalf("parse hourly: %v", err)
	}
	if !hrRule.IsSubDaily() {
		t.Fatalf("expected IsSubDaily() for HOURLY")
	}
	if key, due := hrRule.SlotKey(time.Date(2026, 12, 27, 15, 45, 0, 0, time.UTC)); !due || key != "2026-12-27T14" {
		t.Fatalf("15:45 with INTERVAL=2h -> (%q, %v), want (2026-12-27T14, true)", key, due)
	}
}
