import Foundation

/// One row of the Network page. The view draws it and decides nothing.
public struct NetRow: Equatable, Sendable, Identifiable {
    public enum Sign: Equatable, Sendable {
        case internet, unknown, none
        /// Gray lines for a row that opens more: all ports, and the rest of the network.
        case ports, routes, more
        /// The name of the program that listens.
        case port(String)
        /// `days` is nil when the number is too old to show. `part` is how much of the ring is left.
        case ring(days: Int?, part: Double, isLow: Bool)
        case device(DeviceShape.Sign)
    }

    public enum Tone: Equatable, Sendable { case ok, info, warn, bad, muted }
    /// What the button of a row does. Without one the button opens `help`.
    public enum Action: Equatable, Sendable { case speedTest, copy(String), fine(PortID) }
    /// The page behind a row that is pressed as a whole.
    public enum Page: Equatable, Sendable { case ports, routes }
    public struct State: Equatable, Sendable { public let word: String, tone: Tone }

    public private(set) var id: String
    public let sign: Sign
    public private(set) var title, text: String
    /// The signal of a Wi-Fi point, 1 to 4. Nil when nobody read it, like the port.
    public var bars: Int?, state: State?, help: NetHelp?, port: Int?
    public var isPale = false, opens: Page?
    /// `link`: the word at the end of a row that is pressed as a whole. `heading`: the small title above it.
    public var link: String?, action: Action?, heading: String?

    /// Names of programs, sites, points and machines come from others: no control bytes, no marks that turn a text around, an end to its length, and each `id` once.
    static func tidy(_ rows: [NetRow]) -> [NetRow] {
        var seen = [String: Int]()
        return rows.map { row in
            var row = row
            (row.title, row.text, row.heading) = (row.title.tidy(200), row.text.tidy(400), row.heading?.tidy(200))
            row.state = row.state.map { State(word: $0.word.tidy(40), tone: $0.tone) }
            row.help = row.help.map { NetHelp(button: $0.button, title: $0.title.tidy(200), text: $0.text.tidy(400), steps: $0.steps, copy: $0.copy, back: $0.back) }
            seen[row.id, default: 0] += 1
            if let count = seen[row.id], count > 1 { row.id += "#\(count)" }
            return row
        }
    }

    /// From an answer that is too old: pale, with its words and without a light or a button.
    var old: NetRow {
        var sign = sign
        if case .ring = sign { sign = .ring(days: nil, part: 0, isLow: false) }
        return NetRow(id: id, sign: sign, title: title, text: text, state: state.map { State(word: $0.word, tone: .muted) }, port: port, isPale: true, opens: opens, link: link, heading: heading)
    }

    /// The row in words, for VoiceOver.
    public var spoken: String {
        var words: [String?] = [title, text, bars.map { "Signal \($0) of 4, by a scale of Mini Host" }, port.map { "Port \($0)" }, state?.word, isPale ? "Old" : nil]
        if case .ring(let days?, _, _) = sign { words.append("\(NetPage.count(days, "day")) left of the certificate") }
        return words.compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ")
    }
}

/// A sheet behind a button. The app runs nothing: the person reads the steps and copies the line.
public struct NetHelp: Equatable, Sendable, Identifiable {
    public var id: String { title }
    public let button, title, text: String
    public var steps: [String] = [], copy: String?
    /// The port that the person called fine. Put It Back takes that word away.
    public var back: PortID?
}

public struct NetGroup: Equatable, Sendable, Identifiable {
    public var id: String { title }
    public let title, detail: String, rows: [NetRow]
    /// Behind "Show". With `isClosed` the one row stays above them and closes them again.
    public let more: [NetRow], isClosed: Bool
    /// The last row while `more` is closed.
    public let opener: NetRow

    init(title: String, detail: String, rows: [NetRow], more: [NetRow] = [], isClosed: Bool = false, opener: NetRow? = nil) {
        let all = NetRow.tidy(rows + more)
        (self.title, self.detail, self.isClosed, self.opener) = (title, detail, isClosed, opener ?? NetRow(more: more.count))
        (self.rows, self.more) = (Array(all.prefix(rows.count)), Array(all.dropFirst(rows.count)))
    }
}

/// What the page says and shows, from the state of its parts.
public struct NetPage: Equatable, Sendable {
    public enum Cover: Equatable, Sendable { case invite, noHelper }
    /// The line above the groups, with one button.
    public struct Line: Equatable, Sendable {
        public enum Button: String, Sendable { case lookAround = "Look Around", tryAgain = "Try Again", lookAgain = "Look Again", stop = "Stop" }
        /// Nil when nothing would happen.
        public let lead, text: String, button: Button?
        public var isWarning = true
    }

    public let title: String
    public var subtitle = "", cover: Cover?, line: Line?, warning: Line? // above the line: what the app itself lost
    /// "No open port was found", with the words below it. Only after an answer that saw all ports of this user.
    public var none: String?, note: String?
    public var groups: [NetGroup] = []

    /// One decimal below 10, so a small number is not drawn as 0.
    static func number(_ value: Double) -> String { value > 0 && value < 0.1 ? "less than 0.1" : String(format: value < 9.95 ? "%.1f" : "%.0f", value) }
    static func count(_ n: Int, _ word: String) -> String { "\(n) \(word)\(n == 1 ? "" : "s")" }
}

/// The page Network: the internet, the ways in, the router and its points.
public enum WaysIn {
    /// The map answer is read by `HostStore`. This puts it beside the readers of things, so one rule gives the state of the page.
    public static func home(_ things: ThingsHome, map: CLITopologyReport?, track: ReadTrack?, readEvery: TimeInterval) -> ThingsHome {
        var home = things, its = ThingsTrack(kept: JobRunFormatting.parseDate(map?.generatedAt), every: readEvery)
        if let error = track?.error { its.end(error) }
        if track?.isReading == true { _ = its.start() }
        home.tracks[.map] = its
        return home
    }

    public static func page(_ home: ThingsHome, map: CLITopologyReport?, ports book: PortBook = PortBook(), asked: Bool, mac: String, more: NetGroup? = nil, now: Date) -> NetPage {
        var page = frame("Network", home, needs: PageState.networkNeeds, asked: asked, now: now) { "Seen from \(home.name(of: mac).tidy(80)), checked \($0)" }
        guard page.cover == nil else { return page }
        let network = map?.network, isOldMap = home.isOld(.map, now), isOldPorts = home.isOld(.ports, now)
        let internet = group("Internet", "", [network.map { self.internet($0, now) } ?? notRead("internet", .internet, "Internet", home, .map)], home, isOldMap ? .map : nil, now)
        let devices = network.map { $0.mesh.state == "blind" || $0.mesh.nodes.isEmpty ? "" : NetPage.count($0.mesh.onlineClientsTotal, "device") } ?? ""
        let router = group("Router and Wi-Fi", devices, routerRows(network, home, onlyLooks: map?.isWithoutSettings == true), home, isOldMap ? .map : nil, now)
        let names = network?.publicNames ?? [], (rows, folded, detail) = ways(home, network, Set(names.map { $0.name.lowercased() }), hasTunnels: map?.isWithoutSettings == true ? network?.seenTunnels.isEmpty == false : map?.hasTunnels != false, onlyLooks: map?.isWithoutSettings == true, now)
        let unnamed = (network?.unnamedTunnels ?? []).map { NetRow(id: "tunnel:\($0.id)", sign: .unknown, title: "The names of the tunnel \($0.name) were not read", text: "It is up, so it can be a way in", state: .init(word: "Not read", tone: .muted)) }
        let tunnels = (names.filter { one in !rows.contains { $0.title.lowercased() == one.name.lowercased() } }.map(route) + unnamed).map { isOldMap ? $0.old : $0 }
        let others = group("Ways in from the internet", detail, rows, home, isOldPorts ? .ports : nil, now)
        let ways = NetGroup(title: others.title, detail: others.detail, rows: tunnels + others.rows, more: isOldPorts ? folded.map(\.old) : folded,
                            opener: NetRow(id: "ways:more", sign: .unknown, title: "\(folded.count) things were not read", text: "They are about the sites of the web server", link: "Show"))
        // The one way to each of these pages that is always there.
        let routes = NetRow(id: "routes", sign: .routes, title: TopologyRoutes.title, text: TopologyRoutes.rowText(map), opens: .routes, link: "Show")
        let new = PortRows.new(home, book).count
        let all = NetRow(id: "ports", sign: .ports, title: "All ports of this Mac", text: "Also those that only this Mac can use", state: new == 0 ? nil : .init(word: "\(new) new", tone: .warn), opens: .ports, link: "Show")
        let open = ports(home, "home"), count = open.isEmpty ? "" : NetPage.count(open.count, "port")
        let near = group("Open to your home", count, open.prefix(5).map(port) + [all, routes], home, isOldPorts ? .ports : nil, now)
        // The one that needs a look stands first. When both do, the certificate has a date.
        let isRouterFirst = needsLook(router) && !needsLook(ways)
        page.groups = [internet] + (isRouterFirst ? [router, ways, near] : [ways, near, router]) + [more].compactMap { $0 }
        return page
    }

    /// Title, time and line of a page. `fresh` gives the words under the title from the time.
    static func frame(_ title: String, _ home: ThingsHome, needs: [HomePart], asked: Bool, now: Date, fresh: (String) -> String) -> NetPage {
        var page = NetPage(title: title)
        let isReading = needs.contains { home.tracks[$0]?.track.isReading == true || home.wanted.contains($0) }
        // Stop ends the readers of things. The read of the map has no stop.
        let stop: NetPage.Line.Button? = needs.contains { $0 != .map && (home.tracks[$0]?.track.isReading == true || home.wanted.contains($0)) } ? .stop : nil
        let state = PageState.of(needs: needs, home: home, asked: asked, now: now)
        switch state {
        case .invite: (page.subtitle, page.cover) = ("Not read yet", .invite)
        case .noHelper: (page.subtitle, page.cover) = ("Not read yet", .noHelper)
        case .firstScan: (page.subtitle, page.line) = ("Looking...", .init(lead: "Looking...", text: "", button: stop, isWarning: false))
        case .noAnswer: (page.subtitle, page.line) = ("No answer yet", .init(lead: "Nothing was read.", text: home.reason(needs), button: .tryAgain))
        case .old(let at, _):
            page.subtitle = "All of this is \(age(at, now))"
            page.line = isReading ? .init(lead: "This is old.", text: "Mini Host looks again now.", button: stop) : .init(lead: "This is old.", text: home.reason(needs), button: .lookAgain)
        case .partial(let at, let failed):
            page.subtitle = fresh(HumanNaming.dayOrTime(iso(at), now: now))
            let names = failed.map { $0 == .map ? "the internet and the router" : "the ports of this Mac" }
            let isNew = failed.allSatisfy { home.tracks[$0]?.at == nil && home.tracks[$0]?.track.error == nil }
            page.line = isNew ? .init(lead: "Mini Host has not read \(HostReads.joined(names)) yet.", text: "", button: .lookAround)
                : .init(lead: "Mini Host could not read \(HostReads.joined(names)).", text: home.reason(failed), button: .tryAgain)
        case .fresh(let at), .onlyThisMac(let at): page.subtitle = fresh(HumanNaming.dayOrTime(iso(at), now: now))
        }
        return page
    }

    static func iso(_ date: Date) -> String { ISO8601DateFormatter().string(from: date) }
    static func age(_ at: Date, _ now: Date) -> String { "from \(HumanNaming.dayOrTime(iso(at), now: now)), \(HumanNaming.ago(iso(at), now: now).replacingOccurrences(of: " ago", with: " old"))" }

    /// `old` is the part whose answer is too old.
    static func group(_ title: String, _ detail: String, _ rows: [NetRow], _ home: ThingsHome, _ old: HomePart?, _ now: Date) -> NetGroup {
        guard let at = old.flatMap({ home.tracks[$0]?.at }) else { return NetGroup(title: title, detail: detail, rows: rows) }
        return NetGroup(title: title, detail: age(at, now).replacingOccurrences(of: "from", with: "From"), rows: rows.map(\.old))
    }

    static func notRead(_ id: String, _ sign: NetRow.Sign, _ title: String, _ home: ThingsHome, _ part: HomePart) -> NetRow {
        let waits = home.wanted.contains(part) || home.tracks[part]?.track.isReading == true
        return NetRow(id: id, sign: sign, title: title, text: "", state: .init(word: waits ? "Looking..." : "Not read", tone: .muted))
    }

    private static func needsLook(_ group: NetGroup) -> Bool {
        group.rows.contains { if case .ring(_, _, isLow: true) = $0.sign { return true } else { return $0.state?.tone == .warn } }
    }

    private static func internet(_ network: CLINetworkBlock, _ now: Date) -> NetRow {
        let words: (String, String, NetRow.Tone) = switch network.internet {
        case .up: ("Your provider answers", "Up", .ok)
        case .silent: ("Nothing on the internet answers this Mac", "No answer", .warn)
        case .noLink: ("The internet answers, but the router says that it has no link", "Needs a look", .warn)
        case .noAddress: ("The internet answers, but the public address was not read", "Not read", .muted)
        case .notRead: ("Internet", "Not read", .muted)
        }
        return NetRow(id: "internet", sign: .internet, title: words.0, text: measured(network, now), state: .init(word: words.1, tone: words.2))
    }

    /// The delay and the speed are two measurements, and each keeps its own time.
    private static func measured(_ network: CLINetworkBlock, _ now: Date) -> String {
        func time(_ iso: String?) -> String { JobRunFormatting.parseDate(iso) == nil ? "at an unknown time" : HumanNaming.dayOrTime(iso, now: now) }
        let relay = network.latency.preferredDERPMS.map { "\(NetPage.number($0)) ms to a relay of Tailscale" }
        let delay = network.latency.cloudflareMS.map { "\(NetPage.number($0)) ms" } ?? relay, speed = network.speed.downloadMbps.map { "\(NetPage.number($0)) Mbps down" }
        let delayAt = time(network.collectedAt), speedAt = time(network.speed.cachedAt)
        switch (delay, speed) {
        case (let delay?, let speed?) where delayAt == speedAt: return "\(delay), \(speed), measured \(delayAt)"
        case (let delay?, let speed?): return "\(delay), measured \(delayAt). \(speed), measured \(speedAt)"
        case (let delay?, nil): return "\(delay), measured \(delayAt). \(noSpeed(network.speed))"
        case (nil, let speed?): return "\(speed), measured \(speedAt)"
        case (nil, nil): return "The delay and the speed were not measured"
        }
    }

    static func noSpeed(_ speed: CLISpeedInfo) -> String { speed.cachedAt == nil ? "No speed test yet" : "The speed test gave no number" }

    private static func routerRows(_ network: CLINetworkBlock?, _ home: ThingsHome, onlyLooks: Bool) -> [NetRow] {
        guard let network else { return [notRead("router", .device(.router), "Router", home, .map)] }
        if network.mesh.state == "blind" || network.mesh.nodes.isEmpty {
            if onlyLooks {
                let isSeen = network.latency.gatewayMS != nil, ip = network.dns.routerIP
                return [NetRow(id: "router", sign: .device(.router), title: ip.isEmpty ? "Router" : "Router at \(ip)", text: isSeen ? "Mini Host sees the router, not what is behind it." : "", state: isSeen ? .init(word: "Up", tone: .ok) : .init(word: "Not read", tone: .muted))]
            }
            if network.mesh.isNotSetUp { return [NetRow(id: "router", sign: .device(.router), title: "Router", text: "", state: .init(word: "Not set up", tone: .muted))] }
            // The reader asks one fixed address, so silence says nothing about the router of this home.
            guard network.latency.gatewayMS != nil, !network.mesh.isNotRead else { return [NetRow(id: "router", sign: .device(.router), title: "Router", text: "", state: .init(word: "Not read", tone: .muted))] }
            let text = "Mini Host sees the router, not what is behind it."
            return [NetRow(id: "router", sign: .device(.router), title: "Router", text: text, state: .init(word: "Not connected", tone: .muted))]
        }
        return network.mesh.nodes.map(point)
    }

    private static func point(_ node: CLIMeshNode) -> NetRow {
        let isRouter = node.role == "root", isWired = node.backhaul == "wired"
        // The answer also says "5G wireless" when the router gave no word about a cable. So only a cable is told.
        let text = isRouter ? "Main router" : isWired ? "By cable to the router" : node.rssiDBM.map { "\($0) dBm to the router" } ?? "Its link to the router was not read"
        let state: NetRow.State = !node.online ? .init(word: "No answer", tone: .warn) : node.isWeak ? .init(word: "Weak signal", tone: .warn) : .init(word: NetPage.count(node.onlineClients, "device"), tone: .ok)
        let bars = node.online && !isWired ? node.signalGrade.flatMap { ["weak": 1, "fair": 2, "good": 3, "excellent": 4][$0] } : nil
        return NetRow(id: "point:\(node.id)", sign: .device(isRouter ? .router : .mesh), title: node.alias, text: text, bars: bars, state: state)
    }

    /// The state of the tunnel is read. Its names come from a fixed list in the Go reader, so that one leads here is a guess.
    private static func route(_ one: (name: String, tunnel: CLITunnelInfo)) -> NetRow {
        let isUp = one.tunnel.state == "up"
        return NetRow(id: "route:\(one.name)", sign: .internet, title: one.name, text: "A guess: the tunnel \(one.tunnel.name) leads here", state: .init(word: isUp ? "Tunnel up" : "Tunnel down", tone: isUp ? .ok : .warn))
    }

    /// The ports of this Mac with this reach that no site leads to.
    private static func ports(_ home: ThingsHome, _ reach: String) -> [Thing] {
        let used = Set(sites(home).flatMap { $0.needs ?? [] })
        return home.of("port").filter { $0.said("reach") == reach && !used.contains($0.id) }.sorted { ($0.whole("port") ?? 0, $0.id) < ($1.whole("port") ?? 0, $1.id) }
    }
    private static func sites(_ home: ThingsHome) -> [Thing] { home.of("site").filter { !["tailnet", "this_mac"].contains($0.said("reach")) } }

    private static func port(_ port: Thing) -> NetRow {
        let number = port.whole("port").map { "Port \($0), " } ?? "", isOpen = port.said("reach") == "internet"
        return NetRow(id: port.id, sign: .port(port.name), title: number + PortRows.name(port), text: isOpen ? "A guess: the internet can reach it" : "A guess: everyone at home can use it. The router was not asked", state: .init(word: isOpen ? "Open" : "Home only", tone: .muted), opens: .ports)
    }

    /// `names`: the public names of the tunnels, in small letters. A site with such a name stands only once: here when its certificate needs a look, else with its tunnel.
    private static func ways(_ home: ThingsHome, _ network: CLINetworkBlock?, _ names: Set<String>, hasTunnels: Bool, onlyLooks: Bool, _ now: Date) -> ([NetRow], folded: [NetRow], String) {
        guard let answer = home.answers[.ports] else { return ([notRead("ways", .unknown, "Ways in", home, .ports)], [], "") }
        let needsLook = { (site: Thing) in site.fact("days_left")?.look(now: now) != nil }
        let sites = sites(home).filter { needsLook($0) || !names.contains($0.name.lowercased()) }, ports = ports(home, "internet")
        // First what needs a look, then what the internet may reach.
        let order = { (site: Thing) in (needsLook(site) ? 0 : 1, site.said("reach") == "internet" ? 0 : 1, site.name) }
        var rows = sites.sorted { order($0) < order($1) }.map { row($0, now) } + ports.map(port)
        let tunnels = names.filter { name in !sites.contains { $0.name.lowercased() == name } }.count
        // A file that could not be read may hold more sites. Without any row, the row below says it about the ports.
        let isNone = rows.isEmpty && tunnels == 0, hidden = ["ports of other", "the macOS firewall"] + (isNone ? ["some ports"] : []) + (names.isEmpty ? [] : ["names of a tunnel"])
        let missed = answer.gaps.filter { gap in !hidden.contains { gap.what.hasPrefix($0) } }
        if isNone {
            // No reader asks the router what it lets in, so "none" is never said. Without its helper the list of tunnels is empty too.
            let unread = [network?.tunnels.contains { $0.source == "cloudflare-tunnel-run" } == true ? (network?.unnamedTunnels.isEmpty == true ? nil : "the names of a tunnel") : hasTunnels ? "the tunnels" : nil, missed.isEmpty ? nil : "all sites", "what the router lets in"].compactMap { $0 }
            rows = [NetRow(id: "ways", sign: .unknown, title: PortRows.sawAll(answer) ? "No way in was seen, but not all was read" : "The ports of this Mac were not read", text: "Not read: \(unread.joined(separator: ", "))\(hasTunnels || onlyLooks ? "" : ". \(NotSetUp.word): the tunnels")", opens: .ports)]
            if onlyLooks, unread.count == 1, PortRows.sawAll(answer) { rows = [NetRow(id: "ways", sign: .unknown, title: "No way in was seen", text: "Nobody asked the router what it lets in", opens: .ports)] }
        }
        let gaps = missed.map { NetRow(id: "gap:\($0.what)", sign: .unknown, title: $0.what.prefix(1).uppercased() + $0.what.dropFirst(), text: $0.why, state: .init(word: "Not read", tone: .muted)) }
        // Many small ones must not stand as large as a way in.
        let small = gaps.filter { row in ["Sites with no name", "The certificate of", "What answers behind"].contains { row.title.hasPrefix($0) } }, isMany = small.count > 1
        rows += isMany ? gaps.filter { !small.contains($0) } : gaps
        let counts = [(tunnels, "name of a tunnel"), (sites.count, "site"), (ports.count, "port")].filter { $0.0 > 0 }.map { $0.0 > 1 && $0.1.hasPrefix("name") ? "\($0.0) names of tunnels" : NetPage.count($0.0, $0.1) }.joined(separator: ", ")
        return (rows, isMany ? small : [], counts + (sites.contains { $0.whole("days_left") != nil } ? ". The ring counts the days of a certificate" : ""))
    }

    private static func row(_ site: Thing, _ now: Date) -> NetRow {
        let fact = site.fact("days_left"), days = site.whole("days_left"), look = fact?.look(now: now)
        // A certificate is most often good for 90 days, so that is a full ring.
        let sign = days.map { days in NetRow.Sign.ring(days: max(0, days), part: min(1, max(0, Double(days) / 90)), isLow: look != nil) } ?? .unknown
        guard let fact, let days, let look else {
            let help = NetHelp(button: "Try It", title: "Try \(site.name) from outside", text: "Open this address on a phone without Wi-Fi. Mini Host asks no service outside your home, so it cannot know the answer.", copy: "https://\(site.name)")
            return NetRow(id: site.id, sign: sign, title: site.name, text: "A guess: nobody has tried it from outside yet", help: isName(site.name) ? help : nil)
        }
        return NetRow(id: site.id, sign: sign, title: site.name, text: ends(fact, days, look), help: fix(site.name, fact))
    }

    private static func ends(_ fact: ThingFact, _ days: Int, _ look: String) -> String {
        if days < 0 || look.contains("has ended") { return "The certificate has ended" }
        guard days >= 2 else { return "The certificate ends in less than 2 days" }
        guard let at = JobRunFormatting.parseDate(fact.at) else { return "The certificate had \(days) days left when it was read" }
        let out = DateFormatter()
        out.locale = Locale(identifier: "en_US_POSIX")
        out.dateFormat = "d MMMM"
        // Only whole days were read, so the date can be one day later.
        return "The certificate ends about \(out.string(from: at + Double(days) * 86400))"
    }

    private static func fix(_ host: String, _ fact: ThingFact) -> NetHelp {
        let port = fact.source.split(separator: ":").last.flatMap { UInt16($0) }
        let see = isName(host) ? port.map { "echo | openssl s_client -connect 127.0.0.1:\($0) -servername \(host) 2>/dev/null | openssl x509 -noout -dates" } : nil
        return NetHelp(button: "Show How to Fix", title: "The certificate of \(host)", text: "A program renews it by itself. Mini Host does not know why this did not happen.", steps: [
            "Look at the log of the program that renews it. Often that is the web server, such as Caddy.",
            "Most often the internet has to reach port 80 or 443 of this Mac for it. Look if the router still sends them here.",
            "Start that program again. It then asks for a new certificate.",
        ] + (see == nil ? [] : ["This line shows the dates of the certificate that this Mac gives now:"]), copy: see)
    }

    /// Only such a name goes into a line that a person copies into Terminal.
    private static func isName(_ host: String) -> Bool { host.range(of: "\\A[A-Za-z0-9][A-Za-z0-9.-]{0,252}\\z", options: .regularExpression) != nil }
}

extension String {
    /// Text of others, as the readers of things clean it.
    func tidy(_ most: Int) -> String {
        var out = String.UnicodeScalarView()
        for scalar in unicodeScalars.prefix(most * 4) where out.count <= most {
            switch scalar.properties.generalCategory {
            case .control, .lineSeparator, .paragraphSeparator: if scalar.properties.isWhitespace { out.append(" ") }
            case .format, .privateUse, .unassigned: break
            default: out.append(scalar)
            }
        }
        let text = String(out).trimmingCharacters(in: .whitespaces)
        return out.count > most || unicodeScalars.count > most * 4 ? String(String.UnicodeScalarView(text.unicodeScalars.prefix(most))) + "..." : text
    }
}

extension Thing {
    func whole(_ name: String) -> Int? { if case .number(let value) = fact(name)?.value { return Int(exactly: value) } else { return nil } }
    func said(_ name: String) -> String { if case .text(let value) = fact(name)?.value { return value } else { return "" } }
}

extension ThingsHome {
    public func of(_ kind: String) -> [Thing] { if case .found(let list) = list(kind, from: .ports) { return list } else { return [] } }
    func isOld(_ part: HomePart, _ now: Date) -> Bool { tracks[part]?.at != nil && tracks[part]?.isGood(now: now) == false }
    /// The name that a reader gave to this Mac, else the one that macOS gives to the app.
    func name(of mac: String) -> String { things.first { $0.id == Thing.thisMac && $0.name != "This machine" }?.name ?? mac }
}
