import MiniHostCore
import SwiftUI

struct NeedsYouView: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        let nodes = store.nodeJobs, needsYou = store.needsYou(nodes), onMini = nodes.hasOthers ? "Mini. " : ""
        let liFindings = (store.loginItemsDoctor?.findings ?? (store.reads.isOld(.doctor, now: store.now) ? nil : store.doctor?.findings) ?? [])
            .filter { $0.name == "login-items" || $0.name.hasPrefix("unmanaged:") || $0.name == "allowlist" }

        ScrollViewReader { (scroll: ScrollViewProxy) in SnapshotScroll {
            VStack(alignment: .leading, spacing: 16) {
                PageLineView(store: store)
                if let nothing = nodes.nothingNeeded, needsYou.count == 0, needsYou.knowsScripts, needsYou.knowsSteps {
                    verdictCard(symbol: nothing.isKnown ? "checkmark.circle" : "questionmark.circle", tone: nothing.isKnown ? .ok : nodes.other?.kind == .down ? .err : .muted, title: nothing.title, text: nothing.text, t: t)
                } else if needsYou.count == 0, needsYou.knowsScripts, needsYou.knowsSteps {
                    verdictCard(symbol: "checkmark.circle", tone: .ok, title: "Nothing needs you", text: "\(store.onlyLooks ? OnlyLooks.nothingWaits : "No password scripts and no manual steps.") Last read \(HumanNaming.dayOrTime(store.reads.checkedAt(for: .needsYou), now: store.now)).", t: t)
                } else if needsYou.count == 0 {
                    // After a failed read the amber line says it all.
                    if store.reads.line(for: .needsYou, now: store.now) == nil {
                        verdictCard(symbol: "clock", tone: .muted, title: "Checking this Mac...", text: "The first read takes up to 30 seconds.", t: t)
                    }
                } else {
                    ForEach(needsYou.changes) { change in
                        section("Stuck change", "\(needsYou.changes.count)") {
                            InsetGroupCard {
                                stepRow(change, t: t)
                                if case .change(let command?) = change.kind { CommandText(command: command).padding(.horizontal, 12).padding(.bottom, 10) }
                                if let open = store.changeState.change, open.command != nil, !open.canRollBack {
                                    Text("It changes nothing on this Mac. It only closes the change, so Apply works again.").font(.system(size: 11.5)).foregroundStyle(t.ink3)
                                        .padding(.horizontal, 12).padding(.bottom, 10)
                                }
                            }
                        }
                    }
                    if !needsYou.refused.isEmpty {
                        section("Refused", "\(needsYou.refused.count)") {
                            InsetGroupCard {
                                ForEach(Array(needsYou.refused.enumerated()), id: \.element.id) { idx, item in
                                    if idx > 0 { RowLine() }
                                    stepRow(item, t: t)
                                }
                            }
                        }
                    }
                    if nodes.showsMini {
                    if !store.onlyLooks { section("Needs your password", needsYou.knowsScripts ? "\(needsYou.scripts.count)" : "") {
                        if needsYou.scripts.isEmpty { emptyCard(needsYou.knowsScripts ? "No scripts wait for your password." : "Not read yet.", t: t) }
                        ForEach(needsYou.scripts) { scriptCard($0, onMini, t: t) }
                    } }
                    section(store.onlyLooks ? "To look at" : "Manual steps", needsYou.knowsSteps ? "\(needsYou.steps.count)" : "") {
                        if needsYou.steps.isEmpty {
                            emptyCard(needsYou.knowsSteps ? "No manual steps in the current plan." : "Not read yet.", t: t)
                        } else {
                            InsetGroupCard {
                                ForEach(Array(needsYou.steps.enumerated()), id: \.element.id) { idx, step in
                                    if idx > 0 { RowLine() }
                                    stepRow(step, onMini, t: t)
                                }
                            }
                        }
                    }
                    }
                    if !needsYou.prepared.isEmpty {
                        section("From an agent", "\(needsYou.prepared.count)") {
                            InsetGroupCard { ForEach(needsYou.prepared) { stepRow($0, onMini, t: t) } }
                        }
                    }
                }

                if nodes.hasColumn {
                    Text("A machine that is asleep never stands here. Password and manual steps exist on the Mini only.").font(.system(size: 11.5)).foregroundStyle(t.ink3).padding(.leading, 12)
                }
                if nodes.showsMini, !store.onlyLooks { VStack(alignment: .leading, spacing: 7) {
                    HStack {
                        GroupTitle(title: "Login items and unmanaged jobs")
                        Spacer()
                        if let scan = store.loginItemsDoctor {
                            Text("Last scan \(HumanNaming.dayOrTime(scan.checkedAt, now: store.now))")
                                .font(.system(size: 11.5).monospacedDigit()).foregroundStyle(t.ink3)
                        }
                        SecondaryActionButton(
                            title: store.isScanningLoginItems ? "Scanning..." : "Scan Login Items",
                            symbol: "magnifyingglass",
                            disabled: store.isScanningLoginItems
                        ) {
                            store.scanLoginItems()
                        }
                    }
                    InsetGroupCard {
                        if liFindings.isEmpty {
                            Text(store.loginItemsDoctor == nil ? "Not scanned yet. Scan Login Items reads them on this Mac." : "The last scan found nothing to show.")
                                .font(.system(size: 12)).foregroundStyle(t.ink2).padding(14).frame(maxWidth: .infinity, alignment: .leading)
                        } else {
                            ForEach(Array(liFindings.enumerated()), id: \.element.id) { idx, f in
                                if idx > 0 { RowLine() }
                                HStack(spacing: 12) {
                                    VStack(alignment: .leading, spacing: 1) {
                                        Text(f.name).font(.system(size: 13)).foregroundStyle(t.ink1)
                                        Text(f.message).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                                    }
                                    Spacer()
                                    let tone: PillTone = f.status == "pass" ? .ok : (f.status == "fail" ? .err : .warn)
                                    StatusPill(text: f.status.capitalized, tone: tone)
                                }
                                .padding(.horizontal, 12).padding(.vertical, 7)
                            }
                        }
                    }
                } }
            }
            .pageEdges()
        }
        .onAppear { lead(to: store.chosenRow, scroll) }
        .onChange(of: store.chosenRow) { _, id in lead(to: id, scroll) }
        }
    }

    private func lead(to id: String?, _ scroll: ScrollViewProxy) {
        guard let id else { return }
        // The page has its height only after this pass.
        DispatchQueue.main.async { scroll.scrollTo(id, anchor: .center) }
    }

    private func section(_ title: String, _ detail: String, @ViewBuilder content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: title, detail: detail)
            content()
        }
    }

    private func verdictCard(symbol: String, tone: PillTone, title: String, text: String, t: MHTheme) -> some View {
        let colors = t.colors(tone)
        return InsetGroupCard {
            HStack(spacing: 12) {
                Image(systemName: symbol).font(.system(size: 16, weight: .semibold)).foregroundStyle(colors.ink)
                    .frame(width: 34, height: 34)
                    .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(colors.soft))
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.system(size: 14.5, weight: .semibold)).foregroundStyle(t.ink1)
                    Text(text).font(.system(size: 12)).foregroundStyle(t.ink2)
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 12).padding(.vertical, 14)
        }
    }

    private func emptyCard(_ text: String, t: MHTheme) -> some View {
        InsetGroupCard {
            Text(text).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                .padding(.horizontal, 12).padding(.vertical, 7).frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func scriptCard(_ item: NeedsYouItem, _ place: String, t: MHTheme) -> some View {
        InsetGroupCard {
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 12) {
                    words(item, place, t: t)
                    Spacer()
                    if case .script(let script) = item.kind {
                        SecondaryActionButton(title: "Open in Terminal", symbol: "terminal", primary: true) { store.openPasswordScript(script.path) }
                    }
                }
                if case .script(let script) = item.kind {
                    CommandText(command: TerminalCommand.scriptCommand(for: script.path))
                    if let notice = store.terminalNotices[script.path] {
                        NoticeLine(
                            tone: .warn, symbol: "exclamationmark.triangle", lead: notice.lead, text: notice.text,
                            button: notice.needsPermission ? "Open Settings" : nil
                        ) { store.openPrivacySettings() }
                    }
                }
            }
            .padding(14)
            .chosen(store.chosenRow == item.id, t)
        }
        .id(item.id)
    }

    private func stepRow(_ item: NeedsYouItem, _ place: String = "", t: MHTheme) -> some View {
        HStack(spacing: 12) {
            words(item, place, t: t)
            Spacer()
            if let command = item.commandToCopy {
                StatusPill(text: isRefused(item) ? "Refused" : "Needs you", tone: .warn)
                if let command = command { SecondaryActionButton(title: isRefused(item) ? "Copy command" : "Copy", symbol: "doc.on.doc") { store.copyCommand(command) } }
            } else if let disk = item.disk {
                StatusPill(text: disk.levelText, tone: .warn)
                SecondaryActionButton(title: "Storage") { store.openSetup(.storage) }
            } else if item.kind == .prepared {
                StatusPill(text: "Needs you", tone: .warn)
                SecondaryActionButton(title: "Dismiss") { store.dismissAgentChange() }
                SecondaryActionButton(title: "Open Setup") { store.openSetup(.plan) }
            }
        }
        .padding(.horizontal, 12).padding(.vertical, 7)
        .chosen(store.chosenRow == item.id, t).id(item.id)
    }

    private func isRefused(_ item: NeedsYouItem) -> Bool { if case .refused = item.kind { true } else { false } }

    private func words(_ item: NeedsYouItem, _ place: String, t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(item.title).font(.system(size: 13)).foregroundStyle(t.ink1)
            Text(place + item.subtitle).font(.system(size: 11.5)).foregroundStyle(t.ink3)
        }
    }
}
