import AppKit
import MiniHostCore
import SwiftUI

/// The menus beside the apple while the window is open. Edit and Window are the ones of macOS.
struct WindowMenus: Commands {
    let store: HostStore

    var body: some Commands {
        CommandGroup(replacing: .appInfo) { AppPageItem(store: store, page: .about, title: "About Mini Host") }
        CommandGroup(replacing: .appSettings) { AppPageItem(store: store, page: .settings, title: "Settings…").keyboardShortcut(",") }
        CommandGroup(replacing: .newItem) {}
        // The one of SwiftUI goes with the menu File when nothing is new.
        CommandGroup(replacing: .saveItem) { CloseItem(store: store).keyboardShortcut("w") }
        CommandGroup(replacing: .sidebar) {}
        CommandGroup(replacing: .toolbar) { PageItems(store: store, things: store.things) }
        CommandGroup(replacing: .help) {}
    }

    /// A sheet keeps the page under it, as it does for a click in the sidebar.
    @MainActor fileprivate static func act(_ change: () -> Void) {
        guard DockIcon.shared.window?.attachedSheet == nil else { return NSSound.beep() }
        change()
    }
}

// Views, because the marks and the pale items follow the store only in a view.

private struct AppPageItem: View {
    @ObservedObject var store: HostStore
    let page: FootPage, title: String
    var body: some View { Button(title) { WindowMenus.act { store.turn(to: .app(page)) } }.disabled(!store.canTurnPages) }
}

private struct CloseItem: View {
    @ObservedObject var store: HostStore
    var body: some View { Button("Close") { DockIcon.shared.window?.performClose(nil) }.disabled(store.hasOpenSheet) }
}

private struct PageItems: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var copy = CopyStore.shared
    @ObservedObject var agent = AgentStore.shared

    var body: some View {
        ForEach(AppSection.pages) { (section: AppSection) in
            // A toggle is how a menu gets its mark. A press on the open page keeps it.
            Toggle(section.title, isOn: Binding(get: { store.isOpen(section) }, set: { _ in WindowMenus.act { store.turn(to: .mac(section)) } }))
        }
        .disabled(!store.canTurnPages)
        Divider()
        let refresh = store.pageRefresh(copy, agent)
        Button("Refresh") { WindowMenus.act { store.pageRefresh(copy, agent)?.run() } }.keyboardShortcut("r").disabled(refresh == nil || refresh?.isOff == true || store.hasOpenSheet)
    }
}

extension HostStore {
    /// A page as the sidebar opens it.
    func turn(to page: SidebarPage) {
        // The two pages over Home, see `WideWindow`: a press on Home goes back to it.
        CopyStore.shared.close()
        AgentStore.shared.close()
        switch page {
        case .mac(let section): selectedSection = section
        case .app(let page): footPage = page
        }
    }

    func isOpen(_ section: AppSection) -> Bool { !isBeforeFirstLook && footPage == nil && selectedSection == section }
    var hasOpenSheet: Bool { applyFlow.isOpen || rollbackFlow.isOpen || cleanUp.isOpen || pendingJobRun != nil }
    /// Before the first look there are no pages.
    var canTurnPages: Bool { !isBeforeFirstLook && !hasOpenSheet }

    /// What Refresh in the head of the open page does. Nil for a page that has no such button.
    func pageRefresh(_ copy: CopyStore, _ agent: AgentStore) -> (isOff: Bool, run: () -> Void)? {
        if let place = copy.place { return copy.refresh(place) }
        if isBeforeFirstLook || footPage != nil { return nil }
        if agent.isOpen { return (agent.isReading, agent.readAgain) }
        if showsRoutes { return (isRefreshing, refreshAll) }
        switch selectedSection {
        case .home:
            if let devices = DevicesView.refresh(things) { return devices }
            return (isReadingHome, readHomeAgain)
        case .network: return (isReadingHome, readHomeAgain)
        case .machines, .reports: return nil
        case .overview, .jobs, .setup, .needsYou: return (isRefreshing, refreshAll)
        }
    }
}
