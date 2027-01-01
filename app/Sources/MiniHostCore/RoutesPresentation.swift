import Foundation

/// Unknown is for a state the app could not read. It never stands for "down".
public enum RouteState: String, Sendable, Equatable {
    case up = "Up", down = "Down", unknown = "Unknown"
}

extension CLITunnelInfo {
    /// Another word than these two is no answer.
    var seen: RouteState { state == "up" ? .up : state == "down" ? .down : .unknown }
    /// The count of drops stays until the job of the tunnel starts again, so only the time says if a drop is news.
    func isNewDrop(_ now: Date) -> Bool { JobRunFormatting.parseDate(lastRestart).map { abs(now.timeIntervalSince($0)) < 86400 } ?? false }
}

public struct TopologyRoute: Identifiable, Sendable, Equatable {
    public var id: String { "\(address)|\(service)" + (copy > 1 ? "#\(copy)" : "") }
    public let address, service, kind: String
    public let state: RouteState
    /// What stops when this route stops.
    public let impact: String
    public let jobTitle, jobLabel: String
    public let restarts: Int?
    /// Every address on the same tunnel. Empty for a route that is not a tunnel.
    public let tunnelAddresses: [String]
    /// Counts the rows with the same address and service, so each has its own `id`.
    var copy = 1
}

public struct TopologyRouteGroup: Identifiable, Sendable, Equatable {
    public var id: String { title }
    public let title: String
    public let routes: [TopologyRoute]
    public let opensByDefault: Bool
    /// Rows shown before "Show N more".
    public let limit: Int
    public let downCount: Int

    /// The addresses that are down come first, and the cut never hides one.
    public init(title: String, routes: [TopologyRoute], opensByDefault: Bool, limit: Int) {
        let down = routes.filter { $0.state == .down }
        (self.title, self.opensByDefault, downCount) = (title, opensByDefault, down.count)
        (self.routes, self.limit) = (down + routes.filter { $0.state != .down }, max(limit, down.count))
    }
}

public enum TopologyRoutes {
    /// The head of the list, which Network opens.
    public static let title = "All addresses", subtitle = "Addresses of this Mac, and what answers there", emptyTitle = "No addresses found"
    private static let tailnetOnly = "Tailnet only"

    /// Below the row that opens the list. It names the home and the VPN only when the list has such an address.
    static func rowText(_ topology: CLITopologyReport?) -> String {
        build(topology).contains { (group: TopologyRouteGroup) in group.title == tailnetOnly } ? "Also those that only the home or the VPN can use" : subtitle
    }

    /// What the list says when it has no row.
    public enum Note: Sendable { case noMatch, noRoutes }
    public static func note(_ topology: CLITopologyReport?, search: String) -> Note? {
        let all = build(topology)
        guard let topology, matching(search, in: all).isEmpty else { return nil }
        if !all.isEmpty { return .noMatch }
        return topology.network == nil ? nil : .noRoutes
    }

    /// The line above the list when a part of the answer is missing.
    public static func unread(_ topology: CLITopologyReport?) -> String? { topology != nil && topology?.network == nil ? "The public addresses were not read." : nil }

    /// The groups with only the routes whose address or service has these words.
    public static func matching(_ words: String, in groups: [TopologyRouteGroup]) -> [TopologyRouteGroup] {
        let query = words.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if query.isEmpty { return groups }
        return groups.compactMap { group in
            let routes = group.routes.filter { "\($0.address) \($0.service)".lowercased().contains(query) }
            return routes.isEmpty ? nil : TopologyRouteGroup(title: group.title, routes: routes, opensByDefault: true, limit: group.limit)
        }
    }

    /// A group with more rows than this is cut.
    static let longGroup = 9

    /// The route works when the hub answers and the tunnel job runs. What Tailscale says about the peer does not count.
    private static func tunnelState(_ topology: CLITopologyReport, hubHealthy: Bool) -> RouteState {
        guard hubHealthy else { return .down }
        let job = topology.systems.flatMap(\.jobs).first { HostNames.current.isJob($0.label, "so.console.runnerpool.tunnel") }
        switch job?.state {
        case "running": return .up
        case nil, "unknown": return .unknown
        default: return .down
        }
    }

    public static func build(_ topology: CLITopologyReport?) -> [TopologyRouteGroup] {
        guard let topology else { return [] }
        let node = topology.machines.first { $0.roles.contains("runnerpool-node") }
        let isHub = { (svc: CLIService) in node != nil && svc.name == "runnerpool-hub" }

        let tunnels = (topology.network?.tunnels ?? []).flatMap { tunnel in
            let addresses = (tunnel.routes ?? []).map { $0.tidy(200) }
            let many = addresses.count != 1
            let job = HumanNaming.jobTitle(tunnel.job).tidy(200)
            return addresses.map {
                TopologyRoute(
                    address: $0, service: tunnel.name.tidy(200), kind: "Public, Cloudflare tunnel", state: tunnel.seen,
                    impact: "\(addresses.count) public \(many ? "addresses stop" : "address stops") answering. Tailnet services stay up.",
                    jobTitle: job.lowercased().contains("tunnel") ? job : "\(job) tunnel", jobLabel: tunnel.job,
                    restarts: tunnel.restarts, tunnelAddresses: addresses
                )
            }
        }
        func route(_ svc: CLIService, kind: String, impact: (String) -> String) -> TopologyRoute {
            let bind = svc.bind.tidy(200), address = bind.contains(":") ? "[\(bind)]:\(svc.port)" : "\(bind):\(svc.port)"
            return TopologyRoute(
                address: address, service: svc.shownTitle.tidy(200), kind: kind, state: svc.healthy ? .up : svc.notRead == true ? .unknown : .down, impact: impact(address),
                jobTitle: HumanNaming.jobTitle(svc.ownerJob).tidy(200), jobLabel: svc.ownerJob, restarts: nil, tunnelAddresses: []
            )
        }
        let isLocal = { (svc: CLIService) in svc.bind.hasPrefix("127.") || svc.bind == "::1" || svc.bind == "localhost" }
        let tailnet = topology.services.filter { !isLocal($0) && !isHub($0) }
            .map { route($0, kind: "Tailnet only") { "\($0) stops answering on the tailnet." } }
        let local = topology.services.filter { isLocal($0) && !isHub($0) }
            .map { route($0, kind: "On this Mac only") { "\($0) stops answering on this Mac." } }
        let host = (node?.hostname ?? "").tidy(200)
        let hub = topology.services.filter(isHub).map { svc in
            TopologyRoute(
                address: host, service: "\(svc.shownTitle) :\(svc.port)", kind: "Runnerpool tunnel",
                state: svc.notRead == true ? .unknown : tunnelState(topology, hubHealthy: svc.healthy), impact: "\(host) cannot reach the Runnerpool Hub.",
                jobTitle: HumanNaming.jobTitle(svc.ownerJob), jobLabel: svc.ownerJob, restarts: nil, tunnelAddresses: []
            )
        }

        var seen = [String: Int]()
        func numbered(_ routes: [TopologyRoute]) -> [TopologyRoute] {
            routes.map { (route: TopologyRoute) in
                var route = route
                seen[route.id, default: 0] += 1
                route.copy = seen[route.id] ?? 1
                return route
            }
        }
        let isLong = tunnels.count > longGroup || tailnet.count > longGroup
        return [
            TopologyRouteGroup(title: "Public, Cloudflare tunnels", routes: numbered(tunnels), opensByDefault: true, limit: longGroup),
            TopologyRouteGroup(title: tailnetOnly, routes: numbered(tailnet), opensByDefault: true, limit: tailnet.count > longGroup ? 3 : longGroup),
            TopologyRouteGroup(title: "Runnerpool tunnel", routes: numbered(hub), opensByDefault: !isLong, limit: longGroup),
            TopologyRouteGroup(title: "On this Mac only", routes: numbered(local), opensByDefault: false, limit: longGroup),
        ].filter { !$0.routes.isEmpty }
    }
}
