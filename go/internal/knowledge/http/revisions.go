package knowledgehttp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/quests-inc/quests/go/internal/knowledge"
	"github.com/quests-inc/quests/go/internal/platform/limits"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
)

func (h *Handler) listAttachmentRevisions(w http.ResponseWriter, r *http.Request, ownerType string) {
	a, err := h.attachmentFor(r, ownerType)
	if errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, 404, "attachment not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	revs, err := h.Store.ListAttachmentRevisions(r.Context(), a.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := make([]knowledge.RevisionRead, 0, len(revs))
	for _, rev := range revs {
		out = append(out, knowledge.RevisionToRead(rev, a.CurrentRevision))
	}
	writeJSON(w, 200, AttachmentRevisions{AttachmentID: a.ID, CurrentRevision: a.CurrentRevision, Revisions: out})
}

func (h *Handler) postAttachmentRevision(w http.ResponseWriter, r *http.Request, ownerType string) {
	a, err := h.attachmentFor(r, ownerType)
	if errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, 404, "attachment not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !h.WebDAVOK() {
		writeErr(w, 503, "attachment storage is not configured (QUESTS_WEBDAV_URL)")
		return
	}
	if !h.ClamAVOK() {
		writeErr(w, 503, "virus scanning is not configured (QUESTS_CLAMAV_ADDR)")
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

	// Duplicate detection by SHA-256 within this attachment card.
	if dup, err := h.Store.FindAttachmentRevisionBySHA256(r.Context(), a.ID, uf.sha256); err == nil {
		if dup.Revision == a.CurrentRevision {
			out := struct {
				AttachmentView
				Duplicate         bool `json:"duplicate"`
				DuplicateRevision int  `json:"duplicate_revision"`
				Switched          bool `json:"switched"`
			}{
				AttachmentView:    AttachmentView{AttachmentRead: knowledge.AttachmentToRead(a), AttachmentLive: &AttachmentLive{Available: true}},
				Duplicate:         true,
				DuplicateRevision: dup.Revision,
				Switched:          false,
			}
			writeJSON(w, 200, out)
			return
		}
		switched, err := h.Store.SetCurrentAttachmentRevision(r.Context(), a.ID, dup.Revision)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		h.LogAttachment(r.Context(), "attachment_version", switched, fmt.Sprintf("дубликат — текущая версия v%d", switched.CurrentRevision))
		h.publishSilent(r.Context(), "attachment_updated", switched.Filename, map[string]any{
			"attachment_id": switched.ID,
			"owner_type":    switched.OwnerType,
			"owner_id":      switched.OwnerID,
			"revision":      switched.CurrentRevision,
		})
		out := struct {
			AttachmentView
			Duplicate         bool `json:"duplicate"`
			DuplicateRevision int  `json:"duplicate_revision"`
			Switched          bool `json:"switched"`
		}{
			AttachmentView:    AttachmentView{AttachmentRead: knowledge.AttachmentToRead(switched), AttachmentLive: &AttachmentLive{Available: true}},
			Duplicate:         true,
			DuplicateRevision: dup.Revision,
			Switched:          true,
		}
		writeJSON(w, 200, out)
		return
	} else if !errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, 500, err.Error())
		return
	}

	// Suspicious revision check: size differs > 3x (either direction) or detected MIME changed.
	confirmed := r.URL.Query().Get("confirm") == "1" || r.FormValue("confirm") == "1" || r.FormValue("force") == "1"
	if !confirmed {
		var reasons []string
		var ratio float64
		if a.SizeBytes > 0 && uf.size > 0 {
			if uf.size > a.SizeBytes*3 {
				reasons = append(reasons, "size_ratio")
				ratio = math.Round(float64(uf.size)/float64(a.SizeBytes)*10) / 10
			} else if a.SizeBytes > uf.size*3 {
				reasons = append(reasons, "size_ratio")
				ratio = math.Round(float64(a.SizeBytes)/float64(uf.size)*10) / 10
			}
		}
		if a.ContentTypeDetected != "" && uf.detected != "" && a.ContentTypeDetected != uf.detected {
			reasons = append(reasons, "mime_changed")
		}
		if len(reasons) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{
				"detail":                "новая версия сильно отличается от текущей — подтвердите загрузку",
				"confirmation_required": true,
				"reasons":               reasons,
				"current_size":          a.SizeBytes,
				"new_size":              uf.size,
				"current_mime":          a.ContentTypeDetected,
				"new_mime":              uf.detected,
				"size_ratio":            ratio,
			})
			return
		}
	}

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
	if filename == "file" && a.Filename != "" {
		// Keep the card name when the client sends a generic/temp path.
		filename = a.Filename
	}
	storedName := uuid.NewString() + "-" + filename
	webdavPath := fmt.Sprintf("attachments/%s-%d/%s", a.OwnerType, a.OwnerID, storedName)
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
	comment := uf.comment
	if comment == "" {
		comment = a.Comment
	}
	updated, dropPaths, err := h.Store.AddAttachmentRevision(r.Context(), a.ID, knowledge.AttachmentRevision{
		Filename:            filename,
		WebDAVPath:          webdavPath,
		SizeBytes:           uf.size,
		ContentTypeDeclared: declared,
		ContentTypeDetected: detected,
		Comment:             comment,
		UploadedAt:          now,
		ScanStatus:          "clean",
		ScannedAt:           &now,
		SHA256:              uf.sha256,
	})
	if err != nil {
		_ = h.WebDAV.Delete(context.WithoutCancel(r.Context()), webdavPath)
		writeErr(w, 500, err.Error())
		return
	}
	for _, p := range dropPaths {
		if err := h.WebDAV.Delete(context.WithoutCancel(r.Context()), p); err != nil && !errors.Is(err, webdav.ErrNotFound) {
			fmt.Printf("attachment %d: rotated file left on webdav: %v\n", a.ID, err)
		}
	}
	out := AttachmentView{AttachmentRead: knowledge.AttachmentToRead(updated), AttachmentLive: &AttachmentLive{Available: true}}
	h.LogAttachment(r.Context(), "attachment_version", updated, fmt.Sprintf("новая версия v%d", updated.CurrentRevision))
	h.publishSilent(r.Context(), "attachment_updated", updated.Filename, map[string]any{
		"attachment_id": updated.ID,
		"owner_type":    updated.OwnerType,
		"owner_id":      updated.OwnerID,
		"revision":      updated.CurrentRevision,
	})
	writeJSON(w, 201, out)
}

func (h *Handler) pruneAttachmentRevisions(w http.ResponseWriter, r *http.Request, ownerType string) {
	a, err := h.attachmentFor(r, ownerType)
	if errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, 404, "attachment not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	paths, err := h.Store.PruneOldAttachmentRevisions(r.Context(), a.ID)
	if errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, 404, "attachment not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if h.WebDAVOK() {
		for _, p := range paths {
			if err := h.WebDAV.Delete(r.Context(), p); err != nil && !errors.Is(err, webdav.ErrNotFound) {
				fmt.Printf("attachment %d: pruned file left on webdav: %v\n", a.ID, err)
			}
		}
	}
	if len(paths) > 0 {
		h.LogAttachment(r.Context(), "attachment_version", a, fmt.Sprintf("удалены старые версии (%d шт)", len(paths)))
		h.publishSilent(r.Context(), "attachment_updated", a.Filename, map[string]any{
			"attachment_id": a.ID,
			"owner_type":    a.OwnerType,
			"owner_id":      a.OwnerID,
		})
	}
	writeJSON(w, 200, map[string]any{"deleted": len(paths)})
}

func (h *Handler) deleteAttachmentRevision(w http.ResponseWriter, r *http.Request, ownerType string) {
	a, err := h.attachmentFor(r, ownerType)
	if errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, 404, "attachment not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	revN, err := strconv.Atoi(r.PathValue("rev"))
	if err != nil || revN < 1 {
		writeErr(w, 422, "revision must be a positive integer")
		return
	}
	davPath, err := h.Store.DeleteAttachmentRevision(r.Context(), a.ID, revN)
	if errors.Is(err, knowledge.ErrConflict) {
		writeErr(w, 422, "cannot delete the current revision")
		return
	}
	if errors.Is(err, knowledge.ErrNotFound) {
		writeErr(w, 404, "revision not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if h.WebDAVOK() {
		if err := h.WebDAV.Delete(r.Context(), davPath); err != nil && !errors.Is(err, webdav.ErrNotFound) {
			fmt.Printf("attachment %d rev %d: file left on webdav: %v\n", a.ID, revN, err)
		}
	}
	h.LogAttachment(r.Context(), "attachment_version", a, fmt.Sprintf("удалена версия v%d", revN))
	h.publishSilent(r.Context(), "attachment_updated", a.Filename, map[string]any{
		"attachment_id": a.ID,
		"owner_type":    a.OwnerType,
		"owner_id":      a.OwnerID,
	})
	w.WriteHeader(204)
}
