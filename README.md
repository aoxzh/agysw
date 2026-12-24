<p align="center">
  <img src="assets/icon.png" width="108" height="108" alt="agysw app icon — Cross-Platform Google Antigravity Account Switcher">
</p>

<h1 align="center">agysw</h1>

<p align="center">
  <strong>Cross-platform account switcher for Google Antigravity (<code>agy</code> CLI &amp; Desktop App) on Windows, macOS, and Linux — with native system tray &amp; menu bar UIs.</strong>
</p>

<p align="center">
  Offline credential engine &middot; Zero Google API calls &middot; Zero external Go deps &middot; No quota polling &middot; No API proxy &middot; No OAuth secret extraction
</p>

<p align="center">
  <a href="README.md"><strong>English</strong></a> &middot;
  <a href="README.zh-CN.md">简体中文</a> &middot;
  <a href="SECURITY.md">Security Model</a> &middot;
  <a href="llms.txt">llms.txt</a>
</p>

<p align="center">
  <a href="https://github.com/aoxzh/agysw/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/aoxzh/agysw/ci.yml?branch=main&style=flat-square&label=CI%20%28Win%20%7C%20macOS%20%7C%20Linux%29" alt="CI Status"></a>
  <a href="https://github.com/aoxzh/agysw/releases"><img src="https://img.shields.io/github/v/release/aoxzh/agysw?style=flat-square&color=2563eb" alt="Latest Release"></a>
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS%20%7C%20Linux-475569?style=flat-square" alt="Platforms">
  <img src="https://img.shields.io/badge/Google%20API%20calls-0-16a34a?style=flat-square" alt="Zero Google API Calls">
  <img src="https://img.shields.io/badge/Go%20external%20deps-0-16a34a?style=flat-square" alt="Zero External Go Dependencies">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-3b82f6?style=flat-square" alt="MIT License"></a>
</p>

---

**agysw** lets you switch between your own Google Antigravity accounts (personal, work, and Google Cloud Pay-As-You-Go profiles) in one click or one command—synchronizing **both Antigravity CLI (`agy`) and Antigravity Desktop App** across **Windows, macOS, and Linux**—without repeatedly signing out and back in, and **without ever calling Google APIs outside the official Antigravity runtime**.

<p align="center">
  <table>
    <tr>
      <td align="center"><img src="assets/screenshots/panel-dark.png" width="360" alt="agysw native tray flyout panel in Dark Mode"><br/><sub><b>Native Tray Flyout (Dark)</b></sub></td>
      <td align="center"><img src="assets/screenshots/panel-light.png" width="360" alt="agysw native tray flyout panel in Light Mode"><br/><sub><b>Native Tray Flyout (Light)</b></sub></td>
    </tr>
  </table>
</p>

## Why agysw?

Most Antigravity account tools extract Google's embedded OAuth `client_id`/`client_secret` from the `agy` binary to poll undocumented quota endpoints or run local API reverse proxies—actions prohibited under Google Antigravity's Terms of Service. **`agysw` intentionally omits quota polling and proxying** so your OAuth tokens stay strictly inside local OS storage and official Antigravity clients.

| Category | Platforms | Google API / Quota Polling | Extracts Official OAuth Secret? | Local API Proxy? | Syncs `agy` CLI + Desktop App? | Native Tray / Menu Bar UI |
| :--- | :--- | :---: | :---: | :---: | :---: | :--- |
| **agysw** | Windows, macOS, Linux | **No (0 Google calls)** | **No** | **No** | **Yes** | **Native per OS** (Win32 / SwiftUI / GTK3) |
| Proxy / Manager suites | Windows, macOS, Linux | Yes (OAuth + quota + relay) | Yes | Yes | Varies | Tauri / Electron |

## Key Features

- **Offline Credential Engine (CI-Verified)**: All credential and storage packages (`internal/store`, `internal/keyring`, `internal/token`, `internal/desktop`, `internal/wincred`) import **0 network or TLS packages**, and CI verifies **0 third-party Go modules** and **0 Google API endpoints** across the entire repo.
- **Native UI on All 3 Operating Systems**:
  - **Windows 10/11 (`agysw-tray.exe`)**: Native Win32 Fluent Design flyout (~3.5 MB, no Electron/WebView2), DWM rounded corners, auto Light/Dark mode, Per-Monitor HiDPI ClearType rendering.
  - **macOS 13+ (`Agysw.app` via `.dmg` / `.zip`)**: Native universal (Apple Silicon + Intel) SwiftUI/AppKit borderless non-activating menu bar panel (`NSPanel` with vibrancy, monochrome template icon, dynamic sizing, multi-display & fullscreen support) bundling the universal `agysw` CLI.
  - **Linux (`agysw-tray` via `.deb` / `.tar.gz`)**: Native GTK3 + Ayatana AppIndicator3 tray & floating card switcher (~50 KB).
- **Unified CLI + Desktop Switching**: Updates the shared OS keyring slot (`gemini` / `antigravity`), CLI `~/.gemini/antigravity-cli/settings.json` (consumer vs. GCP project mode), and Antigravity Desktop state (`app_storage.json` & `credential-user-scope`), with graceful Desktop close & relaunch and clear per-step status reporting.
- **Automatic Refreshed-Token Preservation, Encrypted Backups & Cross-Process Lock**: Preserves tokens refreshed by official clients before every switch, writes encrypted rolling backups (DPAPI on Windows; AES-256-GCM keyed via macOS Keychain / Linux Secret Service) before any mutation and aborts if backup fails, coordinates CLI/tray/watcher via a cross-process lock, and remembers manually removed accounts so background refresh never auto-reimports them.
- **User-Confirmed Seamless GitHub Updates**: Checks `github.com/aoxzh/agysw/releases` directly, displays an update prompt asking if you want to upgrade, verifies **SHA-256** against `SHA256SUMS.txt`, and seamlessly replaces & relaunches without touching saved accounts or logins.
- **Bilingual (English / 简体中文)** & **Private by Default** (email masking `al*****en@gmail.com`).

## Installation

### Windows (PowerShell — CLI + Fluent Tray)

```powershell
irm https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.ps1 | iex
```

Or download `agysw-*-windows-amd64.zip` / `windows-arm64.zip` from [GitHub Releases](https://github.com/aoxzh/agysw/releases).

### macOS (Menu Bar App + CLI)

- **GUI + CLI (Recommended)**: Download `Agysw-*-macos-universal.dmg` from [GitHub Releases](https://github.com/aoxzh/agysw/releases) and drag **Agysw.app** into `/Applications`.
- **CLI only**:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.sh | bash
  ```

### Linux (GTK3 Tray + CLI)

- **Debian / Ubuntu (`.deb` installer)**: Download `agysw-*-linux-amd64.deb` from [GitHub Releases](https://github.com/aoxzh/agysw/releases) and run:
  ```bash
  sudo apt install ./agysw-*-linux-amd64.deb
  ```
- **Portable tarball / ARM64 CLI**:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.sh | bash
  ```

### Build from Source (Go 1.24+)

```powershell
# Windows (builds dist\agysw.exe & dist\agysw-tray.exe; add -Install to copy into %LOCALAPPDATA%\agysw)
.\build.ps1 -Install
```

```bash
# macOS universal .dmg/.zip (requires Xcode CLI tools)
bash gui/macos/package.sh 0.2.3 dist

# Linux .deb + .tar.gz (requires libgtk-3-dev & libayatana-appindicator3-dev)
bash gui/linux/package-deb.sh 0.2.3 amd64 dist
```

## Quick Start

### 1. Save your accounts (100% official sign-in)

```bash
# Option A: Capture the account currently signed in to official Antigravity Desktop or agy
agysw capture --alias work

# Option B: Launch official agy to sign in to a second account (automatically restores previous account if cancelled)
agysw add --alias personal
```

### 2. Switch accounts & manage updates

```bash
agysw ls                         # List saved accounts (* = active; add --full for unmasked emails)
agysw use work                   # Switch CLI & Desktop to "work" (shorthand: `agysw work`)
agysw next                       # Switch to the next saved account
agysw use work --no-relaunch     # Switch credentials without restarting running Desktop
agysw use work --cli-only        # Update shared credential & CLI settings.json only
agysw use work --force           # Force re-applying saved credentials even if already active
agysw alias work corp            # Rename alias (omit second arg to clear)
agysw rm corp                    # Forget from agysw (does not sign out official clients)
agysw status                     # Show active account, pin state, Desktop status, and paths
agysw pin on|off|<ACCOUNT>       # Toggle keep-pinned (on/off) or pin account by index/alias (e.g. `pin 1`)
agysw lang auto|en|zh            # Switch CLI & GUI language
agysw update                     # Check GitHub Releases, ask confirmation, and seamlessly update
agysw tray                       # Launch native tray / menu bar UI
```

## Verify Security & Isolation Yourself

```bash
# 1. Confirm zero third-party Go module dependencies
go list -m all

# 2. Confirm zero network/TLS packages exist in any credential/storage package (must output nothing)
go list -f '{{range .Deps}}{{println .}}{{end}}' ./internal/store ./internal/keyring ./internal/token ./internal/desktop | sort -u | grep -E '^(net($|/)|crypto/tls)'

# 3. Confirm zero Google API endpoints exist anywhere in source code (must output nothing)
grep -rnE 'googleapis\.com|accounts\.google\.com|cloudcode-pa' cmd/ internal/ gui/

# 4. Run isolated unit & integration tests (never touches host credentials or running Antigravity)
go test -v ./...
```

## Frequently Asked Questions (FAQ)

### Is `agysw` safe? What network requests does it make?
All credential, keyring, token-parsing, and Desktop-sync packages have **zero network imports**. The only network code lives in `internal/updater`, which queries `https://api.github.com/repos/aoxzh/agysw/releases/latest` solely to check for new versions, always asks for your confirmation before updating, and verifies every download against `SHA256SUMS.txt`. Zero Google OAuth tokens or personal data are ever transmitted. See [SECURITY.md](SECURITY.md).

### Does `agysw` violate Google Antigravity Terms of Service?
Google's [Antigravity Terms of Service](https://antigravity.google/terms) prohibit using Antigravity OAuth tokens directly inside third-party software outside the official runtime, proxying models, or sharing/pooling accounts across users. `agysw` **never extracts official OAuth client secrets, never refreshes tokens itself, and never sends API requests to Google**—all authentication and inference happen strictly inside unmodified official Antigravity clients. Use `agysw` solely for your own legitimately owned accounts and avoid rapid automated cycling.

### Why doesn't `agysw` show remaining quota (5-hour / weekly limits)?
Reading quotas for inactive accounts requires taking OAuth tokens outside the official runtime to call Google's internal quota APIs. `agysw` intentionally leaves quota checks to official `agy /usage` and Antigravity Desktop so the credential engine remains 100% offline.

### How does `agysw` switch both `agy` CLI and Antigravity Desktop App?
Antigravity 2.x CLI and Desktop share one OS keyring slot (`gemini` / `antigravity`). `agysw` atomically updates that shared slot, syncs CLI `settings.json`, clears stale `credential-user-scope`, updates `app_storage.json` onboarding metadata, and optionally restarts a running Desktop instance cleanly.

## Acknowledgements

Inspired by the offline credential-snapshot architecture of [burakdede/aisw](https://github.com/burakdede/aisw) and the clean menu-bar workflow of [missuo/agyx](https://github.com/missuo/agyx), `agysw` is written in pure Go standard library + native OS APIs with zero third-party Go modules and zero network packages in the credential layer.

## License

[MIT](LICENSE)
