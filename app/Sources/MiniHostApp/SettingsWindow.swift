import AppKit
import MiniHostCore
import SwiftUI

/// The window Settings: this Mac on top, the panes in groups below it, About at the foot. Each choice counts at once, so there is no button Save.
struct SettingsWindow: View {
    /// The whole window, and what is left of it below the title bar.
    static let size = CGSize(width: 740, height: 540), inside = CGSize(width: 740, height: 540 - 52)
    @ObservedObject var store: HostStore
    var agent = AgentStore.shared
    @ObservedObject var look = Look.shared
    @State private var search = ""
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        Group {
            if isSnapshot { drawn } else {
                NavigationSplitView(columnVisibility: .constant(.all)) {
                    sidebar.toolbar(removing: .sidebarToggle).frame(minWidth: 214).navigationSplitViewColumnWidth(214)
                } detail: {
                    pane.navigationTitle(store.settingsPane.title).toolbar {
                        ToolbarItemGroup(placement: .navigation) {
                            HeadButton(symbol: "chevron.left", label: "Back", isOff: store.settingsTrail.back.isEmpty) { store.walkSettings(isBack: true) }.keyboardShortcut("[", modifiers: .command)
                            HeadButton(symbol: "chevron.right", label: "Forward", isOff: store.settingsTrail.forward.isEmpty) { store.walkSettings(isBack: false) }.keyboardShortcut("]", modifiers: .command)
                        }
                    }
                    .modifier(PlainBar())
                }
                .frame(width: Self.inside.width, height: Self.inside.height)
            }
        }
        .environment(\.logos, store.logos)
        .onAppear { if !isSnapshot { store.settingsFileNote = nil; store.loginState = store.readLogin(); store.readCLIVersion(); store.readOwnUse() } }
    }

    private var pane: some View { SettingsPaneView(store: store, agent: agent, pane: store.settingsPane).clipped().background(PageGround()) }

    // MARK: - the sidebar

    private var sidebar: some View {
        let t = MHTheme(scheme), found = SettingsPane.found(search)
        return VStack(alignment: .leading, spacing: 0) {
            SearchField(text: $search, prompt: "Search Settings", width: nil, key: "f").padding(.bottom, 10)
            if search.trimmingCharacters(in: .whitespaces).isEmpty {
                panes(t)
            } else if found.isEmpty {
                Text("Nothing in Settings has that name").font(.system(size: 12)).foregroundStyle(t.ink3).padding(8)
                Spacer(minLength: 0)
            } else {
                SnapshotScroll {
                    VStack(alignment: .leading, spacing: 1) {
                        ForEach(found, id: \.pane) { (one: (pane: SettingsPane, rows: [String])) in
                            row(one.pane, t)
                            ForEach(one.rows, id: \.self) { (name: String) in
                                Button { store.settingsPane = one.pane } label: {
                                    Text(name).font(.system(size: 12)).foregroundStyle(t.ink2).lineLimit(1).padding(.leading, 36).frame(maxWidth: .infinity, minHeight: 24, alignment: .leading).contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
            }
        }
        .padding(.horizontal, 10).padding(.top, 8).padding(.bottom, 10)
        .frame(maxHeight: .infinity, alignment: .top)
        .background { if !look.isGlass { t.sidebarBG.ignoresSafeArea() } }
    }

    @ViewBuilder
    private func panes(_ t: MHTheme) -> some View {
        let sum = ThisMacSum(store)
        button(.thisMac, t, height: 44) {
            DeviceView(ThisMac.sign, fit: 28, 24).frame(width: 28)
            VStack(alignment: .leading, spacing: 1) {
                Text(sum.name).font(.system(size: 13, weight: .medium)).foregroundStyle(t.ink1)
                Text(sum.state).font(.system(size: 11)).foregroundStyle(sum.isFine ? t.ink3 : t.warnInk)
            }
            .lineLimit(1)
        }
        ForEach(SettingsPane.groups, id: \.first) { (group: [SettingsPane]) in
            VStack(spacing: 2) { ForEach(group) { (pane: SettingsPane) in row(pane, t) } }.padding(.top, 14)
        }
        Spacer(minLength: 0)
        row(.about, t)
    }

    private func row(_ pane: SettingsPane, _ t: MHTheme) -> some View {
        button(pane, t, height: 30) {
            SquircleIcon(symbol: pane.symbolName, colors: Self.colors(pane), size: 20)
            Text(pane.title).font(.system(size: 13)).foregroundStyle(t.ink1)
        }
    }

    private func button(_ pane: SettingsPane, _ t: MHTheme, height: CGFloat, @ViewBuilder _ content: () -> some View) -> some View {
        let isPicked = store.settingsPane == pane
        return Button { store.settingsPane = pane } label: {
            HStack(spacing: 8, content: content).padding(.horizontal, 8).frame(maxWidth: .infinity, minHeight: height, maxHeight: height, alignment: .leading)
                .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(isPicked ? t.sideBG : .clear)).contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityElement(children: .combine).accessibilityAddTraits(isPicked ? .isSelected : [])
    }

    private static func colors(_ pane: SettingsPane) -> [Color] {
        let color: UInt32 = switch pane {
        case .general, .thisMac, .about: 0x8A8F98
        case .appearance: 0x3A3D45
        case .machines: 0x2F7DE1
        case .menuBar: 0x8A63D2
        case .reading: 0x2E9E77
        case .agents: 0xE07B2E
        }
        return [MHTheme.hex(color), MHTheme.hex(color)]
    }

    // MARK: - a picture

    private var drawn: some View {
        let t = MHTheme(scheme)
        return HStack(spacing: 0) {
            VStack(spacing: 0) { WindowButtonsRow().padding(.leading, 8).frame(height: 44); sidebar }
                .frame(width: 214).background(look.isGlass ? AnyShapeStyle(t.glassSidebar) : AnyShapeStyle(t.sidebarBG))
            Rectangle().fill(t.hairline).frame(width: 1)
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 14) {
                    ForEach([true, false], id: \.self) { (isBack: Bool) in
                        Image(systemName: isBack ? "chevron.left" : "chevron.right").font(.system(size: 13, weight: .medium)).foregroundStyle((isBack ? store.settingsTrail.back : store.settingsTrail.forward).isEmpty ? t.ink4 : t.ink1)
                    }
                    Text(store.settingsPane.title).font(.system(size: 15, weight: .bold)).foregroundStyle(t.ink1).padding(.leading, 2)
                }
                .padding(.leading, 20).frame(height: 52)
                pane
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
        .background(look.isGlass ? AnyShapeStyle(t.glassGround) : AnyShapeStyle(t.windowBG))
    }
}

/// How this Mac is, in one line.
@MainActor
struct ThisMacSum {
    let name, state: String
    let isFine: Bool

    init(_ store: HostStore) {
        let count = store.attention.count
        name = store.things.home.macName ?? ThisMac.name
        state = store.status == nil ? "Not read yet" : count == 0 ? "All fine" : count == 1 ? "1 thing needs you" : "\(count) things need you"
        isFine = store.status == nil || count == 0
    }
}

/// How this Mac is, and what Mini Host itself is made of.
struct ThisMacPane: View {
    @ObservedObject var store: HostStore
    let choose: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), sum = ThisMacSum(store)
        SettingsGroup {
            HStack(spacing: 14) {
                DeviceView(ThisMac.sign, fit: 56, 42).frame(width: 56, height: 42).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(sum.name).font(.system(size: 14, weight: .semibold)).foregroundStyle(t.ink1)
                    Text("\(ThisMac.name), \(ThisMac.chip)").font(.system(size: 11.5)).foregroundStyle(t.ink3)
                }
                Spacer(minLength: 8)
                StatusPill(text: sum.state, tone: store.status == nil ? .muted : sum.isFine ? .ok : .warn)
            }
            .padding(12)
            RowLine()
            SettingRow(title: "Last read", text: store.reads.checkedAt(for: .overview).map { HumanNaming.dayOrTime($0, now: store.now) } ?? "Not read yet") {
                SecondaryActionButton(title: store.isRefreshing ? "Reading" : "Read Now", disabled: store.isRefreshing || store.isBeforeFirstLook) { store.refreshAll() }
            }
        }
        SettingsGroup(title: "Behind the app") {
            SettingRow(title: "Command line tool") { Text(store.cliVersion?.shortText ?? "Not read yet").font(.system(size: 12.5)).monospacedDigit().foregroundStyle(t.ink3).textSelection(.enabled) }
            RowLine()
            settingsFile
        }
        OwnUseRows(store: store)
    }

    @ViewBuilder
    private var settingsFile: some View {
        let file = store.cliVersion?.configPath
        if let problem = store.cliVersion?.settingsProblem {
            let fixed = "MINIHOST_CONFIG_PATH names this file, so the app cannot choose another one."
            SettingRow(title: "Settings of this host", text: [problem.text, store.isSettingsFileFixed ? fixed : store.settingsFileNote].compactMap { $0 }.joined(separator: " ")) {
                StatusPill(text: problem.word, tone: .warn)
                SecondaryActionButton(title: "Choose File\u{2026}", disabled: store.isSettingsFileFixed || store.isChoosingFile) { choose() }
            }
        } else if store.cliVersion?.noSettings == true {
            SettingRow(title: "Settings of this host", text: store.settingsFileNote ?? OnlyLooks.settingsRow) {
                SecondaryActionButton(title: "Choose File\u{2026}", disabled: store.isChoosingFile) { choose() }
            }
        } else {
            SettingRow(title: file.map { ($0 as NSString).lastPathComponent } ?? "Settings of this host", text: store.settingsFileNote ?? file.map { (($0 as NSString).deletingLastPathComponent as NSString).abbreviatingWithTildeInPath } ?? "Not read yet") {
                SecondaryActionButton(title: "Show in Finder", disabled: file == nil) {
                    if let file { NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: file)]) }
                }
            }
        }
    }
}
