# Architecture Deep Dive

This document details the internal mechanics of **AI Gateway Hub** across its three pure-Go services:
1. **`cmd/ai-pool`** — Multi-channel AI gateway, virtual key enforcement, dynamic concurrency scheduler, SSE/JSON usage parser, and SQLite WAL store.
2. **`cmd/smart-ai-router`** — Client-side LAN/WAN smart router with 3-strike debounce, fast body-buffered failover, and unified `/_dashboard` proxy.
3. **`cmd/ai-panel`** — Passkey-protected observability dashboard, ops proxy, passive monitor, and multi-channel alert notifier.

---

## 1. End-to-End Request Lifecycle

```mermaid
sequenceDiagram
    participant App as Client / IDE
    participant SR as smart-ai-router (:2049)
    participant Pool as ai-pool (:2049)
    participant DB as SQLite (pool.db)
    participant Primary as Primary Backend
    participant Backup as Backup / Fallback

    App->>SR: POST /v1/chat/completions (Bearer sk-pool-xxx)
    alt LAN Healthy (probe < 1.5s)
        SR->>Pool: Forward via LAN (192.168.1.100:2049)
        Note over SR,Pool: If LAN connect fails < 5s, auto-retry via WAN
    else LAN Unhealthy (3 consecutive probe failures)
        SR->>Pool: Forward via Cloudflare Tunnel (api.example.com)
    end
    Pool->>DB: Validate Virtual Key + check model/RPM/daily quota
    Pool->>Pool: pickAndAcquire() (capacity ratio & cooldowns)
    Pool->>Primary: Rewrite model/effort + inject upstream_api_key
    alt Primary returns 429 / 502 / 503 / 504
        Pool->>Pool: Parse Retry-After / earliest available -> setCooldown()
        Pool->>Backup: Failover to backup pool -> external fallbacks
        Backup-->>Pool: 200 OK (SSE stream)
    else Primary returns 200 OK
        Primary-->>Pool: 200 OK (SSE stream)
    end
    Pool-->>SR: Stream chunks immediately (X-Pool-Backend, X-Pool-Failover)
    SR-->>App: Stream chunks (X-Route-Mode: lan-direct | cloudflare-tunnel)
    Pool->>DB: Async recordRequest() (TTFT, duration, tokens, cost_usd)
```

---

## 2. `ai-pool`: Routing, Scheduling & Spillover

### 2.1 Protocol & Endpoint Routing

`ai-pool` (`cmd/ai-pool/main.go`) handles all inference and management traffic on a single HTTP listener (default `0.0.0.0:2049`):

- **Health Check**: `GET /` and `GET /healthz` return `{"service":"ai-pool","status":"ok"}`.
- **Internal Admin/Telemetry Routes** (strictly require `X-Internal-Token` or `Authorization: Bearer <internal_secret>`, constant-time compared; never accept Virtual API Keys):
  - `GET /_internal/status` (aliases `/_pool/status`, `/_router/status`): live inflight, ready accounts, capacity, cooldowns, request/429/error/failover counters.
  - `GET /_internal/metrics?from=<RFC3339>&to=<RFC3339>`: aggregated totals, per-backend breakdown, adaptive time buckets, per-model/per-key rankings, error-code counts, and TTFT/duration P50 & P95.
  - `GET /_internal/logs?limit=40&errors_only=0|1`: latest request logs (up to 200).
  - `GET / POST / PUT / DELETE /_internal/keys`: CRUD for Virtual API Keys.
  - `GET / POST / PUT / DELETE /_internal/fallbacks`: CRUD for external fallback upstreams (API keys masked unless `full=1`).
- **Inference Routes** (authenticated via `Authorization: Bearer`, `x-api-key`, `x-goog-api-key`, or `?key=` against active `virtual_keys`):
  - `GET /v1/models`: merges deduplicated model catalogs from all three built-in channels (`aistudio`, `antigravity`, `gpt`), filtered by the caller's `allowed_models` whitelist.
  - `POST /v1/responses`: routed directly to the `gpt` channel.
  - `POST /v1/images/*` and `/v1/audio/*`: routed to `aistudio`.
  - `POST /v1/chat/completions`, `/v1beta/models/<model>:generateContent`, `/v1beta/models/<model>:streamGenerateContent`, etc.: model extracted from URL path (`/models/<id>[:/]`) or JSON body `model` field, then scheduled across eligible channels.

### 2.2 Dynamic Concurrency & Cooldown Scheduler

`pickAndAcquire(r, model)` runs under `pickMu` and selects `(primary, backup)`:

1. **Catalog & Capability Matching**:
   - Every 5 minutes (`modelRefreshInterval`), `ai-pool` refreshes `/v1/models` from each built-in channel.
   - Models matching `gpt-*` (excluding `gpt-oss*`), `codex*`, `o3*`, `o4*` route to `gpt` when not in other catalogs; `claude-*` and `gpt-oss*` route to `antigravity`; `aistudio` also recognizes effort-suffixed models like `model(none)` if the base `model` is in its catalog.
2. **Dynamic Capacity Discovery**:
   - Every 2 minutes (`capacityRefreshInterval`), if `admin_user` and `admin_pass` are configured, `ai-pool` queries local adapter `/api/accounts` endpoints to count live ready accounts (`dynReady`).
   - Effective concurrency capacities:
     - `aistudio`: `base = ready`, `max = ready` (default `5.0 / 5.0` if undiscovered).
     - `antigravity`: `base = ready * 2`, `max = base * 1.5` (default `2.0 / 4.0`).
3. **Cooldown & Utilization Selection**:
   - If one candidate is cooling down for `model` and the other is not, the non-cooling channel is chosen as `primary`.
   - If both are cooling down, the channel whose cooldown expires earliest goes first.
   - Otherwise, while either channel is below `base`, the channel with the lower utilization ratio (`inflight / base`) wins; above `base`, `antigravity` absorbs burst up to `max`, then both balance by `inflight / max`.

### 2.3 Retry, Cooldown Parsing & 3-Tier Failover

Request bodies up to **32 MiB** (`maxRetryBodySize`) are buffered in memory so retries are transparent to the client. Retryable status codes are **`429`, `502`, `503`, `504`**, plus network transport errors.

When a retryable failure occurs:
1. **Cooldown Calculation (`parseCooldown`)**:
   - Non-429 errors: fixed `20s` (`defaultErrorCooldown`).
   - `429 Too Many Requests`: checks HTTP `Retry-After` header (seconds) or regex `earliest available at ([0-9T:\-]+Z)` in the error body, clamped to **`[45s, 180s]`** (default `120s`).
2. **Tier 1 → Tier 2 (Built-in Backup)**: If `backup != nil`, `ai-pool` immediately retries on `backup` and sets `X-Pool-Failover: true`.
3. **Tier 2 → Tier 3 (External Fallbacks)**: If built-in channels still return a retryable error, `ai-pool` iterates enabled `fallback_upstreams` ordered by `priority DESC, name ASC` whose `model_prefixes` match `model`.
   - Optional `model_map` rewrites `body.model` (e.g., mapping an internal alias to `google/gemini-2.5-pro` on OpenRouter).
   - `BaseURL` path normalization avoids double `/v1/v1/` prefixes.
   - Response header is tagged `X-Pool-Backend: fallback:<name>` and `X-Pool-Failover: true`.

### 2.4 Model Rewrites & Effort Injection

Before forwarding to a built-in backend, `rewriteBodyForBackend`:
- For `antigravity`, automatically converts `gemini-4-hydrogen(<effort>)` into `model: "gemini-4-hydrogen"` + `reasoning_effort: "<effort>"` (if `reasoning_effort` is not already set by the client).
- Applies configurable `model_rewrites` rules from `config.yaml` (with built-in defaults for fast-translate aliases like `translate-fast`).

---

## 3. Embedded SQLite Schema & Accounting (`cmd/ai-pool/store.go`)

`ai-pool` uses pure-Go `modernc.org/sqlite` with WAL mode (`journal_mode=WAL`, `busy_timeout=5000`, `synchronous=NORMAL`, `MaxOpenConns(1)` for safe single-writer concurrency) stored at `<data_dir>/pool.db` (`chmod 0600`).

```mermaid
erDiagram
    virtual_keys {
        TEXT id PK
        TEXT name
        TEXT key_plain UK
        INTEGER enabled
        TEXT allowed_models
        INTEGER rpm_limit
        INTEGER daily_req_limit
        INTEGER daily_token_limit
        TEXT note
        TEXT created_at
        TEXT last_used_at
    }

    fallback_upstreams {
        TEXT id PK
        TEXT name
        TEXT base_url
        TEXT api_key
        TEXT model_prefixes
        TEXT model_map
        INTEGER enabled
        INTEGER priority
    }

    request_logs {
        INTEGER id PK
        INTEGER ts
        TEXT key_id
        TEXT key_name
        TEXT backend
        TEXT model
        TEXT path
        INTEGER status
        INTEGER ttft_ms
        INTEGER duration_ms
        INTEGER input_tokens
        INTEGER reasoning_tokens
        INTEGER output_tokens
        INTEGER total_tokens
        REAL cost_usd
        INTEGER failover
        TEXT error_snippet
    }

    virtual_keys ||--o{ request_logs : "key_id"
```

**Indexes & Retention**:
- Indexes: `idx_req_ts(ts)`, `idx_req_backend_ts(backend, ts)`, `idx_req_key_ts(key_id, ts)`, `idx_req_status_ts(status, ts)`.
- **Auto-pruning**: A background loop runs every 12 hours and deletes `request_logs` older than **90 days**.
- **Adaptive Metrics Bucketing**: `queryMetrics(from, to)` dynamically picks bucket granularity based on window span: `5m` (≤2h), `15m` (≤6h), `30m` (≤12h), `1h` (≤10d), or `1d` (>10d), and computes exact sorted P50/P95 percentiles for `ttft_ms` and `duration_ms`.

---

## 4. Zero-Delay SSE Stream Usage Parsing (`cmd/ai-pool/usage_parser.go`)

`copyStreamingInspect` reads upstream responses in 32 KiB chunks, inspects each chunk in-flight, and immediately writes + flushes (`http.Flusher`) to the client—adding zero streaming latency.

1. **TTFT Measurement**: Captures `firstByte` timestamp on the very first non-empty chunk; `ttft_ms = firstByte - reqStart`.
2. **Automatic `stream_options` Injection**: For `gpt` and external fallback upstreams, `ensureStreamUsageOption` injects `"stream_options": {"include_usage": true}` on streaming `/chat/completions` requests if not already present.
3. **Multi-Format Token Extraction (`parseUsageJSON`)**:
   - **OpenAI Chat Completions**: `usage.prompt_tokens`, `usage.completion_tokens`, `usage.completion_tokens_details.reasoning_tokens`, `usage.total_tokens`.
   - **OpenAI Responses API (`/v1/responses`)**: `usage.input_tokens` / `response.usage.input_tokens`, `output_tokens`, `output_tokens_details.reasoning_tokens`, `total_tokens`.
   - **Gemini Native (`/v1beta`)**: `usageMetadata.promptTokenCount`, `candidatesTokenCount`, `thoughtsTokenCount`, `totalTokenCount`.
4. **Memory Bounds**: SSE line buffer resets if a single line exceeds 256 KiB; non-SSE responses cap inspection capture at 256 KiB and truncate `error_snippet` to 320 chars.
5. **Cost Estimation**: `estimateModelCostUSD` estimates USD cost per million input/output+reasoning tokens across Claude, GPT/Codex, o3/o4, Gemini Flash/Lite, and default tiers.

---

## 5. `smart-ai-router`: 3-Strike Debounce & Unified Local Dashboard Proxy

### 5.1 Health Probing & 3-Strike Debounce (`cmd/smart-ai-router/main.go`)

Each route in `smart-ai-router` runs an independent background health probe against its `lan_target + probe_path`:

- **Probe Cadence**: Every **4 seconds** (`probeInterval`), with a **1.5-second** timeout (`probeTimeout`) and `DisableKeepAlives: true` (fresh TCP connection every probe to avoid stale socket false positives).
- **Content Verification**: A probe succeeds only when `HTTP 200` is returned **and** the response body (first 4 KiB) contains `probe_token` (e.g., `"ai-pool"` for `/healthz`, `"has_passkey"` for `/auth/status`).
- **3-Strike Debounce (`lanFailThreshold = 3`)**:
  - Single transient Wi-Fi hiccups do **not** flap traffic to WAN.
  - Only after **3 consecutive failures (~12 seconds)** does `lanHealthy` flip from `true` to `false`.
  - Recovery back to LAN is immediate on the first healthy probe (resets `lanFailCount` to `0` and records `lanRTTMs`).
- **In-Flight LAN → WAN Retry**:
  - Even if `lanHealthy` is still `true` when you walk out of Wi-Fi range, requests with `Content-Length <= 32 MiB` are buffered.
  - If the LAN reverse proxy fails within **5 seconds** of request start, `smart-ai-router` transparently replays the request over `wanProxy` (Cloudflare Tunnel) with a browser-compatible `User-Agent` fallback if the client sent an empty / `Python` / `Go-http-client` UA.
  - Every response includes `X-Route-Mode: lan-direct` or `X-Route-Mode: cloudflare-tunnel`.

### 5.2 Unified Local Dashboard Proxy (`cmd/smart-ai-router/dashboard.go`)

To avoid maintaining two separate UIs, `smart-ai-router` proxies local dashboard routes on **any** configured route port directly to `ai-panel` (via its own LAN/WAN `panelSP`):

| Local Route (`127.0.0.1:<port>`) | Upstream Path on `ai-panel` | Injected Headers |
| :--- | :--- | :--- |
| `/_dashboard` or `/_dashboard/` | `/` | `X-Internal-Token`, `X-Local-Router-Status` |
| `/_dashboard/api` | `/api/dashboard` | `X-Internal-Token`, `X-Local-Router-Status` |
| `/_dashboard/proxy/*` | `/*` (prefix `/_dashboard/proxy` stripped) | `X-Internal-Token`, `X-Local-Router-Status` |

`X-Local-Router-Status` carries a compact JSON payload containing live mode (`lan-direct` vs. `cloudflare-tunnel`) and LAN RTT (`ms`) for each configured channel, which `ai-panel` renders as real-time status pills in the UI.

---

## 6. `ai-panel`: Passive Monitoring & Active Alerting

- **Passive Read-Only Monitor (`cmd/ai-panel/warmup.go`)**: Polls local adapter status and `ai-pool` 15-minute metrics every **15 minutes** (`quotaPollInterval`) and checks upstream release versions every **30 minutes** (`updateCheckInterval`). Automated synthetic inference/heartbeat prompts are permanently disabled.
- **Active Alert Notifier (`cmd/ai-panel/notify.go`)**: Evaluates `danger`, `update`, subscription expiry notices, and 15-minute 429 spikes (`>= 10` rate-limited requests). Dispatches concurrently to configured **Bark**, **Telegram Bot**, **Feishu**, and **DingTalk** webhooks with per-event cooldown deduplication (default `360` minutes, persisted in `<data_dir>/settings.json`).
