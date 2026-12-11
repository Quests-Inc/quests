package mcp

import (
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
)

func TestUploadFileStreamsExactMultipart(t *testing.T) {
	raw := bytes.Repeat([]byte("quest-file"), 20_000)
	file := filepath.Join(t.TempDir(), "Методичка_V8.docx")
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var gotLen int64
	var gotBody []byte
	var gotComment string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/workspaces" {
			_, _ = io.WriteString(w, `{"workspaces":[]}`)
			return
		}
		gotLen = r.ContentLength
		body, _ := io.ReadAll(r.Body)
		ct := r.Header.Get("Content-Type")
		_, params, err := mime.ParseMediaType(ct)
		if err != nil {
			t.Errorf("content-type: %v", err)
			return
		}
		mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		form, err := mr.ReadForm(1 << 20)
		if err != nil {
			t.Errorf("multipart: %v", err)
			return
		}
		gotComment = form.Value["comment"][0]
		f, _ := form.File["file"][0].Open()
		gotBody, _ = io.ReadAll(f)
		_ = f.Close()
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":7,"filename":"Методичка_V8.docx","scan_status":"clean"}`)
	}))
	t.Cleanup(ts.Close)

	c := NewClient(ts.URL, "tok")
	var out map[string]any
	if err := uploadFile(context.Background(), c, "/api/quests/650/attachments", file, map[string]string{"comment": "v8"}, &out); err != nil {
		t.Fatalf("uploadFile: %v", err)
	}
	if gotLen <= int64(len(raw)) || gotLen > int64(len(raw))+1024 {
		t.Fatalf("Content-Length = %d, file = %d", gotLen, len(raw))
	}
	if !bytes.Equal(gotBody, raw) || gotComment != "v8" || out["id"] != float64(7) {
		t.Fatalf("body len=%d comment=%q out=%v", len(gotBody), gotComment, out)
	}
}

func TestUploadRetriesWhenBodyNotFullySent(t *testing.T) {
	raw := bytes.Repeat([]byte("z"), 1<<20)
	file := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			var one [1]byte
			_, _ = r.Body.Read(one[:])
			panic(http.ErrAbortHandler)
		}
		body, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"ok":true,"received":`+strconv.Itoa(len(body))+`}`)
	}))
	t.Cleanup(ts.Close)

	c := NewClient(ts.URL, "")
	var out map[string]any
	err := c.Upload(context.Background(), http.MethodPost, "/api/quests/1/attachments", "application/octet-stream", int64(len(raw)),
		func() (io.ReadCloser, error) { return os.Open(file) }, &out)
	if err != nil {
		t.Fatalf("Upload after abort: %v", err)
	}
	if calls.Load() != 2 || out["received"] != float64(len(raw)) {
		t.Fatalf("calls=%d out=%v", calls.Load(), out)
	}
}
