import AppKit
import MiniHostCore
import SwiftUI

/// "For AI agents". It reads only when it is open, and only a press changes a switch or the list of Claude Code.
@MainActor
final class AgentStore: ObservableObject {
    static let shared = AgentStore()

    @Published private(set) var isOpen = false
    @Published private(set) var read = AgentPage.Read()
    /// The command stands on this sheet before it runs.
    @Published var showsCommand = false
    @Published private(set) var isReading = false
    private let client: MinihostCLIClient
    private let files: AgentFiles

    init(client: MinihostCLIClient = MinihostCLIClient()) { (self.client, files) = (client, AgentFiles(home: client.home)) }

    /// For a picture: what was read, and nothing is read again.
    func draw(_ read: AgentPage.Read, showsCommand: Bool) { (isOpen, self.read, self.showsCommand) = (true, read, showsCommand) }

    /// The pane AI Agents of Settings is open.
    func open() {
        isOpen = true
        readAgain()
    }

    func close() { if isOpen { (isOpen, showsCommand, read.copied) = (false, false, nil) } }

    func readAgain() {
        let settings = files.settings
        if !settings.isNew || !read.settings.isNew { read.settings = settings } // what a person pressed before the first Connect stays
        read.asked = files.asked
        look(apply: false)
    }

    func set(_ change: (inout AgentSettings) -> Void) {
        let pressed = files.press(read.settings, change)
        (read.settings, read.error) = (pressed.settings, pressed.error?.message)
    }

    private func shares() -> Bool {
        read.error = files.share(read.settings)?.message
        read.settings = files.settings
        return read.error == nil
    }

    /// Only the button on the sheet calls this, below the command.
    func connect() {
        showsCommand = false
        if shares() { look(apply: true) }
    }

    private func look(apply: Bool) {
        guard !isReading else { return }
        let c = client
        (isReading, read.isConnecting) = (true, apply)
        Task {
            let answer = await Blocking(priority: .userInitiated) { c.agentConnect(apply: apply) }.value
            isReading = false
            read.take(answer)
        }
    }

    func copySettings() {
        guard let settings = read.connection?.settings, shares() else { return }
        put(settings, .other)
    }

    func copyText() {
        guard !read.isCopying, shares() else { return }
        let c = client
        read.isCopying = true
        Task {
            let answer = await Blocking(priority: .userInitiated) { c.agentText() }.value
            read.isCopying = false
            // Who left the page may have copied something else since.
            guard isOpen else { return }
            switch answer {
            case .success(let text): put(text, .text)
            case .failure(let error): read.error = error.message
            }
        }
    }

    private func put(_ text: String, _ way: AgentPage.Way) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        read.copied = way
    }
}

/// The pane AI Agents of Settings. AgentPage decides every word.
struct AgentPageView: View {
    @ObservedObject var agent: AgentStore
    @Environment(\.colorScheme) private var scheme
    var now = Date()
    var openNeedsYou: () -> Void = {}
    @Environment(\.logos) private var logos
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        let t = MHTheme(scheme), page = AgentPage(agent.read, now: now)
        SnapshotScroll {
            VStack(alignment: .leading, spacing: 18) {
                SettingsGroup {
                    SettingRow(title: page.isNew ? AgentPage.nothingYet : page.asked, text: AgentPage.subtitle) {
                        SecondaryActionButton(title: agent.isReading ? "Reading" : "Read Again", disabled: agent.isReading) { agent.readAgain() }
                    }
                }
                if let warning = page.warning { said(warning, t) }
                left(page, t)
                right(page, t)
            }
            .pageEdges()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(PageGround())
        .onAppear { if !isSnapshot { agent.open() } }
        .onDisappear { if !isSnapshot { agent.close() } }
        .sheet(isPresented: $agent.showsCommand) { AgentCommandSheet(agent: agent) }
    }

    private func said(_ words: String, _ t: MHTheme) -> some View {
        Text(words).font(.system(size: 11.5)).foregroundStyle(t.warnInk).textSelection(.enabled).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 12)
    }

    // MARK: What it may read and do

    @ViewBuilder
    private func left(_ page: AgentPage, _ t: MHTheme) -> some View {
        SettingsGroup(title: "It may read") {
            ForEach(page.rows) { (row: AgentPage.Row) in
                SettingRow(title: row.part.title, text: row.words) {
                    Switch(label: row.part.title, isOn: row.isOn, isOff: !row.canPress, isWaiting: page.isNew) { (isOn: Bool) in
                        agent.set { (settings: inout AgentSettings) in if isOn { settings.read.insert(row.part) } else { settings.read.remove(row.part) } }
                    }
                }
                RowLine()
            }
            SettingRow(title: AgentPage.never.title, text: AgentPage.never.words) {
                Image(systemName: "lock.fill").font(.system(size: 12)).foregroundStyle(t.ink4).frame(width: 36).accessibilityHidden(true)
            }
        }
        SettingsGroup(title: "It may do") {
            ForEach(page.choices) { (choice: AgentPage.Choice) in
                if choice.prepares { RowLine() }
                Button { agent.set { (settings: inout AgentSettings) in settings.prepares = choice.prepares } } label: {
                    SettingRow(title: choice.title, text: choice.words) { radio(choice.isOn, t).frame(width: 36) }.contentShape(Rectangle())
                }
                .buttonStyle(.plain).accessibilityAddTraits(choice.isOn ? [.isSelected] : [])
            }
        }
    }

    private func radio(_ isOn: Bool, _ t: MHTheme) -> some View {
        ZStack {
            Circle().fill(isOn ? t.accentFill : t.isDark ? .clear : .white)
            if isOn { Circle().fill(Color.white).frame(width: 6, height: 6) } else { Circle().strokeBorder(t.ink4.opacity(0.6), lineWidth: 1.2) }
        }
        .frame(width: 16, height: 16).accessibilityHidden(true)
    }

    // MARK: Connect, and an example

    @ViewBuilder
    private func sign(_ way: AgentPage.Way) -> some View {
        switch way {
        case .claude: SignTile(sign: (logos ?? Signs.catalog).logo(of: .title("Claude")).sign, size: 24) { tile("sparkle", 0xD97757) }
        case .other: tile("sparkle", 0x8A63D2)
        case .text: tile("doc.text", 0x777C86)
        }
    }

    private func tile(_ symbol: String, _ color: UInt32) -> SquircleIcon { SquircleIcon(symbol: symbol, colors: [MHTheme.hex(color), MHTheme.hex(color)], size: 24) }

    @ViewBuilder
    private func right(_ page: AgentPage, _ t: MHTheme) -> some View {
        SettingsGroup(title: "Connect") {
            ForEach(page.ways) { (row: AgentPage.WayRow) in
                if row.way != .claude { RowLine(leading: 48) }
                SettingRow(title: row.way.rawValue, text: row.words, sign: AnyView(sign(row.way))) {
                    if let button = row.button {
                        SecondaryActionButton(title: button, disabled: !row.canPress) {
                            switch row.way {
                            case .claude: agent.showsCommand = true
                            case .other: agent.copySettings()
                            case .text: agent.copyText()
                            }
                        }
                        .fixedSize().accessibilityLabel("\(button), \(row.way.rawValue)")
                    }
                }
            }
        }
        if let error = page.error { said(error, t) }
        SettingsGroup(title: "Then you can ask", note: "An example.") {
            ForEach(Array(AgentPage.example.enumerated()), id: \.offset) { (at: Int, one: AgentPage.Line) in
                if at > 0 { RowLine() }
                SettingRow(title: "\u{201C}\(one.ask)\u{201D}", text: "\(one.answer)\n\(one.small)") {
                    if let button = one.button { SecondaryActionButton(title: button) { openNeedsYou() }.fixedSize() }
                }
            }
        }
    }
}

/// The exact command, before it runs.
struct AgentCommandSheet: View {
    @ObservedObject var agent: AgentStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 14) {
            Text(AgentPage.sheetTitle).font(.system(size: 16, weight: .bold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
            Text(AgentPage.sheetWords).font(.system(size: 12)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
            CommandText(command: agent.read.connection?.command ?? "")
            Text(AgentPage.undo).font(.system(size: 11.5)).foregroundStyle(t.ink3).textSelection(.enabled)
            HStack(spacing: 8) {
                Spacer(minLength: 0)
                SecondaryActionButton(title: "Cancel", key: .cancelAction) { agent.showsCommand = false }
                SecondaryActionButton(title: "Run the Command", primary: true) { agent.connect() }
            }
        }
        .padding(20).frame(width: 460).background(t.windowBG)
    }
}
