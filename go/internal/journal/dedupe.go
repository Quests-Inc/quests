package journal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/quests-inc/quests/go/internal/platform/db"
)

// MaxDedupeKeyLen is the maximum allowed length (in runes) of quest.dedupe_key.
const MaxDedupeKeyLen = 200

const dedupeKeyIndexName = "ux_quest_active_dedupe"

// NormalizeDedupeKey trims whitespace, turns empty strings into nil, and enforces MaxDedupeKeyLen.
func NormalizeDedupeKey(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(s) > MaxDedupeKeyLen {
		return nil, fmt.Errorf("dedupe_key must be at most %d characters", MaxDedupeKeyLen)
	}
	return &s, nil
}

func isDedupeKeyConflict(err error) bool {
	return db.IsUniqueViolation(err) && strings.Contains(err.Error(), dedupeKeyIndexName)
}

// GetActiveQuestByDedupeKey returns the open (active/frozen, non-trashed) quest
// holding key in the context's workspace, if any.
func (s *Store) GetActiveQuestByDedupeKey(ctx context.Context, key string) (Quest, bool, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `
		SELECT id FROM quest
		WHERE dedupe_key = ? AND status IN ('active', 'frozen')
		ORDER BY id DESC LIMIT 1`, key).Scan(&id)
	if err == sql.ErrNoRows {
		return Quest{}, false, nil
	}
	if err != nil {
		return Quest{}, false, err
	}
	q, err := s.GetQuest(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Quest{}, false, nil
	}
	return q, err == nil, err
}

// CreateOrGetQuest creates a quest, or when q.DedupeKey collides with an open
// (active/frozen) quest in the same workspace returns that existing quest with created=false.
func (s *Store) CreateOrGetQuest(ctx context.Context, q Quest) (Quest, bool, error) {
	if q.DedupeKey == nil {
		created, err := s.CreateQuest(ctx, q)
		return created, err == nil, err
	}
	for range 2 {
		created, err := s.CreateQuest(ctx, q)
		if err == nil {
			return created, true, nil
		}
		if !isDedupeKeyConflict(err) {
			return Quest{}, false, err
		}
		existing, ok, gerr := s.GetActiveQuestByDedupeKey(ctx, *q.DedupeKey)
		if gerr != nil {
			return Quest{}, false, gerr
		}
		if ok {
			return existing, false, nil
		}
	}
	return Quest{}, false, fmt.Errorf("%w: active quest with this dedupe_key already exists", ErrConflict)
}
