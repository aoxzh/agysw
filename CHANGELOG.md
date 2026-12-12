# Changelog

All notable changes to `agysw` are documented in this file.

## [v0.2.1] - 2026-12-12

### Fixed
- **macOS (`Agysw.app`)**: Fixed an APFS case-insensitive filename collision between the GUI executable (`Agysw`) and the bundled CLI (`agysw`) that caused the menu bar app to recursively spawn itself. The GUI executable is now named `agysw-tray` (`CFBundleExecutable = agysw-tray`), paired with a POSIX `flock` single-instance lock, a self-exec guard, and a CI build verification asserting distinct CLI/GUI hashes and `agysw --version` execution.

## [v0.2.0] - 2026-12-12

### Added
- **Native macOS Menu Bar App (`Agysw.app`)**: Universal Apple Silicon + Intel SwiftUI/AppKit menu bar popover bundling the universal `agysw` CLI, packaged via CI into `Agysw-*-macos-universal.dmg` and `.zip`.
- **Native Linux System Tray App (`agysw-tray`)**: Lightweight GTK3 + Ayatana AppIndicator3 tray & floating switcher panel packaged via CI into `agysw-*-linux-amd64.deb` and `.tar.gz`.
- **User-Confirmed Seamless GitHub Releases Updater (`internal/updater` & `agysw update`)**:
  - Connects strictly to `aoxzh/agysw` GitHub Releases, displays an update banner in the tray UI and prompts the user before updating, verifies `SHA256SUMS.txt`, and seamlessly replaces binaries & relaunches without touching saved accounts or logins.
- **CLI JSON & GUI Bridge Commands**: `agysw state --json`, `agysw ls --json`, `agysw config set`, `agysw watch-once --json`, and `agysw update [--check] [--yes] [--json]`.
- **3-OS Native Release Pipeline**: GitHub Actions builds and publishes Windows (`.zip`), macOS (`.dmg` + `.zip` + CLI `.tar.gz`), and Linux (`.deb` + `.tar.gz`) installers with unified `SHA256SUMS.txt` and CI-enforced offline credential engine isolation.

## [v0.1.0] - 2026-12-12

### Added
- Cross-platform CLI (`agysw`) for Windows, macOS, and Linux with unified Antigravity CLI (`agy`) + Desktop App switching.
- Native Windows 11 Fluent Design system tray flyout (`agysw-tray.exe`) with automatic Light/Dark mode, DWM rounded corners, HiDPI ClearType rendering, and bilingual EN/简体中文 UI.
