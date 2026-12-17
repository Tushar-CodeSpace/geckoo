#!/usr/bin/env bash
set -euo pipefail

REPO="github.com/Tushar-CodeSpace/geckoo"
VERSION="${VERSION:-latest}"

if command -v go >/dev/null 2>&1; then
  echo "Installing geckoo (${VERSION}) via go install..."
  CGO_ENABLED=0 go install "${REPO}/cmd/geckoo@${VERSION}"
  GOBIN_DIR="$(go env GOBIN)"
  if [ -z "${GOBIN_DIR}" ]; then
    GOBIN_DIR="$(go env GOPATH)/bin"
  fi
  echo "Installed: ${GOBIN_DIR}/geckoo"
  echo "Ensure ${GOBIN_DIR} is on your PATH, then run: geckoo"
  exit 0
fi

if ! command -v git >/dev/null 2>&1; then
  echo "Error: Go (1.23+) or git is required to install geckoo." >&2
  exit 1
fi

echo "Go toolchain not found. Install Go from https://go.dev/dl/ and run:" >&2
echo "  go install ${REPO}/cmd/geckoo@latest" >&2
exit 1
