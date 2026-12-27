import Foundation

/// What needs what at home, from links that a reader saw. One that is not here was not seen, and that never means that there is none.
public struct HomeLinks: Equatable, Sendable {
    /// `from` needs `to`. Both are the key of an app, or the ID of a machine, a site, a port or a program.
    struct Link: Hashable, Sendable {
        let from, to: String, isGuess: Bool
        /// The site has another target too, so nobody knows that it stops without this one.
        var hasOther = false
    }

    private(set) var links = Set<Link>()
    /// They count only for the question "If this stops": the router, disks of other machines, jobs over SSH and backups.
    private(set) var flows = Set<Link>()
    private(set) var ways: [WayIn] = [], ports: [Thing] = []
    /// All that is no machine: apps, sites, ports and programs.
    private(set) var names: [String: HomeApp] = [:]
    /// The sites that were read. A rule for a whole domain is no address, so it is not here.
    private(set) var sites: [String: Thing] = [:]
    /// The name of each machine.
    private(set) var machines: [String: String] = [:]
    /// The machines of a cluster stop with it.
    private var holds: [String: [String]] = [:]
    /// Nobody read all that these need, or a machine that is not there now. So nobody says that they go on.
    private var unread = Set<String>()
    /// What was not read, for each reader.
    private var missed: [HomePart: [String]] = [:]
    private(set) var read: Set<HomePart> = []
    /// The apps and the ports with this number on this Mac.
    private var onPort: [Int: [String]] = [:], seen: [Int: [Thing]] = [:]

    static let talks = HomePart(rawValue: "links")
    private static let unreadTarget = "where a site leads:"

    /// Only answers that are still good count. `hasMap`: the apps were read.
    init(_ home: ThingsHome, _ items: [HomeItem], hasMap: Bool, routes: [(name: String, tunnel: CLITunnelInfo)] = [], isUp: Bool = false, now: Date) {
        func things(_ part: HomePart, _ what: String) -> [Thing] {
            guard let answer = home.answers[part], home.tracks[part]?.isGood(now: now) == true else { missed[part] = [what]; return [] }
            read.insert(part)
            missed[part] = answer.gaps.map { $0.what.shown(max: 80) }
            return answer.things.map(\.shown)
        }
        for item in items {
            (machines[item.id], holds[item.id]) = (item.name, item.holds)
            if ![.router, .point].contains(item.part), item.isOld || item.light == .off || item.thing?.flag("alive") == false { unread.insert(item.id) }
            for app in item.apps {
                names[app.key(on: item.id)] = app
                for port in app.ports { onPort[port, default: []].append(app.key(on: item.id)) }
                links.insert(Link(from: app.key(on: item.id), to: item.id, isGuess: item.isOld))
            }
        }
        missed[.map] = hasMap ? [] : ["the apps of this Mac"]
        _ = things(.found, "the home network")
        let all = things(.ports, "the ports and sites of this Mac")
        ports = all.filter { $0.kind == "port" }
        seen = Dictionary(grouping: ports) { $0.number("port").flatMap { Int(exactly: $0) } ?? -1 }
        let caddy = names.keys.filter { names[$0]?.own == "Caddy" && $0.hasSuffix("@\(Thing.thisMac)") }.min()
        // The program that carries the sites of a tunnel.
        let carriers = names.keys.filter { id in
            guard let app = names[id], id.hasPrefix("app:"), id.hasSuffix("@\(Thing.thisMac)") else { return false }
            return app.own.lowercased().contains("cloudflare") || app.own.lowercased() == "tunnel" || app.ports.contains { seen[$0]?.contains { $0.name.lowercased() == "cloudflared" } == true }
        }
        let outside = Set(routes.map { $0.name.lowercased() })
        // The reader names the sites with a target that it could not read only in a gap, more of them in one text. The words of the page are cut, so this is the whole text.
        let gapped = read.contains(.ports) ? (home.answers[.ports]?.gaps ?? []).map(\.what).filter { $0.hasPrefix(Self.unreadTarget) }.flatMap { $0.dropFirst(Self.unreadTarget.count).components(separatedBy: ", ") } : []
        let partly = Set(gapped.map { $0.shown().lowercased() })
        for site in all where site.kind == "site" {
            // A fact can be older than its answer. Then it tells nothing, and the panel says so.
            if [site.fact("reach"), site.fact("leads_to")].contains(where: { $0?.isOld(now: now) == true }) { missed[.ports]?.append("the site \(site.name)"); continue }
            names[site.id] = HomeApp(site.name, symbol: "globe")
            if !site.name.contains("*") { sites[site.id] = site }
            var path: [String] = [], gate: String?
            let needs = site.needs ?? [], leads = site.fact("leads_to"), source = (leads ?? site.fact("reach"))?.source ?? ""
            // A socket file is a target too, but the CLI cannot name what needs it. The own port of Caddy is one like all others: which file leads there nobody said.
            var targets: [JSONValue] = []
            if case .list(let all)? = leads?.value { targets = all }
            if partly.contains(site.name.lowercased()) || partly.contains("and more") { unread.insert(site.id) }
            let hasOther = max(targets.count, needs.count) > 1 || partly.contains(site.name.lowercased()) || partly.contains("and more"), isUnsure = leads.map { $0.reading == .guess($0.value) } == true
            var isUnread = needs.isEmpty || targets.contains(.text("a socket file"))
            for need in needs {
                let found = behind(need, items)
                if found.isEmpty { isUnread = true }
                for (to, isGuess) in found {
                    let isCaddy = need.hasSuffix(":caddy")
                    links.insert(Link(from: site.id, to: to, isGuess: isGuess || isUnsure, hasOther: hasOther))
                    path.append(to)
                    if isCaddy { gate = to }
                }
            }
            if isUnread { missed[.ports]?.append("what stands behind the site \(site.name)"); unread.insert(site.id) }
            // The CLI names only the targets of a site in the Caddyfile. Caddy itself stands before them.
            // A site of the tunnel always has its reach, so one without a word about both is of the Caddyfile.
            if gate == nil || !source.contains("tunnel"), source.contains("Caddyfile") || source.isEmpty, let caddy {
                let isGuess = source.contains("tunnel")
                links.insert(Link(from: site.id, to: caddy, isGuess: isGuess))
                if !isGuess, gate == nil { gate = caddy; path.append(caddy) }
            }
            // Without its tunnel it is gone, and one of the Caddyfile still answers at home.
            let isOfFile = source.contains("Caddyfile") || source.isEmpty, isOfTunnel = source.contains("tunnel")
            if isOfTunnel || outside.contains(site.name.lowercased()) { for id in carriers { flows.insert(Link(from: site.id, to: id, isGuess: isOfFile || carriers.count > 1)) } }
            // Nobody saw the program that opens it, so nobody knows where that runs.
            if isOfTunnel && !isOfFile ? carriers.isEmpty : isOfFile && gate == nil { unread.insert(site.id) }
            if let way = WayIn(site, path: path, gate: gate) { ways.append(way) }
        }
        for (name, tunnel) in routes where tunnel.state == "up" && !ways.contains(where: { $0.site.lowercased() == name.lowercased() }) { ways.append(WayIn(name.shown(), over: tunnel.name.shown())) }
        let byName = Dictionary(grouping: ports, by: \.name)
        var isBlind = Set<String>()
        for program in things(Self.talks, "which app uses which") where program.kind == "program" {
            if program.fact("uses_unread") != nil { isBlind.insert(program.name) }
            let fact = program.fact("needs_guess")
            var needs: [String: JSONValue] = [:]
            if case .object(let all)? = fact?.value { needs = all }
            // It talks to this now, and too seldom for a guess. So nobody says that it does not need it.
            if program.texts("talks_to").contains(where: { needs[$0] == nil }) { isBlind.insert(program.name) }
            guard let fact, !needs.isEmpty else { continue }
            if fact.isOld(now: now) { missed[Self.talks]?.append("which services \(program.name) uses"); isBlind.insert(program.name); continue }
            for from in apps(of: program.name, byName, items) { for need in needs.keys { for to in behind(need, items) where to.id != from { links.insert(Link(from: from, to: to.id, isGuess: true)) } } }
        }
        readBetween(home, items, byName, &isBlind, now: now)
        // One program holds the ports of all containers, and nobody sees who talks to whom behind it.
        for (name, its) in byName where Self.boxes.contains(where: name.lowercased().hasPrefix) || Set(its.flatMap { $0.number("port").flatMap { onPort[Int(exactly: $0) ?? -1] } ?? [] }).count > 1 { isBlind.insert(name) }
        around(items, isUp: isUp)
        let copies = home.answers[.copies]?.gaps.map(\.what) ?? []
        for copy in things(.copies, "the backups") where copy.kind == "copy" {
            names[copy.id] = HomeApp(copy.name)
            // Its job runs on this Mac, and it saves that machine.
            for to in [Thing.thisMac, copy.text("machine") ?? ""] where machines[to] != nil { flows.insert(Link(from: copy.id, to: to, isGuess: false)) }
            if copy.text("place") != "itself" { unread.insert(copy.id); missed[.copies]?.append("where the backup \(copy.name) goes") }
        }
        // The other gaps of this reader are about updates.
        missed[.copies]?.removeAll { what in copies.contains { $0.shown(max: 80) == what } && !["Copies that other", "Other backup", "Time Machine"].contains { what.hasPrefix($0) } }

        // The reader looked at a program of this user in ten whole reads. Of all others nobody read what they need.
        let gaps = home.answers[Self.talks]?.gaps.map(\.what) ?? []
        let isWhole = read.contains(Self.talks) && !gaps.contains { gap in ["which program uses which port again", "which ports are open", "which programs talk to", "which disks of other machines", "the job of a connection over SSH"].contains { gap.hasPrefix($0) } }
        func isRead(_ port: Int) -> Bool {
            let its = Set((seen[port] ?? []).map(\.name))
            return isWhole && its.count == 1 && onPort[port]?.count ?? 1 == 1 && seen[port]!.allSatisfy { $0.id == "port:\(port):\($0.name)" } && isBlind.isDisjoint(with: its)
        }
        for (id, app) in names {
            let numbers = id.hasPrefix("port:") ? Set([id.split(separator: ":").dropFirst().first.flatMap { Int($0) } ?? -1]) : app.ports
            if id.hasPrefix("app:") || id.hasPrefix("port:"), !id.hasPrefix("app:") || id.hasSuffix("@\(Thing.thisMac)"), !numbers.isEmpty, numbers.allSatisfy(isRead) { continue }
            if id.hasPrefix("app:") || id.hasPrefix("port:") || id.hasPrefix("program:") && (!isWhole || isBlind.contains(String(id.dropFirst(8)))) { unread.insert(id) }
        }
    }

    /// What the reader `links` saw between this Mac and another machine at home.
    private mutating func readBetween(_ home: ThingsHome, _ items: [HomeItem], _ byName: [String: [Thing]], _ isBlind: inout Set<String>, now: Date) {
        guard read.contains(Self.talks) else { return }
        let all = home.answers[Self.talks]?.things.map(\.shown) ?? []
        // What a job runs, on the map and by its ports. A job that nobody knows there stands for itself.
        func owners(_ label: String) -> [String] {
            let own = names.keys.filter { names[$0]?.jobs.contains(label) == true } + all.filter { $0.text("job") == label }.flatMap { behind($0.id, items).map(\.id) }, id = "job:\(label)"
            if !own.isEmpty { return own }
            names[id] = HomeApp(HumanNaming.jobTitle(label).shown())
            unread.insert(id)
            flows.insert(Link(from: id, to: Thing.thisMac, isGuess: false))
            return [id]
        }
        for thing in all {
            // It runs something that talks to an end that nobody can place.
            if thing.kind == "job" { unread.formUnion(owners(thing.name)) }
            if thing.kind == "mount" {
                names[thing.id] = HomeApp("Disk \(thing.name)", symbol: "externaldrive.fill")
                flows.insert(Link(from: thing.id, to: Thing.thisMac, isGuess: false))
                guard thing.fact("leads_to")?.isOld(now: now) == false else { unread.insert(thing.id); missed[Self.talks]?.append("the disk \(thing.name)"); continue }
                let to = (thing.needs ?? []).flatMap { behind($0, items) }
                if to.isEmpty { unread.insert(thing.id); missed[Self.talks]?.append("which machine has the disk \(thing.name)") }
                flows.formUnion(to.map { Link(from: thing.id, to: $0.id, isGuess: $0.isGuess) })
            }
            // The network knows a machine of the settings by another ID, but with the same address.
            let address = home.answers[.found]?.things.first { $0.id == thing.id }?.text("address")
            let to = machines[thing.id] != nil ? [thing.id] : address.map { behind("port:\($0):22", items).map(\.id) } ?? []
            // An old link, or one to a machine that nobody found: it is no link, and it is no word that there is none.
            func isLost(_ fact: String) -> Bool { to.isEmpty || thing.fact(fact)?.isOld(now: now) == true }
            for program in thing.texts("opened_by").map({ String($0.dropFirst(8)).shown() }) {
                let own = apps(of: program, byName, items)
                if isLost("opened_by") { isBlind.insert(program); continue }
                for from in own { for id in to { flows.insert(Link(from: from, to: id, isGuess: true)) } }
            }
            for label in thing.texts("ssh_jobs") {
                let own = owners(label)
                if isLost("ssh_jobs") { unread.formUnion(own); continue }
                for from in own { for id in to { flows.insert(Link(from: from, to: id, isGuess: true)) } }
            }
        }
    }

    /// Programs that hold the ports of containers and of virtual machines, as their names start.
    private static let boxes = ["com.docke", "docker", "orbstack", "colima", "lima", "podman", "gvproxy", "vpnkit", "qemu", "container"]

    /// What the map shows for a program of this Mac. One without a port has no app there, so it stands for itself.
    private mutating func apps(of program: String, _ byName: [String: [Thing]], _ items: [HomeItem]) -> [String] {
        let own = (byName[program] ?? []).flatMap { behind($0.id, items) }.map(\.id), id = "program:\(program)"
        if !own.isEmpty { return own }
        names[id] = HomeApp(HumanNaming.serviceTitle(program))
        flows.insert(Link(from: id, to: Thing.thisMac, isGuess: false))
        return [id]
    }

    static let internet = "internet", wifi = "wifi"

    /// The router is the way out of this Mac. What else hangs on it is a guess, as on the map. Only the router tells of the Wi-Fi.
    private mutating func around(_ items: [HomeItem], isUp: Bool) {
        let router = items.first { $0.part == .router }
        if isUp { names[Self.internet] = HomeApp("Internet", symbol: "globe") }
        if let points = items.first(where: { $0.part == .point }) {
            names[Self.wifi] = HomeApp("Wi-Fi", symbol: "wifi")
            flows.insert(Link(from: Self.wifi, to: points.id, isGuess: true))
        }
        guard let router else { return }
        flows.insert(Link(from: Self.internet, to: router.id, isGuess: false))
        flows.insert(Link(from: Self.wifi, to: router.id, isGuess: true))
        for id in items.filter({ $0.part == .home && $0.place.isEmpty && $0.id != Thing.thisMac && $0.sign != .ups }).map(\.id) + names.keys.filter({ $0.hasPrefix("site:") }) { flows.insert(Link(from: id, to: router.id, isGuess: true)) }
        for item in items where item.part == .server { flows.insert(Link(from: item.id, to: Self.internet, isGuess: true)) }
    }

    /// What stands behind a need of the CLI: "port:443:caddy" and "port:443" are on this Mac, "port:192.0.2.23:3000" is on another machine.
    private mutating func behind(_ need: String, _ items: [HomeItem]) -> [(id: String, isGuess: Bool)] {
        guard need.hasPrefix("port:"), let end = need.lastIndex(of: ":") else { return [] }
        let parts = need.dropFirst(5).split(separator: ":", maxSplits: 1)
        if let port = parts.first.flatMap({ Int($0) }) {
            // Two apps with one number: nobody knows which of them it is.
            let apps = (onPort[port] ?? []).sorted()
            if !apps.isEmpty { return apps.map { ($0, apps.count > 1) } }
            // The same port, once with its program and once without.
            let same = parts.count > 1 ? [] : (seen[port] ?? []).filter { $0.id.hasPrefix("\(need):") }
            if same.count == 1 { return behind(same[0].id, items) }
            names[need] = HomeApp(parts.count > 1 ? HumanNaming.serviceTitle(String(parts[1])).shown() : "Port \(port)")
            links.insert(Link(from: need, to: Thing.thisMac, isGuess: false))
            return [(need, false)]
        }
        let host = need[..<end].dropFirst(5).trimmingCharacters(in: CharacterSet(charactersIn: "[]")).lowercased()
        let near = items.filter { $0.thing?.text("address")?.lowercased() == host }
        if near.first?.id == Thing.thisMac { return behind("port\(need[end...])", items) }
        if !near.isEmpty { return near.map { ($0.id, $0.isOld || near.count > 1) } }
        // The name can also be one outside of the home.
        return items.filter { $0.thing.map(HomeRows.hosts)?.contains(host.prefix { $0 != "." }.lowercased()) == true }.map { ($0.id, true) }
    }

    /// All that stops with a thing, also over others. A way with one guess in it is a guess to its end. Each one is asked once, so a ring ends.
    func stops(with id: String) -> (sure: Set<String>, guess: Set<String>) {
        let users = users, start = [id] + (holds[id] ?? [])
        func reach(withGuesses: Bool) -> Set<String> {
            var seen = Set(start), next = start
            while let one = next.popLast() {
                for link in users[one] ?? [] where (withGuesses || !link.isGuess && !link.hasOther) && seen.insert(link.from).inserted { next.append(link.from) }
            }
            return seen.subtracting([id])
        }
        let sure = reach(withGuesses: false)
        return (sure, reach(withGuesses: true).subtracting(sure))
    }

    private var users: [String: [Link]] { Dictionary(grouping: links.union(flows), by: \.to) }

    /// The things that no way leads from to what stops. `unread`: of them, or of something that they need, nobody read all that they need.
    func others(than gone: Set<String>) -> (goOn: Set<String>, unread: Set<String>) {
        let users = users
        var blind = Set<String>()
        func add(_ ids: Set<String>) {
            var next = Array(ids)
            blind.formUnion(ids)
            while let one = next.popLast() { for link in users[one] ?? [] where blind.insert(link.from).inserted { next.append(link.from) } }
        }
        // Of another machine only its address is known, not which of its apps answers there.
        add(unread.union(links.filter { $0.to != Thing.thisMac && machines[$0.to] != nil && $0.from.hasPrefix("app:") && gone.contains($0.from) }.map(\.to)))
        // Nobody reads which app uses a disk. So one that stops, or that can be on a machine that stops, says it of all apps.
        if gone.union(blind).contains(where: { $0.hasPrefix("mount:") }) { add(Set(names.keys.filter { ["app:", "port:", "program:"].contains(where: $0.hasPrefix) })) }
        let rest = Set(names.keys).subtracting(gone)
        return (rest.subtracting(blind), rest.intersection(blind))
    }

    /// What the person gave a name comes first, then what most others use, then by name. Each name once.
    func ordered(_ ids: Set<String>) -> [HomeApp] {
        let users = users
        var once = Set<String>()
        return ids.compactMap { id -> (key: (Int, Int, String, String), app: HomeApp)? in
            guard var app = names[id] else { return nil }
            if id.hasPrefix("app:") { app.opens = id }
            return ((app.name == app.own ? 1 : 0, -(users[id]?.count ?? 0), app.name, id), app)
        }.sorted { $0.key < $1.key }.map(\.app).filter { once.insert($0.name).inserted }
    }

    /// `needs`: the things of which nobody read what they need.
    func notRead(_ parts: [HomePart], needs: [String] = [], first: [String] = []) -> HomePanel.Part? {
        var once = Set<String>()
        let known = first + parts.flatMap { missed[$0] ?? [] }
        let all = (known + needs.filter { name in !known.contains { $0.hasSuffix(" the site \(name)") || $0 == "where the backup \(name) goes" } }.map { "what \($0) needs" }).filter { once.insert($0).inserted }
        if all.isEmpty { return nil }
        return HomePanel.Part("Not read", rows: all.map { $0.prefix(1).uppercased() + $0.dropFirst() }, limit: 3)
    }
}

private extension Thing {
    /// The list of a fact, each text in it.
    func texts(_ name: String) -> [String] {
        guard case .list(let all)? = fact(name)?.value else { return [] }
        return all.compactMap { if case .text(let text) = $0 { text } else { nil } }
    }
}
