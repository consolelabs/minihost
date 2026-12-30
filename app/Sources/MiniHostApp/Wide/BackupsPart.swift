import MiniHostCore
import SwiftUI

/// Backups on Maintenance: a card, a row for each machine with three places, and why something was not read. Boards WideBackups, WideGoodCopy.
struct BackupsPart: View {
    let copies: CopyRows
    @State private var showsSteps = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 17) {
            if let card = copies.card { cardView(card, t) }
            if !copies.rows.isEmpty { table(t) }
            if !copies.notes.isEmpty { notes(t) }
        }
        // The sheet hangs on the card. Without this it would open again by itself when the card is back.
        .onChange(of: copies.card == nil) { showsSteps = false }
    }

    private func table(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "Copies", detail: "three places are best. Tested means: it was opened again")
            InsetGroupCard {
                line("Machine", CopyRows.places.map { (place: String) in Text(place) }).font(.system(size: 11.5)).foregroundStyle(t.ink3).padding(.top, 9).padding(.bottom, 7).accessibilityHidden(true)
                ForEach(copies.rows) { (row: CopyRows.Row) in rowView(row, t) }
            }
        }
    }

    private func cardView(_ card: CopyRows.Card, _ t: MHTheme) -> some View {
        InsetGroupCard {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(card.title).font(.system(size: 14.5)).foregroundStyle(t.ink1)
                    Text(card.words).font(.system(size: 12)).foregroundStyle(t.ink3)
                }
                .monospacedDigit()
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                SecondaryActionButton(title: card.button, primary: true) { showsSteps = true }
            }
            .padding(12)
        }
        .sheet(isPresented: $showsSteps) { steps(card, t) }
    }

    /// The app runs nothing. The steps are on no board yet.
    private func steps(_ card: CopyRows.Card, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(card.button.replacingOccurrences(of: "...", with: "")).font(.system(size: 16, weight: .semibold)).accessibilityAddTraits(.isHeader)
            ForEach(Array(card.steps.enumerated()), id: \.offset) { (index: Int, step: String) in
                Text("\(index + 1). \(step)").font(.system(size: 12.5)).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            }
            HStack { Spacer(); SecondaryActionButton(title: "Done", primary: true, key: .defaultAction) { showsSteps = false } }
        }
        .foregroundStyle(t.ink1)
        .padding(20)
        .frame(width: 420)
    }

    /// The four columns of the board, for the head and for each row.
    private func line<First: View, Cell: View>(_ first: First, _ cells: [Cell]) -> some View {
        HStack(spacing: 0) {
            first.frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
            // Narrower in a small window, so that the name keeps its place.
            ForEach(Array(cells.indices), id: \.self) { (index: Int) in cells[index].frame(minWidth: 0, maxWidth: 186, alignment: .leading) }
        }
        .padding(.leading, 12)
    }

    private func line<Cell: View>(_ first: String, _ cells: [Cell]) -> some View { line(Text(first), cells) }

    private func rowView(_ row: CopyRows.Row, _ t: MHTheme) -> some View {
        line(HStack(spacing: 10) {
            DeviceView(row.machine.sign, fit: 44, 34).opacity(t.strength(row.machine.isPale ? 0.5 : 1)).frame(width: 46, height: 36)
            VStack(alignment: .leading, spacing: 1) {
                Text(row.machine.name).font(.system(size: 13)).foregroundStyle(row.machine.isPale ? t.ink3 : t.ink1).lineLimit(2)
                if let state = row.state {
                    HStack(spacing: 6) {
                        Circle().fill(t.dot(row.machine.tone.pill)).frame(width: 7, height: 7)
                        Text(state).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1)
                    }
                }
            }
        }, row.cells.map { (cell: CopyRows.Cell) in cellView(cell, t) })
            .padding(.vertical, 6)
            .overlay(alignment: .top) { Rectangle().fill(t.hairline).frame(height: 1) }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(row.spoken)
    }

    /// A light and a word. An empty light is "None", a gray one is "Not read".
    private func cellView(_ cell: CopyRows.Cell, _ t: MHTheme) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Group {
                if cell.isNone { Circle().strokeBorder(t.ink4, lineWidth: 1.2) } else { Circle().fill(t.dot(cell.tone.pill)) }
            }
            .frame(width: 7, height: 7)
            (Text(cell.word).foregroundStyle(cell.isNone ? t.ink3 : t.ink2) + Text(cell.notes.isEmpty ? "" : "  " + cell.notes.joined(separator: ", ")).foregroundStyle(t.ink3))
                .font(.system(size: 12.5)).monospacedDigit().fixedSize(horizontal: false, vertical: true).padding(.trailing, 8)
        }
    }

    private func notes(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "About these copies")
            InsetGroupCard {
                ForEach(Array(copies.notes.enumerated()), id: \.offset) { (index: Int, note: CopyRows.Note) in
                    VStack(alignment: .leading, spacing: 1) {
                        Text(note.lead).font(.system(size: 12.5)).foregroundStyle(t.ink1)
                        Text(note.text).font(.system(size: 12)).foregroundStyle(t.ink3)
                    }
                    .monospacedDigit()
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 12).padding(.vertical, 7)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .overlay(alignment: .top) { if index > 0 { RowLine() } }
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }
}
