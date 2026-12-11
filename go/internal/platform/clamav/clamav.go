// Package clamav speaks just enough of clamd's protocol to scan one upload.
//
// This is INSTREAM by hand rather than a library on purpose: the wire format
// is a stable, documented ~50 lines (length-prefixed chunks, zero-length
// terminator, one-line verdict), while the Go clamd libraries are long
// unmaintained — and an abandoned dependency sitting in the malware-scanning
// path is its own liability.
package clamav

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrUnavailable means clamd could not be reached or spoke unexpectedly.
// Callers must treat it as "not scanned", never as "clean".
var ErrUnavailable = errors.New("clamav: unavailable")

// ErrStreamLimit marks the INSTREAM size-limit verdict: the api let the upload through, but clamd's
// StreamMaxLength cut the scan. Callers turn it into a clear 413 instead of a generic scan failure.
var ErrStreamLimit = errors.New("stream larger than StreamMaxLength")

// chunkSize stays well under clamd's default StreamMaxLength per-chunk limits.
const chunkSize = 64 << 10

// DefaultTimeout leaves room above clamd's default MaxScanTime (120s) so clamd's own
// verdict arrives before the client gives up. Override with QUESTS_CLAMAV_TIMEOUT (seconds).
const DefaultTimeout = 5 * time.Minute

type Client struct {
	Addr    string
	Timeout time.Duration
}

func New(addr string) *Client {
	timeout := DefaultTimeout
	if raw := strings.TrimSpace(os.Getenv("QUESTS_CLAMAV_TIMEOUT")); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
			timeout = time.Duration(secs) * time.Second
		} else if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			timeout = d
		}
	}
	return &Client{Addr: addr, Timeout: timeout}
}

func (c *Client) Configured() bool { return c != nil && c.Addr != "" }

type Result struct {
	// Infected is only meaningful when the scan actually completed.
	Infected bool
	// Signature is clamd's name for the threat, when infected.
	Signature string
}

// Ping verifies clamd is answering, for the health endpoint.
func (c *Client) Ping(ctx context.Context) error {
	conn, err := c.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("zPING\x00")); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	resp, err := readResponse(conn)
	if err != nil {
		return err
	}
	if !strings.Contains(resp, "PONG") {
		return fmt.Errorf("%w: unexpected ping reply %q", ErrUnavailable, resp)
	}
	return nil
}

// StreamOverLimit streams n bytes at INSTREAM and reports whether clamd cut the stream by its
// StreamMaxLength. clamd 1.x does not report the limit over the protocol (the STATS output lost
// the StreamMaxLength line), but it rejects a stream as soon as the cumulative size passes the
// limit — early, mid-write — so a rejection costs nothing beyond the limit itself. The terminator
// is never sent, so a pass is one write of n bytes and clamd aborts instead of scanning; callers
// cache the verdict per value (limits.SetStreamProbe) rather than probing on every tick.
func (c *Client) StreamOverLimit(ctx context.Context, n int64) (bool, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return false, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	chunk := make([]byte, chunkSize)
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(chunk)))
	var sent int64
	for sent < n {
		// An early rejection arrives while we are still writing; peek between chunks.
		if over, answered, perr := peekVerdict(conn); answered || perr != nil {
			if perr != nil {
				return false, perr
			}
			return over, nil
		}
		m := len(chunk)
		if int64(m) > n-sent {
			m = int(n - sent)
			binary.BigEndian.PutUint32(hdr[:], uint32(m))
		}
		if _, err := conn.Write(hdr[:]); err != nil {
			// clamd closed on us mid-stream: read whatever verdict it left before hanging up.
			return drainVerdict(conn)
		}
		if _, err := conn.Write(chunk[:m]); err != nil {
			return drainVerdict(conn)
		}
		sent += int64(m)
	}
	// All n bytes went through without a rejection: the limit is at or above n.
	return false, nil
}

// peekVerdict makes one non-blocking read attempt for a rejection reply ("" deadline means read
// returns immediately when nothing has arrived yet). answered=false, err=nil: nothing yet.
func peekVerdict(conn net.Conn) (over, answered bool, err error) {
	_ = conn.SetReadDeadline(time.Now())
	reply, ok := tryReadReply(conn)
	_ = conn.SetReadDeadline(time.Time{})
	if !ok {
		return false, false, nil
	}
	return classifyVerdict(reply)
}

// drainVerdict waits briefly for the reply that made the write fail, then reports what it says.
// A hangup without a verdict is ambiguous — an error, never a pass (a silent failure must not
// read as "fits under the limit").
func drainVerdict(conn net.Conn) (bool, error) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	reply, _ := tryReadReply(conn)
	over, answered, err := classifyVerdict(reply)
	if !answered {
		if err == nil {
			err = fmt.Errorf("%w: connection closed without a verdict", ErrUnavailable)
		}
		return false, err
	}
	return over, nil
}

// tryReadReply accumulates until the NUL terminator, EOF or the (expired) deadline; ok=false when
// the deadline hit with no complete reply.
func tryReadReply(conn net.Conn) (string, bool) {
	var sb strings.Builder
	buf := make([]byte, 1)
	for sb.Len() < 4096 {
		n, err := conn.Read(buf)
		if n > 0 {
			if buf[0] == 0 {
				return sb.String(), true
			}
			sb.WriteByte(buf[0])
		}
		if err != nil {
			return sb.String(), false
		}
	}
	return sb.String(), false
}

// classifyVerdict maps a reply onto the probe verdict: only the size-limit rejection means
// "over the limit"; anything else is a scanner failure, never a size answer.
func classifyVerdict(reply string) (over, answered bool, err error) {
	if reply == "" {
		return false, false, nil
	}
	_, perr := parseVerdict(reply)
	if errors.Is(perr, ErrStreamLimit) {
		return true, true, nil
	}
	if perr != nil {
		return false, true, fmt.Errorf("%w: probe reply %q", ErrUnavailable, reply)
	}
	return false, true, fmt.Errorf("%w: unexpected probe reply %q", ErrUnavailable, reply)
}

// Scan streams r to clamd and reports the verdict. An error means the file was
// not scanned — the caller decides what to do, but "unknown" is not "clean".
func (c *Client) Scan(ctx context.Context, r io.Reader) (Result, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return Result{}, err
	}
	defer conn.Close()

	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	buf := make([]byte, chunkSize)
	var hdr [4]byte
	writeTimeout := c.Timeout
	if writeTimeout <= 0 {
		writeTimeout = DefaultTimeout
	}
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			// Each chunk gets a fresh write deadline so a slow producer does not eat the scan budget.
			_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			binary.BigEndian.PutUint32(hdr[:], uint32(n))
			if _, err := conn.Write(hdr[:]); err != nil {
				return verdictAfterWriteError(conn, err)
			}
			if _, err := conn.Write(buf[:n]); err != nil {
				return verdictAfterWriteError(conn, err)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return Result{}, readErr
		}
	}
	// Zero-length chunk ends the stream.
	binary.BigEndian.PutUint32(hdr[:], 0)
	if _, err := conn.Write(hdr[:]); err != nil {
		return verdictAfterWriteError(conn, err)
	}

	resp, err := readResponse(conn)
	if err != nil {
		return Result{}, err
	}
	return parseVerdict(resp)
}

// verdictAfterWriteError reads the reply clamd sent before closing on an over-limit
// stream (clamd 1.x closes with unread bytes still queued, which resets the socket
// on the next write — the verdict itself is already in our receive buffer).
func verdictAfterWriteError(conn net.Conn, writeErr error) (Result, error) {
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if resp, err := readResponse(conn); err == nil && resp != "" {
		return parseVerdict(resp)
	}
	return Result{}, fmt.Errorf("%w: %v", ErrUnavailable, writeErr)
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("%w: no address configured", ErrUnavailable)
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", c.Addr)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	return conn, nil
}

// readResponse reads clamd's NUL-terminated reply. A peer that closes with unread
// request bytes triggers ECONNRESET after its reply; keep whatever reply arrived.
func readResponse(conn net.Conn) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 512)
	for sb.Len() < 4096 {
		n, err := conn.Read(buf)
		if n > 0 {
			if i := bytes.IndexByte(buf[:n], 0); i >= 0 {
				sb.Write(buf[:i])
				return strings.TrimSpace(sb.String()), nil
			}
			sb.Write(buf[:n])
		}
		if err == io.EOF {
			// Some builds close without the NUL; what we have is the reply.
			return strings.TrimSpace(sb.String()), nil
		}
		if err != nil {
			if sb.Len() > 0 {
				return strings.TrimSpace(sb.String()), nil
			}
			return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
	}
	return "", fmt.Errorf("%w: reply too long", ErrUnavailable)
}

// parseVerdict maps clamd's one-liner onto a result.
//
//	stream: OK
//	stream: Eicar-Test-Signature FOUND
//	INSTREAM size limit exceeded. ERROR
func parseVerdict(resp string) (Result, error) {
	switch {
	case resp == "":
		return Result{}, fmt.Errorf("%w: empty reply", ErrUnavailable)
	case strings.Contains(resp, "size limit exceeded"):
		return Result{}, fmt.Errorf("%w: %s (%w)", ErrUnavailable, resp, ErrStreamLimit)
	case strings.HasSuffix(resp, "ERROR"):
		return Result{}, fmt.Errorf("%w: %s", ErrUnavailable, resp)
	case strings.HasSuffix(resp, "OK"):
		return Result{Infected: false}, nil
	case strings.HasSuffix(resp, "FOUND"):
		sig := strings.TrimSpace(strings.TrimSuffix(resp, "FOUND"))
		if i := strings.Index(sig, ":"); i >= 0 {
			sig = strings.TrimSpace(sig[i+1:])
		}
		return Result{Infected: true, Signature: sig}, nil
	}
	return Result{}, fmt.Errorf("%w: unexpected reply %q", ErrUnavailable, resp)
}
