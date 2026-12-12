#!/usr/bin/env bash
set -euo pipefail

REPO="aoxzh/agysw"
INSTALL_DIR="${AGYSW_INSTALL_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$OS" in
  darwin) OS="darwin" ;;
  linux)  OS="linux" ;;
  *) echo "Unsupported OS: $OS" >&2; exit 1 ;;
esac
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

API_URL="https://api.github.com/repos/${REPO}/releases/latest"
ASSET_URL="$(curl -fsSL "$API_URL" | grep -Eo "https://github.com/${REPO}/releases/download/[^\"]+${OS}-${ARCH}\.tar\.gz" | head -n 1)"
if [ -z "$ASSET_URL" ]; then
  echo "Could not find release asset for ${OS}/${ARCH}" >&2
  exit 1
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading ${ASSET_URL}..."
curl -fsSL "$ASSET_URL" -o "${TMP_DIR}/agysw.tar.gz"
tar -xzf "${TMP_DIR}/agysw.tar.gz" -C "$TMP_DIR"

mkdir -p "$INSTALL_DIR"
install -m 755 "${TMP_DIR}/agysw" "${INSTALL_DIR}/agysw"
echo "Installed agysw to ${INSTALL_DIR}/agysw"

if [ -f "${TMP_DIR}/agysw-tray" ]; then
  install -m 755 "${TMP_DIR}/agysw-tray" "${INSTALL_DIR}/agysw-tray"
  echo "Installed agysw-tray to ${INSTALL_DIR}/agysw-tray"
fi
if [ -f "${TMP_DIR}/icon.png" ]; then
  install -m 644 "${TMP_DIR}/icon.png" "${INSTALL_DIR}/icon.png"
fi

if ! command -v agysw >/dev/null 2>&1; then
  echo "Add ${INSTALL_DIR} to your PATH to run 'agysw' from anywhere."
fi
