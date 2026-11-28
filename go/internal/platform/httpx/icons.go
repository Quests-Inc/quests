package httpx

import (
	"io"
	"net/http"
	"strings"
)

// IconExt picks the file extension of an uploaded icon from its content type or name.
func IconExt(ct, filename string) string {
	name := strings.ToLower(filename)
	switch {
	case strings.Contains(ct, "jpeg"), strings.HasSuffix(name, ".jpg"), strings.HasSuffix(name, ".jpeg"):
		return ".jpg"
	case strings.Contains(ct, "webp"), strings.HasSuffix(name, ".webp"):
		return ".webp"
	case strings.Contains(ct, "gif"), strings.HasSuffix(name, ".gif"):
		return ".gif"
	case strings.Contains(ct, "svg"), strings.HasSuffix(name, ".svg"):
		return ".svg"
	default:
		return ".png"
	}
}

// IconUpload reads the multipart "file" of an icon upload: at most 512 KiB, like
// every entity icon. It answers 400 itself and returns ok=false when the upload
// is unusable; on ok the caller writes the bytes and stores IconExt's name.
func IconUpload(w http.ResponseWriter, r *http.Request) (raw []byte, ext string, ok bool) {
	if err := r.ParseMultipartForm(600 << 10); err != nil {
		WriteErr(w, http.StatusBadRequest, "invalid multipart")
		return nil, "", false
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		WriteErr(w, http.StatusBadRequest, "file required")
		return nil, "", false
	}
	defer file.Close()
	raw, err = io.ReadAll(io.LimitReader(file, 512*1024+1))
	if err != nil || len(raw) == 0 || len(raw) > 512*1024 {
		WriteErr(w, http.StatusBadRequest, "icon too large or empty")
		return nil, "", false
	}
	return raw, IconExt(hdr.Header.Get("Content-Type"), hdr.Filename), true
}
