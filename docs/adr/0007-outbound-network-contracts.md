# ADR-0007. Trust model and outbound network contracts

- Status: **accepted**, implemented in quest=753
- Date: 2026-12-30
- Related: ADR-0004 (`platform/egress`), `docs/security.md`, `docs/server-limits.md`

## Context

Outbound HTTP in Quests grew into three conflicting models:

1. **Workspace automation & remote repositories** (`platform/egress`, ADR-0004) assumed a multi-tenant server where workspace owners are untrusted relative to the host network: strict allowlist, `10s` timeout, `egress_grant`, and `QUESTS_EGRESS_PROXY` forcing every request through the proxy.
2. **Account LLM providers** (`internal/llmassist`) used a separate HTTP client with per-account credentials, `180s` timeout, `QUESTS_LLM_PROXY` (bypassed for `local`), and `QUESTS_LLM_LOCAL=1`.
3. **Speech-to-text (STT)** (`internal/httpapi/stt.go`) sat in the middle: configured as a host-wide setting (`data/stt.json`), yet editable from the web UI by an owner of workspace 1, and later wrapped in `s.Egress.Do(...)` — inheriting the `10s` timeout, `QUESTS_EGRESS_ALLOW`, `QUESTS_EGRESS_PORTS` (`80,443`), `BudgetScripts`, and mandatory `QUESTS_EGRESS_PROXY` (which broke both external hosts not in `QUESTS_EGRESS_ALLOW` and Docker-network services like `http://quests-tinyasr:8095`).

## Decision

### 1. Target trust model: multi-tenant self-hosted

Quests is a **multi-tenant self-hosted** server:

- **Workspace owner ≠ host administrator.** Even the owner of workspace 1 is a tenant, not the host operator.
- **No host-admin role in the web/HTTP/MCP API.** Host-level infrastructure addresses, network policies, and server-wide integrations are configured strictly by the host administrator via environment variables or the host CLI (`quests-server`), never via HTTP write endpoints (same principle as `docs/server-limits.md`).
- **Any user-supplied URL is untrusted.** URLs authored by workspace owners or account owners (scripts, hooks, remote repos, account LLM endpoints) always pass SSRF validation and host-defined network policy.

### 2. Three outbound network classes

Every outbound HTTP request belongs to exactly one class with an explicit contract:

| Class | Consumers | Who sets URL | Transport / Package | Timeout | Proxy & bypass | SSRF / Grant |
|---|---|---|---|---|---|---|
| **1. Host integrations** | PostgreSQL, WebDAV, ClamAV, Backup SSH, **STT** | Host admin only (`env` or `quests-server` CLI; no HTTP write API) | Dedicated client per integration (never `platform/egress`) | Integration-specific (STT: `QUESTS_STT_TIMEOUT`, default `180s`; check: `10s`) | Direct by default; optional `QUESTS_STT_PROXY`; automatic direct connect for loopback, private/LAN/CGNAT IPs, single-label Docker hostnames, `*.local`/`*.internal`, plus `QUESTS_STT_NO_PROXY` / `NO_PROXY` | Trusted host config; same-origin redirect guard (max 3); no `egress_grant`, no script budgets |
| **2. Account AI providers** | LLM (`groq`, `openai`, `openrouter`, `custom`, `local`) | Account owner in web UI (per-account, sealed keys) | `internal/llmassist` | `QUESTS_LLM_TIMEOUT` (default `180s`) | `QUESTS_LLM_PROXY` (fallback `QUESTS_TG_PROXY`) for external endpoints, bypassed for `local` and hosts matching `QUESTS_LLM_NO_PROXY` / `NO_PROXY` | Public: HTTPS + connect-time public IP pinning, no redirects. Local: gated by `QUESTS_LLM_LOCAL=1`, loopback / LAN / Tailscale IP + `localhost` / `host.docker.internal`, no redirects |
| **3. Workspace automation & remotes** | `http.get`, `sink.http`, GitHub/GitLab API | Workspace owner | `platform/egress` | `QUESTS_EGRESS_TIMEOUT` (default `10s`) | `QUESTS_EGRESS_PROXY`, bypassed for hosts/CIDRs in `QUESTS_EGRESS_NO_PROXY` and literal IPs in `QUESTS_EGRESS_ALLOW_NETS` | `QUESTS_EGRESS_MODE`, `QUESTS_EGRESS_ALLOW`, `QUESTS_EGRESS_ALLOW_NETS`, `QUESTS_EGRESS_PORTS`, per-workspace `egress_grant`, rate/concurrency budgets, `egress_log` |

### 3. STT and local markup models (Host integrations)

- **STT:** configured via `QUESTS_STT_BASE`, `QUESTS_STT_MODEL`, `QUESTS_STT_KEY`, `QUESTS_STT_LANG`, `QUESTS_STT_PROXY`, `QUESTS_STT_NO_PROXY`, `QUESTS_STT_TIMEOUT` (seconds, default `180`), or persisted in `data/stt.json` via `quests-server stt set|clear`.
- **Local markup models (`punct`, `lines`, `emphasis`):** shared host ML workers configured via `QUESTS_MODEL_PUNCT`, `QUESTS_MODEL_LINES`, `QUESTS_MODEL_EMPHASIS` or `quests-server models set|clear` (`data/local-models.json`). `PUT /api/models` is removed; `GET /api/models` is read-only.
- Precedence for both matches `docs/server-limits.md`: **environment variable > saved file > built-in default**.
- `PUT /api/stt` is removed. `GET /api/stt` returns `{enabled, model, language, has_key, managed_by: "host"}` without exposing internal host URLs (`base_url`). `POST /api/stt/check` remains available to workspace owners to test connectivity to the host-configured recognizer.
- STT requests do not pass through `platform/egress`, do not require `QUESTS_EGRESS_ALLOW` or `egress_grant`, and do not consume `BudgetScripts`.

### 4. Proxy and `NO_PROXY` contract

- **`platform/egress`**: `QUESTS_EGRESS_NO_PROXY` (comma/space-separated hostnames, `*.domain` / `.domain` suffixes, or IP/CIDR prefixes) exempts matching destinations from `QUESTS_EGRESS_PROXY`. Literal IP destinations inside `QUESTS_EGRESS_ALLOW_NETS` also connect directly. Ambient `HTTP_PROXY`/`NO_PROXY` remain ignored for untrusted egress (ADR-0004). Direct connections still pass `Allow`, `Ports`, and `dialer.Control` (`Blocked(ip, AllowNets)`), so bypassing the proxy never weakens SSRF protection.
- **Host integrations (STT)**: direct by default. When `QUESTS_STT_PROXY` is set, loopback, RFC1918/ULA/CGNAT/link-local IPs, single-label Docker service names (`quests-tinyasr`, `whisper`), `localhost`, `host.docker.internal`, `*.local`, `*.internal`, and `QUESTS_STT_NO_PROXY`/`NO_PROXY` entries automatically bypass the proxy.
- **Account LLM**: `local` provider always connects directly without proxy; external providers honor `QUESTS_LLM_NO_PROXY` / `NO_PROXY` when `QUESTS_LLM_PROXY` is set.
