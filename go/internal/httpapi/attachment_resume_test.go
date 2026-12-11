package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func uploadTestAttachment(t *testing.T, h http.Handler, qid int64, name string, body []byte) (int64, string) {
	t.Helper()
	w := postFile(t, h, fmt.Sprintf("/api/quests/%d/attachments", qid), name, "", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("upload = %d %s", w.Code, w.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	return int64(created["id"].(float64)), fmt.Sprintf("/api/quests/%d/attachments/%d", qid, int64(created["id"].(float64)))
}

func TestAttachmentDownloadResume(t *testing.T) {
	dav := newFakeDAV()
	t.Cleanup(dav.Close)
	clam := fakeClamd(t, "stream: OK")
	s := newAttachmentServer(t, dav.URL, clam, 0)
	qid := seedQuest(t, s)
	h := s.Handler()

	payload := make([]byte, 64)
	for i := range payload {
		payload[i] = byte('A' + i%26)
	}
	_, url := uploadTestAttachment(t, h, qid, "big.bin", payload)

	full := httptest.NewRecorder()
	h.ServeHTTP(full, httptest.NewRequest(http.MethodGet, url, nil))
	if full.Code != 200 || !bytes.Equal(full.Body.Bytes(), payload) {
		t.Fatalf("full = %d len=%d", full.Code, full.Body.Len())
	}
	etag := full.Header().Get("ETag")
	if etag == "" || full.Header().Get("Accept-Ranges") != "bytes" || full.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("missing resume headers: etag=%q ranges=%q accel=%q", etag, full.Header().Get("Accept-Ranges"), full.Header().Get("X-Accel-Buffering"))
	}

	cases := []struct {
		name      string
		headers   map[string]string
		wantCode  int
		wantBody  []byte
		wantRange string
	}{
		{"slice", map[string]string{"Range": "bytes=10-19"}, 206, payload[10:20], "bytes 10-19/64"},
		{"resume tail", map[string]string{"Range": "bytes=60-"}, 206, payload[60:], "bytes 60-63/64"},
		{"suffix", map[string]string{"Range": "bytes=-8"}, 206, payload[56:], "bytes 56-63/64"},
		{"if-range match", map[string]string{"Range": "bytes=0-3", "If-Range": etag}, 206, payload[:4], "bytes 0-3/64"},
		{"if-range stale sends full", map[string]string{"Range": "bytes=0-3", "If-Range": `"old"`}, 200, payload, ""},
		{"past end", map[string]string{"Range": "bytes=100-"}, 416, nil, "bytes */64"},
		{"not modified", map[string]string{"If-None-Match": etag}, 304, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, url, nil)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.wantCode || !bytes.Equal(w.Body.Bytes(), tc.wantBody) {
				t.Fatalf("got %d %q, want %d %q", w.Code, w.Body.Bytes(), tc.wantCode, tc.wantBody)
			}
			if cr := w.Header().Get("Content-Range"); cr != tc.wantRange {
				t.Fatalf("Content-Range = %q, want %q", cr, tc.wantRange)
			}
		})
	}
}

func TestAttachmentDownloadSlicesWhenDAVIgnoresRange(t *testing.T) {
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			_, _ = io.WriteString(w, "0123456789")
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(dav.Close)
	clam := fakeClamd(t, "stream: OK")
	s := newAttachmentServer(t, dav.URL, clam, 0)
	qid := seedQuest(t, s)
	h := s.Handler()
	_, url := uploadTestAttachment(t, h, qid, "a.bin", []byte("0123456789"))

	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Range", "bytes=4-6")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 206 || w.Body.String() != "456" || w.Header().Get("Content-Range") != "bytes 4-6/10" {
		t.Fatalf("fallback slice = %d %q cr=%q", w.Code, w.Body.String(), w.Header().Get("Content-Range"))
	}
}

func TestAttachmentUploadHugeContentLengthIs413(t *testing.T) {
	dav := newFakeDAV()
	t.Cleanup(dav.Close)
	clam := fakeClamd(t, "stream: OK")
	s := newAttachmentServer(t, dav.URL, clam, 1<<20)
	qid := seedQuest(t, s)

	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/quests/%d/attachments", qid), strings.NewReader("x"))
	req.ContentLength = 5 << 20
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "1 MB") {
		t.Fatalf("status = %d body %s", w.Code, w.Body.String())
	}
}
