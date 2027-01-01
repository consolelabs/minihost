import Foundation

/// A gap that a Go reader can send: how its text starts, the group that needs it, and if the group is told without it.
/// `HomeUnreadTests` reads the Go code, and it fails when a text there has no line here.
struct HomeGap {
    let start: String, kind: HomeGroups.Kind, isRemark: Bool

    /// The page of its part tells a remark. It hides no address, backup, update or machine.
    static let all: [HomeGap] = [
        (.disks, [
            "Time Machine", "Time of the last Time Machine backup", "Other backup jobs", "Backup ", "Log of the backup ", "Backup copies and updates",
        ], ["Test of the backup ", "Copies that other machines make by themselves"]),
        (.tools, [
            "Updates of Homebrew", "Updates of macOS", "Homebrew entries that could not be read", "macOS updates that could not be read",
        ], ["Version of macOS now", "New versions of container images", "How old the list of ", "Pinned in Homebrew"]),
        (.machines, [
            "What is on the home network", "Virtual machines, memory, GPU and UPS", "the end of what ", "things that do not say their name", "the list of service types", "names on the network", "who offers ", "if ",
            "Other machines", "All", "The saved answer", "The cluster ", "The state", "The virtual machines",
            "virtual machines of ", "state of ", "UPS ", "charge of ", "minutes_left of ", "when this Mac turns itself off",
        ], [
            "the machine or the address of ", "the address of ", "when each thing was first seen", "which machines are new here", "what is new, in the next run", more,
            "The free memory", "The load", "The disk", "The last backup", "The clock", "News", "The last sign of life", "The runner", "The number of running jobs",
            "GPU", "load of ", "memory_used of ", "memory_total of ", "programs that use the GPU", "some programs that use the GPU", "free memory by ", "memory of ", "which computers listen to ",
        ]),
        (.web, [
            "sites of a web server", "names of a tunnel", "the Caddyfile", "a part of the Caddyfile", "the settings of the tunnel", "a part of the settings of the tunnel", "the sites of the tunnel", "some sites", "the certificate of",
        ], ["what answers behind", "where a site leads:", "where a site listens:", "sites of the Caddyfile with no name", "sites of the tunnel with no name"]),
        (.network, ["Ports, sites and the firewall", "some ports of this user", "the macOS firewall"], [
            "ports of other users and of macOS", "the router", "the name of the router",
            "Which program talks to which", "which ports are open", "which programs talk to each other", "which programs talk to other machines at home", "which program uses which port again and again", "which disks of other machines are open here",
            "links that leave no open connection of this user", "the job of ", "who is at the other end of connections of ", "one or both ends of some connections to other machines",
        ]),
    ].flatMap { (kind: HomeGroups.Kind, main: [String], remarks: [String]) in main.map { HomeGap(start: $0, kind: kind, isRemark: false) } + remarks.map { HomeGap(start: $0, kind: kind, isRemark: true) } }
    /// "12 more that offer ssh": the only text that starts with a number.
    private static let more = " more that offer "

    func fits(_ what: String) -> Bool { what.hasPrefix(start) || start == Self.more && what.drop(while: \.isNumber).hasPrefix(start) }
    static func of(_ what: String) -> HomeGap? { all.filter { $0.fits(what) }.max { $0.start.count < $1.start.count } }

    /// Reasons of a good day: nothing broke, it is only not asked, not shown, not installed, or not readable by its nature.
    /// shortcut: it knows them by their words, and any other reason is a failure. When the CLI marks its gaps, take that.
    private static let calm = [
        "macos shows them only to an administrator", "only a backup job of this mac writes", "it is as old as the last", "only the registry on the internet knows",
        "the program is not there", "the program is not on this mac", "you keep them at their version", "the list does not say it", "it did not say its name",
        "it says no name", "they say no name", "orbstack does not run", "utm is closed", "only tcp connections that are open", "it is a program of another user",
        "cloudflare holds the certificate", "no caddyfile is named", "a program holds port 443", "no file of cloudflared is named", "none is named in the settings",
        "a name or an address there is a variable", "the site does not listen on", "caddy makes it when somebody asks", "this reader can ask only", "the settings give mini host no right",
        "a tunnel runs on this mac", "mini host knows only", "the ups does not say it", "macos does not say it", "the card or its driver does not say it",
    ]

    /// False for a failure that hides a main fact, and for a gap that is not in the table.
    static func isRemark(_ gap: ThingGap, _ all: ThingsHome) -> Bool {
        // There are sites, and nobody looked at their list. Without another address, "none" would be a guess.
        if gap.what == "the sites of the tunnel" || gap.what == "sites of a web server" && ["A program holds port 443", "A web server runs"].contains(where: gap.why.hasPrefix) { return all.things.contains { $0.kind == "site" } }
        // A site is there, and nobody knows its address. For a certificate the same reason is a remark.
        if ["a part of the Caddyfile", "a part of the settings of the tunnel"].contains(gap.what) { return false }
        let why = gap.why.lowercased()
        return of(gap.what)?.isRemark == true || calm.contains { why.hasPrefix($0) }
    }
}

/// What was not read, by group. The page "All groups" and the sentence of the menu ask this one rule, so "fine" means the same at both places.
struct HomeUnread {
    typealias Kind = HomeGroups.Kind
    private(set) var groups: [Kind: [String]] = [:]

    init(_ all: ThingsHome, _ good: [HomePart], _ parts: [HomePart], told: ThingsTold, reads: HostReads, nodes: NodeJobs, today: MenuPresentation, needsYou: NeedsYouList, now: Date) {
        for part in parts where !good.contains(part) { for kind in Self.users(part) { miss(kind, Self.name(part, kind)) } }
        for part in good {
            for gap in all.answers[part]?.gaps ?? [] where !HomeGap.isRemark(gap, all) {
                let isName = ["Time Machine", "Homebrew", "UPS"].contains { gap.what.hasPrefix($0) }
                miss(HomeGap.of(gap.what)?.kind ?? Self.users(part)[0], isName ? gap.what : gap.what.prefix(1).lowercased() + gap.what.dropFirst())
            }
        }
        // Its look is too old to be told, and nobody read that it ended.
        for one in MenuSentence.facts(all, good, told) where one.fact.look != nil && one.fact.look(now: now) == nil { miss(Self.owner(one.thing), "how \(one.thing.shown.name) is now") }
        if good.contains(.jobs), today.health.notKnown > 0 { miss(.jobs, "the result of \(JobHealth.jobs(today.health.notKnown))") }
        if !good.contains(.jobs) || !today.areChecksRead || today.notKnownText != nil && today.health.notKnown == 0 { miss(.tools, "the checks of this Mac") }
        for line in nodes.answerLines { miss(line.id == "broken" ? .machines : .jobs, line.id == "broken" ? "the state of one machine" : "the jobs of the other machines") }
        for node in nodes.others {
            if node.isNotReadYet { miss(.machines, node.name) }
            // One that is asleep gives no answer on a good day too.
            if node.troubleText != nil, !node.isAsleep, !node.isCurrent, nodes.counts[node.id] ?? 0 > 0 || node.isWithoutAnswer { miss(.jobs, "the jobs of \(node.name)") }
        }
        if good.contains(.map) {
            if reads.topology?.network == nil || reads.topology?.network?.internet == .notRead { miss(.network, "the internet") }
            for error in reads.topology?.errors ?? [] {
                let kind: Kind = error.hasPrefix("machine ") ? .machines : error.contains("service") ? .apps : error.contains("disk") || error.hasPrefix("df ") ? .disks : .network
                miss(kind, [.machines: "one machine", .apps: "one service", .disks: "one disk"][kind] ?? "a part of the network")
            }
        }
        if reads.devices?.errors.isEmpty != true || reads.devices?.isPartUnread == true || reads.isOld(.devices, now: now) { miss(.machines, "the machines of the settings") }
        if !needsYou.knowsSteps, good.contains(.plan) { miss(.tools, "the steps that wait") }
        if !needsYou.knowsScripts, good.contains(.jobs) { miss(.tools, "the scripts that wait") }
    }

    private mutating func miss(_ kind: Kind, _ what: String) { if groups[kind]?.contains(what) != true { groups[kind, default: []].append(what) } }

    /// Every reader of the menu. Nobody reads `use` with a closed window.
    static func parts(_ home: ThingsHome) -> [HomePart] { HomePart.readers.filter { $0 != .use } + home.readers.filter { !HomePart.readers.contains($0) } + [.map, .jobs, .plan] }

    /// Each part, and the groups that need it.
    static func users(_ part: HomePart) -> [Kind] {
        [.jobs: [.jobs], .plan: [.tools], .map: [.disks, .network, .apps, .ai, .passwords], .ports: [.web], .found: [.machines], .inside: [.machines], .copies: [.disks, .tools], .machines: [.machines]][part] ?? [.network]
    }
    static func name(_ part: HomePart, _ kind: Kind) -> String {
        [.jobs: "the jobs", .plan: "the steps that wait", .map: kind == .disks ? "the disks" : kind == .network ? "the router" : "the services", .ports: "the ports", .found: "the home network", .inside: "the inside of this Mac", .copies: kind == .tools ? "the updates" : "the backups", .machines: "the other machines"][part] ?? "a part of the home"
    }

    static func owner(_ thing: Thing) -> Kind {
        ["site": .web, "copy": .disks, "volume": .disks, "update": .tools, "port": .network, "firewall": .network, "router": .network, "program": .network][thing.kind] ?? .machines
    }
}

extension FleetNode {
    var isNotReadYet: Bool { record.state == "unread" }
    /// It has jobs to show, and it never gave a good answer. So nobody knows how many.
    var isWithoutAnswer: Bool { NodeRights.allows(access, .seeJobs) && JobRunFormatting.parseDate(asOf) == nil }
}

extension NodeJobs {
    /// The machines that gave no good answer. One that is asleep is fine, one that is down has its own words, and one that refused stands in Needs You.
    var silent: [FleetNode] { others.filter { $0.troubleText != nil && !$0.isAsleep && !$0.isRefused && !$0.isNotReadYet && $0.kind != .down } }
    /// "1 machine did not answer". Nil when all did.
    var silentText: String? {
        let silent = silent
        if silent.count == 1, silent[0].record.state != "old" { return silent[0].troubleText }
        return silent.isEmpty ? nil : HomeWords.many(silent.count, "machine", "machines") + (silent.allSatisfy { $0.record.state == "old" } ? " did not answer" : " gave no good answer")
    }
}
