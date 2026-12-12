# Security & Trust Model

`agysw` is designed around **minimal privilege, zero network surface, and full auditability**.

## Core Security Invariants

1. **Zero Network Code (CI-Enforced)**:
   - `agysw` never imports `net`, `net/http`, `net/url` HTTP transports, or `crypto/tls`.
   - Every CI build on Windows, macOS, and Linux runs an automated check over `go list -f '{{range .Deps}}...' ./...` and fails immediately if any network or TLS package appears anywhere in the dependency tree.
2. **Zero Third-Party Dependencies (CI-Enforced)**:
   - `go.mod` contains zero `require` directives. Only the Go standard library and OS-provided system APIs are used.
3. **No Auto-Updater**:
   - `agysw` never silently downloads or executes binaries in the background. Users explicitly verify `SHA256SUMS.txt` or build from source.
4. **No OAuth Client Extraction**:
   - `agysw` never reads, scans, or patches the official `agy` binary to extract Google OAuth `client_id` or `client_secret` values. All sign-ins happen inside the unmodified official Antigravity CLI or Desktop App.
5. **No Sandbox Bypass**:
   - `agysw` never modifies `permissions.allow` or injects `BypassSandbox` rules into Antigravity's settings.

## Local Secret Storage

Non-secret account metadata (email, alias, auth method, preferences) is stored in `config.json` (`0600` permissions on Unix). OAuth tokens are never stored in `config.json`:

| Platform | Live Antigravity Slot | `agysw` Managed Vault | Pre-Switch Backups |
| :--- | :--- | :--- | :--- |
| **Windows** | Windows Credential Manager (`gemini:antigravity`, raw UTF-8) | Windows Credential Manager (`agysw:acct:<id>`), transparent DPAPI current-user encrypted fallback for >2560-byte blobs | Rolling 5 DPAPI-encrypted `.dpapi` files in `%APPDATA%\agysw\backups\` |
| **macOS** | macOS Keychain (`gemini` / `antigravity` via `/usr/bin/security -i` stdin) | macOS Keychain (`agysw` / `<id>` via stdin, never in `ps` args) | Rolling 5 `0600` files in `~/Library/Application Support/agysw/backups/` |
| **Linux** | Secret Service (`secret-tool`, attributes `service=gemini`, `username=antigravity`) or `0600` fallback file | Secret Service (`service=agysw`, `username=<id>`) or `0600` file in `$XDG_CONFIG_HOME/agysw/vault/` | Rolling 5 `0600` files in `$XDG_CONFIG_HOME/agysw/backups/` |

## Responsible Use & Google Policy Compliance

`agysw` is intended solely for managing your own legitimately owned Google Antigravity accounts locally without repeatedly signing out and back in. Do not use it to pool, share, or resell accounts across multiple users, or to automate rapid cycling to bypass usage limits.

## Reporting a Vulnerability

Please open a private security advisory on GitHub Security Advisories or contact the maintainer via GitHub (`@aoxzh`).
