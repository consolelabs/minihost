import Foundation
import MiniHostCore
import SwiftUI

/// The cards under "This Mac" on Setup, each behind one row. SetupRow decides the words and the order.
struct SetupCards<Card: View>: View {
    @ObservedObject var things: ThingsStore
    let rows: [SetupRow]
    let scroll: ScrollViewProxy
    @ViewBuilder let card: (SetupRow.Card) -> Card

    var body: some View {
        InsetGroupCard {
            ForEach(rows) { (row: SetupRow) in
                let isOpen = things.openedCards.contains(row.card)
                VStack(alignment: .leading, spacing: 0) {
                    if row.id != rows.first?.id { RowLine().padding(.leading, 37) }
                    SetupRowView(row: row, isOpen: isOpen) { things.openedCards.formSymmetricDifference([row.card]) }
                    if isOpen { card(row.card) }
                }
            }
        }
        .onAppear {
            guard let card = things.linkedCard, rows.contains(where: { $0.card == card }) else { return }
            things.linkedCard = nil
            // The page has its height only after this pass.
            DispatchQueue.main.async { scroll.scrollTo(card, anchor: .top) }
        }
    }
}

private struct SetupRowView: View {
    let row: SetupRow
    let isOpen: Bool
    let toggle: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        Button(action: toggle) {
            HStack(spacing: 11) {
                SquircleIcon(symbol: row.card.symbol, colors: [MHTheme.hex(row.card.colour), MHTheme.hex(row.card.colour)], size: 26)
                VStack(alignment: .leading, spacing: 1) {
                    Text(row.title).font(.system(size: 13)).foregroundStyle(t.ink1)
                    Text(row.text).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(2)
                }
                Spacer(minLength: 0)
                // The second line says what is wrong, and VoiceOver says that it needs a look.
                if row.needsLook { StatusPill(text: "Needs a look", tone: .warn) }
                Image(systemName: "chevron.right").font(.system(size: 11, weight: .semibold)).foregroundStyle(t.ink3).rotationEffect(.degrees(isOpen ? 90 : 0)).frame(width: 14)
            }
            .padding(.horizontal, 12).padding(.vertical, 5)
            .frame(minHeight: 47)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(row.spoken)
        .accessibilityValue(isOpen ? "Open" : "Closed")
        .accessibilityHint(isOpen ? "Hides the details" : "Shows the details")
    }
}

private extension SetupRow.Card {
    var colour: UInt32 {
        switch self {
        case .plan: 0x8A63D2
        case .storage: 0x7C828C
        case .tailnets: 0x2F7DE1
        case .doctor, .checks: 0x2E9E77
        }
    }

    var symbol: String {
        switch self {
        case .plan: "checklist"
        case .storage: "internaldrive"
        case .tailnets: "point.3.connected.trianglepath.dotted" // as on Network
        case .doctor: "stethoscope"
        case .checks: "checkmark.shield"
        }
    }
}
