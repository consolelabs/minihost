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
                    if row.id != rows.first?.id { RowLine().padding(.leading, 56) }
                    SetupRowView(row: row, isOpen: isOpen) { things.openedCards.formSymmetricDifference([row.card]) }
                    if isOpen { card(row.card).padding(.bottom, 8) }
                }
            }
        }
        .onAppear {
            guard let card = things.linkedCard else { return }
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
            HStack(spacing: 10) {
                // The column of "A leftover file" above.
                Image(systemName: row.card.symbol).font(.system(size: 18)).foregroundStyle(t.ink3).frame(width: 46, height: 36).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Text(row.title).font(.system(size: 13)).foregroundStyle(t.ink1)
                    Text(row.text).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(2)
                }
                Spacer(minLength: 0)
                // The second line says what is wrong, and VoiceOver says that it needs a look.
                if row.needsLook { Circle().fill(t.warnDot).frame(width: 7, height: 7) }
                Text(isOpen ? "Hide" : "Show").font(.system(size: 12)).foregroundStyle(t.accentInk).frame(width: 34, alignment: .trailing)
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

/// The name of this Mac for the top of the sidebar. It follows the readers, which the window itself does not.
struct MacName<Content: View>: View {
    @ObservedObject var things: ThingsStore
    @ViewBuilder let content: (String?) -> Content

    var body: some View { content(things.home.macName) }
}
