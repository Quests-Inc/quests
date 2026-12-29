package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/quests-inc/quests/go/internal/platform/pgtest"
)

// waitReviewBlocked observes the real database lock, rather than relying on a sleep.
func waitReviewBlocked(t *testing.T, admin *sql.DB, count int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		err := admin.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		if n >= count {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("operations did not reach the database lock")
}

func reviewStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	pool, url := pgtest.NewWithURL(t)
	admin, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	return &Store{DB: pool}, admin
}

func TestReviewCurrentRevisionSurvivesConcurrentDeletion(t *testing.T) {
	for _, prune := range []bool{false, true} {
		name := "delete_one"
		if prune {
			name = "prune_history"
		}
		t.Run(name, func(t *testing.T) {
			s, admin := reviewStore(t)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			n, err := s.CreateNote(ctx, Note{Title: "test owner"})
			if err != nil {
				t.Fatal(err)
			}
			a, err := s.CreateAttachment(ctx, Attachment{OwnerType: "note", OwnerID: n.ID, Filename: "v1.txt", WebDAVPath: "test/v1", ScanStatus: "clean"})
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = s.AddAttachmentRevision(ctx, a.ID, AttachmentRevision{Filename: "v2.txt", WebDAVPath: "test/v2", ScanStatus: "clean"})
			if err != nil {
				t.Fatal(err)
			}
			tx, err := s.DB.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if _, err = tx.ExecContext(ctx, `SELECT id FROM attachment WHERE id=? FOR UPDATE`, a.ID); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { _, err := s.SetCurrentAttachmentRevision(ctx, a.ID, 1); done <- err }()
			waitReviewBlocked(t, admin, 1)
			removed := make(chan error, 1)
			go func() {
				var err error
				if prune {
					_, err = s.PruneOldAttachmentRevisions(ctx, a.ID)
				} else {
					_, err = s.DeleteAttachmentRevision(ctx, a.ID, 1)
				}
				removed <- err
			}()
			// A corrected implementation may serialize both operations on the card.
			// Release the fixture lock once deletion has finished or joined the queue.
			var removeErr error
			removeFinished := false
		waitRemoval:
			for {
				select {
				case removeErr = <-removed:
					removeFinished = true
					break waitRemoval
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				default:
				}
				var blocked int
				if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&blocked); err != nil {
					t.Fatal(err)
				}
				if blocked >= 2 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
			if !removeFinished {
				removeErr = <-removed
			}
			if removeErr != nil && !errors.Is(removeErr, ErrConflict) && !errors.Is(removeErr, ErrNotFound) {
				t.Fatal(removeErr)
			}
			switchErr := <-done
			if switchErr != nil && !errors.Is(switchErr, ErrConflict) && !errors.Is(switchErr, ErrNotFound) {
				t.Fatal(switchErr)
			}
			card, err := s.GetAttachment(ctx, a.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.GetAttachmentRevision(ctx, a.ID, card.CurrentRevision); err != nil {
				t.Fatalf("current revision %d has no history row; switch error=%v; lookup=%v", card.CurrentRevision, switchErr, err)
			}
		})
	}
}

func TestReviewConcurrentNoteMovesKeepTreeAcyclic(t *testing.T) {
	s, admin := reviewStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, err := s.CreateNote(ctx, Note{Title: "A"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateNote(ctx, Note{Title: "B"})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `LOCK TABLE note IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	go func() { _, err := s.UpdateNote(ctx, a.ID, map[string]any{"parent_id": b.ID}); done <- err }()
	go func() { _, err := s.UpdateNote(ctx, b.ID, map[string]any{"parent_id": a.ID}); done <- err }()
	waitReviewBlocked(t, admin, 2)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	e1, e2 := <-done, <-done
	a, err = s.GetNote(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err = s.GetNote(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a.ParentID != nil && b.ParentID != nil && *a.ParentID == b.ID && *b.ParentID == a.ID {
		t.Fatalf("mutual moves created A -> B -> A; operation errors: %v, %v", e1, e2)
	}
}

func TestReviewConcurrentNotePatchesPreserveIndependentFields(t *testing.T) {
	s, admin := reviewStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	n, err := s.CreateNote(ctx, Note{Title: "original title", Description: "original body"})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT id FROM note WHERE id=? FOR UPDATE`, n.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	go func() { _, err := s.UpdateNote(ctx, n.ID, map[string]any{"title": "edited title"}); done <- err }()
	go func() { _, err := s.UpdateNote(ctx, n.ID, map[string]any{"description": "edited body"}); done <- err }()
	waitReviewBlocked(t, admin, 2)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = <-done; err != nil {
			t.Fatal(err)
		}
	}
	n, err = s.GetNote(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "edited title" || n.Description != "edited body" {
		t.Fatalf("independent successful patches lost an edit: title=%q description=%q", n.Title, n.Description)
	}
}
