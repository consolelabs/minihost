import AppKit
import MiniHostCore
import SwiftUI

/// The head of a page. In the window macOS draws it: the title, the search and the buttons stand in the toolbar.
/// A picture has no toolbar, so there it is drawn here.
struct PageHead<Tools: View>: ViewModifier {
    let title: String
    var subtitle = ""
    var back: (() -> Void)?
    var search: Binding<String>?
    @ViewBuilder var tools: () -> Tools
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    func body(content: Content) -> some View {
        if isSnapshot { drawn(content) } else { live(content) }
    }

    private func live(_ content: Content) -> some View {
        content
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            // Rows end at the title bar. Under it macOS would tint the bar, on some pages and not on others.
            .clipped()
            .toolbar {
                ToolbarItem(placement: .navigation) { SidebarButton() }
                if let back {
                    ToolbarItem(placement: .navigation) {
                        Button(action: back) { Label("Back", systemImage: "chevron.left") }.help("Back").keyboardShortcut("[", modifiers: .command)
                    }
                }
                // The search stands first, so Refresh is in the corner of every page.
                if let search { SearchItem(text: search) }
                ToolbarItemGroup(placement: .primaryAction) { tools() }
            }
            .modifier(PlainBar())
            .navigationTitle(title)
            .navigationSubtitle(subtitle)
    }

    private func drawn(_ content: Content) -> some View {
        let t = MHTheme(scheme)
        return VStack(spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: "sidebar.left").font(.system(size: 13)).foregroundStyle(t.ink2).frame(width: 24)
                if back != nil { Image(systemName: "chevron.left").font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink2).frame(width: 22) }
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.system(size: 15, weight: .bold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                    if !subtitle.isEmpty { Text(subtitle).font(.system(size: 11)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1) }
                }
                Spacer(minLength: 8)
                if let search { SearchField(text: search, width: 180) }
                tools()
            }
            .padding(.leading, 14).padding(.trailing, 16).frame(height: 44)
            content.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
    }

    /// The own field, because the one of macOS takes a third of the bar.
    private struct SearchItem: ToolbarContent {
        let text: Binding<String>
        var body: some ToolbarContent {
            if #available(macOS 26, *) { ToolbarItem(placement: .primaryAction) { field }.sharedBackgroundVisibility(.hidden) } else { ToolbarItem(placement: .primaryAction) { field } }
        }
        private var field: some View { SearchField(text: text, width: 190, key: "f") }
    }
}

/// The title bar has the colour of the page, on every page. macOS else tints it as soon as something under it does not scroll.
struct PlainBar: ViewModifier {
    func body(content: Content) -> some View {
        content.toolbarBackground(.hidden, for: .windowToolbar).background(ClearTitleBar())
    }

    private struct ClearTitleBar: NSViewRepresentable {
        final class Probe: NSView {
            private var watch: NSKeyValueObservation?
            override func viewDidMoveToWindow() {
                super.viewDidMoveToWindow()
                // SwiftUI sets it back when the toolbar changes.
                watch = window?.observe(\.titlebarAppearsTransparent, options: [.initial, .new]) { window, _ in
                    MainActor.assumeIsolated { if !window.titlebarAppearsTransparent { window.titlebarAppearsTransparent = true } }
                }
                window?.titlebarSeparatorStyle = .none
                // Nobody asked for the search yet.
                DispatchQueue.main.async { [weak self] in self?.window?.makeFirstResponder(nil) }
            }
        }
        func makeNSView(context _: Context) -> Probe { Probe() }
        func updateNSView(_: Probe, context _: Context) {}
    }
}

extension View {
    func pageHead(_ title: String, _ subtitle: String = "", back: (() -> Void)? = nil, search: Binding<String>? = nil, @ViewBuilder tools: @escaping () -> some View) -> some View {
        modifier(PageHead(title: title, subtitle: subtitle, back: back, search: search, tools: tools))
    }
}

/// A button of the toolbar: an icon alone, so its words are for the pointer and for VoiceOver.
struct HeadButton: View {
    let symbol, label: String
    var isOn = false
    var isOff = false
    let action: () -> Void
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        if isSnapshot {
            let t = MHTheme(scheme)
            Image(systemName: symbol).font(.system(size: 13, weight: .medium)).foregroundStyle(isOn ? t.accentInk : t.ink2)
                .frame(width: 30, height: 28).opacity(isOff ? 0.4 : 1)
        } else {
            Button(action: action) { Label(label, systemImage: symbol) }.disabled(isOff).help(label)
        }
    }
}

/// The table of a page, and beside it a card with the details of the picked row, as on the map of Network.
struct TableAndPane<Item, Table: View, Pane: View>: View {
    let picked: Item?
    let close: () -> Void
    @ViewBuilder let table: () -> Table
    @ViewBuilder let pane: (Item) -> Pane
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            table().pageWidth().padding(.top, 10).frame(maxHeight: .infinity, alignment: .top)
            if let picked {
                ViewThatFits(in: .vertical) {
                    pane(picked).padding(16)
                    SnapshotScroll { pane(picked).padding(16) }
                }
                .glassPanel(MHTheme(scheme), close: close)
                .padding(.top, 10).padding(.trailing, 12).padding(.bottom, 12)
            }
        }
    }
}
