import AppKit
import CryptoKit
import Darwin
import Foundation
import ServiceManagement
import SwiftUI

// MARK: - Models (mirrors `agysw state --json` & `agysw update --check --json`)

struct SettingsModel: Codable {
    var keep_pinned: Bool
    var relaunch_desktop: Bool
    var mask_emails: Bool
    var language: String
}

struct AccountModel: Codable, Identifiable, Equatable {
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

struct StateSnapshot: Codable {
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

struct UpdateInfo: Codable {
    var current_version: String
    var latest_version: String
    var tag_name: String
    var available: Bool
    var release_url: String
    var asset_name: String
    var asset_url: String
    var checksums_url: String
}

struct WatchEvent: Codable {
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

// MARK: - CLI Bridge

enum AgyswCLI {
    static func binaryPath() -> String? {
        let selfPath = Bundle.main.executableURL?.resolvingSymlinksInPath().path
        if let bundledURL = Bundle.main.executableURL?.deletingLastPathComponent().appendingPathComponent("agysw") {
            let bundled = bundledURL.resolvingSymlinksInPath().path
            // Never allow recursive self-execution (e.g. case-insensitive filesystem collision).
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

    static func run(_ args: [String]) -> (code: Int32, stdout: Data, stderr: String) {
        guard let bin = binaryPath() else {
            return (-1, Data(), "agysw CLI binary not found inside Agysw.app or PATH")
        }
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: bin)
        proc.arguments = args
        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe
        do {
            try proc.run()
        } catch {
            return (-1, Data(), error.localizedDescription)
        }
        let out = outPipe.fileHandleForReading.readDataToEndOfFile()
        let err = errPipe.fileHandleForReading.readDataToEndOfFile()
        proc.waitUntilExit()
        return (proc.terminationStatus, out, String(decoding: err, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines))
    }
}

// MARK: - ViewModel

@MainActor
final class SwitcherStore: ObservableObject {
    @Published var state: StateSnapshot?
    @Published var busyText: String?
    @Published var flashText: String?
    @Published var updateInfo: UpdateInfo?
    @Published var hoveredID: String?

    var onStatusChange: (() -> Void)?

    var isZH: Bool { state?.lang == "zh" }
    func t(_ en: String, _ zh: String) -> String { isZH ? zh : en }

    func refresh() {
        Task.detached {
            let r = AgyswCLI.run(["state", "--json"])
            let decoded = r.code == 0 ? try? JSONDecoder().decode(StateSnapshot.self, from: r.stdout) : nil
            await MainActor.run {
                if let decoded {
                    self.state = decoded
                    self.onStatusChange?()
                }
            }
        }
    }

    func setFlash(_ text: String) {
        flashText = text
        Task {
            try? await Task.sleep(for: .seconds(2.5))
            if self.flashText == text { self.flashText = nil }
        }
    }

    func switchTo(_ account: AccountModel) {
        guard busyText == nil else { return }
        busyText = t("Switching account...", "正在切换账号...")
        Task.detached {
            let r = AgyswCLI.run(["use", account.id])
            await MainActor.run {
                self.busyText = nil
                self.refresh()
                if r.code == 0 {
                    let mask = self.state?.settings.mask_emails ?? true
                    self.setFlash(self.t("Switched to \(account.label(mask: mask))", "已切换至 \(account.label(mask: mask))"))
                } else {
                    self.showError(self.t("Switch failed", "切换失败"), r.stderr)
                }
            }
        }
    }

    func captureLive() {
        guard busyText == nil else { return }
        busyText = t("Capturing...", "正在导入...")
        Task.detached {
            let r = AgyswCLI.run(["capture"])
            await MainActor.run {
                self.busyText = nil
                self.refresh()
                if r.code == 0 {
                    self.setFlash(self.t("Account saved", "已导入当前账号"))
                } else {
                    self.showError(self.t("Capture failed", "导入失败"), r.stderr)
                }
            }
        }
    }

    func addViaOfficialTerminal() {
        let bin = (AgyswCLI.binaryPath() ?? "agysw").replacingOccurrences(of: "\"", with: "\\\"")
        let script = """
        tell application "Terminal"
            activate
            do script "\\"\(bin)\\" add"
        end tell
        """
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
        proc.arguments = ["-e", script]
        try? proc.run()
    }

    func setAlias(for account: AccountModel) {
        let mask = state?.settings.mask_emails ?? true
        let alert = NSAlert()
        alert.messageText = t("Set Account Alias", "设置账号别名")
        alert.informativeText = t("Short name for \(account.displayEmail(mask: mask)) (empty to clear):", "为 \(account.displayEmail(mask: mask)) 设置简称（留空则清除）：")
        let field = NSTextField(string: account.alias ?? "")
        field.frame = NSRect(x: 0, y: 0, width: 250, height: 24)
        alert.accessoryView = field
        alert.addButton(withTitle: t("Save", "保存"))
        alert.addButton(withTitle: t("Cancel", "取消"))
        NSApp.activate(ignoringOtherApps: true)
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        let val = field.stringValue.trimmingCharacters(in: .whitespaces)
        Task.detached {
            let args = val.isEmpty ? ["alias", account.id, "--clear"] : ["alias", account.id, val]
            _ = AgyswCLI.run(args)
            await MainActor.run { self.refresh() }
        }
    }

    func pin(_ account: AccountModel) {
        Task.detached {
            _ = AgyswCLI.run(["pin", account.id])
            await MainActor.run {
                self.refresh()
                let mask = self.state?.settings.mask_emails ?? true
                self.setFlash(self.t("Pinned \(account.label(mask: mask))", "已锁定 \(account.label(mask: mask))"))
            }
        }
    }

    func remove(_ account: AccountModel) {
        let mask = state?.settings.mask_emails ?? true
        let label = account.label(mask: mask)
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = t("Remove \(label)?", "移除「\(label)」？")
        alert.informativeText = t("Your active official Antigravity session will not be signed out.", "这不会登出官方客户端当前的会话。")
        alert.addButton(withTitle: t("Remove", "移除"))
        alert.addButton(withTitle: t("Cancel", "取消"))
        NSApp.activate(ignoringOtherApps: true)
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        Task.detached {
            _ = AgyswCLI.run(["rm", account.id])
            await MainActor.run { self.refresh() }
        }
    }

    func setConfig(_ key: String, _ value: String) {
        Task.detached {
            _ = AgyswCLI.run(["config", "set", key, value])
            await MainActor.run { self.refresh() }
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
        }
        Task.detached {
            let r = AgyswCLI.run(["update", "--check", "--json"])
            let info = r.code == 0 ? try? JSONDecoder().decode(UpdateInfo.self, from: r.stdout) : nil
            await MainActor.run {
                if manual { self.busyText = nil }
                guard let info else {
                    if manual { self.showError(self.t("Update check failed", "检查更新失败"), r.stderr) }
                    return
                }
                self.updateInfo = info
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
        NSApp.activate(ignoringOtherApps: true)
        guard alert.runModal() == .alertFirstButtonReturn else { return }

        busyText = t("Updating to v\(info.latest_version)...", "正在无感更新至 v\(info.latest_version)...")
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
                        if r.code == 0 {
                            self.setFlash(self.t("Updated to v\(info.latest_version)", "已更新至 v\(info.latest_version)"))
                        } else {
                            self.showError(self.t("Update failed", "更新失败"), r.stderr)
                        }
                    }
                }
            } catch {
                await MainActor.run {
                    self.busyText = nil
                    self.showError(self.t("Update failed", "更新失败"), error.localizedDescription)
                }
            }
        }
    }

    nonisolated static func updateMacAppBundle(tag: String, version: String, currentBundle: URL) async throws {
        let base = "https://github.com/aoxzh/agysw/releases/download/\(tag)/"
        let zipName = "Agysw-\(version)-macos-universal.zip"
        guard let sumURL = URL(string: base + "SHA256SUMS.txt"),
              let zipURL = URL(string: base + zipName) else {
            throw NSError(domain: "agysw", code: 1, userInfo: [NSLocalizedDescriptionKey: "Invalid GitHub Release URL"])
        }

        let (sumData, _) = try await URLSession.shared.data(from: sumURL)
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

        let (zipData, _) = try await URLSession.shared.data(from: zipURL)
        let actualHash = SHA256.hash(data: zipData).map { String(format: "%02x", $0) }.joined()
        guard actualHash == expectedHash else {
            throw NSError(domain: "agysw", code: 3, userInfo: [NSLocalizedDescriptionKey: "SHA-256 verification failed"])
        }

        let tmp = FileManager.default.temporaryDirectory.appendingPathComponent("agysw-upd-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: tmp, withIntermediateDirectories: true)
        let zipFile = tmp.appendingPathComponent(zipName)
        try zipData.write(to: zipFile)

        let unzip = Process()
        unzip.executableURL = URL(fileURLWithPath: "/usr/bin/ditto")
        unzip.arguments = ["-x", "-k", zipFile.path, tmp.path]
        try unzip.run()
        unzip.waitUntilExit()

        let newApp = tmp.appendingPathComponent("Agysw.app")
        guard FileManager.default.fileExists(atPath: newApp.path) else {
            throw NSError(domain: "agysw", code: 4, userInfo: [NSLocalizedDescriptionKey: "Agysw.app not found in archive"])
        }

        // Detached shell swaps the .app atomically after this process exits and relaunches seamlessly.
        let pid = ProcessInfo.processInfo.processIdentifier
        let dst = currentBundle.path.replacingOccurrences(of: "'", with: "'\\''")
        let src = newApp.path.replacingOccurrences(of: "'", with: "'\\''")
        let tmpEsc = tmp.path.replacingOccurrences(of: "'", with: "'\\''")
        let script = "while kill -0 \(pid) 2>/dev/null; do sleep 0.2; done; rm -rf '\(dst)' && mv '\(src)' '\(dst)' && open -n '\(dst)'; rm -rf '\(tmpEsc)'"
        let swapper = Process()
        swapper.executableURL = URL(fileURLWithPath: "/bin/sh")
        swapper.arguments = ["-c", script]
        try swapper.run()
    }

    func showError(_ title: String, _ msg: String) {
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = title
        alert.informativeText = msg.isEmpty ? t("Unknown error", "未知错误") : msg
        NSApp.activate(ignoringOtherApps: true)
        alert.runModal()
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
                        .clipShape(RoundedRectangle(cornerRadius: 8))
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(store.t("Antigravity Accounts", "Antigravity 账号切换"))
                        .font(.system(size: 14, weight: .semibold))
                    HStack(spacing: 5) {
                        Circle()
                            .fill(store.busyText != nil ? Color.blue : ((s?.desktop_running ?? false) ? Color.green : Color.secondary.opacity(0.6)))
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
                                try? enable ? SMAppService.mainApp.register() : SMAppService.mainApp.unregister()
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
                    Text("agysw v\(s?.version ?? "0.2.0")")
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

            // Accounts
            if accounts.isEmpty {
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
                .background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(0.05)))
            } else {
                VStack(spacing: 8) {
                    ForEach(accounts) { acc in
                        accountCard(acc, active: acc.id == s?.live_id, pinned: (s?.settings.keep_pinned ?? false) && acc.id == s?.pinned_id, mask: mask)
                    }
                }
            }

            // Unregistered live account banner
            if s?.live_unknown == true, let email = s?.live_email {
                let disp = mask ? maskEmail(email) : email
                Button { store.captureLive() } label: {
                    Text(store.t("+ Save active account (\(disp))", "+ 导入当前已登录账号 (\(disp))"))
                        .font(.system(size: 12, weight: .medium))
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 9)
                        .background(RoundedRectangle(cornerRadius: 9).fill(Color.accentColor.opacity(0.14)))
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
                        .background(RoundedRectangle(cornerRadius: 9).fill(Color.green.opacity(0.14)))
                        .overlay(RoundedRectangle(cornerRadius: 9).stroke(Color.green.opacity(0.45), lineWidth: 1))
                }
                .buttonStyle(.plain)
            }

            Divider()

            // Footer buttons
            HStack(spacing: 8) {
                Button { store.addViaOfficialTerminal() } label: {
                    Text(store.t("+ Add Account", "+ 添加新账号"))
                        .font(.system(size: 12.5, weight: .semibold))
                        .foregroundStyle(.white)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 8)
                        .background(RoundedRectangle(cornerRadius: 9).fill(Color.accentColor))
                }
                .buttonStyle(.plain)

                Button { store.captureLive() } label: {
                    Text(store.t("Capture", "导入当前"))
                        .font(.system(size: 12.5, weight: .semibold))
                        .frame(width: 92)
                        .padding(.vertical, 8)
                        .background(RoundedRectangle(cornerRadius: 9).fill(Color.primary.opacity(0.07)))
                        .overlay(RoundedRectangle(cornerRadius: 9).stroke(Color.primary.opacity(0.14), lineWidth: 1))
                }
                .buttonStyle(.plain)
            }

            Text(store.t("Offline Credential Engine · Zero Proxy · CLI & Desktop Sync", "凭据层纯离线 · 零反代 · 同步 CLI 与桌面端"))
                .font(.system(size: 10))
                .foregroundStyle(.tertiary)
                .frame(maxWidth: .infinity, alignment: .center)
        }
        .padding(16)
        .frame(width: 344)
    }

    private func accountCard(_ acc: AccountModel, active: Bool, pinned: Bool, mask: Bool) -> some View {
        let hovered = store.hoveredID == acc.id
        let primary = acc.alias?.isEmpty == false ? acc.alias! : acc.displayEmail(mask: mask)
        let secondary = acc.alias?.isEmpty == false ? acc.displayEmail(mask: mask) :
            (acc.auth_method == "gcp" ? store.t("GCP PayGo · \(acc.project_id ?? "")", "GCP 按量 · \(acc.project_id ?? "")") : store.t("Personal · Keychain", "个人账号 · 钥匙串"))

        return Button { store.switchTo(acc) } label: {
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
                RoundedRectangle(cornerRadius: 11)
                    .fill(active ? Color.accentColor.opacity(0.12) : (hovered ? Color.primary.opacity(0.08) : Color.primary.opacity(0.04)))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 11)
                    .stroke(active ? Color.accentColor : Color.primary.opacity(0.10), lineWidth: active ? 1.4 : 1)
            )
        }
        .buttonStyle(.plain)
        .onHover { inside in store.hoveredID = inside ? acc.id : (store.hoveredID == acc.id ? nil : store.hoveredID) }
        .contextMenu {
            Button(store.t("Switch to this account", "切换到此账号")) { store.switchTo(acc) }
            Button(store.t("Set alias...", "设置别名...")) { store.setAlias(for: acc) }
            Button(store.t("Pin this account", "锁定此账号")) { store.pin(acc) }
            Divider()
            Button(store.t("Remove from agysw...", "从 agysw 移除..."), role: .destructive) { store.remove(acc) }
        }
    }

    private var subtitleText: String {
        if let b = store.busyText { return b }
        if let f = store.flashText { return f }
        let n = store.state?.accounts.count ?? 0
        let cnt = store.t(n == 1 ? "1 account" : "\(n) accounts", "\(n) 个账号")
        let desk = (store.state?.desktop_running ?? false) ? store.t("Desktop running", "桌面端运行中") : store.t("Desktop stopped", "桌面端未运行")
        return "\(cnt) · \(desk)"
    }

    private var updateMenuLabel: String {
        if let upd = store.updateInfo, upd.available {
            return store.t("Update to v\(upd.latest_version)...", "更新到 v\(upd.latest_version)...")
        }
        return store.t("Check for Updates...", "检查更新...")
    }
}

// MARK: - AppDelegate

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private var statusItem: NSStatusItem!
    private let popover = NSPopover()
    private let store = SwitcherStore()
    private var watchTimer: Timer?
    private var updateTimer: Timer?

    func applicationDidFinishLaunching(_ notification: Notification) {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        if let btn = statusItem.button {
            if let iconPath = Bundle.main.path(forResource: "icon", ofType: "png"),
               let img = NSImage(contentsOfFile: iconPath) {
                img.size = NSSize(width: 18, height: 18)
                btn.image = img
            } else {
                btn.title = "A"
            }
            btn.target = self
            btn.action = #selector(togglePopover(_:))
        }

        popover.behavior = .transient
        popover.contentViewController = NSHostingController(rootView: FlyoutView(store: store))

        store.onStatusChange = { [weak self] in
            guard let self, let s = self.store.state else { return }
            let mask = s.settings.mask_emails
            let email = s.live_email.isEmpty ? self.store.t("Not signed in", "未登录") : (mask ? maskEmail(s.live_email) : s.live_email)
            self.statusItem.button?.toolTip = "Antigravity · \(email)"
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

    @objc private func togglePopover(_ sender: AnyObject?) {
        guard let btn = statusItem.button else { return }
        if popover.isShown {
            popover.performClose(sender)
        } else {
            store.refresh()
            popover.show(relativeTo: btn.bounds, of: btn, preferredEdge: .minY)
            NSApp.activate(ignoringOtherApps: true)
        }
    }
}

// Single-instance advisory lock so duplicate menu bar icons can never spawn.
func acquireSingleInstanceLock() -> Int32 {
    let lockPath = "/tmp/agysw-tray-\(getuid()).lock"
    let fd = open(lockPath, O_CREAT | O_RDWR, 0o600)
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
