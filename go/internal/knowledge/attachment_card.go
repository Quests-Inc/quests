package knowledge

import (
	"context"
	"database/sql"
)

func (s *Store) SetAttachmentHidden(ctx context.Context, id int64, hidden bool) (Attachment, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE attachment SET hidden = ? WHERE id = ?`, boolInt(hidden), id)
	if err != nil {
		return Attachment{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Attachment{}, ErrNotFound
	}
	return s.GetAttachment(ctx, id)
}

// SetAttachmentTranscript stores the voice-note draft on the card. An empty
// text clears it (explicit discard, or a new file revision). Copying the words
// into a note leaves this row alone, so the player can still open the transcript.
func (s *Store) SetAttachmentTranscript(ctx context.Context, id int64, text string) (Attachment, error) {
	if _, err := s.GetAttachment(ctx, id); err != nil {
		return Attachment{}, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE attachment SET transcript = NULLIF(?, '') WHERE id = ?`, text, id); err != nil {
		return Attachment{}, err
	}
	return s.GetAttachment(ctx, id)
}

// SetAttachmentTranscriptForRevision stores the transcript only if the
// attachment is still at expectedRevision. Returns updated=false when the
// attachment moved to another revision while transcription was in flight.
func (s *Store) SetAttachmentTranscriptForRevision(ctx context.Context, id int64, expectedRevision int, text string) (Attachment, bool, error) {
	if _, err := s.GetAttachment(ctx, id); err != nil {
		return Attachment{}, false, err
	}
	res, err := s.DB.ExecContext(ctx,
		`UPDATE attachment SET transcript = NULLIF(?, '') WHERE id = ? AND current_revision = ?`,
		text, id, expectedRevision)
	if err != nil {
		return Attachment{}, false, err
	}
	n, _ := res.RowsAffected()
	a, err := s.GetAttachment(ctx, id)
	if err != nil {
		return Attachment{}, false, err
	}
	return a, n > 0, nil
}

func (s *Store) SetAttachmentComment(ctx context.Context, id int64, comment string) (Attachment, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Attachment{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var curRev int
	err = tx.QueryRowContext(ctx, `SELECT current_revision FROM attachment WHERE id = ?`, id).Scan(&curRev)
	if err == sql.ErrNoRows {
		return Attachment{}, ErrNotFound
	}
	if err != nil {
		return Attachment{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE attachment SET comment = ? WHERE id = ?`, comment, id); err != nil {
		return Attachment{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE attachment_revision SET comment = ? WHERE attachment_id = ? AND revision = ?`,
		comment, id, curRev); err != nil {
		return Attachment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Attachment{}, err
	}
	return s.GetAttachment(ctx, id)
}

// DeleteAttachmentRevision removes one non-current revision. Returns its WebDAV path.
func (s *Store) DeleteAttachmentRevision(ctx context.Context, attachmentID int64, revision int) (string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	// Lock the card row so deletion serializes against concurrent revision switches.
	var curRev int
	err = tx.QueryRowContext(ctx, `SELECT current_revision FROM attachment WHERE id = ? FOR UPDATE`, attachmentID).Scan(&curRev)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if revision == curRev {
		return "", ErrConflict
	}
	var webdavPath string
	err = tx.QueryRowContext(ctx,
		`SELECT webdav_path FROM attachment_revision WHERE attachment_id = ? AND revision = ?`,
		attachmentID, revision).Scan(&webdavPath)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM attachment_revision WHERE attachment_id = ? AND revision = ?`,
		attachmentID, revision)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return webdavPath, nil
}

// PruneOldAttachmentRevisions removes every non-current revision for attachmentID
// and returns their WebDAV paths for cleanup.
func (s *Store) PruneOldAttachmentRevisions(ctx context.Context, attachmentID int64) ([]string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var curRev int
	err = tx.QueryRowContext(ctx, `SELECT current_revision FROM attachment WHERE id = ? FOR UPDATE`, attachmentID).Scan(&curRev)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT webdav_path FROM attachment_revision WHERE attachment_id = ? AND revision <> ?`,
		attachmentID, curRev)
	if err != nil {
		return nil, err
	}
	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		paths = append(paths, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	if len(paths) == 0 {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM attachment_revision WHERE attachment_id = ? AND revision <> ?`,
		attachmentID, curRev); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return paths, nil
}

func (s *Store) DeleteAttachment(ctx context.Context, id int64) error {
	// CASCADE on attachment_revision when FK is present; also explicit so the rows go even where a constraint was dropped.
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM attachment_revision WHERE attachment_id = ?`, id)
	res, err := s.DB.ExecContext(ctx, `DELETE FROM attachment WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AttachmentPathsForOwner returns every WebDAV path (all revisions) for an owner.
func (s *Store) AttachmentPathsForOwner(ctx context.Context, ownerType string, ownerID int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT r.webdav_path FROM attachment_revision r
		JOIN attachment a ON a.id = r.attachment_id
		WHERE a.owner_type = ? AND a.owner_id = ?`, ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	seen := map[string]bool{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Fallback for rows with no revision yet (shouldn't happen after migration).
	if len(out) == 0 {
		rows2, err := s.DB.QueryContext(ctx,
			`SELECT webdav_path FROM attachment WHERE owner_type = ? AND owner_id = ?`, ownerType, ownerID)
		if err != nil {
			return nil, err
		}
		defer rows2.Close()
		for rows2.Next() {
			var p string
			if err := rows2.Scan(&p); err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		return out, rows2.Err()
	}
	return out, nil
}

func (s *Store) DeleteAttachmentsForOwner(ctx context.Context, ownerType string, ownerID int64) error {
	ids, err := s.DB.QueryContext(ctx,
		`SELECT id FROM attachment WHERE owner_type = ? AND owner_id = ?`, ownerType, ownerID)
	if err != nil {
		return err
	}
	defer ids.Close()
	var list []int64
	for ids.Next() {
		var id int64
		if err := ids.Scan(&id); err != nil {
			return err
		}
		list = append(list, id)
	}
	if err := ids.Err(); err != nil {
		return err
	}
	for _, id := range list {
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM attachment_revision WHERE attachment_id = ?`, id); err != nil {
			return err
		}
	}
	_, err = s.DB.ExecContext(ctx,
		`DELETE FROM attachment WHERE owner_type = ? AND owner_id = ?`, ownerType, ownerID)
	return err
}
