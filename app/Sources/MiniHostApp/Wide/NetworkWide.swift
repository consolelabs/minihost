import MiniHostCore
import SwiftUI

/// Open Ports and Web Addresses of the page Network. WaysIn and PortRows in the core decide all words, rows and their order.
struct NetworkWide: View {
    /// Only a drawn state sets it.
    nonisolated(unsafe) static var opensMore = false
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @State private var opened: Set<String> = NetworkWide.opensMore ? ["More about this network"] : []
    @State private var help: NetHelp?
    @Environment(\.colorScheme) private var scheme
    private var showsPorts: Bool { store.networkTab == .ports }
    private var t: MHTheme { MHTheme(scheme) }

    private var page: NetPage {
        let every = TimeInterval(store.readEvery.rawValue), asked = things.told.hasLookedAround
        let home = WaysIn.home(things.home, map: store.topology, track: store.tracks[.topology], readEvery: every)
        if showsPorts { return PortRows.page(home, things.ports, problem: things.portsProblem, asked: asked, now: store.now) }
        let more = MoreRows.group(home, store.topology?.network, store.devices, store.status?.tailnet ?? [], store.allNodes, reads: store.reads, helper: store.client.binaryPath, now: store.now)
        return WaysIn.page(home, map: store.topology, ports: things.ports, asked: asked, mac: ThisMac.name, more: more, now: store.now)
    }

    var body: some View {
        let page = page
        content(page).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            .modifier(NetworkHead(host: store, things: things, tab: store.networkTab, subtitle: page.subtitle))
            .sheet(item: $help) { (help: NetHelp) in
            NetHelpSheet(store: store, help: help, putBack: { (id: PortID) in things.changePorts { $0.say(isFine: false, id) } }) { self.help = nil }
        }
    }

    @ViewBuilder private func content(_ page: NetPage) -> some View {
        switch page.cover {
        case .noHelper: PageCoverView(store: store, cover: .noHelper)
        case .invite: invite
        case nil:
            groups(page)
        }
    }

    private func groups(_ page: NetPage) -> some View {
        ScrollViewReader { (scroll: ScrollViewProxy) in SnapshotScroll {
            VStack(alignment: .leading, spacing: 16) {
                ForEach([page.warning, page.line].compactMap { $0 }, id: \.lead) { (line: NetPage.Line) in notice(line) }
                if let none = page.none { nothing(none) }
                ForEach(page.groups) { (group: NetGroup) in groupView(group) }
                if let note = page.note { Text(note).font(.system(size: 12)).foregroundStyle(t.ink3).padding(.horizontal, 12) }
            }
            .pageEdges()
        }
        .onAppear { lead(to: store.chosenRow, scroll) }
        .onChange(of: store.chosenRow) { _, id in lead(to: id, scroll) }
        }
    }

    /// The row can be in the group that is closed, or behind Ports.
    private func lead(to id: String?, _ scroll: ScrollViewProxy) {
        guard let id else { return }
        let tab = id.hasPrefix(PortRows.look) ? HostStore.NetworkTab.ports : .addresses
        if store.networkTab != tab { store.openNetwork(tab) }
        if id.hasPrefix("more") { opened.insert("More about this network") }
        // The page has its height only after this pass.
        DispatchQueue.main.async { scroll.scrollTo(NetworkIssue.row(of: id), anchor: .center) }
    }

    private var invite: some View {
        VStack(spacing: 12) {
            Text("Mini Host looks at your network after you allow it. macOS asks you once.").font(.system(size: 12)).foregroundStyle(t.ink3)
            SecondaryActionButton(title: "Look Around", primary: true) { press(.lookAround) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func notice(_ line: NetPage.Line) -> some View {
        let symbol = line.button == .tryAgain ? "exclamationmark.triangle" : "clock"
        return NoticeLine(tone: line.isWarning ? .warn : .muted, symbol: symbol, lead: line.lead, text: line.text, button: line.button?.rawValue) { if let button = line.button { press(button) } }
    }

    private func nothing(_ text: String) -> some View {
        InsetGroupCard {
            HStack(spacing: 12) {
                Image(systemName: "checkmark.circle").font(.system(size: 16)).foregroundStyle(t.okInk).accessibilityHidden(true)
                    .frame(width: 34, height: 34).background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(t.okSoft))
                VStack(alignment: .leading, spacing: 1) {
                    Text("No open port was found.").font(.system(size: 14.5)).foregroundStyle(t.ink1)
                    Text(text).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3)
                }
                Spacer(minLength: 0)
                SecondaryActionButton(title: "Look Again") { press(.lookAgain) }
            }
            .padding(12)
        }
    }

    /// It starts where the words of a row start.
    private var line: some View { Rectangle().fill(t.hairline).frame(height: 0.5).padding(.leading, 52) }

    private func groupView(_ group: NetGroup) -> some View {
        let isOpen = opened.contains(group.id), rows = isOpen ? group.rows + group.more : group.rows
        return VStack(alignment: .leading, spacing: 6) {
            GroupTitle(title: group.title, detail: group.detail)
            InsetGroupCard {
                ForEach(rows) { (row: NetRow) in
                    if row.id != rows.first?.id { line }
                    if let heading = row.heading { Text(heading).font(.system(size: 11.5, weight: .semibold)).monospacedDigit().foregroundStyle(t.ink2).padding(.leading, 68).padding(.top, 9).frame(maxWidth: .infinity, alignment: .leading).accessibilityAddTraits(.isHeader) }
                    Group { if group.isClosed, row.id == rows.first?.id { toggle(row, group) } else { rowView(row) } }
                        .chosen(store.chosenRow.map(NetworkIssue.row) == row.id, t).id(row.id)
                }
                if !group.isClosed, !group.more.isEmpty {
                    line
                    toggle(group.opener, group)
                }
            }
        }
    }

    private func toggle(_ row: NetRow, _ group: NetGroup) -> some View {
        var shown = row
        if opened.contains(group.id) { shown.link = "Hide" }
        return pressed(shown) { opened.formSymmetricDifference([group.id]) }
    }

    /// A row that is one button.
    private func pressed(_ row: NetRow, _ action: @escaping () -> Void) -> some View {
        Button(action: action) { NetRowView(row: row).contentShape(Rectangle()) }.buttonStyle(.plain)
    }

    @ViewBuilder private func rowView(_ row: NetRow) -> some View {
        switch row.opens {
        case .ports: pressed(row) { opened = []; store.openNetwork(.ports) }.accessibilityHint("Opens Ports on this Mac")
        case .routes: pressed(row) { store.openRoutes() }.accessibilityHint("Opens \(TopologyRoutes.title)")
        case nil: NetRowView(row: row, button: button(row), more: row.action == nil ? nil : helpButton(row))
        }
    }

    private func button(_ row: NetRow) -> (title: String, isOff: Bool, action: () -> Void)? {
        switch row.action {
        case .speedTest: return (store.isRunningSpeedTest ? "Testing..." : "Run Speed Test", store.isRunningSpeedTest, { store.runSpeedTest() })
        case .copy(let command): return ("Copy", false, { store.copyCommand(command) })
        case .fine(let id): return ("It Is Fine", false, { things.changePorts { $0.say(isFine: true, id) } })
        case nil: return helpButton(row)
        }
    }

    private func helpButton(_ row: NetRow) -> (title: String, isOff: Bool, action: () -> Void)? {
        row.help.map { (help: NetHelp) in (help.button, false, { self.help = help }) }
    }

    private func press(_ button: NetPage.Line.Button) {
        if button == .stop { return things.stop() }
        things.lookAround()
        store.refreshAll()
    }
}
