#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEB_DIR="${1:-${ROOT_DIR}/dist}"
REPO_DIR="${2:-${ROOT_DIR}/apt-repo}"

mkdir -p "${REPO_DIR}/pool/main/g/geckoo"
cp -f "${DEB_DIR}"/*.deb "${REPO_DIR}/pool/main/g/geckoo/"

for arch in amd64 arm64; do
  BIN_DIR="${REPO_DIR}/dists/stable/main/binary-${arch}"
  mkdir -p "$BIN_DIR"
  (
    cd "$REPO_DIR"
    dpkg-scanpackages --multiversion --arch "$arch" pool /dev/null > "dists/stable/main/binary-${arch}/Packages"
  )
  gzip -k -f -n "${BIN_DIR}/Packages"
done

python3 "${ROOT_DIR}/scripts/gen-release.py" "${REPO_DIR}/dists/stable"

GPG_ARGS=()
if [ -n "${APT_GPG_KEY_ID:-}" ]; then
  if [ -n "${APT_GPG_PASSPHRASE:-}" ]; then
    GPG_ARGS+=(--batch --yes --pinentry-mode loopback --passphrase "$APT_GPG_PASSPHRASE")
  else
    GPG_ARGS+=(--batch --yes)
  fi
  rm -f "${REPO_DIR}/dists/stable/Release.gpg" "${REPO_DIR}/dists/stable/InRelease"
  gpg "${GPG_ARGS[@]}" --digest-algo SHA256 -abs -u "$APT_GPG_KEY_ID" \
    -o "${REPO_DIR}/dists/stable/Release.gpg" "${REPO_DIR}/dists/stable/Release"
  gpg "${GPG_ARGS[@]}" --digest-algo SHA256 --clearsign -u "$APT_GPG_KEY_ID" \
    -o "${REPO_DIR}/dists/stable/InRelease" "${REPO_DIR}/dists/stable/Release"
fi

if [ -f "${ROOT_DIR}/packaging/apt/geckoo-archive-keyring.gpg" ]; then
  cp -f "${ROOT_DIR}/packaging/apt/geckoo-archive-keyring.gpg" "${REPO_DIR}/geckoo-archive-keyring.gpg"
fi
if [ -f "${ROOT_DIR}/packaging/apt/geckoo-archive-keyring.asc" ]; then
  cp -f "${ROOT_DIR}/packaging/apt/geckoo-archive-keyring.asc" "${REPO_DIR}/geckoo-archive-keyring.asc"
fi
cp -f "${ROOT_DIR}/scripts/install-apt.sh" "${REPO_DIR}/install-apt.sh"
chmod 0644 "${REPO_DIR}/install-apt.sh"

cat > "${REPO_DIR}/index.html" <<'HTML'
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Geckoo APT Repository</title>
  <style>
    body { font-family: monospace; background: #000; color: #34d399; max-width: 760px; margin: 40px auto; padding: 0 20px; line-height: 1.6; }
    pre { background: #06110b; border: 1px solid #0f3d28; padding: 14px; overflow-x: auto; color: #d1fae5; }
    a { color: #4ade80; }
  </style>
</head>
<body>
  <h1>geckoo APT Repository</h1>
  <p>Agentless real-time system &amp; network monitor for Debian / Ubuntu.</p>
  <h2>Install via apt</h2>
  <pre>curl -fsSL https://tushar-codespace.github.io/geckoo/install-apt.sh | sudo bash</pre>
  <h2>Manual APT setup</h2>
  <pre>curl -fsSL https://tushar-codespace.github.io/geckoo/geckoo-archive-keyring.gpg | sudo tee /usr/share/keyrings/geckoo-archive-keyring.gpg &gt;/dev/null
echo "deb [signed-by=/usr/share/keyrings/geckoo-archive-keyring.gpg] https://tushar-codespace.github.io/geckoo stable main" | sudo tee /etc/apt/sources.list.d/geckoo.list
sudo apt update &amp;&amp; sudo apt install -y geckoo</pre>
  <h2>Upgrade later</h2>
  <pre>sudo apt update &amp;&amp; sudo apt upgrade</pre>
</body>
</html>
HTML

echo "[build-apt-repo] Built APT repository at ${REPO_DIR}"
