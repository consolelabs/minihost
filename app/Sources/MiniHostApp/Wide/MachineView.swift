import MiniHostCore
import SwiftUI

/// The page of one machine: how hard it works, what runs on it, and how this Mac reads it.
struct MachineView: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var apps: AppsStore
    @State private var asksForget = false
    /// What the app said after a machine was let go: the line to take away there.
    @State private var undo: String?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), all = store.machines, machine = all.machine(store.machineID)
        Group {
            if let machine { page(machine, t) } else {
                InsetGroupCard {
                    EmptyNote(symbol: "macmini", title: "This machine is not here any more", text: "It is not in the settings, not on your network and not added.") { SecondaryActionButton(title: "Show This Mac") { store.openMachine(Thing.thisMac) } }
                }
                .padding(20)
            }
        }
        .pageHead(machine?.name ?? "Machine", machine.map(subtitle) ?? "") {
            if let machine, machine.canConnect { SecondaryActionButton(title: "Connect\u{2026}") { apps.adding = AddMachineFlow(for: machine, home: things.home) } }
            HeadButton(symbol: "arrow.clockwise", label: isReading ? "Refreshing" : "Refresh", isOff: isReading) { store.pageRefresh()?.run() }
        }
        .alert("Stop reading \(machine?.name ?? "it")?", isPresented: $asksForget) {
            Button("Stop Reading", role: .destructive) { if case .added(let id)? = machine?.source { forget(id) } }
            Button("Cancel", role: .cancel) {}
        } message: { Text("Its key is deleted on this Mac. One line stays in the list of keys over there, and it opens nothing any more.") }
    }

    private var isReading: Bool { store.pageRefresh()?.isOff == true }

    private func forget(_ id: String) {
        Task { undo = await apps.forget(id)?.undo ?? "It could not be removed. Try again." }
    }

    private func subtitle(_ machine: MyMachine) -> String {
        [machine.isThisMac ? "This Mac" : "", machine.detail == machine.word ? "" : machine.detail, machine.load?.uptimeText ?? (machine.isThisMac ? "" : machine.word)].filter { !$0.isEmpty }.joined(separator: " \u{00B7} ")
    }

    private func page(_ machine: MyMachine, _ t: MHTheme) -> some View {
        let rows = AppsPage.sorted(store.appsPage.rows.filter { $0.machine == machine.id }, by: .status), jobs = jobs(machine)
        return SnapshotScroll {
            VStack(alignment: .leading, spacing: 20) {
                HStack(spacing: 28) {
                    DeviceView(machine.sign, fit: 110, 74).opacity(t.strength(machine.isPale ? 0.5 : 1)).frame(width: 118, height: 80).accessibilityHidden(true)
                    if let load = machine.load, load.cpuPct != nil || load.memoryPart != nil || load.diskUsedPct != nil {
                        number("Processor", AppWords.percent(load.cpuPct), load.cpuPct.map { $0 / 100 }, false, t)
                        number("Memory", load.memoryText, load.memoryPart, (load.memoryPart ?? 0) >= 0.9, t)
                        number("Disk", load.diskUsedPct.map { "\(Int($0.rounded()))% full" }, load.diskUsedPct.map { $0 / 100 }, load.isDiskFull, t)
                    } else {
                        Text(words(machine)).font(.system(size: 13)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true).frame(maxWidth: 420, alignment: .leading)
                        Spacer(minLength: 0)
                    }
                }
                .padding(.vertical, 4)
                if machine.isPale, machine.load != nil, !machine.note.isEmpty { NoticeLine(tone: .muted, symbol: "clock", lead: "These are its last numbers.", text: machine.note) }
                if !rows.isEmpty { appsGroup(rows, machine, t) }
                if !jobs.isEmpty { jobsGroup(jobs, machine, t) }
                connection(machine, t)
                details(machine)
            }
            .pageEdges()
        }
    }

    private func words(_ machine: MyMachine) -> String {
        switch machine.source {
        case .thisMac: apps.error == nil ? "Mini Host reads this Mac now." : "Mini Host could not read how hard this Mac works."
        case .node, .added: machine.note.isEmpty ? "It was not read yet." : machine.note
        case .seen: machine.canConnect ? "Mini Host only knows that it answers. Connect it to see its apps, jobs and disk." : "Mini Host only knows that it answers."
        }
    }

    private func number(_ title: String, _ value: String?, _ part: Double?, _ isHigh: Bool, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(title).font(.system(size: 11.5)).foregroundStyle(t.ink3)
            Text(value ?? "Not read").font(.system(size: 17, weight: .semibold)).monospacedDigit().foregroundStyle(value == nil ? t.ink4 : t.ink1).lineLimit(1).minimumScaleFactor(0.8)
            LevelBar(part: part ?? 0, isHigh: isHigh)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore).accessibilityLabel("\(title), \(value ?? "not read")")
    }

    private func appsGroup(_ rows: [AppRow], _ machine: MyMachine, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "Apps", detail: "\(rows.count)")
            InsetGroupCard {
                ForEach(rows.prefix(5)) { (row: AppRow) in
                    if row.id != rows.first?.id { RowLine(leading: 50) }
                    Button { show(row) } label: {
                        HStack(spacing: 12) {
                            AppSign(app: row.app, size: 26)
                            Text(row.name).font(.system(size: 13)).foregroundStyle(t.ink1).lineLimit(1)
                            Spacer(minLength: 8)
                            StatusPill(text: row.word, tone: row.tone.pill)
                        }
                        .padding(.horizontal, 12).frame(height: 44).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(row.spoken)
                }
                if rows.count > 5 {
                    RowLine(leading: 50)
                    ShowMoreRow(title: "Show all \(rows.count)", inset: 38) { apps.look.byMachine = true; store.selectedSection = .apps }
                }
            }
        }
    }

    private func show(_ row: AppRow) {
        apps.look.picked = row.id
        store.selectedSection = .apps
    }

    private struct Job: Identifiable { let id, name, word: String, tone: PillTone, isHere: Bool }

    private func jobs(_ machine: MyMachine) -> [Job] {
        switch machine.source {
        case .added(let id):
            return (apps.added?.machines.first { $0.id == id }?.jobs ?? []).map { job in
                let (word, tone): (String, PillTone) = switch job.state {
                case "failed": ("Failed", .err)
                case "running": ("Running", .info)
                case "ok": ("OK", .ok)
                default: ("Not run yet", .muted)
                }
                return Job(id: job.id, name: job.shownName, word: word, tone: tone, isHere: false)
            }
        case .node(let id):
            return store.nodeJobs(id).rows.filter(\.isProblem).map { row in
                let state = JobTable.state(row, pending: [])
                return Job(id: row.id, name: HumanNaming.jobTitle(row.name), word: state.label, tone: state.tone, isHere: true)
            }
        case .thisMac, .seen: return []
        }
    }

    private func jobsGroup(_ jobs: [Job], _ machine: MyMachine, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            HStack {
                GroupTitle(title: "Jobs", detail: jobs.first?.isHere == true ? "that need a look" : "\(jobs.count)")
                Spacer()
                if case .node(let id) = machine.source { NetLink(title: "Show all its jobs") { store.selectedSection = .jobs; store.pickNode(id) } }
            }
            InsetGroupCard {
                ForEach(jobs) { (job: Job) in
                    if job.id != jobs.first?.id { RowLine() }
                    HStack {
                        Text(job.name).font(.system(size: 13)).foregroundStyle(t.ink1).lineLimit(1)
                        Spacer(minLength: 8)
                        StatusPill(text: job.word, tone: job.tone)
                        if job.isHere { SecondaryActionButton(title: "Show Job") { store.jumpToJob(job.id) } }
                    }
                    .padding(.horizontal, 12).frame(minHeight: 40)
                }
            }
        }
    }

    // MARK: - how it is read

    private func connection(_ machine: MyMachine, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "How it is connected")
            InsetGroupCard {
                HStack(spacing: 12) {
                    Image(systemName: "point.3.connected.trianglepath.dotted").font(.system(size: 15)).foregroundStyle(t.ink2).frame(width: 24).accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 1) {
                        let (title, text) = way(machine)
                        Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                        Text(text).font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer(minLength: 8)
                    switch machine.source {
                    case .added:
                        if machine.isPale { SecondaryActionButton(title: "Add Again\u{2026}") { apps.adding = AddMachineFlow(for: machine, home: things.home) } }
                        SecondaryActionButton(title: "Stop Reading\u{2026}") { asksForget = true }
                    case .seen: SecondaryActionButton(title: "Not Mine") { things.tell { (told: inout ThingsTold) in _ = HomeAct.notMine.tell(machine.id, &told) } }
                    case .thisMac, .node: EmptyView()
                    }
                }
                .padding(.horizontal, 12).padding(.vertical, 8)
            }
            if let undo { Text(undo).font(.system(size: 11.5)).foregroundStyle(t.ink3).textSelection(.enabled).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 12) }
        }
    }

    private func way(_ machine: MyMachine) -> (String, String) {
        switch machine.source {
        case .thisMac: ("This Mac", "Mini Host runs here")
        case .node: ("From the settings of this host", "minihost.toml says how it is read. Mini Host changes nothing there")
        case .added(let id): ("Read only, over SSH", "\(apps.added?.machines.first { $0.id == id }?.target ?? id). Its key can only run the reading script")
        case .seen: ("Up or down only", "No key and no reader")
        }
    }

    /// What the readers of the home said of it: its power, its disks, its virtual machines.
    @ViewBuilder
    private func details(_ machine: MyMachine) -> some View {
        let page = MachinesPage(home: things.home, told: things.told, jobs: nil, now: store.now)
        if let row = page.row(machine.id), let panel = page.panel(row.id), !panel.isEmpty {
            VStack(alignment: .leading, spacing: 7) {
                GroupTitle(title: "Also known")
                InsetGroupCard { MachinePanelView(row: row, panel: panel, hasMemory: machine.load?.memoryPart != nil) { things.lookAround() } }
            }
        }
    }
}

extension AppRow.Tone {
    var pill: PillTone {
        switch self {
        case .ok: .ok
        case .warn: .warn
        case .err: .err
        case .info: .info
        case .muted: .muted
        }
    }
}
