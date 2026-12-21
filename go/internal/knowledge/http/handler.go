// Package knowledgehttp is the HTTP face of the knowledge context (ADR-0001): notes, their reading statistics and
// freshness checks, and search. What lives in other contexts (resolving a mention to a quest or a template, the change
// log, the attachments of a deleted note) comes in as plain functions that the root (httpapi) supplies.
package knowledgehttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/quests-inc/quests/go/internal/kernel"
	"github.com/quests-inc/quests/go/internal/knowledge"
	"github.com/quests-inc/quests/go/internal/platform/clamav"
	"github.com/quests-inc/quests/go/internal/platform/events"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
	"github.com/quests-inc/quests/go/internal/refs"
)

// ChangeEvent is a line for the change log (which belongs to the journal context).
type ChangeEvent struct {
	Kind       string
	EntityType string
	EntityID   int64
	Title      string
	Detail     string
	Coalesce   time.Duration
	// ParentType/ParentID name the owner of an attachment the event is about.
	ParentType string
	ParentID   int64
}

// Handler serves the knowledge endpoints.
type Handler struct {
	DuplicateNote func(context.Context, int64, *string, *int64, bool, bool, string) (knowledge.Note, error)
	Store         *knowledge.Store
	Hub           *events.Hub // nil = no live events
	DataDir       string      // where note icons are kept

	// ResolveRefs gives every mention in a text the title of what it points at (it may be a quest, a template…).
	ResolveRefs func(r *http.Request, list []refs.Ref) []refs.Resolved
	// PurgeAttachments removes the attachments of a deleted owner.
	PurgeAttachments func(ctx context.Context, ownerType string, ownerID int64)
	// LogEvent writes to the change log.
	LogEvent func(ctx context.Context, e ChangeEvent)
	// OwnerExists says whether the quest, questline or note an attachment would hang on exists.
	OwnerExists func(ctx context.Context, ownerType string, id int64) (bool, error)

	WebDAV         *webdav.Client // stores attachment bytes; nil/unconfigured disables uploads
	ClamAV         *clamav.Client // scans uploads; unconfigured refuses them rather than storing unscanned
	MaxUploadBytes int64          // caps a single attachment
	// Quota is the attachment bytes one workspace may keep (0 = unlimited); a function, since it may change.
	Quota func() int64
}

// Register mounts every route of the context handled here.
func (h *Handler) Register(mux *http.ServeMux) {
	h.RegisterNotes(mux)
	h.RegisterNoteCheck(mux)
	h.RegisterAttachments(mux)
}

var (
	writeJSON     = httpx.WriteJSON
	requestSource = httpx.RequestSource
)

func writeErr(w http.ResponseWriter, status int, detail string) {
	httpx.WriteErr(w, kernel.StatusFor(status, detail), detail)
}

// scanFailed answers for a scan that did not finish. Unknown is not clean: refuse instead of storing
// an unscanned file — but a stream clamd itself cut by its StreamMaxLength is a limit clash, not an
// outage, and gets a 413 that names the actual knob.
func scanFailed(w http.ResponseWriter, err error) {
	if errors.Is(err, clamav.ErrStreamLimit) {
		writeErr(w, http.StatusRequestEntityTooLarge,
			"file passed the upload limit but clamd cut the scan stream (StreamMaxLength is below the upload limit): lower the limit or raise CLAMD_CONF_StreamMaxLength")
		return
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		writeErr(w, http.StatusGatewayTimeout, "virus scan timed out: clamd did not finish in time, retry or raise the scanner timeout")
		return
	}
	writeErr(w, 503, "virus scan unavailable: "+err.Error())
}

// Owner kinds of attachments.
const (
	ownerQuest     = "quest"
	ownerQuestline = "questline"
	ownerNote      = "note"
	ownerEvent     = "event"
)

// publishSilent wakes journal tabs without a HUD toast or sound.
func (h *Handler) publishSilent(ctx context.Context, kind, title string, extra map[string]any) {
	if h.Hub != nil {
		h.Hub.PublishSilent(wsctx.From(ctx), kind, title, extra)
	}
}
