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
    /// What the map can show, when it can show more than one thing.
    var modes: (all: [HomeMode], picked: HomeMode)?

    func body(content: Content) -> some View {
        VStack(spacing: 0) {
            // The list of the map is one step deeper, so it has the button Back and no tabs.
            if back == nil {
                TabBar(tabs: HostStore.NetworkTab.allCases.map { (tab: $0, title: title($0)) }, picked: tab, pick: { (next: HostStore.NetworkTab) in host.openNetwork(next) }) {
                    if let modes { ChoiceMenu(label: "What the map shows", all: modes.all.map { ($0, $0.rawValue) }, picked: modes.picked) { (mode: HomeMode) in things.homeLook.mode = mode } }
                }
            }
            content
        }
        .pageHead(AppSection.network.title, subtitle, back: back) {
            ReadHomeButton(store: host, things: things)
        }
    }

    private func title(_ tab: HostStore.NetworkTab) -> String {
        let count = tab == .map ? 0 : things.home.of(tab == .ports ? "port" : "site").count
        return count == 0 ? tab.rawValue : "\(tab.rawValue) \(count)"
    }
}
