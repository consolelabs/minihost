import Foundation

/// An app on the shelf under a machine.
public struct HomeApp: Equatable, Sendable, Identifiable {
    public private(set) var name: String, symbol: String, hue: AppSection
    /// Its name without the settings of the host. Logos, links and the page of the web server go by it, whatever its title says.
    public let own: String
    /// The last check of it did not pass.
    public internal(set) var isSick: Bool
    /// Where it answers on this Mac. Without one nobody checked it.
    var ports: Set<Int> = []
    /// One short line that says what it is for. Empty when nobody here knows it.
    public private(set) var purpose = ""
    /// Its key, when a press on its row opens it.
    public internal(set) var opens: String?
    public var id: String { own }
    /// An address keeps its globe.
    let isAddress: Bool
    /// What stands behind it, for its logo: the names of its services, the labels of their jobs and what the CLI saw of them.
    private(set) var services: [String] = [], jobs: [String] = [], evidence: LogoEvidence?
    /// Its name on the map. An app with the same name can stand on another machine.
    public func key(on id: String) -> String { "app:\(own)@\(id)" }

    /// `sign` is the word for it in the settings of the host.
    private static let looks: [(words: [String], sign: String, symbol: String, hue: AppSection, purpose: String)] = [
        (["photo", "immich"], "photos", "photo.fill", .needsYou, "Keeps your photos"), (["postgres", "database", "sql", "mysql"], "database", "cylinder.split.1x2.fill", .network, "Keeps the data of other services"),
        (["home assistant", "homeassistant", "hass"], "home", "house.fill", .home, "Runs your smart home"), (["family assistant", "assistant family"], "assistant", "bubble.left", .network, "The assistant of the family"), (["assistant"], "assistant", "bubble.left", .network, "Your assistant"),
        (["solar"], "solar", "sun.max", .needsYou, "Reads the solar panels"), (["ollama", "model"], "model", "sparkle", .home, "AI model on this Mac"), (["ssh"], "terminal", "terminal", .setup, "Sign in from another Mac"),
        (["orca"], "gear", gear, .setup, "Your chats and agents"), (["runnerpool"], "checks", "line.3.horizontal", .needsYou, "Runs the checks of your code"), (["1password", "1p"], "key", "key", .setup, "Gives jobs their passwords"), (["secret"], "key", "key", .setup, "Keeps your passwords"),
        (["file", "smb"], "files", "folder.fill", .jobs, "Shares your files"), (["backup", "restic"], "backup", "externaldrive.fill", .overview, "Keeps your backups"), (["wiki", "note"], "notes", "book.fill", .setup, "Keeps your notes"),
        (["caddy"], "web", "globe", .overview, "Opens your web addresses"), (["tunnel"], "web", "globe", .overview, "Opens this Mac to the internet"), (["build", "runner"], "build", "wrench.adjustable.fill", .needsYou, "Builds your code"),
    ]
    private static let gear = "gearshape"
    /// The name of the whole product, for a sentence. The logo comes from `SignCatalog.logo(of:)`.
    var product: String { own.lowercased() == "1password connect" ? "1Password" : own }
    static let signs = Dictionary(looks.map { ($0.sign, (symbol: $0.symbol, hue: $0.hue)) }) { one, _ in one }

    /// For a sentence: what the person calls it, else its proper name in the list of signs. "home-assistant" is Home Assistant.
    func title(_ logos: SignCatalog) -> String { name != own || isAddress ? name : logos.title(ofProgram: own) ?? name }

    /// Services that have a tile and no logo. Only these whole names have it on the other pages: a process "photoanalysisd" is not Photos.
    static func known(_ name: String) -> HomeApp? { titles[name.lowercased()] == nil ? nil : HomeApp(name) }
    /// Their proper names.
    static let titles = ["photos": "Photos", "immich": "Immich", "home assistant": "Home Assistant", "home-assistant": "Home Assistant", "homeassistant": "Home Assistant", "hass": "Home Assistant"]

    init(_ name: String, symbol: String? = nil, isSick: Bool = false) {
        // A word counts from its start: "Models" is a model, and "Profile" is no file. A globe is an address, whatever its name says.
        let low = " " + name.lowercased().split { !$0.isLetter && !$0.isNumber }.joined(separator: " "), look = symbol == nil ? Self.looks.first { $0.words.contains { low.contains(" \($0)") } } : nil
        (isAddress, own, self.name, self.symbol, hue, self.isSick, purpose) = (symbol != nil, name, name, symbol ?? look?.symbol ?? Self.gear, look?.hue ?? .setup, isSick, look?.purpose ?? "")
    }

    /// What the host says comes before what the name says. An unknown sign is the gear.
    mutating func take(_ told: CLIService) {
        if !services.contains(told.name) { services.append(told.name) }
        if !jobs.contains(told.ownerJob) { jobs.append(told.ownerJob) }
        evidence = evidence ?? told.evidence
        if let title = told.title?.shown(max: 40), !title.isEmpty { name = title }
        if let line = told.line?.shown(max: 60), !line.isEmpty { purpose = line }
        if let sign = told.sign, !sign.isEmpty { (symbol, hue) = Self.signs[sign].map { ($0.symbol, $0.hue) } ?? (Self.gear, .setup) }
    }

    /// Logos stand first and gears last, because a gear says the least.
    func rank(_ logos: SignCatalog) -> Int { { $0?.picture ?? $0?.app ?? $0?.file?.path }(logos.logo(of: .service(self)).sign) != nil ? 0 : symbol == Self.gear ? 2 : 1 }
}

/// One thing of the home: a sign on the map, and a row in the list. Both show the same facts.
public struct HomeItem: Equatable, Sendable, Identifiable {
    /// Where it stands: at the top, in the rows of the home, or away beside the internet.
    public enum Part: Sendable { case router, point, server, home, away }
    public enum Ask: Sendable { case kind, mine }

    public let id: String
    public var name: String, sign: DeviceShape.Sign, part = Part.home
    /// Of the dot at the word.
    public var light = DeviceShape.Light.up, word = "Up"
    /// A third line on the map: the other private networks that it is in.
    public var more = ""
    /// Of its word, see `brief`.
    var short: String?
    /// The other place that it stands in, as the person said. Empty at home.
    public internal(set) var place = ""
    /// Not read any more, so it is paler.
    public var isOld = false
    /// The person asks what stops with it.
    var isOut = false
    public var ask: Ask?, look: String?, apps: [HomeApp] = [], detail = "", hangsOn = HomeItem.guess
    static let guess = "Router, a guess"
    /// What it is, when its word and its name do not say it. The word beside the dot is always a state.
    public var kind: String?
    /// Nobody said yet what it is.
    var isNameless = false
    /// The machines of a tile.
    public var holds: [String] = []
    var first = Date.distantPast, isSteady = true, thing: Thing?

    public var shape: DeviceShape { DeviceShape(sign) }
    public var opacity: Double { isOld || isOut ? 0.5 : 1 }
    /// Of the dot on the map: gray for what stops.
    public var dot: DeviceShape.Light { isOut ? .off : light }
    /// For VoiceOver.
    public var spoken: String { ([name, kind ?? "", word, more, place.isEmpty ? "" : "in \(place)"] + (apps.isEmpty ? [] : ["runs \(apps.map { $0.isSick ? "\($0.name), which needs a look" : $0.name }.joined(separator: ", "))"])).filter { !$0.isEmpty }.joined(separator: ", ") }
}

extension String {
    /// A text from another device: one line, not endless, and no invisible signs that turn the words around. As `clean` in the reader `inside`.
    func shown(max: Int = 60) -> String {
        var out = ""
        for sign in unicodeScalars.prefix(max * 8) { // one letter can carry thousands of accents
            switch sign.properties.generalCategory {
            case .control, .spaceSeparator, .lineSeparator, .paragraphSeparator: out += " "
            case .format where sign.value == 0x200C || sign.value == 0x200D: out.unicodeScalars.append(sign) // they join letters and emoji
            case .format, .unassigned, .privateUse: break
            default: out.unicodeScalars.append(sign)
            }
        }
        out = out.split(separator: " ").joined(separator: " ")
        return out.count > max ? "\(out.prefix(max))..." : out
    }
}

extension Thing {
    /// Its words can be shown. The ID stays, because it is only compared.
    var shown: Thing {
        let title = name.shown(), facts = facts?.map { fact -> ThingFact in
            var value = fact.value
            if case .text(let text) = value { value = .text(text.shown(max: 200)) }
            return ThingFact(value: value, sure: fact.sure, maxAge: fact.maxAge, look: fact.look?.shown(max: 300), name: fact.name, source: fact.source, at: fact.at, unit: fact.unit)
        }
        return Thing(id: id, kind: kind, name: title.isEmpty ? "No name" : title, on: on, needs: needs, facts: facts)
    }
    func text(_ name: String) -> String? {
        switch fact(name)?.reading { case .sure(.text(let v)), .guess(.text(let v)): v; default: nil }
    }
    func number(_ name: String, now: Date = .distantPast) -> Double? {
        guard let fact = fact(name), now == .distantPast || !fact.isOld(now: now) else { return nil }
        switch fact.reading { case .sure(.number(let v)), .guess(.number(let v)): return v; default: return nil }
    }
    func flag(_ name: String) -> Bool? { if case .sure(.bool(let v)) = fact(name)?.reading { v } else { nil } }
}

/// Everything that stands on Home, in the order in which it came. The same answers give the same order.
public struct HomeRows: Equatable, Sendable {
    public private(set) var items: [HomeItem] = []
    /// Silent for 14 days, and what the person said is not theirs.
    public private(set) var gone: [HomeItem] = [], notMine: [HomeItem] = []
    /// Kinds of what the scan found and the map does not draw.
    public private(set) var others: [String] = []
    /// The router said who hangs on it, with the login of its owner.
    public private(set) var isConnected = false
    /// What the question "From the internet" could not ask, nil with a router that is connected.
    private(set) var notAsked: String?
    /// The same machines and the same sentence as on the page Machines.
    let count: MachineCount
    var router: HomeItem? { items.first { $0.part == .router } }

    public init(_ home: ThingsHome, told: ThingsTold, map: CLITopologyReport?, logos: SignCatalog = .empty, now: Date) {
        let (joined, by) = Self.linked(home.things.map(\.shown), lost: home.lost.filter { !$0.isGone(now: now) }.map(\.thing.shown))
        let machines = Machine.all(home, told, now: now), its = Dictionary(machines.map { ($0.thing.id, $0) }) { one, _ in one }
        count = MachineCount(home, machines, now: now)
        var all = joined
        // It is there before any reader answers.
        if !all.contains(where: { $0.id == Thing.thisMac }) { all.append(Thing(id: Thing.thisMac, kind: "machine", name: ThisMac.name, on: nil, needs: nil, facts: nil)) }
        let found = Set(home.answers[.found]?.things.map(\.id) ?? [])
        let foundAt = home.tracks[.found]?.at, isFoundGood = home.tracks[.found]?.isGood(now: now) == true
        let mesh = map?.network.flatMap { ["ok", "degraded"].contains($0.mesh.state) && !$0.mesh.nodes.isEmpty ? $0.mesh : nil }
        isConnected = mesh != nil
        let isNotSetUp = map?.network?.mesh.isNotSetUp == true, onlyLooks = map?.isWithoutSettings == true
        let isMeshRead = map?.network.map { !$0.mesh.isNotRead } ?? false
        if !isConnected { notAsked = onlyLooks ? "Mini Host sees the router, and does not ask it for its ways in." : isNotSetUp ? "The router is not set up, so nobody asked it for its ways in." : isMeshRead ? "The router is not connected, so nobody asked it for its ways in." : "The router was not read, so nobody knows its ways in." }

        func add(_ thing: Thing, seen: Date?, isLost: Bool = false) {
            let said = told.things[thing.id]
            guard var item = Self.item(thing, its[thing.id], told: said?.kind, isHeard: isFoundGood && found.contains(by[thing.id] ?? thing.id), now: now) else {
                if thing.id.hasPrefix("machine:") { others.append(thing.kind) } // not a port, a site or a copy
                return
            }
            if let seen, item.id != Thing.thisMac {
                (item.isOld, item.light, item.look) = (true, .off, nil)
                item.word = "Seen \(HomeWords.day(seen, now: now))"
                if isLost, item.part == .router { (item.light, item.word) = (.warn, "No answer") }
            }
            if said?.isMine == false {
                (item.word, item.light) = ("Not yours", .off)
                return notMine.append(item)
            }
            if said?.isMine == true || seen != nil, item.ask == .mine { item = item.asksKind() }
            if item.part == .router, item.light != .warn, !item.isOld { (item.light, item.word) = isConnected || onlyLooks && map?.network?.latency.gatewayMS != nil ? (.up, "") : (.off, onlyLooks ? "Not read" : isNotSetUp ? "Not set up" : isMeshRead ? "Not connected" : "Not read") }
            items.append(item)
        }
        for thing in all { add(thing, seen: !isFoundGood && found.contains(thing.id) ? foundAt : nil) }
        let named = Set(all.compactMap { $0.text("tailscale_name")?.lowercased() })
        // A machine of the settings stands there already, also when the network is silent about it.
        for (old, thing) in home.lost.map({ ($0, $0.thing.shown) }) where !all.contains(where: { $0.id == thing.id }) && !(by.values.contains(thing.id) || old.isGone(now: now) && !named.isDisjoint(with: Self.hosts(thing))) {
            let isHidden = told.things[thing.id]?.isMine == false
            if old.isGone(now: now), !isHidden, var item = Self.item(thing, nil, told: told.things[thing.id]?.kind, isHeard: false, now: now) {
                (item.word, item.light, item.isOld, item.ask) = ("Gone since \(HomeWords.day(old.at, now: now))", .off, true, nil)
                gone.append(item)
            } else if !old.isGone(now: now) || isHidden { add(thing, seen: old.at, isLost: isFoundGood) }
        }
        // The files keep only the ID of a hidden thing. It needs its way back also while no scan sees it.
        for id in told.things.keys.sorted() where told.things[id]?.isMine == false && !notMine.contains(where: { $0.id == id }) {
            notMine.append(HomeItem(id: id, name: "Hidden thing", sign: .any, light: .off, word: "Not yours", detail: String(id.trimmingPrefix("machine:")).shown(), hangsOn: ""))
        }
        // The reader `found` calls that thing a router to which this Mac sends its traffic. Without it nobody read the link of this Mac.
        if router == nil, let this = items.firstIndex(where: { $0.id == Thing.thisMac }) { items[this].hangsOn = HomeItem.guess }
        // The internet is up, so something leads there, also before the scan names it.
        if router == nil, map?.network?.wan.state == "up" { items.append(HomeItem(id: "router", name: "Router", sign: .router, part: .router, light: isConnected ? .up : .off, word: "", hangsOn: "Internet")) }
        // The name that the router gives its main point, as on the page Network. The one of its model is too long for the map.
        if let name = mesh?.nodes.first(where: { $0.role == "root" })?.alias.shown(), !name.isEmpty, let at = items.firstIndex(where: { $0.part == .router }) { items[at].name = name }
        if let mesh, let point = Self.point(mesh.nodes.filter { $0.role != "root" }) { items.append(point) }
        if let this = items.firstIndex(where: { $0.id == Thing.thisMac }) {
            items[this].apps = Self.apps(map, logos)
            if case .found(let vms) = home.list("vm", from: .inside) { items[this].detail = "\(vms.count) virtual machine\(vms.count == 1 ? "" : "s")" }
        }
        for thing in all where thing.kind == "cluster" && told.things[thing.id]?.isMine != false {
            let its = items.indices.filter { items[$0].thing?.on == thing.id }
            for i in its { items[i].hangsOn = thing.name }
            if let one = HomeItem.cluster(thing, its.map { items[$0] }) { items.append(one) }
        }
        // A machine has a word for its trouble, the same as on the page Machines.
        for i in items.indices where items[i].look != nil { (items[i].light, items[i].word) = (.warn, its[items[i].id].map(\.status).flatMap { [.warn, .err].contains($0.tone) ? $0.word : nil } ?? "Needs a look") }
        items.sort { ($0.id != Thing.thisMac ? 1 : 0, $0.isSteady ? 0 : 1, $0.first, $0.id) < ($1.id != Thing.thisMac ? 1 : 0, $1.isSteady ? 0 : 1, $1.first, $1.id) }
    }

    /// Nil for what the map does not draw. `isHeard`: the last scan heard it. Without that and without a state nobody knows that it is up.
    private static func item(_ thing: Thing, _ machine: Machine?, told: String?, isHeard: Bool, now: Date) -> HomeItem? {
        var item = HomeItem(id: thing.id, name: thing.name, sign: .any, light: isHeard ? .up : .off, word: isHeard ? "Up" : "Not read")
        item.thing = thing
        // An ID of the settings has no dot and no colon. Such machines stand first, so a new thing comes after them.
        let isOurs = thing.id.hasPrefix("machine:") && !["machine:this", "machine:gateway"].contains(thing.id) && !thing.id.dropFirst(8).contains { ".:".contains($0) }
        item.first = isOurs ? .distantPast : JobRunFormatting.parseDate(thing.text("first_seen")) ?? .distantPast
        (item.isSteady, item.look) = (thing.hasSteadyID, look(thing, now: now))
        item.detail = [thing.text("maker"), thing.text("model")].compactMap { $0 }.joined(separator: " ")
        if let machine { (item.name, item.look, item.kind, item.isNameless) = (machine.name, machine.look, machine.mac, machine.isNew || machine.isUnknown) }
        switch thing.kind {
        case "machine" where thing.id == Thing.thisMac, "computer" where thing.id == Thing.thisMac:
            (item.sign, item.hangsOn, item.light, item.word) = (machine?.sign ?? .mini, "Router", .up, "Up")
            if thing.name == "This machine" { item.name = ThisMac.name }
        case "router": (item.sign, item.part, item.hangsOn) = (.router, .router, "Internet")
        case "nas":
            (item.sign, item.kind) = (.nas, "Storage box")
            if thing.text("services")?.contains("smb") == true { item.apps = [HomeApp("Files")] }
        case "ups":
            (item.sign, item.hangsOn) = (.ups, "")
            let onBattery = thing.fact("on_battery").flatMap { $0.isOld(now: now) ? nil : thing.flag("on_battery") }
            (item.light, item.word) = onBattery.map { $0 ? (.warn, "On battery") : (.up, "On mains power") } ?? (.off, "Not read")
            if onBattery == true, let left = thing.number("minutes_left", now: now) { item.detail = ["About \(Int(left)) minutes left", item.detail].filter { !$0.isEmpty }.joined(separator: ", ") }
            // Its reader failed after a good answer, so this is from before.
            if let machine, machine.isPale { (item.light, item.isOld, item.word, item.look) = (.off, true, "Seen \(HomeWords.day(machine.at, now: now))", nil) }
        case "hub": item.sign = .hub
        case "machine", "computer":
            if let alive = thing.flag("alive") { // a rented server: another service heard it
                (item.sign, item.part, item.hangsOn, item.kind) = (.vps, .server, "Internet", "Rented server")
                (item.light, item.word) = alive ? (.up, "Up") : (.warn, "Down")
                let isOld = thing.fact("alive")?.isOld(now: now) == true
                if isOld || machine?.isPale == true { (item.light, item.isOld, item.word, item.look) = (.off, true, isOld && !alive ? "Not read" : machine?.status.word ?? "Not read", nil) }
                return item
            }
            item.sign = machine?.sign ?? thing.sign(told: told, name: thing.name) ?? .any
            if machine?.isNew == true { (item.light, item.word, item.ask) = (.busy, "Is it yours?", .mine) }
            else if let machine, machine.isOurs { (item.light, item.word) = ([.ok: .up, .muted: .off][machine.status.tone] ?? .warn, machine.status.word) }
            else if machine?.isUnknown == true, isHeard { item = item.asksKind() }
        default: return nil
        }
        return item
    }

    /// Why it needs a look. The disk and the virtual machines of this Mac stand on no page of their own, so this Mac says it for them.
    static func look(_ thing: Thing, in all: [Thing], now: Date) -> String? {
        look(thing, now: now) ?? (thing.id == Thing.thisMac ? all.lazy.filter { $0.on == Thing.thisMac && ["vm", "gpu", "volume"].contains($0.kind) }.compactMap { look($0, now: now) }.first : nil)
    }
    private static func look(_ thing: Thing, now: Date) -> String? { thing.facts?.lazy.filter { $0.name != "first_seen" }.compactMap { $0.look(now: now) }.first }

    private static func apps(_ map: CLITopologyReport?, _ logos: SignCatalog) -> [HomeApp] {
        var out: [HomeApp] = []
        // One that nobody asked is neither running nor broken. It stands among what was not read, by the errors of the map.
        for one in map?.services ?? [] where one.notRead != true {
            let new = HomeApp(HumanNaming.serviceTitle(one.name).shown())
            let i = out.firstIndex { $0.own == new.own } ?? out.endIndex
            if i == out.endIndex { out.append(new) }
            out[i].take(one)
            out[i].isSick = out[i].isSick || !one.healthy
            out[i].ports.insert(one.port)
        }
        return (0 ... 2).flatMap { rank in out.filter { $0.rank(logos) == rank } }
    }

    /// All Wi-Fi points are one sign. Which device hangs on which point nobody knows.
    private static func point(_ nodes: [CLIMeshNode]) -> HomeItem? {
        guard let one = nodes.first else { return nil }
        var item = HomeItem(id: "point", name: nodes.count == 1 ? one.alias.shown() : "\(nodes.count) Wi-Fi points", sign: .mesh, part: .point)
        let away = nodes.filter { !$0.online }.count, devices = nodes.map(\.onlineClients).reduce(0, +)
        item.detail = nodes.count == 1 ? "Wi-Fi point" : nodes.map { $0.alias.shown() }.joined(separator: ", ")
        if away > 0 { (item.light, item.word) = (.warn, nodes.count == 1 ? "Away" : "\(away) of \(nodes.count) \(away == 1 ? "is" : "are") away") }
        else if nodes.contains(where: { $0.isWeak }) { (item.light, item.word) = (.warn, "Weak signal") }
        else if devices > 0 { item.word = "\(devices) device\(devices == 1 ? "" : "s")" }
        // 0 can also mean that the router did not list them, so then it is only "Up".
        return item
    }

    static func hosts(_ thing: Thing) -> [String] { (thing.text("host_name") ?? "").components(separatedBy: ", ").compactMap { $0.split(separator: ".").first?.lowercased() } }

    /// A machine of the settings and the thing on the network with its name are one, as `Link` in the CLI does it. A name that two have links nothing.
    /// `by`: the ID that the network has for a machine of the settings.
    /// `lost`: what the last scan did not see. A laptop that is away keeps the name that it gave.
    static func linked(_ things: [Thing], lost: [Thing] = []) -> (things: [Thing], by: [String: String]) {
        var all = things, by: [String: String] = [:]
        for mine in things {
            guard let name = mine.text("tailscale_name")?.lowercased(), things.filter({ $0.text("tailscale_name")?.lowercased() == name }).count == 1 else { continue }
            let near = (things + lost).filter { $0.text("tailscale_name") == nil && hosts($0).contains(name) }
            guard near.count == 1, near[0].id != Thing.thisMac, let i = all.firstIndex(where: { $0.id == mine.id }) else { continue }
            let known = Set((mine.facts ?? []).map(\.name))
            all[i].facts = (mine.facts ?? []) + (near[0].facts ?? []).filter { !known.contains($0.name) }
            all.removeAll { $0.id == near[0].id }
            by[mine.id] = near[0].id
        }
        return (all, by)
    }
}

extension HomeItem {
    func asksKind() -> HomeItem {
        var item = self
        (item.ask, item.name, item.sign, item.light, item.isNameless) = (.kind, thing?.name ?? name, .any, .off, true)
        if !isOld { item.word = "Which one is it?" }
        return item
    }
}
