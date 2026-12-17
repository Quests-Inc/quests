package secretbox

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"
)

// WorkspaceKeyAAD binds a sealed workspace data key to its workspace row.
func WorkspaceKeyAAD(workspaceID int64) []byte {
	return []byte(fmt.Sprintf("workspace_key:%d", workspaceID))
}

// WorkspaceKeyring manages per-workspace data encryption keys (DEKs) wrapped by
// the server's master Box (envelope encryption).
type WorkspaceKeyring struct {
	master *Box
	db     *sql.DB

	mu    sync.RWMutex
	cache map[int64]*Box
}

// NewWorkspaceKeyring returns a keyring backed by db and sealed by master.
// When master is nil, BoxFor returns nil, nil (encryption disabled).
func NewWorkspaceKeyring(db *sql.DB, master *Box) *WorkspaceKeyring {
	return &WorkspaceKeyring{
		master: master,
		db:     db,
		cache:  make(map[int64]*Box),
	}
}

// Master returns the underlying server master Box (may be nil).
func (k *WorkspaceKeyring) Master() *Box {
	if k == nil {
		return nil
	}
	return k.master
}

// BoxFor returns the Box for workspaceID, creating and persisting a new
// workspace DEK on first use. Returns nil, nil when master encryption is off.
func (k *WorkspaceKeyring) BoxFor(ctx context.Context, workspaceID int64) (*Box, error) {
	if k == nil || k.master == nil {
		return nil, nil
	}
	if workspaceID <= 0 {
		workspaceID = 1
	}
	if k.db == nil {
		return k.master, nil
	}

	k.mu.RLock()
	if b, ok := k.cache[workspaceID]; ok {
		k.mu.RUnlock()
		return b, nil
	}
	k.mu.RUnlock()

	b, err := k.loadOrCreate(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	k.mu.Lock()
	if existing, ok := k.cache[workspaceID]; ok {
		k.mu.Unlock()
		return existing, nil
	}
	k.cache[workspaceID] = b
	k.mu.Unlock()
	return b, nil
}

func (k *WorkspaceKeyring) loadOrCreate(ctx context.Context, workspaceID int64) (*Box, error) {
	var sealed string
	err := k.db.QueryRowContext(ctx,
		`SELECT key_sealed FROM workspace_key WHERE workspace_id = ?`, workspaceID,
	).Scan(&sealed)
	if err == nil {
		return k.openWorkspaceKey(workspaceID, sealed)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	raw := make([]byte, 32)
	if _, rerr := rand.Read(raw); rerr != nil {
		return nil, rerr
	}
	b64 := base64.StdEncoding.EncodeToString(raw)
	sealedNew, serr := k.master.SealAAD(b64, WorkspaceKeyAAD(workspaceID))
	if serr != nil {
		return nil, serr
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.999999Z")
	if _, ierr := k.db.ExecContext(ctx,
		`INSERT INTO workspace_key (workspace_id, key_sealed, key_version, created_at, rotated_at)
		 VALUES (?, ?, 1, ?, ?)
		 ON CONFLICT (workspace_id) DO NOTHING`,
		workspaceID, sealedNew, now, now,
	); ierr != nil {
		return nil, ierr
	}

	if err := k.db.QueryRowContext(ctx,
		`SELECT key_sealed FROM workspace_key WHERE workspace_id = ?`, workspaceID,
	).Scan(&sealed); err != nil {
		return nil, err
	}
	return k.openWorkspaceKey(workspaceID, sealed)
}

func (k *WorkspaceKeyring) openWorkspaceKey(workspaceID int64, sealed string) (*Box, error) {
	b64, err := k.master.OpenAAD(sealed, WorkspaceKeyAAD(workspaceID))
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, ErrBadKey
	}
	return New(raw)
}

// Invalidate drops cached workspace keys (used after rotation).
func (k *WorkspaceKeyring) Invalidate(workspaceID int64) {
	if k == nil {
		return
	}
	k.mu.Lock()
	delete(k.cache, workspaceID)
	k.mu.Unlock()
}

// InvalidateAll clears the entire workspace key cache.
func (k *WorkspaceKeyring) InvalidateAll() {
	if k == nil {
		return
	}
	k.mu.Lock()
	clear(k.cache)
	k.mu.Unlock()
}

// RewrapAll re-encrypts all workspace keys under newMaster (used during master key rotation).
func (k *WorkspaceKeyring) RewrapAll(ctx context.Context, newMaster *Box) (int, error) {
	if k == nil || k.master == nil || newMaster == nil || k.db == nil {
		return 0, nil
	}
	rows, err := k.db.QueryContext(ctx, `SELECT workspace_id, key_sealed FROM workspace_key ORDER BY workspace_id`)
	if err != nil {
		return 0, err
	}
	type item struct {
		id     int64
		sealed string
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.sealed); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	now := time.Now().UTC().Format("2006-01-02T15:04:05.999999Z")
	updated := 0
	for _, it := range items {
		aad := WorkspaceKeyAAD(it.id)
		b64, err := k.master.OpenAAD(it.sealed, aad)
		if err != nil {
			return updated, fmt.Errorf("workspace %d: %w", it.id, err)
		}
		realigned, err := newMaster.SealAAD(b64, aad)
		if err != nil {
			return updated, err
		}
		if _, err := k.db.ExecContext(ctx,
			`UPDATE workspace_key SET key_sealed = ?, rotated_at = ? WHERE workspace_id = ?`,
			realigned, now, it.id,
		); err != nil {
			return updated, err
		}
		updated++
	}
	k.master = newMaster
	k.InvalidateAll()
	return updated, nil
}
