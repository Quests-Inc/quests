package journal

import (
	"fmt"
	"slices"
	"strings"
)

// effectiveStepStatus normalizes a step's status even if a caller built a Step literal without Status set.
func effectiveStepStatus(s Step) StepStatus {
	if s.Status != "" {
		return s.Status
	}
	if s.Done || s.ProgressCurrent >= s.ProgressTotal {
		return StepDone
	}
	return StepPending
}

// effectiveDeps returns the parent step IDs of steps[idx], falling back to WaitPrevious when DependsOnIDs is empty.
func effectiveDeps(steps []Step, idx int) []int64 {
	st := steps[idx]
	if len(st.DependsOnIDs) > 0 {
		return st.DependsOnIDs
	}
	if st.WaitPrevious && idx > 0 {
		return []int64{steps[idx-1].ID}
	}
	return nil
}

// StepBlockedBy returns the direct unresolved parent step IDs blocking stepID,
// plus whether any ancestor in its dependency cone is in StepFailed.
func StepBlockedBy(steps []Step, stepID int64) (blockedBy []int64, blockedByFailed bool) {
	byID := make(map[int64]int, len(steps))
	for i, s := range steps {
		byID[s.ID] = i
	}
	idx, ok := byID[stepID]
	if !ok {
		return nil, false
	}
	deps := effectiveDeps(steps, idx)
	for _, depID := range deps {
		dIdx, exists := byID[depID]
		if !exists {
			continue
		}
		st := effectiveStepStatus(steps[dIdx])
		if !st.IsResolved() {
			blockedBy = append(blockedBy, depID)
		}
	}
	if len(blockedBy) == 0 {
		return nil, false
	}
	// Walk ancestors to see if any upstream step failed.
	visited := map[int64]bool{stepID: true}
	queue := append([]int64(nil), blockedBy...)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if visited[cur] {
			continue
		}
		visited[cur] = true
		cIdx, exists := byID[cur]
		if !exists {
			continue
		}
		st := effectiveStepStatus(steps[cIdx])
		if st == StepFailed {
			blockedByFailed = true
			break
		}
		if !st.IsResolved() {
			queue = append(queue, effectiveDeps(steps, cIdx)...)
		}
	}
	return blockedBy, blockedByFailed
}

// IsStepBlocked reports whether stepID has any unresolved prerequisite step.
func IsStepBlocked(steps []Step, stepID int64) bool {
	by, _ := StepBlockedBy(steps, stepID)
	return len(by) > 0
}

// ReadySteps returns the active frontier: pending steps whose dependencies are all resolved (done or skipped).
func ReadySteps(steps []Step) []Step {
	var out []Step
	for _, s := range steps {
		if effectiveStepStatus(s) != StepPending {
			continue
		}
		if !IsStepBlocked(steps, s.ID) {
			out = append(out, s)
		}
	}
	return out
}

// FirstReadyStep returns the first step on the active frontier, or nil if none is ready.
func FirstReadyStep(steps []Step) *Step {
	ready := ReadySteps(steps)
	if len(ready) > 0 {
		cp := ready[0]
		return &cp
	}
	for _, s := range steps {
		if !effectiveStepStatus(s).IsResolved() {
			cp := s
			return &cp
		}
	}
	return nil
}

// HasCompletedDependents returns the IDs of steps that directly depend on stepID and have already
// started or finished (done, skipped, progress > 0, or currently running).
func HasCompletedDependents(steps []Step, stepID int64) []int64 {
	var out []int64
	for i, s := range steps {
		if s.ID == stepID {
			continue
		}
		st := effectiveStepStatus(s)
		running := s.RunStatus != nil && *s.RunStatus == RunRunning
		if !st.IsResolved() && s.ProgressCurrent == 0 && !running {
			continue
		}
		if slices.Contains(effectiveDeps(steps, i), stepID) {
			out = append(out, s.ID)
		}
	}
	return out
}

// ValidateStepDAG checks that all DependsOnIDs exist within steps, have no self-loops, and form no cycles.
func ValidateStepDAG(steps []Step) error {
	byID := make(map[int64]int, len(steps))
	for i, s := range steps {
		byID[s.ID] = i
	}
	for i, s := range steps {
		for _, depID := range effectiveDeps(steps, i) {
			if depID == s.ID {
				return fmt.Errorf("%w: step %d cannot depend on itself", ErrConflict, s.ID)
			}
			if _, ok := byID[depID]; !ok {
				return fmt.Errorf("%w: step %d depends on unknown step %d", ErrConflict, s.ID, depID)
			}
		}
	}
	// 0 = unvisited, 1 = visiting, 2 = visited
	color := make(map[int64]int, len(steps))
	var dfs func(id int64) error
	dfs = func(id int64) error {
		color[id] = 1
		idx := byID[id]
		for _, depID := range effectiveDeps(steps, idx) {
			switch color[depID] {
			case 1:
				return fmt.Errorf("%w: step dependency cycle detected", ErrConflict)
			case 0:
				if err := dfs(depID); err != nil {
					return err
				}
			}
		}
		color[id] = 2
		return nil
	}
	for _, s := range steps {
		if color[s.ID] == 0 {
			if err := dfs(s.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// ResolveCreateStepDeps resolves key/depends_on and wait_previous in a StepCreate slice
// into intra-slice dependency indices and validates acyclicity.
func ResolveCreateStepDeps(steps []StepCreate) ([][]int, error) {
	byKey := make(map[string]int, len(steps))
	for i, s := range steps {
		k := strings.TrimSpace(s.Key)
		if k == "" {
			continue
		}
		if _, dup := byKey[k]; dup {
			return nil, fmt.Errorf("%w: duplicate step key %q", ErrConflict, k)
		}
		byKey[k] = i
	}
	out := make([][]int, len(steps))
	for i, s := range steps {
		seen := map[int]bool{}
		if len(s.DependsOn) > 0 {
			for _, raw := range s.DependsOn {
				k := strings.TrimSpace(raw)
				idx, ok := byKey[k]
				if !ok {
					return nil, fmt.Errorf("%w: step %q depends on unknown key %q", ErrConflict, s.Title, k)
				}
				if idx == i {
					return nil, fmt.Errorf("%w: step %q cannot depend on itself", ErrConflict, s.Title)
				}
				if !seen[idx] {
					seen[idx] = true
					out[i] = append(out[i], idx)
				}
			}
		} else if s.WaitPrevious != nil && *s.WaitPrevious && i > 0 {
			out[i] = []int{i - 1}
		}
	}
	color := make([]int, len(steps))
	var dfs func(i int) error
	dfs = func(i int) error {
		color[i] = 1
		for _, dep := range out[i] {
			switch color[dep] {
			case 1:
				return fmt.Errorf("%w: step dependency cycle detected", ErrConflict)
			case 0:
				if err := dfs(dep); err != nil {
					return err
				}
			}
		}
		color[i] = 2
		return nil
	}
	for i := range steps {
		if color[i] == 0 {
			if err := dfs(i); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// HasStepAutomation reports whether a step has an attached check command or script.
func HasStepAutomation(st Step) bool {
	return (st.CheckCommand != nil && strings.TrimSpace(*st.CheckCommand) != "") || st.ScriptID != nil
}

// IsStepAutoDriven reports whether a step can close or progress automatically (has a check command or script).
func IsStepAutoDriven(st Step) bool {
	return HasStepAutomation(st)
}

// IsQuestAutomated reports whether every step of the quest is driven by automation (at least one step).
func IsQuestAutomated(q Quest) bool {
	if len(q.Steps) == 0 {
		return false
	}
	for _, st := range q.Steps {
		if !HasStepAutomation(st) {
			return false
		}
	}
	return true
}

// IsQuestInAutoProgress reports whether an open quest is currently driven solely by automation
// on its active frontier (so the Journal places it under "В процессе" instead of imperative tasks).
func IsQuestInAutoProgress(q Quest) bool {
	if !q.Status.IsOpen() || q.FailureInbox {
		return false
	}
	frontier := ReadySteps(q.Steps)
	if len(frontier) == 0 {
		return false
	}
	for _, st := range frontier {
		if !IsStepAutoDriven(st) {
			return false
		}
	}
	return true
}
