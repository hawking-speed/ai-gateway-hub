# Security Policy & Defense-in-Depth Checklist

**AI Gateway Hub** is designed for self-hosted, internet-reachable deployments where an inference gateway (`ai-pool`) and an operations console (`ai-panel`) sit behind a reverse proxy or Cloudflare Tunnel. This document outlines the built-in security controls, a mandatory production hardening checklist, and how to report vulnerabilities.

---

## 1. Security Architecture Overview

### 1.1 Strict Plane Isolation (`X-Internal-Token` vs. Client API Keys)

AI Gateway Hub enforces a hard boundary between **Inference Plane credentials** and **Management Plane credentials**:

| Plane | Credential | Accepted Endpoints | Comparison Method |
| :--- | :--- | :--- | :--- |
| **Inference Plane** | Virtual API Keys (`sk-pool-*` stored in SQLite `virtual_keys`) | `/v1/*`, `/v1/responses`, `/v1beta/*` on `ai-pool` (`:2049`) | Exact lookup in active `virtual_keys` table; rejected on all `/_internal/*`, `/_pool/*`, `/_router/*`, and `ai-panel` routes |
| **Management Plane** | `internal_secret` via `X-Internal-Token` header | `/_internal/*`, `/_pool/status`, `/_router/status` on `ai-pool`; `/api/dashboard`, `/api/gpt-summary`, `/api/ops/*` on `ai-panel` | `crypto/subtle.ConstantTimeCompare` (length-checked) |
| **Upstream Plane** | `upstream_api_key` | Local upstream adapters (`aistudio_url`, `agy_url`, `gpt_url`) | Injected only by `ai-pool` outbound requests; never returned to API clients |

> [!IMPORTANT]
> Never reuse your `internal_secret` as a Virtual API Key, `upstream_api_key`, or `admin_pass`. Generate an independent 32-byte random secret for each (`openssl rand -hex 32`).

- **Built-in Upstream Path Allowlist & Credential Stripping (`ai-pool`)**: Even when accessed directly over LAN or Docker without Cloudflare Tunnel, `ai-pool` enforces an explicit inference path allowlist (`/v1/*` and `/v1beta/*` only; requests to upstream admin routes such as `/api/*` or `/v0/management/*` return `HTTP 404`). Before forwarding to built-in or external fallback upstreams, `ai-pool` strips client `Cookie`, `X-Internal-Token`, `?key=` query parameters, and client auth headers so Virtual API Keys never leak to third-party providers.

### 1.2 Cloudflare Tunnel Path Lockdown

When exposing services via `cloudflared` (see [`deploy/cloudflare/tunnel-ingress.example.yaml`](./deploy/cloudflare/tunnel-ingress.example.yaml)), restrict every API hostname at the edge with explicit regex path rules and a `http_status:404` catch-all:

- **Unified Pool (`api.example.com` → `127.0.0.1:2049`)**:
  - Allow only `^/(v1(beta)?(/|$)|healthz$)`
  - Blocks all `/_internal/*`, `/_pool/*`, and `/_router/*` routes at the Cloudflare edge before traffic ever reaches your server.
- **Direct Upstream Adapters (`aistudio.example.com`, `agy.example.com`, `gpt.example.com`)**:
  - Allow only `^/v1(beta)?(/|$)`
  - Ensures built-in upstream admin dashboards and login pages return **HTTP 404** on the public internet.
- **Ops Console (`panel.example.com` → `127.0.0.1:2080`)**:
  - Exposed exclusively through `ai-panel`, which enforces WebAuthn Passkey authentication, `HttpOnly` + `Secure` + `SameSite=Lax` session cookies (30-day TTL), `X-Frame-Options: DENY`, and `X-Content-Type-Options: nosniff`.

### 1.3 Passkey-Only Mode & Brute-Force Protection

1. **WebAuthn (FIDO2 / Passkey)**: `ai-panel` binds credentials to your configured `rp_id` and `rp_origins` with `UserVerification: Required` (Touch ID / Face ID / Windows Hello / YubiKey).
2. **Passkey-Only Lock (`passkey_only: true`)**: Once at least one Passkey is registered, enable **Passkey-Only Mode** in `ai-panel` settings (`PUT /api/ops/settings`). All password login attempts to `POST /auth/password` are immediately rejected with `HTTP 403 Forbidden`.
   - Safeguard: `ai-panel` refuses to enable `passkey_only` if `passkey_count == 0`, preventing accidental lockout.
3. **Password Rate Limiting**: Before Passkey-Only Mode is enabled, `POST /auth/password` tracks client IPs (`CF-Connecting-IP` → `X-Forwarded-For` → `RemoteAddr`) and locks out after **8 failed attempts within 5 minutes** (`HTTP 429`). Passwords are verified with `subtle.ConstantTimeCompare`.

### 1.4 CSRF Origin Validation

All mutating operations on `ai-panel` (`/api/ops/keys`, `/api/ops/fallbacks`, `/api/ops/logs`, `/api/ops/aistudio/toggle`, `/api/ops/settings`, `/api/ops/notify/test`) call `isOpsAuthorized`:
- Cookie-authenticated `POST / PUT / DELETE` requests with an `Origin` header must match one of the configured `rp_origins` (case-insensitive) or a parsed loopback origin (`url.Parse` verifying `http` scheme and exact hostname `127.0.0.1` or `localhost`).
- Cross-origin requests from untrusted domains are rejected with `HTTP 401`, and `/auth/logout` requires `POST`.

### 1.5 Localhost Dashboard Proxy Trust Boundary

`smart-ai-router` binds strictly to `127.0.0.1` by default and verifies that `r.RemoteAddr` is a loopback IP (`net.ParseIP(host).IsLoopback()`) before injecting `X-Internal-Token` on `/_dashboard*`.
- **Never** bind `smart-ai-router` `listen_addr` to `0.0.0.0` on untrusted networks; keeping loopback-only bindings plus the built-in loopback IP guard ensures remote hosts cannot inherit the injected internal token.

### 1.6 File & Database Permissions

`ai-pool` and `ai-panel` automatically create their data directories with `0700` and persist sensitive runtime files (`pool.db`, `passkeys.json`, `sessions.json`, `settings.json`) with `0600`. You must also restrict all YAML configuration files manually:

```bash
chmod 600 config.yaml
chmod 700 data/
```

---

## 2. Production Hardening Checklist

Before exposing your deployment to the public internet, verify every item:

- [ ] **Unique Secrets**: `internal_secret`, `upstream_api_key`, `admin_pass`, `gpt_mgmt_secret`, and every `seed_keys[].key` are distinct, randomly generated secrets (≥32 hex chars).
- [ ] **Config Permissions**: All `config.yaml` files are `chmod 600` and excluded from version control (`.gitignore` already ignores `config.yaml`, `*.db*`, `data/`, `passkeys.json`, `sessions.json`, `settings.json`).
- [ ] **Passkey-Only Enabled**: At least two Passkeys (e.g., primary laptop + mobile device) are registered in `ai-panel`, and **Passkey-Only Mode** is turned ON.
- [ ] **Cloudflare Path Lockdown**: `api.example.com` is restricted to `^/(v1(beta)?(/|$)|healthz$)`, direct upstream hostnames are restricted to `^/v1(beta)?(/|$)`, and the final ingress rule is `service: http_status:404`.
- [ ] **Local Binding for Router**: All `smart-ai-router` `listen_addr` entries use `127.0.0.1:<port>`, never `0.0.0.0`.
- [ ] **Least-Privilege Virtual Keys**: External apps and shared users receive scoped Virtual Keys with explicit `allowed_models`, `rpm_limit`, `daily_req_limit`, and `daily_token_limit`.
- [ ] **Non-Root Runtime**: Docker containers run as non-root (`alpine` user); Linux systemd units use `User=aigateway`, `NoNewPrivileges=true`, and `ProtectSystem=strict`.
- [ ] **No Synthetic Warmup Traffic**: `ai-panel` runs read-only passive monitoring (`startPassiveMonitor`) and never sends automated heartbeat/warmup prompts to upstream providers.

---

## 3. Supported Versions

Security fixes are applied to the latest release on the `main` branch.

| Version | Supported |
| :--- | :--- |
| `main` (latest) | Yes |
| Older snapshots | Best-effort (please upgrade to `main`) |

---

## 4. Reporting a Vulnerability

If you discover a security vulnerability (authentication bypass, secret leakage, SQL injection, SSRF, CSRF bypass, etc.):

1. **Do not** open a public GitHub issue with exploit details.
2. Use **GitHub Security Advisories** ("Report a vulnerability" under the repository's **Security** tab) to submit a private report.
3. Include:
   - Affected component (`ai-pool`, `ai-panel`, `smart-ai-router`, or `deploy/*`)
   - Reproduction steps or proof-of-concept request
   - Impact assessment and any suggested remediation

We aim to acknowledge reports within **72 hours** and publish a coordinated fix once verified.
