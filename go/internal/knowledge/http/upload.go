package knowledgehttp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"

	"github.com/quests-inc/quests/go/internal/knowledge"
	"github.com/quests-inc/quests/go/internal/platform/limits"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// SafeFilename keeps the original name for humans but strips anything that
// could escape the storage directory. The stored name is uuid-prefixed anyway;
// this is belt and braces.
// truncateUTF8 shortens s to at most maxBytes without splitting a UTF-8 rune.
func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	// Preserve a reasonable extension when truncating.
	ext := path.Ext(s)
	if ext != "" && len(ext) < maxBytes/2 && len(ext) <= 32 {
		stem := strings.TrimSuffix(s, ext)
		budget := maxBytes - len(ext)
		for len(stem) > budget {
			_, size := utf8.DecodeLastRuneInString(stem)
			stem = stem[:len(stem)-size]
		}
		if stem != "" {
			return stem + ext
		}
	}
	for len(s) > maxBytes {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

func SafeFilename(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	name = strings.TrimLeft(name, ".")
	name = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\x00', '\n', '\r':
			return -1
		}
		return r
	}, name)
	if name == "" {
		name = "file"
	}
	name = truncateUTF8(name, 200)
	return name
}

func (h *Handler) PostAttachment(w http.ResponseWriter, r *http.Request, ownerType string) {
	if !h.WebDAVOK() {
		writeErr(w, 503, "attachment storage is not configured (QUESTS_WEBDAV_URL)")
		return
	}
	// No scanner means no upload. Storing something unscanned and calling it
	// "pending" would leave a file nobody ever goes back to check.
	if !h.ClamAVOK() {
		writeErr(w, 503, "virus scanning is not configured (QUESTS_CLAMAV_ADDR)")
		return
	}
	ownerID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if ownerType == "workspace" && ownerID == 0 {
		ownerID = wsctx.From(r.Context())
	}
	ok, err := h.OwnerExists(r.Context(), ownerType, ownerID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !ok {
		writeErr(w, 404, "owner not found")
		return
	}

	maxBytes := h.MaxUploadBytes
	if limits.Path() != "" {
		maxBytes = limits.Get("upload_bytes")
	}
	if maxBytes <= 0 {
		maxBytes = 25 << 20
	}
	uf, ok := readUploadFileStream(w, r, maxBytes)
	if !ok {
		return
	}
	defer uf.close()
	releaseQuota, ok := h.ReserveQuota(w, r.Context(), uf.size)
	if !ok {
		return
	}
	defer releaseQuota()

	declared := strings.TrimSpace(uf.hdr.Header.Get("Content-Type"))
	detected := uf.detected

	scanFile, err := os.Open(uf.tmpPath)
	if err != nil {
		writeErr(w, 500, "could not reopen upload for scan: "+err.Error())
		return
	}
	res, err := h.ClamAV.Scan(r.Context(), scanFile)
	_ = scanFile.Close()
	if err != nil {
		// Unknown is not clean: refuse instead of storing an unscanned file.
		scanFailed(w, err)
		return
	}
	if res.Infected {
		writeErr(w, 422, "file rejected by virus scan: "+res.Signature)
		return
	}

	filename := SafeFilename(uf.hdr.Filename)
	storedName := uuid.NewString() + "-" + filename
	webdavPath := fmt.Sprintf("attachments/%s-%d/%s", ownerType, ownerID, storedName)

	ctype := declared
	if ctype == "" {
		ctype = detected
	}
	putFile, err := os.Open(uf.tmpPath)
	if err != nil {
		writeErr(w, 500, "could not reopen upload for storage: "+err.Error())
		return
	}
	putErr := h.WebDAV.Put(r.Context(), webdavPath, ctype, putFile, uf.size)
	_ = putFile.Close()
	if putErr != nil {
		// Compensate in case WebDAV stored the object before the reply was lost.
		_ = h.WebDAV.Delete(context.WithoutCancel(r.Context()), webdavPath)
		writeErr(w, 502, "upload to file server failed: "+putErr.Error())
		return
	}

	now := timeutil.NowUTC()
	a, err := h.Store.CreateAttachment(r.Context(), knowledge.Attachment{
		OwnerType:           ownerType,
		OwnerID:             ownerID,
		Filename:            filename,
		WebDAVPath:          webdavPath,
		SizeBytes:           uf.size,
		ContentTypeDeclared: declared,
		ContentTypeDetected: detected,
		Comment:             uf.comment,
		UploadedAt:          now,
		ScanStatus:          "clean",
		ScannedAt:           &now,
		SHA256:              uf.sha256,
	})
	if err != nil {
		// Don't leave bytes behind that no row points at.
		_ = h.WebDAV.Delete(context.WithoutCancel(r.Context()), webdavPath)
		writeErr(w, 500, err.Error())
		return
	}
	out := AttachmentView{AttachmentRead: knowledge.AttachmentToRead(a), AttachmentLive: &AttachmentLive{Available: true}}
	h.LogAttachment(r.Context(), "attachment_added", a, "загружено")
	h.publishSilent(r.Context(), "attachment_created", a.Filename, map[string]any{
		"attachment_id": a.ID,
		"owner_type":    a.OwnerType,
		"owner_id":      a.OwnerID,
	})
	writeJSON(w, 201, out)
}

func uploadLimitLabel(maxBytes int64) string {
	if maxBytes >= 1<<20 {
		mb := float64(maxBytes) / (1 << 20)
		if mb == float64(int64(mb)) {
			return fmt.Sprintf("%d MB", int64(mb))
		}
		return fmt.Sprintf("%.1f MB", mb)
	}
	return fmt.Sprintf("%d bytes", maxBytes)
}

type uploadedFile struct {
	tmpPath  string
	size     int64
	sha256   string
	detected string
	hdr      *multipart.FileHeader
	comment  string
}

func (u uploadedFile) close() {
	if u.tmpPath != "" {
		_ = os.Remove(u.tmpPath)
	}
}

// readUploadFileStream parses the multipart upload and streams the file to a
// temporary file on disk while computing its SHA-256 and sniffing MIME from the
// first 3 KiB. No whole-file RAM buffering, and maxBytes returns an explicit 413.
func readUploadFileStream(w http.ResponseWriter, r *http.Request, maxBytes int64) (uploadedFile, bool) {
	tooLarge := func() (uploadedFile, bool) {
		writeErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("file exceeds the %s upload limit", uploadLimitLabel(maxBytes)))
		return uploadedFile{}, false
	}
	if r.ContentLength > maxBytes+(1<<20) {
		return tooLarge()
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return tooLarge()
		}
		writeErr(w, http.StatusBadRequest, "invalid multipart body: "+err.Error())
		return uploadedFile{}, false
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file required")
		return uploadedFile{}, false
	}
	defer file.Close()

	tmp, err := os.CreateTemp("", "quests-upload-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not create temp file: "+err.Error())
		return uploadedFile{}, false
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}

	hasher := sha256.New()
	var sniff [3072]byte
	sniffN := 0
	buf := make([]byte, 32*1024)
	var total int64
	limited := io.LimitReader(file, maxBytes+1)
	for {
		n, rerr := limited.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > maxBytes {
				cleanup()
				return tooLarge()
			}
			if sniffN < len(sniff) {
				copied := copy(sniff[sniffN:], buf[:n])
				sniffN += copied
			}
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				cleanup()
				writeErr(w, http.StatusInternalServerError, "could not buffer upload: "+werr.Error())
				return uploadedFile{}, false
			}
			_, _ = hasher.Write(buf[:n])
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cleanup()
			writeErr(w, http.StatusBadRequest, "could not read upload: "+rerr.Error())
			return uploadedFile{}, false
		}
	}
	if total == 0 {
		cleanup()
		writeErr(w, http.StatusBadRequest, "empty file")
		return uploadedFile{}, false
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		writeErr(w, http.StatusInternalServerError, "could not finalize upload buffer: "+err.Error())
		return uploadedFile{}, false
	}
	return uploadedFile{
		tmpPath:  tmpPath,
		size:     total,
		sha256:   hex.EncodeToString(hasher.Sum(nil)),
		detected: mimetype.Detect(sniff[:sniffN]).String(),
		hdr:      hdr,
		comment:  strings.TrimSpace(r.FormValue("comment")),
	}, true
}
