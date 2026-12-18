#!/usr/bin/env bash
set -euo pipefail

APT_BASE_URL="${GECKOO_APT_URL:-https://tushar-codespace.github.io/geckoo}"
KEYRING_PATH="/usr/share/keyrings/geckoo-archive-keyring.gpg"
LIST_PATH="/etc/apt/sources.list.d/geckoo.list"

if [ "$(id -u)" -ne 0 ]; then
  echo "Please run as root (e.g. curl -fsSL ${APT_BASE_URL}/install-apt.sh | sudo bash)" >&2
  exit 1
fi

command -v curl >/dev/null 2>&1 || { echo "curl is required" >&2; exit 1; }
command -v apt-get >/dev/null 2>&1 || { echo "apt-get is required (Debian/Ubuntu)" >&2; exit 1; }

echo "[geckoo-apt] Installing repository signing key to ${KEYRING_PATH}..."
mkdir -p /usr/share/keyrings /etc/apt/sources.list.d
curl -fsSL "${APT_BASE_URL}/geckoo-archive-keyring.gpg" -o "$KEYRING_PATH"
chmod 0644 "$KEYRING_PATH"

echo "[geckoo-apt] Configuring ${LIST_PATH}..."
echo "deb [signed-by=${KEYRING_PATH}] ${APT_BASE_URL} stable main" > "$LIST_PATH"

echo "[geckoo-apt] Updating apt cache and installing geckoo..."
apt-get update
apt-get install -y \
  -o Dpkg::Options::="--force-confdef" \
  -o Dpkg::Options::="--force-confold" \
  geckoo

echo ""
echo "[geckoo-apt] Installed successfully!"
echo "  Config : /etc/geckoo/config.yml"
echo "  Data   : /var/lib/geckoo/geckoo.db"
echo "  Service: systemctl status geckoo"
echo "  TUI    : geckoo"
echo "  Upgrade: sudo apt update && sudo apt upgrade"
