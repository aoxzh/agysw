<p align="center">
  <img src="assets/icon.png" width="108" height="108" alt="agysw 图标 — 纯离线跨平台 Google Antigravity 账号切换工具">
</p>

<h1 align="center">agysw</h1>

<p align="center">
  <strong>纯离线跨平台 Google Antigravity 账号切换工具（同步 <code>agy</code> CLI 与桌面端），支持 Windows / macOS / Linux。</strong>
</p>

<p align="center">
  零网络请求 &middot; 零第三方依赖 &middot; 不查配额 &middot; 不走反代 &middot; 不提取官方 OAuth 密钥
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
  <img src="https://img.shields.io/badge/网络包导入-0-16a34a?style=flat-square" alt="零网络包">
  <img src="https://img.shields.io/badge/第三方依赖-0-16a34a?style=flat-square" alt="零外部依赖">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-3b82f6?style=flat-square" alt="MIT 协议"></a>
</p>

---

**agysw** 让你在自己的多个 Google Antigravity 账号（例如个人号、工作号、Google Cloud 按量计费项目）之间**一键切换**，同时同步 **Antigravity CLI (`agy`) 与桌面端 (`Antigravity App`)**，告别反复登出登录；同时坚持**绝不在官方运行时之外调用任何 Google API**。

项目架构参考 [burakdede/aisw](https://github.com/burakdede/aisw) 的纯离线凭据快照设计，交互参考 [missuo/agyx](https://github.com/missuo/agyx) 的菜单栏浮窗体验；全部代码仅依赖 Go 标准库与操作系统原生 API，**0 第三方依赖、0 网络包导入**。

<p align="center">
  <table>
    <tr>
      <td align="center"><img src="assets/screenshots/panel-zh-dark.png" width="360" alt="agysw Windows 11 系统托盘浮窗深色模式"><br/><sub><b>Windows 11 托盘浮窗（深色）</b></sub></td>
      <td align="center"><img src="assets/screenshots/panel-zh-light.png" width="360" alt="agysw Windows 11 系统托盘浮窗浅色模式"><br/><sub><b>Windows 11 托盘浮窗（浅色）</b></sub></td>
    </tr>
  </table>
</p>

## 为什么选择 agysw？（横向对比）

市面上绝大多数 Antigravity 多账号工具都会扫描官方 `agy` 二进制提取 Google 内置 OAuth `client_id`/`client_secret`，在第三方程序里直连未公开配额接口（`daily-cloudcode-pa.googleapis.com`）甚至搭建本地反代——这明确踩中了 Google Antigravity 服务条款关于“禁止在官方运行时之外使用 OAuth 凭证”的红线。**`agysw` 刻意不做配额查询、不做反代、不发任何网络请求**，把所有登录与请求 100% 留给原版官方客户端。

| 工具 | 支持平台 | 网络请求 | 提取官方 OAuth 密钥 | 本地反代 | 同步 CLI + 桌面端 | 原生托盘 / 菜单栏 UI |
| :--- | :--- | :---: | :---: | :---: | :---: | :--- |
| **agysw**（本项目） | **Windows / macOS / Linux** | **0（CI 自动强制校验）** | **否** | **否** | **是** | **Windows 11 Fluent 浮窗**（约 3 MB） |
| [burakdede/aisw](https://github.com/burakdede/aisw) | Windows / macOS / Linux | 0 | 否 | 否 | 仅 CLI | 无（纯 CLI） |
| [missuo/agyx](https://github.com/missuo/agyx) | 仅 macOS 15+ | 有（OAuth + 查配额） | 是（扫描 `agy`） | 否 | 仅 CLI | macOS 菜单栏 |
| 各类反代 / 管理器套件 | Windows / macOS / Linux | 有（OAuth + 配额 + 转发） | 是 | 是 | 不一 | Tauri / Electron |

## 核心特性

- **100% 纯离线、零第三方依赖**：全项目不导入 `net`、`net/http` 或 `crypto/tls`。每次 GitHub Actions CI 都会自动校验依赖树，只要出现任何网络包或外部模块即直接失败。
- **CLI 与桌面端同步切换**：写入共享的系统密钥环槽位（`gemini` / `antigravity`），同步 CLI `~/.gemini/antigravity-cli/settings.json`（自动区分个人账号与 GCP 项目模式）以及桌面端 `app_storage.json` 与 `credential-user-scope`。
- **桌面端优雅重启**：切换时若桌面端正在运行，先礼貌关闭窗口（Windows 发送 `WM_CLOSE`，macOS/Linux 发送 `SIGTERM`），等待内置 `language_server` 完全退出后再原子同步并自动重启（可在选项里关闭，或 CLI 传 `--no-relaunch`）。
- **自动回存刷新后的 Token 与滚动备份**：从账号 A 切到账号 B 前，自动把官方客户端在后台为账号 A 刷新过的新鲜 Token 回存到保险库，并在写入前自动做加密滚动备份；写失败自动回滚。
- **原生 Windows 11 系统托盘浮窗（`agysw-tray.exe`）**：
  - 约 3 MB 独立原生 Win32 程序，无 Electron、无 WebView2，秒开低内存。
  - 自动跟随 Windows 11 深色/浅色主题，原生 DWM 圆角阴影与高 DPI ClearType 锐利字体。
  - 后台纯本地监听（仅查系统凭据时间戳），支持类似 `agyx` 的账号锁定（防旧 `agy` 终端后台刷新覆写）与新登录账号自动导入。
  - 原生支持**中英双语实时切换**、默认邮箱脱敏（`al*****en@gmail.com`）、卡片右键快捷管理（改别名 / 锁定 / 移除）与开机自启。
- **三端原生凭据保险库**：
  - **Windows**：Windows 凭据管理器（完全匹配 `zalando/go-keyring` 的 `gemini:antigravity` UTF-8 原始格式）+ DPAPI 加密回退与备份。
  - **macOS**：通过 `/usr/bin/security` 标准输入操作 macOS 钥匙串（`go-keyring-base64:` 格式，不弹钥匙串授权弹窗、不泄露命令行参数）。
  - **Linux**：支持 Secret Service（`secret-tool` 兼容 GNOME Keyring / KWallet），无桌面环境下自动透明回退到 `0600` 本地文件。

## 快速安装

### Windows（PowerShell 一键安装 CLI + 托盘界面）

```powershell
irm https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.ps1 | iex
```

或直接前往 [GitHub Releases](https://github.com/aoxzh/agysw/releases) 下载 `agysw-*-windows-amd64.zip` / `windows-arm64.zip`。

### macOS & Linux（一键安装 CLI）

```bash
curl -fsSL https://raw.githubusercontent.com/aoxzh/agysw/main/scripts/install.sh | bash
```

或前往 [GitHub Releases](https://github.com/aoxzh/agysw/releases) 下载对应平台的 `.tar.gz` 压缩包。

### 本地源码编译（Go 1.24+）

```powershell
# Windows（编译 dist\agysw.exe 与 dist\agysw-tray.exe，加 -Install 自动安装并写入用户 PATH）
.\build.ps1 -Install
```

```bash
# macOS / Linux
go build -trimpath -ldflags="-s -w" -o agysw ./cmd/agysw
```

## 上手使用

### 1. 导入 / 添加账号（全程走官方登录）

**方式一：直接导入当前已登录账号**
```bash
# 在官方 Antigravity 桌面端或 agy 登录账号 A 后运行：
agysw capture --alias work
```

**方式二：通过 `agysw add` 调用官方 `agy` 添加新账号**
```bash
agysw add --alias personal
```
`agysw add` 会先备份原账号、临时清空槽位、启动**原版官方 `agy`** 走浏览器登录流程，退出 `agy` 后自动保存到保险库；若中途取消，会自动无损恢复原账号。

### 2. 一键切换

```bash
agysw ls                         # 列出已保存账号 (* 为当前生效，加 --full 显示完整邮箱)
agysw use work                   # 同步切换 CLI 与桌面端到 work（简写：agysw work）
agysw next                       # 快速切换到下一个账号
agysw use work --no-relaunch     # 仅切换凭据，不重启正在运行的桌面端
agysw use work --cli-only        # 仅更新共享凭据与 CLI settings.json
agysw alias work company         # 修改别名（省略第二个参数则清除）
agysw rm company                 # 从 agysw 移除（不会登出官方客户端当前会话）
agysw status                     # 查看当前账号、锁定状态、桌面端状态与目录路径
agysw pin on|off                 # 开启/关闭账号锁定守护
agysw lang auto|en|zh            # 切换 CLI 与托盘界面语言
agysw tray                       # 启动 Windows 11 系统托盘浮窗
```

## 自己动手验证“零网络 / 零依赖”

无需轻信说明，拉取源码后直接用三条命令即可复现验证：

```bash
# 1. 验证只有本地模块，没有任何第三方 Go 依赖
go list -m all

# 2. 验证整个依赖树中不含任何 net / net/http / crypto/tls 包（输出应为空）
go list -f '{{range .Deps}}{{println .}}{{end}}' ./... | sort -u | grep -E '^(net($|/)|crypto/tls)'

# 3. 运行全套隔离测试（绝不修改本机真实凭据或运行中的 Antigravity 进程）
go test -v ./...
```

## 常见问题（FAQ）

### `agysw` 安全吗？会不会把我的 Google OAuth Token 发到别的地方？
不会。`agysw` **完全没有网络代码**（连 Go 标准库的 `net` / `net/http` 都没导入）、**没有第三方依赖**、**没有后台静默自动更新**。所有账号凭据仅保存在操作系统原生凭据库（Windows 凭据管理器 / DPAPI、macOS 钥匙串、Linux Secret Service）中。详见 [SECURITY.md](SECURITY.md)。

### 使用 `agysw` 会违反 Google Antigravity 政策吗？
Google [Antigravity 服务条款](https://antigravity.google/terms) 明确禁止在官方运行时之外直接使用 Antigravity OAuth Token、禁止反代、禁止多人共享/拼车。与市面上的配额监控器和反代工具不同，`agysw` **绝不提取官方 OAuth 密钥、绝不自己刷新 Token、绝不向 Google 发请求**，所有登录与推理请求 100% 在未修改的官方客户端内完成。请仅用于管理你自己合法拥有的账号，不要进行高频自动化轮换以规避使用限额。

### 为什么不做“实时查看每个账号剩余额度（5 小时 / 周配额）”？
要查看未登录账号的实时额度，第三方程序就必须拿着 OAuth Token 在官方运行时之外直连 Google 内部接口（`daily-cloudcode-pa.googleapis.com`），这会直接触犯服务条款。`agysw` 主动舍弃该功能以换取 100% 离线与纯净合规；切号后直接用官方的 `agy /usage` 或在桌面端里查看额度即可。

### 它是如何同时切换 `agy` CLI 和 Antigravity 桌面端的？
Antigravity 2.x 的 CLI 与桌面端底层共用同一套系统密钥环槽位（`gemini` / `antigravity`）。切换时，`agysw` 会原子更新共享凭据槽位、同步 CLI `settings.json`（个人号与 GCP 按量项目配置）、清理旧的 `credential-user-scope`、更新桌面端 `app_storage.json` 登录元数据，并在桌面端运行时按需优雅重启，让内置 `language_server` 立刻加载新账号。

### 支持哪些操作系统？
`agysw` CLI 原生零 CGO 编译支持 **Windows（amd64 / arm64）**、**macOS（arm64 / amd64）** 与 **Linux（amd64 / arm64）**；原生 Windows 11 Fluent 风格系统托盘浮窗（`agysw-tray.exe`）专为 **Windows 10/11** 打造。

## 开源协议

[MIT](LICENSE)
