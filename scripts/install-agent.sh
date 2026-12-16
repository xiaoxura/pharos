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
UNINSTALL="false"

usage() {
  cat <<EOF
Pharos Agent Installer

Usage:
  Install / Update:
    sudo bash install-agent.sh --host <HOST> --port <PORT> [--tls] --id <ID> --token <TOKEN> [--interval 2]

  Uninstall:
    sudo bash install-agent.sh --uninstall
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --host)        HOST="${2:-}"; shift 2 ;;
    --port)        PORT="${2:-}"; shift 2 ;;
    --tls)         TLS="true"; shift ;;
    --id)          AGENT_ID="${2:-}"; shift 2 ;;
    --token)       AGENT_TOKEN="${2:-}"; shift 2 ;;
    --interval)    INTERVAL="${2:-2}"; shift 2 ;;
    --github-repo) GITHUB_REPO="${2:-xiaoxura/pharos}"; shift 2 ;;
    --uninstall)   UNINSTALL="true"; shift ;;
    -h|--help)     usage; exit 0 ;;
    *)             echo "Unknown option: $1" >&2; usage; exit 1 ;;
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
  echo "Pharos Agent uninstalled."
  exit 0
fi

if [[ -z "${HOST}" || -z "${AGENT_ID}" || -z "${AGENT_TOKEN}" ]]; then
  echo "Error: --host, --id and --token are required." >&2
  usage
  exit 1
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

SCHEME="http"
if [[ "${TLS}" == "true" ]]; then
  SCHEME="https"
fi

BIN_NAME="pharos-agent-linux-${ARCH}"
PRIMARY_URL="${SCHEME}://${HOST}:${PORT}/downloads/${BIN_NAME}"
FALLBACK_URL="https://github.com/${GITHUB_REPO}/releases/latest/download/${BIN_NAME}"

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

is_elf_binary() {
  local file="$1"
  [[ -s "${file}" ]] || return 1
  local magic
  magic="$(head -c 4 "${file}" | od -An -tx1 | tr -d ' \n')"
  [[ "${magic}" == "7f454c46" ]]
}

TMP_BIN="$(mktemp /tmp/pharos-agent.XXXXXX)"
trap 'rm -f "${TMP_BIN}"' EXIT

echo "Downloading ${BIN_NAME}..."
DOWNLOADED="false"

if download_file "${PRIMARY_URL}" "${TMP_BIN}" 2>/dev/null && is_elf_binary "${TMP_BIN}"; then
  echo "Downloaded from controller (${PRIMARY_URL})."
  DOWNLOADED="true"
else
  echo "Controller download unavailable, falling back to GitHub Releases..."
  if download_file "${FALLBACK_URL}" "${TMP_BIN}" && is_elf_binary "${TMP_BIN}"; then
    echo "Downloaded from GitHub Releases."
    DOWNLOADED="true"
  fi
fi

if [[ "${DOWNLOADED}" != "true" ]]; then
  echo "Error: failed to download a valid ${BIN_NAME} binary." >&2
  echo "Tip: place ${BIN_NAME} in the controller's pharos-data/agents/ folder or publish a GitHub Release." >&2
  exit 1
fi

mkdir -p "${INSTALL_DIR}"

if command -v systemctl >/dev/null 2>&1; then
  systemctl stop "${SERVICE_NAME}" 2>/dev/null || true
fi

install -m 0755 "${TMP_BIN}" "${INSTALL_DIR}/pharos-agent"

cat > "${INSTALL_DIR}/config.yml" <<EOF
server:
  host: ${HOST}
  port: ${PORT}
  tls: ${TLS}

agent:
  id: "${AGENT_ID}"
  token: "${AGENT_TOKEN}"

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

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now "${SERVICE_NAME}"

echo ""
echo "Pharos Agent installed and started!"
echo "  Binary:  ${INSTALL_DIR}/pharos-agent"
echo "  Config:  ${INSTALL_DIR}/config.yml"
echo "  Service: ${SERVICE_NAME}.service"
echo "  Logs:    journalctl -u ${SERVICE_NAME} -f"
