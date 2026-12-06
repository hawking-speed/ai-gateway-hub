<div align="center">

<img src="./docs/assets/hero-banner.png" alt="AI Gateway Hub 主视觉横幅" width="100%" />

<h1>✦ AI Gateway Hub ✦</h1>

<p>
  <strong>轻量级纯 Go、零 CGO 依赖的自托管多通道 AI 聚合网关 · 跨网智能路由 · Passkey 可视化运维中枢</strong>
</p>

<p>
  <a href="https://github.com/hawking-speed/ai-gateway-hub/actions/workflows/ci.yml"><img src="https://github.com/hawking-speed/ai-gateway-hub/actions/workflows/ci.yml/badge.svg" alt="CI 状态" /></a>
  <img src="https://img.shields.io/badge/Go-1.26%2B-4f7fd9?style=flat&logo=go&logoColor=white" alt="Go 1.26+" />
  <img src="https://img.shields.io/badge/%E7%BC%96%E8%AF%91-%E7%BA%AF%20Go%20%C2%B7%20%E9%9B%B6%20CGO-5aa987?style=flat" alt="纯 Go 零 CGO" />
  <img src="https://img.shields.io/badge/%E5%AD%98%E5%82%A8-%E5%86%85%E5%B5%8C%20SQLite%20WAL-d4825a?style=flat&logo=sqlite&logoColor=white" alt="SQLite WAL" />
  <img src="https://img.shields.io/badge/%E8%AE%A4%E8%AF%81-WebAuthn%20Passkey-7c6fd6?style=flat" alt="Passkey" />
  <a href="./LICENSE"><img src="https://img.shields.io/badge/%E5%8D%8F%E8%AE%AE-MIT-5aa987?style=flat" alt="MIT 协议" /></a>
</p>

<p>
  <strong>简体中文</strong> &nbsp;·&nbsp;
  <a href="./README_EN.md">English</a> &nbsp;·&nbsp;
  <a href="./docs/ARCHITECTURE.md">架构解析</a> &nbsp;·&nbsp;
  <a href="./docs/DEPLOYMENT.md">部署指南</a> &nbsp;·&nbsp;
  <a href="./SECURITY.md">安全模型</a>
</p>

</div>

---

## ✨ 三大核心组件

**AI Gateway Hub** 将你自有的多路 **OpenAI / Gemini 兼容后端**（官方 API、自托管协议适配器、Ollama、OpenRouter、DeepSeek 等）汇聚为单一高可用入口，一套纯 Go 单文件体系跑通 **Linux / macOS / Windows / Android Termux / Docker** 全平台。

<table>
  <tr>
    <td align="center" width="33%">
      <img src="./docs/assets/icon-pool.png" alt="ai-pool 聚合网关" width="148" /><br />
      <strong>💠 聚合调度中枢 · <code>ai-pool</code></strong><br />
      <sub>多通道模型聚合 · 429 自动溢流 · SQLite 记账</sub>
      <p align="left">
        一个端口同时承接 <code>/v1/*</code>、<code>/v1/responses</code> 与 <code>/v1beta/*</code>，按动态并发负载均衡，遇限流自动冷却并切换备用池或外部兜底上游；内置虚拟 Key 限流、模型白名单与流式 Token 统计。
      </p>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/icon-router.png" alt="smart-ai-router 智能路由" width="148" /><br />
      <strong>🧭 跨网灵动路由 · <code>smart-ai-router</code></strong><br />
      <sub>在家内网直连 · 出门无感切公网</sub>
      <p align="left">
        在 Mac / Windows / Linux 本机提供固定 <code>127.0.0.1</code> 端口，每 4 秒探测局域网健康度（3 次连续防抖），回家毫秒级直连、出门自动切 Cloudflare 隧道，电脑上所有软件永不改配置。
      </p>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/icon-panel.png" alt="ai-panel 运维控制台" width="148" /><br />
      <strong>🛡️ 安全运维面板 · <code>ai-panel</code></strong><br />
      <sub>Passkey 指纹锁 · 全景观测 · 主动推送</sub>
      <p align="left">
        支持 Touch ID / Face ID / Windows Hello 免密登录与 Passkey 独占模式；提供 Token 趋势图、TTFT/P95 延迟、虚拟 Key 与兜底上游在线管理，以及 Bark / Telegram / 飞书 / 钉钉主动告警。
      </p>
    </td>
  </tr>
</table>

---

## 🗺️ 系统架构一览

```mermaid
flowchart LR
    subgraph Clients["桌面 / 移动客户端"]
        C1["Cursor / Claude Code / Codex CLI"]
        C2["Cherry Studio / Chatbox / Open WebUI"]
        C3["沉浸式翻译 / iOS & Android 应用"]
    end

    subgraph LocalRouter["终端侧：smart-ai-router (127.0.0.1)"]
        SR["LAN/WAN 智能路由 · 4s 探活 · 3次防抖 · 5s 切流重试"]
        LDP["本地统一面板代理 · /_dashboard & /_dashboard/proxy/*"]
    end

    subgraph Edge["公网边界：Cloudflare Tunnel"]
        CF_API["api.example.com · 仅放行 /v1 /v1beta /healthz"]
        CF_PANEL["panel.example.com · Passkey + 会话保护"]
        CF_404["其余管理路径 → HTTP 404"]
    end

    subgraph Server["服务端中枢：Linux / Docker / Android Termux"]
        POOL["ai-pool (:2049) · 虚拟 Key · 并发调度 · 429 冷却 · SSE 计量"]
        DB[("内嵌 SQLite (WAL) · pool.db")]
        PANEL["ai-panel (:2080) · Passkey 面板 · 可视化运维 · 主动告警"]
    end

    subgraph Upstreams["自有 OpenAI / Gemini 兼容上游"]
        U1["主通道池 A / B / GPT 适配器 (:2048 / :8017 / :8317)"]
        U2["外部兜底上游 · OpenRouter / DeepSeek / Ollama / 官方 API"]
    end

    subgraph Alerts["主动告警渠道"]
        AL["Bark / Telegram / 飞书 / 钉钉"]
    end

    Clients -->|"本机固定地址"| SR
    Clients -->|"移动设备直连"| CF_API
    SR -->|"在家局域网直连 (192.168.1.100)"| POOL
    SR -->|"外出自动切公网"| CF_API
    LDP -->|"本机回环注入内部令牌"| PANEL
    CF_API --> POOL
    CF_PANEL --> PANEL
    POOL <--> DB
    PANEL -->|"X-Internal-Token → /_internal/*"| POOL
    PANEL --> AL
    POOL -->|"主通道均衡 + 故障转移"| U1
    POOL -->|"429/5xx 溢出兜底"| U2
```

---

## 🌟 核心特性总览

| 所属模块 | 核心能力 | 详细说明 |
| :--- | :--- | :--- |
| **聚合网关 (`ai-pool`)** | 多协议统一入口 | 同时兼容 OpenAI `/v1/chat/completions`、`/v1/models`、`/v1/images/*`、`/v1/audio/*`、`/v1/responses` 以及 Gemini `/v1beta/models/*`；内置路径白名单，非 API 路径直接返回 404 |
| **聚合网关 (`ai-pool`)** | 动态并发与 429 溢流 | 自动读取上游就绪容量并按负载比调度；遇 `429/502/503/504` 解析 `Retry-After` 进入冷却（45s–180s），自动切换备用池与外部兜底上游，转发外部上游前自动剥离客户端私密凭据 |
| **聚合网关 (`ai-pool`)** | 模型别名与思考深度改写 | 支持按通道把别名（如 `translate-fast` 或 `模型名(effort)`）改写为目标模型并自动注入 `reasoning_effort` |
| **聚合网关 (`ai-pool`)** | 内嵌 SQLite 全通道记账 | 零流式延迟解析 SSE 与非流式响应中的输入 / 思考 / 输出 Token 与费用估算，统计 TTFT / 总耗时 P50 & P95 及错误码分布，自动清理 90 天前历史 |
| **聚合网关 (`ai-pool`)** | 多租户虚拟 Key 体系 | 支持在线生成、启停与吊销独立虚拟 Key，可按 Key 配置模型前缀白名单（支持 `*`）、每分钟 RPM、每日请求数与每日 Token 配额 |
| **智能路由 (`smart-ai-router`)** | 跨网无感自动切换 | 每 4 秒探测局域网主机 + 连续 3 次失败防抖（~12s）；内网建连 5 秒内失败自动携带请求体（≤32MiB）无缝切公网重试；响应头附带 `X-Route-Mode` |
| **智能路由 (`smart-ai-router`)** | 本地统一控制台代理 | 仅限本机回环地址访问 `/_dashboard` 时自动注入内部令牌与延迟状态，直接复用 `ai-panel` 前端界面，免去双份维护 |
| **运维面板 (`ai-panel`)** | Passkey 生物识别锁 | 支持 Touch ID / Face ID / Windows Hello 免密解锁与一键开启 **Passkey 独占模式**（禁用公网密码登录），内置防爆破限流、CSRF 精确校验与安全登出 |
| **运维面板 (`ai-panel`)** | 可视化运维与主动告警 | 在线管理虚拟 Key、外部兜底上游、报错日志检索与三通道测速；支持 **Bark / Telegram / 飞书 / 钉钉** 主动推送（带冷却去重防刷屏） |
| **全平台运行** | 静态零依赖单文件 | `CGO_ENABLED=0` 一键交叉编译，原生支持 Linux、macOS、Windows（支持 `-H=windowsgui` 无黑窗后台运行）、Android Termux 与 Docker |

---

## 💻 支持的客户端与工具

所有支持自定义 OpenAI 或 Gemini 接口地址的软件均可零改造直接接入：

| 应用 / 工具 | 推荐接口地址 | 使用协议 | 说明 |
| :--- | :--- | :--- | :--- |
| **Cursor** | `http://127.0.0.1:2049/v1` 或 `https://api.example.com/v1` | OpenAI 对话 | 电脑端经由 `smart-ai-router` 在家直连、出门切公网 |
| **Claude Code** | `http://127.0.0.1:2049` 或 `https://api.example.com` | 兼容接口 | 建议分配独立虚拟 Key 与模型白名单 |
| **Codex CLI** | `http://127.0.0.1:2049/v1` | `/v1/responses` | 自动分流至 GPT 通道并自动补全流式 Token 统计 |
| **Cherry Studio** | `http://127.0.0.1:2049/v1` | OpenAI / Gemini | 通过 `/v1/models` 一键拉取全通道合并模型列表 |
| **Chatbox** | `http://127.0.0.1:2049/v1` | OpenAI 对话 | 电脑端与手机端配置完全一致 |
| **沉浸式翻译** | `http://127.0.0.1:2049/v1` | OpenAI 对话 | 推荐使用 `translate-fast` 别名实现极速无思考翻译 |
| **Open WebUI** | `http://ai-pool:2049/v1` | OpenAI 对话 | Docker 内网直连，适合家庭/小团队按成员发 Key |
| **iOS / Android 应用** | `https://api.example.com/v1` 或 `/v1beta` | OpenAI / Gemini | 经 Cloudflare Tunnel 路径锁定，任意网络免翻墙直连 |

---

## 🚀 快速开始

### 1. 从源码编译（需要 Go 1.26+）

```bash
git clone https://github.com/hawking-speed/ai-gateway-hub.git
cd ai-gateway-hub

# 编译本机可执行文件到 ./bin/
make build-local

# 或一键交叉编译全平台（Linux / macOS / Windows）到 ./dist/
make build-all

# 运行静态检查与单元测试
make vet && make test
```

### 2. 准备配置文件

复制示例配置并替换其中的占位密钥（**务必设置 `chmod 600` 保护密钥文件**）：

```bash
cp cmd/ai-pool/config.example.yaml cmd/ai-pool/config.yaml
cp cmd/ai-panel/config.example.yaml cmd/ai-panel/config.yaml
cp cmd/smart-ai-router/config.example.yaml cmd/smart-ai-router/config.yaml
chmod 600 cmd/*/config.yaml
```

核心必填项说明：
- `internal_secret`：`ai-pool`、`ai-panel`、`smart-ai-router` 三端保持一致，**切勿**与客户端虚拟 Key 混用。
- `upstream_api_key`：`ai-pool` 调用本地上游适配器时使用的内部上游密钥。
- `seed_keys`：首次启动且 SQLite 密钥表为空时自动导入的初始客户端密钥。

### 3. 选择适合你的部署方式

- **🐳 Docker Compose（推荐服务器 / NAS）**：直接参考 [`deploy/docker/docker-compose.yml`](./deploy/docker/docker-compose.yml)
  ```bash
  mkdir -p deploy/docker/configs deploy/docker/data/pool deploy/docker/data/panel
  cp cmd/ai-pool/config.example.yaml deploy/docker/configs/ai-pool.yaml
  cp cmd/ai-panel/config.example.yaml deploy/docker/configs/ai-panel.yaml
  chmod 600 deploy/docker/configs/*.yaml
  docker compose -f deploy/docker/docker-compose.yml up -d --build
  ```
- **🐧 Linux systemd**：使用 [`deploy/systemd/`](./deploy/systemd/) 下的加固版服务模板。
- **📱 闲置安卓手机（Termux 24/7 常驻）**：使用 [`deploy/termux/`](./deploy/termux/) 下的 **4 层防失联保活方案**（双口 SSH + 纯 bash `/dev/tcp` 探活 + `crond` 交叉自愈 + `Termux:Boot` 开机自启）。
- **🍎 macOS 开机自启**：使用 [`deploy/macos/com.aigatewayhub.smart-router.plist`](./deploy/macos/com.aigatewayhub.smart-router.plist)。
- **🪟 Windows 无黑窗后台自启**：运行 [`deploy/windows/install-task.ps1`](./deploy/windows/install-task.ps1)。
- **☁️ Cloudflare Tunnel 公网路径锁**：参考 [`deploy/cloudflare/tunnel-ingress.example.yaml`](./deploy/cloudflare/tunnel-ingress.example.yaml)。

更详细的分步教程请参阅 [**多平台部署指南 (`docs/DEPLOYMENT.md`)**](./docs/DEPLOYMENT.md)。

---

## 📁 仓库目录结构

```text
ai-gateway-hub/
├── cmd/
│   ├── ai-pool/            # 多通道聚合网关 + SQLite 记账 + 虚拟 Key 限流 + 兜底上游
│   ├── ai-panel/           # Passkey 控制台 + 可视化运维 + 多渠道主动告警
│   └── smart-ai-router/    # 跨网 LAN/WAN 智能路由器 + 本地 /_dashboard 代理
├── deploy/
│   ├── docker/             # 多阶段 Dockerfile 与 docker-compose.yml
│   ├── systemd/            # 加固版 Linux systemd 服务模板
│   ├── termux/             # 安卓 Termux 启动脚本与 4 层防失联守护
│   ├── macos/              # macOS LaunchAgent 自启模板
│   ├── windows/            # Windows 无窗口计划任务安装/卸载脚本
│   └── cloudflare/         # Cloudflare Tunnel 路径锁定配置示例
├── docs/
│   ├── assets/             # 原创二次元主视觉横幅与模块 Q 版图标
│   ├── ARCHITECTURE.md     # 路由算法、SQLite 表结构、SSE 计量与防抖机制详解
│   └── DEPLOYMENT.md       # 全平台分步部署与运维手册
├── Makefile                # 本地构建、全平台交叉编译、静态检查与单元测试
├── SECURITY.md             # 纵深防御安全清单与漏洞披露说明
├── README.md               # 中文主文档
└── README_EN.md            # English README
```

---

## 🔗 生态联动与可组合架构

**AI Gateway Hub** 专注做好 **模型推理与可观测层**——负责稳定、低延迟、可审计的多源 API 聚合、跨网选路与配额管理，不与具体设备的本地执行权限耦合。

它可以与独立的 **基于 MCP 协议的多设备执行层** 自然组合、各司其职：
- **大脑供给层（本项目）**：通过 `smart-ai-router` → `ai-pool` 为所有电脑、手机与编程 Agent 提供统一模型入口、429 兜底与精准计量。
- **跨端执行层（独立 MCP 服务）**：负责跨设备的安全命令协作、文件互通与自动化工具调用，推理密钥与设备执行权限彻底隔离。

---

## 📄 开源协议

本项目基于 [MIT License](./LICENSE) 开源，欢迎 Star、Fork 与交流建议。
