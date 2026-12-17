package knowledge

import (
	"context"
	"fmt"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/secretbox"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// NotePrivacyAAD binds a sealed private note body to its workspace and note ID.
func NotePrivacyAAD(workspaceID, noteID int64) []byte {
	return []byte(fmt.Sprintf("note:%d:%d", workspaceID, noteID))
}

func (s *Store) sealPrivateDescription(ctx context.Context, noteID int64, plain string) (string, error) {
	if plain == "" || s.Keyring == nil || s.Keyring.Master() == nil {
		return plain, nil
	}
	wsID := wsctx.From(ctx)
	box, err := s.Keyring.BoxFor(ctx, wsID)
	if err != nil {
		return "", err
	}
	if box == nil {
		return plain, nil
	}
	return box.SealAAD(plain, NotePrivacyAAD(wsID, noteID))
}

func (s *Store) openPrivateNote(ctx context.Context, n *Note) {
	if n == nil || !n.IsPrivate || n.Description == "" || s.Keyring == nil || s.Keyring.Master() == nil {
		return
	}
	if !secretbox.IsSealed(n.Description) {
		return
	}
	wsID := wsctx.From(ctx)
	if strings.HasPrefix(n.Description, "v2:") {
		box, err := s.Keyring.BoxFor(ctx, wsID)
		if err != nil || box == nil {
			n.Description = ""
			return
		}
		plain, err := box.OpenAAD(n.Description, NotePrivacyAAD(wsID, n.ID))
		if err != nil {
			n.Description = ""
			return
		}
		n.Description = plain
		return
	}
	plain, err := s.Keyring.Master().Open(n.Description)
	if err != nil {
		n.Description = ""
		return
	}
	n.Description = plain
}

// SealLegacyPrivateNotes encrypts any unsealed (or v1-sealed) private note bodies
// in the context's workspace under the workspace key and note AAD.
func (s *Store) SealLegacyPrivateNotes(ctx context.Context) (int, error) {
	if s.Keyring == nil || s.Keyring.Master() == nil {
		return 0, nil
	}
	wsID := wsctx.From(ctx)
	box, err := s.Keyring.BoxFor(ctx, wsID)
	if err != nil || box == nil {
		return 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, description FROM note WHERE workspace_id = ? AND is_private <> 0 AND description <> ''`, wsID)
	if err != nil {
		return 0, err
	}
	type item struct {
		id    int64
		plain string
	}
	var todo []item
	for rows.Next() {
		var id int64
		var desc string
		if err := rows.Scan(&id, &desc); err != nil {
			rows.Close()
			return 0, err
		}
		aad := NotePrivacyAAD(wsID, id)
		if box.IsCurrentAAD(desc, aad) {
			continue
		}
		plain := desc
		if secretbox.IsSealed(desc) {
			var oerr error
			if strings.HasPrefix(desc, "v2:") {
				plain, oerr = box.OpenAAD(desc, aad)
			} else {
				plain, oerr = s.Keyring.Master().Open(desc)
			}
			if oerr != nil {
				continue
			}
		}
		todo = append(todo, item{id: id, plain: plain})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	total := 0
	for _, it := range todo {
		sealed, err := box.SealAAD(it.plain, NotePrivacyAAD(wsID, it.id))
		if err != nil {
			return total, err
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE note SET description = ? WHERE id = ?`, sealed, it.id); err != nil {
			return total, err
		}
		total++
	}
	return total, nil
}

func (s *Store) sealNewPrivateNote(ctx context.Context, id int64, plain string) error {
	sealed, err := s.sealPrivateDescription(ctx, id, plain)
	if err != nil || sealed == plain {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE note SET description = ? WHERE id = ?`, sealed, id)
	return err
}
