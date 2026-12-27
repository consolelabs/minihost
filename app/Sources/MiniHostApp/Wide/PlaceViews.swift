import MiniHostCore
import SwiftUI

/// The light gray grounds of the places, each with its name, and the tile with the places that have no room.
struct HomeBlocksView: View {
    let layout: HomeLayout
    let tile: HomeItem?
    let open: (HomeItem) -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        ZStack(alignment: .topLeading) {
            ForEach(layout.blocks, id: \.name) { (block: HomeBlock) in
                RoundedRectangle(cornerRadius: 14, style: .continuous).fill(t.surfaceBG).frame(width: block.box.width, height: block.box.height).offset(x: block.box.x, y: block.box.y).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Text(block.name).font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                    if !block.detail.isEmpty { Text(block.detail).font(.system(size: 11.5)).foregroundStyle(t.ink3) }
                }
                .lineLimit(1).frame(width: max(0, block.words.width), alignment: .leading).offset(x: block.words.x, y: block.words.y)
            }
            if let tile, let box = layout.tile {
                Button { open(tile) } label: {
                    HStack(spacing: 8) {
                        Text(tile.name).font(.system(size: 12.5, weight: .medium)).foregroundStyle(t.ink1)
                        Text(tile.detail).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                        Spacer(minLength: 0)
                        Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3).accessibilityHidden(true)
                    }
                    .lineLimit(1).padding(.horizontal, 12).frame(width: box.width, height: box.height)
                    .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(t.surfaceBG)).contentShape(Rectangle())
                }
                .buttonStyle(.plain).accessibilityHint("Opens the list").offset(x: box.x, y: box.y)
            }
        }
    }
}

/// Rows of a panel. The chosen one is gray and has a mark, so its colour does not work alone.
struct PanelRows: View {
    let rows: [HomePanel.Row]
    let pick: (String) -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), picked = rows.firstIndex { $0.isPicked == true } ?? -2
        PanelCard {
            ForEach(Array(rows.enumerated()), id: \.element.id) { (i: Int, row: HomePanel.Row) in
                // The lines beside the chosen row go away.
                if i > 0 { Rectangle().fill([i, i - 1].contains(picked) ? .clear : t.hairline).frame(height: 1).padding(.leading, 12) }
                if let id = row.opens { Button { pick(id) } label: { line(row, t) }.buttonStyle(.plain).accessibilityAddTraits(row.isPicked == true ? .isSelected : []) } else { line(row, t).accessibilityElement(children: .combine) }
            }
        }
    }

    private func line(_ row: HomePanel.Row, _ t: MHTheme) -> some View {
        HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 1) {
                Text(row.name).font(.system(size: 12.5, weight: .medium)).foregroundStyle(t.ink1)
                if !row.detail.isEmpty { Text(row.detail).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3) }
            }
            Spacer(minLength: 0)
            if !row.value.isEmpty { Text(row.value).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3) }
            if row.isPicked == true { Image(systemName: "checkmark").font(.system(size: 11, weight: .semibold)).foregroundStyle(t.ink2).accessibilityHidden(true) }
            if row.opens != nil, row.isPicked == nil { Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3).accessibilityHidden(true) }
        }
        .lineLimit(1).padding(.horizontal, 12).padding(.vertical, row.detail.isEmpty ? 5 : 10).frame(minHeight: 32) // the gray of the chosen one is 4 smaller on each side
        .background { if row.isPicked == true { RoundedRectangle(cornerRadius: 7, style: .continuous).fill(t.subtleBG).padding(4) } }
        .contentShape(Rectangle())
    }
}

/// The part "About" of a machine: its facts, its private networks, and its place, which only the person says.
struct PanelAbout: View {
    let lines: [HomePanel.Line]
    let place: HomePanel.Place?, hint: String
    let put: (String) -> Void
    @State private var isNaming = false
    @State private var name = ""
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 0) {
            PanelTitle(title: "About")
            PanelCard {
                ForEach(lines, id: \.name) { (line: HomePanel.Line) in
                    if line.name != lines.first?.name { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, 12) }
                    PanelFact(line: line).padding(.horizontal, 12).padding(.vertical, 9)
                }
                if let place {
                    if !lines.isEmpty { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, 12) }
                    HStack(spacing: 10) {
                        Text("Place").foregroundStyle(t.ink3)
                        Spacer(minLength: 0)
                        menu(place, t)
                    }
                    .font(.system(size: 12)).padding(.horizontal, 12).frame(minHeight: 33)
                }
            }
            if !hint.isEmpty { Text(hint).font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true).padding(.top, 6) }
        }
        .alert("New Place", isPresented: $isNaming) {
            TextField("Name", text: $name)
            Button("Save") { put(name) }
            Button("Cancel", role: .cancel) {}
        } message: { Text("For example Office. It stays on this Mac.") }
    }

    @ViewBuilder
    private func menu(_ place: HomePanel.Place, _ t: MHTheme) -> some View {
        let label = HStack(spacing: 5) {
            Text(place.value).foregroundStyle(t.ink1).lineLimit(1)
            Image(systemName: "chevron.up.chevron.down").font(.system(size: 9, weight: .medium)).foregroundStyle(t.ink3)
        }.contentShape(Rectangle())
        if isSnapshot { label } else {
            Menu {
                ForEach(place.choices, id: \.self) { (choice: String) in
                    Button { put(choice) } label: { if choice == place.value { Label(choice, systemImage: "checkmark") } else { Text(choice) } }
                }
                Divider()
                Button("New Place...") { (name, isNaming) = ("", true) }
            } label: { label }
                .menuStyle(.button).buttonStyle(.plain).menuIndicator(.hidden).fixedSize()
                .accessibilityLabel("Place").accessibilityValue(place.value)
        }
    }
}
