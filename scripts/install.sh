#!/usr/bin/env bash
set -euo pipefail

# SambaDeck Non-Destructive Installer for Armbian / Debian Linux
# Usage: sudo ./install.sh [--no-start]

if [[ "${EUID}" -ne 0 ]]; then
    echo "ERROR: Please run as root (e.g. sudo $0)" >&2
    exit 1
fi

START_SERVICE=1
for arg in "$@"; do
    case "$arg" in
        --no-start) START_SERVICE=0 ;;
        *)
            echo "Unknown option: $arg" >&2
            exit 1
            ;;
    esac
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Locate binary (supports both extracted tarball layout and repo layout)
BIN_SRC=""
for candidate in \
    "${SCRIPT_DIR}/sambadeck" \
    "${SCRIPT_DIR}/sambadeck-arm64" \
    "${SCRIPT_DIR}/../bin/sambadeck-arm64" \
    "${SCRIPT_DIR}/../bin/sambadeck"; do
    if [[ -f "$candidate" ]]; then
        BIN_SRC="$candidate"
        break
    fi
done
[[ -n "$BIN_SRC" ]] || {
    echo "ERROR: sambadeck binary not found near ${SCRIPT_DIR}" >&2
    exit 1
}

# Locate script/config assets
find_asset() {
    local name="$1"
    for candidate in "${SCRIPT_DIR}/${name}" "${SCRIPT_DIR}/../scripts/${name}"; do
        if [[ -f "$candidate" ]]; then
            echo "$candidate"
            return 0
        fi
    done
    echo "ERROR: Required file '${name}' not found" >&2
    exit 1
}

CTL_SRC="$(find_asset "sambadeck-ctl.sh")"
SUDOERS_SRC="$(find_asset "sudoers-sambadeck")"
SERVICE_SRC="$(find_asset "sambadeck.service")"

echo "==> [1/6] Creating system user 'sambadeck' and data directory..."
if ! id -u sambadeck >/dev/null 2>&1; then
    useradd --system --no-create-home --shell /usr/sbin/nologin sambadeck
fi
install -d -m 0750 -o sambadeck -g sambadeck /var/lib/sambadeck

echo "==> [2/6] Installing binaries to /usr/local/bin/..."
install -m 0755 "$BIN_SRC" /usr/local/bin/sambadeck

tmp_ctl="$(mktemp)"
tr -d '\r' < "$CTL_SRC" > "$tmp_ctl"
install -m 0755 "$tmp_ctl" /usr/local/bin/sambadeck-ctl
rm -f "$tmp_ctl"

echo "==> [3/6] Installing sudoers rule (/etc/sudoers.d/sambadeck)..."
tmp_sudoers="$(mktemp)"
tr -d '\r' < "$SUDOERS_SRC" > "$tmp_sudoers"
install -m 0440 "$tmp_sudoers" /etc/sudoers.d/sambadeck
rm -f "$tmp_sudoers"
if command -v visudo >/dev/null 2>&1; then
    visudo -cf /etc/sudoers.d/sambadeck
fi

echo "==> [4/6] Installing systemd service (/etc/systemd/system/sambadeck.service)..."
tmp_service="$(mktemp)"
tr -d '\r' < "$SERVICE_SRC" > "$tmp_service"
install -m 0644 "$tmp_service" /etc/systemd/system/sambadeck.service
rm -f "$tmp_service"
systemctl daemon-reload

echo "==> [5/6] Running system doctor & non-destructive discovery..."
/usr/local/bin/sambadeck doctor || true
sudo -u sambadeck /usr/local/bin/sambadeck import

if [[ "$START_SERVICE" -eq 1 ]]; then
    echo "==> [6/6] Enabling and starting sambadeck.service..."
    systemctl enable --now sambadeck.service
    systemctl restart sambadeck.service
else
    echo "==> [6/6] Skipping service start (--no-start)."
fi

echo ""
echo "SambaDeck installation complete!"
echo "If you haven't set an admin password yet, run:"
echo "  sudo -u sambadeck sambadeck admin-reset --username admin"
echo "Check service status:"
echo "  systemctl status sambadeck"
