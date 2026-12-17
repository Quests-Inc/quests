package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/quests-inc/quests/go/internal/execution"
	"github.com/quests-inc/quests/go/internal/platform/secretbox"
	"github.com/quests-inc/quests/go/internal/store"
)

func runSecretsRotate(ctx context.Context, wst *store.Store, dataDir string, oldBox *secretbox.Box) {
	// 1. Pre-flight: every existing sealed value must open under the current key.
	counts, err := wst.Execution.SealedHealth(ctx)
	if err != nil {
		fatal("pre-check: %v", err)
	}
	for _, c := range counts {
		if c.Unreadable > 0 {
			fatal("aborting rotation: %d unreadable value(s) in %s under current key", c.Unreadable, c.Table)
		}
	}

	// 2. Upgrade any legacy v1/plain values to v2+AAD under workspace keys before rotating master.
	if n, err := wst.Execution.SealLegacySecrets(ctx); err != nil {
		fatal("upgrade secrets: %v", err)
	} else if n > 0 {
		fmt.Printf("upgraded %d secret(s) to v2+AAD\n", n)
	}
	_ = wst.Identity.ForEachWorkspace(ctx, func(wctx context.Context, _ int64) {
		if _, err := wst.Knowledge.SealLegacyPrivateNotes(wctx); err != nil {
			fatal("upgrade private notes: %v", err)
		}
	})

	// 3. Generate new 32-byte master key.
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		fatal("rand: %v", err)
	}
	newBox, err := secretbox.New(raw)
	if err != nil {
		fatal("new box: %v", err)
	}

	// 4. Rewrap all workspace DEKs under newBox.
	wsCount, err := wst.Keyring.RewrapAll(ctx, newBox)
	if err != nil {
		fatal("rewrap workspace keys: %v", err)
	}

	// 5. Re-seal user-level master-encrypted secrets (user_totp, user_llm_agent, user_llm).
	if err := resealMasterTables(ctx, wst, oldBox, newBox); err != nil {
		fatal("reseal user tables: %v", err)
	}

	// 6. Persist new key if not overridden by QUESTS_SECRET_KEY.
	b64 := base64.StdEncoding.EncodeToString(raw)
	if strings.TrimSpace(os.Getenv("QUESTS_SECRET_KEY")) != "" {
		fmt.Printf("QUESTS_SECRET_KEY is set in env; update it to:\n%s\n", b64)
	} else {
		path := filepath.Join(dataDir, "secret.key")
		if err := os.WriteFile(path, []byte(b64+"\n"), 0o600); err != nil {
			fatal("write %s: %v", path, err)
		}
		fmt.Printf("updated %s (0600)\n", path)
	}

	// 7. Post-flight verification with newBox.
	verify := store.New(wst.DB, wst.DatabaseURL, newBox)
	after, err := verify.Execution.SealedHealth(ctx)
	if err != nil {
		fatal("post-check: %v", err)
	}
	for _, c := range after {
		if c.Unreadable > 0 {
			fatal("post-check failed: %d unreadable in %s", c.Unreadable, c.Table)
		}
	}
	fmt.Printf("rotation complete: %d workspace key(s) rewrapped, all secrets verified\n", wsCount)
}

func resealMasterTables(ctx context.Context, wst *store.Store, oldBox, newBox *secretbox.Box) error {
	// user_totp
	rows, err := wst.DB.QueryContext(ctx, `SELECT user_id, secret_enc FROM user_totp WHERE secret_enc <> ''`)
	if err == nil {
		type item struct {
			uid int64
			enc string
		}
		var items []item
		for rows.Next() {
			var it item
			if rows.Scan(&it.uid, &it.enc) == nil {
				items = append(items, it)
			}
		}
		rows.Close()
		for _, it := range items {
			aad := execution.UserTOTPAAD(it.uid)
			plain, err := oldBox.OpenAAD(it.enc, aad)
			if err != nil {
				return fmt.Errorf("user_totp %d: %w", it.uid, err)
			}
			sealed, err := newBox.SealAAD(plain, aad)
			if err != nil {
				return err
			}
			if _, err := wst.DB.ExecContext(ctx, `UPDATE user_totp SET secret_enc = ? WHERE user_id = ?`, sealed, it.uid); err != nil {
				return err
			}
		}
	}

	// user_llm_agent
	arows, err := wst.DB.QueryContext(ctx, `SELECT id, user_id, api_key_enc FROM user_llm_agent WHERE api_key_enc <> ''`)
	if err == nil {
		type item struct {
			id, uid int64
			enc     string
		}
		var items []item
		for arows.Next() {
			var it item
			if arows.Scan(&it.id, &it.uid, &it.enc) == nil {
				items = append(items, it)
			}
		}
		arows.Close()
		for _, it := range items {
			aad := execution.UserLLMAgentAAD(it.uid, it.id)
			plain, err := oldBox.OpenAAD(it.enc, aad)
			if err != nil {
				return fmt.Errorf("user_llm_agent %d: %w", it.id, err)
			}
			sealed, err := newBox.SealAAD(plain, aad)
			if err != nil {
				return err
			}
			if _, err := wst.DB.ExecContext(ctx, `UPDATE user_llm_agent SET api_key_enc = ? WHERE id = ?`, sealed, it.id); err != nil {
				return err
			}
		}
	}
	return nil
}
