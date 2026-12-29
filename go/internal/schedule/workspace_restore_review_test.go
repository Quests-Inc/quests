package schedule

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/quests-inc/quests/go/internal/knowledge"
	"github.com/quests-inc/quests/go/internal/platform/webdav"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

func TestReviewWorkspaceRestoredDuringPurgeKeepsFiles(t *testing.T) {
	st := openEmitSpecDB(t)
	u, err := st.Identity.CreateUser("restore-review", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := st.Identity.CreateWorkspace(t.Context(), u.ID, "Restored workspace")
	if err != nil {
		t.Fatal(err)
	}
	wctx := wsctx.With(t.Context(), ws.ID)
	n, err := st.Knowledge.CreateNote(wctx, knowledge.Note{Title: "test note"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.Knowledge.CreateAttachment(wctx, knowledge.Attachment{OwnerType: "note", OwnerID: n.ID, Filename: "test.txt", WebDAVPath: "test/file", ScanStatus: "clean"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.DB.Exec(`UPDATE workspace SET deleted_at=now()-interval '31 days' WHERE id=?`, ws.ID); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	file := filepath.Join(root, "repositories", strconv.FormatInt(ws.ID, 10), "test.txt")
	if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte("test data"), 0600); err != nil {
		t.Fatal(err)
	}
	restored := make(chan error, 1)
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" {
			w.WriteHeader(405)
			return
		}
		// Model a host restore after the purge selected this workspace, but
		// before the remote deletion completed and local files were removed.
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		restored <- st.Identity.RestoreWorkspace(ctx, ws.ID)
		w.WriteHeader(204)
	}))
	defer dav.Close()
	wd := webdav.New(dav.URL, "", "")
	wd.HTTP.Timeout = 3 * time.Second
	PurgeDueWorkspaces(t.Context(), st, wd, root)
	select {
	case restoreErr := <-restored:
		if restoreErr != nil {
			return
		} // Serializing restoration against purge is valid.
	default:
		t.Fatal("fixture did not reach file cleanup")
	}
	if _, err = st.Identity.GetWorkspace(t.Context(), ws.ID); err != nil {
		t.Fatalf("successful restore lost workspace: %v", err)
	}
	if _, err = os.Stat(file); err != nil {
		t.Fatalf("successfully restored workspace lost its local file: %v", err)
	}
}
