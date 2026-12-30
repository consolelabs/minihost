import MiniHostCore
import SwiftUI

/// The page Network: the map, the open ports of this Mac, and the ways in with every web address.
struct NetworkPage: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore

    var body: some View {
        if store.selectedSection == .home { HomeView(host: store, things: things) }
        else if store.showsRoutes, store.networkTab == .addresses {
            RoutesView(store: store)
                .pageHead(RoutesPageWords.title, RoutesPageWords.subtitle(store), back: { store.closeRoutes() }, search: $store.search) {
                    ReadHomeButton(store: store, things: things)
                    if store.selectedRouteID != nil { HeadButton(symbol: "sidebar.right", label: "Hide Details") { store.selectedRouteID = nil } }
                }
        } else { NetworkWide(store: store, things: things) }
    }
}

enum RoutesPageWords {
    static let title = "All web addresses"
    @MainActor static func subtitle(_ store: HostStore) -> String {
        let count = TopologyRoutes.build(store.topology).flatMap(\.routes).count
        return count == 0 ? "" : count == 1 ? "1 address of this Mac" : "\(count) addresses of this Mac"
    }
}

/// The head of the three tabs. It is one page, so they share the title, the tabs and the refresh.
struct NetworkHead: ViewModifier {
    @ObservedObject var host: HostStore
    @ObservedObject var things: ThingsStore
    let tab: HostStore.NetworkTab, subtitle: String
    var back: (() -> Void)?

    func body(content: Content) -> some View {
        content.pageHead(AppSection.network.title, subtitle, back: back) {
            Tabs(tabs: HostStore.NetworkTab.allCases.map { (tab: $0, title: title($0)) }, picked: tab, isInToolbar: true) { (next: HostStore.NetworkTab) in host.openNetwork(next) }
            ReadHomeButton(store: host, things: things)
        }
    }

    private func title(_ tab: HostStore.NetworkTab) -> String {
        let count = tab == .map ? 0 : things.home.of(tab == .ports ? "port" : "site").count
        return count == 0 ? tab.rawValue : "\(tab.rawValue) \(count)"
    }
}
