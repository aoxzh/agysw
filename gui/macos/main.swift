import AppKit
import CryptoKit
import Darwin
import Foundation
import ServiceManagement
import SwiftUI

// MARK: - Models (mirrors `agysw state --json` & `agysw update --check --json`)

struct SettingsModel: Codable, Sendable, Equatable {
    var keep_pinned: Bool
    var relaunch_desktop: Bool
    var mask_emails: Bool
    var language: String
}

struct AccountModel: Codable, Identifiable, Equatable, Sendable {
    var id: String
    var email: String
    var alias: String?
    var auth_method: String?
    var project_id: String?

    func displayEmail(mask: Bool) -> String {
        guard !email.isEmpty else { return id }
        return mask ? maskEmail(email) : email
    }

    func label(mask: Bool) -> String {
        if let a = alias, !a.trimmingCharacters(in: .whitespaces).isEmpty {
            return a
        }
        return displayEmail(mask: mask)
    }

    var initial: String {
        let src = (alias?.isEmpty == false ? alias! : email)
        for ch in src where ch.isLetter || ch.isNumber {
            return String(ch).uppercased()
        }
        return "A"
    }
}

struct StateSnapshot: Codable, Sendable, Equatable {
    var version: String
    var lang: String
    var config_dir: String
    var live_id: String
    var live_email: String
    var live_unknown: Bool
    var pinned_id: String
    var settings: SettingsModel
    var desktop_installed: Bool
    var desktop_running: Bool
    var accounts: [AccountModel]
}

struct UpdateInfo: Codable, Sendable, Equatable {
    var current_version: String
    var latest_version: String
    var tag_name: String
    var available: Bool
    var release_url: String
    var asset_name: String
    var asset_url: String
    var checksums_url: String
}

struct WatchEvent: Codable, Sendable {
    var Kind: String?
    var Account: AccountModel?
}

func maskEmail(_ email: String) -> String {
    guard let at = email.lastIndex(of: "@") else { return email }
    let local = Array(email[..<at])
    let domain = email[at...]
    switch local.count {
    case 0: return email
    case 1...2: return String(local.prefix(1)) + "*****" + domain
    case 3...4: return String(local.prefix(1)) + "*****" + String(local.suffix(1)) + domain
    default: return String(local.prefix(2)) + "*****" + String(local.suffix(2)) + domain
    }
}

func bundledVersionString() -> String {
    (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String) ?? "0.2.2"
}

// MARK: - CLI Bridge

struct CLIResult: Sendable {
    let code: Int32
    let stdout: Data
    let stderr: String

    var stdoutText: String {
        String(decoding: stdout, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var combinedErrorText: String {
        if !stderr.isEmpty && !stdoutText.isEmpty && stderr != stdoutText {
            return "\(stderr)\n\n\(stdoutText)"
        }
        return stderr.isEmpty ? stdoutText : stderr
    }
}

enum AgyswCLI {
    static func binaryPath() -> String? {
        let selfPath = Bundle.main.executableURL?.resolvingSymlinksInPath().path
        if let bundledURL = Bundle.main.executableURL?.deletingLastPathComponent().appendingPathComponent("agysw") {
            let bundled = bundledURL.resolvingSymlinksInPath().path
            // Never allow recursive self-execution (e.g. APFS case-insensitive collision).
            if FileManager.default.isExecutableFile(atPath: bundled),
               bundled.lowercased() != selfPath?.lowercased() {
                return bundled
            }
        }
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        for p in ["\(home)/.local/bin/agysw", "/opt/homebrew/bin/agysw", "/usr/local/bin/agysw"] {
            if FileManager.default.isExecutableFile(atPath: p),
               p.lowercased() != selfPath?.lowercased() {
                return p
            }
        }
        return nil
    }

    static func run(_ args: [String]) -> CLIResult {
        guard let bin = binaryPath() else {
            return CLIResult(code: -1, stdout: Data(), stderr: "agysw CLI binary not found inside Agysw.app or PATH")
        }
        return runExecutable(bin, args: args)
    }

    static func runExecutable(_ path: String, args: [String]) -> CLIResult {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: path)
        proc.arguments = args
        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe
        do {
            try proc.run()
        } catch {
            return CLIResult(code: -1, stdout: Data(), stderr: error.localizedDescription)
        }
        let out = outPipe.fileHandleForReading.readDataToEndOfFile()
        let err = errPipe.fileHandleForReading.readDataToEndOfFile()
        proc.waitUntilExit()
        return CLIResult(
            code: proc.terminationStatus,
            stdout: out,
            stderr: String(decoding: err, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        )
    }
}

// MARK: - ViewModel

@MainActor
final class SwitcherStore: ObservableObject {
    @Published var state: StateSnapshot?
    @Published var isLoading: Bool = true
    @Published var loadError: String?
    @Published var busyText: String?
    @Published var flashText: String?
    @Published var updateInfo: UpdateInfo?
    @Published var hoveredID: String?
    @Published var maxListHeight: CGFloat = 320

    var isPresentingModal: Bool = false
    var onStatusChange: (() -> Void)?
    var onLayoutNeedsUpdate: (() -> Void)?

    var isZH: Bool {
        if let lang = state?.lang {
            return lang == "zh"
        }
        return Locale.preferredLanguages.first?.lowercased().hasPrefix("zh") == true
    }

    func t(_ en: String, _ zh: String) -> String { isZH ? zh : en }

    private func notifyLayout() {
        DispatchQueue.main.async { [weak self] in
            self?.onLayoutNeedsUpdate?()
        }
    }

    func refresh() {
        if state == nil {
            isLoading = true
            notifyLayout()
        }
        Task.detached {
            let r = AgyswCLI.run(["state", "--json"])
            let decoded: StateSnapshot?
            let errMsg: String?
            if r.code != 0 {
                decoded = nil
                errMsg = r.stderr.isEmpty ? "agysw state exited with code \(r.code)" : r.stderr
            } else {
                do {
                    decoded = try JSONDecoder().decode(StateSnapshot.self, from: r.stdout)
                    errMsg = nil
                } catch {
                    decoded = nil
                    errMsg = "Failed to parse state JSON: \(error.localizedDescription)"
                }
            }
            await MainActor.run {
                self.isLoading = false
                if let decoded {
                    self.state = decoded
                    self.loadError = nil
                    self.onStatusChange?()
                } else {
                    self.loadError = errMsg
                }
                self.notifyLayout()
            }
        }
    }

    func setFlash(_ text: String) {
        flashText = text
        notifyLayout()
        Task {
            try? await Task.sleep(for: .seconds(2.8))
            if self.flashText == text {
                self.flashText = nil
                self.notifyLayout()
            }
        }
    }

    func switchTo(_ account: AccountModel, force: Bool = false) {
        guard busyText == nil else { return }
        let alreadyActive = !force && account.id == state?.live_id
        let mask = state?.settings.mask_emails ?? true
        let label = account.label(mask: mask)

        busyText = alreadyActive
            ? t("Refreshing active account...", "正在刷新当前账号状态...")
            : t("Switching account...", "正在切换账号...")
        notifyLayout()

        let acctID = account.id
        let args = force ? ["use", acctID, "--force"] : ["use", acctID]
        Task.detached {
            let r = AgyswCLI.run(args)
            await MainActor.run {
                self.busyText = nil
                self.refresh()
                if r.code == 0 {
                    if alreadyActive {
                        self.setFlash(self.t("Already active · refreshed", "当前已是生效账号 · 已刷新"))
                    } else if force {
                        self.setFlash(self.t("Re-applied \(label)", "已重新应用 \(label)"))
                    } else {
                        self.setFlash(self.t("Switched to \(label)", "已切换至 \(label)"))
                    }
                } else {
                    self.showError(
                        self.t("Switch failed or partially completed", "切换失败或部分步骤未完成"),
                        r.combinedErrorText
                    )
                }
            }
        }
    }

    func captureLive() {
        guard busyText == nil else { return }
        busyText = t("Capturing...", "正在导入...")
        notifyLayout()
        Task.detached {
            let r = AgyswCLI.run(["capture"])
            await MainActor.run {
                self.busyText = nil
                self.refresh()
                if r.code == 0 {
                    self.setFlash(self.t("Account saved", "已导入当前账号"))
                } else {
                    self.showError(self.t("Capture failed", "导入失败"), r.combinedErrorText)
                }
            }
        }
    }

    func addViaOfficialTerminal() {
        guard let rawBin = AgyswCLI.binaryPath() else {
            showError(t("Cannot launch login", "无法启动登录"), t("Bundled agysw CLI not found.", "未找到内置的 agysw CLI。"))
            return
        }
        let bin = rawBin.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
        let script = """
        tell application "Terminal"
            activate
            do script "\\"\(bin)\\" add"
        end tell
        """
        Task.detached {
            let r = AgyswCLI.runExecutable("/usr/bin/osascript", args: ["-e", script])
            if r.code != 0 {
                await MainActor.run {
                    self.showError(self.t("Failed to open Terminal", "无法打开终端"), r.combinedErrorText)
                }
            }
        }
    }

    func setAlias(for account: AccountModel) {
        let mask = state?.settings.mask_emails ?? true
        let alert = NSAlert()
        alert.messageText = t("Set Account Alias", "设置账号别名")
        alert.informativeText = t(
            "Short name for \(account.displayEmail(mask: mask)) (empty to clear):",
            "为 \(account.displayEmail(mask: mask)) 设置简称（留空则清除）："
        )
        let field = NSTextField(string: account.alias ?? "")
        field.frame = NSRect(x: 0, y: 0, width: 250, height: 24)
        alert.accessoryView = field
        alert.addButton(withTitle: t("Save", "保存"))
        alert.addButton(withTitle: t("Cancel", "取消"))

        isPresentingModal = true
        NSApp.activate(ignoringOtherApps: true)
        let resp = alert.runModal()
        isPresentingModal = false
        guard resp == .alertFirstButtonReturn else { return }

        let val = field.stringValue.trimmingCharacters(in: .whitespaces)
        let acctID = account.id
        let args = val.isEmpty ? ["alias", acctID, "--clear"] : ["alias", acctID, val]
        Task.detached {
            let r = AgyswCLI.run(args)
            await MainActor.run {
                self.refresh()
                if r.code == 0 {
                    self.setFlash(val.isEmpty ? self.t("Alias cleared", "已清除别名") : self.t("Alias updated", "别名已更新"))
                } else {
                    self.showError(self.t("Failed to update alias", "设置别名失败"), r.combinedErrorText)
                }
            }
        }
    }

    func pin(_ account: AccountModel) {
        let acctID = account.id
        let mask = state?.settings.mask_emails ?? true
        let label = account.label(mask: mask)
        Task.detached {
            let r = AgyswCLI.run(["pin", acctID])
            await MainActor.run {
                self.refresh()
                if r.code == 0 {
                    self.setFlash(self.t("Pinned \(label)", "已锁定 \(label)"))
                } else {
                    self.showError(self.t("Failed to pin account", "锁定账号失败"), r.combinedErrorText)
                }
            }
        }
    }

    func remove(_ account: AccountModel) {
        let mask = state?.settings.mask_emails ?? true
        let label = account.label(mask: mask)
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = t("Remove \(label)?", "移除「\(label)」？")
        alert.informativeText = t(
            "Your active official Antigravity session will not be signed out.",
            "这不会登出官方客户端当前的会话。"
        )
        alert.addButton(withTitle: t("Remove", "移除"))
        alert.addButton(withTitle: t("Cancel", "取消"))

        isPresentingModal = true
        NSApp.activate(ignoringOtherApps: true)
        let resp = alert.runModal()
        isPresentingModal = false
        guard resp == .alertFirstButtonReturn else { return }

        let acctID = account.id
        Task.detached {
            let r = AgyswCLI.run(["rm", acctID])
            await MainActor.run {
                self.refresh()
                if r.code == 0 {
                    self.setFlash(self.t("Removed \(label)", "已移除 \(label)"))
                } else {
                    self.showError(self.t("Failed to remove account", "移除账号失败"), r.combinedErrorText)
                }
            }
        }
    }

    func setConfig(_ key: String, _ value: String) {
        Task.detached {
            let r = AgyswCLI.run(["config", "set", key, value])
            await MainActor.run {
                self.refresh()
                if r.code != 0 {
                    self.showError(self.t("Failed to save setting", "保存设置失败"), r.combinedErrorText)
                }
            }
        }
    }

    func watchTick() {
        guard busyText == nil else { return }
        Task.detached {
            let r = AgyswCLI.run(["watch-once", "--json"])
            guard r.code == 0,
                  let ev = try? JSONDecoder().decode(WatchEvent.self, from: r.stdout),
                  let kind = ev.Kind, !kind.isEmpty else { return }
            await MainActor.run {
                self.refresh()
            }
        }
    }

    func checkForUpdates(manual: Bool) {
        if manual {
            busyText = t("Checking GitHub Releases...", "正在检查 GitHub 新版本...")
            notifyLayout()
        }
        Task.detached {
            let r = AgyswCLI.run(["update", "--check", "--json"])
            let info = r.code == 0 ? try? JSONDecoder().decode(UpdateInfo.self, from: r.stdout) : nil
            await MainActor.run {
                if manual {
                    self.busyText = nil
                    self.notifyLayout()
                }
                guard let info else {
                    if manual { self.showError(self.t("Update check failed", "检查更新失败"), r.combinedErrorText) }
                    return
                }
                self.updateInfo = info
                self.notifyLayout()
                if !info.available {
                    if manual {
                        self.setFlash(self.t("Up to date (v\(info.current_version))", "已是最新版本 (v\(info.current_version))"))
                    }
                    return
                }
                if manual {
                    self.promptAndInstallUpdate(info)
                }
            }
        }
    }

    func promptAndInstallUpdate(_ info: UpdateInfo) {
        let alert = NSAlert()
        alert.messageText = t("Update Agysw", "更新 Agysw")
        alert.informativeText = t(
            "A new version v\(info.latest_version) is available (current: v\(info.current_version)).\n\nDownload from GitHub Releases, verify SHA-256, and update seamlessly now?\nYour saved accounts and logins will not be affected.",
            "发现新版本 v\(info.latest_version)（当前版本: v\(info.current_version)）。\n\n是否从 GitHub Releases 下载、校验 SHA-256 并立即无感更新重启？\n您已保存的账号和登录凭证不会受任何影响。"
        )
        alert.addButton(withTitle: t("Update Now", "立即更新"))
        alert.addButton(withTitle: t("Later", "稍后"))

        isPresentingModal = true
        NSApp.activate(ignoringOtherApps: true)
        let resp = alert.runModal()
        isPresentingModal = false
        guard resp == .alertFirstButtonReturn else { return }

        busyText = t("Updating to v\(info.latest_version)...", "正在无感更新至 v\(info.latest_version)...")
        notifyLayout()
        let bundleURL = Bundle.main.bundleURL
        let isAppBundle = bundleURL.pathExtension == "app"

        Task.detached {
            do {
                if isAppBundle {
                    try await Self.updateMacAppBundle(tag: info.tag_name, version: info.latest_version, currentBundle: bundleURL)
                    await MainActor.run {
                        NSApp.terminate(nil)
                    }
                } else {
                    let r = AgyswCLI.run(["update", "--yes"])
                    await MainActor.run {
                        self.busyText = nil
                        self.notifyLayout()
                        if r.code == 0 {
                            self.setFlash(self.t("Updated to v\(info.latest_version)", "已更新至 v\(info.latest_version)"))
                        } else {
                            self.showError(self.t("Update failed", "更新失败"), r.combinedErrorText)
                        }
                    }
                }
            } catch {
                await MainActor.run {
                    self.busyText = nil
                    self.notifyLayout()
                    self.showError(self.t("Update failed", "更新失败"), error.localizedDescription)
                }
            }
        }
    }

    nonisolated static func updateMacAppBundle(tag: String, version: String, currentBundle: URL) async throws {
        let parentDir = currentBundle.deletingLastPathComponent().path
        guard FileManager.default.isWritableFile(atPath: parentDir) else {
            throw NSError(domain: "agysw", code: 10, userInfo: [
                NSLocalizedDescriptionKey: "Cannot write to \(parentDir). Move Agysw.app to a writable Applications folder or update manually."
            ])
        }

        let base = "https://github.com/aoxzh/agysw/releases/download/\(tag)/"
        let zipName = "Agysw-\(version)-macos-universal.zip"
        guard let sumURL = URL(string: base + "SHA256SUMS.txt"),
              let zipURL = URL(string: base + zipName) else {
            throw NSError(domain: "agysw", code: 1, userInfo: [NSLocalizedDescriptionKey: "Invalid GitHub Release URL"])
        }

        let (sumData, sumResp) = try await URLSession.shared.data(from: sumURL)
        if let http = sumResp as? HTTPURLResponse, http.statusCode != 200 {
            throw NSError(domain: "agysw", code: 11, userInfo: [NSLocalizedDescriptionKey: "Failed to download SHA256SUMS.txt (HTTP \(http.statusCode))"])
        }
        let sumText = String(decoding: sumData, as: UTF8.self)
        var expectedHash: String?
        for line in sumText.split(separator: "\n") {
            let parts = line.split(whereSeparator: { $0 == " " || $0 == "\t" })
            if parts.count >= 2 && String(parts[1]).trimmingCharacters(in: CharacterSet(charactersIn: "*")).hasSuffix(zipName) {
                expectedHash = String(parts[0]).lowercased()
                break
            }
        }
        guard let expectedHash else {
            throw NSError(domain: "agysw", code: 2, userInfo: [NSLocalizedDescriptionKey: "Missing SHA-256 entry for \(zipName)"])
        }

        let (zipData, zipResp) = try await URLSession.shared.data(from: zipURL)
        if let http = zipResp as? HTTPURLResponse, http.statusCode != 200 {
            throw NSError(domain: "agysw", code: 12, userInfo: [NSLocalizedDescriptionKey: "Failed to download \(zipName) (HTTP \(http.statusCode))"])
        }
        let actualHash = SHA256.hash(data: zipData).map { String(format: "%02x", $0) }.joined()
        guard actualHash == expectedHash else {
            throw NSError(domain: "agysw", code: 3, userInfo: [NSLocalizedDescriptionKey: "SHA-256 verification failed"])
        }

        let tmp = FileManager.default.temporaryDirectory.appendingPathComponent("agysw-upd-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: tmp, withIntermediateDirectories: true)
        var handoffStarted = false
        defer {
            if !handoffStarted {
                try? FileManager.default.removeItem(at: tmp)
            }
        }

        let zipFile = tmp.appendingPathComponent(zipName)
        try zipData.write(to: zipFile)

        let unzipRes = AgyswCLI.runExecutable("/usr/bin/ditto", args: ["-x", "-k", zipFile.path, tmp.path])
        guard unzipRes.code == 0 else {
            throw NSError(domain: "agysw", code: 4, userInfo: [
                NSLocalizedDescriptionKey: "Failed to extract update archive: \(unzipRes.combinedErrorText)"
            ])
        }

        let newApp = tmp.appendingPathComponent("Agysw.app")
        let newTrayBin = newApp.appendingPathComponent("Contents/MacOS/agysw-tray")
        let newCLIBin = newApp.appendingPathComponent("Contents/MacOS/agysw")
        guard FileManager.default.fileExists(atPath: newApp.path),
              FileManager.default.isExecutableFile(atPath: newTrayBin.path),
              FileManager.default.isExecutableFile(atPath: newCLIBin.path) else {
            throw NSError(domain: "agysw", code: 5, userInfo: [
                NSLocalizedDescriptionKey: "Extracted Agysw.app is incomplete (missing agysw-tray or agysw binary)"
            ])
        }

        // Verify the extracted CLI runs cleanly before touching the installed app bundle.
        let verRes = AgyswCLI.runExecutable(newCLIBin.path, args: ["--version"])
        guard verRes.code == 0 && verRes.stdoutText.hasPrefix("agysw ") else {
            throw NSError(domain: "agysw", code: 6, userInfo: [
                NSLocalizedDescriptionKey: "Extracted Agysw.app failed integrity check: \(verRes.combinedErrorText)"
            ])
        }

        // Rollback-capable atomic replacement: move old bundle to backup, move verified new bundle in,
        // launch new bundle, and restore backup if either move or launch fails.
        let pid = ProcessInfo.processInfo.processIdentifier
        let dst = currentBundle.path.replacingOccurrences(of: "'", with: "'\\''")
        let src = newApp.path.replacingOccurrences(of: "'", with: "'\\''")
        let tmpEsc = tmp.path.replacingOccurrences(of: "'", with: "'\\''")
        let script = """
        i=0; while kill -0 \(pid) 2>/dev/null && [ $i -lt 100 ]; do sleep 0.1; i=$((i+1)); done
        BACKUP='\(dst)'.old.$$
        if mv '\(dst)' "$BACKUP"; then
          if mv '\(src)' '\(dst)'; then
            if open -n '\(dst)'; then
              rm -rf "$BACKUP"
            else
              rm -rf '\(dst)'
              mv "$BACKUP" '\(dst)'
              open -n '\(dst)'
            fi
          else
            mv "$BACKUP" '\(dst)'
            open -n '\(dst)'
          fi
        fi
        rm -rf '\(tmpEsc)'
        """
        let swapper = Process()
        swapper.executableURL = URL(fileURLWithPath: "/bin/sh")
        swapper.arguments = ["-c", script]
        try swapper.run()
        handoffStarted = true
    }

    func showError(_ title: String, _ msg: String) {
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = title
        alert.informativeText = msg.isEmpty ? t("Unknown error", "未知错误") : msg
        isPresentingModal = true
        NSApp.activate(ignoringOtherApps: true)
        alert.runModal()
        isPresentingModal = false
    }
}

// MARK: - SwiftUI Flyout View

struct FlyoutView: View {
    @ObservedObject var store: SwitcherStore

    private let avatarColors: [(Color, Color)] = [
        (Color(red: 0.23, green: 0.51, blue: 0.96), Color(red: 0.15, green: 0.39, blue: 0.92)),
        (Color(red: 0.06, green: 0.73, blue: 0.51), Color(red: 0.02, green: 0.59, blue: 0.41)),
        (Color(red: 0.55, green: 0.36, blue: 0.96), Color(red: 0.43, green: 0.16, blue: 0.85)),
        (Color(red: 0.05, green: 0.65, blue: 0.91), Color(red: 0.01, green: 0.52, blue: 0.78)),
        (Color(red: 0.96, green: 0.62, blue: 0.04), Color(red: 0.85, green: 0.47, blue: 0.02)),
        (Color(red: 0.93, green: 0.28, blue: 0.60), Color(red: 0.86, green: 0.15, blue: 0.47)),
    ]

    private func gradientFor(_ seed: String) -> LinearGradient {
        let sum = seed.unicodeScalars.reduce(0) { ($0 &* 31) &+ Int($1.value) }
        let pair = avatarColors[abs(sum) % avatarColors.count]
        return LinearGradient(colors: [pair.0, pair.1], startPoint: .top, endPoint: .bottom)
    }

    var body: some View {
        let s = store.state
        let mask = s?.settings.mask_emails ?? true
        let accounts = s?.accounts ?? []

        VStack(alignment: .leading, spacing: 12) {
            // Header
            HStack(spacing: 10) {
                if let iconPath = Bundle.main.path(forResource: "icon", ofType: "png"),
                   let img = NSImage(contentsOfFile: iconPath) {
                    Image(nsImage: img)
                        .resizable()
                        .frame(width: 34, height: 34)
                        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(store.t("Antigravity Accounts", "Antigravity 账号切换"))
                        .font(.system(size: 14, weight: .semibold))
                    HStack(spacing: 5) {
                        Circle()
                            .fill(statusDotColor)
                            .frame(width: 7, height: 7)
                        Text(subtitleText)
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                }
                Spacer()
                Button { store.refresh() } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 12, weight: .medium))
                        .frame(width: 26, height: 26)
                }
                .buttonStyle(.borderless)
                .help(store.t("Refresh", "刷新"))

                Menu {
                    Toggle(store.t("Auto-relaunch Desktop on switch", "切换时自动重启桌面端"), isOn: Binding(
                        get: { s?.settings.relaunch_desktop ?? true },
                        set: { store.setConfig("relaunch_desktop", $0 ? "true" : "false") }
                    ))
                    Toggle(store.t("Keep chosen account pinned", "锁定所选账号 (防后台覆写)"), isOn: Binding(
                        get: { s?.settings.keep_pinned ?? true },
                        set: { store.setConfig("keep_pinned", $0 ? "true" : "false") }
                    ))
                    Toggle(store.t("Hide email addresses", "隐藏完整邮箱地址"), isOn: Binding(
                        get: { s?.settings.mask_emails ?? true },
                        set: { store.setConfig("mask_emails", $0 ? "true" : "false") }
                    ))
                    if #available(macOS 13.0, *) {
                        Toggle(store.t("Open at Login", "开机自动启动"), isOn: Binding(
                            get: { SMAppService.mainApp.status == .enabled },
                            set: { enable in
                                do {
                                    if enable {
                                        try SMAppService.mainApp.register()
                                    } else {
                                        try SMAppService.mainApp.unregister()
                                    }
                                } catch {
                                    store.showError(
                                        store.t("Login item update failed", "开机自启设置失败"),
                                        error.localizedDescription
                                    )
                                }
                            }
                        ))
                    }
                    Divider()
                    Menu(store.t("Language / 语言", "语言 / Language")) {
                        Button(store.t("Auto (System)", "跟随系统")) { store.setConfig("language", "auto") }
                        Button("English") { store.setConfig("language", "en") }
                        Button("简体中文") { store.setConfig("language", "zh") }
                    }
                    Button(store.t("Open Config Folder", "打开配置目录")) {
                        if let dir = s?.config_dir {
                            NSWorkspace.shared.open(URL(fileURLWithPath: dir))
                        }
                    }
                    Divider()
                    Button(updateMenuLabel) { store.checkForUpdates(manual: true) }
                    Text("agysw v\(s?.version ?? bundledVersionString())")
                    Divider()
                    Button(store.t("Quit Agysw", "退出 Agysw")) { NSApp.terminate(nil) }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 12, weight: .medium))
                        .frame(width: 26, height: 26)
                }
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                .frame(width: 26, height: 26)
            }

            // Inline error banner when a refresh fails after state was previously loaded
            if let err = store.loadError, s != nil {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(.orange)
                        .font(.system(size: 12))
                    Text(err)
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                    Spacer(minLength: 4)
                    Button(store.t("Retry", "重试")) { store.refresh() }
                        .font(.system(size: 11, weight: .semibold))
                        .buttonStyle(.borderless)
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 8)
                .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.orange.opacity(0.12)))
                .overlay(RoundedRectangle(cornerRadius: 9, style: .continuous).stroke(Color.orange.opacity(0.35), lineWidth: 1))
            }

            // Accounts / Loading / Load Error / Empty states
            if store.isLoading && s == nil {
                HStack(spacing: 10) {
                    ProgressView()
                        .controlSize(.small)
                    Text(store.t("Loading saved accounts...", "正在读取账号状态..."))
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 22)
                .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.primary.opacity(0.05)))
            } else if let err = store.loadError, s == nil {
                VStack(spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.system(size: 18))
                        .foregroundStyle(.orange)
                    Text(store.t("Failed to load account state", "读取账号状态失败"))
                        .font(.system(size: 13, weight: .semibold))
                    Text(err)
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .lineLimit(3)
                    Button { store.refresh() } label: {
                        Text(store.t("Retry", "重试"))
                            .font(.system(size: 12, weight: .semibold))
                            .padding(.horizontal, 14)
                            .padding(.vertical, 5)
                            .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Color.accentColor.opacity(0.18)))
                    }
                    .buttonStyle(.plain)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 16)
                .padding(.horizontal, 12)
                .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.orange.opacity(0.08)))
                .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).stroke(Color.orange.opacity(0.3), lineWidth: 1))
            } else if accounts.isEmpty {
                VStack(spacing: 4) {
                    Text(store.t("No saved accounts yet", "暂无已保存账号"))
                        .font(.system(size: 13, weight: .semibold))
                    Text(store.t("Click Capture to save your signed-in account, or Add.", "点击「导入当前」保存已登录账号，或点击「添加新账号」。"))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 18)
                .padding(.horizontal, 12)
                .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.primary.opacity(0.05)))
            } else if accounts.count <= 5 {
                VStack(spacing: 8) {
                    ForEach(accounts) { acc in
                        accountCard(
                            acc,
                            active: acc.id == s?.live_id,
                            pinned: (s?.settings.keep_pinned ?? false) && acc.id == s?.pinned_id,
                            mask: mask
                        )
                    }
                }
            } else {
                ScrollView(.vertical, showsIndicators: true) {
                    VStack(spacing: 8) {
                        ForEach(accounts) { acc in
                            accountCard(
                                acc,
                                active: acc.id == s?.live_id,
                                pinned: (s?.settings.keep_pinned ?? false) && acc.id == s?.pinned_id,
                                mask: mask
                            )
                        }
                    }
                    .padding(.trailing, 2)
                }
                .frame(height: store.maxListHeight)
            }

            // Unregistered live account banner
            if s?.live_unknown == true, let email = s?.live_email {
                let disp = mask ? maskEmail(email) : email
                Button { store.captureLive() } label: {
                    Text(store.t("+ Save active account (\(disp))", "+ 导入当前已登录账号 (\(disp))"))
                        .font(.system(size: 12, weight: .medium))
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 9)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.accentColor.opacity(0.14)))
                }
                .buttonStyle(.plain)
            }

            // Update available banner
            if let upd = store.updateInfo, upd.available {
                Button { store.promptAndInstallUpdate(upd) } label: {
                    Text(store.t("↑ Update available: v\(upd.latest_version) — Click to update", "↑ 发现新版本 v\(upd.latest_version) — 点击无感更新"))
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(Color.green)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 8)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.green.opacity(0.14)))
                        .overlay(RoundedRectangle(cornerRadius: 9, style: .continuous).stroke(Color.green.opacity(0.45), lineWidth: 1))
                }
                .buttonStyle(.plain)
            }

            Divider()

            // Footer buttons (always pinned visible even when account list scrolls)
            HStack(spacing: 8) {
                Button { store.addViaOfficialTerminal() } label: {
                    Text(store.t("+ Add Account", "+ 添加新账号"))
                        .font(.system(size: 12.5, weight: .semibold))
                        .foregroundStyle(.white)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 8)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.accentColor))
                }
                .buttonStyle(.plain)

                Button { store.captureLive() } label: {
                    Text(store.t("Capture", "导入当前"))
                        .font(.system(size: 12.5, weight: .semibold))
                        .frame(width: 92)
                        .padding(.vertical, 8)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.primary.opacity(0.07)))
                        .overlay(RoundedRectangle(cornerRadius: 9, style: .continuous).stroke(Color.primary.opacity(0.14), lineWidth: 1))
                }
                .buttonStyle(.plain)
            }

            Text(store.t("Offline Credential Engine · Zero Proxy · CLI & Desktop Sync", "凭据层纯离线 · 零反代 · 同步 CLI 与桌面端"))
                .font(.system(size: 10))
                .foregroundStyle(.tertiary)
                .frame(maxWidth: .infinity, alignment: .center)
        }
        .padding(16)
        .frame(width: MenuBarPanelController.panelWidth)
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .stroke(Color.primary.opacity(0.14), lineWidth: 1)
        )
    }

    private var statusDotColor: Color {
        if store.busyText != nil { return .blue }
        if store.loadError != nil { return .orange }
        if store.flashText != nil { return .green }
        return (store.state?.desktop_running ?? false) ? .green : Color.secondary.opacity(0.6)
    }

    private func accountCard(_ acc: AccountModel, active: Bool, pinned: Bool, mask: Bool) -> some View {
        let hovered = store.hoveredID == acc.id
        let primary = acc.alias?.isEmpty == false ? acc.alias! : acc.displayEmail(mask: mask)
        let secondary = acc.alias?.isEmpty == false ? acc.displayEmail(mask: mask) :
            (acc.auth_method == "gcp" ? store.t("GCP PayGo · \(acc.project_id ?? "")", "GCP 按量 · \(acc.project_id ?? "")") : store.t("Personal · Keychain", "个人账号 · 钥匙串"))

        return Button { store.switchTo(acc, force: false) } label: {
            HStack(spacing: 11) {
                ZStack {
                    Circle().fill(gradientFor(acc.id + acc.email))
                    Text(acc.initial).font(.system(size: 14, weight: .bold)).foregroundStyle(.white)
                }
                .frame(width: 34, height: 34)

                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 5) {
                        Text(primary).font(.system(size: 13, weight: .semibold)).lineLimit(1)
                        if acc.auth_method == "gcp" {
                            Text("GCP")
                                .font(.system(size: 9.5, weight: .semibold))
                                .padding(.horizontal, 5).padding(.vertical, 1)
                                .background(Capsule().fill(Color.purple.opacity(0.2)))
                                .foregroundStyle(.purple)
                        }
                        if pinned {
                            Circle().fill(Color.yellow).frame(width: 6, height: 6)
                        }
                    }
                    Text(secondary).font(.system(size: 11)).foregroundStyle(.secondary).lineLimit(1)
                }

                Spacer()

                if active {
                    HStack(spacing: 3) {
                        Image(systemName: "checkmark").font(.system(size: 10, weight: .bold))
                        Text(store.t("Active", "当前")).font(.system(size: 11, weight: .semibold))
                    }
                    .foregroundStyle(Color.green)
                    .padding(.horizontal, 9).padding(.vertical, 4)
                    .background(Capsule().fill(Color.green.opacity(0.16)))
                } else if hovered {
                    Text(store.t("Switch", "切换"))
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Color.accentColor)
                        .padding(.horizontal, 9).padding(.vertical, 4)
                        .background(Capsule().fill(Color.accentColor.opacity(0.16)))
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .background(
                RoundedRectangle(cornerRadius: 11, style: .continuous)
                    .fill(active ? Color.accentColor.opacity(0.12) : (hovered ? Color.primary.opacity(0.08) : Color.primary.opacity(0.04)))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 11, style: .continuous)
                    .stroke(active ? Color.accentColor : Color.primary.opacity(0.10), lineWidth: active ? 1.4 : 1)
            )
        }
        .buttonStyle(.plain)
        .onHover { inside in
            store.hoveredID = inside ? acc.id : (store.hoveredID == acc.id ? nil : store.hoveredID)
        }
        .contextMenu {
            if active {
                Button(store.t("Refresh active snapshot", "刷新当前账号状态")) { store.switchTo(acc, force: false) }
                Button(store.t("Re-apply saved credentials", "强制重新应用凭据")) { store.switchTo(acc, force: true) }
            } else {
                Button(store.t("Switch to this account", "切换到此账号")) { store.switchTo(acc, force: false) }
            }
            Button(store.t("Set alias...", "设置别名...")) { store.setAlias(for: acc) }
            Button(store.t("Pin this account", "锁定此账号")) { store.pin(acc) }
            Divider()
            Button(store.t("Remove from agysw...", "从 agysw 移除..."), role: .destructive) { store.remove(acc) }
        }
    }

    private var subtitleText: String {
        if let b = store.busyText { return b }
        if let f = store.flashText { return f }
        if store.isLoading && store.state == nil { return store.t("Loading...", "正在加载...") }
        if store.loadError != nil && store.state == nil { return store.t("State unavailable", "状态读取失败") }
        let n = store.state?.accounts.count ?? 0
        let cnt = store.t(n == 1 ? "1 account" : "\(n) accounts", "\(n) 个账号")
        let desk: String
        if store.state?.desktop_installed == false {
            desk = store.t("CLI mode", "CLI 模式")
        } else {
            desk = (store.state?.desktop_running ?? false) ? store.t("Desktop running", "桌面端运行中") : store.t("Desktop stopped", "桌面端未运行")
        }
        return "\(cnt) · \(desk)"
    }

    private var updateMenuLabel: String {
        if let upd = store.updateInfo, upd.available {
            return store.t("Update to v\(upd.latest_version)...", "更新到 v\(upd.latest_version)...")
        }
        return store.t("Check for Updates...", "检查更新...")
    }
}

// MARK: - Magpie-Style Borderless Non-Activating Menu Bar Panel

@MainActor
final class FloatingMenuBarPanel: NSPanel {
    var onCancel: (() -> Void)?

    init(contentRect: NSRect) {
        super.init(
            contentRect: contentRect,
            styleMask: [.borderless, .nonactivatingPanel],
            backing: .buffered,
            defer: false
        )
        isFloatingPanel = true
        level = .statusBar
        collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
        isOpaque = false
        backgroundColor = .clear
        hasShadow = true
        hidesOnDeactivate = false
        isMovableByWindowBackground = false
        animationBehavior = .utilityWindow
    }

    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }

    override func cancelOperation(_ sender: Any?) {
        onCancel?()
    }

    override func keyDown(with event: NSEvent) {
        if event.keyCode == 53 { // Escape
            onCancel?()
            return
        }
        super.keyDown(with: event)
    }
}

@MainActor
final class MenuBarPanelController {
    nonisolated static let panelWidth: CGFloat = 344
    static let menuBarGap: CGFloat = 5
    static let edgeMargin: CGFloat = 8
    static let maxPanelHeightCap: CGFloat = 560

    private let store: SwitcherStore
    private let panel: FloatingMenuBarPanel
    private let hostingController: NSHostingController<FlyoutView>
    private weak var anchorButton: NSStatusBarButton?
    private var globalClickMonitor: Any?
    private var localKeyMonitor: Any?
    private var anchoredTopY: CGFloat?

    var isVisible: Bool { panel.isVisible }

    init(store: SwitcherStore) {
        self.store = store
        self.hostingController = NSHostingController(rootView: FlyoutView(store: store))
        self.panel = FloatingMenuBarPanel(contentRect: NSRect(x: 0, y: 0, width: Self.panelWidth, height: 240))

        let effectView = NSVisualEffectView(frame: panel.contentView?.bounds ?? .zero)
        effectView.material = .popover
        effectView.blendingMode = .behindWindow
        effectView.state = .active
        effectView.autoresizingMask = [.width, .height]
        effectView.wantsLayer = true
        effectView.layer?.cornerRadius = 14
        effectView.layer?.masksToBounds = true

        let hostedView = hostingController.view
        hostedView.translatesAutoresizingMaskIntoConstraints = false
        hostedView.wantsLayer = true
        hostedView.layer?.backgroundColor = NSColor.clear.cgColor
        effectView.addSubview(hostedView)
        NSLayoutConstraint.activate([
            hostedView.leadingAnchor.constraint(equalTo: effectView.leadingAnchor),
            hostedView.trailingAnchor.constraint(equalTo: effectView.trailingAnchor),
            hostedView.topAnchor.constraint(equalTo: effectView.topAnchor),
            hostedView.bottomAnchor.constraint(equalTo: effectView.bottomAnchor),
        ])

        panel.contentView = effectView
        panel.onCancel = { [weak self] in
            self?.hide()
        }
    }

    func toggle(relativeTo button: NSStatusBarButton) {
        if panel.isVisible {
            hide()
        } else {
            show(relativeTo: button)
        }
    }

    func show(relativeTo button: NSStatusBarButton) {
        anchorButton = button
        guard let btnWindow = button.window else { return }
        let btnRectInWindow = button.convert(button.bounds, to: nil)
        let btnRectOnScreen = btnWindow.convertToScreen(btnRectInWindow)

        let screen = btnWindow.screen
            ?? NSScreen.screens.first(where: { $0.frame.intersects(btnRectOnScreen) })
            ?? NSScreen.main
        let visible = screen?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let fullFrame = screen?.frame ?? visible

        // Place panel snugly below the menu bar status item (5 pt gap), falling back cleanly
        // when auto-hide menu bar or fullscreen spaces report edge coordinates.
        var topY = btnRectOnScreen.minY - Self.menuBarGap
        if topY <= visible.minY + 120 || topY > fullFrame.maxY {
            topY = visible.maxY - Self.menuBarGap
        }

        let maxPanelH = min(Self.maxPanelHeightCap, max(240, topY - (visible.minY + Self.edgeMargin)))
        updateMaxListHeight(forMaxPanelHeight: maxPanelH)

        let panelH = measureHeight(maxHeight: maxPanelH)
        let panelW = Self.panelWidth

        var originX = round(btnRectOnScreen.midX - panelW / 2)
        let minX = visible.minX + Self.edgeMargin
        let maxX = visible.maxX - panelW - Self.edgeMargin
        originX = max(minX, min(originX, maxX))

        let originY = max(visible.minY + Self.edgeMargin, round(topY - panelH))
        let frame = NSRect(x: originX, y: originY, width: panelW, height: panelH)
        anchoredTopY = frame.maxY

        panel.setFrame(frame, display: true)
        panel.orderFrontRegardless()
        panel.makeKey()
        panel.invalidateShadow()

        installMonitors()
        store.refresh()
    }

    func hide() {
        removeMonitors()
        anchoredTopY = nil
        if panel.isVisible {
            panel.orderOut(nil)
        }
    }

    func resizePreservingTopEdge() {
        guard panel.isVisible else { return }
        let screen = panel.screen ?? NSScreen.main
        let visible = screen?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let topY = anchoredTopY ?? panel.frame.maxY
        let maxPanelH = min(Self.maxPanelHeightCap, max(240, topY - (visible.minY + Self.edgeMargin)))
        updateMaxListHeight(forMaxPanelHeight: maxPanelH)

        let newH = measureHeight(maxHeight: maxPanelH)
        guard abs(newH - panel.frame.height) >= 0.5 else { return }

        let newY = max(visible.minY + Self.edgeMargin, round(topY - newH))
        var originX = panel.frame.minX
        let minX = visible.minX + Self.edgeMargin
        let maxX = visible.maxX - Self.panelWidth - Self.edgeMargin
        originX = max(minX, min(originX, maxX))

        let newFrame = NSRect(x: originX, y: newY, width: Self.panelWidth, height: newH)
        panel.setFrame(newFrame, display: true, animate: false)
        panel.invalidateShadow()
    }

    private func updateMaxListHeight(forMaxPanelHeight maxPanelH: CGFloat) {
        let target = max(180, min(320, maxPanelH - 220))
        if abs(store.maxListHeight - target) > 1 {
            store.maxListHeight = target
        }
    }

    private func measureHeight(maxHeight: CGFloat) -> CGFloat {
        hostingController.view.layoutSubtreeIfNeeded()
        let fit = hostingController.sizeThatFits(in: NSSize(width: Self.panelWidth, height: maxHeight))
        return min(maxHeight, max(160, ceil(fit.height)))
    }

    private func statusButtonScreenRect() -> NSRect? {
        guard let btn = anchorButton, let win = btn.window else { return nil }
        return win.convertToScreen(btn.convert(btn.bounds, to: nil))
    }

    private func installMonitors() {
        removeMonitors()
        globalClickMonitor = NSEvent.addGlobalMonitorForEvents(matching: [.leftMouseDown, .rightMouseDown, .otherMouseDown]) { [weak self] _ in
            Task { @MainActor in
                guard let self, self.panel.isVisible, !self.store.isPresentingModal else { return }
                let pt = NSEvent.mouseLocation
                if let btnRect = self.statusButtonScreenRect(), btnRect.contains(pt) {
                    return
                }
                if NSApp.windows.contains(where: { $0.isVisible && $0.frame.contains(pt) }) {
                    return
                }
                self.hide()
            }
        }
        localKeyMonitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown]) { [weak self] event in
            MainActor.assumeIsolated {
                if event.keyCode == 53, let self, self.panel.isVisible, !self.store.isPresentingModal {
                    self.hide()
                    return nil
                }
                return event
            }
        }
    }

    private func removeMonitors() {
        if let m = globalClickMonitor {
            NSEvent.removeMonitor(m)
            globalClickMonitor = nil
        }
        if let m = localKeyMonitor {
            NSEvent.removeMonitor(m)
            localKeyMonitor = nil
        }
    }
}

// MARK: - Monochrome Template Menu Bar Icon

func makeMenuBarTemplateIcon() -> NSImage {
    let size = NSSize(width: 18, height: 18)
    let img = NSImage(size: size, flipped: false) { _ in
        NSColor.black.setStroke()
        NSColor.black.setFill()

        // Stylized Antigravity "A" chevron
        let aPath = NSBezierPath()
        aPath.lineWidth = 1.75
        aPath.lineCapStyle = .round
        aPath.lineJoinStyle = .round
        aPath.move(to: NSPoint(x: 4.2, y: 4.0))
        aPath.line(to: NSPoint(x: 9.0, y: 14.5))
        aPath.line(to: NSPoint(x: 13.8, y: 4.0))
        aPath.stroke()

        // Inner orbital crossbar / switch swoop
        let bar = NSBezierPath()
        bar.lineWidth = 1.55
        bar.lineCapStyle = .round
        bar.move(to: NSPoint(x: 5.5, y: 7.4))
        bar.curve(to: NSPoint(x: 13.6, y: 9.6), controlPoint1: NSPoint(x: 8.2, y: 6.2), controlPoint2: NSPoint(x: 11.4, y: 7.4))
        bar.stroke()

        // Subtle switch dot accent at apex
        let dot = NSBezierPath(ovalIn: NSRect(x: 13.4, y: 12.2, width: 2.5, height: 2.5))
        dot.fill()

        return true
    }
    img.isTemplate = true
    return img
}

// MARK: - AppDelegate

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private var statusItem: NSStatusItem!
    private let store = SwitcherStore()
    private var panelController: MenuBarPanelController!
    private var watchTimer: Timer?
    private var updateTimer: Timer?

    func applicationDidFinishLaunching(_ notification: Notification) {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        if let btn = statusItem.button {
            btn.image = makeMenuBarTemplateIcon()
            btn.imagePosition = .imageOnly
            btn.target = self
            btn.action = #selector(togglePanel(_:))
            btn.sendAction(on: [.leftMouseUp, .rightMouseUp])
        }

        panelController = MenuBarPanelController(store: store)

        store.onStatusChange = { [weak self] in
            guard let self, let s = self.store.state else { return }
            let mask = s.settings.mask_emails
            let email = s.live_email.isEmpty ? self.store.t("Not signed in", "未登录") : (mask ? maskEmail(s.live_email) : s.live_email)
            self.statusItem.button?.toolTip = "Antigravity · \(email)"
        }
        store.onLayoutNeedsUpdate = { [weak self] in
            self?.panelController.resizePreservingTopEdge()
        }

        NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.activeSpaceDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                self?.panelController.hide()
            }
        }
        NotificationCenter.default.addObserver(
            forName: NSApplication.didChangeScreenParametersNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                self?.panelController.hide()
            }
        }

        store.refresh()

        watchTimer = Timer.scheduledTimer(withTimeInterval: 8, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.store.watchTick() }
        }
        Task {
            try? await Task.sleep(for: .seconds(6))
            store.checkForUpdates(manual: false)
        }
        updateTimer = Timer.scheduledTimer(withTimeInterval: 86400, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.store.checkForUpdates(manual: false) }
        }
    }

    @objc private func togglePanel(_ sender: AnyObject?) {
        guard let btn = statusItem.button else { return }
        panelController.toggle(relativeTo: btn)
    }
}

// Single-instance advisory lock with O_CLOEXEC so child processes never inherit the lock FD.
func acquireSingleInstanceLock() -> Int32 {
    let lockPath = "/tmp/agysw-tray-\(getuid()).lock"
    let fd = open(lockPath, O_CREAT | O_RDWR | O_CLOEXEC, 0o600)
    if fd < 0 { return -1 }
    if flock(fd, LOCK_EX | LOCK_NB) != 0 {
        close(fd)
        return -1
    }
    return fd
}

let instanceLockFD = acquireSingleInstanceLock()
if instanceLockFD < 0 {
    exit(0)
}

MainActor.assumeIsolated {
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    let delegate = AppDelegate()
    app.delegate = delegate
    app.run()
}
