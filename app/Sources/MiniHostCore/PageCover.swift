import Foundation

/// What a page shows in place of its content when its main answer was never read.
public enum PageCover: Equatable, Sendable {
    /// The first read runs or has not started.
    case reading
    /// The CLI is not on this Mac.
    case noHelper
    /// The first read failed. The amber line above says why.
    case nothing
    /// Not one part of a Mac without settings was read. Board FirstFailed.
    case silent
}

extension HostReads {
    public func cover(for section: AppSection) -> PageCover? {
        if section.isWide { return nil }
        if onlyLooks, section != .network, isSilent { return .silent }
        let main: HostPart = section == .network ? .topology : .status
        if readAt(main) != nil { return nil }
        guard let error = errors[main] else { return .reading }
        return error.kind == .missing ? .noHelper : .nothing
    }

    /// The other nodes do not wait for the Mini, so with them a page about all nodes is never covered. The list of addresses is always about this Mac.
    public func cover(for section: AppSection, _ nodes: NodeJobs, showsRoutes: Bool) -> PageCover? {
        if !showsRoutes, nodes.other != nil || (nodes.hasOthers && [.jobs, .overview, .needsYou].contains(section)) { return nil }
        return cover(for: section)
    }
}

/// The end of a job's log, and when the job wrote it last. An old log must not look like today's.
public struct LogTail: Equatable, Sendable {
    public var lines: [String] = []
    public var writtenAt: Date?
    public var isMissing = false
    /// The file is there, and macOS does not let this user read it.
    public var isLocked = false

    public init(lines: [String] = [], writtenAt: Date? = nil, isMissing: Bool = false, isLocked: Bool = false) {
        self.lines = lines; self.writtenAt = writtenAt; self.isMissing = isMissing; self.isLocked = isLocked
    }

    public static func read(path: String?) -> LogTail {
        guard let path, !path.isEmpty else { return LogTail() }
        let file = (path as NSString).expandingTildeInPath
        guard let facts = try? FileManager.default.attributesOfItem(atPath: file) else { return LogTail(isMissing: true) }
        let written = facts[.modificationDate] as? Date
        guard FileManager.default.isReadableFile(atPath: file) else { return LogTail(writtenAt: written, isLocked: true) }
        return LogTail(lines: HostActions.readRedactedLogTail(path: path), writtenAt: written)
    }

    public func writtenText(now: Date) -> String? {
        writtenAt.map { "Last written \(HumanNaming.dayOrTime(ISO8601DateFormatter().string(from: $0), now: now))" }
    }

    /// Nil when there are lines to show.
    public func note(for state: JobState, canRun: Bool) -> String? {
        if isMissing {
            return ["The log file is not there.", state.isOK ? "The job itself is fine." : "", canRun ? "Run it again to make a new log." : ""].filter { !$0.isEmpty }.joined(separator: " ")
        }
        if !lines.isEmpty { return nil }
        if isLocked { return "Mini Host may not read this log file." }
        return writtenAt == nil ? "This job has no log." : "The log is empty."
    }
}

/// One line about a network fault, in the place of the amber line. The worst fault wins, because it often causes the others.
public enum NetworkTrouble {
    public static func line(topology: CLITopologyReport?, status: CLIStatusSnapshot?, offlineSince: String?, now: Date) -> PageLine? {
        guard let topology, let net = topology.network else { return nil }
        let seen = HumanNaming.dayOrTime(topology.generatedAt, now: now)
        let nodes = status?.tailnet ?? []
        if net.internet == .silent {
            let box = net.wan.isp.split(separator: " ").first.map(String.init) ?? "internet"
            return PageLine(
                kind: .unplugged, lead: "No internet since \(HumanNaming.dayOrTime(offlineSince ?? topology.generatedAt, now: now)).",
                text: "Jobs still run. Public addresses and tailnet do not answer. Check the \(box) box."
            )
        }
        if net.mesh.state == "blind", !net.mesh.isNotSetUp, !net.mesh.isNotRead {
            let rest = net.wan.state == "up" && !nodes.isEmpty && nodes.allSatisfy(\.running) ? " Internet and tailnet are up." : ""
            return PageLine(kind: .unplugged, lead: "The router is not answering, seen at \(seen).", text: "Wi-Fi may still work.\(rest)")
        }
        let off = nodes.filter { !$0.running }
        if !off.isEmpty {
            let gone = unique(topology.services.filter { service in off.contains { $0.ip == service.bind } }.map(\.shownTitle))
            let other = nodes.first { node in node.running && topology.services.contains { $0.bind == node.ip && $0.name == "sshd" && $0.healthy } }
            let text = [
                gone.isEmpty ? "" : "\(HostReads.joined(gone)) \(gone.count == 1 ? "does" : "do") not answer there.",
                other.map { "SSH still works on \($0.name)." } ?? "",
            ]
            return PageLine(
                kind: .unplugged,
                lead: "\(HostReads.joined(off.map(\.name))) \(off.count == 1 ? "is" : "are") off the tailnet, seen at \(HumanNaming.dayOrTime(status?.at([.tailnet]), now: now)).",
                text: text.filter { !$0.isEmpty }.joined(separator: " ")
            )
        }
        let down = net.tunnels.filter { $0.seen == .down }
        guard let first = down.first else { return nil }
        let addresses = down.reduce(0) { $0 + ($1.routes?.count ?? 0) }, up = net.tunnels.filter { $0.seen == .up }.count
        let lead = down.count == 1 ? "Tunnel \(first.name.tidy(80)) is down, seen at \(seen)." : "\(down.count) tunnels are down, seen at \(seen)."
        let lost = addresses == 0 ? "" : "\(addresses) public \(addresses == 1 ? "address does" : "addresses do") not answer."
        let rest = up == 0 ? "" : (up == 1 ? "The other tunnel is up." : "The other \(up) tunnels are up.")
        return PageLine(kind: .unplugged, lead: lead, text: [lost, rest].filter { !$0.isEmpty }.joined(separator: " "))
    }

    /// The check that first saw no internet. Kept while it is away, and cleared by the first check that sees it again.
    /// `seen`: the time of that check, when it was not the one of the map.
    public static func offlineSince(_ since: String?, _ report: CLITopologyReport, seen: String? = nil) -> String? {
        report.network?.internet == .silent ? (since ?? seen ?? report.generatedAt) : nil
    }

    private static func unique(_ words: [String]) -> [String] {
        words.reduce(into: []) { if !$0.contains($1) { $0.append($1) } }
    }
}
