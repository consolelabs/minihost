import Foundation

/// The page "All groups" on Home: nine groups, each with real numbers and one next step. Like HomePage it is computed each time and never stored.
/// What was not read is "Not read", never fine and never zero.
public struct HomeGroups: Equatable, Sendable {
    /// `CopyPage` and `AgentPageView` are there, so the two cards and their steps are too.
    public static let hasPages = true

    /// In the order of the board HomeAll.
    public enum Kind: String, CaseIterable, Sendable {
        case jobs, disks, network, machines, apps, web, ai, passwords, tools

        public var title: String {
            switch self {
            case .jobs: "Jobs"
            case .disks: "Disks and backups"
            case .network: "Network"
            case .machines: "Machines"
            case .apps: "Apps and services"
            case .web: "Web addresses"
            case .ai: "AI"
            case .passwords: "Passwords"
            case .tools: "Tools and updates"
            }
        }
    }

    public enum Part: String, CaseIterable, Sendable { case next = "Next steps", fine = "All fine", notRead = "Not read" }

    /// Where a step leads. Each one is a page or an action of today.
    public enum Goal: Equatable, Sendable {
        case row(AttentionRow), section(AppSection), setup(SetupRow.Card), devices(DevicesLook.Place), machine(String), panel(String), backups, list, agent, copy, refresh, again
    }

    public struct Step: Equatable, Sendable { public let title: String, goal: Goal }

    public struct Row: Equatable, Sendable, Identifiable {
        public let kind: Kind, words: String, part: Part, light: DeviceShape.Light, step: Step?
        /// A press on the words. The list of Machines is the only place of a thing that the person hid, so it opens in every state of the group.
        public let opens: Goal?
        /// Small pictures of what is inside, and how many more there are.
        public let signs: [DeviceShape.Sign], apps: [HomeApp], more: Int
        /// Something broke. A missing name or a missing backup is only a next step.
        public let hasFailed: Bool
        /// Rows of `AttentionList` that belong to this group. The sum over the groups is the number of the menu.
        public let waiting: Int
        /// The blue button.
        public fileprivate(set) var isMain = false
        public var id: String { kind.rawValue }
        public var title: String { kind.title }
        /// For VoiceOver.
        public var spoken: String { "\(title), \(words)" }
        /// The words, then without the last sentence, and so on. The view takes the first that fits, so no line ends in dots.
        public var lines: [String] {
            let all = words.components(separatedBy: ". ")
            return all.indices.reversed().map { all[...$0].joined(separator: ". ") }
        }
    }

    public struct Card: Equatable, Sendable, Identifiable {
        public let title, words, symbol: String, goal: Goal
        public var id: String { title }
    }

    public struct Group: Equatable, Sendable, Identifiable {
        public let title: String, rows: [Row]
        public var id: String { title }
    }

    public let rows: [Row], subtitle: String, cards: [Card]
    /// A part without a group is not there.
    public var parts: [Group] { Part.allCases.map { part in Group(title: part.rawValue, rows: rows.filter { $0.part == part }) }.filter { !$0.rows.isEmpty } }

    /// `page` is Home with the same answers. `reading`: the reads that run now, as for `MenuSentence`.
    public init(
        _ page: HomePage, home: ThingsHome, told: ThingsTold, reads: HostReads, reading: Set<HostPart> = [], nodes: NodeJobs, attention: AttentionList, needsYou: NeedsYouList,
        today: MenuPresentation, devices: DevicesRead, offlineSince: String? = nil, hasPages: Bool = HomeGroups.hasPages, now: Date
    ) {
        let facts = Facts(page, home: home, told: told, reads: reads, reading: reading, nodes: nodes, attention: attention, needsYou: needsYou, today: today, devices: devices, offlineSince: offlineSince, hasPages: hasPages, now: now)
        var rows = Kind.allCases.map(facts.row)
        if let first = rows.firstIndex(where: { $0.part == .next && $0.hasFailed }) { rows[first].isMain = true }
        self.rows = rows
        cards = hasPages ? (reads.onlyLooks ? [] : [
            Card(title: "Set up another Mac like this", words: "One file, without passwords", symbol: "macbook.and.iphone", goal: .copy),
        ]) + [
            Card(title: "Let an AI agent know this home", words: "It reads, you choose what", symbol: "sparkle", goal: .agent),
        ] : []

        let next = rows.filter { $0.part == .next }.count, unread = rows.filter { $0.part == .notRead }.count
        let steps = next == 0 ? "" : "\(HomeWords.many(next, "thing has", "things have")) a next step"
        let missing = unread == 0 ? "" : "\(HomeWords.many(unread, "group was", "groups were")) not read"
        let words = [steps, missing].filter { !$0.isEmpty }
        let seen = facts.at.map { ". Seen \(HomeWords.ago($0, now: now))" } ?? ""
        subtitle = (words.isEmpty ? "Nothing waits for you" : words.joined(separator: ", ") + (next + unread < rows.count ? ", the rest is fine" : "")) + seen
    }
}

/// What was read, sorted into the groups. Each problem of the menu and each missing part has exactly one place here.
private struct Facts {
    typealias Kind = HomeGroups.Kind
    typealias Goal = HomeGroups.Goal
    struct Trouble { let text: String, goal: Goal, hasFailed: Bool; var title: String? }

    let page: HomePage, home: ThingsHome, told: ThingsTold, reads: HostReads, nodes: NodeJobs, today: MenuPresentation, devices: DevicesRead, hasPages: Bool, now: Date
    let all: ThingsHome, apps: [HomeApp], count: MachineCount
    var waiting: [Kind: [AttentionRow]] = [:], troubles: [Kind: [Trouble]] = [:], missing: [Kind: [String]] = [:]
    /// The oldest answer that counts.
    var at: Date?

    init(_ page: HomePage, home: ThingsHome, told: ThingsTold, reads: HostReads, reading: Set<HostPart>, nodes: NodeJobs, attention: AttentionList, needsYou: NeedsYouList, today: MenuPresentation, devices: DevicesRead, offlineSince: String?, hasPages: Bool, now: Date) {
        (self.page, self.home, self.told, self.reads, self.nodes, self.today, self.devices, self.hasPages, self.now) = (page, home, told, reads, nodes, today, devices, hasPages, now)
        all = home.with(reads, reading: reading, now: now)
        apps = page.rows.items.first { $0.id == Thing.thisMac }?.apps ?? []
        count = MachineCount(home, Machine.all(home, told, now: now), nodes: nodes, now: now)
        at = nil

        let parts = HomeUnread.parts(home), good = parts.filter { all.tracks[$0]?.isGood(now: now) == true }
        at = good.compactMap { all.tracks[$0]?.at }.min().map { min($0, now) }
        for row in attention.rows { waiting[Self.owner(row), default: []].append(row) }

        var news: [(Kind, Trouble)] = []
        for trouble in MenuSentence.looks(all, good, told, now) {
            guard let thing = trouble.thing else { continue }
            let kind = HomeUnread.owner(thing)
            if trouble.isNew { news.append((kind, Trouble(text: "\(thing.shown.name) is new here", goal: page.isOne ? .machine(thing.id) : .panel(thing.id), hasFailed: false))) }
            else { troubles[kind, default: []].append(Trouble(text: trouble.text.hasSuffix(".") ? String(trouble.text.dropLast()) : trouble.text, goal: goal(kind, thing), hasFailed: true)) }
        }
        if good.contains(.map), waiting[.network] == nil, let line = NetworkTrouble.line(topology: reads.topology, status: reads.status, offlineSince: offlineSince, now: now) {
            troubles[.network, default: []].append(Trouble(text: String(line.lead.dropLast()), goal: .section(.network), hasFailed: true))
        }
        for app in apps where app.isSick { troubles[Self.owner(app), default: []].append(Trouble(text: "\(app.symbol == "key" ? app.product : app.name) does not answer", goal: panel(app.key(on: Thing.thisMac)), hasFailed: true)) }
        if good.contains(.jobs) {
            let checks = reads.status?.checks.failures.count ?? 0
            for warning in nodes.others.filter({ $0.kind == .down }).compactMap(\.troubleText) { troubles[.machines, default: []].append(Trouble(text: warning, goal: .section(.jobs), hasFailed: true)) }
            // An alert without a job of its own: the checks of this Mac, its load, or a part of its status that failed.
            if checks > 0 { troubles[.tools, default: []].append(Trouble(text: "\(HomeWords.many(checks, "check", "checks")) of this Mac failed", goal: .setup(.checks), hasFailed: true)) }
            else if today.hasAlert, today.warnings.isEmpty, today.failingJobCount == 0 { troubles[.tools, default: []].append(Trouble(text: "This Mac needs a look", goal: .section(.overview), hasFailed: true)) }
        }

        if let text = nodes.silentText {
            let ids = nodes.silent.map { "machine:\($0.id)" }, isThere = ids.count == 1 && all.things.contains { $0.id == ids[0] }
            troubles[.machines, default: []].append(Trouble(text: text, goal: isThere ? .machine(ids[0]) : .section(.jobs), hasFailed: true, title: ids.count == 1 ? "See it" : "See them"))
        }

        // What broke is told first.
        for (kind, trouble) in news { troubles[kind, default: []].append(trouble) }

        missing = HomeUnread(all, good, parts, told: told, reads: reads, nodes: nodes, today: today, needsYou: needsYou, now: now).groups
    }

    // MARK: - who owns what

    private static func owner(_ row: AttentionRow) -> Kind {
        switch row.section {
        case .jobs: return .jobs
        case .network: return .network
        default: break
        }
        let id = row.id, action = id.hasPrefix("step:") ? String(id.dropFirst(5).prefix { $0 != "|" }) : ""
        switch action {
        case "reclaim_internal_disk", "mount_volume", "fix_disk_bus", "enable_volume_owners", "enable_volume_encryption": return .disks
        case "stage_job", "update_job", "bootstrap_job", "restart_job": return .jobs
        case "start_tailscale_node", "disable_accept_routes", "fix_lan_ip": return .network
        default: return id.hasPrefix("disk:") ? .disks : id.hasPrefix("node:") ? .machines : .tools
        }
    }

    private static func owner(_ app: HomeApp) -> Kind { ["bubble.left": .ai, "sparkle": .ai, "key": .passwords][app.symbol] ?? .apps }

    /// The panel stands beside the map and the list. A home of one Mac has none, so its page opens.
    private func panel(_ id: String) -> Goal { page.isOne ? .machine(Thing.thisMac) : .panel(id) }

    private func goal(_ kind: Kind, _ thing: Thing) -> Goal {
        switch kind {
        case .disks: thing.kind == "copy" ? .backups : .setup(.storage)
        case .web, .network: .section(.network)
        case .tools: .section(.setup)
        default: .machine(thing.on ?? thing.id)
        }
    }

    // MARK: - rows

    func row(_ kind: Kind) -> HomeGroups.Row {
        let waits = waiting[kind] ?? [], ours = troubles[kind] ?? [], gone = missing[kind] ?? []
        // With no good source at all there is no number to say.
        let isBlind = HomeUnread.parts(home).filter { HomeUnread.users($0).contains(kind) }.allSatisfy { all.tracks[$0]?.isGood(now: now) != true }
        var own = numbers(kind), first = waits.first.map { Trouble(text: $0.menuTitle, goal: .row($0), hasFailed: true) } ?? ours.first
        let failed = waits.filter { $0.section == .jobs }.count, total = waits.count + ours.count
        // "None" is an answer only when all was read.
        if isBlind || !gone.isEmpty && own.words.hasPrefix("No ") { own.words = "" }

        var said = own.words
        if kind == .jobs, failed > 0, !isBlind { said += ", \(failed) failed" }
        else if kind == .passwords, let first { said = first.text }
        else if let first { said = [said, first.text + (total > 1 ? " and \(total - 1) more" : "")].filter { !$0.isEmpty }.joined(separator: ". ") }
        let unread = isBlind ? "Not read" + (oldest(kind).map { " since \(HomeWords.day($0, now: now))" } ?? " yet") : gone.isEmpty ? "" : "Not read: \(HostReads.joined(gone.count > 2 ? [gone[0], "\(gone.count - 1) more"] : gone))"
        if first == nil, let hint = own.hint { first = hint }

        let part: HomeGroups.Part = first != nil ? .next : gone.isEmpty ? .fine : .notRead
        let isFine = part == .fine
        let step: HomeGroups.Step? = switch part {
        case .next: HomeGroups.Step(title: title(kind, first!, waits.first), goal: kind == .passwords ? .refresh : first!.goal)
        case .fine: own.step
        case .notRead: HomeGroups.Step(title: "Look again", goal: .again)
        }
        return HomeGroups.Row(
            kind: kind, words: [said, unread].filter { !$0.isEmpty }.joined(separator: ". "), part: part, light: isFine ? .up : part == .notRead ? .off : first!.hasFailed || kind == .disks ? .warn : .busy, step: step,
            opens: kind == .machines && page.hasList ? .list : nil, signs: own.signs, apps: Array(own.apps.prefix(4)), more: max(0, own.apps.count - 4), hasFailed: part == .next && first!.hasFailed, waiting: waits.count
        )
    }

    private func oldest(_ kind: Kind) -> Date? { HomeUnread.parts(home).filter { HomeUnread.users($0).contains(kind) }.compactMap { all.tracks[$0]?.at }.min() }

    private func title(_ kind: Kind, _ trouble: Trouble, _ row: AttentionRow?) -> String {
        if let title = trouble.title { return title }
        return switch trouble.goal {
        case .backups where !trouble.hasFailed: "Turn on backups"
        case .devices: "Name them"
        case .panel where !trouble.hasFailed, .machine where !trouble.hasFailed: "See what is new"
        case _ where kind == .passwords: "Check now"
        case .row where row?.section == .jobs: "See what failed"
        case .row where row?.section == .needsYou: "See what waits"
        default: "See what is wrong"
        }
    }

    private struct Numbers { var words = "", step: HomeGroups.Step?, hint: Trouble?, signs: [DeviceShape.Sign] = [], apps: [HomeApp] = [] }

    /// What is inside a group. `hint` is a next step when nothing broke.
    private func numbers(_ kind: Kind) -> Numbers {
        func step(_ title: String, _ goal: Goal) -> HomeGroups.Step { HomeGroups.Step(title: title, goal: goal) }
        let its = apps.filter { Self.owner($0) == kind }, running = its.filter { !$0.isSick }
        switch kind {
        case .jobs:
            let total = nodes.counts.values.reduce(0, +)
            return Numbers(words: total == 0 ? "No jobs are set up" : JobHealth.jobs(total), step: total == 0 ? nil : step("See them", .section(.jobs)))
        case .disks: return disks()
        case .network: return network()
        case .machines:
            let words = count.total == 0 ? "No machine was read" : count.counted + (!count.isFine ? "" : count.total == 1 ? ", it is up" : ", all up")
            let signs = page.rows.items.filter { !$0.isOld && [.home, .server].contains($0.part) && ![.any, .ups, .hub].contains($0.sign) }.map(\.sign)
            return Numbers(words: words, step: hasPages && !reads.onlyLooks ? step("Add a machine", .copy) : page.hasList ? step("See them", .list) : step("See it", .machine(Thing.thisMac)), signs: Array(signs.prefix(4)))
        case .apps:
            let name = page.rows.items.first { $0.id == Thing.thisMac }?.name ?? ThisMac.name
            return Numbers(words: its.isEmpty ? "No service was found on this Mac" : HomeWords.many(running.count, "runs", "run") + " on \(name == "This Mac" ? "this Mac" : name)", step: its.isEmpty ? nil : step("See them", panel(Thing.thisMac)), apps: running)
        case .web:
            let sites = all.things.filter { $0.kind == "site" }, days = sites.compactMap { $0.number("days_left", now: now) }.min()
            let ends = troubles[.web] != nil ? "" : days.map { ". The next certificate ends in \(HomeWords.many(Int($0), "day", "days"))" } ?? ""
            let server = apps.first { $0.own == "Caddy" }
            // "sites of the Caddyfile with no name, on port 8080, 8090"
            let nameless = (all.answers[.ports]?.gaps ?? []).filter { $0.what.hasPrefix("sites of the Caddyfile with no name") }.flatMap { $0.what.split { !$0.isNumber } }.count
            let gaps = (all.answers[.ports]?.gaps ?? []).map(\.what), isSetUp = !["sites of a web server", "names of a tunnel"].allSatisfy(gaps.contains)
            let none = nameless > 0 || gaps.contains("sites of the tunnel with no name") ? "No web address has a name" : isSetUp || reads.onlyLooks ? "No web address was found" : "Not set up"
            let more = nameless == 0 ? "" : ", \(nameless) more \(nameless == 1 ? "has" : "have") no name"
            return Numbers(words: sites.isEmpty ? none : HomeWords.many(sites.count, "address", "addresses") + more + ends, step: sites.isEmpty ? nil : step("See them", server.map { panel($0.key(on: Thing.thisMac)) } ?? .section(.network)))
        case .ai:
            let helpers = running.filter { $0.symbol == "bubble.left" }.count, models = running.count - helpers
            let parts = [helpers > 0 ? HomeWords.many(helpers, "assistant", "assistants") : "", models > 0 ? HomeWords.many(models, "model", "models") : ""].filter { !$0.isEmpty }
            return Numbers(
                words: its.isEmpty ? "No assistant and no model was found" : parts.isEmpty ? "" : "\(parts.joined(separator: ", ")) on this Mac",
                step: hasPages ? step("Connect an agent", .agent) : its.first.map { step(its.count == 1 ? "See it" : "See them", panel(its.count == 1 ? $0.key(on: Thing.thisMac) : Thing.thisMac)) }, apps: running
            )
        case .passwords: return Numbers(words: its.isEmpty ? reads.onlyLooks ? "A program that keeps your passwords shows here" : "1Password was not found on this Mac" : "\(its[0].product) answers. Mini Host knows names only", step: its.isEmpty ? nil : step("Check now", .refresh), apps: running)
        case .tools:
            let columns = UpdateRows(home: home, told: told, doctor: reads.doctor, now: now).columns
            func many(_ columns: [UpdateRows.Column]) -> Int { columns.flatMap(\.rows).reduce(0) { $0 + max(1, $1.names.count) } }
            let total = many(columns), safe = many(columns.filter { $0.group == .safe })
            let words = total == 0 ? (all.tracks[.copies]?.isGood(now: now) == true ? "No update was found" : "") : HomeWords.many(total, "update", "updates") + (safe == 0 ? "" : total == safe ? ", safe to take now" : ", \(safe) of them \(safe == 1 ? "is" : "are") safe to take now")
            return Numbers(words: words, step: step(safe > 0 ? "See the \(safe)" : total > 0 ? "See them" : "See Setup", .section(.setup)))
        }
    }

    /// Only the copies that this Mac makes can be read. So only this Mac can have none, and the words say how many others nobody knows.
    private func disks() -> Numbers {
        let disks = reads.topology?.disks.count ?? 0, copies = MachinesPage(home: home, told: told, jobs: nil, now: now).copies
        let isRead = all.tracks[.copies]?.isGood(now: now) == true, mac = copies.rows.first { $0.id == Thing.thisMac }, isNone = isRead && copies.card?.isNone == true
        let isMapGood = all.tracks[.map]?.isGood(now: now) == true
        let backup = isNone ? "1 Mac has no backup" : isRead && mac?.cells.contains { !$0.isNone && $0 != .notRead && $0.word != "Failed" } == true ? "This Mac has a backup" : ""
        return Numbers(
            words: !isMapGood ? backup : disks == 0 && backup.isEmpty && waiting[.disks] == nil ? "No disk is set up" : [disks == 0 ? "" : HomeWords.many(disks, "disk", "disks"), backup].filter { !$0.isEmpty }.joined(separator: ". "),
            step: .init(title: "See the backups", goal: .backups), hint: isNone ? Trouble(text: "", goal: .backups, hasFailed: false) : nil
        )
    }

    private func network() -> Numbers {
        guard all.tracks[.map]?.isGood(now: now) == true, let net = reads.topology?.network else { return Numbers() }
        guard page.rows.isConnected else {
            if reads.onlyLooks {
                let words = net.internet == .silent ? "Nothing on the internet answers" : net.internet == .notRead ? "The internet was not read" : "The internet is up"
                return Numbers(words: words, step: .init(title: "See it", goal: .section(.network)), signs: [.router])
            }
            return Numbers(words: "\(net.internet == .up ? "The internet is up. " : "")The router is \(net.mesh.isNotSetUp ? "not set up" : "not connected")", step: .init(title: "See it", goal: .section(.network)), signs: [.router])
        }
        let points = net.mesh.nodes.filter { $0.role != "root" }.count, isAsked = devices.answer != nil && devices.error == nil
        let nameless = isAsked ? DevicesPage(devices, told: told, look: DevicesLook(place: .noName), now: now).chips.first { $0.id == .noName }?.count ?? 0 : 0
        let count = isAsked ? devices.answer!.devices.filter(\.isOn).count : net.mesh.onlineClientsTotal
        let words = (["Router"] + (points > 0 ? [HomeWords.many(points, "Wi-Fi point", "Wi-Fi points")] : []) + (count > 0 ? [HomeWords.many(count, "device", "devices")] : [])).joined(separator: ", ")
        // The router is asked only when a person opens the page of the devices.
        let days = isAsked ? JobRunFormatting.parseDate(devices.answer!.at).map { Int(now.timeIntervalSince($0) / 86400) } ?? 0 : 0, age = count > 0 && days > 0 ? ", read \(HomeWords.many(days, "day", "days")) ago" : ""
        var signs: [DeviceShape.Sign] = []
        for device in isAsked ? devices.answer!.devices : [] {
            let sign = DeviceKind(name: device.name ?? "", maker: device.maker ?? "").sign
            if device.isOn, sign != .any, !signs.contains(sign) { signs.append(sign) }
        }
        // On a page of one Mac the devices have no way to open.
        let goal: Goal = page.isOne ? .section(.network) : .devices(.all)
        return Numbers(
            words: words + age + (nameless > 0 ? ". \(nameless) \(nameless == 1 ? "has" : "have") no name" : ""), step: .init(title: "See the devices", goal: goal),
            hint: nameless > 0 && !page.isOne ? Trouble(text: "", goal: .devices(.noName), hasFailed: false) : nil, signs: signs.isEmpty ? [.router] + (points > 0 ? [.mesh] : []) : Array(signs.prefix(4))
        )
    }
}
