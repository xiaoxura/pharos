#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="/opt/pharos"
SERVICE_NAME="pharos"
SERVICE_FILE="/etc/systemd/system/${SERVICE_NAME}.service"
GITHUB_REPO="xiaoxura/pharos"

LANG_CHOICE=""
VERSION="latest"
HOST="0.0.0.0"
PORT="28080"
MIRROR=""
ACTIVE_MIRROR=""
ACTIVE_MIRROR_SET="false"
LOCAL_BIN=""
WITH_AGENTS=""
UNINSTALL="false"
PURGE="false"

DEFAULT_MIRRORS=(
  "https://gh-proxy.org/"
  "https://gh-proxy.com/"
  "https://hk.gh-proxy.org/"
  "https://cdn.gh-proxy.org/"
  "https://edgeone.gh-proxy.org/"
  "https://v6.gh-proxy.org/"
  "https://tvv.tw/"
  "https://git.yylx.win/"
  "https://gh.dpik.top/"
  "https://wget.la/"
  "https://ghfile.geekertao.top/"
  "https://gh.nxnow.top/"
)

ALL_AGENTS=(
  "pharos-agent-linux-amd64"
  "pharos-agent-linux-arm64"
  "pharos-agent-darwin-amd64"
  "pharos-agent-darwin-arm64"
  "pharos-agent-windows-amd64.exe"
)

usage() {
  cat <<EOF
Pharos Controller Installer / Pharos 主控一键安装脚本

Usage / 用法:
  Install / Update (安装 / 升级):
    curl -fsSL https://raw.githubusercontent.com/${GITHUB_REPO}/main/scripts/install.sh | sudo bash
    sudo bash install.sh [options]

  Options / 参数:
    --lang <zh|en>          Display language / 界面语言 (interactive if omitted)
    --version <vX.Y.Z|latest> Release version / 指定版本 (default: latest)
    --host <ADDR>           Listen host / 监听地址 (default: 0.0.0.0)
    --port <PORT>           Listen port / 监听端口 (default: 28080)
    --dir <PATH>            Install directory / 安装目录 (default: /opt/pharos)
    --mirror <URL|auto|none> GitHub mirror prefix (default: auto fallback) / 加速镜像前缀（默认自动回退内置镜像）
    --local <FILE>          Install or upgrade from a local pharos binary / 使用本地主控文件安装
    --with-agents           Download all 5 platform agent binaries into pharos-data/agents/
    --no-agents             Skip downloading agent binaries
    --github-repo <O/R>     GitHub repo (default: ${GITHUB_REPO})
    --uninstall             Stop and remove systemd service & binary (keeps pharos-data/)
    --purge                 With --uninstall: also remove pharos-data/ and config.yml
    -h, --help              Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --lang)        LANG_CHOICE="${2:-}"; shift 2 ;;
    --version)     VERSION="${2:-latest}"; shift 2 ;;
    --host)        HOST="${2:-0.0.0.0}"; shift 2 ;;
    --port)        PORT="${2:-28080}"; shift 2 ;;
    --dir)         INSTALL_DIR="${2:-/opt/pharos}"; shift 2 ;;
    --mirror)      MIRROR="${2:-}"; shift 2 ;;
    --local)       LOCAL_BIN="${2:-}"; shift 2 ;;
    --with-agents) WITH_AGENTS="true"; shift ;;
    --no-agents)   WITH_AGENTS="false"; shift ;;
    --github-repo) GITHUB_REPO="${2:-xiaoxura/pharos}"; shift 2 ;;
    --uninstall)   UNINSTALL="true"; shift ;;
    --purge)       PURGE="true"; shift ;;
    -h|--help)     usage; exit 0 ;;
    *)             echo "Unknown option: $1" >&2; usage; exit 1 ;;
  esac
done

can_prompt() {
  [[ -t 0 || -r /dev/tty ]]
}

read_prompt() {
  local prompt="$1"
  local reply=""
  if [[ -t 0 ]]; then
    read -r -p "${prompt}" reply || true
  elif [[ -r /dev/tty ]]; then
    read -r -p "${prompt}" reply </dev/tty || true
  fi
  printf '%s' "${reply}"
}

# Interactive language selection if --lang was not provided
if [[ -z "${LANG_CHOICE}" ]]; then
  if can_prompt; then
    echo ""
    echo "=========================================="
    echo "  Pharos Controller Installer / 主控安装向导"
    echo "=========================================="
    echo "  1) 中文 (默认)"
    echo "  2) English"
    echo ""
    choice="$(read_prompt "Select language / 请选择语言 [1/2] (default 1): ")"
    case "${choice}" in
      2|en|EN|english|English) LANG_CHOICE="en" ;;
      *) LANG_CHOICE="zh" ;;
    esac
  else
    LANG_CHOICE="en"
  fi
else
  case "${LANG_CHOICE}" in
    zh|ZH|zh-CN|cn) LANG_CHOICE="zh" ;;
    en|EN|en-US)    LANG_CHOICE="en" ;;
    *)
      echo "Error: --lang must be zh or en." >&2
      exit 1
      ;;
  esac
fi

msg() {
  local zh="$1"
  local en="$2"
  if [[ "${LANG_CHOICE}" == "zh" ]]; then
    printf '%s\n' "${zh}"
  else
    printf '%s\n' "${en}"
  fi
}

err_msg() {
  local zh="$1"
  local en="$2"
  if [[ "${LANG_CHOICE}" == "zh" ]]; then
    printf '%s\n' "${zh}" >&2
  else
    printf '%s\n' "${en}" >&2
  fi
}

if [[ "${EUID}" -ne 0 ]]; then
  err_msg "错误：请使用 root 权限运行（sudo）。" "Error: please run as root (use sudo)."
  exit 1
fi

# Validate install directory & core parameters to prevent injection
if [[ -z "${INSTALL_DIR}" || "${INSTALL_DIR}" == "/" || ! "${INSTALL_DIR}" =~ ^/[A-Za-z0-9._/-]+$ ]]; then
  err_msg "错误：--dir 必须是合法的绝对路径（如 /opt/pharos）。" "Error: --dir must be a valid absolute path (e.g. /opt/pharos)."
  exit 1
fi
INSTALL_DIR="${INSTALL_DIR%/}"

if [[ "${UNINSTALL}" == "true" ]]; then
  msg "正在卸载 ${SERVICE_NAME} ..." "Uninstalling ${SERVICE_NAME}..."
  if command -v systemctl >/dev/null 2>&1; then
    systemctl stop "${SERVICE_NAME}" 2>/dev/null || true
    systemctl disable "${SERVICE_NAME}" 2>/dev/null || true
  fi
  rm -f "${SERVICE_FILE}"
  if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload || true
  fi
  rm -f "${INSTALL_DIR}/pharos" "${INSTALL_DIR}/pharos.prev"
  if [[ -L "/usr/local/bin/pharos" && "$(readlink -f /usr/local/bin/pharos 2>/dev/null || true)" == "${INSTALL_DIR}/pharos" ]]; then
    rm -f "/usr/local/bin/pharos"
  fi
  if [[ "${PURGE}" == "true" ]]; then
    rm -rf "${INSTALL_DIR}"
    msg "Pharos 主控及全部数据目录已彻底删除。" "Pharos controller and all data directories removed."
  else
    msg "Pharos 主控服务与二进制已卸载（已保留 ${INSTALL_DIR}/pharos-data 与 config.yml；如需彻底删除请加 --purge）。" \
        "Pharos controller service & binary removed (kept ${INSTALL_DIR}/pharos-data and config.yml; pass --purge to delete all data)."
  fi
  exit 0
fi

# Validate host, port, repo, version, mirror
HOST_RAW="${HOST}"
if [[ "${HOST_RAW}" == \[*\] ]]; then
  HOST_RAW="${HOST_RAW#\[}"
  HOST_RAW="${HOST_RAW%\]}"
fi
if [[ -z "${HOST_RAW}" || ! "${HOST_RAW}" =~ ^[A-Za-z0-9._:-]+$ ]]; then
  err_msg "错误：--host 参数不合法。" "Error: invalid --host value."
  exit 1
fi
HOST="${HOST_RAW}"

if [[ ! "${PORT}" =~ ^[0-9]+$ ]] || (( PORT < 1 || PORT > 65535 )); then
  err_msg "错误：--port 必须是 1 到 65535 之间的整数。" "Error: --port must be a number between 1 and 65535."
  exit 1
fi

if [[ ! "${GITHUB_REPO}" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]]; then
  err_msg "错误：--github-repo 格式必须为 owner/repo。" "Error: --github-repo must match owner/repo."
  exit 1
fi

if [[ "${VERSION}" != "latest" ]]; then
  if [[ ! "${VERSION}" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+([.-][A-Za-z0-9._-]+)?$ ]]; then
    err_msg "错误：--version 格式不合法（如 v0.1.5 或 latest）。" "Error: invalid --version format (e.g. v0.1.5 or latest)."
    exit 1
  fi
  if [[ "${VERSION}" != v* ]]; then
    VERSION="v${VERSION}"
  fi
fi

if [[ -n "${MIRROR}" ]]; then
  case "${MIRROR}" in
    auto|AUTO)
      MIRROR="auto"
      ;;
    none|NONE|direct|DIRECT)
      MIRROR="none"
      ;;
    *)
      if [[ ! "${MIRROR}" =~ ^https://[A-Za-z0-9._:/-]+$ ]]; then
        err_msg "错误：--mirror 必须是合法的 https:// 前缀地址，或 auto / none。" \
                "Error: --mirror must be a valid https:// prefix URL, auto, or none."
        exit 1
      fi
      MIRROR="${MIRROR%/}/"
      ;;
  esac
fi

if [[ "$(uname -s)" != "Linux" ]]; then
  err_msg "错误：此一键安装脚本仅支持 Linux（systemd）。" "Error: this installer supports Linux (systemd) only."
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "${ARCH_RAW}" in
  x86_64|amd64)  ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    err_msg "错误：不支持的 CPU 架构：${ARCH_RAW}（仅支持 amd64 / arm64）。" \
            "Error: unsupported architecture: ${ARCH_RAW} (supported: amd64, arm64)."
    exit 1
    ;;
esac

if ! command -v curl >/dev/null 2>&1; then
  err_msg "错误：未检测到 curl，请先安装 curl。" "Error: curl is required."
  exit 1
fi

# Interactive prompt: whether to download all platform agent binaries into pharos-data/agents/
if [[ -z "${WITH_AGENTS}" ]]; then
  if [[ -n "${LOCAL_BIN}" ]]; then
    WITH_AGENTS="false"
  elif can_prompt; then
    echo ""
    if [[ "${LANG_CHOICE}" == "zh" ]]; then
      ans="$(read_prompt "是否顺带将全部平台子节点文件（Linux/macOS/Windows 共 5 个）拉取到主控托管目录？[y/N]: ")"
    else
      ans="$(read_prompt "Also download all platform agent binaries (Linux/macOS/Windows, 5 files) for controller-hosted distribution? [y/N]: ")"
    fi
    case "${ans}" in
      y|Y|yes|YES) WITH_AGENTS="true" ;;
      *)           WITH_AGENTS="false" ;;
    esac
  else
    WITH_AGENTS="false"
  fi
fi

verify_elf_binary() {
  local path="$1"
  [[ -s "${path}" ]] || return 1
  local magic
  magic="$(od -An -tx1 -N4 "${path}" 2>/dev/null | tr -d ' \n')"
  [[ "${magic}" == "7f454c46" ]]
}

sha256_file() {
  local path="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "${path}" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "${path}" | awk '{print tolower($1)}'
  else
    return 1
  fi
}

# Downloads must be verified; refuse to continue (fail closed) when no SHA-256 tool exists.
require_sha256_tool() {
  if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
    err_msg "错误：未找到 sha256sum 或 shasum，无法校验下载文件。请先安装 coreutils，或使用 --local 指定已校验的本地文件。" \
            "Error: neither sha256sum nor shasum found; cannot verify downloads. Install coreutils or pass --local with a verified binary."
    exit 1
  fi
}

lookup_checksum() {
  local cs_file="$1"
  local asset="$2"
  awk -v target="${asset}" '{
    name=$2
    sub(/^\*/, "", name)
    if (name == target && length($1) == 64) {
      print tolower($1)
      exit
    }
  }' "${cs_file}"
}

MIRROR_CANDIDATES=()

build_mirror_candidates() {
  MIRROR_CANDIDATES=()
  if [[ "${MIRROR}" == "none" ]]; then
    MIRROR_CANDIDATES=("")
    return 0
  fi
  if [[ -n "${MIRROR}" && "${MIRROR}" != "auto" ]]; then
    MIRROR_CANDIDATES=("${MIRROR}")
    return 0
  fi
  if [[ "${ACTIVE_MIRROR_SET}" == "true" ]]; then
    MIRROR_CANDIDATES+=("${ACTIVE_MIRROR}")
  fi
  if [[ "${ACTIVE_MIRROR_SET}" != "true" || "${ACTIVE_MIRROR}" != "" ]]; then
    MIRROR_CANDIDATES+=("")
  fi
  local m
  for m in "${DEFAULT_MIRRORS[@]}"; do
    if [[ "${ACTIVE_MIRROR_SET}" == "true" && "${m}" == "${ACTIVE_MIRROR}" ]]; then
      continue
    fi
    MIRROR_CANDIDATES+=("${m}")
  done
}

download_github_file() {
  local raw_url="$1"
  local dest="$2"
  local connect_timeout="$3"
  local max_time="$4"
  local expected_sha="${5:-}"

  build_mirror_candidates
  local prefix url actual
  for prefix in "${MIRROR_CANDIDATES[@]}"; do
    url="${prefix}${raw_url}"
    rm -f "${dest}"
    if curl -fsSL --retry 1 --connect-timeout "${connect_timeout}" --max-time "${max_time}" -o "${dest}" "${url}" 2>/dev/null; then
      if [[ ! -s "${dest}" ]]; then
        continue
      fi
      if [[ -n "${expected_sha}" ]]; then
        actual="$(sha256_file "${dest}")" || actual=""
        if [[ -z "${actual}" || "${actual}" != "${expected_sha}" ]]; then
          if [[ -n "${prefix}" ]]; then
            err_msg "  [警告] 镜像 ${prefix} 校验未通过，尝试下一线路..." \
                    "  [warn] SHA-256 mismatch via ${prefix}, trying next source..."
          else
            err_msg "  [警告] 直连下载校验未通过，尝试镜像线路..." \
                    "  [warn] SHA-256 mismatch via direct GitHub, trying mirrors..."
          fi
          continue
        fi
      fi
      if [[ "${ACTIVE_MIRROR_SET}" != "true" || "${ACTIVE_MIRROR}" != "${prefix}" ]]; then
        ACTIVE_MIRROR="${prefix}"
        ACTIVE_MIRROR_SET="true"
        if [[ -n "${prefix}" ]]; then
          msg "已选用 GitHub 镜像：${prefix}" "Using GitHub mirror: ${prefix}"
        fi
      fi
      return 0
    fi
  done
  return 1
}

RELEASE_BASE="https://github.com/${GITHUB_REPO}/releases/latest/download"
if [[ "${VERSION}" != "latest" ]]; then
  RELEASE_BASE="https://github.com/${GITHUB_REPO}/releases/download/${VERSION}"
fi

TMP_DIR="$(mktemp -d /tmp/pharos-install-XXXXXX)"
cleanup() {
  rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

CHECKSUMS_FILE="${TMP_DIR}/checksums.txt"
HAVE_CHECKSUMS="false"

fetch_checksums() {
  if [[ "${HAVE_CHECKSUMS}" == "true" ]]; then
    return 0
  fi
  msg "正在获取 Release 校验清单 checksums.txt ..." "Fetching release checksums.txt..."
  if download_github_file "${RELEASE_BASE}/checksums.txt" "${CHECKSUMS_FILE}" 8 20 ""; then
    HAVE_CHECKSUMS="true"
    return 0
  fi
  return 1
}

BIN_NAME="pharos-linux-${ARCH}"
TMP_BIN="${TMP_DIR}/pharos"

if [[ -n "${LOCAL_BIN}" ]]; then
  if [[ ! -f "${LOCAL_BIN}" ]]; then
    err_msg "错误：找不到本地文件：${LOCAL_BIN}" "Error: local binary not found: ${LOCAL_BIN}"
    exit 1
  fi
  msg "正在使用本地文件安装主控：${LOCAL_BIN}" "Installing controller from local binary: ${LOCAL_BIN}"
  cp "${LOCAL_BIN}" "${TMP_BIN}"
else
  require_sha256_tool
  if ! fetch_checksums; then
    err_msg "错误：无法下载 checksums.txt（直连及内置镜像均不可达），请检查网络或使用 --mirror / --local。" \
            "Error: failed to download checksums.txt (direct and built-in mirrors failed). Check network or pass --mirror / --local."
    exit 1
  fi
  EXPECTED_SHA="$(lookup_checksum "${CHECKSUMS_FILE}" "${BIN_NAME}")"
  if [[ -z "${EXPECTED_SHA}" ]]; then
    err_msg "错误：checksums.txt 中未找到 ${BIN_NAME}。" "Error: ${BIN_NAME} not found in checksums.txt."
    exit 1
  fi
  msg "正在下载主控二进制 ${BIN_NAME} ..." "Downloading controller binary ${BIN_NAME}..."
  if ! download_github_file "${RELEASE_BASE}/${BIN_NAME}" "${TMP_BIN}" 15 300 "${EXPECTED_SHA}"; then
    err_msg "错误：下载并校验主控二进制失败（可尝试 --mirror 指定其他镜像或使用 --local）。" \
            "Error: failed to download and verify controller binary (try --mirror or --local)."
    exit 1
  fi
fi

if ! verify_elf_binary "${TMP_BIN}"; then
  err_msg "错误：文件不是有效的 Linux ELF 二进制。" "Error: file is not a valid Linux ELF executable."
  exit 1
fi
chmod 0755 "${TMP_BIN}"

DETECTED_VER="$("${TMP_BIN}" version 2>/dev/null || true)"
if [[ "${DETECTED_VER}" != pharos\ * ]]; then
  err_msg "错误：主控二进制自检失败（输出：${DETECTED_VER}）。" \
          "Error: controller binary self-check failed (output: ${DETECTED_VER})."
  exit 1
fi

IS_UPGRADE="false"
if [[ -f "${INSTALL_DIR}/pharos" ]]; then
  IS_UPGRADE="true"
fi

mkdir -p "${INSTALL_DIR}/pharos-data/agents"

# Stop running service before replacing binary if upgrading
if [[ "${IS_UPGRADE}" == "true" ]] && command -v systemctl >/dev/null 2>&1; then
  if systemctl is-active --quiet "${SERVICE_NAME}" 2>/dev/null; then
    msg "正在停止旧版 ${SERVICE_NAME} 服务..." "Stopping existing ${SERVICE_NAME} service..."
    systemctl stop "${SERVICE_NAME}" || true
  fi
  cp -f "${INSTALL_DIR}/pharos" "${INSTALL_DIR}/pharos.prev" 2>/dev/null || true
fi

install -m 0755 "${TMP_BIN}" "${INSTALL_DIR}/pharos"
mkdir -p /usr/local/bin
ln -sf "${INSTALL_DIR}/pharos" /usr/local/bin/pharos

# Create minimal config.yml only if it does not already exist
CONFIG_FILE="${INSTALL_DIR}/config.yml"
if [[ ! -f "${CONFIG_FILE}" ]]; then
  cat > "${CONFIG_FILE}" <<EOF
server:
  host: ${HOST}
  port: ${PORT}

log:
  level: info
EOF
  chmod 0600 "${CONFIG_FILE}"
  msg "已生成默认配置文件：${CONFIG_FILE}" "Created default config: ${CONFIG_FILE}"
else
  msg "检测到已有配置文件，已原样保留：${CONFIG_FILE}" "Existing config preserved: ${CONFIG_FILE}"
fi

# Optionally download all 5 platform agent binaries into pharos-data/agents/
SYNCED_AGENTS=0
if [[ "${WITH_AGENTS}" == "true" ]]; then
  require_sha256_tool
  if fetch_checksums; then
    msg "正在拉取全部 5 个平台子节点二进制到 ${INSTALL_DIR}/pharos-data/agents/ ..." \
        "Downloading all 5 platform agent binaries to ${INSTALL_DIR}/pharos-data/agents/..."
    for ag in "${ALL_AGENTS[@]}"; do
      ag_sha="$(lookup_checksum "${CHECKSUMS_FILE}" "${ag}")"
      if [[ -z "${ag_sha}" ]]; then
        msg "  [跳过] checksums.txt 中未包含 ${ag}" "  [skip] ${ag} not listed in checksums.txt"
        continue
      fi
      ag_tmp="${TMP_DIR}/${ag}"
      if download_github_file "${RELEASE_BASE}/${ag}" "${ag_tmp}" 15 300 "${ag_sha}"; then
        install -m 0755 "${ag_tmp}" "${INSTALL_DIR}/pharos-data/agents/${ag}"
        SYNCED_AGENTS=$((SYNCED_AGENTS + 1))
        msg "  [完成] ${ag}" "  [ok]   ${ag}"
      else
        err_msg "  [失败] ${ag} 下载或校验失败" "  [fail] ${ag} download or verification failed"
      fi
    done
  else
    err_msg "警告：未能获取 checksums.txt，已跳过子节点文件拉取（后续可在后台「系统设置 -> 存储维护」中一键拉取）。" \
            "Warning: could not fetch checksums.txt; skipped agent binaries (you can pull them later in Admin -> Settings -> Storage)."
  fi
fi

# Register and start systemd service
if command -v systemctl >/dev/null 2>&1; then
  cat > "${SERVICE_FILE}" <<EOF
[Unit]
Description=Pharos Server Probe Controller
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${INSTALL_DIR}
ExecStart=${INSTALL_DIR}/pharos server --config ${CONFIG_FILE}
Restart=always
RestartSec=3
LimitNOFILE=65535
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF

  systemctl daemon-reload
  systemctl enable "${SERVICE_NAME}" >/dev/null 2>&1 || true
  systemctl restart "${SERVICE_NAME}"
  sleep 2
fi

# Resolve actual listen port from config.yml for final output
FINAL_PORT="$(awk '/port:/ {gsub(/[^0-9]/, "", $2); if ($2 != "") { print $2; exit }}' "${CONFIG_FILE}" 2>/dev/null || echo "${PORT}")"
[[ -z "${FINAL_PORT}" ]] && FINAL_PORT="${PORT}"

SETUP_TOKEN=""
if command -v journalctl >/dev/null 2>&1; then
  SETUP_TOKEN="$(journalctl -u "${SERVICE_NAME}" -n 40 --no-pager 2>/dev/null | sed -n 's/.*setup_token=\([a-fA-F0-9]*\).*/\1/p' | tail -n 1 || true)"
fi

echo ""
echo "=========================================="
if [[ "${IS_UPGRADE}" == "true" ]]; then
  msg "Pharos 主控更新完成！(${DETECTED_VER})" "Pharos controller updated! (${DETECTED_VER})"
else
  msg "Pharos 主控安装完成！(${DETECTED_VER})" "Pharos controller installed! (${DETECTED_VER})"
fi
echo "=========================================="
msg "安装目录：${INSTALL_DIR}" "Install dir: ${INSTALL_DIR}"
msg "配置文件：${CONFIG_FILE}" "Config file: ${CONFIG_FILE}"
msg "访问地址：http://<你的服务器IP>:${FINAL_PORT}" "Web URL:     http://<YOUR_SERVER_IP>:${FINAL_PORT}"
if [[ "${WITH_AGENTS}" == "true" ]]; then
  msg "托管节点：已下载 ${SYNCED_AGENTS} / ${#ALL_AGENTS[@]} 个平台子节点二进制" \
      "Hosted agents: downloaded ${SYNCED_AGENTS} / ${#ALL_AGENTS[@]} platform binaries"
fi
if [[ -n "${SETUP_TOKEN}" ]]; then
  echo ""
  msg "首次初始化一次性口令（setup_token）：${SETUP_TOKEN}" \
      "First-run setup token (setup_token): ${SETUP_TOKEN}"
  msg "请在浏览器打开上方地址并填入该口令完成管理员初始化。" \
      "Open the Web URL above and enter this token to initialize the admin account."
fi
echo ""
msg "常用命令：" "Useful commands:"
echo "  systemctl status ${SERVICE_NAME}"
echo "  journalctl -u ${SERVICE_NAME} -f"
echo "  sudo pharos update"
echo "  curl -fsSL https://raw.githubusercontent.com/${GITHUB_REPO}/main/scripts/install.sh | sudo bash -s -- --uninstall"
