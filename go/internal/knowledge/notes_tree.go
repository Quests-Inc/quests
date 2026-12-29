package knowledge

import (
	"context"
	"database/sql"
	"errors"

	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

var ErrNoteCycle = errors.New("parent would create a cycle")

// lockNoteTreeTx serializes note hierarchy mutations within the current workspace
// so concurrent moves or restores cannot introduce parent cycles.
func lockNoteTreeTx(ctx context.Context, tx *sql.Tx) error {
	lockKey := int64(0x4e4f5445) ^ wsctx.From(ctx)
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(?)`, lockKey)
	return err
}

type parentQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func noteWouldCycleQ(ctx context.Context, q parentQuerier, noteID, parentID int64) (bool, error) {
	cur := parentID
	for i := 0; i < 64; i++ {
		if cur == noteID {
			return true, nil
		}
		var pid sql.NullInt64
		err := q.QueryRowContext(ctx, `SELECT parent_id FROM note WHERE id = ?`, cur).Scan(&pid)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !pid.Valid {
			return false, nil
		}
		cur = pid.Int64
	}
	return true, nil
}
