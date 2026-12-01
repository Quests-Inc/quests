package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// Secret owners. A secret is attached to exactly one of these; values are
// resolved from the most specific owner to the most general one:
//
//	step > quest > template > questline > workspace
//
// i.e. a command sees its own secrets, then those of its quest, of the template
// that emitted the quest, and of the questline the quest sits in. Values are
// sealed at rest and never returned by a read endpoint or tool.
const (
	SecretOwnerQuestline = "questline"
	SecretOwnerTemplate  = "template"
	SecretOwnerQuest     = "quest"
	SecretOwnerStep      = "step"
	// Notes inherit their parents' secrets, then the workspace's.
	SecretOwnerNote = "note"
	// The workspace itself: the root of the chain. Its secrets are inherited down to everything inside it (ADR-0003).
	SecretOwnerWorkspace = "workspace"
)

// SecretOwner identifies what a secret is attached to.
type SecretOwner struct {
	Kind string
	ID   int64
}

// SecretRef is a secret name with the owner it comes from.
type SecretRef struct {
	Key   string
	Owner SecretOwner
}

var errBadSecretOwner = errors.New("unknown secret owner kind")

func (o SecretOwner) column() (string, error) {
	switch o.Kind {
	case SecretOwnerQuestline:
		return "questline_id", nil
	case SecretOwnerTemplate:
		return "template_id", nil
	case SecretOwnerQuest:
		return "quest_id", nil
	case SecretOwnerStep:
		return "step_id", nil
	case SecretOwnerNote:
		return "note_id", nil
	case SecretOwnerWorkspace:
		return "workspace_scope", nil
	}
	return "", fmt.Errorf("%w: %q", errBadSecretOwner, o.Kind)
}

// match is the condition selecting the owner's rows, with its arguments. The workspace's rows are the ones flagged
// workspace_scope (workspace_id is already pinned by row-level security).
func (o SecretOwner) match() (string, []any, error) {
	col, err := o.column()
	if err != nil {
		return "", nil, err
	}
	if o.Kind == SecretOwnerWorkspace {
		return col + " = 1", nil, nil
	}
	return col + " = ?", []any{o.ID}, nil
}

// workspaceOwner is the owner for the workspace the context works in.
func workspaceOwner(ctx context.Context) SecretOwner {
	return SecretOwner{SecretOwnerWorkspace, wsctx.From(ctx)}
}

// WorkspaceSecretOwner is the owner of the workspace-wide secrets of the context's workspace.
func WorkspaceSecretOwner(ctx context.Context) SecretOwner { return workspaceOwner(ctx) }

// SecretOwnerExists reports whether the owning row exists.
func (s *Store) SecretOwnerExists(ctx context.Context, o SecretOwner) (bool, error) {
	var table string
	switch o.Kind {
	case SecretOwnerQuestline:
		table = "questline"
	case SecretOwnerTemplate:
		table = "questtemplate"
	case SecretOwnerQuest:
		table = "quest"
	case SecretOwnerStep:
		table = "queststep"
	case SecretOwnerNote:
		table = "note"
	case SecretOwnerWorkspace:
		return true, nil // the workspace the request works in always exists
	default:
		return false, fmt.Errorf("%w: %q", errBadSecretOwner, o.Kind)
	}
	var one int
	err := s.valueRead().QueryRowContext(ctx, "SELECT 1 FROM "+table+" WHERE id = ?", o.ID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// sealedPrefix marks a value sealed by secretbox. Rows from before sealing hold the bare value.
const sealedPrefix = "v1:"

func (s *Store) SealSecret(v string) (string, error) {
	if s.Box == nil {
		return v, nil
	}
	return s.Box.Seal(v)
}

// openSecret returns the plain value of a stored one; ok=false means it cannot be opened
// (sealed under another key), and the secret is left out rather than handed over as ciphertext.
func (s *Store) OpenSecret(stored string) (string, bool) {
	if s.Box == nil || !strings.HasPrefix(stored, sealedPrefix) {
		return stored, true // not sealed: a legacy plain row (sealed at the next start)
	}
	plain, err := s.Box.Open(stored)
	if err != nil {
		return "", false
	}
	return plain, true
}

// SealLegacySecrets seals values stored in the clear, in every workspace. It runs at start;
// a value that merely looks sealed but cannot be opened is a plain value that begins with "v1:".
func (s *Store) SealLegacySecrets(ctx context.Context) (int, error) {
	if s.Box == nil {
		return 0, nil
	}
	total := 0
	var failure error
	err := s.Identity.ForEachWorkspace(ctx, func(wctx context.Context, _ int64) {
		rows, err := s.DB.QueryContext(wctx, `SELECT id, value FROM secret`)
		if err != nil {
			failure = err
			return
		}
		type row struct {
			id int64
			v  string
		}
		var todo []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.v); err != nil {
				failure = err
				break
			}
			if strings.HasPrefix(r.v, sealedPrefix) {
				if _, err := s.Box.Open(r.v); err == nil {
					continue
				}
			}
			todo = append(todo, r)
		}
		rows.Close()
		for _, r := range todo {
			sealed, err := s.Box.Seal(r.v)
			if err == nil {
				_, err = s.DB.ExecContext(wctx, `UPDATE secret SET value = ? WHERE id = ?`, sealed, r.id)
			}
			if err != nil {
				failure = err
				return
			}
			total++
		}
	})
	if err != nil {
		return total, err
	}
	return total, failure
}

// SetSecret upserts one secret value for an owner.
func (s *Store) SetSecret(ctx context.Context, o SecretOwner, key, value string) error {
	value, err := s.SealSecret(value)
	if err != nil {
		return err
	}
	col, err := o.column()
	if err != nil {
		return err
	}
	now := timeutil.ToDBUTC(timeutil.NowUTC())
	owner, args := "?", []any{o.ID}
	conflict := fmt.Sprintf("%[1]s, key) WHERE %[1]s IS NOT NULL", col)
	if o.Kind == SecretOwnerWorkspace {
		owner, args = "1", nil
		conflict = "workspace_id, key) WHERE workspace_scope = 1"
	}
	_, err = s.DB.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO secret (%[1]s, key, value, created_at, updated_at)
		VALUES (%[3]s, ?, ?, ?, ?)
		ON CONFLICT(%[2]s
		DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, col, conflict, owner),
		append(args, key, value, now, now)...)
	return err
}

// ListSecretKeys returns the names set directly on the owner — never values.
func (s *Store) ListSecretKeys(ctx context.Context, o SecretOwner) ([]string, error) {
	cond, args, err := o.match()
	if err != nil {
		return nil, err
	}
	rows, err := s.valueRead().QueryContext(ctx, `SELECT key FROM secret WHERE `+cond+` ORDER BY key`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// DeleteSecret removes one key; a missing key is not an error.
func (s *Store) DeleteSecret(ctx context.Context, o SecretOwner, key string) error {
	cond, args, err := o.match()
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM secret WHERE `+cond+` AND key = ?`, append(args, key)...)
	return err
}

// secretChain returns the owners whose secrets apply to o, least specific
// first (so a later owner overrides an earlier one).
func (s *Store) secretChain(ctx context.Context, o SecretOwner) ([]SecretOwner, error) {
	if o.Kind == SecretOwnerWorkspace {
		return []SecretOwner{o}, nil
	}
	below, err := s.secretChainBelow(ctx, o)
	if err != nil {
		return nil, err
	}
	// The workspace is the root: everything in it inherits its secrets, notes included.
	return append([]SecretOwner{workspaceOwner(ctx)}, below...), nil
}

// secretChainBelow is the chain under the workspace, least specific first.
func (s *Store) secretChainBelow(ctx context.Context, o SecretOwner) ([]SecretOwner, error) {
	var questlineID, templateID, questID sql.NullInt64
	switch o.Kind {
	case SecretOwnerNote:
		links, err := s.noteValueLinks(ctx, o.ID)
		if err != nil {
			return nil, err
		}
		chain := make([]SecretOwner, 0, len(links)-1)
		for i := len(links) - 2; i >= 0; i-- {
			chain = append(chain, links[i].Owner)
		}
		return chain, nil
	case SecretOwnerQuestline:
		return []SecretOwner{o}, nil
	case SecretOwnerTemplate:
		err := s.valueRead().QueryRowContext(ctx, `SELECT questline_id FROM questtemplate WHERE id = ?`, o.ID).Scan(&questlineID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	case SecretOwnerQuest, SecretOwnerStep:
		qid := o.ID
		if o.Kind == SecretOwnerStep {
			err := s.valueRead().QueryRowContext(ctx, `SELECT quest_id FROM queststep WHERE id = ?`, o.ID).Scan(&questID)
			if errors.Is(err, sql.ErrNoRows) {
				return []SecretOwner{o}, nil
			}
			if err != nil {
				return nil, err
			}
			qid = questID.Int64
		}
		err := s.valueRead().QueryRowContext(ctx, `SELECT questline_id, template_id FROM quest WHERE id = ?`, qid).Scan(&questlineID, &templateID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if o.Kind == SecretOwnerStep {
			questID = sql.NullInt64{Int64: qid, Valid: true}
		}
	default:
		return nil, fmt.Errorf("%w: %q", errBadSecretOwner, o.Kind)
	}

	var chain []SecretOwner
	if questlineID.Valid {
		chain = append(chain, SecretOwner{SecretOwnerQuestline, questlineID.Int64})
	}
	if o.Kind != SecretOwnerTemplate && templateID.Valid {
		chain = append(chain, SecretOwner{SecretOwnerTemplate, templateID.Int64})
	}
	switch o.Kind {
	case SecretOwnerStep:
		chain = append(chain, SecretOwner{SecretOwnerQuest, questID.Int64})
	}
	chain = append(chain, o)
	return chain, nil
}

func (s *Store) secretValues(ctx context.Context, o SecretOwner) (map[string]string, error) {
	cond, args, err := o.match()
	if err != nil {
		return nil, err
	}
	rows, err := s.valueRead().QueryContext(ctx, `SELECT key, value FROM secret WHERE `+cond, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		if plain, ok := s.OpenSecret(v); ok {
			out[k] = plain
		}
	}
	return out, rows.Err()
}

// ResolveSecrets returns the effective secrets for an owner — its own plus
// everything inherited — keyed by name. Callers inject these into a command's
// environment and mask them in whatever the command prints; nothing else may
// read values.
func (s *Store) ResolveSecrets(ctx context.Context, o SecretOwner) (map[string]string, error) {
	chain, err := s.secretChain(ctx, o)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, owner := range chain {
		vals, err := s.secretValues(ctx, owner)
		if err != nil {
			return nil, err
		}
		for k, v := range vals {
			if ReservedSecretName(k) {
				continue // rows that predate the rule (or came from an import) are never exported to a process
			}
			out[k] = v
		}
	}
	return out, nil
}

// ListEffectiveSecretKeys returns the names that apply to an owner, each with
// the owner it effectively comes from (the most specific one) — never values.
func (s *Store) ListEffectiveSecretKeys(ctx context.Context, o SecretOwner) ([]SecretRef, error) {
	return s.ListVisibleSecretKeys(ctx, o, false)
}

// ListVisibleSecretKeys filters private note ancestors for MCP, just like variables.
func (s *Store) ListVisibleSecretKeys(ctx context.Context, o SecretOwner, skipPrivate bool) ([]SecretRef, error) {
	links, err := s.valueLinks(ctx, o)
	if err != nil {
		return nil, err
	}
	src := map[string]SecretOwner{}
	for i := len(links) - 1; i >= 0; i-- {
		if skipPrivate && links[i].Private {
			continue
		}
		owner := links[i].Owner
		keys, err := s.ListSecretKeys(ctx, owner)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			src[k] = owner
		}
	}
	out := make([]SecretRef, 0, len(src))
	for k, owner := range src {
		out = append(out, SecretRef{Key: k, Owner: owner})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// MaskSecrets replaces every secret value in s with "***", so a command that
// echoes a credential can't leak it into a log, a step description or a trace.
// Values shorter than 4 characters are left alone (too likely to be ordinary
// text). Encoding tricks (base64, splitting) are not caught.
func MaskSecrets(s string, secrets map[string]string) string {
	for _, v := range secrets {
		if len(strings.TrimSpace(v)) >= 4 {
			s = strings.ReplaceAll(s, v, "***")
		}
	}
	return s
}

// --- template-specific wrappers (the original API) ---

func (s *Store) SetTemplateSecret(ctx context.Context, templateID int64, name, value string) error {
	return s.SetSecret(ctx, SecretOwner{SecretOwnerTemplate, templateID}, name, value)
}

func (s *Store) ListTemplateSecretKeys(ctx context.Context, templateID int64) ([]string, error) {
	return s.ListSecretKeys(ctx, SecretOwner{SecretOwnerTemplate, templateID})
}

func (s *Store) DeleteTemplateSecret(ctx context.Context, templateID int64, name string) error {
	return s.DeleteSecret(ctx, SecretOwner{SecretOwnerTemplate, templateID}, name)
}

// ResolveTemplateSecrets is what an emit_pool_command sees: the template's own
// secrets plus those of its questline.
func (s *Store) ResolveTemplateSecrets(ctx context.Context, templateID int64) (map[string]string, error) {
	return s.ResolveSecrets(ctx, SecretOwner{SecretOwnerTemplate, templateID})
}

// CopyTemplateSecretsToLiveQuests keeps the check commands of quests a template
// emitted working after the template is deleted: quest.template_id is nulled,
// so the inherited secrets are copied onto the quests that are still open and
// have an auto-check. Called inside DeleteTemplate's transaction.
func CopyTemplateSecretsToLiveQuests(ctx context.Context, tx *sql.Tx, templateID int64) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO secret (quest_id, key, value, created_at, updated_at)
		SELECT q.id, s.key, s.value, s.created_at, s.updated_at
		FROM quest q JOIN secret s ON s.template_id = ?
		WHERE q.template_id = ? AND q.status IN ('active', 'frozen', 'expired')
		  AND EXISTS (
		    SELECT 1 FROM queststep st
		    WHERE st.quest_id = q.id AND st.check_command IS NOT NULL AND TRIM(st.check_command) != '')
		ON CONFLICT DO NOTHING`,
		templateID, templateID)
	return err
}

// ReservedSecretName reports names that change how a process starts rather than carry a
// credential. Secrets become environment variables of commands (on the server or a
// runner), so e.g. PATH, LD_PRELOAD or BASH_ENV would let whoever can set a secret
// bend a command someone else wrote.
func ReservedSecretName(key string) bool {
	k := strings.ToUpper(key)
	for _, prefix := range []string{"LD_", "DYLD_", "QUESTS_", "PYTHON", "NODE_", "BASH_", "GIT_", "SSH_", "XDG_", "LC_"} {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	switch k {
	case "PATH", "HOME", "SHELL", "IFS", "ENV", "SHELLOPTS", "BASHOPTS", "PS1", "PS2", "PS4", "PROMPT_COMMAND",
		"CDPATH", "GLOBIGNORE", "LANG", "TMPDIR", "USER", "LOGNAME", "PWD", "OLDPWD", "TERM", "EDITOR", "VISUAL",
		"PAGER", "BROWSER", "PERL5OPT", "PERL5LIB", "RUBYOPT", "RUBYLIB", "JAVA_TOOL_OPTIONS", "_JAVA_OPTIONS", "CLASSPATH":
		return true
	}
	return false
}

// SealedCounts says how many stored values of one table the current key opens.
type SealedCounts struct {
	Table      string `json:"table"`
	Total      int    `json:"total"`
	Readable   int    `json:"readable"`
	Unreadable int    `json:"unreadable"`
	Plain      int    `json:"plain"` // not sealed yet (secret values written before sealing existed)
}

func (c *SealedCounts) add(s *Store, v string) {
	if v == "" {
		return
	}
	c.Total++
	switch {
	case !strings.HasPrefix(v, sealedPrefix):
		c.Plain++
	default:
		if _, err := s.Box.Open(v); err != nil {
			c.Unreadable++
		} else {
			c.Readable++
		}
	}
}

// SealedHealth checks every sealed value in the database against the current key: secrets,
// users' LLM keys (the current agents and the pre-migration user_llm row), second-factor secrets. Unreadable > 0 means the key is not the one that sealed them.
func (s *Store) SealedHealth(ctx context.Context) ([]SealedCounts, error) {
	if s.Box == nil {
		return nil, nil
	}
	sec, llm, totp := SealedCounts{Table: "secret"}, SealedCounts{Table: "user_llm_agent"}, SealedCounts{Table: "user_totp"}
	var failure error
	err := s.Identity.ForEachWorkspace(ctx, func(wctx context.Context, _ int64) {
		rows, err := s.DB.QueryContext(wctx, `SELECT value FROM secret`)
		if err != nil {
			failure = err
			return
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err == nil {
				sec.add(s, v)
			}
		}
		rows.Close()
	})
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return nil, failure
	}
	out := []SealedCounts{sec}
	for _, q := range []struct {
		c   *SealedCounts
		sql string
	}{{&llm, `SELECT api_key_enc FROM user_llm_agent WHERE api_key_enc <> ''
		UNION ALL SELECT api_key_enc FROM user_llm WHERE api_key_enc <> ''`}, {&totp, `SELECT secret_enc FROM user_totp`}} {
		rows, err := s.valueRead().QueryContext(ctx, q.sql)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err == nil {
				q.c.add(s, v)
			}
		}
		rows.Close()
	}
	out = append(out, llm, totp)

	return out, nil
}
