package knowledgehttp_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/quests-inc/quests/go/internal/knowledge"
	knowledgehttp "github.com/quests-inc/quests/go/internal/knowledge/http"
	"github.com/quests-inc/quests/go/internal/platform/clamav"
	"github.com/quests-inc/quests/go/internal/platform/pgtest"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

func startFakeClamAV(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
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
				// Read until "zINSTREAM\x00" then consume length-prefixed chunks until 0.
				buf := make([]byte, 4096)
				var pending []byte
				for {
					n, err := c.Read(buf)
					if n > 0 {
						pending = append(pending, buf[:n]...)
						if bytes.HasPrefix(pending, []byte("zINSTREAM\x00")) {
							rest := pending[len("zINSTREAM\x00"):]
							for {
								for len(rest) < 4 {
									m, rerr := c.Read(buf)
									if m > 0 {
										rest = append(rest, buf[:m]...)
									}
									if rerr != nil {
										return
									}
								}
								sz := binary.BigEndian.Uint32(rest[:4])
								rest = rest[4:]
								if sz == 0 {
									_, _ = c.Write([]byte("stream: OK\x00"))
									return
								}
								for uint32(len(rest)) < sz {
									m, rerr := c.Read(buf)
									if m > 0 {
										rest = append(rest, buf[:m]...)
									}
									if rerr != nil {
										return
									}
								}
								rest = rest[sz:]
							}
						}
					}
					if err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func startMemWebDAV(t *testing.T) (*httptest.Server, map[string][]byte, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	files := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			files[p] = b
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			mu.Lock()
			b, ok := files[p]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(b)))
			_, _ = w.Write(b)
		case http.MethodHead:
			mu.Lock()
			b, ok := files[p]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(b)))
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			mu.Lock()
			_, ok := files[p]
			delete(files, p)
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, files, &mu
}

func multipartReq(t *testing.T, method, url, filename string, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, url, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(wsctx.With(req.Context(), 1))
	return req
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestAttachmentSHA256DuplicateConfirmAndPrune(t *testing.T) {
	ctx := context.Background()
	db := pgtest.New(t)
	st := &knowledge.Store{DB: db}
	davSrv, files, mu := startMemWebDAV(t)
	clamAddr := startFakeClamAV(t)

	h := &knowledgehttp.Handler{
		Store:          st,
		WebDAV:         webdav.New(davSrv.URL, "", ""),
		ClamAV:         clamav.New(clamAddr),
		MaxUploadBytes: 10 << 20,
		Quota:          func() int64 { return 0 },
		OwnerExists:    func(context.Context, string, int64) (bool, error) { return true, nil },
		LogEvent:       func(context.Context, knowledgehttp.ChangeEvent) {},
	}
	mux := http.NewServeMux()
	h.RegisterAttachments(mux)

	// 1. Upload v1
	v1Data := []byte("hello world version one")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, multipartReq(t, "POST", "/api/workspaces/1/attachments", "doc.txt", v1Data))
	if rr.Code != 201 {
		t.Fatalf("upload v1: want 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &created)
	if created.ID == 0 {
		t.Fatalf("expected attachment id, got %s", rr.Body.String())
	}

	revs, err := st.ListAttachmentRevisions(ctx, created.ID)
	if err != nil || len(revs) != 1 || revs[0].SHA256 != shaHex(v1Data) {
		t.Fatalf("expected 1 rev with sha256=%s, got err=%v revs=%+v", shaHex(v1Data), err, revs)
	}

	// 2. Upload v2 (different content, similar size, same MIME)
	v2Data := []byte("hello world version two")
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, multipartReq(t, "POST", fmt.Sprintf("/api/workspaces/1/attachments/%d/revisions", created.ID), "doc.txt", v2Data))
	if rr.Code != 201 {
		t.Fatalf("upload v2: want 201, got %d: %s", rr.Code, rr.Body.String())
	}

	// 3. Upload duplicate of non-current v1 -> should rotate to v1 without creating v3
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, multipartReq(t, "POST", fmt.Sprintf("/api/workspaces/1/attachments/%d/revisions", created.ID), "doc.txt", v1Data))
	if rr.Code != 200 {
		t.Fatalf("duplicate v1: want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var dupResp struct {
		Duplicate         bool `json:"duplicate"`
		DuplicateRevision int  `json:"duplicate_revision"`
		Switched          bool `json:"switched"`
		Revision          int  `json:"revision"`
		RevisionCount     int  `json:"revision_count"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &dupResp)
	if !dupResp.Duplicate || dupResp.DuplicateRevision != 1 || !dupResp.Switched || dupResp.Revision != 1 || dupResp.RevisionCount != 2 {
		t.Fatalf("unexpected dup response: %+v", dupResp)
	}

	// 4. Upload duplicate of current v1 -> switched=false
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, multipartReq(t, "POST", fmt.Sprintf("/api/workspaces/1/attachments/%d/revisions", created.ID), "doc.txt", v1Data))
	if rr.Code != 200 {
		t.Fatalf("duplicate current v1: want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &dupResp)
	if !dupResp.Duplicate || dupResp.Switched {
		t.Fatalf("expected duplicate with switched=false, got %+v", dupResp)
	}

	// 5. Upload suspicious v3 (>3x size) without confirm -> 409 confirmation_required
	v3Data := bytes.Repeat([]byte("A"), 200)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, multipartReq(t, "POST", fmt.Sprintf("/api/workspaces/1/attachments/%d/revisions", created.ID), "doc.txt", v3Data))
	if rr.Code != http.StatusConflict {
		t.Fatalf("suspicious v3: want 409, got %d: %s", rr.Code, rr.Body.String())
	}
	var warnResp struct {
		ConfirmationRequired bool     `json:"confirmation_required"`
		Reasons              []string `json:"reasons"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &warnResp)
	if !warnResp.ConfirmationRequired || len(warnResp.Reasons) == 0 || warnResp.Reasons[0] != "size_ratio" {
		t.Fatalf("unexpected confirm response: %+v", warnResp)
	}

	// 6. Re-upload suspicious v3 with ?confirm=1 -> 201 Created
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, multipartReq(t, "POST", fmt.Sprintf("/api/workspaces/1/attachments/%d/revisions?confirm=1", created.ID), "doc.txt", v3Data))
	if rr.Code != 201 {
		t.Fatalf("confirmed v3: want 201, got %d: %s", rr.Code, rr.Body.String())
	}

	// 7. ListAllAttachments returns accurate batched revision_count = 3
	all, err := st.ListAllAttachments(ctx)
	if err != nil || len(all) != 1 || all[0].RevisionCount != 3 {
		t.Fatalf("expected 1 attachment with revision_count=3, got err=%v all=%+v", err, all)
	}

	// 8. Prune old versions -> deletes v1 and v2 from DB and WebDAV, keeps v3
	rr = httptest.NewRecorder()
	req := httptest.NewRequest("DELETE", fmt.Sprintf("/api/workspaces/1/attachments/%d/revisions", created.ID), nil)
	req = req.WithContext(wsctx.With(req.Context(), 1))
	mux.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("prune: want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var pruneResp struct {
		Deleted int `json:"deleted"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &pruneResp)
	if pruneResp.Deleted != 2 {
		t.Fatalf("prune: want deleted=2, got %+v", pruneResp)
	}
	mu.Lock()
	leftFiles := len(files)
	mu.Unlock()
	if leftFiles != 1 {
		t.Fatalf("expected 1 file left on webdav, got %d", leftFiles)
	}
	revs, _ = st.ListAttachmentRevisions(ctx, created.ID)
	if len(revs) != 1 || revs[0].Revision != 3 || revs[0].SHA256 != shaHex(v3Data) {
		t.Fatalf("expected only v3 left in DB, got %+v", revs)
	}
}
