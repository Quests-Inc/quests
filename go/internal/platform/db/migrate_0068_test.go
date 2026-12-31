package db

import (
	"context"
	"database/sql"
	"slices"
	"testing"
)

// TestMigrate0068BackfillsLegacyQuests verifies ADR-0009 migration 0068 on a real PostgreSQL
// database seeded at revision 0067:
//   - legacy quests with unrelated steps (wait_previous = 0) get zero queststep_dep edges;
//   - linear wait_previous = 1 steps get an edge only to their immediate predecessor by (sort_order, id);
//   - a stray wait_previous = 1 on the first step produces no edge;
//   - step statuses backfill from progress (done) and run_status='fail' (failed);
//   - template step deps mirror the same rule.
func TestMigrate0068BackfillsLegacyQuests(t *testing.T) {
	dbURL := freshDatabase(t)
	raw, err := sql.Open("pgx", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	idx68 := -1
	for i, m := range pgMigrations {
		if m.Revision == "0068" {
			idx68 = i
			break
		}
	}
	if idx68 < 1 {
		t.Fatalf("migration 0068 not found in pgMigrations")
	}

	// Create alembic_version first (as MigratePostgres does), apply everything up to 0067, and stamp 0067.
	if _, err := raw.Exec(versionTable); err != nil {
		t.Fatal(err)
	}
	for _, m := range pgMigrations[:idx68] {
		if _, err := raw.Exec(m.SQL); err != nil {
			t.Fatalf("apply %s (%s): %v", m.Revision, m.Name, err)
		}
	}
	prevRev := pgMigrations[idx68-1].Revision
	if _, err := raw.Exec(`DELETE FROM alembic_version`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO alembic_version (version_num) VALUES ($1)`, prevRev); err != nil {
		t.Fatal(err)
	}

	// Ensure a workspace exists and seed legacy pre-0068 rows.
	var wsID int64
	if err := raw.QueryRow(`SELECT id FROM workspace ORDER BY id LIMIT 1`).Scan(&wsID); err != nil {
		t.Fatalf("read default workspace: %v", err)
	}
	if _, err := raw.Exec(`SELECT set_config('app.workspace_id', $1, false)`, fmtInt(wsID)); err != nil {
		t.Fatal(err)
	}

	// Quest A: classic manual quest with 3 unrelated steps (wait_previous = 0).
	var qA int64
	if err := raw.QueryRow(`
		INSERT INTO quest (workspace_id, title, description, status, pinned, sort_order, created_at, updated_at)
		VALUES ($1, 'Classic manual', '', 'active', 0, 0, NOW(), NOW())
		RETURNING id`, wsID).Scan(&qA); err != nil {
		t.Fatal(err)
	}
	var a1, a2, a3 int64
	if err := raw.QueryRow(`INSERT INTO queststep (workspace_id, quest_id, title, description, progress_current, progress_total, sort_order, wait_previous) VALUES ($1,$2,'A1','',1,1,0,0) RETURNING id`, wsID, qA).Scan(&a1); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`INSERT INTO queststep (workspace_id, quest_id, title, description, progress_current, progress_total, sort_order, wait_previous) VALUES ($1,$2,'A2','',0,1,1,0) RETURNING id`, wsID, qA).Scan(&a2); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`INSERT INTO queststep (workspace_id, quest_id, title, description, progress_current, progress_total, sort_order, wait_previous) VALUES ($1,$2,'A3','',0,2,2,0) RETURNING id`, wsID, qA).Scan(&a3); err != nil {
		t.Fatal(err)
	}

	// Quest B: mixed pipeline (stray wait_previous=1 on first step, B2->B1 failed, B3->B2 pending, B4 unrelated).
	var qB int64
	if err := raw.QueryRow(`
		INSERT INTO quest (workspace_id, title, description, status, pinned, sort_order, created_at, updated_at)
		VALUES ($1, 'Legacy pipeline', '', 'failed', 0, 1, NOW(), NOW())
		RETURNING id`, wsID).Scan(&qB); err != nil {
		t.Fatal(err)
	}
	var b1, b2, b3, b4 int64
	if err := raw.QueryRow(`INSERT INTO queststep (workspace_id, quest_id, title, description, progress_current, progress_total, sort_order, wait_previous, run_mode, run_status) VALUES ($1,$2,'B1','',1,1,0,1,'once','success') RETURNING id`, wsID, qB).Scan(&b1); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`INSERT INTO queststep (workspace_id, quest_id, title, description, progress_current, progress_total, sort_order, wait_previous, run_mode, run_status) VALUES ($1,$2,'B2','',0,1,1,1,'once','fail') RETURNING id`, wsID, qB).Scan(&b2); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`INSERT INTO queststep (workspace_id, quest_id, title, description, progress_current, progress_total, sort_order, wait_previous, run_mode, run_status) VALUES ($1,$2,'B3','',0,1,2,1,'once','idle') RETURNING id`, wsID, qB).Scan(&b3); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`INSERT INTO queststep (workspace_id, quest_id, title, description, progress_current, progress_total, sort_order, wait_previous) VALUES ($1,$2,'B4','',0,1,3,0) RETURNING id`, wsID, qB).Scan(&b4); err != nil {
		t.Fatal(err)
	}

	// Template T: T1 unrelated, T2 waits on T1.
	var tmplID, t1, t2 int64
	if err := raw.QueryRow(`
		INSERT INTO questtemplate (workspace_id, title, created_at, updated_at)
		VALUES ($1, 'Legacy template', NOW(), NOW()) RETURNING id`, wsID).Scan(&tmplID); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`INSERT INTO questtemplatestep (workspace_id, template_id, title, sort_order, wait_previous) VALUES ($1,$2,'T1',0,0) RETURNING id`, wsID, tmplID).Scan(&t1); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`INSERT INTO questtemplatestep (workspace_id, template_id, title, sort_order, wait_previous) VALUES ($1,$2,'T2',1,1) RETURNING id`, wsID, tmplID).Scan(&t2); err != nil {
		t.Fatal(err)
	}

	// Run 0068 through MigratePostgres.
	applied, err := MigratePostgres(context.Background(), dbURL, nil)
	if err != nil {
		t.Fatalf("MigratePostgres failed: %v", err)
	}
	if !slices.Contains(applied, "0068") {
		t.Fatalf("expected 0068 to be applied, got %v", applied)
	}

	// Helper to inspect dependencies of a step.
	depsOf := func(table string, stepID int64) []int64 {
		rows, err := raw.Query(`SELECT depends_on_step_id FROM `+table+` WHERE step_id = $1 ORDER BY depends_on_step_id`, stepID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []int64
		for rows.Next() {
			var d int64
			if err := rows.Scan(&d); err != nil {
				t.Fatal(err)
			}
			out = append(out, d)
		}
		return out
	}
	statusOf := func(stepID int64) string {
		var s string
		if err := raw.QueryRow(`SELECT status FROM queststep WHERE id = $1`, stepID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	// Quest A: ZERO dependencies on every step.
	for _, id := range []int64{a1, a2, a3} {
		if d := depsOf("queststep_dep", id); len(d) != 0 {
			t.Fatalf("unrelated legacy step %d got unexpected deps %v", id, d)
		}
	}
	if statusOf(a1) != "done" || statusOf(a2) != "pending" || statusOf(a3) != "pending" {
		t.Fatalf("quest A statuses: a1=%s a2=%s a3=%s", statusOf(a1), statusOf(a2), statusOf(a3))
	}

	// Quest B: exact linear edges only where wait_previous=1 had a predecessor.
	if d := depsOf("queststep_dep", b1); len(d) != 0 {
		t.Fatalf("first step B1 must have no deps even with wait_previous=1, got %v", d)
	}
	if d := depsOf("queststep_dep", b2); !slices.Equal(d, []int64{b1}) {
		t.Fatalf("B2 deps = %v, want [%d]", d, b1)
	}
	if d := depsOf("queststep_dep", b3); !slices.Equal(d, []int64{b2}) {
		t.Fatalf("B3 deps = %v, want [%d]", d, b2)
	}
	if d := depsOf("queststep_dep", b4); len(d) != 0 {
		t.Fatalf("unrelated step B4 must have no deps, got %v", d)
	}
	if statusOf(b1) != "done" || statusOf(b2) != "failed" || statusOf(b3) != "pending" || statusOf(b4) != "pending" {
		t.Fatalf("quest B statuses: b1=%s b2=%s b3=%s b4=%s", statusOf(b1), statusOf(b2), statusOf(b3), statusOf(b4))
	}

	// Template T: only T2 -> T1.
	if d := depsOf("questtemplatestep_dep", t1); len(d) != 0 {
		t.Fatalf("T1 deps = %v, want empty", d)
	}
	if d := depsOf("questtemplatestep_dep", t2); !slices.Equal(d, []int64{t1}) {
		t.Fatalf("T2 deps = %v, want [%d]", d, t1)
	}

	// Failure policy defaulted to fail_fast.
	var fpQ, fpT string
	if err := raw.QueryRow(`SELECT failure_policy FROM quest WHERE id = $1`, qA).Scan(&fpQ); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`SELECT failure_policy FROM questtemplate WHERE id = $1`, tmplID).Scan(&fpT); err != nil {
		t.Fatal(err)
	}
	if fpQ != "fail_fast" || fpT != "fail_fast" {
		t.Fatalf("failure_policy defaults: quest=%q template=%q", fpQ, fpT)
	}
}

func fmtInt(v int64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}
