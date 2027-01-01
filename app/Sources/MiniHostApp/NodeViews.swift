import MiniHostCore
import SwiftUI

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
