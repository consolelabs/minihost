import Foundation

/// One web address of this home, as a row of the side panel. A press opens its facts in place.
public struct HomeAddress: Equatable, Sendable, Identifiable {
    public let id, name, label: String
    /// What stands behind it. A gray globe when nobody knows.
    public let app: HomeApp?
    public let lines: [HomePanel.Line]
    /// For the browser, nil when it may not open there.
    public let page: String?
    /// Its certificate needs a look.
    public let isBad: Bool

    /// What a button may open: a page of the web, and no file or other app.
    public static func web(_ page: String?) -> URL? { page.flatMap { URL(string: $0) }.flatMap { ["http", "https"].contains($0.scheme?.lowercased()) && $0.host?.isEmpty == false ? $0 : nil } }

    init(_ site: Thing, label: String? = nil, sign: Bool = true, _ links: HomeLinks, now: Date) {
        // Caddy only opens the door. A site that leads to nothing else has no target that somebody read.
        let ends = links.links.filter { $0.from == site.id && links.names[$0.to]?.own != "Caddy" }, all = links.apps(Set(ends.map(\.to))), hosts = ends.compactMap { links.machines[$0.to] }.sorted()
        let isGuess = ends.contains(where: \.isGuess)
        let days = site.fact("days_left").flatMap { $0.isOld(now: now) ? nil : site.whole("days_left") }
        (id, name, self.label, page) = (site.id, site.name, label ?? site.name, WayIn.page(site))
        let service = sign && all.count == 1 && !all[0].name.hasPrefix("Port ") ? all[0] : nil
        app = service ?? HomeApp(site.name, symbol: "globe")
        isBad = days != nil && site.fact("days_left")?.look(now: now) != nil
        let certificate = days.map { $0 < 0 ? "Has ended" : $0 < 2 ? "Ends in less than 2 days" : "Good for \($0) days" }
        lines = [("Address", site.name), ("Leads to", (all.map(\.name) + hosts).joined(separator: ", ") + (isGuess ? ", a guess" : "")), ("Certificate", certificate ?? "")].filter { !$0.1.isEmpty }.map { HomePanel.Line(name: $0.0, value: $0.1) }
    }

    /// Those of one service. Its own sign stands above them, so each has the globe.
    static func all(_ sites: [Thing], _ links: HomeLinks, now: Date) -> [HomeAddress] { sites.map { HomeAddress($0, sign: false, links, now: now) }.sorted { $0.name < $1.name } }

    /// One part for each domain, the one with the most addresses first. The names of Tailscale stand last.
    static func groups(_ sites: [Thing], _ links: HomeLinks, now: Date) -> [HomePanel.Part] {
        let tailscale = "Tailscale only"
        let groups = Dictionary(grouping: sites) { $0.name.hasSuffix(".ts.net") ? tailscale : domain($0.name) }
        return groups.map { title, sites in
            let all = sites.map { site in
                let label = title == tailscale ? String(site.name.prefix { $0 != "." }) : site.name.hasSuffix(".\(title)") ? String(site.name.dropLast(title.count + 1)) : site.name
                return HomeAddress(site, label: label, links, now: now)
            }.sorted { ($0.label, $0.id) < ($1.label, $1.id) }
            return HomePanel.Part(title, addresses: all, count: all.count)
        }.sorted { ($0.title == tailscale ? 1 : 0, -$0.addresses.count, $0.title) < ($1.title == tailscale ? 1 : 0, -$1.addresses.count, $1.title) }
    }

    /// "photos.noa.home" is in "noa.home". Under a country, such as "co.uk", the name has one part more.
    static func domain(_ name: String) -> String {
        let parts = name.split(separator: ".")
        guard parts.count > 2, Int(parts[parts.count - 1]) == nil else { return name }
        let isCountry = parts[parts.count - 1].count == 2 && ["co", "com", "net", "org", "gov", "edu", "ac"].contains(parts[parts.count - 2])
        return parts.suffix(isCountry ? 3 : 2).joined(separator: ".")
    }
}
