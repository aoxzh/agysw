<p align="center">
  <img src="assets/icon.png" width="108" height="108" alt="agysw 图标 — 跨平台 Google Antigravity 账号切换工具">
</p>

<h1 align="center">agysw</h1>

<p align="center">
  <strong>跨平台 Google Antigravity 账号切换工具（同步 <code>agy</code> CLI 与桌面端），提供 Windows / macOS / Linux 三端原生托盘与菜单栏界面。</strong>
</p>

<p align="center">
  凭据层纯离线 &middot; 零 Google API 调用 &middot; 零 Go 第三方依赖 &middot; 不查配额 &middot; 不走反代 &middot; 不提取官方 OAuth 密钥
</p>

<p align="center">
  <a href="README.md">English</a> &middot;
  <a href="README.zh-CN.md"><strong>简体中文</strong></a> &middot;
  <a href="SECURITY.md">安全模型</a> &middot;
  <a href="llms.txt">llms.txt</a>
</p>

<p align="center">
  <a href="https://github.com/aoxzh/agysw/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/aoxzh/agysw/ci.yml?branch=main&style=flat-square&label=CI%20%28Win%20%7C%20macOS%20%7C%20Linux%29" alt="CI 状态"></a>
  <a href="https://github.com/aoxzh/agysw/releases"><img src="https://img.shields.io/github/v/release/aoxzh/agysw?style=flat-square&color=2563eb" alt="最新版本"></a>
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS%20%7C%20Linux-475569?style=flat-square" alt="支持平台">
  <img src="https://img.shields.io/badge/Google%20API%20调用-0-16a34a?style=flat-square" alt="零 Google API 调用">
  <img src="https://img.shields.io/badge/Go%20第三方依赖-0-16a34a?style=flat-square" alt="零第三方依赖">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-3b82f6?style=flat-square" alt="MIT 协议"></a>
</p>

---

**agysw** 让你在自己的多个 Google Antigravity 账号（个人号、工作号、Google Cloud 按量计费项目）之间**一键切换**，同时同步 **Antigravity CLI (`agy`) 与桌面端 (`Antigravity App`)**，覆盖 **Windows / macOS / Linux** 三大系统，告别反复登出登录，且**绝不在官方运行时之外调用任何 Google API**。

<p align="center">
  <table>
    <tr>
      <td align="center"><img src="assets/screenshots/panel-zh-dark.png" width="360" alt="agysw 原生托盘浮窗深色模式"><br/><sub><b>原生托盘浮窗（深色）</b></sub></td>
      <td align="center"><img src="assets/screenshots/panel-zh-light.png" width="360" alt="agysw 原生托盘浮窗浅色模式"><br/><sub><b>原生托盘浮窗（浅色）</b></sub></td>
    </tr>
  </table>
</p>

## 为什么选择 agysw？

市面上大多数 Antigravity 账号套件会扫描官方 `agy` 二进制提取 Google 内置 OAuth `client_id`/`client_secret`，在第三方软件里直连未公开配额接口甚至运行本地反代——这明确违反 Google Antigravity 服务条款。**`agysw` 刻意不做配额查询与反代**，所有 OAuth 凭证与请求 100% 留在本地系统凭据库和原版官方客户端内。

| 方案类型 | 支持平台 | Google API / 查配额 | 提取官方 OAuth 密钥 | 本地反代 | 同步 CLI + 桌面端 | 原生托盘 / 菜单栏 UI |
| :--- | :--- | :---: | :---: | :---: | :---: | :--- |
| **agysw** | Windows / macOS / Linux | **否（0 Google 调用）** | **否** | **否** | **是** | **三端原生**（Win32 / SwiftUI / GTK3） |
| 反代 / 综合管理套件 | Windows / macOS / Linux | 是（OAuth + 配额 + 转发） | 是 | 是 | 不一 | Tauri / Electron |

## 核心特性

- **凭据层纯离线（CI 强制校验）**：所有凭据、密钥环、Token 解析与桌面同步包（`internal/store`、`internal/keyring`、`internal/token`、`internal/desktop`、`internal/wincred`）导入的**网络/TLS 包数量为 0**；CI 同时强制检查 **0 外部 Go 模块** 与 **0 Google API 域名**。
- **三大系统原生托盘 / 菜单栏界面**：
  - **Windows 10/11（`agysw-tray.exe`）**：原生 Win32 Fluent 浮窗（约 3.5 MB，无 Electron / WebView2），支持 DWM 圆角、自动深浅色、高 DPI ClearType 字体。
  - **macOS 13+（`Agysw.app` / `.dmg` 安装包）**：原生通用版（Apple Silicon + Intel）SwiftUI / AppKit 无边框非激活菜单栏悬浮面板（磨砂材质、自适应深浅色模板图标、动态高度贴合、多显示器与全屏空间支持），内置通用版 `agysw` CLI。
  - **Linux（`agysw-tray` / `.deb` 安装包）**：原生 GTK3 + Ayatana AppIndicator3 托盘与浮窗面板（约 50 KB）。
- **CLI 与桌面端同步切换**：原子更新系统共享槽位（`gemini` / `antigravity`）、同步 CLI `~/.gemini/antigravity-cli/settings.json`（个人号与 GCP 项目自动切换）与桌面端 `app_storage.json` / `credential-user-scope`，支持桌面端优雅关闭并自动重启生效，并分步汇报同步结果。
- **自动回存刷新 Token、加密备份与跨进程互斥守护**：每次切号或登录前强制写入加密滚动备份（Windows 使用 DPAPI，macOS / Linux 使用 AES-256-GCM 且主密钥存放于系统钥匙串 / Secret Service；备份失败则中止切号）；登录、切号与后台监听共享跨进程操作锁防冲突；记录手动移除的账号避免后台刷新重新自动导入。
- **直连 GitHub Releases 检测更新 + 询问后无感更新**：仅直连本仓库 GitHub Releases 检查新版，弹出更新提示条与确认对话框，用户同意后自动下载并校验 `SHA256SUMS.txt` 无感替换重启，**绝不触碰已保存的账号和登录凭证**。
- **中英双语自适应** & **默认邮箱脱敏**（`al*****en@gmail.com`）。

## 快速安装

### Windows（PowerShell 一键安装 CLI + Fluent 托盘）

```powershell
irm https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.ps1 | iex
```

或前往 [GitHub Releases](https://github.com/aoxzh/agysw/releases) 下载 `agysw-*-windows-amd64.zip` / `windows-arm64.zip`。

### macOS（原生菜单栏 App + CLI）

- **图形界面 + CLI（推荐）**：前往 [GitHub Releases](https://github.com/aoxzh/agysw/releases) 下载 `Agysw-*-macos-universal.dmg`，将 **Agysw.app** 拖入 `/Applications` 即可。
- **仅 CLI**：
  ```bash
  curl -fsSL https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.sh | bash
  ```

### Linux（原生 GTK3 托盘 + CLI）

- **Debian / Ubuntu（`.deb` 安装包）**：下载 `agysw-*-linux-amd64.deb` 后执行：
  ```bash
  sudo apt install ./agysw-*-linux-amd64.deb
  ```
- **通用压缩包 / ARM64 CLI**：
  ```bash
  curl -fsSL https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.sh | bash
  ```

### 本地源码编译（Go 1.24+）

```powershell
# Windows（生成 dist\agysw.exe 与 dist\agysw-tray.exe；加 -Install 自动安装到 %LOCALAPPDATA%\agysw）
.\build.ps1 -Install
```

```bash
# macOS 通用版 .dmg/.zip（需安装 Xcode Command Line Tools）
bash gui/macos/package.sh 0.2.2 dist

# Linux .deb + .tar.gz（需 libgtk-3-dev 与 libayatana-appindicator3-dev）
bash gui/linux/package-deb.sh 0.2.2 amd64 dist
```

## 上手使用

### 1. 保存账号（全程走官方登录）

```bash
# 方式一：直接导入当前已在官方 Antigravity 桌面端或 agy 登录的账号
agysw capture --alias work

# 方式二：备份当前账号并启动官方 agy 登录第二个账号（中途取消会自动无损恢复原账号）
agysw add --alias personal
```

### 2. 一键切换与更新

```bash
agysw ls                         # 列出已保存账号 (* 为当前生效，加 --full 显示完整邮箱)
agysw use work                   # 同步切换 CLI 与桌面端（简写：agysw work）
agysw next                       # 快速切换到下一个账号
agysw use work --no-relaunch     # 仅切凭据，不重启正在运行的桌面端
agysw use work --cli-only        # 仅更新共享凭据与 CLI settings.json
agysw use work --force           # 即使已是当前账号，也强制重新应用保存的凭据
agysw alias work company         # 修改别名（省略第二个参数则清除）
agysw rm company                 # 从 agysw 移除（不会登出官方客户端当前会话）
agysw status                     # 查看当前账号、锁定状态、桌面端状态与路径
agysw pin on|off|<账号>          # 开关锁定守护（on/off）或按序号/别名锁定指定账号（如 pin 1）
agysw lang auto|en|zh            # 切换 CLI 与图形界面语言
agysw update                     # 检查 GitHub Releases 新版并询问后无感更新
agysw tray                       # 启动系统托盘 / 菜单栏界面
```

## 自行验证安全隔离

```bash
# 1. 验证 0 第三方 Go 依赖模块
go list -m all

# 2. 验证所有凭据/存储核心包不导入任何 net / net/http / crypto/tls（输出应为空）
go list -f '{{range .Deps}}{{println .}}{{end}}' ./internal/store ./internal/keyring ./internal/token ./internal/desktop | sort -u | grep -E '^(net($|/)|crypto/tls)'

# 3. 验证源码中不包含任何 Google API 域名（输出应为空）
grep -rnE 'googleapis\.com|accounts\.google\.com|cloudcode-pa' cmd/ internal/ gui/

# 4. 运行全套隔离测试（绝不触碰本机真实凭据或运行中的 Antigravity）
go test -v ./...
```

## 常见问题（FAQ）

### `agysw` 安全吗？它会发什么网络请求？
所有凭据读写、密钥环操作、Token 解析与桌面同步包均**不导入任何网络包**。唯一联网的模块是独立的 `internal/updater`，仅用于直连 `https://api.github.com/repos/aoxzh/agysw/releases/latest` 检查新版本，更新前**一定会弹窗/提示征求你的同意**并强制校验 `SHA256SUMS.txt`，绝不上传任何 OAuth Token 或个人数据。详见 [SECURITY.md](SECURITY.md)。

### 使用 `agysw` 会违反 Google Antigravity 政策吗？
Google [Antigravity 服务条款](https://antigravity.google/terms) 禁止在官方运行时之外直接使用 OAuth 凭证、禁止反代与多人拼车共享。`agysw` **绝不提取官方 OAuth 密钥、绝不自己刷新 Token、绝不向 Google 发请求**，所有认证与推理 100% 在原版官方客户端内完成。请仅用于管理你自己合法拥有的账号，避免高频自动轮换。

### 为什么不做“实时显示剩余额度（5 小时 / 周配额）”？
查询未登录账号的额度必须在官方运行时之外拿 OAuth Token 直连 Google 内部配额接口，会触犯条款红线。`agysw` 主动舍弃该功能，确保凭据层 100% 离线；切号后直接用官方 `agy /usage` 或桌面端查看额度即可。

### 它是如何同时切换 `agy` CLI 和桌面端的？
Antigravity 2.x 的 CLI 与桌面端共用系统密钥环槽位（`gemini` / `antigravity`）。切换时 `agysw` 原子更新共享槽位、同步 CLI `settings.json`、清理旧 `credential-user-scope`、更新 `app_storage.json` 登录元数据，并按需优雅重启桌面端使内置 `language_server` 立刻生效。

## 致谢与灵感

Inspired by the offline credential-snapshot architecture of [burakdede/aisw](https://github.com/burakdede/aisw) and the clean menu-bar workflow of [missuo/agyx](https://github.com/missuo/agyx), `agysw` is written in pure Go standard library + native OS APIs with zero third-party Go modules and zero network packages in the credential layer.

## 开源协议

[MIT](LICENSE)
