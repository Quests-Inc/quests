package journal

import (
	"errors"
	"testing"
	"time"
)

func TestStepDAGDiamondAndFrontier(t *testing.T) {
	// Diamond: 1 (build, once) -> [2 (test, once), 3 (review, manual)] -> 4 (deploy, once)
	cmd := "echo ok"
	q := Quest{
		ID:        1,
		Status:    StatusActive,
		Automated: false,
		Steps: []Step{
			{ID: 1, Title: "build", Status: StepPending, ProgressTotal: 1, CheckCommand: &cmd, RunMode: RunModeOnce},
			{ID: 2, Title: "test", Status: StepPending, ProgressTotal: 1, CheckCommand: &cmd, RunMode: RunModeOnce, DependsOnIDs: []int64{1}},
			{ID: 3, Title: "review", Status: StepPending, ProgressTotal: 1, DependsOnIDs: []int64{1}},
			{ID: 4, Title: "deploy", Status: StepPending, ProgressTotal: 1, CheckCommand: &cmd, RunMode: RunModeOnce, DependsOnIDs: []int64{2, 3}},
		},
	}

	if err := ValidateStepDAG(q.Steps); err != nil {
		t.Fatalf("valid diamond failed validation: %v", err)
	}

	// Initially only step 1 is ready -> auto-driven -> InAutoProgress = true.
	if got := ReadySteps(q.Steps); len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("expected frontier [1], got %+v", got)
	}
	if !IsQuestInAutoProgress(q) {
		t.Fatalf("expected quest to be in auto progress while step 1 is ready")
	}

	// Complete step 1 -> quest moves to in_progress; frontier is [2 (once), 3 (manual)] -> imperative!
	q.Steps[0].Status = StepDone
	q.Steps[0].ProgressCurrent = 1
	SyncStatusFromSteps(&q, time.Now())
	if q.Status != StatusInProgress {
		t.Fatalf("expected status in_progress, got %s", q.Status)
	}
	if got := ReadySteps(q.Steps); len(got) != 2 || got[0].ID != 2 || got[1].ID != 3 {
		t.Fatalf("expected frontier [2,3], got %+v", got)
	}
	if IsQuestInAutoProgress(q) {
		t.Fatalf("expected hybrid frontier [auto, manual] to be imperative (not auto-only)")
	}
	if !IsStepBlocked(q.Steps, 4) {
		t.Fatalf("expected step 4 to still be blocked")
	}

	// Complete manual step 3 while step 2 is still pending -> frontier is [2 (once)] -> back to auto progress.
	q.Steps[2].Status = StepDone
	q.Steps[2].ProgressCurrent = 1
	if !IsQuestInAutoProgress(q) {
		t.Fatalf("expected quest back in auto progress when only step 2 remains ready")
	}

	// Fail step 2 -> quest immediately becomes failed; step 4 is blocked by failure.
	q.Steps[1].Status = StepFailed
	SyncStatusFromSteps(&q, time.Now())
	if q.Status != StatusFailed {
		t.Fatalf("expected status failed when step 2 fails, got %s", q.Status)
	}
	by, byFail := StepBlockedBy(q.Steps, 4)
	if len(by) != 1 || by[0] != 2 || !byFail {
		t.Fatalf("expected step 4 blocked by failed step 2, got by=%v byFail=%v", by, byFail)
	}

	// Skip step 2 -> unblocks step 4; SkipStep moves a failed quest back to in_progress.
	q.Steps[1].Status = StepSkipped
	q.Status = StatusInProgress
	SyncStatusFromSteps(&q, time.Now())
	if q.Status != StatusInProgress {
		t.Fatalf("expected status in_progress after skipping step 2, got %s", q.Status)
	}
	if IsStepBlocked(q.Steps, 4) {
		t.Fatalf("expected step 4 unblocked when step 2 is skipped and step 3 is done")
	}

	// Complete step 4 -> quest completed.
	q.Steps[3].Status = StepDone
	q.Steps[3].ProgressCurrent = 1
	SyncStatusFromSteps(&q, time.Now())
	if q.Status != StatusCompleted {
		t.Fatalf("expected status completed, got %s", q.Status)
	}
}

func TestAutomatedAndPollDerivedFromSteps(t *testing.T) {
	cmd := "check-inbox"
	pollQuest := Quest{
		ID:     2,
		Status: StatusActive,
		Steps: []Step{
			{ID: 10, Title: "Clear inbox", Status: StepPending, ProgressTotal: 1, CheckCommand: &cmd, RunMode: RunModePoll},
		},
	}
	if !IsQuestAutomated(pollQuest) {
		t.Fatalf("quest with only auto-checked steps must derive automated=true")
	}
	if !IsQuestInAutoProgress(pollQuest) {
		t.Fatalf("quest whose active frontier is auto-checked must be in_auto_progress")
	}
	hybrid := Quest{
		ID:     3,
		Status: StatusActive,
		Steps: []Step{
			{ID: 11, Title: "Auto", Status: StepPending, ProgressTotal: 1, CheckCommand: &cmd, RunMode: RunModePoll},
			{ID: 12, Title: "Manual", Status: StepPending, ProgressTotal: 1},
		},
	}
	if IsQuestAutomated(hybrid) {
		t.Fatalf("hybrid quest must derive automated=false")
	}
	if IsQuestInAutoProgress(hybrid) {
		t.Fatalf("hybrid quest with ready manual step must stay imperative")
	}
}

func TestValidateStepDAGRejectsCycles(t *testing.T) {
	steps := []Step{
		{ID: 1, DependsOnIDs: []int64{2}},
		{ID: 2, DependsOnIDs: []int64{1}},
	}
	if err := ValidateStepDAG(steps); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for cycle, got %v", err)
	}
}

func TestResolveCreateStepDeps(t *testing.T) {
	yes := true
	deps, err := ResolveCreateStepDeps([]StepCreate{
		{Key: "a", Title: "A"},
		{Key: "b", Title: "B", DependsOn: []string{"a"}},
		{Key: "c", Title: "C", WaitPrevious: &yes},
		{Key: "d", Title: "D", DependsOn: []string{"b", "c"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(deps[0]) != 0 || len(deps[1]) != 1 || deps[1][0] != 0 || len(deps[2]) != 1 || deps[2][0] != 1 || len(deps[3]) != 2 {
		t.Fatalf("unexpected resolved deps: %+v", deps)
	}
}
