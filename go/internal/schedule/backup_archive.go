package schedule

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/store"
)

type backupObject struct {
	Path   string
	SHA256 string
}

type archiveStats struct {
	Bytes      int64
	Missing    int
	Mismatches int
	Manifest   []string
}

// attachmentsArchiveName derives the sidecar archive name from the DB snapshot
// filename (quests-….dump → quests-…-attachments.tar.zst).
func attachmentsArchiveName(dbFilename string) string {
	base := strings.TrimSuffix(strings.TrimSuffix(dbFilename, ".db"), ".dump")
	if base == dbFilename || base == "" {
		base = dbFilename
	}
	return base + "-attachments.tar.zst"
}

// listAllWebDAVObjects collects attachment paths and expected SHA-256 hashes
// from every workspace of the live database (row-level security shows one workspace at a time).
func listAllWebDAVObjects(ctx context.Context, st *store.Store) ([]backupObject, error) {
	var out []backupObject
	var firstErr error
	seen := map[string]int{}
	err := st.Identity.ForEachWorkspace(ctx, func(wctx context.Context, _ int64) {
		objs, err := listWebDAVObjects(wctx, st.DB)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		for _, o := range objs {
			if idx, ok := seen[o.Path]; ok {
				if out[idx].SHA256 == "" && o.SHA256 != "" {
					out[idx].SHA256 = o.SHA256
				}
				continue
			}
			seen[o.Path] = len(out)
			out = append(out, o)
		}
	})
	if err != nil {
		return nil, err
	}
	return out, firstErr
}

func listWebDAVObjects(ctx context.Context, db *sql.DB) ([]backupObject, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT webdav_path, sha256 FROM attachment_revision WHERE webdav_path IS NOT NULL AND webdav_path != ''
		UNION ALL
		SELECT webdav_path, '' AS sha256 FROM attachment WHERE webdav_path IS NOT NULL AND webdav_path != ''
		ORDER BY 1`)
	if err != nil {
		// Older schemas may lack sha256 or attachment_revision.
		paths, pErr := listWebDAVPaths(ctx, db)
		if pErr != nil {
			return nil, pErr
		}
		out := make([]backupObject, len(paths))
		for i, p := range paths {
			out[i] = backupObject{Path: p}
		}
		return out, nil
	}
	defer rows.Close()

	var out []backupObject
	seen := map[string]int{}
	for rows.Next() {
		var p, sum string
		if err := rows.Scan(&p, &sum); err != nil {
			return nil, err
		}
		p = strings.TrimSpace(p)
		sum = strings.TrimSpace(sum)
		if p == "" {
			continue
		}
		if idx, ok := seen[p]; ok {
			if out[idx].SHA256 == "" && sum != "" {
				out[idx].SHA256 = sum
			}
			continue
		}
		seen[p] = len(out)
		out = append(out, backupObject{Path: p, SHA256: sum})
	}
	return out, rows.Err()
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

// buildAttachmentsArchiveVerified streams each WebDAV object into the tar.zst
// without loading whole files into RAM, verifies SHA-256 against expected DB
// hashes when present, and appends a sha256sums.txt manifest.
func buildAttachmentsArchiveVerified(ctx context.Context, wd *webdav.Client, objs []backupObject, archivePath string) (archiveStats, error) {
	var stats archiveStats
	f, err := os.Create(archivePath)
	if err != nil {
		return stats, err
	}
	defer f.Close()

	zw, err := zstd.NewWriter(f)
	if err != nil {
		return stats, err
	}
	tw := tar.NewWriter(zw)

	for _, o := range objs {
		davPath := o.Path
		if err := ctx.Err(); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return stats, err
		}
		obj, err := wd.Open(ctx, davPath, "", "")
		if err != nil {
			if err == webdav.ErrNotFound {
				stats.Missing++
				log.Printf("backup: attachments skip missing %s", davPath)
				continue
			}
			_ = tw.Close()
			_ = zw.Close()
			return stats, fmt.Errorf("get %s: %w", davPath, err)
		}
		name := path.Clean("/" + strings.TrimPrefix(davPath, "/"))
		if name == "/" || name == "." {
			name = path.Base(davPath)
		} else {
			name = strings.TrimPrefix(name, "/")
		}

		hasher := sha256.New()
		size, _ := strconv.ParseInt(strings.TrimSpace(obj.Length), 10, 64)
		if size > 0 {
			hdr := &tar.Header{
				Name:    name,
				Mode:    0o644,
				Size:    size,
				ModTime: time.Now().UTC(),
			}
			if err := tw.WriteHeader(hdr); err != nil {
				obj.Body.Close()
				_ = tw.Close()
				_ = zw.Close()
				return stats, err
			}
			_, copyErr := io.Copy(tw, io.TeeReader(obj.Body, hasher))
			obj.Body.Close()
			if copyErr != nil {
				_ = tw.Close()
				_ = zw.Close()
				return stats, fmt.Errorf("stream %s: %w", davPath, copyErr)
			}
		} else {
			// Unknown Content-Length: buffer to a temp file so we never hold the whole file in RAM.
			tmp, terr := os.CreateTemp("", "quests-backup-item-*")
			if terr != nil {
				obj.Body.Close()
				_ = tw.Close()
				_ = zw.Close()
				return stats, terr
			}
			tmpPath := tmp.Name()
			written, copyErr := io.Copy(io.MultiWriter(tmp, hasher), obj.Body)
			obj.Body.Close()
			if copyErr != nil {
				_ = tmp.Close()
				_ = os.Remove(tmpPath)
				_ = tw.Close()
				_ = zw.Close()
				return stats, fmt.Errorf("read %s: %w", davPath, copyErr)
			}
			if _, serr := tmp.Seek(0, io.SeekStart); serr != nil {
				_ = tmp.Close()
				_ = os.Remove(tmpPath)
				_ = tw.Close()
				_ = zw.Close()
				return stats, serr
			}
			hdr := &tar.Header{
				Name:    name,
				Mode:    0o644,
				Size:    written,
				ModTime: time.Now().UTC(),
			}
			if err := tw.WriteHeader(hdr); err != nil {
				_ = tmp.Close()
				_ = os.Remove(tmpPath)
				_ = tw.Close()
				_ = zw.Close()
				return stats, err
			}
			_, copyErr = io.Copy(tw, tmp)
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
			if copyErr != nil {
				_ = tw.Close()
				_ = zw.Close()
				return stats, copyErr
			}
		}

		got := hex.EncodeToString(hasher.Sum(nil))
		if o.SHA256 != "" && !strings.EqualFold(got, o.SHA256) {
			stats.Mismatches++
			log.Printf("backup: sha256 mismatch for %s: expected=%s got=%s", davPath, o.SHA256, got)
		}
		stats.Manifest = append(stats.Manifest, got+"  "+name)
	}

	if len(stats.Manifest) > 0 {
		manifestBytes := []byte(strings.Join(stats.Manifest, "\n") + "\n")
		hdr := &tar.Header{
			Name:    "sha256sums.txt",
			Mode:    0o644,
			Size:    int64(len(manifestBytes)),
			ModTime: time.Now().UTC(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return stats, err
		}
		if _, err := tw.Write(manifestBytes); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return stats, err
		}
	}

	if err := tw.Close(); err != nil {
		_ = zw.Close()
		return stats, err
	}
	if err := zw.Close(); err != nil {
		return stats, err
	}
	if err := f.Close(); err != nil {
		return stats, err
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		return stats, err
	}
	stats.Bytes = info.Size()
	return stats, nil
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
