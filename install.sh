#!/bin/sh
set -eu

BINARY_PATH="/usr/local/bin/w7-agent"
CONFIG_DIR="/etc/w7-agent"
SERVICE_PATH="/etc/systemd/system/w7-agent.service"
SERVICE_USER="w7-agent"

if [ "${UNINSTALL:-0}" = "1" ]; then
  if command -v systemctl >/dev/null 2>&1; then
    systemctl disable --now w7-agent >/dev/null 2>&1 || true
    rm -f "$SERVICE_PATH"
    systemctl daemon-reload >/dev/null 2>&1 || true
  else
    rm -f "$SERVICE_PATH"
  fi
  rm -f "$BINARY_PATH"
  rm -rf "$CONFIG_DIR"
  if command -v userdel >/dev/null 2>&1; then
    userdel "$SERVICE_USER" >/dev/null 2>&1 || true
  fi
  echo "w7-agent uninstalled."
  exit 0
fi

if [ "$(id -u)" -ne 0 ]; then
  echo "Error: install.sh must be run as root (try sudo)." >&2
  exit 1
fi

if [ -z "${W7_SERVER:-}" ] || [ -z "${W7_TOKEN:-}" ]; then
  echo "Error: W7_SERVER and W7_TOKEN environment variables are required." >&2
  exit 1
fi

RAW_ARCH="$(uname -m)"
case "$RAW_ARCH" in
  x86_64|amd64)
    ARCH="amd64"
    ;;
  aarch64|arm64)
    ARCH="arm64"
    ;;
  *)
    echo "Error: unsupported architecture '$RAW_ARCH' (only amd64 and arm64 are supported)." >&2
    exit 1
    ;;
esac

DOWNLOAD_BASE="${W7_DOWNLOAD_BASE:-https://github.com/mayurbharude/w7-agent/releases/latest/download}"
DOWNLOAD_BASE="${DOWNLOAD_BASE%/}"
BIN_NAME="w7-agent-linux-${ARCH}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

echo "Downloading ${BIN_NAME}..."
curl -fsSL "${DOWNLOAD_BASE}/${BIN_NAME}" -o "${TMP_DIR}/${BIN_NAME}"
curl -fsSL "${DOWNLOAD_BASE}/checksums.txt" -o "${TMP_DIR}/checksums.txt"

EXPECTED_LINE="$(grep -E "[[:space:]]${BIN_NAME}\$" "${TMP_DIR}/checksums.txt" || true)"
if [ -z "$EXPECTED_LINE" ]; then
  echo "Error: checksum entry for ${BIN_NAME} not found in checksums.txt." >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  (cd "$TMP_DIR" && printf '%s\n' "$EXPECTED_LINE" | sha256sum -c -)
elif command -v shasum >/dev/null 2>&1; then
  (cd "$TMP_DIR" && printf '%s\n' "$EXPECTED_LINE" | shasum -a 256 -c -)
else
  echo "Error: neither sha256sum nor shasum is installed." >&2
  exit 1
fi

install -m 0755 "${TMP_DIR}/${BIN_NAME}" "$BINARY_PATH"

if ! id -u "$SERVICE_USER" >/dev/null 2>&1; then
  if command -v useradd >/dev/null 2>&1; then
    useradd --system --no-create-home --shell /usr/sbin/nologin "$SERVICE_USER"
  elif command -v adduser >/dev/null 2>&1; then
    adduser --system --no-create-home --disabled-password "$SERVICE_USER"
  else
    echo "Error: unable to create system user ${SERVICE_USER}." >&2
    exit 1
  fi
fi

"$BINARY_PATH" enroll --server "$W7_SERVER" --token "$W7_TOKEN" --config-dir "$CONFIG_DIR"

chown -R "${SERVICE_USER}:${SERVICE_USER}" "$CONFIG_DIR"
chmod 0700 "$CONFIG_DIR"
chmod 0600 "${CONFIG_DIR}/config.json"

cat <<EOF > "$SERVICE_PATH"
[Unit]
Description=W7 Infrastructure Tunnel Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
ExecStart=${BINARY_PATH} run --config-dir ${CONFIG_DIR}
Restart=always
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadOnlyPaths=${CONFIG_DIR}

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now w7-agent
echo "w7-agent installed and started."
