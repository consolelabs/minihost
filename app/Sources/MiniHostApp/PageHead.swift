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
            // The first row does not touch the toolbar, and it still scrolls below it.
            .safeAreaPadding(.top, 12)
            .toolbar {
                if let back {
                    ToolbarItem(placement: .navigation) {
                        Button(action: back) { Label("Back", systemImage: "chevron.left") }.help("Back").keyboardShortcut("[", modifiers: .command)
                    }
                }
                ToolbarItemGroup(placement: .primaryAction) { tools() }
            }
            .modifier(Searches(text: search))
            .navigationTitle(title)
            .navigationSubtitle(subtitle)
    }

    private func drawn(_ content: Content) -> some View {
        let t = MHTheme(scheme)
        return VStack(spacing: 0) {
            HStack(spacing: 8) {
                if back != nil { Image(systemName: "chevron.left").font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink2).frame(width: 22) }
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.system(size: 15, weight: .bold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                    if !subtitle.isEmpty { Text(subtitle).font(.system(size: 11)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1) }
                }
                Spacer(minLength: 8)
                if let search { SearchField(text: search, width: 180) }
                tools()
            }
            .padding(.leading, 20).padding(.trailing, 16).frame(height: 52)
            content.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
    }

    private struct Searches: ViewModifier {
        let text: Binding<String>?
        func body(content: Content) -> some View {
            if let text { content.searchable(text: text, placement: .toolbar) } else { content }
        }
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

/// The table of a page with the details of the picked row. In the window the details are the panel of macOS, which a person can make wider.
struct TableAndPane<Item, Table: View, Pane: View>: View {
    let picked: Item?
    let close: () -> Void
    @ViewBuilder let table: () -> Table
    @ViewBuilder let pane: (Item) -> Pane
    @Environment(\.isSnapshotMode) private var isSnapshot
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        if isSnapshot {
            HStack(alignment: .top, spacing: 0) {
                table().padding(.horizontal, 20).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                if let picked {
                    Rectangle().fill(MHTheme(scheme).hairline).frame(width: 1)
                    SnapshotScroll { pane(picked).padding(16) }.frame(width: 270).overlay(alignment: .topTrailing) { PaneClose(close: close).padding(10) }
                }
            }
        } else {
            // The space below the toolbar reaches only what stands outside of the inspector.
            table().padding(.horizontal, 20).padding(.top, 10)
                .inspector(isPresented: Binding<Bool>(get: { picked != nil }, set: { if !$0 { close() } })) {
                    ScrollView { if let picked { pane(picked).padding(16) } }
                        .overlay(alignment: .topTrailing) { PaneClose(close: close).padding(10) }
                        .inspectorColumnWidth(min: 240, ideal: 280, max: 420)
                }
        }
    }
}
