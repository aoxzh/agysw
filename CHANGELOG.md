# Changelog

All notable changes to `agysw` are documented in this file.

## [v0.1.0] - 2026-12-12

### Added
- **Cross-platform CLI (`agysw`)** for Windows (`amd64`/`arm64`), macOS (`arm64`/`amd64`), and Linux (`amd64`/`arm64`) with zero external dependencies and zero network imports.
- **Unified Antigravity CLI (`agy`) + Desktop App switching**: synchronizes the shared OS keyring slot (`gemini`/`antigravity`), CLI `settings.json` (consumer & GCP PayGo modes), and Desktop `app_storage.json` + `credential-user-scope` with graceful stop & relaunch.
- **Native Windows 11 Fluent System Tray Flyout (`agysw-tray.exe`)**:
  - Pure Win32 + SDF/ClearType rendering (~3 MB, zero Electron/WebView2).
  - Automatic Windows 11 Light/Dark theme detection, DWM rounded corners, Per-Monitor HiDPI scaling, and custom Nano Banana squircle app icon.
  - One-click account cards, right-click card actions (alias/pin/remove), local background pin watcher, email masking by default, and Windows startup registration.
- **Bilingual EN / 简体中文 UI & CLI** with automatic OS locale detection and live language switching.
- **GitHub Actions CI & Release workflows** enforcing the zero-dependency and zero-network gate across Windows, macOS, and Linux, publishing 6 platform archives with `SHA256SUMS.txt`.
