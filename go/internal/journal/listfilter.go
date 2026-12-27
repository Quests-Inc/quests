package journal

import (
	"context"
	"strings"
)

// ListFilter selects quests for the full list and for the cheap count.
type ListFilter struct {
	Status       *QuestStatus
	Statuses     []QuestStatus
	IDs          []int64
	Pinned       *bool
	QuestlineID  *int64
	DedupeKey    *string
	FailureInbox *bool
	NewestFirst  bool
}

func qmarks(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// where is the shared filter for the list and the cheap count. It does not load steps.
func (f ListFilter) where() (string, []any) {
	q := ` WHERE 1=1`
	args := []any{}
	if len(f.IDs) > 0 {
		q += ` AND q.id IN (` + qmarks(len(f.IDs)) + `)`
		for _, id := range f.IDs {
			args = append(args, id)
		}
	}
	if len(f.Statuses) > 0 {
		q += ` AND q.status IN (` + qmarks(len(f.Statuses)) + `)`
		for _, st := range f.Statuses {
			args = append(args, string(st))
		}
	} else if f.Status != nil {
		q += ` AND q.status = ?`
		args = append(args, string(*f.Status))
	}
	if f.Pinned != nil {
		// "not pinned" includes quests hidden from the HUD (pinned = -1).
		if *f.Pinned {
			q += ` AND q.pinned = 1`
		} else {
			q += ` AND q.pinned <= 0`
		}
	}
	if f.QuestlineID != nil {
		q += ` AND q.questline_id = ?`
		args = append(args, *f.QuestlineID)
	}
	if f.DedupeKey != nil {
		q += ` AND q.dedupe_key = ?`
		args = append(args, *f.DedupeKey)
	}
	if f.FailureInbox != nil && *f.FailureInbox {
		q += ` AND fi.quest_id IS NOT NULL AND fi.dismissed_at IS NULL`
	}
	return q, args
}

// CountQuests is the inbox badge: how many quests match, without their bodies or steps.
func (s *Store) CountQuests(ctx context.Context, f ListFilter) (int, error) {
	where, args := f.where()
	var n int
	err := s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM quest q
		LEFT JOIN quest_failure_inbox fi ON fi.quest_id = q.id`+where, args...).Scan(&n)
	return n, err
}
