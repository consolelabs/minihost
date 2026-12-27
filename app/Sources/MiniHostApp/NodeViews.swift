import MiniHostCore
import SwiftUI

/// The menu under the head of the sidebar. It is drawn here and not by macOS, so each node has its dot, as on the boards.
struct NodeMenu: View {
    @ObservedObject var store: HostStore
    @State private var pointed: String?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), nodes = store.nodeJobs
        ZStack(alignment: .topLeading) {
            Color.clear.contentShape(Rectangle()).onTapGesture { store.isNodeMenuOpen = false }.accessibilityHidden(true)
            VStack(spacing: 0) {
                let total = nodes.counts.values.reduce(0, +)
                row(nil, "All machines", JobHealth.jobs(total), nil, nodes, t)
                Rectangle().fill(t.hairline).frame(height: 1).padding(.horizontal, 9).padding(.vertical, 5)
                row(JobNode.mini.id, store.things.home.macName ?? JobNode.mini.name, nodes.miniWord == "Up" ? nodes.miniJobs : nodes.miniWord, store.miniTone, nodes, t)
                ForEach(nodes.others) { row($0.id, $0.name, nodes.menuText($0), $0.dotTone, nodes, t) }
            }
            .padding(5)
            .frame(width: 300)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(t.raisedBG).shadow(color: .black.opacity(0.24), radius: 20, y: 14))
            .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(t.cardBorder, lineWidth: 0.5))
            .padding(.leading, 17).padding(.top, 92)
            Button("") { store.isNodeMenuOpen = false }.keyboardShortcut(.cancelAction).opacity(0).frame(width: 0, height: 0).accessibilityHidden(true)
        }
    }

    private func row(_ id: String?, _ name: String, _ text: String, _ tone: PillTone?, _ nodes: NodeJobs, _ t: MHTheme) -> some View {
        let isPointed = pointed == (id ?? ""), isPicked = nodes.picked == id
        let face = id.map { store.things.home.face(of: $0, told: store.things.told, now: store.now) }, model = face?.model ?? ""
        return Button { store.pickNode(id) } label: {
            HStack(spacing: 7) {
                Image(systemName: "checkmark").font(.system(size: 10, weight: .semibold)).opacity(isPicked ? 1 : 0).frame(width: 14).accessibilityHidden(true)
                MachineSign(sign: face?.sign, ground: isPointed ? t.accentFill : t.raisedBG)
                VStack(alignment: .leading, spacing: 0) {
                    Text(name).font(.system(size: 13))
                    if !model.isEmpty, model != name { Text(model).font(.system(size: 11)).foregroundStyle(isPointed ? .white : t.ink3) }
                }
                Spacer(minLength: 8)
                if let tone { Circle().fill(t.dot(tone)).frame(width: 7, height: 7) }
                Text(text).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(isPointed ? .white : tone == .err ? t.errInk : t.ink3).fixedSize() // a long model is cut, never the state
            }
            .foregroundStyle(isPointed ? .white : t.ink1).lineLimit(1)
            .padding(.leading, 6).padding(.trailing, 9).frame(height: 42)
            .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(isPointed ? t.accentFill : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { pointed = $0 ? id ?? "" : nil }
        .accessibilityLabel([name, model == name ? "" : model, text].filter { !$0.isEmpty }.joined(separator: ", "))
        .accessibilityAddTraits(isPicked ? .isSelected : [])
    }
}

extension FleetNode {
    /// Gray for a node that sleeps or was never read. Red only for a host that is down.
    var dotTone: PillTone {
        switch kind {
        case .down: return .err
        case .warn: return .warn
        case .quiet: return isUp ? .ok : .muted
        }
    }

    /// Setup is about the CLI on the node, so a node with nothing to do there is gray.
    func setupTone(_ setup: (text: String, word: String, command: String?)) -> PillTone {
        if setup.command != nil || isRefused { return .warn }
        return setup.word == stateWord ? dotTone : setup.word == "Up to date" ? .ok : .muted
    }
}

/// From when the rows of a node are, and why no newer ones came.
struct NodeLineView: View {
    @ObservedObject var store: HostStore
    let line: NodeLine

    var body: some View {
        let tone: PillTone = switch line.kind {
        case .quiet: .muted
        case .warn: .warn
        case .down: .err
        }
        NoticeLine(tone: tone, symbol: "clock", lead: line.lead, text: line.text, button: line.canTryAgain ? "Try again" : nil, isBusy: store.isRefreshing || store.isReadingFleet) { store.refreshAll() }
    }
}

/// In place of what only the Mini has. The one button leads back to it.
struct MiniOnlyNote: View {
    @ObservedObject var store: HostStore
    let title, text: String

    var body: some View {
        EmptyNote(symbol: "macmini", title: title, text: text) { SecondaryActionButton(title: "Show the Mini") { store.pickNode(JobNode.mini.id) } }
    }
}

/// A node, or something about it, in two lines with its state.
struct NodeRow<Trailing: View>: View {
    let name, text, word: String
    let tone: PillTone
    var sign: DeviceShape.Sign?
    @ViewBuilder var trailing: () -> Trailing
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 10) {
            if let sign {
                // A machine that nobody described yet gets the sign of the page Machines, not a question mark: it answers.
                Group {
                    if sign == .any { SquircleIcon(symbol: AppSection.machines.symbolName, colors: t.sectionGradient(.machines)) } else { DeviceView(sign, fit: 28, 22) }
                }
                .frame(width: 22, height: 28).accessibilityHidden(true) // as wide as a sign, so the names of every group start at one edge
            }
            VStack(alignment: .leading, spacing: 1) {
                Text(name).font(.system(size: 13)).foregroundStyle(t.ink1)
                Text(text).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 8)
            StatusPill(text: word, tone: tone)
            trailing()
        }
        .padding(.horizontal, 12).padding(.vertical, 7)
        .contentShape(Rectangle())
    }
}

/// One row for each node on Overview. A click picks it.
struct NodeRowsCard: View {
    @ObservedObject var store: HostStore
    let nodes: NodeJobs
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "Machines", detail: nodes.upText)
            InsetGroupCard {
                row(JobNode.mini.id, JobNode.mini.name, miniText, nodes.miniWord, store.miniTone)
                ForEach(nodes.others) { node in
                    RowLine(leading: 44)
                    row(node.id, node.name, nodes.overviewText(node, now: store.now), node.stateWord, node.dotTone)
                }
            }
        }
    }

    private var miniText: String {
        guard let status = store.status else { return "Its jobs were not read" }
        let disk = store.topology?.disks.first { $0.mount == "/" && $0.hasLevel }.map { ", internal SSD \($0.usedPct)%" } ?? ""
        return "\(status.hasJobs ? nodes.miniJobs : "Jobs not set up"), load \(String(format: "%.2f", status.metrics.load1))\(disk)"
    }

    private func row(_ id: String, _ name: String, _ text: String, _ word: String, _ tone: PillTone) -> some View {
        Button { store.pickNode(id) } label: {
            NodeRow(name: name, text: text, word: word, tone: tone, sign: store.things.home.face(of: id, told: store.things.told, now: store.now).sign) {
                Image(systemName: "chevron.right").font(.system(size: 10, weight: .medium)).foregroundStyle(MHTheme(scheme).ink4).accessibilityHidden(true)
            }
        }
        .buttonStyle(.plain)
    }
}
