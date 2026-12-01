package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/quests-inc/quests/go/internal/platform/db"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

// ErrLLMAgentName is a second agent with the same name on one account.
var ErrLLMAgentName = errors.New("агент с таким именем уже есть")

// UserLLMAgent is one named provider configuration of an account. The key is
// stored sealed (see internal/platform/secretbox); KeyHint is the visible tail.
type UserLLMAgent struct {
	ID        int64
	Name      string
	Provider  string
	BaseURL   string
	Model     string
	KeySealed string
	KeyHint   string
}

const userLLMAgentCols = `id, name, provider, base_url, model, api_key_enc, key_hint`

// llmOwner is the SQL value for an account, or NULL for the sign-in-off instance.
func llmOwner(userID int64) any {
	if userID == 0 {
		return nil
	}
	return userID
}

func ownerArgs(userID int64) []any {
	if userID == 0 {
		return nil
	}
	return []any{userID}
}

func llmOwnerWhere(userID int64, alias string) string {
	col := "user_id"
	if alias != "" {
		col = alias + ".user_id"
	}
	if userID == 0 {
		return col + " IS NULL"
	}
	return col + " = ?"
}

// ListUserLLMAgents returns the account's agents, oldest first.
func (s *Store) ListUserLLMAgents(ctx context.Context, userID int64) ([]UserLLMAgent, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+userLLMAgentCols+` FROM user_llm_agent WHERE `+llmOwnerWhere(userID, "")+` ORDER BY id`, ownerArgs(userID)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserLLMAgent
	for rows.Next() {
		a, err := scanUserLLMAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetUserLLMAgent returns one agent of this account, or ErrNotFound.
func (s *Store) GetUserLLMAgent(ctx context.Context, userID, id int64) (UserLLMAgent, error) {
	row := s.DB.QueryRowContext(ctx,
		`SELECT `+userLLMAgentCols+` FROM user_llm_agent WHERE id = ? AND `+llmOwnerWhere(userID, ""),
		append([]any{id}, ownerArgs(userID)...)...)
	a, err := scanUserLLMAgent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return UserLLMAgent{}, ErrNotFound
	}
	return a, err
}

// GetUserLLMAgentByRole returns the agent bound to a role, or ErrNotFound.
func (s *Store) GetUserLLMAgentByRole(ctx context.Context, userID int64, role string) (UserLLMAgent, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT a.id, a.name, a.provider, a.base_url, a.model, a.api_key_enc, a.key_hint
		FROM user_llm_agent a
		JOIN user_llm_binding b ON b.agent_id = a.id AND b.user_id IS NOT DISTINCT FROM a.user_id
		WHERE `+llmOwnerWhere(userID, "a")+` AND b.role = ?`, append(ownerArgs(userID), role)...)
	a, err := scanUserLLMAgent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return UserLLMAgent{}, ErrNotFound
	}
	return a, err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUserLLMAgent(row rowScanner) (UserLLMAgent, error) {
	var a UserLLMAgent
	err := row.Scan(&a.ID, &a.Name, &a.Provider, &a.BaseURL, &a.Model, &a.KeySealed, &a.KeyHint)
	return a, err
}

// InsertUserLLMAgent stores a new agent. An empty key is allowed (a local model).
func (s *Store) InsertUserLLMAgent(ctx context.Context, userID int64, a UserLLMAgent) (int64, error) {
	now := timeutil.ToDBUTC(timeutil.NowUTC())
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO user_llm_agent (user_id, name, provider, base_url, model, api_key_enc, key_hint, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		llmOwner(userID), a.Name, a.Provider, a.BaseURL, a.Model, a.KeySealed, a.KeyHint, now)
	if err != nil {
		if db.IsUniqueViolation(err) {
			return 0, ErrLLMAgentName
		}
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateUserLLMAgent replaces the card. An empty KeySealed keeps the stored key.
func (s *Store) UpdateUserLLMAgent(ctx context.Context, userID int64, a UserLLMAgent) error {
	now := timeutil.ToDBUTC(timeutil.NowUTC())
	args := []any{a.Name, a.Provider, a.BaseURL, a.Model, a.KeySealed, a.KeySealed, a.KeySealed, a.KeyHint, now, a.ID}
	args = append(args, ownerArgs(userID)...)
	res, err := s.DB.ExecContext(ctx, `
		UPDATE user_llm_agent SET
			name = ?, provider = ?, base_url = ?, model = ?,
			api_key_enc = CASE WHEN ? = '' THEN api_key_enc ELSE ? END,
			key_hint = CASE WHEN ? = '' THEN key_hint ELSE ? END,
			updated_at = ?
		WHERE id = ? AND `+llmOwnerWhere(userID, ""), args...)
	if err != nil {
		if db.IsUniqueViolation(err) {
			return ErrLLMAgentName
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteUserLLMAgent removes the agent; its role bindings go with it.
func (s *Store) DeleteUserLLMAgent(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx,
		`DELETE FROM user_llm_agent WHERE id = ? AND `+llmOwnerWhere(userID, ""),
		append([]any{id}, ownerArgs(userID)...)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UserLLMBindings maps a role to the agent that serves it.
func (s *Store) UserLLMBindings(ctx context.Context, userID int64) (map[string]int64, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT role, agent_id FROM user_llm_binding WHERE `+llmOwnerWhere(userID, ""), ownerArgs(userID)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var role string
		var id int64
		if err := rows.Scan(&role, &id); err != nil {
			return nil, err
		}
		out[role] = id
	}
	return out, rows.Err()
}

// SetUserLLMBinding assigns a role to one of this account's agents.
func (s *Store) SetUserLLMBinding(ctx context.Context, userID int64, role string, agentID int64) error {
	if userID == 0 {
		_, err := s.DB.ExecContext(ctx, `
			INSERT INTO user_llm_binding (user_id, role, agent_id) VALUES (NULL, ?, ?)
			ON CONFLICT (role) WHERE user_id IS NULL DO UPDATE SET agent_id = excluded.agent_id`,
			role, agentID)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO user_llm_binding (user_id, role, agent_id) VALUES (?, ?, ?)
		ON CONFLICT (user_id, role) WHERE user_id IS NOT NULL DO UPDATE SET agent_id = excluded.agent_id`,
		userID, role, agentID)
	return err
}

// ClearUserLLMBinding leaves a role with no agent.
func (s *Store) ClearUserLLMBinding(ctx context.Context, userID int64, role string) error {
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM user_llm_binding WHERE role = ? AND `+llmOwnerWhere(userID, ""),
		append([]any{role}, ownerArgs(userID)...)...)
	return err
}
