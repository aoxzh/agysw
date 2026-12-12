#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-0.2.2}"
OUT_DIR="${2:-release-assets}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

mkdir -p "$OUT_DIR"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "[1/5] Building universal Go CLI (arm64 + amd64)..."
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o "$WORK/cli-arm64" ./cmd/agysw
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o "$WORK/cli-amd64" ./cmd/agysw
lipo -create -output "$WORK/agysw-cli" "$WORK/cli-arm64" "$WORK/cli-amd64"

echo "[2/5] Building universal macOS Swift Menu Bar binary (arm64 + x86_64)..."
swiftc -O -target arm64-apple-macosx13.0 gui/macos/main.swift -o "$WORK/gui-arm64"
swiftc -O -target x86_64-apple-macosx13.0 gui/macos/main.swift -o "$WORK/gui-x86_64"
lipo -create -output "$WORK/agysw-tray" "$WORK/gui-arm64" "$WORK/gui-x86_64"

echo "[3/5] Generating macOS AppIcon.icns from assets/icon.png..."
ICONSET="$WORK/AppIcon.iconset"
mkdir -p "$ICONSET"
for sz in 16 32 128 256 512; do
  sips -z "$sz" "$sz" assets/icon.png --out "$ICONSET/icon_${sz}x${sz}.png" >/dev/null
  sz2=$((sz * 2))
  if [ "$sz2" -le 512 ]; then
    sips -z "$sz2" "$sz2" assets/icon.png --out "$ICONSET/icon_${sz}x${sz}@2x.png" >/dev/null
  else
    cp assets/icon.png "$ICONSET/icon_${sz}x${sz}@2x.png"
  fi
done
iconutil -c icns "$ICONSET" -o "$WORK/AppIcon.icns"

echo "[4/5] Assembling Agysw.app bundle (distinct case-insensitive names: agysw-tray + agysw)..."
APP="$WORK/Agysw.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$WORK/agysw-tray" "$APP/Contents/MacOS/agysw-tray"
cp "$WORK/agysw-cli" "$APP/Contents/MacOS/agysw"
cp "$WORK/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"
cp assets/icon.png "$APP/Contents/Resources/icon.png"
chmod +x "$APP/Contents/MacOS/agysw-tray" "$APP/Contents/MacOS/agysw"

# Guard against APFS case-insensitive filename collisions forever:
CLI_HASH="$(shasum -a 256 "$APP/Contents/MacOS/agysw" | awk '{print $1}')"
GUI_HASH="$(shasum -a 256 "$APP/Contents/MacOS/agysw-tray" | awk '{print $1}')"
if [ "$CLI_HASH" = "$GUI_HASH" ]; then
  echo "ERROR: bundled CLI and GUI binaries have identical hashes!" >&2
  exit 1
fi
CLI_VER="$("$APP/Contents/MacOS/agysw" --version)"
echo "Verified bundled CLI: $CLI_VER"
echo "$CLI_VER" | grep -q '^agysw '

cat > "$APP/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Agysw</string>
  <key>CFBundleDisplayName</key><string>Agysw</string>
  <key>CFBundleIdentifier</key><string>io.github.aoxzh.agysw</string>
  <key>CFBundleExecutable</key><string>agysw-tray</string>
  <key>CFBundleVersion</key><string>${VERSION}</string>
  <key>CFBundleShortVersionString</key><string>${VERSION}</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
EOF

codesign --force --deep --sign - "$APP"

echo "[5/5] Packaging ZIP and DMG..."
ZIP_OUT="$OUT_DIR/Agysw-${VERSION}-macos-universal.zip"
DMG_OUT="$OUT_DIR/Agysw-${VERSION}-macos-universal.dmg"
ditto -c -k --keepParent "$APP" "$ZIP_OUT"

DMG_STAGE="$WORK/dmg"
mkdir -p "$DMG_STAGE"
cp -R "$APP" "$DMG_STAGE/Agysw.app"
ln -s /Applications "$DMG_STAGE/Applications"
hdiutil create -volname "Agysw" -srcfolder "$DMG_STAGE" -ov -format UDZO "$DMG_OUT"

echo "Built: $ZIP_OUT & $DMG_OUT"
