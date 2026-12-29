package httpapi

import (
	"context"
	"encoding/json"
	"github.com/quests-inc/quests/go/internal/platform/limits"
	"net"
	"net/http"
	"strings"
	"sync"

	automationhttp "github.com/quests-inc/quests/go/internal/automation/http"
	"github.com/quests-inc/quests/go/internal/execution"
	executionhttp "github.com/quests-inc/quests/go/internal/execution/http"
	"github.com/quests-inc/quests/go/internal/graphdraft"
	"github.com/quests-inc/quests/go/internal/identity"
	identityhttp "github.com/quests-inc/quests/go/internal/identity/http"
	journalhttp "github.com/quests-inc/quests/go/internal/journal/http"
	"github.com/quests-inc/quests/go/internal/kernel"
	knowledgehttp "github.com/quests-inc/quests/go/internal/knowledge/http"
	"github.com/quests-inc/quests/go/internal/platform/clamav"
	"github.com/quests-inc/quests/go/internal/platform/egress"
	"github.com/quests-inc/quests/go/internal/platform/events"
	"github.com/quests-inc/quests/go/internal/platform/health"
	"github.com/quests-inc/quests/go/internal/platform/httpx"
	"github.com/quests-inc/quests/go/internal/platform/metrics"
	"github.com/quests-inc/quests/go/internal/platform/ratelimit"
	"github.com/quests-inc/quests/go/internal/platform/secretbox"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/store"
)

type Server struct {
	// Version is the release this server was built from ("dev" locally); shown in /api/health.
	Version string
	// Metrics serves /metrics (nil = not built in); MetricsToken guards it (empty = disabled).
	Metrics      *metrics.Metrics
	MetricsToken string
	Store        *store.Store
	Health       *health.Registry
	Hub          *events.Hub
	CORS         []string
	DataDir      string
	Root         string
	// Auth backs login, sessions and API tokens.
	Auth *identity.Store
	// AuthRequired gates every /api/ route and /ws. Off only for a bootstrap
	// instance with no accounts yet, bound to loopback.
	AuthRequired bool
	// SecureCookies forces the session cookie Secure even when a request
	// can't be detected as HTTPS (see requestIsHTTPS). Per-request detection
	// already covers the gateway; this stays as a belt-and-suspenders switch.
	SecureCookies bool
	// loginLimiter throttles repeated failed /api/auth/login attempts.
	// Lazily initialized on first use — see Server.limiter().
	loginLimiterOnce sync.Once
	identityOnce     sync.Once
	knowledgeOnce    sync.Once
	journalOnce      sync.Once
	jh               *journalhttp.Handler
	automationOnce   sync.Once
	executionOnce    sync.Once
	graphdraftOnce   sync.Once
	gdh              *graphdraft.Handler
	ah               *automationhttp.Handler
	eh               *executionhttp.Handler
	kh               *knowledgehttp.Handler
	idh              *identityhttp.Handler
	loginLimiter     *ratelimit.Limiter
	// InternalToken authenticates the server's own loopback calls (LLM assistant).
	// Generated per process, never persisted.
	InternalToken string
	// SelfBase is this server's own loopback URL (http://127.0.0.1:PORT) —
	// used by the LLM action-batch assistant to call the same HTTP API the
	// frontend/CLI use, in-process, regardless of what host QUESTS_HOST binds.
	SelfBase string
	// RunnerDone is called once for every runner job that reaches a final state
	// (result delivered, lease lost, never picked up): the scheduler applies it to the step.
	RunnerDone func(ctx context.Context, j execution.RunnerJob)
	// Egress is the client of a script's outgoing HTTP under the administrator's policy; nil means none is allowed.
	Egress *egress.Client
	// StartEmbedded starts the run of an embedded script that has a Code node; the scheduler's runner owns it.
	StartEmbedded func(ctx context.Context, in execution.EmbedStart) (int64, error)
	// TryRun starts a test run from the script editor; the scheduler's runner owns it.
	TryRun func(ctx context.Context, in execution.TryStart) (int64, error)
	// WebDAV stores attachment bytes. Nil/unconfigured disables uploads.
	WebDAV *webdav.Client
	// ClamAV scans uploads. Unconfigured refuses uploads rather than storing
	// anything unscanned.
	ClamAV *clamav.Client
	// MaxUploadBytes caps a single attachment.
	MaxUploadBytes int64
	// WorkspaceQuota caps the attachment bytes of one workspace (0 = unlimited).
	WorkspaceQuota int64
	// Secrets seals what is stored for an account (its LLM key). Nil = nothing can be stored.
	Secrets *secretbox.Box
}

func (s *Server) Handler() http.Handler {
	h := s.secure(s.cors(s.requireAuth(s.withWorkspace(s.referenceHints(s.routes())))))
	if s.Metrics != nil {
		h = s.Metrics.Middleware(h)
	}
	return h
}

// maxJSONBody caps a JSON request body; uploads (multipart) carry their own limit.
const maxJSONBody = 8 << 20

// contentSecurityPolicy is the shell's: scripts only from this origin (the build has no
// inline script), so markup that slips past sanitisation still cannot run code.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; " +
	"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' data: https://fonts.gstatic.com; " +
	"img-src 'self' data: blob:; connect-src 'self' ws: wss:; object-src 'none'; base-uri 'none'; " +
	"frame-ancestors 'none'; form-action 'self'"

// isStreamingUploadPath reports routes that enforce their own body size limits
// (multipart uploads, attachment revisions, draft files, git smart HTTP).
func isStreamingUploadPath(r *http.Request) bool {
	p := r.URL.Path
	if isGitTransport(p) {
		return true
	}
	if strings.HasPrefix(p, "/api/workspaces/import") {
		return true
	}
	if r.Method == http.MethodPost {
		if strings.HasSuffix(p, "/attachments") || strings.HasSuffix(p, "/revisions") || p == "/api/graph-draft/files" {
			return true
		}
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") && (strings.Contains(p, "/icon") || strings.Contains(p, "/cover") || strings.Contains(p, "/background") || strings.Contains(p, "/images")) {
		return true
	}
	return false
}

// secure sets browser hardening headers on every response and bounds JSON/API bodies.
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// Invitation links carry their secret in the URL: never hand it to another site.
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		if r.Body != nil && r.Body != http.NoBody && !isStreamingUploadPath(r) {
			ct := strings.ToLower(r.Header.Get("Content-Type"))
			if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(ct, "application/json") || strings.Contains(ct, "+json") {
				r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// routes builds the API routes without the cors/auth wrappers; the draft
// commit uses it to call handlers directly.
func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	if s.Metrics != nil {
		mux.Handle("GET /metrics", s.Metrics.Handler(s.MetricsToken))
	}
	mux.HandleFunc("POST /api/search", s.searchEntities)
	mux.HandleFunc("GET /api/health", s.getHealth)
	mux.HandleFunc("GET /api/capabilities", func(w http.ResponseWriter, r *http.Request) {
		rows, err := limits.List()
		if err != nil {
			writeErr(w, 503, "limits unavailable")
			return
		}
		out := map[string]int64{}
		for k := range rows {
			if strings.HasPrefix(k, "egress_") {
				continue
			}
			out[k] = limits.Applied(k)
		}
		writeJSON(w, 200, map[string]any{"limits": out})
	})
	mux.HandleFunc("POST /api/health/heartbeat", s.postHeartbeat)
	mux.HandleFunc("GET /api/sync", s.getSync)
	mux.HandleFunc("GET /api/events", s.getEvents)
	mux.HandleFunc("POST /api/ui/focus-quest", s.postFocusQuest)
	mux.HandleFunc("GET /ws", s.wsEvents)
	s.identityHTTP().Register(mux)
	s.knowledgeHTTP().Register(mux)
	s.journalHTTP().Register(mux)
	s.registerPDF(mux)
	s.registerDomainRoutes(mux)
	mux.HandleFunc("POST /api/llm/actions/preview", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().Preview(w, r) })
	mux.HandleFunc("POST /api/llm/text/summarize", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PostSummarize(w, r) })
	mux.HandleFunc("POST /api/llm/text/facts", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PostFacts(w, r) })
	mux.HandleFunc("POST /api/llm/text/continue", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PostContinue(w, r) })
	mux.HandleFunc("POST /api/llm/text/labels", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PostLabels(w, r) })
	mux.HandleFunc("POST /api/llm/text/emphasis", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PostEmphasis(w, r) })
	mux.HandleFunc("POST /api/llm/text/ticks", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PostTicks(w, r) })
	mux.HandleFunc("POST /api/llm/actions/apply", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().Apply(w, r) })
	mux.HandleFunc("GET /api/me/llm", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().GetMy(w, r) })
	mux.HandleFunc("PUT /api/me/llm", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PutMy(w, r) })
	mux.HandleFunc("DELETE /api/me/llm", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().DeleteMy(w, r) })
	mux.HandleFunc("POST /api/me/llm/test", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().TestMy(w, r) })
	mux.HandleFunc("POST /api/me/llm/agents", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PostAgent(w, r) })
	mux.HandleFunc("PUT /api/me/llm/agents/{id}", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PutAgent(w, r) })
	mux.HandleFunc("DELETE /api/me/llm/agents/{id}", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().DeleteAgent(w, r) })
	mux.HandleFunc("PUT /api/me/llm/roles", func(w http.ResponseWriter, r *http.Request) { s.assistantHandler().PutRole(w, r) })
	mux.HandleFunc("GET /api/models", s.getLocalModels)
	mux.HandleFunc("GET /api/stt", s.getSTT)
	mux.HandleFunc("POST /api/attachments/{aid}/transcribe", s.postAttachmentTranscribe)
	mux.HandleFunc("DELETE /api/attachments/{aid}/transcript", s.deleteAttachmentTranscript)
	s.graphdraftHandler().Register(mux)
	mux.HandleFunc("GET /api/workspaces/{id}/export", func(w http.ResponseWriter, r *http.Request) { s.wsarchiveHandler().Export(w, r) })
	mux.HandleFunc("POST /api/workspaces/import", func(w http.ResponseWriter, r *http.Request) { s.wsarchiveHandler().Import(w, r) })
	s.mountSPA(mux)
	return mux
}

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range s.CORS {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PATCH,DELETE,OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			// Session cookie must survive the Vite dev origin.
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var writeJSON = httpx.WriteJSON

func writeErr(w http.ResponseWriter, status int, detail string) {
	httpx.WriteErr(w, kernel.StatusFor(status, detail), detail)
}

func (s *Server) getHealth(w http.ResponseWriter, r *http.Request) {
	comps := s.Health.Snapshot()
	statusOf := func(name string) string {
		if m, ok := comps[name].(map[string]any); ok {
			st, _ := m["status"].(string)
			return st
		}
		return "unknown"
	}
	// User-facing health only exposes API liveness and an aggregated upload readiness
	// indicator; internal component statuses, versions, and host diagnostics live on
	// the admin plane (QUESTS_ADMIN_ADDR, quest=757/758).
	dav, clam := statusOf("webdav"), statusOf("clamav")
	uploads := "unknown"
	switch {
	case dav == "offline" || dav == "warn" || clam == "offline" || clam == "warn":
		uploads = "degraded"
	case dav == "disabled" || clam == "disabled":
		uploads = "disabled"
	case dav == "ok" && (clam == "ok" || clam == "unknown"):
		uploads = "ok"
	}
	overall := "ok"
	if uploads == "degraded" || statusOf("db") == "offline" || statusOf("db") == "warn" {
		overall = "degraded"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  overall,
		"api":     map[string]string{"status": "ok", "version": s.Version},
		"uploads": uploads,
	})
}

func (s *Server) postHeartbeat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Component string `json:"component"`
		Detail    string `json:"detail"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	switch body.Component {
	case "telegram":
		// Only the host-local Telegram bot (loopback) may report host bot liveness.
		if !isLoopbackRemote(r.RemoteAddr) {
			writeErr(w, http.StatusForbidden, "host component heartbeats are restricted to loopback")
			return
		}
		s.Health.Record("telegram", body.Detail)
	case "overlay":
		// Accepted as a no-op so existing HUD clients stay compatible without
		// mutating shared server-wide health state across tenants.
	default:
		writeErr(w, http.StatusBadRequest, "component must be overlay or telegram")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "component": body.Component})
}

func isLoopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
