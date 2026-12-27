import Foundation

/// A site that the internet may reach. The settings on this Mac say it and nobody tried it, so it is always a guess.
struct WayIn: Equatable, Sendable {
    /// The apps and machines behind it. `gate` is Caddy, when the way goes over it.
    let site: String, path: [String], gate: String?
    let isOverCaddy: Bool, teller: String

    init?(_ site: Thing, path: [String], gate: String?) {
        guard let fact = site.fact("reach"), site.text("reach") == "internet" else { return nil }
        let hasCaddy = fact.source.contains("Caddyfile")
        (self.site, self.path, self.gate) = (site.name, path, gate)
        (isOverCaddy, teller) = (gate != nil || hasCaddy && !fact.source.contains("tunnel"), (hasCaddy ? "Caddy" : "The tunnel") + " on this Mac has a site for it")
    }

    /// A public name of a tunnel. It ends at this Mac, and nobody read which app stands behind it.
    init(_ name: String, over tunnel: String) { (site, path, gate, isOverCaddy, teller) = (name, [Thing.thisMac], nil, false, "The tunnel \(tunnel) on this Mac is meant for it") }

    /// The address for a browser. Only a plain name, and only when it has a certificate or the internet may ask for it.
    static func page(_ site: Thing) -> String? {
        guard site.name.range(of: #"\A[A-Za-z0-9][A-Za-z0-9.-]{0,252}\z"#, options: .regularExpression) != nil else { return nil }
        return site.fact("issuer") != nil || site.text("reach") == "internet" ? "https://\(site.name)" : nil
    }

    static func panel(_ item: HomeItem, _ app: HomeApp?, id: String, _ links: HomeLinks, hasRouter: Bool) -> HomePanel {
        let ways = links.ways.filter { $0.path.contains(id) }, missed = links.notRead([.ports, .map])
        guard let way = ways.first else {
            return HomePanel(item, app: app, text: links.read.contains(.ports) ? "No way in from the internet was seen. That does not say that there is none." : "The sites of this Mac were not read, so nobody knows a way in.", parts: [missed].compactMap { $0 })
        }
        let caddy = way.isOverCaddy && way.gate != id ? "Caddy" : nil
        let steps = ["Internet", hasRouter ? "router" : nil, caddy, item.name].compactMap { $0 }
        let sites = Set(ways.map(\.site)).sorted()
        let says = "Open \(sites.count == 1 ? "this address" : "these addresses") on a phone without Wi-Fi: \(sites.prefix(5).joined(separator: ", ")). Mini Host asks no service outside your home, so it cannot know the answer."
        return HomePanel(item, app: app, text: "Your family may reach it from outside\(caddy.map { ", through \($0)" } ?? "").", parts: [
            HomePanel.Part("The way in", words: steps.joined(separator: ", ")),
            HomePanel.Part("How sure", words: "A guess. \(way.teller), but nobody has tried it from outside."),
        ], button: HomePanel.Button(title: "Try It from Outside", says: says))
    }
}

extension CLINetworkBlock {
    /// Only `cloudflare-tunnel-run` names what it found. The other tunnel is in each answer, with "down", also on a Mac without it.
    var seenTunnels: [CLITunnelInfo] { tunnels.filter { $0.source == "cloudflare-tunnel-run" || $0.state == "up" || $0.pid != nil } }
    /// They are up, and nobody read which names lead to them.
    var unnamedTunnels: [CLITunnelInfo] { seenTunnels.filter { $0.state == "up" && ($0.routes ?? []).allSatisfy(\.isEmpty) } }
    /// The public names of the tunnels, each once, by a tunnel that is up if there is one.
    var publicNames: [(name: String, tunnel: CLITunnelInfo)] {
        let all = seenTunnels.filter { $0.state == "up" } + seenTunnels.filter { $0.state != "up" }
        var once = Set<String>()
        return all.flatMap { tunnel in (tunnel.routes ?? []).map { (name: $0, tunnel: tunnel) } }.filter { !$0.name.isEmpty && once.insert($0.name.lowercased()).inserted }
    }
}
