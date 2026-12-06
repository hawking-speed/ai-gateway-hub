# Deployment Guide

This guide covers step-by-step deployment of **AI Gateway Hub** across all supported environments:

1. [Building from Source](#1-building-from-source)
2. [Docker & Docker Compose](#2-docker--docker-compose)
3. [Linux systemd (Hardened Services)](#3-linux-systemd-hardened-services)
4. [Android Termux (4-Layer Keep-Alive)](#4-android-termux-4-layer-keep-alive)
5. [macOS LaunchAgent (`smart-ai-router`)](#5-macos-launchagent-smart-ai-router)
6. [Windows Hidden Scheduled Task (`smart-ai-router`)](#6-windows-hidden-scheduled-task-smart-ai-router)
7. [Cloudflare Tunnel Path Lockdown](#7-cloudflare-tunnel-path-lockdown)

> [!TIP]
> All examples below use `example.com` and `192.168.1.100` as placeholders. Replace them with your own domain and LAN IP.

---

## 1. Building from Source

Requires **Go 1.26+** (pure Go, `CGO_ENABLED=0`; Docker builds use `golang:alpine` with `GOTOOLCHAIN=auto`).

```bash
git clone https://github.com/example/ai-gateway-hub.git
cd ai-gateway-hub

# Native build -> ./bin/{ai-pool,ai-panel,smart-ai-router}
make build-local

# Cross-compile all platforms -> ./dist/
# Targets: linux/amd64, linux/arm64, darwin/arm64, darwin/amd64, windows/amd64
make build-all

# Verify code health
make vet && make test
```

> Note: On `windows/amd64`, `make build-all` automatically builds `smart-ai-router` with `-ldflags="-s -w -H=windowsgui"` so it runs completely windowless in the background.

---

## 2. Docker & Docker Compose

Recommended for Linux servers, NAS devices, and VPS hosts.

### Step 1: Prepare Configs & Persistent Data Directories

```bash
mkdir -p deploy/docker/configs deploy/docker/data/pool deploy/docker/data/panel
cp cmd/ai-pool/config.example.yaml deploy/docker/configs/ai-pool.yaml
cp cmd/ai-panel/config.example.yaml deploy/docker/configs/ai-panel.yaml
chmod 600 deploy/docker/configs/*.yaml
```

Edit both YAML files:
- Set matching `internal_secret` in `ai-pool.yaml` and `ai-panel.yaml`.
- In `ai-panel.yaml`, set `pool_url: "http://ai-pool:2049"` (Docker Compose service name) and `rp_id: "panel.example.com"`, `rp_origins: ["https://panel.example.com"]`.
- If your upstream adapters run on the Docker host, point `aistudio_url` / `agy_url` / `gpt_url` to `http://host.docker.internal:<port>` (`extra_hosts` is already configured in `docker-compose.yml`).

### Step 2: Launch

```bash
docker compose -f deploy/docker/docker-compose.yml up -d --build
docker compose -f deploy/docker/docker-compose.yml ps
```

Verify health:
```bash
curl -s http://127.0.0.1:2049/healthz
curl -s http://127.0.0.1:2080/auth/status
```

---

## 3. Linux systemd (Hardened Services)

Ready-to-use hardened unit files live in [`deploy/systemd/`](../deploy/systemd/) (`ProtectSystem=strict`, `NoNewPrivileges=true`, `PrivateTmp=true`, non-root `aigateway` user).

```bash
# 1. Create dedicated system user and directories
sudo useradd --system --no-create-home --shell /usr/sbin/nologin aigateway
sudo mkdir -p /etc/ai-gateway-hub /var/lib/ai-gateway-hub/pool /var/lib/ai-gateway-hub/panel
sudo chown -R aigateway:aigateway /var/lib/ai-gateway-hub

# 2. Install binaries
sudo install -m 0755 bin/ai-pool /usr/local/bin/ai-pool
sudo install -m 0755 bin/ai-panel /usr/local/bin/ai-panel
# Optional on Linux desktops:
sudo install -m 0755 bin/smart-ai-router /usr/local/bin/smart-ai-router

# 3. Install configs (root:aigateway 0640)
sudo cp cmd/ai-pool/config.example.yaml /etc/ai-gateway-hub/ai-pool.yaml
sudo cp cmd/ai-panel/config.example.yaml /etc/ai-gateway-hub/ai-panel.yaml
sudo chown root:aigateway /etc/ai-gateway-hub/*.yaml
sudo chmod 0640 /etc/ai-gateway-hub/*.yaml

# 4. Install and enable systemd units
sudo cp deploy/systemd/ai-pool.service /etc/systemd/system/
sudo cp deploy/systemd/ai-panel.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now ai-pool ai-panel
sudo systemctl status ai-pool ai-panel
```

---

## 4. Android Termux (4-Layer Keep-Alive)

An always-plugged spare Android phone running Termux makes an ultra-low-power (~2W) 24/7 AI gateway node. Because `CGO_ENABLED=0` produces pure-Go `linux/arm64` binaries, `ai-pool` and `ai-panel` run natively in Termux without root.

### Step 1: Cross-Compile & Copy to Termux

On your build machine:
```bash
make build-all
scp dist/ai-pool-linux-arm64 dist/ai-panel-linux-arm64 <termux-user>@192.168.1.100:~/ai-gateway-hub/bin/
```

Inside Termux:
```bash
pkg update && pkg install -y openssh cronie termux-api
mkdir -p ~/ai-gateway-hub/bin ~/ai-gateway-hub/logs
mv ~/ai-gateway-hub/bin/ai-pool-linux-arm64 ~/ai-gateway-hub/bin/ai-pool
mv ~/ai-gateway-hub/bin/ai-panel-linux-arm64 ~/ai-gateway-hub/bin/ai-panel
chmod +x ~/ai-gateway-hub/bin/ai-pool ~/ai-gateway-hub/bin/ai-panel
chmod +x ~/ai-gateway-hub/deploy/termux/*.sh
```

Prepare `~/ai-gateway-hub/cmd/ai-pool/config.yaml` and `~/ai-gateway-hub/cmd/ai-panel/config.yaml` (`chmod 600`).

### Step 2: 4-Layer Keep-Alive Architecture

Templates in [`deploy/termux/`](../deploy/termux/) implement 4 layers of resilience:

1. **Layer 1 — Android Wake-Lock & Battery Exemption**:
   - Disable battery optimization ("Unrestricted") for both **Termux** and **Termux:Boot** in Android Settings.
   - `boot-start-example.sh` acquires `termux-wake-lock` so the CPU does not enter deep Doze sleep.
2. **Layer 2 — Pure Bash `/dev/tcp` Guardian (`keepalive-guardian.sh`)**:
   - Android 10+ SELinux restricts `/proc` inspection across UIDs. `keepalive-guardian.sh` uses pure bash `/dev/tcp/127.0.0.1/<port>` probes (no `ss`/`netstat`/`lsof` needed) and automatically restarts `ai-pool` (`start-pool.sh`) or `ai-panel` (`start-panel.sh`) if a port stops responding.
3. **Layer 3 — 1-Minute `crond` Watchdog (`check-guardian.sh`)**:
   - Ensures the guardian loop itself is resurrected if ever killed:
   ```bash
   crontab -e
   # Add:
   * * * * * bash $HOME/ai-gateway-hub/deploy/termux/check-guardian.sh >/dev/null 2>&1
   ```
4. **Layer 4 — `Termux:Boot` Auto-Start (`boot-start-example.sh`)**:
   - Starts wake-lock, dual-port OpenSSH (`8022` primary + `8023` backup), `crond`, and the guardian on every phone reboot:
   ```bash
   mkdir -p ~/.termux/boot
   cp deploy/termux/boot-start-example.sh ~/.termux/boot/start-ai-gateway.sh
   chmod +x ~/.termux/boot/start-ai-gateway.sh
   ```

> [!WARNING]
> **Android 12+ Phantom Process Killer Note**: Android 12–15 limits background phantom child processes to 32 by default and may kill long-running Termux daemons with `Process completed (signal 9)`.
> To prevent this permanently (no root required, via ADB from a computer):
> ```bash
> adb shell "/system/bin/device_config set_sync_disabled_for_tests persistent"
> adb shell "/system/bin/device_config put activity_manager max_phantom_processes 2147483647"
> ```
> On Android 14+, you can also toggle **Developer Options → Disable child process restrictions** directly on the phone.

---

## 5. macOS LaunchAgent (`smart-ai-router`)

Runs `smart-ai-router` automatically at macOS login and restarts it if it exits.

```bash
# 1. Install binary and config
mkdir -p ~/ai-gateway-hub/bin ~/.config/smart-ai-router
cp bin/smart-ai-router ~/ai-gateway-hub/bin/
cp cmd/smart-ai-router/config.example.yaml ~/.config/smart-ai-router/config.yaml
chmod 600 ~/.config/smart-ai-router/config.yaml
# Edit ~/.config/smart-ai-router/config.yaml (set internal_secret, 192.168.1.100, example.com)

# 2. Customize and install LaunchAgent plist
sed "s|YOUR_USER|$(whoami)|g" deploy/macos/com.aigatewayhub.smart-router.plist \
  > ~/Library/LaunchAgents/com.aigatewayhub.smart-router.plist

# 3. Load and verify
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.aigatewayhub.smart-router.plist
curl -s http://127.0.0.1:2049/_router/status
```

Open `http://127.0.0.1:2049/_dashboard` in your browser to verify seamless local panel access and live LAN RTT indicators.

---

## 6. Windows Hidden Scheduled Task (`smart-ai-router`)

Runs `smart-ai-router.exe` silently at logon with zero console window flicker.

1. Build or copy `dist/smart-ai-router-windows-amd64.exe` to `%LOCALAPPDATA%\ai-gateway-hub\smart-ai-router.exe`.
2. Copy `cmd/smart-ai-router/config.example.yaml` to `%LOCALAPPDATA%\ai-gateway-hub\config.yaml` and fill in your `internal_secret`, LAN IP (`192.168.1.100`), and WAN domains (`example.com`).
3. Register and start the hidden Scheduled Task:
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\deploy\windows\install-task.ps1
   ```
   To install from a custom directory:
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\deploy\windows\install-task.ps1 -InstallDir "C:\ai-gateway-hub"
   ```
4. Verify:
   ```powershell
   Invoke-RestMethod http://127.0.0.1:2049/_router/status
   ```
5. To remove later:
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\deploy\windows\uninstall-task.ps1
   ```

---

## 7. Cloudflare Tunnel Path Lockdown

Use [`deploy/cloudflare/tunnel-ingress.example.yaml`](../deploy/cloudflare/tunnel-ingress.example.yaml) as your `cloudflared` ingress template so only inference endpoints are reachable on API hostnames while admin consoles stay locked behind `ai-panel`'s Passkey gate:

```bash
# 1. Authenticate cloudflared and create a tunnel
cloudflared tunnel login
cloudflared tunnel create ai-gateway-hub

# 2. Route DNS records
cloudflared tunnel route dns ai-gateway-hub api.example.com
cloudflared tunnel route dns ai-gateway-hub panel.example.com

# 3. Copy and edit ingress config
cp deploy/cloudflare/tunnel-ingress.example.yaml ~/.cloudflared/config.yaml
# Replace YOUR_TUNNEL_ID and example.com

# 4. Run tunnel
cloudflared tunnel run ai-gateway-hub
```

### Post-Deployment Verification

Confirm that edge path lockdown is active:

```bash
# Should return 200 OK
curl -i https://api.example.com/healthz

# Should return 404 Not Found (blocked at Cloudflare edge)
curl -i https://api.example.com/_internal/status

# Should return 200 OK (Passkey login page)
curl -i https://panel.example.com/
```

Once `panel.example.com` loads:
1. Log in once with your initial `admin_pass`.
2. Register at least one **Passkey** (Touch ID / Face ID / Windows Hello) in the top-right Passkey menu.
3. Enable **Passkey-Only Mode** under Settings to permanently disable password login.
4. Optionally configure **Bark / Telegram / Feishu / DingTalk** alert webhooks and click **Test Notification**.
