<p align="center">
  <img src="web/public/logo.png" alt="Pharos Logo" width="84" height="84" style="border-radius: 20px;" />
</p>

<h1 align="center">Pharos</h1>

<p align="center">
  <strong>Lightweight, Zero-CGO Server Probe &amp; VPS Fleet Monitoring Platform</strong><br />
  Single-binary Go controller · Outbound-only agent · 3-ISP latency &amp; loss strips · Traffic billing · Built-in MCP Server
</p>

<p align="center">
  <a href="https://github.com/xiaoxura/pharos/releases/latest"><img src="https://img.shields.io/github/v/release/xiaoxura/pharos?style=flat-square&color=18181b" alt="Latest Release" /></a>
  <a href="https://github.com/xiaoxura/pharos/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/xiaoxura/pharos/ci.yml?branch=main&style=flat-square&label=CI" alt="CI Status" /></a>
  <img src="https://img.shields.io/badge/Go-Zero_CGO-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go Zero CGO" />
  <img src="https://img.shields.io/badge/SQLite-Embedded_WAL-0F80CC?style=flat-square&logo=sqlite&logoColor=white" alt="Embedded SQLite WAL" />
  <img src="https://img.shields.io/badge/MCP-2025--06--18-7C3AED?style=flat-square" alt="MCP Ready" />
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-22c55e?style=flat-square" alt="MIT License" /></a>
</p>

<p align="center">
  <strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a>
</p>

---

## Overview

**Pharos** is a self-hosted infrastructure probe and VPS fleet dashboard engineered for minimal operational overhead. It compiles from a single monorepo into two pure-Go static binaries — **zero CGO, zero external database daemons, and zero inbound firewall ports required on monitored servers**:

- **`pharos` (Controller)** — Packs the web dashboard (`go:embed`), pure-Go SQLite (`WAL` mode), threshold alerting engine, Prometheus `/metrics` exporter, Streamable HTTP MCP server, and self-hosted agent installer into one executable.
- **`pharos-agent` (Node Probe)** — Ultra-lightweight telemetry & network prober (`linux`, `darwin`, `windows` across `amd64`/`arm64`) that streams metrics outbound over WebSocket with negligible RAM/CPU footprint.

```mermaid
flowchart LR
    subgraph Clients["Observers & Ops"]
        UI["Web / PWA Console"]
        Prom["Prometheus Scraper"]
        MCP["AI Agent (Claude / Cursor)"]
    end

    subgraph Controller["pharos Controller (Single Binary)"]
        API["HTTP / SSE / WS Hub"]
        DB[("SQLite WAL + Backups")]
        Alert["Alert & Incident Engine"]
        Dist["Hosted Agent Registry"]
    end

    subgraph Fleet["Monitored Servers (Zero Inbound Ports)"]
        A1["pharos-agent · Linux"]
        A2["pharos-agent · macOS / Win"]
    end

    UI <-->|"REST + 2s SSE"| API
    Prom -->|"GET /metrics"| API
    MCP <-->|"POST /mcp or stdio"| API
    API <--> DB
    API --> Alert
    Alert -->|"Webhook / IM / Telegram"| Ops["Notification Channels"]
    A1 <-->|"Outbound WS (/api/agent/ws)"| API
    A2 <-->|"Outbound WS (/api/agent/ws)"| API
    A1 -.->|"Self-Update (/downloads/*)"| Dist
```

---

## Feature Highlights

### High-Density Dashboard & Fleet UX
- **Uniform Server Cards**: High-density cards featuring a `2×2` core resource grid (CPU + load averages, Memory, Disk, Traffic quota or `∞`), three live throughput/cumulative/load mini-panels, and dual **18-slot latency & packet-loss heat strips** (auto-aggregating China 3-carrier `CU / CT / CM` probes or custom targets).
- **Offline Vector Assets**: Crisp built-in SVG distribution emblems (Debian, Ubuntu, Alpine, Arch, Rocky, AlmaLinux, CentOS, Fedora, RHEL, openSUSE, macOS, Windows, FreeBSD) and **80+ offline country/region flags** with proxy-bypassing GeoIP detection.
- **Modern Navigation**: Light & Warm Dark themes, Card / Compact Table views, zero-login `localStorage` star pinning (`☆`), multi-node metric comparison, `Ctrl+K` / `⌘K` command palette, bilingual UI (English / 简体中文), and installable PWA support.
- **Managed Node Groups**: Dedicated group manager with custom sort weights, atomic group renames, member checklists, batch group moves, and live group filter chips.

### Telemetry, Distributed Probing & Deep Inspection
- **2-Second Real-Time Telemetry**: CPU, Memory/Swap, Disk capacity & whole-disk I/O throughput, Linux `hwmon` temperatures, load averages (`1/5/15m`), live NIC RX/TX speeds, TCP/UDP connections, and process count — with `1h` / `6h` / `24h` / `7d` / `30d` & custom range ECharts trends.
- **5-Protocol Distributed Probing**: Centrally configure **ICMP Ping**, **TCPing** (`host:port`), **HTTP(S)** (status code + body keyword), **DNS** (`domain@server`), and **TLS certificate expiry** checks; push instantly over WebSocket with one-click domestic 3-carrier & global presets.
- **Admin-Only Host Inspection**: Every 10 seconds, agents attach operational snapshots (stripped for guests): per-core CPU, mountpoints, per-NIC throughput, top processes, listening ports, Docker container states (`/var/run/docker.sock`), failed `systemd` units, Linux `md` RAID health, and optional `smartctl` SMART status.

### VPS Traffic Billing & Renewal Tracking
- **Reboot-Safe Traffic Accounting**: Per-node monthly quotas (GB/TB) or cumulative packs, **4 accounting modes** (`both`, `out`, `in`, `max`), custom reset days (`1–31`) or monthly rollover additions, manual byte calibration, and one-click cycle reset.
- **Multi-Currency Cost & Expiry**: Track renewal cycles, prices (`CNY` / `USD` / `EUR` / `HKD` / `JPY`), auto-renew flags, and remaining days — automatically stripped from unauthenticated guest responses.

### Alerting, Incidents & Multi-Source Self-Updates
- **Debounced Alerting**: Tabbed console (**Active** · **History** · **Rules & Notifications**) covering node offline, CPU, Memory, Disk, Temperature (with consecutive hold-count debounce), traffic quota, renewal expiry, 10-minute probe packet loss, and TLS expiry, with automatic recovery alerts.
- **Zero-Config Webhook Adapters**: Out-of-the-box payload formatting for **Feishu**, **DingTalk**, **WeCom**, **Bark**, **Discord**, **Generic JSON**, and **Telegram Bot**, plus scheduled maintenance windows that silence alerts automatically.
- **Decoupled Multi-Source Updates**: Controller (`pharos`) and Agent (`pharos-agent`) track versions independently — UI/controller releases never trigger unnecessary agent downloads. Supports automatic GitHub mirror fallback, controller-hosted distribution (`pharos-data/agents/`), web hot-upload, and `pharos update` / `pharos-agent update` CLI self-upgrades.

---

## Quick Start

### 1. Deploy the Controller (Linux `systemd`)

```bash
curl -fsSL https://raw.githubusercontent.com/xiaoxura/pharos/main/scripts/install.sh | sudo bash
```

The interactive wizard prompts for language (**English / 中文**) and optional pre-fetching of cross-platform agent binaries. Once complete, open `http://<server-ip>:28080` and enter the one-time `setup_token` printed in the terminal to create your administrator account.

| Installer Flag | Description |
| --- | --- |
| `--lang en\|zh` | Run non-interactively in English or Simplified Chinese |
| `--host 0.0.0.0` / `--port 28080` | Bind address and HTTP port (preserved across upgrades) |
| `--dir /opt/pharos` | Installation root (`config.yml` and `pharos-data/` live here) |
| `--with-agents` / `--no-agents` | Pre-fetch or skip hosting all 5 platform agent binaries |
| `--mirror <https-url>\|auto\|none` | GitHub mirror prefix (`auto` falls back across verified public mirrors) |
| `--local /path/to/pharos-linux-amd64` | Offline install or in-place upgrade from a local binary |
| `--uninstall` (`--purge`) | Remove systemd service & binary (`--purge` also deletes data) |

To run manually without `systemd`:

```bash
./bin/pharos server --host 0.0.0.0 --port 28080 --config ./config.yml --data-dir ./pharos-data
```

### 2. Connect Monitored Nodes

In **Admin Console → Nodes → Add Node**, copy the generated one-liner and run it on your target Linux (`amd64` / `arm64`) server:

```bash
curl -fsSL http://<controller>:28080/install-agent.sh | sudo bash -s -- \
  --host <controller> --port 28080 --id <node-id> --token <node-token>
```

| Agent Installer Flag | Description |
| --- | --- |
| `--tls` | Connect over `wss://` when the controller is served behind HTTPS |
| `--interval 2` | Telemetry reporting interval in seconds (`1–300`) |
| `--source auto\|controller\|github` | Binary download & update origin (`github` for overseas, `controller`/`auto` for mainland China) |
| `--mirror <https-url>\|auto\|none` | GitHub mirror fallback prefix (saved to `agent.update_mirror`) |
| `--auto-update` / `--no-auto-update` | Toggle 6-hour background agent version checks |
| `--uninstall` | Remove `pharos-agent` service and `/opt/pharos-agent` |

For macOS, Windows, or non-`systemd` environments, run the standalone binary directly:

```bash
./bin/pharos-agent --host 127.0.0.1 --port 28080 --id <node-id> --token <node-token>
# Or via the controller binary's built-in subcommand:
./bin/pharos agent --config /path/to/agent.yml
```

### 3. Seamless Upgrades (Web & CLI)

Upgrade in-place via **Admin Console → Settings → Storage** (with real-time byte progress) or via CLI (verifies SHA-256 & ELF header, keeps only a single fixed-name rollback file `pharos.prev` / `pharos-agent.bak`, and restarts `systemd` automatically):

```bash
# Upgrade controller (defaults to --mirror auto fallback)
sudo pharos update
sudo pharos update --mirror https://gh-proxy.org/

# Upgrade monitored node (follows agent.update_source in config.yml by default)
sudo pharos-agent update
sudo pharos-agent update --source controller   # Pull from controller (add --allow-http for plain HTTP)
sudo pharos-agent update --source github       # Pull from GitHub Releases
```

---

## Configuration & Data Layout

Pharos keeps `config.yml` strictly minimal — **no database DSNs or business parameters in config files**. All runtime rules, probes, alerts, and tokens are managed in the web console and stored in SQLite.

**Controller (`configs/server.example.yml`):**

```yaml
server:
  host: 0.0.0.0
  port: 28080

log:
  level: info
```

**Agent (`configs/agent.example.yml`):**

```yaml
server:
  host: 127.0.0.1
  port: 28080
  tls: false

agent:
  id: ""
  token: ""
  auto_update: false
  update_source: auto # auto | controller | github

report:
  interval_sec: 2
```

On startup, `pharos` automatically provisions a categorized data folder next to the executable (or at `--data-dir`):

```text
pharos-data/
├── db/       # SQLite WAL database (pharos.db, mode 0700)
├── logs/     # Structured runtime logs (server.log, dir 0700 / file 0600)
├── agents/   # Controller-hosted cross-platform pharos-agent binaries
├── backups/  # Automated 24h & manual SQLite snapshots (latest 7 retained)
├── certs/    # ACME (Let's Encrypt) certificate cache
├── exports/  # Generated CSV / JSON exports
└── tmp/      # Atomic staging workspace
```

---

## MCP Integration (AI Agent Ops)

Pharos natively implements the **Model Context Protocol** (`2025-06-18` / `2025-03-26` / `2024-11-05`), enabling Claude Desktop, Cursor, Windsurf, or custom AI agents to audit fleet health, inspect anomalies, and manage nodes or probes.

1. Open **Admin Console → MCP** (`/admin/mcp`) and enable the MCP server.
2. Mint a scoped token (`phm_...`, shown once; stored as SHA-256):
   - **`read`** — Read-only inspection, metric queries, and `cluster_health_audit` prompts.
   - **`admin`** — Full node, probe, incident, and settings lifecycle management (destructive calls require `confirm: true`).

**Option A — Streamable HTTP (Recommended):**

```json
{
  "mcpServers": {
    "pharos": {
      "url": "https://probe.example.com/mcp",
      "headers": {
        "Authorization": "Bearer phm_your_token_here"
      }
    }
  }
}
```

**Option B — Local CLI `stdio` Bridge (Zero Node.js Dependency):**

```json
{
  "mcpServers": {
    "pharos": {
      "command": "/usr/local/bin/pharos",
      "args": [
        "mcp",
        "--url", "https://probe.example.com",
        "--token", "phm_your_token_here"
      ]
    }
  }
}
```

| Category | Scope | Identifier | Capability |
| --- | --- | --- | --- |
| **Read Tools** | `read` | `get_cluster_summary` | Fleet online ratio, aggregate bandwidth, monthly spend & active warnings |
| | `read` | `list_nodes` | Filter nodes by group, region, status, or keyword with live telemetry & quotas |
| | `read` | `get_node_detail` | Full hardware specs, public IPs, billing, quota & 1h probe summary |
| | `read` | `get_node_metrics` | Historical `1h / 6h / 24h / 7d / 30d` series with averages & peaks |
| | `read` | `get_node_probes` / `list_probes` | Per-target latency (ms), packet loss (%) & probe definitions |
| | `read` | `list_alerts` / `list_incidents` / `get_settings` | Active/historical alerts, maintenance windows & system config |
| **Admin Tools** | `admin` | `create_node` / `update_node` / `delete_node` | Provision, patch (including traffic calibration/reset), or remove nodes |
| | `admin` | `get_node_deploy_command` / `rotate_node_token` / `trigger_node_update` | Generate deploy scripts, rotate secrets, or push agent updates |
| | `admin` | `create_probe` / `update_probe` / `delete_probe` | Manage probes and broadcast live over WebSocket |
| | `admin` | `create_incident` / `update_incident` / `delete_incident` | Publish or close incidents & maintenance windows |
| | `admin` | `update_settings` | Patch site metadata, public visibility, offline threshold & retention |
| **Resources** | `read` | `pharos://summary` · `pharos://nodes` · `pharos://probes` | Direct JSON context snapshots |
| **Prompts** | `read` | `cluster_health_audit` | End-to-end fleet health, traffic quota, renewal & latency audit |

---

## Production & Security

### Security Architecture
- **Automatic Guest Redaction**: Public dashboard responses strip IPv4/IPv6 addresses, hostnames, renewal costs, expiry dates, admin notes, host inspection details, and tokens at the API layer.
- **Zero Plaintext Credentials**: `bcrypt` for admin passwords; SHA-256 hashing for web sessions and MCP tokens; header-only constant-time token verification on Agent WebSockets (never leaked in URL query strings).
- **Brute-Force & CSRF Hardening**: Per-IP sliding-window auth rate limiting (`429` after 10 failed attempts in 5 minutes), strict `Origin` / `Sec-Fetch-Site` checks on state-changing requests, and `HttpOnly` + `SameSite=Lax` + `Secure` session cookies.
- **Cryptographic Binary Verification**: Every self-update and hosted agent pull validates SHA-256 digests, platform executable headers (`ELF` / `Mach-O` / `PE`), and Go build metadata prior to atomic rename. SQLite restores validate header magic, `PRAGMA integrity_check`, and required tables before swap.

### Reverse Proxy Setup

Pharos only trusts forwarded headers (`X-Forwarded-For`, `X-Forwarded-Proto`, `X-Forwarded-Host`) when the immediate TCP peer matches `server.trusted_proxies`:

```yaml
server:
  host: 127.0.0.1
  port: 28080
  trusted_proxies:
    - 127.0.0.1
    - ::1
  # Optional — set ONLY when your proxy unconditionally overwrites this header:
  # client_ip_header: X-Real-IP          # Local Nginx / OpenResty
  # client_ip_header: CF-Connecting-IP   # Cloudflare (include Cloudflare CIDRs in trusted_proxies)
```

- **Right-to-Left `X-Forwarded-For`**: By default, Pharos walks `X-Forwarded-For` from right to left, skipping trusted proxy hops and selecting the first untrusted address so client-spoofed leftmost entries are ignored.
- **Streaming Endpoints**: Enable WebSocket `Upgrade` on `/api/agent/ws` and disable proxy response buffering (`proxy_buffering off;`) on `/api/stream` and `/api/admin/system/*` NDJSON progress streams.

**Caddy (`Caddyfile`):**

```caddyfile
probe.example.com {
    reverse_proxy 127.0.0.1:28080
}
```

**Nginx:**

```nginx
location /api/agent/ws {
    proxy_pass http://127.0.0.1:28080;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 300s;
}

location / {
    proxy_pass http://127.0.0.1:28080;
    proxy_http_version 1.1;
    proxy_buffering off;
    client_max_body_size 128m;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 3600s;
}
```

---

## Building from Source

Requires **Go 1.24+** and **Node.js 22+ (`pnpm`)**:

```bash
make build          # Build web UI + bin/pharos controller + local bin/pharos-agent
make build-agents   # Cross-compile agents for linux/darwin (amd64, arm64) & windows/amd64
make release        # Build full Linux amd64/arm64 controller + 5-platform agent suite
make test           # Run full Go unit test suite
```

---

## Tech Stack & License

- **Backend**: Pure Go (zero CGO), [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite) (WAL), [`coder/websocket`](https://github.com/coder/websocket), [`gopsutil/v4`](https://github.com/shirou/gopsutil), embedded SPA via `go:embed`.
- **Frontend**: React 19, TypeScript, Tailwind CSS v4, **Oink UI**, **Apache ECharts 6**, and `Maple Mono NF CN`.
- **License**: Released under the [MIT License](./LICENSE).
