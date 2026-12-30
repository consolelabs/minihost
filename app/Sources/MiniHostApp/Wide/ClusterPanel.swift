import MiniHostCore
import SwiftUI

/// The panel of a cluster, as on the board WideMapCluster: like ThingPanel, with its numbers first. HomePanel.cluster decides every word.
struct ClusterPanel: View {
    let panel: HomePanel
    let pick: (String) -> Void
    let put: (String) -> Void
    let close: () -> Void
    /// Here and not in the part, as in ThingPanel.
    @State private var isOpen = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        ViewThatFits(in: .vertical) {
            content(t)
            SnapshotScroll { content(t) }
        }
        .glassPanel(t, close: close)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(panel.item.name)
    }

    private func content(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 12) {
                DeviceView(panel.item.sign, fit: 64, 46).frame(width: 64, height: 46).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(panel.item.name).font(.system(size: 16, weight: .semibold)).foregroundStyle(t.ink1).lineLimit(2).padding(.trailing, 24).accessibilityAddTraits(.isHeader)
                    HomeWordLine(word: panel.item.word, light: panel.item.light, lines: 2)
                }
            }
            if !panel.text.isEmpty { words(panel.text, t).padding(.top, 10) }
            PanelCard {
                ForEach(panel.lines, id: \.name) { (line: HomePanel.Line) in
                    if line.name != panel.lines.first?.name { Rectangle().fill(t.hairline).frame(height: 0.5).padding(.horizontal, 12) }
                    PanelFact(line: line).padding(.horizontal, 12).padding(.vertical, 8)
                }
            }
            .padding(.top, 11)
            ForEach(panel.parts) { (part: HomePanel.Part) in
                HomePartView(part: part, isOpen: isOpen, toggle: { isOpen.toggle() }, pick: pick, openAddress: { _ in })
            }
            PanelAbout(lines: panel.networks, place: panel.place, hint: panel.hint, put: put)
            if let button = panel.button, let id = button.pick { SecondaryActionButton(title: button.title, primary: true, isWide: true) { pick(id) }.padding(.top, 11) }
        }
        .padding(18)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func words(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 12)).lineSpacing(3).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true)
    }
}
