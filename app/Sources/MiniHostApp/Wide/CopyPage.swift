import AppKit
import MiniHostCore
import SwiftUI
import UniformTypeIdentifiers

/// Which of the two pages is open.
enum CopyPlace: Equatable { case make, look }

/// "Set up another Mac" and the page of the new Mac. It reads only when one of them is open.
@MainActor
final class CopyStore: ObservableObject {
    static let shared = CopyStore()

    @Published private(set) var place: CopyPlace?
    @Published private(set) var made = CopyMakePage.Read()
    @Published private(set) var looked: CopyLookPage.Read?
    private let client: MinihostCLIClient

    /// Looks for a program or an app, and starts nothing.
    let isThere: (String) -> Bool

    init(client: MinihostCLIClient = MinihostCLIClient(), isThere: @escaping (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }) {
        (self.client, self.isThere) = (client, isThere)
        hasVirtualMac = ["/opt/homebrew/bin/lume", "/usr/local/bin/lume", NSHomeDirectory() + "/.local/bin/lume"].contains(where: isThere)
    }

    /// For a picture: what was read, and nothing is read again.
    func draw(_ place: CopyPlace, _ made: CopyMakePage.Read, _ looked: CopyLookPage.Read) { (self.place, self.made, self.looked) = (place, made, looked) }

    /// For Home: "Set up another Mac like this".
    func openMake() {
        place = .make
        if made.made == nil { readMake() }
    }

    /// Back from the file goes to the page it was opened from.
    func back() { place = place == .look && made.made != nil ? .make : nil }
    func close() { if place != nil { place = nil } }
    func toggle(_ part: CopyPart) { made.toggle(part) }

    func readMake() { make(to: nil) }
    /// Read Again in the head of the page.
    func refresh(_ place: CopyPlace) -> (isOff: Bool, run: () -> Void) {
        place == .make ? (made.isReading || made.isSaving, readMake) : (looked?.isReading == true, readLook)
    }

    /// The person says where. The CLI writes the file, and never over a file that is not from `copy make`.
    func save(as name: String) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = name
        panel.allowedContentTypes = Self.types
        guard panel.runModal() == .OK, let url = panel.url else { return }
        make(to: url.path)
    }

    private func make(to file: String?) {
        guard !made.isReading, !made.isSaving else { return }
        let c = client, asked = made.picked.isEmpty ? CopyPart.first : made.picked
        (made.isReading, made.isSaving) = (file == nil, file != nil)
        Task {
            let answer = await Blocking(priority: .userInitiated) { c.copyMake(parts: CopyPart.sorted(asked), to: file) }.value
            made.take(answer, asked: asked)
        }
    }

    /// "I have a file from another Mac".
    func pickFile() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = Self.types
        if panel.runModal() == .OK, let url = panel.url { open(url) }
    }

    func open(_ url: URL) {
        guard url.isFileURL, url.pathExtension == "minihost" else { return }
        (place, looked) = (.look, CopyLookPage.Read(file: url.path))
        NSApp.activate(ignoringOtherApps: true)
        readLook()
    }

    func readLook() {
        guard let file = looked?.file else { return }
        let c = client, read = CopyLookPage.Read(file: file)
        looked = read
        Task {
            let look = await Blocking(priority: .userInitiated) { c.copyLook(file) }.value
            guard looked == read else { return } // another file was opened, or it is read again
            looked?.take(look)
            guard case .success = look, let now = looked else { looked?.isComparing = false; return }
            let compared = await Blocking(priority: .userInitiated) { c.copyCompare(file) }.value
            if looked == now { looked?.take(compared: compared) }
        }
    }

    private static let types = [UTType(filenameExtension: "minihost") ?? .data]
    let hasVirtualMac: Bool
}

/// Both pages. CopyMakePage and CopyLookPage decide every word.
struct CopyPage: View {
    @ObservedObject var copy: CopyStore
    let place: CopyPlace
    /// No sidebar beside it, so the buttons of the window stand over its head.
    var isBare = false
    @State private var showsTry = false
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        let t = MHTheme(.light) // the pages about the home are drawn in light only
        Group {
            if place == .make { make(CopyMakePage(copy.made), t) } else if let read = copy.looked { look(CopyLookPage(read), t) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(t.windowBG)
        .environment(\.colorScheme, .light)
        .sheet(isPresented: $showsTry) { trySheet(t) }
    }

    private func page<Left: View, Right: View>(_ title: String, _ subtitle: String, isReading: Bool, again: @escaping () -> Void, _ t: MHTheme, @ViewBuilder left: @escaping () -> Left, @ViewBuilder right: @escaping () -> Right) -> some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Button { copy.back() } label: {
                    Image(systemName: "chevron.left").font(.system(size: 14, weight: .semibold)).foregroundStyle(t.ink2).frame(width: 22, height: 28).contentShape(Rectangle())
                }
                .buttonStyle(.plain).keyboardShortcut("[", modifiers: .command).accessibilityLabel("Back")
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.system(size: 20, weight: .bold)).tracking(-0.44).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                    Text(subtitle).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(1)
                }
                Spacer(minLength: 8)
                HeadButton(symbol: "arrow.clockwise", label: isReading ? "Reading" : "Read Again", isOff: isReading, action: again)
            }
            .padding(.leading, 16).padding(.trailing, 20)
            .frame(height: 65).padding(.top, isBare ? 28 : 0)
            SnapshotScroll {
                HStack(alignment: .top, spacing: 20) {
                    VStack(alignment: .leading, spacing: 14, content: left).frame(maxWidth: .infinity, alignment: .leading)
                    VStack(spacing: 0, content: right).frame(width: 293)
                }
                .pageEdges()
            }
        }
    }

    private func group<Rows: View>(_ title: String, _ detail: String = "", @ViewBuilder rows: @escaping () -> Rows) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: title, detail: detail)
            InsetGroupCard(content: rows)
        }
    }

    private func words(_ title: String, _ detail: String, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
            Text(detail).font(.system(size: 11.5)).foregroundStyle(t.ink3).help(detail)
        }
        .lineLimit(1)
    }

    private func line(_ t: MHTheme, from inset: CGFloat = 46) -> some View { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, inset) }

    /// The coloured tile in front of a part, as on the approved drawing.
    private func sign(_ title: String) -> some View {
        let (symbol, color): (String, UInt32) = switch title {
        case CopyPart.tools.title: ("arrow.down.to.line", 0xE88A24)
        case CopyPart.services.title: ("square.grid.2x2.fill", 0x2E9E77)
        case CopyPart.jobs.title: ("list.bullet", 0x1184FE)
        case CopyPart.macos.title: ("desktopcomputer", 0x5F6672)
        case CopyPart.names.title: ("wifi", 0x6A75EA)
        case CopyPart.web.title: ("globe", 0x4FA9C9)
        case CopyMakePage.never[0].name: ("lock.fill", 0x777C86)
        default: ("clock.arrow.circlepath", 0x0C9A66)
        }
        return SquircleIcon(symbol: symbol, colors: [MHTheme.hex(color), MHTheme.hex(color)], size: 24)
    }

    private func facts(_ lines: [HomePanel.Line], _ t: MHTheme) -> some View {
        PanelCard {
            ForEach(lines, id: \.name) { (line: HomePanel.Line) in
                if line.name != lines.first?.name { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, 12) }
                PanelFact(line: line).padding(.horizontal, 12).padding(.vertical, 9)
            }
        }
    }

    private func picture<Content: View>(_ t: MHTheme, @ViewBuilder _ content: () -> Content) -> some View {
        HStack(spacing: 16, content: content)
            .frame(maxWidth: .infinity).frame(height: 136)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(t.surfaceBG))
            .padding(.bottom, 14).accessibilityHidden(true)
    }

    private func headline(_ title: String, _ text: String, _ t: MHTheme) -> some View {
        VStack(spacing: 5) {
            Text(title).font(.system(size: 16, weight: .semibold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
            Text(text).font(.system(size: 12)).foregroundStyle(t.ink2)
        }
        .multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true).padding(.bottom, 14)
    }

    private func warning(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 12)).foregroundStyle(t.warnInk).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
    }

    // MARK: Set up another Mac

    private func make(_ page: CopyMakePage, _ t: MHTheme) -> some View {
        self.page(CopyMakePage.title, page.subtitle, isReading: copy.made.isReading || copy.made.isSaving, again: { copy.readMake() }, t) {
            group("Take along", page.count) {
                ForEach(page.rows) { (row: CopyMakePage.Row) in
                    if row.id != page.rows.first?.id { line(t, from: 77) }
                    choice(row, t).padding(.horizontal, 13).frame(maxWidth: .infinity, minHeight: 50, alignment: .leading)
                }
            }
            group("Never in the file") {
                ForEach(CopyMakePage.never, id: \.name) { (one: HomePanel.Line) in
                    if one.name != CopyMakePage.never.first?.name { line(t, from: 77) }
                    HStack(spacing: 11) {
                        Image(systemName: "lock.fill").font(.system(size: 12)).foregroundStyle(t.ink3).frame(width: 18).accessibilityHidden(true)
                        sign(one.name)
                        words(one.name, one.value, t)
                    }
                    .padding(.horizontal, 13).frame(height: 50)
                }
            }
        } right: {
            picture(t) {
                DeviceView(shape: DeviceShape(.mini), scale: 0.98)
                Image(systemName: "arrow.right").font(.system(size: 15, weight: .medium)).foregroundStyle(t.ink3)
                DeviceView(shape: DeviceShape(.mini), scale: 0.98).opacity(0.55)
            }
            headline(page.fileName, CopyMakePage.fileWords, t)
            facts(page.facts, t)
            VStack(spacing: 7) {
                if let error = page.error { warning(error, t) }
                if let file = page.savedTo { Text("Saved to \((file as NSString).abbreviatingWithTildeInPath)").font(.system(size: 12)).foregroundStyle(t.ink2).textSelection(.enabled) }
                SecondaryActionButton(title: copy.made.isSaving ? "Saving..." : "Save the File...", primary: true, disabled: !page.canSave, isWide: true) { copy.save(as: page.fileName) }
                SecondaryActionButton(title: "Try It in a Virtual Mac First", disabled: !copy.hasVirtualMac, isWide: true) { showsTry = true }
                if !copy.hasVirtualMac { Text(CopyMakePage.tryNeeds).font(.system(size: 11.5)).foregroundStyle(t.ink3) }
                Button(CopyLookPage.entry) { copy.pickFile() }.buttonStyle(.plain).font(.system(size: 12)).foregroundStyle(t.accentInk).padding(.top, 5)
            }
            .multilineTextAlignment(.center).padding(.top, 14)
        }
    }

    /// The box of macOS cannot be drawn off screen, so a picture has one of its own.
    @ViewBuilder
    private func choice(_ row: CopyMakePage.Row, _ t: MHTheme) -> some View {
        let label = HStack(spacing: 11) { sign(row.part.title); words(row.part.title, row.words, t) }.padding(.leading, 5)
        if isSnapshot {
            HStack(spacing: 6) {
                Image(systemName: row.isOn ? "checkmark.square.fill" : "square").font(.system(size: 15)).foregroundStyle(row.isOn ? t.accentFill : t.ink3)
                label
            }
        } else {
            Toggle(isOn: Binding<Bool>(get: { row.isOn }, set: { (_: Bool) in copy.toggle(row.part) })) { label }.toggleStyle(.checkbox)
        }
    }

    private func command(_ text: String, _ t: MHTheme) -> some View {
        HStack(spacing: 8) {
            Text(text).font(.system(size: 11, design: .monospaced)).foregroundStyle(t.ink2).lineLimit(2).textSelection(.enabled)
            Spacer(minLength: 0)
            SecondaryActionButton(title: "Copy") {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(text, forType: .string)
            }
            .fixedSize()
        }
    }

    private func trySheet(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Try It in a Virtual Mac First").font(.system(size: 16, weight: .bold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
            Text(CopyMakePage.trySteps).font(.system(size: 12)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
            command(CopyMakePage.tryCommand, t)
            HStack { Spacer(minLength: 0); SecondaryActionButton(title: "Done", primary: true, key: .defaultAction) { showsTry = false } }
        }
        .padding(20).frame(width: 460).background(t.windowBG)
    }

    // MARK: The new Mac

    private func look(_ page: CopyLookPage, _ t: MHTheme) -> some View {
        self.page(page.title, page.subtitle, isReading: copy.looked?.isReading == true, again: { copy.readLook() }, t) {
            VStack(alignment: .leading, spacing: 2) {
                Text(CopyLookPage.closed).font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink1)
                Text(CopyLookPage.closedWords).font(.system(size: 12)).foregroundStyle(t.ink2)
            }
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 13).padding(.vertical, 11).frame(maxWidth: .infinity, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(t.accentSoft))
            if let error = page.error { warning(error, t).padding(.leading, 12) }
            if let cover = page.cover { Text(cover).font(.system(size: 12.5)).foregroundStyle(t.ink3).frame(maxWidth: .infinity).padding(.vertical, 60) }
            if !page.rows.isEmpty {
                group(page.head) {
                    ForEach(page.rows) { (row: CopyLookPage.Row) in
                        if row.id != page.rows.first?.id { line(t) }
                        step(row, t)
                    }
                }
            }
            if !page.waits.isEmpty {
                group("Wait for their files", "\(page.waits.count)") {
                    ForEach(page.waits, id: \.job) { (one: CLICopyLook.Waits) in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(one.job).font(.system(size: 13)).foregroundStyle(t.ink1)
                            ForEach(one.files, id: \.self) { (file: String) in Text(file).font(.system(size: 11.5)).foregroundStyle(t.ink3) }
                        }
                        .textSelection(.enabled).padding(.horizontal, 13).padding(.vertical, 9)
                    }
                }
            }
            if !page.byHand.isEmpty {
                group("You do these by hand", "\(page.byHand.count)") {
                    Text(page.byHand.joined(separator: ", ")).font(.system(size: 12)).foregroundStyle(t.ink2).textSelection(.enabled).padding(.horizontal, 13).padding(.vertical, 9)
                }
            }
        } right: {
            picture(t) { DeviceView(shape: DeviceShape(.mini), scale: 1.5) }
            if !page.rows.isEmpty {
                headline(page.summary, CopyLookPage.compareWords, t)
                if let none = page.noFacts { Text(none).font(.system(size: 12)).foregroundStyle(t.ink3) } else { facts(page.facts, t) }
            }
        }
    }

    private func step(_ row: CopyLookPage.Row, _ t: MHTheme) -> some View {
        // An app that is not here yet has no button: then its command stands there.
        let app = row.app.flatMap { copy.isThere("/Applications/\($0).app") ? $0 : nil }
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 11) {
                ZStack {
                    Circle().fill(row.mark == .ok ? t.okDot : t.softBG)
                    if row.mark == .ok { Image(systemName: "checkmark").font(.system(size: 10, weight: .bold)).foregroundStyle(Color.white) }
                    else { Text("\(row.id)").font(.system(size: 11.5, weight: .semibold)).monospacedDigit().foregroundStyle(t.ink2) }
                }
                .frame(width: 22, height: 22).accessibilityHidden(true)
                words(row.title, row.words, t)
                Spacer(minLength: 8)
                if row.mark == .needsYou || row.mark == .failed {
                    Text(row.state).font(.system(size: 11.5)).foregroundStyle(row.mark == .failed ? t.errInk : t.warnInk)
                        .padding(.horizontal, 8).padding(.vertical, 2).background(Capsule().fill(row.mark == .failed ? t.errSoft : t.warnSoft))
                } else {
                    Text(row.state).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                }
                if let app { SecondaryActionButton(title: "Open \(app)") { NSWorkspace.shared.open(URL(fileURLWithPath: "/Applications/\(app).app")) }.fixedSize() }
            }
            .accessibilityElement(children: app == nil ? .combine : .contain)
            .frame(height: 50)
            if let text = row.command, app == nil { command(text, t).padding(.leading, 33).padding(.bottom, 10).padding(.top, -6) }
        }
        .padding(.horizontal, 13)
    }
}
