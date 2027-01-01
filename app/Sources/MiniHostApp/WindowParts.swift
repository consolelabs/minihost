import AppKit
import SwiftUI

/// Tells the Dock which windows are open, see `DockIcon`.
struct WindowFinder: NSViewRepresentable {
    /// The window that Command W closes and that the Dock brings back.
    var isMain = true

    final class Probe: NSView {
        var isMain = true
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            guard let window else { return }
            DockIcon.shared.follow(window, isMain: isMain)
            // Settings opens when somebody asks for it, not with the app.
            if !isMain { window.isRestorable = false }
        }
    }

    func makeNSView(context _: Context) -> Probe {
        let probe = Probe()
        probe.isMain = isMain
        return probe
    }
    func updateNSView(_: Probe, context _: Context) {}
}

/// The row of the window buttons. The window draws them. A picture has no window, so there they are drawn here.
struct WindowButtonsRow: View {
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        HStack(spacing: 8) {
            if isSnapshot {
                ForEach([0xFF5F57, 0xFEBC2E, 0x28C840] as [UInt32], id: \.self) { Circle().fill(MHTheme.hex($0)).frame(width: 12, height: 12) }
            }
        }
        .padding(.leading, 6)
        .frame(maxWidth: .infinity, minHeight: 36, maxHeight: 36, alignment: .leading)
        .accessibilityHidden(true)
    }
}

/// The name of a group above its card, with a count or a time next to it.
struct GroupTitle: View {
    let title: String
    var detail = ""
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            Text(title).font(.system(size: 12, weight: .semibold)).foregroundStyle(t.ink2).accessibilityAddTraits(.isHeader)
            if !detail.isEmpty { Text(detail).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1) }
        }
        .padding(.leading, 4)
    }
}

/// The line between two rows of a card. It starts where the words start.
struct RowLine: View {
    var leading: CGFloat = 12
    @Environment(\.colorScheme) private var scheme
    var body: some View { Rectangle().fill(MHTheme(scheme).hairline).frame(height: 0.5).padding(.leading, leading) }
}

private struct CardGround: ViewModifier {
    let radius: CGFloat
    @Environment(\.colorScheme) private var scheme
    func body(content: Content) -> some View {
        let t = MHTheme(scheme), shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        content.background(shape.fill(t.cardBG)).overlay(shape.strokeBorder(t.cardBorder, lineWidth: 0.5).allowsHitTesting(false))
    }
}

extension View {
    /// The ground of a card with its thin line, for what is no list of rows.
    func cardGround(_ radius: CGFloat = 11) -> some View { modifier(CardGround(radius: radius)) }
    /// The edges of every page under the page head.
    func pageEdges() -> some View { pageWidth().padding(.top, 8).padding(.bottom, 24) }
    /// On a large screen a row is still short enough to read from its name to its number.
    func pageWidth() -> some View { frame(maxWidth: 1120, alignment: .leading).padding(.horizontal, 20).frame(maxWidth: .infinity) }
}
