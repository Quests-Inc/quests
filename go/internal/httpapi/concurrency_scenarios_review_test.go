package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/quests-inc/quests/go/internal/execution"
	"github.com/quests-inc/quests/go/internal/graphdraft"
	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/knowledge"
)

// Calls start while writes to the selected fixture table are paused. Reading
// pg_blocking_pids ensures both reach the barrier before either can finish.
func reviewConcurrentCalls(t *testing.T, s *Server, table string, calls ...func(context.Context) error) []error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	admin, err := sql.Open("pgx", s.Store.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "LOCK TABLE "+table+" IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, len(calls))
	for _, call := range calls {
		go func(call func(context.Context) error) { done <- call(ctx) }(call)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int
		if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND cardinality(pg_blocking_pids(pid))>0`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count >= len(calls) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("calls did not reach the database barrier")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var results []error
	for range calls {
		results = append(results, <-done)
	}
	return results
}

func TestReviewConcurrentTagReplacementKeepsOneCompleteSet(t *testing.T) {
	for _, kind := range []string{"quest", "template"} {
		t.Run(kind, func(t *testing.T) {
			s := newAttachmentServer(t, "", "", 0)
			id := seedQuest(t, s)
			table := "quest_tag"
			set := s.Store.Journal.SetQuestTags
			if kind == "template" {
				res, err := s.Store.DB.Exec(`INSERT INTO questtemplate(title,created_at,updated_at) VALUES ('test',now(),now())`)
				if err != nil {
					t.Fatal(err)
				}
				id, err = res.LastInsertId()
				if err != nil {
					t.Fatal(err)
				}
				table, set = "template_tag", s.Store.Journal.SetTemplateTags
			}
			var ids []int64
			for i := 0; i < 2*journal.MaxTagsPerOwner; i++ {
				tag, err := s.Store.Journal.CreateTag(t.Context(), journal.TagCreate{Slug: fmt.Sprintf("tag-%d", i)})
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, tag.ID)
			}
			errs := reviewConcurrentCalls(t, s, table,
				func(ctx context.Context) error { return set(ctx, id, ids[:journal.MaxTagsPerOwner]) },
				func(ctx context.Context) error { return set(ctx, id, ids[journal.MaxTagsPerOwner:]) })
			for _, err := range errs {
				if err != nil {
					t.Fatal(err)
				}
			}
			var count int
			if err := s.Store.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != journal.MaxTagsPerOwner {
				t.Fatalf("two replacements produced %d tags instead of one %d-tag set", count, journal.MaxTagsPerOwner)
			}
		})
	}
}

func TestReviewDraftEditDuringCommitIsNotLost(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	h := s.Handler()
	op := addOp(t, h, "create_note", map[string]any{"fields": map[string]any{"title": "original draft"}})
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	base := s.routes()
	s.graphdraftHandler().API = func() http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "POST" && r.URL.Path == "/api/notes" {
				close(entered)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			base.ServeHTTP(w, r)
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/graph-draft/commit", nil).WithContext(ctx))
		done <- w.Code
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	code, _ := draftReq(t, h, "PUT", fmt.Sprintf("/api/graph-draft/ops/%d", op), map[string]any{"payload": map[string]any{"fields": map[string]any{"title": "edited draft"}}})
	close(release)
	if status := <-done; status != 200 {
		t.Fatalf("commit status=%d", status)
	}
	if code == 409 {
		return
	} // Explicit conflict preserves the caller's edit for retry.
	if code != 200 {
		t.Fatalf("edit status=%d", code)
	}
	var saved int
	if err := s.Store.DB.QueryRow(`SELECT count(*) FROM note WHERE title='edited draft'`).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	ops, err := s.Store.ListDraftOps(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	pending := false
	for _, op := range ops {
		pending = pending || strings.Contains(string(op.Payload), "edited draft")
	}
	if saved == 0 && !pending {
		t.Fatal("successful concurrent edit is absent from both saved notes and pending draft")
	}
}

func reviewPostCall(h http.Handler, path, body, cookie string) func(context.Context) error {
	return func(ctx context.Context) error {
		r := httptest.NewRequest("POST", path, strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.Header.Set("Cookie", SessionCookie+"="+cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code >= 500 {
			return fmt.Errorf("server status=%d", w.Code)
		}
		return nil
	}
}

func TestReviewConcurrentTokenCreationRespectsQuota(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	s.Auth, s.AuthRequired = s.Store.Identity, true
	u, err := s.Auth.CreateUser("reviewuser", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := s.Auth.CreateWorkspace(t.Context(), u.ID, "Review")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < identity.MaxUserTokens-1; i++ {
		if _, err = s.Auth.CreateAPIToken(u.ID, fmt.Sprintf("token-%d", i), ws.ID); err != nil {
			t.Fatal(err)
		}
	}
	cookie, _, err := s.Auth.CreateSession(u.ID, "review")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	errs := reviewConcurrentCalls(t, s, "apitoken", reviewPostCall(h, "/api/tokens", `{"name":"new-a"}`, cookie), reviewPostCall(h, "/api/tokens", `{"name":"new-b"}`, cookie))
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.Auth.CountUserTokens(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n > identity.MaxUserTokens {
		t.Fatalf("active tokens=%d exceeds limit=%d", n, identity.MaxUserTokens)
	}
}

func TestReviewConcurrentLayoutCreationRespectsQuota(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	for i := 0; i < graphdraft.MaxLayouts-1; i++ {
		if _, err := s.Store.CreateGraphLayout(t.Context(), fmt.Sprintf("layout-%d", i), json.RawMessage(`{}`)); err != nil {
			t.Fatal(err)
		}
	}
	h := s.Handler()
	errs := reviewConcurrentCalls(t, s, "graph_layout", reviewPostCall(h, "/api/graph-layouts", `{"title":"new-a","state":{}}`, ""), reviewPostCall(h, "/api/graph-layouts", `{"title":"new-b","state":{}}`, ""))
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.Store.CountGraphLayouts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if n > graphdraft.MaxLayouts {
		t.Fatalf("saved layouts=%d exceeds limit=%d", n, graphdraft.MaxLayouts)
	}
}

func TestReviewConcurrentDraftRootsInitializationKeepsSingleState(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	write := func(ctx context.Context) error { return s.Store.SetDraftRoots(ctx, json.RawMessage(`[]`)) }
	for _, err := range reviewConcurrentCalls(t, s, "graphdraft_state", write, write) {
		if err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.Store.DB.QueryRow(`SELECT count(*) FROM graphdraft_state WHERE layout_key=''`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("same draft scope has %d state rows after concurrent initialization", n)
	}
}

func TestReviewConcurrentNoteAppendPreservesBothFragments(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	n, err := s.Store.Knowledge.CreateNote(t.Context(), knowledge.Note{Title: "Append test", Description: "base"})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	appendText := func(text string) func(context.Context) error {
		return func(ctx context.Context) error {
			body, _ := json.Marshal(map[string]any{"description_insert": map[string]any{"text": text}})
			r := httptest.NewRequest("PATCH", fmt.Sprintf("/api/notes/%d", n.ID), strings.NewReader(string(body))).WithContext(ctx)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 {
				return fmt.Errorf("append status=%d", w.Code)
			}
			return nil
		}
	}
	for _, err := range reviewConcurrentCalls(t, s, "note", appendText(" fragment-a"), appendText(" fragment-b")) {
		if err != nil {
			t.Fatal(err)
		}
	}
	n, err = s.Store.Knowledge.GetNote(t.Context(), n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(n.Description, "fragment-a") || !strings.Contains(n.Description, "fragment-b") {
		t.Fatalf("successful appends lost a fragment: %q", n.Description)
	}
}

func TestReviewConcurrentJobClaimsAssignOnlyOnce(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	_, _, err := s.Store.Execution.EnqueueJob(t.Context(), execution.JobSpec{RunnerLabel: "test-runner", Kind: execution.JobKindPoll, Command: "test-only", Title: "Never executed"})
	if err != nil {
		t.Fatal(err)
	}
	claimed := make(chan bool, 2)
	call := func(ctx context.Context) error {
		job, err := s.Store.Execution.ClaimJob(ctx, "test-runner", time.Minute)
		claimed <- job != nil
		return err
	}
	for _, err := range reviewConcurrentCalls(t, s, "runner_job", call, call) {
		if err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for i := 0; i < 2; i++ {
		if <-claimed {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("one queued job was assigned %d times", count)
	}
}
