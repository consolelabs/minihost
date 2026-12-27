import MiniHostCore
import SwiftUI

/// Above the Routes list while another node is picked.
struct SeenFromMiniNote: View {
    let store: HostStore, other: FleetNode

    var body: some View {
        NoticeLine(tone: .muted, symbol: "macmini", lead: "This is what the Mini sees.", text: "\(other.name) sends no map of its own.", button: "Show the Mini") { store.pickNode(JobNode.mini.id) }
            .padding(.horizontal, 20)
    }
}

struct RoutesView: View {
    @ObservedObject var store: HostStore
    @State private var opened: [String: Bool] = [:]
    @State private var showAll: Set<String> = []
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        let all = TopologyRoutes.build(store.topology)
        let groups = TopologyRoutes.matching(store.search, in: all)
        let isSearch = !store.search.trimmingCharacters(in: .whitespaces).isEmpty
        let open = groups.filter { isSearch || (opened[$0.id] ?? $0.opensByDefault) }
        let selected = all.flatMap(\.routes).first { $0.id == store.selectedRouteID }
        TableAndPane(picked: selected) {
            SnapshotScroll {
                VStack(alignment: .leading, spacing: 16) {
                    PageLineView(store: store)
                    if let unread = TopologyRoutes.unread(store.topology) { NoticeLine(tone: .warn, symbol: "exclamationmark.triangle", lead: unread, text: "") }
                    ForEach(open) { openGroup($0, picked: selected?.id, isSearch: isSearch, t: t) }
                    closedGroups(groups.filter { group in !open.contains { $0.id == group.id } }, t: t)
                    switch TopologyRoutes.note(store.topology, search: store.search) {
                    case .noMatch:
                        InsetGroupCard {
                            EmptyNote(symbol: "magnifyingglass", title: "No address matches \(store.search)", text: "All addresses are still here.") {
                                SecondaryActionButton(title: "Clear search") { store.search = "" }
                            }
                        }
                    case .noRoutes:
                        InsetGroupCard {
                            EmptyNote(symbol: "powerplug", title: TopologyRoutes.emptyTitle, text: store.onlyLooks ? OnlyLooks.noAddresses : "This Mac has no public or tailnet addresses set up. Jobs still run.") {
                                if !store.onlyLooks { SecondaryActionButton(title: "Open Setup") { store.selectedSection = .setup } }
                            }
                        }
                    case nil: EmptyView()
                    }
                }
                .padding(.bottom, 20)
            }
            .arrowKeyList { direction in
                guard let step = direction.step else { return }
                store.selectedRouteID = ArrowKeys.next(in: open.flatMap { shown($0, isSearch) }.map(\.id), from: selected?.id, by: step)
            }
        } pane: { route in
            pane(route, t: t)
        }
    }

    private func shown(_ group: TopologyRouteGroup, _ isSearch: Bool) -> [TopologyRoute] {
        isSearch || showAll.contains(group.id) ? group.routes : Array(group.routes.prefix(group.limit))
    }

    private func count(_ group: TopologyRouteGroup) -> String { "\(group.routes.count) \(group.routes.count == 1 ? "address" : "addresses")" }

    private func openGroup(_ group: TopologyRouteGroup, picked: String?, isSearch: Bool, t: MHTheme) -> some View {
        let rows = shown(group, isSearch)
        return VStack(alignment: .leading, spacing: 6) {
            Button { opened[group.id] = false } label: { GroupTitle(title: group.title, detail: count(group)).contentShape(Rectangle()) }
                .buttonStyle(.plain).help("Close this group").accessibilityValue("Open")
            InsetGroupCard {
                ForEach(Array(rows.enumerated()), id: \.element.id) { index, route in
                    if index > 0 { RowLine() }
                    routeRow(route, selected: route.id == picked, t: t)
                }
                if rows.count < group.routes.count {
                    RowLine()
                    ShowMoreRow(title: "Show \(group.routes.count - rows.count) more") { showAll.insert(group.id) }
                }
            }
        }
    }

    @ViewBuilder
    private func closedGroups(_ groups: [TopologyRouteGroup], t: MHTheme) -> some View {
        if !groups.isEmpty {
            InsetGroupCard {
                ForEach(Array(groups.enumerated()), id: \.element.id) { index, group in
                    if index > 0 { RowLine() }
                    Button { opened[group.id] = true } label: {
                        ListRow {
                            Text(group.title).foregroundStyle(t.ink1)
                            Spacer(minLength: 0)
                            if group.downCount > 0 { StatusPill(text: "\(group.downCount) down", tone: .err) }
                            Text(count(group)).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3)
                            Image(systemName: "chevron.right").font(.system(size: 10, weight: .medium)).foregroundStyle(t.ink4).accessibilityHidden(true)
                        }
                    }
                    .buttonStyle(.plain).accessibilityValue("Closed")
                }
            }
        }
    }

    private func routeRow(_ route: TopologyRoute, selected: Bool, t: MHTheme) -> some View {
        let pick = { store.selectedRouteID = DetailPane.pick(route.id, picked: store.selectedRouteID) }
        return ListRow(isPicked: selected) {
            Text(route.address).truncationMode(.middle).foregroundStyle(t.ink1).frame(maxWidth: .infinity, alignment: .leading)
            Text(route.service).font(.system(size: 12)).foregroundStyle(t.ink3).frame(width: 150, alignment: .leading)
            StatusPill(text: route.state.rawValue, tone: tone(route)).frame(width: 60, alignment: .leading)
        }
        .spokenButton("\(route.address) to \(route.service), \(route.state.rawValue)", isSelected: selected, press: pick)
        .arrowKeyRow(isSelected: selected, radius: 8, select: pick)
    }

    private func tone(_ route: TopologyRoute) -> PillTone { route.state == .up ? .ok : (route.state == .down ? .err : .muted) }

    private func pane(_ route: TopologyRoute, t: MHTheme) -> some View {
        let addresses = route.tunnelAddresses.count > 4 ? Array(route.tunnelAddresses.prefix(3)) : route.tunnelAddresses
        return PaneCard(title: route.service, detail: route.kind, state: route.state.rawValue, tone: tone(route)) {
            if route.state == .down {
                SayLine(text: "This route is down. \(route.impact)", tone: .err)
            } else {
                SayLine(text: "If this stops: \(route.impact)")
            }
            HStack(spacing: 7) {
                SecondaryActionButton(title: "Open Network", isWide: true) { store.selectedSection = .network }
                SecondaryActionButton(title: route.state == .down ? "Open job" : "Open Jobs", primary: route.state == .down, isWide: true) {
                    let rows = store.status?.groups.flatMap(\.rows) ?? []
                    if let row = rows.first(where: { $0.name == route.jobLabel }) { store.selectedJobID = row.id }
                    store.selectedSection = .jobs
                }
            }
            FactRows(rows: [("Job", route.jobTitle), route.restarts.map { ("Restarts", String($0)) } ?? ("Address", route.address)])
            if !addresses.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    Text("Addresses on this tunnel").font(.system(size: 11.5, weight: .semibold)).foregroundStyle(t.ink2)
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(addresses + (addresses.count < route.tunnelAddresses.count ? ["\(route.tunnelAddresses.count - addresses.count) more in the list"] : []), id: \.self) { address in
                            Text(address).font(.system(size: 12)).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true)
                                .padding(.vertical, 6.5).frame(maxWidth: .infinity, alignment: .leading)
                                .overlay(alignment: .top) { Rectangle().fill(t.hairline).frame(height: 1) }
                        }
                    }
                }
            }
        }
    }
}

struct EmptyNote<Action: View>: View {
    let symbol, title, text: String
    var tone: PillTone = .muted
    @ViewBuilder let action: () -> Action
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), colors = t.colors(tone)
        VStack(spacing: 4) {
            Image(systemName: symbol).font(.system(size: 15)).foregroundStyle(colors.ink).accessibilityHidden(true)
                .frame(width: 34, height: 34)
                .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(colors.soft))
                .padding(.bottom, 6)
            Text(title).font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink1)
            Text(text).font(.system(size: 12)).foregroundStyle(t.ink3).multilineTextAlignment(.center)
            action().padding(.top, 8)
        }
        .padding(.horizontal, 24).padding(.vertical, 34)
        .frame(maxWidth: .infinity)
    }
}
