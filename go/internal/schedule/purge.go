package schedule

import (
	"context"
	"github.com/quests-inc/quests/go/internal/repository"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
	"github.com/quests-inc/quests/go/internal/store"
)

// RunWorkspacePurgeLoop removes workspaces whose deletion grace period is over:
// their attachment files on WebDAV first, then the database rows (every table's
// workspace_id cascades). Hourly.
func RunWorkspacePurgeLoop(ctx context.Context, st *store.Store, wd *webdav.Client, dataDir string) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		PurgeDueWorkspaces(ctx, st, wd, dataDir)
		PurgeOldSubDailyRolls(ctx, st)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// PurgeDueWorkspaces purges every workspace past its grace period.
func PurgeDueWorkspaces(ctx context.Context, st *store.Store, wd *webdav.Client, dataDir string) {
	ids, err := st.Identity.DueForPurge(ctx)
	if err != nil {
		log.Printf("purge: list: %v", err)
		return
	}
	for _, id := range ids {
		wctx := wsctx.With(ctx, id)
		if wd != nil && wd.Configured() {
			paths, err := listWebDAVPaths(wctx, st.DB)
			if err != nil {
				log.Printf("purge: workspace %d attachments: %v", id, err)
				continue
			}
			failed := false
			for _, p := range paths {
				if err := wd.Delete(ctx, p); err != nil && err != webdav.ErrNotFound {
					log.Printf("purge: workspace %d delete %s: %v", id, p, err)
					failed = true
				}
			}
			if failed {
				continue // retry next hour rather than orphan files
			}
		}
		if dataDir != "" {
			lock := repository.WorkspaceLock(dataDir, id)
			lock.Lock()
			err := os.RemoveAll(filepath.Join(dataDir, "repositories", strconv.FormatInt(id, 10)))
			if err == nil {
				// The icon files carry a random suffix, so remove by exact prefixes
				// ("<id>.*" and "<id>-*"): "<id>" alone would catch id 51 when purging 5.
				prefix := strconv.FormatInt(id, 10)
				matches, _ := filepath.Glob(filepath.Join(dataDir, "workspace-icons", prefix+".*"))
				more, _ := filepath.Glob(filepath.Join(dataDir, "workspace-icons", prefix+"-*"))
				for _, p := range append(matches, more...) {
					err = os.Remove(p)
					if err != nil {
						break
					}
				}
			}
			lock.Unlock()
			if err != nil {
				log.Printf("purge: workspace %d repositories: %v", id, err)
				continue
			}
		}
		if err := st.Identity.PurgeWorkspace(ctx, id); err != nil {
			log.Printf("purge: workspace %d: %v", id, err)
			continue
		}
		log.Printf("purge: workspace %d removed", id)
	}
}

// PurgeOldSubDailyRolls removes empty (miss) emit rolls older than 24h from
// sub-daily (HOURLY/MINUTELY) templates so frequent polls don't bloat the table.
func PurgeOldSubDailyRolls(ctx context.Context, st *store.Store) {
	cutoff := timeutil.ToDBUTC(timeutil.NowUTC().Add(-24 * time.Hour))
	if _, err := st.DB.ExecContext(ctx, `
		DELETE FROM templateemitroll
		WHERE outcome = 'miss'
		  AND period_key LIKE '%T%'
		  AND created_at < ?`, cutoff); err != nil {
		log.Printf("purge: sub-daily rolls: %v", err)
	}
}
