package journal

import (
	"fmt"
	"strings"
	"time"
)

type QuestStatus string

const (
	StatusActive     QuestStatus = "active"
	StatusInProgress QuestStatus = "in_progress"
	StatusExpired    QuestStatus = "expired"
	StatusFrozen     QuestStatus = "frozen" // manual "заморожено" — parked by the user, not the auto-overdue StatusExpired
	StatusCompleted  QuestStatus = "completed"
	StatusFailed     QuestStatus = "failed"
	StatusArchived   QuestStatus = "archived"
)

// IsOpen reports whether the quest is actively worked on (not yet done, failed, frozen, expired or archived).
func (s QuestStatus) IsOpen() bool {
	return s == StatusActive || s == StatusInProgress
}

type StepStatus string

const (
	StepPending StepStatus = "pending"
	StepDone    StepStatus = "done"
	StepFailed  StepStatus = "failed"
	StepSkipped StepStatus = "skipped"
)

var StepStatusValues = []StepStatus{StepPending, StepDone, StepFailed, StepSkipped}

func (s StepStatus) Valid() bool {
	for _, v := range StepStatusValues {
		if s == v {
			return true
		}
	}
	return false
}

// IsResolved reports whether the step satisfies downstream DAG dependencies.
func (s StepStatus) IsResolved() bool {
	return s == StepDone || s == StepSkipped
}

func NormalizeStepStatus(raw string) StepStatus {
	s := StepStatus(strings.ToLower(strings.TrimSpace(raw)))
	if s.Valid() {
		return s
	}
	return StepPending
}

type FailurePolicy string

const (
	FailurePolicyFailFast FailurePolicy = "fail_fast"
	FailurePolicyContinue FailurePolicy = "continue"
)

var FailurePolicyValues = []FailurePolicy{FailurePolicyFailFast, FailurePolicyContinue}

func (p FailurePolicy) Valid() bool {
	return p == FailurePolicyFailFast || p == FailurePolicyContinue
}

func NormalizeFailurePolicy(raw string) FailurePolicy {
	p := FailurePolicy(strings.ToLower(strings.TrimSpace(raw)))
	if p.Valid() {
		return p
	}
	return FailurePolicyFailFast
}

type Significance string

const (
	SigInsignificant Significance = "insignificant"
	SigCommon        Significance = "common"
	SigUncommon      Significance = "uncommon"
	SigEpic          Significance = "epic"
	SigLegendary     Significance = "legendary"
)

// SignificanceValues lists the valid levels, lowest first.
var SignificanceValues = []Significance{SigInsignificant, SigCommon, SigUncommon, SigEpic, SigLegendary}

// Valid reports whether s is one of the known significance levels.
func (s Significance) Valid() bool {
	for _, v := range SignificanceValues {
		if s == v {
			return true
		}
	}
	return false
}

// StatusValues lists the valid quest statuses.
var StatusValues = []QuestStatus{StatusActive, StatusInProgress, StatusExpired, StatusFrozen, StatusCompleted, StatusFailed, StatusArchived}

// Valid reports whether s is one of the known quest statuses.
func (s QuestStatus) Valid() bool {
	for _, v := range StatusValues {
		if s == v {
			return true
		}
	}
	return false
}

// InvalidSignificanceMsg is the 422 detail for an unknown significance. It
// lists the valid values so an API/MCP caller can fix the request in one retry.
func InvalidSignificanceMsg(got string) string {
	return fmt.Sprintf("invalid significance %q; expected one of: %s", got, joinValues(SignificanceValues))
}

// InvalidStatusMsg is the 422 detail for an unknown quest status.
func InvalidStatusMsg(got string) string {
	msg := fmt.Sprintf("invalid status %q; expected one of: %s", got, joinValues(StatusValues))
	if got == "delayed" {
		msg += ` ("delayed" was renamed to "frozen")`
	}
	return msg
}

func joinValues[T ~string](vals []T) string {
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = string(v)
	}
	return strings.Join(out, ", ")
}

type Category struct {
	ID        int64  `json:"id"`
	Slug      string `json:"slug"`
	Label     string `json:"label"`
	SortOrder int    `json:"sort_order"`
	Color     string `json:"color"`
}

// Tag is a cross-cutting work-surface label (frontend, api, mcp…).
type Tag struct {
	ID    int64  `json:"id"`
	Slug  string `json:"slug"`
	Label string `json:"label"`
	Color string `json:"color"`
}

const (
	RunModePoll = "poll"
	RunModeOnce = "once"
	// RunModeWatch is poll that keeps going after the step reached its maximum
	// (a step that follows another quest and may be re-opened when it grows).
	RunModeWatch = "watch"

	RunIdle    = "idle"
	RunRunning = "running"
	RunSuccess = "success"
	RunFail    = "fail"
)

type Step struct {
	ID                   int64      `json:"id"`
	QuestID              int64      `json:"quest_id"`
	Title                string     `json:"title"`
	Description          string     `json:"description"`
	Status               StepStatus `json:"status"`
	FailReason           string     `json:"fail_reason"`
	ProgressCurrent      int        `json:"progress_current"`
	ProgressTotal        int        `json:"progress_total"`
	SortOrder            int        `json:"sort_order"`
	CheckCommand         *string    `json:"check_command"`
	CheckIntervalSeconds *int       `json:"check_interval_seconds"`
	CheckLastRunAt       *time.Time `json:"-"`
	WaitPrevious         bool       `json:"wait_previous"`
	DependsOnIDs         []int64    `json:"depends_on_ids"`
	RunMode              string     `json:"run_mode"`
	RunStatus            *string    `json:"run_status"`
	// RunOn names the runner (device) that executes the check; nil = this server.
	RunOn *string `json:"run_on"`
	Done  bool    `json:"done"`
	// ScriptID is the script this step runs instead of a command (ADR-0003); it is read from the binding; a step created with one gets it bound (a step that exists changes it through execution).
	ScriptID *int64 `json:"script_id"`
	// CreateDeps holds intra-payload dependency indices used only during CreateQuest before step IDs exist.
	CreateDeps []int `json:"-"`
}

type Quest struct {
	ID           int64
	Title        string
	Description  string
	Status       QuestStatus
	Significance Significance
	Pinned       bool
	// OverlayHidden: never shown in the HUD. Stored in the same column as Pinned
	// (1 always, 0 default, -1 never), so the two are mutually exclusive.
	OverlayHidden    bool
	SortOrder        int
	DeadlineAt       *time.Time
	DurationSeconds  *int
	ExpireOnDeadline *bool
	DeadlineAction   string
	// Event binding. When EventID is set, DeadlineAt is derived from that event
	// independently of the urgency window and expiry policy.
	EventID       *int64
	EventEdge     string // start | end
	EventDir      string // before | after
	EventOffset   *int
	EventTitle    *string
	CategoryID    *int64
	QuestlineID   *int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
	CompletedAt   *time.Time
	TemplateID    *int64
	PeriodKey     *string
	DedupeKey     *string
	Source        *string // 'template:<id>' or the creating client; nil = unknown
	Automated     bool
	FailurePolicy FailurePolicy
	// FailureInbox: undismissed row in quest_failure_inbox (journal «Провалено»).
	FailureInbox bool
	// Dedicated CI pipeline link (separate from repository_link).
	PipelineRepoID *int64
	PipelineRef    string
	PipelineTip    string

	CategorySlug       *string
	CategoryLabel      *string
	CategoryColor      *string
	QuestlineTitle     *string
	QuestlineColor     *string
	QuestlineIcon      *string
	CustomIcon         *string
	QuestlineUpdatedAt *time.Time

	Steps []Step
	Tags  []Tag
}

type StepCreate struct {
	Key                  string   `json:"key,omitempty"`
	Title                string   `json:"title"`
	Description          string   `json:"description"`
	ProgressCurrent      int      `json:"progress_current"`
	ProgressTotal        int      `json:"progress_total"`
	SortOrder            *int     `json:"sort_order"`
	CheckCommand         *string  `json:"check_command"`
	CheckIntervalSeconds *int     `json:"check_interval_seconds"`
	WaitPrevious         *bool    `json:"wait_previous"`
	DependsOn            []string `json:"depends_on,omitempty"`
	DependsOnIDs         []int64  `json:"depends_on_ids,omitempty"`
	RunMode              *string  `json:"run_mode"`
	RunOn                *string  `json:"run_on"`
	// ScriptID is the script the new step runs instead of a command; it is bound when the step is created.
	ScriptID *int64 `json:"script_id"`
}

type StepUpdate struct {
	Title                *string     `json:"title"`
	Description          *string     `json:"description"`
	Status               *StepStatus `json:"status"`
	FailReason           *string     `json:"fail_reason"`
	ProgressCurrent      *int        `json:"progress_current"`
	ProgressTotal        *int        `json:"progress_total"`
	SortOrder            *int        `json:"sort_order"`
	CheckCommand         *string     `json:"check_command"`
	CheckIntervalSeconds *int        `json:"check_interval_seconds"`
	WaitPrevious         *bool       `json:"wait_previous"`
	DependsOnIDs         *[]int64    `json:"depends_on_ids"`
	RunMode              *string     `json:"run_mode"`
	RunOn                *string     `json:"run_on"`
}

type QuestCreate struct {
	Title              string        `json:"title"`
	Description        string        `json:"description"`
	Status             QuestStatus   `json:"status"`
	Significance       Significance  `json:"significance"`
	Pinned             bool          `json:"pinned"`
	OverlayHidden      bool          `json:"overlay_hidden"`
	SortOrder          int           `json:"sort_order"`
	DeadlineAt         *string       `json:"deadline_at"`
	DurationSeconds    *int          `json:"duration_seconds"`
	ExpireOnDeadline   *bool         `json:"expire_on_deadline"`
	DeadlineAction     *string       `json:"deadline_action"`
	EventID            *int64        `json:"event_id"`
	EventEdge          string        `json:"event_edge"`
	EventDir           string        `json:"event_dir"`
	EventOffsetSeconds *int          `json:"event_offset_seconds"`
	CategoryID         *int64        `json:"category_id"`
	QuestlineID        *int64        `json:"questline_id"`
	Automated          bool          `json:"automated"`
	FailurePolicy      FailurePolicy `json:"failure_policy"`
	PipelineRepoID     *int64        `json:"pipeline_repo_id"`
	PipelineRef        string        `json:"pipeline_ref"`
	PipelineTip        string        `json:"pipeline_tip"`
	DedupeKey          *string       `json:"dedupe_key"`
	Steps              []StepCreate  `json:"steps"`
	TagIDs             []int64       `json:"tag_ids"`
}

func ClampStep(s *Step) {
	if s.ProgressTotal < 1 {
		s.ProgressTotal = 1
	}
	if s.ProgressCurrent < 0 {
		s.ProgressCurrent = 0
	}
	if s.ProgressCurrent > s.ProgressTotal {
		s.ProgressCurrent = s.ProgressTotal
	}
	if s.Status == "" {
		if s.ProgressCurrent >= s.ProgressTotal {
			s.Status = StepDone
		} else {
			s.Status = StepPending
		}
	} else {
		s.Status = NormalizeStepStatus(string(s.Status))
	}
	switch s.Status {
	case StepDone:
		s.ProgressCurrent = s.ProgressTotal
		s.Done = true
		s.FailReason = ""
	case StepSkipped:
		s.Done = false
		s.FailReason = ""
	case StepFailed:
		if s.ProgressCurrent >= s.ProgressTotal {
			s.ProgressCurrent = s.ProgressTotal - 1
		}
		s.Done = false
	default: // StepPending
		if s.ProgressCurrent >= s.ProgressTotal {
			s.Status = StepDone
			s.Done = true
			s.FailReason = ""
		} else {
			s.Done = false
		}
	}
}

func SyncStatusFromSteps(q *Quest, now time.Time) {
	if len(q.Steps) == 0 {
		return
	}
	allResolved := true
	anyFailed := false
	anyWork := false
	for _, s := range q.Steps {
		st := s.Status
		if st == "" {
			if s.ProgressCurrent >= s.ProgressTotal {
				st = StepDone
			} else {
				st = StepPending
			}
		}
		if st == StepFailed {
			anyFailed = true
		}
		if !st.IsResolved() {
			allResolved = false
		}
		if st.IsResolved() || s.ProgressCurrent > 0 || (s.RunStatus != nil && *s.RunStatus == RunRunning) || s.CheckLastRunAt != nil {
			anyWork = true
		}
	}
	switch {
	case anyFailed:
		if q.Status != StatusArchived {
			q.Status = StatusFailed
		}
	case allResolved:
		if q.Status == StatusActive || q.Status == StatusInProgress || q.Status == StatusExpired || q.Status == StatusFrozen || q.Status == StatusFailed {
			q.Status = StatusCompleted
		}
	default:
		if q.Status == StatusCompleted {
			if anyWork {
				q.Status = StatusInProgress
			} else {
				q.Status = StatusActive
			}
		} else if q.Status == StatusActive && anyWork {
			q.Status = StatusInProgress
		}
	}
	if q.Status == StatusCompleted && q.CompletedAt == nil {
		t := now
		q.CompletedAt = &t
	}
	if q.Status != StatusCompleted {
		q.CompletedAt = nil
	}
}

func ProgressLabel(steps []Step) (done, total int, label string) {
	if len(steps) == 0 {
		return 0, 0, "0 / 0"
	}
	if len(steps) == 1 {
		s := steps[0]
		d := 0
		if s.Status.IsResolved() || s.ProgressCurrent >= s.ProgressTotal {
			d = 1
		}
		cur := s.ProgressCurrent
		if s.Status == StepSkipped {
			cur = s.ProgressTotal
		}
		return d, 1, itoa(cur) + " / " + itoa(s.ProgressTotal)
	}
	for _, s := range steps {
		total++
		if s.Status.IsResolved() || s.ProgressCurrent >= s.ProgressTotal {
			done++
		}
	}
	return done, total, itoa(done) + " / " + itoa(total)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// PinState is the value of the pinned column: 1 always in the HUD, -1 never, 0 default.
func PinState(pinned, overlayHidden bool) int {
	switch {
	case pinned:
		return 1
	case overlayHidden:
		return -1
	}
	return 0
}

// SplitPinState is PinState's inverse.
func SplitPinState(v int) (pinned, overlayHidden bool) { return v > 0, v < 0 }
