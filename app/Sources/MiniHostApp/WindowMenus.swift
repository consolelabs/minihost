import AppKit
import MiniHostCore
import SwiftUI

/// The menus beside the apple while the window is open. Edit and Window are the ones of macOS.
struct WindowMenus: Commands {
    let store: HostStore

    var body: some Commands {
        CommandGroup(replacing: .appInfo) { Button("About Mini Host") { store.wantsSettings = .about } }
        CommandGroup(replacing: .appSettings) { Button("Settings\u{2026}") { store.wantsSettings = store.settingsPane }.keyboardShortcut(",") }
        CommandGroup(replacing: .newItem) {}
        // The one of SwiftUI goes with the menu File when nothing is new.
        CommandGroup(replacing: .saveItem) { CloseItem(store: store).keyboardShortcut("w") }
        CommandGroup(replacing: .sidebar) { SidebarItem() }
        CommandGroup(replacing: .toolbar) { PageItems(store: store, things: store.things) }
        CommandGroup(replacing: .help) { Button("Show Welcome Screen") { WindowMenus.act { store.showFirstAgain() } } }
    }

    /// A sheet keeps the page under it, as it does for a click in the sidebar.
    @MainActor fileprivate static func act(_ change: () -> Void) {
        guard DockIcon.shared.window?.attachedSheet == nil else { return NSSound.beep() }
        change()
    }
}

// Views, because the marks and the pale items follow the store only in a view.

private struct CloseItem: View {
    @ObservedObject var store: HostStore
    var body: some View { Button("Close") { (NSApp.keyWindow ?? DockIcon.shared.window)?.performClose(nil) }.disabled(store.hasOpenSheet) }
}

private struct SidebarItem: View {
    @ObservedObject var size = SidebarSize.shared
    var body: some View { Button(size.isSmall ? "Show Names in the Sidebar" : "Show Only Icons in the Sidebar") { size.turn() }.keyboardShortcut("s", modifiers: [.command, .control]) }
}

private struct PageItems: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var copy = CopyStore.shared

    var body: some View {
        ForEach(Array(AppSection.pages.enumerated()), id: \.element) { (at: Int, section: AppSection) in
            // A toggle is how a menu gets its mark. A press on the open page keeps it.
            Toggle(section.title, isOn: Binding(get: { store.isOpen(section) }, set: { _ in WindowMenus.act { store.showsFirstAgain = false; store.sidebarRow = .page(section) } }))
                .keyboardShortcut(KeyEquivalent(Character(String(at + 1))), modifiers: .command)
        }
        .disabled(!store.canTurnPages)
        Divider()
        let refresh = store.pageRefresh(copy)
        Button("Refresh") { WindowMenus.act { store.pageRefresh(copy)?.run() } }.keyboardShortcut("r").disabled(refresh == nil || refresh?.isOff == true || store.hasOpenSheet)
    }
}

extension HostStore {
    func isOpen(_ section: AppSection) -> Bool { !isBeforeFirstLook && !showsFirstAgain && sidebarRow == .page(section) }
    var hasOpenSheet: Bool { applyFlow.isOpen || rollbackFlow.isOpen || cleanUp.isOpen || pendingJobRun != nil || apps.adding != nil }
    /// Before the first look there are no pages.
    var canTurnPages: Bool { !isBeforeFirstLook && !hasOpenSheet }

    /// What Refresh in the head of the open page does. Nil for a page that has no such button.
    func pageRefresh(_ copied: CopyStore? = nil) -> (isOff: Bool, run: () -> Void)? {
        let copy = copied ?? .shared
        if let place = copy.place { return copy.refresh(place) }
        if isBeforeFirstLook { return nil }
        if showsRoutes { return (isRefreshing, refreshAll) }
        switch selectedSection {
        case .home, .network: return (isReadingHome, readHomeAgain)
        case .nearby: return (things.devices.isReading || isReadingHome, { [self] in things.readDevices(); readHomeAgain() })
        case .reports: return (things.home.tracks[.use]?.track.isReading == true, { [self] in things.window = .reports }) // each time it is set, it asks for `use`
        case .apps: return (apps.isReading, { [self] in apps.read(); apps.readAdded(); refreshAll() })
        case .machines: return (apps.isReading || isRefreshing, { [self] in apps.readAdded(); refreshAll() })
        case .overview, .jobs, .setup, .needsYou: return (isRefreshing, refreshAll)
        }
    }
}
