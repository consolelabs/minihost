import AppKit
import MiniHostCore
import SwiftUI

extension HostStore {
    /// Checks every folder and shows the list. Nothing is removed.
    func openCleanUp() {
        guard cleanUp.open(cleanUpWay) else { return }
        let stop = CommandStop(), c = cleaner(stop), way = cleanUp.way
        cleanStop = stop
        cleanTask = Task {
            let answer = await Blocking(priority: .userInitiated) { c.listClean(way) }.value
            guard cleanStop === stop else { return } // closed since
            cleanUp.listed(answer)
            readStorage() // the list knows more than the last measurement
        }
    }

    func confirmCleanUp() {
        guard let (id, only) = cleanUp.confirm() else { return }
        let stop = CommandStop(), c = cleaner(stop), way = cleanUp.way
        cleanStop = stop
        // The record has a line before and after each folder.
        let watch = Task {
            while !Task.isCancelled {
                cleanUp.goesOn(CLIClean.run(of: id, in: await Blocking(priority: .utility) { c.cleanRecord }.value))
                try? await Task.sleep(nanoseconds: 700_000_000)
            }
        }
        Task {
            let error = await Blocking(priority: .userInitiated) { c.clean(id, way, only: only) }.value
            watch.cancel()
            await watch.value
            cleanUp.ended(CLIClean.run(of: id, in: c.cleanRecord), error: error)
            if cleanUp.isQuitting { quitNow() }
            readStorage()
            refreshStatusOnly(queued: true)
        }
    }

    /// The command ends after the folder it is at.
    func stopCleanUp(quits: Bool = false) {
        cleanUp.stop(quits: quits)
        cleanStop?.pull()
    }

    /// False when the app has to wait for a folder on its way out. `quitNow` ends it then, at the latest after `quitLimit`.
    func mayQuit() -> Bool {
        guard cleanUp.phase == .working else { return true }
        // Not on the main thread, which waits in a loop of its own now.
        if !cleanUp.isQuitting { DispatchQueue.global().asyncAfter(deadline: .now() + quitLimit) { [cleanStop] in cleanStop?.kill() } }
        stopCleanUp(quits: true)
        return false
    }

    func closeCleanUp() {
        guard cleanUp.phase != .working else { return }
        if cleanUp.phase == .reading { cleanStop?.pull() }
        cleanStop = nil
        cleanUp.close()
    }
}

/// The sheet of Clean Up. CleanUpSheet decides every word.
struct CleanUpSheetView: View {
    @ObservedObject var store: HostStore
    /// The sheet is as high as its content, and never higher than this.
    var room: CGFloat = 720
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        let t = MHTheme(scheme), flow = store.cleanUp, sheet = CleanUpSheet(flow, now: store.now)
        UpTo(room: room) { VStack(alignment: .leading, spacing: 0) {
            Text(sheet.title).font(.system(size: 16, weight: .semibold)).tracking(-0.19).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader).padding(.horizontal, 12)
            Text(sheet.text).font(.system(size: 12.5)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 12).padding(.top, 4).padding(.bottom, 15)
            if flow.phase == .reading, !isSnapshot { ProgressView().controlSize(.small).padding(.horizontal, 12).padding(.bottom, 14) }
            if let progress = sheet.progress { self.progress(progress, sheet.progressText, t) }
            if let bar = sheet.bar { disk(bar, t) }
            // A long list scrolls, so the title and the buttons stay on screen.
            if isSnapshot { parts(sheet, t) } else {
                // 8 points of the space below the rows stand outside, so a row that is cut off does not touch the next card.
                ScrollView { parts(sheet, t).padding(.bottom, -8) }.coordinateSpace(.named(Self.rows)).scrollBounceBehavior(.basedOnSize).padding(.bottom, 8)
            }
            if flow.phase == .list, !sheet.button.isEmpty { wayRow(flow.way, t) }
            HStack(spacing: 8) { Spacer(); buttons(flow, sheet) }.padding(.top, 2)
        }
        .monospacedDigit().padding(.horizontal, 20).padding(.top, 20).padding(.bottom, 16).frame(width: 520) }
        .background(t.windowBG).overlay { if t.isDark, !isSnapshot { SheetEdge(color: t.hairline) } }
        .interactiveDismissDisabled(flow.phase == .working).background(QuitsWithSheet())
    }

    private static let rows = "rows"

    @ViewBuilder
    private func buttons(_ flow: CleanUpFlow, _ sheet: CleanUpSheet) -> some View {
        switch flow.phase {
        case .closed: EmptyView()
        case .reading: SecondaryActionButton(title: "Cancel", key: .cancelAction) { store.closeCleanUp() }
        case .failed:
            SecondaryActionButton(title: "Close", key: .cancelAction) { store.closeCleanUp() }
            SecondaryActionButton(title: "Check Again", primary: true) { store.openCleanUp() }
        case .list where sheet.button.isEmpty: SecondaryActionButton(title: "Close", primary: true, key: .cancelAction) { store.closeCleanUp() }
        case .list:
            SecondaryActionButton(title: "Cancel", key: .cancelAction) { store.closeCleanUp() }
            SecondaryActionButton(title: sheet.button, primary: true, disabled: flow.picked.isEmpty || !flow.isSeen) { store.confirmCleanUp() }
        case .working: SecondaryActionButton(title: "Stop", disabled: flow.isStopping) { store.stopCleanUp() }
        case .done:
            if sheet.opensTrash { SecondaryActionButton(title: "Open Trash") { NSWorkspace.shared.open(URL(fileURLWithPath: NSHomeDirectory() + "/.Trash")) } }
            SecondaryActionButton(title: "Done", primary: true, key: .defaultAction) { store.closeCleanUp() }
        }
    }

    private func parts(_ sheet: CleanUpSheet, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(sheet.parts) { (part: CleanUpSheet.Part) in
                if !part.title.isEmpty {
                    HStack { GroupTitle(title: part.title); Spacer(); Text(part.sum).font(.system(size: 12)).foregroundStyle(t.ink3).padding(.trailing, 12) }.padding(.bottom, 6)
                }
                // In the list the names stand under each other, with a box in front or not.
                let hasBoxes = sheet.button != ""
                InsetGroupCard {
                    ForEach(part.rows) { (row: CleanUpSheet.Row) in
                        if row.id != part.rows.first?.id { RowLine(leading: hasBoxes ? 76 : 50) }
                        CleanUpRow(row: row, hasBox: hasBoxes, logos: store.logos, isOpen: store.cleanUp.opened.contains(row.id), onToggle: { store.cleanUp.toggle(row.id) }, onOpen: { store.cleanUp.opened.formSymmetricDifference([row.id]) })
                            .onGeometryChange(for: Bool.self) { (space: GeometryProxy) in
                                let whole = CGRect(origin: .zero, size: space.size), seen = space.bounds(of: .named(Self.rows))?.intersection(whole)
                                return whole.height > 0 && seen?.height ?? 0 >= whole.height / 2
                            } action: { if $0, row.isPicked != nil { store.cleanUp.saw() } }
                    }
                }
                .padding(.bottom, 14)
                if !part.hint.isEmpty { Text(part.hint).font(.system(size: 12)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 12).padding(.bottom, 14) }
            }
        }
    }

    private func wayRow(_ way: CleanUpWay, _ t: MHTheme) -> some View {
        InsetGroupCard {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text(way.title).font(.system(size: 13)).foregroundStyle(t.ink1)
                    Text(way.text).font(.system(size: 12)).foregroundStyle(t.ink3)
                }
                Spacer(minLength: 8)
                Button { store.closeCleanUp(); store.wantsSettings = .general } label: { Text("Change\u{2026}").font(.system(size: 12.5)).foregroundStyle(t.accent) }.buttonStyle(.plain)
            }
            .padding(.horizontal, 12).padding(.vertical, 8)
        }
        .padding(.bottom, 14)
    }

    private func progress(_ part: Double, _ text: String, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GeometryReader { (space: GeometryProxy) in
                Capsule().fill(t.subtleBG).overlay(alignment: .leading) { Capsule().fill(t.accentFill).frame(width: space.size.width * part) }
            }
            .frame(height: 5).accessibilityHidden(true)
            Text(text).font(.system(size: 12)).foregroundStyle(t.ink3)
        }
        .padding(.horizontal, 12).padding(.bottom, 16)
    }

    private func disk(_ bar: CleanUpSheet.Bar, _ t: MHTheme) -> some View {
        let pieces: [(name: String, color: Color, bytes: Int64)] = [("Used", t.deviceBody, bar.used)] + (bar.freed > 0 ? [("Freed now", t.okDot, bar.freed)] : []) + [(bar.freed > 0 ? "Free before" : "Free", t.subtleBG, bar.free)]
        let all = Double(max(1, pieces.reduce(0) { $0 + $1.bytes }))
        return VStack(alignment: .leading, spacing: 7) {
            GeometryReader { (space: GeometryProxy) in
                HStack(spacing: 1.5) { ForEach(pieces, id: \.name) { piece in piece.color.frame(width: max(1, (space.size.width - 3) * Double(piece.bytes) / all)) } }
            }
            .frame(height: 14).clipShape(RoundedRectangle(cornerRadius: 5)).accessibilityHidden(true)
            HStack(spacing: 16) {
                ForEach(pieces, id: \.name) { piece in
                    HStack(spacing: 6) { RoundedRectangle(cornerRadius: 3).fill(piece.color).frame(width: 9, height: 9).accessibilityHidden(true); Text(piece.name) }
                }
                Spacer()
                Text(bar.full)
            }
            .font(.system(size: 12)).foregroundStyle(t.ink3)
        }
        .padding(.horizontal, 12).padding(.bottom, 16)
    }
}

/// Gives its content the height that it needs, up to `room`, whatever height it is offered. So a sheet grows with what is in it.
private struct UpTo: Layout {
    let room: CGFloat
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache _: inout ()) -> CGSize {
        let size = subviews[0].sizeThatFits(ProposedViewSize(width: proposal.width, height: nil))
        return CGSize(width: size.width, height: min(size.height, room))
    }

    func placeSubviews(in bounds: CGRect, proposal _: ProposedViewSize, subviews: Subviews, cache _: inout ()) {
        subviews[0].place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }
}

/// macOS 26 and later give a dark sheet no edge of its own. The window cuts off the outer half of the line.
private struct SheetEdge: View {
    let color: Color
    var body: some View { if #available(macOS 26, *) { ConcentricRectangle().stroke(color, lineWidth: 2).allowsHitTesting(false) } }
}

/// One thing of the sheet. It is as high as its words need, whatever room it is offered.
struct CleanUpRow: View {
    let row: CleanUpSheet.Row
    var hasBox = false
    let logos: SignCatalog
    var isOpen = false
    var onToggle: () -> Void = {}, onOpen: () -> Void = {}
    @Environment(\.colorScheme) private var scheme

    /// "Show the 3 folders of Xcode"
    var opens: String { "\(isOpen ? "Hide" : "Show") the \(row.paths.count) folders of \(row.by.first?.isNumber == false ? row.by : row.name)" }

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 10) {
                if hasBox { box(t) }
                StorageSign(sign: row.sign, logos: logos)
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 7) {
                        Text(row.name).font(.system(size: 13)).foregroundStyle(t.ink1)
                        if row.isPicked != nil, row.paths.count > 1 {
                            Button(action: onOpen) { Text("\(row.by) \u{203a}").contentShape(Rectangle()) }.buttonStyle(.plain).fixedSize().accessibilityLabel(opens)
                        } else { Text(row.by).lineLimit(1) }
                    }
                    if !row.text.isEmpty { Text(row.text) }
                }
                .font(.system(size: 12)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 8)
                if row.showsInFinder {
                    SecondaryActionButton(title: "Show in Finder") { NSWorkspace.shared.activateFileViewerSelecting(row.paths.map { URL(fileURLWithPath: $0) }) }
                } else if let mark = row.mark {
                    StatusPill(text: row.state, tone: mark == .removed ? .ok : mark == .removing ? .info : .muted).frame(width: 75, alignment: .leading)
                } else { Text(row.value).font(.system(size: 13)).foregroundStyle(t.ink1).fixedSize() }
            }
            if isOpen, row.isPicked != nil {
                ForEach(row.paths, id: \.self) { (path: String) in
                    Text((path as NSString).abbreviatingWithTildeInPath).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(1).truncationMode(.middle).padding(.leading, 64)
                }
            }
        }
        .padding(.horizontal, 12).padding(.vertical, row.text.isEmpty ? 6 : 8).fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private func box(_ t: MHTheme) -> some View {
        if let isPicked = row.isPicked {
            Button(action: onToggle) {
                RoundedRectangle(cornerRadius: 4.5, style: .continuous).fill(isPicked ? t.accentFill : t.windowBG).frame(width: 16, height: 16)
                    .overlay { if isPicked { Image(systemName: "checkmark").font(.system(size: 9, weight: .bold)).foregroundStyle(.white) } else { RoundedRectangle(cornerRadius: 4.5, style: .continuous).strokeBorder(t.ink4, lineWidth: 1.5) } }
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain).accessibilityLabel("Clean \(row.name), \(row.value)").accessibilityValue(isPicked ? "On" : "Off").accessibilityAddTraits(.isToggle)
        } else { Color.clear.frame(width: 16, height: 16) }
    }
}

/// A sheet keeps the app from quitting. This one does not: the app itself waits for the folder on its way out.
private struct QuitsWithSheet: NSViewRepresentable {
    final class Probe: NSView {
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            window?.preventsApplicationTerminationWhenModal = false
        }
    }

    func makeNSView(context _: Context) -> Probe { Probe() }
    func updateNSView(_: Probe, context _: Context) {}
}

/// How Clean Up removes, on Settings.
struct CleanUpRows: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        let t = MHTheme(scheme)
        ForEach(CleanUpWay.allCases) { (way: CleanUpWay) in
            let isOn = way == store.cleanUpWay, isOff = way == .trash && !isSnapshot && !CleanUpWay.hasTrash
            if way != .remove { Rectangle().fill(t.hairline).frame(height: 1).padding(.horizontal, 14) }
            SettingRow(title: way.title, text: isOff ? "It needs macOS 15 or later." : way.text) {
                Button { store.setCleanUpWay(way) } label: {
                    Circle().strokeBorder(isOn ? t.accentFill : t.ink4, lineWidth: isOn ? 5 : 1.5).background(Circle().fill(isOn ? .white : .clear).padding(3)).frame(width: 16, height: 16).contentShape(Rectangle())
                }
                .buttonStyle(.plain).disabled(isOff).accessibilityLabel(way.title).accessibilityValue(isOn ? "On" : "Off").accessibilityAddTraits(isOn ? [.isButton, .isSelected] : .isButton)
            }
            .opacity(isOff ? 0.45 : 1)
        }
    }
}
