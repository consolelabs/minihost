import AppKit
import SwiftUI

/// Puts the three window buttons inside the floating sidebar. An empty toolbar makes the title bar as high as the row they stand in,
/// and AppKit then centres them in it, also after a resize or full screen.
enum FloatingSidebarWindow {
    @MainActor static func setUp(_ window: NSWindow) {
        window.styleMask.insert(.fullSizeContentView)
        window.titlebarAppearsTransparent = true
        window.titleVisibility = .hidden
        window.titlebarSeparatorStyle = .none
        if window.toolbar == nil { window.toolbar = NSToolbar() }
        window.toolbar?.allowsUserCustomization = false
        if #available(macOS 15.0, *) { window.toolbar?.allowsDisplayModeCustomization = false }
        window.toolbarStyle = .unified
        // The page head stands where the title bar was, so its empty parts move the window.
        window.isMovableByWindowBackground = true
    }

    struct Finder: NSViewRepresentable {
        final class Probe: NSView {
            private var visible: NSKeyValueObservation?

            override func viewDidMoveToWindow() {
                super.viewDidMoveToWindow()
                guard let window else { return visible = nil }
                FloatingSidebarWindow.setUp(window)
                // The menus can still hide the toolbar, and the window buttons would then leave the sidebar.
                visible = window.toolbar?.observe(\.isVisible, options: [.new]) { toolbar, change in
                    if change.newValue == false { DispatchQueue.main.async { toolbar.isVisible = true } }
                }
            }
        }

        func makeNSView(context _: Context) -> Probe { Probe() }
        func updateNSView(_: Probe, context _: Context) {}
    }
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

/// A button of the page head: an icon alone, so its words are for the pointer and for VoiceOver.
struct HeadButton: View {
    let symbol, label: String
    var isOn = false
    var isOff = false
    var key: KeyboardShortcut?
    let action: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        Button(action: action) {
            Image(systemName: symbol).font(.system(size: 13, weight: .medium))
                .foregroundStyle(isOn ? t.accentInk : t.ink2)
                .frame(width: 30, height: 28)
                .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(isOn ? t.softBG : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .keyboardShortcut(key)
        .disabled(isOff)
        .opacity(isOff ? 0.4 : 1)
        .help(label)
        .accessibilityLabel(label)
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
        .padding(.leading, 12)
    }
}

/// The line between two rows of a card. It starts where the words start.
struct RowLine: View {
    var leading: CGFloat = 12
    @Environment(\.colorScheme) private var scheme
    var body: some View { Rectangle().fill(MHTheme(scheme).hairline).frame(height: 1).padding(.leading, leading) }
}

extension View {
    /// The edges of every page under the page head.
    func pageEdges() -> some View { padding(.horizontal, 20).padding(.top, 1).padding(.bottom, 20) }
}
