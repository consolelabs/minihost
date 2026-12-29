import AppKit
import MiniHostCore
import ServiceManagement
import SwiftUI
import UniformTypeIdentifiers

/// Open at login, as macOS knows it. The app changes it only after a click.
enum LoginItem {
    enum State: String { case on, off, needsApproval = "needs-approval", unknown = "not-found" }

    static func read() -> State {
        switch SMAppService.mainApp.status {
        case .enabled: return .on
        case .requiresApproval: return .needsApproval
        case .notRegistered: return .off
        // An app that runs from a build folder.
        case .notFound: return .unknown
        @unknown default: return .unknown
        }
    }

    /// An error never hides what macOS waits for.
    static func text(_ state: State, problem: String) -> String {
        let words: String
        switch state {
        case .needsApproval: words = "macOS waits for you to allow it."
        case .unknown: words = "macOS does not know this copy of the app. Install it first."
        case .on, .off: words = ""
        }
        return [words, problem].filter { !$0.isEmpty }.joined(separator: " ")
    }

    static func set(_ isOn: Bool) throws { isOn ? try SMAppService.mainApp.register() : try SMAppService.mainApp.unregister() }

    /// Only the app itself can change its login item, so switch-app-id asks it: `--open-at-login-item read|on|off`. No window opens.
    /// The script looks for this text in the program first, because an older app would just start.
    static let flag = "--open-at-login-item"

    static func answer(_ word: String?, read: () -> State = read, set: (Bool) throws -> Void = set, say: (String) -> Void = { print($0) }) -> Int32 {
        guard let word, ["read", "on", "off"].contains(word) else { say("usage: \(flag) read|on|off"); return 64 }
        do { if word != "read" { try set(word == "on") } } catch { say("macOS said no: \(error.localizedDescription)"); return 1 }
        say(read().rawValue)
        return 0
    }
}

/// One line of Settings or About: a name, an optional sentence, and what it is or does.
struct SettingRow<Value: View>: View {
    let title: String
    var text = ""
    @ViewBuilder let value: () -> Value
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                if !text.isEmpty { Text(text).font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true) }
            }
            Spacer(minLength: 0)
            value()
        }
        .padding(.horizontal, 14).padding(.vertical, 9).frame(minHeight: 44)
    }
}

/// A switch that a picture can draw too.
struct Switch: View {
    let label: String
    let isOn: Bool
    var isOff = false
    /// On, but it does not count yet.
    var isWaiting = false
    let set: (Bool) -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        Button { set(!isOn) } label: {
            Capsule().fill(!isOn ? t.subtleBG : isWaiting ? t.ink4 : t.accentFill).frame(width: 36, height: 21)
                .overlay(alignment: isOn ? .trailing : .leading) { Circle().fill(.white).shadow(color: .black.opacity(0.25), radius: 1, y: 1).padding(2) }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain).disabled(isOff).opacity(isOff ? 0.45 : 1)
        .accessibilityLabel(label).accessibilityValue(!isOn ? "Off" : isWaiting ? "On, not shared yet" : "On").accessibilityAddTraits(.isToggle)
    }
}

struct SettingsView: View {
    @ObservedObject var store: HostStore
    @State private var problem = ""
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 0) {
            Text("Settings").font(.system(size: 20, weight: .bold)).tracking(-0.44).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                .padding(.horizontal, 20).frame(height: 54)
            SnapshotScroll {
                VStack(alignment: .leading, spacing: 16) {
                    OwnUseRows(store: store)
                    group("App") {
                        SettingRow(title: "Open at login", text: LoginItem.text(store.loginState, problem: problem)) {
                            if store.loginState == .needsApproval { SecondaryActionButton(title: "Open Login Items") { SMAppService.openSystemSettingsLoginItems() } }
                            Switch(label: "Open at login", isOn: store.loginState == .on, isOff: store.loginState == .unknown) { setLogin($0) }
                        }
                        line(t)
                        SettingRow(title: "Show the number of problems in the menu bar") {
                            Switch(label: "Show the number of problems in the menu bar", isOn: store.showsProblemCount) { store.setShowsProblemCount($0) }
                        }
                    }
                    group("Reading") {
                        SettingRow(title: "Read this Mac", text: "Jobs, disks and network.") { readEvery(t) }
                        line(t)
                        MeasureUseRows(things: store.things) { (isOn: Bool) in store.setMeasuresUse(isOn) }
                        if let text = store.allNodes.readText {
                            line(t)
                            SettingRow(title: "Read the other machines", text: text) { Text(store.readEvery.others).font(.system(size: 13)).foregroundStyle(t.ink1) }
                        }
                    }
                    group("Clean Up", detail: "what happens to the folders you clean") { CleanUpRows(store: store) }
                    group("Files") { settingsFile }
                }
                .pageEdges()
            }
        }
        .onAppear { if !isSnapshot { store.settingsFileNote = nil; store.loginState = store.readLogin(); store.readCLIVersion(); store.readOwnUse() } }
    }

    private func setLogin(_ isOn: Bool) {
        do { try LoginItem.set(isOn); problem = "" } catch { problem = "macOS said no: \(error.localizedDescription)" }
        store.loginState = store.readLogin()
    }

    @ViewBuilder
    private func readEvery(_ t: MHTheme) -> some View {
        let label = HStack(spacing: 7) {
            Text(store.readEvery.title).font(.system(size: 13)).foregroundStyle(t.ink1)
            Image(systemName: "chevron.up.chevron.down").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink2)
                .frame(width: 20, height: 20).background(Circle().fill(t.subtleBG))
        }
        if isSnapshot {
            label
        } else {
            Menu {
                ForEach(ReadEvery.allCases) { value in
                    Button { store.setReadEvery(value) } label: { if value == store.readEvery { Label(value.title, systemImage: "checkmark") } else { Text(value.title) } }
                }
            } label: { label }
                .menuStyle(.button).buttonStyle(.plain).menuIndicator(.hidden).fixedSize()
                .accessibilityLabel("Read this Mac").accessibilityValue(store.readEvery.title)
        }
    }

    @ViewBuilder
    private var settingsFile: some View {
        let file = store.cliVersion?.configPath
        if let problem = store.cliVersion?.settingsProblem {
            let fixed = "MINIHOST_CONFIG_PATH names this file, so the app cannot choose another one."
            SettingRow(title: "Settings of this host", text: [problem.text, store.isSettingsFileFixed ? fixed : store.settingsFileNote].compactMap { $0 }.joined(separator: " ")) {
                StatusPill(text: problem.word, tone: .warn)
                SecondaryActionButton(title: "Choose file...", disabled: store.isSettingsFileFixed || store.isChoosingFile) { choose() }
            }
        } else if store.cliVersion?.noSettings == true {
            SettingRow(title: "Settings of this host", text: store.settingsFileNote ?? OnlyLooks.settingsRow) {
                SecondaryActionButton(title: "Choose file...", disabled: store.isChoosingFile) { choose() }
            }
        } else {
            SettingRow(title: "Settings of this host", text: store.settingsFileNote ?? file.map { ($0 as NSString).lastPathComponent } ?? "Not read yet.") {
                SecondaryActionButton(title: "Show in Finder", disabled: file == nil) {
                    if let file { NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: file)]) }
                }
            }
        }
    }

    private func choose() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [UTType(filenameExtension: "toml")].compactMap { $0 }
        panel.message = "Choose the minihost.toml of this Mac."
        if panel.runModal() == .OK, let path = panel.url?.path { store.chooseSettingsFile(path) }
    }

    private func group(_ title: String, detail: String = "", @ViewBuilder content: @escaping () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 6) { GroupTitle(title: title, detail: detail); InsetGroupCard(content: content) }
    }

    private func line(_ t: MHTheme) -> some View { Rectangle().fill(t.hairline).frame(height: 1).padding(.horizontal, 14) }
}

struct AboutView: View {
    @ObservedObject var store: HostStore
    @State private var isCopied = false
    @Environment(\.colorScheme) private var scheme
    private static let links = AppRelease.links(Bundle.main.infoDictionary)

    var body: some View {
        let t = MHTheme(scheme)
        let wrong = store.tracks.values.compactMap(\.error).first { $0.kind == .wrongVersion }
        SnapshotScroll {
            VStack(spacing: 16) {
                VStack(spacing: 3) {
                    MiniHostAppIconView(size: 92).shadow(color: .black.opacity(0.22), radius: 7, y: 6).padding(.bottom, 12)
                    Text("Mini Host").font(.system(size: 24, weight: .bold)).tracking(-0.6).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                    Text("See and set up the Macs at home.").font(.system(size: 13)).foregroundStyle(t.ink3)
                }
                .padding(.top, wrong == nil ? 76 : 38).padding(.bottom, 10)
                if let wrong { NoticeLine(tone: .warn, symbol: "exclamationmark.triangle", lead: "The command line tool does not match the app.", text: wrong.message) }
                InsetGroupCard {
                    fact("App", Self.appVersion, t)
                    line(t)
                    SettingRow(title: "Command line tool") {
                        if wrong != nil {
                            StatusPill(text: "\(cli), another version", tone: .warn)
                        } else {
                            value(store.cliVersion == nil ? "Not read yet" : "\(cli), matches the app", t)
                        }
                    }
                    line(t)
                    fact("This Mac", "\(ThisMac.name), \(ThisMac.chip)", t)
                }
                InsetGroupCard {
                    ForEach(Self.links) { one in
                        link(one.id, one.address, t)
                        line(t)
                    }
                    SettingRow(title: "Report a problem", text: "Copies versions and which reads failed. No log text.") {
                        SecondaryActionButton(title: isCopied ? "Copied" : "Copy details") { store.copyCommand(report, says: nil); isCopied = true }
                    }
                }
            }
            .frame(width: 560).frame(maxWidth: .infinity)
            .padding(.bottom, 20)
        }
    }

    private var cli: String { store.cliVersion?.shortText ?? "Unknown" }

    private var report: String {
        let system = ProcessInfo.processInfo.operatingSystemVersion
        return ProblemReport.text(
            app: Self.appVersion, cli: store.cliVersion?.version ?? "not read", system: "\(system.majorVersion).\(system.minorVersion).\(system.patchVersion)", chip: ThisMac.chip,
            errors: store.tracks.compactMapValues(\.error), silentProbes: Set((store.status?.errors ?? []) + (store.topology?.errors ?? [])).count
        )
    }

    static let appVersion = AppRelease.text(Bundle.main.infoDictionary)

    private func fact(_ title: String, _ text: String, _ t: MHTheme) -> some View { SettingRow(title: title) { value(text, t) } }

    private func value(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3).textSelection(.enabled)
    }

    private func link(_ title: String, _ address: String, _ t: MHTheme) -> some View {
        Button { if let url = URL(string: address) { NSWorkspace.shared.open(url) } } label: {
            SettingRow(title: title) { Image(systemName: "chevron.right").font(.system(size: 10, weight: .medium)).foregroundStyle(t.ink4).accessibilityHidden(true) }.contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityAddTraits(.isLink)
    }

    private func line(_ t: MHTheme) -> some View { Rectangle().fill(t.hairline).frame(height: 1).padding(.horizontal, 14) }
}
