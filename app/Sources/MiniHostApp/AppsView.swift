import AppKit
import MiniHostCore
import SwiftUI

/// Every app of the machines that Mini Host reads: its state, how hard it works, its port, and below it its programs and jobs.
struct AppsView: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var apps: AppsStore
    @Environment(\.colorScheme) private var scheme

    private static let cpu: CGFloat = 40, memory: CGFloat = 56, port: CGFloat = 98, status: CGFloat = 112

    var body: some View {
        let t = MHTheme(scheme), page = store.appsPage, look = apps.look
        let shown = AppsPage.sorted((look.onlyNeedLook ? page.needLook : page.rows).filter { AppsPage.matches($0, store.search) }, by: look.order, isUp: look.isUp)
        let picked = page.rows.first { $0.id == look.picked }
        VStack(spacing: 0) {
            TableAndPane(picked: picked, close: { apps.look.picked = nil }) {
                ScrollViewReader { (scroll: ScrollViewProxy) in
                    VStack(alignment: .leading, spacing: 10) {
                        if let error = apps.error {
                            NoticeLine(tone: .warn, symbol: "exclamationmark.triangle", lead: apps.report == nil ? "Mini Host could not read what runs here." : "Mini Host could not look again.", text: error.message, button: "Try Again", isBusy: apps.isReading) { apps.read() }
                        }
                        if page.rows.isEmpty { empty(t) } else {
                            HStack {
                                Tabs(tabs: [(tab: false, title: "All \(page.rows.count)"), (tab: true, title: page.needLook.isEmpty ? "Needs a look" : "Needs a look \(page.needLook.count)")], picked: look.onlyNeedLook) { (only: Bool) in apps.look.onlyNeedLook = only }
                                Spacer(minLength: 8)
                                if page.machines.count > 1 { Tabs(tabs: [(tab: false, title: "By app"), (tab: true, title: "By machine")], picked: look.byMachine) { (by: Bool) in apps.look.byMachine = by } }
                            }
                            heads(t)
                            SnapshotScroll {
                                VStack(alignment: .leading, spacing: 10) {
                                    list(shown, page, t)
                                    // Nothing is wrong and nobody can press anything, so it stands below what was seen.
                                    if apps.error == nil, let gap = apps.report?.gaps?.first {
                                        Text("Not everything was seen. \(gap.what.prefix(1).uppercased() + gap.what.dropFirst()): \(gap.why)").font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 4)
                                    }
                                }
                                .padding(.bottom, 20)
                            }
                                .arrowKeyList { (direction: MoveCommandDirection) in
                                    guard let step = direction.step, let next = ArrowKeys.next(in: order(shown, page).map(\.id), from: look.picked, by: step) else { return }
                                    apps.look.picked = next
                                    DispatchQueue.main.async { scroll.scrollTo(next) }
                                }
                        }
                    }
                    .padding(.top, 2)
                }
            } pane: { (row: AppRow) in
                AppPane(store: store, apps: apps, row: row)
            }
        }
        .pageHead(AppSection.apps.title, subtitle(page), search: $store.search) {
            HeadButton(symbol: "arrow.clockwise", label: apps.isReading ? "Refreshing" : "Refresh", isOff: apps.isReading) { store.pageRefresh()?.run() }
            HeadButton(symbol: "sidebar.right", label: picked == nil ? "Show Details" : "Hide Details", isOff: picked == nil && shown.isEmpty) { apps.look.picked = picked == nil ? order(shown, page).first?.id : nil }
        }
    }

    private func subtitle(_ page: AppsPage) -> String {
        guard let at = apps.report?.at else { return apps.isReading ? "Reading\u{2026}" : page.subtitle }
        return page.subtitle + (apps.error == nil && !apps.isReading ? HumanNaming.checkedText(at) ?? "" : apps.isReading ? ", updating" : ", from \(HumanNaming.dayOrTime(at, now: store.now))")
    }

    @ViewBuilder private var trouble: some View {
        if let error = apps.error {
            NoticeLine(tone: .warn, symbol: "exclamationmark.triangle", lead: apps.report == nil ? "Mini Host could not read what runs here." : "Mini Host could not look again.", text: error.message, button: "Try Again", isBusy: apps.isReading) { apps.read() }
        } else if let gap = apps.report?.gaps?.first {
            NoticeLine(tone: .muted, symbol: "eye.slash", lead: "Not everything was seen.", text: "\(gap.what.prefix(1).uppercased() + gap.what.dropFirst()): \(gap.why)")
        }
    }

    /// The first read has gray lines where the rows will be, so the page does not jump.
    @ViewBuilder
    private func empty(_ t: MHTheme) -> some View {
        if apps.error == nil, apps.report == nil {
            InsetGroupCard {
                ForEach(0 ..< 6, id: \.self) { (at: Int) in
                    if at > 0 { RowLine(leading: 50) }
                    HStack(spacing: 12) {
                        RoundedRectangle(cornerRadius: 6).fill(t.subtleBG).frame(width: 26, height: 26)
                        RoundedRectangle(cornerRadius: 4).fill(t.subtleBG).frame(width: CGFloat(90 + at * 37 % 90), height: 10)
                        Spacer()
                        RoundedRectangle(cornerRadius: 4).fill(t.subtleBG).frame(width: 150, height: 10)
                    }
                    .padding(.horizontal, 12).frame(height: 42)
                }
            }
            .accessibilityElement(children: .ignore).accessibilityLabel("Reading what runs on this Mac")
        } else if apps.error == nil {
            InsetGroupCard { EmptyNote(symbol: "square.grid.2x2", title: "No app was found", text: "Nothing that Mini Host counts as an app runs here now.") { EmptyView() } }
        }
        Spacer(minLength: 0)
    }

    // MARK: - table

    private func heads(_ t: MHTheme) -> some View {
        HStack(spacing: 8) {
            head("Name", .name, t).frame(maxWidth: .infinity, alignment: .leading).padding(.leading, 66)
            head("Status", .status, t).frame(width: Self.status, alignment: .leading)
            head("CPU", .cpu, t).frame(width: Self.cpu, alignment: .trailing)
            head("Memory", .memory, t).frame(width: Self.memory, alignment: .trailing)
            head("Port", .port, t).frame(width: Self.port, alignment: .leading)
        }
        .padding(.trailing, 8)
    }

    private func head(_ title: String, _ order: AppsPage.Order, _ t: MHTheme) -> some View {
        let isOn = apps.look.order == order
        return Button { apps.look.sort(order) } label: {
            HStack(spacing: 3) {
                Text(title).lineLimit(1).fixedSize()
                if isOn { Image(systemName: apps.look.isUp ? "chevron.up" : "chevron.down").font(.system(size: 8, weight: .bold)) }
            }
            .font(.system(size: 11.5, weight: isOn ? .semibold : .regular)).foregroundStyle(isOn ? t.ink2 : t.ink3).contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityLabel("Sort by \(title)").accessibilityAddTraits(isOn ? .isSelected : [])
    }

    private func groups(_ rows: [AppRow], _ page: AppsPage) -> [(id: String, name: String, rows: [AppRow])] {
        guard apps.look.byMachine else { return rows.isEmpty ? [] : [("", "", rows)] }
        return page.machines.map { machine in (machine.id, machine.name, rows.filter { $0.machine == machine.id }) }.filter { !$0.rows.isEmpty }
    }

    private func order(_ rows: [AppRow], _ page: AppsPage) -> [AppRow] { groups(rows, page).flatMap(\.rows) }

    @ViewBuilder
    private func list(_ rows: [AppRow], _ page: AppsPage, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            ForEach(groups(rows, page), id: \.id) { (group: (id: String, name: String, rows: [AppRow])) in
                VStack(alignment: .leading, spacing: 7) {
                    if !group.name.isEmpty { GroupTitle(title: group.name, detail: HomeWords.many(group.rows.count, "app", "apps")) }
                    VStack(spacing: 0) {
                        ForEach(Array(group.rows.enumerated()), id: \.element.id) { (at: Int, row: AppRow) in
                            line(row, showsMachine: group.name.isEmpty && row.machine != Thing.thisMac, isEven: at % 2 == 1, t).id(row.id)
                            if apps.look.opened.contains(row.id) { ForEach(row.children) { (child: AppRow.Child) in below(child, row, t) } }
                        }
                    }
                }
            }
            if rows.isEmpty {
                InsetGroupCard {
                    EmptyNote(symbol: "magnifyingglass", title: store.search.isEmpty ? "Nothing needs a look" : "No app matches \(store.search)", text: "All apps are still here.") {
                        SecondaryActionButton(title: "Show All") { (store.search, apps.look.onlyNeedLook) = ("", false) }
                    }
                }
            }
        }
    }

    private func line(_ row: AppRow, showsMachine: Bool, isEven: Bool, _ t: MHTheme) -> some View {
        let isPicked = apps.look.picked == row.id, isOpen = apps.look.opened.contains(row.id), pick = { () -> Void in apps.look.picked = isPicked ? nil : row.id }
        // On the colour of the selection every word is white, as in a list of macOS.
        let ink = isPicked ? Color.white : t.ink1, soft = isPicked ? Color.white.opacity(0.85) : t.ink2, quiet = isPicked ? Color.white.opacity(0.75) : t.ink3
        return HStack(spacing: 8) {
            Button { apps.look.opened.formSymmetricDifference([row.id]) } label: {
                Image(systemName: isOpen ? "chevron.down" : "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(quiet).frame(width: 16, height: 28).contentShape(Rectangle())
            }
            .buttonStyle(.plain).opacity(row.children.isEmpty ? 0 : 1).disabled(row.children.isEmpty).accessibilityLabel(isOpen ? "Hide the parts of \(row.name)" : "Show the parts of \(row.name)")
            AppSign(app: row.app, size: 26)
            VStack(alignment: .leading, spacing: 0) {
                Text(row.name).font(.system(size: 13)).foregroundStyle(ink)
                if showsMachine { Text(row.machineName).font(.system(size: 11)).foregroundStyle(quiet) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            StatusPill(text: row.word, tone: row.tone.pill, ink: isPicked ? .white : nil, isTight: true).frame(width: Self.status, alignment: .leading)
            Text(row.cpu).frame(width: Self.cpu, alignment: .trailing)
            Text(row.memory).frame(width: Self.memory, alignment: .trailing)
            HStack(spacing: 5) {
                if let port = row.port {
                    Text(String(port.port))
                    Text(port.isAtHome ? "Home" : "Local").font(.system(size: 10.5)).foregroundStyle(quiet).padding(.horizontal, 5).padding(.vertical, 1).background(RoundedRectangle(cornerRadius: 4).fill(isPicked ? Color.white.opacity(0.2) : t.subtleBG))
                }
            }
            .frame(width: Self.port, alignment: .leading)
        }
        .font(.system(size: 12)).monospacedDigit().foregroundStyle(soft).lineLimit(1)
        .padding(.leading, 8).padding(.trailing, 8).frame(minHeight: 42)
        .background { if isPicked || isEven { RoundedRectangle(cornerRadius: 8, style: .continuous).fill(isPicked ? t.accentFill : t.zebraBG) } }
        .arrowKeyRow(isSelected: isPicked, radius: 8, select: pick)
        .spokenButton(row.spoken, isSelected: isPicked, press: pick)
    }

    private func below(_ child: AppRow.Child, _ row: AppRow, _ t: MHTheme) -> some View {
        HStack(spacing: 8) {
            Image(systemName: child.kind == .program ? "terminal" : child.kind == .site ? "globe" : "clock").font(.system(size: 10)).foregroundStyle(t.ink4).frame(width: 16).accessibilityHidden(true)
            if case .job(let id) = child.kind {
                Button { store.jumpToJob(id) } label: { Text(child.name).foregroundStyle(t.accentInk) }.buttonStyle(.plain).help("Open the job").frame(maxWidth: .infinity, alignment: .leading)
            } else {
                Text(HumanNaming.programTitle(child.name)).foregroundStyle(t.ink2).help(child.name).frame(maxWidth: .infinity, alignment: .leading)
            }
            Group { if let tone = child.tone { StatusPill(text: child.word, tone: tone.pill, isTight: true) } }.frame(width: Self.status, alignment: .leading)
            Text(child.cpu ?? "").frame(width: Self.cpu, alignment: .trailing)
            Text(child.memory ?? "").frame(width: Self.memory, alignment: .trailing)
            Color.clear.frame(width: Self.port, height: 1)
        }
        .font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1)
        .padding(.leading, 40).padding(.trailing, 8).frame(height: 27)
    }
}

/// The details of one app, and what can be done with it here.
struct AppPane: View {
    @ObservedObject var store: HostStore
    @ObservedObject var apps: AppsStore
    let row: AppRow
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), app = row.app, isHere = row.machine == Thing.thisMac
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 6) {
                AppSign(app: app, size: 44).padding(.bottom, 4)
                Text(row.name).font(.system(size: 16, weight: .semibold)).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true).accessibilityAddTraits(.isHeader)
                Text([kind, row.machineName].joined(separator: " \u{00B7} ")).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                StatusPill(text: row.word, tone: row.tone.pill)
            }
            buttons(isHere)
            FactRows(rows: facts)
            if let programs = app.programs, !programs.isEmpty {
                part("Programs", t) {
                    ForEach(programs, id: \.pid) { (one: CLIApp.Program) in
                        FactLine(name: HumanNaming.programTitle(one.name)) { Text([AppWords.percent(one.cpuPct), AppWords.memory(one.memory)].compactMap { $0 }.joined(separator: ", ")).monospacedDigit().foregroundStyle(t.ink1) }
                    }
                    if let more = app.morePrograms, more > 0 { FactLine(name: "\(more) more") { EmptyView() } }
                }
            }
            if let ports = app.ports, !ports.isEmpty {
                part("Ports", t) {
                    ForEach(ports, id: \.port) { (port: CLIApp.Port) in
                        FactLine(name: String(port.port)) { Text(port.isAtHome ? "Everyone at home" : "Only this machine").foregroundStyle(t.ink1) }
                    }
                }
            }
            if !guesses.isEmpty { Text("A guess: \(guesses).").font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var kind: String {
        switch row.app.kind {
        case "dev": "Dev server"
        case "service": "Service"
        case "system": "Part of macOS"
        default: "App"
        }
    }

    private var facts: [(name: String, value: String)] {
        let home = NSHomeDirectory(), folder = row.app.folder.map { $0.hasPrefix(home) ? "~" + $0.dropFirst(home.count) : $0 }
        return [("Processor", row.cpu), ("Memory", row.memory), ("Runs since", row.app.startedAt.map { HumanNaming.dayOrTime($0, now: store.now) } ?? ""), ("Folder", folder ?? "")].filter { !$0.1.isEmpty }
    }

    private var guesses: String {
        let words = ["name": "its name", "jobs": "which jobs belong to it", "sites": "its address", "folder": "its folder"]
        let all = (row.app.guesses ?? []).compactMap { words[$0] }
        return all.count < 2 ? all.first ?? "" : all.dropLast().joined(separator: ", ") + " and " + all.last!
    }

    private func part(_ title: String, _ t: MHTheme, @ViewBuilder _ lines: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(title).font(.system(size: 11.5, weight: .semibold)).foregroundStyle(t.ink2).accessibilityAddTraits(.isHeader)
            VStack(spacing: 0, content: lines)
        }
    }

    /// The app never ends or starts a program. What is failed is a job, and that has its own page with the log.
    @ViewBuilder
    private func buttons(_ isHere: Bool) -> some View {
        let address = isHere ? (row.app.sites?.first ?? row.app.ports?.compactMap(\.address).first).flatMap { HomeAddress.web($0.contains("://") ? $0 : "https://\($0)") } : nil
        let folder = isHere ? row.app.folder : nil
        if row.failedJob != nil || address != nil || folder != nil {
            VStack(spacing: 7) {
                if let job = row.failedJob { SecondaryActionButton(title: "See What Failed", primary: true, isWide: true) { store.jumpToJob(job) } }
                if let address { SecondaryActionButton(title: "Open Address", symbol: "arrow.up.right", isWide: true) { NSWorkspace.shared.open(address) } }
                if let folder { SecondaryActionButton(title: "Show Folder", symbol: "folder", isWide: true) { NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: folder)]) } }
            }
        }
    }
}
