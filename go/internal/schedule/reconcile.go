package schedule

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/health"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
)

// reconcileReport summarizes a DB ↔ WebDAV consistency check run alongside backups.
type reconcileReport struct {
	Orphans    int
	Missing    int
	Mismatches int
	ListErr    string
}

func reconcileStorage(ctx context.Context, wd *webdav.Client, expected []backupObject, stats archiveStats, reg *health.Registry) reconcileReport {
	rep := reconcileReport{
		Missing:    stats.Missing,
		Mismatches: stats.Mismatches,
	}
	if wd == nil || !wd.Configured() {
		return rep
	}
	dbSet := make(map[string]struct{}, len(expected))
	for _, o := range expected {
		p := strings.Trim(strings.TrimPrefix(o.Path, "/"), "/")
		if p != "" {
			dbSet[p] = struct{}{}
		}
	}
	davFiles, err := wd.ListFiles(ctx, "attachments")
	if err != nil {
		rep.ListErr = err.Error()
		log.Printf("reconcile: list webdav attachments: %v", err)
	} else {
		for _, f := range davFiles {
			rel := strings.Trim(strings.TrimPrefix(f, "/"), "/")
			if _, ok := dbSet[rel]; !ok {
				rep.Orphans++
			}
		}
	}
	if reg != nil {
		switch {
		case rep.Missing > 0 || rep.Mismatches > 0 || rep.Orphans > 0 || rep.ListErr != "":
			var parts []string
			if rep.Orphans > 0 {
				parts = append(parts, fmt.Sprintf("сирот: %d", rep.Orphans))
			}
			if rep.Missing > 0 {
				parts = append(parts, fmt.Sprintf("нет на DAV: %d", rep.Missing))
			}
			if rep.Mismatches > 0 {
				parts = append(parts, fmt.Sprintf("битых sha256: %d", rep.Mismatches))
			}
			if rep.ListErr != "" {
				parts = append(parts, "ошибка сверки DAV")
			}
			reg.SetProbe("storage", "warn", strings.Join(parts, ", "))
		default:
			reg.SetProbe("storage", "ok", fmt.Sprintf("сверка ok (%d файлов)", len(dbSet)))
		}
	}
	return rep
}
