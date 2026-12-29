package httpapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/quests-inc/quests/go/internal/journal"
)

// concurrentReviewSteps releases two requests only after both reach a database
// lock. Each fixture uses its own temporary PostgreSQL database.
func concurrentReviewSteps(t *testing.T, s *Server, requests []*http.Request) []int {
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
	if _, err = tx.ExecContext(ctx, `LOCK TABLE queststep IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	done := make(chan int, len(requests))
	for _, r := range requests {
		go func(r *http.Request) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r.WithContext(ctx))
			done <- w.Code
		}(r)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int
		if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND cardinality(pg_blocking_pids(pid))>0`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count >= len(requests) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("requests did not reach database lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var statuses []int
	for range requests {
		statuses = append(statuses, <-done)
	}
	return statuses
}

func reviewTwoStepQuest(t *testing.T, s *Server) journal.Quest {
	t.Helper()
	code, out := draftReq(t, s.Handler(), "POST", "/api/quests", map[string]any{
		"title": "two steps", "steps": []map[string]any{{"title": "one"}, {"title": "two"}},
	})
	if code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	q, err := s.Store.Journal.GetQuest(t.Context(), int64(out["id"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestReviewConcurrentStepDeletionKeepsOneStep(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	q := reviewTwoStepQuest(t, s)
	var requests []*http.Request
	for _, step := range q.Steps {
		requests = append(requests, httptest.NewRequest("DELETE", fmt.Sprintf("/api/quests/%d/steps/%d", q.ID, step.ID), nil))
	}
	statuses := concurrentReviewSteps(t, s, requests)
	q, err := s.Store.Journal.GetQuest(t.Context(), q.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.Steps) == 0 {
		t.Fatalf("quest has no steps after ordinary DELETE requests; statuses=%v", statuses)
	}
	for _, status := range statuses {
		if status >= 500 {
			t.Fatalf("unexpected server error: %v", statuses)
		}
	}
}

func TestReviewConcurrentStepCompletionUpdatesQuestStatus(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	q := reviewTwoStepQuest(t, s)
	var requests []*http.Request
	for _, step := range q.Steps {
		r := httptest.NewRequest("PATCH", fmt.Sprintf("/api/quests/%d/steps/%d", q.ID, step.ID), strings.NewReader(`{"progress_current":1}`))
		r.Header.Set("Content-Type", "application/json")
		requests = append(requests, r)
	}
	statuses := concurrentReviewSteps(t, s, requests)
	for _, status := range statuses {
		if status != 200 {
			t.Fatalf("completion statuses=%v", statuses)
		}
	}
	q, err := s.Store.Journal.GetQuest(t.Context(), q.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range q.Steps {
		if !step.Done {
			t.Fatalf("step %d not completed", step.ID)
		}
	}
	expected := q
	journal.SyncStatusFromSteps(&expected, time.Now())
	if q.Status != expected.Status {
		t.Fatalf("all steps complete, persisted quest status=%q, expected=%q", q.Status, expected.Status)
	}
}
