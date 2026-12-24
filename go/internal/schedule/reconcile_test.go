package schedule

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/quests-inc/quests/go/internal/platform/health"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
)

func TestReconcileAndVerifiedArchive(t *testing.T) {
	good := []byte("clean file bytes")
	goodSum := sha256.Sum256(good)
	goodHex := hex.EncodeToString(goodSum[:])

	bad := []byte("corrupted bytes!")
	files := map[string][]byte{
		"attachments/note-1/good.txt":   good,
		"attachments/note-1/bad.txt":    bad,
		"attachments/note-1/orphan.txt": []byte("leftover"),
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.Trim(strings.TrimPrefix(r.URL.Path, "/"), "/")
		switch r.Method {
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusMultiStatus)
			if p == "attachments" {
				_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><multistatus xmlns="DAV:">`+
					`<response><href>/attachments/</href><propstat><prop><resourcetype><collection/></resourcetype></prop></propstat></response>`+
					`<response><href>/attachments/note-1/</href><propstat><prop><resourcetype><collection/></resourcetype></prop></propstat></response>`+
					`</multistatus>`)
				return
			}
			if p == "attachments/note-1" {
				_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><multistatus xmlns="DAV:">`+
					`<response><href>/attachments/note-1/</href><propstat><prop><resourcetype><collection/></resourcetype></prop></propstat></response>`+
					`<response><href>/attachments/note-1/good.txt</href><propstat><prop><resourcetype/></prop></propstat></response>`+
					`<response><href>/attachments/note-1/bad.txt</href><propstat><prop><resourcetype/></prop></propstat></response>`+
					`<response><href>/attachments/note-1/orphan.txt</href><propstat><prop><resourcetype/></prop></propstat></response>`+
					`</multistatus>`)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case http.MethodGet:
			b, ok := files[p]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(b)))
			_, _ = w.Write(b)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	wd := webdav.New(srv.URL, "", "")
	objs := []backupObject{
		{Path: "attachments/note-1/good.txt", SHA256: goodHex},
		{Path: "attachments/note-1/bad.txt", SHA256: strings.Repeat("0", 64)},
		{Path: "attachments/note-1/missing.txt", SHA256: ""},
	}
	archivePath := filepath.Join(t.TempDir(), "att.tar.zst")
	stats, err := buildAttachmentsArchiveVerified(context.Background(), wd, objs, archivePath)
	if err != nil {
		t.Fatalf("buildAttachmentsArchiveVerified: %v", err)
	}
	if stats.Missing != 1 || stats.Mismatches != 1 {
		t.Fatalf("want missing=1 mismatches=1, got %+v", stats)
	}

	// Verify sha256sums.txt is written into the archive.
	f, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	foundManifest := ""
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Name == "sha256sums.txt" {
			b, _ := io.ReadAll(tr)
			foundManifest = string(b)
		}
	}
	if !strings.Contains(foundManifest, goodHex+"  attachments/note-1/good.txt") {
		t.Fatalf("manifest missing good.txt hash: %q", foundManifest)
	}

	reg := health.New()
	rep := reconcileStorage(context.Background(), wd, objs, stats, reg)
	if rep.Orphans != 1 || rep.Missing != 1 || rep.Mismatches != 1 {
		t.Fatalf("unexpected reconcile report: %+v", rep)
	}
	snap := reg.Snapshot()
	stComp := snap["storage"].(map[string]any)
	if stComp["status"] != "warn" {
		t.Fatalf("expected storage probe warn, got %+v", stComp)
	}
}
