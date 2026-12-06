<div align="center">

<img src="./docs/assets/hero-banner.png" alt="AI Gateway Hub Banner" width="100%" />

<h1>✦ AI Gateway Hub ✦</h1>

<p>
  <strong>Lightweight, pure-Go, zero-CGO self-hosted Multi-Provider AI Gateway · Cross-Network LAN/WAN Smart Router · Passkey Observability Console</strong>
</p>

<p>
  <a href="https://github.com/hawking-speed/ai-gateway-hub/actions/workflows/ci.yml"><img src="https://github.com/hawking-speed/ai-gateway-hub/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <img src="https://img.shields.io/badge/Go-1.26%2B-4f7fd9?style=flat&logo=go&logoColor=white" alt="Go 1.26+" />
  <img src="https://img.shields.io/badge/CGO-Disabled%20(Pure%20Go)-5aa987?style=flat" alt="Pure Go" />
  <img src="https://img.shields.io/badge/Storage-Embedded%20SQLite%20WAL-d4825a?style=flat&logo=sqlite&logoColor=white" alt="SQLite WAL" />
  <img src="https://img.shields.io/badge/Auth-WebAuthn%20Passkey-7c6fd6?style=flat" alt="Passkey" />
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-5aa987?style=flat" alt="MIT" /></a>
</p>

<p>
  <a href="./README.md">简体中文</a> &nbsp;·&nbsp;
  <strong>English</strong> &nbsp;·&nbsp;
  <a href="./docs/ARCHITECTURE.md">Architecture</a> &nbsp;·&nbsp;
  <a href="./docs/DEPLOYMENT.md">Deployment</a> &nbsp;·&nbsp;
  <a href="./SECURITY.md">Security</a>
</p>

</div>

---

## Core Components

<table>
  <tr>
    <td align="center" width="33%">
      <img src="./docs/assets/icon-pool.png" alt="ai-pool" width="140" /><br />
      <strong><code>ai-pool</code></strong><br />
      <sub>Multi-Channel Gateway · 429 Spillover · SQLite</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/icon-router.png" alt="smart-ai-router" width="140" /><br />
      <strong><code>smart-ai-router</code></strong><br />
      <sub>Zero-Config LAN Direct & WAN Failover</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/icon-panel.png" alt="ai-panel" width="140" /><br />
      <strong><code>ai-panel</code></strong><br />
      <sub>Passkey Console · Visual Ops · Alert Push</sub>
    </td>
  </tr>
</table>

---

## Overview

**AI Gateway Hub** unifies your own **BYO OpenAI- and Gemini-compatible backends** (official provider APIs, self-hosted protocol adapters, Ollama, OpenRouter, DeepSeek, etc.) behind a single resilient endpoint while solving four everyday self-hosting problems:

1. **Multi-Channel Pool & 429 Spillover (`ai-pool`)**: Serves `/v1/*`, `/v1/responses`, and `/v1beta/*` from one gateway, balances traffic by live concurrency capacity, cools down rate-limited upstreams on `429 / 502 / 503 / 504`, and fails over seamlessly to backup channels or external fallback providers.
2. **Zero-Config LAN/WAN Switching (`smart-ai-router`)**: Exposes stable `127.0.0.1` ports on your macOS / Windows / Linux workstation. Probes your LAN gateway every 4 seconds with 3-strike debounce so you get sub-millisecond direct LAN routing at home and automatic Cloudflare Tunnel failover on the road—without ever touching IDE configs.
3. **Passkey Observability & Visual Ops (`ai-panel`)**: Single-binary web console protected by WebAuthn Passkeys (Touch ID / Face ID / Windows Hello) with an optional **Passkey-only lock**. Tracks TTFT/P95 latency, token/cost accounting, Virtual API Keys, external fallbacks, and active push alerts.
4. **Zero External Dependencies, Runs Anywhere**: Pure Go + `modernc.org/sqlite` (`CGO_ENABLED=0`). Runs natively on **Linux, macOS, Windows, Android Termux**, or Docker.

---

## Architecture

```mermaid
flowchart LR
    subgraph Clients["Clients / IDEs / Mobile Apps"]
        C1["Cursor / Claude Code / Codex CLI"]
        C2["Cherry Studio / Chatbox / Open WebUI"]
        C3["Immersive Translate / iOS & Android Apps"]
    end

    subgraph LocalRouter["Client Side: smart-ai-router (127.0.0.1)"]
        SR["LAN/WAN Smart Router · 4s Probe · 3-Strike Debounce · 5s Retry"]
        LDP["Local Unified Dashboard Proxy · /_dashboard & /_dashboard/proxy/*"]
    end

    subgraph Edge["Public Edge: Cloudflare Tunnel"]
        CF_API["api.example.com · Path Lockdown ^/(v1(beta)?(/|$)|healthz$)"]
        CF_PANEL["panel.example.com · Passkey + Session Protected"]
        CF_404["All Other Admin Paths → HTTP 404"]
    end

    subgraph Server["Server Side: Linux / Docker / Android Termux"]
        POOL["ai-pool (:2049) · Virtual Keys · Pool Scheduling · 429 Cooldown · SSE Metering"]
        DB[("Embedded SQLite (WAL) · pool.db")]
        PANEL["ai-panel (:2080) · WebAuthn Passkey · Visual Ops · Alerting"]
    end

    subgraph Upstreams["BYO OpenAI / Gemini Compatible Backends"]
        U1["Primary Pool Adapters A / B / GPT (:2048 / :8017 / :8317)"]
        U2["External Fallback Upstreams · OpenRouter / DeepSeek / Ollama / Official APIs"]
    end

    subgraph Alerts["Active Alert Channels"]
        AL["Bark / Telegram / Feishu / DingTalk"]
    end

    Clients -->|"Stable localhost ports"| SR
    Clients -->|"Mobile direct"| CF_API
    SR -->|"At Home: LAN Direct (192.168.1.100)"| POOL
    SR -->|"Away: Auto WAN Failover"| CF_API
    LDP -->|"Injects X-Internal-Token"| PANEL
    CF_API --> POOL
    CF_PANEL --> PANEL
    POOL <--> DB
    PANEL -->|"X-Internal-Token → /_internal/*"| POOL
    PANEL --> AL
    POOL -->|"Primary Balance + Failover"| U1
    POOL -->|"429/5xx Spillover"| U2
```

---

## Feature Matrix

| Component | Capability | Details |
| :--- | :--- | :--- |
| **Unified Gateway (`ai-pool`)** | Multi-Protocol Routing | Handles OpenAI `/v1/chat/completions`, `/v1/models`, `/v1/images/*`, `/v1/audio/*`, OpenAI Responses `/v1/responses`, and native Gemini `/v1beta/models/*` |
| **Scheduling (`ai-pool`)** | Dynamic Concurrency & 429 Spillover | Discovers live ready-account capacity, balances by utilization ratio, parses `Retry-After` / `earliest available at` into per-model cooldowns (45s–180s), and spills over to backup pools and external fallbacks on `429/502/503/504` |
| **Model Rewrites (`ai-pool`)** | Alias Mapping & Effort Injection | Per-backend rewrite rules (e.g., `translate-fast` or `model(effort)`) that map model IDs and inject `reasoning_effort` automatically |
| **Accounting (`ai-pool`)** | Embedded SQLite (WAL) | Zero-buffering SSE and non-SSE usage parser tracking Input / Reasoning / Output tokens, estimated USD cost, TTFT & duration P50/P95, error-code breakdown, with 90-day auto-pruning |
| **Access Control (`ai-pool`)** | Virtual API Keys | Per-key enable/disable, comma-separated model whitelist (with `*` prefix wildcards), sliding-window RPM limit, daily request cap, and daily token quota |
| **Smart Router (`smart-ai-router`)** | LAN/WAN Auto-Failover | 4-second LAN health probes with 3-strike debounce (~12s); automatic body-buffered (≤32MiB) WAN retry if LAN connection fails within 5 seconds; sets `X-Route-Mode` response header |
| **Local Console (`smart-ai-router`)** | Unified `/_dashboard` Proxy | Proxies `/_dashboard`, `/_dashboard/api`, and `/_dashboard/proxy/*` to `ai-panel` with `X-Internal-Token` and `X-Local-Router-Status` (live LAN RTT pills) |
| **Authentication (`ai-panel`)** | WebAuthn Passkey | Touch ID / Face ID / Windows Hello login, 1-click **Passkey-Only lock** (disables password auth), brute-force rate limiting (8 attempts / 5 min), and CSRF Origin validation |
| **Visual Ops (`ai-panel`)** | 1-Click Operations | Manage Virtual Keys, external fallback priority & model maps, live error logs, per-channel latency ping, and quick-copy client snippets |
| **Active Alerting (`ai-panel`)** | Multi-Channel Push | Supports **Bark, Telegram, Feishu, and DingTalk** with cooldown deduplication (default 360 min) for 15-min 429 spikes (≥10), upstream health issues, and version updates |
| **Cross-Platform** | Static Single Binaries | `CGO_ENABLED=0` cross-builds for `linux/amd64`, `linux/arm64` (including Android Termux), `darwin/arm64`, `darwin/amd64`, and `windows/amd64` (`-H=windowsgui` windowless router) |

---

## Supported Platforms & Client Apps

Any client supporting custom OpenAI or Gemini base URLs works out of the box:

| Client / App | Base URL | Protocol | Recommended Setup |
| :--- | :--- | :--- | :--- |
| **Cursor** | `http://127.0.0.1:2049/v1` or `https://api.example.com/v1` | OpenAI Chat | Route via `smart-ai-router` on desktop |
| **Claude Code** | `http://127.0.0.1:2049` or `https://api.example.com` | OpenAI / Adapter | Pair with scoped Virtual Key + model whitelist |
| **Codex CLI** | `http://127.0.0.1:2049/v1` | OpenAI `/v1/responses` | Automatically routed to GPT backend with `stream_options.include_usage` |
| **Cherry Studio** | `http://127.0.0.1:2049/v1` | OpenAI / Gemini | Auto-fetches merged catalog via `/v1/models` |
| **Chatbox** | `http://127.0.0.1:2049/v1` | OpenAI Chat | Works identically on desktop and mobile |
| **Immersive Translate** | `http://127.0.0.1:2049/v1` | OpenAI Chat | Use `translate-fast` alias for low-latency translation |
| **Open WebUI** | `http://ai-pool:2049/v1` | OpenAI Chat | Connect over Docker internal network with per-user Virtual Keys |
| **iOS / Android Apps** | `https://api.example.com/v1` or `/v1beta` | OpenAI / Gemini | Expose safely via Cloudflare Tunnel path lockdown |

---

## Quick Start

### 1. Build from Source (Go 1.26+)

```bash
git clone https://github.com/hawking-speed/ai-gateway-hub.git
cd ai-gateway-hub

# Build native binaries into ./bin/
make build-local

# Or cross-compile all target platforms into ./dist/
make build-all

# Run static analysis and unit tests
make vet && make test
```

### 2. Configure Secrets

Copy the example configs, fill in your own secrets, and restrict file permissions (`chmod 600`):

```bash
cp cmd/ai-pool/config.example.yaml cmd/ai-pool/config.yaml
cp cmd/ai-panel/config.example.yaml cmd/ai-panel/config.yaml
cp cmd/smart-ai-router/config.example.yaml cmd/smart-ai-router/config.yaml
chmod 600 cmd/*/config.yaml
```

Key settings:
- `internal_secret`: Shared across `ai-pool`, `ai-panel`, and `smart-ai-router`. **Never** reuse a client API key here.
- `upstream_api_key`: Key used by `ai-pool` when calling your local upstream adapters.
- `seed_keys`: Initial Virtual API Keys seeded into SQLite on first boot (only when `virtual_keys` is empty).

### 3. Deploy

- **Docker Compose (Recommended for servers)**: See [`deploy/docker/docker-compose.yml`](./deploy/docker/docker-compose.yml)
  ```bash
  mkdir -p deploy/docker/configs deploy/docker/data/pool deploy/docker/data/panel
  cp cmd/ai-pool/config.example.yaml deploy/docker/configs/ai-pool.yaml
  cp cmd/ai-panel/config.example.yaml deploy/docker/configs/ai-panel.yaml
  chmod 600 deploy/docker/configs/*.yaml
  docker compose -f deploy/docker/docker-compose.yml up -d --build
  ```
- **Linux systemd**: Hardened units in [`deploy/systemd/`](./deploy/systemd/) (`ai-pool.service`, `ai-panel.service`, `smart-ai-router.service`).
- **Android Termux**: 4-layer keep-alive templates in [`deploy/termux/`](./deploy/termux/) (pure bash `/dev/tcp` probes + `crond` watchdog + `Termux:Boot`).
- **macOS LaunchAgent**: [`deploy/macos/com.aigatewayhub.smart-router.plist`](./deploy/macos/com.aigatewayhub.smart-router.plist).
- **Windows Hidden Scheduled Task**: [`deploy/windows/install-task.ps1`](./deploy/windows/install-task.ps1).
- **Cloudflare Tunnel Path Lockdown**: [`deploy/cloudflare/tunnel-ingress.example.yaml`](./deploy/cloudflare/tunnel-ingress.example.yaml).

See the full step-by-step [**Deployment Guide (`docs/DEPLOYMENT.md`)**](./docs/DEPLOYMENT.md).

---

## Ecosystem / Composable Architecture

**AI Gateway Hub** is intentionally scoped to the **Inference & Observability Plane**—high-availability model routing, quota governance, cross-network acceleration, and telemetry.

It composes cleanly with an independent **MCP (Model Context Protocol) multi-device execution layer**:
- **Inference Layer (AI Gateway Hub)**: Delivers unified OpenAI/Gemini APIs, 429 spillover, and per-key accounting to every client and coding agent.
- **Execution Layer (Standalone MCP Servers)**: Handles filesystem, shell, browser, or cross-device automation over standard MCP without sharing gateway credentials or mixing execution privileges with inference routing.

---

## License

Released under the [MIT License](./LICENSE).
