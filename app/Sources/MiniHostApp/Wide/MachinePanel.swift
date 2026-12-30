import MiniHostCore
import SwiftUI

extension MachineRow.Tone {
    var pill: PillTone {
        switch self {
        case .ok: return .ok
        case .warn: return .warn
        case .err: return .err
        case .muted: return .muted
        }
    }
}

/// The sign of a machine, as large as fits. Paler when it was not read lately.
struct SignView: View {
    let row: MachineRow
    let width, height: CGFloat
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        DeviceView(row.sign, fit: width, height).opacity(MHTheme(scheme).strength(row.isPale ? 0.5 : 1))
    }
}

/// The side panel: the machine large, its dot and word, and what was read.
struct MachinePanelView: View {
    let row: MachineRow
    let panel: MachinePanel
    let tryAgain: () -> Void
    @State private var showsRoom = false
    /// The machine whose whole list is open. The view stays when another one is picked.
    @State private var opened: String?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 0) {
            SignView(row: row, width: 150, height: 104).frame(maxWidth: .infinity, minHeight: 164)
            VStack(alignment: .leading, spacing: 0) {
                Text(row.name).font(.system(size: 16, weight: .semibold)).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true).accessibilityAddTraits(.isHeader)
                StatusPill(text: row.word, tone: row.tone.pill).padding(.top, 2)
                if !panel.sentence.isEmpty { words(panel.sentence, t.ink3).padding(.top, 7) }
                if let bar = panel.bar { title(bar.title, t); MemoryBar(bar: bar).padding(.bottom, 4) }
                ForEach(Array(panel.groups.enumerated()), id: \.offset) { (_: Int, group: MachinePanel.Group) in groupView(group, t) }
                button
            }
            .padding(.horizontal, 14).padding(.top, 4).padding(.bottom, 15)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 13, style: .continuous).fill(t.surfaceBG))
    }

    private func title(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 11.5)).foregroundStyle(t.ink3).padding(.top, 13).padding(.bottom, 5).accessibilityAddTraits(.isHeader)
    }

    private func words(_ text: String, _ ink: Color) -> some View {
        Text(text).font(.system(size: 12.5)).monospacedDigit().foregroundStyle(ink).fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private func groupView(_ group: MachinePanel.Group, _ t: MHTheme) -> some View {
        if !group.title.isEmpty { title(group.title, t) }
        let lines: [MachinePanel.Line] = opened == row.id && !group.more.isEmpty ? Array(group.lines.dropLast()) + group.more : group.lines
        ForEach(Array(lines.enumerated()), id: \.offset) { (_: Int, line: MachinePanel.Line) in
            FactLine(name: line.name) { Text(line.value).monospacedDigit().foregroundStyle(t.ink1).multilineTextAlignment(.trailing).fixedSize(horizontal: false, vertical: true) }
        }
        if !group.more.isEmpty { SecondaryActionButton(title: opened == row.id ? "Show Less" : "Show All") { opened = opened == row.id ? nil : row.id }.padding(.top, 6) }
        if !group.text.isEmpty { words(group.text, t.ink1) }
    }

    @ViewBuilder
    private var button: some View {
        switch panel.button {
        case .tryAgain: SecondaryActionButton(title: "Try Again", primary: true, isWide: true, action: tryAgain).padding(.top, 9)
        case .makeRoom(let look):
            SecondaryActionButton(title: "Show How to Make Room", primary: true, isWide: true) { showsRoom = true }.padding(.top, 9)
                .sheet(isPresented: $showsRoom) { room(look) }
        case nil: EmptyView()
        }
    }

    /// Only what the command says. The steps are on no board yet.
    private func room(_ look: String) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            words(look, MHTheme(scheme).ink1)
            HStack { Spacer(); SecondaryActionButton(title: "Done", primary: true, key: .defaultAction) { showsRoom = false } }
        }
        .padding(20)
        .frame(width: 380)
    }
}

/// All the memory of this Mac: a part for each virtual machine, and what is free.
private struct MemoryBar: View {
    let bar: MachinePanel.Bar
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        GeometryReader { (space: GeometryProxy) in
            HStack(spacing: 1.5) {
                ForEach(Array(bar.parts.enumerated()), id: \.offset) { (_: Int, part: MachinePanel.Bar.Part) in
                    label(part.label, part.ink == .first ? Color.white : t.ink1)
                        .frame(width: max(0, space.size.width * part.share - 1.5), height: 26)
                        .background(color(part.ink, t))
                }
                label(bar.free ?? "", t.ink2).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(height: 26)
        .background(t.subtleBG)
        .clipShape(RoundedRectangle(cornerRadius: 7, style: .continuous))
        // The parts stand with their names in the lines below.
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(bar.spoken)
    }

    private func label(_ text: String, _ ink: Color) -> some View {
        Text(text).font(.system(size: 11)).monospacedDigit().foregroundStyle(ink).lineLimit(1)
    }

    private func color(_ ink: MachinePanel.Bar.Ink, _ t: MHTheme) -> Color {
        switch ink {
        case .first: return t.accent
        case .later: return t.levelBlue
        case .high: return t.levelWarn
        }
    }
}
