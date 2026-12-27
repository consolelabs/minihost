import AppKit
import MiniHostCore
import SwiftUI

/// Updates on Setup, the board WideUpdates. What it says comes from UpdateRows.
struct UpdatesPart: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @State private var showsCommands = false

    var body: some View {
        let page = UpdateRows(store, things)
        VStack(alignment: .leading, spacing: 16) {
            if let error = things.saveError { NoticeLine(tone: .warn, symbol: "exclamationmark.triangle", lead: error.message, text: "") }
            updates(page)
            if !page.missed.isEmpty { missed(page.missed) }
            if !page.leftovers.isEmpty { leftovers(page.leftovers) }
        }
        .sheet(isPresented: $showsCommands) { UpdateCommandsSheet(store: store, page: page) { showsCommands = false } }
    }

    private func updates(_ page: UpdateRows) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            GroupTitle(title: "Updates", detail: page.columns.isEmpty ? "" : "sorted by risk. The risk is a guess from the version number")
            if let notice = page.notice { UpdatesNotice(notice: notice) { press(notice.press) } }
            if !page.columns.isEmpty {
                HStack(alignment: .top, spacing: 14) {
                    ForEach(page.columns, id: \.group) { (column: UpdateRows.Column) in
                        UpdatesColumn(store: store, things: things, column: column, isOld: page.isOld, showCommands: column.group == .safe && !page.commands.isEmpty ? { showsCommands = true } : nil)
                    }
                }
                .fixedSize(horizontal: false, vertical: true) // three cards of one height
            }
        }
    }

    private func press(_ press: UpdateRows.Press) {
        switch press {
        case .lookAround, .tryAgain, .lookAgain: things.lookAround()
        case .stop: things.stop()
        }
    }

    private func missed(_ gaps: [ThingGap]) -> some View {
        card("What Mini Host could not see", gaps.map { (title: $0.what, words: $0.why) }) { (_: Int) in EmptyView() }
    }

    private func leftovers(_ list: [UpdateRows.Leftover]) -> some View {
        card("Found on this Mac", list.map { (title: "A leftover file", words: $0.words) }) { (index: Int) in
            let one = list[index]
            SecondaryActionButton(title: "Leave It") { things.tell { (told: inout ThingsTold) in UpdateRows.leave(one, in: &told) } }
                .accessibilityLabel("Leave It, \(one.words)")
            SecondaryActionButton(title: "Look at It") { NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: one.path)]) }
                .help("Show it in Finder").accessibilityLabel("Look at It, \(one.words)")
        }
    }

    private func card<Buttons: View>(_ title: String, _ rows: [(title: String, words: String)], @ViewBuilder buttons: @escaping (Int) -> Buttons) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            GroupTitle(title: title)
            InsetGroupCard {
                ForEach(rows.indices, id: \.self) { (index: Int) in
                    if index > 0 { RowLine().padding(.leading, 56) }
                    UnknownRow(title: rows[index].title, words: rows[index].words) { buttons(index) }
                }
            }
        }
    }
}

/// The words under "Setup". The time of the other cards follows them.
struct UpdatesHead: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore

    var body: some View { Text("\(UpdateRows(store, things).headline). \(store.onlyLooks ? "Disks" : "Plan and disks")").monospacedDigit().lineLimit(1) }
}

private extension UpdateRows {
    @MainActor init(_ store: HostStore, _ things: ThingsStore) { self.init(home: things.home, told: things.told, doctor: store.doctor, now: store.now) }
}

/// A line for old or missing answers, a card for the rest.
private struct UpdatesNotice: View {
    let notice: UpdateRows.Notice
    let press: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        switch notice.kind {
        case .old, .trouble:
            let isOld = notice.kind == .old
            NoticeLine(tone: isOld ? .muted : .warn, symbol: isOld ? "clock" : "exclamationmark.triangle", lead: notice.lead, text: notice.text, button: notice.press.rawValue, action: press)
        case .ask, .looks, .nothing:
            let isDone = notice.kind == .nothing
            InsetGroupCard {
                HStack(spacing: 12) {
                    Image(systemName: isDone ? "checkmark.circle" : "clock").font(.system(size: 16, weight: .medium)).foregroundStyle(isDone ? t.okInk : t.ink2)
                        .frame(width: 34, height: 34)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(isDone ? t.okSoft : t.subtleBG))
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(notice.lead).font(.system(size: 14.5)).foregroundStyle(t.ink1)
                        Text(notice.text).font(.system(size: 12)).foregroundStyle(t.ink3)
                    }
                    Spacer(minLength: 0)
                    SecondaryActionButton(title: notice.press.rawValue, primary: notice.kind == .ask, action: press)
                }
                .padding(12)
            }
        }
    }
}

/// One of the three groups.
private struct UpdatesColumn: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    let column: UpdateRows.Column
    let isOld: Bool
    let showCommands: (() -> Void)?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 0) {
            Text(column.group.title).font(.system(size: 13)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
            Text(column.group.words).font(.system(size: 12)).foregroundStyle(t.ink3).padding(.top, 2).padding(.bottom, 6)
            ForEach(column.rows) { (row: UpdateRows.Row) in
                let key = "\(column.group.rawValue) \(row.id)" // "Homebrew tools" can stand in two groups
                UpdateRowView(row: row, isOld: isOld, isOpen: things.openedUpdates.contains(key)) {
                    things.openedUpdates.formSymmetricDifference([key])
                } copy: {
                    store.copyCommand(row.copied, says: "Copied \(row.names.count) names.")
                }
            }
            if column.rows.isEmpty { line(t) { Text(column.emptyWord).font(.system(size: 12.5)).foregroundStyle(t.ink3) } }
            Spacer(minLength: 0)
            if let showCommands {
                line(t) {
                    Spacer(minLength: 0)
                    SecondaryActionButton(title: "Update These...", primary: true, action: showCommands)
                }
            }
        }
        .padding(.horizontal, 12).padding(.top, 12).padding(.bottom, 4)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(t.surfaceBG))
    }

    private func line<Content: View>(_ t: MHTheme, @ViewBuilder content: () -> Content) -> some View {
        HStack(spacing: 10, content: content)
            .frame(maxWidth: .infinity, minHeight: 46, alignment: .leading)
            .overlay(alignment: .top) { Rectangle().fill(t.hairline).frame(height: 1) }
    }
}

/// One update, or many behind one row that opens in place.
private struct UpdateRowView: View {
    let row: UpdateRows.Row
    let isOld, isOpen: Bool
    let toggle, copy: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 0) {
            if row.names.isEmpty {
                line(t).help("\(row.title), \(row.words)").accessibilityElement(children: .combine)
            } else {
                Button(action: toggle) {
                    // In the edge of the card, so the signs of all rows keep one line.
                    line(t).overlay(alignment: .leading) {
                        Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3)
                            .rotationEffect(.degrees(isOpen ? 90 : 0)).frame(width: 10).offset(x: -11).accessibilityHidden(true)
                    }
                }
                .buttonStyle(.plain)
                .help(isOpen ? "Close the list" : "Show the names")
                .accessibilityLabel("\(row.title), \(row.words)").accessibilityValue(isOpen ? "Open" : "Closed")
                if isOpen { names(t) }
            }
        }
        .overlay(alignment: .top) { Rectangle().fill(t.hairline).frame(height: 1) }
    }

    private func line(_ t: MHTheme) -> some View {
        HStack(spacing: 10) {
            sign(t).opacity(isOld ? 0.5 : 1)
            VStack(alignment: .leading, spacing: 0) {
                Text(row.title).font(.system(size: 12.5)).foregroundStyle(isOld ? t.ink3 : t.ink1)
                Text(row.words).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3)
            }
            .lineLimit(1)
            Spacer(minLength: 0)
        }
        .frame(minHeight: 46)
        .contentShape(Rectangle())
    }

    private func names(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            ForEach(row.listed, id: \.self) { (name: String) in
                Text(name).font(.system(size: 12)).foregroundStyle(isOld ? t.ink3 : t.ink2).lineLimit(1).truncationMode(.middle).help(name)
            }
            if let more = row.more {
                Text(more).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3).padding(.top, 4)
                SecondaryActionButton(title: "Copy All Names", symbol: "doc.on.doc", action: copy)
                    .padding(.top, 3).accessibilityLabel("Copy all \(row.names.count) names of \(row.title)")
            }
        }
        .padding(.leading, 36).padding(.bottom, 8)
    }

    private func sign(_ t: MHTheme) -> some View {
        SignTile(sign: Signs.catalog.sign(of: row.package), size: 26) { letter }
    }

    /// A letter stands for what has no picture.
    private var letter: some View {
        WhiteTile(size: 26) {
            switch row.sign {
            case .letter(let letter): Text(letter).font(.system(size: 13, weight: .semibold))
            case .tools: Image(systemName: "mug.fill").font(.system(size: 12))
            case .macOS: Image(systemName: "apple.logo").font(.system(size: 14))
            }
        }
    }
}

/// Something that nobody knows well: the dashed sign, a name, words, and its buttons.
private struct UnknownRow<Buttons: View>: View {
    let title, words: String
    @ViewBuilder let buttons: () -> Buttons
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 10) {
            RoundedRectangle(cornerRadius: 7, style: .continuous).stroke(t.ink4, style: StrokeStyle(lineWidth: 1.3, dash: [4, 3]))
                .frame(width: 24, height: 24)
                .overlay { Image(systemName: "questionmark").font(.system(size: 12, weight: .medium)).foregroundStyle(t.ink3) }
                .frame(width: 46, height: 36)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                Text(words).font(.system(size: 11.5)).foregroundStyle(t.ink3).textSelection(.enabled)
            }
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityElement(children: .combine)
            Spacer(minLength: 0)
            buttons()
        }
        .padding(.horizontal, 12).padding(.vertical, 5)
        .frame(minHeight: 47)
    }
}

/// The commands for Terminal. Mini Host does not run them.
private struct UpdateCommandsSheet: View {
    @ObservedObject var store: HostStore
    let page: UpdateRows
    let close: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 14) {
            Text("Update These").font(.system(size: 16, weight: .bold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
            Text("Mini Host does not run this. Copy it into Terminal. Homebrew may also update what these need.")
                .font(.system(size: 12)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
            // Many names make a long command. It scrolls, so the button stays on screen.
            if page.commands.joined().count > 600 { ScrollView { commands }.frame(height: 300) } else { commands }
            if page.leftOut > 0 {
                Text("\(page.leftOut) left out: the name is too long or unusual for a command.").font(.system(size: 12)).foregroundStyle(t.warnInk)
            }
            SecondaryActionButton(title: "Close", key: .cancelAction, action: close).frame(maxWidth: .infinity, alignment: .trailing)
        }
        .padding(20)
        .frame(width: 520)
        .background(t.windowBG)
    }

    private var commands: some View {
        VStack(spacing: 8) { ForEach(page.commands, id: \.self) { (command: String) in CommandRow(store: store, command: command) } }
    }
}
