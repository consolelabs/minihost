import MiniHostCore
import SwiftUI

/// A page with a list and the card of the picked row next to it. The card slides in and out and the list gives way.
/// With Reduce Motion it changes at once.
struct TableAndPane<Item, Table: View, Pane: View>: View {
    let picked: Item?
    @ViewBuilder let table: () -> Table
    @ViewBuilder let pane: (Item) -> Pane
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let isOpen = picked != nil
        HStack(alignment: .top, spacing: 20) {
            table().frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            if let picked {
                SnapshotScroll { pane(picked).padding(.bottom, 20) }.frame(width: 258).transition(.move(edge: .trailing).combined(with: .opacity))
            }
        }
        .padding(.horizontal, 20).padding(.top, 1)
        .clipped()
        .animation(reduceMotion ? nil : .easeOut(duration: isOpen ? 0.25 : 0.2), value: isOpen)
    }
}

/// The tabs above a list. One is always on.
struct Tabs<Tab: Hashable>: View {
    let tabs: [(tab: Tab, title: String)]
    let picked: Tab
    let pick: (Tab) -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 0) {
            ForEach(tabs, id: \.tab) { tab, title in
                let isOn = tab == picked
                Button { pick(tab) } label: {
                    Text(title).font(.system(size: 11.5, weight: .medium)).monospacedDigit()
                        .foregroundStyle(isOn ? t.ink1 : t.ink2)
                        .padding(.horizontal, 12).frame(height: 23)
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

/// A row in a card, 36 points high. The picked one is gray, with a small gap to the card and round corners.
struct ListRow<Content: View>: View {
    var isPicked = false
    @ViewBuilder let content: () -> Content
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        HStack(spacing: 10, content: content)
            .font(.system(size: 13)).lineLimit(1)
            .padding(.horizontal, 12)
            .frame(maxWidth: .infinity, minHeight: 36, alignment: .leading)
            .background {
                if isPicked { RoundedRectangle(cornerRadius: 8, style: .continuous).fill(MHTheme(scheme).subtleBG).padding(.horizontal, 4).padding(.vertical, 3) }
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
        Button(action: action) { ListRow { Text(title).foregroundStyle(MHTheme(scheme).accentInk).padding(.leading, inset) } }.buttonStyle(.plain)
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
                    HStack(spacing: 12) {
                        SignTile(sign: sign, size: 52, isFlat: true) { EmptyView() }
                        VStack(alignment: .leading, spacing: 2) {
                            name(t)
                            StatusPill(text: state, tone: tone)
                        }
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
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 13, style: .continuous).fill(t.surfaceBG))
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
        .overlay(alignment: .top) { Rectangle().fill(t.hairline).frame(height: 1) }
        .accessibilityElement(children: .combine)
    }
}
