package identity

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/pgtest"
)

func reviewMembershipStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	pool, url := pgtest.NewWithURL(t)
	admin, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	return &Store{DB: pool}, admin
}

func waitMembershipReviewBlocked(t *testing.T, admin *sql.DB, count int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		var n int
		if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND cardinality(pg_blocking_pids(pid))>0`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n >= count {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestReviewConcurrentOwnerDeparturePreservesOneOwner(t *testing.T) {
	s, admin := reviewMembershipStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, err := s.CreateUser("owner_a", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateUser("owner_b", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := s.CreateWorkspace(ctx, a.ID, "Shared")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AddWorkspaceMember(ctx, ws.ID, b.ID, RoleOwner); err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `LOCK TABLE workspace_member IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for _, id := range []int64{a.ID, b.ID} {
		go func(id int64) { done <- s.RemoveWorkspaceMember(ctx, ws.ID, id) }(id)
	}
	waitMembershipReviewBlocked(t, admin, 2)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	e1, e2 := <-done, <-done
	members, err := s.WorkspaceMembers(ctx, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	owners := 0
	for _, m := range members {
		if m.Role == RoleOwner {
			owners++
		}
	}
	if owners == 0 {
		t.Fatalf("workspace lost every owner; departure errors=%v, %v", e1, e2)
	}
}

func TestReviewInterruptedInviteClaimCanBeRetried(t *testing.T) {
	s, admin := reviewMembershipStore(t)
	owner, err := s.CreateUser("owner", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := s.CreateUser("guest", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := s.CreateWorkspace(t.Context(), owner.ID, "Shared")
	if err != nil {
		t.Fatal(err)
	}
	invite, _, err := s.CreateInvite(t.Context(), ws.ID, owner.ID)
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
	go func() { _, err := s.ClaimInvite(ctx, invite, guest.ID); done <- err }()
	waitMembershipReviewBlocked(t, admin, 1)
	cancel()
	if err = <-done; err == nil {
		t.Fatal("expected canceled membership write")
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	member, err := s.IsMember(guest.ID, ws.ID)
	if err != nil || member {
		t.Fatalf("membership before retry=%v err=%v", member, err)
	}
	if _, err = s.ClaimInvite(t.Context(), invite, guest.ID); err != nil {
		t.Fatalf("unsuccessful membership creation consumed the invitation: %v", err)
	}
}
