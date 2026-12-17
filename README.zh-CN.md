<p align="center">
  <img src="web/public/logo.png" alt="Pharos Logo" width="88" height="88" style="border-radius: 20px;" />
</p>

<h1 align="center">Pharos</h1>

<p align="center">
  <a href="./README.md">English</a> · <strong>简体中文</strong>
</p>

轻量级 Go 服务器探针与 VPS 监控面板：单仓库零 CGO 双二进制（`pharos` 主控 + 轻量 `pharos-agent`）、实时硬件与网络监控、节点分组管理、月流量配额统计、网络延迟/丢包探针、VPS 账单管理、内置 MCP Server（AI Agent 运维）以及内嵌极简 Web 控制台（`go:embed`）。

```mermaid
flowchart LR
    Web["Web 控制台"] -->|HTTP / WS| Server["pharos 主控 (SQLite WAL)"]
    AI["AI Agent (MCP Client)"] -->|Streamable HTTP / pharos mcp| Server
    Agent["pharos-agent (Linux 节点)"] -->|WS 指标上报 + 探针下发| Server
```

## 核心特性

- **单仓库双二进制（零 CGO）**
  - `pharos`：主控端单二进制，内嵌前端静态资源、纯 Go SQLite（`modernc.org/sqlite`）与安装脚本托管，同时包含 `server`、`agent`、`mcp`、`update` 子命令。
  - `pharos-agent`：独立轻量被监控端二进制，不含 SQLite 与前端资源，适合低配 VPS。
- **极简界面与交互**
  - 支持亮色 / 暖暗色主题、卡片 / 表格双视图切换、全站统一数据分页与 `Ctrl+K` / `⌘K` 全局命令面板。
  - 内置 80+ 国家/地区离线矢量国旗，支持按公网 IP 直连识别节点归属地（自动绕过代理环境变量）。
  - 完整前端 URL 路由（`/`、`/nodes/:id`、`/admin/*`），刷新页面或直接分享链接均可保持当前视图。
- **节点分组管理**
  - 支持独立的节点分组管理（新建、重命名自动同步成员节点、自定义排序权重、成员勾选与安全删除）、控制台多选批量移组，以及首页与控制台按分组筛选。
- **实时监控与历史趋势**
  - 采集 CPU、内存 / Swap、磁盘容量、磁盘整盘 I/O 读写速率、主机硬件温度（Linux `hwmon`）、系统负载、实时上下行速率、TCP/UDP 连接数与进程数。
  - 支持 `1h` / `6h` / `24h` / `7d` / `30d` 与自定义时间段历史曲线查看，数据保留天数可在后台配置。
- **VPS 月流量配额与周期校准**
  - 支持每节点独立设置月流量上限（GB/TB）、4 种计费口径（双向合计 / 仅出站 / 仅入站 / 单向最大值）、自定义每月重置日（1–31 日）、重启安全的增量累加，以及手动校准或清零当前周期流量。
- **网络延迟与丢包探针**
  - 支持在后台配置 TCPing（`host:port`）、HTTP(S)（支持期望状态码与关键词校验）、ICMP Ping、DNS 解析（`域名@DNS服务器`）与 TLS 证书有效期探测，内置一键导入国内外常用预设，通过 WebSocket 实时下发至全部或指定节点执行。
- **账单与到期管理**
  - 记录节点续费周期、价格、多币种（CNY/USD/EUR/HKD/JPY）与到期日期；公网 IP、账单、备注等隐私字段对未登录访客自动脱敏。
- **内置 MCP Server（AI Agent 运维）**
  - 原生提供 Streamable HTTP 端点（`POST /mcp`）与零依赖本地 stdio 桥接命令（`pharos mcp`），支持 `read`（只读巡检）与 `admin`（完整管理）分级 Token。
- **一键 `systemd` 安装与多源无缝更新**
  - 主控与 Agent 版本号独立维护，仅更新主控或前端时不触发节点误报；主控内置 `/install-agent.sh` 与 `/downloads/pharos-agent-linux-{arch}`，支持后台一键拉取（带实时字节进度条、按 SHA-256 自动跳过已是最新项）或上传托管各平台二进制。
  - 安装脚本内置多条可用 GitHub 镜像自动回退；Agent 支持按节点配置更新源（`auto` / `controller` / `github`），海外节点直连 GitHub、国内节点走主控，且支持每 6 小时自动更新、后台按源推送与服务器命令行 `pharos update` / `pharos-agent update` 手动更新（升级前校验 SHA-256 与 ELF 头并原子热替换）。
- **告警与通知**
  - 告警控制台按「告警中 / 告警历史 / 规则与通知」三栏 Tab 清晰分区，支持全局阈值告警：节点离线、CPU / 内存 / 磁盘 / 温度超限（支持连续触发防抖避免毛刺误报）、周期流量超限、账单临期/到期、近 10 分钟拨测丢包率超限、TLS 证书临期；恢复时自动标记并推送恢复通知。
  - 通知渠道极简：Webhook 支持自动适配通用 JSON / 飞书 / 钉钉 / 企业微信 / Bark / Discord 格式，另支持 Telegram Bot（Token + Chat ID），留空则只记录告警；后台支持未保存直接发送测试通知。
  - 告警历史保留触发与恢复记录，支持分页查看、删除单条或清空已恢复记录；维护窗口期间自动暂停全部告警评估与通知。
- **事件公告与维护窗口**
  - 后台「事件公告」支持事件 / 公告 / 维护窗口的启停、级别与时间范围；监控首页顶部同步展示最新公告。
- **细粒度运维巡检**
  - Agent 每 10 秒附带细粒度巡检快照（仅管理员可见，公开访客自动脱敏）：每核 CPU、多磁盘挂载点、多网卡实时速率、Top 进程、监听端口、Docker 容器状态（读取本机 `/var/run/docker.sock`）、systemd 失败服务、Linux md RAID 状态与可选 SMART 健康（检测到 `smartctl` 时）。
- **多节点对比与 Prometheus 指标**
  - 监控首页支持多节点同指标对比；`/metrics` 暴露 Prometheus 指标（`public_view` 开启时无需额外认证，否则需管理员会话或 MCP Token）。
- **备份恢复与数据导出**
  - 自动每 24 小时将 SQLite 在线快照备份到 `pharos-data/backups/`（保留最近 7 份），支持立即创建、下载当前 `.db` 快照，以及上传 `.db` 备份原子恢复（自动保留 `.pre-restore` 副本并让 Agent 重新连接）。
  - 支持脱敏 JSON 配置导出、节点/流量/账单 CSV 导出、按节点与时间范围导出指标历史 CSV。
- **PWA、移动端与多语言**
  - 提供 Web App Manifest 与 Service Worker，可添加到桌面/主屏幕；移动端自适应布局与可横向滚动导航。
  - 界面支持中文 / English 即时切换（记住语言偏好）。
- **跨平台 Agent 与 HTTPS**
  - `make build-agents` 产出 `linux` / `darwin`（amd64、arm64）与 `windows/amd64` 轻量 Agent；主控可选配置证书直出 HTTPS 或内置 ACME（Let's Encrypt）自动证书。
- **系统设置与维护工具**
  - 支持配置对外访问地址（`public_url`，自动拼接 Agent 一键安装命令与 MCP 地址）、GitHub 加速镜像前缀、站点副标题、默认视图、离线判定阈值热更新、管理员账号密码修改、注销其他会话、数据库统计、手动清理压缩与脱敏 JSON 配置导出。

## 构建

需要 Go 与 Node.js（`pnpm`）：

```bash
# 构建主控 bin/pharos（含前端构建）与本机轻量 bin/pharos-agent
make build

# 交叉编译 linux / darwin (amd64, arm64) 与 windows/amd64 的 Agent 二进制
make build-agents

# 交叉编译全套 linux amd64/arm64 发行包（pharos + pharos-agent）
make release

# 运行单元测试
make test
```

## 快速启动

### 1. 一键安装主控端（Linux systemd）

```bash
curl -fsSL https://raw.githubusercontent.com/xiaoxura/pharos/main/scripts/install.sh | sudo bash
```

运行脚本时会交互提示选择 **中文 / English** 以及是否顺带将 **全部 5 个平台的子节点二进制**（Linux / macOS / Windows）拉取到主控托管目录。常用参数：

- `--lang zh|en`：非交互指定脚本语言。
- `--port 28080` / `--host 0.0.0.0` / `--dir /opt/pharos`：自定义监听端口、地址与安装目录（升级时自动保留已有 `config.yml` 与数据）。
- `--with-agents` / `--no-agents`：显式指定是否同步拉取全部 5 个平台子节点二进制到 `pharos-data/agents/`。
- `--mirror https://<代理前缀>|auto|none`：GitHub 下载加速镜像前缀（默认 `auto`：直连失败时自动回退内置的 `gh-proxy.org` 等多条公益镜像；传 `none` 强制仅直连）。
- `--local /path/to/pharos-linux-amd64`：离线或手动上传主控二进制后一键安装/原地升级。
- `--uninstall`（加 `--purge` 连同数据一并清理）：停止并卸载 `pharos` 服务。

如需直接手动运行：

```bash
./bin/pharos server
# 常用参数：
# ./bin/pharos server --host 0.0.0.0 --port 28080 --config ./config.yml --data-dir ./pharos-data
```

打开 `http://<你的服务器>:28080`：

1. 首次访问自动进入初始化引导，需填写一次性 `setup_token`（脚本安装完成后会自动打印，手动运行时见启动日志；也可用 `PHAROS_SETUP_TOKEN` 环境变量或配置项 `server.setup_token` 指定，设为 `disabled` 可关闭保护），创建管理员账号密码，并可选填写**对外访问地址**（如 `https://probe.example.com` 或 `http://1.2.3.4:28080`，后续可在后台「系统设置」随时修改）。
2. 初始化完成后登录后台，在「节点管理」点击「添加节点」即可获取一键接入命令；如需在主控托管各平台子节点文件，可在「系统设置 -> 存储维护」中一键拉取全部或指定平台，也可手动上传。

### 2. 被监控节点一键安装（Linux systemd）

在目标 Linux（`amd64` / `arm64`）服务器上执行后台「接入」弹窗生成的命令：

```bash
curl -fsSL http://<主控地址>:28080/install-agent.sh | sudo bash -s -- \
  --host <主控地址> --port 28080 --id <节点ID> --token <节点Token>
```

常用安装脚本参数：

- `--tls`：主控启用 HTTPS 时开启（使用 `wss://` 连接）。
- `--interval 2`：指标上报间隔（秒，范围 1–300）。
- `--source auto|controller|github`：指定下载源并写入 `config.yml` 的 `agent.update_source`（海外节点推荐 `github`，国内节点推荐 `controller` 或 `auto`）。
- `--mirror https://<代理前缀>|auto|none`：GitHub 回退下载加速镜像前缀（默认 `auto` 自动回退内置镜像；自定义地址也会写入 `agent.update_mirror`）。
- `--auto-update` / `--no-auto-update`：显式开启或关闭 Agent 自动更新（省略时若在交互式终端中会提示选择，非交互环境默认关闭）。
- `--uninstall`：停止并卸载 `pharos-agent` 服务与 `/opt/pharos-agent` 目录。

> **自托管跨架构分发**：若希望国内节点直接从主控下载而不依赖 GitHub，可在后台「系统设置 → 存储维护」中一键拉取（支持配置镜像前缀并显示实时进度条）或手动上传各平台二进制到 `pharos-data/agents/`。

### 3. 手动运行 Agent

除 `systemd` 外，也可直接使用独立二进制或主控内置子命令运行：

```bash
# 独立轻量二进制
./bin/pharos-agent --host 127.0.0.1 --port 28080 --id <节点ID> --token <节点Token>

# 或使用主控二进制内置子命令
./bin/pharos agent --config /path/to/agent.yml
```

### 4. 命令行手动更新（主控 / 节点）

通过一键安装脚本部署后会自动创建 `/usr/local/bin/pharos`（主控）与 `/usr/local/bin/pharos-agent`（节点）软链接，可直接在服务器上手动触发更新（带终端进度条、SHA-256 与 ELF 校验，替换后自动重启对应 `systemd` 服务）：

```bash
# 1) 更新主控端（默认 --mirror auto，直连失败自动回退内置 GitHub 镜像）
sudo pharos update
sudo pharos update --mirror https://gh-proxy.org/   # 指定镜像前缀
sudo pharos update --mirror none                     # 强制仅直连 GitHub
sudo pharos update --version v0.1.10 --force         # 指定版本 / 强制重装
sudo pharos update --no-restart                      # 仅替换二进制，不重启服务

# 2) 更新被监控节点（默认读取 config.yml 中的 agent.update_source）
sudo pharos-agent update
sudo pharos-agent update --source github             # 海外节点强制走 GitHub Releases
sudo pharos-agent update --source controller         # 国内节点强制走主控（明文 HTTP 主控需加 --allow-http）
sudo pharos-agent update --source github --mirror https://gh-proxy.org/  # 通过指定镜像更新
sudo pharos-agent update --force --no-restart        # 强制重装同版本 / 不重启服务
```

> **关于旧版本文件占用**：每次更新仅保留固定名称的上一版回滚副本（主控为 `pharos.prev`、节点为 `pharos-agent.bak`），下一次更新会直接覆盖同名文件，临时下载文件也会自动清理，不会随更新次数不断累积占用磁盘。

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
  update_source: auto # auto | controller | github
  # update_mirror: https://gh-proxy.org/

report:
  interval_sec: 2
```

主控启动时会自动在二进制同级目录（或 `--data-dir` 指定路径）创建分类目录：

```text
pharos-data/
├── db/       # SQLite 数据库（pharos.db，WAL 模式，权限 0700）
├── logs/     # 运行日志（server.log，目录 0700 / 文件 0600）
├── agents/   # 主控自托管的跨架构 pharos-agent 二进制
├── backups/  # 自动/手动 SQLite 备份（保留最近 7 份）
├── certs/    # ACME 证书缓存
├── exports/  # 导出文件目录
└── tmp/      # 临时目录
```

## MCP 接入（AI Agent 运维）

Pharos 内置符合 MCP 协议（`2025-06-18` / `2025-03-26` / `2024-11-05`）的服务端，允许 Claude、Cursor、Windsurf 或其他 MCP 客户端直接查询节点状态、分析历史趋势或管理节点与探针。

### 启用与签发 Token

1. 登录后台进入 **MCP 接入**（`/admin/mcp`），开启 MCP 开关。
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
| 只读工具 | `read` | `get_cluster_summary` | 集群总览、在线率、费用汇总与自动告警（离线/流量 ≥80%/临期/丢包） |
| | `read` | `list_nodes` | 按分组、地区、在线状态或关键词列出节点实时状态与流量/账单 |
| | `read` | `get_node_detail` | 查询单个节点完整规格、流量配额、账单与近 1 小时探针摘要 |
| | `read` | `get_node_metrics` | 查询节点 `1h/6h/24h/7d/30d` 历史性能指标与均值/峰值统计 |
| | `read` | `get_node_probes` | 查询节点各探测目标的延迟与丢包率历史统计 |
| | `read` | `list_probes` | 列出全部已配置的 TCP / HTTP / ICMP / DNS / TLS 探测目标 |
| | `read` | `list_alerts` / `list_incidents` / `get_settings` | 查询活跃与历史告警、事件维护公告及站点配置 |
| 管理工具 | `admin` | `create_node` / `update_node` / `delete_node` | 创建、局部更新（含流量校准/清零）或删除节点 |
| | `admin` | `get_node_deploy_command` / `rotate_node_token` / `trigger_node_update` | 获取部署命令、轮换 Agent 密钥或推送节点在线更新 |
| | `admin` | `create_probe` / `update_probe` / `delete_probe` | 管理网络探测目标并即时广播给所有在线 Agent |
| | `admin` | `create_incident` / `update_incident` / `delete_incident` | 创建或结束维护窗口、事件与首页公告 |
| | `admin` | `update_settings` | 局部更新站点名称、副标题、对外地址、公开可见性、阈值与保留天数 |
| 只读资源 (3) | `read` | `pharos://summary`、`pharos://nodes`、`pharos://probes` | 直接作为上下文读取的实时 JSON 快照 |
| 提示词 (1) | `read` | `cluster_health_audit` | 一键执行全集群健康、流量、续费与网络延迟巡检（支持 `range` 参数） |

## 安全机制

- **访客隐私脱敏**：未登录公开看板自动剥离节点公网 IPv4/IPv6、续费价格、到期时间、管理员备注与 Agent 凭证。
- **凭证安全存储**：管理员密码采用 `bcrypt` 哈希；Web 会话 Token 与 MCP API Token 均仅以 SHA-256 哈希落库；Agent WebSocket 鉴权仅接受 HTTP Header（不接受 URL query 传递密钥）并采用常量时间比对。
- **防爆破与同源防护**：登录与密码修改接口内置按 IP 的滑动窗口限流（5 分钟内连续失败 10 次触发 `429`）；管理接口强制校验同源 `Origin` / `Sec-Fetch-Site`，会话 Cookie 启用 `HttpOnly`、`SameSite=Lax` 与 HTTPS 下自动 `Secure`。
- **更新与安装校验**：Agent 自动更新仅允许 HTTPS（或本地回环）来源与受信 GitHub 域名，并在覆盖前校验 SHA-256 与 ELF 魔数；`install-agent.sh` 对全部参数执行严格正则校验，生成的 systemd unit 默认开启 `NoNewPrivileges=true` 与 `PrivateTmp=true`。
- **巡检隐私与恢复安全**：进程、端口、容器、服务等巡检详情仅随管理员会话返回，公开访客拿到的节点快照不含此类数据；`/metrics` 按公开只读 / 管理员会话 / MCP Token 鉴权；数据库恢复前校验 SQLite 魔数、完整性与必需数据表，失败自动回滚。
- **生产部署建议**：公网部署时建议在 Nginx / Caddy 等反向代理前启用 HTTPS，并在后台填写对应的 `https://` 对外访问地址。反代部署务必配置 `trusted_proxies`（见下节）。

### 反向代理配置

主控只信任 `server.trusted_proxies` 中列出的代理发来的转发头。未配置时所有访客在主控看来都是代理的 IP：任何人连续输错 10 次密码就会把所有人（包括管理员）锁在外面 5 分钟，HTTPS 下的会话 Cookie 也拿不到 `Secure` 标志。

```yaml
server:
  host: 127.0.0.1          # 只通过反代访问
  port: 28080
  trusted_proxies:
    - 127.0.0.1
    - ::1
  # 可选：仅当代理总是用真实客户端 IP 覆盖该头时才填写
  # client_ip_header: X-Real-IP          # Nginx: proxy_set_header X-Real-IP $remote_addr;
  # client_ip_header: CF-Connecting-IP   # 前面是 Cloudflare，且 trusted_proxies 含 Cloudflare 网段
```

- 客户端 IP 默认取自 `X-Forwarded-For`，**从右往左**跳过受信代理，取第一个不受信的地址。最左侧的值可能是客户端伪造的，不会被采信。Nginx 需要 `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`，Caddy 默认已设置。
- `X-Real-IP` / `CF-Connecting-IP` 默认**不采信**，只在配置 `client_ip_header` 后使用；如果代理不覆盖这个头，客户端就能随意伪造。
- 还需转发 `X-Forwarded-Proto` 和 `Host`（或 `X-Forwarded-Host`），否则 `Secure` Cookie 与同源校验会判断错误。WebSocket 路径 `/api/agent/ws` 和 SSE 路径 `/api/stream` 需要开启 Upgrade 并关闭缓冲。

## 前端与技术栈说明

- **后端**：纯 Go（零 CGO），基于 `modernc.org/sqlite`（WAL 模式）并通过 `go:embed` 内嵌静态资源。
- **前端**：基于 React、TypeScript、**Oink UI**、**ECharts** 与 `Maple Mono NF CN` 构建。
