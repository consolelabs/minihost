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
    /// A machine shows what it looks like.
    var device: DeviceShape.Sign?
    /// A product shows its logo.
    var sign: AnyView?
    @ViewBuilder let value: () -> Value
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        return HStack(spacing: 12) {
            if let device { DeviceView(device, fit: 30, 24).frame(width: 30, height: 26).accessibilityHidden(true) }
            if let sign { sign.accessibilityHidden(true) }
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                if !text.isEmpty { Text(text).font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true) }
            }
            Spacer(minLength: 0)
            value()
        }
        .padding(.horizontal, 12).padding(.vertical, 7).frame(minHeight: 38)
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
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        if isSnapshot { drawn } else {
            Toggle(label, isOn: Binding<Bool>(get: { isOn }, set: set)).toggleStyle(.switch).labelsHidden().controlSize(.mini).disabled(isOff)
                .opacity(isWaiting && isOn ? 0.6 : 1).help(isWaiting && isOn ? "On, not shared yet" : "")
        }
    }

    private var drawn: some View {
        let t = MHTheme(scheme)
        return Button { set(!isOn) } label: {
            Capsule().fill(!isOn ? t.subtleBG : isWaiting ? t.ink4 : t.accentFill).frame(width: 32, height: 16)
                .overlay(alignment: isOn ? .trailing : .leading) { Circle().fill(.white).shadow(color: .black.opacity(0.25), radius: 1, y: 1).padding(2) }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain).disabled(isOff).opacity(isOff ? 0.45 : 1)
        .accessibilityLabel(label).accessibilityValue(!isOn ? "Off" : isWaiting ? "On, not shared yet" : "On").accessibilityAddTraits(.isToggle)
    }
}

/// A group of rows: a section of the form of macOS, or a card in a picture.
struct SettingsGroup<Rows: View>: View {
    var title = "", note = ""
    @ViewBuilder let rows: () -> Rows
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !title.isEmpty { Text(title).font(.system(size: 13, weight: .semibold)).foregroundStyle(MHTheme(scheme).ink1).padding(.leading, 12).padding(.top, 4).accessibilityAddTraits(.isHeader) }
            InsetGroupCard(content: rows)
            if !note.isEmpty { Text(note).font(.system(size: 11.5)).foregroundStyle(MHTheme(scheme).ink3).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 12) }
        }
    }
}

struct SettingsPaneView: View {
    @ObservedObject var store: HostStore
    let agent: AgentStore
    @ObservedObject var look = Look.shared
    let pane: SettingsPane
    @State private var problem = ""
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        if pane == .agents { AgentPageView(agent: agent, now: store.now) { store.selectedSection = .needsYou; store.wantsWindow = true } }
        else { SnapshotScroll { VStack(alignment: .leading, spacing: 18) { rows }.pageEdges() }.background(PageGround()) }
    }

    @ViewBuilder private var rows: some View {
        switch pane {
        case .thisMac: ThisMacPane(store: store, choose: choose)
        case .general: general
        case .appearance: appearance
        case .machines: machines
        case .menuBar: menuBar
        case .reading: reading
        case .agents: EmptyView()
        case .about: AboutView(store: store)
        }
    }

    // MARK: - General

    @ViewBuilder private var general: some View {
        SettingsGroup {
            SettingRow(title: "Open at login", text: LoginItem.text(store.loginState, problem: problem)) {
                if store.loginState == .needsApproval { SecondaryActionButton(title: "Open Login Items") { SMAppService.openSystemSettingsLoginItems() } }
                Switch(label: "Open at login", isOn: store.loginState == .on, isOff: store.loginState == .unknown) { setLogin($0) }
            }
            RowLine()
            SettingRow(title: "Show in Dock", text: "Mini Host stays in the menu bar either way") {
                choice("Show in Dock", DockWhen.allCases, store.dockWhen, \.title) { store.setDockWhen($0) }
            }
            RowLine()
            SettingRow(title: "Welcome screen", text: "The first screen of the app. Nothing is reset") { SecondaryActionButton(title: "Show Again", disabled: store.isBeforeFirstLook) { store.showFirstAgain() } }
        }
        SettingsGroup(title: "Another Mac") {
            SettingRow(title: "Set up another Mac like this", text: "One file, without passwords") {
                SecondaryActionButton(title: "Save File\u{2026}") { CopyStore.shared.openMake(); store.wantsWindow = true }
            }
        }
        let ways = CleanUpWay.allCases.filter { $0 != .trash || isSnapshot || CleanUpWay.hasTrash || $0 == store.cleanUpWay }
        SettingsGroup(title: "Clean Up") {
            SettingRow(title: "What you clean", text: ways.count == 1 ? "\(store.cleanUpWay.text) The Trash needs macOS 15 or later." : store.cleanUpWay.text) {
                choice("What you clean", ways, store.cleanUpWay, \.title) { store.setCleanUpWay($0) }
            }
        }
    }

    private func setLogin(_ isOn: Bool) {
        do { try LoginItem.set(isOn); problem = "" } catch { problem = "macOS said no: \(error.localizedDescription)" }
        store.loginState = store.readLogin()
    }

    // MARK: - Appearance

    @ViewBuilder private var appearance: some View {
        SettingsGroup(title: "Colours") {
            HStack(spacing: 18) {
                Spacer(minLength: 0)
                ForEach(Brightness.allCases) { (one: Brightness) in swatch(one.title, isOn: look.brightness == one, press: { look.set(one) }) { LookPicture(brightness: one, style: .classic) } }
                Spacer(minLength: 0)
            }
            .padding(.vertical, 12)
        }
        SettingsGroup(title: "Style", note: look.isReduced ? "Reduce Transparency is on in macOS, so Mini Host stays Classic." : "Every page follows this, the map too. The accent colour comes from macOS.") {
            HStack(spacing: 18) {
                Spacer(minLength: 0)
                ForEach(PageStyle.allCases) { (one: PageStyle) in
                    swatch(one.title, isOn: look.style == one, press: { look.set(one) }) { LookPicture(brightness: look.brightness, style: one) }
                }
                Spacer(minLength: 0)
            }
            .padding(.vertical, 12)
        }
    }

    private func swatch(_ title: String, isOn: Bool, press: @escaping () -> Void, @ViewBuilder picture: () -> some View) -> some View {
        let t = MHTheme(scheme), shape = RoundedRectangle(cornerRadius: 9, style: .continuous)
        return Button(action: press) {
            VStack(spacing: 6) {
                picture().clipShape(shape).overlay(shape.strokeBorder(t.cardBorder, lineWidth: 0.5)).padding(3)
                    .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(isOn ? t.accentFill : .clear, lineWidth: 2.5))
                Text(title).font(.system(size: 11.5, weight: isOn ? .semibold : .regular)).foregroundStyle(t.ink1)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityLabel(title).accessibilityAddTraits(isOn ? .isSelected : [])
    }

    // MARK: - Machines

    @ViewBuilder private var machines: some View {
        let all = store.machines.mine
        SettingsGroup(note: "Mini Host only looks. What a machine is read with stands on its page.") {
            ForEach(all) { (machine: MyMachine) in
                if machine.id != all.first?.id { RowLine(leading: 54) }
                SettingRow(title: machine.name, text: way(machine), device: machine.sign) {
                    SecondaryActionButton(title: machine.canConnect ? "Connect\u{2026}" : "Open") {
                        store.openMachine(machine.id)
                        if machine.canConnect { store.apps.adding = AddMachineFlow(for: machine, home: store.things.home) }
                        store.wantsWindow = true
                    }
                }
            }
        }
        SecondaryActionButton(title: "Add Machine\u{2026}", disabled: store.isBeforeFirstLook) { store.apps.adding = AddMachineFlow(); store.wantsWindow = true }
        if let nodes = store.status?.tailnet, !nodes.isEmpty {
            SettingsGroup(title: "Ways to reach them") {
                ForEach(nodes) { (node: CLITailnetNode) in
                    if node.id != nodes.first?.id { RowLine() }
                    SettingRow(title: "Tailscale", text: node.name) { StatusPill(text: node.running ? "On" : "Off", tone: node.running ? .ok : .warn) }
                }
            }
        }
    }

    private func way(_ machine: MyMachine) -> String {
        switch machine.source {
        case .thisMac: "This Mac"
        case .node: machine.note.isEmpty ? "From the settings of this host" : machine.note
        case .added: "Read only, over SSH"
        case .seen: "Up or down only"
        }
    }

    // MARK: - Menu Bar

    @ViewBuilder private var menuBar: some View {
        SettingsGroup {
            SettingRow(title: "Number of things that need you") {
                Switch(label: "Number of things that need you", isOn: store.showsProblemCount) { store.setShowsProblemCount($0) }
            }
            RowLine()
            SettingRow(title: "Processor and memory next to the icon", text: "Mini Host then reads them all the time, also with its window closed") {
                Switch(label: "Processor and memory next to the icon", isOn: store.showsLoad) { store.setShowsLoad($0) }
            }
        }
        SettingsGroup(title: "In the panel") {
            ForEach(PanelPart.allCases) { (part: PanelPart) in
                if part != .needsYou { RowLine() }
                SettingRow(title: part.title) { Switch(label: part.title, isOn: !store.panelOff.contains(part)) { store.setPanel(part, isOn: $0) } }
            }
        }
    }

    // MARK: - Reading & Privacy

    @ViewBuilder private var reading: some View {
        SettingsGroup {
            SettingRow(title: "Read this Mac", text: "Apps, jobs, disks and network") { choice("Read this Mac", ReadEvery.allCases, store.readEvery, \.title) { store.setReadEvery($0) } }
            if let text = store.allNodes.readText {
                RowLine()
                SettingRow(title: "Read the other machines", text: text) { Text(store.readEvery.others) }
            }
            RowLine()
            MeasureUseRows(things: store.things) { (isOn: Bool) in store.setMeasuresUse(isOn) }
        }
    }

    private func choice<Value: Hashable & Identifiable>(_ title: String, _ all: [Value], _ picked: Value, _ name: KeyPath<Value, String>, set: @escaping (Value) -> Void) -> some View {
        ChoiceMenu(label: title, all: all.map { ($0, $0[keyPath: name]) }, picked: picked, pick: set)
    }

    private func choose() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [UTType(filenameExtension: "toml")].compactMap { $0 }
        panel.message = "Choose the minihost.toml of this Mac."
        if panel.runModal() == .OK, let path = panel.url?.path { store.chooseSettingsFile(path) }
    }
}

/// A small window in the look that a press gives.
private struct LookPicture: View {
    let brightness: Brightness, style: PageStyle

    var body: some View {
        ZStack(alignment: .bottomTrailing) {
            LinearGradient(colors: [MHTheme.hex(0x9CC3DA), MHTheme.hex(0x5C9480)], startPoint: .topLeading, endPoint: .bottomTrailing)
            HStack(spacing: 0) {
                switch brightness {
                case .light: window(isDark: false)
                case .dark: window(isDark: true)
                case .auto: ZStack { window(isDark: false); window(isDark: true).mask(alignment: .trailing) { Rectangle().frame(width: 32) } }
                }
            }
            .frame(width: 64, height: 40)
        }
        .frame(width: 82, height: 54)
    }

    private func window(isDark: Bool) -> some View {
        let part = style == .glass ? 0.45 : 1.0
        return HStack(spacing: 0) {
            Rectangle().fill(MHTheme.hex(isDark ? 0x2A2A2D : 0xE6E8EA, alpha: part)).frame(width: 19)
            Rectangle().fill(MHTheme.hex(isDark ? 0x1C1C1E : 0xFFFFFF, alpha: part))
        }
        .clipShape(UnevenRoundedRectangle(topLeadingRadius: 6))
    }
}

struct AboutView: View {
    @ObservedObject var store: HostStore
    @State private var isCopied = false
    @Environment(\.colorScheme) private var scheme
    private static let links = AppRelease.links(Bundle.main.infoDictionary)

    var body: some View {
        let t = MHTheme(scheme)
        let wrong = store.tracks.values.compactMap(\.error).first { $0.kind == .wrongVersion }
        VStack(spacing: 16) {
                VStack(spacing: 3) {
                    MiniHostAppIconView(size: 76).padding(.bottom, 8)
                    Text("Mini Host").font(.system(size: 20, weight: .bold)).tracking(-0.4).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                    Text("See and set up the Macs at home.").font(.system(size: 13)).foregroundStyle(t.ink3)
                }
                .padding(.top, 8).padding(.bottom, 4)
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
                    SettingRow(title: "Report a problem", text: "Copies versions and which reads failed. No log text") {
                        SecondaryActionButton(title: isCopied ? "Copied" : "Copy Details") { store.copyCommand(report, says: nil); isCopied = true }
                    }
                }
            }
        .frame(maxWidth: .infinity)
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

    private func line(_ t: MHTheme) -> some View { Rectangle().fill(t.hairline).frame(height: 0.5).padding(.horizontal, 14) }
}
