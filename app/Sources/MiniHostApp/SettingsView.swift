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

    @Environment(\.isInForm) private var isInForm

    var body: some View {
        if isInForm {
            LabeledContent { HStack(spacing: 8, content: value) } label: {
                Text(title)
                if !text.isEmpty { Text(text) }
            }
        } else { drawn }
    }

    private var drawn: some View {
        let t = MHTheme(scheme)
        return HStack(spacing: 12) {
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
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        if isSnapshot { drawn } else {
            Toggle(label, isOn: Binding<Bool>(get: { isOn }, set: set)).toggleStyle(.switch).labelsHidden().controlSize(.small).disabled(isOff)
                .opacity(isWaiting && isOn ? 0.6 : 1).help(isWaiting && isOn ? "On, not shared yet" : "")
        }
    }

    private var drawn: some View {
        let t = MHTheme(scheme)
        return Button { set(!isOn) } label: {
            Capsule().fill(!isOn ? t.subtleBG : isWaiting ? t.ink4 : t.accentFill).frame(width: 36, height: 21)
                .overlay(alignment: isOn ? .trailing : .leading) { Circle().fill(.white).shadow(color: .black.opacity(0.25), radius: 1, y: 1).padding(2) }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain).disabled(isOff).opacity(isOff ? 0.45 : 1)
        .accessibilityLabel(label).accessibilityValue(!isOn ? "Off" : isWaiting ? "On, not shared yet" : "On").accessibilityAddTraits(.isToggle)
    }
}

/// The window Settings: six panes. Each choice counts at once, so there is no button Save.
struct SettingsWindow: View {
    @ObservedObject var store: HostStore
    var agent = AgentStore.shared
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        Group {
            if isSnapshot { drawn } else {
                NavigationSplitView(columnVisibility: .constant(.all)) {
                    List(selection: Binding<SettingsPane?>(get: { store.settingsPane }, set: { if let pane = $0 { store.settingsPane = pane } })) {
                        ForEach(SettingsPane.allCases) { (pane: SettingsPane) in label(pane).tag(pane) }
                    }
                    .frame(minWidth: 210).navigationSplitViewColumnWidth(min: 210, ideal: 215, max: 230).toolbar(removing: .sidebarToggle)
                } detail: {
                    SettingsPaneView(store: store, agent: agent, pane: store.settingsPane).navigationTitle(store.settingsPane.title)
                }
                .frame(width: 760, height: 560)
            }
        }
        .environment(\.logos, store.logos)
        .onAppear { if !isSnapshot { store.settingsFileNote = nil; store.loginState = store.readLogin(); store.readCLIVersion(); store.readOwnUse() } }
    }

    private func label(_ pane: SettingsPane) -> some View {
        HStack(spacing: 8) { SquircleIcon(symbol: pane.symbolName, colors: Self.colors(pane), size: 20); Text(pane.title) }
    }

    private static func colors(_ pane: SettingsPane) -> [Color] {
        let color: UInt32 = switch pane {
        case .general: 0x8A8F98
        case .appearance: 0x3A3D45
        case .machines: 0x2F7DE1
        case .menuBar: 0x8A63D2
        case .reading: 0x2E9E77
        case .agents: 0xE07B2E
        }
        return [MHTheme.hex(color), MHTheme.hex(color)]
    }

    private var drawn: some View {
        let t = MHTheme(scheme)
        return HStack(spacing: 0) {
            VStack(alignment: .leading, spacing: 2) {
                WindowButtonsRow().padding(.bottom, 8)
                ForEach(SettingsPane.allCases) { (pane: SettingsPane) in
                    label(pane).font(.system(size: 13)).foregroundStyle(t.ink1).padding(.horizontal, 7).frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
                        .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(pane == store.settingsPane ? t.subtleBG : .clear))
                }
                Spacer(minLength: 0)
            }
            .padding(10).frame(width: 200).background(Look.shared.isGlass ? AnyShapeStyle(t.glassSidebar) : AnyShapeStyle(t.sidebarBG))
            Rectangle().fill(t.hairline).frame(width: 1)
            VStack(alignment: .leading, spacing: 0) {
                Text(store.settingsPane.title).font(.system(size: 15, weight: .bold)).foregroundStyle(t.ink1).padding(.leading, 20).frame(height: 52)
                SettingsPaneView(store: store, agent: agent, pane: store.settingsPane)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
        .background(Look.shared.isGlass ? AnyShapeStyle(t.glassGround) : AnyShapeStyle(t.windowBG))
    }
}

/// A group of rows: a section of the form of macOS, or a card in a picture.
struct SettingsGroup<Rows: View>: View {
    var title = "", note = ""
    @ViewBuilder let rows: () -> Rows
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isInForm) private var isInForm

    var body: some View {
        if isInForm {
            Section { rows() } header: { if !title.isEmpty { Text(title) } } footer: { if !note.isEmpty { Text(note).font(.footnote).foregroundStyle(.secondary).multilineTextAlignment(.leading).frame(maxWidth: .infinity, alignment: .leading) } }
        } else {
            VStack(alignment: .leading, spacing: 6) {
                if !title.isEmpty { GroupTitle(title: title) }
                InsetGroupCard(content: rows)
                if !note.isEmpty { Text(note).font(.system(size: 11.5)).foregroundStyle(MHTheme(scheme).ink3).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 12) }
            }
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
        else if isSnapshot { SnapshotScroll { VStack(alignment: .leading, spacing: 18) { rows }.pageEdges() } }
        else { Form { rows.environment(\.isInForm, true) }.formStyle(.grouped) }
    }

    @ViewBuilder private var rows: some View {
        switch pane {
        case .general: general
        case .appearance: appearance
        case .machines: machines
        case .menuBar: menuBar
        case .reading: reading
        case .agents: EmptyView()
        }
    }

    // MARK: - General

    @ViewBuilder private var general: some View {
        SettingsGroup {
            SettingRow(title: "Open at login", text: LoginItem.text(store.loginState, problem: problem)) {
                if store.loginState == .needsApproval { SecondaryActionButton(title: "Open Login Items") { SMAppService.openSystemSettingsLoginItems() } }
                Switch(label: "Open at login", isOn: store.loginState == .on, isOff: store.loginState == .unknown) { setLogin($0) }
            }
            RowLine(leading: 14)
            SettingRow(title: "Show in Dock", text: "Mini Host stays in the menu bar either way.") {
                choice("Show in Dock", DockWhen.allCases, store.dockWhen, \.title) { store.setDockWhen($0) }
            }
            RowLine(leading: 14)
            SettingRow(title: "Version", text: AboutView.appVersion) { SecondaryActionButton(title: "About\u{2026}") { store.wantsAbout = true } }
        }
        SettingsGroup(title: "Another Mac") {
            SettingRow(title: "Set up another Mac like this", text: "One file, without passwords.") {
                SecondaryActionButton(title: "Make a File\u{2026}") { CopyStore.shared.openMake(); store.wantsWindow = true }
            }
        }
        SettingsGroup(title: "Clean Up") { CleanUpRows(store: store) }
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
        SettingsGroup(title: isSnapshot ? "" : "My machines", note: "Mini Host only looks. What a machine is read with stands on its page.") {
            ForEach(all) { (machine: MyMachine) in
                if machine.id != all.first?.id { RowLine(leading: 14) }
                SettingRow(title: machine.name, text: way(machine)) {
                    SecondaryActionButton(title: machine.canConnect ? "Connect\u{2026}" : "Open") {
                        store.openMachine(machine.id)
                        if machine.canConnect { store.apps.adding = AddMachineFlow(for: machine, home: store.things.home) }
                        store.wantsWindow = true
                    }
                }
            }
            RowLine(leading: 14)
            SettingRow(title: "Another machine", text: "At home, on your tailnet, or a server.") {
                SecondaryActionButton(title: "Add Machine\u{2026}", disabled: store.isBeforeFirstLook) { store.apps.adding = AddMachineFlow(); store.wantsWindow = true }
            }
        }
        if let nodes = store.status?.tailnet, !nodes.isEmpty {
            SettingsGroup(title: "Ways to reach them") {
                ForEach(nodes) { (node: CLITailnetNode) in
                    if node.id != nodes.first?.id { RowLine(leading: 14) }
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
            RowLine(leading: 14)
            SettingRow(title: "Processor and memory next to the icon", text: "Mini Host then reads them all the time, also with its window closed.") {
                Switch(label: "Processor and memory next to the icon", isOn: store.showsLoad) { store.setShowsLoad($0) }
            }
        }
        SettingsGroup(title: "In the panel") {
            ForEach(PanelPart.allCases) { (part: PanelPart) in
                if part != .needsYou { RowLine(leading: 14) }
                SettingRow(title: part.title) { Switch(label: part.title, isOn: !store.panelOff.contains(part)) { store.setPanel(part, isOn: $0) } }
            }
        }
    }

    // MARK: - Reading & Privacy

    @ViewBuilder private var reading: some View {
        SettingsGroup {
            SettingRow(title: "Read this Mac", text: "Apps, jobs, disks and network.") { choice("Read this Mac", ReadEvery.allCases, store.readEvery, \.title) { store.setReadEvery($0) } }
            if let text = store.allNodes.readText {
                RowLine(leading: 14)
                SettingRow(title: "Read the other machines", text: text) { Text(store.readEvery.others) }
            }
            RowLine(leading: 14)
            MeasureUseRows(things: store.things) { (isOn: Bool) in store.setMeasuresUse(isOn) }
        }
        SettingsGroup(title: "Settings file") { settingsFile }
        OwnUseRows(store: store)
    }

    /// The menu of macOS for one choice of a few. A picture shows only what is picked.
    @ViewBuilder
    private func choice<Value: Hashable & Identifiable>(_ title: String, _ all: [Value], _ picked: Value, _ name: KeyPath<Value, String>, set: @escaping (Value) -> Void) -> some View {
        if isSnapshot {
            let t = MHTheme(scheme)
            HStack(spacing: 5) { Text(picked[keyPath: name]); Image(systemName: "chevron.up.chevron.down").font(.system(size: 9, weight: .semibold)) }.font(.system(size: 13)).foregroundStyle(t.ink2)
        } else {
            Picker(title, selection: Binding<Value>(get: { picked }, set: set)) { ForEach(all) { (one: Value) in Text(one[keyPath: name]).tag(one) } }.labelsHidden().pickerStyle(.menu).fixedSize()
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
        SnapshotScroll {
            VStack(spacing: 16) {
                VStack(spacing: 3) {
                    MiniHostAppIconView(size: 92).shadow(color: .black.opacity(0.22), radius: 7, y: 6).padding(.bottom, 12)
                    Text("Mini Host").font(.system(size: 24, weight: .bold)).tracking(-0.6).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                    Text("See and set up the Macs at home.").font(.system(size: 13)).foregroundStyle(t.ink3)
                }
                .padding(.top, wrong == nil ? 30 : 16).padding(.bottom, 10)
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
            .frame(width: 460).frame(maxWidth: .infinity)
            .padding(.bottom, 20)
        }
        .frame(width: 520, height: 560).background(t.windowBG)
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
