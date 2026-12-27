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

    /// For Home: "Let an AI agent know this home" and "Connect an agent".
    func open() {
        CopyStore.shared.close()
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

/// AgentPage decides every word.
struct AgentPageView: View {
    @ObservedObject var agent: AgentStore
    var now = Date()
    var openNeedsYou: () -> Void = {}
    @Environment(\.logos) private var logos

    var body: some View {
        let t = MHTheme(.light), page = AgentPage(agent.read, now: now) // the pages about the home are drawn in light only
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Button { agent.close() } label: {
                    Image(systemName: "chevron.left").font(.system(size: 14, weight: .semibold)).foregroundStyle(t.ink2).frame(width: 22, height: 28).contentShape(Rectangle())
                }
                .buttonStyle(.plain).keyboardShortcut("[", modifiers: .command).accessibilityLabel("Back")
                VStack(alignment: .leading, spacing: 1) {
                    Text(AgentPage.title).font(.system(size: 20, weight: .bold)).tracking(-0.44).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                    Text(AgentPage.subtitle).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(1)
                }
                Spacer(minLength: 8)
                HeadButton(symbol: "arrow.clockwise", label: agent.isReading ? "Reading" : "Read Again", isOff: agent.isReading, key: KeyboardShortcut("r")) { agent.readAgain() }
            }
            .padding(.leading, 16).padding(.trailing, 20).frame(height: 65)
            SnapshotScroll {
                HStack(alignment: .top, spacing: 20) {
                    VStack(alignment: .leading, spacing: 14) { left(page, t) }.frame(maxWidth: .infinity, alignment: .leading)
                    VStack(alignment: .leading, spacing: 14) { right(page, t) }.frame(width: 293)
                }
                .pageEdges()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(t.windowBG)
        .environment(\.colorScheme, .light)
        .sheet(isPresented: $agent.showsCommand) { AgentCommandSheet(agent: agent) }
    }

    // MARK: What it may read and do

    @ViewBuilder
    private func left(_ page: AgentPage, _ t: MHTheme) -> some View {
        if let warning = page.warning { Text(warning).font(.system(size: 12)).foregroundStyle(t.warnInk).fixedSize(horizontal: false, vertical: true).padding(.leading, 12) }
        if page.isNew { Text(AgentPage.nothingYet).font(.system(size: 12)).foregroundStyle(t.ink2).padding(.leading, 12) }
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "It may read")
            InsetGroupCard {
                ForEach(page.rows) { (row: AgentPage.Row) in
                    line(sign(row.part), row.part.title, row.words, t) {
                        Switch(label: row.part.title, isOn: row.isOn, isOff: !row.canPress, isWaiting: page.isNew) { (isOn: Bool) in
                            agent.set { (settings: inout AgentSettings) in if isOn { settings.read.insert(row.part) } else { settings.read.remove(row.part) } }
                        }
                    }
                    rule(t, 48)
                }
                line(tile("lock.fill", 0x777C86), AgentPage.never.title, AgentPage.never.words, t) {
                    Image(systemName: "lock.fill").font(.system(size: 12)).foregroundStyle(t.ink4).frame(width: 18).accessibilityHidden(true)
                }
            }
        }
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "It may do")
            InsetGroupCard {
                ForEach(page.choices) { (choice: AgentPage.Choice) in
                    if choice.prepares { rule(t, 42) }
                    Button { agent.set { (settings: inout AgentSettings) in settings.prepares = choice.prepares } } label: {
                        line(radio(choice.isOn, t), choice.title, choice.words, t) { EmptyView() }.contentShape(Rectangle())
                    }
                    .buttonStyle(.plain).accessibilityAddTraits(choice.isOn ? [.isSelected] : [])
                }
            }
        }
    }

    private func radio(_ isOn: Bool, _ t: MHTheme) -> some View {
        ZStack {
            Circle().fill(isOn ? t.accentFill : Color.white)
            if isOn { Circle().fill(Color.white).frame(width: 6, height: 6) } else { Circle().strokeBorder(t.ink4.opacity(0.6), lineWidth: 1.2) }
        }
        .frame(width: 16, height: 16).accessibilityHidden(true)
    }

    private func rule(_ t: MHTheme, _ inset: CGFloat) -> some View { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, inset) }

    private func line<Lead: View, End: View>(_ lead: Lead, _ title: String, _ words: String, _ t: MHTheme, @ViewBuilder end: () -> End) -> some View {
        HStack(spacing: 11) {
            lead
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                Text(words).font(.system(size: 11.5)).foregroundStyle(t.ink3).help(words)
            }
            .lineLimit(1)
            Spacer(minLength: 8)
            end()
        }
        .padding(.horizontal, 13).frame(height: 50)
    }

    private func tile(_ symbol: String, _ color: UInt32, _ size: CGFloat = 24) -> SquircleIcon { SquircleIcon(symbol: symbol, colors: [MHTheme.hex(color), MHTheme.hex(color)], size: size) }

    private func sign(_ part: AgentPart) -> SquircleIcon {
        switch part {
        case .machines: tile("desktopcomputer", 0x5F6672)
        case .jobs: tile("list.bullet", 0x1184FE)
        case .logs: tile("doc.text", 0x1184FE)
        case .services: tile("square.grid.2x2.fill", 0x2E9E77)
        case .backups: tile("clock.arrow.circlepath", 0x0C9A66)
        case .devices: tile("wifi", 0x6A75EA)
        }
    }

    // MARK: Connect, and an example

    @ViewBuilder
    private func right(_ page: AgentPage, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "Connect")
            PanelCard {
                ForEach(page.ways) { (row: AgentPage.WayRow) in
                    if row.way != .claude { rule(t, 45) }
                    way(row, t)
                }
            }
            if let error = page.error { Text(error).font(.system(size: 11.5)).foregroundStyle(t.warnInk).textSelection(.enabled).fixedSize(horizontal: false, vertical: true).padding(.leading, 12) }
            Text(page.asked).font(.system(size: 11.5)).foregroundStyle(t.ink3).padding(.leading, 12)
        }
        VStack(alignment: .leading, spacing: 8) {
            GroupTitle(title: "Then you can ask", detail: "Example")
            ForEach(AgentPage.example, id: \.ask) { (one: AgentPage.Line) in example(one, t) }
        }
    }

    private func way(_ row: AgentPage.WayRow, _ t: MHTheme) -> some View {
        HStack(spacing: 10) {
            switch row.way {
            case .claude: SignTile(sign: (logos ?? Signs.catalog).logo(of: .title("Claude")).sign, size: 26) { tile("sparkle", 0xD97757, 26) }
            case .other: tile("sparkle", 0x8A63D2, 26)
            case .text: tile("doc.text", 0x777C86, 26)
            }
            VStack(alignment: .leading, spacing: 1) {
                Text(row.way.rawValue).font(.system(size: 12.5)).foregroundStyle(t.ink1)
                Text(row.words).font(.system(size: 11.5)).foregroundStyle(t.ink3).help(row.words)
            }
            .lineLimit(1)
            Spacer(minLength: 4)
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
        .padding(.horizontal, 9).frame(height: 44)
    }

    @ViewBuilder
    private func example(_ one: AgentPage.Line, _ t: MHTheme) -> some View {
        Text(one.ask).font(.system(size: 12)).foregroundStyle(t.ink1)
            .padding(.horizontal, 11).padding(.vertical, 8).background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(t.accentSoft))
            .frame(maxWidth: .infinity, alignment: .trailing).padding(.leading, 60)
        VStack(alignment: .leading, spacing: 4) {
            Text(one.answer).font(.system(size: 12)).foregroundStyle(t.ink1)
            Text(one.small).font(.system(size: 11)).foregroundStyle(t.ink3)
            if let button = one.button { SecondaryActionButton(title: button) { openNeedsYou() }.fixedSize().padding(.top, 3) }
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal, 11).padding(.vertical, 8).frame(maxWidth: 262, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(t.surfaceBG))
    }
}

/// The exact command, before it runs.
struct AgentCommandSheet: View {
    @ObservedObject var agent: AgentStore

    var body: some View {
        let t = MHTheme(.light)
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
        .padding(20).frame(width: 460).background(t.windowBG).environment(\.colorScheme, .light)
    }
}
