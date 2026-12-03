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
	// clamd 1.x does not report its StreamMaxLength, so the clash between it and the byte limits is
	// learned by probing: stream each limit's worth of bytes once and remember whether clamd cut it.
	// A clash means uploads up to that limit pass the api and then die at the scan — say so instead
	// of failing silently.
	detail, status := "", "ok"
	for _, key := range []string{"upload_bytes", "git_bytes"} {
		n := limits.Get(key)
		if !limits.StreamProbed(n) {
			if over, perr := s.ClamAV.StreamOverLimit(pctx, n); perr == nil {
				limits.SetStreamProbe(n, over)
			}
		}
		if clash := limits.StreamWarn(key, n); clash != "" {
			status = "warn"
			detail = key + ": " + clash
			break
		}
	}
	if status == "ok" && limits.StreamProbed(limits.Get("upload_bytes")) && limits.StreamProbed(limits.Get("git_bytes")) {
		detail = "stream probes ok: upload_bytes and git_bytes fit under clamd's StreamMaxLength"
	}
	s.Health.SetProbe("clamav", status, detail)
}
