<p align="center">
  <img src="assets/icon.png" width="108" height="108" alt="agysw app icon — Offline Google Antigravity Account Switcher">
</p>

<h1 align="center">agysw</h1>

<p align="center">
  <strong>100% offline account switcher for Google Antigravity (<code>agy</code> CLI &amp; Desktop App) on Windows, macOS, and Linux.</strong>
</p>

<p align="center">
  Zero network calls &middot; Zero external dependencies &middot; No quota polling &middot; No API proxy &middot; No OAuth secret extraction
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
  <img src="https://img.shields.io/badge/network%20imports-0-16a34a?style=flat-square" alt="Zero Network Imports">
  <img src="https://img.shields.io/badge/external%20deps-0-16a34a?style=flat-square" alt="Zero External Dependencies">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-3b82f6?style=flat-square" alt="MIT License"></a>
</p>

---

**agysw** lets you switch between your own Google Antigravity accounts (e.g., personal, work, and Google Cloud Pay-As-You-Go profiles) in one click or one command—synchronizing **both Antigravity CLI (`agy`) and Antigravity Desktop App**—without repeatedly signing out and signing back in, and **without ever calling Google APIs outside the official Antigravity runtime**.

Inspired by the offline credential-snapshot architecture of [burakdede/aisw](https://github.com/burakdede/aisw) and the clean menu-bar workflow of [missuo/agyx](https://github.com/missuo/agyx), `agysw` is written in pure Go standard library + native OS APIs with **zero third-party modules** and **zero network packages**.

<p align="center">
  <table>
    <tr>
      <td align="center"><img src="assets/screenshots/panel-dark.png" width="360" alt="agysw Windows 11 system tray flyout panel in Dark Mode"><br/><sub><b>Windows 11 Tray Flyout (Dark)</b></sub></td>
      <td align="center"><img src="assets/screenshots/panel-light.png" width="360" alt="agysw Windows 11 system tray flyout panel in Light Mode"><br/><sub><b>Windows 11 Tray Flyout (Light)</b></sub></td>
    </tr>
  </table>
</p>

## Why agysw? (Comparison)

Most Antigravity account managers extract Google's embedded OAuth `client_id`/`client_secret` from the `agy` binary to poll undocumented quota endpoints (`daily-cloudcode-pa.googleapis.com`) or run local API reverse proxies—actions explicitly prohibited under Google Antigravity's Terms of Service. **`agysw` intentionally omits quota polling and proxying** so your credentials never leave local OS storage outside the official Antigravity clients.

| Tool | Platforms | Network Calls | Extracts Official OAuth Secret? | Local API Proxy? | Syncs `agy` CLI + Desktop App? | Native Tray / Menu Bar UI |
| :--- | :--- | :---: | :---: | :---: | :---: | :--- |
| **agysw** (this project) | **Windows, macOS, Linux** | **0 (CI-verified)** | **No** | **No** | **Yes** | **Windows 11 Fluent Flyout** (~3 MB) |
| [burakdede/aisw](https://github.com/burakdede/aisw) | Windows, macOS, Linux | 0 | No | No | CLI only | CLI only |
| [missuo/agyx](https://github.com/missuo/agyx) | macOS 15+ only | Yes (OAuth + quota) | Yes (scans `agy`) | No | CLI only | macOS Menu Bar |
| Proxy / Manager suites | Windows, macOS, Linux | Yes (OAuth + quota + relay) | Yes | Yes | Varies | Tauri / Electron |

## Key Features

- **100% Offline & Zero External Dependencies**: Does not import `net`, `net/http`, or `crypto/tls`. Every CI run automatically fails if any network package or third-party module enters the build graph.
- **Unified CLI + Desktop Switching**: Updates the shared OS keyring slot (`gemini` / `antigravity`), CLI `~/.gemini/antigravity-cli/settings.json` (consumer vs. GCP project mode), and Antigravity Desktop state (`app_storage.json` & `credential-user-scope`).
- **Safe Desktop Relaunch**: When Antigravity Desktop is running, gracefully closes windows first (`WM_CLOSE` on Windows, `SIGTERM` on macOS/Linux), waits for `language_server` to exit, syncs state atomically, and relaunches cleanly (configurable or bypassable with `--no-relaunch`).
- **Automatic Refreshed-Token Preservation**: Before switching away from Account A, `agysw` saves any access/refresh token updates that official `agy` or Desktop refreshed in the background—and creates a rolling encrypted backup before every write.
- **Native Windows 11 System Tray Flyout (`agysw-tray.exe`)**:
  - ~3 MB standalone native Win32 executable—no Electron, no WebView2, instant startup.
  - Auto-follows Windows 11 Light & Dark themes with native DWM rounded corners and Per-Monitor HiDPI ClearType rendering.
  - Background local watcher keeps your chosen account pinned if an older `agy` session refreshes in the background, and auto-imports brand-new accounts signed in via official clients.
  - Built-in bilingual UI (**English / 简体中文**), email masking by default (`al*****en@gmail.com`), right-click card actions (alias / pin / remove), and Windows startup toggle.
- **Cross-Platform Native Storage**:
  - **Windows**: Windows Credential Manager (`gemini:antigravity`, raw UTF-8 `go-keyring` format) + DPAPI fallback & backups.
  - **macOS**: macOS Keychain via `/usr/bin/security` stdin (`go-keyring-base64:` format, zero keychain prompts).
  - **Linux**: Secret Service (`secret-tool` for GNOME Keyring / KWallet) with transparent `0600` file fallback on headless machines.

## Installation

### Windows (PowerShell — CLI + System Tray)

```powershell
irm https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.ps1 | iex
```

Or download `agysw-*-windows-amd64.zip` / `windows-arm64.zip` from [GitHub Releases](https://github.com/aoxzh/agysw/releases).

### macOS & Linux (CLI)

```bash
curl -fsSL https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.sh | bash
```

Or download the matching `.tar.gz` archive from [GitHub Releases](https://github.com/aoxzh/agysw/releases).

### Build from Source (Go 1.24+)

```powershell
# Windows (builds dist\agysw.exe & dist\agysw-tray.exe; add -Install to copy into %LOCALAPPDATA%\agysw)
.\build.ps1 -Install
```

```bash
# macOS / Linux
go build -trimpath -ldflags="-s -w" -o agysw ./cmd/agysw
```

## Quick Start

### 1. Save your existing accounts (100% official sign-in)

**Option A — Capture your currently signed-in account:**
```bash
# While signed in as Account A in official Antigravity Desktop or agy:
agysw capture --alias work
```

**Option B — Add another account via official `agy`:**
```bash
agysw add --alias personal
```
`agysw add` backs up your current credential, clears the active slot temporarily, launches the **official `agy` binary** for standard browser sign-in, and saves the new credential once you exit `agy`. If you cancel, your previous account is restored automatically.

### 2. Switch accounts anytime

```bash
agysw ls                         # List saved accounts (* = currently active; add --full to show unmasked emails)
agysw use work                   # Switch CLI & Desktop to "work" (shorthand: `agysw work`)
agysw next                       # Switch to the next saved account
agysw use work --no-relaunch     # Switch credentials without restarting running Desktop
agysw use work --cli-only        # Update shared credential & CLI settings.json only
agysw alias work corp            # Rename alias (omit second arg to clear)
agysw rm corp                    # Forget from agysw (does not sign out official clients)
agysw status                     # Show active account, pin state, Desktop status, and paths
agysw pin on|off                 # Enable/disable keep-pinned watcher protection
agysw lang auto|en|zh            # Switch CLI & Tray UI language
agysw tray                       # Launch Windows 11 system tray flyout (Windows)
```

## Verify Zero Network & Zero Dependencies Yourself

You never need to take our word for it—verify directly from the source tree:

```bash
# 1. Confirm only the local module exists (0 third-party dependencies)
go list -m all

# 2. Confirm zero network or TLS packages exist in the entire dependency graph (must output nothing)
go list -f '{{range .Deps}}{{println .}}{{end}}' ./... | sort -u | grep -E '^(net($|/)|crypto/tls)'

# 3. Run the isolated test suite (never mutates real host credentials or running Antigravity processes)
go test -v ./...
```

## Frequently Asked Questions (FAQ)

### Is `agysw` safe? Does it send my Google OAuth tokens anywhere?
No. `agysw` contains **zero network code** (not even Go's `net` or `net/http` standard library packages are imported), has **zero third-party dependencies**, and has **no background auto-updater**. All saved credentials stay encrypted in your OS keyring (Windows Credential Manager / DPAPI, macOS Keychain, or Linux Secret Service). See [SECURITY.md](SECURITY.md) for the full trust model.

### Does `agysw` violate Google Antigravity Terms of Service?
Google's [Antigravity Terms of Service](https://antigravity.google/terms) prohibit using Antigravity OAuth tokens directly inside third-party software outside the official runtime, proxying models, or sharing/pooling accounts across users. Unlike quota monitors and proxy tools, `agysw` **never extracts official OAuth client secrets, never refreshes tokens itself, and never sends API requests to Google**—all authentication and model requests run strictly inside unmodified official Antigravity clients. Use `agysw` solely to manage your own legitimately owned accounts, and do not use rapid automated account rotation to circumvent usage limits.

### Why doesn't `agysw` display remaining quota (5-hour / weekly limits)?
Checking quotas for inactive accounts requires taking OAuth tokens outside the official Antigravity runtime and calling Google's internal `daily-cloudcode-pa.googleapis.com` API directly. `agysw` intentionally excludes quota polling to remain 100% offline and avoid violating Google's OAuth policy. After switching, run official `agy /usage` or check quota inside Antigravity Desktop.

### How does `agysw` synchronize both `agy` CLI and Antigravity Desktop App?
Antigravity 2.x CLI and Desktop share the same OS keyring slot (`gemini` / `antigravity`). When switching, `agysw` atomically updates that shared credential slot, synchronizes CLI `settings.json` (`consumer` vs. `gcp` project settings), clears stale `credential-user-scope`, updates `app_storage.json` onboarding metadata, and optionally restarts a running Desktop instance cleanly so the embedded `language_server` picks up the new account immediately.

### Does `agysw` work on Windows, macOS, and Linux?
Yes. The `agysw` CLI compiles natively with zero CGO for **Windows (`amd64`/`arm64`)**, **macOS (`arm64`/`amd64`)**, and **Linux (`amd64`/`arm64`)**. The native Fluent Design system tray flyout (`agysw-tray.exe`) is built specifically for **Windows 10/11**.

## License

[MIT](LICENSE)
