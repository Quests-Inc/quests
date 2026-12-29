package identity

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestReviewInterruptedWorkspaceCreationLeavesNoOrphan(t *testing.T) {
	s, admin := reviewMembershipStore(t)
	u, err := s.CreateUser("creator", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`LOCK TABLE workspace_member IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.CreateWorkspace(ctx, u.ID, "Interrupted creation"); done <- err }()
	waitMembershipReviewBlocked(t, admin, 1)
	cancel()
	if err = <-done; err == nil {
		t.Fatal("expected canceled creation")
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = s.DB.QueryRow(`SELECT count(*) FROM workspace WHERE name='Interrupted creation'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed creation left %d workspace without its owner", count)
	}
}

func TestReviewConcurrentWorkspaceCreationRespectsLimit(t *testing.T) {
	s, admin := reviewMembershipStore(t)
	u, err := s.CreateUser("creator", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxOwnedWorkspaces-1; i++ {
		if _, err = s.CreateWorkspace(t.Context(), u.ID, fmt.Sprintf("Existing %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `LOCK TABLE workspace IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func(i int) { _, err := s.CreateWorkspace(ctx, u.ID, fmt.Sprintf("Concurrent %d", i)); done <- err }(i)
	}
	waitMembershipReviewBlocked(t, admin, 2)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	e1, e2 := <-done, <-done
	workspaces, err := s.UserWorkspaces(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(workspaces) > MaxOwnedWorkspaces {
		t.Fatalf("owned=%d exceeds limit=%d; creation errors=%v, %v", len(workspaces), MaxOwnedWorkspaces, e1, e2)
	}
}
