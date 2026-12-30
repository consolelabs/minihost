import Foundation

/// What the window can show. Six of them are pages of the sidebar. The others belong to one of these pages, see `page`.
public enum AppSection: String, Identifiable, Sendable {
    case overview
    case apps
    case jobs
    /// The map. It is the first tab of Network.
    case home
    /// Open ports, and the web addresses.
    case network
    /// The page Activity. Its saved name is from before.
    case reports
    /// The page Maintenance. Its saved name is from before.
    case setup
    /// Every detail of what the list on Overview says in one line.
    case needsYou
    /// One machine, picked in the sidebar.
    case machines
    /// Devices on the network that nobody called theirs, and the ones of the home.
    case nearby

    /// The pages of the sidebar, from top to bottom.
    public static let pages: [AppSection] = [.overview, .apps, .jobs, .network, .reports, .setup]

    /// The page with this saved name. Home took the place of Topology, a page of older versions.
    public static func named(_ name: String) -> AppSection? { name == "topology" ? .home : AppSection(rawValue: name) }

    /// The page of the sidebar that it belongs to. A machine and the nearby devices have a row of their own.
    public var page: AppSection {
        switch self {
        case .home: .network
        case .needsYou: .overview
        default: self
        }
    }

    /// Such a page tells its own state, see `PageState`.
    public var isWide: Bool { [.home, .machines, .reports, .apps, .nearby].contains(self) }

    public var id: String { rawValue }

    public var title: String {
        switch self {
        case .overview: return "Overview"
        case .apps: return "Apps"
        case .home: return "Map"
        case .machines: return "My machines"
        case .reports: return "Activity"
        case .jobs: return "Jobs"
        case .network: return "Network"
        case .setup: return "Maintenance"
        case .needsYou: return "Needs you"
        case .nearby: return "Nearby devices"
        }
    }

    public var symbolName: String {
        switch self {
        case .overview: return "gauge.with.dots.needle.33percent"
        case .apps: return "square.grid.2x2"
        case .home: return "map"
        case .machines: return "macmini"
        case .reports: return "chart.bar"
        case .jobs: return "clock"
        case .network: return "point.3.connected.trianglepath.dotted"
        case .setup: return "wrench.and.screwdriver"
        case .needsYou: return "key"
        case .nearby: return "wifi.router"
        }
    }
}

public enum HumanNaming {
    public static func systemTitle(_ raw: String) -> String {
        var stripped = raw
        for prefix in [
            "Workload clusters / ",
            "Platform clusters / ",
            "Monitoring, by what it watches / ",
        ] where stripped.hasPrefix(prefix) {
            stripped = String(stripped.dropFirst(prefix.count))
        }
        return HostNames.current.say["system.\(stripped)"] ?? stripped
    }

    /// The words of a reverse address after who made it: `com.noa.photos.import` is "Photos import", `com.example.WebKit.Networking` is "WebKit Networking".
    /// A word that says nothing alone gets the maker before it: `com.example.service` is "Example service".
    static func labelTitle(_ label: String) -> String {
        var words = label.split(separator: ".").map(String.init)
        // The id of a team can stand first: ten capitals and digits.
        if words.count > 2, let first = words.first, first.count == 10, first.allSatisfy({ $0.isNumber || ($0.isLetter && $0.isUppercase) }) { words.removeFirst() }
        guard words.count > 1 else { return label }
        let own = Array(words.dropFirst(min(2, words.count - 1))), plain: Set<String> = ["agent", "daemon", "helper", "launcher", "remote", "server", "service", "updater"]
        let all = own.count == 1 && words.count > 2 && plain.contains(own[0].lowercased()) ? [words[1]] + own : own
        let text = all.joined(separator: " ")
        return text.first?.isLowercase == true && !text.dropFirst().contains(where: \.isUppercase) ? text.prefix(1).uppercased() + text.dropFirst() : text
    }

    /// A program that is only known by a reverse address gets words. Every other name stays as it is.
    /// Programs whose own name tells nobody what they are.
    private static let programs = ["IPNExtension": "Tailscale", "ControlCenter": "Control Center", "WindowServer": "Window Server"]

    public static func programTitle(_ name: String) -> String {
        if let own = programs[name] { return own }
        let words = name.split(separator: ".", omittingEmptySubsequences: false), makers: Set<Substring> = ["com", "org", "net", "io", "app", "me", "co", "dev", "ai", "so"]
        guard words.count > 2, words.allSatisfy({ !$0.isEmpty }), makers.contains(words[0]), !name.contains("/"), !name.contains(" ") else { return name }
        return labelTitle(name)
    }

    public static func jobTitle(_ name: String) -> String {
        let leaf: String, names = HostNames.current
        // A new label can end in a word that says too little, so a job keeps the title of its old one.
        let label = names.oldLabels[name] ?? name
        // `com.noa.photos.import` is `photos.import`: the first two words name who made it.
        if names.showsLabels, !label.contains("/"), label.contains(".") {
            return labelTitle(label)
        }
        if let slash = label.lastIndex(of: "/") {
            leaf = String(label[label.index(after: slash)...])
        } else {
            let parts = label.split(separator: ".")
            leaf = parts.last.map(String.init) ?? label
        }
        let words = leaf.split(whereSeparator: { $0 == "-" || $0 == "_" }).map { String($0) }
        guard !words.isEmpty else { return label }
        let acronyms: Set<String> = ["ci", "dns", "ip", "mcp", "ssh", "tls", "tls1", "api", "sl", "slo", "vm"]
        return words.enumerated().map { idx, w in
            let lower = w.lowercased()
            if let own = names.say["word.\(lower)"] { return own }
            if acronyms.contains(lower) { return lower.uppercased() }
            if lower == "1password" { return "1Password" }
            if idx == 0 { return lower.prefix(1).uppercased() + lower.dropFirst() }
            return lower
        }.joined(separator: " ")
    }

    /// "Every day at 07:34", when the job says so itself.
    private static func plan(_ row: CLIJobRow) -> String? {
        if let times = row.dailyAt, let first = times.first {
            return times.count > 2 ? "\(times.count) times every day" : "Every day at \(first)" + (times.count == 2 ? " and \(times[1])" : "")
        }
        guard let every = row.intervalSec, every > 0 else { return nil }
        for (size, word) in [(86400, "day"), (3600, "hour"), (60, "minute"), (1, "second")] where every % size == 0 {
            return every == size ? "Every \(word)" : "Every \(every / size) \(word)s"
        }
        return nil
    }

    public static func jobKind(_ row: CLIJobRow) -> String {
        if row.isStage { return "Stage" }
        if let plan = plan(row) { return plan }
        if row.isRoot { return "Root" }
        // A CLI that predates start_mode still gives next_run for a calendar job.
        if row.startMode == "scheduled" || row.nextRun != nil { return "Scheduled" }
        if row.startMode == "on_demand" { return "On demand" }
        return row.startMode == "always_on" || row.running ? "Always on" : "Scheduled"
    }

    private static let services: [String: String] = [
        "1p-connect": "1Password Connect", "1p-connect-tailnet": "1Password Connect",
        "runnerpool-hub": "Runnerpool Hub", "sshd": "SSH",
    ]

    public static func serviceTitle(_ name: String) -> String { services[name] ?? jobTitle(name) }

    public static func shortFailureName(_ line: String) -> String {
        let head = line.split(separator: ":", maxSplits: 1).first
            .map { String($0).trimmingCharacters(in: .whitespaces) } ?? line
        let clean = jobTitle(head)
        return clean.count > 28 ? String(clean.prefix(27)) + "..." : clean
    }

    public static func jobsSubtitle(_ status: CLIStatusSnapshot?, error: CLIError? = nil) -> String {
        guard let status else { return error == nil ? "Reading jobs..." : "Jobs not read" }
        let health = JobHealth(status), systems = status.groups.count
        if !status.hasJobs { return NotSetUp.word }
        if health.total == 0 { return "0 jobs" }
        if status.isWithoutSettings, health.unreadable == 0 { return JobHealth.jobs(health.total) }
        let words = "\(JobHealth.jobs(health.total)) across \(systems) \(systems == 1 ? "system" : "systems")"
        return health.unreadable == 0 ? words : "\(words), \(health.unreadable) could not be read"
    }

    /// When the numbers on screen were read. Nil before the first good read.
    public static func checkedText(_ iso: String?) -> String? {
        JobRunFormatting.parseDate(iso) == nil ? nil : ", checked \(shortTimestamp(iso))"
    }

    public static func clock(_ date: Date) -> String {
        let out = DateFormatter()
        out.locale = Locale(identifier: "en_US_POSIX")
        out.dateFormat = "HH:mm"
        return out.string(from: date)
    }

    /// "07:50" today, "2 Dec" on another day.
    public static func dayOrTime(_ iso: String?, now: Date) -> String {
        guard let date = JobRunFormatting.parseDate(iso) else { return "--:--" }
        let out = DateFormatter()
        out.locale = Locale(identifier: "en_US_POSIX")
        out.dateFormat = Calendar.current.isDate(date, inSameDayAs: now) ? "HH:mm" : "d MMM"
        return out.string(from: date)
    }

    /// "Today 07:34", "Tomorrow 07:30", "Sunday 07:34" in the last week, "2 Dec 07:34" before and after that.
    public static func dayAndTime(_ iso: String?, now: Date) -> String {
        guard let date = JobRunFormatting.parseDate(iso) else { return "--" }
        let calendar = Calendar.current
        let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: now), to: calendar.startOfDay(for: date)).day ?? 0
        let out = DateFormatter()
        out.locale = Locale(identifier: "en_US_POSIX")
        out.dateFormat = (-6 ... -2).contains(days) ? "EEEE" : "d MMM"
        return "\([0: "Today", -1: "Yesterday", 1: "Tomorrow"][days] ?? out.string(from: date)) \(clock(date))"
    }

    public static func ago(_ iso: String?, now: Date) -> String {
        guard let date = JobRunFormatting.parseDate(iso) else { return "some time ago" }
        let minutes = max(0, Int(now.timeIntervalSince(date) / 60))
        let (count, unit) = minutes < 60 ? (minutes, "minute") : (minutes < 1440 ? (minutes / 60, "hour") : (minutes / 1440, "day"))
        return count == 0 ? "just now" : "\(count) \(unit)\(count == 1 ? "" : "s") ago"
    }

    public static func shortTimestamp(_ iso: String?) -> String {
        guard let iso, !iso.isEmpty else { return "--:--" }
        let f1 = ISO8601DateFormatter()
        f1.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let f2 = ISO8601DateFormatter()
        guard let date = f1.date(from: iso) ?? f2.date(from: iso) else {
            if let t = iso.split(separator: "T").last {
                return String(t.prefix(5))
            }
            return iso
        }
        let out = DateFormatter()
        out.locale = Locale(identifier: "en_US_POSIX")
        out.dateFormat = "HH:mm"
        return out.string(from: date)
    }
}

public enum JobRunnerTarget {
    /// What a row's Run button may start: the job itself, or the parent of a failed stage.
    public static func resolve(for row: CLIJobRow, in allRows: [CLIJobRow]) -> CLIJobRow? {
        guard row.node.allows(.runJob) else { return nil }
        if !row.isStage {
            return (!row.isRoot && row.canKickstart && row.resultState.canStart) ? row : nil
        }
        guard row.isProblem || row.issue != .none, let slash = row.name.firstIndex(of: "/") else { return nil }
        let parentName = String(row.name[..<slash])
        return row.neighbours(allRows).first { !$0.isStage && !$0.isRoot && $0.canKickstart && $0.resultState.canStart && $0.name == parentName }
    }
}

/// The failed jobs on Overview: all of a few, or the first two and a count. And what the agent has, or fixed today.
public struct FailedJobList: Sendable, Equatable {
    public let shown, handed: [IssueLine]
    /// For one day.
    public let fixed: [IssueLine]
    /// Nil when every failed job is shown.
    public let moreTitle, moreDetail: String?

    public init(_ status: CLIStatusSnapshot?, book: IssueBook = IssueBook(), now: Date = Date()) { self.init(status?.groups ?? [], book: book, now: now) }

    /// `namesNodes`: the line says on which node, because there is more than one.
    public init(_ groups: [CLISystemGroup], namesNodes: Bool = false, book: IssueBook = IssueBook(), stories: [String: JobStory] = [:], now: Date = Date()) {
        let lines = groups.flatMap { group in group.rows.compactMap { IssueLine.of($0, system: (namesNodes ? "\($0.node.name), " : "") + HumanNaming.systemTitle(group.title), entry: book.entries[$0.id], story: stories[$0.id], now: now) } }
        let all = lines.filter(\.isOpen)
        handed = lines.filter { !$0.isOpen && !$0.isFixed }
        fixed = lines.filter(\.isFixed)
        guard all.count > 3 else { (shown, moreTitle, moreDetail) = (all, nil, nil); return }
        shown = Array(all.prefix(2))
        let ids = Set(all.dropFirst(2).map(\.id))
        let systems = groups.filter { group in group.rows.contains { ids.contains($0.id) } }.count
        moreTitle = "\(ids.count) more failed jobs"
        moreDetail = "In \(systems) \(systems == 1 ? "system" : "systems")"
    }
}

/// The first line of Overview when the agent has the only failures, and something else waits for the person. Nil otherwise.
public struct OverviewLead: Equatable, Sendable {
    public let title, button: String
    public let section: AppSection

    public static func of(_ menu: MenuPresentation, needsYou: NeedsYouList, badDisk: CLIDiskStatus?) -> OverviewLead? {
        guard menu.health.withAgent > 0, menu.failingJobCount == 0, !menu.hasAlert else { return nil }
        guard let first = needsYou.items.first else {
            return badDisk.map { OverviewLead(title: "\($0.volume == "/" ? "Internal SSD" : $0.volume) \($0.isRead ? "needs a look" : "was not read")", button: "View Setup", section: .setup) }
        }
        let count = needsYou.scripts.count
        if case .script = first.kind { return OverviewLead(title: count == 1 ? "1 script waits for your password" : "\(count) scripts wait for your password", button: count == 1 ? "Review Script" : "Review Scripts", section: .needsYou) }
        return OverviewLead(title: first.title, button: first.disk == nil ? "Review" : "View Setup", section: first.disk == nil ? .needsYou : .setup)
    }
}

/// What a Run button does. Views build it with `of` and act only through `perform`.
public enum JobRunAction: Equatable, Sendable {
    case confirmJob(label: String)
    case confirmParent(stageLabel: String, parentLabel: String)

    public static func of(_ row: CLIJobRow, in allRows: [CLIJobRow]) -> JobRunAction? {
        guard let target = JobRunnerTarget.resolve(for: row, in: allRows) else { return nil }
        if row.isStage {
            return .confirmParent(stageLabel: row.name, parentLabel: target.name)
        }
        return .confirmJob(label: target.name)
    }

    public func perform(in allRows: [CLIJobRow], confirm: (JobRunConfirmPresentation) -> Void) {
        guard let presentation = JobRunConfirmPresentation.build(for: self, in: allRows) else { return }
        confirm(presentation)
    }
}

public struct MenuPresentation: Sendable, Equatable {
    public private(set) var hasAlert: Bool
    public private(set) var statusHeadline: String
    public private(set) var statusSymbol: String
    public let refreshTitle: String
    public let openNeedsYouCount: Int
    public let problemGroups: [CLISystemGroup]
    public let healthySystemCount: Int
    public let totalJobCount: Int
    public let failingJobCount: Int
    /// Of the other nodes, for the menu bar only.
    public private(set) var warnings: [NodeWarning] = []
    /// No row below the line says it: old numbers, a failed check, or a read that failed.
    private(set) var isOnlyInLine = false
    public var health = JobHealth()
    /// Also true when there are none to read, because nobody set them up.
    public var areChecksRead = false
    /// What this Mac does not have. Nothing broke, but nobody looked at it either.
    public private(set) var notSetUpText: String?
    /// The first read of the Mini has not ended.
    public private(set) var isUnread = false

    /// What keeps this Mac from being called healthy although nothing failed. Nil when all is known and fine.
    public var notKnownText: String? {
        if isUnread { return "nothing is read yet" }
        let parts = [health.notKnown > 0 ? "\(JobHealth.jobs(health.notKnown)) not known" : "", areChecksRead ? "" : "host checks not read"].filter { !$0.isEmpty }
        return parts.isEmpty ? nil : parts.joined(separator: ", ")
    }

    /// The menu bar is about every node.
    public func with(_ warnings: [NodeWarning]) -> MenuPresentation {
        var menu = self
        guard !warnings.isEmpty else { return menu }
        menu.warnings = warnings
        // The line has two whole facts. What has no row of its own comes first, and good news of the Mini is the first to go.
        // Next to others the name of a failed check is too long. Overview has it.
        let own = hasAlert || isOnlyInLine || warnings.count < 2 ? [statusHeadline.components(separatedBy: ": ")[0]] : [], others = warnings.map(\.text)
        menu.statusHeadline = NodeJobs.joined(isOnlyInLine ? own + others : others + own) ?? statusHeadline
        (menu.hasAlert, menu.statusSymbol) = (true, "exclamationmark.triangle")
        return menu
    }

    public static func build(
        status: CLIStatusSnapshot?,
        needsYou: NeedsYouList = NeedsYouList(),
        error: CLIError? = nil,
        isOld: Bool = false,
        now: Date = Date()
    ) -> MenuPresentation {
        let needsCount = needsYou.count
        let refreshTitle = isOld || error != nil ? "Try Again" : "Refresh"

        guard let status else {
            return MenuPresentation(
                hasAlert: error != nil,
                statusHeadline: error == nil ? "Nothing is read yet" : "Mini Host could not read this Mac",
                statusSymbol: error == nil ? "ellipsis.circle" : "exclamationmark.triangle",
                refreshTitle: refreshTitle,
                openNeedsYouCount: needsCount,
                problemGroups: [],
                healthySystemCount: 0,
                totalJobCount: 0,
                failingJobCount: 0,
                isOnlyInLine: error != nil,
                isUnread: error == nil
            )
        }

        let groups = status.groups
        // A job that waits for a password script is on Needs You. Its last run was fine, so its system is healthy here.
        let perGroup = groups.map { JobHealth($0) }
        let health = JobHealth(groups.flatMap(\.rows), unreadable: groups.reduce(0) { $0 + $1.unreadable })
        let failingJobs = health.open
        let probGroups = zip(groups, perGroup).filter { $1.open + $1.withAgent > 0 }.map(\.0)
        let healthyGroups = perGroup.filter(\.isHealthy)
        let checkFails = status.checks.failures.count
        let checkPass = status.checks.passes.count
        // The CLI turns amber for a failed job, whoever has it. Its other reasons still count.
        let isAmberForJobs = status.status == "amber" && health.withAgent > 0 && failingJobs == 0 && !status.isLoaded
        let jobWords = [
            health.failed > 0 ? "\(JobHealth.jobs(health.failed)) failed" : "", health.noNews + health.notSure > 0 ? "\(JobHealth.jobs(health.noNews + health.notSure)) without news" : "",
            failingJobs == 0 && health.withAgent > 0 ? "\(JobHealth.jobs(health.withAgent)) with the agent" : "",
        ].filter { !$0.isEmpty }.joined(separator: ", ")
        let alert = (status.status != "green" && !isAmberForJobs) || checkFails > 0 || failingJobs > 0 || !status.errors.isEmpty

        let areChecksRead = status.checks.isRead || !status.hasChecks
        let missing = status.isWithoutSettings ? [] : [status.hasJobs ? nil : "jobs", status.hasChecks ? nil : "host checks"].compactMap { $0 }
        let headline: String
        if isOld {
            headline = "Old numbers, last read \(HumanNaming.dayOrTime(status.at([.disks, .tailnet, .jobSystems, .steps]), now: now))"
        } else if status.isWithoutSettings {
            headline = failingJobs > 0 ? jobWords : alert ? (status.isBusy && status.errors.isEmpty ? OnlyLooks.busyTitle : "Attention needed") : health.total == 0 ? OnlyLooks.noJobsTitle : "Nothing failed"
        } else if !status.checks.isRead {
            let word = status.hasChecks ? "not read" : "not set up"
            headline = failingJobs > 0 ? "\(jobWords), host checks \(word)" : status.hasChecks ? "The host checks were not read" : alert ? "Attention needed, host checks \(word)" : "The \(missing.joined(separator: " and ")) are \(word)"
        } else if checkFails > 0 {
            let word = checkFails == 1 ? "1 check failed" : "\(checkFails) checks failed"
            headline = "\(word): \(HumanNaming.shortFailureName(status.checks.failures[0]))"
        } else if failingJobs > 0 {
            headline = "\(jobWords) · \(checkPass) checks pass"
        } else if !jobWords.isEmpty, !alert {
            headline = "\(jobWords) · \(checkPass) checks pass"
        } else if status.status == "amber" {
            headline = "All \(checkPass) checks pass (watch load/swap)"
        } else if status.status == "red" {
            headline = "Attention needed · \(checkPass) checks pass"
        } else {
            headline = "All \(checkPass) checks pass"
        }

        return MenuPresentation(
            hasAlert: alert,
            statusHeadline: headline,
            statusSymbol: isOld ? "clock" : (alert ? "exclamationmark.triangle" : (!areChecksRead ? "questionmark.circle" : health.withAgent > 0 ? "paperplane" : "checkmark.circle")),
            refreshTitle: refreshTitle,
            openNeedsYouCount: needsCount,
            problemGroups: probGroups,
            healthySystemCount: healthyGroups.count,
            totalJobCount: health.total,
            failingJobCount: failingJobs,
            isOnlyInLine: isOld || !areChecksRead || checkFails > 0 || (alert && failingJobs == 0),
            health: health,
            areChecksRead: areChecksRead,
            notSetUpText: missing.isEmpty ? nil : "\(missing.joined(separator: " and ")) not set up"
        )
    }
}

public struct NetworkAttentionSummary: Sendable, Equatable {
    /// One for each part of the network that needs a look.
    public let issues: [NetworkIssue]
    public var issueCount: Int { issues.count }
    /// The last of `issues`: one for each new port, from the readers of things and not from the map.
    public let newPorts: Int
    public let wanNeedsAttention: Bool
    public let dnsNeedsAttention: Bool
    public let meshBlind: Bool
    public let meshNeedsAttention: Bool
    public let tailnetNeedsAttention: Bool
    public let tunnelsNeedAttention: Bool
    public let devicesNeedAttention: Bool

    public static func evaluate(
        topology: CLITopologyReport?,
        devices: CLIDeviceListReport?,
        status: CLIStatusSnapshot?,
        ports: [NetworkIssue] = [],
        now: Date
    ) -> NetworkAttentionSummary {
        let net = topology?.network

        let wan = net.flatMap(NetworkIssue.internet)

        let noRouter = net?.mesh.isNotSetUp == true
        let dnsBad = net.map { !["ok", "unreachable"].contains($0.dns.verdict) && !noRouter } ?? false

        let blind = net.map { $0.mesh.state == "blind" && !noRouter } ?? false
        let meshBad = net?.mesh.nodes.contains(where: \.needsLook) == true
            || (net.map { $0.mesh.state != "ok" && !noRouter && !$0.mesh.isNotRead } ?? false)

        let badNames = (status?.tailnet ?? []).filter { !$0.running || $0.acceptRoutes }

        let badTunnels = (net?.tunnels ?? []).filter { $0.state != "up" || $0.isNewDrop(now) }

        let isoBad = (devices?.isolationRules.contains { $0.status != "ok" } ?? false)
            || (topology?.isolationRules.contains { $0.status != "ok" } ?? false)
        let badDevices = NetworkIssue.devices(devices, isApart: !isoBad)

        let issues = [
            wan,
            dnsBad ? NetworkIssue(id: "more:dns", title: "The router does not find names well", text: "Websites and jobs can fail to connect. Look at DNS in the app of your router.") : nil,
            meshBad ? net.map { NetworkIssue.mesh($0.mesh) } : nil,
            NetworkIssue.tailnet(badNames), NetworkIssue.tunnels(badTunnels, seen: net?.seenTunnels ?? []), badDevices,
        ].compactMap { $0 } + ports
        return NetworkAttentionSummary(
            issues: issues,
            newPorts: ports.count,
            wanNeedsAttention: wan != nil,
            dnsNeedsAttention: dnsBad,
            meshBlind: blind,
            meshNeedsAttention: meshBad,
            tailnetNeedsAttention: !badNames.isEmpty,
            tunnelsNeedAttention: !badTunnels.isEmpty,
            devicesNeedAttention: badDevices != nil
        )
    }
}
