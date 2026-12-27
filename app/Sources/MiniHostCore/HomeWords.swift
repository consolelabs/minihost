import Foundation

/// What the person can press on Home. The words are those of the boards.
public enum HomeAct: String, Sendable, Identifiable {
    case ai, pc, server, other, mine, notMine, putBack, lookAround, tryAgain, lookAgain, stop
    public var id: String { rawValue }

    public var title: String {
        switch self {
        case .ai: "AI Computer"
        case .pc: "Small PC"
        case .server: "Server"
        case .other: "Something Else"
        case .mine: "Yes, It Is Mine"
        case .notMine: "Not Mine, Hide It"
        case .putBack: "Put It Back"
        case .lookAround: "Look for More at Home..."
        case .tryAgain: "Try Again"
        case .lookAgain: "Look Again"
        case .stop: "Stop"
        }
    }

    var sign: DeviceShape.Sign? { [.ai: .ai, .pc: .pc, .server: .vps, .other: .any][self] }

    /// Writes what the person said. False for a button that is not about a thing.
    public func tell(_ id: String, _ told: inout ThingsTold) -> Bool {
        var word = told.things[id] ?? ThingsTold.Word()
        switch self {
        case .ai, .pc, .server, .other: (word.kind, word.isMine) = (rawValue, true)
        case .mine: word.isMine = true
        case .notMine: word.isMine = false
        case .putBack: word.isMine = nil
        case .lookAround, .tryAgain, .lookAgain, .stop: return false
        }
        told.things[id] = word
        return true
    }
}

/// What is open on Home. It stays while the person looks at another page.
public struct HomeLook: Equatable, Sendable {
    public var picked: String? { didSet { moved = nil } }
    /// The private network that the map shows. Nil: the first one that is on.
    public var network: String?
    public var showsList = false { didSet { moved = nil } }
    /// The page "All groups" in place of the map. The list opens over both, so the switch leads back to where the person was.
    public var showsGroups = false { didSet { moved = nil } }
    public var mode = HomeMode.connections { didSet { moved = nil } }
    /// What the person moved last, and how all stood before it. It can go back until the next press.
    var moved: Moved?
    struct Moved: Equatable, Sendable { let text: String, order: [String]?, placed: [String: String]? }
    /// The list shows only these: the ID of a tile of the map, or of a row of HomeAlso.
    public var only: String?
    public init(picked: String? = nil, showsList: Bool = false, showsGroups: Bool = false, mode: HomeMode = .connections, only: String? = nil, opened: String? = nil) { (self.picked, self.showsList, self.showsGroups, self.mode, self.only, self.opened) = (picked, showsList, showsGroups, mode, only, opened) }
    /// The address that is open in the panel.
    public private(set) var opened: String?
    public mutating func openList() { (showsList, only) = (true, nil) }
    /// Where the person was: the map or "All groups".
    public mutating func goBack() { (showsList, only) = (false, nil) }
    /// The same press again closes the panel.
    public mutating func pick(_ id: String?) {
        if let id, id.hasPrefix(HomeNetworks.prefix) { (network, picked) = (String(id.dropFirst(HomeNetworks.prefix.count)), nil) } else { (picked, opened) = (picked == id ? nil : id, nil) }
    }
    public mutating func open(_ address: String) { opened = opened == address ? nil : address }

    /// `order`: what HomePage.order gives. It is only where a sign stands: no machine and no link changes.
    public mutating func move(_ name: String, to order: [String], _ told: inout ThingsTold) {
        moved = Moved(text: "\(name) stays here now", order: told.places, placed: told.placed)
        told.places = order
    }
    public mutating func putBack(_ told: inout ThingsTold) {
        if let moved { (told.places, told.placed) = (moved.order, moved.placed) }
        moved = nil
    }
}

public enum HomeWords {
    /// "07:43" today, "2 Dec" on another day, for the short word beside a lamp.
    static func day(_ date: Date, now: Date) -> String { HumanNaming.dayOrTime(iso(min(date, now)), now: now) }
    /// "07:43" today, "2 Dec 07:43" on another day. When the clock went back, a time of the future counts as now, so it never gives a wrong day.
    static func time(_ date: Date, now: Date) -> String {
        let at = min(date, now), clock = HumanNaming.clock(at), day = day(at, now: now)
        return day == clock ? clock : "\(day) \(clock)"
    }
    static func ago(_ date: Date, now: Date) -> String { HumanNaming.ago(iso(date), now: now) }
    private static func iso(_ date: Date) -> String { ISO8601DateFormatter().string(from: date) }
    static func many(_ count: Int, _ one: String, _ more: String) -> String { count == 1 ? "1 \(one)" : "\(count) \(more)" }

    /// "2 TVs, a printer and more".
    static func kinds(_ kinds: [String]) -> String {
        let names = ["tv": ("a TV", "TVs"), "speaker": ("a speaker", "speakers"), "printer": ("a printer", "printers"), "camera": ("a camera", "cameras")]
        let known = names.keys.sorted().compactMap { kind -> String? in
            let count = kinds.filter { $0 == kind }.count
            return count == 0 ? nil : count == 1 ? names[kind]!.0 : "\(count) \(names[kind]!.1)"
        }
        return known.joined(separator: ", ") + (kinds.contains { names[$0] == nil } && !known.isEmpty ? " and more" : "")
    }
}

/// The line at the bottom of the map.
public enum HomeFoot: Equatable, Sendable {
    case more(String)
    /// How many of the readers have ended, from 0 to 1.
    case looking(Double)
    case bar(String, HomeAct)
    /// The inside disk is too full. Show opens the card Storage of Setup.
    case disk(String)
}

/// The panel of one thing.
public struct HomePanel: Equatable, Sendable {
    public struct Line: Equatable, Sendable { public let name, value: String }
    /// A row with a value or an arrow. `isPicked` is nil in a list that is no choice.
    public struct Row: Equatable, Sendable, Identifiable {
        public let id, name: String
        public var detail = "", value = "", opens: String?, isPicked: Bool?
    }
    /// A small title with apps, rows or words below it.
    public struct Part: Equatable, Sendable, Identifiable {
        public let title, words: String, rows: [String], apps: [HomeApp], addresses: [HomeAddress], list: [Row]
        /// Stands beside the title.
        public let count: Int?
        /// How many stand there before "6 more" is pressed.
        public let limit: Int
        public var more: Int { max(0, max(rows.count, apps.count, list.count) - limit) }
        public var id: String { title }
        init(_ title: String, words: String = "", rows: [String] = [], apps: [HomeApp] = [], addresses: [HomeAddress] = [], list: [Row] = [], count: Int? = nil, limit: Int = .max) {
            (self.title, self.words, self.rows, self.apps, self.addresses, self.list, self.count, self.limit) = (title, words, rows, apps, addresses, list, count, limit)
        }
    }
    /// Opens a page in the browser, says something, or picks another thing.
    public struct Button: Equatable, Sendable {
        public let title: String
        public var page: String?, says: String?, pick: String?
    }

    /// The machine that a service runs on.
    public struct Back: Equatable, Sendable { public let id, name: String }
    public internal(set) var back: Back?
    /// The private networks of a machine, below the other facts, and where it stands.
    public internal(set) var networks: [Line] = [], place: Place?, hint = ""
    /// The list of the private networks: no thing, so it has no drawing.
    public var isList: Bool { item.id == HomeNetworks.panelID }

    public let item: HomeItem, text: String, acts: [HomeAct], lines: [Line]
    /// The app that the panel is about. Its sign stands beside the name.
    public private(set) var app: HomeApp?, parts: [Part] = [], button: Button?

    init(_ item: HomeItem, app: HomeApp? = nil, text: String, parts: [Part] = [], lines: [Line] = [], button: Button? = nil) {
        (self.item, self.app, self.text, self.parts, self.lines, self.button) = (item, app, text, parts, lines, button)
        acts = []
    }

    static let hub = "Mini Host sees the hub, not what is behind it."

    /// The board WideRight. The app cannot take the login yet, so it has no button.
    static func router(_ item: HomeItem) -> HomePanel {
        HomePanel(item, text: "Mini Host sees the router, not what is behind it.", parts: [
            Part("With its account you also see", rows: ["Cable or Wi-Fi, for each thing", "Wi-Fi points, and who uses them", "Every way in from the internet"]),
            Part("Mini Host cannot", rows: ["Change a setting", "Show your password again"]),
        ])
    }

    /// A UPS that was on battery in its last answer. `since` is the first time that Mini Host saw it.
    static func battery(_ item: HomeItem, since: Date?, now: Date) -> HomePanel? {
        guard let thing = item.thing, let fact = thing.fact("on_battery"), thing.flag("on_battery") == true, let at = JobRunFormatting.parseDate(fact.at) else { return nil }
        // Of a time in the future nobody knows when it was.
        if fact.isOld(now: now) { return HomePanel(item, text: "It was on battery \(at > now ? "in the last read" : "at \(HomeWords.time(at, now: now))"). Nobody read it since.") }
        var out = item
        out.word = "On battery, seen since \(HomeWords.time(since ?? at, now: now))"
        let known = HomePanel(item, now: now).lines.filter { ["Charge", "Lasts"].contains($0.name) }
        return HomePanel(out, text: "", lines: known + [Line(name: "Read", value: HomeWords.time(at, now: now))])
    }

    init(_ item: HomeItem, now: Date) {
        let isMine = item.word != "Not yours", isGone = item.word.hasPrefix("Gone")
        let wasTold = item.ask == nil && [.home, .away].contains(item.part) && (item.thing?.kind == "machine" || item.thing?.kind == "peer" && [.pc, .ai, .vps].contains(item.sign) || item.sign == .any) && item.id != Thing.thisMac && item.thing?.text("state") == nil
        self.item = item
        acts = !isMine ? [.putBack] : isGone ? [] : item.ask == .mine ? [.mine, .notMine] : item.ask == .kind || wasTold ? [.ai, .pc, .server, .other, .notMine] : []
        parts = item.ask == .mine ? [Part("Until you say it", words: "Mini Host does not look into it.")] : item.apps.isEmpty ? [] : [Part("Runs here", apps: item.apps.map { app in var app = app; app.opens = app.key(on: item.id); return app }, count: item.apps.count)]
        switch isMine ? item.ask : nil {
        case .kind: text = "\(item.isOld ? "It" : "It answers, but it") does not say what it is. Pick one and the sign changes. Mini Host remembers it."
        case .mine:
            let what = "\(item.thing?.name.replacingOccurrences(of: "A ", with: "a ") ?? "")\(item.thing?.text("maker").map { " from \($0)" } ?? "")"
            text = "It came at \(HomeWords.time(item.first, now: now)). A guess: \(what)."
        case nil: text = item.look ?? (item.sign == .hub && !item.isOld && isMine ? Self.hub : "")
        }
        let names = [("address", "Address"), ("maker", "Maker"), ("model", "Model"), ("memory_free", "Memory free"), ("charge", "Charge"), ("minutes_left", "Lasts"), ("disk_used", "Disk full"), ("load", "Load")]
        lines = item.ask == .mine ? [] : (item.kind.map { [Line(name: "Kind", value: $0)] } ?? []) + names.compactMap { name, title in
            guard let fact = item.thing?.fact(name), !fact.isOld(now: now) else { return nil }
            let unit = fact.unit == "percent" ? "%" : fact.unit.map { " \($0)" } ?? ""
            switch fact.reading {
            case .sure(.text(let v)): return Line(name: title, value: v)
            case .guess(.text(let v)): return Line(name: title, value: "\(v), a guess")
            case .sure(.number(let v)): return Line(name: title, value: "\((v * 10).rounded() / 10)".replacingOccurrences(of: ".0", with: "") + unit)
            case .guess(.number(let v)): return Line(name: title, value: "About \(Int(v))\(unit)")
            default: return nil
            }
        }
    }
}

/// Computes the page once for each new answer and each press, not each time it is drawn.
public final class HomePages {
    private struct Key: Equatable { let things: ThingsHome, told: ThingsTold, map: CLITopologyReport?, track: ReadTrack?, look: HomeLook, logos: LogoChoices? }
    private var last: (key: Key, page: HomePage, at: Date)?
    /// How often it was computed.
    private(set) var count = 0

    public init() {}

    /// The words count minutes and the shortest limit of a fact is one minute, so a page is at most 10 s behind the clock.
    public func page(_ things: ThingsHome, told: ThingsTold, map: CLITopologyReport?, mapTrack: ReadTrack?, look: HomeLook, logos: SignCatalog = .empty, now: Date) -> HomePage {
        let key = Key(things: things, told: told, map: map, track: mapTrack, look: look, logos: logos.chosen)
        if let last, last.key == key, (0 ..< 10).contains(now.timeIntervalSince(last.at)) { return last.page }
        let page = HomePage(things, told: told, map: map, mapTrack: mapTrack, look: look, logos: logos, now: now)
        (last, count) = ((key, page, now), count + 1)
        return page
    }
}

/// Everything that the page Home shows. The view only draws it.
public struct HomePage: Sendable {
    public struct Group: Sendable, Identifiable {
        public let title: String, items: [HomeItem]
        public var id: String { title }
        /// More than one link is a guess, so the heading says it once for all of them.
        private let isGuessSaid: Bool
        /// The title has the count already.
        private let isCounted: Bool

        init(title: String, items: [HomeItem], isCounted: Bool = false) {
            (self.title, self.items, self.isCounted) = (title, items.map(\.listed), isCounted)
            isGuessSaid = !isCounted && items.filter { $0.hangsOn == HomeItem.guess }.count > 1
        }

        /// The count, and the guess. A link to the router that was read is named, or it would look like a guess too.
        public var detail: String {
            guard isGuessSaid else { return isCounted ? "" : "\(items.count)" }
            let read = items.filter { $0.hangsOn == "Router" }.map(\.name)
            return "\(items.count). Router links are a guess" + (read.isEmpty ? "" : ", except \(HostReads.joined(read))")
        }

        /// The column that says what it hangs on.
        public func link(_ item: HomeItem) -> String { isGuessSaid && item.hangsOn == HomeItem.guess ? "Router" : item.hangsOn }
    }

    /// Four questions leave room for half of the line. So it breaks between its two sentences.
    public var headLine: String { modes.count > 3 ? subtitle.replacingOccurrences(of: ". ", with: ".\n") : subtitle }
    public let state: PageState, rows: HomeRows, subtitle: String, foot: HomeFoot?, panel: HomePanel?, layout: HomeLayout
    /// Only this Mac: the card of WideMapOne stands under it.
    public let isOne: Bool
    /// The switch between map and list: when Home has more than this Mac, or something hidden that needs its way back.
    public let hasList: Bool
    public var showsList: Bool { hasList && wantsList }
    private let wantsList: Bool
    /// The questions that have an answer. The first three stand on the map as soon as one link was seen, and "Private networks" as soon as one was found.
    public let modes: [HomeMode], mode: HomeMode, marks: HomeMarks
    public var hasModes: Bool { modes.count > 1 }
    /// "All places" when the person said a second one, and the places that have no room.
    public let title: String, tile: HomeItem?
    /// What the map draws, and the card "Also at home" below it. A thing stands in one of the two.
    public let mapItems: [HomeItem], also: [HomeAlso]
    /// The machine with the gray field: the picked one, or the one that the picked service runs on.
    public let pickedOnMap: String?
    /// What the list is cut down to, nil when it shows all.
    public let only: (title: String, ids: Set<String>)?
    /// The cluster that the map shows from near.
    public let near: String?
    /// Of the machines, as the person put them.
    private let order: [String]?
    /// Its word and its lamp.
    public let internet: (word: String, light: DeviceShape.Light)

    /// `map` is the answer of `minihost topology`, which another store holds with its own track.
    public init(_ things: ThingsHome, told: ThingsTold, map: CLITopologyReport?, mapTrack: ReadTrack?, look: HomeLook = HomeLook(), logos: SignCatalog = .empty, now: Date) {
        var home = things
        var track = ThingsTrack(kept: JobRunFormatting.parseDate(map?.generatedAt))
        if let error = mapTrack?.error { track.end(error) }
        if mapTrack?.isReading == true { _ = track.start() }
        home.tracks[.map] = track
        home.clockIs(now)
        // The map is read without a question. It alone is no look around.
        let isInvited = !told.hasLookedAround && things.answers.isEmpty
        state = isInvited ? .invite : PageState.of(needs: PageState.homeNeeds, home: home, asked: told.hasLookedAround, now: now)

        var isOld = false, isOnlyMac = isInvited
        switch state {
        case .old: isOld = true
        case .onlyThisMac, .noAnswer, .noHelper, .invite: isOnlyMac = true
        case .firstScan, .partial, .fresh: break
        }
        rows = HomeRows(home, told: told, map: isOld || home.tracks[.map]?.isGood(now: now) == true ? map : nil, logos: logos, now: now)
        let hasMap = !isOld && home.tracks[.map]?.isGood(now: now) == true
        let networks = HomeNetworks(hasMap ? map?.network : nil, rows.items, told: told, now: now)
        // macOS can keep the network from the app while the settings or the router name more machines.
        let hasMore = rows.items.contains { $0.id != Thing.thisMac && $0.part != .router } || networks.peers.contains { !$0.place.isEmpty }
        if case .onlyThisMac = state, hasMore { isOnlyMac = false }
        isOne = isOnlyMac
        hasList = state != .noHelper && (!isOnlyMac && rows.items.count > 1 || !rows.gone.isEmpty || !rows.notMine.isEmpty)
        wantsList = look.showsList
        let showsList = hasList && look.showsList
        let router = rows.router, isLost = router?.isOld == true && home.lost.contains { $0.thing.id == router?.id }
        let isUp = map?.network?.wan.state == "up" && home.tracks[.map]?.isGood(now: now) == true
        var internet: (word: String, light: DeviceShape.Light) = isOld ? ("", .off) : isLost || !isUp ? ("Not known", .off) : ("Up", .up)

        var drawn = HomePlaces.put(rows.items, told) + networks.peers.filter { !$0.place.isEmpty }
        if isOld { drawn = drawn.map(\.faded) }
        let known = drawn, every = drawn + networks.peers.filter(\.place.isEmpty) + rows.gone + rows.notMine
        let links = HomeLinks(home, drawn, hasMap: hasMap, routes: hasMap ? map?.network?.publicNames ?? [] : [], isUp: internet.light == .up, now: now)
        let hasLinks = !(links.links.isEmpty && links.ways.isEmpty)
        modes = hasList && !isOnlyMac && !showsList ? [.connections] + (hasLinks ? [.stops, .internet] : []) + (networks.all.isEmpty ? [] : [.networks]) : []
        mode = modes.contains(look.mode) ? look.mode : .connections
        // The list opens over the map, and a tile of that question still finds its things there.
        let network = look.mode == .networks && !isOnlyMac ? networks.picked(look.network) : nil, places = HomePlaces(drawn)
        if let network, mode == .networks || look.only == HomeNetworks.away { drawn = networks.draw(drawn, in: network, now: now) }
        (title, tile) = (places.names.isEmpty ? "Home" : "All places", places.tile)
        var panel = isOne && !showsList ? nil : Self.panel(look.picked, every, links, mode, isOld: isOld, home, logos: logos, now: now)
        if let item = every.first(where: { $0.id == look.picked }), panel != nil {
            panel?.networks = networks.lines(item, now: now)
            panel?.place = isOld ? nil : HomePlaces.row(item, known, networks, told)
            let near = panel?.place?.value == HomePanel.Place.away ? networks.sameSpot(item, known) : []
            panel?.hint = near.isEmpty ? "" : "Seems to be in the same place as \(HostReads.joined(near))."
        }
        if panel == nil, mode == .networks, let network {
            let stage = HomeItem.map(drawn, places: places.names, order: nil)
            panel = networks.panel(network, known, drawn: Set(stage.flatMap { [$0.id] + $0.holds }), now: now)
        }
        self.panel = panel
        pickedOnMap = panel.flatMap { $0.isList ? nil : $0.back?.id ?? look.picked }
        let lab = mode == .connections && !isOld && !showsList && panel != nil ? drawn.first { $0.isCluster && ($0.id == look.picked || $0.holds.contains(look.picked ?? "")) } : nil
        let stand = { (all: [HomeItem]) in lab.map { lab in all.filter { $0.id == router?.id && lab.place.isEmpty } + lab.holds.compactMap { id in all.first { $0.id == id }?.inCluster } } ?? HomeItem.map(all, places: places.names, order: told.places) }
        let stage = stand(drawn)
        let isNear = panel != nil && !showsList, blocks = [(name: "Home", detail: "")] + places.shown.map { name in (name: name, detail: networks.through(known.filter { $0.place == name })) }
        var layout = lab != nil ? HomeLayout(cluster: stage) : isOne || places.names.isEmpty && mode != .networks ? HomeLayout(stage, isNear: isNear, isOne: isOne) : HomeLayout(stage, places: blocks, hasTile: places.tile != nil, isNear: isNear)
        if mode == .networks, let network { layout.light(networks.lit(drawn, in: network), isPale: !network.isOn) }
        (near, order) = (lab?.id, told.places)
        // On a page that is old as a whole nobody knows what is linked now.
        marks = isOld || isOne || showsList ? HomeMarks() : HomeMarks(links, mode, picked: panel == nil ? nil : look.picked, drawn, layout)
        layout.mark(marks, stage)
        if marks.out.contains(HomeLinks.internet) { internet.light = .off } // gray, as the dot of a machine that stops
        self.internet = internet
        for i in drawn.indices { drawn[i].isOut = drawn[i].isOut || marks.out.contains(drawn[i].id) }
        (self.layout, items, mapItems) = (layout, drawn, stand(drawn))
        // With places the question about networks needs all the room.
        also = isOne || lab != nil || mode == .networks && !places.names.isEmpty ? [] : HomeAlso.rows(drawn, onMap: mapItems + networks.peers, kinds: rows.others, home, isOld: isOld)
        only = (mapItems.map { ($0.id, $0.name, $0.holds) } + also.map { ($0.id, $0.title, $0.holds) } + [places.tile].compactMap { $0 }.map { ($0.id, $0.name, $0.holds) }).first { $0.0 == look.only && !$0.2.isEmpty }.map { ($0.1, Set($0.2)) }

        // Two or more places are counted, and a cluster has all its machines.
        let machines = known.filter { !$0.isCluster && !$0.isNameless && ([.home, .server].contains($0.part)) && ![.ups, .hub].contains($0.sign) }.count
        subtitle = Self.subtitle(state, rows, near: lab?.name, places: places.names.isEmpty ? nil : "\(places.names.count + 1) places, \(HomeWords.many(machines, "machine", "machines"))", isOne: isOne, isDown: [.silent, .noLink].contains(map?.network?.internet) && home.tracks[.map]?.isGood(now: now) == true, lostAt: isLost ? home.seen[router?.id ?? ""]?.at : nil, now: now)
        let isWaiting = !home.wanted.isEmpty || PageState.homeNeeds.contains { home.tracks[$0]?.track.isReading == true && $0 != .map }
        let notAsked = mode == .internet ? rows.notAsked : nil
        let back = look.moved.map { HomeFoot.bar($0.text, .putBack) }
        let disk = map?.disks.first { $0.volume == "/" && $0.isRead && $0.isFull }.map { HomeFoot.disk("\(home.macName ?? "This Mac"): the disk is \($0.usedPct)% full") }
        switch state {
        case .onlyThisMac where !isOne: foot = .bar("", .lookAgain)
        case .onlyThisMac: foot = disk
        case .invite, .noAnswer, .noHelper: foot = nil
        case .old where back != nil, .partial where back != nil, .fresh where back != nil: foot = back
        case .firstScan(let waiting): foot = .looking(1 - Double(waiting.count) / Double(PageState.homeNeeds.count))
        case .old: foot = isWaiting ? .bar("It looks again now", .stop) : .bar("", .lookAgain)
        case .partial(_, let failed): foot = .bar((notAsked.map { "\($0.prefix { $0 != "," }). " } ?? "") + Self.missing(failed, home, now: now), .tryAgain)
        case .fresh where mode == .stops && panel != nil: foot = nil
        case .fresh:
            if isLost, let seen = home.seen[router?.id ?? ""]?.at { foot = .bar("The machines still answer. What hangs on what is from \(HomeWords.time(seen, now: now))", .tryAgain) }
            else { foot = notAsked.map(HomeFoot.more) ?? disk } // only the page about the internet has the first one, and all others say the disk
        }
    }

    private static func panel(_ picked: String?, _ every: [HomeItem], _ links: HomeLinks, _ asks: HomeMode, isOld: Bool, _ home: ThingsHome, logos: SignCatalog, now: Date) -> HomePanel? {
        guard let picked else { return nil }
        var panel = Self.panel(picked, every, links, asks, isOld: isOld, home, logos: logos, now: now)
        if panel?.app != nil, let on = every.first(where: { one in one.apps.contains { $0.key(on: one.id) == picked } }) { panel?.back = HomePanel.Back(id: on.id, name: on.name) }
        return panel
    }

    private static func panel(_ picked: String, _ every: [HomeItem], _ links: HomeLinks, _ asks: HomeMode, isOld: Bool, _ home: ThingsHome, logos: SignCatalog, now: Date) -> HomePanel? {
        var item = every.first { $0.id == picked }, app: HomeApp?
        for one in every where item == nil {
            guard let its = one.apps.first(where: { $0.key(on: one.id) == picked }) else { continue }
            app = its
            let isRead = !isOld && !one.isOld && !its.ports.isEmpty
            item = HomeItem(id: picked, name: its.name, sign: .any, light: !isRead ? .off : its.isSick ? .warn : .up, word: !isRead ? "" : its.isSick ? "Needs a look" : "Running")
        }
        guard let item else { return nil }
        let isAsked = item.ask == .mine || every.first { $0.id == picked }.map { $0.word == "Not yours" || $0.word.hasPrefix("Gone") } == true
        let hasWay = links.ways.contains { $0.path.contains(picked) }
        if isOld, app != nil || asks != .connections { return HomePanel(item, app: app, text: "All of this is old. Nobody read what needs it now.") }
        switch asks {
        case .stops where !isAsked: return .stops(item, app, id: picked, links, logos: logos)
        case .internet where app != nil || hasWay: return WayIn.panel(item, app, id: picked, links, hasRouter: every.contains { $0.part == .router })
        case .connections, .stops, .internet, .networks:
            if let app { return .service(item, app, id: picked, links, now: now) }
            if item.isCluster, !isOld, item.word != "Not yours" { return .cluster(item, item.holds.compactMap { id in every.first { $0.id == id } }, now: now) }
            if item.part == .router, !item.isOld, ["Not connected", "Not read"].contains(item.word) { return .router(item) }
            return (item.sign == .ups ? HomePanel.battery(item, since: home.onBattery[picked], now: now) : nil) ?? HomePanel(item, now: now)
        }
    }

    /// The order when the person puts this machine down there: it takes the nearest place, and the others move up. Nil when nothing changes.
    public func order(moving id: String, to spot: HomeSpot) -> [String]? {
        let row = row(of: id), feet = row.compactMap { layout.places[$0]?.foot }
        guard let from = row.firstIndex(of: id), feet.count == row.count, let to = feet.indices.min(by: { hypot(feet[$0].x - spot.x, feet[$0].y - spot.y) < hypot(feet[$1].x - spot.x, feet[$1].y - spot.y) }) else { return nil }
        return order(moving: id, by: to - from)
    }
    /// The same without a pointer: so many places to the right, or to the left.
    public func order(moving id: String, by steps: Int) -> [String]? {
        var row = row(of: id)
        guard let from = row.firstIndex(of: id), steps != 0, row.indices.contains(from + steps) else { return nil }
        row.insert(row.remove(at: from), at: from + steps)
        return ThingsTold.places(row, in: order)
    }
    /// A machine moves only among those of its own place. To another place it goes with a word of the person.
    private func row(of id: String) -> [String] {
        let place = mapItems.first { $0.id == id }?.place
        return near == nil && !isOne ? mapItems.filter { $0.part == .home && $0.place == place }.map(\.id) : []
    }

    /// All things, in the state of the page.
    public let items: [HomeItem]

    /// The rows of the board WideMapList. A group without a row is not there.
    public var groups: [Group] {
        if let only, only.ids == Set(tile?.holds ?? []) { return Self.byPlace(items.filter { only.ids.contains($0.id) }) }
        if let only { return [Group(title: only.title, items: items.filter { only.ids.contains($0.id) }, isCounted: true)] }
        let out = items.filter { $0.part == .router } + items.filter { $0.part == .point }
        let all = [Group(title: "Way out", items: out), Group(title: "At home", items: items.filter { $0.part == .home && $0.place.isEmpty })] + Self.byPlace(items) + [Group(title: "Rented", items: items.filter { $0.part == .server }), Group(title: "Away", items: items.filter { $0.part == .away }),
                   Group(title: "Gone", items: rows.gone), Group(title: "Not yours", items: rows.notMine)]
        return all.filter { !$0.items.isEmpty }
    }

    private static func byPlace(_ items: [HomeItem]) -> [Group] { HomePlaces(items).names.map { name in Group(title: name, items: items.filter { $0.place == name }) } }

    private static func subtitle(_ state: PageState, _ rows: HomeRows, near: String?, places: String?, isOne: Bool, isDown: Bool, lostAt: Date?, now: Date) -> String {
        let at: Date
        switch state {
        case .firstScan: return "Looking around. Nothing is changed"
        case .noAnswer(let error): return HostReads.reason([error.kind])
        case .old(let from, _): return "All of this is from \(HomeWords.time(from, now: now)), \(HomeWords.ago(from, now: now).replacingOccurrences(of: " ago", with: " old"))"
        case .invite, .noHelper: at = now
        case .partial(let from, _), .onlyThisMac(let from), .fresh(let from): at = from
        }
        let seen = "Seen \(HomeWords.ago(at, now: now))"
        // One UPS on battery beside one that is not can also be a plug.
        let batteries = rows.items.filter { $0.sign == .ups }.compactMap(\.thing)
        if !batteries.isEmpty, batteries.allSatisfy({ $0.flag("on_battery") == true && $0.fact("on_battery")?.isOld(now: now) == false }) { return "The power is out. \(seen)" }
        if isOne {
            let apps = rows.items.first?.apps.count ?? 0
            return "This Mac\(apps == 0 ? "" : " and its \(HomeWords.many(apps, "app", "apps"))"). \(seen)"
        }
        if let lostAt { return "The router gives no answer since \(HomeWords.time(lostAt, now: now))" }
        if let near { return "\(near), near. \(seen)" }
        // The router, a Wi-Fi point, an app and the internet are no machines, and a cluster has them.
        let others = rows.items.filter { !$0.isOld && rows.count.bad.isDisjoint(with: [$0.id] + $0.holds) && ($0.light == .warn || $0.apps.contains(where: \.isSick)) }.count + (isDown ? 1 : 0)
        let new = rows.items.filter { $0.ask == .mine }.count
        if new > 0 { return "\(new == 1 ? "One new thing" : "\(new) new things"). \(seen)" }
        if others > 0 { return "\(HomeWords.many(others + rows.count.bad.count, "thing needs", "things need")) a look. \(seen)" }
        if let places, rows.count.bad.isEmpty { return "\(places). \(seen)" }
        return "\(rows.count.words). \(seen)"
    }

    /// Which part of the page is not new, in the words of the line above a page today.
    private static func missing(_ failed: [HomePart], _ home: ThingsHome, now: Date) -> String {
        let names: [HomePart: String] = [.found: "the home network", .ports: "the ports", .inside: "this Mac", .map: "the map"]
        let old = failed.compactMap { home.tracks[$0]?.at }.min()
        return "Mini Host could not read \(HostReads.joined(failed.compactMap { names[$0] }))." + (old.map { " The last answer is from \(HomeWords.time($0, now: now))" } ?? "")
    }
}

extension HomeItem {
    /// As a row of the list. The map says less: there the router has no word while it is fine, and a sign shows the kind.
    var listed: HomeItem {
        var item = self
        if part == .router, word.isEmpty, !isOld { item.word = light == .up ? "Up" : "Not read" }
        // A name such as "garage-ups", as the machine tells it.
        let kinds: [DeviceShape.Sign: String] = [.ups: "Power supply with a battery", .nas: "Storage box", .ai: "AI computer", .pc: "Small PC", .lab: "Cluster", .hub: "Smart home hub", .vps: "Rented server", .mini: "Mac mini", .book: "MacBook", .mesh: "Wi-Fi point"]
        if let kind { (item.detail, item.kind) = (detail.isEmpty ? kind : "\(kind), \(detail)", nil) }
        else if detail.isEmpty, name == name.lowercased(), !name.contains(" "), let kind = kinds[sign], kind != word { item.detail = kind }
        return item
    }

    /// On a page that is old as a whole: paler, and no word. The time stands at the top.
    var faded: HomeItem {
        var item = self
        (item.isOld, item.word, item.light, item.look) = (true, "", .off, nil)
        return item
    }
}
