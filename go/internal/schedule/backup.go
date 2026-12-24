package schedule

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/health"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/store"
)

// dumpDatabase writes the snapshot of the database at url to outPath (pg_dump; tests replace it).
var dumpDatabase = pgDump

// backupSubdir is where local snapshots live, under the data dir — sibling
// to the DB itself, not the OS temp dir, so it survives on the same volume
// that gets backed up/restored as a unit.
const backupSubdir = "backups"

// webdavBackupDir is kept only as the source directory of the live attachments
// tree; backup artifacts themselves are no longer uploaded to WebDAV (same-disk
// duplication). Local copies + the SFTP pair to the PC are the whole set.

// RunBackupLoop periodically snapshots the DB (pg_dump), builds the attachments /
// repositories / data-files archives, uploads the set to the remote PC when
// configured, and prunes old rows. interval<=0 disables it entirely.
func RunBackupLoop(ctx context.Context, st *store.Store, wd *webdav.Client, dataDir string, interval time.Duration, keep int, remote BackupRemote, reg *health.Registry) {
	if interval <= 0 {
		log.Printf("backup: disabled (QUESTS_BACKUP_INTERVAL_HOURS=0)")
		return
	}
	rs := NewSFTPRemote(remote)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := RunBackupOnce(ctx, st, wd, dataDir, keep, rs, reg); err != nil {
			log.Printf("backup: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunBackupOnce flushes pending remote uploads, takes one snapshot + archives,
// uploads, and prunes down to `keep`. Upload failures keep the local copies and
// retry on the next tick. The WebDAV client is only read from (attachments are
// archived out of the live WebDAV tree); backup artifacts never go to WebDAV.
func RunBackupOnce(ctx context.Context, st *store.Store, wd *webdav.Client, dataDir string, keep int, remote RemoteStore, reg *health.Registry) error {
	dir := filepath.Join(dataDir, backupSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		reg.SetProbe("backup", "offline", err.Error())
		return fmt.Errorf("mkdir: %w", err)
	}

	if remote != nil && remote.Configured() {
		flushPendingRemote(ctx, st, dir, remote)
	}

	now := time.Now().UTC()
	filename := fmt.Sprintf("quests-%s-%09d.dump", now.Format("20060102-150405"), now.Nanosecond())
	localPath := filepath.Join(dir, filename)

	if snapErr := dumpDatabase(ctx, st.DatabaseURL, localPath); snapErr != nil {
		reg.SetProbe("backup", "offline", snapErr.Error())
		_, _ = st.InsertBackupLog(ctx, store.BackupInsert{Filename: filename, Error: snapErr.Error()})
		return fmt.Errorf("snapshot: %w", snapErr)
	}

	info, err := os.Stat(localPath)
	if err != nil {
		reg.SetProbe("backup", "offline", err.Error())
		_, _ = st.InsertBackupLog(ctx, store.BackupInsert{Filename: filename, Error: err.Error()})
		return fmt.Errorf("stat snapshot: %w", err)
	}

	attName, attSize := "", int64(0)
	if wd != nil && wd.Configured() {
		attName = localArchiveName(filename, "attachments")
		attPath := filepath.Join(dir, attName)
		var stats archiveStats
		objs, archErr := listAllWebDAVObjects(ctx, st)
		if archErr == nil {
			stats, archErr = buildAttachmentsArchiveVerified(ctx, wd, objs, attPath)
		}
		if archErr != nil {
			log.Printf("backup: attachments archive %s: %v", attName, archErr)
			_ = os.Remove(attPath)
			attName = ""
		} else {
			attSize = stats.Bytes
			reconcileStorage(ctx, wd, objs, stats, reg)
		}
	}

	repoName, repoSize := "", int64(0)
	repoPath := filepath.Join(dir, localArchiveName(filename, "repositories"))
	if sz, archErr := buildDirArchive(filepath.Join(dataDir, "repositories"), repoPath); archErr != nil {
		log.Printf("backup: repositories archive: %v", archErr)
		_ = os.Remove(repoPath)
	} else if sz > 0 {
		repoName, repoSize = filepath.Base(repoPath), sz
	}

	dataName, dataSize := "", int64(0)
	dataPath := filepath.Join(dir, localArchiveName(filename, "data-files"))
	if sz, archErr := buildDataFilesArchive(dataDir, dataPath); archErr != nil {
		log.Printf("backup: data-files archive: %v", archErr)
		_ = os.Remove(dataPath)
	} else if sz > 0 {
		dataName, dataSize = filepath.Base(dataPath), sz
	}

	id, err := st.InsertBackupLog(ctx, store.BackupInsert{
		Filename:              filename,
		SizeBytes:             info.Size(),
		AttachmentsFilename:   attName,
		AttachmentsSizeBytes:  attSize,
		RepositoriesFilename:  repoName,
		RepositoriesSizeBytes: repoSize,
		DataFilesFilename:     dataName,
		DataFilesSizeBytes:    dataSize,
	})
	if err != nil {
		return fmt.Errorf("record backuplog: %w", err)
	}

	remoteOK := false
	if remote != nil && remote.Configured() {
		remoteOK = uploadArtifactsToRemote(ctx, st, remote, id, dir, filename, attName, repoName, dataName)
	}

	detail := fmt.Sprintf("%s (%d bytes, remote=%v, attachments=%d, repositories=%d, data-files=%d)",
		filename, info.Size(), remoteOK, attSize, repoSize, dataSize)
	reg.SetProbe("backup", "ok", detail)

	if err := pruneBackups(ctx, st, remote, dir, keep); err != nil {
		log.Printf("backup: prune: %v", err)
	}
	return nil
}

func uploadArtifactsToRemote(ctx context.Context, st *store.Store, remote RemoteStore, id int64, dir string, names ...string) bool {
	for _, name := range names {
		if name == "" {
			continue
		}
		localPath := filepath.Join(dir, name)
		if _, err := os.Stat(localPath); err != nil {
			log.Printf("backup: remote missing local %s: %v", name, err)
			return false
		}
		if err := remote.Upload(ctx, localPath, name); err != nil {
			log.Printf("backup: remote upload %s: %v", name, err)
			return false
		}
	}
	if err := st.MarkBackupRemoteUploaded(ctx, id); err != nil {
		log.Printf("backup: mark remote uploaded: %v", err)
		return false
	}
	return true
}

// flushPendingRemote retries SFTP for rows that never reached the PC (offline queue).
func flushPendingRemote(ctx context.Context, st *store.Store, dir string, remote RemoteStore) {
	rows, err := st.ListBackupLogs(ctx)
	if err != nil {
		log.Printf("backup: flush list: %v", err)
		return
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.RemoteUploaded || r.Error != "" || r.Filename == "" {
			continue
		}
		if uploadArtifactsToRemote(ctx, st, remote, r.ID, dir, r.Filename, r.AttachmentsFilename, r.RepositoriesFilename, r.DataFilesFilename) {
			log.Printf("backup: flushed pending remote %s", r.Filename)
		}
	}
}

// pruneBackups keeps the `keep` most recent rows and removes the rest: the local
// artifacts and the remote copies (if uploaded), then the row.
func pruneBackups(ctx context.Context, st *store.Store, remote RemoteStore, dir string, keep int) error {
	if keep <= 0 {
		return nil
	}
	rows, err := st.ListBackupLogs(ctx)
	if err != nil {
		return err
	}
	if len(rows) <= keep {
		return nil
	}
	for _, r := range rows[keep:] {
		for _, name := range []string{r.Filename, r.AttachmentsFilename, r.RepositoriesFilename, r.DataFilesFilename} {
			if name == "" {
				continue
			}
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
				log.Printf("backup: prune local %s: %v", name, err)
			}
		}
		if r.RemoteUploaded && remote != nil && remote.Configured() {
			for _, name := range []string{r.Filename, r.AttachmentsFilename, r.RepositoriesFilename, r.DataFilesFilename} {
				if name == "" {
					continue
				}
				if err := remote.Remove(ctx, name); err != nil {
					log.Printf("backup: prune remote %s: %v", name, err)
				}
			}
		}
		if err := st.DeleteBackupLog(ctx, r.ID); err != nil {
			log.Printf("backup: prune backuplog row %d: %v", r.ID, err)
		}
	}
	return nil
}
