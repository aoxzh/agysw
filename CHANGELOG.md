# Changelog

All notable changes to `agysw` are documented in this file.

## [v0.2.3] - 2026-12-24

### Added & Fixed
- **Antigravity 2.40+ / `agy` 1.5+ Unified Credential Slot Support (Windows / macOS / Linux)**:
  - Added full support for Antigravity's new unified OS keyring slot (`gemini:antigravity-unified` on Windows, `gemini` / `antigravity-unified` on macOS Keychain & Linux Secret Service), unified fallback token files (`antigravity-oauth-token-unified`, `jetski-standalone-oauth-token-unified`), and unified session marker files (`~/.gemini/antigravity-unified-session`).
  - `ReadLiveState` and background `WatchTick` now match Antigravity's precedence (preferring the unified slot whenever present and falling back cleanly to legacy `gemini:antigravity`), so newly signed-in unified accounts are immediately detected, captured, and auto-imported.
  - Switching seamlessly bridges mixed legacy & unified saved accounts: switching to a unified account writes the unified slot, ensures the session marker file exists, and clears the legacy slot; switching to a legacy account writes the legacy slot and clears the unified slot + session marker so Antigravity Desktop and `agy` CLI reliably activate the chosen account with zero split-brain.
  - `agysw add` clears both unified and legacy live slots before invoking official `agy` sign-in, backs up both slots beforehand, and faithfully restores both on cancellation or failure.
  - Smoothly migrates existing saved accounts (preserving aliases and pinned status without duplicating cards) when official Antigravity upgrades an account from legacy to unified format.
  - `agysw status` now reports the exact active keyring slot (`gemini:antigravity-unified` vs `gemini:antigravity`) and `agysw state --json` exposes `live_slot`.
  - `agysw capture` now updates `pinned_id` to the captured active account so `keep_pinned` protects it across background token refreshes instead of reverting to a previously pinned account.

## [v0.2.2] - 2026-12-12

### Fixed
- **Windows Seamless Self-Update (`agysw-tray.exe`)**: Fixed an issue where clicking Update could stay stuck on "Updating..." without handing off to the new version. The tray now verifies downloaded executable headers, validates the updated `agysw.exe`, releases its singleton mutex *before* launching the updated process, shuts down via a dedicated quit message + failsafe timer, and cleans up `.old` leftovers cleanly after handoff.
- **macOS Menu Bar Panel Redesign (`Agysw.app`)**:
  - Replaced `NSPopover` (which left an ~89 pt vertical gap under the menu bar due to unsynchronized default `320×320` sizing) with a Magpie-style borderless, non-activating floating `NSPanel` (`NSVisualEffectView` vibrancy, soft shadow, subtle border, monochrome template menu bar icon).
  - Measures SwiftUI content dynamically via `NSHostingController.sizeThatFits(in:)`, anchors snugly 5 pt below the clicked status icon on the active screen/Space (multi-display, fullscreen, and auto-hide menu bar friendly), expands downward with a fixed top edge, scrolls long account lists (>5) while keeping header & footer visible, avoids stealing focus, and dismisses on outside click, icon re-click, or `Esc`.
  - Added distinct Loading, Load Error (with Retry), and Empty states; checked CLI exit codes for all actions (`use`, `capture`, `alias`, `pin`, `rm`, `config set`) so failures never flash success; added `O_CLOEXEC` to the single-instance `flock` descriptor; upgraded macOS `.app` self-update to verify extracted binaries and perform rollback-capable atomic replacement.
- **Core Engine & CLI Reliability (`internal/store`, `cmd/agysw`)**:
  - **No destructive overwrite on re-selecting the active account**: Selecting the already-active account now refreshes the saved vault snapshot from the live credential without overwriting refreshed tokens or restarting Desktop. Pass `--force` (or choose "Re-apply saved credentials" in the tray context menu) to explicitly re-apply saved credentials.
  - **Cross-process operation lock (`operation.lock`)**: Serializes `add`, `use`, `capture`, `rm`, and `pin` across processes (`LockFileEx` on Windows, `flock` on macOS/Linux) while background `WatchTick` skips cleanly via non-blocking `TryLock`, eliminating races where a background watcher could restore a previously pinned account mid-login. Also verifies the live active account after sign-in.
  - **Strict pre-switch / pre-login backup check**: Aborts before mutating live credentials if the encrypted pre-switch backup cannot be written.
  - **Remember manually removed accounts (`dismissed_ids`)**: Removing an account that is still signed in officially no longer causes the next watch tick to auto-reimport and re-pin it; running `agysw capture` or `agysw add` explicitly clears the dismissed state.
  - **Per-step sync reporting**: Separately tracks and reports live credential switch, CLI `settings.json` sync, Desktop state sync, and Desktop relaunch results, returning non-zero exit status and clear retry guidance on partial failures.
  - **Encrypted local rolling backups on macOS & Linux**: Replaced raw `0600` backup files on macOS/Linux with authenticated AES-256-GCM encrypted `.enc` files keyed by a random 256-bit key in macOS Keychain / Linux Secret Service (with a `0600` local key fallback on headless Linux).
  - **CLI `agysw pin` compatibility change**: Numeric arguments (`agysw pin 1`, `agysw pin 2`, ...) are now always interpreted as 1-based account indices; use `agysw pin on` / `agysw pin off` (or `true`/`false`) to toggle `keep_pinned`.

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
