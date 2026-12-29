package knowledge

import "testing"

func TestReviewRestoreNoteAfterMovingFormerAncestor(t *testing.T) {
	s, ctx := trashStore(t)
	root := newNote(t, s, ctx, "root", nil)
	middle := newNote(t, s, ctx, "middle", &root.ID)
	child := newNote(t, s, ctx, "child", &middle.ID)
	if err := s.TrashNote(ctx, middle.ID); err != nil {
		t.Fatal(err)
	}
	// The child is now at the root, so this is a valid ordinary move.
	if _, err := s.UpdateNote(ctx, root.ID, map[string]any{"parent_id": child.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreNote(ctx, middle.ID); err != nil {
		t.Fatal(err)
	}
	for _, start := range []int64{root.ID, middle.ID, child.ID} {
		seen := map[int64]bool{}
		id := start
		for {
			if seen[id] {
				t.Fatalf("restoring a note created a parent cycle from note %d at note %d", start, id)
			}
			seen[id] = true
			n, err := s.GetNote(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if n.ParentID == nil {
				break
			}
			id = *n.ParentID
		}
	}
}
