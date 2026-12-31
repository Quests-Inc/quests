package journal

import (
	"context"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

const (
	DeadlineNone   = "none"
	DeadlineExpire = "expire"
	DeadlineFail   = "fail"
)

// ParseDeadlineAction validates a deadline_action string.
func ParseDeadlineAction(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case DeadlineNone:
		return DeadlineNone, true
	case DeadlineExpire:
		return DeadlineExpire, true
	case DeadlineFail:
		return DeadlineFail, true
	default:
		return "", false
	}
}

type DeadlineDue struct {
	ID     int64
	Action string
}

// ActiveQuestsPastDeadline lists active quests whose explicit deadline action is due.
func (s *Store) ActiveQuestsPastDeadline(ctx context.Context, now time.Time) ([]DeadlineDue, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, deadline_action FROM quest
		WHERE status IN ('active', 'in_progress') AND deadline_at IS NOT NULL AND deadline_at <= ?
			AND deadline_action IN ('expire', 'fail')
		ORDER BY id`, timeutil.ToDBUTC(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeadlineDue
	for rows.Next() {
		var d DeadlineDue
		if err := rows.Scan(&d.ID, &d.Action); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ActiveQuestIDsPastDeadline lists active quests whose explicit expiry policy is due.
func (s *Store) ActiveQuestIDsPastDeadline(ctx context.Context, now time.Time) ([]int64, error) {
	due, err := s.ActiveQuestsPastDeadline(ctx, now)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(due))
	for i, d := range due {
		ids[i] = d.ID
	}
	return ids, nil
}

// QuestDeadlineAction returns the effective deadline action ('none', 'expire', 'fail').
func QuestDeadlineAction(q Quest) string {
	if act, ok := ParseDeadlineAction(q.DeadlineAction); ok {
		return act
	}
	if q.ExpireOnDeadline != nil {
		if *q.ExpireOnDeadline {
			return DeadlineExpire
		}
		return DeadlineNone
	}
	if q.DurationSeconds != nil && *q.DurationSeconds > 0 {
		return DeadlineExpire
	}
	return DeadlineNone
}

// ExpiresOnDeadline preserves legacy in-process constructors. Persisted quests always have an explicit policy.
func ExpiresOnDeadline(q Quest) bool {
	return QuestDeadlineAction(q) != DeadlineNone
}
