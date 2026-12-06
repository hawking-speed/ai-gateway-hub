# AI Gateway Hub

> 轻量级、纯 Go、零 CGO 依赖的自托管 **多通道 AI 聚合网关 (`ai-pool`)**、**跨网段 LAN/WAN 智能路由器 (`smart-ai-router`)** 与 **Passkey 可观测性运维控制台 (`ai-panel`)**。

[English](./README_EN.md) | **简体中文** | [架构深度解析](./docs/ARCHITECTURE.md) | [多平台部署指南](./docs/DEPLOYMENT.md) | [安全模型](./SECURITY.md)

![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)
![CGO](https://img.shields.io/badge/CGO-Disabled%20(Pure%20Go)-success)
![SQLite](https://img.shields.io/badge/Storage-Embedded%20SQLite%20WAL-003B57?logo=sqlite&logoColor=white)
![Auth](https://img.shields.io/badge/Auth-WebAuthn%20Passkey-blueviolet)
![License](https://img.shields.io/badge/License-MIT-green)

---

## 核心定位

**AI Gateway Hub** 将你自有的多路 **OpenAI / Gemini 兼容后端**（官方 API、自托管协议适配器、Ollama、OpenRouter、DeepSeek 等）统一收敛为单一高可用入口，同时解决个人与小团队自建 AI 基础设施中的四个核心痛点：

1. **多通道统一调度与 429 溢出兜底 (`ai-pool`)**：单一端点同时承接 `/v1/*`、`/v1/responses` 与 `/v1beta/*`，按实时并发容量均衡分发，遇到 `429 / 502 / 503 / 504` 自动冷却并无缝故障转移到备用池或外部兜底上游。
2. **在家毫秒级直连 · 出门无感切公网 (`smart-ai-router`)**：在 macOS / Windows / Linux 终端侧提供稳定 `127.0.0.1` 地址，每 4 秒探测局域网健康度（3 次连续失败防抖），网络切换时无需修改 IDE 或客户端配置。
3. **Passkey 硬件生物识别与可观测性面板 (`ai-panel`)**：单二进制内嵌 UI，支持 Touch ID / Face ID / Windows Hello（WebAuthn）及 Passkey 独占锁，提供 TTFT/P95 延迟、Token 与费用估算、虚拟 Key 策略及主动告警推送。
4. **零外部依赖、全平台通吃**：纯 Go + `modernc.org/sqlite` 静态编译，单文件直接运行于 **Linux / macOS / Windows / Android Termux** 或 Docker 容器。

---

## 系统架构

```mermaid
flowchart LR
    subgraph Clients["客户端 / IDE / 移动应用"]
        C1["Cursor / Claude Code / Codex CLI"]
        C2["Cherry Studio / Chatbox / Open WebUI"]
        C3["沉浸式翻译 / iOS & Android App"]
    end

    subgraph LocalRouter["终端侧: smart-ai-router (127.0.0.1)"]
        SR["LAN/WAN 智能路由 · 4s 探活 · 3-Strike 防抖 · 5s 重试"]
        LDP["本地统一控制台代理 · /_dashboard & /_dashboard/proxy/*"]
    end

    subgraph Edge["公网边界: Cloudflare Tunnel"]
        CF_API["api.example.com · 路径锁定 ^/(v1(beta)?(/|$)|healthz$)"]
        CF_PANEL["panel.example.com · Passkey + Session 保护"]
        CF_404["其余管理路径 → HTTP 404"]
    end

    subgraph Server["服务端: Linux / Docker / Android Termux"]
        POOL["ai-pool (:2049) · 虚拟 Key · 并发调度 · 429 冷却 · SSE 计量"]
        DB[("Embedded SQLite (WAL) · pool.db")]
        PANEL["ai-panel (:2080) · WebAuthn Passkey · 可视化运维 · 主动告警"]
    end

    subgraph Upstreams["BYO OpenAI / Gemini 兼容上游"]
        U1["主通道池 A / B / GPT 适配器 (:2048 / :8017 / :8317)"]
        U2["外部兜底上游 · OpenRouter / DeepSeek / Ollama / 官方 API"]
    end

    subgraph Alerts["主动告警渠道"]
        AL["Bark / Telegram / 飞书 / 钉钉"]
    end

    Clients -->|"本机固定地址"| SR
    Clients -->|"移动设备直连"| CF_API
    SR -->|"在家 LAN 直连 (192.168.1.100)"| POOL
    SR -->|"外出自动切 WAN"| CF_API
    LDP -->|"注入 X-Internal-Token"| PANEL
    CF_API --> POOL
    CF_PANEL --> PANEL
    POOL <--> DB
    PANEL -->|"X-Internal-Token → /_internal/*"| POOL
    PANEL --> AL
    POOL -->|"主通道均衡 + 故障转移"| U1
    POOL -->|"429/5xx 溢出兜底"| U2
```

---

## 核心特性矩阵

| 模块 | 能力 | 说明 |
| :--- | :--- | :--- |
| **协议与路由 (`ai-pool`)** | 统一多协议入口 | 同时支持 OpenAI `/v1/chat/completions`、`/v1/models`、`/v1/images/*`、`/v1/audio/*`、OpenAI Responses `/v1/responses` 以及 Gemini 原生 `/v1beta/models/*` |
| **调度与高可用 (`ai-pool`)** | 动态并发 & 429 溢出 | 自动发现上游就绪容量并按负载比分配；遇到 `429/502/503/504` 自动解析 `Retry-After` / `earliest available at` 进入冷却（45s–180s），依次切换备用通道与外部 Fallback 上游 |
| **模型改写 (`ai-pool`)** | 规则映射 & Effort 注入 | 支持按通道将模型别名（如 `translate-fast` 或 `model(effort)`）改写为目标模型并自动注入 `reasoning_effort` |
| **计量与存储 (`ai-pool`)** | 嵌入式 SQLite (WAL) | 零流式延迟解析 SSE / 非流式响应的 Input / Reasoning / Output Token 与费用估算，记录 TTFT / Duration P50 & P95、错误码分布，自动保留 90 天历史 |
| **多租户策略 (`ai-pool`)** | Virtual API Keys | 支持独立虚拟 Key 创建/启停/删除、逗号分隔模型白名单（含前缀通配 `*`）、滑动窗口 RPM 限流、每日请求数与每日 Token 配额 |
| **跨网路由 (`smart-ai-router`)** | LAN/WAN 无感切换 | 4 秒周期性健康探活 + 3 次连续失败防抖（~12s）；LAN 首包 5 秒内建连失败自动携带请求体（≤32MiB）无缝切 WAN 重试；注入 `X-Route-Mode` 响应头 |
| **本地控制台 (`smart-ai-router`)** | 统一 `/_dashboard` 代理 | 本地访问 `/_dashboard` 时自动注入 `X-Internal-Token` 与 `X-Local-Router-Status`，免重复登录并实时展示各通道 LAN RTT |
| **安全认证 (`ai-panel`)** | WebAuthn Passkey | 支持 Touch ID / Face ID / Windows Hello 登录，支持一键开启 **Passkey-Only 独占模式**（彻底禁用密码登录），内置 5 分钟 8 次防爆破限流与 CSRF Origin 校验 |
| **可视化运维 (`ai-panel`)** | 一键运维控制台 | 在线管理虚拟 Key、外部 Fallback 优先级与模型映射、错误日志检索、通道 Ping 测速、快速复制配置 |
| **主动告警 (`ai-panel`)** | 多渠道推送与去重 | 支持 **Bark / Telegram / 飞书 / 钉钉**，监控 15 分钟内 429 限流激增（≥10 次）、通道异常与上游版本更新，内置冷却去重（默认 360 分钟） |
| **跨平台运行** | 全平台单二进制 | `CGO_ENABLED=0` 交叉编译，支持 `linux/amd64`、`linux/arm64`（含 Android Termux）、`darwin/arm64`、`darwin/amd64`、`windows/amd64`（路由器支持 `-H=windowsgui` 无窗口后台运行） |

---

## 支持平台与客户端生态

所有支持自定义 OpenAI Base URL 或 Gemini Base URL 的工具均可零改造接入：

| 客户端 / 应用 | 接入端点 | 协议 | 推荐方式 |
| :--- | :--- | :--- | :--- |
| **Cursor** | `http://127.0.0.1:2049/v1` 或 `https://api.example.com/v1` | OpenAI Chat | 电脑端通过 `smart-ai-router` 稳定接入 |
| **Claude Code** | `http://127.0.0.1:2049` 或 `https://api.example.com` | OpenAI / 兼容适配 | 配合虚拟 Key 与模型白名单使用 |
| **Codex CLI** | `http://127.0.0.1:2049/v1` | OpenAI `/v1/responses` | 自动路由至 GPT 通道并注入流式 usage 统计 |
| **Cherry Studio** | `http://127.0.0.1:2049/v1` | OpenAI / Gemini | 支持 `/v1/models` 自动拉取聚合模型列表 |
| **Chatbox** | `http://127.0.0.1:2049/v1` | OpenAI Chat | 桌面端与移动端统一配置 |
| **沉浸式翻译 (Immersive Translate)** | `http://127.0.0.1:2049/v1` | OpenAI Chat | 推荐使用 `translate-fast` 别名低延迟翻译 |
| **Open WebUI** | `http://ai-pool:2049/v1` | OpenAI Chat | Docker 内网直连，按成员分配不同虚拟 Key |
| **iOS / Android 移动客户端** | `https://api.example.com/v1` 或 `/v1beta` | OpenAI / Gemini | 通过 Cloudflare Tunnel 路径锁定安全访问 |

---

## 快速开始

### 1. 本地源码构建（Go 1.26+）

```bash
git clone https://github.com/example/ai-gateway-hub.git
cd ai-gateway-hub

# 编译本机可执行文件到 ./bin/
make build-local

# 或全平台交叉编译到 ./dist/
make build-all

# 运行静态检查与单元测试
make vet && make test
```

### 2. 准备配置文件

分别复制示例配置并替换占位密钥（**务必设置 `chmod 600`**）：

```bash
cp cmd/ai-pool/config.example.yaml cmd/ai-pool/config.yaml
cp cmd/ai-panel/config.example.yaml cmd/ai-panel/config.yaml
cp cmd/smart-ai-router/config.example.yaml cmd/smart-ai-router/config.yaml
chmod 600 cmd/*/config.yaml
```

核心必填项：
- `internal_secret`：`ai-pool`、`ai-panel` 与 `smart-ai-router` 三者必须一致，且**绝对不能**与客户端虚拟 API Key 相同。
- `upstream_api_key`：`ai-pool` 调用本地上游适配器时使用的上游鉴权密钥。
- `seed_keys`：首次启动且 SQLite `virtual_keys` 表为空时自动写入的初始客户端密钥。

### 3. 启动服务

- **Docker Compose（推荐服务端部署）**：参见 [`deploy/docker/docker-compose.yml`](./deploy/docker/docker-compose.yml)
  ```bash
  mkdir -p deploy/docker/configs deploy/docker/data/pool deploy/docker/data/panel
  cp cmd/ai-pool/config.example.yaml deploy/docker/configs/ai-pool.yaml
  cp cmd/ai-panel/config.example.yaml deploy/docker/configs/ai-panel.yaml
  chmod 600 deploy/docker/configs/*.yaml
  docker compose -f deploy/docker/docker-compose.yml up -d --build
  ```
- **Linux systemd**：使用 [`deploy/systemd/`](./deploy/systemd/) 下的加固 Unit 文件（`ai-pool.service`、`ai-panel.service`、`smart-ai-router.service`）。
- **Android Termux**：使用 [`deploy/termux/`](./deploy/termux/) 下的 4 层保活方案（纯 bash `/dev/tcp` 探活 + `crond` 守护 + `Termux:Boot` 自启）。
- **macOS LaunchAgent**：使用 [`deploy/macos/com.aigatewayhub.smart-router.plist`](./deploy/macos/com.aigatewayhub.smart-router.plist)。
- **Windows 无窗口后台任务**：运行 [`deploy/windows/install-task.ps1`](./deploy/windows/install-task.ps1)。
- **Cloudflare Tunnel 安全暴露**：参考 [`deploy/cloudflare/tunnel-ingress.example.yaml`](./deploy/cloudflare/tunnel-ingress.example.yaml)。

完整分步教程请阅读 [**多平台部署指南 (`docs/DEPLOYMENT.md`)**](./docs/DEPLOYMENT.md)。

---

## 仓库结构

```text
ai-gateway-hub/
├── cmd/
│   ├── ai-pool/            # 多通道聚合网关 + SQLite 计量 + 虚拟 Key 策略
│   ├── ai-panel/           # Passkey 可观测性与可视化运维控制台
│   └── smart-ai-router/    # 跨网段 LAN/WAN 智能路由器 + 本地 /_dashboard 代理
├── deploy/
│   ├── docker/             # Multi-stage Dockerfile & docker-compose.yml
│   ├── systemd/            # 加固版 systemd service 模板
│   ├── termux/             # Android Termux 启动脚本与 4 层保活守护
│   ├── macos/              # macOS LaunchAgent plist 模板
│   ├── windows/            # Windows 无窗口 Scheduled Task 安装/卸载脚本
│   └── cloudflare/         # Cloudflare Tunnel 路径锁定 ingress 示例
├── docs/
│   ├── ARCHITECTURE.md     # 路由算法、SQLite Schema、SSE 解析与防抖机制深潜
│   └── DEPLOYMENT.md       # 全平台分步部署与运维指南
├── Makefile                # 本地构建、跨平台交叉编译、vet 与 test
├── SECURITY.md             # 纵深防御安全清单与漏洞披露策略
├── README.md               # 中文主文档
└── README_EN.md            # English Documentation
```

---

## 生态与可组合架构（Ecosystem / Composable Architecture）

**AI Gateway Hub** 严格聚焦于 **推理路由层（Inference & Observability Plane）**——只做稳定、低延迟、可审计的模型 API 聚合、跨网选路与配额观测，不耦合具体的 Agent 工具执行逻辑。

它可以与独立的 **基于 MCP（Model Context Protocol）的多设备执行层** 清晰解耦、自由组合：
- **推理层（本项目）**：通过 `smart-ai-router` → `ai-pool` 为所有桌面/移动端 AI 客户端提供统一的 OpenAI/Gemini 模型接口、自动 429 兜底与 Token 成本追踪。
- **执行层（独立 MCP 服务）**：由本地或跨设备的 MCP Server 负责文件操作、终端命令、浏览器自动化或家居/硬件控制，通过标准 MCP 协议与 IDE / Agent 客户端交互。

两层之间通过标准协议完全解耦，既可独立升级，又能将推理密钥、配额边界与设备执行权限清晰隔离。

---

## 许可证

本项目基于 [MIT License](./LICENSE) 开源。
