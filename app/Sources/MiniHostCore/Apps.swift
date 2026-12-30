import Foundation

/// How hard a machine works. A number that nobody read is not there, and never 0.
public struct MachineLoad: Codable, Equatable, Sendable {
    public var cpuPct: Double?, memoryUsed: Int?, memoryTotal: Int?, uptimeSec: Int?, diskUsedPct: Double?, cores: Int?
    enum CodingKeys: String, CodingKey { case cpuPct = "cpu_pct", memoryUsed = "memory_used_bytes", memoryTotal = "memory_total_bytes", uptimeSec = "uptime_s", diskUsedPct = "disk_used_pct", cores }
    public init(cpuPct: Double? = nil, memoryUsed: Int? = nil, memoryTotal: Int? = nil, uptimeSec: Int? = nil, diskUsedPct: Double? = nil, cores: Int? = nil) {
        (self.cpuPct, self.memoryUsed, self.memoryTotal, self.uptimeSec, self.diskUsedPct, self.cores) = (cpuPct, memoryUsed, memoryTotal, uptimeSec, diskUsedPct, cores)
    }
    public var memoryPart: Double? {
        guard let memoryUsed, let memoryTotal, memoryTotal > 0 else { return nil }
        return Double(memoryUsed) / Double(memoryTotal)
    }
    /// "44 of 64 GB".
    public var memoryText: String? { memoryPart == nil ? nil : "\(AppWords.gigabytes(memoryUsed!)) of \(AppWords.gigabytes(memoryTotal!)) GB" }
    public var uptimeText: String? {
        guard let uptimeSec, uptimeSec >= 60 else { return nil }
        let (days, hours, minutes) = (uptimeSec / 86400, uptimeSec / 3600, uptimeSec / 60)
        return "Up " + (days > 0 ? HomeWords.many(days, "day", "days") : hours > 0 ? HomeWords.many(hours, "hour", "hours") : HomeWords.many(minutes, "minute", "minutes"))
    }
    /// From here on a disk needs a look, as everywhere in the app.
    public var isDiskFull: Bool { (diskUsedPct ?? 0) >= 80 }
}

/// One app of a machine, with every program, port and job that belongs to it.
public struct CLIApp: Codable, Equatable, Sendable, Identifiable {
    public struct Program: Codable, Equatable, Sendable {
        public let pid: Int, name: String, cpuPct: Double?, memory: Int?
        enum CodingKeys: String, CodingKey { case pid, name, cpuPct = "cpu_pct", memory = "memory_bytes" }
    }
    public struct Port: Codable, Equatable, Sendable {
        public let port: Int, scope: String, address: String?
        public var isAtHome: Bool { scope != "local" }
    }
    public let id, name, kind: String, cpuPct: Double?, memory: Int?, startedAt: String?
    public let programs: [Program]?, morePrograms: Int?, ports: [Port]?, jobs: [String]?, sites: [String]?, folder: String?
    /// What was joined by a guess: "name", "jobs", "sites", "folder".
    public let guesses: [String]?
    enum CodingKeys: String, CodingKey {
        case id, name, kind, cpuPct = "cpu_pct", memory = "memory_bytes", startedAt = "started_at", programs = "processes", morePrograms = "more_processes", ports, jobs, sites, folder, guesses
    }
}

public struct ReadGap: Codable, Equatable, Sendable { public let what, why: String, right: String? }

/// `minihost apps --json`: what runs on this Mac.
public struct CLIApps: CLIReport, Equatable {
    public let schemaVersion: Int, at: String, machine: MachineLoad?, apps: [CLIApp], gaps: [ReadGap]?
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", at, machine, apps, gaps }
}

/// `minihost added --json`: the machines that this Mac may read with a key of their own.
public struct CLIAdded: CLIReport, Equatable {
    public struct Job: Codable, Equatable, Sendable {
        public let id, name, state: String
        /// A job of Linux ends with what systemd calls its kind, and that says nothing about the job.
        public var shownName: String { HumanNaming.jobTitle(name.replacingOccurrences(of: #"\.(service|timer)$"#, with: "", options: .regularExpression)) }
    }
    public struct Machine: Codable, Equatable, Sendable, Identifiable {
        public let id, name, target, kind, state: String, reason, readAt, asOf, os: String?
        public let machine: MachineLoad?, jobs: [Job]?, apps: [CLIApp]?, gaps: [ReadGap]?
        enum CodingKeys: String, CodingKey { case id, name, target, kind, state, reason, readAt = "read_at", asOf = "as_of", os, machine, jobs, apps, gaps }
        public var isUp: Bool { state == "up" }
        /// Why it was not read, and what a person can do.
        public var trouble: String? {
            switch reason {
            case nil: isUp ? nil : "It was not read yet."
            case "no_answer": "It does not answer. It may be asleep or away."
            case "refused": "It refused the key. Add it again."
            case "host_changed": "It is not the machine that was added: its host key changed. Look at it before you add it again."
            case "script_gone": "The reading script is not there any more. Add it again."
            case "script_changed": "Somebody changed the reading script there. Look at it, then add it again."
            case "not_held": "The key could do more than read, so it was deleted here."
            case "barred": "The settings of this Mac keep it apart."
            default: "Its answer could not be read."
            }
        }
    }
    public let schemaVersion: Int, at: String, machines: [Machine], errors: [String]?
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", at, machines, errors }
}

/// `minihost add ask`, `add check` and `add forget`: one word for how it stands, and one sentence.
public struct CLIAddAnswer: CLIReport, Equatable {
    public let schemaVersion: Int, state: String, id, host, target, kind, name, text, undo: String?
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", state, id, host, target, kind, name, text, undo }
    public init(state: String, id: String? = nil, host: String? = nil, target: String? = nil, kind: String? = nil, name: String? = nil, text: String? = nil, undo: String? = nil) {
        (schemaVersion, self.state, self.id, self.host, self.target, self.kind, self.name, self.text, self.undo) = (1, state, id, host, target, kind, name, text, undo)
    }
}

extension MinihostCLIClient {
    public func fetchApps(timeout: TimeInterval = 20) -> Result<CLIResponse<CLIApps>, CLIError> { runJSON(["apps", "--json", "--timeout", "10s"], timeout: timeout) }
    public func fetchAdded(last: Bool = false, timeout: TimeInterval = 30) -> Result<CLIResponse<CLIAdded>, CLIError> { runJSON(["added", "--json"] + (last ? ["--last"] : []), timeout: timeout) }
    public func askMachine(_ host: String, timeout: TimeInterval = 15) -> Result<CLIResponse<CLIAddAnswer>, CLIError> { runJSON(["add", "ask", host, "--json"], timeout: timeout) }
    public func checkMachine(_ target: String, timeout: TimeInterval = 30) -> Result<CLIResponse<CLIAddAnswer>, CLIError> { runJSON(["add", "check", target, "--json"], timeout: timeout) }
    public func forgetMachine(_ id: String, timeout: TimeInterval = 15) -> Result<CLIResponse<CLIAddAnswer>, CLIError> { runJSON(["add", "forget", id, "--json"], timeout: timeout) }
}

public enum AppWords {
    static func gigabytes(_ bytes: Int) -> String { String(Int((Double(bytes) / 1_073_741_824).rounded())) }
    /// "1.9 GB", "420 MB".
    public static func memory(_ bytes: Int?) -> String? {
        guard let bytes, bytes > 0 else { return nil }
        let megabytes = Double(bytes) / 1_048_576
        return megabytes >= 100 ? String(format: "%.1f GB", megabytes / 1024) : "\(max(1, Int(megabytes.rounded()))) MB"
    }
    public static func percent(_ value: Double?) -> String? { value.map { $0 > 0 && $0 < 1 ? "<1%" : "\(Int($0.rounded()))%" } }
}

/// One row of the page Apps.
public struct AppRow: Equatable, Sendable, Identifiable {
    public enum Tone: Sendable { case ok, warn, err, info, muted }
    public struct Child: Equatable, Sendable, Identifiable {
        public enum Kind: Equatable, Sendable { case program, job(String), site }
        public let id: String, kind: Kind, name, word: String, tone: Tone?, cpu, memory: String?
    }
    public let id: String, app: CLIApp, machine: String, machineName: String
    public let word: String, tone: Tone
    /// The job behind a failure, to open it.
    public let failedJob: String?
    public let children: [Child]
    public var name: String { app.name }
    public var needsLook: Bool { tone == .err || tone == .warn }
    public var cpu: String { AppWords.percent(app.cpuPct) ?? "" }
    public var memory: String { AppWords.memory(app.memory) ?? "" }
    public var port: CLIApp.Port? { app.ports?.first { $0.isAtHome } ?? app.ports?.first }
    public func isGuess(_ part: String) -> Bool { app.guesses?.contains(part) == true }
    public var spoken: String { [name, "on \(machineName)", word, cpu.isEmpty ? "" : "\(cpu) processor", memory, port.map { "port \($0.port)" } ?? ""].filter { !$0.isEmpty }.joined(separator: ", ") }
}

/// The page Apps, as plain words. It is computed from the last answers each time and never stored.
public struct AppsPage: Equatable, Sendable {
    public enum Order: String, CaseIterable, Sendable { case name, status, cpu, memory, port }
    public let rows: [AppRow]
    public let subtitle: String
    public var needLook: [AppRow] { rows.filter(\.needsLook) }
    public var machines: [(id: String, name: String, rows: [AppRow])] {
        var order: [String] = []
        for row in rows where !order.contains(row.machine) { order.append(row.machine) }
        return order.map { id in let own = rows.filter { $0.machine == id }; return (id, own.first?.machineName ?? "", own) }
    }

    public static func == (a: AppsPage, b: AppsPage) -> Bool { a.rows == b.rows && a.subtitle == b.subtitle }

    /// - Parameter newPorts: the port numbers of this Mac that nobody called fine yet.
    public init(_ apps: CLIApps?, added: CLIAdded?, jobs: [CLIJobRow], newPorts: Set<Int> = [], macName: String, now: Date) {
        let byID = Dictionary(jobs.map { ($0.id, $0) }) { first, _ in first }
        var rows = (apps?.apps ?? []).map { Self.row($0, Thing.thisMac, macName, byID, newPorts, now) }
        let others = (added?.machines ?? []).filter { $0.apps != nil }
        for machine in others {
            rows += machine.apps!.map { Self.row($0, MyMachine.added(machine.id), machine.name, [:], [], now, isOld: !machine.isUp) }
        }
        self.rows = rows
        let count = 1 + others.count
        subtitle = apps == nil && others.isEmpty ? "" : "\(HomeWords.many(rows.count, "app", "apps")) on \(count == 1 ? macName : "\(count) machines")"
    }

    private static func row(_ app: CLIApp, _ machine: String, _ machineName: String, _ jobs: [String: CLIJobRow], _ newPorts: Set<Int>, _ now: Date, isOld: Bool = false) -> AppRow {
        let own = (app.jobs ?? []).compactMap { jobs[$0] }, failed = own.filter(\.isProblem)
        // One list after the other and each with its type: as one expression an older compiler gives up on it.
        var children: [AppRow.Child] = []
        for program in app.programs ?? [] {
            children.append(AppRow.Child(id: "pid:\(program.pid)", kind: .program, name: program.name, word: "", tone: nil, cpu: AppWords.percent(program.cpuPct), memory: AppWords.memory(program.memory)))
        }
        for job in own {
            let state = JobTable.state(job, pending: [])
            children.append(AppRow.Child(id: "job:\(job.id)", kind: .job(job.id), name: HumanNaming.jobTitle(job.name), word: state.label, tone: Self.tone(state), cpu: nil, memory: nil))
        }
        for site in app.sites ?? [] {
            children.append(AppRow.Child(id: "site:\(site)", kind: .site, name: site, word: "", tone: nil, cpu: nil, memory: nil))
        }
        let hasNewPort = (app.ports ?? []).contains { $0.isAtHome && newPorts.contains($0.port) }
        let word: String, tone: AppRow.Tone
        if isOld { (word, tone) = ("Not read lately", .muted) }
        else if !failed.isEmpty { (word, tone) = ("\(JobHealth.jobs(failed.count)) failed", .err) }
        else if hasNewPort { (word, tone) = ("New open port", .warn) }
        else if (app.programs ?? []).isEmpty { (word, tone) = ("Not running", .muted) }
        else { (word, tone) = ("Running", .ok) }
        return AppRow(id: "\(machine)|\(app.id)", app: app, machine: machine, machineName: machineName, word: word, tone: tone, failedJob: failed.first?.id, children: children)
    }

    static func tone(_ state: JobState) -> AppRow.Tone {
        switch state {
        case .failed: .err
        case .waiting, .notLoaded, .neverRun, .failedBefore, .noNews, .notSure: .warn
        case .unknown, .notRead, .idle: .muted
        case .running, .withAgent: .info
        case .healthy: .ok
        }
    }

    /// What the search and the filter leave, in the order of the picked column. The largest number comes first.
    public static func sorted(_ rows: [AppRow], by order: Order, isUp: Bool = false) -> [AppRow] {
        func before(_ a: AppRow, _ b: AppRow) -> Bool {
            func rank(_ row: AppRow) -> Int { [.err: 0, .warn: 1, .info: 2, .ok: 3, .muted: 4][row.tone] ?? 5 }
            switch order {
            case .name: return a.name.localizedStandardCompare(b.name) == .orderedAscending
            case .status: return (rank(a), a.name) < (rank(b), b.name)
            case .cpu: return (a.app.cpuPct ?? -1, a.app.memory ?? 0) > (b.app.cpuPct ?? -1, b.app.memory ?? 0)
            case .memory: return a.app.memory ?? 0 > b.app.memory ?? 0
            case .port: return a.port?.port ?? .max < b.port?.port ?? .max
            }
        }
        let all = rows.sorted(by: before)
        return isUp ? all.reversed() : all
    }

    public static func matches(_ row: AppRow, _ search: String) -> Bool {
        let words = search.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !words.isEmpty else { return true }
        let all = [row.name, row.machineName, row.app.folder ?? ""] + row.children.map(\.name) + (row.app.ports ?? []).map { String($0.port) }
        return all.contains { $0.lowercased().contains(words) }
    }

    /// The apps of this Mac that work the hardest. What macOS does by itself is no app of the person.
    public var hardest: [AppRow] { Array(Self.sorted(rows.filter { $0.machine == Thing.thisMac && $0.app.kind != "system" && ($0.app.cpuPct ?? 0) > 0 }, by: .cpu).prefix(3)) }
}
