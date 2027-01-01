import Foundation

extension HomePart {
    /// The other machines, as `minihost fleet status` saved them. An older CLI does not have it.
    public static let machines = Self(rawValue: "machines")
}

extension ThingsHome {
    /// The list of virtual machines of this Mac can miss some.
    var missesMachines: Bool { answers[.inside]?.gaps.contains { $0.what.contains("virtual machines") } == true }
}

/// One machine in the list of the page Machines.
public struct MachineRow: Equatable, Sendable, Identifiable {
    public enum Tone: Sendable { case ok, warn, err, muted }

    public let id, name, detail, word: String
    public let tone: Tone, sign: DeviceShape.Sign, isRented: Bool
    /// It was not read lately. Then it is paler.
    public let isPale: Bool

    /// A fresh "Down" and an old one differ only by their colour.
    public var spoken: String { [name, word, isPale && word == "Down" ? "old" : "", detail].filter { !$0.isEmpty }.joined(separator: ", ") }
}

/// The page Machines, tab All, as plain words. It is computed each time from what was read, and never stored.
public struct MachinesPage: Sendable {
    public let state: PageState
    /// In the order of the boards.
    public let atHome: [MachineRow], rented: [MachineRow]
    /// Under the title.
    public let words: String
    /// The line above the list, when a part of the page was not read.
    public let trouble: (lead: String, text: String)?
    let home: ThingsHome, now: Date, machines: [Machine]

    /// - Parameter jobs: how many jobs this Mac has, nil when nobody read them.
    public init(home: ThingsHome, told: ThingsTold, jobs: Int?, now: Date) {
        let needs = PageState.machinesNeeds + (home.readers.contains(.machines) ? [.machines] : [])
        (self.home, self.now) = (home, now)
        state = PageState.of(needs: needs, home: home, asked: told.hasLookedAround, now: now)
        machines = Machine.all(home, told, now: now)
        let counted = MachineCount(home, machines, now: now), count = counted.total == 0 ? "No machine was read." : counted.words + "."
        let all = machines.map { (row: $0.row(jobs: jobs), rank: $0.rank) }.sorted { ($0.rank, $0.row.name, $0.row.id) < ($1.rank, $1.row.name, $1.row.id) }.map(\.row)
        (atHome, rented) = (all.filter { !$0.isRented }, all.filter(\.isRented))
        switch state {
        case .invite, .noHelper: (words, trouble) = ("", nil)
        case .noAnswer: (words, trouble) = ("", ("Nothing was read.", home.reason(needs)))
        case .firstScan: (words, trouble) = ("Looking around. Nothing is changed", nil)
        case .old(let at, _): (words, trouble) = ("All of this is from \(Self.when(at, now)), \(Self.age(at, now)) old", nil)
        case .onlyThisMac(let at), .fresh(let at): (words, trouble) = (count + " Checked \(Self.when(at, now))", nil)
        case .partial(let at, let failed):
            let names = HostReads.joined(failed.map { [.found: "the home network", .inside: "the inside of this Mac", .copies: "the backups", .machines: "the other machines"][$0] ?? $0.rawValue })
            let isMany = failed.count > 1 || failed == [.copies] || failed == [.machines]
            (words, trouble) = (count + (all.isEmpty ? "" : " Checked \(Self.when(at, now))"), (names.prefix(1).uppercased() + names.dropFirst() + (isMany ? " were" : " was") + " not read.", home.reason(failed)))
        }
    }

    /// The picked row. Without one the first that needs a look, else this Mac.
    public func picked(_ id: String?) -> MachineRow? {
        let all = atHome + rented
        return all.first { $0.id == id } ?? all.first { $0.tone == .warn || $0.tone == .err } ?? all.first
    }

    public func row(_ id: String) -> MachineRow? { (atHome + rented).first { $0.id == id } }

    public func panel(_ id: String) -> MachinePanel? { machines.first { $0.thing.id == id }.map { $0.panel(home) } }

    static func when(_ at: Date, _ now: Date) -> String { HumanNaming.dayOrTime(iso(at), now: now) }
    /// "3 hours". A minute is the least, because this is said only of something that is not new.
    static func age(_ at: Date, _ now: Date) -> String { HumanNaming.ago(iso(min(at, now - 60)), now: now).replacingOccurrences(of: " ago", with: "") }
    /// A copy is told with its minute, so its age counts from there: "05:50" is 2 hours old at 07:50.
    static func copyAge(_ at: Date, _ now: Date) -> String {
        func minute(_ date: Date) -> Date { Date(timeIntervalSince1970: (date.timeIntervalSince1970 / 60).rounded(.down) * 60) }
        return age(minute(at), minute(now))
    }
    /// For what was read at that time, and not lately. A reader that worked then and did not tell it gives no time.
    static func notRead(since at: Date?, _ now: Date) -> String { at.map { "Not read since \(when($0, now))" } ?? "Not read" }
    /// Text of others: no control bytes, no marks that turn the direction, and cut in the middle, so that the end can still tell two names apart.
    static func clean(_ text: String, _ limit: Int) -> String {
        let hidden: Set<Unicode.GeneralCategory> = [.control, .format, .lineSeparator, .paragraphSeparator]
        let scalars = Array(text.unicodeScalars)
        // One hidden mark stays: the one that joins two emoji to one.
        func isEmoji(_ at: Int) -> Bool { scalars.indices.contains(at) && (scalars[at].value == 0xFE0F || scalars[at].value > 0xFF && scalars[at].properties.isEmoji) }
        let shown = scalars.indices.filter { !hidden.contains(scalars[$0].properties.generalCategory) || scalars[$0].value == 0x200D && isEmoji($0 - 1) && isEmoji($0 + 1) }
        // A letter can carry thousands of accents, so each one has a limit too.
        let all = String(String.UnicodeScalarView(shown.map { scalars[$0] })).map { String(String.UnicodeScalarView($0.unicodeScalars.prefix(12))) }
        return all.count <= limit ? all.joined() : all.prefix(limit * 3 / 5).joined() + "..." + all.suffix(limit * 2 / 5).joined()
    }
    static func name(_ text: String, _ limit: Int) -> String {
        let name = clean(text, limit).trimmingCharacters(in: .whitespacesAndNewlines)
        return name.isEmpty ? "No name" : name
    }
    private static func iso(_ at: Date) -> String { ISO8601DateFormatter().string(from: at) }
}

extension Thing {
    /// What the person said, what the reader said, the number of the Mac, or its name. Nil when none of them says it.
    func sign(told: String?, name: String, model: String? = nil) -> DeviceShape.Sign? {
        if let told, let sign = HomeAct(rawValue: told)?.sign ?? DeviceShape.Sign(rawValue: told) { return sign }
        if let sign = DeviceShape.Sign(rawValue: kind) ?? MacModel.what(text("model") ?? model)?.sign { return sign }
        let low = name.lowercased()
        return ["macbook", "laptop"].contains(where: low.contains) ? .book : low.contains("mac mini") ? .mini : nil
    }

    func isGuess(_ name: String) -> Bool { if case .guess? = fact(name)?.reading { true } else { false } }
}

extension ThingsHome {
    /// The drawing and the model of a machine of the settings, for the machine button and its menu. The model is empty when nobody read it.
    public func face(of node: String, told: ThingsTold, now: Date) -> (sign: DeviceShape.Sign, model: String) {
        let isThis = node == JobNode.mini.id, id = isThis ? Thing.thisMac : "machine:\(node)"
        guard let machine = Machine.all(self, told, now: now).first(where: { $0.thing.id == id }) else { return isThis ? (ThisMac.name.hasPrefix("MacBook") ? .book : .mini, ThisMac.name) : (.any, "") }
        let mac = MacModel.what(machine.thing.text("model") ?? machine.near?.text("model"))?.name
        return (machine.sign, mac ?? (isThis ? ThisMac.name : machine.isRented ? "Rented server" : MachinesPage.clean(machine.model, 40)))
    }
}

/// How many machines there are and how they are, in one sentence for every page.
struct MachineCount: Equatable, Sendable {
    let total: Int, bad: Set<String>, isFine: Bool, words: String
    /// "4 machines, 1 not known": the ones that the person knows, and the others apart.
    let counted: String

    /// `nodes`: Home and the page Machines show only what a reader saw. A sentence about all machines also counts a machine of the settings that nobody saw yet.
    /// "All fine" only when each of them is up now, and every reader that sees machines gave a good answer.
    init(_ home: ThingsHome, _ machines: [Machine], nodes: NodeJobs? = nil, now: Date) {
        let readers = PageState.machinesNeeds + (home.readers.contains(.machines) ? [.machines] : []), unknown = machines.filter { $0.isUnknown || $0.isNew }.count
        let unseen = nodes?.unseen(in: machines) ?? 0, known = machines.count - unknown + unseen
        (total, bad) = (machines.count + unseen, Set(machines.filter { [.warn, .err].contains($0.status.tone) }.map(\.thing.id)))
        isFine = total > 0 && unseen == 0 && unknown == 0 && machines.allSatisfy { $0.status.tone == .ok } && readers.allSatisfy { home.tracks[$0]?.isGood(now: now) == true }
        counted = [known > 0 ? HomeWords.many(known, "machine", "machines") : "", unknown > 0 ? "\(unknown) not known" : ""].filter { !$0.isEmpty }.joined(separator: ", ")
        words = !bad.isEmpty ? "\(HomeWords.many(bad.count, "machine needs", "machines need")) a look" : counted + (isFine ? ", all fine" : "")
    }
}

/// What Home and Machines say of one thing: its name, its sign, its state.
/// One machine with what was read of it: a thing, and for a machine of the config also the thing on the home network with its name.
struct Machine: Sendable {
    static let unknown = "Which one is it?"

    let thing: Thing, near: Thing?, isNearNow: Bool, isRented: Bool, isKnown: Bool
    /// What the person said that it is.
    let told: String?
    /// It came in the last day, and the person did not say yet if it is theirs.
    let isNew: Bool
    /// Why it needs a look, as a reader says it.
    let look: String?
    /// It is in the config: this Mac asks it, or somebody else speaks about it.
    let isOurs: Bool
    /// Why it was not read, as the reader says it.
    let why: String?
    /// False when the inside of this Mac was not read lately.
    let isInsideGood: Bool
    /// The newest answer that has it, and if that is too old.
    let at: Date, isPale: Bool, now: Date
    let vms: [Thing], canMiss: Bool

    static func all(_ home: ThingsHome, _ told: ThingsTold, now: Date) -> [Machine] {
        let lost = home.lost.filter { !$0.isGone(now: now) }
        var things = home.things
        things += lost.map(\.thing).filter { old in !things.contains { $0.id == old.id } }
        things.removeAll { told.things[$0.id]?.isMine == false }
        let ours = Set(home.answers[.machines]?.things.map(\.id) ?? [])
        // The same link as `machines.Link` in the CLI, because here each reader has its own answer: one name, one thing on each side. It is a guess.
        func near(_ name: String?) -> [Thing] {
            guard let name = name?.lowercased() else { return [] }
            return things.filter { !ours.contains($0.id) && ($0.text("host_name") ?? "").components(separatedBy: ", ").contains { $0.prefix { $0 != "." }.lowercased() == name } }
        }
        let names = things.filter { ours.contains($0.id) }.compactMap { $0.text("tailscale_name")?.lowercased() }
        var links: [String: Thing] = [:]
        for thing in things where ours.contains(thing.id) {
            guard let name = thing.text("tailscale_name")?.lowercased(), names.filter({ $0 == name }).count == 1 else { continue }
            let there = near(name)
            if there.count == 1, there[0].id != Thing.thisMac { links[thing.id] = there[0] }
        }
        let linked = Set(links.values.map(\.id)), vms = home.list("vm", from: .inside)
        return things.compactMap { thing in
            let word = told.things[thing.id]?.kind, isOurs = ours.contains(thing.id)
            guard ["machine", "computer", "nas", "hub", "ups"].contains(thing.kind), !linked.contains(thing.id) else { return nil }
            let near = links[thing.id], ids = [thing.id, near?.id]
            let parts = home.answers.filter { $0.value.things.contains { ids.contains($0.id) } }.keys.compactMap { home.tracks[$0] }
            let isNearNow = near.map { there in home.tracks[.found]?.isGood(now: now) == true && home.answers[.found]?.things.contains { $0.id == there.id } == true } ?? false
            let at = parts.compactMap(\.at).max() ?? lost.first { $0.thing.id == thing.id }?.at ?? now
            let gaps = isOurs ? home.answers[.machines]?.gaps ?? [] : []
            let whys = ["The state", "The saved answer", "The last sign of life", "All but the state"].compactMap { what in gaps.first { $0.what == "\(what) of \(thing.name)" }?.why }
            // Only Watchkeeper speaks about a rented server.
            let isRented = isOurs && (thing.fact("alive") != nil || whys.contains { $0.contains("Watchkeeper") }), isInsideGood = home.tracks[.inside]?.isGood(now: now) == true
            let isKnown = isOurs || word != nil || thing.id == Thing.thisMac || thing.kind != "machine" || thing.flag("known") == true
            let isNew = ["machine", "computer"].contains(thing.kind) && !isOurs && thing.id != Thing.thisMac && thing.hasSteadyID && told.things[thing.id] == nil && thing.fact("first_seen")?.look != nil
            var guests: [Thing] = [], canMiss = false
            if thing.id == Thing.thisMac {
                switch isInsideGood ? vms : .notRead {
                case .notRead: canMiss = true
                case .nothing: canMiss = home.missesMachines
                case .found(let list): (canMiss, guests) = (home.missesMachines, list.sorted { ($1.number("memory") ?? 0, $0.name) < ($0.number("memory") ?? 0, $1.name) })
                }
            }
            return Machine(thing: thing, near: near, isNearNow: isNearNow, isRented: isRented, isKnown: isKnown, told: word, isNew: isNew, look: HomeRows.look(thing, in: things, now: now), isOurs: isOurs, why: whys.first?.replacingOccurrences(of: "`", with: ""), isInsideGood: isInsideGood, at: at, isPale: !parts.contains { $0.isGood(now: now) }, now: now, vms: guests, canMiss: canMiss)
        }
    }

    var isThisMac: Bool { thing.id == Thing.thisMac }
    /// The name that it gives itself, else the one of the settings. "Something new" is a name that Mini Host made.
    var name: String {
        if isNew { return "New machine" }
        if isThisMac, thing.name == "This machine" { return ThisMac.name }
        let name = (near.flatMap { $0.isGuess("name") ? nil : $0.text("name") } ?? thing.name).shown()
        return name.isEmpty ? "No name" : name
    }
    /// It answers, and neither it nor the person says what it is.
    var isUnknown: Bool { !isKnown && sign == .any }
    /// What it is, when its sign does not say it.
    var mac: String? { MacModel.what(thing.text("model") ?? near?.text("model")).flatMap { $0.sign == .any || $0.sign == .mini && $0.name != "Mac mini" ? $0.name : nil } }

    /// The order of the boards.
    var rank: Int { isThisMac ? 0 : [.nas: 2, .book: 3, .ups: 4, .hub: 5][sign] ?? 1 }

    var sign: DeviceShape.Sign {
        if isRented { return .vps }
        if isNew { return .any }
        if let sign = thing.sign(told: told, name: name, model: near?.text("model")) { return sign }
        // Only a laptop tells its load over SSH, and only a Mac runs jobs of the Hub.
        return thing.fact("load") != nil ? .book : isThisMac || thing.fact("runner_state") != nil ? .mini : .any
    }

    /// A UPS says new numbers each minute, so an old one is not shown.
    func power(_ name: String) -> Double? { thing.fact(name)?.isOld(now: now) == false ? thing.number(name) : nil }
    var isMemoryFull: Bool { isInsideGood && ["memory_room", "memory_free"].contains { thing.fact($0)?.look(now: now) != nil } }
    var isOnBattery: Bool { thing.flag("on_battery") == true }

    /// The Hub says that it sleeps, and something on the home network answers with its name.
    var disagree: Bool { thing.text("state") == "away" && thing.text("reason") == "hub_not_connected" && !isStale && isNearNow }
    /// The word about it is older than its limit.
    var isStale: Bool { (thing.fact("state") ?? thing.fact("alive"))?.isOld(now: now) == true }
    /// When it last gave an answer of its own. The time of the reader is not that. Watchkeeper gives the time of its try for a server that it never heard.
    var heard: Date? {
        if thing.fact("alive") != nil, why != nil { return nil }
        let own = ["alive", "load", "cores", "disk_used", "memory_free", "virtual_machines", "runner_state", "runner_disk", "running_jobs"] + (thing.text("state") == "up" ? ["state"] : [])
        return own.compactMap { JobRunFormatting.parseDate(thing.fact($0)?.at) }.max()
    }

    var status: (word: String, tone: MachineRow.Tone, isPale: Bool) {
        if isRented {
            guard let alive = thing.flag("alive") else { return ("Not read", .muted, true) }
            // The time of the word is when the server was last heard. That is a time for "Up", and never for "Down".
            if isStale || isPale { return (alive ? heard.map { "Up at \(MachinesPage.when($0, now))" } ?? "Not read" : "Down", .muted, true) }
            return (alive ? "Up" : "Down", alive ? .ok : .err, false)
        }
        if isOurs {
            if isStale, isNearNow { return ("Up", .ok, false) }
            if isStale || isPale { return (heard.map { "Seen \(MachinesPage.age($0, now)) ago" } ?? "Not read", .muted, true) }
            switch thing.text("state") {
            case "up": return ("Up", .ok, false)
            case "away": return ("Asleep", .muted, false)
            case "old": return ("No answer", .warn, true)
            case "refused": return ("Refused", .warn, true)
            case nil where isNearNow: return ("Up", .ok, false)
            default: return ("Not read", .muted, true)
            }
        }
        if isPale { return ("Seen \(MachinesPage.age(at, now)) ago", .muted, true) }
        if isNew { return ("Is it yours?", .muted, false) }
        if isUnknown { return (Self.unknown, .muted, false) }
        if isMemoryFull { return ("Memory is full", .warn, false) }
        if look != nil, sign != .ups { return ("Needs a look", .warn, false) }
        switch sign {
        case .ups:
            guard let fact = thing.fact("on_battery"), !fact.isOld(now: now), let isOut = thing.flag("on_battery") else { return ("Not read", .muted, false) }
            return (isOut ? "On battery" : "On mains power", isOut ? .warn : .ok, false)
        default: return ("Up", .ok, false)
        }
    }

    /// What it said about itself. The maker in a hardware address is only a guess, so it is not here.
    var model: String { [mac, ["maker", "model"].compactMap { name in thing.isGuess(name) ? nil : thing.text(name) }.joined(separator: " ")].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ") }

    func row(jobs: Int?) -> MachineRow {
        let (word, tone, isPale) = status
        return MachineRow(id: thing.id, name: name, detail: MachinesPage.clean(detail(jobs), 120), word: word, tone: tone, sign: sign, isRented: isRented, isPale: isPale)
    }

    private func detail(_ jobs: Int?) -> String {
        if isThisMac {
            let guests = vms.isEmpty ? nil : "\(vms.count)\(canMiss ? " or more" : "") virtual \(vms.count == 1 && !canMiss ? "machine" : "machines")"
            return [jobs.map(JobHealth.jobs), guests].compactMap { $0 }.joined(separator: ", ")
        }
        if isOurs {
            let facts = [thing.number("disk_used").map { "Disk \(Int($0))% full" }, thing.number("running_jobs").map { "\(JobHealth.jobs(Int($0))) running" }].compactMap { $0 }.joined(separator: ", ")
            let seen = heard.map { "Seen \(MachinesPage.when($0, now))" } ?? why?.components(separatedBy: ", ")[0] ?? ""
            return facts.isEmpty || seen.isEmpty ? facts + seen : "\(facts). \(seen)"
        }
        if isUnknown || isNew { return thing.text("address").map { "\($0) answers on your network" } ?? "" }
        if sign == .ups { return [power("minutes_left").map { "\(Int($0)) \($0 == 1 ? "minute" : "minutes")\(isOnBattery ? " left" : "")" }, power("charge").map { "\(Int($0))% charged" }].compactMap { $0 }.joined(separator: ", ") }
        return [sign == .nas ? "Storage box" : "", model].filter { !$0.isEmpty }.joined(separator: ", ")
    }
}
