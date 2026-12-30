import AppKit
import MiniHostCore
import SwiftUI

/// The panel of the menu bar: what needs the person, the machines, and what works the hardest. A press on a row opens the window there.
struct MenuPanel: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var apps: AppsStore
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot
    @Environment(\.dismiss) private var dismiss

    private static let most = 5

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 0) {
            head(t)
            if !store.panelOff.contains(.needsYou) { needs(t) }
            if !store.panelOff.contains(.machines) { machines(t) }
            if !store.panelOff.contains(.hardest) { hardest(t) }
            Rectangle().fill(t.hairline).frame(height: 1).padding(.vertical, 6)
            HStack(spacing: 8) {
                SecondaryActionButton(title: "Open Mini Host", isWide: true, key: isSnapshot ? nil : KeyboardShortcut("o")) { open(store.selectedSection) }
                SecondaryActionButton(title: "Settings\u{2026}", isWide: true, key: isSnapshot ? nil : KeyboardShortcut(",")) { store.wantsSettings = store.settingsPane; close() }
                more(t)
            }
            .padding(.horizontal, 6).padding(.top, 2)
        }
        .padding(8).frame(width: 320)
        .environment(\.logos, store.logos)
        .onAppear { if !isSnapshot { store.panelOpens() } }
    }

    private func close() {
        dismiss()
        // The panel is a window of its own, and `dismiss` leaves it open on some versions of macOS.
        if !isSnapshot { NSApp.windows.first { $0.className.contains("MenuBarExtra") }?.close() }
    }

    private func open(_ section: AppSection) {
        if store.selectedSection != section { store.selectedSection = section }
        store.wantsWindow = true
        close()
    }

    /// One line that says how it goes.
    private func head(_ t: MHTheme) -> some View {
        let sentence = store.menuSentence(things.home, told: things.told)
        return Button { open(.overview) } label: {
            HStack(spacing: 8) {
                Circle().fill(sentence.lamp == .fine ? t.okDot : sentence.lamp == .look ? t.warnDot : t.ink4).frame(width: 8, height: 8)
                Text(sentence.text).font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink1)
                Spacer(minLength: 8)
                if let note = sentence.note { Text(note).font(.system(size: 11)).foregroundStyle(t.ink3) }
            }
            .lineLimit(1).padding(.horizontal, 8).frame(height: 30).contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityLabel([sentence.text, sentence.detail].compactMap { $0 }.joined(separator: ". "))
    }

    private func title(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 11, weight: .semibold)).foregroundStyle(t.ink3).padding(.leading, 8).padding(.top, 9).padding(.bottom, 2).accessibilityAddTraits(.isHeader)
    }

    @ViewBuilder
    private func needs(_ t: MHTheme) -> some View {
        let rows = store.attention.rows
        if !rows.isEmpty {
            title("Needs you", t)
            ForEach(rows.prefix(Self.most)) { (row: AttentionRow) in
                PanelRow { store.show(row); store.wantsWindow = true; close() } content: {
                    MenuSigns.tile(MenuSigns.sign(of: row, store), row.section, scheme)
                    VStack(alignment: .leading, spacing: 0) {
                        Text(row.menuTitle).foregroundStyle(t.ink1)
                        Text(row.hint).font(.system(size: 11)).foregroundStyle(t.ink3)
                    }
                    Spacer(minLength: 6)
                }
            }
            if rows.count > Self.most { PanelRow { open(.overview) } content: { Text("\(rows.count - Self.most) more").foregroundStyle(t.accentInk).padding(.leading, 26); Spacer(minLength: 0) } }
        }
    }

    @ViewBuilder
    private func machines(_ t: MHTheme) -> some View {
        let all = store.machines.mine
        title("My machines", t)
        ForEach(all.prefix(6)) { (machine: MyMachine) in
            PanelRow { store.openMachine(machine.id); store.wantsWindow = true; close() } content: {
                DeviceView(machine.sign, fit: 20, 15).opacity(t.strength(machine.isPale ? 0.5 : 1)).frame(width: 18, height: 16).accessibilityHidden(true)
                Text(machine.name).foregroundStyle(t.ink1)
                Spacer(minLength: 6)
                if let cpu = AppWords.percent(machine.load?.cpuPct) { Text(cpu).foregroundStyle(t.ink3).frame(width: 34, alignment: .trailing) }
                if let part = machine.load?.memoryPart { Text("\(Int(part * 100))% mem").foregroundStyle(t.ink3).frame(width: 62, alignment: .trailing) }
                if machine.load?.cpuPct == nil { Text(machine.word).foregroundStyle(t.ink3) }
                Circle().fill(machine.tone.dot(t)).frame(width: 7, height: 7)
            }
        }
        if all.count > 6 { PanelRow { open(.overview) } content: { Text("\(all.count - 6) more").foregroundStyle(t.accentInk).padding(.leading, 26); Spacer(minLength: 0) } }
    }

    @ViewBuilder
    private func hardest(_ t: MHTheme) -> some View {
        let rows = store.appsPage.hardest
        if !rows.isEmpty {
            title("Working the hardest", t)
            ForEach(rows) { (row: AppRow) in
                PanelRow { apps.look.picked = row.id; open(.apps) } content: {
                    AppSign(app: row.app, size: 18)
                    Text(row.name).foregroundStyle(t.ink1)
                    Spacer(minLength: 6)
                    LevelBar(part: (row.app.cpuPct ?? 0) / 100).frame(width: 60)
                    Text(row.cpu).foregroundStyle(t.ink3).frame(width: 36, alignment: .trailing)
                    Text(row.memory).foregroundStyle(t.ink3).frame(width: 54, alignment: .trailing)
                }
            }
        }
    }

    /// With every window closed the app has no icon in the Dock, so this is the way to end it.
    @ViewBuilder
    private func more(_ t: MHTheme) -> some View {
        if isSnapshot { Image(systemName: "ellipsis").foregroundStyle(t.ink2).frame(width: 30, height: 30).background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(t.subtleBG)) } else {
            Menu {
                Button("Refresh") { store.refreshAll() }.disabled(store.isRefreshing)
                Button("About Mini Host") { store.wantsAbout = true; close() }
                Divider()
                Button("Quit Mini Host") { NSApp.terminate(nil) }.keyboardShortcut("q")
            } label: { Image(systemName: "ellipsis") }
                .menuIndicator(.hidden).fixedSize().accessibilityLabel("More")
        }
    }
}

/// A row of the panel. It is lit under the pointer, as in a menu.
private struct PanelRow<Content: View>: View {
    let press: () -> Void
    @ViewBuilder let content: () -> Content
    @State private var isPointed = false
    @Environment(\.colorScheme) private var scheme

    init(_ press: @escaping () -> Void, @ViewBuilder content: @escaping () -> Content) { (self.press, self.content) = (press, content) }

    var body: some View {
        Button(action: press) {
            HStack(spacing: 8, content: content)
                .font(.system(size: 12.5)).monospacedDigit().lineLimit(1)
                .padding(.horizontal, 8).padding(.vertical, 3).frame(minHeight: 28)
                .background(RoundedRectangle(cornerRadius: 6, style: .continuous).fill(isPointed ? MHTheme(scheme).subtleBG : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain).onHover { isPointed = $0 }.accessibilityElement(children: .combine).accessibilityAddTraits(.isButton)
    }
}

/// The signs of the panel: the logo of a job in its colours, and a line drawing for a page.
@MainActor
enum MenuSigns {
    static let side: CGFloat = 18

    /// As on Overview. What has no sign gets the one of its page.
    static func sign(of row: AttentionRow, _ store: HostStore) -> SignCatalog.Sign? {
        switch row.section {
        case .jobs: return store.allNodes.rows.first { $0.id == row.id }.flatMap { store.logos.logo(of: .job($0)).sign }
        case .needsYou: return store.needsYou.items.first { $0.id == row.id }?.signName.flatMap { store.logos.logo(of: .title($0)).sign }
        default: return nil
        }
    }

    static func tile(_ sign: SignCatalog.Sign?, _ section: AppSection, _ scheme: ColorScheme) -> some View {
        SignTile(sign: sign, size: side, isFlat: true) { SquircleIcon(symbol: section.symbolName, colors: MHTheme(scheme).sectionGradient(section), size: side) }
    }
}

/// The icon in the menu bar. VoiceOver reads the sentence and its detail, which says if it is a guess or old.
struct WideMenuIcon: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject private var apps: AppsStore

    init(store: HostStore, things: ThingsStore) { (self.store, self.things, apps) = (store, things, store.apps) }

    var body: some View {
        let sentence = store.menuSentence(things.home, told: things.told)
        HStack(spacing: 3) {
            Image(nsImage: menuBarIconImage(hasFailedCheck: sentence.lamp == .look, isUnread: sentence.lamp == .quiet))
            if let text = text { Text(text) }
        }
        .onChange(of: store.shownNumber, initial: true) { DockIcon.shared.badge = store.shownNumber }
        .accessibilityLabel("Mini Host: " + [sentence.text, sentence.detail].compactMap { $0 }.joined(separator: ". "))
    }

    /// "4  31% 69%": the things to look at, the processor and the memory.
    private var text: String? {
        let load = store.showsLoad ? apps.report?.machine : nil
        let all = [store.shownNumber, [AppWords.percent(load?.cpuPct), load?.memoryPart.map { "\(Int($0 * 100))%" }].compactMap { $0 }.joined(separator: " ")].compactMap { $0 }.filter { !$0.isEmpty }
        return all.isEmpty ? nil : all.joined(separator: "  ")
    }
}

extension HostStore {
    /// The number in the menu bar and on the icon in the Dock.
    var shownNumber: String? { showsProblemCount && problemCount > 0 ? "\(problemCount)" : nil }

    func menuSentence(_ home: ThingsHome, told: ThingsTold) -> MenuSentence {
        let reading = Set<HostPart>(tracks.filter { $0.value.isReading }.map { $0.key })
        return MenuSentence.of(
            home: home, told: told, reads: reads, reading: reading, today: menuPresentation,
            needsYou: needsYou, network: networkSummary, nodes: allNodes, offlineSince: offlineSince, waiting: attention.waiting, working: attention.working, now: now
        )
    }
}

#if !SHIPPED
extension StateFixture {
    /// The first window and the panel, which are no page of the main window. Nil for every other state.
    @MainActor
    func firstOrMenu() throws -> (view: AnyView, size: CGSize)? {
        if name == "first" { return (AnyView(FirstWindow {}), CGSize(width: 1060, height: 720)) }
        guard isMenu else { return nil }
        let store = try store()
        let picture = MenuPanel(store: store, things: store.things, apps: store.apps)
            .background(PanelGround()).padding(30)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        return (AnyView(picture), CGSize(width: 400, height: 640))
    }
}

private struct PanelGround: View {
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        let t = MHTheme(scheme), shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        shape.fill(t.raisedBG).shadow(color: .black.opacity(0.22), radius: 15, y: 10).overlay(shape.strokeBorder(t.cardBorder, lineWidth: 0.5))
    }
}
#endif
