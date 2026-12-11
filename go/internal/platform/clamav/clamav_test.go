package clamav

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeClamd speaks the server half of the protocol: read the command, drain
// length-prefixed chunks until the zero terminator, then answer with reply.
func fakeClamd(t *testing.T, reply string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				cmd, err := readUntilNUL(c)
				if err != nil {
					return
				}
				if strings.Contains(cmd, "INSTREAM") {
					if err := drainChunks(c); err != nil {
						return
					}
				}
				_, _ = c.Write([]byte(reply + "\x00"))
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func readUntilNUL(c net.Conn) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := c.Read(buf)
		if n > 0 {
			if buf[0] == 0 {
				return sb.String(), nil
			}
			sb.WriteByte(buf[0])
		}
		if err != nil {
			return sb.String(), err
		}
	}
}

func drainChunks(c net.Conn) error {
	var hdr [4]byte
	for {
		if _, err := io.ReadFull(c, hdr[:]); err != nil {
			return err
		}
		size := binary.BigEndian.Uint32(hdr[:])
		if size == 0 {
			return nil
		}
		if _, err := io.CopyN(io.Discard, c, int64(size)); err != nil {
			return err
		}
	}
}

func TestScanClean(t *testing.T) {
	c := New(fakeClamd(t, "stream: OK"))
	res, err := c.Scan(context.Background(), strings.NewReader("harmless content"))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if res.Infected {
		t.Error("expected a clean verdict")
	}
}

func TestScanInfected(t *testing.T) {
	c := New(fakeClamd(t, "stream: Eicar-Test-Signature FOUND"))
	res, err := c.Scan(context.Background(), strings.NewReader("whatever"))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if !res.Infected {
		t.Fatal("expected an infected verdict")
	}
	if res.Signature != "Eicar-Test-Signature" {
		t.Errorf("Signature = %q, want %q", res.Signature, "Eicar-Test-Signature")
	}
}

func TestScanErrorReplyIsNotClean(t *testing.T) {
	// The important property: a clamd-side failure must surface as an error,
	// never as Infected:false — otherwise an unscanned file reads as clean.
	c := New(fakeClamd(t, "INSTREAM size limit exceeded. ERROR"))
	_, err := c.Scan(context.Background(), strings.NewReader("too big"))
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, ErrStreamLimit) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestScanLargeBodyIsChunked(t *testing.T) {
	// Larger than one chunk, so the loop's multi-chunk path is exercised.
	c := New(fakeClamd(t, "stream: OK"))
	body := strings.Repeat("a", chunkSize*2+123)
	res, err := c.Scan(context.Background(), strings.NewReader(body))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if res.Infected {
		t.Error("expected a clean verdict")
	}
}

func TestScanUnreachable(t *testing.T) {
	// Port 1 on loopback: nothing listens there.
	c := New("127.0.0.1:1")
	_, err := c.Scan(context.Background(), strings.NewReader("x"))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestNotConfigured(t *testing.T) {
	c := New("")
	if c.Configured() {
		t.Fatal("empty address must not count as configured")
	}
	if _, err := c.Scan(context.Background(), strings.NewReader("x")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestPing(t *testing.T) {
	c := New(fakeClamd(t, "PONG"))
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestParseVerdict(t *testing.T) {
	tests := []struct {
		reply    string
		infected bool
		sig      string
		wantErr  bool
	}{
		{reply: "stream: OK"},
		{reply: "stream: Win.Test.EICAR_HDB-1 FOUND", infected: true, sig: "Win.Test.EICAR_HDB-1"},
		{reply: "some nonsense", wantErr: true},
		{reply: "", wantErr: true},
	}
	for _, tt := range tests {
		res, err := parseVerdict(tt.reply)
		if tt.wantErr {
			if err == nil {
				t.Errorf("%q: expected an error", tt.reply)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: unexpected error %v", tt.reply, err)
			continue
		}
		if res.Infected != tt.infected || res.Signature != tt.sig {
			t.Errorf("%q: got %+v, want infected=%v sig=%q", tt.reply, res, tt.infected, tt.sig)
		}
	}
}

// fakeClamdLimiting enforces an INSTREAM size limit the way clamd does: once the cumulative size
// passes it, the reply is the size-limit error and the connection closes.
func fakeClamdLimiting(t *testing.T, limit int64) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				cmd, err := readUntilNUL(c)
				if err != nil || !strings.Contains(cmd, "INSTREAM") {
					return
				}
				var hdr [4]byte
				var total int64
				for {
					if _, err := io.ReadFull(c, hdr[:]); err != nil {
						return // the probe gave up mid-stream: no verdict, no scan
					}
					size := binary.BigEndian.Uint32(hdr[:])
					if size == 0 {
						_, _ = c.Write([]byte("stream: OK\x00"))
						return
					}
					if _, err := io.CopyN(io.Discard, c, int64(size)); err != nil {
						return
					}
					total += int64(size)
					if total > limit {
						_, _ = c.Write([]byte("INSTREAM size limit exceeded. ERROR\x00"))
						return
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().String()
}

// ClamAV 1.x answers "INSTREAM size limit exceeded. ERROR" and immediately closes while
// the client's later chunks are still unread in its receive queue, so the kernel sends RST.
func TestScanStreamLimitWithTCPReset(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if _, err := readUntilNUL(conn); err != nil {
			return
		}
		var hdr [4]byte
		for i := 0; i < 2; i++ {
			if _, err := io.ReadFull(conn, hdr[:]); err != nil {
				return
			}
			if _, err := io.CopyN(io.Discard, conn, int64(binary.BigEndian.Uint32(hdr[:]))); err != nil {
				return
			}
		}
		_, _ = conn.Write([]byte("INSTREAM size limit exceeded. ERROR\x00"))
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetLinger(0)
		}
	}()

	c := New(ln.Addr().String())
	_, err = c.Scan(context.Background(), bytes.NewReader(make([]byte, 4<<20)))
	if !errors.Is(err, ErrStreamLimit) {
		t.Fatalf("RST after size-limit verdict must still be ErrStreamLimit, got: %v", err)
	}
}

func TestNewTimeoutFromEnv(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want time.Duration
	}{
		{"", DefaultTimeout},
		{"120", 120 * time.Second},
		{"90s", 90 * time.Second},
		{"bad", DefaultTimeout},
		{"-5", DefaultTimeout},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Setenv("QUESTS_CLAMAV_TIMEOUT", tc.raw)
			if got := New("127.0.0.1:3310").Timeout; got != tc.want {
				t.Fatalf("Timeout = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDialUsesDefaultTimeoutWhenZero(t *testing.T) {
	c := &Client{Addr: fakeClamd(t, "PONG")}
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping with zero Timeout: %v", err)
	}
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

func TestScanPropagatesReaderError(t *testing.T) {
	want := errors.New("disk read failed")
	c := New(fakeClamd(t, "stream: OK"))
	if _, err := c.Scan(context.Background(), failingReader{err: want}); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestVerdictAfterWriteError(t *testing.T) {
	writeErr := errors.New("broken pipe")
	t.Run("size limit verdict", func(t *testing.T) {
		client, server := net.Pipe()
		defer client.Close()
		go func() {
			defer server.Close()
			_, _ = server.Write([]byte("INSTREAM size limit exceeded. ERROR\x00"))
		}()
		if _, err := verdictAfterWriteError(client, writeErr); !errors.Is(err, ErrStreamLimit) {
			t.Fatalf("err = %v, want ErrStreamLimit", err)
		}
	})
	t.Run("infected verdict", func(t *testing.T) {
		client, server := net.Pipe()
		defer client.Close()
		go func() {
			defer server.Close()
			_, _ = server.Write([]byte("stream: Eicar-Test-Signature FOUND\x00"))
		}()
		res, err := verdictAfterWriteError(client, writeErr)
		if err != nil || !res.Infected || res.Signature != "Eicar-Test-Signature" {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})
	t.Run("no verdict falls back to write error", func(t *testing.T) {
		client, server := net.Pipe()
		defer client.Close()
		_ = server.Close()
		if _, err := verdictAfterWriteError(client, writeErr); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "broken pipe") {
			t.Fatalf("err = %v, want ErrUnavailable wrapping write error", err)
		}
	})
}

type readStep struct {
	data string
	err  error
}

type scriptedConn struct {
	steps []readStep
	i     int
}

func (s *scriptedConn) Read(p []byte) (int, error) {
	if s.i >= len(s.steps) {
		return 0, io.EOF
	}
	st := s.steps[s.i]
	s.i++
	n := copy(p, st.data)
	return n, st.err
}
func (s *scriptedConn) Write(p []byte) (int, error) { return len(p), nil }
func (s *scriptedConn) Close() error                { return nil }
func (s *scriptedConn) LocalAddr() net.Addr         { return nil }
func (s *scriptedConn) RemoteAddr() net.Addr        { return nil }
func (s *scriptedConn) SetDeadline(time.Time) error { return nil }
func (s *scriptedConn) SetReadDeadline(time.Time) error {
	return nil
}
func (s *scriptedConn) SetWriteDeadline(time.Time) error { return nil }

func TestReadResponseEdgeCases(t *testing.T) {
	t.Run("unterminated reply before RST is kept", func(t *testing.T) {
		conn := &scriptedConn{steps: []readStep{{data: "stream: OK", err: syscall.ECONNRESET}}}
		resp, err := readResponse(conn)
		if err != nil || resp != "stream: OK" {
			t.Fatalf("resp=%q err=%v", resp, err)
		}
	})
	t.Run("immediate RST without bytes is unavailable", func(t *testing.T) {
		conn := &scriptedConn{steps: []readStep{{err: syscall.ECONNRESET}}}
		if _, err := readResponse(conn); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	})
	t.Run("reply too long", func(t *testing.T) {
		client, server := net.Pipe()
		defer client.Close()
		go func() {
			defer server.Close()
			_, _ = server.Write(bytes.Repeat([]byte("x"), 5000))
		}()
		if _, err := readResponse(client); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	})
}

func TestStreamOverLimit(t *testing.T) {
	addr := fakeClamdLimiting(t, 1<<20)
	c := New(addr)
	over, err := c.StreamOverLimit(context.Background(), 4<<20)
	if err != nil || !over {
		t.Fatalf("4M into a 1M limit: over=%v err=%v", over, err)
	}
	over, err = c.StreamOverLimit(context.Background(), 1<<20)
	if err != nil || over {
		t.Fatalf("exactly the limit fits: over=%v err=%v", over, err)
	}
	over, err = c.StreamOverLimit(context.Background(), 1<<10)
	if err != nil || over {
		t.Fatalf("small stream fits: over=%v err=%v", over, err)
	}
}

// A silent clamd that never replies must not hang the probe: all bytes went through, no rejection.
func TestStreamOverLimitSilentClamd(t *testing.T) {
	c := New(fakeClamd(t, "never reached"))
	over, err := c.StreamOverLimit(context.Background(), 1<<10)
	if err != nil || over {
		t.Fatalf("pass verdict: over=%v err=%v", over, err)
	}
}

func TestStreamOverLimitUnavailable(t *testing.T) {
	c := New("127.0.0.1:1")
	if _, err := c.StreamOverLimit(context.Background(), 1<<10); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("dead clamd: %v", err)
	}
}

// A clamd that hangs up mid-stream without a verdict is ambiguous: the probe must error out,
// never answer "fits" (a silent failure would mask a real warn).
func TestStreamOverLimitSilentHangupIsError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		cmd, err := readUntilNUL(conn)
		if err != nil || !strings.Contains(cmd, "INSTREAM") {
			return
		}
		var hdr [4]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil { // one chunk is enough
			return
		}
		_, _ = io.CopyN(io.Discard, conn, int64(binary.BigEndian.Uint32(hdr[:])))
		// no verdict, just hang up (deferred Close)
	}()
	c := New(ln.Addr().String())
	c.Timeout = 3 * time.Second
	if _, err := c.StreamOverLimit(context.Background(), 16<<20); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("hangup without a verdict: %v", err)
	}
}
