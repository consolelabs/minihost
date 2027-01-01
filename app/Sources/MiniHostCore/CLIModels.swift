import Foundation

/// An answer of the CLI, and the one version of it that this app can read.
public protocol CLIReport: Codable, Sendable {
    static var schema: Int { get }
}

extension CLIReport {
    public static var schema: Int { 1 }
}

extension CLIDeviceListReport {
    public static var schema: Int { 2 }
}

// MARK: - status --json

public struct CLIStatusSnapshot: CLIReport, Equatable {
    public let schemaVersion: Int
    public let checkedAt, host, status: String
    public let coreCount: Int
    public let metrics: CLISystemMetrics
    public let checks: CLIChecksResult
    public let disks: [CLIDiskStatus]
    public let tailnet: [CLITailnetNode]
    public let groups: [CLISystemGroup]
    public let pendingScripts: [CLIPendingScript]
    public let errors: [String]
    /// When each slow part was read. The CLI may keep one for 15 minutes, so it can be older than `checkedAt`.
    public var readAt: [String: String]?
    /// Its time is in `readAt`. An older CLI does not tell it.
    public var internetUp: Bool?
    /// Names of `host-tools.toml` that this Mac does not have. Their parts are empty, which is no error.
    public var notSetUp: [String]?
    /// True on a Mac without a settings file. An older CLI has no such field.
    public var noSettings: Bool?
    enum CodingKeys: String, CodingKey {
        case noSettings = "no_settings"
        case schemaVersion = "schema_version", checkedAt = "checked_at", host, status
        case coreCount = "core_count", metrics, checks, disks, tailnet, groups
        case pendingScripts = "pending_scripts", errors, readAt = "read_at", internetUp = "internet_up", notSetUp = "not_set_up"
    }

    enum SlowPart: String { case disks = "disk_links", tailnet, jobSystems = "job_systems", steps, internet, checks }

    public var internetReadAt: String { at([.internet]) }

    /// The time of the oldest fact in the answer itself and these parts of it.
    func at(_ parts: [SlowPart]) -> String {
        let times = [checkedAt] + parts.compactMap { readAt?[$0.rawValue] }
        return times.compactMap { text in JobRunFormatting.parseDate(text).map { (text, $0) } }.min { $0.1 < $1.1 }?.0 ?? checkedAt
    }
}

public struct CLISystemMetrics: Codable, Sendable, Equatable {
    public let load1, load5, load15, swapUsedMB, swapTotalMB: Double
    enum CodingKeys: String, CodingKey {
        case load1, load5, load15, swapUsedMB = "swap_used_mb", swapTotalMB = "swap_total_mb"
    }
}

public struct CLIChecksResult: Codable, Sendable, Equatable {
    public let passes, failures: [String]

    /// The probe of the checks can end with nothing. No check at all is not a pass.
    public var isRead: Bool { !passes.isEmpty || !failures.isEmpty }
    public var pillText: String { isRead ? "\(passes.count) / \(passes.count + failures.count) pass" : "Not read" }
}

/// The word for a part that this Mac does not have, in gray. Never a 0 and never an empty part.
public enum NotSetUp { public static let word = "Not set up" }

extension CLIStatusSnapshot {
    private func lacks(_ names: String...) -> Bool { names.contains { notSetUp?.contains($0) == true } }
    /// False when this Mac has no such part. True when it has one that gave no answer.
    public var hasChecks: Bool { checks.isRead || !lacks("checks") }
    public var hasTailnet: Bool { !tailnet.isEmpty || !lacks("tailnet") }
    public var hasJobs: Bool { !groups.isEmpty || !lacks("job_systems") }
    public var checksText: String { hasChecks ? checks.pillText : NotSetUp.word }
}

enum DiskLink {
    static let notRead = "Not read"
    static func isRead(_ word: String) -> Bool { !word.isEmpty && word != "not read" }
    static func text(_ link: String) -> String { link == "not set up" ? NotSetUp.word : isRead(link) ? link : notRead }
}

public struct CLIDiskStatus: Codable, Sendable, Equatable, Identifiable {
    public let id, volume, bus, link: String
    public let ownersEnabled, mounted, ok: Bool
    /// True when `diskutil` gave no answer. Then `mounted` says nothing. An older CLI does not tell it.
    public var notRead: Bool?
    /// As new as the answer. Nil when `df` did not tell it, and with an older CLI.
    public var usedPct: Int?
    public var isRead: Bool { notRead != true }
    public var linkText: String { DiskLink.text(link) }
    enum CodingKeys: String, CodingKey {
        case id, volume, bus, link, ownersEnabled = "owners_enabled", mounted, ok, notRead = "not_read", usedPct = "used_pct"
    }
}

public struct CLITailnetNode: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(name)|\(ip)" }
    public let name, ip, interface: String
    public let running, acceptRoutes: Bool
    enum CodingKeys: String, CodingKey {
        case name, ip, interface, running, acceptRoutes = "accept_routes"
    }
}

public struct CLISystemGroup: Codable, Sendable, Equatable, Identifiable {
    public let id, title: String
    public let rows: [CLIJobRow]
    /// Records that could not be read. One bad job must not hide the others.
    public let unreadable: Int

    enum CodingKeys: String, CodingKey { case id, title, rows }

    public init(id: String, title: String, rows: [CLIJobRow], unreadable: Int = 0) {
        self.id = id; self.title = title; self.rows = rows; self.unreadable = unreadable
    }

    private struct Record: Decodable {
        let row: CLIJobRow?
        init(from decoder: Decoder) { row = try? CLIJobRow(from: decoder) }
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        let records = try values.decode([Record].self, forKey: .rows)
        self.init(
            id: try values.decode(String.self, forKey: .id), title: try values.decode(String.self, forKey: .title),
            rows: records.compactMap(\.row), unreadable: records.filter { $0.row == nil }.count
        )
    }
}

public struct CLIJobRunRecord: Codable, Sendable, Equatable {
    public let start: String
    public let end: String?
    public let status: String?
    public let exitCode: Int?
    public let durationSec: Int?
    public let source: String
    enum CodingKeys: String, CodingKey {
        case start, end, status, exitCode = "exit_code", durationSec = "duration_sec", source
    }
    public init(start: String, end: String? = nil, status: String? = nil, exitCode: Int? = nil, durationSec: Int? = nil, source: String) {
        self.start = start; self.end = end; self.status = status; self.exitCode = exitCode; self.durationSec = durationSec; self.source = source
    }
}

public struct CLIJobResult: Codable, Sendable, Equatable {
    public let seenAt, status: String
    public let beforeRestart: Bool
    enum CodingKeys: String, CodingKey { case seenAt = "seen_at", status, beforeRestart = "before_restart" }
    public init(seenAt: String, status: String, beforeRestart: Bool) { self.seenAt = seenAt; self.status = status; self.beforeRestart = beforeRestart }
}

public struct CLIJobRow: Codable, Sendable, Equatable, Identifiable {
    /// `NodeJobs` puts the node in front for a job that is not on the Mini.
    public private(set) var id: String
    public let name, domain, lastExitText, packaging: String
    public let isStage, isRoot, running, canKickstart: Bool
    public let lastExitCode: Int?
    public private(set) var logPath: String?
    public let associatedBundleID: String?
    /// Absent from CLIs that predate the field.
    public let state: String?
    public let restartedAfterExit: Int?
    public let lastRuns: [CLIJobRunRecord]?
    public let nextRun: String?
    public let lastDurationSec: Int?
    /// "scheduled", "always_on" or "on_demand", from the plist. Absent for a stage and from older CLIs.
    public let startMode: String?
    public var restartNote: String? { restartedAfterExit.map { "restarted after exit \($0)" } }
    /// The first time it was due since the Mac started, when it has not run since.
    public var missedRun: String?
    /// Where the job runs. The CLI does not say it inside of a job: `NodeJobs` sets it for the rows of another node.
    public var node = JobNode.mini
    /// The same job as a row of another node.
    func on(_ node: JobNode) -> CLIJobRow {
        var row = self
        (row.id, row.node) = ("\(node.id)/\(id)", node)
        // The CLI sends none. A path of another Mac would open a file of this one.
        if !node.allows(.readLog) { row.logPath = nil }
        return row
    }
    /// How often launchd started the job since it was loaded. Absent for a step, and when launchd gave no answer.
    public var runCount: Int?
    /// When the Mac started. Absent from CLIs that keep no runs.
    public var bootTime: String?
    /// Every run of the last day that the CLI knows, the oldest first.
    public var dayRuns: [CLIDayRun]?
    /// Runs of today are missing in `dayRuns`. Absent when none are.
    public var dayRunsCut: Bool?
    /// When the job is due until midnight, from its schedule. Absent for a step, which has only `nextRun`, and for a job that is off or not loaded.
    public var laterToday: [CLIDueRuns]?
    /// The seconds between two runs of a job that has no fixed times.
    public var intervalSec: Int?
    /// The last result that the CLI saw, also from before a restart of the Mac.
    public var lastResult: CLIJobResult?
    /// The last time the CLI saw it work. Later failures and days do not take it away.
    public var lastGood: String?
    /// "crash_loop" for an always-on job that starts again all the time.
    public var failure: String?
    /// What the CLI saw of it, for its logo.
    public var evidence: LogoEvidence?
    /// What became of its failure after Hand to agent. The CLI does not know it: `CLIStatusSnapshot.marked` sets it.
    public var issue = IssueState.none
    public var isIssueUnsure = false

    /// The state on every screen: what launchd says, and who has the failure now.
    public var lastRunState: JobState {
        switch issue {
        case .none, .fixed: return resultState
        case .withAgent: return .withAgent
        case .noNews: return isIssueUnsure ? .notSure : .noNews
        // Also when launchd forgot the failure: the job is open until a run works or the owner lets it go.
        case .asking, .sending, .notSent, .notSure, .failedAgain: return .failed
        }
    }
    /// What launchd says, whoever has the job.
    public var resultState: JobState {
        // For a CI node the word means paused, or no new work. For a job of the Mini it means that there is no result.
        if node.access == .runnerpool, state == "waiting" { return .waiting }
        let state = JobState.of(cliState: state, running: running, exitCode: lastExitCode, exitText: lastExitText)
        guard state == .neverRun, missedRun == nil else { return state }
        guard startMode == "on_demand" || startMode == "scheduled" || nextRun != nil else { return state }
        return lastResult?.status == "failed" ? .failedBefore : .idle
    }
    /// Why there is no result of this start of the Mac, and what the last one was.
    public func noRunText(now: Date) -> String? {
        let before = lastResult.map { " The last result \($0.beforeRestart ? "before it " : "")was \($0.status == "ok" ? "good" : $0.status), seen \(HumanNaming.dayAndTime($0.seenAt, now: now))." } ?? ""
        switch resultState {
        // The counter starts again with each load, so a result after the restart means that the job was loaded again.
        case .idle, .failedBefore: return "Not run since \(lastResult?.beforeRestart == false ? "it was loaded" : "the restart").\(before)"
        case .neverRun: return (missedRun.map { "It was due \(HumanNaming.dayAndTime($0, now: now)) and did not run." } ?? "It has not run.") + before
        default: return nil
        }
    }
    /// It counts in the sidebar, on Overview and in the menu bar.
    public var isProblem: Bool { node.isCurrent && lastRunState.isOpenFailure }
    /// A node that did not answer cannot say that a job runs now.
    public var runsNow: Bool { node.isCurrent && running }
    enum CodingKeys: String, CodingKey {
        case lastGood = "last_good"
        case id, name, domain, isStage = "is_stage", isRoot = "is_root", running
        case lastExitCode = "last_exit_code", lastExitText = "last_exit_text"
        case logPath = "log_path", canKickstart = "can_kickstart", packaging
        case associatedBundleID = "associated_bundle_id"
        case state, restartedAfterExit = "restarted_after_exit"
        case lastRuns = "last_runs", nextRun = "next_run", lastDurationSec = "last_duration_sec", startMode = "start_mode"
        case failure, missedRun = "missed_run", lastResult = "last_result", runCount = "run_count", bootTime = "boot_time", dayRuns = "day_runs", dayRunsCut = "day_runs_cut"
        case laterToday = "later_today", intervalSec = "interval_sec", evidence
    }
    public init(
        id: String, name: String, domain: String, isStage: Bool, isRoot: Bool,
        running: Bool, lastExitCode: Int?, lastExitText: String, logPath: String?,
        canKickstart: Bool, packaging: String, associatedBundleID: String? = nil,
        state: String? = nil, restartedAfterExit: Int? = nil,
        lastRuns: [CLIJobRunRecord]? = nil, nextRun: String? = nil, lastDurationSec: Int? = nil, startMode: String? = nil
    ) {
        self.id = id; self.name = name; self.domain = domain; self.isStage = isStage
        self.isRoot = isRoot; self.running = running; self.lastExitCode = lastExitCode
        self.lastExitText = lastExitText; self.logPath = logPath
        self.canKickstart = canKickstart; self.packaging = packaging
        self.associatedBundleID = associatedBundleID
        self.state = state; self.restartedAfterExit = restartedAfterExit
        self.lastRuns = lastRuns; self.nextRun = nextRun; self.lastDurationSec = lastDurationSec; self.startMode = startMode
    }
}

public struct CLIPendingScript: Codable, Sendable, Equatable, Identifiable {
    public var id: String { path }
    public let name, path, reason: String
    public init(name: String, path: String, reason: String) {
        self.name = name; self.path = path; self.reason = reason
    }
}

// MARK: - doctor --json

public struct CLIDoctorReport: CLIReport, Equatable {
    public let schemaVersion: Int
    public let checkedAt, host, section: String
    public let summary: CLIDoctorSummary
    public let findings: [CLIDoctorFinding]
    public let errors: [String]
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", checkedAt = "checked_at"
        case host, section, summary, findings, errors
    }
}

public struct CLIDoctorSummary: Codable, Sendable, Equatable {
    public let pass, warn, fail, skip: Int
}

public struct CLIDoctorFinding: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(section)|\(name)|\(status)|\(message)" }
    public let section, name, status, message: String
    public let code: String?
}

// MARK: - topology --json

public struct CLITopologyReport: CLIReport, Equatable {
    public let schemaVersion: Int
    public let generatedAt, host: String
    public let machines: [CLIMachine]
    public let tailnets: [CLITailnet]
    public var disks: [CLITopologyDisk]
    public let services: [CLIService]
    public let systems: [CLISystemNode]
    public let endpoints: [CLIEndpoint]
    public let links: [CLILink]
    public let isolationRules: [CLIIsolationRule]
    public var network: CLINetworkBlock?
    public let errors: [String]
    public var notSetUp: [String]?
    public var noSettings: Bool?
    /// False when this Mac has no list of its tunnels, and none was seen.
    public var hasTunnels: Bool { network?.seenTunnels.isEmpty == false || notSetUp?.contains("tunnel") != true }
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", generatedAt = "generated_at", host
        case machines, tailnets, disks, services, systems, endpoints, links
        case isolationRules = "isolation_rules", network, errors, notSetUp = "not_set_up", noSettings = "no_settings"
    }
}

public struct CLIMachine: Codable, Sendable, Equatable, Identifiable {
    public let id, hostname: String
    public let lanIP: String?
    public let tailnetIPs, roles, users: [String]
    public let reachable: Bool
    enum CodingKeys: String, CodingKey {
        case id, hostname, lanIP = "lan_ip", tailnetIPs = "tailnet_ips", roles, users, reachable
    }
}

public struct CLITailnet: Codable, Sendable, Equatable, Identifiable {
    public let id, scope: String
    public let nodes: [String]
}

public struct CLITopologyDisk: Codable, Sendable, Equatable, Identifiable {
    public let id, volume, mount, tier, bus: String
    public var link: String
    public let ownersEnabled: Bool
    public var ok: Bool
    public var usedPct: Int
    public var notRead: Bool?
    /// An older CLI does not tell it.
    public var mounted: Bool?
    /// From here on the disk is too full. An older CLI does not tell it, and then it is 80.
    public var maxUsedPct: Int?
    /// Only for a disk of Time Machine, and only when its last backup is too old: the sentence that says so.
    public var backupLate: String?
    public var isFull: Bool { usedPct >= limit }
    var limit: Int { maxUsedPct ?? 80 }
    public var isGone: Bool { isRead && mounted == false }
    public var isRead: Bool { notRead != true }
    enum CodingKeys: String, CodingKey {
        case id, volume, mount, tier, bus, link
        case ownersEnabled = "owners_enabled", usedPct = "used_pct", ok, notRead = "not_read", mounted
        case maxUsedPct = "max_used_pct", backupLate = "backup_late"
    }
    /// "Not read" when the link is empty: then nobody knows the cable, and it is not a wrong one.
    public var linkText: String { DiskLink.text(link) }
}

public struct CLIService: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(name)|\(bind)|\(port)" }
    public let name, bind, ownerJob: String
    public let port: Int
    public let healthy: Bool
    /// Nobody asked it, so `healthy` is false and says nothing. An older CLI does not tell it.
    public var notRead: Bool?
    /// The words of the settings of the host. An older CLI does not tell them.
    public let title, line, sign: String?
    /// What the CLI saw of it, for its logo.
    public var evidence: LogoEvidence?
    enum CodingKeys: String, CodingKey {
        case name, bind, port, ownerJob = "owner_job", healthy, notRead = "not_read", title, line, sign, evidence
    }
    var shownTitle: String { title.flatMap { $0.shown().isEmpty ? nil : $0.shown() } ?? HumanNaming.serviceTitle(name) }
}

public struct CLISystemNode: Codable, Sendable, Equatable, Identifiable {
    public let id, kind, label: String
    public let jobs: [CLIJobNode]
}

public struct CLIJobNode: Codable, Sendable, Equatable, Identifiable {
    public var id: String { label }
    public let label, domain, user, packaging, state: String
    public let owner, associatedBundleID: String?
    public let lastExitCode: Int?
    public let heartbeatPresent: Bool
    enum CodingKeys: String, CodingKey {
        case label, domain, user, owner, packaging
        case associatedBundleID = "associated_bundle_id", state
        case lastExitCode = "last_exit_code", heartbeatPresent = "heartbeat_present"
    }
}

public struct CLIEndpoint: Codable, Sendable, Equatable, Identifiable {
    public let id, kind, url, ownerScope: String
    enum CodingKeys: String, CodingKey {
        case id, kind, url, ownerScope = "owner_scope"
    }
}

public struct CLILink: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(from)->\(to)|\(kind)" }
    public let from, to, kind, status: String
}

public struct CLIIsolationRule: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(from)->\(to)" }
    public let from, to, expected, status: String
    public let reason: String?
    /// A rule that was not read is no alarm. Every other word than "ok" is one.
    var isBroken: Bool { status != "ok" && !isUnread }
    var isUnread: Bool { status == "not_read" }
}

public struct CLINetworkBlock: Codable, Sendable, Equatable {
    public let collectedAt: String
    public let cacheAgeSec: Int
    public var wan: CLIWANInfo
    public let speed: CLISpeedInfo
    public var latency: CLILatencyInfo
    public let dns: CLIDNSInfo
    public let mesh: CLIMeshInfo
    public let tailscalePeers: [CLITailscalePeer]
    public let tunnels: [CLITunnelInfo]
    /// Nil from an older CLI. `wayOut` is own, private or not_known.
    public var privateNetworks: [CLIPrivateNetwork]?, wayOut: String?
    enum CodingKeys: String, CodingKey {
        case collectedAt = "collected_at", cacheAgeSec = "cache_age_sec"
        case wan, speed, latency, dns, mesh, tailscalePeers = "tailscale_peers", tunnels, privateNetworks = "private_networks", wayOut = "way_out"
    }
}

public struct CLIWANInfo: Codable, Sendable, Equatable {
    public var state: String
    public let publicIP, isp, ontModel, routerWANIP, routerWANProto: String
    public let lanInterface, lanIP, preferredDERP, source, mode: String
    public let doubleNAT, udpDirect: Bool
    public let linkInternet: Int
    public let forwardedUDPPorts: [Int]
    enum CodingKeys: String, CodingKey {
        case state, publicIP = "public_ip", isp, doubleNAT = "double_nat", ontModel = "ont_model"
        case routerWANIP = "router_wan_ip", routerWANProto = "router_wan_proto"
        case linkInternet = "link_internet", lanInterface = "lan_interface", lanIP = "lan_ip"
        case forwardedUDPPorts = "forwarded_udp_ports", udpDirect = "udp_direct"
        case preferredDERP = "preferred_derp", source, mode
    }
}

public struct CLISpeedInfo: Codable, Sendable, Equatable {
    public let cachedAt: String?
    public let stale: Bool
    public let downloadMbps, uploadMbps, baseRTTMS: Double?
    public let dlResponsivenessRPM, ulResponsivenessRPM: Int?
    public let source, mode: String
    enum CodingKeys: String, CodingKey {
        case cachedAt = "cached_at", stale, downloadMbps = "download_mbps"
        case uploadMbps = "upload_mbps", dlResponsivenessRPM = "dl_responsiveness_rpm"
        case ulResponsivenessRPM = "ul_responsiveness_rpm", baseRTTMS = "base_rtt_ms", source, mode
    }
}

public struct CLILatencyInfo: Codable, Sendable, Equatable {
    public let gatewayMS: Double?
    public var cloudflareMS, preferredDERPMS: Double?
    public let source, mode: String
    enum CodingKeys: String, CodingKey {
        case gatewayMS = "gateway_ms", cloudflareMS = "cloudflare_1_1_1_1_ms"
        case preferredDERPMS = "preferred_derp_ms", source, mode
    }
}

public struct CLIDNSInfo: Codable, Sendable, Equatable {
    public let verdict, routerIP, source, mode: String
    public let dotEnabled, dnssecEnabled: Bool
    /// The setting came back empty, so `false` is not "off". An older CLI does not tell it.
    public let dotNotRead, dnssecNotRead: Bool?
    public let dotServers, localResolvers: [String]
    enum CodingKeys: String, CodingKey {
        case verdict, routerIP = "router_ip", dotEnabled = "dot_enabled"
        case dnssecEnabled = "dnssec_enabled", dotServers = "dot_servers"
        case dotNotRead = "dot_not_read", dnssecNotRead = "dnssec_not_read"
        case localResolvers = "local_resolvers", source, mode
    }
}

public struct CLIMeshInfo: Codable, Sendable, Equatable {
    /// Somebody asked the router and got nothing. Without its login nobody asked, and then it is only not connected.
    /// This host names no script for a router, so nobody asked and nothing is wrong. The words are `notSetUp` of the CLI.
    public var isNotSetUp: Bool { reason == "not set up on this host" }
    public var isNotRead: Bool { !isNotSetUp && reason.map { why in !["could not read", "resolved EMPTY", "secret-cache-read"].contains { why.contains($0) } } == true }
    public let state, mainRouter, source, mode, note: String
    public let reason: String?
    public let cpuPct: Double?
    public let ramUsedMB, ramTotalMB, uptimeSec: Int?
    public let onlineClientsTotal, offlineClientsKnown: Int
    public let nodes: [CLIMeshNode]
    enum CodingKeys: String, CodingKey {
        case state, reason, mainRouter = "main_router", cpuPct = "cpu_pct"
        case ramUsedMB = "ram_used_mb", ramTotalMB = "ram_total_mb", uptimeSec = "uptime_sec"
        case onlineClientsTotal = "online_clients_total"
        case offlineClientsKnown = "offline_clients_known", nodes, source, mode, note
    }
}

public struct CLIMeshNode: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(alias)|\(role)" }
    public let alias, role, backhaul, firmware: String
    public let online, updatePending: Bool
    public let rssiDBM: Int?
    public let signalGrade: String?
    public let onlineClients: Int
    enum CodingKeys: String, CodingKey {
        case alias, role, online, backhaul, rssiDBM = "rssi_dbm", signalGrade = "signal_grade"
        case firmware, updatePending = "update_pending", onlineClients = "online_clients"
    }
}

public struct CLITailscalePeer: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(node)|\(ip)" }
    public let node, ip, viaLocal, path, relay, lastSeen, source, mode: String
    public let online: Bool
    public let rttMS: Double?
    enum CodingKeys: String, CodingKey {
        case node, ip, viaLocal = "via_local", online, path, relay
        case rttMS = "rtt_ms", lastSeen = "last_seen", source, mode
    }
}

public struct CLITunnelInfo: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(name)|\(subjob)" }
    public let name, job, subjob, state, source, mode: String
    public let pid, connections: Int?
    public let restarts: Int
    public let edgeColo: String?
    /// When it last dropped. Nil when it did not, and when nobody knows.
    public let lastRestart: String?
    public let routes: [String]?
    enum CodingKeys: String, CodingKey {
        case name, job, subjob, state, pid, restarts, edgeColo = "edge_colo", lastRestart = "last_restart"
        case connections, routes, source, mode
    }
}

// MARK: - device list --json

public struct CLIDeviceListReport: CLIReport, Equatable {
    public let schemaVersion: Int
    public let checkedAt: String
    public let devices: [CLIDeviceView]
    public let isolationRules: [CLIIsolationRule]
    public let errors: [String]
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", checkedAt = "checked_at"
        case devices, isolationRules = "isolation_rules", errors
    }
    /// Nobody read if one of its machines is on, or if one of its rules is kept.
    var isPartUnread: Bool { devices.contains(where: \.isUnread) || isolationRules.contains(where: \.isUnread) }
}

public struct CLIDeviceView: Codable, Sendable, Equatable, Identifiable {
    public let id, role, state, tailnet, tailscaleName, tailscaleIP, sshAlias, sshUser: String
    public let roles, expectedServices: [String]
    public let sshResolvedHost, runnerpoolState, archivedAt: String?
    public let sshPort: Int?
    public let online: Bool?
    public let primaryHost: Bool
    /// The command leaves `online` out when Tailscale gave no answer.
    var isUnread: Bool { online == nil && state == "joined" }
    enum CodingKeys: String, CodingKey {
        case id, role, roles, state, tailnet, tailscaleName = "tailscale_name"
        case tailscaleIP = "tailscale_ip", sshAlias = "ssh_alias", sshUser = "ssh_user"
        case sshResolvedHost = "ssh_resolved_host", sshPort = "ssh_port"
        case runnerpoolState = "runnerpool_state", online, primaryHost = "primary_host"
        case archivedAt = "archived_at", expectedServices = "expected_services"
    }
}

// MARK: - plan, apply, rollback --json

public struct CLIPlanReport: CLIReport, Equatable {
    public let schemaVersion: Int
    public let generatedAt, planID, host, target: String
    public let diffEmpty, duplicateRootSlot: Bool
    public let refusalCode: String?
    public let steps: [CLIPlanStep]
    /// Steps that change only how macOS shows a job: no work for a person, so they count nowhere. An older CLI has none.
    public var notes: [CLIPlanStep]?
    public var shownNotes: [CLIPlanStep] { notes ?? [] }
    public let ignoredUnmanaged, errors: [String]
    public var noSettings: Bool?
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", generatedAt = "generated_at", planID = "plan_id"
        case host, target, diffEmpty = "diff_empty", duplicateRootSlot = "duplicate_root_slot"
        case refusalCode = "refusal_code", steps, notes, ignoredUnmanaged = "ignored_unmanaged", errors, noSettings = "no_settings"
    }
}

public struct CLIPlanStep: Codable, Sendable, Equatable, Identifiable {
    public let id, target, action, subject, summary, privilege, rollbackKind: String
    public let estateRootVerb, rootSlot, commandHint: String?
    public let requiresBootout: Bool
    enum CodingKeys: String, CodingKey {
        case id, target, action, subject, summary, privilege
        case estateRootVerb = "estate_root_verb", rootSlot = "root_slot"
        case rollbackKind = "rollback_kind", requiresBootout = "requires_bootout"
        case commandHint = "command_hint"
    }
}

public struct CLIHumanGate: Codable, Sendable, Equatable {
    public let code, reason: String
    public let command: String?
}

public struct CLIApplyResult: CLIReport, Equatable {
    public let schemaVersion: Int
    public let planID, host, target: String
    public let dryRun: Bool
    public let finalState: String
    public let steps: [CLIPlanStep]
    public let applied, reverted: [String]
    public let humanGate: CLIHumanGate?
    public let errorCode, error: String?
    /// Steps that ran and cannot be undone. Left out by the CLI when there are none.
    public var notReverted: [String]?
    /// The plan behind a dry run. Nil when the CLI stopped before it made one, and with an older CLI.
    public var plan: CLIPlanReport?
    enum CodingKeys: String, CodingKey {
        case plan, schemaVersion = "schema_version", planID = "plan_id", host, target
        case dryRun = "dry_run", finalState = "final_state", steps, applied, reverted
        case humanGate = "human_gate", errorCode = "error_code", error, notReverted = "not_reverted"
    }
}

public struct CLIRollbackStep: Codable, Sendable, Equatable, Identifiable {
    public let id, target, action, subject, privilege, rollbackKind: String
    enum CodingKeys: String, CodingKey {
        case id, target, action, subject, privilege, rollbackKind = "rollback_kind"
    }
    public init(id: String, target: String, action: String, subject: String, privilege: String, rollbackKind: String) {
        self.id = id; self.target = target; self.action = action
        self.subject = subject; self.privilege = privilege; self.rollbackKind = rollbackKind
    }
}

public struct CLIRollbackResult: CLIReport, Equatable {
    public let schemaVersion: Int
    public let planID: String
    public let dryRun: Bool
    public let finalState: String
    public let reverted: [String]
    public let steps: [CLIRollbackStep]?
    public let humanGate: CLIHumanGate?
    public let errorCode, error: String?
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", planID = "plan_id", dryRun = "dry_run"
        case finalState = "final_state", reverted, steps, humanGate = "human_gate"
        case errorCode = "error_code", error
    }
    public init(
        schemaVersion: Int, planID: String, dryRun: Bool, finalState: String,
        reverted: [String], steps: [CLIRollbackStep]? = nil,
        humanGate: CLIHumanGate?, errorCode: String?, error: String?
    ) {
        self.schemaVersion = schemaVersion; self.planID = planID; self.dryRun = dryRun
        self.finalState = finalState; self.reverted = reverted; self.steps = steps
        self.humanGate = humanGate; self.errorCode = errorCode; self.error = error
    }
}

extension CLITopologyReport {
    /// The map with what a later status knows: the internet and the disks. So the menu tells both without a new map.
    public func with(_ status: CLIStatusSnapshot) -> CLITopologyReport {
        func isLater(_ parts: [CLIStatusSnapshot.SlowPart]) -> Bool {
            guard let seen = JobRunFormatting.parseDate(status.at(parts)), let map = JobRunFormatting.parseDate(generatedAt) else { return false }
            return seen > map
        }
        var map = self
        if let isUp = status.internetUp, isLater([.internet]), let internet = network?.internet, isUp == (internet == .silent) {
            map.network?.wan.state = isUp ? "up" : "down"
            // A delay is an answer, but this one is from before.
            if !isUp {
                map.network?.latency.cloudflareMS = nil
                map.network?.latency.preferredDERPMS = nil
            }
        }
        guard isLater([]) else { return map }
        for index in map.disks.indices {
            guard let disk = status.disks.first(where: { $0.id == map.disks[index].id }) else { continue }
            if let full = disk.usedPct { map.disks[index].usedPct = full }
            // The rest of an outer disk can be from an earlier read.
            if disk.id != "internal", isLater([.disks]) { (map.disks[index].link, map.disks[index].notRead, map.disks[index].mounted) = (disk.link, disk.notRead, disk.mounted) }
            if disk.id == "internal" || isLater([.disks]) { map.disks[index].ok = disk.ok }
            if map.disks[index].isGone { map.disks[index].usedPct = 0 }
        }
        return map
    }
}

extension CLIStatusSnapshot {
    /// What did not answer, in few words: "df, 2 jobs".
    public var silentText: String {
        let unread = groups.reduce(0) { $0 + $1.unreadable }
        let probes = errors.map { error in String(error.prefix { $0 != ":" }).replacingOccurrences(of: " probe failed", with: "").replacingOccurrences(of: " failed", with: "") }
        return (probes + (unread > 0 ? [JobHealth.jobs(unread)] : [])).joined(separator: ", ")
    }

    /// The same answer with what the app knows about each failure.
    public func marked(with book: IssueBook) -> CLIStatusSnapshot {
        let marked = groups.map { group in
            CLISystemGroup(id: group.id, title: group.title, rows: group.rows.map { row in
                var row = row
                (row.issue, row.isIssueUnsure) = (book.state(row.id), book.entries[row.id]?.unsure == true)
                return row
            }, unreadable: group.unreadable)
        }
        return CLIStatusSnapshot(
            schemaVersion: schemaVersion, checkedAt: checkedAt, host: host, status: status, coreCount: coreCount, metrics: metrics, checks: checks, disks: disks, tailnet: tailnet,
            groups: marked, pendingScripts: pendingScripts, errors: errors, readAt: readAt, internetUp: internetUp, notSetUp: notSetUp, noSettings: noSettings
        )
    }
}
