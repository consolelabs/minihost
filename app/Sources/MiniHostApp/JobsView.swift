import MiniHostCore
import SwiftUI

enum JobFilter: String, CaseIterable, Identifiable {
    case all, failed, waiting, running
    var id: String { rawValue }
    var label: String {
        switch self {
        case .all: return "All"
        case .failed: return "Failed"
        case .waiting: return "Waiting"
        case .running: return "Running"
        }
    }
}

struct JobsView: View {
    @ObservedObject var store: HostStore
    @State private(set) var filter: JobFilter
    /// Groups from before that the user opened. Every other group stands in the one list.
    @State private var opened: [String: Bool] = [:]
    @State private var showAll: Set<String> = []
    @State private var explained: Set<String> = []
    private let entryJobID: String?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    /// A card looks at every row, so the page asks for one card only: the one of the picked row.
    private let cardOf: (CLIJobRow) -> IssueCard?

    init(store: HostStore, cardOf: ((CLIJobRow) -> IssueCard?)? = nil) {
        self.store = store
        self.cardOf = cardOf ?? store.issueCard
        entryJobID = store.selectedJobID
        _filter = State(initialValue: store.opensOnFailedJobs ? .failed : .all)
    }

    var body: some View {
        let t = MHTheme(scheme)
        let nodes = store.nodeJobs, groups = nodes.groups
        let shown = JobTable.groups(groups, pending: pending, isFiltered: isFiltered, keep: matches)
        let allRows = groups.flatMap(\.rows)
        let selectedRow = allRows.first { $0.id == store.selectedJobID }, card = selectedRow.flatMap(cardOf)
        let picked = Set(card?.group?.jobs ?? selectedRow.map { [$0.id] } ?? [])
        let note = nodes.showsMini || !groups.isEmpty ? JobsTableNote.of(store.status, groups: groups, shown: shown.reduce(0) { $0 + $1.rows.count }, query: store.search, filter: filter == .all ? nil : filter.label) : nil
        let list = JobList(note == nil ? shown : []) { opened[$0.id] ?? (nodes.opensAll || JobList.opens($0, isFiltered: isFiltered, entryJob: entryJobID)) }

        TableAndPane(picked: selectedRow, close: { store.selectedJobID = nil }) {
            // The chart and the tabs stay while the list scrolls. Outside of the table macOS would lay the blur of its toolbar over the first rows.
            VStack(alignment: .leading, spacing: 10) {
            day(nodes, groups)
            if nodes.showsMini || !groups.isEmpty { tabs(allRows) }
            ScrollViewReader { scroll in SnapshotScroll {
                VStack(alignment: .leading, spacing: 16) {
                    PageLineView(store: store)
                    ForEach(nodes.lines) { NodeLineView(store: store, line: $0) }
                    if note != nil, note != .notRead { InsetGroupCard { emptyNote(note) } }
                    if !list.open.isEmpty {
                        InsetGroupCard {
                            ForEach(list.open) { (group: JobGroupRow) in
                                if group.id != list.open.first?.id { RowLine(leading: 48) }
                                groupRows(group, isAlone: groups.count == 1, in: allRows, nodes: nodes, picked: picked, t: t)
                            }
                        }
                    }
                    foldedGroups("From before", list.closed, t: t)
                    if let other = nodes.other { nodeNote(other) }
                }
                .padding(.bottom, 20)
            }
            .arrowKeyList { move($0, from: selectedRow?.id, in: list.open, scroll: scroll) }
            }
            }
        } pane: { row in
            if store.logoSearch != nil { LogoPicker(store: store, row: row) } else { detailPane(row, card, nodes: nodes, t: t) }
        }
        .pageHead(AppSection.jobs.title, subtitle(nodes, groups), search: $store.search) {
            if store.allNodes.hasOthers { machinePick(nodes) }
            HeadButton(symbol: "arrow.clockwise", label: store.isRefreshing ? "Refreshing" : "Refresh", isOff: store.isRefreshing) { store.refreshAll() }
            HeadButton(symbol: "sidebar.right", label: selectedRow == nil ? "Show Details" : "Hide Details", isOff: selectedRow == nil && shown.allSatisfy(\.rows.isEmpty)) { store.selectedJobID = selectedRow == nil ? shown.flatMap(\.rows).first?.id : nil }
        }
        .onAppear { store.opensOnFailedJobs = false }
        .onDisappear { store.logoSearch = nil }
        .onChange(of: store.selectedJobID) { _, id in
            (store.showsPacketText, store.showsIssueDetails, store.logoSearch) = (false, false, nil)
            if let group = groups.first(where: { $0.rows.contains { $0.id == id } }) { opened[group.id] = true }
        }
    }

    private func subtitle(_ nodes: NodeJobs, _ groups: [CLISystemGroup]) -> String {
        guard let at = nodes.other?.asOf ?? store.reads.checkedAt(for: .jobs) else { return "" }
        return JobHealth.jobs(groups.reduce(0) { $0 + $1.rows.count }) + (HumanNaming.checkedText(at) ?? "")
    }

    /// Every run of the day, the full width of the page. With all machines it is about this Mac alone.
    @ViewBuilder
    private func day(_ nodes: NodeJobs, _ groups: [CLISystemGroup]) -> some View {
        let open = { (id: String) -> Void in store.selectedJobID = id }
        if let other = nodes.other {
            if let strip = DayStrip(groups.flatMap(\.rows), readAt: other.asOf, now: store.now, isOld: !other.isCurrent) { TodayStripView(strip: strip, open: open) }
        } else if let status = store.status {
            // An older CLI has no runs of the day, so the page has no chart.
            if let strip = DayStrip(status, now: store.now, isOld: store.reads.isOld(.status, now: store.now)) { TodayStripView(strip: strip, open: open) }
        } else if store.tracks[.status]?.error == nil {
            TodayStripView(strip: nil)
        }
    }

    /// Whose jobs the page shows.
    @ViewBuilder
    private func machinePick(_ nodes: NodeJobs) -> some View {
        let all = [(id: String?.none, name: "All machines"), (JobNode.mini.id, store.things.home.macName ?? JobNode.mini.name)] + nodes.others.map { ($0.id, $0.name) }
        let name = all.first { $0.id == nodes.picked }?.name ?? "All machines"
        if isSnapshot {
            HStack(spacing: 5) { Text(name); Image(systemName: "chevron.up.chevron.down").font(.system(size: 9)) }.font(.system(size: 12)).foregroundStyle(MHTheme(scheme).ink2)
        } else {
            Picker("Machine", selection: Binding<String?>(get: { nodes.picked }, set: { store.pickNode($0) })) {
                ForEach(all, id: \.id) { (one: (id: String?, name: String)) in Text(one.name).tag(one.id) }
            }
            .pickerStyle(.menu)
        }
    }

    @ViewBuilder
    private func emptyNote(_ note: JobsTableNote?) -> some View {
        switch note {
        case .none, .notRead: EmptyView()
        case .noneReadable:
            EmptyNote(symbol: "exclamationmark.triangle", title: "No job could be read", text: "The jobs still run. Update Mini Host if it happens again.") {
                SecondaryActionButton(title: "Try again", disabled: store.isRefreshing) { store.refreshAll() }
            }
        case .noJobs:
            EmptyNote(symbol: "list.bullet.rectangle", title: OnlyLooks.noJobsTitle, text: store.onlyLooks ? OnlyLooks.noJobs + "." : "Jobs show here once Setup installs them.") {
                if !store.onlyLooks { SecondaryActionButton(title: "Open Setup") { store.openSetup(.plan) } }
            }
        case .notSetUp:
            EmptyNote(symbol: "list.bullet.rectangle", title: NotSetUp.word, text: "Mini Host was not told which jobs this Mac has.") { EmptyView() }
        case .noMatch(let title, let text, let button):
            EmptyNote(symbol: "magnifyingglass", title: title, text: text) {
                SecondaryActionButton(title: button) { (store.search, filter) = ("", .all) }
            }
        }
    }

    /// Why there is so little of a node that Mini Host may hardly look at.
    @ViewBuilder
    private func nodeNote(_ node: FleetNode) -> some View {
        if node.access == .runnerpool {
            EmptyNote(symbol: "server.rack", title: "Only the CI part of \(node.name) shows here", text: "Another team shares this Mac, so Mini Host does not read the rest.") { EmptyView() }
        } else if node.access == .liveness {
            EmptyNote(symbol: "eye", title: "\(node.name) shows up or down only", text: "Mini Host never reads it. Watchkeeper says when it was last heard.") { EmptyView() }
        }
    }

    /// Up and down step over every job of the open groups.
    private func move(_ direction: MoveCommandDirection, from id: String?, in open: [JobGroupRow], scroll: ScrollViewProxy) {
        guard let step = direction.step else { return }
        let ids = open.flatMap { showAll.contains($0.id) ? $0.rows : $0.shortRows }.map(\.id)
        guard let next = ArrowKeys.next(in: ids, from: id, by: step) else { return }
        store.selectedJobID = next
        DispatchQueue.main.async { scroll.scrollTo(next) }
    }

    private var pending: [CLIPendingScript] { store.status?.pendingScripts ?? [] }

    private func tabs(_ allRows: [CLIJobRow]) -> some View {
        func title(_ word: String, _ count: Int) -> String { count == 0 ? word : "\(word) \(count)" }
        return Tabs(tabs: [
            (JobFilter.all, "All"), (.failed, title("Failed", allRows.filter(\.isProblem).count)),
            (.waiting, title("Waiting", allRows.filter(isWaiting).count)), (.running, title("Running", allRows.filter(\.runsNow).count)),
        ], picked: filter) { filter = $0 }
    }

    /// The jobs of one group in the list. Each row names its group, so the list needs no heads.
    @ViewBuilder
    private func groupRows(_ group: JobGroupRow, isAlone: Bool, in allRows: [CLIJobRow], nodes: NodeJobs, picked: Set<String>, t: MHTheme) -> some View {
        let more = showAll.contains(group.id) ? nil : group.moreText(pending: pending)
        let rows = more == nil ? group.rows : group.shortRows
        ForEach(rows) { (row: CLIJobRow) in
            if row.id != rows.first?.id { RowLine(leading: 48) }
            jobRow(row, of: group.title, isAlone: isAlone, in: allRows, hasColumn: nodes.hasColumn, selected: picked.contains(row.id), t: t)
        }
        if let more {
            RowLine(leading: 48)
            ShowMoreRow(title: isAlone ? more : "\(more) of \(group.title)", inset: 36) { showAll.insert(group.id) }
        }
        if group.health.unreadable > 0 {
            if !rows.isEmpty { RowLine(leading: 48) }
            unreadableRow(group, t: t)
        }
    }

    /// The closed groups, one row each.
    @ViewBuilder
    private func foldedGroups(_ title: String, _ groups: [JobGroupRow], t: MHTheme) -> some View {
        if !groups.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                GroupTitle(title: title)
                InsetGroupCard {
                    ForEach(Array(groups.enumerated()), id: \.element.id) { index, group in
                        if index > 0 { RowLine(leading: 48) }
                        Button { opened[group.id] = true } label: {
                            ListRow {
                                let tile = SystemTile.of(group.title)
                                SignTile(sign: store.logos.logo(of: .system(group.title, group.allRows)).sign, size: 26, isFlat: true) { SquircleIcon(symbol: tile.symbol, colors: t.sectionGradient(tile.colour), size: 26) }
                                Text(group.title).foregroundStyle(t.ink1)
                                Spacer(minLength: 0)
                                if !group.health.isHealthy, !group.health.isFromBefore { StatusPill(text: group.pillText, tone: group.health.state.tone) }
                                Text(group.countText).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3)
                                Image(systemName: "chevron.right").font(.system(size: 10, weight: .medium)).foregroundStyle(t.ink4).accessibilityHidden(true)
                            }
                        }
                        .buttonStyle(.plain)
                        .accessibilityValue("Closed")
                    }
                }
            }
        }
    }

    /// Its logo, or the tile of its group in colour. A gray drawing for the kind of job says too little beside the logos.
    @ViewBuilder
    private func jobSign(_ row: CLIJobRow, of group: String, size: CGFloat, _ t: MHTheme) -> some View {
        let sign = store.logos.logo(of: .job(row)).sign, tile = SystemTile.of(group), isLogo = sign?.picture != nil || sign?.file != nil || sign?.app != nil
        SignTile(sign: isLogo ? sign : nil, size: size, isFlat: true) { SquircleIcon(symbol: tile.symbol, colors: t.sectionGradient(tile.colour), size: size) }
    }

    private func jobRow(_ row: CLIJobRow, of group: String, isAlone: Bool, in allRows: [CLIJobRow], hasColumn: Bool, selected: Bool, t: MHTheme) -> some View {
        let kind = HumanNaming.jobKind(row), start = row.lastRuns?.last?.start
        let last = row.runsNow || JobRunFormatting.parseDate(start) == nil ? "" : HumanNaming.dayOrTime(start, now: store.now)
        let isOld = row.node == .mini ? store.reads.isOld(.status, now: store.now) : !row.node.isCurrent
        let state = JobTable.state(row, pending: pending)
        let title = HumanNaming.jobTitle(row.name)
        let log = JobTable.logPath(for: row, in: allRows)
        let note = state == .unknown ? "no exit code" : row.restartNote
        let select = { store.selectedJobID = DetailPane.pick(row.id, picked: store.selectedJobID) }
        return ListRow(isPicked: selected) {
            jobSign(row, of: group, size: 26, t)
            VStack(alignment: .leading, spacing: 1) {
                Text(title).foregroundStyle(row.node.isCurrent ? t.ink1 : t.ink3)
                Text([isAlone || group == title ? nil : group, [kind, note].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ")].compactMap { $0 }.joined(separator: " \u{00B7} ")).font(.system(size: 11)).foregroundStyle(t.ink3)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .spokenButton([title, hasColumn ? "on \(row.node.name)" : nil, state.label, HumanNaming.jobKind(row), note].compactMap { $0 }.joined(separator: ", "), isSelected: selected, press: select)
            // The two buttons stand on the picked row only, so the list stays calm.
            if selected {
                HStack(spacing: 2) {
                    rowButton("doc.text", "Open the log of \(title)", isOff: log == nil || store.logTail(for: row).isMissing, t: t) { if let log { store.openLog(log) } }
                    if isWaiting(row), row.node.allows(.runJob) {
                        rowButton("key", "Review the script of \(title)", t: t) { store.selectedSection = .needsYou }
                    } else if !store.onlyLooks {
                        let action = JobRunAction.of(row, in: allRows)
                        rowButton("play", action.map { "\(runTitle($0, direct: "Run")), \(title)" } ?? "\(title) cannot run from here", isOff: action == nil, t: t) { store.requestRun(for: row) }
                    }
                }
            }
            if !selected { MiniDay(row: row, readAt: row.node == .mini ? store.status?.stepsAt : store.nodeJobs.others.first { $0.id == row.node.id }?.asOf, now: store.now, isOld: isOld).equatable().frame(width: store.selectedJobID == nil ? 190 : 96) }
            if hasColumn { Text(row.node.name).font(.system(size: 12)).foregroundStyle(t.ink3).frame(width: 58, alignment: .leading).accessibilityHidden(true) }
            StatusPill(text: last.isEmpty || state == .withAgent ? state.label : "\(state == .healthy ? "Ran" : state.label) \(last)", tone: tone(row, state)).frame(width: 112, alignment: .leading).accessibilityHidden(true)
        }
        .arrowKeyRow(isSelected: selected, radius: 8, select: select)
    }

    private func rowButton(_ symbol: String, _ label: String, isOff: Bool = false, t: MHTheme, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol).font(.system(size: 12, weight: .medium)).foregroundStyle(isOff ? t.ink4 : t.accentInk)
                .frame(width: 24, height: 24).contentShape(Rectangle())
        }
        .buttonStyle(.plain).disabled(isOff).opacity(isOff ? 0.6 : 1).help(label).accessibilityLabel(label)
    }

    private func unreadableRow(_ group: JobGroupRow, t: MHTheme) -> some View {
        let isOpen = explained.contains(group.id)
        return VStack(alignment: .leading, spacing: 0) {
            ListRow {
                Image(systemName: "exclamationmark.triangle").font(.system(size: 12)).frame(width: 22).accessibilityHidden(true)
                Text("\(JobHealth.jobs(group.health.unreadable)) could not be read")
                Spacer(minLength: 0)
                SecondaryActionButton(title: isOpen ? "Hide" : "Details") { explained.formSymmetricDifference([group.id]) }
            }
            .foregroundStyle(t.errInk)
            if isOpen {
                Text("The CLI sent a record without a field that Mini Host needs. The job itself still runs. Update Mini Host if it happens again.")
                    .font(.system(size: 12)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 12).padding(.bottom, 10)
            }
        }
    }

    /// The word of a row from before stays, and its colour goes.
    private func tone(_ row: CLIJobRow, _ state: JobState) -> PillTone { row.node.isCurrent ? state.tone : .muted }

    private func isWaiting(_ row: CLIJobRow) -> Bool { JobTable.isWaiting(row, pending: pending) }

    private var isFiltered: Bool { filter != .all || !store.search.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    private func runTitle(_ action: JobRunAction, direct: String) -> String {
        if case .confirmParent = action { return "Run parent" }
        return direct
    }

    private func detailPane(_ row: CLIJobRow, _ card: IssueCard?, nodes: NodeJobs, t: MHTheme) -> some View {
        let groups = nodes.groups, allRows = groups.flatMap(\.rows)
        let system = groups.first { $0.rows.contains { $0.id == row.id } }.map { HumanNaming.systemTitle($0.title) } ?? ""
        let place = [system, nodes.hasOthers ? "on \(row.node.name)" : ""].filter { !$0.isEmpty }.joined(separator: ", ")
        let state = JobTable.state(row, pending: pending)
        let log = JobTable.logPath(for: row, in: allRows), tail = store.logTail(for: row)
        let group = card?.group, hidesFacts = card != nil && (group != nil || !store.showsIssueDetails)
        // Of several steps: the state of the one that needs a look first, and every log once.
        let steps = group.map { group in allRows.filter { group.jobs.contains($0.id) } } ?? [row], shown = steps.first { $0.id == group?.worst } ?? row
        let logs = group == nil ? (tail.isMissing ? [] : [log].compactMap { $0 }) : store.logs(of: steps)
        let shownState = JobTable.state(shown, pending: pending)
        return PaneCard(title: group?.title ?? HumanNaming.jobTitle(row.name), detail: [group?.parent, hidesFacts ? place : nil, row.restartNote].compactMap { $0 }.joined(separator: ", "), state: shownState.label, tone: tone(shown, shownState), sign: group == nil ? store.logos.logo(of: .job(row)).sign : nil) {
            if let card {
                IssueCardView(store: store, row: row, card: card, canRun: JobRunAction.of(row, in: allRows) != nil && !row.running, hasLog: !logs.isEmpty) { act($0, row, logs) }
            } else if let why = row.noRunText(now: store.now) {
                SayLine(text: why, tone: tone(row, state))
            }
            if card == nil, let why = row.node.viewOnlyText { SayLine(text: why, tone: .muted) }
            if card == nil {
                HStack(spacing: 7) {
                    if !store.onlyLooks { runButton(row, allRows: allRows) }
                    SecondaryActionButton(title: "Open Log", symbol: "doc.text", disabled: log == nil || tail.isMissing, isWide: true) { if let log { store.openLog(log) } }
                }
            }
            if !hidesFacts {
            FactRows(rows: nodes.facts(row, group: place, now: store.now)) {
                if let runs = row.lastRuns, !runs.isEmpty { FactLine(name: runs.count < 5 ? "Last runs" : "Last 5 runs") { runDots(Array(runs.suffix(5))) } }
            }
            LogoBlock(store: store, row: row)
            if row.node.allows(.readLog) {
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Text("Log").fontWeight(.semibold).foregroundStyle(t.ink2)
                    Spacer()
                    if let written = tail.writtenText(now: store.now) { Text(written).monospacedDigit().foregroundStyle(t.ink3) }
                }
                .font(.system(size: 11.5))
                if let note = tail.note(for: state, canRun: JobRunAction.of(row, in: allRows) != nil) {
                    SayLine(text: note, tone: .muted)
                } else {
                    TerminalLogView(lines: tail.lines)
                }
            }
            }
            Text(row.node == .mini ? row.name : "\(row.node.id), \(row.name)").font(.system(size: 10.5, design: .monospaced)).foregroundStyle(t.ink3).textSelection(.enabled)
            }
        }
    }

    private func act(_ button: IssueButton, _ row: CLIJobRow, _ logs: [String]) {
        switch button {
        case .hand, .sendAgain, .askAgain: store.pressIssue(.request, row)
        case .send, .tryAgain: store.sendIssue(row)
        case .cancel where store.asksAgent == row.id: store.asksAgent = nil
        case .cancel, .close: store.pressIssue(.cancel, row)
        case .dismiss: store.pressIssue(.dismiss, row)
        case .runAgain: store.requestRun(for: row)
        case .openLog: logs.forEach(store.openLog)
        case .openOrca: store.openOrca()
        case .ask: store.askAgent(row)
        case .claude: store.openInClaude(row)
        case .copyText: store.copyForAgent(row)
        case .sending: break
        }
    }

    @ViewBuilder
    private func runButton(_ row: CLIJobRow, allRows: [CLIJobRow]) -> some View {
        if !row.node.allows(.runJob) {
            SecondaryActionButton(title: "Run", symbol: "play", disabled: true, isWide: true) {}
        } else if isWaiting(row) {
            SecondaryActionButton(title: "Review", primary: true, isWide: true) { store.selectedSection = .needsYou }
        } else if let action = JobRunAction.of(row, in: allRows) {
            SecondaryActionButton(title: runTitle(action, direct: "Run Again"), symbol: "play", primary: true, isWide: true) { store.requestRun(for: row) }
        } else if row.isRoot {
            SecondaryActionButton(title: "Root only", disabled: true, isWide: true) {}
        }
    }

    private func runDots(_ runs: [CLIJobRunRecord]) -> some View {
        HStack(spacing: 5) {
            ForEach(Array(runs.enumerated()), id: \.offset) { _, run in
                let words = [HumanNaming.dayAndTime(run.start, now: store.now), JobRunFormatting.formatDuration(run.durationSec), JobRunFormatting.statusLabel(for: run)]
                RunDot(tone: JobRunFormatting.dotTone(for: run))
                    .help(words.filter { !$0.isEmpty }.joined(separator: ", "))
                    .accessibilityElement().accessibilityLabel("Run \(words[0]), \(words[2])")
            }
        }
    }

    private func matches(_ row: CLIJobRow) -> Bool {
        switch filter {
        case .all: break
        case .failed: if !row.isProblem { return false }
        case .waiting: if !isWaiting(row) { return false }
        case .running: if !row.runsNow { return false }
        }
        let q = store.search.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return q.isEmpty || "\(row.name) \(HumanNaming.jobTitle(row.name))".lowercased().contains(q)
    }
}

struct JobRunConfirmSheetView: View {
    let presentation: JobRunConfirmPresentation
    let onCancel: () -> Void
    let onConfirm: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text(presentation.title).font(.system(size: 16, weight: .bold)).foregroundStyle(t.ink1)
                Spacer()
                CountChip(text: presentation.targetJob.name, monospaced: true)
            }
            Text(presentation.summary).font(.system(size: 12)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
            InsetGroupCard {
                VStack(alignment: .leading, spacing: 4) {
                    if let stageTitle = presentation.stageTitle, let stageName = presentation.stageName {
                        Text("Failed stage: \(stageTitle)").font(.system(size: 12.5, weight: .semibold)).foregroundStyle(t.ink1)
                        Text(stageName).font(.system(size: 11, design: .monospaced)).foregroundStyle(t.ink3)
                    } else {
                        Text("Job: \(HumanNaming.jobTitle(presentation.targetJob.name))").font(.system(size: 12.5, weight: .semibold)).foregroundStyle(t.ink1)
                        Text("\(presentation.targetJob.domain)/\(presentation.targetJob.name)").font(.system(size: 11, design: .monospaced)).foregroundStyle(t.ink3)
                    }
                    if let node = presentation.nodeName { Text("Machine: \(node)").font(.system(size: 11.5)).foregroundStyle(t.ink3) }
                }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            SheetButtons(
                sheet: presentation.stageName == nil ? .runJob : .runParent, onCancel: onCancel,
                actionTitle: presentation.confirmButtonTitle, actionSymbol: "play.fill", onAction: onConfirm
            )
        }
        .padding(20)
        .frame(width: 480)
        .background(t.windowBG)
    }
}
