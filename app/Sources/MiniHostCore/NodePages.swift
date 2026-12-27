import Foundation

/// What the pages next to Jobs say about a node. Boards Overview, NodesPane, NodesNeedsYou, SetupScrolled, NetworkScrolled and TopologyMap.
extension FleetNode {
    /// The one word for its state, on every page: "Up", "Asleep", "Refused". "Up at 20:20" is a word of before.
    public var stateWord: String { (word ?? "Up").components(separatedBy: ",")[0] }
    /// Up now, and nothing about it is wrong or not known.
    public var isUp: Bool { isCurrent && troubleText == nil }

    /// The same word for a head that counts.
    var headWord: String {
        stateWord == "Not read yet" ? "not read" : stateWord.lowercased()
    }

    func overviewText(jobs: Int, now: Date) -> String {
        let from = record.asOf.map { HumanNaming.dayOrTime($0, now: now) }
        if access == .liveness { return "Up or down only, from Watchkeeper\(from.map { ", last heard \($0)" } ?? "")" }
        guard isCurrent else { return jobs == 0 ? "No rows yet" : "\(JobHealth.jobs(jobs)), from \(from ?? "--:--")" }
        if let runner = record.runner {
            return "Runner \(runner.connected == false ? "not connected" : runner.state), \(runner.runningJobs.map { "\(JobHealth.jobs($0)) running, " } ?? "")view only"
        }
        let load = record.load.map { String(format: ", load %.1f", $0.load1) } ?? "", disk = record.disks?.first.map { ", disk \($0.usedPct)%" } ?? ""
        return "\(JobHealth.jobs(jobs))\(load)\(disk)"
    }

    /// The row on Setup. `mini`: the version of the CLI on the Mini.
    public func setup(mini: String?) -> (text: String, word: String, command: String?) {
        switch access {
        case .liveness: return ("Read from Watchkeeper. Mini Host never connects to it.", "Kept apart", nil)
        case .runnerpool: return ("Read from Runnerpool Hub with a view-only token. Nothing to set up there.", isUp ? "View only" : stateWord, nil)
        default:
            if isRefused, let line { return ("\(line.lead) \(line.text)", stateWord, command) }
            guard let own = Self.known(record.cliVersion) else { return ("Read over SSH. The version of its CLI is not known.", isUp ? "Not known" : stateWord, nil) }
            if !isUp { return ("CLI \(own) when it last answered. Read over SSH.", stateWord, nil) }
            guard let mini = Self.known(mini) else { return ("CLI \(own). The version on the Mini is not known.", "Not known", nil) }
            if own == mini { return ("CLI \(own), as on the Mini. Read over SSH.", "Up to date", nil) }
            let isOlder = Self.isOlder(own, than: mini)
            return ("CLI \(own), the Mini has \(mini). Its rows still show.", isOlder ? "CLI is older" : "CLI differs", isOlder ? pushCommand : nil)
        }
    }

    private static func known(_ version: String?) -> String? { version.flatMap { $0.first?.isNumber == true ? $0 : nil } }
    /// False when one of them is not known. A release and a build of the same version are different, and none of them is older.
    static func isOlder(_ version: String?, than other: String?) -> Bool {
        guard let version = known(version), let other = known(other) else { return false }
        // "1.4" and "1.4.0" are the same.
        let number = { (version: String) in version.prefix { $0.isNumber || $0 == "." }.replacingOccurrences(of: "(\\.0*)+$", with: "", options: .regularExpression) }
        return number(version).compare(number(other), options: .numeric) == .orderedAscending
    }

    public func networkText(pool: String?) -> String {
        let pool = pool.flatMap { $0.isEmpty ? nil : ", pool: \($0)" } ?? ""
        return access == .liveness ? "Kept apart. Only Watchkeeper speaks for it" : (access == .runnerpool ? "CI part from Runnerpool Hub" : "Jobs, disk and load over SSH") + pool
    }

    /// The third line of its box on the map.
    var mapText: String { "\(stateWord) · \(access == .runnerpool ? "CI part only" : "jobs, disk, load")" }

    /// The lines of the pane that only another node has.
    func facts(now: Date) -> [(name: String, value: String)] {
        var out = [(name: "Read", value: "\(HumanNaming.dayOrTime(record.asOf, now: now)), \(access == .runnerpool ? "from the Hub" : "over SSH")")]
        if let runner = record.runner {
            if let heard = JobRunFormatting.parseDate(runner.lastContact) {
                let seconds = Int(now.timeIntervalSince(heard))
                out.append(("Last contact", (0 ..< 60).contains(seconds) ? "\(seconds) s ago" : HumanNaming.ago(runner.lastContact, now: now)))
            }
            if let count = runner.runningJobs { out.append(("Running jobs", "\(count)")) }
            if let disk = runner.disk { out.append(("Disk", disk == "normal" ? "ok" : disk.replacingOccurrences(of: "_", with: " "))) }
        }
        return out
    }
}

/// Something on another node that the owner has to know now: a failed job where the node answers, or a host that is down.
public struct NodeWarning: Equatable, Sendable, Identifiable {
    public let id, text: String
}

extension NodeJobs {
    /// The Mini has its own words. A node that sleeps, is old or refused never warns, whatever its last rows say.
    public var warnings: [NodeWarning] {
        others.filter { $0.kind == .down }.map { NodeWarning(id: $0.id, text: $0.troubleText ?? "") } + others.compactMap { node in
            let open = failing(node.id)
            return open == 0 ? nil : NodeWarning(id: node.id, text: "\(JobHealth.jobs(open)) failed on \(node.name)")
        }
    }

    /// The ones of the nodes on the page. The page of the Mini has none.
    public var pageWarnings: [NodeWarning] { picked == nil ? warnings : warnings.filter { $0.id == picked } }

    private func failing(_ id: String) -> Int { everyRow.filter { $0.node.id == id && $0.isProblem }.count }

    /// The first words of Overview. Nil when the ones of the Mini alone are right.
    public var verdict: String? {
        let shown = others.filter { picked == nil || picked == $0.id }, down = shown.filter { $0.kind == .down }.compactMap(\.troubleText)
        let names = ((showsMini ? [(JobNode.mini.name, failing(JobNode.mini.id))] : []) + shown.map { ($0.name, failing($0.id)) }).filter { $0.1 > 0 }
        let count = names.reduce(0) { $0 + $1.1 }
        let jobs = count == 0 ? nil : "\(JobHealth.jobs(count)) \(count == 1 ? "needs" : "need") a look, on \(HostReads.joined(names.map(\.0)))"
        if !down.isEmpty { return Self.joined(down + [jobs].compactMap { $0 }) }
        if let jobs, hasOthers { return jobs }
        guard let other else { return nil }
        if other.isUp, let gapText { return "Nothing failed, \(gapText)" }
        return other.line.map { String($0.lead.dropLast()) } ?? (other.access == .liveness ? (other.word == "Up" ? "\(other.name) is up" : "Nothing is known about \(other.name) yet") : other.troubleText ?? "Nothing failed on \(other.name)")
    }

    /// "4 up", "3 up, 1 asleep".
    public var upText: String { stateCounts.map { "\($0.count) \($0.word)" }.joined(separator: ", ") }

    public func overviewText(_ node: FleetNode, now: Date) -> String { node.overviewText(jobs: counts[node.id] ?? 0, now: now) }

    /// The lines of the pane. With one Mac they are the ones of the job alone. `group`: where the job stands, because the head has no room for it.
    public func facts(_ row: CLIJobRow, group: String = "", now: Date) -> [(name: String, value: String)] {
        var out = JobFacts.rows(for: row, in: rows, now: now)
        if let node = others.first(where: { $0.id == row.node.id }) {
            out.removeAll { $0.name == "Packaging" || $0.name == "Domain" }
            out.insert(contentsOf: node.facts(now: now), at: 1)
        }
        let same = hasOthers ? everyRow.filter { $0.name == row.name && $0.node.id != row.node.id } : []
        if !same.isEmpty { out.append(("Also on", same.map { "\($0.node.name), \($0.node.isCurrent ? $0.lastRunState.label : "from before")" }.joined(separator: "\n"))) }
        if !group.isEmpty { out.insert(("Group", group), at: 0) }
        return out
    }
}

/// Why the nodes could not be read. A command that breaks once says nothing, because the next one can work.
public struct FleetTrouble: Equatable, Sendable {
    public private(set) var text: String?
    private var breaks = 0
    public init() {}

    /// `hadNodes`: an answer had nodes before. An older CLI ends with plain text and 2, and never had any.
    public mutating func ended(_ error: CLIError?, hadNodes: Bool) {
        guard let error else { self = FleetTrouble(); return }
        if error.kind == .wrongVersion || (error.kind == .badData && error.exitCode == 2) { (text, breaks) = (error.message, 0); return }
        if error.kind == .badData { (text, breaks) = ("The answer cannot be read. Update Mini Host if it happens again.", 0); return }
        if error.kind == .stopped, error.exitCode == 2, !hadNodes { self = FleetTrouble(); return }
        breaks += 1
        if breaks >= 2 { text = error.timedOut ? "The command took too long, \(breaks) times in a row." : "The command stopped early, \(breaks) times in a row." }
    }
}

/// The first card of Overview. Green only when nothing is wrong and every node on the page has an answer from now.
public struct OverviewVerdict: Equatable, Sendable {
    public enum Look: Equatable, Sendable { case healthy, gap, attention, handed }
    public let look: Look
    public let title: String
    public let lead: OverviewLead?

    /// `menu` has the warnings of the nodes on the page, and `network` is what stands in "Needs your action".
    public static func of(_ menu: MenuPresentation, nodes: NodeJobs, needsYou: NeedsYouList, network: [NetworkIssue], badDisk: CLIDiskStatus?) -> OverviewVerdict {
        let lead = OverviewLead.of(menu, needsYou: needsYou, badDisk: badDisk), withAgent = menu.health.withAgent
        // A refusal has its own row. It says that the node was not read, and not that something is wrong with this Mac.
        let isWrong = menu.hasAlert || nodes.rows.contains(where: \.isProblem) || needsYou.count > needsYou.refused.count || !network.isEmpty || badDisk != nil
        if withAgent > 0, menu.failingJobCount == 0, !isWrong, lead == nil { return OverviewVerdict(look: .handed, title: "\(JobHealth.jobs(withAgent)) with the agent", lead: nil) }
        let gap = NodeJobs.joined([!nodes.hasOthers ? menu.notKnownText : nodes.showsMini && nodes.isMiniRead && !menu.areChecksRead ? "host checks not read" : nil, nodes.showsMini ? menu.notSetUpText : nil, nodes.gapText].compactMap { $0 })
        let own = isWrong ? (menu.failingJobCount == 1 ? "Almost all clear, 1 job needs a look" : menu.failingJobCount > 1 ? "\(menu.failingJobCount) jobs need a look" : "Attention needed on \(nodes.hasOthers ? "the Mini" : "this host")")
            : gap.map { "Nothing failed, \($0)" } ?? "Everything is healthy"
        return OverviewVerdict(look: isWrong ? .attention : gap == nil ? .healthy : .gap, title: nodes.verdict ?? lead?.title ?? own, lead: lead)
    }
}
