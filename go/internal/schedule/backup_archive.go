package schedule

import (
	"archive/tar"
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/store"
)

// attachmentsArchiveName derives the sidecar archive name from the DB snapshot
// filename (quests-….dump → quests-…-attachments.tar.zst).
func attachmentsArchiveName(dbFilename string) string {
	base := strings.TrimSuffix(strings.TrimSuffix(dbFilename, ".db"), ".dump")
	if base == dbFilename || base == "" {
		base = dbFilename
	}
	return base + "-attachments.tar.zst"
}

// listAllWebDAVPaths collects attachment paths from every workspace of the live
// database (row-level security shows one workspace at a time).
func listAllWebDAVPaths(ctx context.Context, st *store.Store) ([]string, error) {
	var out []string
	var firstErr error
	seen := map[string]struct{}{}
	err := st.Identity.ForEachWorkspace(ctx, func(wctx context.Context, _ int64) {
		paths, err := listWebDAVPaths(wctx, st.DB)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		for _, p := range paths {
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				out = append(out, p)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return out, firstErr
}

// listWebDAVPaths returns every distinct webdav_path referenced by attachment
// metadata (current rows and revisions) in db.
func listWebDAVPaths(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT webdav_path FROM attachment WHERE webdav_path IS NOT NULL AND webdav_path != ''
		UNION
		SELECT webdav_path FROM attachment_revision WHERE webdav_path IS NOT NULL AND webdav_path != ''
		ORDER BY 1`)
	if err != nil {
		// attachment_revision may be missing on older schemas.
		rows, err = db.QueryContext(ctx, `
			SELECT webdav_path FROM attachment
			WHERE webdav_path IS NOT NULL AND webdav_path != ''
			ORDER BY 1`)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()

	var out []string
	seen := map[string]struct{}{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out, rows.Err()
}

// buildAttachmentsArchive writes a zstd-compressed tar of every WebDAV object
// listed in the DB snapshot. Missing objects (404) are skipped with a log line.
// Returns bytes written (compressed file size).
func buildAttachmentsArchive(ctx context.Context, wd *webdav.Client, paths []string, archivePath string) (int64, error) {

	f, err := os.Create(archivePath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	zw, err := zstd.NewWriter(f)
	if err != nil {
		return 0, err
	}
	tw := tar.NewWriter(zw)

	for _, davPath := range paths {
		if err := ctx.Err(); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, err
		}
		body, err := wd.Get(ctx, davPath)
		if err != nil {
			if err == webdav.ErrNotFound {
				log.Printf("backup: attachments skip missing %s", davPath)
				continue
			}
			_ = tw.Close()
			_ = zw.Close()
			return 0, fmt.Errorf("get %s: %w", davPath, err)
		}
		data, readErr := io.ReadAll(body)
		body.Close()
		if readErr != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, fmt.Errorf("read %s: %w", davPath, readErr)
		}
		name := path.Clean("/" + strings.TrimPrefix(davPath, "/"))
		if name == "/" || name == "." {
			name = path.Base(davPath)
		} else {
			name = strings.TrimPrefix(name, "/")
		}
		hdr := &tar.Header{
			Name:    name,
			Mode:    0o644,
			Size:    int64(len(data)),
			ModTime: time.Now().UTC(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, err
		}
		if _, err := tw.Write(data); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, err
		}
	}

	if err := tw.Close(); err != nil {
		_ = zw.Close()
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// localArchiveName derives a sidecar archive name from the DB snapshot filename
// (quests-….dump → quests-…-<suffix>.tar.zst).
func localArchiveName(dbFilename, suffix string) string {
	base := strings.TrimSuffix(attachmentsArchiveName(dbFilename), "-attachments.tar.zst")
	return base + "-" + suffix + ".tar.zst"
}

// archiveFile is one file to archive: abs on disk, rel inside the archive.
type archiveFile struct{ rel, abs string }

// buildDirArchive writes a zstd-compressed tar of the tree at srcDir; files go
// under their path relative to srcDir. A missing or empty directory archives
// nothing: returns (0, nil) without creating the file. Returns bytes written.
func buildDirArchive(srcDir, archivePath string) (int64, error) {
	var files []archiveFile
	walkErr := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, err := filepath.Rel(srcDir, p)
			if err != nil {
				return nil
			}
			files = append(files, archiveFile{rel: filepath.ToSlash(rel), abs: p})
		}
		return nil
	})
	if walkErr != nil && !os.IsNotExist(walkErr) {
		return 0, walkErr
	}
	return writeArchive(files, archivePath)
}

// dataFilesDirs are the instance-owned icon directories under the data dir.
var dataFilesDirs = []string{"note-icons", "questline-icons", "event-icons", "workspace-icons"}

// buildDataFilesArchive archives the small instance files from the data dir:
// the icon directories and the root *.json / *.jsonl configs (overlay, hooks,
// stt, telegram, limits, …). Deliberately excluded: secret.key and
// backup_ssh_key (secrets, restored by hand), quests.db* (the dump covers
// them), repositories/ (its own archive), backups/ and caches (hf-cache).
func buildDataFilesArchive(dataDir, archivePath string) (int64, error) {
	var files []archiveFile
	for _, d := range dataFilesDirs {
		dir := filepath.Join(dataDir, d)
		walkErr := filepath.WalkDir(dir, func(p string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil // missing icons dir is fine
			}
			if entry.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(dataDir, p)
			if err != nil {
				return nil
			}
			files = append(files, archiveFile{rel: filepath.ToSlash(rel), abs: p})
			return nil
		})
		if walkErr != nil && !os.IsNotExist(walkErr) {
			return 0, walkErr
		}
	}
	globs, _ := filepath.Glob(filepath.Join(dataDir, "*.json"))
	jsonl, _ := filepath.Glob(filepath.Join(dataDir, "*.jsonl"))
	for _, src := range append(globs, jsonl...) {
		files = append(files, archiveFile{rel: filepath.Base(src), abs: src})
	}
	return writeArchive(files, archivePath)
}

// writeArchive writes the files as a zstd-compressed tar; empty list creates
// nothing and returns (0, nil). Returns the compressed size in bytes.
func writeArchive(files []archiveFile, archivePath string) (int64, error) {
	if len(files) == 0 {
		return 0, nil
	}

	f, err := os.Create(archivePath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	zw, err := zstd.NewWriter(f)
	if err != nil {
		return 0, err
	}
	tw := tar.NewWriter(zw)

	for _, file := range files {
		info, err := os.Stat(file.abs)
		if err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, err
		}
		hdr.Name = file.rel
		hdr.ModTime = time.Now().UTC()
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, err
		}
		src, err := os.Open(file.abs)
		if err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, err
		}
		_, err = io.Copy(tw, src)
		src.Close()
		if err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return 0, err
		}
	}

	if err := tw.Close(); err != nil {
		_ = zw.Close()
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
