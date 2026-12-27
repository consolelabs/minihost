import MiniHostCore
import SwiftUI

/// The page "All groups" on Home, board WideGroups. HomeGroups decides every word and every step.
struct GroupsView: View {
    let page: HomeGroups
    /// Less room beside an open panel, so the small pictures go.
    let isNarrow: Bool
    let go: (HomeGroups.Goal) -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 17) {
            if !page.cards.isEmpty { HStack(spacing: 12) { ForEach(page.cards) { (card: HomeGroups.Card) in cardView(card, t) } } }
            ForEach(page.parts) { (part: HomeGroups.Group) in
                VStack(alignment: .leading, spacing: 7) {
                    GroupTitle(title: part.title, detail: "\(part.rows.count)")
                    InsetGroupCard {
                        ForEach(part.rows) { (row: HomeGroups.Row) in
                            if row.id != part.rows.first?.id { RowLine(leading: 52) }
                            rowView(row, t)
                        }
                    }
                }
            }
        }
    }

    private func cardView(_ card: HomeGroups.Card, _ t: MHTheme) -> some View {
        Button { go(card.goal) } label: {
            HStack(spacing: 12) {
                Image(systemName: card.symbol).font(.system(size: 18)).foregroundStyle(t.ink2).frame(width: 40).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Text(card.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink1)
                    Text(card.words).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                }
                .lineLimit(1)
                Spacer(minLength: 8)
                Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3).accessibilityHidden(true)
            }
            .padding(.horizontal, 12).frame(height: 62)
            .background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(t.surfaceBG))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
    }

    private func rowView(_ row: HomeGroups.Row, _ t: MHTheme) -> some View {
        HStack(spacing: 12) {
            if let opens = row.opens {
                Button { go(opens) } label: { words(row, t).contentShape(Rectangle()) }.buttonStyle(.plain).layoutPriority(1)
                    .help(row.words).accessibilityLabel(row.spoken).accessibilityHint("Opens the list")
            } else {
                words(row, t).layoutPriority(1).help(row.words).accessibilityElement(children: .ignore).accessibilityLabel(row.spoken)
            }
            Spacer(minLength: 8)
            if !isNarrow { pictures(row, t) }
            if let step = row.step {
                Group {
                    if row.part == .next { SecondaryActionButton(title: step.title, primary: row.isMain, isWide: true) { go(step.goal) } }
                    else { NetLink(title: step.title) { go(step.goal) }.frame(maxWidth: .infinity, alignment: .trailing) }
                }
                .frame(width: 128).accessibilityLabel("\(step.title), \(row.title)")
            }
        }
        .padding(.horizontal, 12)
        .frame(height: 51)
    }

    private func words(_ row: HomeGroups.Row, _ t: MHTheme) -> some View {
        HStack(spacing: 12) {
            tile(row.kind, t)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 5) {
                    Text(row.title).font(.system(size: 13, weight: .medium)).foregroundStyle(t.ink1).lineLimit(1)
                    if row.opens != nil { Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3).accessibilityHidden(true) }
                }
                // The help has the whole text, because the line can miss its last sentence.
                ViewThatFits(in: .horizontal) {
                    ForEach(row.lines, id: \.self) { (line: String) in
                        if row.part == .fine { Text(line).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1) }
                        else { HomeWordLine(word: line, light: row.light) }
                    }
                }
            }
        }
    }

    /// Flat and with a line sign, as drawn. The title beside it says the same, so VoiceOver skips it.
    private func tile(_ kind: HomeGroups.Kind, _ t: MHTheme) -> some View {
        ZStack {
            RoundedRectangle(cornerRadius: 7, style: .continuous).fill(t.colour(of: kind))
            if let draw = Signs.catalog.draw(of: kind), let sign = Signs.line(draw, side: 26, width: 1.7) { Image(nsImage: sign).renderingMode(.template).resizable().foregroundStyle(Color.white) }
        }
        .frame(width: 28, height: 28)
        .accessibilityHidden(true)
    }

    private func pictures(_ row: HomeGroups.Row, _ t: MHTheme) -> some View {
        HStack(spacing: 6) {
            ForEach(row.signs.indices, id: \.self) { (index: Int) in DeviceView(row.signs[index], fit: 24, 20) }
            ForEach(row.apps) { (app: HomeApp) in HomeAppIcon(app: app, size: 18) }
            if row.more > 0 { Text("+\(row.more)").font(.system(size: 11)).monospacedDigit().foregroundStyle(t.ink3) }
        }
        .fixedSize()
        .accessibilityHidden(true)
    }
}
