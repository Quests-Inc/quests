# ADR-0008. Separate host administrator web plane (`QUESTS_ADMIN_ADDR`)

- Status: **accepted**, implemented in quest=758
- Date: 2026-12-30
- Related: ADR-0007 (`docs/adr/0007-outbound-network-contracts.md`), `docs/security.md`, `docs/server-limits.md`

## Context

Under ADR-0007, host-level integrations (STT, local markup models), operational budgets (`limits`), outbound network policies (`egress`), and infrastructure health probes (`db`, `webdav`, `clamav`, `backup`, `telegram`) are strictly host-administrator concerns and were removed from the public user UI/API (`quest=753`, `quest=757`).

Managing everything exclusively via `docker compose exec api quests-server ...` is safe, but cumbersome for routine monitoring and tuning. At the same time, adding an `is_admin` flag to the public user web app would:
1. Expose admin endpoints on the public internet-facing port (`:8080`).
2. Undermine PostgreSQL role separation (`quests_app` is deliberately denied rights to alter `egress_grant`, accounts, or backups).

## Decision

### 1. Dedicated admin HTTP listener (`QUESTS_ADMIN_ADDR`)

- `quests-server` optionally starts a second HTTP server on `QUESTS_ADMIN_ADDR` (e.g. `127.0.0.1:8766` or a Tailscale IP).
- **Disabled by default** when `QUESTS_ADMIN_ADDR` is empty.
- **Non-loopback guardrail:** binding `QUESTS_ADMIN_ADDR` to any non-loopback address without `QUESTS_ADMIN_TOKEN` refuses startup.

### 2. Authentication & CSRF protection

- When `QUESTS_ADMIN_TOKEN` is set, every `/admin/api/*` route (except `GET /admin/api/auth`, `POST /admin/api/login`, `POST /admin/api/logout`) requires either:
  - `Authorization: Bearer <token>`, or
  - an `HttpOnly; SameSite=Strict` session cookie (`quests_admin_session`) issued by `POST /admin/api/login`.
- Token verification uses constant-time comparison (`crypto/subtle.ConstantTimeCompare`).
- State-changing requests (`POST`, `PUT`, `PATCH`, `DELETE`) require either `Authorization: Bearer` or `X-Quests-Admin: 1`.
- When `QUESTS_ADMIN_TOKEN` is empty (loopback-only), the local admin UI is accessible without login.

### 3. Separate database pool (owner role)

- The public API continues to use `db.OpenPostgres` (restricted `quests_app` role + RLS).
- The admin plane opens a dedicated pool via `db.OpenPostgresOwner` (database owner role, no `SET ROLE quests_app`), matching the privilege model of `quests-server` CLI without weakening the public API.

### 4. Capabilities of the admin plane

- **Health:** full `health.Registry` snapshot (`db`, `webdav`, `clamav`, `backup`, `telegram`), server version, uptime.
- **STT:** view effective config & sources (`env`/`saved`/`default`), update/clear `data/stt.json`, live connectivity check (`httpapi.CheckSTT`).
- **Local markup models:** view installed shelves (`punct`, `lines`, `emphasis`), update/clear `data/local-models.json`.
- **Egress:** inspect `QUESTS_EGRESS_*` policy, toggle per-workspace `egress_grant`, browse recent `egress_log`.
- **Server limits:** list, set, and reset persistent `server-limits.json` overrides (with units, ranges, `restart_required`, and `clamd` warnings).
- **Accounts, workspaces & backups:** inspect accounts, workspaces/members, and recent `backuplog` entries.
- **Embedded Admin UI:** self-contained SPA embedded via `//go:embed` in `go/internal/adminapi`, served exclusively on `QUESTS_ADMIN_ADDR`.
