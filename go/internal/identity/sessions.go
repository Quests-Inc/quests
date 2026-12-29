package identity

import (
	"database/sql"
	"errors"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/tokens"
)

// --- sessions ---

func (s *Store) CreateSession(userID int64, userAgent string) (secret string, expires time.Time, err error) {
	secret, hash, err := tokens.New()
	if err != nil {
		return "", time.Time{}, err
	}
	now := timeutil.NowUTC()
	expires = now.Add(SessionTTL)
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}
	_, err = s.DB.Exec(
		`INSERT INTO usersession (user_id, token_hash, created_at, expires_at, user_agent) VALUES (?, ?, ?, ?, ?)`,
		userID, hash, timeutil.ToDBUTC(now), timeutil.ToDBUTC(expires), userAgent,
	)
	if err != nil {
		return "", time.Time{}, err
	}
	return secret, expires, nil
}

func (s *Store) LookupSession(secret string) (User, error) {
	var (
		u         User
		expiresAt string
		pinned    sql.NullInt64
	)
	err := s.DB.QueryRow(
		`SELECT u.id, u.username, u.is_active, s.expires_at, s.workspace_id
		   FROM usersession s JOIN appuser u ON u.id = s.user_id
		  WHERE s.token_hash = ?`,
		tokens.Hash(secret),
	).Scan(&u.ID, &u.Username, &u.IsActive, &expiresAt, &pinned)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNoUser
	}
	if err != nil {
		return User{}, err
	}
	exp, err := timeutil.ParseFlexible(expiresAt)
	if err != nil || !exp.IsZero() && timeutil.NowUTC().After(exp) {
		return User{}, ErrNoUser
	}
	if !u.IsActive {
		return User{}, ErrNoUser
	}
	if u.WorkspaceID, err = s.resolveWorkspace(u.ID, pinned, false); err != nil {
		return User{}, ErrNoUser
	}
	_, _ = s.DB.Exec(`UPDATE usersession SET last_seen_at = ? WHERE token_hash = ?`,
		timeutil.ToDBUTC(timeutil.NowUTC()), tokens.Hash(secret))
	return u, nil
}

func (s *Store) DeleteSession(secret string) error {
	_, err := s.DB.Exec(`DELETE FROM usersession WHERE token_hash = ?`, tokens.Hash(secret))
	return err
}

// SessionValid reports whether a session secret is still present, unexpired,
// and belongs to an active user without mutating last_seen_at.
func (s *Store) SessionValid(secret string, workspaceID int64) bool {
	if secret == "" {
		return false
	}
	var (
		userID    int64
		isActive  bool
		expiresAt string
	)
	err := s.DB.QueryRow(
		`SELECT u.id, u.is_active, s.expires_at
		   FROM usersession s JOIN appuser u ON u.id = s.user_id
		  WHERE s.token_hash = ?`,
		tokens.Hash(secret),
	).Scan(&userID, &isActive, &expiresAt)
	if err != nil || !isActive {
		return false
	}
	exp, err := timeutil.ParseFlexible(expiresAt)
	if err != nil || (!exp.IsZero() && timeutil.NowUTC().After(exp)) {
		return false
	}
	if workspaceID > 0 {
		ok, err := s.IsMember(userID, workspaceID)
		if err != nil || !ok {
			return false
		}
	}
	return true
}

// APITokenValid reports whether an API token secret is still present, unexpired,
// and belongs to an active user with access to workspaceID.
func (s *Store) APITokenValid(secret string, workspaceID int64) bool {
	if secret == "" {
		return false
	}
	u, _, err := s.LookupAPIToken(secret)
	if err != nil || !u.IsActive {
		return false
	}
	if workspaceID > 0 {
		ok, err := s.IsMember(u.ID, workspaceID)
		if err != nil || !ok {
			return false
		}
	}
	return true
}

// PurgeExpiredSessions drops rows past expiry; called opportunistically.
func (s *Store) PurgeExpiredSessions() error {
	_, err := s.DB.Exec(`DELETE FROM usersession WHERE expires_at < ?`, timeutil.ToDBUTC(timeutil.NowUTC()))
	return err
}

// SessionInfo describes one active browser session for the Account UI.
type SessionInfo struct {
	ID         int64   `json:"id"`
	UserAgent  string  `json:"user_agent"`
	CreatedAt  string  `json:"created_at"`
	LastSeenAt *string `json:"last_seen_at"`
	ExpiresAt  string  `json:"expires_at"`
	Current    bool    `json:"current"`
}

// ListUserSessions returns non-expired sessions owned by userID.
func (s *Store) ListUserSessions(userID int64, currentSecret string) ([]SessionInfo, error) {
	curHash := ""
	if currentSecret != "" {
		curHash = tokens.Hash(currentSecret)
	}
	nowDB := timeutil.ToDBUTC(timeutil.NowUTC())
	rows, err := s.DB.Query(
		`SELECT id, user_agent, created_at, last_seen_at, expires_at, token_hash
		   FROM usersession
		  WHERE user_id = ? AND expires_at >= ?
		  ORDER BY COALESCE(last_seen_at, created_at) DESC, id DESC`,
		userID, nowDB,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SessionInfo{}
	for rows.Next() {
		var (
			si   SessionInfo
			hash string
		)
		if err := rows.Scan(&si.ID, &si.UserAgent, &si.CreatedAt, &si.LastSeenAt, &si.ExpiresAt, &hash); err != nil {
			return nil, err
		}
		si.Current = curHash != "" && hash == curHash
		out = append(out, si)
	}
	return out, rows.Err()
}

// DeleteUserSession deletes one session belonging to userID.
func (s *Store) DeleteUserSession(userID, sessionID int64) error {
	res, err := s.DB.Exec(`DELETE FROM usersession WHERE id = ? AND user_id = ?`, sessionID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUser
	}
	return nil
}

// ChangePassword verifies currentPassword and replaces the user's password hash.
func (s *Store) ChangePassword(userID int64, currentPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return ErrWeakPassword
	}
	var hash string
	err := s.DB.QueryRow(`SELECT password_hash FROM appuser WHERE id = ? AND is_active = 1`, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoUser
	}
	if err != nil {
		return err
	}
	if !VerifyPassword(currentPassword, hash) {
		return ErrBadPassword
	}
	nextHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	var changed bool
	err = s.DB.QueryRow(`SELECT change_user_password(?, ?, ?)`, userID, hash, nextHash).Scan(&changed)
	if err != nil {
		return err
	}
	if !changed {
		return ErrBadPassword
	}
	return nil
}
