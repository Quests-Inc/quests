package httpapi

import (
	"context"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/limits"
)

const probeInterval = 15 * time.Second
const probeTimeout = 8 * time.Second

// RunProbes pings WebDAV and ClamAV on a timer. A websocket to the file
// server would be heavier than the question ("is it still there / did it
// come back?") and most DAV stacks don't push change events anyway.
func (s *Server) RunProbes(ctx context.Context) {
	s.probeOnce(ctx)
	ticker := time.NewTicker(probeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.probeOnce(ctx)
		}
	}
}

func (s *Server) probeOnce(ctx context.Context) {
	if s.Health == nil {
		return
	}
	s.probeWebDAV(ctx)
	s.probeClamAV(ctx)
}

func (s *Server) probeWebDAV(ctx context.Context) {
	if s.WebDAV == nil || !s.WebDAV.Configured() {
		s.Health.SetProbe("webdav", "disabled", "not configured")
		return
	}
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if err := s.WebDAV.Ping(pctx); err != nil {
		s.Health.SetProbe("webdav", "offline", err.Error())
		return
	}
	s.Health.SetProbe("webdav", "ok", "")
}

func (s *Server) probeClamAV(ctx context.Context) {
	if s.ClamAV == nil || !s.ClamAV.Configured() {
		s.Health.SetProbe("clamav", "disabled", "not configured")
		limits.ResetStreamProbes()
		return
	}
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if err := s.ClamAV.Ping(pctx); err != nil {
		s.Health.SetProbe("clamav", "offline", err.Error())
		limits.ResetStreamProbes()
		return
	}
	// clamd 1.x does not report its StreamMaxLength, so a clash with upload_bytes is learned by
	// probing: stream the limit's worth of bytes once and remember whether clamd cut it. A clash
	// means uploads up to that limit pass the api and then die at the scan — say so instead of
	// failing silently. Workspace quotas (attachment_bytes, git_bytes) are never scanned whole.
	n := limits.Get("upload_bytes")
	if !limits.StreamProbed(n) {
		if over, perr := s.ClamAV.StreamOverLimit(pctx, n); perr == nil {
			limits.SetStreamProbe(n, over)
		}
	}
	status, detail := "ok", ""
	if clash := limits.StreamWarn("upload_bytes", n); clash != "" {
		status, detail = "warn", "upload_bytes: "+clash
	} else if limits.StreamProbed(n) {
		detail = "stream probe ok: upload_bytes fits under clamd's StreamMaxLength"
	}
	s.Health.SetProbe("clamav", status, detail)
}
