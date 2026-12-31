# ADR-0009. Step dependency DAG, step statuses, quest `in_progress`, and Journal automation split

- Status: **accepted** (implemented on 2026-12-31)
- Date: 2026-12-31
- Related: ADR-0001 (`docs/adr/0001-architecture.md`), ADR-0002 (`docs/adr/0002-execution-context.md`), ADR-0003 (`docs/adr/0003-script-graphs.md`), ADR-0006 (`docs/adr/0006-repository-ci-pipelines.md`)

## Context

Quests currently mixes imperative human tasks ("go do this") with observational automated processes ("something is running in the background") inside the same `quest` list and model:

- `quest.automated` is mostly a cosmetic flag (UI badge, typewriter effect, demoted overlay toasts).
- CI pipelines (`pipeline_repo_id`, ADR-0006) live as ordinary quests in the Journal.
- Step ordering is strictly linear via `queststep.wait_previous` (indexed by `sort_order`), which cannot express fan-out / fan-in patterns (trees and diamonds such as parallel `lint` + `test-go` + `test-web` → `build` → `deploy`).
- Blocked steps are only gated in the background scheduler (`schedule/checks.go`), not enforced against manual completion in the UI or API.
- Steps have no first-class `failed` or `skipped` status — only `progress` (`done`) and runner `run_status`. A failing `once` step immediately fails the whole quest with no per-step failure state, retry-from-step, or per-quest failure policy.
- There is no distinction between a quest that has not started yet (`active`) and one where work (manual or automated) is already underway (`in_progress`).

## Decision

Keep a single `quest` entity (so references, Graph Map, attachments, secrets, templates, hooks, and hybrid auto+manual quests keep working seamlessly), and formalize the step graph, step lifecycle, quest lifecycle, and Journal separation around it.

### 1. Step dependency DAG (`queststep_dep`)

- Replace linear `wait_previous` as the source of truth with a directed acyclic graph of intra-quest step dependencies:
  - New table `queststep_dep (step_id BIGINT NOT NULL REFERENCES queststep(id) ON DELETE CASCADE, depends_on_step_id BIGINT NOT NULL REFERENCES queststep(id) ON DELETE CASCADE, PRIMARY KEY (step_id, depends_on_step_id))`.
  - Validation on write: both steps belong to the same `quest_id`, no self-edge, no cycles (DFS over the quest's steps).
  - Migration: every existing step with `wait_previous = 1` gets an edge to the immediately preceding step by `sort_order` in the same quest.
  - Moving a step to another quest (`stepmove.go`) clears its dependency edges.
- Creation & templates (`StepCreate`, templates, `sink.template_create` / `.quests-ci.yaml`):
  - Steps accept an optional local `key` (unique within the payload, e.g. `"lint"`, `"test"`, `"build"`) and `depends_on: string[]` referencing those keys.
  - `wait_previous: true` remains accepted as shorthand (resolved to a dependency on the previous step in the array).
- Updates (`StepUpdate`):
  - Accepts `depends_on_ids: int64[]` to set/replace a step's dependencies.

### 2. Explicit step statuses and blocking invariants

Every step has a stored `status` (orthogonal to runner `run_status`):

| Status | Meaning | Unblocks dependents? |
|---|---|---|
| `pending` | Not finished yet (default) | No |
| `done` | Completed (`progress_current >= progress_total`) | Yes |
| `failed` | Explicitly failed (with optional `fail_reason` text) | No |
| `skipped` | Explicitly skipped (manual or script/policy) | Yes |

Derived availability for a `pending` step:

- **`blocked`**: at least one `depends_on` step is not in `{done, skipped}`. (UI distinguishes normal waiting vs blocked by a `failed` ancestor.)
- **`ready`** (on the **active frontier**): every `depends_on` step is in `{done, skipped}` (or `depends_on` is empty).

Invariants enforced in both backend and UI:

- **Cannot complete a blocked step:** manual completion / progress bump on a `blocked` step is rejected by the API (`409 Conflict`) and disabled in the UI with a tooltip naming the blocking steps.
- **Uncompleting a step with satisfied dependents:** reverting a `done` / `skipped` step back to `pending` is rejected while any dependent step is already `done` (prevents silent broken state; user uncompletes downstream first or removes the edge).
- **Scheduler gating:** `schedule/checks.go` enqueues checks/jobs only for `ready` steps (replacing the linear `wait_previous` check).
- **Step retry:** a `failed` step exposes a `Retry` action that resets `step.status = pending`, clears `fail_reason`, and resets `run_status = idle`. If the quest has no remaining `failed` steps, the quest leaves `failed` (returning to `in_progress` and dismissing `failure_inbox`), resuming the DAG from the retried step without re-running already `done` branches.

### 3. Quest `in_progress` status and per-quest `failure_policy`

#### Technical status `in_progress` («В работе»)
- Add `StatusInProgress QuestStatus = "in_progress"` to `journal.QuestStatus`.
- Open/working quests are `status IN ('active', 'in_progress')` across Journal lists, scheduler, deadlines, HUD, and MCP.
- Automatic transition `active → in_progress` happens as soon as any real work starts:
  - a step is completed, skipped, or receives manual/poll progress (`progress_current > 0`), or
  - the first ready automated step begins execution / checking (job claimed / `run_status = running` or first check run recorded).
- `SyncStatusFromSteps`:
  - All steps in `{done, skipped}` (with at least one step) → `completed`.
  - Any step transitions to `failed` → quest immediately transitions to `failed` (and enters `failure_inbox` when caused by automation).

#### Per-quest failure policy (`failure_policy`)
Add `failure_policy` to `quest` (and `template` / `emit_spec`), default `fail_fast`:

- **`fail_fast`**: when a step fails, the quest becomes `failed`, active runner jobs of other steps in the quest are canceled, and no further steps are scheduled.
- **`continue`**: when a step fails, the quest still immediately becomes `failed` (and enters `failure_inbox` for visibility), descendants of the failed step remain blocked, **but independent parallel branches in the DAG continue running** to completion (scheduler admits `status == failed && failure_policy == "continue"` for ready non-failed steps).

### 4. Journal separation: imperative tasks vs automated processes

Instead of a separate "Awaiting" bucket (a hybrid quest whose frontier reached a manual step is simply an imperative task), the Journal classifies open quests dynamically by their **active frontier** (computed on the backend in `QuestSummary` so sidebar, search, HUD, and MCP share one source of truth):

- A step on the frontier is **auto-driven** if it has attached automation (`check_command` or `script_id`), regardless of `run_mode` (`once`, `poll`, or `watch`).
- **`QuestRead.automated` / `QuestSummary.automated` (`bool`)** is derived on the fly: true when the quest has at least one step and **every** step has automation (no manual `automated` checkbox in quest/template forms).
- **`QuestSummary.in_auto_progress` (`bool`)**: true when `quest.status IN ('active', 'in_progress')`, `failure_inbox == false`, the active frontier is non-empty, and **every** step on the frontier is auto-driven.
- **Journal sidebar filter bar** (replacing the expanded «Провалено» section):
  - Default view: **imperative quests** (`!in_auto_progress && !failure_inbox`) — manual quests, manual quests with `poll`/`watch` auto-checks, and hybrid quests that have reached at least one manual step on their frontier.
  - Compact filter chips at the top of the sidebar: **`В процессе (N)`** (`in_auto_progress`) and **`Провалены (M)`** (`failure_inbox`), toggling the list filter on click.

### 5. UI / UX for complex step graphs

- **Flat / linear quests:** no visual bloat — quests without dependencies render as a normal checklist; simple linear chains keep the compact vertical connector with explicit `blocked` / `failed` / `skipped` / `running` indicators and inline `Retry` / `Skip` actions.
- **Non-linear quests (trees / diamonds):** render an interactive **Mermaid flowchart** (`flowchart LR` or `TD`) inside `QuestDetail` using the existing lazy `mermaid` renderer (`frontend/src/shared/lib/markdownMermaid.ts`):
  - Color-coded node styles (`classDef`) for `ready` (highlighted active step), `running`, `done`, `failed`, `skipped`, and `blocked`, synced with the active UI theme.
  - **Bidirectional hover & click sync** between the Mermaid SVG and the step list: assign deterministic node IDs (`step_<id>`), attach DOM listeners to rendered `g.node` elements in the SVG container, and mirror hover/selection state (`hoveredStepId`) between the diagram nodes and step rows (clicking a node scrolls to / focuses the step).
  - If Mermaid's layout or interactivity hits limits later, the component can be swapped for a custom SVG/DAG renderer behind the same `StepDagView` interface without changing the data model.
- **Step editor (`StepsEditor`):** replace the single `wait_previous` checkbox with a multi-select dependency picker («Ждёт шаги…») plus a one-click «Ждать предыдущий» shortcut for linear chains.
- **Graph Map (`GraphPage`):** render `queststep_dep` edges directly instead of deriving linear edges from `wait_previous`.

## Rollout plan

1. **Migration & domain (`go/internal/journal`, `go/internal/automation`, `alembic`/`sql`):**
   - Add `queststep_dep`, `queststep.status` (`pending|done|failed|skipped`), `queststep.fail_reason`, `quest.failure_policy` (`fail_fast|continue`), `template.failure_policy`, and `StatusInProgress`.
   - Backfill `queststep_dep` from `wait_previous`; backfill `queststep.status` from `progress` / `run_status`.
   - Implement DAG validation, frontier computation, `SyncStatusFromSteps`, blocking invariants (`409` on blocked completion / unsafe uncomplete), and step retry/skip endpoints.
2. **Scheduler & execution (`go/internal/schedule`, `go/internal/execution`):**
   - Switch `checks.go` gating from `wait_previous` to DAG frontier.
   - Update `checks_apply.go` and script sinks to set `step.status = failed` + `fail_reason`, respect `failure_policy` (`fail_fast` cancels sibling jobs; `continue` lets independent branches run), and transition `active → in_progress` on first check/job start.
   - Support `key` + `depends_on` and `failure_policy` in templates and `emit_spec` / `sink.template_create`.
3. **Summary, filters & HUD (`go/internal/journal/summary.go`, `httpapi`, `mcp`, `overlay`):**
   - Compute `in_auto_progress` on `QuestSummary` and expose `in_progress` / `failure_policy` / `depends_on_ids` across HTTP API, TypeScript types (`tygo`), MCP, and HUD.
   - Replace the «Провалено» collapsible block in `QuestSidebar` with the `В процессе` / `Провалены` filter bar.
4. **Step DAG UI (`frontend/src/widgets/quest-detail`, `StepsEditor`, `GraphPage`):**
   - Add disabled state + blocking tooltip on blocked steps, explicit `failed` / `skipped` UI and `Retry` / `Skip` actions.
   - Add `StepDagView` (Mermaid flowchart with status coloring and bidirectional SVG↔list hover/click).
   - Upgrade `StepsEditor` dependency picker and `GraphPage` step edges.
