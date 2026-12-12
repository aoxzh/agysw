#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-0.2.2}"
ARCH="${2:-amd64}"
OUT_DIR="${3:-release-assets}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

mkdir -p "$OUT_DIR"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "[1/3] Building Go CLI (linux/$ARCH)..."
CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o "$WORK/agysw" ./cmd/agysw

echo "[2/3] Building native Linux GTK3 + AppIndicator3 tray (agysw-tray)..."
gcc -O2 -Wall -Wextra gui/linux/agysw-tray.c -o "$WORK/agysw-tray" $(pkg-config --cflags --libs gtk+-3.0 ayatana-appindicator3-0.1)

echo "[3/3] Packaging .tar.gz and .deb..."
STAGE="$WORK/tar"
mkdir -p "$STAGE"
cp "$WORK/agysw" "$WORK/agysw-tray" assets/icon.png README.md README.zh-CN.md LICENSE "$STAGE/"
tar -czf "$OUT_DIR/agysw-${VERSION}-linux-${ARCH}.tar.gz" -C "$STAGE" .

DEB_ROOT="$WORK/deb"
mkdir -p "$DEB_ROOT/DEBIAN" "$DEB_ROOT/usr/bin" "$DEB_ROOT/usr/share/applications" "$DEB_ROOT/usr/share/icons/hicolor/256x256/apps"
install -m 755 "$WORK/agysw" "$DEB_ROOT/usr/bin/agysw"
install -m 755 "$WORK/agysw-tray" "$DEB_ROOT/usr/bin/agysw-tray"
install -m 644 assets/icon.png "$DEB_ROOT/usr/share/icons/hicolor/256x256/apps/agysw.png"

cat > "$DEB_ROOT/usr/share/applications/agysw.desktop" <<'EOF'
[Desktop Entry]
Name=agysw (Antigravity Switcher)
Comment=Offline account switcher for Google Antigravity CLI & Desktop
Exec=/usr/bin/agysw-tray
Icon=agysw
Terminal=false
Type=Application
Categories=Development;Utility;
EOF

cat > "$DEB_ROOT/DEBIAN/control" <<EOF
Package: agysw
Version: ${VERSION}
Section: utils
Priority: optional
Architecture: ${ARCH}
Depends: libgtk-3-0, libayatana-appindicator3-1
Recommends: libsecret-tools
Maintainer: aoxzh <aoxzh@users.noreply.github.com>
Homepage: https://github.com/aoxzh/agysw
Description: Offline account switcher for Google Antigravity (CLI & Desktop)
 Native GTK3 system tray and CLI account switcher for Google Antigravity.
 Zero proxy, zero OAuth extraction, offline credential storage.
EOF

dpkg-deb --build --root-owner-group "$DEB_ROOT" "$OUT_DIR/agysw-${VERSION}-linux-${ARCH}.deb"
echo "Built: $OUT_DIR/agysw-${VERSION}-linux-${ARCH}.tar.gz & .deb"
