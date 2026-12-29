package store

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"strings"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// ErrDraftCommitBusy is returned when another commit is already running for the
// same (workspace, layout_key) scope. Returning immediately avoids holding shared
// DB pool connections blocked on advisory locks.
var ErrDraftCommitBusy = errors.New("черновик уже сохраняется, повторите попытку")

// DraftOp is one pending edit made on the relations map. Nothing it describes
// exists in the real tables until the draft is committed.
type DraftOp struct {
	ID        int64           `json:"id"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload" tstype:"any"`
	CreatedAt time.Time       `json:"created_at"`
}

// TmpID is the placeholder id an op's created entity answers to inside the
// draft, e.g. "t12" for the entity made by op 12.
func TmpID(opID int64) string { return "t" + itoa(opID) }

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// ListDraftOps returns the pending operations in the order they were made.
func (s *Store) ListDraftOps(ctx context.Context) ([]DraftOp, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, kind, payload, created_at FROM graphdraft_op WHERE layout_key = ? ORDER BY id`, graphScope(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DraftOp{}
	for rows.Next() {
		var o DraftOp
		var payload, at string
		if err := rows.Scan(&o.ID, &o.Kind, &payload, &at); err != nil {
			return nil, err
		}
		o.Payload = json.RawMessage(payload)
		o.CreatedAt, _ = timeutil.ParseFlexible(at)
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) AddDraftOp(ctx context.Context, kind string, payload json.RawMessage) (DraftOp, error) {
	now := timeutil.NowUTC()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO graphdraft_op (kind, payload, created_at, layout_key) VALUES (?, ?, ?, ?)`,
		kind, string(payload), timeutil.ToDBUTC(now), graphScope(ctx))
	if err != nil {
		return DraftOp{}, err
	}
	id, _ := res.LastInsertId()
	return DraftOp{ID: id, Kind: kind, Payload: payload, CreatedAt: now}, nil
}

// DeleteDraftOps removes ops by id.
func (s *Store) DeleteDraftOps(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids)+1)
	args[len(ids)] = graphScope(ctx)
	for i, id := range ids {
		args[i] = id
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM graphdraft_op WHERE id IN (`+ph+`) AND layout_key = ?`, args...)
	return err
}

// UpdateDraftOpPayload replaces an op's payload (used to swap placeholder ids
// for real ones after a partial commit).
func (s *Store) UpdateDraftOpPayload(ctx context.Context, id int64, payload json.RawMessage) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE graphdraft_op SET payload = ? WHERE id = ? AND layout_key = ?`, string(payload), id, graphScope(ctx))
	return err
}

// DraftRoots returns the extra map roots kept with the draft, as raw JSON.
func (s *Store) DraftRoots(ctx context.Context) (json.RawMessage, error) {
	var roots string
	err := s.DB.QueryRowContext(ctx, `SELECT roots FROM graphdraft_state WHERE layout_key = ? ORDER BY id LIMIT 1`, graphScope(ctx)).Scan(&roots)
	if err != nil {
		return json.RawMessage("[]"), nil //nolint:nilerr // no row yet = no roots
	}
	return json.RawMessage(roots), nil
}

func (s *Store) SetDraftRoots(ctx context.Context, roots json.RawMessage) error {
	// One row per (workspace, layout_key); serialize first-use initialization across concurrent callers.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	h := fnv.New64a()
	_, _ = h.Write([]byte("graphdraft-roots:" + itoa(wsctx.From(ctx)) + ":" + graphScope(ctx)))
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(?)`, int64(h.Sum64())); err != nil {
		return err
	}
	now := timeutil.ToDBUTC(timeutil.NowUTC())
	res, err := tx.ExecContext(ctx, `UPDATE graphdraft_state SET roots = ?, updated_at = ? WHERE layout_key = ?`, string(roots), now, graphScope(ctx))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO graphdraft_state (roots, updated_at, layout_key) VALUES (?, ?, ?)`, string(roots), now, graphScope(ctx)); err != nil {
		return err
	}
	return tx.Commit()
}

// LockDraftCommit serializes commits for the current (workspace, layout_key)
// scope across processes using a non-blocking PostgreSQL session advisory lock
// on a dedicated connection. If the lock is already held it returns
// ErrDraftCommitBusy immediately so blocked waiters never exhaust the DB pool.
func (s *Store) LockDraftCommit(ctx context.Context) (func(), error) {
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return nil, err
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte("graphdraft:" + itoa(wsctx.From(ctx)) + ":" + graphScope(ctx)))
	key := int64(h.Sum64())
	var locked bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(?)`, key).Scan(&locked); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if !locked {
		_ = conn.Close()
		return nil, ErrDraftCommitBusy
	}
	return func() {
		uctx := context.WithoutCancel(ctx)
		_, _ = conn.ExecContext(uctx, `SELECT pg_advisory_unlock(?)`, key)
		_ = conn.Close()
	}, nil
}

// ClearDraft drops every pending op (the map's roots are view state and stay);
// the removed ops are returned so staged files can be cleaned up.
func (s *Store) ClearDraft(ctx context.Context) ([]DraftOp, error) {
	ops, err := s.ListDraftOps(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM graphdraft_op WHERE layout_key = ?`, graphScope(ctx)); err != nil {
		return nil, err
	}
	return ops, nil
}
