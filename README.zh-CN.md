<p align="center">
  <img src="web/public/logo.png" alt="Pharos Logo" width="84" height="84" style="border-radius: 20px;" />
</p>

<h1 align="center">Pharos</h1>

<p align="center">
  <strong>轻量级、零 CGO 服务器探针与 VPS 集群监控平台</strong><br />
  单二进制 Go 主控 · 被控端纯出站连接 · 三网延迟/丢包热力条 · 流量账单管理 · 原生内置 MCP Server
</p>

<p align="center">
  <a href="https://github.com/xiaoxura/pharos/releases/latest"><img src="https://img.shields.io/github/v/release/xiaoxura/pharos?style=flat-square&color=18181b" alt="最新版本" /></a>
  <a href="https://github.com/xiaoxura/pharos/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/xiaoxura/pharos/ci.yml?branch=main&style=flat-square&label=CI" alt="CI 状态" /></a>
  <img src="https://img.shields.io/badge/Go-零_CGO-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go Zero CGO" />
  <img src="https://img.shields.io/badge/SQLite-内嵌_WAL-0F80CC?style=flat-square&logo=sqlite&logoColor=white" alt="Embedded SQLite WAL" />
  <img src="https://img.shields.io/badge/MCP-2025--06--18-7C3AED?style=flat-square" alt="MCP Ready" />
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-22c55e?style=flat-square" alt="MIT License" /></a>
</p>

<p align="center">
  <a href="./README.md">English</a> · <strong>简体中文</strong>
</p>

---

## 项目概览

**Pharos** 是一款专为个人与中小基础设施集群打造的自托管服务器探针与 VPS 运维监控面板。单仓库编译为两个**零 CGO、零外部数据库依赖**的纯静态 Go 二进制文件，**被监控服务器无需开放任何入站防火墙端口**：

- **`pharos`（主控端）** — 单文件内嵌前端 Web 控制台（`go:embed`）、纯 Go SQLite（`WAL` 模式）、阈值告警引擎、Prometheus `/metrics` 指标端点、Streamable HTTP MCP 服务及自托管安装源，同时集成 `server`、`agent`、`mcp`、`update` 子命令。
- **`pharos-agent`（节点探针）** — 极轻量独立二进制（支持 `linux` / `darwin` / `windows` 的 `amd64` 与 `arm64`），不含前端资源与 SQLite，通过单条出站 WebSocket 长连接完成实时指标上报与分布式网络拨测，极低内存与 CPU 占用。

```mermaid
flowchart LR
    subgraph Clients["访问与集成层"]
        UI["Web / PWA 控制台"]
        Prom["Prometheus 采集"]
        MCP["AI Agent (Claude / Cursor)"]
    end

    subgraph Controller["pharos 主控端 (单二进制)"]
        API["HTTP / SSE / WS Hub"]
        DB[("SQLite WAL + 自动备份")]
        Alert["告警与维护窗口引擎"]
        Dist["自托管 Agent 分发仓"]
    end

    subgraph Fleet["被监控节点 (零入站端口)"]
        A1["pharos-agent · Linux"]
        A2["pharos-agent · macOS / Win"]
    end

    UI <-->|"REST + 2s SSE"| API
    Prom -->|"GET /metrics"| API
    MCP <-->|"POST /mcp 或 stdio"| API
    API <--> DB
    API --> Alert
    Alert -->|"Webhook / 飞书 / 钉钉 / 企微 / TG"| Ops["告警通知渠道"]
    A1 <-->|"纯出站 WS (/api/agent/ws)"| API
    A2 <-->|"纯出站 WS (/api/agent/ws)"| API
    A1 -.->|"按源热更新 (/downloads/*)"| Dist
```

---

## 核心能力

### 高密度监控视图与交互体验
- **等高高密度节点卡片**：采用 `2×2` 核心资源网格（CPU + 三段负载、内存、硬盘、周期流量配额或 `∞` 无限流量）、中部三联实时速率/累计流量/负载微卡片，以及底部 **18 格延迟与丢包热力状态条**（自动识别并合并联通 / 电信 / 移动「三网」拨测，或展示自定义拨测目标）。
- **全离线矢量图标与国旗**：内置 Debian、Ubuntu、Alpine、Arch、Rocky、AlmaLinux、CentOS、Fedora、RHEL、openSUSE、macOS、Windows、FreeBSD 等系统发行版矢量图标与 **80+ 国家/地区离线矢量国旗**（支持绕过代理环境变量直连识别公网归属地）。
- **现代化导航体验**：支持亮色 / 暖暗色主题、卡片 / 紧凑表格双视图、无需登录的本地 `localStorage` 星标置顶（`☆`）、多节点历史曲线同屏对比、`Ctrl+K` / `⌘K` 全局命令面板、中英双语即时切换与桌面/移动端 PWA 安装。
- **独立节点分组管理**：支持分组新建、重命名自动同步成员、自定义排序权重、成员勾选、后台批量移组及首页分组实时筛选。

### 秒级遥测、分布式拨测与深度巡检
- **2 秒级实时采集与趋势**：覆盖 CPU、内存 / Swap、磁盘容量与整盘 I/O 吞吐、Linux `hwmon` 硬件温度、系统负载、实时上下行速率、TCP/UDP 连接数与进程数；支持 `1h` / `6h` / `24h` / `7d` / `30d` 及自定义时间段 ECharts 曲线。
- **5 类协议分布式拨测**：后台统一配置 **ICMP Ping**、**TCPing**（`host:port`）、**HTTP(S)**（支持期望状态码与响应体关键词校验）、**DNS 解析**（`域名@DNS服务器`）及 **TLS 证书剩余有效期**探测；内置国内三网与海外常用预设一键导入，通过 WebSocket 秒级下发至全部或指定节点。
- **管理员专享主机深度巡检**：每 10 秒附带细粒度运维快照（对未登录访客自动剥离）：每核 CPU、挂载点明细、多网卡独立速率、Top 进程、监听端口、Docker 容器状态（`/var/run/docker.sock`）、异常 `systemd` 服务、Linux `md` 软阵列健康及 `smartctl` 磁盘 SMART 状态。

### VPS 流量计费与续费账单管理
- **重启安全的周期流量统计**：支持每节点独立设置月流量配额（GB/TB）或不重置流量包、**4 种计费口径**（双向合计 / 仅出站 / 仅入站 / 单向最大值）、自定义每月重置日（`1–31` 日）或按月叠加流量、手动读数校准与一键周期清零。
- **多币种账单与到期提醒**：支持记录续费周期、金额（`CNY` / `USD` / `EUR` / `HKD` / `JPY`）、自动续费标记与到期日；公开访问模式下所有账单、公网 IP 与备注自动脱敏。

### 多渠道告警、事件公告与无缝自更新
- **防抖阈值告警与恢复通知**：告警中心按「告警中 / 告警历史 / 规则与通知」清晰分栏，覆盖节点离线、CPU / 内存 / 磁盘 / 温度超限（支持连续触发次数防抖）、周期流量超限、账单临期、近 10 分钟拨测丢包率及 TLS 证书临期，恢复时自动推送恢复通知。
- **免拼装多平台通知与维护窗口**：原生适配 **飞书**、**钉钉**、**企业微信**、**Bark**、**Discord**、**通用 JSON Webhook** 与 **Telegram Bot**（支持保存前一键发送测试通知）；开启维护窗口期间自动静默告警。
- **主控与节点版本号解耦更新**：主控（`pharos`）与节点（`pharos-agent`）独立维护版本号，仅更新主控或前端时既不会误报节点过期，也不会重复拉取未变更的托管 Agent 文件。支持内置 GitHub 镜像自动回退、主控自托管跨平台分发、网页上传热替换，以及命令行 `pharos update` / `pharos-agent update` 原地升级。

---

## 快速上手

### 1. 一键部署主控端（Linux `systemd`）

```bash
curl -fsSL https://raw.githubusercontent.com/xiaoxura/pharos/main/scripts/install.sh | sudo bash
```

安装向导支持交互选择 **中文 / English** 及是否顺带预拉取跨平台子节点二进制。安装完成后打开 `http://<服务器IP>:28080`，输入终端打印的一次性 `setup_token` 即可创建管理员账号并完成初始化。

| 安装脚本参数 | 说明 |
| --- | --- |
| `--lang zh\|en` | 非交互指定安装脚本语言 |
| `--host 0.0.0.0` / `--port 28080` | 自定义监听地址与端口（升级时自动保留已有配置） |
| `--dir /opt/pharos` | 指定安装目录（`config.yml` 与 `pharos-data/` 均位于该目录） |
| `--with-agents` / `--no-agents` | 显式开启或跳过拉取全部 5 个平台的子节点二进制到托管目录 |
| `--mirror <https前缀>\|auto\|none` | GitHub 下载镜像策略（默认 `auto` 直连失败自动回退多条内置镜像） |
| `--local /path/to/pharos-linux-amd64` | 使用本地已下载的主控二进制离线安装或原地升级 |
| `--uninstall`（可加 `--purge`） | 停止并卸载服务与二进制（加 `--purge` 连同数据一并清理） |

不使用 `systemd` 时可直接手动运行：

```bash
./bin/pharos server --host 0.0.0.0 --port 28080 --config ./config.yml --data-dir ./pharos-data
```

### 2. 一键接入被监控节点

登录后台进入 **节点管理 → 添加节点**，复制生成的专属接入命令在目标 Linux（`amd64` / `arm64`）服务器上执行：

```bash
curl -fsSL http://<主控地址>:28080/install-agent.sh | sudo bash -s -- \
  --host <主控地址> --port 28080 --id <节点ID> --token <节点Token>
```

| 节点脚本参数 | 说明 |
| --- | --- |
| `--tls` | 主控启用 HTTPS 时开启（通过 `wss://` 加密连接） |
| `--interval 2` | 遥测上报间隔秒数（范围 `1–300`） |
| `--source auto\|controller\|github` | 下载与后续更新源（海外机器推荐 `github`，国内/内网机器推荐 `controller` 或 `auto`） |
| `--mirror <https前缀>\|auto\|none` | GitHub 加速镜像回退前缀（自定义地址会持久化至 `agent.update_mirror`） |
| `--auto-update` / `--no-auto-update` | 开启或关闭每 6 小时自动检查更新 |
| `--uninstall` | 卸载 `pharos-agent` 服务与 `/opt/pharos-agent` 目录 |

在 macOS、Windows 或无 `systemd` 环境下可直接手动运行：

```bash
./bin/pharos-agent --host 127.0.0.1 --port 28080 --id <节点ID> --token <节点Token>
# 或使用主控二进制内置子命令：
./bin/pharos agent --config /path/to/agent.yml
```

### 3. 在线与命令行升级

除了在后台 **系统设置 → 存储维护** 中一键在线更新或上传二进制热更新外，也可直接在服务器终端执行手动升级（带终端实时进度条、SHA-256 与 ELF 头校验，仅保留单份固定名称回滚副本 `pharos.prev` / `pharos-agent.bak`，不堆积旧文件）：

```bash
# 升级主控端（默认 --mirror auto 自动回退可用镜像，替换后自动重启 pharos.service）
sudo pharos update
sudo pharos update --mirror https://gh-proxy.org/

# 升级被监控节点（默认按 config.yml 中的 agent.update_source 路由）
sudo pharos-agent update
sudo pharos-agent update --source controller   # 国内节点走主控拉取（明文 HTTP 主控需加 --allow-http）
sudo pharos-agent update --source github       # 海外节点直连 GitHub Releases
```

---

## 配置与目录结构

Pharos 遵循极简配置原则——**配置文件仅保留进程启动必需字段，不含业务参数与数据库连接串**；所有业务配置、拨测、告警规则均在 Web 后台维护并持久化于 SQLite。

**主控最小配置（[configs/server.example.yml](configs/server.example.yml)）：**

```yaml
server:
  host: 0.0.0.0
  port: 28080

log:
  level: info
```

**节点最小配置（[configs/agent.example.yml](configs/agent.example.yml)）：**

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

主控启动时会自动在可执行文件所在目录（或 `--data-dir` 指定路径）下初始化分类数据目录：

```text
pharos-data/
├── db/       # SQLite 数据库（pharos.db，WAL 模式，目录权限 0700）
├── logs/     # 运行日志（server.log，目录 0700 / 文件 0600）
├── agents/   # 主控自托管的跨架构 pharos-agent 二进制
├── backups/  # 每 24 小时自动与手动 SQLite 在线快照（保留最近 7 份）
├── certs/    # ACME（Let's Encrypt）自动证书缓存
├── exports/  # CSV / 脱敏 JSON 导出目录
└── tmp/      # 原子写入与校验临时目录
```

---

## MCP 接入（AI Agent 运维）

Pharos 原生内置符合 **MCP（Model Context Protocol）** 规范（`2025-06-18` / `2025-03-26` / `2024-11-05`）的服务端，支持 Claude Desktop、Cursor、Windsurf 等客户端直接巡检集群健康、分析负载趋势或管理节点与拨测任务。

1. 登录后台进入 **MCP 接入**（`/admin/mcp`）并确认启用开关开启。
2. 创建分级 API Token（`phm_...`，明文仅展示一次，数据库仅存 SHA-256 哈希）：
   - **`read`（只读巡检）** — 适用于日常健康诊断、流量续费审计与历史趋势分析。
   - **`admin`（完整运维）** — 可增删改节点、轮换密钥、下发拨测与维护公告（高危写操作强制要求 `confirm: true`）。

**方式一 — Streamable HTTP 直连（推荐）：**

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

**方式二 — 本地 CLI `stdio` 桥接（零 Node.js 依赖）：**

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

| 类别 | 权限 | 名称 | 功能说明 |
| --- | --- | --- | --- |
| **只读工具** | `read` | `get_cluster_summary` | 集群在线率、实时总带宽、月度账单折算及异常预警汇总 |
| | `read` | `list_nodes` | 按分组、地区、在线状态或关键词检索节点实时指标与流量配额 |
| | `read` | `get_node_detail` | 查询单节点完整硬件信息、公网 IP、账单及近 1 小时拨测摘要 |
| | `read` | `get_node_metrics` | 查询 `1h / 6h / 24h / 7d / 30d` 时序指标及均值/峰值统计 |
| | `read` | `get_node_probes` / `list_probes` | 查询各拨测目标延迟（ms）、丢包率（%）及任务配置 |
| | `read` | `list_alerts` / `list_incidents` / `get_settings` | 查询当前与历史告警、维护公告及系统站点设置 |
| **管理工具** | `admin` | `create_node` / `update_node` / `delete_node` | 创建、修改（含流量校准与周期清零）或删除节点 |
| | `admin` | `get_node_deploy_command` / `rotate_node_token` / `trigger_node_update` | 获取一键接入脚本、轮换节点密钥或远程推送 Agent 更新 |
| | `admin` | `create_probe` / `update_probe` / `delete_probe` | 管理拨测任务并即时广播下发至在线节点 |
| | `admin` | `create_incident` / `update_incident` / `delete_incident` | 发布、更新或结束故障公告与计划维护窗口 |
| | `admin` | `update_settings` | 更新站点标题、对外地址、公开可见性、离线阈值与保留期 |
| **上下文资源** | `read` | `pharos://summary` · `pharos://nodes` · `pharos://probes` | 可直接挂载为上下文的实时 JSON 快照 |
| **预设提示词** | `read` | `cluster_health_audit` | 一键生成全集群健康、流量配额、续费临期与三网延迟巡检报告 |

---

## 安全机制与反向代理

### 安全设计基线
- **接口层访客隐私剥离**：公开只读模式下，API 响应自动抹除公网 IPv4/IPv6、主机名、续费金额、到期日、管理员备注、主机深度巡检明细及一切凭证字段。
- **凭证零明文落库**：管理员密码采用 `bcrypt` 哈希；Web 会话与 MCP Token 仅存储 SHA-256 摘要；Agent WebSocket 握手强制通过 HTTP Header 常量时间校验（拒绝 URL Query 传参，防止代理日志泄露）。
- **防爆破与跨站防护**：登录与改密接口内置按客户端 IP 的滑动窗口限流（5 分钟连续失败 10 次返回 `429`）；写接口严格校验 `Origin` / `Sec-Fetch-Site` 同源头；Cookie 默认启用 `HttpOnly`、`SameSite=Lax` 及 HTTPS 下自动 `Secure`。
- **更新与备份完整性校验**：所有在线更新与托管 Agent 拉取均严格校验 SHA-256、可执行文件魔数（`ELF` / `Mach-O` / `PE`）及 Go 构建元数据后原子重命名；SQLite 数据库恢复前执行魔数校验、`PRAGMA integrity_check` 与核心表结构验证，异常自动回滚。

### 反向代理配置

主控仅在直连对端命中 `server.trusted_proxies` 时才会采信 `X-Forwarded-For`、`X-Forwarded-Proto` 与 `X-Forwarded-Host`（避免客户端伪造请求头绕过限流或导致所有人共享反代 IP 被误锁）：

```yaml
server:
  host: 127.0.0.1
  port: 28080
  trusted_proxies:
    - 127.0.0.1
    - ::1
  # 可选：仅当前置反代始终用真实客户端 IP 覆盖该单值头时才配置
  # client_ip_header: X-Real-IP          # 本机 Nginx / OpenResty
  # client_ip_header: CF-Connecting-IP   # 前置 Cloudflare（需将 Cloudflare 网段加入 trusted_proxies）
```

- **右向左解析 `X-Forwarded-For`**：默认从最右侧逐跳剥离受信代理地址，取第一个非受信地址作为真实访客 IP，客户端伪造的最左侧地址会被安全忽略。
- **长连接与流式接口**：反代需为 `/api/agent/ws` 开启 WebSocket `Upgrade`，并为 `/api/stream`（SSE）及在线更新流式进度接口关闭响应缓冲（`proxy_buffering off;`）。

**Caddy (`Caddyfile`)：**

```caddyfile
probe.example.com {
    reverse_proxy 127.0.0.1:28080
}
```

**Nginx：**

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

## 源码构建

需要 **Go 1.24+** 与 **Node.js 22+（`pnpm`）**：

```bash
make build          # 构建前端 + 主控 bin/pharos + 本机轻量 bin/pharos-agent
make build-agents   # 交叉编译 linux/darwin (amd64, arm64) 与 windows/amd64 子节点二进制
make release        # 交叉编译 Linux amd64/arm64 主控与全平台 Agent 发行套件
make test           # 运行全量 Go 单元测试
```

---

## 技术栈与开源协议

- **后端**：纯 Go（零 CGO）、[`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite)（WAL 模式）、[`coder/websocket`](https://github.com/coder/websocket)、[`gopsutil/v4`](https://github.com/shirou/gopsutil)，通过 `go:embed` 单文件打包静态资源。
- **前端**：React 19、TypeScript、Tailwind CSS v4、**Oink UI**、**Apache ECharts 6** 与 `Maple Mono NF CN` 字体。
- **开源协议**：基于 [MIT License](./LICENSE) 发布。
