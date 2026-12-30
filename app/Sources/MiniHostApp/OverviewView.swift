import MiniHostCore
import SwiftUI

/// The first page: what needs the person, with the next step on each row, then the machines, then what works the hardest.
struct OverviewView: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var apps: AppsStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let nodes = store.allNodes, items = items(nodes)
        Group {
            if let cover = store.cover(nodes) { PageCoverView(store: store, cover: cover) } else { page(nodes, items) }
        }
        .pageHead(AppSection.overview.title, subtitle(number(items))) {
            HeadButton(symbol: "arrow.clockwise", label: store.isRefreshing ? "Refreshing" : "Refresh", isOff: store.isRefreshing) { store.refreshAll() }
        }
    }

    /// The number of the sidebar and the menu bar. One row can stand for many failed jobs.
    private func number(_ items: [Item]) -> Int { items.isEmpty ? 0 : max(items.count, store.attention.count) }

    private func subtitle(_ count: Int) -> String {
        guard let at = store.reads.checkedAt(for: .overview) else { return "" }
        let head = count == 0 ? "Nothing needs you" : count == 1 ? "1 thing needs you" : "\(count) things need you"
        return head + (HumanNaming.checkedText(at) ?? "")
    }

    private func page(_ nodes: NodeJobs, _ items: [Item]) -> some View {
        let t = MHTheme(scheme), failed = failedJobs(nodes)
        return SnapshotScroll {
            VStack(alignment: .leading, spacing: 18) {
                PageLineView(store: store)
                ForEach(nodes.answerLines) { NodeLineView(store: store, line: $0) }
                if let line = store.resultLine { SheetNoticeLine(notice: line, button: "Dismiss") { store.resultLine = nil } }
                if items.isEmpty { nothing(nodes, t) } else {
                    VStack(alignment: .leading, spacing: 7) {
                        HStack {
                            GroupTitle(title: "Needs you", detail: "\(number(items))")
                            Spacer()
                            if store.needsYou.count > 0 { NetLink(title: "Show details") { store.selectedSection = .needsYou } }
                        }
                        rows(items, t)
                    }
                }
                MachineCards(store: store, machines: store.machines.mine)
                hardest(t)
                group("With the agent", failed.handed.map(job), t)
                group("Fixed, for one day", failed.fixed.map(job), t)
            }
            .pageEdges()
        }
    }

    /// Only when every part was read. Else the line above says what is missing.
    @ViewBuilder
    private func nothing(_ nodes: NodeJobs, _ t: MHTheme) -> some View {
        let menu = store.overviewMenu(nodes), verdict = OverviewVerdict.of(menu, nodes: nodes, needsYou: store.needsYou, network: store.networkSummary.issues, badDisk: store.status?.disks.first { !$0.ok })
        let isFine = verdict.look == .healthy, isHanded = verdict.look == .handed, colors = t.colors(isFine ? .ok : isHanded ? .info : .muted)
        InsetGroupCard {
            HStack(spacing: 12) {
                Image(systemName: isFine ? "checkmark" : isHanded ? "paperplane" : "questionmark").font(.system(size: 14, weight: .semibold)).foregroundStyle(colors.ink)
                    .frame(width: 34, height: 34).background(Circle().fill(colors.soft)).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(isFine ? "Nothing needs you" : verdict.title).font(.system(size: 14, weight: .semibold)).foregroundStyle(t.ink1)
                    Text(isFine ? "Jobs, disks, network and checks were read, and all is well." : "Mini Host says it when something needs you.").font(.system(size: 12)).foregroundStyle(t.ink3)
                }
                Spacer(minLength: 0)
            }
            .padding(14)
        }
    }

    @ViewBuilder
    private func hardest(_ t: MHTheme) -> some View {
        let page = store.appsPage
        // A few percent is still a bar that can be compared: the scale ends at a fifth of the processor, or at the hardest of them.
        let scale: Double = page.hardest.reduce(20) { max($0, $1.app.cpuPct ?? 0) }
        if !page.hardest.isEmpty {
            VStack(alignment: .leading, spacing: 7) {
                GroupTitle(title: "Working the hardest", detail: "\(things.home.macName ?? ThisMac.name), now")
                InsetGroupCard {
                    ForEach(page.hardest) { (row: AppRow) in
                        if row.id != page.hardest.first?.id { RowLine(leading: 49) }
                        Button { open(row) } label: {
                            HStack(spacing: 11) {
                                AppSign(app: row.app, size: 26)
                                Text(row.name).font(.system(size: 13)).foregroundStyle(t.ink1).lineLimit(1)
                                Spacer(minLength: 8)
                                LevelBar(part: (row.app.cpuPct ?? 0) / scale).frame(width: 220)
                                Text("\(row.cpu) CPU").frame(width: 68, alignment: .trailing)
                                Text(row.memory).frame(width: 62, alignment: .trailing)
                            }
                            .font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink2)
                            .padding(.horizontal, 12).frame(height: 44).contentShape(Rectangle())
                        }
                        .buttonStyle(.plain).accessibilityLabel(row.spoken)
                    }
                }
            }
        }
    }

    private func open(_ row: AppRow) {
        apps.look.picked = row.id
        store.selectedSection = .apps
    }

    // MARK: - what needs the person

    private struct Item: Identifiable {
        struct Step { let title: String, act: () -> Void }
        let id: String, title, text, word: String, tone: PillTone, sign: SignCatalog.Sign?
        var steps: [Step] = []
        /// What Terminal or macOS said to the last press.
        var notice: TerminalNotice?
    }

    private func failedJobs(_ nodes: NodeJobs) -> FailedJobList { FailedJobList(nodes.groups, namesNodes: nodes.hasOthers, book: store.issues, stories: store.stories, now: store.now) }

    private func job(_ line: IssueLine) -> Item {
        let row = store.allNodes.rows.first { $0.id == line.id }
        return Item(id: line.id, title: line.title, text: line.subtitle, word: line.word, tone: line.state.tone, sign: store.logos.logo(of: row.map { .job($0) } ?? .title(line.name)).sign,
                    steps: [.init(title: line.state == .failed ? "See What Failed" : "Show Job") { store.jumpToJob(line.id) }])
    }

    /// Each thing once, the failed jobs first.
    private func items(_ nodes: NodeJobs) -> [Item] {
        let failed = failedJobs(nodes), ports = PortRows.newIDs(things.home, things.ports)
        var out = failed.shown.map(job)
        if let title = failed.moreTitle {
            out.append(Item(id: "more", title: title, text: failed.moreDetail ?? "", word: "Failed", tone: .err, sign: nil, steps: [.init(title: "Show All") { store.showFailedJobs() }]))
        }
        out += store.networkSummary.issues.map { (issue: NetworkIssue) -> Item in
            var steps = [Item.Step(title: ports[issue.id] == nil ? "Show" : "How to Close It\u{2026}") { store.showNetwork(issue.id) }]
            if let port = ports[issue.id] { steps.insert(.init(title: "It Is Fine") { things.changePorts { $0.say(isFine: true, port) } }, at: 0) }
            return Item(id: issue.id, title: issue.title, text: issue.text, word: ports[issue.id] == nil ? "Network" : "New port", tone: .warn, sign: nil, steps: steps)
        }
        return out + store.needsYou.items.map(needs)
    }

    private func needs(_ item: NeedsYouItem) -> Item {
        let sign = item.signName.flatMap { store.logos.logo(of: .title($0)).sign }
        let show = Item.Step(title: "Show") { (store.selectedSection, store.chosenRow) = (.needsYou, item.id) }
        if case .script(let script) = item.kind {
            return Item(id: item.id, title: item.title, text: item.subtitle, word: "Password", tone: .warn, sign: sign, steps: [.init(title: "Open in Terminal\u{2026}") { store.openPasswordScript(script.path) }], notice: store.terminalNotices[script.path])
        }
        if let disk = item.disk {
            return Item(id: item.id, title: item.title, text: item.subtitle, word: disk.levelText, tone: .warn, sign: sign, steps: [.init(title: "Show Storage") { store.openSetup(.storage) }])
        }
        if item.kind == .prepared { return Item(id: item.id, title: item.title, text: item.subtitle, word: "From an agent", tone: .warn, sign: sign, steps: [.init(title: "Look at It") { store.openSetup(.plan) }]) }
        let isRefused = if case .refused = item.kind { true } else { false }
        var steps = [show]
        if let command = item.commandToCopy ?? nil { steps.insert(.init(title: "Copy Command") { store.copyCommand(command) }, at: 0) }
        return Item(id: item.id, title: item.title, text: item.subtitle, word: isRefused ? "Refused" : "By hand", tone: .warn, sign: sign, steps: steps)
    }

    @ViewBuilder
    private func group(_ title: String, _ items: [Item], _ t: MHTheme) -> some View {
        if !items.isEmpty {
            VStack(alignment: .leading, spacing: 7) {
                GroupTitle(title: title)
                rows(items, t)
            }
        }
    }

    private func rows(_ items: [Item], _ t: MHTheme) -> some View {
        InsetGroupCard {
            ForEach(items) { (item: Item) in
                if item.id != items.first?.id { RowLine() }
                VStack(alignment: .leading, spacing: 8) {
                    HStack(spacing: 10) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(item.title).font(.system(size: 13)).foregroundStyle(t.ink1).lineLimit(2)
                            Text(item.text).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(2)
                        }
                        Spacer(minLength: 10)
                        StatusPill(text: item.word, tone: item.tone)
                        ForEach(Array(item.steps.enumerated()), id: \.offset) { (_: Int, step: Item.Step) in SecondaryActionButton(title: step.title, action: step.act) }
                    }
                    if let notice = item.notice {
                        NoticeLine(tone: .warn, symbol: "exclamationmark.triangle", lead: notice.lead, text: notice.text, button: notice.needsPermission ? "Open Settings" : nil) { store.openPrivacySettings() }
                    }
                }
                .padding(.horizontal, 12).padding(.vertical, 8)
            }
        }
    }
}

/// A level from 0 to 1. Amber when it is high.
struct LevelBar: View {
    let part: Double
    var isHigh = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), part = min(max(part, 0), 1)
        GeometryReader { (space: GeometryProxy) in
            ZStack(alignment: .leading) {
                Capsule().fill(t.subtleBG)
                if part > 0 { Capsule().fill(isHigh ? t.warnDot : t.accent).frame(width: max(4, space.size.width * part)) }
            }
        }
        .frame(height: 6)
    }
}

/// A card for each machine of the person: processor, memory and disk, or why there are no numbers.
struct MachineCards: View {
    @ObservedObject var store: HostStore
    let machines: [MyMachine]
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "My machines", detail: "\(machines.count)")
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(minimum: 120, maximum: 380), spacing: 10, alignment: .top), count: min(4, max(3, machines.count))), alignment: .leading, spacing: 10) {
                ForEach(machines) { (machine: MyMachine) in
                    Button { store.openMachine(machine.id) } label: { card(machine, t) }.buttonStyle(.plain).accessibilityLabel(machine.spoken)
                }
            }
        }
    }

    private func card(_ machine: MyMachine, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 9) {
            DeviceView(machine.sign, fit: 76, 44).opacity(t.strength(machine.isPale ? 0.5 : 1)).frame(maxWidth: .infinity).frame(height: 48)
            HStack(spacing: 6) {
                Circle().fill(machine.tone.dot(t)).frame(width: 7, height: 7)
                Text(machine.name).font(.system(size: 12.5, weight: .semibold)).foregroundStyle(t.ink1).lineLimit(1)
            }
            VStack(alignment: .leading, spacing: 6) {
                if let load = machine.load {
                    level("CPU", load.cpuPct.map { $0 / 100 }, false, t)
                    level("Memory", load.memoryPart, (load.memoryPart ?? 0) >= 0.9, t)
                    level("Disk", load.diskUsedPct.map { $0 / 100 }, load.isDiskFull, t)
                }
                if machine.load == nil || machine.isPale { Text(machine.note.isEmpty ? machine.word : machine.note).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(2) }
            }
            .frame(maxWidth: .infinity, minHeight: 54, alignment: .topLeading)
        }
        .padding(12)
        .cardGround(11)
        .contentShape(Rectangle())
    }

    @ViewBuilder
    private func level(_ name: String, _ part: Double?, _ isHigh: Bool, _ t: MHTheme) -> some View {
        if let part {
            HStack(spacing: 8) {
                Text(name).font(.system(size: 11)).foregroundStyle(t.ink3).frame(width: 46, alignment: .leading)
                LevelBar(part: part, isHigh: isHigh)
            }
        }
    }
}

/// The sign of an app: its logo when Mini Host knows one, else its own icon on this Mac, else a colour for what kind of thing it is.
struct AppSign: View {
    let app: CLIApp
    var size: CGFloat = 26
    @Environment(\.logos) private var logos
    @Environment(\.colorScheme) private var scheme

    /// The gray lines that stand for a kind of job say nothing about an app, so its icon and its colour go first.
    private var sign: SignCatalog.Sign? {
        let found = (logos ?? Signs.catalog).logo(of: .title(app.name)).sign
        if let found, found.file != nil || found.picture != nil || found.app != nil { return found }
        return (logos ?? Signs.catalog).sign(ofProgram: app.name)
    }

    var body: some View {
        let t = MHTheme(scheme)
        let (symbol, colors): (String, [Color]) = switch app.kind {
        case "dev": ("chevron.left.forwardslash.chevron.right", t.sectionGradient(.network))
        case "system": ("apple.logo", t.sectionGradient(.setup))
        case "app": ("app.fill", t.sectionGradient(.jobs))
        default: ("gearshape.fill", t.sectionGradient(.setup))
        }
        SignTile(sign: app.kind == "system" ? nil : sign, size: size, isFlat: true) { SquircleIcon(symbol: symbol, colors: colors, size: size) }
    }
}
