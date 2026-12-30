import MiniHostCore
import SwiftUI

/// The tabs of a page. They hang on the title bar with one line under them, so they read as a part of the page and not as a loose button. One is always on.
struct TabBar<Tab: Hashable, More: View>: View {
    let tabs: [(tab: Tab, title: String)]
    let picked: Tab
    /// Why a tab cannot be picked. Then it is pale.
    var whyNot: (Tab) -> String? = { _ in nil }
    let pick: (Tab) -> Void
    /// At the end of the line: how the page is shown.
    @ViewBuilder var more: () -> More
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 18) {
            ForEach(tabs, id: \.tab) { (tab: Tab, title: String) in
                let isOn = tab == picked, no = whyNot(tab)
                Button { pick(tab) } label: {
                    Text(title).font(.system(size: 12.5, weight: isOn ? .semibold : .regular)).monospacedDigit()
                        .foregroundStyle(isOn ? t.ink1 : t.ink3).opacity(no == nil ? 1 : 0.5)
                        .frame(height: 32)
                        .overlay(alignment: .bottom) { if isOn { Capsule().fill(t.accentFill).frame(height: 2) } }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain).disabled(no != nil).help(no ?? "").accessibilityHint(no ?? "")
                .accessibilityAddTraits(isOn ? .isSelected : [])
            }
            Spacer(minLength: 0)
            more()
        }
        .lineLimit(1).padding(.horizontal, 20)
        .background(alignment: .bottom) { Rectangle().fill(t.hairline).frame(height: 1) }
    }
}

extension TabBar where More == EmptyView {
    init(tabs: [(tab: Tab, title: String)], picked: Tab, whyNot: @escaping (Tab) -> String? = { _ in nil }, pick: @escaping (Tab) -> Void) {
        self.init(tabs: tabs, picked: picked, whyNot: whyNot, pick: pick) { EmptyView() }
    }
}

/// One choice of a few, as plain words with a small arrow. A press opens the menu of macOS.
struct ChoiceMenu<Value: Hashable>: View {
    let label: String
    let all: [(value: Value, title: String)]
    let picked: Value
    let pick: (Value) -> Void
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        if isSnapshot { words } else {
            Menu {
                Picker(label, selection: Binding<Value>(get: { picked }, set: pick)) {
                    ForEach(all, id: \.value) { (one: (value: Value, title: String)) in Text(one.title).tag(one.value) }
                }
                .pickerStyle(.inline).labelsHidden()
            } label: { words }
                .menuStyle(.button).buttonStyle(.plain).menuIndicator(.hidden).fixedSize()
                .accessibilityLabel(label).accessibilityValue(title)
        }
    }

    private var title: String { all.first { $0.value == picked }?.title ?? "" }

    private var words: some View {
        let t = MHTheme(scheme)
        return HStack(spacing: 6) {
            Text(title).font(.system(size: 12.5)).foregroundStyle(t.ink1)
            Image(systemName: "chevron.up.chevron.down").font(.system(size: 8, weight: .bold)).foregroundStyle(t.ink2)
                .frame(width: 18, height: 18).background(Circle().fill(t.subtleBG))
        }
        .fixedSize().contentShape(Rectangle())
    }
}

/// Filters what stands below it. Command F goes to it.
struct SearchField: View {
    @Binding var text: String
    var prompt = "Search"
    /// Nil fills the place.
    var width: CGFloat? = 150
    var key: KeyEquivalent = "f"
    @FocusState private var isFocused: Bool
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 6) {
            Image(systemName: "magnifyingglass").font(.system(size: 11)).foregroundStyle(t.ink3).accessibilityHidden(true)
            if isSnapshot {
                Text(text.isEmpty ? prompt : text).foregroundStyle(text.isEmpty ? t.ink3 : t.ink1).lineLimit(1)
                Spacer(minLength: 0)
            } else {
                TextField(prompt, text: $text).textFieldStyle(.plain).focused($isFocused)
            }
        }
        .font(.system(size: 12))
        .padding(.horizontal, 9)
        .frame(width: width, height: 26)
        .background(Capsule().fill(t.softBG))
        .background {
            if !isSnapshot {
                Button("") { isFocused = true }.keyboardShortcut(key, modifiers: .command)
                    .opacity(0).frame(width: 0, height: 0).focusable(false).accessibilityHidden(true)
            }
        }
    }
}

/// A row in a card, 40 points high. The picked one has the colour of a selection, with round corners.
struct ListRow<Content: View>: View {
    var isPicked = false
    @ViewBuilder let content: () -> Content
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        HStack(spacing: 10, content: content)
            .font(.system(size: 13)).lineLimit(1)
            .padding(.horizontal, 12)
            .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
            .background {
                if isPicked { RoundedRectangle(cornerRadius: 8, style: .continuous).fill(MHTheme(scheme).selectedBG).padding(.horizontal, 3).padding(.vertical, 2) }
            }
            .contentShape(Rectangle())
    }
}

/// A command for Terminal, as it is typed there.
struct CommandText: View {
    let command: String
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        Text(command).font(.system(size: 11, design: .monospaced)).foregroundStyle(t.ink2).textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 9).padding(.vertical, 6)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(t.windowBG))
    }
}

/// A row that opens more of the list.
struct ShowMoreRow: View {
    let title: String
    /// The words start where those of the rows above start.
    var inset: CGFloat = 0
    let action: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Button(action: action) {
            ListRow {
                Text(title).foregroundStyle(MHTheme(scheme).ink1).padding(.leading, inset)
                Spacer(minLength: 8)
                Image(systemName: "chevron.right").font(.system(size: 11, weight: .semibold)).foregroundStyle(MHTheme(scheme).ink3)
            }
        }.buttonStyle(.plain)
    }
}

// MARK: - the card of the picked row

struct PaneCard<Content: View>: View {
    let title, detail: String
    let state: String
    let tone: PillTone
    /// Of a job, large. A machine and an address have none.
    var sign: SignCatalog.Sign?
    @ViewBuilder let content: () -> Content
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 13) {
            VStack(alignment: .leading, spacing: 6) {
                if let sign { SignTile(sign: sign, size: 40, isFlat: true) { SquircleIcon(symbol: "clock.fill", colors: t.sectionGradient(.setup), size: 40) }.padding(.bottom, 4) }
                name(t).padding(.trailing, sign == nil ? 24 : 0)
                StatusPill(text: state, tone: tone)
                if !detail.isEmpty { Text(detail).font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true) }
            }
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func name(_ t: MHTheme) -> some View {
        Text(title).font(.system(size: 16, weight: .semibold)).tracking(-0.2).foregroundStyle(t.ink1)
            .fixedSize(horizontal: false, vertical: true).accessibilityAddTraits(.isHeader)
    }
}

/// One sentence with a dot: why it failed, that the agent has it, what stops with it.
struct SayLine: View {
    let text: String
    /// No dot when it is only a fact.
    var tone: PillTone?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            if let tone { Circle().fill(t.dot(tone)).frame(width: 7, height: 7).alignmentGuide(.firstTextBaseline) { $0[.bottom] + 1 } }
            Text(text).font(.system(size: 12)).monospacedDigit().foregroundStyle(tone == .err ? t.errInk : t.ink2).fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// Lines of a name and a value, with a line above each.
struct FactRows<Last: View>: View {
    let rows: [(name: String, value: String)]
    @ViewBuilder var last: () -> Last
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                FactLine(name: row.name) {
                    Text(row.value).monospacedDigit().foregroundStyle(MHTheme(scheme).ink1).multilineTextAlignment(.trailing).fixedSize(horizontal: false, vertical: true)
                }
            }
            last()
        }
    }
}

extension FactRows where Last == EmptyView {
    init(rows: [(name: String, value: String)]) { self.init(rows: rows) { EmptyView() } }
}

struct FactLine<Value: View>: View {
    let name: String
    @ViewBuilder let value: () -> Value
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Text(name).foregroundStyle(t.ink3).fixedSize()
            Spacer(minLength: 0)
            value()
        }
        .font(.system(size: 12))
        .padding(.vertical, 6.5)
        .overlay(alignment: .top) { Rectangle().fill(t.hairline).frame(height: 0.5) }
        .accessibilityElement(children: .combine)
    }
}
