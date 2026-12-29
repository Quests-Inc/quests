package knowledge

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

const quotaReservationTTL = 10 * time.Minute

type stagedOpKey struct{}

// WithStagedOpID marks an internal draft-commit upload so ReserveAttachmentQuota
// does not double-count the exact graphdraft_op being materialized into an attachment.
// Context-only: never populated from external HTTP headers or query parameters.
func WithStagedOpID(ctx context.Context, opID int64) context.Context {
	return context.WithValue(ctx, stagedOpKey{}, opID)
}

// StagedOpIDFrom returns the graphdraft_op id being committed, or 0.
func StagedOpIDFrom(ctx context.Context) int64 {
	v, _ := ctx.Value(stagedOpKey{}).(int64)
	return v
}

// AttachmentUsage is the bytes the context's workspace keeps on the file server.
// It sums stored attachment revisions, staged graph-draft file uploads, and active
// in-flight upload reservations so quota checks cannot be bypassed via staging or races.
func (s *Store) AttachmentUsage(ctx context.Context) (int64, error) {
	return attachmentUsageQ(ctx, s.DB)
}

type usageQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func attachmentUsageQ(ctx context.Context, q usageQuerier) (int64, error) {
	var revs, staged, reserved sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(size_bytes), 0) FROM attachment_revision`).Scan(&revs); err != nil {
		return 0, err
	}
	if excludeOp := StagedOpIDFrom(ctx); excludeOp > 0 {
		if err := q.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(CASE WHEN (payload::jsonb->>'size') ~ '^[0-9]+$' THEN (payload::jsonb->>'size')::bigint ELSE 0 END), 0)
			  FROM graphdraft_op
			 WHERE kind = 'upload_file' AND id <> ?`, excludeOp).Scan(&staged); err != nil {
			return 0, err
		}
	} else {
		if err := q.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(CASE WHEN (payload::jsonb->>'size') ~ '^[0-9]+$' THEN (payload::jsonb->>'size')::bigint ELSE 0 END), 0)
			  FROM graphdraft_op
			 WHERE kind = 'upload_file'`).Scan(&staged); err != nil {
			return 0, err
		}
	}
	if err := q.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(size_bytes), 0)
		  FROM attachment_quota_reservation
		 WHERE expires_at > CURRENT_TIMESTAMP`).Scan(&reserved); err != nil {
		return 0, err
	}
	return revs.Int64 + staged.Int64 + reserved.Int64, nil
}

// ReserveAttachmentQuota atomically checks quota (including stored revisions,
// staged draft uploads, and other in-flight reservations) and records a
// short-lived reservation for incoming bytes. It serializes concurrent uploads
// per workspace via a PostgreSQL transaction-scoped advisory lock, so no DB
// connection is held during ClamAV scanning or WebDAV transfers.
// Returns (reservationID, used, over, err).
func (s *Store) ReserveAttachmentQuota(ctx context.Context, incoming, quota int64) (string, int64, bool, error) {
	if quota <= 0 {
		return "", 0, false, nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	// Serialize quota reservation per workspace across processes.
	lockKey := int64(0x51554f54) ^ wsctx.From(ctx)
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(?)`, lockKey); err != nil {
		return "", 0, false, err
	}
	// Clean up expired reservations while holding the lock.
	_, _ = tx.ExecContext(ctx, `DELETE FROM attachment_quota_reservation WHERE expires_at <= CURRENT_TIMESTAMP`)

	used, err := attachmentUsageQ(ctx, tx)
	if err != nil {
		return "", 0, false, err
	}
	if used+incoming > quota {
		return "", used, true, nil
	}
	token := uuid.NewString()
	exp := time.Now().UTC().Add(quotaReservationTTL)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO attachment_quota_reservation (id, size_bytes, expires_at) VALUES (?, ?, ?)`,
		token, incoming, exp); err != nil {
		return "", 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return "", 0, false, err
	}
	return token, used, false, nil
}

// ReleaseAttachmentQuota removes a previously created reservation token.
func (s *Store) ReleaseAttachmentQuota(ctx context.Context, token string) {
	if token == "" {
		return
	}
	_, _ = s.DB.ExecContext(context.WithoutCancel(ctx), `DELETE FROM attachment_quota_reservation WHERE id = ?`, token)
}
