# Pharos

轻量级 Go 服务器探针：单仓库双二进制（`pharos` 主控 + 轻量 `pharos-agent`）、实时监控、月流量配额与计费周期统计、SQLite 历史趋势图、极简前端内嵌（`go:embed`）与一键 `systemd` 安装。

## 特性

- **单仓库、双二进制（零 CGO）**：
  - `pharos`：主控端单二进制（内嵌极简 React + ECharts 前端、纯 Go SQLite、安装脚本托管），也保留 `pharos agent` 子命令。
  - `pharos-agent`：独立轻量被监控端二进制，不含 SQLite 和前端资源，更适合低配 VPS。
- **首次运行安装模式**：首次访问自动进入初始化引导，创建管理员账号密码后生效并锁定。
- **实时监控 + 历史曲线**：CPU、内存/Swap、磁盘、系统负载、实时上下行速率、TCP/UDP 连接数、进程数与 1h / 6h / 24h / 7d 历史趋势图。
- **VPS 月流量配额统计**：支持每节点独立设置总流量配额（GB/TB）、4 种计费口径（双向合计 / 仅出站 / 仅入站 / 单向最大值）、自定义每月重置日（1–31 号）、重启安全的增量累加与手动校准已用流量。
- **一键 `systemd` 安装**：主控端内置 `/install-agent.sh` 与 `/downloads/pharos-agent-linux-{arch}`，优先从主控 `pharos-data/agents/` 分发，缺失时自动回退 GitHub Releases。
- **极简配置与自动数据目录**：`config.yml` 仅保留启动必需字段（无连接串）；启动时自动在二进制同级目录创建 `pharos-data/{db,logs,exports,agents,tmp}`。

## 构建

```bash
# 同时构建主控 bin/pharos 与本机轻量 bin/pharos-agent
make build

# 交叉编译全套 linux amd64/arm64 发行包
make release
```

## 快速启动

### 1. 启动主控端

```bash
./bin/pharos server
# 或指定端口：./bin/pharos server --port 28080
```

浏览器打开 `http://<你的服务器>:28080`，首次访问会进入安装模式创建管理员账号，之后在管理后台点击「添加节点」即可获取一键安装命令。

### 2. 被监控节点一键安装（systemd）

在目标 Linux 服务器上直接执行后台「接入」弹窗生成的命令：

```bash
curl -fsSL http://<主控地址>:28080/install-agent.sh | sudo bash -s -- \
  --host <主控地址> --port 28080 --id <节点ID> --token <节点Token>
```

> 如希望主控直接托管跨架构 Agent 二进制（不依赖 GitHub 网络），运行 `make build-agents` 并将 `bin/pharos-agent-linux-*` 放入主控的 `pharos-data/agents/` 目录即可。
