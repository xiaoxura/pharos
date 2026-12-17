<p align="center">
  <img src="web/public/logo.png" alt="Pharos Logo" width="88" height="88" style="border-radius: 20px;" />
</p>

<h1 align="center">Pharos</h1>

<p align="center">
  <strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a>
</p>

Lightweight Go server probe & VPS monitoring dashboard: zero-CGO dual binaries in a single monorepo (`pharos` controller + lightweight `pharos-agent`), real-time hardware and network telemetry, managed node groups, monthly traffic quotas, network latency/packet-loss probing, VPS billing tracker, built-in MCP Server for AI Agent ops, and a minimalist web console embedded via `go:embed`.

```mermaid
flowchart LR
    Web["Web Console"] -->|HTTP / WS| Server["pharos Controller (SQLite WAL)"]
    AI["AI Agent (MCP Client)"] -->|Streamable HTTP / pharos mcp| Server
    Agent["pharos-agent (Monitored Node)"] -->|WS Metrics + Probe Push| Server
```

## Key Features

- **Single Monorepo, Dual Zero-CGO Binaries**
  - `pharos`: Single controller binary with embedded web UI, pure-Go SQLite (`modernc.org/sqlite`), self-hosted install scripts, plus built-in `server`, `agent`, `mcp`, and `update` subcommands.
  - `pharos-agent`: Ultra-lightweight standalone agent without SQLite or web assets — ideal for low-spec VPS instances.
- **Minimalist UI & Navigation**
  - Clean responsive interface featuring Light / Warm Dark themes, Card / Table views, unified pagination across all data views, and a `Ctrl+K` / `⌘K` global command palette.
  - Built-in offline SVG flags for 80+ countries/regions with automatic GeoIP lookup (bypassing proxy environment variables).
  - Full client-side URL routing (`/`, `/nodes/:id`, `/admin/*`) so refreshing or sharing links preserves the exact view.
- **Node Group Management**
  - First-class node group manager: create, rename (atomically syncing member nodes), customize display sort order, assign members via checklist, safely delete (ungroups nodes without deleting them), batch-assign selected nodes in Admin Console, and filter by group with live counts on both the public dashboard and console.
- **Real-Time Metrics & Historical Trends**
  - Collects CPU, Memory / Swap, Disk usage & whole-disk I/O throughput, hardware temperatures (Linux `hwmon`), load averages, live RX/TX network speeds, TCP/UDP connections, and process count.
  - Interactive `1h` / `6h` / `24h` / `7d` / `30d` and custom time-range charts with configurable retention days.
- **VPS Monthly Traffic Quotas & Calibration**
  - Per-node monthly traffic limits (GB/TB), 4 billing modes (`both` / `out` / `in` / `max`), custom monthly reset day (1–31), reboot-safe delta accumulation, and manual usage calibration or cycle reset.
- **Network Latency & Packet-Loss Probing**
  - Supports **TCPing** (`host:port`), **HTTP(S)** (with expected status code & response keyword checks), **ICMP Ping**, **DNS** (`domain@server`), and **TLS certificate expiry** probes, plus one-click preset imports pushed in real time over WebSocket to all or selected nodes.
- **Billing & Expiry Tracking**
  - Track renewal cycle, price, multi-currency totals (`CNY`/`USD`/`EUR`/`HKD`/`JPY`), and expiration dates. Sensitive fields (public IPs, pricing, notes, credentials) are automatically stripped for unauthenticated guests.
- **Built-in MCP Server (AI Agent Ops)**
  - Native Streamable HTTP endpoint (`POST /mcp`) and zero-dependency local stdio bridge (`pharos mcp`) with scoped `read` and `admin` API tokens.
- **One-Click `systemd` Install & Multi-Source Seamless Updates**
  - Independent versioning for Controller (`pharos`) and Agent (`pharos-agent`) so controller/UI releases never trigger false agent update prompts.
  - Built-in `/install-agent.sh` and `/downloads/pharos-agent-*` hosting with streaming byte-level pull progress, SHA-256 skip-if-current, and manual binary upload.
  - Automatic fallback across multiple verified GitHub mirror prefixes; per-node update source (`auto` / `controller` / `github`), 6-hour auto-update, on-demand source-specific push from Admin Console, and CLI `pharos update` / `pharos-agent update` with SHA-256 + ELF header verification and atomic hot-swap.
- **Alerts & Notifications**
  - Tabbed Alerts console (**Active**, **History**, **Rules & Notifications**) covering node offline, CPU / Memory / Disk / Temperature (with consecutive hold-count debounce), traffic quota, billing expiry, 10-minute probe packet loss, and TLS certificate expiry — with automatic recovery notifications.
  - Webhook adapters for Generic JSON, Feishu, DingTalk, WeCom, Bark, and Discord, plus Telegram Bot (`Token` + `Chat ID`), with one-click test delivery before saving.
  - Maintenance windows automatically suppress alert evaluation and notifications.
- **Incidents & Maintenance Notices**
  - Publish incidents, announcements, and scheduled maintenance windows with severity levels and time ranges displayed at the top of the dashboard.
- **Fine-Grained Host Inspection (Admin Only)**
  - Every 10 seconds, agents attach detailed inspection snapshots (stripped for public guests): per-core CPU, mountpoints, per-interface live NIC rates, top processes, listening ports, Docker containers (via `/var/run/docker.sock`), failed systemd units, Linux md RAID status, and optional SMART health (when `smartctl` is present).
- **Multi-Node Comparison & Prometheus Metrics**
  - Side-by-side multi-node metric comparison on the dashboard and Prometheus `/metrics` exposition (open when `public_view` is enabled; requires admin session or MCP token otherwise).
- **Backup, Restore & Data Export**
  - Automated 24-hour online SQLite snapshots to `pharos-data/backups/` (keeping the latest 7), manual backup/download, atomic `.db` restore (keeping a `.pre-restore` safety copy), plus redacted JSON config export and CSV exports for nodes, billing, and metric history.
- **PWA, Mobile & Bilingual UI**
  - Web App Manifest & Service Worker for home-screen installation, responsive mobile layout, and instant English / 简体中文 UI switching.
- **Cross-Platform Agents & HTTPS**
  - `make build-agents` builds lightweight agents for `linux` / `darwin` (`amd64`, `arm64`) and `windows/amd64`. Controller supports custom TLS certificates or built-in ACME (Let's Encrypt).

## Building from Source

Requires Go and Node.js (`pnpm`):

```bash
# Build controller bin/pharos (including frontend) and local lightweight bin/pharos-agent
make build

# Cross-compile agent binaries for linux / darwin (amd64, arm64) and windows/amd64
make build-agents

# Cross-compile release binaries for linux amd64/arm64 (pharos + pharos-agent)
make release

# Run unit tests
make test
```

## Quick Start

### 1. One-Click Controller Install (Linux systemd)

```bash
curl -fsSL https://raw.githubusercontent.com/xiaoxura/pharos/main/scripts/install.sh | sudo bash
```

The installer interactively prompts for **English / 中文** and whether to pre-fetch **all 5 platform agent binaries** (Linux / macOS / Windows) into the controller's hosted directory. Common flags:

- `--lang en|zh`: Select installer language non-interactively.
- `--port 28080` / `--host 0.0.0.0` / `--dir /opt/pharos`: Customize listen port, bind host, and install directory (upgrades preserve existing `config.yml` and data).
- `--with-agents` / `--no-agents`: Explicitly control whether all 5 platform agent binaries are synced to `pharos-data/agents/`.
- `--mirror https://<prefix>|auto|none`: GitHub download mirror prefix (default `auto`: falls back to built-in public mirrors if direct download fails; pass `none` for direct GitHub only).
- `--local /path/to/pharos-linux-amd64`: Offline install or in-place upgrade from a local binary.
- `--uninstall` (add `--purge` to also remove data): Stop and remove the `pharos` service.

To run manually instead of `systemd`:

```bash
./bin/pharos server
# Common flags:
# ./bin/pharos server --host 0.0.0.0 --port 28080 --config ./config.yml --data-dir ./pharos-data
```

Open `http://<your-server>:28080`:

1. Complete the first-run setup wizard using the one-time `setup_token` printed by the installer or server startup log (can also be set via `PHAROS_SETUP_TOKEN` or `server.setup_token`; set to `disabled` to bypass). Create your admin account and optionally configure your **Public URL** (e.g. `https://probe.example.com` or `http://1.2.3.4:28080`).
2. Sign in to Admin Console → **Nodes** → **Add Node** to get the one-click deploy command. To host agent binaries directly from your controller, pull or upload them under **Settings → Storage**.

### 2. One-Click Agent Install (Linux systemd)

Run the command generated by Admin Console → **Deploy** on each target Linux (`amd64` / `arm64`) server:

```bash
curl -fsSL http://<controller>:28080/install-agent.sh | sudo bash -s -- \
  --host <controller> --port 28080 --id <node-id> --token <node-token>
```

Common flags:

- `--tls`: Enable `wss://` when the controller is behind HTTPS.
- `--interval 2`: Metric reporting interval in seconds (1–300).
- `--source auto|controller|github`: Set download source and persist `agent.update_source` in `config.yml` (`github` recommended for overseas nodes; `controller` or `auto` for mainland China / intranet nodes).
- `--mirror https://<prefix>|auto|none`: GitHub mirror fallback prefix (default `auto`; custom URLs are also saved to `agent.update_mirror`).
- `--auto-update` / `--no-auto-update`: Enable or disable background auto-updates (prompts interactively when omitted in a TTY; defaults to disabled in non-interactive shells).
- `--uninstall`: Stop and remove the `pharos-agent` service and `/opt/pharos-agent`.

> **Self-Hosted Distribution**: To serve agent binaries directly from your controller without relying on GitHub from monitored nodes, pull (with mirror support and live byte progress) or upload platform binaries under **Settings → Storage** (`pharos-data/agents/`).

### 3. Running the Agent Manually

Outside of `systemd`, you can run the standalone agent binary or the controller's built-in subcommand:

```bash
# Standalone lightweight binary
./bin/pharos-agent --host 127.0.0.1 --port 28080 --id <node-id> --token <node-token>

# Or via the controller binary's built-in agent subcommand
./bin/pharos agent --config /path/to/agent.yml
```

### 4. Manual CLI Updates (Controller & Agent)

One-click installations create `/usr/local/bin/pharos` (controller) and `/usr/local/bin/pharos-agent` (agent) symlinks so you can trigger verified updates directly on any server (with terminal progress bar, SHA-256 & ELF checks, and automatic `systemd` restart):

```bash
# 1) Update controller (defaults to --mirror auto with built-in mirror fallback)
sudo pharos update
sudo pharos update --mirror https://gh-proxy.org/   # Custom mirror prefix
sudo pharos update --mirror none                     # Direct GitHub only
sudo pharos update --version v0.1.10 --force         # Pin version / force reinstall
sudo pharos update --no-restart                      # Replace binary without restarting service

# 2) Update agent (reads agent.update_source from config.yml by default)
sudo pharos-agent update
sudo pharos-agent update --source github             # Force GitHub Releases (great for overseas nodes)
sudo pharos-agent update --source controller         # Force controller download (add --allow-http for plain HTTP)
sudo pharos-agent update --source github --mirror https://gh-proxy.org/  # Custom mirror
sudo pharos-agent update --force --no-restart        # Force reinstall / skip restart
```

> **Rollback Backup Disk Usage**: Each update keeps only a single fixed-name rollback copy (`pharos.prev` for controller, `pharos-agent.bak` for agent). Subsequent updates overwrite the same file and clean up temporary downloads automatically, so old versions never accumulate on disk.

## Configuration & Data Layout

Pharos uses minimal YAML files (startup settings only — no database connection strings; all runtime settings live in SQLite and are managed in the Admin Console):

**Minimal Controller Config** (see [configs/server.example.yml](configs/server.example.yml)):

```yaml
server:
  host: 0.0.0.0
  port: 28080

log:
  level: info
```

**Minimal Agent Config** (see [configs/agent.example.yml](configs/agent.example.yml)):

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
  # update_mirror: https://gh-proxy.org/

report:
  interval_sec: 2
```

On startup, the controller automatically creates categorized data directories next to the binary (or under `--data-dir`):

```text
pharos-data/
├── db/       # SQLite database (pharos.db, WAL mode, 0700)
├── logs/     # Server logs (server.log, dir 0700 / file 0600)
├── agents/   # Self-hosted cross-platform pharos-agent binaries
├── backups/  # Automatic/manual SQLite snapshots (latest 7 kept)
├── certs/    # ACME TLS certificate cache
├── exports/  # Generated exports
└── tmp/      # Temporary staging files
```

## MCP Integration (AI Agent Ops)

Pharos includes a built-in MCP server (`2025-06-18` / `2025-03-26` / `2024-11-05`) allowing Claude, Cursor, Windsurf, or any MCP client to inspect cluster health, analyze trends, or manage nodes and probes.

### Enable & Issue Tokens

1. Open Admin Console → **MCP** (`/admin/mcp`) and enable the MCP server.
2. Create an API Token (`phm_...`, displayed once; only SHA-256 hash is stored):
   - `read`: Read-only access for monitoring, capacity checks, and diagnostics.
   - `admin`: Full management access to nodes, tokens, probes, incidents, and settings (destructive actions require `confirm: true`).

### Option 1: Streamable HTTP (Recommended)

Connect directly to `/mcp` with `Authorization: Bearer <TOKEN>` (or `X-API-Key`):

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

### Option 2: Local CLI stdio Bridge (Zero Node.js Dependency)

For stdio-only clients, use the built-in `pharos mcp` subcommand (also supports `PHAROS_URL` and `PHAROS_MCP_TOKEN` env vars):

```json
{
  "mcpServers": {
    "pharos": {
      "command": "/path/to/pharos",
      "args": [
        "mcp",
        "--url", "https://probe.example.com",
        "--token", "phm_your_token_here"
      ]
    }
  }
}
```

### Built-in MCP Capabilities

| Category | Scope | Name | Description |
| --- | --- | --- | --- |
| Read Tools | `read` | `get_cluster_summary` | Cluster health overview, online ratio, monthly spend & automatic warnings |
| | `read` | `list_nodes` | Filter nodes by group, region, online state, or keyword with live metrics & billing |
| | `read` | `get_node_detail` | Full node specs, IPs, traffic quota, billing & 1h probe summary |
| | `read` | `get_node_metrics` | Query `1h/6h/24h/7d/30d` metric history with averages & peaks |
| | `read` | `get_node_probes` | Latency (ms) & packet-loss stats per probe target |
| | `read` | `list_probes` | List configured TCP / HTTP / ICMP / DNS / TLS probe targets |
| | `read` | `list_alerts` / `list_incidents` / `get_settings` | Active & historical alerts, incidents/maintenance windows & site settings |
| Admin Tools | `admin` | `create_node` / `update_node` / `delete_node` | Create, patch (including traffic calibration/reset), or delete nodes |
| | `admin` | `get_node_deploy_command` / `rotate_node_token` / `trigger_node_update` | Get install scripts, rotate agent tokens, or push online agent updates |
| | `admin` | `create_probe` / `update_probe` / `delete_probe` | Manage network probes and broadcast immediately to online agents |
| | `admin` | `create_incident` / `update_incident` / `delete_incident` | Create, update, or close incidents & maintenance windows |
| | `admin` | `update_settings` | Update site name, subtitle, public URL, visibility, thresholds & retention |
| Resources (3) | `read` | `pharos://summary`, `pharos://nodes`, `pharos://probes` | Live JSON snapshots readable directly as context |
| Prompt (1) | `read` | `cluster_health_audit` | One-click full-cluster health, quota, renewal & latency audit (`range` param) |

## Security

- **Guest Privacy Redaction**: Unauthenticated public views strip public IPv4/IPv6 addresses, pricing, expiry dates, admin notes, fine-grained inspection data, and agent credentials.
- **Credential Hygiene**: Admin passwords use `bcrypt`; Web session tokens and MCP API tokens are stored strictly as SHA-256 hashes; Agent WebSocket auth accepts HTTP headers only (never URL queries) with constant-time comparison.
- **Brute-Force & CSRF Protection**: Per-IP sliding-window rate limiter on login and password changes (10 consecutive failures in 5 minutes returns `429`); strict same-origin `Origin` / `Sec-Fetch-Site` validation on admin mutations; `HttpOnly`, `SameSite=Lax`, and automatic `Secure` cookies over HTTPS.
- **Verified Updates & Hardened Units**: Auto-updates allow HTTPS (or loopback) sources and trusted GitHub domains only, verifying SHA-256 and ELF magic before atomic replacement; `install-agent.sh` validates all inputs strictly and enables `NoNewPrivileges=true` and `PrivateTmp=true` in the systemd unit.
- **Safe Database Restore**: Uploads are validated for SQLite header magic, integrity, and required schema tables before atomic swap, with automatic rollback on error.

### Reverse Proxy Configuration

The controller only trusts forwarded headers from proxies listed in `server.trusted_proxies`. Without this configured, all visitors appear as the proxy's IP — 10 failed logins from anyone would lock everyone out for 5 minutes, and HTTPS cookies would miss the `Secure` flag.

```yaml
server:
  host: 127.0.0.1          # Listen on loopback behind reverse proxy
  port: 28080
  trusted_proxies:
    - 127.0.0.1
    - ::1
  # Optional: only set if your proxy ALWAYS overwrites this header with the real client IP
  # client_ip_header: X-Real-IP          # Nginx: proxy_set_header X-Real-IP $remote_addr;
  # client_ip_header: CF-Connecting-IP   # Behind Cloudflare with Cloudflare CIDRs in trusted_proxies
```

- By default, client IP is resolved from `X-Forwarded-For` **right-to-left**, skipping trusted proxies and picking the first untrusted hop (client-spoofed leftmost entries are ignored). Ensure Nginx sets `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;` (Caddy sets it automatically).
- `X-Real-IP` / `CF-Connecting-IP` are **ignored by default** unless `client_ip_header` is explicitly configured.
- Forward `X-Forwarded-Proto` and `Host` (or `X-Forwarded-Host`) for `Secure` cookies and same-origin checks, and enable WebSocket Upgrade + disable proxy buffering on `/api/agent/ws` and `/api/stream`.

## Frontend & Tech Stack

- **Backend**: Pure Go (zero CGO) with `modernc.org/sqlite` (WAL mode) and embedded static assets via `go:embed`.
- **Frontend**: Built with React, TypeScript, **Oink UI**, **ECharts**, and `Maple Mono NF CN`.
