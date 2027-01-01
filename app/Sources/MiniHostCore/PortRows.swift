import Foundation

/// The page "Ports on this Mac", opened from Network.
public enum PortRows {
    private static let reaches: [(reach: String, title: String, text: String)] = [
        ("internet", "Open to the internet", "A guess: the internet can reach it"),
        ("home", "Open to your home", "A guess: everyone at home can use it"),
        ("tailnet", "Open to your VPN", "A guess: everyone in your VPN can use it"),
        ("this_mac", "Only this Mac", "It answers only programs on this Mac"),
    ]

    public static func page(_ home: ThingsHome, _ book: PortBook = PortBook(), problem: String? = nil, asked: Bool, now: Date) -> NetPage {
        let ports = home.of("port"), counted = ports.isEmpty ? "No open port found" : NetPage.count(ports.count, "open port")
        let isNone = ports.isEmpty && home.answers[.ports].map(sawAll) == true
        var page = WaysIn.frame("Ports on this Mac", home, needs: [.ports], asked: asked, now: now) { "\(ports.isEmpty && !isNone ? "Not read" : counted). Looked at \($0)" }
        if page.cover == nil, let problem { page.warning = .init(lead: "\(problem).", text: "A port that was new before is not marked any more.", button: nil) }
        guard page.cover == nil, let answer = home.answers[.ports] else { return page }
        let isOld = home.isOld(.ports, now), sites = home.of("site")
        if isNone, !isOld, let at = home.tracks[.ports]?.at { page.none = "Of all programs of your user, none listens. Looked at \(HumanNaming.dayOrTime(WaysIn.iso(at), now: now))." }
        let others = ports.filter { port in !reaches.contains { $0.reach == port.said("reach") } }
        page.groups = (reaches.map { kind in (kind.title, kind.text, ports.filter { $0.said("reach") == kind.reach }) } + [("Not known who can use it", "", others)]).compactMap { title, text, list in
            guard !list.isEmpty else { return nil }
            var group = WaysIn.group(title, NetPage.count(list.count, "port"), rows(list, text, sites, book, now), home, isOld ? .ports : nil, now)
            // Long, and nobody from outside gets to them. What a site leads to stays in sight.
            if title == "Only this Mac" {
                let used = group.rows.filter { !$0.text.hasPrefix(text) }.count, shown = max(used, 1)
                if group.rows.count > shown + 1 { group = NetGroup(title: title, detail: group.detail, rows: Array(group.rows.prefix(shown)), more: Array(group.rows.dropFirst(shown))) }
            }
            return group
        }
        let new = new(home, book)
        if !new.isEmpty { page.groups.insert(WaysIn.group("Needs a look", "\(new.count)", new.map(look), home, isOld ? .ports : nil, now), at: 0) }
        page.groups.append(NetGroup(title: "What Mini Host could not see", detail: "", rows: unseen(answer, home)))
        if page.none != nil { page.note = "So this page says \"none found\", it does not say \"safe\"." }
        return page
    }

    /// False when `lsof` failed or was cut short. Then an empty list is not "none".
    static func sawAll(_ answer: ThingsReport) -> Bool { !answer.gaps.contains { $0.what.hasPrefix("some ports of this user") } }

    static func name(_ port: Thing) -> String { let own = HumanNaming.programTitle(port.name); return own.prefix(1).uppercased() + own.dropFirst() }

    /// Before the ID of a port, for its row under "Needs a look".
    public static let look = "look:"

    /// The ports of the last answer that nobody called fine yet, each once.
    static func new(_ home: ThingsHome, _ book: PortBook) -> [Thing] {
        var told: Set<PortID> = []
        return home.of("port").filter { port in PortID(port).map { book.state(of: $0) == .new && told.insert(book.seen($0)?.id ?? $0).inserted } == true }.sorted { ($0.whole("port") ?? 0, $0.id) < ($1.whole("port") ?? 0, $1.id) }
    }

    /// One for each new port, for the number at Network and in the menu.
    public static func issues(_ home: ThingsHome, _ book: PortBook) -> [NetworkIssue] {
        new(home, book).map { look($0) }.map { NetworkIssue(id: $0.id, title: $0.title.tidy(200), text: "\($0.text).") }
    }

    /// The numbers of the ports that nobody called fine yet.
    public static func newNumbers(_ home: ThingsHome, _ book: PortBook) -> Set<Int> { Set(new(home, book).compactMap { $0.whole("port") }) }

    /// The port behind each of `issues`, by its id.
    public static func newIDs(_ home: ThingsHome, _ book: PortBook) -> [String: PortID] {
        Dictionary(new(home, book).compactMap { port in PortID(port).map { (look + port.id, $0) } }) { first, _ in first }
    }

    private static func starter(_ port: Thing) -> PortStarter { PortStarter(program: port.name, label: port.said("started_by")) }

    private static func look(_ port: Thing) -> NetRow {
        let number = port.whole("port") ?? 0, isOpen = port.said("reach") == "internet", starter = starter(port)
        return NetRow(id: look + port.id, sign: .port(port.name), title: "\(isOpen ? "The internet can reach" : "Everyone at home can use") \(name(port)) on this Mac",
                      text: "Port \(number) listens to \(isOpen ? "the internet" : "your home network"). \(starter.sentence(port.said("place"))). A guess: nobody tried it yet", help: starter.help(number, place: port.said("place")), action: PortID(port).map { .fine($0) })
    }

    /// Those with a site first, then by number.
    private static func rows(_ ports: [Thing], _ text: String, _ sites: [Thing], _ book: PortBook, _ now: Date) -> [NetRow] {
        let all = ports.map { port in (port, sites.filter { $0.needs?.contains(port.id) == true }) }
        let order = { (one: (Thing, [Thing])) in (one.1.isEmpty ? 1 : 0, one.0.whole("port") ?? 0, one.0.id) }
        return all.sorted { order($0) < order($1) }.map { port, sites in
            var row = NetRow(id: port.id, sign: .port(port.name), title: name(port), text: sites.isEmpty ? text : leads(sites), port: port.whole("port"))
            guard let id = PortID(port), let seen = book.seen(id) else { return row }
            if book.state(of: id) == .new {
                let day = Calendar.current.isDate(seen.first, inSameDayAs: now) ? "today" : "on \(HumanNaming.dayOrTime(WaysIn.iso(seen.first), now: now))"
                if sites.isEmpty { row = NetRow(id: row.id, sign: row.sign, title: row.title, text: starter(port).short(port.said("place")).map { "\($0), first seen \(day)" } ?? "First seen \(day)", port: row.port) }
                row.state = .init(word: "New", tone: .warn)
            } else if book.state(of: id) == .fine { row.help = starter(port).help(port.whole("port") ?? 0, place: port.said("place"), button: "Details...", back: id) }
            return row
        }
    }

    private static func leads(_ sites: [Thing]) -> String {
        let many = sites.count == 1 ? "One site" : sites.count == 2 ? "Two sites" : "\(sites.count) sites"
        let isOutside = sites.contains { $0.said("reach") == "internet" }
        return "\(many): \(sites.map(\.name).joined(separator: ", "))\(isOutside ? ". A guess: the internet can reach it" : "")"
    }

    private static func unseen(_ answer: ThingsReport, _ home: ThingsHome) -> [NetRow] {
        let admin = NetHelp(button: "Look with Your Password...", title: "Ports of the system and of other users", text: "macOS shows them only to the administrator. Copy this line and run it in Terminal. It only reads, and Mini Host does not see the answer.", copy: "sudo /usr/sbin/lsof -nP -iTCP -sTCP:LISTEN")
        var rows = [NetRow]()
        if let gap = answer.gaps.first(where: { $0.what.hasPrefix("some ports of this user") }) {
            rows.append(NetRow(id: "some", sign: .unknown, title: "Some ports of your user", text: gap.why))
        }
        if answer.gaps.contains(where: { $0.what.hasPrefix("ports of other") }) {
            rows.append(NetRow(id: "others", sign: .unknown, title: "Ports of the system and of other users", text: "macOS shows them only to the administrator", help: admin))
        }
        // No reader asks the router which ports it sends on, also not with its account.
        rows.append(NetRow(id: "router", sign: .device(.router), title: "What the router lets in", text: "Mini Host does not ask the router for it yet"))
        return rows
    }
}

extension NetRow {
    /// The last row of a long group.
    public init(more count: Int) { self.init(id: "more", sign: .none, title: "\(count) more", text: "They answer only programs on this Mac", link: "Show") }
}
