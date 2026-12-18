package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/secretbox"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// AAD builders bind each sealed value to its owning row and workspace.

func SecretAAD(workspaceID int64, o SecretOwner, key string) []byte {
	ownerID := o.ID
	if o.Kind == SecretOwnerWorkspace {
		ownerID = workspaceID
	}
	return []byte(fmt.Sprintf("secret:%d:%s:%d:%s", workspaceID, o.Kind, ownerID, key))
}

func UserTOTPAAD(userID int64) []byte {
	return []byte(fmt.Sprintf("user_totp:%d", userID))
}

func UserLLMAgentAAD(userID, agentID int64) []byte {
	return []byte(fmt.Sprintf("user_llm_agent:%d:%d", userID, agentID))
}

func RepoTokenAAD(workspaceID, repoID int64) []byte {
	return []byte(fmt.Sprintf("repository_token:%d:%d", workspaceID, repoID))
}

func NotePrivacyAAD(workspaceID, noteID int64) []byte {
	return []byte(fmt.Sprintf("note:%d:%d", workspaceID, noteID))
}

func (s *Store) boxForWorkspace(ctx context.Context, wsID int64) (*secretbox.Box, error) {
	if s.Keyring != nil && s.Keyring.Master() == s.Box && s.Keyring.Master() != nil {
		return s.Keyring.BoxFor(ctx, wsID)
	}
	if s.Box != nil && (s.Keyring == nil || s.Keyring.Master() != s.Box) {
		s.Keyring = secretbox.NewWorkspaceKeyring(s.DB, s.Box)
		return s.Keyring.BoxFor(ctx, wsID)
	}
	return s.Box, nil
}

func effectiveWS(ctx context.Context) int64 {
	if wsID := wsctx.From(ctx); wsID > 0 {
		return wsID
	}
	return 1
}

// SealSecretFor encrypts a secret under the workspace key and row AAD (v2).
func (s *Store) SealSecretFor(ctx context.Context, o SecretOwner, key, v string) (string, error) {
	wsID := effectiveWS(ctx)
	box, err := s.boxForWorkspace(ctx, wsID)
	if err != nil {
		return "", err
	}
	if box == nil {
		return v, nil
	}
	return box.SealAAD(v, SecretAAD(wsID, o, key))
}

// OpenSecretFor opens a secret encrypted under v2 (workspace key + AAD) or legacy v1 (master key).
func (s *Store) OpenSecretFor(ctx context.Context, o SecretOwner, key, stored string) (string, bool) {
	if s.Box == nil && (s.Keyring == nil || s.Keyring.Master() == nil) {
		return stored, true
	}
	if !secretbox.IsSealed(stored) {
		return stored, true
	}
	wsID := effectiveWS(ctx)
	if strings.HasPrefix(stored, "v2:") {
		box, err := s.boxForWorkspace(ctx, wsID)
		if err != nil || box == nil {
			return "", false
		}
		plain, err := box.OpenAAD(stored, SecretAAD(wsID, o, key))
		if err != nil {
			return "", false
		}
		return plain, true
	}
	// Legacy v1: sealed with master box without AAD.
	master := s.Box
	if master == nil && s.Keyring != nil {
		master = s.Keyring.Master()
	}
	if master == nil {
		return "", false
	}
	plain, err := master.Open(stored)
	if err != nil {
		return "", false
	}
	return plain, true
}

func (s *Store) SealSecret(v string) (string, error) {
	if s.Box == nil {
		return v, nil
	}
	return s.Box.Seal(v)
}

// SealRepoToken encrypts a repository token under the workspace key and repo AAD.
func (s *Store) SealRepoToken(ctx context.Context, repoID int64, v string) (string, error) {
	wsID := wsctx.From(ctx)
	box, err := s.boxForWorkspace(ctx, wsID)
	if err != nil {
		return "", err
	}
	if box == nil {
		return v, nil
	}
	return box.SealAAD(v, RepoTokenAAD(wsID, repoID))
}

// OpenRepoToken opens a repository token under v2 (workspace key + repo AAD) or legacy v1.
func (s *Store) OpenRepoToken(ctx context.Context, repoID int64, stored string) (string, bool) {
	if s.Box == nil && (s.Keyring == nil || s.Keyring.Master() == nil) {
		return stored, true
	}
	if !secretbox.IsSealed(stored) {
		return stored, true
	}
	wsID := wsctx.From(ctx)
	if strings.HasPrefix(stored, "v2:") {
		box, err := s.boxForWorkspace(ctx, wsID)
		if err != nil || box == nil {
			return "", false
		}
		plain, err := box.OpenAAD(stored, RepoTokenAAD(wsID, repoID))
		if err != nil {
			return "", false
		}
		return plain, true
	}
	master := s.Box
	if master == nil && s.Keyring != nil {
		master = s.Keyring.Master()
	}
	if master == nil {
		return "", false
	}
	plain, err := master.Open(stored)
	if err != nil {
		return "", false
	}
	return plain, true
}

func (s *Store) OpenSecret(stored string) (string, bool) {
	if s.Box == nil || !secretbox.IsSealed(stored) {
		return stored, true
	}
	plain, err := s.Box.Open(stored)
	if err != nil {
		return "", false
	}
	return plain, true
}

// SealLegacySecrets upgrades plain or legacy v1 sealed secrets to v2 (workspace key + AAD).
func (s *Store) SealLegacySecrets(ctx context.Context) (int, error) {
	if s.Box == nil {
		return 0, nil
	}
	total := 0
	var failure error
	err := s.Identity.ForEachWorkspace(ctx, func(wctx context.Context, wsID int64) {
		n, err := s.upgradeWorkspaceSecrets(wctx, wsID)
		total += n
		if err != nil && failure == nil {
			failure = err
		}
	})
	if err != nil {
		return total, err
	}
	if failure != nil {
		return total, failure
	}
	n, err := s.upgradeUserSecrets(ctx)
	total += n
	return total, err
}

func (s *Store) upgradeWorkspaceSecrets(wctx context.Context, wsID int64) (int, error) {
	wsBox, err := s.boxForWorkspace(wctx, wsID)
	if err != nil || wsBox == nil {
		return 0, err
	}
	rows, err := s.DB.QueryContext(wctx,
		`SELECT id, quest_id, step_id, template_id, questline_id, note_id, workspace_scope, key, value FROM secret WHERE workspace_id = ?`, wsID)
	if err != nil {
		return 0, err
	}
	type row struct {
		id  int64
		o   SecretOwner
		key string
		v   string
	}
	var todo []row
	for rows.Next() {
		var id int64
		var qid, sid, tid, qlid, nid sql.NullInt64
		var wsScope int
		var key, v string
		if err := rows.Scan(&id, &qid, &sid, &tid, &qlid, &nid, &wsScope, &key, &v); err != nil {
			rows.Close()
			return 0, err
		}
		o := ownerFromCols(qid, sid, tid, qlid, nid, wsScope)
		aad := SecretAAD(wsID, o, key)
		if wsBox.IsCurrentAAD(v, aad) {
			continue
		}
		plain, ok := s.OpenSecretFor(wctx, o, key, v)
		if !ok && o.Kind == SecretOwnerTemplate {
			// Recover template secrets mistakenly sealed under workspace AAD before template_id was selected here.
			plain, ok = s.OpenSecretFor(wctx, SecretOwner{Kind: SecretOwnerWorkspace}, key, v)
		}
		if !ok {
			if strings.HasPrefix(v, "v1:") {
				plain = v // legacy plain value that merely starts with "v1:"
			} else {
				continue
			}
		}
		todo = append(todo, row{id: id, o: o, key: key, v: plain})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	total := 0
	for _, r := range todo {
		sealed, err := s.SealSecretFor(wctx, r.o, r.key, r.v)
		if err != nil {
			return total, err
		}
		if _, err := s.DB.ExecContext(wctx, `UPDATE secret SET value = ? WHERE id = ?`, sealed, r.id); err != nil {
			return total, err
		}
		total++
	}
	return total, nil
}

func (s *Store) upgradeUserSecrets(ctx context.Context) (int, error) {
	total := 0
	// Upgrade user_totp v1 -> v2 with UserTOTPAAD
	rows, err := s.valueRead().QueryContext(ctx, `SELECT user_id, secret_enc FROM user_totp WHERE secret_enc <> ''`)
	if err == nil {
		type item struct {
			uid   int64
			plain string
		}
		var todo []item
		for rows.Next() {
			var uid int64
			var enc string
			if rows.Scan(&uid, &enc) == nil {
				aad := UserTOTPAAD(uid)
				if !s.Box.IsCurrentAAD(enc, aad) {
					if plain, oerr := s.Box.OpenAAD(enc, aad); oerr == nil {
						todo = append(todo, item{uid: uid, plain: plain})
					}
				}
			}
		}
		rows.Close()
		for _, it := range todo {
			if sealed, serr := s.Box.SealAAD(it.plain, UserTOTPAAD(it.uid)); serr == nil {
				if _, uerr := s.DB.ExecContext(ctx, `UPDATE user_totp SET secret_enc = ? WHERE user_id = ?`, sealed, it.uid); uerr == nil {
					total++
				}
			}
		}
	}
	// Upgrade user_llm_agent v1 -> v2 with UserLLMAgentAAD
	arows, err := s.valueRead().QueryContext(ctx, `SELECT id, user_id, api_key_enc FROM user_llm_agent WHERE api_key_enc <> ''`)
	if err == nil {
		type item struct {
			id, uid int64
			plain   string
		}
		var todo []item
		for arows.Next() {
			var id, uid int64
			var enc string
			if arows.Scan(&id, &uid, &enc) == nil {
				aad := UserLLMAgentAAD(uid, id)
				if !s.Box.IsCurrentAAD(enc, aad) {
					if plain, oerr := s.Box.OpenAAD(enc, aad); oerr == nil {
						todo = append(todo, item{id: id, uid: uid, plain: plain})
					}
				}
			}
		}
		arows.Close()
		for _, it := range todo {
			if sealed, serr := s.Box.SealAAD(it.plain, UserLLMAgentAAD(it.uid, it.id)); serr == nil {
				if _, uerr := s.DB.ExecContext(ctx, `UPDATE user_llm_agent SET api_key_enc = ? WHERE id = ?`, sealed, it.id); uerr == nil {
					total++
				}
			}
		}
	}
	return total, nil
}

func ownerFromCols(qid, sid, tid, qlid, nid sql.NullInt64, wsScope int) SecretOwner {
	switch {
	case qid.Valid:
		return SecretOwner{Kind: SecretOwnerQuest, ID: qid.Int64}
	case sid.Valid:
		return SecretOwner{Kind: SecretOwnerStep, ID: sid.Int64}
	case tid.Valid:
		return SecretOwner{Kind: SecretOwnerTemplate, ID: tid.Int64}
	case qlid.Valid:
		return SecretOwner{Kind: SecretOwnerQuestline, ID: qlid.Int64}
	case nid.Valid:
		return SecretOwner{Kind: SecretOwnerNote, ID: nid.Int64}
	default:
		_ = wsScope
		return SecretOwner{Kind: SecretOwnerWorkspace}
	}
}

// SealedCounts says how many stored values of one table the current key opens.
type SealedCounts struct {
	Table      string `json:"table"`
	Total      int    `json:"total"`
	Readable   int    `json:"readable"`
	Unreadable int    `json:"unreadable"`
	Plain      int    `json:"plain"` // not sealed yet
}

func (c *SealedCounts) addWith(v string, open func(string) error) {
	if v == "" {
		return
	}
	c.Total++
	if !secretbox.IsSealed(v) {
		c.Plain++
		return
	}
	if err := open(v); err != nil {
		c.Unreadable++
	} else {
		c.Readable++
	}
}

// SealedHealth checks every sealed value in the database against the current keys and AADs.
func (s *Store) SealedHealth(ctx context.Context) ([]SealedCounts, error) {
	if s.Box == nil {
		return nil, nil
	}
	sec := SealedCounts{Table: "secret"}
	repo := SealedCounts{Table: "repository_token"}
	privNotes := SealedCounts{Table: "private_note"}
	llm := SealedCounts{Table: "user_llm_agent"}
	totp := SealedCounts{Table: "user_totp"}

	var failure error
	err := s.Identity.ForEachWorkspace(ctx, func(wctx context.Context, wsID int64) {
		wsBox, berr := s.boxForWorkspace(wctx, wsID)
		if berr != nil && !errors.Is(berr, secretbox.ErrBadKey) && failure == nil {
			failure = fmt.Errorf("boxForWorkspace(%d): %w", wsID, berr)
		}
		rows, err := s.DB.QueryContext(wctx, `SELECT quest_id, step_id, template_id, questline_id, note_id, workspace_scope, key, value FROM secret WHERE workspace_id = ?`, wsID)
		if err != nil {
			failure = fmt.Errorf("select secret(%d): %w", wsID, err)
			return
		}
		for rows.Next() {
			var qid, sid, tid, qlid, nid sql.NullInt64
			var wsScope int
			var key, v string
			if rows.Scan(&qid, &sid, &tid, &qlid, &nid, &wsScope, &key, &v) == nil {
				o := ownerFromCols(qid, sid, tid, qlid, nid, wsScope)
				sec.addWith(v, func(val string) error {
					if _, ok := s.OpenSecretFor(wctx, o, key, val); !ok {
						return secretbox.ErrBadKey
					}
					return nil
				})
			}
		}
		rows.Close()

		rrows, err := s.DB.QueryContext(wctx, `SELECT repository_id, value FROM repository_token WHERE workspace_id = ?`, wsID)
		if err == nil {
			for rrows.Next() {
				var rid int64
				var v string
				if rrows.Scan(&rid, &v) == nil {
					repo.addWith(v, func(val string) error {
						if strings.HasPrefix(val, "v2:") && wsBox != nil {
							_, err := wsBox.OpenAAD(val, RepoTokenAAD(wsID, rid))
							return err
						}
						_, err := s.Box.Open(val)
						return err
					})
				}
			}
			rrows.Close()
		}

		nrows, err := s.DB.QueryContext(wctx, `SELECT id, description FROM note WHERE workspace_id = ? AND is_private <> 0 AND description <> ''`, wsID)
		if err == nil {
			for nrows.Next() {
				var nid int64
				var desc string
				if nrows.Scan(&nid, &desc) == nil {
					privNotes.addWith(desc, func(val string) error {
						if wsBox == nil {
							return secretbox.ErrBadKey
						}
						_, err := wsBox.OpenAAD(val, NotePrivacyAAD(wsID, nid))
						return err
					})
				}
			}
			nrows.Close()
		}
	})
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return nil, failure
	}

	if arows, err := s.valueRead().QueryContext(ctx, `SELECT id, user_id, api_key_enc FROM user_llm_agent WHERE api_key_enc <> ''`); err == nil {
		for arows.Next() {
			var id, uid int64
			var v string
			if arows.Scan(&id, &uid, &v) == nil {
				llm.addWith(v, func(val string) error {
					_, err := s.Box.OpenAAD(val, UserLLMAgentAAD(uid, id))
					return err
				})
			}
		}
		arows.Close()
	}
	if urows, err := s.valueRead().QueryContext(ctx, `SELECT api_key_enc FROM user_llm WHERE api_key_enc <> ''`); err == nil {
		for urows.Next() {
			var v string
			if urows.Scan(&v) == nil {
				llm.addWith(v, func(val string) error {
					_, err := s.Box.Open(val)
					return err
				})
			}
		}
		urows.Close()
	}
	if trows, err := s.valueRead().QueryContext(ctx, `SELECT user_id, secret_enc FROM user_totp WHERE secret_enc <> ''`); err == nil {
		for trows.Next() {
			var uid int64
			var v string
			if trows.Scan(&uid, &v) == nil {
				totp.addWith(v, func(val string) error {
					_, err := s.Box.OpenAAD(val, UserTOTPAAD(uid))
					return err
				})
			}
		}
		trows.Close()
	}

	return []SealedCounts{sec, repo, privNotes, llm, totp}, nil
}
