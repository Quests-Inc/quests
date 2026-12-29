package knowledge

import (
	"context"
	"database/sql"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

// MaxAttachmentRevisions caps history per card. Uploading beyond this drops
// the oldest non-current revision (and its WebDAV object).
const MaxAttachmentRevisions = 20

// Attachment is the logical file card. File fields mirror the *current*
// revision so listings stay a single-row read; history lives in
// attachment_revision. attachment=N refs point at ID.
type Attachment struct {
	ID                  int64
	OwnerType           string
	OwnerID             int64
	Filename            string
	WebDAVPath          string
	SizeBytes           int64
	ContentTypeDeclared string
	ContentTypeDetected string
	Comment             string
	UploadedAt          time.Time
	ScanStatus          string
	ScannedAt           *time.Time
	CurrentRevision     int
	Hidden              bool
	Transcript          string // voice-note draft; "" = not recognized. Belongs to the card, cleared when a new revision lands.
	RevisionCount       int    // filled by list/get helpers; not a DB column
	SHA256              string // hex digest stored on revision 1 during CreateAttachment; not a DB column
}

// AttachmentRevision is one immutable version of the file on WebDAV.
type AttachmentRevision struct {
	ID                  int64
	AttachmentID        int64
	Revision            int
	Filename            string
	WebDAVPath          string
	SizeBytes           int64
	ContentTypeDeclared string
	ContentTypeDetected string
	Comment             string
	UploadedAt          time.Time
	ScanStatus          string
	ScannedAt           *time.Time
	SHA256              string
}

// AttachmentRead is an attachment as the API sends it. WebDAVPath is deliberately absent.
type AttachmentRead struct {
	ID                  int64   `json:"id"`
	OwnerType           string  `json:"owner_type"`
	OwnerID             int64   `json:"owner_id"`
	Filename            string  `json:"filename"`
	SizeBytes           int64   `json:"size_bytes"`
	ContentTypeDeclared string  `json:"content_type_declared"`
	ContentTypeDetected string  `json:"content_type_detected"`
	Comment             string  `json:"comment"`
	UploadedAt          *string `json:"uploaded_at"`
	ScanStatus          string  `json:"scan_status"`
	ScannedAt           *string `json:"scanned_at"`
	Revision            int     `json:"revision"`
	RevisionCount       int     `json:"revision_count"`
	Hidden              bool    `json:"hidden"`
	Transcript          *string `json:"transcript,omitempty"`
}

// RevisionRead is one version of an attachment as the API sends it.
type RevisionRead struct {
	Revision            int     `json:"revision"`
	Filename            string  `json:"filename"`
	SizeBytes           int64   `json:"size_bytes"`
	ContentTypeDeclared string  `json:"content_type_declared"`
	ContentTypeDetected string  `json:"content_type_detected"`
	Comment             string  `json:"comment"`
	UploadedAt          *string `json:"uploaded_at"`
	ScanStatus          string  `json:"scan_status"`
	ScannedAt           *string `json:"scanned_at"`
	IsCurrent           bool    `json:"is_current"`
	SHA256              string  `json:"sha256,omitempty"`
}

const attachmentCols = `id, owner_type, owner_id, filename, webdav_path, size_bytes,
	content_type_declared, content_type_detected, comment, uploaded_at, scan_status, scanned_at,
	current_revision, hidden, transcript`

const revisionCols = `id, attachment_id, revision, filename, webdav_path, size_bytes,
	content_type_declared, content_type_detected, comment, uploaded_at, scan_status, scanned_at, sha256`

func scanAttachment(row rowScanner) (Attachment, error) {
	var a Attachment
	var uploaded string
	var scanned sql.NullString
	var transcript sql.NullString
	err := row.Scan(&a.ID, &a.OwnerType, &a.OwnerID, &a.Filename, &a.WebDAVPath, &a.SizeBytes,
		&a.ContentTypeDeclared, &a.ContentTypeDetected, &a.Comment, &uploaded, &a.ScanStatus, &scanned,
		&a.CurrentRevision, &a.Hidden, &transcript)
	if err != nil {
		return a, err
	}
	a.Transcript = transcript.String
	if a.CurrentRevision < 1 {
		a.CurrentRevision = 1
	}
	if t, err := timeutil.ParseFlexible(uploaded); err == nil {
		a.UploadedAt = t
	}
	if scanned.Valid && scanned.String != "" {
		if t, err := timeutil.ParseFlexible(scanned.String); err == nil {
			a.ScannedAt = &t
		}
	}
	return a, nil
}

func scanRevision(row rowScanner) (AttachmentRevision, error) {
	var r AttachmentRevision
	var uploaded string
	var scanned sql.NullString
	err := row.Scan(&r.ID, &r.AttachmentID, &r.Revision, &r.Filename, &r.WebDAVPath, &r.SizeBytes,
		&r.ContentTypeDeclared, &r.ContentTypeDetected, &r.Comment, &uploaded, &r.ScanStatus, &scanned, &r.SHA256)
	if err != nil {
		return r, err
	}
	if t, err := timeutil.ParseFlexible(uploaded); err == nil {
		r.UploadedAt = t
	}
	if scanned.Valid && scanned.String != "" {
		if t, err := timeutil.ParseFlexible(scanned.String); err == nil {
			r.ScannedAt = &t
		}
	}
	return r, nil
}

// AttachmentToRead shapes the JSON. WebDAVPath is deliberately absent.
func AttachmentToRead(a Attachment) AttachmentRead {
	rev := a.CurrentRevision
	if rev < 1 {
		rev = 1
	}
	count := a.RevisionCount
	if count < 1 {
		count = 1
	}
	read := AttachmentRead{
		ID: a.ID, OwnerType: a.OwnerType, OwnerID: a.OwnerID, Filename: a.Filename, SizeBytes: a.SizeBytes,
		ContentTypeDeclared: a.ContentTypeDeclared, ContentTypeDetected: a.ContentTypeDetected,
		Comment: a.Comment, UploadedAt: timeutil.ToUTCISO(&a.UploadedAt), ScanStatus: a.ScanStatus,
		ScannedAt: timeutil.ToUTCISO(a.ScannedAt), Revision: rev, RevisionCount: count, Hidden: a.Hidden,
	}
	if a.Transcript != "" {
		read.Transcript = &a.Transcript
	}
	return read
}

func RevisionToRead(r AttachmentRevision, current int) RevisionRead {
	return RevisionRead{
		Revision: r.Revision, Filename: r.Filename, SizeBytes: r.SizeBytes,
		ContentTypeDeclared: r.ContentTypeDeclared, ContentTypeDetected: r.ContentTypeDetected,
		Comment: r.Comment, UploadedAt: timeutil.ToUTCISO(&r.UploadedAt), ScanStatus: r.ScanStatus,
		ScannedAt: timeutil.ToUTCISO(r.ScannedAt), IsCurrent: r.Revision == current,
		SHA256: r.SHA256,
	}
}

func (s *Store) fillRevisionCounts(ctx context.Context, rows []Attachment) error {
	if len(rows) == 0 {
		return nil
	}
	qRows, err := s.DB.QueryContext(ctx, `SELECT attachment_id, COUNT(*) FROM attachment_revision GROUP BY attachment_id`)
	if err != nil {
		return err
	}
	defer qRows.Close()
	counts := make(map[int64]int, len(rows))
	for qRows.Next() {
		var id int64
		var n int
		if err := qRows.Scan(&id, &n); err != nil {
			return err
		}
		counts[id] = n
	}
	if err := qRows.Err(); err != nil {
		return err
	}
	for i := range rows {
		n := counts[rows[i].ID]
		if n < 1 {
			n = 1
		}
		rows[i].RevisionCount = n
	}
	return nil
}

func (s *Store) ListAttachments(ctx context.Context, ownerType string, ownerID int64) ([]Attachment, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+attachmentCols+`
		FROM attachment WHERE owner_type = ? AND owner_id = ?
		ORDER BY uploaded_at, id`, ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Attachment, 0)
	for rows.Next() {
		a, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.fillRevisionCounts(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) ListAllAttachments(ctx context.Context) ([]Attachment, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+attachmentCols+`
		FROM attachment
		WHERE owner_type NOT IN ('quest', 'note') OR owner_id IN (SELECT id FROM quest WHERE owner_type = 'quest' UNION ALL SELECT id FROM note WHERE owner_type = 'note') -- the files of a trashed quest or note are hidden
		ORDER BY owner_type, owner_id, uploaded_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Attachment, 0)
	for rows.Next() {
		a, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.fillRevisionCounts(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) GetAttachment(ctx context.Context, id int64) (Attachment, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+attachmentCols+` FROM attachment WHERE id = ?`, id)
	a, err := scanAttachment(row)
	if err == sql.ErrNoRows {
		return Attachment{}, ErrNotFound
	}
	if err != nil {
		return Attachment{}, err
	}
	n, err := s.CountAttachmentRevisions(ctx, a.ID)
	if err != nil {
		return Attachment{}, err
	}
	a.RevisionCount = n
	return a, nil
}

func (s *Store) CountAttachmentRevisions(ctx context.Context, attachmentID int64) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM attachment_revision WHERE attachment_id = ?`, attachmentID).Scan(&n)
	if err != nil {
		return 0, err
	}
	if n < 1 {
		return 1, nil
	}
	return n, nil
}

func (s *Store) ListAttachmentRevisions(ctx context.Context, attachmentID int64) ([]AttachmentRevision, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+revisionCols+`
		FROM attachment_revision WHERE attachment_id = ?
		ORDER BY revision`, attachmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AttachmentRevision, 0)
	for rows.Next() {
		r, err := scanRevision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetAttachmentRevision(ctx context.Context, attachmentID int64, revision int) (AttachmentRevision, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT `+revisionCols+`
		FROM attachment_revision WHERE attachment_id = ? AND revision = ?`, attachmentID, revision)
	r, err := scanRevision(row)
	if err == sql.ErrNoRows {
		return AttachmentRevision{}, ErrNotFound
	}
	return r, err
}

func (s *Store) FindAttachmentRevisionBySHA256(ctx context.Context, attachmentID int64, sha256Hex string) (AttachmentRevision, error) {
	if sha256Hex == "" {
		return AttachmentRevision{}, ErrNotFound
	}
	row := s.DB.QueryRowContext(ctx, `
		SELECT `+revisionCols+`
		FROM attachment_revision WHERE attachment_id = ? AND sha256 = ?
		ORDER BY revision DESC LIMIT 1`, attachmentID, sha256Hex)
	r, err := scanRevision(row)
	if err == sql.ErrNoRows {
		return AttachmentRevision{}, ErrNotFound
	}
	return r, err
}

func (s *Store) CreateAttachment(ctx context.Context, a Attachment) (Attachment, error) {
	now := timeutil.NowUTC()
	if a.UploadedAt.IsZero() {
		a.UploadedAt = now
	}
	if a.CurrentRevision < 1 {
		a.CurrentRevision = 1
	}
	var scanned any
	if a.ScannedAt != nil {
		scanned = timeutil.ToDBUTC(*a.ScannedAt)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Attachment{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO attachment (owner_type, owner_id, filename, webdav_path, size_bytes,
			content_type_declared, content_type_detected, comment, uploaded_at, scan_status, scanned_at,
			current_revision, hidden)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.OwnerType, a.OwnerID, a.Filename, a.WebDAVPath, a.SizeBytes,
		a.ContentTypeDeclared, a.ContentTypeDetected, a.Comment,
		timeutil.ToDBUTC(a.UploadedAt), a.ScanStatus, scanned, a.CurrentRevision, boolInt(a.Hidden))
	if err != nil {
		return Attachment{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Attachment{}, err
	}
	a.ID = id
	_, err = tx.ExecContext(ctx, `
		INSERT INTO attachment_revision (attachment_id, revision, filename, webdav_path, size_bytes,
			content_type_declared, content_type_detected, comment, uploaded_at, scan_status, scanned_at, sha256)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.CurrentRevision, a.Filename, a.WebDAVPath, a.SizeBytes,
		a.ContentTypeDeclared, a.ContentTypeDetected, a.Comment,
		timeutil.ToDBUTC(a.UploadedAt), a.ScanStatus, scanned, a.SHA256)
	if err != nil {
		return Attachment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Attachment{}, err
	}
	a.RevisionCount = 1
	return a, nil
}

// AddAttachmentRevision stores a new version, makes it current, and returns
// the updated card plus any WebDAV paths that should be deleted (rotation).
func (s *Store) AddAttachmentRevision(ctx context.Context, attachmentID int64, rev AttachmentRevision) (Attachment, []string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Attachment{}, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Lock the card row so concurrent uploads cannot pick the same MAX(revision)+1.
	var lockedID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM attachment WHERE id = ? FOR UPDATE`, attachmentID).Scan(&lockedID); err != nil {
		if err == sql.ErrNoRows {
			return Attachment{}, nil, ErrNotFound
		}
		return Attachment{}, nil, err
	}

	var maxRev int
	err = tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(revision), 0) FROM attachment_revision WHERE attachment_id = ?`,
		attachmentID).Scan(&maxRev)
	if err != nil {
		return Attachment{}, nil, err
	}
	next := maxRev + 1
	rev.Revision = next
	rev.AttachmentID = attachmentID
	if rev.UploadedAt.IsZero() {
		rev.UploadedAt = timeutil.NowUTC()
	}
	var scanned any
	if rev.ScannedAt != nil {
		scanned = timeutil.ToDBUTC(*rev.ScannedAt)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO attachment_revision (attachment_id, revision, filename, webdav_path, size_bytes,
			content_type_declared, content_type_detected, comment, uploaded_at, scan_status, scanned_at, sha256)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		attachmentID, next, rev.Filename, rev.WebDAVPath, rev.SizeBytes,
		rev.ContentTypeDeclared, rev.ContentTypeDetected, rev.Comment,
		timeutil.ToDBUTC(rev.UploadedAt), rev.ScanStatus, scanned, rev.SHA256)
	if err != nil {
		return Attachment{}, nil, err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE attachment SET filename=?, webdav_path=?, size_bytes=?,
			content_type_declared=?, content_type_detected=?, comment=?,
			uploaded_at=?, scan_status=?, scanned_at=?, current_revision=?, transcript=NULL
		WHERE id=?`,
		rev.Filename, rev.WebDAVPath, rev.SizeBytes,
		rev.ContentTypeDeclared, rev.ContentTypeDetected, rev.Comment,
		timeutil.ToDBUTC(rev.UploadedAt), rev.ScanStatus, scanned, next, attachmentID)
	if err != nil {
		return Attachment{}, nil, err
	}

	var dropPaths []string
	var count int
	err = tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM attachment_revision WHERE attachment_id = ?`, attachmentID).Scan(&count)
	if err != nil {
		return Attachment{}, nil, err
	}
	for count > MaxAttachmentRevisions {
		var oldID int64
		var oldPath string
		var oldRev int
		err = tx.QueryRowContext(ctx, `
			SELECT id, webdav_path, revision FROM attachment_revision
			WHERE attachment_id = ? AND revision != ?
			ORDER BY revision ASC LIMIT 1`, attachmentID, next).Scan(&oldID, &oldPath, &oldRev)
		if err == sql.ErrNoRows {
			break
		}
		if err != nil {
			return Attachment{}, nil, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM attachment_revision WHERE id = ?`, oldID); err != nil {
			return Attachment{}, nil, err
		}
		dropPaths = append(dropPaths, oldPath)
		count--
	}

	if err := tx.Commit(); err != nil {
		return Attachment{}, nil, err
	}
	a, err := s.GetAttachment(ctx, attachmentID)
	return a, dropPaths, err
}

// SetCurrentAttachmentRevision copies an existing revision onto the card.
func (s *Store) SetCurrentAttachmentRevision(ctx context.Context, attachmentID int64, revision int) (Attachment, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Attachment{}, err
	}
	defer func() { _ = tx.Rollback() }()

	// Lock the card row so revision switches serialize against deletion/pruning.
	var lockedID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM attachment WHERE id = ? FOR UPDATE`, attachmentID).Scan(&lockedID); err != nil {
		if err == sql.ErrNoRows {
			return Attachment{}, ErrNotFound
		}
		return Attachment{}, err
	}

	rev, err := scanRevision(tx.QueryRowContext(ctx, `
		SELECT `+revisionCols+`
		FROM attachment_revision WHERE attachment_id = ? AND revision = ?`, attachmentID, revision))
	if err == sql.ErrNoRows {
		return Attachment{}, ErrNotFound
	}
	if err != nil {
		return Attachment{}, err
	}
	var scanned any
	if rev.ScannedAt != nil {
		scanned = timeutil.ToDBUTC(*rev.ScannedAt)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE attachment SET filename=?, webdav_path=?, size_bytes=?,
			content_type_declared=?, content_type_detected=?, comment=?,
			uploaded_at=?, scan_status=?, scanned_at=?, current_revision=?, transcript=NULL
		WHERE id=?`,
		rev.Filename, rev.WebDAVPath, rev.SizeBytes,
		rev.ContentTypeDeclared, rev.ContentTypeDetected, rev.Comment,
		timeutil.ToDBUTC(rev.UploadedAt), rev.ScanStatus, scanned, rev.Revision, attachmentID)
	if err != nil {
		return Attachment{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Attachment{}, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return Attachment{}, err
	}
	return s.GetAttachment(ctx, attachmentID)
}
