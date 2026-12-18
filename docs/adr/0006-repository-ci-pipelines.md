# ADR-0006. Repository push events and CI pipelines

- Status: **accepted** (quest=665)
- Date: 2026-12-18
- Related: ADR-0002 (execution context), ADR-0003 (script graphs), ADR-0004 (hooks 2.0), note=1152

## Context

Local bare repositories hosted by Quests (`internal/repository/transport.go`) accept `git push` over HTTP and swap the staged directory atomically, but only log the push. To build lightweight CI/CD pipelines from existing primitives (hooks, scripts, runner jobs, quests with steps) without violating the "server executes no user code" boundary, the server needs to emit a push event and give the Repositories UI a dedicated view of pipeline quests.

## Decision

### 1. Event `repository_pushed` and `repository` family

- After a successful push (`internal/repository/transport.go`, after the atomic directory swap), the server calls `Hub.PublishSilent(ws, "repository_pushed", repo.Title, extra)` with:
  - `repository_id` (`int64`), `slug` (`string`), `ref` (`string`), `tip` (`string`), `actor` (`string`);
  - `owner_kind = "repository"`, `owner_id = repo.ID` so `hookGate` (`entityKey`) enforces per-repository cooldowns automatically.
- `platform/hooks/catalog.go` adds `FamilyRepository = "repository"` and `repository_pushed`.
- `execution/graph/web.go` adds `"repository"` to `EventFamilies` and typed output ports on `source.signal` (`repository_id`, `slug`, `ref`, `tip`, `actor`, `ref_entity`, `secrets`).
- Hook execution keeps existing limits: thin hook (timeout ≤ 600 s) fetches `.quests-ci.yaml` on a runner and emits a pipeline quest via `sink.template_create`; heavy stages run as quest steps (`once`, timeout up to 6 h, `wait_previous: true`, `SIGKILL` process group on cancel/timeout so build scripts must be idempotent).
- `hookGate` cooldown coalescing ("latest event wins") is intentional for tip-builds; `runner --concurrency 1` serializes jobs on a device.

### 2. Dedicated pipeline-to-repository link (separate from `repository_link`)

- `repository_link` binds a repository to an entity (quest/questline/note) as a code reference/attachment and must not be overloaded for CI runs.
- A pipeline quest carries dedicated nullable fields on `quest`: `pipeline_repo_id` (FK to `repository(id)` `ON DELETE SET NULL`), `pipeline_ref`, and `pipeline_tip`, passed through `sink.template_create` and quest creation APIs.
- A pipeline quest remains a normal quest in the Journal, while `GET /api/repositories/{id}/pipelines` returns the repository's pipeline quests together with their steps and each step's latest `runner_job` (`state`, `progress_current`, `progress_total`, `log_tail`, `stdout`, `stderr`, timestamps).

### 3. Live step logs and Repositories UI

- `quests-runner` increases `tailKeep` from 2000 bytes to 16 KiB (`cmd/quests-runner/exec.go`) so `runner_job.log_tail` gives meaningful live build output on every heartbeat while a step is running; on completion, `stdout` and `stderr` (up to 512 KiB, secrets masked) are preserved.
- The Repositories detail pane adds a **«Пайплайны»** tab next to **«Код»**, mirroring the repository's pipeline quests, per-stage progress, and expandable live/final step logs, with a link to open the quest in Journal.
