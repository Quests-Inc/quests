package httpx

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSafeIconName(t *testing.T) {
	good := []string{"1.svg", "1-c1ffc6af.webp", "icon_10.PNG", "a.b-c_d.gif"}
	bad := []string{"", "../etc/passwd", "a/b.svg", `a\b`, "1 svg", "и.md", "1.svg\x00"}
	for _, n := range good {
		if !SafeIconName(n) {
			t.Errorf("SafeIconName(%q) = false, want true", n)
		}
	}
	for _, n := range bad {
		if SafeIconName(n) {
			t.Errorf("SafeIconName(%q) = true, want false", n)
		}
	}
}

func TestIconExt(t *testing.T) {
	cases := []struct{ ct, name, want string }{
		{"image/jpeg", "x", ".jpg"},
		{"image/png", "a.jpg", ".jpg"},
		{"image/png", "a.jpeg", ".jpg"},
		{"image/png", "a.webp", ".webp"},
		{"image/gif", "x", ".gif"},
		{"image/png", "x.svg", ".svg"},
		{"image/svg+xml", "x", ".svg"},
		{"application/octet-stream", "x.bin", ".png"},
	}
	for _, c := range cases {
		if got := IconExt(c.ct, c.name); got != c.want {
			t.Errorf("IconExt(%q, %q) = %q, want %q", c.ct, c.name, got, c.want)
		}
	}
}

// multipartBody builds a multipart/form-data request with one file part.
func multipartBody(t *testing.T, field, filename, ctype string, content []byte) (*httptest.ResponseRecorder, *http.Request) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	r := httptest.NewRequest("POST", "/icon", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	return httptest.NewRecorder(), r
}

func TestIconUpload(t *testing.T) {
	w, r := multipartBody(t, "file", "icon.svg", "image/svg+xml", []byte("<svg/>"))
	raw, ext, ok := IconUpload(w, r)
	if !ok || !bytes.Equal(raw, []byte("<svg/>")) || ext != ".svg" {
		t.Fatalf("ok=%v ext=%q raw=%q", ok, ext, raw)
	}
}

func TestIconUploadRejects(t *testing.T) {
	// Not multipart at all.
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/icon", strings.NewReader("x"))
	if _, _, ok := IconUpload(w, r); ok || w.Code != 400 {
		t.Fatalf("plain body: ok=%v code=%d", ok, w.Code)
	}
	// Multipart without the file field.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("other", "value")
	_ = mw.Close()
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/icon", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if _, _, ok := IconUpload(w, r); ok || w.Code != 400 {
		t.Fatalf("no file: ok=%v code=%d", ok, w.Code)
	}
	// Empty file.
	w, r = multipartBody(t, "file", "icon.png", "image/png", nil)
	if _, _, ok := IconUpload(w, r); ok || w.Code != 400 {
		t.Fatalf("empty: ok=%v code=%d", ok, w.Code)
	}
	// Too large (over 512 KiB).
	w, r = multipartBody(t, "file", "icon.png", "image/png", make([]byte, 512*1024+2))
	if _, _, ok := IconUpload(w, r); ok || w.Code != 400 {
		t.Fatalf("oversize: ok=%v code=%d", ok, w.Code)
	}
}
