import MiniHostCore
import SwiftUI

/// The tabs above a list. One is always on.
struct Tabs<Tab: Hashable>: View {
    let tabs: [(tab: Tab, title: String)]
    let picked: Tab
    /// In the toolbar macOS draws them, as all that stands there.
    var isInToolbar = false
    let pick: (Tab) -> Void
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        if isSnapshot || !isInToolbar { drawn } else {
            Picker("View", selection: Binding<Tab>(get: { picked }, set: { pick($0) })) {
                ForEach(tabs, id: \.tab) { (one: (tab: Tab, title: String)) in Text(one.title).tag(one.tab) }
            }
            .pickerStyle(.segmented).labelsHidden().fixedSize()
        }
    }

    private var drawn: some View {
        let t = MHTheme(scheme)
        return HStack(spacing: 0) {
            ForEach(tabs, id: \.tab) { tab, title in
                let isOn = tab == picked
                Button { pick(tab) } label: {
                    Text(title).font(.system(size: 12, weight: isOn ? .medium : .regular)).monospacedDigit()
                        .foregroundStyle(t.ink1)
                        .padding(.horizontal, 11).frame(height: 22)
                        .background {
                            if isOn { RoundedRectangle(cornerRadius: 6, style: .continuous).fill(t.pickedBG).shadow(color: .black.opacity(0.16), radius: 1, y: 0.5) }
                        }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(isOn ? .isSelected : [])
            }
        }
        .padding(2)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(t.softBG))
        .fixedSize()
    }
}

/// Filters the list of the open page. Command K goes to it.
struct SearchField: View {
    @Binding var text: String
    var prompt = "Search"
    /// Nil fills the place. Then it is not the search of the page.
    var width: CGFloat? = 150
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
        .frame(width: width, height: 28)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(t.softBG))
        .background {
            if !isSnapshot, width != nil {
                Button("") { isFocused = true }.keyboardShortcut("k", modifiers: .command)
                    .opacity(0).frame(width: 0, height: 0).focusable(false).accessibilityHidden(true)
            }
        }
    }
}

/// A row in a card, 44 points high. The picked one has the colour of a selection, with round corners.
struct ListRow<Content: View>: View {
    var isPicked = false
    @ViewBuilder let content: () -> Content
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        HStack(spacing: 10, content: content)
            .font(.system(size: 13)).lineLimit(1)
            .padding(.horizontal, 12)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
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
    /// Of a job, large and with the state under the name. A machine and an address have none.
    var sign: SignCatalog.Sign?
    @ViewBuilder let content: () -> Content
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 13) {
            VStack(alignment: .leading, spacing: sign == nil ? 2 : 8) {
                if let sign {
                    VStack(alignment: .leading, spacing: 4) {
                        SignTile(sign: sign, size: 44, isFlat: true) { SquircleIcon(symbol: "clock.fill", colors: t.sectionGradient(.setup), size: 44) }.padding(.bottom, 6)
                        name(t)
                        StatusPill(text: state, tone: tone)
                    }
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        name(t)
                        Spacer(minLength: 0)
                        StatusPill(text: state, tone: tone)
                    }
                }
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
