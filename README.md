<p align="center">
  <img src="web/public/logo.png" alt="Pharos Logo" width="88" height="88" style="border-radius: 20px;" />
</p>

<h1 align="center">Pharos</h1>

轻量级 Go 服务器探针与 VPS 监控面板：单仓库零 CGO 双二进制（`pharos` 主控 + 轻量 `pharos-agent`）、实时硬件与网络监控、月流量配额统计、网络延迟/丢包探针、VPS 账单管理、内置 MCP Server（AI Agent 运维）以及基于 Oink UI 的极简前端内嵌（`go:embed`）。

```mermaid
flowchart LR
    Web["Web 控制台 (Oink UI + ECharts)"] -->|HTTP / WS| Server["pharos 主控 (SQLite WAL)"]
    AI["AI Agent (MCP Client)"] -->|Streamable HTTP / pharos mcp| Server
    Agent["pharos-agent (Linux 节点)"] -->|WS 指标上报 + 探针下发| Server
```

## 核心特性

- **单仓库双二进制（零 CGO）**
  - `pharos`：主控端单二进制，内嵌前端静态资源、纯 Go SQLite（`modernc.org/sqlite`）与安装脚本托管，同时包含 `server`、`agent`、`mcp` 子命令。
  - `pharos-agent`：独立轻量被监控端二进制，不含 SQLite 与前端资源，适合低配 VPS。
- **极简界面与交互（Oink UI）**
  - 全站基于 Oink UI 与 `Maple Mono NF CN` 字体，支持亮色 / 暖暗色主题、卡片 / 表格双视图切换与 `Ctrl+K` / `⌘K` 全局命令面板。
  - 内置 80+ 国家/地区离线矢量国旗，支持按公网 IP 直连识别节点归属地（自动绕过代理环境变量）。
  - 完整前端 URL 路由（`/`、`/nodes/:id`、`/admin/*`），刷新页面或直接分享链接均可保持当前视图。
- **实时监控与历史趋势**
  - 采集 CPU、内存 / Swap、磁盘容量、磁盘整盘 I/O 读写速率、主机硬件温度（Linux `hwmon`）、系统负载、实时上下行速率、TCP/UDP 连接数与进程数。
  - 支持 `1h` / `6h` / `24h` / `7d` 历史曲线查看，数据保留天数可在后台配置。
- **VPS 月流量配额与周期校准**
  - 支持每节点独立设置月流量上限（GB/TB）、4 种计费口径（双向合计 / 仅出站 / 仅入站 / 单向最大值）、自定义每月重置日（1–31 日）、重启安全的增量累加，以及手动校准或清零当前周期流量。
- **网络延迟与丢包探针**
  - 支持在后台配置 TCPing（`host:port`）与 HTTP(S) 探测目标，通过 WebSocket 实时下发至所有在线 Agent 执行并汇总延迟与丢包率曲线。
- **账单与到期管理**
  - 记录节点续费周期、价格、多币种（CNY/USD/EUR/HKD/JPY）与到期日期；公网 IP、账单、备注等隐私字段对未登录访客自动脱敏。
- **内置 MCP Server（AI Agent 运维）**
  - 原生提供 Streamable HTTP 端点（`POST /mcp`）与零依赖本地 stdio 桥接命令（`pharos mcp`），支持 `read`（只读巡检）与 `admin`（完整管理）分级 Token。
- **一键 `systemd` 安装与无缝自动更新**
  - 主控内置 `/install-agent.sh` 与 `/downloads/pharos-agent-linux-{arch}`，优先从主控 `pharos-data/agents/` 分发，缺失时回退 GitHub Releases。
  - Agent 支持可选的每 6 小时自动更新（安装时交互式询问，或通过 `--auto-update` / `--no-auto-update` 指定），升级前校验 SHA-256 与 ELF 头并原子热替换。
- **系统设置与维护工具**
  - 支持配置对外访问地址（`public_url`，自动拼接 Agent 一键安装命令与 MCP 地址）、站点副标题、默认视图、离线判定阈值热更新、管理员账号密码修改、注销其他会话、数据库统计、手动清理压缩与脱敏 JSON 配置导出。

## 构建

需要 Go 与 Node.js（`pnpm`）：

```bash
# 构建主控 bin/pharos（含前端构建）与本机轻量 bin/pharos-agent
make build

# 交叉编译 linux/amd64 与 linux/arm64 的 Agent 二进制
make build-agents

# 交叉编译全套 linux amd64/arm64 发行包（pharos + pharos-agent）
make release

# 运行单元测试
make test
```

## 快速启动

### 1. 启动主控端

```bash
./bin/pharos server
# 常用参数：
# ./bin/pharos server --host 0.0.0.0 --port 28080 --config ./config.yml --data-dir ./pharos-data
```

打开 `http://<你的服务器>:28080`：

1. 首次访问自动进入初始化引导，创建管理员账号密码，并可选填写**对外访问地址**（如 `https://probe.example.com` 或 `http://1.2.3.4:28080`，后续可在后台「系统设置」随时修改）。
2. 初始化完成后登录后台，在「节点管理」点击「添加节点」即可获取一键接入命令。

### 2. 被监控节点一键安装（Linux systemd）

在目标 Linux（`amd64` / `arm64`）服务器上执行后台「接入」弹窗生成的命令：

```bash
curl -fsSL http://<主控地址>:28080/install-agent.sh | sudo bash -s -- \
  --host <主控地址> --port 28080 --id <节点ID> --token <节点Token>
```

常用安装脚本参数：

- `--tls`：主控启用 HTTPS 时开启（使用 `wss://` 连接）。
- `--interval 2`：指标上报间隔（秒，范围 1–300）。
- `--auto-update` / `--no-auto-update`：显式开启或关闭 Agent 自动更新（省略时若在交互式终端中会提示选择，非交互环境默认关闭）。
- `--uninstall`：停止并卸载 `pharos-agent` 服务与 `/opt/pharos-agent` 目录。

> **自托管跨架构分发**：若希望被监控节点直接从主控下载而不依赖 GitHub 网络，运行 `make build-agents` 并将 `bin/pharos-agent-linux-*` 复制到主控的 `pharos-data/agents/` 目录即可。

### 3. 手动运行 Agent

除 `systemd` 外，也可直接使用独立二进制或主控内置子命令运行：

```bash
# 独立轻量二进制
./bin/pharos-agent --host 127.0.0.1 --port 28080 --id <节点ID> --token <节点Token>

# 或使用主控二进制内置子命令
./bin/pharos agent --config /path/to/agent.yml
```

## 配置与数据目录

Pharos 采用极简 YAML 配置（仅保留启动必需字段，不含数据库连接串；所有业务配置均在后台维护并持久化于 SQLite）：

**主控最小配置**（参考 [configs/server.example.yml](configs/server.example.yml)）：

```yaml
server:
  host: 0.0.0.0
  port: 28080

log:
  level: info
```

**Agent 最小配置**（参考 [configs/agent.example.yml](configs/agent.example.yml)）：

```yaml
server:
  host: 127.0.0.1
  port: 28080
  tls: false

agent:
  id: ""
  token: ""
  auto_update: false

report:
  interval_sec: 2
```

主控启动时会自动在二进制同级目录（或 `--data-dir` 指定路径）创建分类目录：

```text
pharos-data/
├── db/       # SQLite 数据库（pharos.db，WAL 模式，权限 0700）
├── logs/     # 运行日志（server.log，目录 0700 / 文件 0600）
├── agents/   # 主控自托管的跨架构 pharos-agent-linux-{arch} 二进制
├── exports/  # 导出文件目录
└── tmp/      # 临时目录
```

## MCP 接入（AI Agent 运维）

Pharos 内置符合 MCP 协议（`2025-06-18` / `2025-03-26` / `2024-11-05`）的服务端，允许 Claude、Cursor、Windsurf 或其他 MCP 客户端直接查询节点状态、分析历史趋势或管理节点与探针。

### 启用与签发 Token

1. 登录后台进入 **MCP 接口**（`/admin/mcp`），开启 MCP 开关。
2. 创建 API Token（格式为 `phm_...`，仅在创建时展示明文，数据库仅存 SHA-256 哈希）：
   - `read`：只读权限，适合日常巡检、容量分析与故障排查。
   - `admin`：完整管理权限，可创建/修改/删除节点、轮换 Token、管理网络探针与站点设置（危险操作强制要求 `confirm: true`）。

### 方式一：Streamable HTTP 直连（推荐）

直接指向主控 `/mcp` 端点，使用 `Authorization: Bearer <TOKEN>`（或 `X-API-Key`）鉴权：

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

### 方式二：本地 CLI stdio 桥接（零 Node.js 依赖）

对于仅支持 stdio 的客户端，可直接使用 `pharos mcp` 子命令作为本地桥接（也支持环境变量 `PHAROS_URL` 与 `PHAROS_MCP_TOKEN`）：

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

### 内置能力一览

| 类别 | 权限 | 名称 | 说明 |
| --- | --- | --- | --- |
| 只读工具 (7) | `read` | `get_cluster_summary` | 集群总览、在线率、费用汇总与自动告警（离线/流量 ≥80%/临期/丢包） |
| | `read` | `list_nodes` | 按分组、地区、在线状态或关键词列出节点实时状态与流量/账单 |
| | `read` | `get_node_detail` | 查询单个节点完整规格、流量配额、账单与近 1 小时探针摘要 |
| | `read` | `get_node_metrics` | 查询节点 `1h/6h/24h/7d` 历史性能指标与均值/峰值统计 |
| | `read` | `get_node_probes` | 查询节点各探测目标的延迟与丢包率历史统计 |
| | `read` | `list_probes` | 列出全部已配置的 TCPing / HTTP 探测目标 |
| | `read` | `get_settings` | 获取站点配置与当前版本 |
| 管理工具 (9) | `admin` | `create_node` / `update_node` / `delete_node` | 创建、局部更新（含流量校准/清零）或删除节点 |
| | `admin` | `get_node_deploy_command` / `rotate_node_token` | 获取节点一键部署命令或轮换 Agent 认证密钥 |
| | `admin` | `create_probe` / `update_probe` / `delete_probe` | 管理网络探测目标并即时广播给所有在线 Agent |
| | `admin` | `update_settings` | 局部更新站点名称、副标题、对外地址、公开可见性、阈值与保留天数 |
| 只读资源 (3) | `read` | `pharos://summary`、`pharos://nodes`、`pharos://probes` | 直接作为上下文读取的实时 JSON 快照 |
| 提示词 (1) | `read` | `cluster_health_audit` | 一键执行全集群健康、流量、续费与网络延迟巡检（支持 `range` 参数） |

## 安全机制

- **访客隐私脱敏**：未登录公开看板自动剥离节点公网 IPv4/IPv6、续费价格、到期时间、管理员备注与 Agent 凭证。
- **凭证安全存储**：管理员密码采用 `bcrypt` 哈希；Web 会话 Token 与 MCP API Token 均仅以 SHA-256 哈希落库；Agent WebSocket 鉴权仅接受 HTTP Header（不接受 URL query 传递密钥）并采用常量时间比对。
- **防爆破与同源防护**：登录与密码修改接口内置按 IP 的滑动窗口限流（5 分钟内连续失败 10 次触发 `429`）；管理接口强制校验同源 `Origin` / `Sec-Fetch-Site`，会话 Cookie 启用 `HttpOnly`、`SameSite=Lax` 与 HTTPS 下自动 `Secure`。
- **更新与安装校验**：Agent 自动更新仅允许 HTTPS（或本地回环）来源与受信 GitHub 域名，并在覆盖前校验 SHA-256 与 ELF 魔数；`install-agent.sh` 对全部参数执行严格正则校验，生成的 systemd unit 默认开启 `NoNewPrivileges=true` 与 `PrivateTmp=true`。
- **生产部署建议**：公网部署时建议在 Nginx / Caddy 等反向代理前启用 HTTPS，并在后台填写对应的 `https://` 对外访问地址。
