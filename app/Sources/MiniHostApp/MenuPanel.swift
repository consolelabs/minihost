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
            Rectangle().fill(t.hairline).frame(height: 0.5).padding(.top, 10).padding(.bottom, 9)
            HStack(spacing: 4) {
                SecondaryActionButton(title: "Open Mini Host", key: isSnapshot ? nil : KeyboardShortcut("o")) { open(store.selectedSection) }
                Spacer(minLength: 0)
                Button { store.wantsSettings = store.settingsPane; close() } label: {
                    Text("Settings\u{2026}").font(.system(size: 13)).foregroundStyle(t.ink2).padding(.horizontal, 8).frame(height: 24).contentShape(Rectangle())
                }
                .buttonStyle(.plain).keyboardShortcut(isSnapshot ? nil : KeyboardShortcut(","))
                more(t)
            }
        }
        .padding(12).frame(width: 330)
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

    /// The number of things to look at, or one line that says how it goes. When it was read stands there only while nothing else needs the room.
    private func head(_ t: MHTheme) -> some View {
        let sentence = store.menuSentence(things.home, told: things.told), showsNeeds = !store.panelOff.contains(.needsYou), count = showsNeeds ? store.attention.count : 0
        return Button { open(.overview) } label: {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(count == 0 ? (sentence.lamp == .look && showsNeeds ? "Something needs a look" : sentence.text) : count == 1 ? "1 thing needs you" : "\(count) things need you").font(.system(size: 13, weight: .bold)).foregroundStyle(t.ink1).lineLimit(2).fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 0)
                if count == 0, sentence.lamp != .fine, let note = sentence.note { Text(note).font(.system(size: 11)).foregroundStyle(t.ink3).lineLimit(1) }
            }
            .padding(.horizontal, 4).padding(.top, 2).padding(.bottom, 4).contentShape(Rectangle())
        }
        .buttonStyle(.plain).help(sentence.detail ?? "").accessibilityLabel([sentence.text, sentence.detail].compactMap { $0 }.joined(separator: ". "))
    }

    private func title(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 12, weight: .semibold)).foregroundStyle(t.ink2).padding(.horizontal, 4).padding(.top, 12).padding(.bottom, 4).accessibilityAddTraits(.isHeader)
    }

    @ViewBuilder
    private func needs(_ t: MHTheme) -> some View {
        let rows = store.attention.rows
        ForEach(Array(rows.prefix(Self.most).enumerated()), id: \.element.id) { (at: Int, row: AttentionRow) in
            if at > 0 { RowLine() }
            PanelRow { store.show(row); store.wantsWindow = true; close() } content: {
                Circle().fill(row.section == .jobs && row.story?.waits != true ? t.errDot : t.warnDot).frame(width: 7, height: 7)
                Text(row.menuTitle).foregroundStyle(t.ink1)
                Spacer(minLength: 6)
                Image(systemName: "chevron.right").font(.system(size: 10, weight: .semibold)).foregroundStyle(t.ink3)
            }
            .help(row.hint)
        }
        if rows.count > Self.most { others(rows.count - Self.most, t) }
        // Overview has no row for it, such as a certificate that ends soon. A line that is cut would hide what it is.
        let sentence = store.menuSentence(things.home, told: things.told)
        if store.attention.count == 0, sentence.lamp == .look {
            PanelRow { open(.overview) } content: {
                Circle().fill(t.warnDot).frame(width: 7, height: 7)
                Text(sentence.text).foregroundStyle(t.ink1).lineLimit(3).fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 6)
                Image(systemName: "chevron.right").font(.system(size: 10, weight: .semibold)).foregroundStyle(t.ink3)
            }
            .help(sentence.detail ?? "")
        }
    }

    @ViewBuilder
    private func others(_ count: Int, _ t: MHTheme) -> some View {
        RowLine()
        PanelRow { open(.overview) } content: { Text("\(count) more").foregroundStyle(t.accentInk); Spacer(minLength: 0) }
    }

    @ViewBuilder
    private func machines(_ t: MHTheme) -> some View {
        let all = store.machines.mine
        title("My machines", t)
        ForEach(Array(all.prefix(6).enumerated()), id: \.element.id) { (at: Int, machine: MyMachine) in
            if at > 0 { RowLine() }
            PanelRow { store.openMachine(machine.id); store.wantsWindow = true; close() } content: {
                DeviceView(machine.sign, fit: 26, 18).opacity(t.strength(machine.isPale ? 0.5 : 1)).frame(width: 26, height: 20).accessibilityHidden(true)
                Text(machine.name).foregroundStyle(t.ink1)
                Spacer(minLength: 6)
                if !machine.isPale, let cpu = machine.load?.cpuPct {
                    LevelBar(part: cpu / 100).frame(width: 56)
                    Text(AppWords.percent(cpu) ?? "").foregroundStyle(t.ink2).frame(width: 34, alignment: .trailing)
                } else {
                    Text(machine.word).font(.system(size: 12)).foregroundStyle(t.ink3)
                    Circle().fill(machine.tone.dot(t)).frame(width: 7, height: 7)
                }
            }
        }
        if all.count > 6 { others(all.count - 6, t) }
    }

    @ViewBuilder
    private func hardest(_ t: MHTheme) -> some View {
        let rows = store.appsPage.hardest
        if !rows.isEmpty {
            title("Working the hardest", t)
            ForEach(Array(rows.enumerated()), id: \.element.id) { (at: Int, row: AppRow) in
                if at > 0 { RowLine() }
                PanelRow { apps.look.picked = row.id; open(.apps) } content: {
                    AppSign(app: row.app, size: 20)
                    Text(row.name).foregroundStyle(t.ink1)
                    Spacer(minLength: 6)
                    Text(row.memory).foregroundStyle(t.ink2)
                }
                .help("\(row.cpu) of the processor")
            }
        }
    }

    /// With every window closed the app has no icon in the Dock, so this is the way to end it.
    @ViewBuilder
    private func more(_ t: MHTheme) -> some View {
        if isSnapshot { Image(systemName: "ellipsis").foregroundStyle(t.ink2).frame(width: 24, height: 24) } else {
            Menu {
                Button("Refresh") { store.refreshAll() }.disabled(store.isRefreshing)
                Button("About Mini Host") { store.wantsSettings = .about; close() }
                Divider()
                Button("Quit Mini Host") { NSApp.terminate(nil) }.keyboardShortcut("q")
            } label: { Image(systemName: "ellipsis") }
                .menuStyle(.borderlessButton).menuIndicator(.hidden).frame(width: 24, height: 24).accessibilityLabel("More")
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
            HStack(spacing: 11, content: content)
                .font(.system(size: 13)).monospacedDigit().lineLimit(1)
                .padding(.horizontal, 8).padding(.vertical, 4).frame(minHeight: 33)
                .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(isPointed ? MHTheme(scheme).subtleBG : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain).onHover { isPointed = $0 }.accessibilityElement(children: .combine).accessibilityAddTraits(.isButton)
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
        if name == "first" { return (AnyView(FirstWindow(look: {})), CGSize(width: 1060, height: 720)) }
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
        let t = MHTheme(scheme), shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        shape.fill(t.raisedBG).shadow(color: .black.opacity(0.22), radius: 15, y: 10).overlay(shape.strokeBorder(t.cardBorder, lineWidth: 0.5))
    }
}
#endif
