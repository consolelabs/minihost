import MiniHostCore
import SwiftUI

/// The panel of a cluster, as on the board WideMapCluster: like ThingPanel, with its numbers first. HomePanel.cluster decides every word.
struct ClusterPanel: View {
    let panel: HomePanel
    let pick: (String) -> Void
    let close: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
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
                    if line.name != panel.lines.first?.name { Rectangle().fill(t.hairline).frame(height: 1).padding(.horizontal, 12) }
                    PanelFact(line: line).padding(.horizontal, 12).padding(.vertical, 8)
                }
            }
            .padding(.top, 11)
            ForEach(panel.parts) { (part: HomePanel.Part) in
                PanelTitle(title: part.title)
                words(part.words, t)
            }
            if let button = panel.button, let id = button.pick { SecondaryActionButton(title: button.title, primary: true, isWide: true) { pick(id) }.padding(.top, 11) }
        }
        .padding(18)
        .frame(width: HomeLayout.panel, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(t.windowBG).shadow(color: .black.opacity(0.10), radius: 14, y: 6))
        .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(t.cardBorder, lineWidth: 0.5).allowsHitTesting(false))
        .overlay(alignment: .topTrailing) { closeButton(t).padding(10) }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(panel.item.name)
    }

    private func words(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 12)).lineSpacing(3).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true)
    }

    private func closeButton(_ t: MHTheme) -> some View {
        Button(action: close) {
            Image(systemName: "xmark").font(.system(size: 8.5, weight: .medium)).foregroundStyle(t.ink2)
                .frame(width: 20, height: 20).background(Circle().fill(t.subtleBG)).contentShape(Circle())
        }
        .buttonStyle(.plain).keyboardShortcut(.cancelAction).accessibilityLabel("Close")
    }
}
