#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="/opt/pharos-agent"
SERVICE_NAME="pharos-agent"
SERVICE_FILE="/etc/systemd/system/${SERVICE_NAME}.service"
GITHUB_REPO="xiaoxura/pharos"

HOST=""
PORT="28080"
TLS="false"
AGENT_ID=""
AGENT_TOKEN=""
INTERVAL="2"
AUTO_UPDATE=""
SOURCE=""
MIRROR=""
UNINSTALL="false"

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

usage() {
  cat <<EOF
Pharos Agent Installer

Usage:
  Install / Update:
    sudo bash install-agent.sh --host <HOST> --port <PORT> [--tls] --id <ID> --token <TOKEN> [--interval 2] [--source auto|controller|github] [--mirror <URL|auto|none>] [--auto-update|--no-auto-update]

  Uninstall:
    sudo bash install-agent.sh --uninstall
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --host)           HOST="${2:-}"; shift 2 ;;
    --port)           PORT="${2:-}"; shift 2 ;;
    --tls)            TLS="true"; shift ;;
    --id)             AGENT_ID="${2:-}"; shift 2 ;;
    --token)          AGENT_TOKEN="${2:-}"; shift 2 ;;
    --interval)       INTERVAL="${2:-2}"; shift 2 ;;
    --source)         SOURCE="${2:-}"; shift 2 ;;
    --mirror)         MIRROR="${2:-}"; shift 2 ;;
    --auto-update)    AUTO_UPDATE="true"; shift ;;
    --no-auto-update) AUTO_UPDATE="false"; shift ;;
    --github-repo)    GITHUB_REPO="${2:-xiaoxura/pharos}"; shift 2 ;;
    --uninstall)      UNINSTALL="true"; shift ;;
    -h|--help)        usage; exit 0 ;;
    *)                echo "Unknown option: $1" >&2; usage; exit 1 ;;
  esac
done

if [[ "${EUID}" -ne 0 ]]; then
  echo "Error: please run as root (use sudo)." >&2
  exit 1
fi

if [[ "${UNINSTALL}" == "true" ]]; then
  echo "Uninstalling ${SERVICE_NAME}..."
  if command -v systemctl >/dev/null 2>&1; then
    systemctl stop "${SERVICE_NAME}" 2>/dev/null || true
    systemctl disable "${SERVICE_NAME}" 2>/dev/null || true
  fi
  rm -f "${SERVICE_FILE}"
  if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload || true
  fi
  rm -rf "${INSTALL_DIR}"
  if [[ -L "/usr/local/bin/pharos-agent" && "$(readlink -f /usr/local/bin/pharos-agent 2>/dev/null || true)" == "${INSTALL_DIR}/pharos-agent" ]]; then
    rm -f "/usr/local/bin/pharos-agent"
  fi
  echo "Pharos Agent uninstalled."
  exit 0
fi

if [[ -z "${HOST}" || -z "${AGENT_ID}" || -z "${AGENT_TOKEN}" ]]; then
  echo "Error: --host, --id and --token are required." >&2
  usage
  exit 1
fi

# Strictly validate inputs to prevent YAML / shell / unit injection.
HOST_RAW="${HOST}"
if [[ "${HOST_RAW}" == \[*\] ]]; then
  HOST_RAW="${HOST_RAW#\[}"
  HOST_RAW="${HOST_RAW%\]}"
fi
if [[ -z "${HOST_RAW}" || ! "${HOST_RAW}" =~ ^[A-Za-z0-9._:-]+$ ]]; then
  echo "Error: invalid --host value." >&2
  exit 1
fi
HOST="${HOST_RAW}"
if [[ ! "${PORT}" =~ ^[0-9]+$ ]] || (( PORT < 1 || PORT > 65535 )); then
  echo "Error: --port must be a number between 1 and 65535." >&2
  exit 1
fi
if [[ ! "${INTERVAL}" =~ ^[0-9]+$ ]] || (( INTERVAL < 1 || INTERVAL > 300 )); then
  echo "Error: --interval must be a number between 1 and 300." >&2
  exit 1
fi
if [[ ! "${AGENT_ID}" =~ ^[A-Za-z0-9_-]{4,64}$ ]]; then
  echo "Error: invalid --id format." >&2
  exit 1
fi
if [[ ! "${AGENT_TOKEN}" =~ ^[A-Za-z0-9_-]{16,128}$ ]]; then
  echo "Error: invalid --token format." >&2
  exit 1
fi
if [[ ! "${GITHUB_REPO}" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]]; then
  echo "Error: invalid --github-repo value." >&2
  exit 1
fi
if [[ -n "${SOURCE}" && "${SOURCE}" != "auto" && "${SOURCE}" != "controller" && "${SOURCE}" != "github" ]]; then
  echo "Error: --source must be one of: auto, controller, github." >&2
  exit 1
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
        echo "Error: --mirror must be a valid https:// prefix URL, auto, or none." >&2
        exit 1
      fi
      MIRROR="${MIRROR%/}/"
      ;;
  esac
fi

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
if [[ "${OS}" != "linux" ]]; then
  echo "Error: this systemd installer only supports Linux (detected: ${OS})." >&2
  exit 1
fi

RAW_ARCH="$(uname -m)"
case "${RAW_ARCH}" in
  x86_64|amd64)  ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "Error: unsupported architecture: ${RAW_ARCH}" >&2
    exit 1
    ;;
esac

# Prompt user for download source unless explicitly passed via --source.
if [[ -z "${SOURCE}" ]]; then
  if [[ -r /dev/tty && -w /dev/tty ]]; then
    echo "" >/dev/tty
    echo "请选择 Agent 二进制下载源：" >/dev/tty
    echo "  1) 自动（优先主控，缺失时回退 GitHub）[默认]" >/dev/tty
    echo "  2) 仅从主控下载（适合国内节点）" >/dev/tty
    echo "  3) 从 GitHub Releases 下载（适合海外节点）" >/dev/tty
    read -r -p "请输入选项 [1/2/3]: " SRC_REPLY </dev/tty || SRC_REPLY=""
    case "${SRC_REPLY}" in
      2) SOURCE="controller" ;;
      3) SOURCE="github" ;;
      *) SOURCE="auto" ;;
    esac
  else
    SOURCE="auto"
  fi
fi

# Prompt user for auto-update preference unless explicitly passed via flag.
if [[ -z "${AUTO_UPDATE}" ]]; then
  if [[ -r /dev/tty && -w /dev/tty ]]; then
    echo "" >/dev/tty
    echo "提示：开启自动更新后，Agent 将每 6 小时自动检查主控或 GitHub Releases 新版本并无缝热更新。" >/dev/tty
    read -r -p "是否开启 Pharos Agent 自动更新？[y/N]: " REPLY </dev/tty || REPLY=""
    case "${REPLY}" in
      [yY]|[yY][eE][sS]) AUTO_UPDATE="true" ;;
      *) AUTO_UPDATE="false" ;;
    esac
  else
    AUTO_UPDATE="false"
    echo "Non-interactive terminal detected; auto-update defaults to disabled (pass --auto-update to enable)."
  fi
fi

SCHEME="http"
if [[ "${TLS}" == "true" ]]; then
  SCHEME="https"
elif [[ "${HOST}" != "localhost" && "${HOST}" != "127.0.0.1" && "${HOST}" != "::1" ]]; then
  echo "Warning: --tls is not enabled; downloading from controller over plain HTTP. Prefer --tls (HTTPS) in production." >&2
fi

URL_HOST="${HOST}"
if [[ "${URL_HOST}" == *:* ]]; then
  URL_HOST="[${URL_HOST}]"
fi

BIN_NAME="pharos-agent-linux-${ARCH}"
LATEST_URL="${SCHEME}://${URL_HOST}:${PORT}/api/agent/latest?os=linux&arch=${ARCH}"
PRIMARY_URL="${SCHEME}://${URL_HOST}:${PORT}/downloads/${BIN_NAME}"
FALLBACK_URL="https://github.com/${GITHUB_REPO}/releases/latest/download/${BIN_NAME}"
FALLBACK_CHECKSUMS_URL="https://github.com/${GITHUB_REPO}/releases/latest/download/checksums.txt"

download_file() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --connect-timeout 10 --max-time 120 -o "${dest}" "${url}"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "${dest}" --timeout=15 "${url}"
  else
    echo "Error: neither curl nor wget is installed." >&2
    exit 1
  fi
}

sha256_file() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "${file}" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "${file}" | awk '{print tolower($1)}'
  else
    echo "Error: neither sha256sum nor shasum is installed; cannot verify binary integrity." >&2
    return 1
  fi
}

verify_sha256() {
  local file="$1"
  local expected
  expected="$(printf '%s' "$2" | tr '[:upper:]' '[:lower:]')"
  if [[ ! "${expected}" =~ ^[0-9a-f]{64}$ ]]; then
    echo "Error: missing or invalid expected SHA-256 checksum." >&2
    return 1
  fi
  local actual
  actual="$(sha256_file "${file}")" || return 1
  if [[ "${actual}" != "${expected}" ]]; then
    echo "Error: SHA-256 mismatch (expected ${expected}, got ${actual})." >&2
    return 1
  fi
  return 0
}

is_elf_binary() {
  local file="$1"
  [[ -s "${file}" ]] || return 1
  local magic
  magic="$(head -c 4 "${file}" | od -An -tx1 | tr -d ' \n')"
  [[ "${magic}" == "7f454c46" ]]
}

TMP_BIN="$(mktemp /tmp/pharos-agent.XXXXXX)"
TMP_META="$(mktemp /tmp/pharos-agent-meta.XXXXXX)"
trap 'rm -f "${TMP_BIN}" "${TMP_META}"' EXIT

echo "Downloading ${BIN_NAME} (source: ${SOURCE})..."
DOWNLOADED="false"

if [[ "${SOURCE}" == "auto" || "${SOURCE}" == "controller" ]]; then
  if download_file "${LATEST_URL}" "${TMP_META}" 2>/dev/null; then
    CTRL_SHA="$(grep -Eo '"sha256"[[:space:]]*:[[:space:]]*"[0-9a-fA-F]{64}"' "${TMP_META}" | head -n 1 | sed -E 's/.*"([0-9a-fA-F]{64})".*/\1/' || true)"
    if [[ -n "${CTRL_SHA}" ]] && download_file "${PRIMARY_URL}" "${TMP_BIN}" 2>/dev/null && is_elf_binary "${TMP_BIN}" && verify_sha256 "${TMP_BIN}" "${CTRL_SHA}"; then
      echo "Downloaded and verified from controller (${PRIMARY_URL})."
      DOWNLOADED="true"
    fi
  fi
fi

if [[ "${DOWNLOADED}" != "true" && ( "${SOURCE}" == "auto" || "${SOURCE}" == "github" ) ]]; then
  if [[ "${SOURCE}" == "auto" ]]; then
    echo "Controller download unavailable or unverified, falling back to GitHub Releases..."
  fi
  MIRROR_CANDIDATES=()
  if [[ "${MIRROR}" == "none" ]]; then
    MIRROR_CANDIDATES=("")
  elif [[ -n "${MIRROR}" && "${MIRROR}" != "auto" ]]; then
    MIRROR_CANDIDATES=("${MIRROR}")
  else
    MIRROR_CANDIDATES=("" "${DEFAULT_MIRRORS[@]}")
  fi

  for prefix in "${MIRROR_CANDIDATES[@]}"; do
    rm -f "${TMP_META}" "${TMP_BIN}"
    if download_file "${prefix}${FALLBACK_CHECKSUMS_URL}" "${TMP_META}" 2>/dev/null; then
      GH_SHA="$(awk -v name="${BIN_NAME}" '$2 == name || $2 == ("*" name) {print tolower($1); exit}' "${TMP_META}")"
      if [[ -n "${GH_SHA}" ]] && download_file "${prefix}${FALLBACK_URL}" "${TMP_BIN}" 2>/dev/null && is_elf_binary "${TMP_BIN}" && verify_sha256 "${TMP_BIN}" "${GH_SHA}"; then
        if [[ -n "${prefix}" ]]; then
          echo "Downloaded and verified from GitHub Releases (via ${prefix})."
        else
          echo "Downloaded and verified from GitHub Releases."
        fi
        DOWNLOADED="true"
        break
      fi
    fi
  done
fi

if [[ "${DOWNLOADED}" != "true" ]]; then
  echo "Error: failed to download and verify ${BIN_NAME} binary (source=${SOURCE})." >&2
  if [[ "${SOURCE}" == "controller" ]]; then
    echo "Tip: upload ${BIN_NAME} to the controller's pharos-data/agents/ folder (via Settings -> Maintenance), or retry with --source github." >&2
  else
    echo "Tip: upload ${BIN_NAME} to the controller's pharos-data/agents/ folder or publish a GitHub Release with checksums.txt." >&2
  fi
  exit 1
fi

mkdir -p "${INSTALL_DIR}"

if command -v systemctl >/dev/null 2>&1; then
  systemctl stop "${SERVICE_NAME}" 2>/dev/null || true
fi

if [[ -f "${INSTALL_DIR}/pharos-agent" ]]; then
  cp -f "${INSTALL_DIR}/pharos-agent" "${INSTALL_DIR}/pharos-agent.bak"
fi
install -m 0755 "${TMP_BIN}" "${INSTALL_DIR}/pharos-agent"
mkdir -p /usr/local/bin
ln -sf "${INSTALL_DIR}/pharos-agent" /usr/local/bin/pharos-agent

cat > "${INSTALL_DIR}/config.yml" <<EOF
server:
  host: "${HOST}"
  port: ${PORT}
  tls: ${TLS}

agent:
  id: "${AGENT_ID}"
  token: "${AGENT_TOKEN}"
  auto_update: ${AUTO_UPDATE}
  update_source: "${SOURCE}"
EOF
if [[ -n "${MIRROR}" && "${MIRROR}" != "auto" && "${MIRROR}" != "none" ]]; then
  printf '  update_mirror: "%s"\n' "${MIRROR}" >> "${INSTALL_DIR}/config.yml"
fi
cat >> "${INSTALL_DIR}/config.yml" <<EOF

report:
  interval_sec: ${INTERVAL}
EOF
chmod 0600 "${INSTALL_DIR}/config.yml"

if ! command -v systemctl >/dev/null 2>&1; then
  echo "Warning: systemd not found. Binary and config installed to ${INSTALL_DIR}."
  echo "Start manually with: ${INSTALL_DIR}/pharos-agent"
  exit 0
fi

cat > "${SERVICE_FILE}" <<EOF
[Unit]
Description=Pharos Monitoring Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${INSTALL_DIR}
ExecStart=${INSTALL_DIR}/pharos-agent
Restart=always
RestartSec=5
LimitNOFILE=65535
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now "${SERVICE_NAME}"

echo ""
echo "Pharos Agent installed and started!"
echo "  Binary:      ${INSTALL_DIR}/pharos-agent"
echo "  Config:      ${INSTALL_DIR}/config.yml"
echo "  Auto-Update: ${AUTO_UPDATE} (source: ${SOURCE})"
echo "  Service:     ${SERVICE_NAME}.service"
echo "  Manual Upd:  sudo pharos-agent update --source github|controller"
echo "  Logs:        journalctl -u ${SERVICE_NAME} -f"
