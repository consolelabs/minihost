import Foundation

/// The questions that the map answers. The last one is there with a private network only.
public enum HomeMode: String, Sendable, CaseIterable { case connections = "Connections", stops = "If this stops", internet = "From the internet", networks = "Private networks" }

extension HomePanel {
    /// A service is picked: what it is for, where it opens, what it needs, and who uses it. A part without content is not there.
    static func service(_ item: HomeItem, _ app: HomeApp, id: String, _ links: HomeLinks, now: Date) -> HomePanel {
        func group(_ title: String, _ all: Set<HomeLinks.Link>, _ end: (HomeLinks.Link) -> String) -> [Part] {
            let sure = Set(all.filter { !$0.isGuess }.map(end)), guess = Set(all.map(end)).subtracting(sure)
            return [Part(title, apps: links.apps(sure)), Part("\(title), a guess", apps: links.apps(guess))].filter { !$0.apps.isEmpty }
        }
        let needs = links.links.filter { $0.from == id }, users = links.links.filter { $0.to == id && !$0.from.hasPrefix("site:") }
        let sites = links.links.filter { $0.to == id }.compactMap { links.sites[$0.from] }, isWebServer = app.own == "Caddy"
        let doors = app.ports.sorted().map { port -> String in
            let reach = links.ports.filter { $0.number("port") == Double(port) }.compactMap { $0.fact("reach")?.reading }
            let words = [("internet", "the internet may reach it, a guess"), ("home", "all at home may use it, a guess"), ("tailnet", "your VPN may use it, a guess")]
            let wide = words.first { word, _ in reach.contains { $0 == .guess(.text(word)) || $0 == .sure(.text(word)) } }?.1
            let isOnlyHere = !reach.isEmpty && reach.allSatisfy { $0 == .sure(.text("this_mac")) }
            return "\(port)\(wide.map { ", \($0)" } ?? (isOnlyHere ? ", only this Mac" : ""))"
        }
        let ports = app.ports.sorted().map(String.init), its = isWebServer && !ports.isEmpty ? "\(ports.count == 1 ? "Port" : "Ports") \(HostReads.joined(ports))" : ""
        let open = isWebServer ? HomeAddress.groups(sites, links, now: now) : sites.isEmpty ? [] : [Part("Opens at", addresses: HomeAddress.all(sites, links, now: now))]
        let isOpened = links.links.contains { link in links.sites[link.from] != nil && sites.contains { $0.id == link.from } && links.names[link.to]?.own == "Caddy" }
        let parts = open.filter { !$0.addresses.isEmpty } + group("Needs", needs, \.to) + group("Used by", users, \.from) + [links.read.contains(.ports) ? nil : links.notRead([.ports])].compactMap { $0 }
        let lines = isWebServer ? [] : (doors.isEmpty ? [] : [Line(name: doors.count == 1 ? "Port" : "Ports", value: doors.joined(separator: "\n"))]) + (isOpened ? [Line(name: "Opened by", value: "Caddy")] : [])
        return HomePanel(item, app: app, text: [app.purpose, its].filter { !$0.isEmpty }.map { "\($0)." }.joined(separator: " "), parts: parts, lines: lines)
    }

    static func stops(_ item: HomeItem, _ app: HomeApp?, id: String, _ links: HomeLinks, logos: SignCatalog = .empty) -> HomePanel {
        let (sure, guess) = links.stops(with: id), one = links.ordered(sure), two = links.ordered(guess), gone = Set((one + two).map(\.name))
        // Nobody reads what hangs on a UPS, and that can be all of the home.
        let isPower = item.sign == .ups, rest = links.others(than: sure.union(guess).union([id])), around = [HomeLinks.internet, HomeLinks.wifi]
        var once = Set<String>() // two services can have one proper name
        let goOn = isPower ? [] : links.ordered(rest.goOn.subtracting(around)).filter { !gone.contains($0.name) }.map { $0.title(logos) }.filter { once.insert($0).inserted }
        let out = isPower ? [] : [(HomeLinks.internet, "the internet"), (HomeLinks.wifi, "the Wi-Fi")].filter { rest.goOn.contains($0.0) }.map(\.1)
        let names = goOn.prefix(8) + (goOn.count > 8 ? ["\(goOn.count - 8) more"] : []) + out, says = HostReads.joined(Array(names))
        let isGuess = rest.goOn.contains { id in ["app:", "port:", "program:"].contains(where: id.hasPrefix) }
        let blind = isPower ? ["what hangs on \(item.name)"] : []
        var item = item
        (item.word, item.light) = ("If this stops", .off)
        let text = one.isEmpty && two.isEmpty ? "No link was seen. Something can still need it." : "\(one.isEmpty ? "These may stop with it." : "These stop with it.") Mini Host counts only links that it saw."
        return HomePanel(item, app: app, text: text, parts: [
            one.isEmpty ? nil : Part(one.count == 1 ? "1 thing stops" : "\(one.count) things stop", apps: one, limit: 8),
            two.isEmpty ? nil : Part("\(two.count) may stop, a guess", apps: two, limit: 8),
            names.isEmpty ? nil : Part("Goes on", words: says.prefix(1).uppercased() + says.dropFirst() + "." + (isGuess ? " For apps this is a guess." : "")),
            links.notRead([.map, .ports, HomeLinks.talks, .found, .copies], needs: links.ordered(rest.unread).map(\.name), first: blind),
        ].compactMap { $0 })
    }
}

extension HomeLinks {
    /// Each name once, in the order of the letters.
    func apps(_ ids: Set<String>) -> [HomeApp] {
        var seen = Set<String>()
        return ids.sorted().compactMap { id in
            guard var app = names[id] else { return nil }
            if id.hasPrefix("app:") { app.opens = id }
            return app
        }.filter { seen.insert($0.name).inserted }.sorted { $0.name < $1.name }
    }
}

/// What a mode draws over the map: apps that are out or pale, names, and lines between two apps on one shelf.
public struct HomeMarks: Equatable, Sendable {
    public struct Name: Equatable, Sendable, Identifiable { public let id, text: String, spot: HomeSpot }
    public struct Line: Equatable, Sendable, Identifiable { public let id: String, points: [HomeSpot], isGuess, isBad: Bool }

    public private(set) var out: Set<String> = [], pale: Set<String> = [], names: [Name] = [], lines: [Line] = []
    private(set) var hot: Set<String> = [], pulled: String?

    init() {}

    /// `mode` is the question that the open panel answers.
    init(_ links: HomeLinks, _ mode: HomeMode, picked: String?, _ items: [HomeItem], _ layout: HomeLayout) {
        let shelves = items.filter { layout.places[$0.id] != nil && !$0.apps.isEmpty }, isApp = picked.map { id in shelves.contains { item in item.apps.contains { $0.key(on: item.id) == id } } } ?? false
        var wanted = isApp ? [picked!] : [], pairs: [HomeLinks.Link] = []
        switch mode {
        case .networks: return
        case .stops:
            guard let picked else { return }
            let (sure, guess) = links.stops(with: picked), gone = sure.union(guess)
            if gone.isEmpty { break }
            (out, pulled) = (sure.union([picked]), isApp ? nil : picked)
            wanted += gone.sorted()
            pairs = links.links.filter { gone.contains($0.from) && gone.union([picked]).contains($0.to) }
        case .internet:
            let own = links.ways.filter { $0.path.contains(picked ?? "") }, ways = own.isEmpty && !isApp ? links.ways : own
            let path = Set(ways.flatMap(\.path))
            if !path.isEmpty { hot = Set(links.links.filter { link in path.contains(link.from) && items.contains { $0.id == link.to } }.map(\.to)).union(path).union(["internet"]) }
            wanted += ways.compactMap(\.gate).filter { $0 != picked }
            for way in ways { if let gate = way.gate { pairs += way.path.filter { $0 != gate }.map { HomeLinks.Link(from: $0, to: gate, isGuess: false) } } }
        case .connections:
            guard isApp else { return }
            pairs = links.links.filter { $0.from == picked || $0.to == picked }
            wanted += pairs.flatMap { [$0.from, $0.to] }.filter { $0 != picked }.sorted()
        }
        let near = Set(wanted).union(hot)
        if mode != .stops { pale = Set(shelves.flatMap { item in item.apps.map { $0.key(on: item.id) } }).subtracting(near) }

        for item in shelves {
            guard let box = layout.shelf(item) else { continue }
            let keys = item.apps.prefix(4).map { $0.key(on: item.id) }, low = box.y + box.height, gap = layout.gap
            func x(_ i: Int) -> Double { box.x + gap + Double(i) * (layout.icon + gap) + layout.icon / 2 }
            // Only the picked app has its name on the map, the panel has the others.
            let named = isApp ? keys.firstIndex { $0 == picked } : nil
            if let i = named {
                let spot = HomeSpot(x(i), low + 4), place = HomeBox(x: spot.x - 39, y: spot.y, width: 78, height: 15)
                if !layout.cables.contains(where: { place.touches($0.points) }) { names.append(Name(id: keys[i], text: item.apps[i].name, spot: spot)) }
            }
            func foot(_ i: Int) -> Double { low + (i == named ? 22 : 2) }
            var drawn: Set<[Int]> = [], deep = low + 32
            for pair in pairs.sorted(by: { ($0.isGuess ? 1 : 0, $0.from, $0.to) < ($1.isGuess ? 1 : 0, $1.from, $1.to) }) {
                guard let a = keys.firstIndex(of: pair.from), let b = keys.firstIndex(of: pair.to), a != b, drawn.insert([min(a, b), max(a, b)]).inserted else { continue }
                let (l, r) = (min(a, b), max(a, b)), mid = box.y + box.height / 2, half = layout.icon / 2 + 1
                var points = [HomeSpot(x(l) + half, mid), HomeSpot(x(r) - half, mid)]
                if r - l > 1 {
                    points = [HomeSpot(x(l), foot(l)), HomeSpot(x(l), deep), HomeSpot(x(r), deep), HomeSpot(x(r), foot(r))]
                    deep += 8
                }
                lines.append(Line(id: "\(keys[l]) \(keys[r])", points: points, isGuess: pair.isGuess || mode == .stops && pair.hasOther, isBad: mode == .stops))
            }
        }
    }
}
