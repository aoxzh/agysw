# Security & Trust Model

`agysw` is engineered around **architectural isolation, zero Google API calls, zero third-party Go dependencies, and user-confirmed verified updates**.

## Core Security Invariants

1. **Offline Credential Engine (CI-Enforced)**:
   - Every package that reads, parses, or writes credentials (`internal/store`, `internal/keyring`, `internal/token`, `internal/desktop`, `internal/wincred`) imports **zero** `net`, `net/http`, or `crypto/tls` packages.
   - Every CI run on Windows, macOS, and Linux verifies this via `go list` and fails immediately if any network package enters the credential layer.
2. **Zero Google API Calls (CI-Enforced)**:
   - `agysw` never extracts Google OAuth `client_id` or `client_secret` from `agy`, never refreshes tokens itself, and never connects to any Google domain (`googleapis.com`, `accounts.google.com`, `cloudcode-pa`).
3. **Zero Third-Party Go Dependencies (CI-Enforced)**:
   - `go.mod` contains zero `require` directives. Only the Go standard library and OS-provided APIs are used.
4. **Scoped, User-Confirmed, SHA-256 Verified Updates (`internal/updater`)**:
   - The sole network component connects **only** to `https://api.github.com/repos/aoxzh/agysw/releases/latest` and `https://github.com/aoxzh/agysw/releases/download/...` (strictly HTTPS, redirecting only to GitHub's official release asset hosts).
   - Updates are **never installed silently without asking**: the CLI and Tray UIs prompt the user for confirmation before downloading, verify the archive against `SHA256SUMS.txt`, and atomically swap binaries without touching saved credentials or `config.json`.
5. **No Sandbox Bypass**:
   - `agysw` never modifies `permissions.allow` or injects `BypassSandbox` rules into Antigravity's settings.

## Local Secret Storage

Non-secret account metadata (email, alias, auth method, preferences) is stored in `config.json` (`0600` permissions on Unix). OAuth tokens are never stored in `config.json`:

| Platform | Live Antigravity Slot | `agysw` Managed Vault | Pre-Switch Rolling Backups (Last 5) |
| :--- | :--- | :--- | :--- |
| **Windows** | Windows Credential Manager (`gemini:antigravity-unified` on Antigravity 2.40+ / legacy `gemini:antigravity`, raw UTF-8) | Windows Credential Manager (`agysw:acct:<id>`), transparent DPAPI current-user encrypted fallback for >2560-byte blobs | DPAPI current-user encrypted `.dpapi` files in `%APPDATA%\agysw\backups\` |
| **macOS** | macOS Keychain (`gemini` / `antigravity-unified` & legacy `antigravity` via `/usr/bin/security -i` stdin) | macOS Keychain (`agysw` / `<id>` via stdin, never in `ps` args) | AES-256-GCM encrypted `.enc` (`0600`) files in `~/Library/Application Support/agysw/backups/`, keyed by a random 256-bit key stored in macOS Keychain (`agysw` / `backup-key`) |
| **Linux** | Secret Service (`secret-tool`, `service=gemini`, `username=antigravity-unified` / `antigravity`) or `0600` fallback file | Secret Service (`service=agysw`, `username=<id>`) or `0600` file in `$XDG_CONFIG_HOME/agysw/vault/` | AES-256-GCM encrypted `.enc` (`0600`) files in `$XDG_CONFIG_HOME/agysw/backups/`, keyed by a random 256-bit key in Secret Service (or a `0600` key file on headless systems without D-Bus/Secret Service) |

> **Backup protection vs. OS Keyring**: Live credentials and saved account snapshots live in your OS keyring (Windows Credential Manager, macOS Keychain, or Linux Secret Service). Local rolling backups are written as encrypted files (`0600` on Unix) prior to every switch or login mutation; if a backup cannot be written safely, `agysw` aborts the switch before modifying live credentials.

## Responsible Use

`agysw` is intended solely for managing your own legitimately owned Google Antigravity accounts locally without repeatedly signing out and back in. Do not use it to pool, share, or resell accounts across users, or to automate rapid rotation to circumvent usage limits.

## Reporting a Vulnerability

Please open a private security advisory on GitHub Security Advisories or contact `@aoxzh`.
