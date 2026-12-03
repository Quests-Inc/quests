package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/quests-inc/quests/go/internal/platform/egress"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeBrowseEgress answers the three view endpoints and the per-entry commit calls,
// recording everything so a test can count what one browse actually costs.
type fakeBrowseEgress struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeBrowseEgress) Do(_ context.Context, in egress.Request) (*egress.Result, error) {
	if in.Budget != egress.BudgetRepositories {
		return nil, fmt.Errorf("repository used script budget")
	}
	f.mu.Lock()
	f.calls = append(f.calls, in.URL)
	f.mu.Unlock()
	var body string
	switch {
	case strings.Contains(in.URL, "/branches"):
		body = `[{"name":"main"}]`
	case strings.Contains(in.URL, "/git/trees"):
		body = `{"truncated":false,"tree":[{"path":"hello.txt","type":"blob","sha":"h1"},{"path":"docs","type":"tree","sha":"d1"}]}`
	case strings.Contains(in.URL, "/commits"):
		if strings.Contains(in.URL, "path=") {
			body = `[{"sha":"c1","commit":{"message":"For this entry","author":{"name":"A"},"committer":{"date":"2026-12-04"}}}]`
		} else {
			body = `[{"sha":"abcd","commit":{"message":"Hello","author":{"name":"A","date":"2026-12-03"},"committer":{"date":"2026-12-04"}}}]`
		}
	default:
		return nil, fmt.Errorf("unexpected %s", in.URL)
	}
	return &egress.Result{Status: 200, Body: []byte(body)}, nil
}

func (f *fakeBrowseEgress) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// The tree must reach the client without waiting for the per-entry commits: the plain browse
// answers with the three view calls only, and ?entries=1 brings the slow times separately.
func TestBrowseEntriesAreASeparateRequest(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	s.DataDir = t.TempDir()
	// The API role cannot grant itself outgoing HTTP: the administrator does it as the database owner.
	owner, err := sql.Open("pgx", s.Store.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := owner.Exec(`INSERT INTO egress_grant (workspace_id, enabled, updated_at) VALUES (1, 1, now())`); err != nil {
		t.Fatal(err)
	}
	eg := &fakeBrowseEgress{}
	handler := s.repositoryHTTP()
	handler.Quota = 100000
	handler.Egress = eg
	mux := http.NewServeMux()
	handler.Register(mux)
	server := httptest.NewServer(s.withWorkspace(mux))
	defer server.Close()
	// Requests must go through THIS mux: it carries the handler with the fake egress.
	// s.Handler() would rebuild the wiring with the server's own (nil) client.
	call := func(method, path, body string, want int) map[string]any {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			raw, _ := io.ReadAll(resp.Body)
			t.Fatalf("%s %s = %d %s", method, path, resp.StatusCode, raw)
		}
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	made := call("POST", "/api/repositories", `{"title":"Slow times","kind":"github","url":"https://github.com/team/repo"}`, 201)
	base := "/api/repositories/" + strconv.Itoa(int(made["id"].(float64)))

	view := call("GET", base+"/browse", "", 200)
	tree, _ := view["tree"].([]any)
	if len(tree) != 2 {
		t.Fatalf("tree: %v", view)
	}
	for _, raw := range tree {
		if entry, _ := raw.(map[string]any); entry["last_commit"] != nil {
			t.Fatalf("first response must not block on entry commits: %v", entry)
		}
	}
	calls := eg.snapshot()
	if len(calls) != 3 {
		t.Fatalf("plain browse made %d provider calls: %v", len(calls), calls)
	}
	for _, u := range calls {
		if strings.Contains(u, "path=") {
			t.Fatalf("plain browse fetched entry commits: %s", u)
		}
	}

	times := call("GET", base+"/browse?entries=1", "", 200)
	tree, _ = times["tree"].([]any)
	if len(tree) != 2 {
		t.Fatalf("entries tree: %v", times)
	}
	for _, raw := range tree {
		entry, _ := raw.(map[string]any)
		last, _ := entry["last_commit"].(map[string]any)
		if last == nil || last["title"] != "For this entry" {
			t.Fatalf("entries response lacks times: %v", entry)
		}
	}
	calls = eg.snapshot()
	if len(calls) != 5 { // the cached view calls are not re-fetched
		t.Fatalf("entries browse refetched the view: %v", calls)
	}
	pathCalls := 0
	for _, u := range calls[3:] {
		if strings.Contains(u, "path=") {
			pathCalls++
		}
	}
	if pathCalls != 2 {
		t.Fatalf("expected one commit call per entry: %v", calls[3:])
	}
}
