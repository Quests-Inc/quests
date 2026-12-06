package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/quests-inc/quests/go/internal/platform/config"
	"github.com/quests-inc/quests/go/internal/platform/health"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/schedule"
	"github.com/quests-inc/quests/go/internal/store"
)

func runBackups(sqlDB *sql.DB, url string) {
	st := store.New(sqlDB, url, nil)
	rows, err := st.ListBackupLogs(context.Background())
	if err != nil {
		fatal("backups: %v", err)
	}
	if len(rows) == 0 {
		fmt.Println("no backups recorded yet")
		return
	}
	for _, r := range rows {
		where := []string{"local"}
		if r.WebdavUploaded {
			where = append(where, "webdav")
		}
		if r.RemoteUploaded {
			where = append(where, "remote")
		}
		line := fmt.Sprintf("%s\t%s\t%d bytes\t%s", r.CreatedAt, r.Filename, r.SizeBytes, strings.Join(where, "+"))
		for _, side := range []struct {
			name string
			size int64
		}{
			{r.AttachmentsFilename, r.AttachmentsSizeBytes},
			{r.RepositoriesFilename, r.RepositoriesSizeBytes},
			{r.DataFilesFilename, r.DataFilesSizeBytes},
		} {
			if side.name != "" {
				line += fmt.Sprintf("\t+ %s (%d bytes)", side.name, side.size)
			}
		}
		if r.Error != "" {
			line += "\tERROR: " + r.Error
		}
		fmt.Println(line)
	}
}

func runBackupNow(cfg config.Config, sqlDB *sql.DB) {
	st := store.New(sqlDB, cfg.DatabaseURL, nil)
	wd := webdav.New(cfg.WebDAVURL, cfg.WebDAVUser, cfg.WebDAVPass)
	remote := schedule.NewSFTPRemote(schedule.BackupRemote{
		Host: cfg.BackupRemoteHost,
		Dir:  cfg.BackupRemoteDir,
		Key:  cfg.BackupRemoteKey,
		Port: cfg.BackupRemotePort,
	})
	reg := health.New()
	if err := schedule.RunBackupOnce(context.Background(), st, wd, cfg.DataDir, cfg.BackupKeep, remote, reg); err != nil {
		fatal("backup: %v", err)
	}
	snap := reg.Snapshot()
	detail := ""
	if p, ok := snap["backup"].(map[string]any); ok {
		if d, ok := p["detail"].(string); ok {
			detail = d
		}
	}
	if detail == "" {
		detail = "ok"
	}
	fmt.Printf("backup-now: %s\n", detail)
	fmt.Printf("  remote configured=%v host=%q dir=%q\n",
		remote.Configured(), cfg.BackupRemoteHost, cfg.BackupRemoteDir)
}
