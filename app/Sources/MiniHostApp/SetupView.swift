import MiniHostCore
import SwiftUI

struct SetupView: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), nodes = store.allNodes, cover = store.cover(nodes)
        Group {
            if let cover { PageCoverView(store: store, cover: cover) } else { page(nodes, t) }
        }
        .pageHead(AppSection.setup.title, subtitle) {
            HeadButton(symbol: "arrow.clockwise", label: store.isRefreshing ? "Refreshing" : "Refresh", isOff: store.isRefreshing) { store.refreshAll() }
        }
    }

    private var subtitle: String { store.reads.checkedAt(for: .setup).flatMap { HumanNaming.checkedText($0) }.map { "Disks, updates and checks\($0)" } ?? "Disks, updates and checks" }

    /// What a person can do now, then what is checked, then what Mini Host itself may change.
    private func page(_ nodes: NodeJobs, _ t: MHTheme) -> some View {
        let rows = SetupRow.all(store.reads, dryRun: store.applyDryRun, change: store.changeState, hasOthers: nodes.hasOthers, storage: store.storage != nil && store.things.openedCards.contains(.storage), now: store.now)
        let copies = MachinesPage(home: store.things.home, told: store.things.told, jobs: nil, now: store.now).copies
        return ScrollViewReader { (scroll: ScrollViewProxy) in SnapshotScroll {
            VStack(alignment: .leading, spacing: 18) {
                if let line = store.resultLine {
                    SheetNoticeLine(notice: line, button: "Dismiss") { store.resultLine = nil }
                }
                PageLineView(store: store)
                cards("Do now", rows.filter { $0.card == .storage }, scroll, t)
                UpdatesPart(store: store, things: store.things)
                VStack(alignment: .leading, spacing: 10) {
                    cards("Checks", rows.filter { [.doctor, .checks, .tailnets].contains($0.card) }, scroll, t)
                    if !store.onlyLooks { LoginItemsPart(store: store) }
                }
                if copies.card != nil || !copies.rows.isEmpty || !copies.notes.isEmpty {
                    VStack(alignment: .leading, spacing: 10) {
                        GroupTitle(title: "Backups", detail: copies.words)
                        BackupsPart(copies: copies)
                    }
                }
                if nodes.hasColumn { nodesCard(nodes.others, nodes.miniVersion) }
                cards("Changes to this Mac", rows.filter { $0.card == .plan }, scroll, t)
            }
            .pageEdges()
        } }
    }

    @ViewBuilder
    private func cards(_ title: String, _ rows: [SetupRow], _ scroll: ScrollViewProxy, _ t: MHTheme) -> some View {
        if !rows.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                GroupTitle(title: title)
                SetupCards(things: store.things, rows: rows, scroll: scroll) { (card: SetupRow.Card) in
                    switch card {
                    case .plan: planCard(t).padding(.bottom, 8)
                    case .storage: storageCard(t)
                    case .tailnets: tailnetsCard(t).padding(.bottom, 8)
                    case .doctor: doctorCard(t).padding(.bottom, 8)
                    case .checks: checksCard(t).padding(.bottom, 8)
                    }
                }
            }
        }
    }

    /// The numbers of a card. Its title stands on the row that opens it.
    private func numbers(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3).padding(.leading, 12)
    }

    private func notSetUp(_ title: String, _ t: MHTheme) -> some View {
        HStack {
            Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
            Spacer()
            StatusPill(text: NotSetUp.word, tone: .muted)
        }
        .padding(.horizontal, 12).padding(.vertical, 7)
    }

    private func nodesCard(_ others: [FleetNode], _ mini: String?) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            GroupTitle(title: "Other machines", detail: "how they are read")
            InsetGroupCard {
                ForEach(Array(others.enumerated()), id: \.element.id) { idx, node in
                    if idx > 0 { RowLine() }
                    let setup = node.setup(mini: mini)
                    NodeRow(name: node.name, text: setup.text, word: setup.word, tone: node.setupTone(setup)) {
                        if let command = setup.command { SecondaryActionButton(title: "Copy command", symbol: "doc.on.doc") { store.copyCommand(command) } }
                    }
                }
            }
        }
    }

    private func planCard(_ t: MHTheme) -> some View {
        let plan = store.plan
        let dryRun = store.applyDryRun
        let steps = dryRun?.steps ?? plan?.steps ?? []
        let hasGate = dryRun?.humanGate != nil || steps.contains { $0.privilege == "human_gate" }
        let isOld = store.reads.isOld(.plan, now: store.now)
        let isReading = store.tracks[.plan]?.isReading == true
        let from = isOld ? plan.map { ", from \(HumanNaming.dayOrTime($0.generatedAt, now: store.now))" } ?? "" : ""
        let state = PlanCardState.of(plan: plan, dryRun: dryRun)
        let canApply = !isOld && !steps.isEmpty && !hasGate && (dryRun == nil || dryRun?.errorCode == nil)
        return VStack(alignment: .leading, spacing: 6) {
            if let pid = dryRun?.planID ?? plan?.planID {
                CountChip(text: pid, monospaced: true).padding(.trailing, 12).frame(maxWidth: .infinity, alignment: .trailing)
            }
            InsetGroupCard {
                HStack(spacing: 10) {
                    if state == .matches, !isOld {
                        Image(systemName: "checkmark.circle").font(.system(size: 16, weight: .semibold)).foregroundStyle(t.okInk)
                            .frame(width: 34, height: 34)
                            .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(t.okSoft))
                            .accessibilityHidden(true)
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        Text(planTitle(state, steps: steps.count, from: from, isOld: isOld)).font(.system(size: 13)).foregroundStyle(t.ink1)
                        let (detail, isWarning) = planDetail(state, isOld: isOld)
                        Text(detail).font(.system(size: 11.5)).foregroundStyle(isWarning ? t.warnInk : t.ink3)
                    }
                    Spacer()
                    SecondaryActionButton(title: isReading ? "Reading..." : "Preview Plan", symbol: "doc.text.magnifyingglass", disabled: isReading) { store.previewPlan() }
                    let noRollback = store.changeState.noRollbackReason
                    SecondaryActionButton(title: "Rollback Latest...", symbol: "arrow.uturn.backward", disabled: noRollback != nil) { store.openRollbackConfirmSheet() }
                        .help(noRollback ?? "Undo the change that stopped")
                        .accessibilityHint(noRollback ?? "")
                    SecondaryActionButton(title: "Apply Plan...", symbol: "play.fill", primary: canApply, disabled: !canApply) {
                        store.openApplyConfirmSheet()
                    }
                }
                .padding(.horizontal, 12).padding(.vertical, 7)
                if let why = store.changeState.noRollbackReason, store.changeState != .unread, !store.changeState.isLocked {
                    Text("Rollback Latest is off. \(why)").font(.system(size: 11.5)).foregroundStyle(t.ink3)
                        .padding(.horizontal, 12).padding(.bottom, 9)
                }
                if let command = store.changeState.change?.command { CommandRow(store: store, command: command).padding(.horizontal, 12).padding(.bottom, 9) }
                ForEach(steps) { step in
                    RowLine()
                    HStack(spacing: 10) {
                        CountChip(text: step.id, monospaced: true)
                        VStack(alignment: .leading, spacing: 1) {
                            Text("\(step.action), \(step.subject)").font(.system(size: 13)).foregroundStyle(t.ink1)
                            Text("\(step.summary) (rollback: \(step.rollbackKind))").font(.system(size: 11)).foregroundStyle(t.ink3)
                        }
                        Spacer()
                        StatusPill(text: step.privilege == "human_gate" ? "Needs you" : step.privilege, tone: step.privilege == "human_gate" ? .warn : .info)
                        if let hint = step.commandHint, !hint.isEmpty {
                            SecondaryActionButton(title: "Copy") { store.copyCommand(hint) }
                        }
                    }
                    .padding(.horizontal, 12).padding(.vertical, 7)
                }
                ForEach(plan?.shownNotes ?? []) { note in
                    RowLine()
                    HStack(spacing: 10) {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(HumanNaming.jobTitle(note.subject)).font(.system(size: 13)).foregroundStyle(t.ink1)
                            Text("Only how macOS shows it would change. Nothing to do.").font(.system(size: 11)).foregroundStyle(t.ink3)
                        }
                        Spacer()
                        StatusPill(text: "Note", tone: .muted)
                    }
                    .padding(.horizontal, 12).padding(.vertical, 7)
                }
            }
        }
    }

    private func planTitle(_ state: PlanCardState, steps: Int, from: String, isOld: Bool) -> String {
        if state == .unread { return "The plan is not read yet" }
        if steps > 0 { return "\(steps) plan step\(steps == 1 ? "" : "s")\(from)" }
        if isOld { return "No plan steps\(from)" }
        return state == .matches ? "This Mac matches the plan" : "The plan cannot run"
    }

    private func planDetail(_ state: PlanCardState, isOld: Bool) -> (text: String, isWarning: Bool) {
        if isOld, state != .unread { return ("Read the plan again before you apply it.", true) }
        switch state {
        case .unread: return ("Preview Plan reads it. Nothing changes on this Mac.", false)
        case .matches: return ("No steps to apply." + (store.plan.map { " Last read \(HumanNaming.dayOrTime($0.generatedAt, now: store.now))." } ?? ""), false)
        case .blocked(let why): return (why, true)
        case .steps: return ("Apply asks you to confirm first.", false)
        }
    }

    private func storageCard(_ t: MHTheme) -> some View {
        let all = store.topology?.disks ?? [], inside = all.first { $0.volume == "/" }
        // The card says more about the inside disk. The others keep their rows below it.
        let topoDisks = store.storage == nil ? all : all.filter { $0.volume != "/" }
        return VStack(alignment: .leading, spacing: 6) {
            if let storage = store.storage {
                StorageCardView(card: StorageCard(storage, isFull: storage.isFull(map: inside, status: store.status?.disks.first { $0.id == "internal" }), now: store.now), logos: store.logos) { store.openCleanUp() }
                if !topoDisks.isEmpty {
                    RowLine()
                    GroupTitle(title: "Other disks").padding(.top, 5)
                }
            }
            if store.storage == nil || !topoDisks.isEmpty { InsetGroupCard {
                if !topoDisks.isEmpty {
                    ForEach(Array(topoDisks.enumerated()), id: \.element.id) { idx, d in
                        if idx > 0 { RowLine() }
                        let warn = d.needsAttention
                        VStack(alignment: .leading, spacing: 6) {
                            HStack {
                                Text("\(d.volume == "/" ? "Internal SSD" : d.volume), \(d.tier)")
                                    .font(.system(size: 13)).foregroundStyle(t.ink1)
                                Spacer()
                                Text(d.levelText).font(.system(size: 12, weight: .semibold).monospacedDigit())
                                    .foregroundStyle(warn ? t.warnInk : t.ink2)
                            }
                            UsageBar(fraction: Double(d.usedPct) / 100.0, warn: warn)
                            Text("\(d.linkText), owners \(d.ownersEnabled ? "on" : "off"), \(d.mount)")
                                .font(.system(size: 11)).foregroundStyle(t.ink3)
                        }
                        .padding(.horizontal, 12).padding(.vertical, 7)
                    }
                } else {
                    ForEach(Array((store.status?.disks ?? []).enumerated()), id: \.element.id) { idx, d in
                        if idx > 0 { RowLine() }
                        HStack {
                            Text(d.volume).font(.system(size: 13)).foregroundStyle(t.ink1)
                            Text(d.linkText).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                            Spacer()
                            StatusPill(text: d.ok ? "OK" : d.isRead ? "Attention" : "Not read", tone: d.ok ? .ok : d.isRead ? .warn : .muted)
                        }
                        .padding(.horizontal, 12).padding(.vertical, 7)
                    }
                }
            }
            .padding(.bottom, 8) }
        }
        .onAppear { store.readStorage() }
    }

    private func tailnetsCard(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            InsetGroupCard {
                if store.status?.hasTailnet == false { notSetUp("Names of this Mac on Tailscale", t) }
                ForEach(Array((store.status?.tailnet ?? []).enumerated()), id: \.element.id) { idx, n in
                    if idx > 0 { RowLine() }
                    HStack {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(n.name).font(.system(size: 13)).foregroundStyle(t.ink1)
                            Text("\(n.interface), accept-routes=\(n.acceptRoutes ? "true" : "false")")
                                .font(.system(size: 11)).foregroundStyle(t.ink3)
                        }
                        Spacer()
                        CountChip(text: n.ip, monospaced: true)
                        StatusPill(text: n.running ? "Up" : "Down", tone: n.running && !n.acceptRoutes ? .ok : .warn)
                    }
                    .padding(.horizontal, 12).padding(.vertical, 7)
                }
            }
        }
    }

    private func doctorCard(_ t: MHTheme) -> some View {
        let doc = store.doctor
        let interesting = (doc?.findings ?? []).filter { $0.status == "fail" || $0.status == "warn" }
        return VStack(alignment: .leading, spacing: 6) {
            if let sum = doc?.summary { numbers("\(sum.pass) pass, \(sum.warn) warn, \(sum.fail) fail, \(sum.skip) skipped", t) }
            InsetGroupCard {
                if interesting.isEmpty {
                    Text(doc == nil ? "Loading doctor report..." : "Zero warnings or failures reported by minihost doctor --no-sudo --json.")
                        .font(.system(size: 12)).foregroundStyle(t.ink2).padding(12)
                } else {
                    ForEach(Array(interesting.enumerated()), id: \.element.id) { idx, f in
                        if idx > 0 { RowLine() }
                        HStack(spacing: 10) {
                            VStack(alignment: .leading, spacing: 1) {
                                Text("\(f.section), \(f.name)").font(.system(size: 12, weight: .medium)).foregroundStyle(t.ink1)
                                Text(f.message).font(.system(size: 11)).foregroundStyle(t.ink3).lineLimit(1)
                            }
                            Spacer()
                            StatusPill(text: f.status.capitalized, tone: f.status == "fail" ? .err : .warn)
                        }
                        .padding(.horizontal, 12).padding(.vertical, 8)
                    }
                }
            }
        }
    }

    private func checksCard(_ t: MHTheme) -> some View {
        let passes = store.status?.checks.passes ?? []
        let fails = store.status?.checks.failures ?? []
        let rows = fails.map { ($0, false) } + passes.map { ($0, true) }
        return VStack(alignment: .leading, spacing: 6) {
            if store.status?.hasChecks != false { numbers("\(passes.count) of \(rows.count) pass", t) }
            InsetGroupCard {
                if store.status?.hasChecks == false { notSetUp("Services, endpoints, and app signatures", t) }
                ForEach(Array(stride(from: 0, to: rows.count, by: 2)), id: \.self) { start in
                    if start > 0 { RowLine() }
                    HStack(spacing: 0) {
                        ForEach(start ..< start + 2, id: \.self) { index in
                            HStack(spacing: 8) {
                                if index < rows.count {
                                    Text(rows[index].0).font(.system(size: 11.5)).foregroundStyle(t.ink1).lineLimit(1)
                                    Spacer(minLength: 0)
                                    StatusPill(text: rows[index].1 ? "Pass" : "Fail", tone: rows[index].1 ? .ok : .err)
                                }
                            }
                            .padding(.horizontal, 12).padding(.vertical, 7)
                            .frame(maxWidth: .infinity)
                        }
                    }
                }
            }
        }
    }
}
