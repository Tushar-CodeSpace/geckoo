#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-0.2.0}"
VERSION="${VERSION#v}"
ARCH="${2:-amd64}"
OUT_DIR="${3:-${ROOT_DIR}/dist}"
COMMIT="${GITHUB_SHA:-$(git -C "$ROOT_DIR" rev-parse --short HEAD 2>/dev/null || echo dev)}"

case "$ARCH" in
  amd64|arm64) ;;
  *)
    echo "Unsupported architecture: $ARCH (use amd64 or arm64)" >&2
    exit 1
    ;;
esac

mkdir -p "$OUT_DIR"
STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "$STAGE_DIR"' EXIT

PKG_DIR="${STAGE_DIR}/geckoo_${VERSION}_${ARCH}"
mkdir -p \
  "${PKG_DIR}/DEBIAN" \
  "${PKG_DIR}/usr/bin" \
  "${PKG_DIR}/etc/geckoo" \
  "${PKG_DIR}/lib/systemd/system" \
  "${PKG_DIR}/var/lib/geckoo"

echo "[build-deb] Building linux/${ARCH} binary v${VERSION} (${COMMIT})..."
(
  cd "$ROOT_DIR"
  CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
    go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o "${PKG_DIR}/usr/bin/geckoo" ./cmd/geckoo
)
chmod 0755 "${PKG_DIR}/usr/bin/geckoo"

install -m 0644 "${ROOT_DIR}/packaging/etc/config.yml" "${PKG_DIR}/etc/geckoo/config.yml"
install -m 0644 "${ROOT_DIR}/packaging/systemd/geckoo.service" "${PKG_DIR}/lib/systemd/system/geckoo.service"
find "${PKG_DIR}" -type d -exec chmod 0755 {} +

cat > "${PKG_DIR}/DEBIAN/control" <<EOF
Package: geckoo
Version: ${VERSION}
Section: admin
Priority: optional
Architecture: ${ARCH}
Maintainer: Tushar-CodeSpace <tushar@users.noreply.github.com>
Homepage: https://github.com/Tushar-CodeSpace/geckoo
Description: Agentless real-time infrastructure monitor and hacker NOC TUI
 Geckoo monitors local and remote Linux/Unix hosts (SSH), HTTP/TLS endpoints,
 TCP ports, ICMP reachability, and SNMP devices without installing remote
 agents. Runs continuously in the background via systemd using
 /etc/geckoo/config.yml and lets you attach the interactive TUI at any time.
EOF

cat > "${PKG_DIR}/DEBIAN/conffiles" <<'EOF'
/etc/geckoo/config.yml
EOF

cat > "${PKG_DIR}/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e

mkdir -p /var/lib/geckoo /etc/geckoo
chmod 0755 /var/lib/geckoo /etc/geckoo

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload || true
  systemctl enable geckoo.service >/dev/null 2>&1 || true
  if systemctl is-active --quiet geckoo.service; then
    systemctl restart geckoo.service || true
  else
    systemctl start geckoo.service || true
  fi
fi

exit 0
EOF
chmod 0755 "${PKG_DIR}/DEBIAN/postinst"

cat > "${PKG_DIR}/DEBIAN/prerm" <<'EOF'
#!/bin/sh
set -e

case "$1" in
  remove|deconfigure)
    if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
      systemctl stop geckoo.service >/dev/null 2>&1 || true
      systemctl disable geckoo.service >/dev/null 2>&1 || true
    fi
    ;;
esac

exit 0
EOF
chmod 0755 "${PKG_DIR}/DEBIAN/prerm"

cat > "${PKG_DIR}/DEBIAN/postrm" <<'EOF'
#!/bin/sh
set -e

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload || true
fi

if [ "$1" = "purge" ]; then
  rm -rf /var/lib/geckoo /run/geckoo /etc/geckoo
fi

exit 0
EOF
chmod 0755 "${PKG_DIR}/DEBIAN/postrm"

DEB_PATH="${OUT_DIR}/geckoo_${VERSION}_${ARCH}.deb"
dpkg-deb --build --root-owner-group "$PKG_DIR" "$DEB_PATH" >/dev/null
echo "[build-deb] Created ${DEB_PATH}"
