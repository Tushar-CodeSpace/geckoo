#!/usr/bin/env bash
set -euo pipefail

VERSION="${VERSION:-0.1.0}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo dev)}"
OUT_DIR="dist"

TARGETS=(
  "linux/amd64"
  "linux/arm64"
  "darwin/amd64"
  "darwin/arm64"
)

rm -rf "${OUT_DIR}"
mkdir -p "${OUT_DIR}"

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  ARCHIVE_NAME="geckoo_${VERSION}_${GOOS}_${GOARCH}"
  STAGE_DIR="${OUT_DIR}/${ARCHIVE_NAME}"
  mkdir -p "${STAGE_DIR}"

  echo "Building ${GOOS}/${GOARCH}..."
  CGO_ENABLED=0 GOOS="${GOOS}" GOARCH="${GOARCH}" go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o "${STAGE_DIR}/geckoo" ./cmd/geckoo

  cp README.md LICENSE config.example.yml "${STAGE_DIR}/"
  tar -C "${OUT_DIR}" -czf "${OUT_DIR}/${ARCHIVE_NAME}.tar.gz" "${ARCHIVE_NAME}"
  rm -rf "${STAGE_DIR}"
done

(
  cd "${OUT_DIR}"
  sha256sum *.tar.gz > checksums.txt
)

echo "Release artifacts written to ${OUT_DIR}/"
